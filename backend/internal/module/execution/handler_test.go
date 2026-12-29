package execution

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	goredis "github.com/redis/go-redis/v9"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type execTestEnvelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	RequestID string          `json:"requestId"`
}

func newExecTestRouter(t *testing.T, heartbeat time.Duration) (*gin.Engine, *execFixture, *goredis.Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	f := newExecFixture(t)
	h := NewHandler(f.svc, rdb)
	if heartbeat > 0 {
		h.heartbeat = heartbeat
	}
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.AccessLog(log), middleware.Recovery(log))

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
	return r, f, rdb, mr
}

func execRequest(t *testing.T, h http.Handler, method, path string, userID int64, body []byte) *httptest.ResponseRecorder {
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

func requireExecEnvelope(t *testing.T, w *httptest.ResponseRecorder, wantStatus, wantCode int) execTestEnvelope {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body %s)", w.Code, wantStatus, w.Body.String())
	}
	var env execTestEnvelope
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

func decodeExecMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode object %q: %v", raw, err)
	}
	return out
}

func TestExecutionAPI_CreateRun(t *testing.T) {
	t.Parallel()
	r, f, _, _ := newExecTestRouter(t, 0)
	f.setWorkflow(draftSource(t, 10, 1))

	w := execRequest(t, r, http.MethodPost, "/api/v1/workflows/10/runs", 1, []byte(`{"mode":"debug","input":{"q":"hi"}}`))
	env := requireExecEnvelope(t, w, http.StatusAccepted, response.CodeOK)
	data := decodeExecMap(t, env.Data)
	if data["id"] != float64(1) || data["workflowId"] != float64(10) || data["runMode"] != "debug" || data["status"] != "pending" {
		t.Errorf("created = %v", data)
	}
	if ts, _ := data["createdAt"].(string); !strings.HasSuffix(ts, "Z") {
		t.Errorf("createdAt = %q", ts)
	}
	if len(f.queue.enqueued) != 1 {
		t.Errorf("enqueued = %v", f.queue.enqueued)
	}

	// Body/input validation errors.
	cases := []struct {
		name       string
		userID     int64
		body       string
		wantStatus int
		wantCode   int
	}{
		{name: "malformed json", userID: 1, body: `{bad`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "empty body", userID: 1, body: ``, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "invalid mode", userID: 1, body: `{"mode":"x","input":{}}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "missing input", userID: 1, body: `{"mode":"debug"}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "missing required input", userID: 1, body: `{"mode":"debug","input":{}}`, wantStatus: 400, wantCode: response.CodeValidationFailed},
		{name: "non-owner debug", userID: 2, body: `{"mode":"debug","input":{"q":"x"}}`, wantStatus: 404, wantCode: response.CodeNotFound},
		{name: "missing workflow", userID: 1, body: `{"mode":"debug","input":{"q":"x"}}`, wantStatus: 404, wantCode: response.CodeNotFound},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			path := "/api/v1/workflows/10/runs"
			if tt.name == "missing workflow" {
				path = "/api/v1/workflows/99/runs"
			}
			w := execRequest(t, r, http.MethodPost, path, tt.userID, []byte(tt.body))
			requireExecEnvelope(t, w, tt.wantStatus, tt.wantCode)
		})
	}

	// Validation error returns 40002 with data.errors.
	f.wfs.valErrs = []definition.ValidationError{definition.NewValidationError(definition.CodeUnknownNodeType, "x", "", "nodes[1]", "bad type")}
	w = execRequest(t, r, http.MethodPost, "/api/v1/workflows/10/runs", 1, []byte(`{"mode":"debug","input":{"q":"hi"}}`))
	env = requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeWorkflowInvalid)
	errData := decodeExecMap(t, env.Data)
	if errs, ok := errData["errors"].([]any); !ok || len(errs) != 1 {
		t.Errorf("error data = %v", errData)
	}

	// Unauthenticated.
	w = execRequest(t, r, http.MethodPost, "/api/v1/workflows/10/runs", 0, []byte(`{"mode":"debug","input":{"q":"hi"}}`))
	requireExecEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
}

