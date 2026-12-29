package user

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

type testEnvelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	RequestID string          `json:"requestId"`
}

func init() {
	gin.SetMode(gin.TestMode)
}

func newUserTestRouter(t *testing.T) (*gin.Engine, *userFixture) {
	t.Helper()
	f := newUserFixture(t)
	h := NewHandler(f.svc)
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.AccessLog(log), middleware.Recovery(log))
	api := r.Group("/api/v1")
	h.RegisterRoutes(api)
	return r, f
}

func doRequest(t *testing.T, h http.Handler, method, path, accessToken string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func decodeEnvelope(t *testing.T, w *httptest.ResponseRecorder) testEnvelope {
	t.Helper()
	var env testEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope %q: %v", w.Body.String(), err)
	}
	return env
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func requireEnvelope(t *testing.T, w *httptest.ResponseRecorder, wantStatus, wantCode int) testEnvelope {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body %s)", w.Code, wantStatus, w.Body.String())
	}
	env := decodeEnvelope(t, w)
	if env.Code != wantCode {
		t.Fatalf("code = %d, want %d (body %s)", env.Code, wantCode, w.Body.String())
	}
	if env.RequestID == "" {
		t.Errorf("requestId is empty (body %s)", w.Body.String())
	}
	return env
}

var isoMillisPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

func TestUserAPI_FullFlow(t *testing.T) {
	t.Parallel()
	r, f := newUserTestRouter(t)

	// Register.
	w := doRequest(t, r, http.MethodPost, "/api/v1/auth/register", "", []byte(`{"username":"alice","password":"secret123"}`))
	env := requireEnvelope(t, w, http.StatusCreated, response.CodeOK)
	if env.Message != "ok" {
		t.Errorf("message = %q", env.Message)
	}
	var userData map[string]any
	if err := json.Unmarshal(env.Data, &userData); err != nil {
		t.Fatalf("decode user: %v", err)
	}
	if userData["username"] != "alice" || userData["nickname"] != "alice" || userData["role"] != "user" {
		t.Errorf("user = %v", userData)
	}
	if email, present := userData["email"]; !present || email != nil {
		t.Errorf("email = %v (present=%v), want explicit null", email, present)
	}
	if _, leaked := userData["passwordHash"]; leaked {
		t.Error("response leaks passwordHash")
	}
	if _, leaked := userData["password"]; leaked {
		t.Error("response leaks password")
	}
	createdAt, _ := userData["createdAt"].(string)
	if !isoMillisPattern.MatchString(createdAt) {
		t.Errorf("createdAt = %q, want ISO 8601 UTC milliseconds", createdAt)
	}

	// Login.
	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/login", "", []byte(`{"username":"alice","password":"secret123"}`))
	env = requireEnvelope(t, w, http.StatusOK, response.CodeOK)
	var pair TokenPairDTO
	if err := json.Unmarshal(env.Data, &pair); err != nil {
		t.Fatalf("decode token pair: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" || pair.TokenType != "Bearer" || pair.ExpiresIn != 1800 {
		t.Fatalf("token pair = %+v", pair)
	}
	if pair.User.Username != "alice" {
		t.Errorf("pair.User = %+v", pair.User)
	}

	// GET /users/me.
	w = doRequest(t, r, http.MethodGet, "/api/v1/users/me", pair.AccessToken, nil)
	env = requireEnvelope(t, w, http.StatusOK, response.CodeOK)
	var me UserDTO
	if err := json.Unmarshal(env.Data, &me); err != nil || me.Username != "alice" {
		t.Fatalf("me = %+v, err = %v", me, err)
	}

	// PATCH /users/me.
	w = doRequest(t, r, http.MethodPatch, "/api/v1/users/me", pair.AccessToken, []byte(`{"nickname":"Alice","avatarUrl":"https://example.com/a.png"}`))
	env = requireEnvelope(t, w, http.StatusOK, response.CodeOK)
	if err := json.Unmarshal(env.Data, &me); err != nil || me.Nickname != "Alice" || me.AvatarURL != "https://example.com/a.png" {
		t.Fatalf("updated me = %+v, err = %v", me, err)
	}

	// Refresh rotates.
	f.now = f.now.Add(5 * time.Minute)
	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/refresh", "", mustJSON(t, RefreshRequest{RefreshToken: pair.RefreshToken}))
	env = requireEnvelope(t, w, http.StatusOK, response.CodeOK)
	var refreshed TokenPairDTO
	if err := json.Unmarshal(env.Data, &refreshed); err != nil {
		t.Fatalf("decode refreshed pair: %v", err)
	}
	if refreshed.RefreshToken == pair.RefreshToken || refreshed.AccessToken == pair.AccessToken {
		t.Error("refresh did not rotate tokens")
	}

	// Old refresh token is rejected.
	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/refresh", "", mustJSON(t, RefreshRequest{RefreshToken: pair.RefreshToken}))
	requireEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)

	// Logout with new access token returns explicit data:null.
	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/logout", refreshed.AccessToken, mustJSON(t, RefreshRequest{RefreshToken: refreshed.RefreshToken}))
	env = requireEnvelope(t, w, http.StatusOK, response.CodeOK)
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode logout body: %v", err)
	}
	if data, present := raw["data"]; !present || data != nil {
		t.Errorf("logout data = %v (present=%v), want explicit null", data, present)
	}

	// Revoked refresh token fails.
	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/refresh", "", mustJSON(t, RefreshRequest{RefreshToken: refreshed.RefreshToken}))
	requireEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
}

