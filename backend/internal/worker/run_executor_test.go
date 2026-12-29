package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/nodes"
	"github.com/zhian9/FlowPilot/backend/internal/engine/scheduler"
	"github.com/zhian9/FlowPilot/backend/internal/module/execution"
)

// ---- fake store ----

type fakeStore struct {
	mu       sync.Mutex
	runs     map[int64]*execution.WorkflowRun
	nodes    map[int64][]*execution.NodeRun
	logs     map[int64][]*execution.RunLog
	nextNode int64
	nextLog  int64
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		runs:  make(map[int64]*execution.WorkflowRun),
		nodes: make(map[int64][]*execution.NodeRun),
		logs:  make(map[int64][]*execution.RunLog),
	}
}

func cloneRun(r *execution.WorkflowRun) *execution.WorkflowRun {
	cp := *r
	cp.DefinitionSnapshot = append(execution.JSONBlob(nil), r.DefinitionSnapshot...)
	cp.Input = append(execution.JSONBlob(nil), r.Input...)
	cp.Output = append(execution.JSONBlob(nil), r.Output...)
	if r.WorkflowVersionID != nil {
		v := *r.WorkflowVersionID
		cp.WorkflowVersionID = &v
	}
	if r.ErrorCode != nil {
		v := *r.ErrorCode
		cp.ErrorCode = &v
	}
	if r.ErrorMessage != nil {
		v := *r.ErrorMessage
		cp.ErrorMessage = &v
	}
	if r.StartedAt != nil {
		v := *r.StartedAt
		cp.StartedAt = &v
	}
	if r.FinishedAt != nil {
		v := *r.FinishedAt
		cp.FinishedAt = &v
	}
	if r.CancelRequestedAt != nil {
		v := *r.CancelRequestedAt
		cp.CancelRequestedAt = &v
	}
	if r.DurationMs != nil {
		v := *r.DurationMs
		cp.DurationMs = &v
	}
	return &cp
}

func cloneNodeRun(n *execution.NodeRun) *execution.NodeRun {
	cp := *n
	cp.Input = append(execution.JSONBlob(nil), n.Input...)
	cp.Output = append(execution.JSONBlob(nil), n.Output...)
	if n.ErrorCode != nil {
		v := *n.ErrorCode
		cp.ErrorCode = &v
	}
	if n.ErrorMessage != nil {
		v := *n.ErrorMessage
		cp.ErrorMessage = &v
	}
	if n.StartedAt != nil {
		v := *n.StartedAt
		cp.StartedAt = &v
	}
	if n.FinishedAt != nil {
		v := *n.FinishedAt
		cp.FinishedAt = &v
	}
	if n.DurationMs != nil {
		v := *n.DurationMs
		cp.DurationMs = &v
	}
	return &cp
}

func (s *fakeStore) FindRun(_ context.Context, id int64) (*execution.WorkflowRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return nil, execution.ErrNotFound
	}
	return cloneRun(r), nil
}

func (s *fakeStore) MarkRunRunning(_ context.Context, runID int64, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok || r.Status != "pending" {
		return false, nil
	}
	r.Status = "running"
	if r.StartedAt == nil {
		t := now
		r.StartedAt = &t
	}
	r.UpdatedAt = now
	return true, nil
}

func (s *fakeStore) MarkPendingRunCanceled(_ context.Context, runID int64, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok || r.Status != "pending" {
		return false, nil
	}
	r.Status = "canceled"
	code := "RUN_CANCELED"
	msg := "运行已取消"
	r.ErrorCode = &code
	r.ErrorMessage = &msg
	t := now
	r.FinishedAt = &t
	r.UpdatedAt = now
	return true, nil
}

