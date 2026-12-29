// Package user implements account registration, authentication (JWT access
// tokens + rotating opaque refresh tokens) and profile management.
package user

import "time"

// Roles.
const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// Account status values (users.status).
const (
	StatusDisabled int8 = 0
	StatusActive   int8 = 1
)

// User maps the users table (docs/database.md 2.1).
type User struct {
	ID           int64     `gorm:"column:id;primaryKey;autoIncrement"`
	Username     string    `gorm:"column:username;type:varchar(32);not null"`
	Email        *string   `gorm:"column:email;type:varchar(128)"`
	PasswordHash *string   `gorm:"column:password_hash;type:varchar(100)"`
	Nickname     string    `gorm:"column:nickname;type:varchar(64);not null"`
	AvatarURL    string    `gorm:"column:avatar_url;type:varchar(512);not null"`
	Role         string    `gorm:"column:role;type:varchar(16);not null"`
	Status       int8      `gorm:"column:status;type:tinyint;not null"`
	CreatedAt    time.Time `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt    time.Time `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (User) TableName() string { return "users" }

// IsDisabled reports whether the account has been disabled.
func (u *User) IsDisabled() bool { return u.Status == StatusDisabled }

// UserIdentity maps the user_identities table (docs/database.md 2.2). It is
// not used until WeChat login is implemented; the table is created in P1.
type UserIdentity struct {
	ID        int64     `gorm:"column:id;primaryKey;autoIncrement"`
	UserID    int64     `gorm:"column:user_id;not null"`
	Provider  string    `gorm:"column:provider;type:varchar(32);not null"`
	OpenID    string    `gorm:"column:open_id;type:varchar(128);not null"`
	UnionID   *string   `gorm:"column:union_id;type:varchar(128)"`
	CreatedAt time.Time `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (UserIdentity) TableName() string { return "user_identities" }
