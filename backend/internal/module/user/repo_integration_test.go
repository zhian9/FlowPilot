//go:build integration

package user

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"github.com/flowpilot/flowpilot/backend/internal/platform/mysql"
)

// openIntegrationDB connects to the MySQL instance configured by MYSQL_DSN
// (defaults to the local docker-compose development database). Run with:
//
//	go test -tags=integration ./...
//
// after `make up` and `make migrate`.
func openIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("MYSQL_DSN")
	if dsn == "" {
		dsn = "flowpilot:flowpilot_dev@tcp(127.0.0.1:3306)/flowpilot?charset=utf8mb4"
	}
	parsed, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse MYSQL_DSN: %v", err)
	}
	parsed.ParseTime = true
	parsed.Loc = time.UTC

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := mysql.Open(ctx, parsed.FormatDSN(), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("connect MySQL (integration tests need `make up && make migrate`): %v", err)
	}
	t.Cleanup(func() {
		if err := mysql.Close(db); err != nil {
			t.Logf("close mysql: %v", err)
		}
	})
	return db
}

func TestRepoIntegration(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	repo := NewRepo(db)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	username := "it_" + suffix
	var createdIDs []int64
	t.Cleanup(func() {
		if len(createdIDs) > 0 {
			if err := db.Exec("DELETE FROM users WHERE id IN ?", createdIDs).Error; err != nil {
				t.Logf("cleanup users: %v", err)
			}
		}
	})

	hash := "hash"
	u := &User{
		Username:     username,
		PasswordHash: &hash,
		Nickname:     "Integration",
		AvatarURL:    "",
		Role:         RoleUser,
		Status:       StatusActive,
	}
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("Create() error = %v (did you run `make migrate`?)", err)
	}
	createdIDs = append(createdIDs, u.ID)
	if u.ID <= 0 || u.CreatedAt.IsZero() {
		t.Fatalf("Create() did not populate ID/CreatedAt: %+v", u)
	}

	// Duplicate username (case-insensitive via utf8mb4_0900_ai_ci) maps to ErrUsernameTaken.
	dup := &User{Username: strings.ToUpper(username), Nickname: "Dup", Role: RoleUser, Status: StatusActive}
	if err := repo.Create(ctx, dup); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("Create(duplicate) error = %v, want ErrUsernameTaken", err)
	}

	// Multiple NULL emails are allowed by the unique index.
	other := &User{Username: username + "b", Nickname: "Other", Role: RoleUser, Status: StatusActive}
	if err := repo.Create(ctx, other); err != nil {
		t.Fatalf("Create(second user with NULL email) error = %v", err)
	}
	createdIDs = append(createdIDs, other.ID)

	found, err := repo.FindByUsername(ctx, username)
	if err != nil {
		t.Fatalf("FindByUsername() error = %v", err)
	}
	if found.ID != u.ID || found.Nickname != "Integration" {
		t.Errorf("FindByUsername() = %+v, want id %d", found, u.ID)
	}
	if _, err := repo.FindByUsername(ctx, username+"_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("FindByUsername(missing) error = %v, want ErrNotFound", err)
	}

	byID, err := repo.FindByID(ctx, u.ID)
	if err != nil || byID.Username != username {
		t.Fatalf("FindByID() = %+v, %v", byID, err)
	}
	if _, err := repo.FindByID(ctx, 1<<60); !errors.Is(err, ErrNotFound) {
		t.Errorf("FindByID(missing) error = %v, want ErrNotFound", err)
	}

	byID.Nickname = "Renamed"
	byID.AvatarURL = "https://example.com/a.png"
	if err := repo.UpdateProfile(ctx, byID); err != nil {
		t.Fatalf("UpdateProfile() error = %v", err)
	}
	reloaded, err := repo.FindByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("FindByID(after update) error = %v", err)
	}
	if reloaded.Nickname != "Renamed" || reloaded.AvatarURL != "https://example.com/a.png" {
		t.Errorf("reloaded = %+v, want updated profile", reloaded)
	}
}