func (s *fakeStore) EnsureNodeRuns(_ context.Context, runID int64, seeds []execution.NodeSeed, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := make(map[string]*execution.NodeRun)
	for _, n := range s.nodes[runID] {
		existing[n.NodeID] = n
	}
	for _, seed := range seeds {
		if _, ok := existing[seed.NodeID]; ok {
			continue
		}
		s.nextNode++
		nr := &execution.NodeRun{
			ID:        s.nextNode,
			RunID:     runID,
			NodeID:    seed.NodeID,
			NodeType:  seed.NodeType,
			NodeName:  seed.NodeName,
			Status:    "pending",
			Attempt:   0,
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.nodes[runID] = append(s.nodes[runID], nr)
		existing[seed.NodeID] = nr
	}
	for _, n := range s.nodes[runID] {
		if n.Status == "running" {
			n.Status = "pending"
			n.Attempt = 0
			n.Input = nil
			n.Output = nil
			n.OutputTruncated = false
			n.ErrorCode = nil
			n.ErrorMessage = nil
			n.StartedAt = nil
			n.FinishedAt = nil
			n.DurationMs = nil
			n.UpdatedAt = now
		}
	}
	return nil
}

func (s *fakeStore) ListNodeRuns(_ context.Context, runID int64) ([]execution.NodeRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]execution.NodeRun, 0, len(s.nodes[runID]))
	for _, n := range s.nodes[runID] {
		out = append(out, *cloneNodeRun(n))
	}
	return out, nil
}

func (s *fakeStore) findNodeLocked(runID int64, nodeID string) *execution.NodeRun {
	for _, n := range s.nodes[runID] {
		if n.NodeID == nodeID {
			return n
		}
	}
	return nil
}

func (s *fakeStore) NodeRunStarted(_ context.Context, runID int64, ev execution.NodeRunStart) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.findNodeLocked(runID, ev.NodeID)
	if n == nil {
		s.nextNode++
		n = &execution.NodeRun{ID: s.nextNode, RunID: runID, NodeID: ev.NodeID, CreatedAt: ev.At}
		s.nodes[runID] = append(s.nodes[runID], n)
	}
	n.NodeType = ev.NodeType
	n.NodeName = ev.NodeName
	n.Status = "running"
	n.Attempt = ev.Attempt
	n.StartedAt = ev.StartedAt
	n.FinishedAt = nil
	n.DurationMs = nil
	n.ErrorCode = nil
	n.ErrorMessage = nil
	n.UpdatedAt = ev.At
	return n.ID, nil
}

func (s *fakeStore) NodeRunFinished(_ context.Context, runID int64, ev execution.NodeRunFinish) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.findNodeLocked(runID, ev.NodeID)
	if n == nil {
		s.nextNode++
		n = &execution.NodeRun{ID: s.nextNode, RunID: runID, NodeID: ev.NodeID, CreatedAt: ev.At}
		s.nodes[runID] = append(s.nodes[runID], n)
	}
	n.NodeType = ev.NodeType
	n.NodeName = ev.NodeName
	n.Status = ev.Status
	n.Attempt = ev.Attempt
	n.Input = append(execution.JSONBlob(nil), ev.Input...)
	n.Output = append(execution.JSONBlob(nil), ev.Output...)
	n.OutputTruncated = ev.OutputTruncated
	n.ErrorCode = ev.ErrorCode
	n.ErrorMessage = ev.ErrorMessage
	n.StartedAt = ev.StartedAt
	n.FinishedAt = ev.FinishedAt
	n.DurationMs = ev.DurationMs
	n.UpdatedAt = ev.At
	return nil
}

func (s *fakeStore) FinalizeRun(_ context.Context, runID int64, finish execution.RunFinish) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok || r.Status != "running" {
		return false, nil
	}
	r.Status = finish.Status
	r.Output = append(execution.JSONBlob(nil), finish.Output...)
	r.ErrorCode = finish.ErrorCode
	r.ErrorMessage = finish.ErrorMessage
	r.FinishedAt = &finish.FinishedAt
	d := finish.DurationMs
	r.DurationMs = &d
	r.UpdatedAt = finish.FinishedAt
	return true, nil
}

func (s *fakeStore) CountLogs(_ context.Context, runID int64) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int64(len(s.logs[runID])), nil
}

func (s *fakeStore) AppendLog(_ context.Context, log *execution.RunLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextLog++
	log.ID = s.nextLog
	s.logs[log.RunID] = append(s.logs[log.RunID], &execution.RunLog{
		ID: log.ID, RunID: log.RunID, NodeRunID: log.NodeRunID, NodeID: log.NodeID,
		Level: log.Level, Message: log.Message, Fields: append(execution.JSONBlob(nil), log.Fields...), CreatedAt: log.CreatedAt,
	})
	return nil
}