func TestExecutionAPI_ListDetailLogsCancel(t *testing.T) {
	t.Parallel()
	r, f, _, _ := newExecTestRouter(t, 0)
	f.setWorkflow(draftSource(t, 10, 1))
	f.wfs.names[10] = "工作流十"
	started := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	finished := started.Add(2 * time.Second)
	dur := int64(2000)
	f.repo.seedRun(&WorkflowRun{
		ID: 1, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1,
		Status: "succeeded", Input: JSONBlob(`{"q":"hi"}`), Output: JSONBlob(`{"result":"hi"}`),
		StartedAt: &started, FinishedAt: &finished, DurationMs: &dur, CreatedAt: started, UpdatedAt: finished,
	})
	f.repo.seedRun(&WorkflowRun{
		ID: 2, WorkflowID: 10, RunMode: "published", TriggerSource: "web_published", TriggeredBy: 2,
		Status: "pending", Input: JSONBlob(`{"q":"yo"}`), CreatedAt: started, UpdatedAt: started,
	})
	f.repo.addNodeRun(1, NodeRun{ID: 1, RunID: 1, NodeID: "start_1", NodeType: "start", NodeName: "开始", Status: "succeeded", Attempt: 1,
		Input: JSONBlob(`{"q":"hi"}`), Output: JSONBlob(`{"q":"hi"}`), StartedAt: &started, FinishedAt: &started, DurationMs: &dur})
	for i := 0; i < 3; i++ {
		f.repo.addLog(1, RunLog{NodeID: "start_1", Level: "info", Message: "log line", CreatedAt: started})
	}

	// List runs.
	w := execRequest(t, r, http.MethodGet, "/api/v1/runs", 1, nil)
	env := requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	page := decodeExecMap(t, env.Data)
	if page["total"] != float64(2) || page["page"] != float64(1) || page["pageSize"] != float64(20) {
		t.Errorf("page = %v", page)
	}
	items := page["items"].([]any)
	first := items[0].(map[string]any)
	if first["workflowName"] != "工作流十" {
		t.Errorf("workflowName = %v", first["workflowName"])
	}
	if _, hasInput := first["input"]; hasInput {
		t.Error("list item must not include input")
	}
	if _, hasNodes := first["nodeRuns"]; hasNodes {
		t.Error("list item must not include nodeRuns")
	}
	if pv, present := first["errorCode"]; !present || pv != nil {
		t.Errorf("errorCode = %v (present=%v), want explicit null", pv, present)
	}

	// List filters and validation.
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs?scope=mine&status=succeeded&workflowId=10", 1, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	if decodeExecMap(t, env.Data)["total"] != float64(1) {
		t.Errorf("filtered page = %s", env.Data)
	}
	for _, q := range []string{"workflowId=abc", "workflowId=0", "status=weird", "scope=team", "page=0", "page=abc", "pageSize=101"} {
		w = execRequest(t, r, http.MethodGet, "/api/v1/runs?"+q, 1, nil)
		requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	}

	// Detail.
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1", 1, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	detail := decodeExecMap(t, env.Data)
	if detail["id"] != float64(1) || detail["workflowName"] != "工作流十" || detail["input"].(map[string]any)["q"] != "hi" {
		t.Errorf("detail = %v", detail)
	}
	if detail["output"].(map[string]any)["result"] != "hi" {
		t.Errorf("output = %v", detail["output"])
	}
	if wv, present := detail["workflowVersionId"]; !present || wv != nil {
		t.Errorf("workflowVersionId = %v (present=%v), want null", wv, present)
	}
	nodeRuns := detail["nodeRuns"].([]any)
	if len(nodeRuns) != 1 || nodeRuns[0].(map[string]any)["nodeId"] != "start_1" {
		t.Errorf("nodeRuns = %v", nodeRuns)
	}
	// Invisible to user 3; invalid id.
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1", 3, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/abc", 1, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)

	// Logs.
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/logs?afterId=1&limit=1", 1, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	logs := decodeExecMap(t, env.Data)
	if logs["hasMore"] != true || logs["lastId"] != float64(2) {
		t.Errorf("logs = %v", logs)
	}
	logItems := logs["items"].([]any)
	if len(logItems) != 1 || logItems[0].(map[string]any)["id"] != float64(2) {
		t.Errorf("log items = %v", logItems)
	}
	for _, q := range []string{"afterId=-1", "afterId=abc", "limit=0", "limit=501", "limit=abc"} {
		w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/logs?"+q, 1, nil)
		requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	}
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/logs", 3, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)

	// Cancel pending run 2 by its triggerer user 2.
	w = execRequest(t, r, http.MethodPost, "/api/v1/runs/2/cancel", 2, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	cancelRes := decodeExecMap(t, env.Data)
	if cancelRes["id"] != float64(2) || cancelRes["status"] != "pending" || cancelRes["cancelRequested"] != true {
		t.Errorf("cancel = %v", cancelRes)
	}
	if len(f.queue.cancels) != 1 || f.queue.cancels[0] != 2 {
		t.Errorf("cancel publishes = %v", f.queue.cancels)
	}
	// Workflow owner (user 1) cannot cancel user 2's run -> 404.
	w = execRequest(t, r, http.MethodPost, "/api/v1/runs/2/cancel", 1, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	// Terminal run -> 409.
	w = execRequest(t, r, http.MethodPost, "/api/v1/runs/1/cancel", 1, nil)
	requireExecEnvelope(t, w, http.StatusConflict, response.CodeConflict)
	// Unauthenticated.
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs", 0, nil)
	requireExecEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
}

// ---- SSE tests ----

type sseMessage struct {
	ID    string
	Event string
	Data  string
}

func readSSEMessage(t *testing.T, r *bufio.Reader) (sseMessage, error) {
	t.Helper()
	var msg sseMessage
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return msg, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if msg.Event == "" && msg.Data == "" && msg.ID == "" {
				continue // comment / heartbeat block
			}
			return msg, nil
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "id: "):
			msg.ID = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			msg.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			msg.Data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func openSSE(t *testing.T, serverURL string, runID, userID int64) (*http.Response, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL+"/api/v1/runs/"+strconv.FormatInt(runID, 10)+"/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("NewRequest: %v", err)
	}
	if userID > 0 {
		req.Header.Set("X-Test-User", strconv.FormatInt(userID, 10))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("GET events: %v", err)
	}
	return resp, cancel
}

