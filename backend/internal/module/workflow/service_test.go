package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/response"
)

type fakeWorkflowRepo struct {
	mu       sync.Mutex
	nextWF   int64
	nextVer  int64
	wfs      map[int64]*Workflow
	deleted  map[int64]bool
	versions map[int64][]*WorkflowVersion
}

func newFakeWorkflowRepo() *fakeWorkflowRepo {
	return &fakeWorkflowRepo{
		wfs:      make(map[int64]*Workflow),
		deleted:  make(map[int64]bool),
		versions: make(map[int64][]*WorkflowVersion),
	}
}

func cloneWF(w *Workflow) *Workflow {
	cp := *w
	cp.DraftDefinition = append(JSONBlob(nil), w.DraftDefinition...)
	if w.PublishedVersionID != nil {
		v := *w.PublishedVersionID
		cp.PublishedVersionID = &v
	}
	return &cp
}

func cloneVersion(v *WorkflowVersion) *WorkflowVersion {
	cp := *v
	cp.Definition = append(JSONBlob(nil), v.Definition...)
	return &cp
}

func (r *fakeWorkflowRepo) Create(_ context.Context, wf *Workflow) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextWF++
	wf.ID = r.nextWF
	r.wfs[wf.ID] = cloneWF(wf)
	return nil
}

func (r *fakeWorkflowRepo) FindOwned(_ context.Context, userID, id int64) (*Workflow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[id]
	if !ok || r.deleted[id] || wf.UserID != userID {
		return nil, ErrNotFound
	}
	return cloneWF(wf), nil
}

func (r *fakeWorkflowRepo) List(_ context.Context, f ListFilter) ([]Workflow, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	matched := make([]*Workflow, 0)
	for id, wf := range r.wfs {
		if r.deleted[id] || wf.UserID != f.UserID {
			continue
		}
		if f.Keyword != "" && !strings.Contains(strings.ToLower(wf.Name), strings.ToLower(f.Keyword)) {
			continue
		}
		if f.Status != "" && wf.Status != f.Status {
			continue
		}
		matched = append(matched, wf)
	}
	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].UpdatedAt.Equal(matched[j].UpdatedAt) {
			return matched[i].UpdatedAt.After(matched[j].UpdatedAt)
		}
		return matched[i].ID > matched[j].ID
	})
	total := int64(len(matched))
	offset := (f.Page - 1) * f.PageSize
	if offset > len(matched) {
		offset = len(matched)
	}
	end := offset + f.PageSize
	if end > len(matched) {
		end = len(matched)
	}
	out := make([]Workflow, 0, end-offset)
	for _, wf := range matched[offset:end] {
		out = append(out, *cloneWF(wf))
	}
	return out, total, nil
}

func (r *fakeWorkflowRepo) UpdateMeta(_ context.Context, userID, id int64, updates map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[id]
	if !ok || r.deleted[id] || wf.UserID != userID {
		return ErrNotFound
	}
	if v, ok := updates["name"]; ok {
		wf.Name, _ = v.(string)
	}
	if v, ok := updates["description"]; ok {
		wf.Description, _ = v.(string)
	}
	if v, ok := updates["status"]; ok {
		wf.Status, _ = v.(string)
	}
	if v, ok := updates["published_version_id"]; ok {
		if v == nil {
			wf.PublishedVersionID = nil
		} else if idv, ok := v.(int64); ok {
			wf.PublishedVersionID = &idv
		}
	}
	if v, ok := updates["updated_at"].(time.Time); ok {
		wf.UpdatedAt = v
	}
	return nil
}

func (r *fakeWorkflowRepo) SaveDraft(_ context.Context, userID, id, expectedRevision int64, def JSONBlob, now time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[id]
	if !ok || r.deleted[id] || wf.UserID != userID {
		return 0, ErrNotFound
	}
	if wf.DraftRevision != expectedRevision {
		return 0, ErrRevisionConflict
	}
	wf.DraftDefinition = append(JSONBlob(nil), def...)
	wf.DraftRevision++
	wf.UpdatedAt = now
	return wf.DraftRevision, nil
}

func (r *fakeWorkflowRepo) Delete(_ context.Context, userID, id int64, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[id]
	if !ok || r.deleted[id] || wf.UserID != userID {
		return ErrNotFound
	}
	r.deleted[id] = true
	wf.Status = StatusDraft
	wf.PublishedVersionID = nil
	wf.UpdatedAt = now
	return nil
}

func (r *fakeWorkflowRepo) FindByIDAny(_ context.Context, id int64) (*Workflow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[id]
	if !ok || r.deleted[id] {
		return nil, ErrNotFound
	}
	return cloneWF(wf), nil
}

func (r *fakeWorkflowRepo) FindVersionByID(_ context.Context, id int64) (*WorkflowVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, list := range r.versions {
		for _, v := range list {
			if v.ID == id {
				return cloneVersion(v), nil
			}
		}
	}
	return nil, ErrNotFound
}

