package httpx

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	t.Parallel()
	blocked := []string{
		"127.0.0.1", "127.1.2.3", "10.0.0.1", "172.16.0.1", "172.31.255.255",
		"192.168.1.1", "169.254.169.254", "100.64.0.1", "100.127.255.255",
		"224.0.0.1", "239.255.255.255", "0.0.0.0", "0.1.2.3", "240.0.0.1",
		"255.255.255.255", "::1", "fc00::1", "fd12:3456::1", "fe80::1", "::",
		"ff02::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("bad test IP %q", s)
		}
		if !IsBlockedIP(ip) {
			t.Errorf("IsBlockedIP(%s) = false, want true", s)
		}
		if err := ValidateIP(ip, false); err == nil {
			t.Errorf("ValidateIP(%s, false) = nil, want BlockedError", s)
		} else {
			var blockedErr *BlockedError
			if !errors.As(err, &blockedErr) {
				t.Errorf("ValidateIP(%s) error type = %T, want *BlockedError", s, err)
			}
		}
		if err := ValidateIP(ip, true); err != nil {
			t.Errorf("ValidateIP(%s, allowPrivate=true) = %v, want nil", s, err)
		}
	}

	allowed := []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111", "100.63.255.255", "100.128.0.0"}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if IsBlockedIP(ip) {
			t.Errorf("IsBlockedIP(%s) = true, want false", s)
		}
		if err := ValidateIP(ip, false); err != nil {
			t.Errorf("ValidateIP(%s) = %v, want nil", s, err)
		}
	}
	if err := ValidateIP(nil, false); err == nil {
		t.Error("ValidateIP(nil) error = nil")
	}
}

func TestValidateURL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name         string
		url          string
		allowPrivate bool
		wantBlocked  bool
		wantErr      bool
	}{
		{name: "ftp scheme", url: "ftp://example.com/x", wantBlocked: true},
		{name: "file scheme", url: "file:///etc/passwd", wantBlocked: true},
		{name: "empty host", url: "http:///x", wantBlocked: true},
		{name: "loopback literal", url: "http://127.0.0.1:8080/x", wantBlocked: true},
		{name: "private literal", url: "http://10.0.0.1/x", wantBlocked: true},
		{name: "metadata", url: "http://169.254.169.254/latest/meta-data", wantBlocked: true},
		{name: "cgnat", url: "http://100.64.0.1/x", wantBlocked: true},
		{name: "ipv6 loopback", url: "http://[::1]:8080/", wantBlocked: true},
		{name: "localhost hostname", url: "http://localhost:8080/", wantBlocked: true},
		{name: "loopback allowed with flag", url: "http://127.0.0.1:8080/x", allowPrivate: true},
		{name: "localhost allowed with flag", url: "http://localhost:8080/", allowPrivate: true},
		{name: "public literal", url: "https://8.8.8.8/x"},
		{name: "malformed", url: "://bad", wantBlocked: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateURL(ctx, tt.url, tt.allowPrivate)
			var blockedErr *BlockedError
			switch {
			case tt.wantBlocked:
				if err == nil || !errors.As(err, &blockedErr) {
					t.Errorf("ValidateURL(%q) error = %v, want *BlockedError", tt.url, err)
				}
			case tt.wantErr:
				if err == nil {
					t.Errorf("ValidateURL(%q) error = nil", tt.url)
				}
			default:
				if err != nil {
					t.Errorf("ValidateURL(%q) error = %v, want nil", tt.url, err)
				}
			}
		})
	}
}

func TestClientBlocksPrivateByDefault(t *testing.T) {
	t.Parallel()
	var hits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClient(false)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	_, err = client.Do(req)
	if err == nil {
		t.Fatal("Do() error = nil, want BlockedError")
	}
	var blockedErr *BlockedError
	if !errors.As(err, &blockedErr) {
		t.Fatalf("Do() error = %v (%T), want *BlockedError", err, err)
	}
	if hits != 0 {
		t.Errorf("local server received %d requests, want 0", hits)
	}
}

func TestClientAllowPrivateRequest(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	client := NewClient(true)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" {
		t.Errorf("body = %q", body)
	}
}

func TestClientRedirectLimit(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	// Chain with exactly 3 redirects (/r0 -> /r1 -> /r2 -> /r3 200) succeeds.
	for i := 0; i < 3; i++ {
		from := "/r" + string(rune('0'+i))
		to := "/r" + string(rune('0'+i+1))
		mux.HandleFunc(from, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, to, http.StatusFound)
		})
	}
	mux.HandleFunc("/r3", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("final")) })

	// Chain with 4 redirects is rejected.
	for i := 0; i < 4; i++ {
		from := "/x" + string(rune('0'+i))
		to := "/x" + string(rune('0'+i+1))
		mux.HandleFunc(from, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, to, http.StatusFound)
		})
	}
	mux.HandleFunc("/x4", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("too far")) })

	server := httptest.NewServer(mux)
	defer server.Close()
	client := NewClient(true)

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+"/r0", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("3 redirects error = %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "final" {
		t.Errorf("3 redirects body = %q, want final", body)
	}

	req, _ = http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+"/x0", nil)
	_, err = client.Do(req)
	if !errors.Is(err, ErrTooManyRedirects) {
		t.Errorf("4 redirects error = %v, want ErrTooManyRedirects", err)
	}
}

func TestClientRedirectSchemeValidation(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://example.com/file", http.StatusFound)
	}))
	defer server.Close()

	client := NewClient(true)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	_, err := client.Do(req)
	var blockedErr *BlockedError
	if err == nil || !errors.As(err, &blockedErr) {
		t.Fatalf("redirect to ftp error = %v, want *BlockedError", err)
	}
}

func TestClientDialerBlocksResolvedPrivateIP(t *testing.T) {
	t.Parallel()
	// Even if initial validation is bypassed, the dialer must reject a
	// private address (defense against DNS rebinding).
	client := NewClient(false)
	transport, ok := client.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatal("unexpected transport type")
	}
	if transport.Proxy != nil {
		t.Error("transport proxy is not nil")
	}
	_, err := transport.DialContext(context.Background(), "tcp", "127.0.0.1:80")
	var blockedErr *BlockedError
	if err == nil || !errors.As(err, &blockedErr) {
		t.Errorf("DialContext(127.0.0.1) error = %v, want *BlockedError", err)
	}
}

func TestClientAllowPrivateDial(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()
	client := NewClient(true)
	transport := client.httpClient.Transport.(*http.Transport)
	conn, err := transport.DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("DialContext(allowPrivate) error = %v", err)
	}
	_ = conn.Close()
}

func TestValidateURLCanResolvePublicDDNSName(t *testing.T) {
	t.Parallel()
	// Sanity check that scheme/host parsing does not reject syntactically
	// valid public URLs before resolution errors.
	err := ValidateURL(context.Background(), "https://example.com/path?q=1", false)
	if err != nil && !strings.Contains(err.Error(), "resolve host") {
		t.Errorf("ValidateURL(example.com) unexpected error = %v", err)
	}
}
