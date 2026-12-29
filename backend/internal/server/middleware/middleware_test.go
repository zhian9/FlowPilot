package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestRequestIDReusesValidHeader(t *testing.T) {
	t.Parallel()
	r := gin.New()
	r.Use(RequestID())
	var seenGin, seenCtx string
	r.GET("/x", func(c *gin.Context) {
		seenGin = response.RequestID(c)
		seenCtx = RequestIDFromContext(c.Request.Context())
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(HeaderRequestID, "client-req.123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if got := w.Header().Get(HeaderRequestID); got != "client-req.123" {
		t.Errorf("response header = %q, want client-req.123", got)
	}
	if seenGin != "client-req.123" || seenCtx != "client-req.123" {
		t.Errorf("handler saw gin=%q ctx=%q", seenGin, seenCtx)
	}
}

func TestRequestIDReplacesInvalidHeader(t *testing.T) {
	t.Parallel()
	tests := []string{"", "has space", "bad/slash", strings.Repeat("a", 65), "line\nbreak"}
	for _, incoming := range tests {
		t.Run(incoming, func(t *testing.T) {
			t.Parallel()
			r := gin.New()
			r.Use(RequestID())
			r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			if incoming != "" {
				req.Header.Set(HeaderRequestID, incoming)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			got := w.Header().Get(HeaderRequestID)
			if got == incoming || !strings.HasPrefix(got, "req_") || len(got) != len("req_")+32 {
				t.Errorf("generated request ID = %q (incoming %q)", got, incoming)
			}
		})
	}
}

func TestAccessLog(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))

	r := gin.New()
	r.Use(RequestID(), AccessLog(log))
	r.GET("/things", func(c *gin.Context) { c.Status(http.StatusCreated) })

	req := httptest.NewRequest(http.MethodGet, "/things", nil)
	req.Header.Set(HeaderRequestID, "req_access")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("decode log line %q: %v", buf.String(), err)
	}
	if line["msg"] != "http request" {
		t.Errorf("msg = %v", line["msg"])
	}
	if line["path"] != "/things" || line["method"] != "GET" {
		t.Errorf("path/method = %v/%v", line["path"], line["method"])
	}
	if line["status"] != float64(http.StatusCreated) {
		t.Errorf("status = %v", line["status"])
	}
	if line["requestId"] != "req_access" {
		t.Errorf("requestId = %v", line["requestId"])
	}
	if _, ok := line["durationMs"]; !ok {
		t.Error("log line missing durationMs")
	}
}

func TestRecovery(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))

	r := gin.New()
	r.Use(RequestID(), Recovery(log))
	r.GET("/panic", func(c *gin.Context) { panic("boom") })

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Header.Set(HeaderRequestID, "req_panic")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	var body response.Envelope
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != response.CodeInternalError || body.RequestID != "req_panic" {
		t.Errorf("body = %+v", body)
	}
	if strings.Contains(w.Body.String(), "boom") {
		t.Errorf("response leaks panic value: %s", w.Body.String())
	}
	logOutput := buf.String()
	if !strings.Contains(logOutput, "panic recovered") || !strings.Contains(logOutput, "boom") || !strings.Contains(logOutput, "stack") {
		t.Errorf("log output = %s, want panic details and stack", logOutput)
	}
}

func TestCORS(t *testing.T) {
	t.Parallel()
	const allowedOrigin = "http://localhost:5173"

	newRouter := func() *gin.Engine {
		r := gin.New()
		r.Use(CORS([]string{allowedOrigin}), discardMiddleware)
		r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
		return r
	}

	t.Run("allowed origin", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Origin", allowedOrigin)
		w := httptest.NewRecorder()
		newRouter().ServeHTTP(w, req)

		if got := w.Header().Get("Access-Control-Allow-Origin"); got != allowedOrigin {
			t.Errorf("Allow-Origin = %q, want %q", got, allowedOrigin)
		}
		if !strings.Contains(w.Header().Get("Vary"), "Origin") {
			t.Errorf("Vary = %q, want Origin", w.Header().Get("Vary"))
		}
		if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "X-Request-ID") {
			t.Errorf("Expose-Headers = %q", w.Header().Get("Access-Control-Expose-Headers"))
		}
	})

	t.Run("disallowed origin", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Origin", "http://evil.example.com")
		w := httptest.NewRecorder()
		newRouter().ServeHTTP(w, req)

		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("Allow-Origin = %q, want empty", got)
		}
		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
	})

	t.Run("allowed preflight", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodOptions, "/x", nil)
		req.Header.Set("Origin", allowedOrigin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		w := httptest.NewRecorder()
		newRouter().ServeHTTP(w, req)

		if w.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != allowedOrigin {
			t.Errorf("Allow-Origin = %q", got)
		}
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "POST") {
			t.Errorf("Allow-Methods = %q", w.Header().Get("Access-Control-Allow-Methods"))
		}
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Errorf("Allow-Headers = %q", w.Header().Get("Access-Control-Allow-Headers"))
		}
	})

	t.Run("disallowed preflight", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodOptions, "/x", nil)
		req.Header.Set("Origin", "http://evil.example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		w := httptest.NewRecorder()
		newRouter().ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("status = %d, want 403", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("Allow-Origin = %q, want empty", got)
		}
	})
}

func TestJSONBodyLimit(t *testing.T) {
	t.Parallel()
	newRouter := func(limit int64) *gin.Engine {
		r := gin.New()
		r.Use(JSONBodyLimit(limit))
		r.POST("/x", func(c *gin.Context) {
			_, err := io.ReadAll(c.Request.Body)
			if err != nil {
				c.String(http.StatusRequestEntityTooLarge, "too large")
				return
			}
			c.Status(http.StatusOK)
		})
		return r
	}

	t.Run("json within limit", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"a":1}`))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		w := httptest.NewRecorder()
		newRouter(64).ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
	})

	t.Run("json over limit", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(strings.Repeat("a", 100)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		newRouter(64).ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Errorf("status = %d, want rejection for oversize JSON body", w.Code)
		}
	})

	t.Run("multipart not limited", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(strings.Repeat("a", 100)))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
		w := httptest.NewRecorder()
		newRouter(64).ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200 (multipart left to route limits)", w.Code)
		}
	})
}

func discardMiddleware(c *gin.Context) { c.Next() }