func (r *fakeWorkflowRepo) OwnedWorkflowIDs(_ context.Context, userID int64) ([]int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ids []int64
	for id, wf := range r.wfs {
		if wf.UserID == userID {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (r *fakeWorkflowRepo) OwnerIDIncludingDeleted(_ context.Context, workflowID int64) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[workflowID]
	if !ok {
		return 0, ErrNotFound
	}
	return wf.UserID, nil
}

func (r *fakeWorkflowRepo) IsOwnerIncludingDeleted(_ context.Context, userID, workflowID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[workflowID]
	return ok && wf.UserID == userID, nil
}

func (r *fakeWorkflowRepo) NamesIncludingDeleted(_ context.Context, ids []int64) (map[int64]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		if wf, ok := r.wfs[id]; ok {
			out[id] = wf.Name
		}
	}
	return out, nil
}

func (r *fakeWorkflowRepo) publishedRowsLocked() []PublishedRow {
	var rows []PublishedRow
	for id, wf := range r.wfs {
		if r.deleted[id] || wf.Status != StatusPublished || wf.PublishedVersionID == nil {
			continue
		}
		var version *WorkflowVersion
		for _, v := range r.versions[id] {
			if v.ID == *wf.PublishedVersionID {
				version = v
				break
			}
		}
		if version == nil {
			continue
		}
		rows = append(rows, PublishedRow{
			Workflow:            *cloneWF(wf),
			PublishedVersion:    version.Version,
			PublishedAt:         version.CreatedAt,
			PublishedDefinition: append(JSONBlob(nil), version.Definition...),
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].PublishedAt.Equal(rows[j].PublishedAt) {
			return rows[i].PublishedAt.After(rows[j].PublishedAt)
		}
		return rows[i].ID > rows[j].ID
	})
	return rows
}

func (r *fakeWorkflowRepo) ListPublished(_ context.Context, keyword string, page, pageSize int) ([]PublishedRow, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := r.publishedRowsLocked()
	matched := make([]PublishedRow, 0, len(all))
	kw := strings.ToLower(keyword)
	for _, row := range all {
		if kw != "" && !strings.Contains(strings.ToLower(row.Name), kw) && !strings.Contains(strings.ToLower(row.Description), kw) {
			continue
		}
		matched = append(matched, row)
	}
	total := int64(len(matched))
	offset := (page - 1) * pageSize
	if offset > len(matched) {
		offset = len(matched)
	}
	end := offset + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return matched[offset:end], total, nil
}

func (r *fakeWorkflowRepo) GetPublished(_ context.Context, id int64) (*PublishedRow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range r.publishedRowsLocked() {
		if row.ID == id {
			cp := row
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeWorkflowRepo) VersionNumbers(_ context.Context, ids []int64) (map[int64]int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	want := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	out := make(map[int64]int, len(ids))
	for _, list := range r.versions {
		for _, v := range list {
			if _, ok := want[v.ID]; ok {
				out[v.ID] = v.Version
			}
		}
	}
	return out, nil
}

func (r *fakeWorkflowRepo) ListVersions(_ context.Context, workflowID int64) ([]WorkflowVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.versions[workflowID]
	out := make([]WorkflowVersion, 0, len(list))
	for _, v := range list {
		out = append(out, *cloneVersion(v))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

func (r *fakeWorkflowRepo) FindVersion(_ context.Context, workflowID int64, version int) (*WorkflowVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.versions[workflowID] {
		if v.Version == version {
			return cloneVersion(v), nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeWorkflowRepo) Publish(_ context.Context, workflowID, userID int64, def JSONBlob, changelog string, now time.Time) (int, int64, time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wf, ok := r.wfs[workflowID]
	if !ok || r.deleted[workflowID] || wf.UserID != userID {
		return 0, 0, time.Time{}, ErrNotFound
	}
	next := 1
	for _, v := range r.versions[workflowID] {
		if v.Version+1 > next {
			next = v.Version + 1
		}
	}
	r.nextVer++
	v := &WorkflowVersion{
		ID:         r.nextVer,
		WorkflowID: workflowID,
		Version:    next,
		Definition: append(JSONBlob(nil), def...),
		Changelog:  changelog,
		CreatedBy:  userID,
		CreatedAt:  now,
	}
	r.versions[workflowID] = append(r.versions[workflowID], v)
	wf.Status = StatusPublished
	versionID := v.ID
	wf.PublishedVersionID = &versionID
	wf.UpdatedAt = now
	return next, v.ID, now, nil
}

type fakeModelProvider struct {
	ids map[int64]struct{}
	err error
}

func (f *fakeModelProvider) ChatModelConfigIDs(_ context.Context, _ int64) (map[int64]struct{}, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[int64]struct{}, len(f.ids))
	for id := range f.ids {
		out[id] = struct{}{}
	}
	return out, nil
}

type fakeKBProvider struct {
	ids map[int64]struct{}
	err error
}

func (f *fakeKBProvider) KnowledgeBaseIDs(_ context.Context, _ int64) (map[int64]struct{}, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[int64]struct{}, len(f.ids))
	for id := range f.ids {
		out[id] = struct{}{}
	}
	return out, nil
}

type workflowFixture struct {
	svc    *Service
	repo   *fakeWorkflowRepo
	models *fakeModelProvider
	kb     *fakeKBProvider
	now    time.Time
}

func newWorkflowFixture(t *testing.T) *workflowFixture {
	t.Helper()
	f := &workflowFixture{
		repo:   newFakeWorkflowRepo(),
		models: &fakeModelProvider{ids: map[int64]struct{}{1: {}}},
		kb:     &fakeKBProvider{ids: map[int64]struct{}{2: {}}},
		now:    time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC),
	}
	f.svc = NewService(f.repo, f.models, f.kb, nil)
	f.svc.now = func() time.Time { return f.now }
	return f
}

func (f *workflowFixture) advance(d time.Duration) { f.now = f.now.Add(d) }

func requireWorkflowAppError(t *testing.T, err error, wantStatus, wantCode int) *response.AppError {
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

func validationErrorsFrom(t *testing.T, err error) []definition.ValidationError {
	t.Helper()
	var appErr *response.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("err = %v, want *response.AppError", err)
	}
	data, ok := appErr.Details.(validationErrorData)
	if !ok {
		t.Fatalf("details type = %T, want validationErrorData", appErr.Details)
	}
	return data.Errors
}

func hasValidationCode(errs []definition.ValidationError, code string) bool {
	for _, e := range errs {
		if e.Code == code {
			return true
		}
	}
	return false
}

func strPtr(s string) *string { return &s }

func minimalCustomDef(t *testing.T, endValue string) []byte {
	t.Helper()
	raw := map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "start_1", "type": "start", "config": map[string]any{
				"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true}},
			}},
			map[string]any{"id": "end_1", "type": "end", "config": map[string]any{
				"outputs": []any{map[string]any{"name": "result", "value": endValue}},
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

func defWithLLM(t *testing.T, modelID int64) []byte {
	t.Helper()
	raw := map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "start_1", "type": "start", "config": map[string]any{
				"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true}},
			}},
			map[string]any{"id": "llm_1", "type": "llm", "config": map[string]any{
				"modelConfigId": modelID, "userPrompt": "{{ start_1.q }}",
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
	b, _ := json.Marshal(raw)
	return b
}

func defWithKB(t *testing.T, kbID int64) []byte {
	t.Helper()
	raw := map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "start_1", "type": "start", "config": map[string]any{
				"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true}},
			}},
			map[string]any{"id": "kb_1", "type": "knowledge", "config": map[string]any{
				"knowledgeBaseId": kbID, "query": "{{ start_1.q }}",
			}},
			map[string]any{"id": "end_1", "type": "end", "config": map[string]any{
				"outputs": []any{map[string]any{"name": "result", "value": "{{ kb_1.context }}"}},
			}},
		},
		"edges": []any{
			map[string]any{"id": "e1", "source": "start_1", "sourceHandle": "out", "target": "kb_1", "targetHandle": "in"},
			map[string]any{"id": "e2", "source": "kb_1", "sourceHandle": "out", "target": "end_1", "targetHandle": "in"},
		},
	}
	b, _ := json.Marshal(raw)
	return b
}

func defMissingEnd(t *testing.T) []byte {
	t.Helper()
	raw := map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "start_1", "type": "start", "config": map[string]any{
				"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true}},
			}},
		},
		"edges": []any{},
	}
	b, _ := json.Marshal(raw)
	return b
}

func TestServiceCreate(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)

	detail, err := f.svc.Create(t.Context(), 7, CreateRequest{Name: "默认工作流"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if detail.ID != 1 || detail.Name != "默认工作流" || detail.Status != StatusDraft || detail.DraftRevision != 1 {
		t.Errorf("detail = %+v", detail)
	}
	if detail.PublishedVersion != nil {
		t.Errorf("PublishedVersion = %v, want nil", *detail.PublishedVersion)
	}
	if detail.CreatedAt != "2026-12-29T10:00:00.000Z" || detail.UpdatedAt != "2026-12-29T10:00:00.000Z" {
		t.Errorf("timestamps = %q / %q", detail.CreatedAt, detail.UpdatedAt)
	}
	if len(detail.InputSchema) != 1 || detail.InputSchema[0].Name != "query" || detail.InputSchema[0].Required != true || detail.InputSchema[0].Type != "string" {
		t.Errorf("inputSchema = %+v", detail.InputSchema)
	}
	stored := f.repo.wfs[detail.ID]
	def, errs := definition.Parse([]byte(stored.DraftDefinition))
	if len(errs) != 0 || len(def.Nodes) != 2 || def.Nodes[0].ID != "start_1" || def.Nodes[1].ID != "end_1" {
		t.Errorf("stored default definition = %s, errs = %+v", stored.DraftDefinition, errs)
	}

	// Explicit null definition also gets the default definition.
	nullDef, err := f.svc.Create(t.Context(), 7, CreateRequest{Name: "null", Definition: json.RawMessage("null")})
	if err != nil {
		t.Fatalf("Create(null definition) error = %v", err)
	}
	if len(nullDef.InputSchema) != 1 || nullDef.InputSchema[0].Name != "query" {
		t.Errorf("null definition inputSchema = %+v", nullDef.InputSchema)
	}

	// Custom structurally valid definition is stored verbatim.
	custom := minimalCustomDef(t, "{{ start_1.q }}")
	created, err := f.svc.Create(t.Context(), 7, CreateRequest{Name: "custom", Definition: custom})
	if err != nil {
		t.Fatalf("Create(custom) error = %v", err)
	}
	if got := []byte(f.repo.wfs[created.ID].DraftDefinition); string(got) != string(custom) {
		t.Errorf("stored definition = %s, want %s", got, custom)
	}
}

func TestServiceCreateErrors(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)

	_, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: ""})
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Create(t.Context(), 1, CreateRequest{Name: strings.Repeat("名", 101)})
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Create(t.Context(), 1, CreateRequest{Name: "ok", Description: strings.Repeat("a", 501)})
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)

	// Structurally invalid definition: 40002 with data.errors.
	_, err = f.svc.Create(t.Context(), 1, CreateRequest{Name: "x", Definition: json.RawMessage(`{"schemaVersion":2,"nodes":[],"edges":[]}`)})
	appErr := requireWorkflowAppError(t, err, 400, response.CodeWorkflowInvalid)
	errs := validationErrorsFrom(t, err)
	if len(errs) == 0 || !hasValidationCode(errs, definition.CodeSchemaInvalid) {
		t.Errorf("errors = %+v, want SCHEMA_INVALID", errs)
	}
	if appErr.Message == "" {
		t.Error("message is empty")
	}

	// Structurally invalid config (empty start inputs): 40002.
	bad := []byte(`{"schemaVersion":1,"nodes":[{"id":"s","type":"start","config":{"inputs":[]}}],"edges":[]}`)
	_, err = f.svc.Create(t.Context(), 1, CreateRequest{Name: "x", Definition: bad})
	errs = validationErrorsFrom(t, err)
	if !hasValidationCode(errs, definition.CodeInvalidConfig) {
		t.Errorf("errors = %+v, want INVALID_CONFIG", errs)
	}

	// Business-invalid definitions are allowed at create (only structure is checked).
	if _, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "semi", Definition: defMissingEnd(t)}); err != nil {
		t.Errorf("Create(business-invalid) error = %v, want nil", err)
	}
}