func (s *fakeStore) IsCancelRequested(_ context.Context, runID int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok {
		return false, execution.ErrNotFound
	}
	return r.CancelRequestedAt != nil, nil
}

func (s *fakeStore) ListOrphanPendingRuns(_ context.Context, cutoff time.Time, limit int) ([]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []int64
	for id, r := range s.runs {
		if r.Status == "pending" && r.CreatedAt.Before(cutoff) {
			ids = append(ids, id)
		}
	}
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

// test helpers

func (s *fakeStore) seedRun(run *execution.WorkflowRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[run.ID] = cloneRun(run)
}

func (s *fakeStore) seedNode(runID int64, n *execution.NodeRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n.ID == 0 {
		s.nextNode++
		n.ID = s.nextNode
	}
	s.nodes[runID] = append(s.nodes[runID], n)
}

func (s *fakeStore) getRun(id int64) *execution.WorkflowRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRun(s.runs[id])
}

func (s *fakeStore) getNodes(runID int64) map[string]*execution.NodeRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]*execution.NodeRun)
	for _, n := range s.nodes[runID] {
		out[n.NodeID] = cloneNodeRun(n)
	}
	return out
}

func (s *fakeStore) getLogs(runID int64) []*execution.RunLog {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*execution.RunLog, 0, len(s.logs[runID]))
	for _, l := range s.logs[runID] {
		cp := *l
		out = append(out, &cp)
	}
	return out
}

type testExec struct {
	nodeType string
	calls    int
	mu       sync.Mutex
	fn       func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error)
}

func (e *testExec) Type() string                  { return e.nodeType }
func (e *testExec) DefaultTimeout() time.Duration { return 5 * time.Second }
func (e *testExec) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return nil
}
func (e *testExec) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	e.mu.Lock()
	e.calls++
	e.mu.Unlock()
	return e.fn(ctx, req)
}
func (e *testExec) callCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

func testDefinition(t *testing.T) []byte {
	t.Helper()
	raw := map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "start_1", "type": "start", "config": map[string]any{
				"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true}},
			}},
			map[string]any{"id": "llm_1", "type": "llm", "config": map[string]any{
				"modelConfigId": 1, "userPrompt": "{{ start_1.q }}",
			}},
			map[string]any{"id": "end_1", "type": "end", "config": map[string]any{
				"outputs": []any{map[string]any{"name": "result", "value": "{{ llm_1.text }}"}},
			}},
		},
		"edges": []any{
			map[string]any{"id": "e1", "source": "start_1", "sourceHandle": "out", "target": "llm_1", "targetHandle": "in"},
			map[string]any{"id": "e2", "source": "llm_1", "sourceHandle": "out", "target": "end_1", "targetHandle": "in"},
		},
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

type fakeOwnerResolver struct {
	ownerID int64
	found   bool
}

func (f *fakeOwnerResolver) WorkflowOwnerID(context.Context, int64) (int64, bool, error) {
	return f.ownerID, f.found, nil
}

type workerFixture struct {
	worker *Worker
	store  *fakeStore
	mr     *miniredis.Miniredis
	rdb    *goredis.Client
	events *execution.EventBus
	llm    *testExec
}

func newWorkerFixture(t *testing.T, startFn func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error)) *workerFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	events := execution.NewEventBus(rdb, log)
	store := newFakeStore()

	if startFn == nil {
		startFn = func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			return nodes.NewStart().Execute(ctx, req)
		}
	}
	startExec := &testExec{nodeType: definition.NodeTypeStart, fn: startFn}
	llmExec := &testExec{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		req.Log("info", "llm called", map[string]any{"prompt": "hi"})
		return engine.NodeResult{Input: map[string]any{"prompt": "hi"}, Output: map[string]any{"text": "L"}}, nil
	}}
	reg := engine.NewRegistry()
	reg.MustRegister(startExec)
	reg.MustRegister(llmExec)
	reg.MustRegister(nodes.NewEnd())
	reg.MustRegister(nodes.NewCondition())

	w := New(Config{
		Workers:            1,
		RunParallelism:     2,
		RunTimeout:         5 * time.Second,
		LeaseTTL:           time.Second,
		LeaseRenewInterval: 50 * time.Millisecond,
		AutoClaimInterval:  50 * time.Millisecond,
		AutoClaimMinIdle:   60 * time.Millisecond,
		OrphanScanInterval: 30 * time.Millisecond,
		OrphanThreshold:    20 * time.Millisecond,
		BlockTimeout:       20 * time.Millisecond,
	}, store, &fakeOwnerResolver{ownerID: 1, found: true}, rdb, reg, events, log)
	return &workerFixture{worker: w, store: store, mr: mr, rdb: rdb, events: events, llm: llmExec}
}

