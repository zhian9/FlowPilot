package execution

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
)

// ApprovalStore is the persistence surface used by ApprovalCoordinator.
type ApprovalStore interface {
	FindApprovalByRunNode(ctx context.Context, runID int64, nodeID string) (*NodeApproval, error)
	FindApprovalByID(ctx context.Context, id int64) (*NodeApproval, error)
	CreateApproval(ctx context.Context, approval *NodeApproval) (bool, error)
	ResetApprovalToPending(ctx context.Context, id, approverUserID int64, title, description string, now time.Time) (bool, error)
	CancelApproval(ctx context.Context, id int64, now time.Time) (bool, error)
}

// ApprovalCoordinator creates/reuses node_approvals rows and polls for a
// decision while a human_approval node is waiting.
type ApprovalCoordinator struct {
	store        ApprovalStore
	pollInterval time.Duration
	now          func() time.Time
}

// NewApprovalCoordinator creates an ApprovalCoordinator. A non-positive
// pollInterval defaults to 250ms.
func NewApprovalCoordinator(store ApprovalStore, pollInterval time.Duration) *ApprovalCoordinator {
	if pollInterval <= 0 {
		pollInterval = 250 * time.Millisecond
	}
	return &ApprovalCoordinator{store: store, pollInterval: pollInterval, now: time.Now}
}

// EnsureApproval finds or creates the approval row for (run_id, node_id).
// approved/rejected rows are reused; canceled rows are reset to pending.
func (c *ApprovalCoordinator) EnsureApproval(ctx context.Context, req engine.ApprovalRequest) (engine.ApprovalInfo, error) {
	now := c.now().UTC()
	for attempt := 0; attempt < 5; attempt++ {
		row, err := c.store.FindApprovalByRunNode(ctx, req.RunID, req.NodeID)
		if err != nil {
			if !errors.Is(err, ErrApprovalNotFound) {
				return engine.ApprovalInfo{}, err
			}
			newRow := &NodeApproval{
				RunID:           req.RunID,
				NodeID:          req.NodeID,
				ApproverUserID:  req.ApproverUserID,
				Status:          ApprovalStatusPending,
				Title:           req.Title,
				Description:     req.Description,
				DecisionComment: "",
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			inserted, err := c.store.CreateApproval(ctx, newRow)
			if err != nil {
				return engine.ApprovalInfo{}, err
			}
			if inserted {
				return engine.ApprovalInfo{ID: newRow.ID, Status: engine.ApprovalStatusPending}, nil
			}
			continue
		}
		switch row.Status {
		case ApprovalStatusApproved, ApprovalStatusRejected:
			return engine.ApprovalInfo{ID: row.ID, Status: row.Status, Comment: row.DecisionComment}, nil
		case ApprovalStatusPending:
			return engine.ApprovalInfo{ID: row.ID, Status: engine.ApprovalStatusPending}, nil
		case ApprovalStatusCanceled:
			reset, err := c.store.ResetApprovalToPending(ctx, row.ID, req.ApproverUserID, req.Title, req.Description, now)
			if err != nil {
				return engine.ApprovalInfo{}, err
			}
			if reset {
				return engine.ApprovalInfo{ID: row.ID, Status: engine.ApprovalStatusPending}, nil
			}
			continue
		default:
			return engine.ApprovalInfo{}, fmt.Errorf("unknown approval status %q", row.Status)
		}
	}
	return engine.ApprovalInfo{}, errors.New("ensure approval: concurrent conflict")
}

// WaitDecision polls the approval row until it leaves pending or ctx ends.
func (c *ApprovalCoordinator) WaitDecision(ctx context.Context, approvalID int64) (engine.ApprovalInfo, error) {
	for {
		if err := ctx.Err(); err != nil {
			return engine.ApprovalInfo{}, err
		}
		row, err := c.store.FindApprovalByID(ctx, approvalID)
		if err != nil {
			if ctx.Err() != nil {
				return engine.ApprovalInfo{}, ctx.Err()
			}
			return engine.ApprovalInfo{}, err
		}
		if row.Status != ApprovalStatusPending {
			return engine.ApprovalInfo{
				ID:      row.ID,
				Status:  row.Status,
				Comment: row.DecisionComment,
			}, nil
		}
		timer := time.NewTimer(c.pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return engine.ApprovalInfo{}, ctx.Err()
		case <-timer.C:
		}
	}
}

// CancelApproval conditionally moves a pending approval to canceled.
func (c *ApprovalCoordinator) CancelApproval(ctx context.Context, approvalID int64) error {
	_, err := c.store.CancelApproval(ctx, approvalID, c.now().UTC())
	return err
}