func TestServiceGetAndOwnership(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "wf", Description: "desc"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got, err := f.svc.Get(t.Context(), 1, created.ID)
	if err != nil || got.Name != "wf" || got.Description != "desc" || len(got.InputSchema) != 1 {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	_, err = f.svc.Get(t.Context(), 2, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.Get(t.Context(), 1, 999)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
}

func TestServiceUpdate(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "old", Description: "old desc"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	f.advance(time.Minute)

	updated, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Name: strPtr("new"), Description: strPtr("new desc")})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Name != "new" || updated.Description != "new desc" || updated.DraftRevision != created.DraftRevision {
		t.Errorf("updated = %+v", updated)
	}
	if updated.UpdatedAt == created.UpdatedAt {
		t.Errorf("UpdatedAt not changed: %q", updated.UpdatedAt)
	}

	// Partial update keeps the other field; empty update is a no-op.
	partial, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Description: strPtr("only desc")})
	if err != nil || partial.Name != "new" || partial.Description != "only desc" {
		t.Errorf("partial = %+v, %v", partial, err)
	}
	f.advance(time.Minute)
	noop, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{})
	if err != nil || noop.UpdatedAt != partial.UpdatedAt {
		t.Errorf("noop = %+v, %v", noop, err)
	}

	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Name: strPtr("")})
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Description: strPtr(strings.Repeat("a", 501))})
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Update(t.Context(), 2, created.ID, UpdateRequest{Name: strPtr("x")})
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.Update(t.Context(), 1, 999, UpdateRequest{Name: strPtr("x")})
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
}