func newPendingRun(t *testing.T, id int64) *execution.WorkflowRun {
	t.Helper()
	now := time.Now().UTC()
	return &execution.WorkflowRun{
		ID:                 id,
		WorkflowID:         10,
		RunMode:            "debug",
		TriggerSource:      "web_debug",
		TriggeredBy:        7,
		DefinitionSnapshot: execution.JSONBlob(testDefinition(t)),
		Status:             "pending",
		Input:              execution.JSONBlob(`{"q":"hi"}`),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
}

func TestWorkerProcessRunPendingToSucceeded(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, nil)
	f.store.seedRun(newPendingRun(t, 100))

	if err := f.worker.processRun(context.Background(), 100); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	run := f.store.getRun(100)
	if run.Status != "succeeded" || string(run.Output) != `{"result":"L"}` {
		t.Fatalf("run = %+v (output %s)", run, run.Output)
	}
	if run.StartedAt == nil || run.FinishedAt == nil || run.DurationMs == nil {
		t.Errorf("run times = %+v", run)
	}
	nodesMap := f.store.getNodes(100)
	for _, id := range []string{"start_1", "llm_1", "end_1"} {
		nr := nodesMap[id]
		if nr == nil {
			t.Fatalf("missing node_run %s", id)
		}
		if nr.Status != "succeeded" || nr.Attempt != 1 {
			t.Errorf("node %s = %+v, want succeeded attempt 1", id, nr)
		}
		if nr.StartedAt == nil || nr.FinishedAt == nil || nr.DurationMs == nil {
			t.Errorf("node %s times missing: %+v", id, nr)
		}
	}
	if nodesMap["llm_1"].Input == nil || nodesMap["llm_1"].Output == nil {
		t.Errorf("llm node input/output not persisted: %+v", nodesMap["llm_1"])
	}
	if nodesMap["end_1"].OutputTruncated {
		t.Error("end_1 outputTruncated = true")
	}
	logs := f.store.getLogs(100)
	var llmLog *execution.RunLog
	byMessage := make(map[string]*execution.RunLog, len(logs))
	for _, l := range logs {
		byMessage[l.Message] = l
		if l.Message == "llm called" {
			llmLog = l
		}
	}
	if llmLog == nil || llmLog.Level != "info" || llmLog.NodeID != "llm_1" {
		t.Errorf("logs = %+v, want llm called entry for llm_1", logs)
	} else if llmLog.NodeRunID == nil || *llmLog.NodeRunID != nodesMap["llm_1"].ID {
		t.Errorf("log nodeRunID = %v, want %d", llmLog.NodeRunID, nodesMap["llm_1"].ID)
	}
	for _, msg := range []string{"运行开始", "开始 开始执行", "开始 执行完成", "大语言模型 开始执行", "大语言模型 执行完成", "结束 开始执行", "结束 执行完成", "运行结束：succeeded"} {
		if byMessage[msg] == nil {
			t.Errorf("missing log %q in %+v", msg, logs)
		}
	}
	runStart := byMessage["运行开始"]
	if runStart == nil || runStart.Level != "info" || runStart.NodeID != "" || runStart.NodeRunID != nil {
		t.Errorf("run start log = %+v", runStart)
	} else {
		var fields map[string]any
		if err := json.Unmarshal(runStart.Fields, &fields); err != nil {
			t.Errorf("decode run start fields: %v", err)
		} else if fields["workflowId"] != float64(10) || fields["mode"] != "debug" || fields["triggerSource"] != "web_debug" {
			t.Errorf("run start fields = %v", fields)
		}
	}
	runFinish := byMessage["运行结束：succeeded"]
	if runFinish == nil || runFinish.Level != "info" || runFinish.NodeID != "" || runFinish.NodeRunID != nil {
		t.Errorf("run finish log = %+v", runFinish)
	} else {
		var fields map[string]any
		if err := json.Unmarshal(runFinish.Fields, &fields); err != nil {
			t.Errorf("decode run finish fields: %v", err)
		} else if fields["status"] != "succeeded" || fields["durationMs"] == nil {
			t.Errorf("run finish fields = %v", fields)
		}
	}
	for nodeName, nodeID := range map[string]string{"开始": "start_1", "大语言模型": "llm_1", "结束": "end_1"} {
		for _, suffix := range []string{" 开始执行", " 执行完成"} {
			entry := byMessage[nodeName+suffix]
			if entry == nil {
				t.Errorf("missing lifecycle log %q", nodeName+suffix)
				continue
			}
			if entry.NodeID != nodeID || entry.NodeRunID == nil || *entry.NodeRunID != nodesMap[nodeID].ID {
				t.Errorf("lifecycle log %q = %+v, want nodeID %s nodeRunID %d", nodeName+suffix, entry, nodeID, nodesMap[nodeID].ID)
			}
		}
	}
	if _, err := f.rdb.Get(context.Background(), leaseKey(100)).Result(); !errors.Is(err, goredis.Nil) {
		t.Errorf("lease not released after run: err = %v", err)
	}
}

