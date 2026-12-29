package workflow

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type wfTestEnvelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	RequestID string          `json:"requestId"`
}

func newWFTestRouter(t *testing.T) (*gin.Engine, *workflowFixture) {
	t.Helper()
	f := newWorkflowFixture(t)
	h := NewHandler(f.svc)
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.AccessLog(log), middleware.Recovery(log))

	// Stand-in for user.AuthMiddleware; the real middleware is tested in module/user.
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

func wfRequest(t *testing.T, h http.Handler, method, path string, userID int64, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID > 0 {
		req.Header.Set("X-Test-User", strconv.FormatInt(userID, 10))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func wfJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func requireWFEnvelope(t *testing.T, w *httptest.ResponseRecorder, wantStatus, wantCode int) wfTestEnvelope {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body %s)", w.Code, wantStatus, w.Body.String())
	}
	var env wfTestEnvelope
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

var wfISOTime = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

func decodeMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode object %q: %v", raw, err)
	}
	return out
}

func TestWorkflowAPI_FullFlow(t *testing.T) {
	t.Parallel()
	r, _ := newWFTestRouter(t)

	// Create.
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"我的工作流","description":"描述"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	created := decodeMap(t, env.Data)
	if created["name"] != "我的工作流" || created["description"] != "描述" || created["status"] != "draft" || created["draftRevision"] != float64(1) {
		t.Errorf("created = %v", created)
	}
	if pv, present := created["publishedVersion"]; !present || pv != nil {
		t.Errorf("publishedVersion = %v (present=%v), want explicit null", pv, present)
	}
	if _, ok := created["inputSchema"].([]any); !ok {
		t.Errorf("inputSchema = %v, want array", created["inputSchema"])
	}
	if ts, _ := created["createdAt"].(string); !wfISOTime.MatchString(ts) {
		t.Errorf("createdAt = %q, want ISO8601 ms", ts)
	}
	id := int64(created["id"].(float64))
	idPath := "/api/v1/workflows/" + strconv.FormatInt(id, 10)

	// List.
	w = wfRequest(t, r, http.MethodGet, "/api/v1/workflows", 1, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	list := decodeMap(t, env.Data)
	if list["total"] != float64(1) || list["page"] != float64(1) || list["pageSize"] != float64(20) {
		t.Errorf("list = %v", list)
	}
	items, ok := list["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("items = %v", list["items"])
	}
	item := items[0].(map[string]any)
	if _, present := item["inputSchema"]; present {
		t.Error("list item should not include inputSchema")
	}

	// Get.
	w = wfRequest(t, r, http.MethodGet, idPath, 1, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	got := decodeMap(t, env.Data)
	if schema, ok := got["inputSchema"].([]any); !ok || len(schema) != 1 {
		t.Errorf("inputSchema = %v", got["inputSchema"])
	}

	// Patch.
	w = wfRequest(t, r, http.MethodPatch, idPath, 1, []byte(`{"name":"改名","description":"新描述"}`))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	patched := decodeMap(t, env.Data)
	if patched["name"] != "改名" || patched["description"] != "新描述" || patched["draftRevision"] != float64(1) {
		t.Errorf("patched = %v", patched)
	}

	// Get draft.
	w = wfRequest(t, r, http.MethodGet, idPath+"/draft", 1, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	draft := decodeMap(t, env.Data)
	if draft["revision"] != float64(1) {
		t.Errorf("draft revision = %v", draft["revision"])
	}
	if _, ok := draft["definition"].(map[string]any); !ok {
		t.Errorf("draft definition = %v", draft["definition"])
	}

	// Save draft with matching revision.
	newDef := minimalCustomDef(t, "{{ start_1.q }}")
	w = wfRequest(t, r, http.MethodPut, idPath+"/draft", 1, wfJSON(t, map[string]any{"definition": json.RawMessage(newDef), "revision": 1}))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	saved := decodeMap(t, env.Data)
	validation := saved["validation"].(map[string]any)
	if saved["revision"] != float64(2) || validation["valid"] != true {
		t.Errorf("saved = %v", saved)
	}
	if errs, ok := validation["errors"].([]any); !ok || len(errs) != 0 {
		t.Errorf("validation.errors = %v, want []", validation["errors"])
	}

	// Stale revision -> 40902.
	w = wfRequest(t, r, http.MethodPut, idPath+"/draft", 1, wfJSON(t, map[string]any{"definition": json.RawMessage(newDef), "revision": 1}))
	requireWFEnvelope(t, w, http.StatusConflict, response.CodeRevisionConflict)

	// Structural invalid draft -> 40002 with data.errors.
	w = wfRequest(t, r, http.MethodPut, idPath+"/draft", 1, wfJSON(t, map[string]any{
		"definition": json.RawMessage(`{"schemaVersion":2,"nodes":[],"edges":[]}`), "revision": 2,
	}))
	env = requireWFEnvelope(t, w, http.StatusBadRequest, response.CodeWorkflowInvalid)
	errData := decodeMap(t, env.Data)
	if errs, ok := errData["errors"].([]any); !ok || len(errs) == 0 {
		t.Errorf("error data = %v, want errors array", errData)
	}

	// Validate endpoint: business invalid definition still HTTP 200.
	w = wfRequest(t, r, http.MethodPost, idPath+"/validate", 1, wfJSON(t, map[string]any{"definition": json.RawMessage(defMissingEnd(t))}))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	valRes := decodeMap(t, env.Data)
	if valRes["valid"] != false {
		t.Errorf("validate result = %v", valRes)
	}
	errs, _ := valRes["errors"].([]any)
	if len(errs) == 0 || !containsErrorCode(errs, "MISSING_END") {
		t.Errorf("validate errors = %v, want MISSING_END", errs)
	}

	// Publish.
	w = wfRequest(t, r, http.MethodPost, idPath+"/publish", 1, []byte(`{"changelog":"首次发布"}`))
	env = requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	pub := decodeMap(t, env.Data)
	if pub["version"] != float64(1) || pub["versionId"] != float64(1) {
		t.Errorf("publish = %v", pub)
	}
	if ts, _ := pub["publishedAt"].(string); !wfISOTime.MatchString(ts) {
		t.Errorf("publishedAt = %q", ts)
	}

	// Detail now published with publishedVersion 1.
	w = wfRequest(t, r, http.MethodGet, idPath, 1, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	detail := decodeMap(t, env.Data)
	if detail["status"] != "published" || detail["publishedVersion"] != float64(1) {
		t.Errorf("detail = %v", detail)
	}

	// Versions.
	w = wfRequest(t, r, http.MethodGet, idPath+"/versions", 1, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	var versions []map[string]any
	if err := json.Unmarshal(env.Data, &versions); err != nil || len(versions) != 1 {
		t.Fatalf("versions = %v, err = %v", versions, err)
	}
	if versions[0]["version"] != float64(1) || versions[0]["changelog"] != "首次发布" || versions[0]["createdBy"] != float64(1) {
		t.Errorf("version[0] = %v", versions[0])
	}

	w = wfRequest(t, r, http.MethodGet, idPath+"/versions/1", 1, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	v1 := decodeMap(t, env.Data)
	if _, ok := v1["definition"].(map[string]any); !ok || v1["version"] != float64(1) {
		t.Errorf("version detail = %v", v1)
	}

	// Duplicate.
	w = wfRequest(t, r, http.MethodPost, idPath+"/duplicate", 1, nil)
	env = requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	dup := decodeMap(t, env.Data)
	if dup["name"] != "改名 副本" || dup["id"] == created["id"] || dup["draftRevision"] != float64(1) {
		t.Errorf("duplicate = %v", dup)
	}

	// Offline.
	w = wfRequest(t, r, http.MethodPost, idPath+"/offline", 1, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	offline := decodeMap(t, env.Data)
	if offline["status"] != "draft" || offline["publishedVersion"] != nil {
		t.Errorf("offline = %v", offline)
	}
	w = wfRequest(t, r, http.MethodPost, idPath+"/offline", 1, nil)
	requireWFEnvelope(t, w, http.StatusConflict, response.CodeConflict)

	// Delete -> explicit data:null.
	w = wfRequest(t, r, http.MethodDelete, idPath, 1, nil)
	requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode delete body: %v", err)
	}
	if data, present := raw["data"]; !present || data != nil {
		t.Errorf("delete data = %v (present=%v), want explicit null", data, present)
	}
	w = wfRequest(t, r, http.MethodGet, idPath, 1, nil)
	requireWFEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
}

func containsErrorCode(errs []any, code string) bool {
	for _, e := range errs {
		if m, ok := e.(map[string]any); ok && m["code"] == code {
			return true
		}
	}
	return false
}

func TestWorkflowAPI_ResourceValidation(t *testing.T) {
	t.Parallel()
	r, _ := newWFTestRouter(t)
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"wf"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	id := int64(decodeMap(t, env.Data)["id"].(float64))
	idPath := "/api/v1/workflows/" + strconv.FormatInt(id, 10)

	// modelConfigId 1 exists for the fixture user.
	w = wfRequest(t, r, http.MethodPost, idPath+"/validate", 1, wfJSON(t, map[string]any{"definition": json.RawMessage(defWithLLM(t, 1))}))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	if decodeMap(t, env.Data)["valid"] != true {
		t.Errorf("validate llm 1 = %s", env.Data)
	}

	// modelConfigId 99 does not exist -> valid=false with MODEL_CONFIG_NOT_FOUND.
	w = wfRequest(t, r, http.MethodPost, idPath+"/validate", 1, wfJSON(t, map[string]any{"definition": json.RawMessage(defWithLLM(t, 99))}))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	res := decodeMap(t, env.Data)
	errs, _ := res["errors"].([]any)
	if res["valid"] != false || !containsErrorCode(errs, "MODEL_CONFIG_NOT_FOUND") {
		t.Errorf("validate llm 99 = %v", res)
	}

	// knowledgeBaseId 2 exists in the fixture provider; 99 does not.
	w = wfRequest(t, r, http.MethodPost, idPath+"/validate", 1, wfJSON(t, map[string]any{"definition": json.RawMessage(defWithKB(t, 2))}))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	if decodeMap(t, env.Data)["valid"] != true {
		t.Errorf("validate kb 2 = %s", env.Data)
	}
	w = wfRequest(t, r, http.MethodPost, idPath+"/validate", 1, wfJSON(t, map[string]any{"definition": json.RawMessage(defWithKB(t, 99))}))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	res = decodeMap(t, env.Data)
	errs, _ = res["errors"].([]any)
	if res["valid"] != false || !containsErrorCode(errs, "KNOWLEDGE_BASE_NOT_FOUND") {
		t.Errorf("validate kb 99 = %v", res)
	}
}

func TestWorkflowAPI_PublishErrors(t *testing.T) {
	t.Parallel()
	r, _ := newWFTestRouter(t)
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"wf"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	id := int64(decodeMap(t, env.Data)["id"].(float64))
	idPath := "/api/v1/workflows/" + strconv.FormatInt(id, 10)

	// Save a structurally valid but business-invalid draft.
	w = wfRequest(t, r, http.MethodPut, idPath+"/draft", 1, wfJSON(t, map[string]any{
		"definition": json.RawMessage(defMissingEnd(t)), "revision": 1,
	}))
	requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)

	// Publish rejects the saved draft with 40002.
	w = wfRequest(t, r, http.MethodPost, idPath+"/publish", 1, []byte(`{}`))
	env = requireWFEnvelope(t, w, http.StatusBadRequest, response.CodeWorkflowInvalid)
	errData := decodeMap(t, env.Data)
	errs, _ := errData["errors"].([]any)
	if !containsErrorCode(errs, "MISSING_END") {
		t.Errorf("publish errors = %v, want MISSING_END", errs)
	}

	// Malformed body and oversize changelog -> 40001.
	w = wfRequest(t, r, http.MethodPost, idPath+"/publish", 1, []byte(`{bad`))
	requireWFEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	w = wfRequest(t, r, http.MethodPost, idPath+"/publish", 1, wfJSON(t, map[string]any{"changelog": strings.Repeat("a", 501)}))
	requireWFEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)

	// Empty body is allowed for publish (on a valid workflow).
	w = wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"valid"}`))
	env = requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	validID := int64(decodeMap(t, env.Data)["id"].(float64))
	w = wfRequest(t, r, http.MethodPost, "/api/v1/workflows/"+strconv.FormatInt(validID, 10)+"/publish", 1, nil)
	env = requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	if decodeMap(t, env.Data)["version"] != float64(1) {
		t.Errorf("publish empty body = %s", env.Data)
	}
}

func TestWorkflowAPI_AuthAndOwnership(t *testing.T) {
	t.Parallel()
	r, _ := newWFTestRouter(t)
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"mine"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	id := int64(decodeMap(t, env.Data)["id"].(float64))
	idPath := "/api/v1/workflows/" + strconv.FormatInt(id, 10)

	// Unauthenticated requests all return 401/40101.
	endpoints := []struct {
		method string
		path   string
		body   []byte
	}{
		{http.MethodGet, "/api/v1/workflows", nil},
		{http.MethodPost, "/api/v1/workflows", []byte(`{"name":"x"}`)},
		{http.MethodGet, idPath, nil},
		{http.MethodPatch, idPath, []byte(`{"name":"x"}`)},
		{http.MethodDelete, idPath, nil},
		{http.MethodGet, idPath + "/draft", nil},
		{http.MethodPut, idPath + "/draft", []byte(`{"definition":{},"revision":1}`)},
		{http.MethodPost, idPath + "/validate", []byte(`{"definition":{}}`)},
		{http.MethodPost, idPath + "/publish", nil},
		{http.MethodPost, idPath + "/offline", nil},
		{http.MethodGet, idPath + "/versions", nil},
		{http.MethodGet, idPath + "/versions/1", nil},
		{http.MethodPost, idPath + "/duplicate", nil},
	}
	for _, ep := range endpoints {
		w := wfRequest(t, r, ep.method, ep.path, 0, ep.body)
		requireWFEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	}

	// Another user gets 404/40401 for every workflow-scoped route.
	user2 := []struct {
		method string
		path   string
		body   []byte
	}{
		{http.MethodGet, idPath, nil},
		{http.MethodPatch, idPath, []byte(`{"name":"hacked"}`)},
		{http.MethodDelete, idPath, nil},
		{http.MethodGet, idPath + "/draft", nil},
		{http.MethodPut, idPath + "/draft", wfJSON(t, map[string]any{"definition": json.RawMessage(minimalCustomDef(t, "x")), "revision": 1})},
		{http.MethodPost, idPath + "/validate", wfJSON(t, map[string]any{"definition": json.RawMessage(minimalCustomDef(t, "x"))})},
		{http.MethodPost, idPath + "/publish", nil},
		{http.MethodPost, idPath + "/offline", nil},
		{http.MethodGet, idPath + "/versions", nil},
		{http.MethodGet, idPath + "/versions/1", nil},
		{http.MethodPost, idPath + "/duplicate", nil},
	}
	for _, ep := range user2 {
		w := wfRequest(t, r, ep.method, ep.path, 2, ep.body)
		requireWFEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	}

	// User 2's list is an empty array, not an error.
	w = wfRequest(t, r, http.MethodGet, "/api/v1/workflows", 2, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	page := decodeMap(t, env.Data)
	if page["total"] != float64(0) {
		t.Errorf("user2 total = %v", page["total"])
	}
	if items, ok := page["items"].([]any); !ok || len(items) != 0 {
		t.Errorf("user2 items = %v, want []", page["items"])
	}
}

func TestWorkflowAPI_RequestErrors(t *testing.T) {
	t.Parallel()
	r, _ := newWFTestRouter(t)
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"wf"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	id := int64(decodeMap(t, env.Data)["id"].(float64))
	idPath := "/api/v1/workflows/" + strconv.FormatInt(id, 10)

	tests := []struct {
		name       string
		method     string
		path       string
		userID     int64
		body       []byte
		wantStatus int
		wantCode   int
	}{
		{name: "create malformed json", method: http.MethodPost, path: "/api/v1/workflows", userID: 1, body: []byte(`{bad`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "create empty name", method: http.MethodPost, path: "/api/v1/workflows", userID: 1, body: []byte(`{"name":""}`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "create long description", method: http.MethodPost, path: "/api/v1/workflows", userID: 1, body: wfJSON(t, map[string]any{"name": "x", "description": strings.Repeat("a", 501)}), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "create invalid definition", method: http.MethodPost, path: "/api/v1/workflows", userID: 1, body: []byte(`{"name":"x","definition":{"schemaVersion":9}}`), wantStatus: 400, wantCode: response.CodeWorkflowInvalid},
		{name: "list bad page", method: http.MethodGet, path: "/api/v1/workflows?page=0", userID: 1, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "list non numeric page", method: http.MethodGet, path: "/api/v1/workflows?page=abc", userID: 1, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "list bad pageSize", method: http.MethodGet, path: "/api/v1/workflows?pageSize=101", userID: 1, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "list bad status", method: http.MethodGet, path: "/api/v1/workflows?status=archived", userID: 1, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "list long keyword", method: http.MethodGet, path: "/api/v1/workflows?keyword=" + strings.Repeat("k", 101), userID: 1, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "patch malformed", method: http.MethodPatch, path: idPath, userID: 1, body: []byte(`{bad`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "patch empty name", method: http.MethodPatch, path: idPath, userID: 1, body: []byte(`{"name":""}`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "get invalid id", method: http.MethodGet, path: "/api/v1/workflows/abc", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "get zero id", method: http.MethodGet, path: "/api/v1/workflows/0", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "delete missing", method: http.MethodDelete, path: "/api/v1/workflows/999", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "draft malformed", method: http.MethodPut, path: idPath + "/draft", userID: 1, body: []byte(`{bad`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "draft missing definition", method: http.MethodPut, path: idPath + "/draft", userID: 1, body: []byte(`{"revision":1}`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "draft null definition", method: http.MethodPut, path: idPath + "/draft", userID: 1, body: []byte(`{"definition":null,"revision":1}`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "draft missing revision", method: http.MethodPut, path: idPath + "/draft", userID: 1, body: wfJSON(t, map[string]any{"definition": json.RawMessage(minimalCustomDef(t, "x"))}), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "draft invalid structure", method: http.MethodPut, path: idPath + "/draft", userID: 1, body: wfJSON(t, map[string]any{"definition": json.RawMessage(`{"schemaVersion":2,"nodes":[],"edges":[]}`), "revision": 1}), wantStatus: 400, wantCode: response.CodeWorkflowInvalid},
		{name: "validate malformed", method: http.MethodPost, path: idPath + "/validate", userID: 1, body: []byte(`{bad`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "validate missing definition", method: http.MethodPost, path: idPath + "/validate", userID: 1, body: []byte(`{}`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "validate null definition", method: http.MethodPost, path: idPath + "/validate", userID: 1, body: []byte(`{"definition":null}`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "publish malformed", method: http.MethodPost, path: idPath + "/publish", userID: 1, body: []byte(`{bad`), wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "version non numeric", method: http.MethodGet, path: idPath + "/versions/abc", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "version zero", method: http.MethodGet, path: idPath + "/versions/0", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "version missing", method: http.MethodGet, path: idPath + "/versions/99", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "duplicate missing", method: http.MethodPost, path: "/api/v1/workflows/999/duplicate", userID: 1, wantStatus: 404, wantCode: response.CodeNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := wfRequest(t, r, tt.method, tt.path, tt.userID, tt.body)
			requireWFEnvelope(t, w, tt.wantStatus, tt.wantCode)
		})
	}
}

func TestWorkflowAPI_DraftBusinessInvalidResponse(t *testing.T) {
	t.Parallel()
	r, _ := newWFTestRouter(t)
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"wf"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	id := int64(decodeMap(t, env.Data)["id"].(float64))
	idPath := "/api/v1/workflows/" + strconv.FormatInt(id, 10)

	w = wfRequest(t, r, http.MethodPut, idPath+"/draft", 1, wfJSON(t, map[string]any{
		"definition": json.RawMessage(defMissingEnd(t)), "revision": 1,
	}))
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	saved := decodeMap(t, env.Data)
	val := saved["validation"].(map[string]any)
	if val["valid"] != false {
		t.Errorf("validation = %v, want false", val)
	}
	errs, _ := val["errors"].([]any)
	if !containsErrorCode(errs, "MISSING_END") {
		t.Errorf("errors = %v, want MISSING_END", errs)
	}
}

func TestWorkflowAPI_RequestID(t *testing.T) {
	t.Parallel()
	r, _ := newWFTestRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows", nil)
	req.Header.Set("X-Request-ID", "wf-trace-1")
	req.Header.Set("X-Test-User", "1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Header().Get("X-Request-ID"); got != "wf-trace-1" {
		t.Errorf("X-Request-ID = %q", got)
	}
	env := requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	if env.RequestID != "wf-trace-1" {
		t.Errorf("envelope requestId = %q", env.RequestID)
	}
}