func TestServiceList(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)

	// Other user's workflow must not appear.
	if _, err := f.svc.Create(t.Context(), 2, CreateRequest{Name: "other wf"}); err != nil {
		t.Fatalf("Create(other) error = %v", err)
	}
	first, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "Alpha Workflow", Description: "first"})
	if err != nil {
		t.Fatalf("Create(first) error = %v", err)
	}
	f.advance(time.Second)
	second, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "Beta Workflow", Description: "second"})
	if err != nil {
		t.Fatalf("Create(second) error = %v", err)
	}
	f.advance(time.Second)
	third, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "Gamma Workflow", Description: "third"})
	if err != nil {
		t.Fatalf("Create(third) error = %v", err)
	}

	page, err := f.svc.List(t.Context(), 1, "", "", 1, 20)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if page.Total != 3 || len(page.Items) != 3 || page.Page != 1 || page.PageSize != 20 {
		t.Fatalf("page = %+v", page)
	}
	if page.Items[0].ID != third.ID || page.Items[1].ID != second.ID || page.Items[2].ID != first.ID {
		t.Errorf("order = %v, want updatedAt desc", []int64{page.Items[0].ID, page.Items[1].ID, page.Items[2].ID})
	}

	// Keyword filter (case-insensitive substring on name).
	filtered, err := f.svc.List(t.Context(), 1, "beta", "", 1, 20)
	if err != nil || filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].ID != second.ID {
		t.Errorf("keyword filter = %+v, %v", filtered, err)
	}

	// Status filter.
	if _, err := f.svc.Publish(t.Context(), 1, first.ID, ""); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	published, err := f.svc.List(t.Context(), 1, "", StatusPublished, 1, 20)
	if err != nil || published.Total != 1 || published.Items[0].ID != first.ID || published.Items[0].PublishedVersion == nil || *published.Items[0].PublishedVersion != 1 {
		t.Errorf("published filter = %+v, %v", published, err)
	}
	drafts, err := f.svc.List(t.Context(), 1, "", StatusDraft, 1, 20)
	if err != nil || drafts.Total != 2 {
		t.Errorf("draft filter total = %d, want 2", drafts.Total)
	}

	// Pagination.
	p1, err := f.svc.List(t.Context(), 1, "", "", 1, 2)
	if err != nil || len(p1.Items) != 2 || p1.Total != 3 {
		t.Errorf("page1 = %+v, %v", p1, err)
	}
	p2, err := f.svc.List(t.Context(), 1, "", "", 2, 2)
	if err != nil || len(p2.Items) != 1 || p2.Total != 3 {
		t.Errorf("page2 = %+v, %v", p2, err)
	}
	p3, err := f.svc.List(t.Context(), 1, "", "", 3, 2)
	if err != nil || len(p3.Items) != 0 || p3.Items == nil {
		t.Errorf("page3 = %+v, %v", p3, err)
	}

	// Other user sees only their workflow.
	otherPage, err := f.svc.List(t.Context(), 2, "", "", 1, 20)
	if err != nil || otherPage.Total != 1 || otherPage.Items[0].Name != "other wf" {
		t.Errorf("other page = %+v, %v", otherPage, err)
	}

	// Validation errors.
	_, err = f.svc.List(t.Context(), 1, strings.Repeat("a", 101), "", 1, 20)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.List(t.Context(), 1, "", "invalid", 1, 20)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.List(t.Context(), 1, "", "", 0, 20)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.List(t.Context(), 1, "", "", 1, 0)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.List(t.Context(), 1, "", "", 1, 101)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
}

