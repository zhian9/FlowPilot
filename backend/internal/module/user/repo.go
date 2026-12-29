package user

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/flowpilot/flowpilot/backend/internal/platform/mysql"
)

var (
	// ErrNotFound is returned when a user does not exist.
	ErrNotFound = errors.New("user not found")
	// ErrUsernameTaken is returned when the username unique index is violated.
	ErrUsernameTaken = errors.New("username already exists")
)

// Repo persists users and identities.
type Repo struct {
	db *gorm.DB
}

// NewRepo creates a Repo.
func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// Create inserts u and fills its generated ID.
func (r *Repo) Create(ctx context.Context, u *User) error {
	if err := r.db.WithContext(ctx).Create(u).Error; err != nil {
		if mysql.IsDuplicateKey(err) {
			return ErrUsernameTaken
		}
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

// FindByUsername looks up a user by username.
func (r *Repo) FindByUsername(ctx context.Context, username string) (*User, error) {
	var u User
	err := r.db.WithContext(ctx).Where("username = ?", username).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by username: %w", err)
	}
	return &u, nil
}

// FindByID looks up a user by primary key.
func (r *Repo) FindByID(ctx context.Context, id int64) (*User, error) {
	var u User
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by id: %w", err)
	}
	return &u, nil
}

// NicknamesByIDs returns a map of user ID to nickname for the given IDs.
func (r *Repo) NicknamesByIDs(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ID       int64
		Nickname string
	}
	if err := r.db.WithContext(ctx).Model(&User{}).
		Select("id", "nickname").
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load user nicknames: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = row.Nickname
	}
	return out, nil
}

// UpdateProfile persists mutable profile fields of u.
func (r *Repo) UpdateProfile(ctx context.Context, u *User) error {
	if err := r.db.WithContext(ctx).Save(u).Error; err != nil {
		return fmt.Errorf("update user profile: %w", err)
	}
	return nil
}
