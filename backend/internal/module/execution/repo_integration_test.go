//go:build integration

package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"reflect"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"github.com/zhian9/FlowPilot/backend/internal/platform/mysql"
)

func openIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("MYSQL_DSN")
	if dsn == "" {
		dsn = "flowpilot:flowpilot_dev@tcp(127.0.0.1:3306)/flowpilot?charset=utf8mb4"
	}
	parsed, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse MYSQL_DSN: %v", err)
	}
	parsed.ParseTime = true
	parsed.Loc = time.UTC

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := mysql.Open(ctx, parsed.FormatDSN(), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("connect MySQL (integration tests need `make up && make migrate`): %v", err)
	}
	t.Cleanup(func() {
		if err := mysql.Close(db); err != nil {
			t.Logf("close mysql: %v", err)
		}
	})
	return db
}

// assertJSONEqual compares JSON semantically: MySQL normalizes JSON columns
// (key ordering and whitespace), so raw string comparison is not reliable.
func assertJSONEqual(t *testing.T, label string, got []byte, want string) {
	t.Helper()
	var gotVal, wantVal any
	if err := json.Unmarshal(got, &gotVal); err != nil {
		t.Fatalf("%s: invalid JSON %q: %v", label, string(got), err)
	}
	if err := json.Unmarshal([]byte(want), &wantVal); err != nil {
		t.Fatalf("%s: invalid expected JSON %q: %v", label, want, err)
	}
	if !reflect.DeepEqual(gotVal, wantVal) {
		t.Errorf("%s = %s, want JSON equivalent to %s", label, string(got), want)
	}
}