func TestServiceDelete(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "to delete"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := f.svc.Publish(t.Context(), 1, created.ID, ""); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	err = f.svc.Delete(t.Context(), 2, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)

	if err := f.svc.Delete(t.Context(), 1, created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	_, err = f.svc.Get(t.Context(), 1, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.GetDraft(t.Context(), 1, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.ListVersions(t.Context(), 1, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	err = f.svc.Delete(t.Context(), 1, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)

	// Soft-deleted workflow disappears from the list.
	page, err := f.svc.List(t.Context(), 1, "", "", 1, 20)
	if err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("list after delete = %+v, %v", page, err)
	}
	// Stored record keeps the offline state.
	stored := f.repo.wfs[created.ID]
	if stored.Status != StatusDraft || stored.PublishedVersionID != nil {
		t.Errorf("stored after delete = %+v", stored)
	}
}

func TestServiceDraftFlow(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "draft"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	draft, err := f.svc.GetDraft(t.Context(), 1, created.ID)
	if err != nil {
		t.Fatalf("GetDraft() error = %v", err)
	}
	if draft.Revision != 1 || draft.UpdatedAt != "2026-12-29T10:00:00.000Z" || len(draft.Definition) == 0 {
		t.Errorf("draft = %+v", draft)
	}

	f.advance(time.Minute)
	newDef := minimalCustomDef(t, "{{ start_1.q }}")
	result, err := f.svc.SaveDraft(t.Context(), 1, created.ID, newDef, 1)
	if err != nil {
		t.Fatalf("SaveDraft() error = %v", err)
	}
	if result.Revision != 2 || !result.Validation.Valid || len(result.Validation.Errors) != 0 {
		t.Errorf("SaveDraft() = %+v", result)
	}
	if result.UpdatedAt != "2026-12-29T10:01:00.000Z" {
		t.Errorf("UpdatedAt = %q", result.UpdatedAt)
	}
	stored, _ := f.svc.GetDraft(t.Context(), 1, created.ID)
	if stored.Revision != 2 || string(stored.Definition) != string(newDef) {
		t.Errorf("stored draft = %+v", stored)
	}

	// Business-invalid draft is saved and returns validation errors.
	invalidBusiness := defMissingEnd(t)
	invalidResult, err := f.svc.SaveDraft(t.Context(), 1, created.ID, invalidBusiness, 2)
	if err != nil {
		t.Fatalf("SaveDraft(business-invalid) error = %v", err)
	}
	if invalidResult.Revision != 3 || invalidResult.Validation.Valid {
		t.Errorf("business-invalid result = %+v", invalidResult)
	}
	if !hasValidationCode(invalidResult.Validation.Errors, definition.CodeMissingEnd) {
		t.Errorf("errors = %+v, want MISSING_END", invalidResult.Validation.Errors)
	}
	if invalidResult.Validation.Errors == nil {
		t.Error("errors slice is nil")
	}

	// Structurally invalid draft is rejected (40002) and does not bump revision.
	_, err = f.svc.SaveDraft(t.Context(), 1, created.ID, []byte(`{"schemaVersion":2,"nodes":[],"edges":[]}`), 3)
	errs := validationErrorsFrom(t, err)
	if !hasValidationCode(errs, definition.CodeSchemaInvalid) {
		t.Errorf("structural errors = %+v, want SCHEMA_INVALID", errs)
	}
	stored, _ = f.svc.GetDraft(t.Context(), 1, created.ID)
	if stored.Revision != 3 {
		t.Errorf("revision changed after rejected save: %d", stored.Revision)
	}

	// Empty/null definition rejected (40001 by service).
	_, err = f.svc.SaveDraft(t.Context(), 1, created.ID, nil, 3)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.SaveDraft(t.Context(), 1, created.ID, []byte("null"), 3)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)

	// Revision mismatch: 40902.
	_, err = f.svc.SaveDraft(t.Context(), 1, created.ID, newDef, 1)
	requireWorkflowAppError(t, err, 409, response.CodeRevisionConflict)

	// Ownership / missing.
	_, err = f.svc.SaveDraft(t.Context(), 2, created.ID, newDef, 3)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.SaveDraft(t.Context(), 1, 999, newDef, 1)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.GetDraft(t.Context(), 2, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
}

func TestServiceSaveDraftConcurrentRevision(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "concurrent"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	defA := minimalCustomDef(t, "{{ start_1.q }}")
	defB := minimalCustomDef(t, "A-{{ start_1.q }}")
	type outcome struct {
		err error
	}
	results := make(chan outcome, 2)
	var wg sync.WaitGroup
	for _, def := range [][]byte{defA, defB} {
		wg.Add(1)
		go func(def []byte) {
			defer wg.Done()
			_, err := f.svc.SaveDraft(context.Background(), 1, created.ID, def, 1)
			results <- outcome{err: err}
		}(def)
	}
	wg.Wait()
	close(results)

	success, conflicts := 0, 0
	for out := range results {
		if out.err == nil {
			success++
			continue
		}
		var appErr *response.AppError
		if errors.As(out.err, &appErr) && appErr.Code == response.CodeRevisionConflict {
			conflicts++
		} else {
			t.Errorf("unexpected save error: %v", out.err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("success=%d conflicts=%d, want 1 and 1", success, conflicts)
	}
	stored, _ := f.svc.GetDraft(t.Context(), 1, created.ID)
	if stored.Revision != 2 {
		t.Errorf("revision = %d, want 2", stored.Revision)
	}
}

func TestServiceValidateDefinition(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "validate"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	res, err := f.svc.ValidateDefinition(t.Context(), 1, created.ID, minimalCustomDef(t, "{{ start_1.q }}"))
	if err != nil || !res.Valid || len(res.Errors) != 0 {
		t.Fatalf("ValidateDefinition(valid) = %+v, %v", res, err)
	}
	if res.Errors == nil {
		t.Error("Errors is nil, want empty slice")
	}

	res, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, defMissingEnd(t))
	if err != nil || res.Valid || !hasValidationCode(res.Errors, definition.CodeMissingEnd) {
		t.Errorf("ValidateDefinition(invalid) = %+v, %v", res, err)
	}

	// Structural errors are reported in the same result (HTTP 200).
	res, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, []byte(`{bad`))
	if err != nil || res.Valid || !hasValidationCode(res.Errors, definition.CodeSchemaInvalid) {
		t.Errorf("ValidateDefinition(malformed) = %+v, %v", res, err)
	}

	// Model config ownership check uses the provider.
	res, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, defWithLLM(t, 1))
	if err != nil || !res.Valid {
		t.Errorf("ValidateDefinition(llm 1) = %+v, %v", res, err)
	}
	res, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, defWithLLM(t, 99))
	if err != nil || res.Valid || !hasValidationCode(res.Errors, definition.CodeModelConfigNotFound) {
		t.Errorf("ValidateDefinition(llm 99) = %+v, %v", res, err)
	}

	// Knowledge base ownership check (P2 provider returns configured set).
	res, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, defWithKB(t, 2))
	if err != nil || !res.Valid {
		t.Errorf("ValidateDefinition(kb 2) = %+v, %v", res, err)
	}
	res, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, defWithKB(t, 99))
	if err != nil || res.Valid || !hasValidationCode(res.Errors, definition.CodeKnowledgeBaseNotFound) {
		t.Errorf("ValidateDefinition(kb 99) = %+v, %v", res, err)
	}

	// Ownership and input errors.
	_, err = f.svc.ValidateDefinition(t.Context(), 2, created.ID, minimalCustomDef(t, "x"))
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, nil)
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, []byte("null"))
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)

	// Provider errors surface as internal errors.
	f.models.err = errors.New("modelconfig down")
	_, err = f.svc.ValidateDefinition(t.Context(), 1, created.ID, minimalCustomDef(t, "x"))
	if err == nil || !strings.Contains(err.Error(), "modelconfig down") {
		t.Errorf("provider error = %v", err)
	}
	f.models.err = nil
}

