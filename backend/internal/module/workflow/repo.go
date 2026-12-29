package workflow

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrNotFound is returned when a workflow (or version) does not exist,
	// is deleted, or belongs to another user.
	ErrNotFound = errors.New("workflow not found")
	// ErrRevisionConflict is returned by SaveDraft when the expected
	// draft revision does not match.
	ErrRevisionConflict = errors.New("draft revision conflict")
)

// ListFilter filters the user's workflow list.
type ListFilter struct {
	UserID   int64
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

// Repo persists workflows and versions.
type Repo struct {
	db *gorm.DB
}

// NewRepo creates a Repo.
func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// Create inserts wf and fills its generated ID.
func (r *Repo) Create(ctx context.Context, wf *Workflow) error {
	if err := r.db.WithContext(ctx).Create(wf).Error; err != nil {
		return fmt.Errorf("insert workflow: %w", err)
	}
	return nil
}

// FindOwned returns the workflow only when it belongs to userID and is not
// soft-deleted.
func (r *Repo) FindOwned(ctx context.Context, userID, id int64) (*Workflow, error) {
	var wf Workflow
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&wf).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find workflow: %w", err)
	}
	return &wf, nil
}

// List returns one page of workflows (updatedAt descending) and the total
// count matching the filter.
func (r *Repo) List(ctx context.Context, f ListFilter) ([]Workflow, int64, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&Workflow{}).Where("user_id = ?", f.UserID)
		if f.Keyword != "" {
			q = q.Where("INSTR(name, ?) > 0", f.Keyword)
		}
		if f.Status != "" {
			q = q.Where("status = ?", f.Status)
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count workflows: %w", err)
	}
	offset := (f.Page - 1) * f.PageSize
	var items []Workflow
	// List items never expose the definition; skip the large draft_definition
	// column (docs/database.md section 6).
	if err := base().
		Select("id, user_id, name, description, status, draft_revision, published_version_id, deleted_at, created_at, updated_at").
		Order("updated_at DESC, id DESC").
		Offset(offset).
		Limit(f.PageSize).
		Find(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("list workflows: %w", err)
	}
	return items, total, nil
}

