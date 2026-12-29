package workflow

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/response"
)

type fakeUserDirectory struct {
	nicknames map[int64]string
}

func (f *fakeUserDirectory) NicknamesByIDs(_ context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		if name, ok := f.nicknames[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func TestServiceRunSourceAndOwnershipHelpers(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	created, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "wf"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := f.svc.SaveDraft(t.Context(), 1, created.ID, minimalCustomDef(t, "v1"), 1); err != nil {
		t.Fatalf("SaveDraft() error = %v", err)
	}

	src, err := f.svc.RunSource(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("RunSource() error = %v", err)
	}
	if src.WorkflowID != created.ID || src.OwnerID != 1 || src.Name != "wf" || src.Status != StatusDraft {
		t.Errorf("src = %+v", src)
	}
	if string(src.DraftDefinition) != string(minimalCustomDef(t, "v1")) {
		t.Error("draft definition mismatch")
	}
	if src.PublishedVersionID != nil || src.PublishedDefinition != nil || src.PublishedVersionNumber != nil {
		t.Errorf("draft workflow should have no published fields: %+v", src)
	}
	if _, err := f.svc.RunSource(t.Context(), 999); err == nil {
		t.Error("RunSource(missing) error = nil")
	} else {
		requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	}

	if _, err := f.svc.Publish(t.Context(), 1, created.ID, "v1"); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	src, err = f.svc.RunSource(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("RunSource(published) error = %v", err)
	}
	if src.Status != StatusPublished || src.PublishedVersionID == nil || src.PublishedVersionNumber == nil || *src.PublishedVersionNumber != 1 {
		t.Errorf("published src = %+v", src)
	}
	if string(src.PublishedDefinition) != string(minimalCustomDef(t, "v1")) {
		t.Error("published definition mismatch")
	}

	if ok, err := f.svc.IsWorkflowOwner(t.Context(), 1, created.ID); err != nil || !ok {
		t.Errorf("IsWorkflowOwner(owner) = %v, %v", ok, err)
	}
	if ok, err := f.svc.IsWorkflowOwner(t.Context(), 2, created.ID); err != nil || ok {
		t.Errorf("IsWorkflowOwner(other) = %v, %v", ok, err)
	}
	names, err := f.svc.WorkflowNames(t.Context(), []int64{created.ID})
	if err != nil || names[created.ID] != "wf" {
		t.Errorf("WorkflowNames = %v, %v", names, err)
	}
	if err := f.svc.Delete(t.Context(), 1, created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	owned, err := f.svc.OwnedWorkflowIDs(t.Context(), 1)
	if err != nil || len(owned) != 1 || owned[0] != created.ID {
		t.Errorf("OwnedWorkflowIDs after delete = %v, %v", owned, err)
	}
	if ok, err := f.svc.IsWorkflowOwner(t.Context(), 1, created.ID); err != nil || !ok {
		t.Errorf("IsWorkflowOwner(deleted) = %v, %v", ok, err)
	}
	names, err = f.svc.WorkflowNames(t.Context(), []int64{created.ID})
	if err != nil || names[created.ID] != "wf" {
		t.Errorf("WorkflowNames(deleted) = %v, %v", names, err)
	}
}

func TestServiceValidateForRun(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	if errs, err := f.svc.ValidateForRun(t.Context(), 1, defWithLLM(t, 1)); err != nil || len(errs) != 0 {
		t.Errorf("ValidateForRun(valid llm) = %+v, %v", errs, err)
	}
	errs, err := f.svc.ValidateForRun(t.Context(), 1, defWithLLM(t, 99))
	if err != nil || !hasValidationCode(errs, definition.CodeModelConfigNotFound) {
		t.Errorf("ValidateForRun(llm 99) = %+v, %v", errs, err)
	}
	errs, err = f.svc.ValidateForRun(t.Context(), 1, defWithKB(t, 2))
	if err != nil || len(errs) != 0 {
		t.Errorf("ValidateForRun(valid kb) = %+v, %v", errs, err)
	}
	if errs, err := f.svc.ValidateForRun(t.Context(), 1, []byte(`{bad`)); err != nil || len(errs) == 0 {
		t.Errorf("ValidateForRun(malformed) = %+v, %v", errs, err)
	}
}

func TestServicePublishedWorkflows(t *testing.T) {
	t.Parallel()
	f := newWorkflowFixture(t)
	f.svc.users = &fakeUserDirectory{nicknames: map[int64]string{1: "Alice", 2: "Bob"}}

	wf1, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "售后问答", Description: "基于知识库"})
	if err != nil {
		t.Fatalf("Create(wf1) error = %v", err)
	}
	if _, err := f.svc.SaveDraft(t.Context(), 1, wf1.ID, minimalCustomDef(t, "{{ start_1.q }}"), 1); err != nil {
		t.Fatalf("SaveDraft(wf1) error = %v", err)
	}
	f.advance(time.Minute)
	if _, err := f.svc.Publish(t.Context(), 1, wf1.ID, ""); err != nil {
		t.Fatalf("Publish(wf1) error = %v", err)
	}
	f.advance(time.Minute)
	draftAfterPublish := []byte(`{"schemaVersion":1,"nodes":[{"id":"start_1","type":"start","config":{"inputs":[{"name":"draftOnly","type":"string","required":true}]}},{"id":"end_1","type":"end","config":{"outputs":[{"name":"r","value":"{{ start_1.draftOnly }}"}]}}],"edges":[{"id":"e1","source":"start_1","sourceHandle":"out","target":"end_1","targetHandle":"in"}]}`)
	if _, err := f.svc.SaveDraft(t.Context(), 1, wf1.ID, draftAfterPublish, 2); err != nil {
		t.Fatalf("SaveDraft(after publish) error = %v", err)
	}

	wf2, err := f.svc.Create(t.Context(), 2, CreateRequest{Name: "订单助手", Description: "订单查询"})
	if err != nil {
		t.Fatalf("Create(wf2) error = %v", err)
	}
	f.advance(time.Minute)
	if _, err := f.svc.Publish(t.Context(), 2, wf2.ID, ""); err != nil {
		t.Fatalf("Publish(wf2) error = %v", err)
	}
	if _, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "草稿"}); err != nil {
		t.Fatalf("Create(draft) error = %v", err)
	}

	page, err := f.svc.ListPublished(t.Context(), "", 1, 20)
	if err != nil {
		t.Fatalf("ListPublished() error = %v", err)
	}
	if page.Total != 2 || len(page.Items) != 2 || page.Page != 1 || page.PageSize != 20 {
		t.Fatalf("page = %+v", page)
	}
	if page.Items[0].ID != wf2.ID || page.Items[0].Name != "订单助手" || page.Items[0].OwnerNickname != "Bob" {
		t.Errorf("items[0] = %+v", page.Items[0])
	}
	if page.Items[1].ID != wf1.ID || page.Items[1].OwnerNickname != "Alice" || page.Items[1].PublishedVersion != 1 {
		t.Errorf("items[1] = %+v", page.Items[1])
	}
	if page.Items[1].PublishedAt == "" || len(page.Items[1].Inputs) != 1 || page.Items[1].Inputs[0].Name != "q" {
		t.Errorf("items[1] inputs/publishedAt = %+v", page.Items[1])
	}

	byName, err := f.svc.ListPublished(t.Context(), "售后", 1, 20)
	if err != nil || byName.Total != 1 || byName.Items[0].ID != wf1.ID {
		t.Errorf("keyword name = %+v, %v", byName, err)
	}
	byDesc, err := f.svc.ListPublished(t.Context(), "订单查询", 1, 20)
	if err != nil || byDesc.Total != 1 || byDesc.Items[0].ID != wf2.ID {
		t.Errorf("keyword description = %+v, %v", byDesc, err)
	}
	p2, err := f.svc.ListPublished(t.Context(), "", 2, 1)
	if err != nil || p2.Total != 2 || len(p2.Items) != 1 || p2.Items[0].ID != wf1.ID {
		t.Errorf("page 2 = %+v, %v", p2, err)
	}

	detail, err := f.svc.GetPublished(t.Context(), wf1.ID)
	if err != nil {
		t.Fatalf("GetPublished() error = %v", err)
	}
	if detail.ID != wf1.ID || detail.OwnerNickname != "Alice" || detail.PublishedVersion != 1 || len(detail.Inputs) != 1 || detail.Inputs[0].Name != "q" {
		t.Errorf("detail = %+v", detail)
	}
	if _, err := f.svc.GetPublished(t.Context(), 999); err == nil {
		t.Error("GetPublished(missing) error = nil")
	} else {
		requireWorkflowAppError(t, err, 404, response.CodeNotFound)
	}

	if _, err := f.svc.Offline(t.Context(), 1, wf1.ID); err != nil {
		t.Fatalf("Offline() error = %v", err)
	}
	if _, err := f.svc.GetPublished(t.Context(), wf1.ID); err == nil {
		t.Error("GetPublished(offline) error = nil")
	}
	page, err = f.svc.ListPublished(t.Context(), "", 1, 20)
	if err != nil || page.Total != 1 || page.Items[0].ID != wf2.ID {
		t.Errorf("after offline = %+v, %v", page, err)
	}

	if _, err := f.svc.ListPublished(t.Context(), strings.Repeat("a", 101), 1, 20); err == nil {
		t.Error("long keyword error = nil")
	}
	if _, err := f.svc.ListPublished(t.Context(), "", 0, 20); err == nil {
		t.Error("page 0 error = nil")
	}
	if _, err := f.svc.ListPublished(t.Context(), "", 1, 101); err == nil {
		t.Error("pageSize 101 error = nil")
	}
}
