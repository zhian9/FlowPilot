//go:build integration

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"reflect"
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

// assertJSONEqual compares JSON semantically: MySQL normalizes JSON columns
// (key ordering and whitespace), so raw string comparison is not reliable.
func assertJSONEqual(t *testing.T, label string, got []byte, want string) {
	t.Helper()
	var gotVal, wantVal any
	if err := json.Unmarshal(got, &gotVal); err != nil {
		t.Fatalf("%s: invalid JSON %q: %v", label, string(got), err)
	}
	if err := json.Unmarshal([]byte(want), &wantVal); err != nil {
		t.Fatalf("%s: invalid expected JSON %q: %v", label, want, err)
	}
	if !reflect.DeepEqual(gotVal, wantVal) {
		t.Errorf("%s = %s, want JSON equivalent to %s", label, string(got), want)
	}
}

func TestRepoIntegration_WorkflowLifecycle(t *testing.T) {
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
	newUser := func(suf string) int64 {
		u := &user.User{Username: "wf_" + suf, Nickname: "WF", Role: user.RoleUser, Status: user.StatusActive}
		if err := userRepo.Create(ctx, u); err != nil {
			t.Fatalf("create user: %v", err)
		}
		userIDs = append(userIDs, u.ID)
		return u.ID
	}
	u1 := newUser(suffix)
	u2 := newUser(suffix + "b")

	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	wf := &Workflow{
		UserID:          u1,
		Name:            "Integration WF",
		Description:     "desc",
		Status:          StatusDraft,
		DraftDefinition: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
		DraftRevision:   1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := repo.Create(ctx, wf); err != nil {
		t.Fatalf("Create() error = %v (did you run `make migrate`?)", err)
	}
	if wf.ID <= 0 {
		t.Fatalf("Create() did not populate ID")
	}

	loaded, err := repo.FindOwned(ctx, u1, wf.ID)
	if err != nil {
		t.Fatalf("FindOwned() error = %v", err)
	}
	if loaded.Name != "Integration WF" || loaded.DraftRevision != 1 {
		t.Errorf("loaded = %+v", loaded)
	}
	assertJSONEqual(t, "DraftDefinition", loaded.DraftDefinition, `{"schemaVersion":1,"nodes":[],"edges":[]}`)
	if _, err := repo.FindOwned(ctx, u2, wf.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("FindOwned(other user) error = %v, want ErrNotFound", err)
	}

	// UpdateMeta
	if err := repo.UpdateMeta(ctx, u1, wf.ID, map[string]any{"name": "Renamed", "description": "d2", "updated_at": now.Add(time.Minute)}); err != nil {
		t.Fatalf("UpdateMeta() error = %v", err)
	}
	loaded, _ = repo.FindOwned(ctx, u1, wf.ID)
	if loaded.Name != "Renamed" || loaded.Description != "d2" {
		t.Errorf("after UpdateMeta = %+v", loaded)
	}
	if err := repo.UpdateMeta(ctx, u2, wf.ID, map[string]any{"name": "hack", "updated_at": now}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateMeta(other user) error = %v, want ErrNotFound", err)
	}

	// SaveDraft optimistic lock.
	rev, err := repo.SaveDraft(ctx, u1, wf.ID, 1, JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`), now.Add(2*time.Minute))
	if err != nil || rev != 2 {
		t.Fatalf("SaveDraft() = %d, %v; want 2, nil", rev, err)
	}
	if _, err := repo.SaveDraft(ctx, u1, wf.ID, 1, JSONBlob(`{}`), now); !errors.Is(err, ErrRevisionConflict) {
		t.Errorf("SaveDraft(stale revision) error = %v, want ErrRevisionConflict", err)
	}
	if _, err := repo.SaveDraft(ctx, u2, wf.ID, 2, JSONBlob(`{}`), now); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveDraft(other user) error = %v, want ErrNotFound", err)
	}

	// Publish v1 and v2.
	defV1 := JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[],"v":1}`)
	defV2 := JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[],"v":2}`)
	v1, vid1, _, err := repo.Publish(ctx, wf.ID, u1, defV1, "v1", now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("Publish(v1) error = %v", err)
	}
	if v1 != 1 {
		t.Errorf("v1 = %d, want 1", v1)
	}
	v2, vid2, _, err := repo.Publish(ctx, wf.ID, u1, defV2, "v2", now.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("Publish(v2) error = %v", err)
	}
	if v2 != 2 || vid2 == vid1 {
		t.Errorf("v2 = %d id %d, want version 2 with a new id (v1 id %d)", v2, vid2, vid1)
	}
	loaded, _ = repo.FindOwned(ctx, u1, wf.ID)
	if loaded.Status != StatusPublished || loaded.PublishedVersionID == nil || *loaded.PublishedVersionID != vid2 {
		t.Errorf("workflow after publish = %+v", loaded)
	}
	numbers, err := repo.VersionNumbers(ctx, []int64{vid1, vid2})
	if err != nil || numbers[vid1] != 1 || numbers[vid2] != 2 {
		t.Errorf("VersionNumbers() = %v, %v", numbers, err)
	}
	if _, _, _, err := repo.Publish(ctx, wf.ID, u2, defV1, "", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("Publish(other user) error = %v, want ErrNotFound", err)
	}

	// Versions listing and lookup.
	list, err := repo.ListVersions(ctx, wf.ID)
	if err != nil || len(list) != 2 || list[0].Version != 2 || list[1].Version != 1 {
		t.Fatalf("ListVersions() = %+v, %v", list, err)
	}
	if list[1].Changelog != "v1" || list[1].CreatedBy != u1 {
		t.Errorf("version 1 = %+v", list[1])
	}
	// Version lists only load summary columns; definitions are loaded by FindVersion.
	if len(list[1].Definition) != 0 {
		t.Errorf("ListVersions should omit definition, got %s", list[1].Definition)
	}
	got, err := repo.FindVersion(ctx, wf.ID, 1)
	if err != nil || got.ID != vid1 {
		t.Errorf("FindVersion(1) = %+v, %v", got, err)
	} else {
		assertJSONEqual(t, "FindVersion(1).Definition", got.Definition, string(defV1))
	}
	if _, err := repo.FindVersion(ctx, wf.ID, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("FindVersion(99) error = %v, want ErrNotFound", err)
	}

	// Second workflow for list/pagination/keyword/status filters.
	for i := 0; i < 2; i++ {
		extra := &Workflow{
			UserID:          u1,
			Name:            fmt.Sprintf("Extra %d", i),
			Status:          StatusDraft,
			DraftDefinition: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
			DraftRevision:   1,
			CreatedAt:       now.Add(time.Duration(i+5) * time.Minute),
			UpdatedAt:       now.Add(time.Duration(i+5) * time.Minute),
		}
		if err := repo.Create(ctx, extra); err != nil {
			t.Fatalf("Create(extra) error = %v", err)
		}
	}
	items, total, err := repo.List(ctx, ListFilter{UserID: u1, Page: 1, PageSize: 20})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("List() = %d items, total %d, err %v; want 3", len(items), total, err)
	}
	// Ordered by updated_at DESC.
	if items[0].Name != "Extra 1" || items[1].Name != "Extra 0" || items[2].Name != "Renamed" {
		t.Errorf("List order = %s, %s, %s", items[0].Name, items[1].Name, items[2].Name)
	}
	filtered, total, err := repo.List(ctx, ListFilter{UserID: u1, Keyword: "extra", Page: 1, PageSize: 20})
	if err != nil || total != 2 || len(filtered) != 2 {
		t.Errorf("List(keyword) = %d items, total %d, err %v", len(filtered), total, err)
	}
	published, total, err := repo.List(ctx, ListFilter{UserID: u1, Status: StatusPublished, Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(published) != 1 || published[0].ID != wf.ID {
		t.Errorf("List(status) = %+v, total %d, err %v", published, total, err)
	}
	page2, total, err := repo.List(ctx, ListFilter{UserID: u1, Page: 2, PageSize: 2})
	if err != nil || total != 3 || len(page2) != 1 {
		t.Errorf("List(page 2) = %d items, total %d, err %v", len(page2), total, err)
	}
	otherItems, total, err := repo.List(ctx, ListFilter{UserID: u2, Page: 1, PageSize: 20})
	if err != nil || total != 0 || len(otherItems) != 0 {
		t.Errorf("List(other user) = %d items, total %d, err %v", len(otherItems), total, err)
	}

	// Delete is a soft delete that also takes the workflow offline.
	if err := repo.Delete(ctx, u2, wf.ID, now.Add(10*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete(other user) error = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, u1, wf.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := repo.FindOwned(ctx, u1, wf.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("FindOwned(deleted) error = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, u1, wf.ID, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Delete() error = %v, want ErrNotFound", err)
	}
	var raw Workflow
	if err := db.Unscoped().Where("id = ?", wf.ID).First(&raw).Error; err != nil {
		t.Fatalf("load soft-deleted row: %v", err)
	}
	if !raw.DeletedAt.Valid || raw.Status != StatusDraft || raw.PublishedVersionID != nil {
		t.Errorf("soft-deleted row = %+v (deletedAt valid %v)", raw, raw.DeletedAt.Valid)
	}
	// Versions remain after soft delete.
	list, err = repo.ListVersions(ctx, wf.ID)
	if err != nil || len(list) != 2 {
		t.Errorf("versions after soft delete = %d, %v; want 2", len(list), err)
	}
}

func TestRepoIntegration_SaveDraftConcurrent(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	userRepo := user.NewRepo(db)
	repo := NewRepo(db)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	u := &user.User{Username: "wfc_" + suffix, Nickname: "WF", Role: user.RoleUser, Status: user.StatusActive}
	if err := userRepo.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM users WHERE id = ?", u.ID).Error; err != nil {
			t.Logf("cleanup user: %v", err)
		}
	})
	now := time.Now().UTC()
	wf := &Workflow{
		UserID:          u.ID,
		Name:            "Concurrent Draft",
		Status:          StatusDraft,
		DraftDefinition: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
		DraftRevision:   1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := repo.Create(ctx, wf); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	const workers = 2
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			def := JSONBlob(fmt.Sprintf(`{"schemaVersion":1,"nodes":[],"edges":[],"worker":%d}`, i))
			_, errs[i] = repo.SaveDraft(context.Background(), u.ID, wf.ID, 1, def, time.Now().UTC())
		}(i)
	}
	wg.Wait()

	success, conflicts := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected SaveDraft error: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("success=%d conflicts=%d, want 1 and 1", success, conflicts)
	}
	loaded, err := repo.FindOwned(ctx, u.ID, wf.ID)
	if err != nil || loaded.DraftRevision != 2 {
		t.Errorf("after concurrent save revision = %d, err %v", loaded.DraftRevision, err)
	}
}

func TestRepoIntegration_PublishConcurrent(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := t.Context()
	userRepo := user.NewRepo(db)
	repo := NewRepo(db)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	u := &user.User{Username: "wfp_" + suffix, Nickname: "WF", Role: user.RoleUser, Status: user.StatusActive}
	if err := userRepo.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM users WHERE id = ?", u.ID).Error; err != nil {
			t.Logf("cleanup user: %v", err)
		}
	})
	now := time.Now().UTC()
	wf := &Workflow{
		UserID:          u.ID,
		Name:            "Concurrent Publish",
		Status:          StatusDraft,
		DraftDefinition: JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`),
		DraftRevision:   1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := repo.Create(ctx, wf); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	const workers = 3
	versions := make([]int, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			versions[i], _, _, errs[i] = repo.Publish(context.Background(), wf.ID, u.ID, JSONBlob(`{"schemaVersion":1,"nodes":[],"edges":[]}`), "", time.Now().UTC())
		}(i)
	}
	wg.Wait()

	seen := make(map[int]bool)
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d Publish() error = %v", i, errs[i])
		}
		if seen[versions[i]] || versions[i] < 1 {
			t.Errorf("worker %d duplicate/invalid version %d", i, versions[i])
		}
		seen[versions[i]] = true
	}
	if !seen[1] || !seen[2] || !seen[3] {
		t.Errorf("versions = %v, want 1, 2 and 3", versions)
	}
	list, err := repo.ListVersions(ctx, wf.ID)
	if err != nil || len(list) != workers {
		t.Fatalf("ListVersions() = %d items, %v; want %d", len(list), err, workers)
	}
	for i, v := range list {
		wantVersion := workers - i
		if v.Version != wantVersion {
			t.Errorf("list[%d].Version = %d, want %d", i, v.Version, wantVersion)
		}
	}
}
