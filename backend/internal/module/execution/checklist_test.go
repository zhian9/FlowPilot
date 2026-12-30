package execution

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/response"
)

const validChecklistOutput = `{"answer":"ok","tasks":[
	{"id":"day1-t1","title":"任务1","date":"Day 1","detail":"说明"},
	{"id":"day1.t1","title":"任务2"},
	{"id":"aaa_bbb:ccc","title":"任务3","date":"","detail":""}
]}`

func setExecNow(f *execFixture, now time.Time) {
	f.nowMu.Lock()
	f.now = now
	f.nowMu.Unlock()
}

func seedChecklistRun(f *execFixture, id int64, output string) {
	f.repo.seedRun(&WorkflowRun{
		ID: id, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 2,
		Status: "succeeded", Input: JSONBlob(`{"q":"hi"}`), Output: JSONBlob(output),
		CreatedAt: f.now, UpdatedAt: f.now,
	})
}

func TestParseRunChecklistTasks(t *testing.T) {
	t.Parallel()
	valid := []string{
		validChecklistOutput,
		`{"tasks":[]}`,
		`{"tasks":[{"id":"a","title":"t","extra":1}]}`,
		`{"tasks":[{"id":"A_b.c:d-9","title":"标题","date":"","detail":""}]}`,
	}
	for i, raw := range valid {
		if _, err := parseRunChecklistTasks([]byte(raw)); err != nil {
			t.Errorf("valid[%d] error = %v", i, err)
		}
	}

	// 200 tasks are allowed; 201 are rejected.
	var tasks []string
	for i := 0; i < 200; i++ {
		tasks = append(tasks, fmt.Sprintf(`{"id":"t%d","title":"title"}`, i))
	}
	raw200 := `{"tasks":[` + strings.Join(tasks, ",") + `]}`
	if _, err := parseRunChecklistTasks([]byte(raw200)); err != nil {
		t.Errorf("200 tasks error = %v", err)
	}
	tasks = append(tasks, `{"id":"t200","title":"title"}`)
	raw201 := `{"tasks":[` + strings.Join(tasks, ",") + `]}`
	if _, err := parseRunChecklistTasks([]byte(raw201)); err == nil {
		t.Error("201 tasks error = nil, want error")
	}

	longTitle := strings.Repeat("a", 201)
	longDate := strings.Repeat("a", 65)
	longDetail := strings.Repeat("a", 1001)
	invalid := map[string]string{
		"empty":              "",
		"not json":           "{bad",
		"null root":          "null",
		"array root":         "[]",
		"string root":        `"x"`,
		"missing tasks":      `{"answer":"ok"}`,
		"tasks null":         `{"tasks":null}`,
		"tasks object":       `{"tasks":{}}`,
		"tasks string":       `{"tasks":"x"}`,
		"item not object":    `{"tasks":[1]}`,
		"item null":          `{"tasks":[null]}`,
		"missing id":         `{"tasks":[{"title":"t"}]}`,
		"id number":          `{"tasks":[{"id":1,"title":"t"}]}`,
		"id null":            `{"tasks":[{"id":null,"title":"t"}]}`,
		"id empty":           `{"tasks":[{"id":"","title":"t"}]}`,
		"id invalid char":    `{"tasks":[{"id":"bad id","title":"t"}]}`,
		"id slash":           `{"tasks":[{"id":"a/b","title":"t"}]}`,
		"id chinese":         `{"tasks":[{"id":"任务","title":"t"}]}`,
		"id too long":        `{"tasks":[{"id":"` + strings.Repeat("a", 65) + `","title":"t"}]}`,
		"duplicate id":       `{"tasks":[{"id":"a","title":"t"},{"id":"a","title":"u"}]}`,
		"missing title":      `{"tasks":[{"id":"a"}]}`,
		"title null":         `{"tasks":[{"id":"a","title":null}]}`,
		"title number":       `{"tasks":[{"id":"a","title":1}]}`,
		"title empty":        `{"tasks":[{"id":"a","title":""}]}`,
		"title too long":     `{"tasks":[{"id":"a","title":"` + longTitle + `"}]}`,
		"date null":          `{"tasks":[{"id":"a","title":"t","date":null}]}`,
		"date number":        `{"tasks":[{"id":"a","title":"t","date":1}]}`,
		"date too long":      `{"tasks":[{"id":"a","title":"t","date":"` + longDate + `"}]}`,
		"detail null":        `{"tasks":[{"id":"a","title":"t","detail":null}]}`,
		"detail number":      `{"tasks":[{"id":"a","title":"t","detail":1}]}`,
		"detail too long":    `{"tasks":[{"id":"a","title":"t","detail":"` + longDetail + `"}]}`,
		"valid plus invalid": `{"tasks":[{"id":"a","title":"t"},{"id":"b","title":""}]}`,
	}
	for name, raw := range invalid {
		if _, err := parseRunChecklistTasks([]byte(raw)); err == nil {
			t.Errorf("%s: parseRunChecklistTasks() error = nil, want error", name)
		}
	}
}

