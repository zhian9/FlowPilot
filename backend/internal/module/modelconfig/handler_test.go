package modelconfig

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/platform/aiclient"
	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type mcTestEnvelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	RequestID string          `json:"requestId"`
}

func newMCTestRouter(t *testing.T) (*gin.Engine, *mcFixture) {
	t.Helper()
	f := newMCFixture(t)
	h := NewHandler(f.svc)
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.AccessLog(log), middleware.Recovery(log))

	// Stand-in for the real user.AuthMiddleware: tests select the caller via
	// X-Test-User. The production auth middleware is unit-tested in module/user.
	auth := func(c *gin.Context) {
		id, err := strconv.ParseInt(c.GetHeader("X-Test-User"), 10, 64)
		if err != nil || id <= 0 {
			response.Fail(c, response.Unauthorized("未登录"))
			c.Abort()
			return
		}
		c.Set(middleware.ContextKeyUserID, id)
		c.Next()
	}
	api := r.Group("/api/v1")
	h.RegisterRoutes(api, auth)
	return r, f
}

func mcRequest(t *testing.T, h http.Handler, method, path string, userID int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID > 0 {
		req.Header.Set("X-Test-User", strconv.FormatInt(userID, 10))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func requireMCEnvelope(t *testing.T, w *httptest.ResponseRecorder, wantStatus, wantCode int) mcTestEnvelope {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body %s)", w.Code, wantStatus, w.Body.String())
	}
	var env mcTestEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope %q: %v", w.Body.String(), err)
	}
	if env.Code != wantCode {
		t.Fatalf("code = %d, want %d (body %s)", env.Code, wantCode, w.Body.String())
	}
	if env.RequestID == "" {
		t.Errorf("requestId is empty (body %s)", w.Body.String())
	}
	return env
}

func TestModelConfigAPI_FullFlow(t *testing.T) {
	t.Parallel()
	r, f := newMCTestRouter(t)

	// Create.
	w := mcRequest(t, r, http.MethodPost, "/api/v1/model-configs", 1,
		`{"name":"DeepSeek 对话","kind":"chat","provider":"deepseek","model":"deepseek-chat","apiKey":"sk-1234567890abcd","isDefault":true}`)
	env := requireMCEnvelope(t, w, http.StatusCreated, response.CodeOK)
	if strings.Contains(w.Body.String(), "sk-1234567890abcd") {
		t.Errorf("create response leaks plaintext api key: %s", w.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(env.Data, &created); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if created["baseUrl"] != DefaultDeepSeekBaseURL || created["apiKeyMasked"] != "sk-****abcd" || created["apiKeyLast4"] != "abcd" || created["isDefault"] != true {
		t.Errorf("created = %v", created)
	}
	if _, leaked := created["apiKey"]; leaked {
		t.Errorf("created response has apiKey field: %v", created)
	}
	id := int64(created["id"].(float64))
	idPath := "/api/v1/model-configs/" + strconv.FormatInt(id, 10)

	// List.
	w = mcRequest(t, r, http.MethodGet, "/api/v1/model-configs?kind=chat", 1, "")
	env = requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)
	var list []map[string]any
	if err := json.Unmarshal(env.Data, &list); err != nil || len(list) != 1 {
		t.Fatalf("list = %v, err = %v", list, err)
	}

	// Get.
	w = mcRequest(t, r, http.MethodGet, idPath, 1, "")
	requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)

	// Patch: rename + replace key; omitted fields unchanged.
	w = mcRequest(t, r, http.MethodPatch, idPath, 1, `{"name":"Renamed","apiKey":"sk-newkey-9999"}`)
	env = requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)
	if strings.Contains(w.Body.String(), "sk-newkey-9999") {
		t.Errorf("patch response leaks plaintext api key: %s", w.Body.String())
	}
	var patched map[string]any
	if err := json.Unmarshal(env.Data, &patched); err != nil {
		t.Fatalf("decode patched: %v", err)
	}
	if patched["name"] != "Renamed" || patched["apiKeyMasked"] != "sk-****9999" || patched["apiKeyLast4"] != "9999" || patched["model"] != "deepseek-chat" {
		t.Errorf("patched = %v", patched)
	}

	// Connectivity test success (200, ok=true).
	w = mcRequest(t, r, http.MethodPost, idPath+"/test", 1, "")
	env = requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)
	var testResult TestResult
	if err := json.Unmarshal(env.Data, &testResult); err != nil || !testResult.OK || testResult.Error != "" {
		t.Fatalf("test result = %+v, err = %v", testResult, err)
	}
	if len(f.chat.calls) != 1 || f.chat.calls[0].APIKey != "sk-newkey-9999" {
		t.Errorf("chat calls = %+v, want decrypted new key", f.chat.calls)
	}

	// Connectivity test failure is still HTTP 200 with ok=false.
	f.chat.setErr(&aiclient.APIError{StatusCode: 401, Message: "bad key"})
	w = mcRequest(t, r, http.MethodPost, idPath+"/test", 1, "")
	env = requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)
	testResult = TestResult{}
	if err := json.Unmarshal(env.Data, &testResult); err != nil || testResult.OK || testResult.Error != "认证失败（401）：API Key 无效" {
		t.Fatalf("test failure result = %+v, err = %v", testResult, err)
	}

	// Delete returns explicit data:null.
	w = mcRequest(t, r, http.MethodDelete, idPath, 1, "")
	requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode delete body: %v", err)
	}
	if data, present := raw["data"]; !present || data != nil {
		t.Errorf("delete data = %v (present=%v), want explicit null", data, present)
	}

	// Gone.
	w = mcRequest(t, r, http.MethodGet, idPath, 1, "")
	requireMCEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
}