func TestServicePublishAndVersions(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "publish me"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	// Before publishing: offline returns 40901.
	_, err = f.svc.Offline(t.Context(), 1, created.ID)
	requireWorkflowAppError(t, err, 409, response.CodeConflict)

	f.advance(time.Minute)
	v1, err := f.svc.Publish(t.Context(), 1, created.ID, "first release")
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	if v1.Version != 1 || v1.VersionID != 1 || v1.PublishedAt != "2026-12-29T10:01:00.000Z" {
		t.Errorf("publish v1 = %+v", v1)
	}
	detail, err := f.svc.Get(t.Context(), 1, created.ID)
	if err != nil || detail.Status != StatusPublished || detail.PublishedVersion == nil || *detail.PublishedVersion != 1 {
		t.Fatalf("detail after publish = %+v, %v", detail, err)
	}

	// Change draft and publish again; versions are immutable snapshots.
	defV2 := minimalCustomDef(t, "v2-{{ start_1.q }}")
	if _, err := f.svc.SaveDraft(t.Context(), 1, created.ID, defV2, 1); err != nil {
		t.Fatalf("SaveDraft() error = %v", err)
	}
	f.advance(time.Minute)
	v2, err := f.svc.Publish(t.Context(), 1, created.ID, "second release")
	if err != nil {
		t.Fatalf("Publish(v2) error = %v", err)
	}
	if v2.Version != 2 || v2.VersionID != 2 {
		t.Errorf("publish v2 = %+v", v2)
	}
	detail, _ = f.svc.Get(t.Context(), 1, created.ID)
	if *detail.PublishedVersion != 2 {
		t.Errorf("publishedVersion = %d, want 2", *detail.PublishedVersion)
	}

	versions, err := f.svc.ListVersions(t.Context(), 1, created.ID)
	if err != nil || len(versions) != 2 {
		t.Fatalf("ListVersions() = %+v, %v", versions, err)
	}
	if versions[0].Version != 2 || versions[1].Version != 1 || versions[0].Changelog != "second release" || versions[1].Changelog != "first release" || versions[0].CreatedBy != 1 {
		t.Errorf("versions = %+v", versions)
	}

	gotV1, err := f.svc.GetVersion(t.Context(), 1, created.ID, 1)
	if err != nil {
		t.Fatalf("GetVersion(1) error = %v", err)
	}
	if gotV1.ID != 1 || gotV1.Version != 1 || string(gotV1.Definition) != string(definition.DefaultDefinition()) {
		t.Errorf("version 1 = id %d version %d def %s", gotV1.ID, gotV1.Version, gotV1.Definition)
	}
	gotV2, err := f.svc.GetVersion(t.Context(), 1, created.ID, 2)
	if err != nil || string(gotV2.Definition) != string(defV2) {
		t.Errorf("version 2 def = %s, err = %v", gotV2.Definition, err)
	}
	_, err = f.svc.GetVersion(t.Context(), 1, created.ID, 99)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.GetVersion(t.Context(), 2, created.ID, 1)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.ListVersions(t.Context(), 2, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)

	// Offline keeps versions and clears publishedVersion.
	f.advance(time.Minute)
	offline, err := f.svc.Offline(t.Context(), 1, created.ID)
	if err != nil || offline.Status != StatusDraft || offline.PublishedVersion != nil {
		t.Fatalf("Offline() = %+v, %v", offline, err)
	}
	versions, _ = f.svc.ListVersions(t.Context(), 1, created.ID)
	if len(versions) != 2 {
		t.Errorf("versions after offline = %d, want 2", len(versions))
	}
	_, err = f.svc.Offline(t.Context(), 1, created.ID)
	requireWorkflowAppError(t, err, 409, response.CodeConflict)

	// Publishing after offline continues the version sequence (no reuse).
	v3, err := f.svc.Publish(t.Context(), 1, created.ID, "")
	if err != nil || v3.Version != 3 || v3.VersionID != 3 {
		t.Errorf("publish after offline = %+v, %v", v3, err)
	}
}

