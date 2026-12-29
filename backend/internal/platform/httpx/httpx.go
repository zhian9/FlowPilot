// Package httpx provides the outbound HTTP client used by the http workflow
// node. It enforces SSRF protection: only http/https, every resolved IP must
// be public (unless explicitly allowed for local debugging), dialing binds
// to the validated IP to prevent DNS rebinding, redirects are re-validated
// and capped at 3.
package httpx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DialTimeout     = 5 * time.Second
	MaxRedirects    = 3
	MaxRedirectHops = MaxRedirects
)

// ErrTooManyRedirects is returned when a request would follow more than 3
// redirects.
var ErrTooManyRedirects = errors.New("too many redirects (max 3)")

// BlockedError indicates a URL or resolved IP was rejected by the SSRF
// policy. It maps to the SSRF_BLOCKED node error (not retryable).
type BlockedError struct {
	Reason string
}

// Error implements the error interface.
func (e *BlockedError) Error() string { return e.Reason }

// IsBlockedIP reports whether ip falls into a range that must not be reached
// by user-configured HTTP nodes: loopback, private, link-local (including
// 169.254.169.254), CGNAT (100.64.0.0/10), multicast, unspecified and
// reserved/broadcast ranges.
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsPrivate() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 0.0.0.0/8 "this network"
		if ip4[0] == 0 {
			return true
		}
		// 100.64.0.0/10 CGNAT
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// 224.0.0.0/4 multicast (already covered by IsMulticast) and
		// 240.0.0.0/4 reserved / broadcast.
		if ip4[0] >= 224 {
			return true
		}
	}
	return false
}

// ValidateIP returns a *BlockedError when ip is not reachable under the
// policy. When allowPrivate is true all IPs are allowed.
func ValidateIP(ip net.IP, allowPrivate bool) error {
	if allowPrivate {
		return nil
	}
	if IsBlockedIP(ip) {
		return &BlockedError{Reason: fmt.Sprintf("目标地址 %s 被安全策略拒绝", ip.String())}
	}
	return nil
}

// ValidateURL checks scheme (http/https only), host presence and resolved IPs
// against the SSRF policy.
func ValidateURL(ctx context.Context, rawURL string, allowPrivate bool) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return &BlockedError{Reason: "URL 格式不合法"}
	}
	return validateParsedURL(ctx, u, allowPrivate)
}

func validateParsedURL(ctx context.Context, u *url.URL, allowPrivate bool) error {
	if u == nil {
		return &BlockedError{Reason: "URL 不能为空"}
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return &BlockedError{Reason: fmt.Sprintf("不支持的 URL 协议 %q（仅允许 http/https）", u.Scheme)}
	}
	host := u.Hostname()
	if host == "" {
		return &BlockedError{Reason: "URL 缺少主机名"}
	}
	if allowPrivate {
		return nil
	}
	ips, err := resolveHost(ctx, host)
	if err != nil {
		return fmt.Errorf("resolve host %q: %w", host, err)
	}
	return validateResolvedIPs(ips)
}

func resolveHost(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		ips = append(ips, addr.IP)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no IP address found for host %q", host)
	}
	return ips, nil
}

func validateResolvedIPs(ips []net.IP) error {
	if len(ips) == 0 {
		return &BlockedError{Reason: "目标主机没有可用地址"}
	}
	for _, ip := range ips {
		if IsBlockedIP(ip) {
			return &BlockedError{Reason: fmt.Sprintf("目标地址 %s 被安全策略拒绝", ip.String())}
		}
	}
	return nil
}

// Client is an SSRF-safe HTTP client.
type Client struct {
	allowPrivate bool
	httpClient   *http.Client
}

// NewClient creates a Client. allowPrivate disables private/loopback blocking
// and must only be enabled for local development (HTTP_NODE_ALLOW_PRIVATE).
func NewClient(allowPrivate bool) *Client {
	c := &Client{allowPrivate: allowPrivate}

	dialer := &net.Dialer{Timeout: DialTimeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		// Never use environment proxies: they would bypass IP validation.
		Proxy:                 nil,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   DialTimeout,
		ExpectContinueTimeout: time.Second,
	}
	if allowPrivate {
		transport.DialContext = dialer.DialContext
	} else {
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := resolveHost(ctx, host)
			if err != nil {
				return nil, err
			}
			if err := validateResolvedIPs(ips); err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr == nil {
				lastErr = errors.New("no address to dial")
			}
			return nil, lastErr
		}
	}

	c.httpClient = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > MaxRedirects {
				return ErrTooManyRedirects
			}
			return validateParsedURL(req.Context(), req.URL, c.allowPrivate)
		},
	}
	return c
}

// Do validates the request URL and executes the request.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if err := validateParsedURL(req.Context(), req.URL, c.allowPrivate); err != nil {
		return nil, err
	}
	return c.httpClient.Do(req)
}
