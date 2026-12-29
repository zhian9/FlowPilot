//go:build integration

package workflow

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/module/user"
)

func TestRepoIntegration_PublishedQueries(t *testing.T) {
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
		u := &user.User{Username: "pub_" + suf, Nickname: "PUB", Role: user.RoleUser, Status: user.StatusActive}
		if err := userRepo.Create(ctx, u); err != nil {
			t.Fatalf("create user: %v", err)
		}
		userIDs = append(userIDs, u.ID)
		return u.ID
	}
	u1 := newUser(suffix)
	u2 := newUser(suffix + "b")

	base := time.Now().UTC().Truncate(time.Millisecond)
	mkWf := func(userID int64, name, desc string, versionAt time.Time, def string) *Workflow {
		wf := &Workflow{
			UserID:          userID,
			Name:            name,
			Description:     desc,
			Status:          StatusDraft,
			DraftDefinition: JSONBlob(def),
			DraftRevision:   1,
			CreatedAt:       base,
			UpdatedAt:       base,
		}
		if err := repo.Create(ctx, wf); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if _, _, _, err := repo.Publish(ctx, wf.ID, userID, JSONBlob(def), "", versionAt); err != nil {
			t.Fatalf("Publish() error = %v", err)
		}
		return wf
	}
	def1 := `{"schemaVersion":1,"nodes":[{"id":"start_1","type":"start","config":{"inputs":[{"name":"question","type":"string","required":true}]}}],"edges":[]}`
	def2 := `{"schemaVersion":1,"nodes":[{"id":"start_1","type":"start","config":{"inputs":[{"name":"orderId","type":"string","required":true}]}}],"edges":[]}`
	wf1 := mkWf(u1, "售后问答", "基于知识库", base.Add(time.Minute), def1)
	wf2 := mkWf(u2, "订单助手", "订单查询流程", base.Add(2*time.Minute), def2)
	// Draft (unpublished) workflow created directly.
	draft := &Workflow{
		UserID: u1, Name: "草稿", Status: StatusDraft,
		DraftDefinition: JSONBlob(def1), DraftRevision: 1, CreatedAt: base, UpdatedAt: base,
	}
	if err := repo.Create(ctx, draft); err != nil {
		t.Fatalf("Create(draft) error = %v", err)
	}

	// Order by publish time desc: wf2 then wf1.
	rows, total, err := repo.ListPublished(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("ListPublished() error = %v", err)
	}
	if total != 2 || len(rows) != 2 {
		t.Fatalf("ListPublished() = %d rows, total %d; want 2", len(rows), total)
	}
	if rows[0].ID != wf2.ID || rows[0].PublishedVersion != 1 || rows[0].Name != "订单助手" || !rows[0].PublishedAt.Equal(base.Add(2*time.Minute)) {
		t.Errorf("rows[0] = %+v", rows[0])
	}
	if rows[1].ID != wf1.ID || rows[1].PublishedVersion != 1 || string(rows[1].PublishedDefinition) == "" {
		t.Errorf("rows[1] = %+v", rows[1])
	}
	if got := rows[1].PublishedDefinition; !strings.Contains(string(got), "question") {
		t.Errorf("published definition = %s, want the published snapshot", got)
	}

	// Keyword matches name or description.
	byName, total, err := repo.ListPublished(ctx, "售后", 1, 20)
	if err != nil || total != 1 || len(byName) != 1 || byName[0].ID != wf1.ID {
		t.Errorf("ListPublished(keyword name) = %+v, total %d, err %v", byName, total, err)
	}
	byDesc, total, err := repo.ListPublished(ctx, "订单查询", 1, 20)
	if err != nil || total != 1 || len(byDesc) != 1 || byDesc[0].ID != wf2.ID {
		t.Errorf("ListPublished(keyword desc) = %+v, total %d, err %v", byDesc, total, err)
	}

	// Pagination.
	page2, total, err := repo.ListPublished(ctx, "", 2, 1)
	if err != nil || total != 2 || len(page2) != 1 || page2[0].ID != wf1.ID {
		t.Errorf("ListPublished(page 2) = %+v, total %d, err %v", page2, total, err)
	}

	// GetPublished returns only published live workflows.
	got, err := repo.GetPublished(ctx, wf1.ID)
	if err != nil || got.ID != wf1.ID || got.PublishedVersion != 1 || !strings.Contains(string(got.PublishedDefinition), "question") {
		t.Errorf("GetPublished(wf1) = %+v, %v", got, err)
	}
	if _, err := repo.GetPublished(ctx, draft.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetPublished(draft) error = %v, want ErrNotFound", err)
	}

	// Republish creates v2 and updates the online version.
	if _, _, _, err := repo.Publish(ctx, wf1.ID, u1, JSONBlob(def2), "v2", base.Add(3*time.Minute)); err != nil {
		t.Fatalf("Publish(v2) error = %v", err)
	}
	got, err = repo.GetPublished(ctx, wf1.ID)
	if err != nil || got.PublishedVersion != 2 || !strings.Contains(string(got.PublishedDefinition), "orderId") {
		t.Errorf("GetPublished(wf1 v2) = %+v, %v", got, err)
	}

	// Offline removes it from published queries.
	if err := repo.UpdateMeta(ctx, u1, wf1.ID, map[string]any{"status": StatusDraft, "published_version_id": nil, "updated_at": base.Add(4 * time.Minute)}); err != nil {
		t.Fatalf("UpdateMeta(offline) error = %v", err)
	}
	if _, err := repo.GetPublished(ctx, wf1.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetPublished(offline) error = %v, want ErrNotFound", err)
	}
	rows, total, err = repo.ListPublished(ctx, "", 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != wf2.ID {
		t.Errorf("ListPublished(after offline) = %+v, total %d, err %v", rows, total, err)
	}
}
