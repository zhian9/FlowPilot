package execution

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrNotFound is returned when a run does not exist.
var ErrNotFound = errors.New("run not found")

// ErrApprovalNotFound is returned when an approval does not exist.
var ErrApprovalNotFound = errors.New("approval not found")

// NodeSeed describes a node that must have a node_runs row before execution.
type NodeSeed struct {
	NodeID   string
	NodeType string
	NodeName string
}

// NodeRunStart is the data needed to mark a node attempt as running.
type NodeRunStart struct {
	NodeRunID int64
	NodeID    string
	NodeType  string
	NodeName  string
	Attempt   int
	StartedAt *time.Time
	At        time.Time
}

// NodeRunFinish is the terminal state of a node run.
type NodeRunFinish struct {
	NodeRunID       int64
	NodeID          string
	NodeType        string
	NodeName        string
	Status          string
	Attempt         int
	Input           []byte
	Output          []byte
	OutputTruncated bool
	ErrorCode       *string
	ErrorMessage    *string
	StartedAt       *time.Time
	FinishedAt      *time.Time
	DurationMs      *int64
	At              time.Time
}

// RunFinish is the terminal state of a workflow run.
type RunFinish struct {
	Status       string
	Output       []byte
	ErrorCode    *string
	ErrorMessage *string
	FinishedAt   time.Time
	DurationMs   int64
}

// RunListFilter filters the visible run list.
type RunListFilter struct {
	UserID           int64
	OwnedWorkflowIDs []int64
	MineOnly         bool
	WorkflowID       int64
	Status           string
	Page             int
	PageSize         int
}

// ApprovalListFilter filters the approval list for an approver.
type ApprovalListFilter struct {
	ApproverUserID int64
	Status         string // empty means all statuses
	RunID          int64  // 0 means no run filter
	Page           int
	PageSize       int
}

// Repo persists workflow_runs, node_runs and run_logs.
type Repo struct {
	db *gorm.DB
}

// NewRepo creates a Repo.
func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// CreateRun inserts run and populates its ID.
func (r *Repo) CreateRun(ctx context.Context, run *WorkflowRun) error {
	if err := r.db.WithContext(ctx).Create(run).Error; err != nil {
		return fmt.Errorf("insert workflow run: %w", err)
	}
	return nil
}

// CountActiveRuns counts pending/running runs triggered by userID.
func (r *Repo) CountActiveRuns(ctx context.Context, userID int64) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Where("triggered_by = ? AND status IN ?", userID, []string{"pending", "running"}).
		Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count active runs: %w", err)
	}
	return count, nil
}

// CountRunsCreatedSince counts runs triggered by userID created at/after since.
func (r *Repo) CountRunsCreatedSince(ctx context.Context, userID int64, since time.Time) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Where("triggered_by = ? AND created_at >= ?", userID, since).
		Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count daily runs: %w", err)
	}
	return count, nil
}

// FindRun returns a run by ID.
func (r *Repo) FindRun(ctx context.Context, id int64) (*WorkflowRun, error) {
	var run WorkflowRun
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find workflow run: %w", err)
	}
	return &run, nil
}

// ListRuns returns one page of visible runs ordered by createdAt desc and
// omits the large definition_snapshot/input/output columns.
func (r *Repo) ListRuns(ctx context.Context, f RunListFilter) ([]WorkflowRun, int64, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&WorkflowRun{})
		if f.MineOnly || len(f.OwnedWorkflowIDs) == 0 {
			q = q.Where("triggered_by = ?", f.UserID)
		} else {
			q = q.Where("(triggered_by = ? OR workflow_id IN ?)", f.UserID, f.OwnedWorkflowIDs)
		}
		if f.WorkflowID > 0 {
			q = q.Where("workflow_id = ?", f.WorkflowID)
		}
		if f.Status != "" {
			q = q.Where("status = ?", f.Status)
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count workflow runs: %w", err)
	}
	offset := (f.Page - 1) * f.PageSize
	var rows []WorkflowRun
	if err := base().
		Select("id, workflow_id, workflow_version_id, run_mode, trigger_source, triggered_by, status, error_code, error_message, cancel_requested_at, started_at, finished_at, duration_ms, created_at, updated_at").
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(f.PageSize).
		Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list workflow runs: %w", err)
	}
	return rows, total, nil
}

// ListNodeRuns returns all node_runs of a run ordered by startedAt asc
// (nulls last), then nodeId asc.
func (r *Repo) ListNodeRuns(ctx context.Context, runID int64) ([]NodeRun, error) {
	var rows []NodeRun
	if err := r.db.WithContext(ctx).
		Where("run_id = ?", runID).
		Order("started_at IS NULL, started_at ASC, node_id ASC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list node runs: %w", err)
	}
	return rows, nil
}