func TestServiceGetChecklist(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	seedChecklistRun(f, 1, validChecklistOutput)

	// Trigger can read.
	got, err := f.svc.GetChecklist(t.Context(), 2, 1)
	if err != nil {
		t.Fatalf("GetChecklist(trigger) error = %v", err)
	}
	if got.CheckedTaskIDs == nil || len(got.CheckedTaskIDs) != 0 {
		t.Errorf("initial checklist = %+v, want non-nil empty", got)
	}
	// Workflow owner can read.
	if _, err := f.svc.GetChecklist(t.Context(), 1, 1); err != nil {
		t.Errorf("GetChecklist(owner) error = %v", err)
	}
	// Stranger and missing run -> 40401.
	_, err = f.svc.GetChecklist(t.Context(), 3, 1)
	requireExecAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.GetChecklist(t.Context(), 1, 999)
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Checked rows are returned.
	now := f.now
	_ = f.repo.UpsertChecklistItem(t.Context(), &RunChecklistItem{RunID: 1, TaskID: "day1.t1", CheckedAt: now, CreatedAt: now, UpdatedAt: now})
	_ = f.repo.UpsertChecklistItem(t.Context(), &RunChecklistItem{RunID: 1, TaskID: "day1-t1", CheckedAt: now, CreatedAt: now, UpdatedAt: now})
	got, err = f.svc.GetChecklist(t.Context(), 2, 1)
	if err != nil {
		t.Fatalf("GetChecklist() error = %v", err)
	}
	if len(got.CheckedTaskIDs) != 2 || got.CheckedTaskIDs[0] != "day1-t1" || got.CheckedTaskIDs[1] != "day1.t1" {
		t.Errorf("CheckedTaskIDs = %v", got.CheckedTaskIDs)
	}
}

