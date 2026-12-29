package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func okChecks() []ReadyCheck {
	ok := func(context.Context) error { return nil }
	return []ReadyCheck{
		{Name: "mysql", Check: ok},
		{Name: "redis", Check: ok},
		{Name: "qdrant", Check: ok},
		{Name: "minio", Check: ok},
	}
}

func TestHealthz(t *testing.T) {
	t.Parallel()
	r := NewRouter(Deps{Logger: testLogger(), ReadyChecks: okChecks()})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("X-Request-ID"); !strings.HasPrefix(got, "req_") {
		t.Errorf("X-Request-ID = %q, want generated req_ id", got)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 1 || body["status"] != "ok" {
		t.Errorf("body = %v, want only {\"status\":\"ok\"} (no envelope)", body)
	}
}

func TestReadyzAllOK(t *testing.T) {
	t.Parallel()
	r := NewRouter(Deps{Logger: testLogger(), ReadyChecks: okChecks()})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body ReadyzStatus
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Status != "ok" {
		t.Errorf("status = %q, want ok", body.Status)
	}
	for _, name := range []string{"mysql", "redis", "qdrant", "minio"} {
		if body.Checks[name] != "ok" {
			t.Errorf("checks[%q] = %q, want ok", name, body.Checks[name])
		}
	}
}

func TestReadyzFailure(t *testing.T) {
	t.Parallel()
	ok := func(context.Context) error { return nil }
	checks := []ReadyCheck{
		{Name: "mysql", Check: ok},
		{Name: "redis", Check: func(context.Context) error {
			return errors.New("dial tcp 127.0.0.1:6379: connect: connection refused\nsecond line")
		}},
		{Name: "qdrant", Check: ok},
		{Name: "minio", Check: ok},
	}
	r := NewRouter(Deps{Logger: testLogger(), ReadyChecks: checks})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	var body ReadyzStatus
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Status != "unavailable" {
		t.Errorf("status = %q, want unavailable", body.Status)
	}
	if !strings.Contains(body.Checks["redis"], "connection refused") {
		t.Errorf("checks.redis = %q, want error summary", body.Checks["redis"])
	}
	if strings.Contains(body.Checks["redis"], "\n") {
		t.Errorf("checks.redis = %q, want single-line summary", body.Checks["redis"])
	}
	if body.Checks["mysql"] != "ok" || body.Checks["qdrant"] != "ok" || body.Checks["minio"] != "ok" {
		t.Errorf("other checks should stay ok: %v", body.Checks)
	}
}

func TestReadyzCheckTimeout(t *testing.T) {
	t.Parallel()
	checks := []ReadyCheck{
		{Name: "slow", Check: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}},
	}
	r := NewRouter(Deps{
		Logger:       testLogger(),
		ReadyChecks:  checks,
		CheckTimeout: 20 * time.Millisecond,
	})

	// The handler blocks until its check context is canceled by CheckTimeout.
	// Do not assert a tight wall-clock bound here: under heavy parallel test
	// load the 20ms timeout path can take seconds of wall time even though the
	// timeout itself is enforced. The 503 + deadline-exceeded checks below (and
	// go test's own timeout) prove the handler does not block forever.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	var body ReadyzStatus
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if !strings.Contains(body.Checks["slow"], "context deadline exceeded") {
		t.Errorf("checks.slow = %q, want deadline exceeded", body.Checks["slow"])
	}
}

func TestPanicReturnsEnvelope(t *testing.T) {
	t.Parallel()
	var logBuf strings.Builder
	log := slog.New(slog.NewJSONHandler(&logBuf, nil))
	r := NewRouter(Deps{Logger: log, ReadyChecks: okChecks()})
	r.GET("/panic", func(*gin.Context) { panic("kaboom") })

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Header.Set("X-Request-ID", "req_panic_route")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	var body response.Envelope
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != response.CodeInternalError {
		t.Errorf("code = %d, want %d", body.Code, response.CodeInternalError)
	}
	if body.RequestID != "req_panic_route" {
		t.Errorf("requestId = %q", body.RequestID)
	}
	if strings.Contains(w.Body.String(), "kaboom") {
		t.Errorf("response leaks panic value: %s", w.Body.String())
	}
	if !strings.Contains(logBuf.String(), "kaboom") {
		t.Errorf("panic not logged: %s", logBuf.String())
	}
}

func TestCORSPreflightThroughRouter(t *testing.T) {
	t.Parallel()
	r := NewRouter(Deps{
		Logger:             testLogger(),
		CORSAllowedOrigins: []string{"http://localhost:5173"},
		ReadyChecks:        okChecks(),
	})
	req := httptest.NewRequest(http.MethodOptions, "/healthz", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "GET")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Errorf("Allow-Origin = %q", got)
	}
}
