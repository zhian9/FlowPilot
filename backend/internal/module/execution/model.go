// Package execution owns workflow runs, node runs, run logs, run creation
// rules, cancellation and the SSE event stream.
package execution

import (
	"database/sql/driver"
	"fmt"
	"time"
)

// JSONBlob stores JSON in MySQL JSON columns; Value returns a string so MySQL
// accepts it for JSON columns.
type JSONBlob []byte

// Value implements driver.Valuer.
func (j JSONBlob) Value() (driver.Value, error) {
	if len(j) == 0 {
		return nil, nil
	}
	return string(j), nil
}

// Scan implements sql.Scanner.
func (j *JSONBlob) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*j = nil
	case []byte:
		*j = append((*j)[:0], v...)
	case string:
		*j = append((*j)[:0], v...)
	default:
		return fmt.Errorf("cannot scan %T into JSONBlob", src)
	}
	return nil
}

// WorkflowRun maps workflow_runs (docs/database.md 2.6).
type WorkflowRun struct {
	ID                 int64      `gorm:"column:id;primaryKey;autoIncrement"`
	WorkflowID         int64      `gorm:"column:workflow_id;not null"`
	WorkflowVersionID  *int64     `gorm:"column:workflow_version_id"`
	RunMode            string     `gorm:"column:run_mode;type:varchar(16);not null"`
	TriggerSource      string     `gorm:"column:trigger_source;type:varchar(16);not null"`
	TriggeredBy        int64      `gorm:"column:triggered_by;not null"`
	DefinitionSnapshot JSONBlob   `gorm:"column:definition_snapshot;type:json;not null"`
	Status             string     `gorm:"column:status;type:varchar(16);not null"`
	Input              JSONBlob   `gorm:"column:input;type:json;not null"`
	Output             JSONBlob   `gorm:"column:output;type:json"`
	ErrorCode          *string    `gorm:"column:error_code;type:varchar(64)"`
	ErrorMessage       *string    `gorm:"column:error_message;type:varchar(1000)"`
	CancelRequestedAt  *time.Time `gorm:"column:cancel_requested_at;type:datetime(3)"`
	StartedAt          *time.Time `gorm:"column:started_at;type:datetime(3)"`
	FinishedAt         *time.Time `gorm:"column:finished_at;type:datetime(3)"`
	DurationMs         *int64     `gorm:"column:duration_ms;type:int unsigned"`
	CreatedAt          time.Time  `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt          time.Time  `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (WorkflowRun) TableName() string { return "workflow_runs" }

// NodeRun maps node_runs (docs/database.md 2.7).
type NodeRun struct {
	ID              int64      `gorm:"column:id;primaryKey;autoIncrement"`
	RunID           int64      `gorm:"column:run_id;not null"`
	NodeID          string     `gorm:"column:node_id;type:varchar(32);not null"`
	NodeType        string     `gorm:"column:node_type;type:varchar(32);not null"`
	NodeName        string     `gorm:"column:node_name;type:varchar(100);not null"`
	Status          string     `gorm:"column:status;type:varchar(16);not null"`
	Attempt         int        `gorm:"column:attempt;type:tinyint unsigned;not null"`
	Input           JSONBlob   `gorm:"column:input;type:json"`
	Output          JSONBlob   `gorm:"column:output;type:json"`
	OutputTruncated bool       `gorm:"column:output_truncated;type:tinyint(1);not null"`
	ErrorCode       *string    `gorm:"column:error_code;type:varchar(64)"`
	ErrorMessage    *string    `gorm:"column:error_message;type:varchar(1000)"`
	StartedAt       *time.Time `gorm:"column:started_at;type:datetime(3)"`
	FinishedAt      *time.Time `gorm:"column:finished_at;type:datetime(3)"`
	DurationMs      *int64     `gorm:"column:duration_ms;type:int unsigned"`
	CreatedAt       time.Time  `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (NodeRun) TableName() string { return "node_runs" }

// RunLog maps run_logs (docs/database.md 2.8).
type RunLog struct {
	ID        int64     `gorm:"column:id;primaryKey;autoIncrement"`
	RunID     int64     `gorm:"column:run_id;not null"`
	NodeRunID *int64    `gorm:"column:node_run_id"`
	NodeID    string    `gorm:"column:node_id;type:varchar(32);not null"`
	Level     string    `gorm:"column:level;type:varchar(8);not null"`
	Message   string    `gorm:"column:message;type:varchar(1000);not null"`
	Fields    JSONBlob  `gorm:"column:fields;type:json"`
	CreatedAt time.Time `gorm:"column:created_at;type:datetime(3);not null"`
}

// TableName returns the explicit table name.
func (RunLog) TableName() string { return "run_logs" }

// Approval status values (node_approvals.status).
const (
	ApprovalStatusPending  = "pending"
	ApprovalStatusApproved = "approved"
	ApprovalStatusRejected = "rejected"
	ApprovalStatusCanceled = "canceled"
)

// NodeApproval maps node_approvals (docs/database.md 2.12).
type NodeApproval struct {
	ID              int64      `gorm:"column:id;primaryKey;autoIncrement"`
	RunID           int64      `gorm:"column:run_id;not null"`
	NodeID          string     `gorm:"column:node_id;type:varchar(32);not null"`
	ApproverUserID  int64      `gorm:"column:approver_user_id;not null"`
	Status          string     `gorm:"column:status;type:varchar(16);not null"`
	Title           string     `gorm:"column:title;type:varchar(200);not null"`
	Description     string     `gorm:"column:description;type:varchar(2000);not null"`
	DecisionComment string     `gorm:"column:decision_comment;type:varchar(500);not null"`
	DecidedAt       *time.Time `gorm:"column:decided_at;type:datetime(3)"`
	CreatedAt       time.Time  `gorm:"column:created_at;type:datetime(3);not null"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;type:datetime(3);not null"`
}

// TableName returns the explicit table name.
func (NodeApproval) TableName() string { return "node_approvals" }

// RunChecklistItem maps run_checklist_items (docs/database.md 2.13).
type RunChecklistItem struct {
	ID        int64     `gorm:"column:id;primaryKey;autoIncrement"`
	RunID     int64     `gorm:"column:run_id;not null"`
	TaskID    string    `gorm:"column:task_id;type:varchar(64);not null"`
	CheckedAt time.Time `gorm:"column:checked_at;type:datetime(3);not null"`
	CreatedAt time.Time `gorm:"column:created_at;type:datetime(3);not null"`
	UpdatedAt time.Time `gorm:"column:updated_at;type:datetime(3);not null"`
}

// TableName returns the explicit table name.
func (RunChecklistItem) TableName() string { return "run_checklist_items" }
