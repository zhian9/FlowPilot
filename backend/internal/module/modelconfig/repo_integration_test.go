//go:build integration

package modelconfig

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"github.com/zhian9/FlowPilot/backend/internal/module/user"
	"github.com/zhian9/FlowPilot/backend/internal/platform/mysql"
)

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

func integrationConfig(userID int64, name, kind string, dims *int, isDefault bool) *ModelConfig {
	return &ModelConfig{
		UserID:       userID,
		Name:         name,
		Kind:         kind,
		Provider:     ProviderOpenAICompatible,
		BaseURL:      "https://api.example.com/v1",
		Model:        "model-" + name,
		APIKeyCipher: "cipher-" + name,
		APIKeyLast4:  "abcd",
		Dimensions:   dims,
		IsDefault:    isDefault,
	}
}

func TestRepoIntegration_IsDefaultAndOwnership(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	userRepo := user.NewRepo(db)
	repo := NewRepo(db)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var userIDs []int64
	t.Cleanup(func() {
		if len(userIDs) > 0 {
			if err := db.Exec("DELETE FROM users WHERE id IN ?", userIDs).Error; err != nil {
				t.Logf("cleanup users: %v", err)
			}
		}
	})
	newUser := func(suffix string) int64 {
		u := &user.User{Username: "mc_" + suffix, Nickname: "MC", Role: user.RoleUser, Status: user.StatusActive}
		if err := userRepo.Create(ctx, u); err != nil {
			t.Fatalf("create user: %v", err)
		}
		userIDs = append(userIDs, u.ID)
		return u.ID
	}
	u1 := newUser(suffix)
	u2 := newUser(suffix + "b")

	dims8 := 8
	a1 := integrationConfig(u1, "c1", KindChat, nil, true)
	a2 := integrationConfig(u1, "c2", KindChat, nil, false)
	a3 := integrationConfig(u1, "c3", KindChat, nil, true)
	e1 := integrationConfig(u1, "e1", KindEmbedding, &dims8, true)
	b1 := integrationConfig(u2, "c1", KindChat, nil, true)

	for _, mc := range []*ModelConfig{a1, a2, a3, e1, b1} {
		if err := repo.Create(ctx, mc); err != nil {
			t.Fatalf("Create(%s) error = %v (did you run `make migrate`?)", mc.Name, err)
		}
	}

	reload := func(userID, id int64) *ModelConfig {
		t.Helper()
		got, err := repo.FindByID(ctx, userID, id)
		if err != nil {
			t.Fatalf("FindByID(%d) error = %v", id, err)
		}
		return got
	}

	// a3 (created last as default for u1 chat) cleared a1; embedding and other user untouched.
	if reload(u1, a1.ID).IsDefault || !reload(u1, a3.ID).IsDefault || reload(u1, a2.ID).IsDefault {
		t.Errorf("after creating a3: a1=%v a2=%v a3=%v, want false/false/true",
			reload(u1, a1.ID).IsDefault, reload(u1, a2.ID).IsDefault, reload(u1, a3.ID).IsDefault)
	}
	if !reload(u1, e1.ID).IsDefault || !reload(u2, b1.ID).IsDefault {
		t.Errorf("default flags leaked across kind or user")
	}

	// Switching default to a1 clears a3, leaves embedding and user 2.
	a1Reloaded := reload(u1, a1.ID)
	a1Reloaded.IsDefault = true
	if err := repo.Update(ctx, a1Reloaded); err != nil {
		t.Fatalf("Update(a1 default) error = %v", err)
	}
	if !reload(u1, a1.ID).IsDefault || reload(u1, a3.ID).IsDefault {
		t.Errorf("Update(a1 default) did not switch defaults")
	}
	if !reload(u1, e1.ID).IsDefault || !reload(u2, b1.ID).IsDefault {
		t.Errorf("Update(a1 default) touched another kind or user")
	}

	// Clearing is_default does not promote anyone else.
	a1Reloaded = reload(u1, a1.ID)
	a1Reloaded.IsDefault = false
	if err := repo.Update(ctx, a1Reloaded); err != nil {
		t.Fatalf("Update(a1 clear) error = %v", err)
	}
	if reload(u1, a1.ID).IsDefault || reload(u1, a3.ID).IsDefault {
		t.Errorf("clearing a1 unexpectedly changed defaults")
	}

	// Updating nullable pointer fields (embedding dimensions) persists correctly.
	e1Reloaded := reload(u1, e1.ID)
	dims16 := 16
	e1Reloaded.Dimensions = &dims16
	if err := repo.Update(ctx, e1Reloaded); err != nil {
		t.Fatalf("Update(e1 dimensions) error = %v", err)
	}
	if got := reload(u1, e1.ID).Dimensions; got == nil || *got != 16 {
		t.Errorf("e1 dimensions after update = %v, want 16", got)
	}

	// List ordering and kind filter.
	all, err := repo.ListByUser(ctx, u1, "")
	if err != nil {
		t.Fatalf("ListByUser() error = %v", err)
	}
	if len(all) != 4 || all[0].ID != a1.ID || all[1].ID != a2.ID || all[2].ID != a3.ID || all[3].ID != e1.ID {
		t.Errorf("ListByUser(all) = %v, want ids [%d %d %d %d]", idsOf(all), a1.ID, a2.ID, a3.ID, e1.ID)
	}
	chats, err := repo.ListByUser(ctx, u1, KindChat)
	if err != nil || len(chats) != 3 {
		t.Errorf("ListByUser(chat) = %v, %v; want 3", idsOf(chats), err)
	}
	embeddings, err := repo.ListByUser(ctx, u1, KindEmbedding)
	if err != nil || len(embeddings) != 1 || embeddings[0].ID != e1.ID {
		t.Errorf("ListByUser(embedding) = %v, %v; want [%d]", idsOf(embeddings), err, e1.ID)
	}

	// Ownership: another user cannot read, update or delete.
	if _, err := repo.FindByID(ctx, u2, a1.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("FindByID(foreign) error = %v, want ErrNotFound", err)
	}
	foreign := reload(u2, b1.ID)
	foreign.ID = a1.ID
	if err := repo.Update(ctx, foreign); !errors.Is(err, ErrNotFound) {
		t.Errorf("Update(foreign) error = %v, want ErrNotFound", err)
	}
	if !reload(u2, b1.ID).IsDefault {
		t.Errorf("foreign Update must not clear the other user's defaults")
	}
	if err := repo.Delete(ctx, u2, a1.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete(foreign) error = %v, want ErrNotFound", err)
	}
	if _, err := repo.FindByID(ctx, u1, a1.ID); err != nil {
		t.Errorf("config disappeared after foreign operations: %v", err)
	}

	// Unique name per user; allowed across users.
	dup := integrationConfig(u1, "c2", KindChat, nil, false)
	if err := repo.Create(ctx, dup); !errors.Is(err, ErrNameTaken) {
		t.Errorf("Create(duplicate name same user) error = %v, want ErrNameTaken", err)
	}
	sameNameOtherUser := integrationConfig(u2, "c2", KindChat, nil, false)
	if err := repo.Create(ctx, sameNameOtherUser); err != nil {
		t.Errorf("Create(same name other user) error = %v", err)
	}
	a2Reloaded := reload(u1, a2.ID)
	a2Reloaded.Name = "c3"
	if err := repo.Update(ctx, a2Reloaded); !errors.Is(err, ErrNameTaken) {
		t.Errorf("Update(duplicate name) error = %v, want ErrNameTaken", err)
	}

	// Delete by owner.
	if err := repo.Delete(ctx, u1, a2.ID); err != nil {
		t.Fatalf("Delete(owner) error = %v", err)
	}
	if _, err := repo.FindByID(ctx, u1, a2.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("FindByID(deleted) error = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, u1, a2.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete(already deleted) error = %v, want ErrNotFound", err)
	}
}

