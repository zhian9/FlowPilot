// Package workflow implements workflow CRUD, drafts, validation, publishing,
// versions and duplication.
package workflow

import (
	"database/sql/driver"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Workflow statuses.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
)

// JSONBlob stores a JSON document in a MySQL JSON column. Value returns a
// string (not []byte) so MySQL accepts it for JSON columns.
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

// Workflow maps the workflows table (docs/database.md 2.4).
type Workflow struct {
	ID                 int64          `gorm:"column:id;primaryKey;autoIncrement"`
	UserID             int64          `gorm:"column:user_id;not null"`
	Name               string         `gorm:"column:name;type:varchar(100);not null"`
	Description        string         `gorm:"column:description;type:varchar(500);not null"`
	Status             string         `gorm:"column:status;type:varchar(16);not null"`
	DraftDefinition    JSONBlob       `gorm:"column:draft_definition;type:json;not null"`
	DraftRevision      int64          `gorm:"column:draft_revision;type:int unsigned;not null"`
	PublishedVersionID *int64         `gorm:"column:published_version_id;type:bigint unsigned"`
	DeletedAt          gorm.DeletedAt `gorm:"column:deleted_at;type:datetime(3)"`
	CreatedAt          time.Time      `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt          time.Time      `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (Workflow) TableName() string { return "workflows" }

// WorkflowVersion maps the immutable workflow_versions table
// (docs/database.md 2.5).
type WorkflowVersion struct {
	ID         int64     `gorm:"column:id;primaryKey;autoIncrement"`
	WorkflowID int64     `gorm:"column:workflow_id;not null"`
	Version    int       `gorm:"column:version;type:int unsigned;not null"`
	Definition JSONBlob  `gorm:"column:definition;type:json;not null"`
	Changelog  string    `gorm:"column:changelog;type:varchar(500);not null"`
	CreatedBy  int64     `gorm:"column:created_by;type:bigint unsigned;not null"`
	CreatedAt  time.Time `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
}

// TableName returns the explicit table name.
func (WorkflowVersion) TableName() string { return "workflow_versions" }
