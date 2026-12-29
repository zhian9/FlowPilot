package response

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if id := c.GetHeader("X-Request-ID"); id != "" {
			c.Set(ContextKeyRequestID, id)
		}
		c.Next()
	})
	return r
}

func decodeBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode response body %q: %v", string(body), err)
	}
	return out
}

func TestOK(t *testing.T) {
	t.Parallel()
	r := newTestRouter()
	r.GET("/ok", func(c *gin.Context) { OK(c, gin.H{"x": "y"}) })

	req := httptest.NewRequest(http.MethodGet, "/ok", nil)
	req.Header.Set("X-Request-ID", "req_test_1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := decodeBody(t, w.Body.Bytes())
	if body["code"] != float64(0) {
		t.Errorf("code = %v, want 0", body["code"])
	}
	if body["message"] != "ok" {
		t.Errorf("message = %v, want ok", body["message"])
	}
	if body["requestId"] != "req_test_1" {
		t.Errorf("requestId = %v, want req_test_1", body["requestId"])
	}
	data, ok := body["data"].(map[string]any)
	if !ok || data["x"] != "y" {
		t.Errorf("data = %v, want {x:y}", body["data"])
	}
}

func TestCreatedAndAccepted(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		handler    gin.HandlerFunc
		wantStatus int
	}{
		{name: "created", handler: func(c *gin.Context) { Created(c, gin.H{"id": 1}) }, wantStatus: http.StatusCreated},
		{name: "accepted", handler: func(c *gin.Context) { Accepted(c, gin.H{"id": 2}) }, wantStatus: http.StatusAccepted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newTestRouter()
			r.GET("/x", tt.handler)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			body := decodeBody(t, w.Body.Bytes())
			if body["code"] != float64(0) {
				t.Errorf("code = %v, want 0", body["code"])
			}
		})
	}
}

func TestFailAppError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    int
		wantMessage string
	}{
		{
			name:        "bad request with details",
			err:         BadRequest("参数错误").WithDetails(gin.H{"errors": []string{"x"}}),
			wantStatus:  http.StatusBadRequest,
			wantCode:    CodeValidationFailed,
			wantMessage: "参数错误",
		},
		{
			name:        "wrapped not found",
			err:         fmt.Errorf("load workflow: %w", NotFound("工作流不存在")),
			wantStatus:  http.StatusNotFound,
			wantCode:    CodeNotFound,
			wantMessage: "工作流不存在",
		},
		{
			name:        "conflict",
			err:         Conflict("用户名已存在"),
			wantStatus:  http.StatusConflict,
			wantCode:    CodeConflict,
			wantMessage: "用户名已存在",
		},
		{
			name:        "dependency unavailable",
			err:         DependencyUnavailable("依赖不可用"),
			wantStatus:  http.StatusServiceUnavailable,
			wantCode:    CodeDependencyUnavailable,
			wantMessage: "依赖不可用",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newTestRouter()
			r.GET("/fail", func(c *gin.Context) { Fail(c, tt.err) })

			req := httptest.NewRequest(http.MethodGet, "/fail", nil)
			req.Header.Set("X-Request-ID", "req_fail")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			body := decodeBody(t, w.Body.Bytes())
			if body["code"] != float64(tt.wantCode) {
				t.Errorf("code = %v, want %d", body["code"], tt.wantCode)
			}
			if body["message"] != tt.wantMessage {
				t.Errorf("message = %v, want %q", body["message"], tt.wantMessage)
			}
			if body["requestId"] != "req_fail" {
				t.Errorf("requestId = %v, want req_fail", body["requestId"])
			}
		})
	}
}

func TestFailPreservesDetails(t *testing.T) {
	t.Parallel()
	r := newTestRouter()
	r.GET("/fail", func(c *gin.Context) {
		Fail(c, BadRequest("参数错误").WithDetails(gin.H{"errors": []gin.H{{"code": "GRAPH_CYCLE"}}}))
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/fail", nil))
	body := decodeBody(t, w.Body.Bytes())
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %T, want object", body["data"])
	}
	errs, ok := data["errors"].([]any)
	if !ok || len(errs) != 1 {
		t.Fatalf("data.errors = %v, want one item", data["errors"])
	}
}

func TestFailUnknownErrorDoesNotLeak(t *testing.T) {
	var logBuf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	r := newTestRouter()
	r.POST("/fail", func(c *gin.Context) {
		Fail(c, errors.New("SELECT * FROM users WHERE secret = 'topsecret' failed"))
	})

	req := httptest.NewRequest(http.MethodPost, "/fail", nil)
	req.Header.Set("X-Request-ID", "req_internal")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	raw := w.Body.String()
	if strings.Contains(raw, "topsecret") || strings.Contains(raw, "SELECT") {
		t.Errorf("response leaks internal error: %s", raw)
	}
	body := decodeBody(t, w.Body.Bytes())
	if body["code"] != float64(CodeInternalError) {
		t.Errorf("code = %v, want %d", body["code"], CodeInternalError)
	}
	if body["message"] != "服务器内部错误" {
		t.Errorf("message = %v", body["message"])
	}
	if _, exists := body["data"]; exists {
		t.Errorf("data should be omitted for internal errors, got %v", body["data"])
	}
	if body["requestId"] != "req_internal" {
		t.Errorf("requestId = %v, want req_internal", body["requestId"])
	}
	if !strings.Contains(logBuf.String(), "topsecret") {
		t.Errorf("internal error was not logged: %s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "req_internal") {
		t.Errorf("log line missing requestId: %s", logBuf.String())
	}
}

func TestJSONOmitsNilData(t *testing.T) {
	t.Parallel()
	r := newTestRouter()
	r.GET("/x", func(c *gin.Context) { JSON(c, http.StatusOK, CodeOK, "ok", nil) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	body := decodeBody(t, w.Body.Bytes())
	if _, exists := body["data"]; exists {
		t.Errorf("data present for nil value: %v", body["data"])
	}
}

func TestAppErrorHelpers(t *testing.T) {
	t.Parallel()
	base := BadRequest("base")
	withDetails := base.WithDetails("details")
	withMessage := base.WithMessage("changed")

	if base.Message != "base" || base.Details != nil {
		t.Errorf("WithDetails mutated receiver: %+v", base)
	}
	if withDetails.Details != "details" || withDetails.Message != "base" {
		t.Errorf("WithDetails = %+v", withDetails)
	}
	if withMessage.Message != "changed" || base.Message != "base" {
		t.Errorf("WithMessage = %+v, base = %+v", withMessage, base)
	}
}