func TestUserAPI_AuthMatrix(t *testing.T) {
	t.Parallel()
	r, f := newUserTestRouter(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	t.Run("missing token", func(t *testing.T) {
		w := doRequest(t, r, http.MethodGet, "/api/v1/users/me", "", nil)
		requireEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	})
	t.Run("wrong scheme", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
		req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		requireEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	})
	t.Run("invalid token", func(t *testing.T) {
		w := doRequest(t, r, http.MethodGet, "/api/v1/users/me", "garbage.token.value", nil)
		requireEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	})
	t.Run("expired token uses 40102", func(t *testing.T) {
		f.now = f.now.Add(31 * time.Minute)
		w := doRequest(t, r, http.MethodGet, "/api/v1/users/me", pair.AccessToken, nil)
		requireEnvelope(t, w, http.StatusUnauthorized, response.CodeTokenExpired)
		f.now = f.now.Add(-31 * time.Minute)
	})
	t.Run("disabled account uses 40301", func(t *testing.T) {
		f.repo.setStatus(pair.User.ID, StatusDisabled)
		defer f.repo.setStatus(pair.User.ID, StatusActive)
		w := doRequest(t, r, http.MethodGet, "/api/v1/users/me", pair.AccessToken, nil)
		requireEnvelope(t, w, http.StatusForbidden, response.CodeForbidden)
	})
	t.Run("bearer scheme is case-insensitive", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
		req.Header.Set("Authorization", "bearer "+pair.AccessToken)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		requireEnvelope(t, w, http.StatusOK, response.CodeOK)
	})
}

func TestUserAPI_Errors(t *testing.T) {
	t.Parallel()
	r, _ := newUserTestRouter(t)

	tests := []struct {
		name       string
		method     string
		path       string
		token      string
		body       string
		wantStatus int
		wantCode   int
	}{
		{name: "register malformed json", method: http.MethodPost, path: "/api/v1/auth/register", body: `{bad`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "register empty body", method: http.MethodPost, path: "/api/v1/auth/register", body: ``, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "register invalid username", method: http.MethodPost, path: "/api/v1/auth/register", body: `{"username":"ab","password":"secret123"}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "register invalid password", method: http.MethodPost, path: "/api/v1/auth/register", body: `{"username":"alice","password":"short"}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "login malformed json", method: http.MethodPost, path: "/api/v1/auth/login", body: `not-json`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "refresh missing token", method: http.MethodPost, path: "/api/v1/auth/refresh", body: `{}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "refresh invalid token", method: http.MethodPost, path: "/api/v1/auth/refresh", body: `{"refreshToken":"nope"}`, wantStatus: 401, wantCode: response.CodeUnauthenticated},
		{name: "logout without auth", method: http.MethodPost, path: "/api/v1/auth/logout", body: `{"refreshToken":"x"}`, wantStatus: 401, wantCode: response.CodeUnauthenticated},
		{name: "wechat login deferred", method: http.MethodPost, path: "/api/v1/auth/wechat/login", body: `{"code":"abc"}`, wantStatus: 503, wantCode: response.CodeDependencyUnavailable},
		{name: "update me without auth", method: http.MethodPatch, path: "/api/v1/users/me", body: `{"nickname":"x"}`, wantStatus: 401, wantCode: response.CodeUnauthenticated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body []byte
			if tt.body != "" {
				body = []byte(tt.body)
			}
			w := doRequest(t, r, tt.method, tt.path, tt.token, body)
			requireEnvelope(t, w, tt.wantStatus, tt.wantCode)
		})
	}
}

func TestUserAPI_DuplicateRegisterAndRateLimit(t *testing.T) {
	t.Parallel()
	r, _ := newUserTestRouter(t)

	w := doRequest(t, r, http.MethodPost, "/api/v1/auth/register", "", []byte(`{"username":"alice","password":"secret123"}`))
	requireEnvelope(t, w, http.StatusCreated, response.CodeOK)

	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/register", "", []byte(`{"username":"alice","password":"secret123"}`))
	requireEnvelope(t, w, http.StatusConflict, response.CodeConflict)

	for i := 0; i < 5; i++ {
		w = doRequest(t, r, http.MethodPost, "/api/v1/auth/login", "", []byte(`{"username":"alice","password":"wrong-pass"}`))
		requireEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	}
	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/login", "", []byte(`{"username":"alice","password":"secret123"}`))
	requireEnvelope(t, w, http.StatusTooManyRequests, response.CodeRateLimited)
}

func TestUserAPI_LogoutAndPatchErrors(t *testing.T) {
	t.Parallel()
	r, f := newUserTestRouter(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	w := doRequest(t, r, http.MethodPost, "/api/v1/auth/logout", pair.AccessToken, []byte(`{}`))
	requireEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)

	w = doRequest(t, r, http.MethodPost, "/api/v1/auth/logout", pair.AccessToken, []byte(`{bad`))
	requireEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)

	w = doRequest(t, r, http.MethodPatch, "/api/v1/users/me", pair.AccessToken, []byte(`{"nickname":""}`))
	requireEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)

	w = doRequest(t, r, http.MethodPatch, "/api/v1/users/me", pair.AccessToken, []byte(`{bad`))
	requireEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
}

func TestUserAPI_RequestIDHeaderEchoed(t *testing.T) {
	t.Parallel()
	r, _ := newUserTestRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	req.Header.Set("X-Request-ID", "trace-abc-123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Header().Get("X-Request-ID"); got != "trace-abc-123" {
		t.Errorf("X-Request-ID = %q", got)
	}
	env := decodeEnvelope(t, w)
	if env.RequestID != "trace-abc-123" {
		t.Errorf("envelope requestId = %q", env.RequestID)
	}
	if !strings.Contains(w.Body.String(), `"requestId":"trace-abc-123"`) {
		t.Errorf("body = %s", w.Body.String())
	}
}