func TestWorkerProcessRunSkipsSucceededNodesOnRecovery(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		t.Error("start node must not execute again during recovery")
		return engine.NodeResult{}, errors.New("start rerun")
	})
	now := time.Now().UTC()
	startAt := now.Add(-time.Minute)
	finishAt := now.Add(-30 * time.Second)
	dur := int64(1000)
	run := newPendingRun(t, 200)
	run.Status = "running"
	run.StartedAt = &startAt
	f.store.seedRun(run)
	f.store.seedNode(200, &execution.NodeRun{
		ID: 1, RunID: 200, NodeID: "start_1", NodeType: "start", NodeName: "start_1",
		Status: "succeeded", Attempt: 1, Input: execution.JSONBlob(`{"q":"hi"}`), Output: execution.JSONBlob(`{"q":"hi"}`),
		StartedAt: &startAt, FinishedAt: &finishAt, DurationMs: &dur,
	})
	f.store.seedNode(200, &execution.NodeRun{
		ID: 2, RunID: 200, NodeID: "llm_1", NodeType: "llm", NodeName: "llm_1",
		Status: "running", Attempt: 2, StartedAt: &startAt,
	})
	f.store.seedNode(200, &execution.NodeRun{
		ID: 3, RunID: 200, NodeID: "end_1", NodeType: "end", NodeName: "end_1", Status: "pending", Attempt: 0,
	})

	if err := f.worker.processRun(context.Background(), 200); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	if got := f.llm.callCount(); got != 1 {
		t.Errorf("llm calls = %d, want 1", got)
	}
	final := f.store.getRun(200)
	if final.Status != "succeeded" || string(final.Output) != `{"result":"L"}` {
		t.Fatalf("final run = %+v (output %s)", final, final.Output)
	}
	nodesMap := f.store.getNodes(200)
	start := nodesMap["start_1"]
	if start.Status != "succeeded" || start.Attempt != 1 || start.ID != 1 {
		t.Errorf("succeeded start node was modified: %+v", start)
	}
	llm := nodesMap["llm_1"]
	if llm.Status != "succeeded" || llm.Attempt != 1 || llm.ID != 2 {
		t.Errorf("recovered llm node = %+v, want succeeded attempt 1 reusing row 2", llm)
	}
	if nodesMap["end_1"].Status != "succeeded" {
		t.Errorf("end_1 = %+v", nodesMap["end_1"])
	}
}