func TestRepoIntegration_RunLifecycle(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	repo := NewRepo(db)

	tag := time.Now().Nanosecond()
	wfID := int64(900000 + tag%100000)
	userID := int64(800000 + tag%100000)
	base := time.Now().UTC().Truncate(time.Millisecond)

	run := &WorkflowRun{
		WorkflowID:         wfID,
		RunMode:            "debug",
		TriggerSource:      "web_debug",
		TriggeredBy:        userID,
		DefinitionSnapshot: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
		Status:             "pending",
		Input:              JSONBlob(`{"q":"hi"}`),
		CreatedAt:          base,
		UpdatedAt:          base,
	}
	if err := repo.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun() error = %v (did you run `make migrate`?)", err)
	}
	runIDs := []int64{run.ID}
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM workflow_runs WHERE id IN ?", runIDs).Error; err != nil {
			t.Logf("cleanup runs: %v", err)
		}
	})
	if run.ID <= 0 {
		t.Fatalf("CreateRun() did not assign ID")
	}

	loaded, err := repo.FindRun(ctx, run.ID)
	if err != nil || loaded.Status != "pending" {
		t.Fatalf("FindRun() = %+v, %v", loaded, err)
	}
	assertJSONEqual(t, "FindRun().Input", loaded.Input, `{"q":"hi"}`)
	if _, err := repo.FindRun(ctx, 1<<60); err != ErrNotFound {
		t.Errorf("FindRun(missing) error = %v, want ErrNotFound", err)
	}
	active, err := repo.CountActiveRuns(ctx, userID)
	if err != nil || active < 1 {
		t.Errorf("CountActiveRuns() = %d, %v", active, err)
	}
	daily, err := repo.CountRunsCreatedSince(ctx, userID, base.Add(-time.Minute))
	if err != nil || daily < 1 {
		t.Errorf("CountRunsCreatedSince() = %d, %v", daily, err)
	}
	dailyOld, err := repo.CountRunsCreatedSince(ctx, userID, base.Add(time.Minute))
	if err != nil || dailyOld != 0 {
		t.Errorf("CountRunsCreatedSince(future) = %d, %v", dailyOld, err)
	}

	// pending -> running is conditional.
	now := base.Add(time.Second)
	ok, err := repo.MarkRunRunning(ctx, run.ID, now)
	if err != nil || !ok {
		t.Fatalf("MarkRunRunning() = %v, %v; want true", ok, err)
	}
	ok, err = repo.MarkRunRunning(ctx, run.ID, now)
	if err != nil || ok {
		t.Errorf("second MarkRunRunning() = %v, %v; want false", ok, err)
	}
	loaded, _ = repo.FindRun(ctx, run.ID)
	if loaded.Status != "running" || loaded.StartedAt == nil || !loaded.StartedAt.Equal(now) {
		t.Errorf("running run = %+v", loaded)
	}

	// Node runs: ensure, start, finish, reset interrupted.
	seeds := []NodeSeed{{NodeID: "start_1", NodeType: "start", NodeName: "开始"}, {NodeID: "llm_1", NodeType: "llm", NodeName: "LLM"}, {NodeID: "end_1", NodeType: "end", NodeName: "结束"}}
	if err := repo.EnsureNodeRuns(ctx, run.ID, seeds, now); err != nil {
		t.Fatalf("EnsureNodeRuns() error = %v", err)
	}
	nodeRuns, err := repo.ListNodeRuns(ctx, run.ID)
	if err != nil || len(nodeRuns) != 3 {
		t.Fatalf("ListNodeRuns() = %d, %v; want 3", len(nodeRuns), err)
	}
	for _, nr := range nodeRuns {
		if nr.Status != "pending" || nr.Attempt != 0 {
			t.Errorf("initial node run = %+v", nr)
		}
	}
	startedAt := now
	llmID, err := repo.NodeRunStarted(ctx, run.ID, NodeRunStart{
		NodeID: "llm_1", NodeType: "llm", NodeName: "LLM", Attempt: 1, StartedAt: &startedAt, At: now.Add(time.Millisecond),
	})
	if err != nil || llmID <= 0 {
		t.Fatalf("NodeRunStarted() = %d, %v", llmID, err)
	}
	finishedAt := now.Add(time.Second)
	dur := int64(1000)
	if err := repo.NodeRunFinished(ctx, run.ID, NodeRunFinish{
		NodeRunID: llmID, NodeID: "llm_1", NodeType: "llm", NodeName: "LLM", Status: "succeeded", Attempt: 1,
		Input: []byte(`{"prompt":"hi"}`), Output: []byte(`{"text":"L"}`), OutputTruncated: false,
		StartedAt: &startedAt, FinishedAt: &finishedAt, DurationMs: &dur, At: finishedAt,
	}); err != nil {
		t.Fatalf("NodeRunFinished() error = %v", err)
	}
	nodeRuns, _ = repo.ListNodeRuns(ctx, run.ID)
	var llm *NodeRun
	for i := range nodeRuns {
		if nodeRuns[i].NodeID == "llm_1" {
			llm = &nodeRuns[i]
		}
	}
	if llm == nil || llm.ID != llmID || llm.Status != "succeeded" || llm.OutputTruncated {
		t.Fatalf("finished llm node run = %+v", llm)
	}
	assertJSONEqual(t, "llm.Output", llm.Output, `{"text":"L"}`)

	// Simulate crash: start another node, then EnsureNodeRuns resets running
	// rows to pending while preserving succeeded rows.
	endID, err := repo.NodeRunStarted(ctx, run.ID, NodeRunStart{
		NodeID: "end_1", NodeType: "end", NodeName: "结束", Attempt: 2, StartedAt: &startedAt, At: now.Add(2 * time.Second),
	})
	if err != nil || endID <= 0 {
		t.Fatalf("NodeRunStarted(end) = %d, %v", endID, err)
	}
	if err := repo.EnsureNodeRuns(ctx, run.ID, seeds, now.Add(3*time.Second)); err != nil {
		t.Fatalf("EnsureNodeRuns(reset) error = %v", err)
	}
	nodeRuns, _ = repo.ListNodeRuns(ctx, run.ID)
	for _, nr := range nodeRuns {
		switch nr.NodeID {
		case "llm_1":
			if nr.Status != "succeeded" || nr.Attempt != 1 {
				t.Errorf("succeeded node was modified by reset: %+v", nr)
			}
			assertJSONEqual(t, "reset llm.Output", nr.Output, `{"text":"L"}`)
		case "end_1":
			if nr.Status != "pending" || nr.Attempt != 0 || nr.StartedAt != nil || nr.FinishedAt != nil || nr.DurationMs != nil {
				t.Errorf("running node was not reset: %+v", nr)
			}
		case "start_1":
			if nr.Status != "pending" {
				t.Errorf("start_1 should stay pending: %+v", nr)
			}
		}
	}

	// Logs: incremental pagination.
	for i := 0; i < 3; i++ {
		row := &RunLog{RunID: run.ID, NodeID: "llm_1", Level: "info", Message: fmt.Sprintf("log-%d", i), Fields: JSONBlob(`{"i":1}`), CreatedAt: base.Add(time.Duration(i) * time.Second)}
		if i == 0 {
			nrID := llmID
			row.NodeRunID = &nrID
		}
		if err := repo.AppendLog(ctx, row); err != nil {
			t.Fatalf("AppendLog() error = %v", err)
		}
		if row.ID <= 0 {
			t.Fatalf("AppendLog() did not assign ID")
		}
	}
	if count, err := repo.CountLogs(ctx, run.ID); err != nil || count != 3 {
		t.Errorf("CountLogs() = %d, %v", count, err)
	}
	logs, hasMore, err := repo.ListLogs(ctx, run.ID, 0, 2)
	if err != nil || len(logs) != 2 || !hasMore || logs[0].ID >= logs[1].ID {
		t.Fatalf("ListLogs(limit 2) = %d items, hasMore=%v, err=%v", len(logs), hasMore, err)
	}
	if logs[0].NodeRunID == nil || *logs[0].NodeRunID != llmID {
		t.Errorf("first log = %+v", logs[0])
	}
	assertJSONEqual(t, "logs[0].Fields", logs[0].Fields, `{"i":1}`)
	logs2, hasMore, err := repo.ListLogs(ctx, run.ID, logs[1].ID, 2)
	if err != nil || len(logs2) != 1 || hasMore {
		t.Errorf("ListLogs(after last) = %d items, hasMore=%v, err=%v", len(logs2), hasMore, err)
	}

	// Cancel flag.
	ok, err = repo.MarkCancelRequested(ctx, run.ID, now.Add(4*time.Second))
	if err != nil || !ok {
		t.Fatalf("MarkCancelRequested() = %v, %v", ok, err)
	}
	canceled, err := repo.IsCancelRequested(ctx, run.ID)
	if err != nil || !canceled {
		t.Errorf("IsCancelRequested() = %v, %v", canceled, err)
	}

	// Finalize running -> succeeded.
	output := JSONBlob(`{"result":"ok"}`)
	code := "RUN_TEST"
	message := "msg"
	ok, err = repo.FinalizeRun(ctx, run.ID, RunFinish{
		Status: "succeeded", Output: output, ErrorCode: nil, ErrorMessage: nil,
		FinishedAt: finishedAt, DurationMs: 1000,
	})
	if err != nil || !ok {
		t.Fatalf("FinalizeRun() = %v, %v", ok, err)
	}
	ok, err = repo.FinalizeRun(ctx, run.ID, RunFinish{Status: "failed", ErrorCode: &code, ErrorMessage: &message, FinishedAt: finishedAt, DurationMs: 1})
	if err != nil || ok {
		t.Errorf("second FinalizeRun() = %v, %v; want false", ok, err)
	}
	loaded, _ = repo.FindRun(ctx, run.ID)
	if loaded.Status != "succeeded" || loaded.FinishedAt == nil || loaded.DurationMs == nil || *loaded.DurationMs != 1000 || loaded.ErrorCode != nil {
		t.Errorf("finalized run = %+v", loaded)
	}
	assertJSONEqual(t, "finalized.Output", loaded.Output, `{"result":"ok"}`)
	// MarkCancelRequested on a terminal run returns false.
	ok, err = repo.MarkCancelRequested(ctx, run.ID, now)
	if err != nil || ok {
		t.Errorf("MarkCancelRequested(terminal) = %v, %v; want false", ok, err)
	}

	// Pending run canceled before claim.
	pending := &WorkflowRun{
		WorkflowID: wfID, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: userID,
		DefinitionSnapshot: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
		Status:             "pending", Input: JSONBlob(`{}`), CreatedAt: base, UpdatedAt: base,
	}
	if err := repo.CreateRun(ctx, pending); err != nil {
		t.Fatalf("CreateRun(pending) error = %v", err)
	}
	runIDs = append(runIDs, pending.ID)
	ok, err = repo.MarkPendingRunCanceled(ctx, pending.ID, now)
	if err != nil || !ok {
		t.Fatalf("MarkPendingRunCanceled() = %v, %v", ok, err)
	}
	loaded, _ = repo.FindRun(ctx, pending.ID)
	if loaded.Status != "canceled" || loaded.ErrorCode == nil || *loaded.ErrorCode != "RUN_CANCELED" || loaded.FinishedAt == nil {
		t.Errorf("canceled pending run = %+v", loaded)
	}
	ok, err = repo.MarkPendingRunCanceled(ctx, pending.ID, now)
	if err != nil || ok {
		t.Errorf("second MarkPendingRunCanceled() = %v, %v; want false", ok, err)
	}
}

