package execution

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/module/workflow"
	"github.com/zhian9/FlowPilot/backend/internal/response"
)

// ---- fake repository ----

type fakeExecRepo struct {
	mu             sync.Mutex
	nextID         int64
	nextLogID      int64
	nextApprovalID int64
	runs           map[int64]*WorkflowRun
	nodeRuns       map[int64][]NodeRun
	logs           map[int64][]RunLog
	approvals      map[int64]*NodeApproval
	checklists     map[int64]map[string]*RunChecklistItem
}

func newFakeExecRepo() *fakeExecRepo {
	return &fakeExecRepo{
		runs:       make(map[int64]*WorkflowRun),
		nodeRuns:   make(map[int64][]NodeRun),
		logs:       make(map[int64][]RunLog),
		approvals:  make(map[int64]*NodeApproval),
		checklists: make(map[int64]map[string]*RunChecklistItem),
	}
}

func cloneExecRun(r *WorkflowRun) *WorkflowRun {
	cp := *r
	cp.DefinitionSnapshot = append(JSONBlob(nil), r.DefinitionSnapshot...)
	cp.Input = append(JSONBlob(nil), r.Input...)
	cp.Output = append(JSONBlob(nil), r.Output...)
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
	if r.CancelRequestedAt != nil {
		v := *r.CancelRequestedAt
		cp.CancelRequestedAt = &v
	}
	if r.StartedAt != nil {
		v := *r.StartedAt
		cp.StartedAt = &v
	}
	if r.FinishedAt != nil {
		v := *r.FinishedAt
		cp.FinishedAt = &v
	}
	if r.DurationMs != nil {
		v := *r.DurationMs
		cp.DurationMs = &v
	}
	return &cp
}

func (r *fakeExecRepo) CreateRun(_ context.Context, run *WorkflowRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextID++
	run.ID = r.nextID
	r.runs[run.ID] = cloneExecRun(run)
	return nil
}

func (r *fakeExecRepo) CountActiveRuns(_ context.Context, userID int64) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for _, run := range r.runs {
		if run.TriggeredBy == userID && (run.Status == "pending" || run.Status == "running") {
			n++
		}
	}
	return n, nil
}

func (r *fakeExecRepo) CountRunsCreatedSince(_ context.Context, userID int64, since time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for _, run := range r.runs {
		if run.TriggeredBy == userID && !run.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (r *fakeExecRepo) FindRun(_ context.Context, id int64) (*WorkflowRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.runs[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneExecRun(run), nil
}

func (r *fakeExecRepo) ListRuns(_ context.Context, f RunListFilter) ([]WorkflowRun, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	owned := make(map[int64]bool, len(f.OwnedWorkflowIDs))
	for _, id := range f.OwnedWorkflowIDs {
		owned[id] = true
	}
	rows := make([]WorkflowRun, 0)
	for _, run := range r.runs {
		visible := run.TriggeredBy == f.UserID || (!f.MineOnly && owned[run.WorkflowID])
		if !visible {
			continue
		}
		if f.WorkflowID > 0 && run.WorkflowID != f.WorkflowID {
			continue
		}
		if f.Status != "" && run.Status != f.Status {
			continue
		}
		rows = append(rows, *cloneExecRun(run))
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].CreatedAt.After(rows[j].CreatedAt)
		}
		return rows[i].ID > rows[j].ID
	})
	total := int64(len(rows))
	offset := (f.Page - 1) * f.PageSize
	if offset > len(rows) {
		offset = len(rows)
	}
	end := offset + f.PageSize
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end], total, nil
}

func (r *fakeExecRepo) ListNodeRuns(_ context.Context, runID int64) ([]NodeRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]NodeRun(nil), r.nodeRuns[runID]...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].StartedAt, out[j].StartedAt
		if (a == nil) != (b == nil) {
			return a != nil
		}
		if a != nil && !a.Equal(*b) {
			return a.Before(*b)
		}
		return out[i].NodeID < out[j].NodeID
	})
	return out, nil
}

