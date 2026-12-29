//go:build integration

package execution

import (
	"errors"
	"testing"
	"time"
)

func TestRepoIntegration_NodeApprovals(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	repo := NewRepo(db)

	tag := time.Now().Nanosecond()
	base := time.Now().UTC().Truncate(time.Millisecond)
	username := "approval_it_" + time.Now().Format("150405_000000")
	if len(username) > 32 {
		username = username[:32]
	}
	if err := db.Exec(
		"INSERT INTO users (username, nickname, created_at, updated_at) VALUES (?, ?, ?, ?)",
		username, "integration", base, base,
	).Error; err != nil {
		t.Fatalf("insert integration user: %v", err)
	}
	var userID int64
	if err := db.Raw("SELECT id FROM users WHERE username = ?", username).Scan(&userID).Error; err != nil || userID <= 0 {
		t.Fatalf("load integration user: id=%d err=%v", userID, err)
	}
	run := &WorkflowRun{
		WorkflowID:         int64(910000 + tag%90000),
		RunMode:            "debug",
		TriggerSource:      "web_debug",
		TriggeredBy:        userID,
		DefinitionSnapshot: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
		Status:             "running",
		Input:              JSONBlob(`{"q":"hi"}`),
		CreatedAt:          base,
		UpdatedAt:          base,
	}
	if err := repo.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.Exec("DELETE FROM workflow_runs WHERE id = ?", run.ID).Error
		_ = db.Exec("DELETE FROM users WHERE id = ?", userID).Error
	})

	// Missing approval.
	if _, err := repo.FindApprovalByRunNode(ctx, run.ID, "approval_1"); !errors.Is(err, ErrApprovalNotFound) {
		t.Errorf("FindApprovalByRunNode(missing) error = %v, want ErrApprovalNotFound", err)
	}

	// Create + unique conflict.
	approval := &NodeApproval{
		RunID: run.ID, NodeID: "approval_1", ApproverUserID: userID,
		Status: ApprovalStatusPending, Title: "确认退款", Description: "说明",
		DecisionComment: "", CreatedAt: base, UpdatedAt: base,
	}
	inserted, err := repo.CreateApproval(ctx, approval)
	if err != nil || !inserted || approval.ID <= 0 {
		t.Fatalf("CreateApproval() = %v, id=%d, err=%v", inserted, approval.ID, err)
	}
	dup := &NodeApproval{
		RunID: run.ID, NodeID: "approval_1", ApproverUserID: userID,
		Status: ApprovalStatusPending, Title: "重复", CreatedAt: base, UpdatedAt: base,
	}
	inserted, err = repo.CreateApproval(ctx, dup)
	if err != nil || inserted {
		t.Errorf("duplicate CreateApproval() = %v, err=%v, want false/nil", inserted, err)
	}
	loaded, err := repo.FindApprovalByRunNode(ctx, run.ID, "approval_1")
	if err != nil || loaded.ID != approval.ID || loaded.Title != "确认退款" || loaded.Status != ApprovalStatusPending {
		t.Fatalf("FindApprovalByRunNode() = %+v, %v", loaded, err)
	}

	// List filter by approver/status/runID.
	rows, total, err := repo.ListApprovals(ctx, ApprovalListFilter{ApproverUserID: userID, Status: ApprovalStatusPending, RunID: run.ID, Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != approval.ID {
		t.Errorf("ListApprovals(pending) = %d total=%d err=%v", len(rows), total, err)
	}
	rows, total, err = repo.ListApprovals(ctx, ApprovalListFilter{ApproverUserID: userID, Status: "", Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(rows) != 1 {
		t.Errorf("ListApprovals(all) = %d total=%d err=%v", len(rows), total, err)
	}

	// Conditional decision update (only pending succeeds).
	now := base.Add(time.Second)
	ok, err := repo.UpdateApprovalDecision(ctx, approval.ID, ApprovalStatusApproved, "同意", now)
	if err != nil || !ok {
		t.Fatalf("UpdateApprovalDecision() = %v, %v", ok, err)
	}
	ok, err = repo.UpdateApprovalDecision(ctx, approval.ID, ApprovalStatusRejected, "改", now)
	if err != nil || ok {
		t.Errorf("second UpdateApprovalDecision() = %v, %v; want false/nil", ok, err)
	}
	loaded, _ = repo.FindApprovalByID(ctx, approval.ID)
	if loaded.Status != ApprovalStatusApproved || loaded.DecisionComment != "同意" || loaded.DecidedAt == nil {
		t.Errorf("decided approval = %+v", loaded)
	}

	// Cancel only affects pending rows.
	canceled := &NodeApproval{
		RunID: run.ID, NodeID: "approval_2", ApproverUserID: userID,
		Status: ApprovalStatusPending, Title: "待取消", CreatedAt: base, UpdatedAt: base,
	}
	if inserted, err := repo.CreateApproval(ctx, canceled); err != nil || !inserted {
		t.Fatalf("CreateApproval(canceled) = %v, %v", inserted, err)
	}
	ok, err = repo.CancelApproval(ctx, canceled.ID, now.Add(time.Second))
	if err != nil || !ok {
		t.Fatalf("CancelApproval() = %v, %v", ok, err)
	}
	ok, err = repo.CancelApproval(ctx, canceled.ID, now.Add(2*time.Second))
	if err != nil || ok {
		t.Errorf("second CancelApproval() = %v, %v; want false/nil", ok, err)
	}
	loaded, _ = repo.FindApprovalByID(ctx, canceled.ID)
	if loaded.Status != ApprovalStatusCanceled || loaded.DecidedAt == nil {
		t.Errorf("canceled approval = %+v", loaded)
	}

	// Canceled -> pending reset.
	ok, err = repo.ResetApprovalToPending(ctx, canceled.ID, userID, "重审", "新说明", now.Add(3*time.Second))
	if err != nil || !ok {
		t.Fatalf("ResetApprovalToPending() = %v, %v", ok, err)
	}
	loaded, _ = repo.FindApprovalByID(ctx, canceled.ID)
	if loaded.Status != ApprovalStatusPending || loaded.Title != "重审" || loaded.Description != "新说明" ||
		loaded.DecisionComment != "" || loaded.DecidedAt != nil {
		t.Errorf("reset approval = %+v", loaded)
	}
	// Reset only applies to canceled rows.
	ok, err = repo.ResetApprovalToPending(ctx, canceled.ID, userID, "x", "", now)
	if err != nil || ok {
		t.Errorf("ResetApprovalToPending(non-canceled) = %v, %v; want false/nil", ok, err)
	}
}