func TestModelConfigAPI_Ownership(t *testing.T) {
	t.Parallel()
	r, _ := newMCTestRouter(t)

	w := mcRequest(t, r, http.MethodPost, "/api/v1/model-configs", 1,
		`{"name":"mine","kind":"chat","provider":"deepseek","model":"deepseek-chat","apiKey":"sk-12345678"}`)
	env := requireMCEnvelope(t, w, http.StatusCreated, response.CodeOK)
	var created map[string]any
	if err := json.Unmarshal(env.Data, &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	idPath := "/api/v1/model-configs/" + strconv.FormatInt(int64(created["id"].(float64)), 10)

	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "get", method: http.MethodGet, path: idPath},
		{name: "patch", method: http.MethodPatch, path: idPath, body: `{"name":"hacked"}`},
		{name: "delete", method: http.MethodDelete, path: idPath},
		{name: "test", method: http.MethodPost, path: idPath + "/test"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := mcRequest(t, r, tt.method, tt.path, 2, tt.body)
			requireMCEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
		})
	}

	// User 2's list is empty, not an error.
	w = mcRequest(t, r, http.MethodGet, "/api/v1/model-configs", 2, "")
	env = requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)
	if string(env.Data) != "[]" {
		t.Errorf("user2 list = %s, want []", env.Data)
	}

	// Unauthenticated.
	w = mcRequest(t, r, http.MethodGet, "/api/v1/model-configs", 0, "")
	requireMCEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
}

func TestModelConfigAPI_Errors(t *testing.T) {
	t.Parallel()
	r, _ := newMCTestRouter(t)

	tests := []struct {
		name       string
		method     string
		path       string
		userID     int64
		body       string
		wantStatus int
		wantCode   int
	}{
		{name: "malformed json create", method: http.MethodPost, path: "/api/v1/model-configs", userID: 1, body: `{bad`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "empty create", method: http.MethodPost, path: "/api/v1/model-configs", userID: 1, body: `{}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "invalid provider combo", method: http.MethodPost, path: "/api/v1/model-configs", userID: 1, body: `{"name":"e","kind":"embedding","provider":"deepseek","model":"m","apiKey":"k","dimensions":8}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "invalid kind filter", method: http.MethodGet, path: "/api/v1/model-configs?kind=vision", userID: 1, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "non numeric id", method: http.MethodGet, path: "/api/v1/model-configs/abc", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "zero id", method: http.MethodGet, path: "/api/v1/model-configs/0", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "negative id", method: http.MethodPatch, path: "/api/v1/model-configs/-1", userID: 1, body: `{}`, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "unknown id", method: http.MethodDelete, path: "/api/v1/model-configs/999", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "malformed patch", method: http.MethodPatch, path: "/api/v1/model-configs/1", userID: 1, body: `{bad`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "unauthenticated create", method: http.MethodPost, path: "/api/v1/model-configs", userID: 0, body: `{}`, wantStatus: 401, wantCode: response.CodeUnauthenticated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := mcRequest(t, r, tt.method, tt.path, tt.userID, tt.body)
			requireMCEnvelope(t, w, tt.wantStatus, tt.wantCode)
		})
	}
}

func TestModelConfigAPI_DuplicateName(t *testing.T) {
	t.Parallel()
	r, _ := newMCTestRouter(t)
	body := `{"name":"dup","kind":"chat","provider":"deepseek","model":"deepseek-chat","apiKey":"sk-12345678"}`

	w := mcRequest(t, r, http.MethodPost, "/api/v1/model-configs", 1, body)
	requireMCEnvelope(t, w, http.StatusCreated, response.CodeOK)
	w = mcRequest(t, r, http.MethodPost, "/api/v1/model-configs", 1, body)
	requireMCEnvelope(t, w, http.StatusConflict, response.CodeConflict)
}

func TestModelConfigAPI_RequestIDHeader(t *testing.T) {
	t.Parallel()
	r, _ := newMCTestRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/model-configs", nil)
	req.Header.Set("X-Request-ID", "mc-trace-1")
	req.Header.Set("X-Test-User", "1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Header().Get("X-Request-ID"); got != "mc-trace-1" {
		t.Errorf("X-Request-ID = %q", got)
	}
	env := requireMCEnvelope(t, w, http.StatusOK, response.CodeOK)
	if env.RequestID != "mc-trace-1" {
		t.Errorf("envelope requestId = %q", env.RequestID)
	}
}