func (r *fakeExecRepo) ListLogs(_ context.Context, runID, afterID int64, limit int) ([]RunLog, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var rows []RunLog
	for _, l := range r.logs[runID] {
		if l.ID > afterID {
			rows = append(rows, l)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	return rows, hasMore, nil
}

func (r *fakeExecRepo) MarkCancelRequested(_ context.Context, id int64, now time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.runs[id]
	if !ok || (run.Status != "pending" && run.Status != "running") {
		return false, nil
	}
	if run.CancelRequestedAt == nil {
		t := now
		run.CancelRequestedAt = &t
	}
	run.UpdatedAt = now
	return true, nil
}

func cloneApproval(a *NodeApproval) *NodeApproval {
	cp := *a
	if a.DecidedAt != nil {
		v := *a.DecidedAt
		cp.DecidedAt = &v
	}
	return &cp
}

func (r *fakeExecRepo) FindApprovalByRunNode(_ context.Context, runID int64, nodeID string) (*NodeApproval, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range r.approvals {
		if row.RunID == runID && row.NodeID == nodeID {
			return cloneApproval(row), nil
		}
	}
	return nil, ErrApprovalNotFound
}

func (r *fakeExecRepo) FindApprovalByID(_ context.Context, id int64) (*NodeApproval, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.approvals[id]
	if !ok {
		return nil, ErrApprovalNotFound
	}
	return cloneApproval(row), nil
}

func (r *fakeExecRepo) CreateApproval(_ context.Context, approval *NodeApproval) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range r.approvals {
		if row.RunID == approval.RunID && row.NodeID == approval.NodeID {
			return false, nil
		}
	}
	r.nextApprovalID++
	approval.ID = r.nextApprovalID
	if approval.Status == "" {
		approval.Status = ApprovalStatusPending
	}
	r.approvals[approval.ID] = cloneApproval(approval)
	return true, nil
}

func (r *fakeExecRepo) ResetApprovalToPending(_ context.Context, id, approverUserID int64, title, description string, now time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.approvals[id]
	if !ok || row.Status != ApprovalStatusCanceled {
		return false, nil
	}
	row.Status = ApprovalStatusPending
	row.ApproverUserID = approverUserID
	row.Title = title
	row.Description = description
	row.DecisionComment = ""
	row.DecidedAt = nil
	row.UpdatedAt = now
	return true, nil
}

func (r *fakeExecRepo) ListApprovals(_ context.Context, f ApprovalListFilter) ([]NodeApproval, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rows := make([]NodeApproval, 0)
	for _, row := range r.approvals {
		if row.ApproverUserID != f.ApproverUserID {
			continue
		}
		if f.Status != "" && row.Status != f.Status {
			continue
		}
		if f.RunID > 0 && row.RunID != f.RunID {
			continue
		}
		rows = append(rows, *cloneApproval(row))
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].CreatedAt.After(rows[j].CreatedAt)
		}
		return rows[i].ID > rows[j].ID
	})
	total := int64(len(rows))
	offset := (f.Page - 1) * f.PageSize
	if offset > len(rows) {
		offset = len(rows)
	}
	end := offset + f.PageSize
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end], total, nil
}

func (r *fakeExecRepo) UpdateApprovalDecision(_ context.Context, id int64, decision, comment string, now time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.approvals[id]
	if !ok || row.Status != ApprovalStatusPending {
		return false, nil
	}
	row.Status = decision
	row.DecisionComment = comment
	t := now
	row.DecidedAt = &t
	row.UpdatedAt = now
	return true, nil
}

func (r *fakeExecRepo) CancelApproval(_ context.Context, id int64, now time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.approvals[id]
	if !ok || row.Status != ApprovalStatusPending {
		return false, nil
	}
	row.Status = ApprovalStatusCanceled
	t := now
	row.DecidedAt = &t
	row.UpdatedAt = now
	return true, nil
}

func (r *fakeExecRepo) ListChecklistTaskIDs(_ context.Context, runID int64) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := r.checklists[runID]
	ids := make([]string, 0, len(items))
	for taskID := range items {
		ids = append(ids, taskID)
	}
	sort.Strings(ids)
	return ids, nil
}

func (r *fakeExecRepo) UpsertChecklistItem(_ context.Context, item *RunChecklistItem) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.checklists[item.RunID] == nil {
		r.checklists[item.RunID] = make(map[string]*RunChecklistItem)
	}
	if existing, ok := r.checklists[item.RunID][item.TaskID]; ok {
		existing.CheckedAt = item.CheckedAt
		existing.UpdatedAt = item.UpdatedAt
		return nil
	}
	cp := *item
	r.checklists[item.RunID][item.TaskID] = &cp
	return nil
}

func (r *fakeExecRepo) DeleteChecklistItem(_ context.Context, runID int64, taskID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if items := r.checklists[runID]; items != nil {
		delete(items, taskID)
	}
	return nil
}

func (r *fakeExecRepo) checklistItem(runID int64, taskID string) *RunChecklistItem {
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.checklists[runID][taskID]
	if item == nil {
		return nil
	}
	cp := *item
	return &cp
}

func (r *fakeExecRepo) seedApproval(a *NodeApproval) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a.ID == 0 {
		r.nextApprovalID++
		a.ID = r.nextApprovalID
	}
	if a.Status == "" {
		a.Status = ApprovalStatusPending
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	}
	r.approvals[a.ID] = cloneApproval(a)
}

func (r *fakeExecRepo) seedRun(run *WorkflowRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if run.ID == 0 {
		r.nextID++
		run.ID = r.nextID
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	}
	r.runs[run.ID] = cloneExecRun(run)
}