func TestServicePublishValidationErrors(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "publish invalid"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := f.svc.SaveDraft(t.Context(), 1, created.ID, defMissingEnd(t), 1); err != nil {
		t.Fatalf("SaveDraft() error = %v", err)
	}
	_, err = f.svc.Publish(t.Context(), 1, created.ID, "")
	errs := validationErrorsFrom(t, err)
	if !hasValidationCode(errs, definition.CodeMissingEnd) {
		t.Errorf("errors = %+v, want MISSING_END", errs)
	}
	versions, _ := f.svc.ListVersions(t.Context(), 1, created.ID)
	if len(versions) != 0 {
		t.Errorf("versions = %d, want 0 after failed publish", len(versions))
	}

	// Resource validation failure on publish.
	if _, err := f.svc.SaveDraft(t.Context(), 1, created.ID, defWithLLM(t, 99), 2); err != nil {
		t.Fatalf("SaveDraft(llm 99) error = %v", err)
	}
	_, err = f.svc.Publish(t.Context(), 1, created.ID, "")
	errs = validationErrorsFrom(t, err)
	if !hasValidationCode(errs, definition.CodeModelConfigNotFound) {
		t.Errorf("errors = %+v, want MODEL_CONFIG_NOT_FOUND", errs)
	}

	// Changelog validation and ownership.
	_, err = f.svc.Publish(t.Context(), 1, created.ID, strings.Repeat("a", 501))
	requireWorkflowAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Publish(t.Context(), 2, created.ID, "")
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.Publish(t.Context(), 1, 999, "")
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
}

func TestServicePublishConcurrent(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "concurrent publish"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	const workers = 2
	versions := make(chan int, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := f.svc.Publish(context.Background(), 1, created.ID, "")
			if err != nil {
				errs <- err
				return
			}
			versions <- res.Version
		}()
	}
	wg.Wait()
	close(versions)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent Publish() error = %v", err)
	}
	seen := map[int]bool{}
	for v := range versions {
		if seen[v] {
			t.Errorf("duplicate version %d", v)
		}
		seen[v] = true
	}
	if !seen[1] || !seen[2] {
		t.Errorf("versions = %v, want 1 and 2", seen)
	}
	list, err := f.svc.ListVersions(t.Context(), 1, created.ID)
	if err != nil || len(list) != 2 || list[0].Version != 2 || list[1].Version != 1 {
		t.Errorf("ListVersions() = %+v, %v", list, err)
	}
	detail, _ := f.svc.Get(t.Context(), 1, created.ID)
	if detail.PublishedVersion == nil || *detail.PublishedVersion != 2 {
		t.Errorf("publishedVersion = %v, want 2", detail.PublishedVersion)
	}
}