// UpdateMeta updates name/description/status/updated_at (only fields present
// in updates). It returns ErrNotFound when no live workflow matched.
func (r *Repo) UpdateMeta(ctx context.Context, userID, id int64, updates map[string]any) error {
	res := r.db.WithContext(ctx).Model(&Workflow{}).
		Where("id = ? AND user_id = ? AND deleted_at IS NULL", id, userID).
		Updates(updates)
	if res.Error != nil {
		return fmt.Errorf("update workflow: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		// MySQL reports 0 changed rows when all values are unchanged; only
		// treat this as not-found if the live workflow no longer exists.
		var count int64
		if err := r.db.WithContext(ctx).Model(&Workflow{}).
			Where("id = ? AND user_id = ?", id, userID).
			Count(&count).Error; err != nil {
			return fmt.Errorf("check workflow existence: %w", err)
		}
		if count == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// SaveDraft performs the optimistic-locking draft update. It returns
// ErrNotFound when the live workflow does not exist or belongs to another
// user, and ErrRevisionConflict when it exists but the revision does not
// match.
func (r *Repo) SaveDraft(ctx context.Context, userID, id, expectedRevision int64, def JSONBlob, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Model(&Workflow{}).
		Where("id = ? AND user_id = ? AND draft_revision = ? AND deleted_at IS NULL", id, userID, expectedRevision).
		Updates(map[string]any{
			"draft_definition": def,
			"draft_revision":   gorm.Expr("draft_revision + 1"),
			"updated_at":       now,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("save workflow draft: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		var exists int64
		if err := r.db.WithContext(ctx).Model(&Workflow{}).
			Where("id = ? AND user_id = ? AND deleted_at IS NULL", id, userID).
			Count(&exists).Error; err != nil {
			return 0, fmt.Errorf("check workflow existence: %w", err)
		}
		if exists == 0 {
			return 0, ErrNotFound
		}
		return 0, ErrRevisionConflict
	}
	return expectedRevision + 1, nil
}

// Delete soft-deletes the workflow and takes it offline in one update.
func (r *Repo) Delete(ctx context.Context, userID, id int64, now time.Time) error {
	res := r.db.WithContext(ctx).Model(&Workflow{}).
		Where("id = ? AND user_id = ? AND deleted_at IS NULL", id, userID).
		Updates(map[string]any{
			"status":               StatusDraft,
			"published_version_id": nil,
			"deleted_at":           now,
			"updated_at":           now,
		})
	if res.Error != nil {
		return fmt.Errorf("delete workflow: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// VersionNumbers maps version row IDs to their version numbers.
func (r *Repo) VersionNumbers(ctx context.Context, ids []int64) (map[int64]int, error) {
	out := make(map[int64]int, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []WorkflowVersion
	if err := r.db.WithContext(ctx).
		Select("id", "version").
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load version numbers: %w", err)
	}
	for i := range rows {
		out[rows[i].ID] = rows[i].Version
	}
	return out, nil
}

// FindByIDAny returns a live workflow by ID regardless of owner.
func (r *Repo) FindByIDAny(ctx context.Context, id int64) (*Workflow, error) {
	var wf Workflow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&wf).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find workflow: %w", err)
	}
	return &wf, nil
}

// FindVersionByID returns a version row by its primary key.
func (r *Repo) FindVersionByID(ctx context.Context, id int64) (*WorkflowVersion, error) {
	var v WorkflowVersion
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find workflow version by id: %w", err)
	}
	return &v, nil
}

// OwnedWorkflowIDs returns all workflow IDs owned by userID, including
// soft-deleted workflows (run visibility still depends on ownership).
func (r *Repo) OwnedWorkflowIDs(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	if err := r.db.WithContext(ctx).Unscoped().Model(&Workflow{}).
		Where("user_id = ?", userID).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list owned workflow ids: %w", err)
	}
	return ids, nil
}

// OwnerIDIncludingDeleted returns the workflow owner ID including
// soft-deleted workflows.
func (r *Repo) OwnerIDIncludingDeleted(ctx context.Context, workflowID int64) (int64, error) {
	var wf Workflow
	err := r.db.WithContext(ctx).Unscoped().Select("user_id").Where("id = ?", workflowID).First(&wf).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("find workflow owner: %w", err)
	}
	return wf.UserID, nil
}

// IsOwnerIncludingDeleted reports whether userID owns workflowID (soft
// deleted workflows included).
func (r *Repo) IsOwnerIncludingDeleted(ctx context.Context, userID, workflowID int64) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Unscoped().Model(&Workflow{}).
		Where("id = ? AND user_id = ?", workflowID, userID).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("check workflow owner: %w", err)
	}
	return count > 0, nil
}

// NamesIncludingDeleted maps workflow IDs to their current names, including
// soft-deleted workflows (used for run lists / details).
func (r *Repo) NamesIncludingDeleted(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []Workflow
	if err := r.db.WithContext(ctx).Unscoped().Model(&Workflow{}).
		Select("id", "name").
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load workflow names: %w", err)
	}
	for i := range rows {
		out[rows[i].ID] = rows[i].Name
	}
	return out, nil
}

// PublishedRow is a published workflow joined with its current version.
type PublishedRow struct {
	Workflow
	PublishedVersion    int       `gorm:"column:published_version"`
	PublishedAt         time.Time `gorm:"column:published_at"`
	PublishedDefinition JSONBlob  `gorm:"column:published_definition"`
}

func (r *Repo) publishedQuery(ctx context.Context, keyword string) *gorm.DB {
	q := r.db.WithContext(ctx).Table("workflows").
		Joins("JOIN workflow_versions ON workflow_versions.id = workflows.published_version_id").
		Where("workflows.status = ? AND workflows.deleted_at IS NULL", StatusPublished)
	if keyword != "" {
		q = q.Where("(INSTR(workflows.name, ?) > 0 OR INSTR(workflows.description, ?) > 0)", keyword, keyword)
	}
	return q
}