func (r *fakeExecRepo) addNodeRun(runID int64, nr NodeRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nodeRuns[runID] = append(r.nodeRuns[runID], nr)
}

func (r *fakeExecRepo) addLog(runID int64, l RunLog) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextLogID++
	l.ID = r.nextLogID
	l.RunID = runID
	r.logs[runID] = append(r.logs[runID], l)
}

// ---- fake workflow provider / queue ----

type fakeWFProvider struct {
	sources   map[int64]*workflow.RunSource
	sourceErr error
	valErrs   []definition.ValidationError
	valErr    error
	owned     map[int64][]int64
	owners    map[int64]map[int64]bool
	names     map[int64]string
}

func (f *fakeWFProvider) RunSource(_ context.Context, workflowID int64) (*workflow.RunSource, error) {
	if f.sourceErr != nil {
		return nil, f.sourceErr
	}
	src, ok := f.sources[workflowID]
	if !ok {
		return nil, response.NotFound("工作流不存在")
	}
	return src, nil
}

func (f *fakeWFProvider) ValidateForRun(_ context.Context, _ int64, _ []byte) ([]definition.ValidationError, error) {
	return f.valErrs, f.valErr
}

func (f *fakeWFProvider) OwnedWorkflowIDs(_ context.Context, userID int64) ([]int64, error) {
	return f.owned[userID], nil
}

func (f *fakeWFProvider) IsWorkflowOwner(_ context.Context, userID, workflowID int64) (bool, error) {
	return f.owners[userID][workflowID], nil
}

func (f *fakeWFProvider) WorkflowNames(_ context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		out[id] = f.names[id]
	}
	return out, nil
}

type fakeQueue struct {
	enqueued   []int64
	cancels    []int64
	enqueueErr error
	cancelErr  error
}

func (q *fakeQueue) EnqueueRun(_ context.Context, runID int64) error {
	q.enqueued = append(q.enqueued, runID)
	return q.enqueueErr
}

func (q *fakeQueue) PublishCancel(_ context.Context, runID int64) error {
	q.cancels = append(q.cancels, runID)
	return q.cancelErr
}

// ---- fixtures ----

func runDefJSON(t *testing.T) []byte {
	t.Helper()
	raw := map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "start_1", "type": "start", "config": map[string]any{
				"inputs": []any{
					map[string]any{"name": "q", "type": "string", "required": true},
					map[string]any{"name": "count", "type": "number", "default": 5},
					map[string]any{"name": "flag", "type": "boolean"},
					map[string]any{"name": "opts", "type": "object", "default": map[string]any{"a": 1}},
					map[string]any{"name": "tags", "type": "array"},
				},
			}},
			map[string]any{"id": "end_1", "type": "end", "config": map[string]any{
				"outputs": []any{map[string]any{"name": "result", "value": "{{ start_1.q }}"}},
			}},
		},
		"edges": []any{
			map[string]any{"id": "e1", "source": "start_1", "sourceHandle": "out", "target": "end_1", "targetHandle": "in"},
		},
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

type execFixture struct {
	svc   *Service
	repo  *fakeExecRepo
	wfs   *fakeWFProvider
	queue *fakeQueue
	now   time.Time
	nowMu sync.Mutex
}

func newExecFixture(t *testing.T) *execFixture {
	t.Helper()
	f := &execFixture{
		repo: newFakeExecRepo(),
		wfs: &fakeWFProvider{
			sources: map[int64]*workflow.RunSource{},
			owned:   map[int64][]int64{},
			owners:  map[int64]map[int64]bool{},
			names:   map[int64]string{},
		},
		queue: &fakeQueue{},
		now:   time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC),
	}
	f.svc = NewService(f.repo, f.wfs, f.queue, Limits{MaxConcurrentRuns: 2, DailyRuns: 200})
	f.svc.now = func() time.Time {
		f.nowMu.Lock()
		defer f.nowMu.Unlock()
		return f.now
	}
	t.Cleanup(func() {})
	return f
}

func (f *execFixture) setWorkflow(src *workflow.RunSource) {
	f.wfs.sources[src.WorkflowID] = src
	ownerSet := f.wfs.owners[src.OwnerID]
	if ownerSet == nil {
		ownerSet = map[int64]bool{}
		f.wfs.owners[src.OwnerID] = ownerSet
	}
	ownerSet[src.WorkflowID] = true
	f.wfs.owned[src.OwnerID] = append(f.wfs.owned[src.OwnerID], src.WorkflowID)
	f.wfs.names[src.WorkflowID] = src.Name
}

func draftSource(t *testing.T, workflowID, ownerID int64) *workflow.RunSource {
	return &workflow.RunSource{
		WorkflowID:      workflowID,
		OwnerID:         ownerID,
		Name:            "测试工作流",
		Status:          workflow.StatusDraft,
		DraftDefinition: runDefJSON(t),
	}
}