func TestWorkerCancelPendingRunBeforeClaim(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		t.Error("start must not execute for a canceled pending run")
		return engine.NodeResult{}, nil
	})
	run := newPendingRun(t, 300)
	cancelAt := time.Now().UTC()
	run.CancelRequestedAt = &cancelAt
	f.store.seedRun(run)

	if err := f.worker.processRun(context.Background(), 300); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	final := f.store.getRun(300)
	if final.Status != "canceled" || final.ErrorCode == nil || *final.ErrorCode != engine.CodeRunCanceled {
		t.Fatalf("run = %+v, want canceled RUN_CANCELED", final)
	}
	if final.FinishedAt == nil {
		t.Error("FinishedAt is nil")
	}
	if nodes := f.store.getNodes(300); len(nodes) != 0 {
		t.Errorf("node runs created for canceled pending run: %v", nodes)
	}
	logs := f.store.getLogs(300)
	var finishLog *execution.RunLog
	for _, l := range logs {
		if l.Message == "运行结束：canceled（RUN_CANCELED）" {
			finishLog = l
		}
	}
	if finishLog == nil || finishLog.Level != "info" || finishLog.NodeID != "" || finishLog.NodeRunID != nil {
		t.Fatalf("logs = %+v, want run finish log for pending cancellation", logs)
	}
	var fields map[string]any
	if err := json.Unmarshal(finishLog.Fields, &fields); err != nil {
		t.Fatalf("decode finish log fields: %v", err)
	}
	if fields["status"] != "canceled" || fields["errorCode"] != engine.CodeRunCanceled {
		t.Errorf("finish log fields = %v", fields)
	}
}

func TestWorkerInvalidDefinitionWritesRunLogs(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		t.Error("node must not execute for an invalid definition snapshot")
		return engine.NodeResult{}, nil
	})
	run := newPendingRun(t, 350)
	run.DefinitionSnapshot = execution.JSONBlob(`{not-json`)
	f.store.seedRun(run)

	if err := f.worker.processRun(context.Background(), 350); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	final := f.store.getRun(350)
	if final.Status != "failed" || final.ErrorCode == nil || *final.ErrorCode != engine.CodeInternalError {
		t.Fatalf("run = %+v, want failed INTERNAL_ERROR", final)
	}
	logs := f.store.getLogs(350)
	messages := make(map[string]bool, len(logs))
	for _, l := range logs {
		messages[l.Message] = true
	}
	if !messages["运行开始"] {
		t.Errorf("logs = %+v, want 运行开始", logs)
	}
	if !messages["运行结束：failed（INTERNAL_ERROR）"] {
		t.Errorf("logs = %+v, want 运行结束：failed（INTERNAL_ERROR）", logs)
	}
}

func TestWorkerCancelRunningRunViaControlChannel(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	var once sync.Once
	f := newWorkerFixture(t, nil)
	// Replace the llm executor with one that blocks until canceled.
	f.worker.registry = func() *engine.Registry {
		reg := engine.NewRegistry()
		reg.MustRegister(&testExec{nodeType: definition.NodeTypeStart, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			return nodes.NewStart().Execute(ctx, req)
		}})
		reg.MustRegister(&testExec{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			once.Do(func() { close(started) })
			<-ctx.Done()
			return engine.NodeResult{}, ctx.Err()
		}})
		reg.MustRegister(nodes.NewEnd())
		return reg
	}()
	f.store.seedRun(newPendingRun(t, 400))

	done := make(chan error, 1)
	go func() {
		done <- f.worker.processRun(context.Background(), 400)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("llm node did not start")
	}
	if err := f.rdb.Publish(context.Background(), execution.RunControlChannel(400), `{"action":"cancel"}`).Err(); err != nil {
		t.Fatalf("publish cancel: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("processRun() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("processRun did not stop after cancel control message")
	}
	final := f.store.getRun(400)
	if final.Status != "canceled" || final.ErrorCode == nil || *final.ErrorCode != engine.CodeRunCanceled {
		t.Fatalf("run = %+v, want canceled", final)
	}
	nodesMap := f.store.getNodes(400)
	if nodesMap["llm_1"].Status != "canceled" {
		t.Errorf("llm_1 = %+v, want canceled", nodesMap["llm_1"])
	}
	if nodesMap["end_1"].Status != "pending" {
		t.Errorf("end_1 = %+v, want pending", nodesMap["end_1"])
	}
	logs := f.store.getLogs(400)
	byMessage := make(map[string]*execution.RunLog, len(logs))
	for _, l := range logs {
		byMessage[l.Message] = l
	}
	if byMessage["运行开始"] == nil || byMessage["大语言模型 已取消"] == nil ||
		byMessage["运行结束：canceled（RUN_CANCELED）"] == nil {
		t.Errorf("logs = %+v, want run start, node cancel and run finish entries", logs)
	}
}

