package engine

import "context"

// Approval status values persisted in node_approvals.
const (
	ApprovalStatusPending  = "pending"
	ApprovalStatusApproved = "approved"
	ApprovalStatusRejected = "rejected"
	ApprovalStatusCanceled = "canceled"
)

// ApprovalRequest is the input used by a human_approval executor to create or
// reuse its node_approvals row.
type ApprovalRequest struct {
	RunID          int64
	NodeID         string
	ApproverUserID int64
	Title          string
	Description    string
}

// ApprovalInfo is a snapshot of an approval record returned by the
// coordinator.
type ApprovalInfo struct {
	ID      int64
	Status  string
	Comment string
}

// ApprovalCoordinator creates/reuses approval records and waits for a
// decision. Implemented by module/execution.
type ApprovalCoordinator interface {
	EnsureApproval(ctx context.Context, req ApprovalRequest) (ApprovalInfo, error)
	WaitDecision(ctx context.Context, approvalID int64) (ApprovalInfo, error)
	CancelApproval(ctx context.Context, approvalID int64) error
}