func sourceWithPublished(t *testing.T, workflowID, ownerID int64) *workflow.RunSource {
	def := runDefJSON(t)
	versionID := int64(55)
	versionNum := 3
	return &workflow.RunSource{
		WorkflowID:             workflowID,
		OwnerID:                ownerID,
		Name:                   "已发布工作流",
		Status:                 workflow.StatusPublished,
		DraftDefinition:        def,
		PublishedVersionID:     &versionID,
		PublishedVersionNumber: &versionNum,
		PublishedDefinition:    def,
	}
}

func requireExecAppError(t *testing.T, err error, wantStatus, wantCode int) *response.AppError {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want AppError %d/%d", wantStatus, wantCode)
	}
	var appErr *response.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("err = %v (%T), want *response.AppError", err, err)
	}
	if appErr.HTTPStatus != wantStatus || appErr.Code != wantCode {
		t.Fatalf("AppError = %d/%d (%s), want %d/%d", appErr.HTTPStatus, appErr.Code, appErr.Message, wantStatus, wantCode)
	}
	return appErr
}

// ---- tests ----

func TestServiceCreateRunDebugSuccessAndDefaults(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))

	created, err := f.svc.CreateRun(t.Context(), 1, 10, "debug", json.RawMessage(`{"q":"hi","unknown":1}`), "web")
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if created.ID != 1 || created.WorkflowID != 10 || created.RunMode != "debug" || created.Status != "pending" || created.CreatedAt != "2026-12-29T10:00:00.000Z" {
		t.Errorf("created = %+v", created)
	}
	if len(f.queue.enqueued) != 1 || f.queue.enqueued[0] != created.ID {
		t.Errorf("enqueued = %v, want [%d]", f.queue.enqueued, created.ID)
	}
	run, err := f.repo.FindRun(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("FindRun() error = %v", err)
	}
	if run.RunMode != "debug" || run.TriggerSource != "web_debug" || run.TriggeredBy != 1 || run.WorkflowVersionID != nil {
		t.Errorf("run = %+v", run)
	}
	if string(run.DefinitionSnapshot) != string(runDefJSON(t)) {
		t.Errorf("snapshot mismatch")
	}
	if string(run.Input) != `{"count":5,"flag":null,"opts":{"a":1},"q":"hi","tags":null}` {
		t.Errorf("normalized input = %s", run.Input)
	}
}

func TestServiceCreateRunInputValidation(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))

	tests := []struct {
		name    string
		input   string
		wantMsg string
	}{
		{name: "missing input field", input: ``, wantMsg: "input 必须为对象"},
		{name: "null input", input: `null`, wantMsg: "input 必须为对象"},
		{name: "array input", input: `[]`, wantMsg: "input 必须为对象"},
		{name: "string input", input: `"x"`, wantMsg: "input 必须为对象"},
		{name: "missing required", input: `{}`, wantMsg: "缺少必填输入：q"},
		{name: "null required", input: `{"q":null}`, wantMsg: "缺少必填输入：q"},
		{name: "wrong type string", input: `{"q":123}`, wantMsg: "输入 q 类型应为 string"},
		{name: "wrong type number", input: `{"q":"x","count":"five"}`, wantMsg: "输入 count 类型应为 number"},
		{name: "wrong type boolean", input: `{"q":"x","flag":"true"}`, wantMsg: "输入 flag 类型应为 boolean"},
		{name: "wrong type object", input: `{"q":"x","opts":[]}`, wantMsg: "输入 opts 类型应为 object"},
		{name: "wrong type array", input: `{"q":"x","tags":{}}`, wantMsg: "输入 tags 类型应为 array"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := json.RawMessage(tt.input)
			_, err := f.svc.CreateRun(t.Context(), 1, 10, "debug", raw, "")
			appErr := requireExecAppError(t, err, 400, response.CodeValidationFailed)
			if !strings.Contains(appErr.Message, tt.wantMsg) {
				t.Errorf("message = %q, want containing %q", appErr.Message, tt.wantMsg)
			}
		})
	}

	// Invalid mode.
	_, err := f.svc.CreateRun(t.Context(), 1, 10, "run", json.RawMessage(`{"q":"x"}`), "")
	requireExecAppError(t, err, 400, response.CodeValidationFailed)

	// Debug run requires a fully valid definition.
	f.wfs.valErrs = []definition.ValidationError{definition.NewValidationError(definition.CodeMissingEnd, "", "", "nodes", "缺少 end 节点")}
	_, err = f.svc.CreateRun(t.Context(), 1, 10, "debug", json.RawMessage(`{"q":"x"}`), "")
	appErr := requireExecAppError(t, err, 400, response.CodeWorkflowInvalid)
	data, ok := appErr.Details.(validationErrorData)
	if !ok || len(data.Errors) != 1 || data.Errors[0].Code != definition.CodeMissingEnd {
		t.Errorf("details = %#v", appErr.Details)
	}
	f.wfs.valErrs = nil

	// Provider validation infrastructure error propagates.
	f.wfs.valErr = errors.New("validator backend down")
	_, err = f.svc.CreateRun(t.Context(), 1, 10, "debug", json.RawMessage(`{"q":"x"}`), "")
	if err == nil || !strings.Contains(err.Error(), "validator backend down") {
		t.Errorf("error = %v", err)
	}
	f.wfs.valErr = nil

	// Non-owner debug run is hidden.
	_, err = f.svc.CreateRun(t.Context(), 2, 10, "debug", json.RawMessage(`{"q":"x"}`), "")
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Missing workflow.
	_, err = f.svc.CreateRun(t.Context(), 1, 999, "debug", json.RawMessage(`{"q":"x"}`), "")
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Structurally invalid draft definition -> 40002.
	f.wfs.sources[11] = &workflow.RunSource{WorkflowID: 11, OwnerID: 1, Name: "bad", Status: workflow.StatusDraft, DraftDefinition: []byte(`{"schemaVersion":2,"nodes":[],"edges":[]}`)}
	_, err = f.svc.CreateRun(t.Context(), 1, 11, "debug", json.RawMessage(`{"q":"x"}`), "")
	requireExecAppError(t, err, 400, response.CodeWorkflowInvalid)
}