func TestExecutionSSE_StreamsSnapshotEventsAndClosesOnFinished(t *testing.T) {
	t.Parallel()
	r, f, rdb, _ := newExecTestRouter(t, 50*time.Millisecond)
	f.setWorkflow(draftSource(t, 10, 1))
	f.wfs.names[10] = "工作流十"
	started := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	f.repo.seedRun(&WorkflowRun{
		ID: 1, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1,
		Status: "running", Input: JSONBlob(`{"q":"hi"}`), StartedAt: &started, CreatedAt: started, UpdatedAt: started,
	})
	f.repo.addNodeRun(1, NodeRun{ID: 1, RunID: 1, NodeID: "start_1", NodeType: "start", NodeName: "开始", Status: "running", Attempt: 1, StartedAt: &started})

	server := httptest.NewServer(r)
	defer server.Close()

	resp, cancel := openSSE(t, server.URL, 1, 1)
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q", ct)
	}
	if resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Errorf("X-Accel-Buffering = %q", resp.Header.Get("X-Accel-Buffering"))
	}
	reader := bufio.NewReader(resp.Body)

	snap, err := readSSEMessage(t, reader)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if snap.Event != EventRunSnapshot || snap.ID != "0" {
		t.Errorf("snapshot event/id = %q/%q", snap.Event, snap.ID)
	}
	var snapData map[string]any
	if err := json.Unmarshal([]byte(snap.Data), &snapData); err != nil {
		t.Fatalf("snapshot data: %v", err)
	}
	if snapData["id"] != float64(1) || snapData["status"] != "running" || snapData["workflowName"] != "工作流十" {
		t.Errorf("snapshot data = %v", snapData)
	}
	if nodes, ok := snapData["nodeRuns"].([]any); !ok || len(nodes) != 1 {
		t.Errorf("snapshot nodeRuns = %v", snapData["nodeRuns"])
	}

	events := NewEventBus(rdb, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	ctx := context.Background()
	if _, err := events.Publish(ctx, 1, EventNodeStarted, NodeStartedEvent{RunID: 1, NodeID: "llm_1", NodeType: "llm", NodeName: "LLM", Attempt: 1, At: "2026-12-29T10:00:01.000Z"}); err != nil {
		t.Fatalf("publish node.started: %v", err)
	}
	if err := events.PublishWithID(ctx, 1, 555, EventRunLog, RunLogDTO{ID: 555, RunID: 1, NodeID: "llm_1", Level: "info", Message: "hello", CreatedAt: "2026-12-29T10:00:01.500Z"}); err != nil {
		t.Fatalf("publish run.log: %v", err)
	}
	if _, err := events.Publish(ctx, 1, EventRunFinished, RunFinishedEvent{RunID: 1, Status: "succeeded", DurationMs: 1234, FinishedAt: "2026-12-29T10:00:02.000Z"}); err != nil {
		t.Fatalf("publish run.finished: %v", err)
	}

	// Heartbeat may appear as comment lines which readSSEMessage skips.
	first, err := readSSEMessage(t, reader)
	if err != nil {
		t.Fatalf("read node.started: %v", err)
	}
	if first.Event != EventNodeStarted || first.ID != "1" || !strings.Contains(first.Data, `"nodeId":"llm_1"`) {
		t.Errorf("node.started = %+v", first)
	}
	second, err := readSSEMessage(t, reader)
	if err != nil {
		t.Fatalf("read run.log: %v", err)
	}
	if second.Event != EventRunLog || second.ID != "555" || !strings.Contains(second.Data, `"message":"hello"`) {
		t.Errorf("run.log = %+v", second)
	}
	third, err := readSSEMessage(t, reader)
	if err != nil {
		t.Fatalf("read run.finished: %v", err)
	}
	if third.Event != EventRunFinished || third.ID != "2" || !strings.Contains(third.Data, `"status":"succeeded"`) {
		t.Errorf("run.finished = %+v", third)
	}
	// After run.finished the server closes the stream.
	if _, err := reader.ReadString('\n'); err == nil {
		t.Error("expected stream to close after run.finished")
	}
}