func TestServiceDuplicate(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "Source", Description: "source desc"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := f.svc.SaveDraft(t.Context(), 1, created.ID, minimalCustomDef(t, "copied"), 1); err != nil {
		t.Fatalf("SaveDraft() error = %v", err)
	}
	if _, err := f.svc.Publish(t.Context(), 1, created.ID, ""); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	f.advance(time.Minute)
	dup, err := f.svc.Duplicate(t.Context(), 1, created.ID)
	if err != nil {
		t.Fatalf("Duplicate() error = %v", err)
	}
	if dup.ID == created.ID || dup.Name != "Source 副本" || dup.Description != "source desc" {
		t.Errorf("dup = %+v", dup)
	}
	if dup.Status != StatusDraft || dup.PublishedVersion != nil || dup.DraftRevision != 1 {
		t.Errorf("dup state = %+v", dup)
	}
	dupDraft, err := f.svc.GetDraft(t.Context(), 1, dup.ID)
	if err != nil || string(dupDraft.Definition) != string(minimalCustomDef(t, "copied")) {
		t.Errorf("dup draft = %+v, %v", dupDraft, err)
	}
	if len(dup.InputSchema) != 1 || dup.InputSchema[0].Name != "q" {
		t.Errorf("dup inputSchema = %+v", dup.InputSchema)
	}

	// Name truncation to 100 runes.
	longName := strings.Repeat("名", 100)
	long, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: longName})
	if err != nil {
		t.Fatalf("Create(long) error = %v", err)
	}
	longDup, err := f.svc.Duplicate(t.Context(), 1, long.ID)
	if err != nil {
		t.Fatalf("Duplicate(long) error = %v", err)
	}
	if n := len([]rune(longDup.Name)); n != 100 {
		t.Errorf("long dup name runes = %d, want 100", n)
	}
	if !strings.HasSuffix(longDup.Name, " 副本") {
		t.Errorf("truncated name = %q, want suffix ' 副本' preserved", longDup.Name)
	}

	_, err = f.svc.Duplicate(t.Context(), 2, created.ID)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.Duplicate(t.Context(), 1, 999)
	requireWorkflowAppError(t, err, 404, response.CodeNotFound)
}

func TestBuildInputSchema(t *testing.T) {
	t.Parallel()
	t.Run("extracts inputs with defaults", func(t *testing.T) {
		raw := []byte(`{"schemaVersion":1,"nodes":[{"id":"start_1","type":"start","config":{"inputs":[
			{"name":"question","type":"string","required":true,"description":"问题"},
			{"name":"topK","type":"number","default":3},
			{"name":"flag","type":"boolean","default":null}
		]}}],"edges":[]}`)
		schema := buildInputSchema(raw)
		if len(schema) != 3 {
			t.Fatalf("schema = %+v", schema)
		}
		if schema[0].Name != "question" || schema[0].Description != "问题" || !schema[0].Required || schema[0].Default != nil {
			t.Errorf("schema[0] = %+v", schema[0])
		}
		if string(schema[1].Default) != "3" || schema[1].Required {
			t.Errorf("schema[1] = %+v (default %s)", schema[1], schema[1].Default)
		}
		if string(schema[2].Default) != "null" {
			t.Errorf("schema[2].Default = %q, want null", schema[2].Default)
		}
	})
	t.Run("invalid json yields empty slice", func(t *testing.T) {
		schema := buildInputSchema([]byte(`{bad`))
		if schema == nil || len(schema) != 0 {
			t.Errorf("schema = %#v, want non-nil empty", schema)
		}
	})
	t.Run("no start node yields empty slice", func(t *testing.T) {
		schema := buildInputSchema([]byte(`{"schemaVersion":1,"nodes":[{"id":"e","type":"end","config":{"outputs":[{"name":"r","value":"x"}]}}],"edges":[]}`))
		if schema == nil || len(schema) != 0 {
			t.Errorf("schema = %#v, want non-nil empty", schema)
		}
	})
	t.Run("invalid start config yields empty slice", func(t *testing.T) {
		schema := buildInputSchema([]byte(`{"schemaVersion":1,"nodes":[{"id":"s","type":"start","config":{"inputs":[]}}],"edges":[]}`))
		if len(schema) != 0 {
			t.Errorf("schema = %#v, want empty", schema)
		}
	})
}

func TestDuplicateName(t *testing.T) {
	t.Parallel()
	if got := duplicateName("abc"); got != "abc 副本" {
		t.Errorf("duplicateName(abc) = %q", got)
	}
	if got := duplicateName(strings.Repeat("a", 100)); len([]rune(got)) != 100 {
		t.Errorf("duplicateName(100 chars) length = %d", len([]rune(got)))
	}
}