func TestServiceCreateRunPublishedMode(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(sourceWithPublished(t, 20, 1))

	created, err := f.svc.CreateRun(t.Context(), 2, 20, "published", json.RawMessage(`{"q":"hello"}`), "web")
	if err != nil {
		t.Fatalf("CreateRun(published) error = %v", err)
	}
	if created.RunMode != "published" {
		t.Errorf("runMode = %q", created.RunMode)
	}
	run, _ := f.repo.FindRun(t.Context(), created.ID)
	if run.TriggerSource != "web_published" || run.TriggeredBy != 2 {
		t.Errorf("run = %+v", run)
	}
	if run.WorkflowVersionID == nil || *run.WorkflowVersionID != 55 {
		t.Errorf("workflowVersionId = %v, want 55", run.WorkflowVersionID)
	}
	if string(run.DefinitionSnapshot) != string(runDefJSON(t)) {
		t.Error("published snapshot should use published version definition")
	}

	// X-Client: miniprogram selects the miniprogram trigger source.
	mini, err := f.svc.CreateRun(t.Context(), 3, 20, "published", json.RawMessage(`{"q":"hello"}`), "miniprogram")
	if err != nil {
		t.Fatalf("CreateRun(miniprogram) error = %v", err)
	}
	miniRun, _ := f.repo.FindRun(t.Context(), mini.ID)
	if miniRun.TriggerSource != "miniprogram" {
		t.Errorf("triggerSource = %q, want miniprogram", miniRun.TriggerSource)
	}

	// Unpublished / offline workflows are hidden (40401).
	f.setWorkflow(draftSource(t, 21, 1))
	_, err = f.svc.CreateRun(t.Context(), 2, 21, "published", json.RawMessage(`{"q":"x"}`), "")
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Input is validated against the published definition.
	_, err = f.svc.CreateRun(t.Context(), 2, 20, "published", json.RawMessage(`{}`), "")
	requireExecAppError(t, err, 400, response.CodeValidationFailed)
}

func TestServiceCreateRunRateLimits(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	now := f.now

	// Two active runs (pending/running) hit the concurrent limit for user 1.
	f.repo.seedRun(&WorkflowRun{WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "pending", CreatedAt: now, Input: JSONBlob(`{}`)})
	f.repo.seedRun(&WorkflowRun{WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "running", CreatedAt: now, Input: JSONBlob(`{}`)})
	_, err := f.svc.CreateRun(t.Context(), 1, 10, "debug", json.RawMessage(`{"q":"x"}`), "")
	requireExecAppError(t, err, 429, response.CodeRateLimited)

	// Completed runs do not count toward the concurrent limit; user 2 is unaffected.
	f.repo.seedRun(&WorkflowRun{WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "succeeded", CreatedAt: now, Input: JSONBlob(`{}`)})
	if _, err := f.svc.CreateRun(t.Context(), 2, 10, "published", json.RawMessage(`{"q":"x"}`), ""); err == nil {
		t.Fatal("expected published run on draft workflow to fail")
	}
	f.wfs.sources[10].Status = workflow.StatusPublished
	f.wfs.sources[10].PublishedDefinition = runDefJSON(t)
	vid := int64(1)
	f.wfs.sources[10].PublishedVersionID = &vid
	if _, err := f.svc.CreateRun(t.Context(), 2, 10, "published", json.RawMessage(`{"q":"x"}`), ""); err != nil {
		t.Errorf("user 2 run should not be limited by user 1's active runs: %v", err)
	}

	// Daily limit counts runs created today (UTC day) for the triggering user.
	f2 := newExecFixture(t)
	f2.setWorkflow(draftSource(t, 30, 1))
	f2.svc.limits.DailyRuns = 2
	today := f2.now
	yesterday := today.Add(-24 * time.Hour)
	f2.repo.seedRun(&WorkflowRun{WorkflowID: 30, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "succeeded", CreatedAt: today.Add(-time.Hour), Input: JSONBlob(`{}`)})
	f2.repo.seedRun(&WorkflowRun{WorkflowID: 30, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "failed", CreatedAt: today.Add(-2 * time.Hour), Input: JSONBlob(`{}`)})
	f2.repo.seedRun(&WorkflowRun{WorkflowID: 30, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "succeeded", CreatedAt: yesterday, Input: JSONBlob(`{}`)})
	_, err = f2.svc.CreateRun(t.Context(), 1, 30, "debug", json.RawMessage(`{"q":"x"}`), "")
	appErr := requireExecAppError(t, err, 429, response.CodeRateLimited)
	if !strings.Contains(appErr.Message, "今日") {
		t.Errorf("message = %q", appErr.Message)
	}
}