func TestWorkerLeaseHeldSkips(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		t.Error("run must not execute while lease is held")
		return engine.NodeResult{}, nil
	})
	f.store.seedRun(newPendingRun(t, 500))
	if err := f.rdb.Set(context.Background(), leaseKey(500), "other-worker", time.Minute).Err(); err != nil {
		t.Fatalf("set lease: %v", err)
	}
	err := f.worker.processRun(context.Background(), 500)
	if !errors.Is(err, errLeaseHeld) {
		t.Fatalf("processRun() error = %v, want errLeaseHeld", err)
	}
	if run := f.store.getRun(500); run.Status != "pending" {
		t.Errorf("run status = %s, want pending", run.Status)
	}
}

func TestWorkerTerminalRunIsSkipped(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		t.Error("terminal run must not execute")
		return engine.NodeResult{}, nil
	})
	run := newPendingRun(t, 600)
	run.Status = "succeeded"
	f.store.seedRun(run)
	if err := f.worker.processRun(context.Background(), 600); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	if got := f.store.getRun(600).Status; got != "succeeded" {
		t.Errorf("status = %s, want unchanged succeeded", got)
	}
}

func TestWorkerRetryAndFailurePersistence(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, nil)
	attempts := 0
	f.worker.registry = func() *engine.Registry {
		reg := engine.NewRegistry()
		reg.MustRegister(&testExec{nodeType: definition.NodeTypeStart, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			return nodes.NewStart().Execute(ctx, req)
		}})
		reg.MustRegister(&testExec{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			attempts++
			return engine.NodeResult{Input: map[string]any{"attempt": attempts}}, engine.NewNodeError(engine.CodeLLMCallFailed, "boom", false, nil)
		}})
		reg.MustRegister(nodes.NewEnd())
		return reg
	}()
	f.store.seedRun(newPendingRun(t, 700))
	if err := f.worker.processRun(context.Background(), 700); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	run := f.store.getRun(700)
	if run.Status != "failed" || run.ErrorCode == nil || *run.ErrorCode != engine.CodeLLMCallFailed {
		t.Fatalf("run = %+v", run)
	}
	if run.ErrorMessage == nil || *run.ErrorMessage != "节点「大语言模型」执行失败：boom" {
		t.Errorf("errorMessage = %v", run.ErrorMessage)
	}
	llm := f.store.getNodes(700)["llm_1"]
	if llm.Status != "failed" || llm.Attempt != 1 || llm.ErrorCode == nil || *llm.ErrorCode != engine.CodeLLMCallFailed {
		t.Errorf("llm node run = %+v", llm)
	}
	if llm.Input == nil {
		t.Error("failed node input not persisted")
	}
	if f.store.getNodes(700)["end_1"].Status != "pending" {
		t.Errorf("end_1 should remain pending: %+v", f.store.getNodes(700)["end_1"])
	}
}

func TestWorkerTruncatesLargeNodeOutput(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, nil)
	big := make([]byte, 70*1024)
	for i := range big {
		big[i] = 'a'
	}
	f.worker.registry = func() *engine.Registry {
		reg := engine.NewRegistry()
		reg.MustRegister(&testExec{nodeType: definition.NodeTypeStart, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			return nodes.NewStart().Execute(ctx, req)
		}})
		reg.MustRegister(&testExec{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			return engine.NodeResult{Output: map[string]any{"text": string(big)}}, nil
		}})
		reg.MustRegister(nodes.NewEnd())
		return reg
	}()
	f.store.seedRun(newPendingRun(t, 800))
	if err := f.worker.processRun(context.Background(), 800); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	llm := f.store.getNodes(800)["llm_1"]
	if !llm.OutputTruncated {
		t.Error("llm_1 outputTruncated = false, want true")
	}
	var stored map[string]any
	if err := json.Unmarshal(llm.Output, &stored); err != nil {
		t.Fatalf("unmarshal stored output: %v", err)
	}
	if stored["truncated"] != true {
		t.Errorf("stored output = %v", stored)
	}
	if preview, _ := stored["preview"].(string); len(preview) == 0 || len(preview) > engine.TruncatedPreviewBytes {
		t.Errorf("preview length = %d", len(preview))
	}
}