func TestRepoIntegration_ListRunsVisibilityAndOrphans(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	repo := NewRepo(db)

	tag := time.Now().Nanosecond()
	uA := int64(700000 + tag%99999)
	uB := uA + 1
	wfA := int64(600000 + tag%99999)
	wfB := wfA + 1
	base := time.Now().UTC().Truncate(time.Millisecond)

	mk := func(wf int64, by int64, status string, createdAt time.Time) *WorkflowRun {
		run := &WorkflowRun{
			WorkflowID: wf, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: by,
			DefinitionSnapshot: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
			Status:             status, Input: JSONBlob(`{}`), CreatedAt: createdAt, UpdatedAt: createdAt,
		}
		if err := repo.CreateRun(ctx, run); err != nil {
			t.Fatalf("CreateRun() error = %v", err)
		}
		return run
	}
	r1 := mk(wfA, uB, "succeeded", base)                 // owner A, trigger B
	r2 := mk(wfB, uA, "pending", base.Add(time.Minute))  // owner B, trigger A (pending, recent)
	r3 := mk(wfB, uA, "pending", base.Add(-2*time.Hour)) // orphan candidate (old, pending)
	ids := []int64{r1.ID, r2.ID, r3.ID}
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM workflow_runs WHERE id IN ?", ids).Error; err != nil {
			t.Logf("cleanup runs: %v", err)
		}
	})

	// Owner A with owned workflow list [wfA] sees r1 (via ownership) and r2/r3 (via trigger).
	rows, total, err := repo.ListRuns(ctx, RunListFilter{
		UserID: uA, OwnedWorkflowIDs: []int64{wfA}, Page: 1, PageSize: 20,
	})
	if err != nil || total != 3 || len(rows) != 3 {
		t.Fatalf("ListRuns(owner A) = %d rows, total %d, err %v", len(rows), total, err)
	}
	// createdAt desc: r2, r1, r3.
	if rows[0].ID != r2.ID || rows[1].ID != r1.ID || rows[2].ID != r3.ID {
		t.Errorf("order = %d,%d,%d; want %d,%d,%d", rows[0].ID, rows[1].ID, rows[2].ID, r2.ID, r1.ID, r3.ID)
	}
	// List rows omit the large definition_snapshot/input/output columns.
	if len(rows[0].DefinitionSnapshot) != 0 || len(rows[0].Input) != 0 || len(rows[0].Output) != 0 {
		t.Errorf("list rows should not load definition/input/output: %+v", rows[0])
	}

	// scope=mine for A -> only runs triggered by A (r2, r3).
	mine, total, err := repo.ListRuns(ctx, RunListFilter{UserID: uA, MineOnly: true, Page: 1, PageSize: 20})
	if err != nil || total != 2 || len(mine) != 2 {
		t.Errorf("ListRuns(mine A) = %d rows, total %d, err %v", len(mine), total, err)
	}
	// User B owns wfB: sees r1 (trigger) + r2/r3 (owned workflow wfB).
	bRows, total, err := repo.ListRuns(ctx, RunListFilter{UserID: uB, OwnedWorkflowIDs: []int64{wfB}, Page: 1, PageSize: 20})
	if err != nil || total != 3 {
		t.Errorf("ListRuns(user B) = %d rows, total %d, err %v", len(bRows), total, err)
	}

	// Filters: workflowId, status, pagination.
	wfFilter, total, err := repo.ListRuns(ctx, RunListFilter{UserID: uA, OwnedWorkflowIDs: []int64{wfA}, WorkflowID: wfB, Page: 1, PageSize: 20})
	if err != nil || total != 2 || len(wfFilter) != 2 {
		t.Errorf("ListRuns(workflowId wfB) = %d rows, total %d, err %v", len(wfFilter), total, err)
	}
	statusFilter, total, err := repo.ListRuns(ctx, RunListFilter{UserID: uA, OwnedWorkflowIDs: []int64{wfA}, Status: "succeeded", Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(statusFilter) != 1 || statusFilter[0].ID != r1.ID {
		t.Errorf("ListRuns(status) = %+v, total %d, err %v", statusFilter, total, err)
	}
	page2, total, err := repo.ListRuns(ctx, RunListFilter{UserID: uA, OwnedWorkflowIDs: []int64{wfA}, Page: 2, PageSize: 2})
	if err != nil || total != 3 || len(page2) != 1 || page2[0].ID != r3.ID {
		t.Errorf("ListRuns(page 2) = %d rows, total %d, err %v", len(page2), total, err)
	}

	// Orphan pending scan: only pending runs created before cutoff.
	orphans, err := repo.ListOrphanPendingRuns(ctx, base.Add(-time.Minute), 50)
	if err != nil {
		t.Fatalf("ListOrphanPendingRuns() error = %v", err)
	}
	foundOld := false
	for _, id := range orphans {
		if id == r3.ID {
			foundOld = true
		}
		if id == r2.ID {
			t.Errorf("recent pending run %d must not be an orphan", r2.ID)
		}
	}
	if !foundOld {
		t.Errorf("orphan scan did not include old pending run %d: %v", r3.ID, orphans)
	}
}