func TestServiceCreateRunEnqueueFailureStillSucceeds(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	f.queue.enqueueErr = errors.New("redis down")

	created, err := f.svc.CreateRun(t.Context(), 1, 10, "debug", json.RawMessage(`{"q":"x"}`), "")
	if err != nil {
		t.Fatalf("CreateRun() error = %v, want nil even when enqueue fails", err)
	}
	if created.Status != "pending" {
		t.Errorf("status = %q", created.Status)
	}
	run, _ := f.repo.FindRun(t.Context(), created.ID)
	if run.Status != "pending" {
		t.Errorf("stored run status = %q, want pending", run.Status)
	}
}

func TestServiceListRunsVisibilityAndFilters(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1)) // owner user 1
	f.setWorkflow(draftSource(t, 20, 2)) // owner user 2
	f.wfs.names[10] = "工作流十"
	f.wfs.names[20] = "工作流二十（已删除名称也可取）"

	base := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	seed := func(id int64, wfID, by int64, status string, offset time.Duration) {
		f.repo.seedRun(&WorkflowRun{
			ID: id, WorkflowID: wfID, RunMode: "published", TriggerSource: "web_published",
			TriggeredBy: by, Status: status, Input: JSONBlob(`{}`),
			CreatedAt: base.Add(offset), UpdatedAt: base.Add(offset),
		})
	}
	seed(1, 10, 2, "succeeded", 1*time.Minute) // owner user1, trigger user2
	seed(2, 10, 3, "failed", 2*time.Minute)    // owner user1, trigger user3
	seed(3, 20, 1, "succeeded", 3*time.Minute) // owner user2, trigger user1

	// user1 (owner of wf10, trigger of run3): sees runs 1, 2, 3.
	page, err := f.svc.ListRuns(t.Context(), 1, 0, "", "", 1, 20)
	if err != nil {
		t.Fatalf("ListRuns(user1 all) error = %v", err)
	}
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("user1 all page = %+v", page)
	}
	// createdAt desc: run3, run2, run1.
	if page.Items[0].ID != 3 || page.Items[1].ID != 2 || page.Items[2].ID != 1 {
		t.Errorf("order = %d,%d,%d", page.Items[0].ID, page.Items[1].ID, page.Items[2].ID)
	}
	if page.Items[0].WorkflowName != "工作流二十（已删除名称也可取）" || page.Items[2].WorkflowName != "工作流十" {
		t.Errorf("workflow names = %q / %q", page.Items[0].WorkflowName, page.Items[2].WorkflowName)
	}
	if page.Items[0].CancelRequested {
		t.Error("cancelRequested should be false")
	}

	// scope=mine user1 -> only run3.
	mine, err := f.svc.ListRuns(t.Context(), 1, 0, "", "mine", 1, 20)
	if err != nil || mine.Total != 1 || mine.Items[0].ID != 3 {
		t.Errorf("user1 mine = %+v, %v", mine, err)
	}

	// user2 (owner of wf20, trigger of run1): sees run1 and run3.
	u2, err := f.svc.ListRuns(t.Context(), 2, 0, "", "all", 1, 20)
	if err != nil || u2.Total != 2 {
		t.Fatalf("user2 all = %+v, %v", u2, err)
	}
	for _, item := range u2.Items {
		if item.ID == 2 {
			t.Errorf("user2 must not see run 2")
		}
	}

	// user3 (only trigger of run2): sees run2 only.
	u3, err := f.svc.ListRuns(t.Context(), 3, 0, "", "", 1, 20)
	if err != nil || u3.Total != 1 || u3.Items[0].ID != 2 {
		t.Errorf("user3 all = %+v, %v", u3, err)
	}

	// workflowId filter: user1 workflow 10 -> runs 1,2.
	wfFiltered, err := f.svc.ListRuns(t.Context(), 1, 10, "", "", 1, 20)
	if err != nil || wfFiltered.Total != 2 {
		t.Errorf("workflow filter = %+v, %v", wfFiltered, err)
	}
	// status filter.
	failed, err := f.svc.ListRuns(t.Context(), 1, 0, "failed", "", 1, 20)
	if err != nil || failed.Total != 1 || failed.Items[0].ID != 2 {
		t.Errorf("status filter = %+v, %v", failed, err)
	}
	// pagination.
	p1, err := f.svc.ListRuns(t.Context(), 1, 0, "", "", 1, 2)
	if err != nil || len(p1.Items) != 2 || p1.Total != 3 {
		t.Errorf("page1 = %+v, %v", p1, err)
	}
	p2, err := f.svc.ListRuns(t.Context(), 1, 0, "", "", 2, 2)
	if err != nil || len(p2.Items) != 1 || p2.Total != 3 {
		t.Errorf("page2 = %+v, %v", p2, err)
	}

	// Validation errors.
	cases := []struct {
		name           string
		wfID           int64
		status, scope  string
		page, pageSize int
	}{
		{name: "bad status", status: "weird", page: 1, pageSize: 20},
		{name: "bad scope", scope: "team", page: 1, pageSize: 20},
		{name: "page zero", page: 0, pageSize: 20},
		{name: "pageSize zero", page: 1, pageSize: 0},
		{name: "pageSize too large", page: 1, pageSize: 101},
		{name: "negative workflowId", wfID: -1, page: 1, pageSize: 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.svc.ListRuns(t.Context(), 1, tc.wfID, tc.status, tc.scope, tc.page, tc.pageSize)
			requireExecAppError(t, err, 400, response.CodeValidationFailed)
		})
	}
}