func TestServiceToggleChecklistItem(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	base := f.now
	seedChecklistRun(f, 1, validChecklistOutput)
	originalOutput := string(f.repo.runs[1].Output)

	// Permissions: only the triggerer may modify; owner and strangers get 404.
	for _, uid := range []int64{1, 3} {
		_, err := f.svc.ToggleChecklistItem(t.Context(), uid, 1, "day1-t1", true)
		requireExecAppError(t, err, 404, response.CodeNotFound)
	}
	_, err := f.svc.ToggleChecklistItem(t.Context(), 2, 999, "day1-t1", true)
	requireExecAppError(t, err, 404, response.CodeNotFound)
	// Permission is checked before taskId validation.
	_, err = f.svc.ToggleChecklistItem(t.Context(), 1, 1, "bad id", true)
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Invalid taskId patterns.
	for _, taskID := range []string{"", "bad id", "a/b", strings.Repeat("a", 65), "任务", "a@b", "a+b"} {
		_, err := f.svc.ToggleChecklistItem(t.Context(), 2, 1, taskID, true)
		requireExecAppError(t, err, 400, response.CodeValidationFailed)
	}
	// Valid pattern but not present in output.
	_, err = f.svc.ToggleChecklistItem(t.Context(), 2, 1, "missing", true)
	requireExecAppError(t, err, 400, response.CodeValidationFailed)

	// Invalid outputs -> 40001.
	badOutputs := []string{
		"", "{bad", "null", "[]", `"x"`, `{"answer":"ok"}`,
		`{"tasks":null}`, `{"tasks":{}}`, `{"tasks":[1]}`, `{"tasks":[{"id":"x"}]}`,
		`{"tasks":[{"id":"day1-t1","title":""}]}`,
		`{"tasks":[{"id":"day1-t1","title":"a"},{"id":"day1-t1","title":"b"}]}`,
		`{"tasks":[{"id":"bad id","title":"a"}]}`,
		`{"tasks":[{"id":"a","title":"t","date":null}]}`,
	}
	for i, out := range badOutputs {
		runID := int64(100 + i)
		seedChecklistRun(f, runID, out)
		_, err := f.svc.ToggleChecklistItem(t.Context(), 2, runID, "day1-t1", true)
		requireExecAppError(t, err, 400, response.CodeValidationFailed)
	}
	// More than 200 tasks -> 40001.
	var many []string
	for i := 0; i < 201; i++ {
		many = append(many, fmt.Sprintf(`{"id":"t%d","title":"t"}`, i))
	}
	seedChecklistRun(f, 200, `{"tasks":[`+strings.Join(many, ",")+`]}`)
	_, err = f.svc.ToggleChecklistItem(t.Context(), 2, 200, "t0", true)
	requireExecAppError(t, err, 400, response.CodeValidationFailed)

	// Valid tasks with extra fields are accepted.
	seedChecklistRun(f, 201, `{"tasks":[{"id":"ok-id","title":"标题","extra":1}]}`)
	res, err := f.svc.ToggleChecklistItem(t.Context(), 2, 201, "ok-id", true)
	if err != nil || !res.Checked {
		t.Fatalf("ToggleChecklistItem(extra field) = %+v, %v", res, err)
	}

	// Check idempotently, updating checked_at/updated_at while keeping created_at.
	setExecNow(f, base)
	res, err = f.svc.ToggleChecklistItem(t.Context(), 2, 1, "day1-t1", true)
	if err != nil {
		t.Fatalf("ToggleChecklistItem(true) error = %v", err)
	}
	wantUpdated := "2026-12-29T10:00:00.000Z"
	if res.TaskID != "day1-t1" || !res.Checked || res.UpdatedAt != wantUpdated {
		t.Errorf("toggle result = %+v", res)
	}
	item := f.repo.checklistItem(1, "day1-t1")
	if item == nil || !item.CheckedAt.Equal(base) || !item.CreatedAt.Equal(base) || !item.UpdatedAt.Equal(base) {
		t.Fatalf("stored item = %+v", item)
	}

	next := base.Add(5 * time.Second)
	setExecNow(f, next)
	res, err = f.svc.ToggleChecklistItem(t.Context(), 2, 1, "day1-t1", true)
	if err != nil {
		t.Fatalf("second ToggleChecklistItem(true) error = %v", err)
	}
	if res.UpdatedAt != "2026-12-29T10:00:05.000Z" {
		t.Errorf("updatedAt = %q", res.UpdatedAt)
	}
	item = f.repo.checklistItem(1, "day1-t1")
	if item == nil || !item.CheckedAt.Equal(next) || !item.UpdatedAt.Equal(next) || !item.CreatedAt.Equal(base) {
		t.Errorf("re-checked item = %+v", item)
	}
	got, err := f.svc.GetChecklist(t.Context(), 2, 1)
	if err != nil || len(got.CheckedTaskIDs) != 1 || got.CheckedTaskIDs[0] != "day1-t1" {
		t.Errorf("GetChecklist after check = %+v, %v", got, err)
	}

	// Uncheck idempotently deletes the row.
	uncheckAt := base.Add(10 * time.Second)
	setExecNow(f, uncheckAt)
	res, err = f.svc.ToggleChecklistItem(t.Context(), 2, 1, "day1-t1", false)
	if err != nil {
		t.Fatalf("ToggleChecklistItem(false) error = %v", err)
	}
	if res.TaskID != "day1-t1" || res.Checked || res.UpdatedAt != "2026-12-29T10:00:10.000Z" {
		t.Errorf("uncheck result = %+v", res)
	}
	if f.repo.checklistItem(1, "day1-t1") != nil {
		t.Error("row still exists after uncheck")
	}
	later := base.Add(15 * time.Second)
	setExecNow(f, later)
	res, err = f.svc.ToggleChecklistItem(t.Context(), 2, 1, "day1-t1", false)
	if err != nil || res.Checked || res.UpdatedAt != "2026-12-29T10:00:15.000Z" {
		t.Errorf("second uncheck = %+v, %v", res, err)
	}
	got, _ = f.svc.GetChecklist(t.Context(), 2, 1)
	if len(got.CheckedTaskIDs) != 0 {
		t.Errorf("checklist after uncheck = %+v", got)
	}
	// run.output is never modified.
	if string(f.repo.runs[1].Output) != originalOutput {
		t.Errorf("run output changed: %s", f.repo.runs[1].Output)
	}
}

