//go:build integration

package execution

import (
	"testing"
	"time"
)

func TestRepoIntegration_RunChecklistItems(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	repo := NewRepo(db)

	base := time.Now().UTC().Truncate(time.Millisecond)
	run := &WorkflowRun{
		WorkflowID:         int64(920000 + time.Now().Nanosecond()%90000),
		RunMode:            "debug",
		TriggerSource:      "web_debug",
		TriggeredBy:        1,
		DefinitionSnapshot: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
		Status:             "succeeded",
		Input:              JSONBlob(`{"q":"hi"}`),
		Output:             JSONBlob(`{"tasks":[{"id":"day1-t1","title":"t1"},{"id":"day2-t2","title":"t2"}]}`),
		CreatedAt:          base,
		UpdatedAt:          base,
	}
	if err := repo.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun() error = %v (did you run `make migrate`?)", err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM workflow_runs WHERE id = ?", run.ID).Error; err != nil {
			t.Logf("cleanup run: %v", err)
		}
	})

	ids, err := repo.ListChecklistTaskIDs(ctx, run.ID)
	if err != nil || len(ids) != 0 {
		t.Fatalf("ListChecklistTaskIDs(empty) = %v, %v", ids, err)
	}

	// Insert then idempotent upsert updates checked_at/updated_at, keeping created_at.
	if err := repo.UpsertChecklistItem(ctx, &RunChecklistItem{
		RunID: run.ID, TaskID: "day1-t1", CheckedAt: base, CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatalf("UpsertChecklistItem(insert) error = %v", err)
	}
	later := base.Add(time.Second)
	if err := repo.UpsertChecklistItem(ctx, &RunChecklistItem{
		RunID: run.ID, TaskID: "day1-t1", CheckedAt: later, CreatedAt: later, UpdatedAt: later,
	}); err != nil {
		t.Fatalf("UpsertChecklistItem(update) error = %v", err)
	}
	ids, err = repo.ListChecklistTaskIDs(ctx, run.ID)
	if err != nil || len(ids) != 1 || ids[0] != "day1-t1" {
		t.Fatalf("ListChecklistTaskIDs = %v, %v", ids, err)
	}
	var stored RunChecklistItem
	if err := db.Where("run_id = ? AND task_id = ?", run.ID, "day1-t1").First(&stored).Error; err != nil {
		t.Fatalf("query stored checklist item: %v", err)
	}
	if !stored.CreatedAt.Equal(base) || !stored.CheckedAt.Equal(later) || !stored.UpdatedAt.Equal(later) {
		t.Errorf("stored item = %+v, want created=%v checked/updated=%v", stored, base, later)
	}

	if err := repo.UpsertChecklistItem(ctx, &RunChecklistItem{
		RunID: run.ID, TaskID: "day2-t2", CheckedAt: later, CreatedAt: later, UpdatedAt: later,
	}); err != nil {
		t.Fatalf("UpsertChecklistItem(second task) error = %v", err)
	}
	ids, err = repo.ListChecklistTaskIDs(ctx, run.ID)
	if err != nil || len(ids) != 2 || ids[0] != "day1-t1" || ids[1] != "day2-t2" {
		t.Errorf("ListChecklistTaskIDs = %v, %v", ids, err)
	}

	// Delete is idempotent.
	if err := repo.DeleteChecklistItem(ctx, run.ID, "day1-t1"); err != nil {
		t.Fatalf("DeleteChecklistItem() error = %v", err)
	}
	if err := repo.DeleteChecklistItem(ctx, run.ID, "day1-t1"); err != nil {
		t.Errorf("second DeleteChecklistItem() error = %v", err)
	}
	if err := repo.DeleteChecklistItem(ctx, run.ID, "missing"); err != nil {
		t.Errorf("DeleteChecklistItem(missing) error = %v", err)
	}
	ids, err = repo.ListChecklistTaskIDs(ctx, run.ID)
	if err != nil || len(ids) != 1 || ids[0] != "day2-t2" {
		t.Errorf("ListChecklistTaskIDs after delete = %v, %v", ids, err)
	}

	// Deleting the run cascades to checklist rows.
	if err := db.Delete(&WorkflowRun{}, run.ID).Error; err != nil {
		t.Fatalf("delete run: %v", err)
	}
	var count int64
	if err := db.Model(&RunChecklistItem{}).Where("run_id = ?", run.ID).Count(&count).Error; err != nil {
		t.Fatalf("count checklist rows: %v", err)
	}
	if count != 0 {
		t.Errorf("checklist rows after run delete = %d, want 0", count)
	}
}