// ListLogs returns logs with id > afterID in ascending order and whether more
// rows exist beyond limit.
func (r *Repo) ListLogs(ctx context.Context, runID, afterID int64, limit int) ([]RunLog, bool, error) {
	var rows []RunLog
	if err := r.db.WithContext(ctx).
		Where("run_id = ? AND id > ?", runID, afterID).
		Order("id ASC").
		Limit(limit + 1).
		Find(&rows).Error; err != nil {
		return nil, false, fmt.Errorf("list run logs: %w", err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	return rows, hasMore, nil
}

// CountLogs returns the number of logs stored for a run.
func (r *Repo) CountLogs(ctx context.Context, runID int64) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&RunLog{}).Where("run_id = ?", runID).Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count run logs: %w", err)
	}
	return count, nil
}

// AppendLog inserts a run log row and fills its ID.
func (r *Repo) AppendLog(ctx context.Context, log *RunLog) error {
	if err := r.db.WithContext(ctx).Create(log).Error; err != nil {
		return fmt.Errorf("insert run log: %w", err)
	}
	return nil
}

// MarkCancelRequested records cancel_requested_at while the run is still
// pending/running. It returns true when a row was updated.
func (r *Repo) MarkCancelRequested(ctx context.Context, id int64, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Where("id = ? AND status IN ?", id, []string{"pending", "running"}).
		Updates(map[string]any{
			"cancel_requested_at": gorm.Expr("COALESCE(cancel_requested_at, ?)", now),
			"updated_at":          now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("mark run cancel requested: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// IsCancelRequested reports whether cancel_requested_at is set on the run.
func (r *Repo) IsCancelRequested(ctx context.Context, runID int64) (bool, error) {
	var row struct {
		CancelRequestedAt *time.Time `gorm:"column:cancel_requested_at"`
	}
	err := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Select("cancel_requested_at").
		Where("id = ?", runID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("check cancel requested: %w", err)
	}
	return row.CancelRequestedAt != nil, nil
}

// MarkRunRunning performs the conditional pending -> running transition.
// It returns false when the run is no longer pending.
func (r *Repo) MarkRunRunning(ctx context.Context, runID int64, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Where("id = ? AND status = ?", runID, "pending").
		Updates(map[string]any{
			"status":     "running",
			"started_at": gorm.Expr("COALESCE(started_at, ?)", now),
			"updated_at": now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("mark run running: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// MarkPendingRunCanceled finalizes a pending run that was canceled before a
// worker started executing it. It returns true when a row was updated.
func (r *Repo) MarkPendingRunCanceled(ctx context.Context, runID int64, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Where("id = ? AND status = ?", runID, "pending").
		Updates(map[string]any{
			"status":        "canceled",
			"error_code":    "RUN_CANCELED",
			"error_message": "运行已取消",
			"finished_at":   now,
			"updated_at":    now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("cancel pending run: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// EnsureNodeRuns inserts missing pending node_runs rows for seeds and resets
// interrupted running rows back to pending (clearing their attempt state).
func (r *Repo) EnsureNodeRuns(ctx context.Context, runID int64, seeds []NodeSeed, now time.Time) error {
	if len(seeds) > 0 {
		rows := make([]NodeRun, 0, len(seeds))
		for _, s := range seeds {
			rows = append(rows, NodeRun{
				RunID:     runID,
				NodeID:    s.NodeID,
				NodeType:  s.NodeType,
				NodeName:  s.NodeName,
				Status:    "pending",
				Attempt:   0,
				CreatedAt: now,
				UpdatedAt: now,
			})
		}
		if err := r.db.WithContext(ctx).
			Clauses(clause.OnConflict{DoNothing: true}).
			Create(&rows).Error; err != nil {
			return fmt.Errorf("initialize node runs: %w", err)
		}
	}
	res := r.db.WithContext(ctx).Model(&NodeRun{}).
		Where("run_id = ? AND status = ?", runID, "running").
		Updates(map[string]any{
			"status":           "pending",
			"attempt":          0,
			"input":            nil,
			"output":           nil,
			"output_truncated": false,
			"error_code":       nil,
			"error_message":    nil,
			"started_at":       nil,
			"finished_at":      nil,
			"duration_ms":      nil,
			"updated_at":       now,
		})
	if res.Error != nil {
		return fmt.Errorf("reset running node runs: %w", res.Error)
	}
	return nil
}

// NodeRunStarted marks a node attempt as running and returns the node_runs ID.
func (r *Repo) NodeRunStarted(ctx context.Context, runID int64, ev NodeRunStart) (int64, error) {
	var row NodeRun
	err := r.db.WithContext(ctx).Where("run_id = ? AND node_id = ?", runID, ev.NodeID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		created := &NodeRun{
			RunID:     runID,
			NodeID:    ev.NodeID,
			NodeType:  ev.NodeType,
			NodeName:  ev.NodeName,
			Status:    "running",
			Attempt:   ev.Attempt,
			StartedAt: ev.StartedAt,
			CreatedAt: ev.At,
			UpdatedAt: ev.At,
		}
		if createErr := r.db.WithContext(ctx).Create(created).Error; createErr != nil {
			return 0, fmt.Errorf("create node run: %w", createErr)
		}
		return created.ID, nil
	}
	if err != nil {
		return 0, fmt.Errorf("find node run: %w", err)
	}
	updates := map[string]any{
		"node_type":     ev.NodeType,
		"node_name":     ev.NodeName,
		"status":        "running",
		"attempt":       ev.Attempt,
		"started_at":    ev.StartedAt,
		"finished_at":   nil,
		"duration_ms":   nil,
		"error_code":    nil,
		"error_message": nil,
		"updated_at":    ev.At,
	}
	if err := r.db.WithContext(ctx).Model(&NodeRun{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		return 0, fmt.Errorf("update node run start: %w", err)
	}
	return row.ID, nil
}

// NodeRunFinished persists a terminal node state (inserting the row when it
// was not pre-created).
func (r *Repo) NodeRunFinished(ctx context.Context, runID int64, ev NodeRunFinish) error {
	var row NodeRun
	err := r.db.WithContext(ctx).Where("run_id = ? AND node_id = ?", runID, ev.NodeID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		created := &NodeRun{
			RunID:           runID,
			NodeID:          ev.NodeID,
			NodeType:        ev.NodeType,
			NodeName:        ev.NodeName,
			Status:          ev.Status,
			Attempt:         ev.Attempt,
			Input:           JSONBlob(ev.Input),
			Output:          JSONBlob(ev.Output),
			OutputTruncated: ev.OutputTruncated,
			ErrorCode:       ev.ErrorCode,
			ErrorMessage:    ev.ErrorMessage,
			StartedAt:       ev.StartedAt,
			FinishedAt:      ev.FinishedAt,
			DurationMs:      ev.DurationMs,
			CreatedAt:       ev.At,
			UpdatedAt:       ev.At,
		}
		if createErr := r.db.WithContext(ctx).Create(created).Error; createErr != nil {
			return fmt.Errorf("create node run: %w", createErr)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("find node run: %w", err)
	}
	updates := map[string]any{
		"node_type":        ev.NodeType,
		"node_name":        ev.NodeName,
		"status":           ev.Status,
		"attempt":          ev.Attempt,
		"input":            JSONBlob(ev.Input),
		"output":           JSONBlob(ev.Output),
		"output_truncated": ev.OutputTruncated,
		"error_code":       ev.ErrorCode,
		"error_message":    ev.ErrorMessage,
		"started_at":       ev.StartedAt,
		"finished_at":      ev.FinishedAt,
		"duration_ms":      ev.DurationMs,
		"updated_at":       ev.At,
	}
	if err := r.db.WithContext(ctx).Model(&NodeRun{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		return fmt.Errorf("update node run finish: %w", err)
	}
	return nil
}

// FinalizeRun performs the conditional running -> terminal update. It returns
// false if the run was not in running state.
func (r *Repo) FinalizeRun(ctx context.Context, runID int64, finish RunFinish) (bool, error) {
	updates := map[string]any{
		"status":        finish.Status,
		"output":        JSONBlob(finish.Output),
		"error_code":    finish.ErrorCode,
		"error_message": finish.ErrorMessage,
		"finished_at":   finish.FinishedAt,
		"duration_ms":   finish.DurationMs,
		"updated_at":    finish.FinishedAt,
	}
	res := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Where("id = ? AND status = ?", runID, "running").
		Updates(updates)
	if res.Error != nil {
		return false, fmt.Errorf("finalize workflow run: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ListOrphanPendingRuns returns pending runs created before cutoff.
func (r *Repo) ListOrphanPendingRuns(ctx context.Context, cutoff time.Time, limit int) ([]int64, error) {
	var ids []int64
	if err := r.db.WithContext(ctx).Model(&WorkflowRun{}).
		Where("status = ? AND created_at < ?", "pending", cutoff).
		Order("created_at ASC, id ASC").
		Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("scan orphan pending runs: %w", err)
	}
	return ids, nil
}

// FindApprovalByRunNode returns the approval for (run_id, node_id).
func (r *Repo) FindApprovalByRunNode(ctx context.Context, runID int64, nodeID string) (*NodeApproval, error) {
	var row NodeApproval
	err := r.db.WithContext(ctx).Where("run_id = ? AND node_id = ?", runID, nodeID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrApprovalNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find node approval: %w", err)
	}
	return &row, nil
}

// FindApprovalByID returns the approval with the given ID.
func (r *Repo) FindApprovalByID(ctx context.Context, id int64) (*NodeApproval, error) {
	var row NodeApproval
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrApprovalNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find node approval: %w", err)
	}
	return &row, nil
}

// CreateApproval inserts a new approval unless (run_id, node_id) already
// exists. It returns true when a row was inserted and populates approval.ID.
func (r *Repo) CreateApproval(ctx context.Context, approval *NodeApproval) (bool, error) {
	res := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "run_id"}, {Name: "node_id"}},
			DoNothing: true,
		}).
		Create(approval)
	if res.Error != nil {
		return false, fmt.Errorf("insert node approval: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ResetApprovalToPending resets a canceled approval back to pending.
func (r *Repo) ResetApprovalToPending(ctx context.Context, id, approverUserID int64, title, description string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&NodeApproval{}).
		Where("id = ? AND status = ?", id, ApprovalStatusCanceled).
		Updates(map[string]any{
			"status":           ApprovalStatusPending,
			"approver_user_id": approverUserID,
			"title":            title,
			"description":      description,
			"decision_comment": "",
			"decided_at":       nil,
			"updated_at":       now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("reset node approval: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ListApprovals returns one page of approvals for an approver ordered by
// createdAt desc.
func (r *Repo) ListApprovals(ctx context.Context, f ApprovalListFilter) ([]NodeApproval, int64, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&NodeApproval{}).
			Where("approver_user_id = ?", f.ApproverUserID)
		if f.Status != "" {
			q = q.Where("status = ?", f.Status)
		}
		if f.RunID > 0 {
			q = q.Where("run_id = ?", f.RunID)
		}
		return q
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count node approvals: %w", err)
	}
	offset := (f.Page - 1) * f.PageSize
	var rows []NodeApproval
	if err := base().
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(f.PageSize).
		Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list node approvals: %w", err)
	}
	return rows, total, nil
}

// UpdateApprovalDecision conditionally moves a pending approval to its final
// decision state. It returns false when the row was no longer pending.
func (r *Repo) UpdateApprovalDecision(ctx context.Context, id int64, decision, comment string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&NodeApproval{}).
		Where("id = ? AND status = ?", id, ApprovalStatusPending).
		Updates(map[string]any{
			"status":           decision,
			"decision_comment": comment,
			"decided_at":       now,
			"updated_at":       now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("update node approval decision: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// CancelApproval conditionally moves a pending approval to canceled.
func (r *Repo) CancelApproval(ctx context.Context, id int64, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&NodeApproval{}).
		Where("id = ? AND status = ?", id, ApprovalStatusPending).
		Updates(map[string]any{
			"status":     ApprovalStatusCanceled,
			"decided_at": now,
			"updated_at": now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("cancel node approval: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ListChecklistTaskIDs returns the checked task IDs for a run.
func (r *Repo) ListChecklistTaskIDs(ctx context.Context, runID int64) ([]string, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Model(&RunChecklistItem{}).
		Where("run_id = ?", runID).
		Order("task_id ASC").
		Pluck("task_id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list run checklist items: %w", err)
	}
	return ids, nil
}

// UpsertChecklistItem idempotently records a checked task for a run. Repeated
// checks update checked_at/updated_at; created_at is kept from the first row.
func (r *Repo) UpsertChecklistItem(ctx context.Context, item *RunChecklistItem) error {
	err := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "run_id"}, {Name: "task_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"checked_at": item.CheckedAt,
				"updated_at": item.UpdatedAt,
			}),
		}).
		Create(item).Error
	if err != nil {
		return fmt.Errorf("upsert run checklist item: %w", err)
	}
	return nil
}

// DeleteChecklistItem idempotently removes a checked task for a run.
func (r *Repo) DeleteChecklistItem(ctx context.Context, runID int64, taskID string) error {
	if err := r.db.WithContext(ctx).
		Where("run_id = ? AND task_id = ?", runID, taskID).
		Delete(&RunChecklistItem{}).Error; err != nil {
		return fmt.Errorf("delete run checklist item: %w", err)
	}
	return nil
}