func TestExecutionSSE_TerminalRunClosesAfterSnapshot(t *testing.T) {
	t.Parallel()
	r, f, _, _ := newExecTestRouter(t, 0)
	f.setWorkflow(draftSource(t, 10, 1))
	f.repo.seedRun(&WorkflowRun{
		ID: 2, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1,
		Status: "succeeded", Input: JSONBlob(`{}`), Output: JSONBlob(`{"result":"ok"}`),
		CreatedAt: f.now, UpdatedAt: f.now,
	})
	server := httptest.NewServer(r)
	defer server.Close()

	resp, cancel := openSSE(t, server.URL, 2, 1)
	defer cancel()
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	snap, err := readSSEMessage(t, reader)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if snap.Event != EventRunSnapshot || !strings.Contains(snap.Data, `"status":"succeeded"`) {
		t.Errorf("snapshot = %+v", snap)
	}
	rest, _ := io.ReadAll(reader)
	if len(bytes.TrimSpace(rest)) != 0 {
		t.Errorf("expected stream to close after terminal snapshot, got %q", rest)
	}
}

func TestExecutionSSE_Heartbeat(t *testing.T) {
	t.Parallel()
	r, f, _, _ := newExecTestRouter(t, 20*time.Millisecond)
	f.setWorkflow(draftSource(t, 10, 1))
	f.repo.seedRun(&WorkflowRun{
		ID: 3, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1,
		Status: "running", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now,
	})
	server := httptest.NewServer(r)
	defer server.Close()

	resp, cancel := openSSE(t, server.URL, 3, 1)
	defer cancel()
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	if _, err := readSSEMessage(t, reader); err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	// Wait for one comment heartbeat line.
	deadline := time.Now().Add(2 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read heartbeat: %v", err)
		}
		if strings.TrimSpace(line) == ": ping" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("did not receive heartbeat comment")
	}
}

func TestExecutionSSE_AuthAndVisibilityErrors(t *testing.T) {
	t.Parallel()
	r, f, _, _ := newExecTestRouter(t, 0)
	f.setWorkflow(draftSource(t, 10, 1))
	f.repo.seedRun(&WorkflowRun{
		ID: 4, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1,
		Status: "running", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now,
	})

	// Unauthorized: JSON envelope 401.
	w := execRequest(t, r, http.MethodGet, "/api/v1/runs/4/events", 0, nil)
	requireExecEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want JSON error response", ct)
	}
	// Invisible run: JSON envelope 404.
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/4/events", 3, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	// Client disconnect cleans up (handler returns quickly without leaking).
	server := httptest.NewServer(r)
	defer server.Close()
	resp, cancel := openSSE(t, server.URL, 4, 1)
	if _, err := readSSEMessage(t, bufio.NewReader(resp.Body)); err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	cancel()
	resp.Body.Close()
}