// ListPublished returns published workflows ordered by publish time desc.
func (r *Repo) ListPublished(ctx context.Context, keyword string, page, pageSize int) ([]PublishedRow, int64, error) {
	var total int64
	if err := r.publishedQuery(ctx, keyword).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count published workflows: %w", err)
	}
	offset := (page - 1) * pageSize
	var rows []PublishedRow
	if err := r.publishedQuery(ctx, keyword).
		Select("workflows.*, workflow_versions.version AS published_version, workflow_versions.created_at AS published_at, workflow_versions.definition AS published_definition").
		Order("workflow_versions.created_at DESC, workflows.id DESC").
		Offset(offset).
		Limit(pageSize).
		Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list published workflows: %w", err)
	}
	return rows, total, nil
}

// GetPublished returns one published workflow with its current version.
func (r *Repo) GetPublished(ctx context.Context, id int64) (*PublishedRow, error) {
	var row PublishedRow
	res := r.publishedQuery(ctx, "").
		Where("workflows.id = ?", id).
		Select("workflows.*, workflow_versions.version AS published_version, workflow_versions.created_at AS published_at, workflow_versions.definition AS published_definition").
		Limit(1).
		Scan(&row)
	if res.Error != nil {
		return nil, fmt.Errorf("get published workflow: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

// ListVersions returns all versions of workflowID ordered by version desc.
func (r *Repo) ListVersions(ctx context.Context, workflowID int64) ([]WorkflowVersion, error) {
	var rows []WorkflowVersion
	// Version lists only need summary columns; definition is loaded by
	// FindVersion on demand.
	if err := r.db.WithContext(ctx).
		Select("id, workflow_id, version, changelog, created_by, created_at").
		Where("workflow_id = ?", workflowID).
		Order("version DESC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list workflow versions: %w", err)
	}
	return rows, nil
}

// FindVersion returns one version by workflow ID and version number.
func (r *Repo) FindVersion(ctx context.Context, workflowID int64, version int) (*WorkflowVersion, error) {
	var row WorkflowVersion
	err := r.db.WithContext(ctx).
		Where("workflow_id = ? AND version = ?", workflowID, version).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find workflow version: %w", err)
	}
	return &row, nil
}

// Publish creates the next immutable version and updates the workflow's
// online version in one transaction. The workflow row is locked FOR UPDATE so
// concurrent publishes of the same workflow serialize and version numbers
// never collide.
func (r *Repo) Publish(ctx context.Context, workflowID, userID int64, def JSONBlob, changelog string, now time.Time) (version int, versionID int64, publishedAt time.Time, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var wf Workflow
		lockErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ? AND deleted_at IS NULL", workflowID, userID).
			First(&wf).Error
		if errors.Is(lockErr, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if lockErr != nil {
			return fmt.Errorf("lock workflow: %w", lockErr)
		}

		var latest WorkflowVersion
		if findErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("workflow_id = ?", workflowID).
			Order("version DESC").
			Limit(1).
			Find(&latest).Error; findErr != nil {
			return fmt.Errorf("find latest version: %w", findErr)
		}
		nextVersion := latest.Version + 1

		v := &WorkflowVersion{
			WorkflowID: workflowID,
			Version:    nextVersion,
			Definition: def,
			Changelog:  changelog,
			CreatedBy:  userID,
			CreatedAt:  now,
		}
		if createErr := tx.Create(v).Error; createErr != nil {
			return fmt.Errorf("insert workflow version: %w", createErr)
		}
		if updateErr := tx.Model(&Workflow{}).
			Where("id = ? AND user_id = ?", workflowID, userID).
			Updates(map[string]any{
				"status":               StatusPublished,
				"published_version_id": v.ID,
				"updated_at":           now,
			}).Error; updateErr != nil {
			return fmt.Errorf("update workflow published state: %w", updateErr)
		}
		version, versionID, publishedAt = nextVersion, v.ID, now
		return nil
	})
	if err != nil {
		return 0, 0, time.Time{}, fmt.Errorf("publish workflow: %w", err)
	}
	return version, versionID, publishedAt, nil
}
