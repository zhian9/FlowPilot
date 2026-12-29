package qdrant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthCheck(t *testing.T) {
	t.Parallel()
	var gotPath, gotAPIKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("api-key")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("healthz check passed"))
	}))
	defer server.Close()

	client := New(server.URL+"/", "qdrant-secret")
	if err := client.HealthCheck(context.Background()); err != nil {
		t.Fatalf("HealthCheck() error = %v", err)
	}
	if gotPath != "/healthz" {
		t.Errorf("request path = %q, want /healthz", gotPath)
	}
	if gotAPIKey != "qdrant-secret" {
		t.Errorf("api-key header = %q, want qdrant-secret", gotAPIKey)
	}
}

func TestHealthCheckWithoutAPIKey(t *testing.T) {
	t.Parallel()
	var gotAPIKey string
	present := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, present = r.Header["Api-Key"]
		gotAPIKey = r.Header.Get("api-key")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := New(server.URL, "")
	if err := client.HealthCheck(context.Background()); err != nil {
		t.Fatalf("HealthCheck() error = %v", err)
	}
	if present || gotAPIKey != "" {
		t.Errorf("api-key header present = %v (%q), want absent", present, gotAPIKey)
	}
}

func TestHealthCheckNonOK(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	err := New(server.URL, "").HealthCheck(context.Background())
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("HealthCheck() error = %v, want status 503", err)
	}
}

func TestHealthCheckCanceledContext(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := New(server.URL, "").HealthCheck(ctx); err == nil {
		t.Fatal("HealthCheck() error = nil, want context cancellation error")
	}
}

func TestHealthCheckUnreachable(t *testing.T) {
	t.Parallel()
	client := New("http://127.0.0.1:1", "")
	if err := client.HealthCheck(context.Background()); err == nil {
		t.Fatal("HealthCheck() error = nil, want connection error")
	}
}
