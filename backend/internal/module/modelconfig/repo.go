package modelconfig

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/zhian9/FlowPilot/backend/internal/platform/mysql"
)

var (
	// ErrNotFound is returned when the config does not exist or belongs to
	// another user.
	ErrNotFound = errors.New("model config not found")
	// ErrNameTaken is returned when the per-user unique name is violated.
	ErrNameTaken = errors.New("model config name already exists")
)

// Repo persists model configs.
type Repo struct {
	db *gorm.DB
}

// NewRepo creates a Repo.
func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// ListByUser returns the user's configs ordered by createdAt ascending.
// When kind is non-empty, results are filtered by kind.
func (r *Repo) ListByUser(ctx context.Context, userID int64, kind string) ([]ModelConfig, error) {
	q := r.db.WithContext(ctx).Where("user_id = ?", userID)
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	var rows []ModelConfig
	if err := q.Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list model configs: %w", err)
	}
	return rows, nil
}

// FindByID returns the config only when it belongs to userID.
func (r *Repo) FindByID(ctx context.Context, userID, id int64) (*ModelConfig, error) {
	var mc ModelConfig
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&mc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find model config: %w", err)
	}
	return &mc, nil
}

// FindByIDAny returns a config by primary key regardless of owner (used by
// internal runtime resolvers after ownership has been established).
func (r *Repo) FindByIDAny(ctx context.Context, id int64) (*ModelConfig, error) {
	var mc ModelConfig
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&mc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find model config by id: %w", err)
	}
	return &mc, nil
}

// Create inserts mc. When mc.IsDefault is true, any other default config of
// the same user and kind is cleared in the same transaction.
func (r *Repo) Create(ctx context.Context, mc *ModelConfig) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if mc.IsDefault {
			if err := lockScope(tx, mc.UserID, mc.Kind); err != nil {
				return err
			}
			if err := tx.Model(&ModelConfig{}).
				Where("user_id = ? AND kind = ?", mc.UserID, mc.Kind).
				Update("is_default", false).Error; err != nil {
				return fmt.Errorf("clear default model configs: %w", err)
			}
		}
		if err := tx.Create(mc).Error; err != nil {
			if mysql.IsDuplicateKey(err) {
				return ErrNameTaken
			}
			return fmt.Errorf("insert model config: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("create model config: %w", err)
	}
	return nil
}

// Update persists mc only when it is owned by mc.UserID. A missing or foreign
// config returns ErrNotFound before any is_default side effects. When
// mc.IsDefault is true, any other default config of the same user and kind is
// cleared in the same transaction.
func (r *Repo) Update(ctx context.Context, mc *ModelConfig) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owned int64
		if err := tx.Model(&ModelConfig{}).
			Where("id = ? AND user_id = ?", mc.ID, mc.UserID).
			Count(&owned).Error; err != nil {
			return fmt.Errorf("check model config ownership: %w", err)
		}
		if owned == 0 {
			return ErrNotFound
		}
		if mc.IsDefault {
			if err := lockScope(tx, mc.UserID, mc.Kind); err != nil {
				return err
			}
			if err := tx.Model(&ModelConfig{}).
				Where("user_id = ? AND kind = ? AND id <> ?", mc.UserID, mc.Kind, mc.ID).
				Update("is_default", false).Error; err != nil {
				return fmt.Errorf("clear default model configs: %w", err)
			}
		}
		now := time.Now().UTC()
		res := tx.Model(&ModelConfig{}).
			Where("id = ? AND user_id = ?", mc.ID, mc.UserID).
			Updates(map[string]any{
				"name":           mc.Name,
				"kind":           mc.Kind,
				"provider":       mc.Provider,
				"base_url":       mc.BaseURL,
				"model":          mc.Model,
				"api_key_cipher": mc.APIKeyCipher,
				"api_key_last4":  mc.APIKeyLast4,
				"dimensions":     mc.Dimensions,
				"extra":          mc.Extra,
				"is_default":     mc.IsDefault,
				"updated_at":     now,
			})
		if res.Error != nil {
			if mysql.IsDuplicateKey(res.Error) {
				return ErrNameTaken
			}
			return fmt.Errorf("update model config: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			// MySQL reports 0 changed rows when values are identical; only
			// treat it as not-found if the owned row no longer exists.
			var exists int64
			if err := tx.Model(&ModelConfig{}).
				Where("id = ? AND user_id = ?", mc.ID, mc.UserID).
				Count(&exists).Error; err != nil {
				return fmt.Errorf("check model config existence: %w", err)
			}
			if exists == 0 {
				return ErrNotFound
			}
		}
		mc.UpdatedAt = now
		return nil
	})
	if err != nil {
		return fmt.Errorf("update model config: %w", err)
	}
	return nil
}

// lockScope locks all rows of the (user, kind) scope so concurrent default
// switches serialize inside their transactions.
func lockScope(tx *gorm.DB, userID int64, kind string) error {
	var ids []int64
	if err := tx.Model(&ModelConfig{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND kind = ?", userID, kind).
		Pluck("id", &ids).Error; err != nil {
		return fmt.Errorf("lock model config scope: %w", err)
	}
	return nil
}

// Delete removes the config owned by userID.
// TODO(P4): reject deletion when referenced by a knowledge base (40901).
func (r *Repo) Delete(ctx context.Context, userID, id int64) error {
	res := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&ModelConfig{})
	if res.Error != nil {
		return fmt.Errorf("delete model config: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