func TestServiceGetRunDetailAndVisibility(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	f.wfs.names[10] = "工作流十"
	versionID := int64(77)
	finished := time.Date(2026, 12, 29, 10, 0, 5, 0, time.UTC)
	dur := int64(5000)
	started := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	f.repo.seedRun(&WorkflowRun{
		ID: 5, WorkflowID: 10, WorkflowVersionID: &versionID, RunMode: "published", TriggerSource: "web_published",
		TriggeredBy: 2, Status: "succeeded", Input: JSONBlob(`{"q":"hi"}`), Output: JSONBlob(`{"result":"hi"}`),
		StartedAt: &started, FinishedAt: &finished, DurationMs: &dur,
		CreatedAt: started, UpdatedAt: finished,
	})
	f.repo.addNodeRun(5, NodeRun{
		ID: 11, RunID: 5, NodeID: "end_1", NodeType: "end", NodeName: "结束", Status: "succeeded", Attempt: 1,
		Input: JSONBlob(`{"result":"hi"}`), Output: JSONBlob(`{"result":"hi"}`), StartedAt: &finished, FinishedAt: &finished, DurationMs: &dur,
	})
	f.repo.addNodeRun(5, NodeRun{
		ID: 10, RunID: 5, NodeID: "start_1", NodeType: "start", NodeName: "开始", Status: "succeeded", Attempt: 1,
		Input: JSONBlob(`{"q":"hi"}`), Output: JSONBlob(`{"q":"hi"}`), StartedAt: &started, FinishedAt: &started, DurationMs: &dur,
	})

	detail, err := f.svc.GetRun(t.Context(), 1, 5) // owner can view runs triggered by others
	if err != nil {
		t.Fatalf("GetRun(owner) error = %v", err)
	}
	if detail.ID != 5 || detail.WorkflowName != "工作流十" || detail.WorkflowVersionID == nil || *detail.WorkflowVersionID != 77 {
		t.Errorf("detail = %+v", detail)
	}
	if string(detail.Input) != `{"q":"hi"}` || string(detail.Output) != `{"result":"hi"}` {
		t.Errorf("input/output = %s / %s", detail.Input, detail.Output)
	}
	if len(detail.NodeRuns) != 2 || detail.NodeRuns[0].NodeID != "start_1" || detail.NodeRuns[1].NodeID != "end_1" {
		t.Errorf("nodeRuns order = %+v", detail.NodeRuns)
	}
	if detail.StartedAt == nil || *detail.StartedAt != "2026-12-29T10:00:00.000Z" {
		t.Errorf("startedAt = %v", detail.StartedAt)
	}

	if _, err := f.svc.GetRun(t.Context(), 2, 5); err != nil {
		t.Errorf("GetRun(triggerer) error = %v", err)
	}
	_, err = f.svc.GetRun(t.Context(), 3, 5)
	requireExecAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.GetRun(t.Context(), 1, 999)
	requireExecAppError(t, err, 404, response.CodeNotFound)

	can, err := f.svc.CanViewRun(t.Context(), 1, 5)
	if err != nil || !can {
		t.Errorf("CanViewRun(owner) = %v, %v", can, err)
	}
	can, err = f.svc.CanViewRun(t.Context(), 3, 5)
	if err != nil || can {
		t.Errorf("CanViewRun(stranger) = %v, %v", can, err)
	}
	can, err = f.svc.CanViewRun(t.Context(), 1, 999)
	if err != nil || can {
		t.Errorf("CanViewRun(missing) = %v, %v", can, err)
	}
}