func TestExecutionAPI_Checklist(t *testing.T) {
	t.Parallel()
	r, f, _, _ := newExecTestRouter(t, 0)
	f.setWorkflow(draftSource(t, 10, 1))
	seedChecklistRun(f, 1, validChecklistOutput)
	seedChecklistRun(f, 2, `{"answer":"ok","tasks":[]}`)

	// GET list initial empty for viewable users; unauthorized/stranger/missing.
	w := execRequest(t, r, http.MethodGet, "/api/v1/runs/1/checklist", 2, nil)
	env := requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	page := decodeExecMap(t, env.Data)
	if ids, ok := page["checkedTaskIds"].([]any); !ok || len(ids) != 0 {
		t.Errorf("initial checklist data = %v", page)
	}
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/checklist", 1, nil)
	requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/checklist", 3, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/999/checklist", 2, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/abc/checklist", 2, nil)
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/checklist", 0, nil)
	requireExecEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)

	// PUT checked=true (encoded taskId in the path is URL-decoded).
	w = execRequest(t, r, http.MethodPut, "/api/v1/runs/1/checklist/day1%2Et1", 2, []byte(`{"checked":true}`))
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	res := decodeExecMap(t, env.Data)
	if res["taskId"] != "day1.t1" || res["checked"] != true ||
		res["updatedAt"] != "2026-12-29T10:00:00.000Z" {
		t.Errorf("toggle true = %v", res)
	}
	// Idempotent repeat and GET reflects it for both trigger and owner.
	w = execRequest(t, r, http.MethodPut, "/api/v1/runs/1/checklist/day1.t1", 2, []byte(`{"checked":true}`))
	requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/checklist", 2, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	page = decodeExecMap(t, env.Data)
	ids := page["checkedTaskIds"].([]any)
	if len(ids) != 1 || ids[0] != "day1.t1" {
		t.Errorf("checkedTaskIds = %v", ids)
	}
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/checklist", 1, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	if ids := decodeExecMap(t, env.Data)["checkedTaskIds"].([]any); len(ids) != 1 {
		t.Errorf("owner checklist = %v", ids)
	}

	// PUT checked=false deletes the row.
	w = execRequest(t, r, http.MethodPut, "/api/v1/runs/1/checklist/day1.t1", 2, []byte(`{"checked":false}`))
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	res = decodeExecMap(t, env.Data)
	if res["checked"] != false || res["updatedAt"] != "2026-12-29T10:00:00.000Z" {
		t.Errorf("toggle false = %v", res)
	}
	w = execRequest(t, r, http.MethodGet, "/api/v1/runs/1/checklist", 2, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	if ids := decodeExecMap(t, env.Data)["checkedTaskIds"].([]any); len(ids) != 0 {
		t.Errorf("checkedTaskIds after uncheck = %v", ids)
	}

	// Permission errors: owner (non-trigger), stranger, missing run.
	for _, tc := range []struct {
		path string
		user int64
	}{
		{path: "/api/v1/runs/1/checklist/day1-t1", user: 1},
		{path: "/api/v1/runs/1/checklist/day1-t1", user: 3},
		{path: "/api/v1/runs/999/checklist/day1-t1", user: 2},
		{path: "/api/v1/runs/abc/checklist/day1-t1", user: 2},
	} {
		w := execRequest(t, r, http.MethodPut, tc.path, tc.user, []byte(`{"checked":true}`))
		requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	}
	// Invalid taskId / taskId not in output / invalid output -> 40001.
	for _, path := range []string{
		"/api/v1/runs/1/checklist/missing",
		"/api/v1/runs/1/checklist/bad%20id",
		"/api/v1/runs/2/checklist/day1-t1",
	} {
		w := execRequest(t, r, http.MethodPut, path, 2, []byte(`{"checked":true}`))
		requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	}
	// bad request bodies -> 40001.
	for _, body := range []string{``, `{bad`, `{}`, `{"checked":null}`, `{"checked":"true"}`, `{"checked":1}`} {
		w := execRequest(t, r, http.MethodPut, "/api/v1/runs/1/checklist/day1-t1", 2, []byte(body))
		requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	}
	// Unauthenticated.
	w = execRequest(t, r, http.MethodPut, "/api/v1/runs/1/checklist/day1-t1", 0, []byte(`{"checked":true}`))
	requireExecEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)

	// run.output must be untouched by all toggle operations.
	run, err := f.repo.FindRun(t.Context(), 1)
	if err != nil || string(run.Output) != validChecklistOutput {
		t.Errorf("run.output changed: %v, err=%v", run, err)
	}
}