func idsOf(list []ModelConfig) []int64 {
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	return ids
}

func TestRepoIntegration_ConcurrentDefaultCreate(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	userRepo := user.NewRepo(db)
	repo := NewRepo(db)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	u := &user.User{Username: "mc_conc_" + suffix, Nickname: "MC", Role: user.RoleUser, Status: user.StatusActive}
	if err := userRepo.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM users WHERE id = ?", u.ID).Error; err != nil {
			t.Logf("cleanup user: %v", err)
		}
	})

	const workers = 5
	var wg sync.WaitGroup
	errs := make([]error, workers)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			mc := integrationConfig(u.ID, fmt.Sprintf("conc-%d", i), KindChat, nil, true)
			errs[i] = repo.Create(ctx, mc)
		}()
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Logf("worker %d create failed (acceptable under serialization conflict): %v", i, err)
		}
	}

	rows, err := repo.ListByUser(ctx, u.ID, KindChat)
	if err != nil {
		t.Fatalf("ListByUser() error = %v", err)
	}
	defaults := 0
	for _, mc := range rows {
		if mc.IsDefault {
			defaults++
		}
	}
	if len(rows) == 0 {
		t.Fatalf("no configs were created")
	}
	if defaults != 1 {
		t.Errorf("defaults = %d, want exactly 1 (rows=%d)", defaults, len(rows))
	}
}