func TestServiceListLogs(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	f.repo.seedRun(&WorkflowRun{ID: 1, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "succeeded", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now})
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 5; i++ {
		f.repo.addLog(1, RunLog{NodeID: "n", Level: "info", Message: "log", CreatedAt: base.Add(time.Duration(i) * time.Second)})
	}

	res, err := f.svc.ListLogs(t.Context(), 1, 1, 0, 2)
	if err != nil {
		t.Fatalf("ListLogs() error = %v", err)
	}
	if len(res.Items) != 2 || !res.HasMore || res.LastID != 2 || res.Items[0].ID != 1 || res.Items[1].ID != 2 {
		t.Errorf("page 1 = %+v", res)
	}
	res, err = f.svc.ListLogs(t.Context(), 1, 1, 4, 2)
	if err != nil || len(res.Items) != 1 || res.HasMore || res.LastID != 5 || res.Items[0].ID != 5 {
		t.Errorf("page after 4 = %+v, %v", res, err)
	}
	res, err = f.svc.ListLogs(t.Context(), 1, 1, 5, 2)
	if err != nil || len(res.Items) != 0 || res.HasMore || res.LastID != 5 {
		t.Errorf("empty page = %+v, %v", res, err)
	}
	if res.Items == nil {
		t.Error("items slice is nil")
	}

	_, err = f.svc.ListLogs(t.Context(), 2, 1, 0, 2)
	requireExecAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.ListLogs(t.Context(), 1, 1, -1, 2)
	requireExecAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.ListLogs(t.Context(), 1, 1, 0, 0)
	requireExecAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.ListLogs(t.Context(), 1, 1, 0, 501)
	requireExecAppError(t, err, 400, response.CodeValidationFailed)
}

func TestServiceCancelRun(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	f.repo.seedRun(&WorkflowRun{ID: 1, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "pending", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now})
	f.repo.seedRun(&WorkflowRun{ID: 2, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "running", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now})
	f.repo.seedRun(&WorkflowRun{ID: 3, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "succeeded", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now})
	f.repo.seedRun(&WorkflowRun{ID: 4, WorkflowID: 10, RunMode: "published", TriggerSource: "web_published", TriggeredBy: 2, Status: "pending", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now})

	res, err := f.svc.CancelRun(t.Context(), 1, 1)
	if err != nil {
		t.Fatalf("CancelRun() error = %v", err)
	}
	if res.ID != 1 || res.Status != "pending" || !res.CancelRequested {
		t.Errorf("cancel result = %+v", res)
	}
	if len(f.queue.cancels) != 1 || f.queue.cancels[0] != 1 {
		t.Errorf("published cancels = %v", f.queue.cancels)
	}
	run, _ := f.repo.FindRun(t.Context(), 1)
	if run.CancelRequestedAt == nil {
		t.Error("cancelRequestedAt not set")
	}

	// Running run can be canceled.
	res, err = f.svc.CancelRun(t.Context(), 1, 2)
	if err != nil || res.Status != "running" || !res.CancelRequested {
		t.Errorf("CancelRun(running) = %+v, %v", res, err)
	}

	// Terminal run -> 40901.
	for _, status := range []string{"succeeded", "failed", "canceled", "timed_out"} {
		f.repo.seedRun(&WorkflowRun{ID: 30, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: status, Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now})
		_, err := f.svc.CancelRun(t.Context(), 1, 30)
		requireExecAppError(t, err, 409, response.CodeConflict)
	}

	// Only the user who triggered the run may cancel it (even the workflow
	// owner gets 40401 for someone else's run).
	_, err = f.svc.CancelRun(t.Context(), 1, 4)
	requireExecAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.CancelRun(t.Context(), 3, 4)
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Unknown run.
	_, err = f.svc.CancelRun(t.Context(), 1, 999)
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Redis publish failure is non-fatal (DB flag is the source of truth).
	f.queue.cancelErr = errors.New("pubsub down")
	f.repo.seedRun(&WorkflowRun{ID: 5, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "pending", Input: JSONBlob(`{}`), CreatedAt: f.now, UpdatedAt: f.now})
	res, err = f.svc.CancelRun(t.Context(), 1, 5)
	if err != nil || !res.CancelRequested {
		t.Errorf("CancelRun(publish failure) = %+v, %v", res, err)
	}
}
