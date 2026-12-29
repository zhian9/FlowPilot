package workflow

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

func TestWorkflowAPI_PublishedWorkflows(t *testing.T) {
	t.Parallel()
	r, f := newWFTestRouter(t)
	f.svc.users = &fakeUserDirectory{nicknames: map[int64]string{1: "Alice"}}

	// Create + publish a workflow for user 1.
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"售后问答","description":"描述"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	id := int64(decodeMap(t, env.Data)["id"].(float64))
	idPath := "/api/v1/workflows/" + strconv.FormatInt(id, 10)
	w = wfRequest(t, r, http.MethodPost, idPath+"/publish", 1, nil)
	requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)

	// A draft workflow for user 1 is not listed.
	w = wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"草稿"}`))
	requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)

	// List published workflows (visible to any logged-in user).
	w = wfRequest(t, r, http.MethodGet, "/api/v1/published-workflows?keyword=售后", 2, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	raw := string(env.Data)
	if strings.Contains(raw, `"definition"`) || strings.Contains(raw, `"nodes"`) || strings.Contains(raw, `"systemPrompt"`) {
		t.Errorf("published response leaks definition: %s", raw)
	}
	page := decodeMap(t, env.Data)
	if page["total"] != float64(1) {
		t.Fatalf("page = %v", page)
	}
	items := page["items"].([]any)
	item := items[0].(map[string]any)
	if item["name"] != "售后问答" || item["ownerNickname"] != "Alice" || item["publishedVersion"] != float64(1) || item["description"] != "描述" {
		t.Errorf("item = %v", item)
	}
	if _, ok := item["inputs"].([]any); !ok {
		t.Errorf("inputs = %v", item["inputs"])
	}
	if ts, _ := item["publishedAt"].(string); !wfISOTime.MatchString(ts) {
		t.Errorf("publishedAt = %q", ts)
	}

	// Detail.
	pubPath := "/api/v1/published-workflows/" + strconv.FormatInt(id, 10)
	w = wfRequest(t, r, http.MethodGet, pubPath, 2, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	detail := decodeMap(t, env.Data)
	if detail["id"] != float64(id) || detail["ownerNickname"] != "Alice" {
		t.Errorf("detail = %v", detail)
	}
	inputs := detail["inputs"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("inputs = %v", inputs)
	}
	input := inputs[0].(map[string]any)
	if input["name"] != "query" || input["type"] != "string" || input["required"] != true {
		t.Errorf("input = %v", input)
	}
	if _, leaked := detail["definition"]; leaked {
		t.Error("published detail leaks definition")
	}

	// Draft workflow detail -> 404.
	w = wfRequest(t, r, http.MethodGet, "/api/v1/published-workflows/999", 2, nil)
	requireWFEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)

	// Validation and auth.
	w = wfRequest(t, r, http.MethodGet, "/api/v1/published-workflows?page=0", 2, nil)
	requireWFEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	w = wfRequest(t, r, http.MethodGet, "/api/v1/published-workflows?keyword="+strings.Repeat("k", 101), 2, nil)
	requireWFEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	w = wfRequest(t, r, http.MethodGet, "/api/v1/published-workflows", 0, nil)
	requireWFEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	w = wfRequest(t, r, http.MethodGet, "/api/v1/published-workflows/abc", 2, nil)
	requireWFEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)

	// After offline the workflow disappears from published endpoints.
	w = wfRequest(t, r, http.MethodPost, idPath+"/offline", 1, nil)
	requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	w = wfRequest(t, r, http.MethodGet, "/api/v1/published-workflows", 2, nil)
	env = requireWFEnvelope(t, w, http.StatusOK, response.CodeOK)
	if decodeMap(t, env.Data)["total"] != float64(0) {
		// The second workflow ("草稿") was never published, so total must be 0.
		rawBody := string(env.Data)
		t.Errorf("published total after offline = %s", rawBody)
	}
}

func TestWorkflowAPI_PublishedJSONShape(t *testing.T) {
	t.Parallel()
	r, f := newWFTestRouter(t)
	f.svc.users = &fakeUserDirectory{nicknames: map[int64]string{1: "Alice"}}
	w := wfRequest(t, r, http.MethodPost, "/api/v1/workflows", 1, []byte(`{"name":"wf"}`))
	env := requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)
	id := int64(decodeMap(t, env.Data)["id"].(float64))
	w = wfRequest(t, r, http.MethodPost, "/api/v1/workflows/"+strconv.FormatInt(id, 10)+"/publish", 1, nil)
	requireWFEnvelope(t, w, http.StatusCreated, response.CodeOK)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/published-workflows/"+strconv.FormatInt(id, 10), nil)
	req.Header.Set("X-Test-User", "1")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	data := body["data"].(map[string]any)
	for _, field := range []string{"id", "name", "description", "ownerNickname", "publishedVersion", "publishedAt", "inputs"} {
		if _, ok := data[field]; !ok {
			t.Errorf("published workflow missing field %q: %v", field, data)
		}
	}
}