func TestWorkerLogLimit2000(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, nil)
	writer := &runLogWriter{store: f.store, events: f.events, runID: 900, count: 2000, log: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	writer.WriteLog(context.Background(), schedulerLogEntry("ignored"))
	writer.WriteLog(context.Background(), schedulerLogEntry("ignored2"))
	logs := f.store.getLogs(900)
	if len(logs) != 1 {
		t.Fatalf("logs = %d, want exactly 1 dropped warning", len(logs))
	}
	if logs[0].Level != "warn" || logs[0].Message == "" {
		t.Errorf("dropped warning log = %+v", logs[0])
	}
	var fields map[string]any
	if err := json.Unmarshal(logs[0].Fields, &fields); err != nil || fields["dropped"] != true {
		t.Errorf("dropped log fields = %s (err %v)", logs[0].Fields, err)
	}
}

func schedulerLogEntry(msg string) scheduler.LogEntry {
	return scheduler.LogEntry{NodeID: "n", Level: "info", Message: msg, At: time.Now().UTC()}
}

func waitForRunStatus(t *testing.T, store *fakeStore, runID int64, status string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if store.getRun(runID).Status == status {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("run %d did not reach status %s (currently %s)", runID, status, store.getRun(runID).Status)
}

func TestWorkerStartConsumesStreamAndOrphanScan(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, nil)
	f.store.seedRun(newPendingRun(t, 1000))
	old := newPendingRun(t, 1001)
	old.CreatedAt = time.Now().UTC().Add(-time.Hour)
	f.store.seedRun(old)

	// Run 1000 is delivered through the stream; run 1001 is never XADDed and
	// must be picked up by the orphan scanner.
	if err := f.rdb.XAdd(context.Background(), &goredis.XAddArgs{
		Stream: execution.RunsStream,
		Values: map[string]any{"runId": "1000"},
	}).Err(); err != nil {
		t.Fatalf("xadd: %v", err)
	}
	ctx := context.Background()
	if err := f.worker.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForRunStatus(t, f.store, 1000, "succeeded", 3*time.Second)
	waitForRunStatus(t, f.store, 1001, "succeeded", 3*time.Second)

	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.worker.Stop(stopCtx); err != nil {
		t.Errorf("Stop() error = %v", err)
	}
}

func TestWorkerXAUTOCLAIMRecovery(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, nil)
	f.store.seedRun(newPendingRun(t, 1100))

	ctx := context.Background()
	if err := f.rdb.XGroupCreateMkStream(ctx, execution.RunsStream, execution.EngineGroup, "0").Err(); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := f.rdb.XAdd(ctx, &goredis.XAddArgs{
		Stream: execution.RunsStream,
		Values: map[string]any{"runId": "1100"},
	}).Err(); err != nil {
		t.Fatalf("xadd: %v", err)
	}
	// A dead consumer reads the message without acking it.
	read, err := f.rdb.XReadGroup(ctx, &goredis.XReadGroupArgs{
		Group:    execution.EngineGroup,
		Consumer: "dead-consumer",
		Streams:  []string{execution.RunsStream, ">"},
		Count:    1,
		Block:    -1,
	}).Result()
	if err != nil || len(read) == 0 || len(read[0].Messages) != 1 {
		t.Fatalf("dead consumer XReadGroup = %v, %v", read, err)
	}
	time.Sleep(40 * time.Millisecond) // exceed AutoClaimMinIdle

	if err := f.worker.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForRunStatus(t, f.store, 1100, "succeeded", 3*time.Second)
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.worker.Stop(stopCtx); err != nil {
		t.Errorf("Stop() error = %v", err)
	}
}

func TestWorkerPassesTriggeredByToExecutor(t *testing.T) {
	t.Parallel()
	var got atomic.Int64
	got.Store(-1)
	f := newWorkerFixture(t, func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		got.Store(req.TriggeredBy)
		return nodes.NewStart().Execute(ctx, req)
	})
	f.store.seedRun(newPendingRun(t, 150))
	if err := f.worker.processRun(context.Background(), 150); err != nil {
		t.Fatalf("processRun() error = %v", err)
	}
	if got.Load() != 7 {
		t.Errorf("NodeRequest.TriggeredBy = %d, want 7", got.Load())
	}
}
