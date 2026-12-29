package execution

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/response"
)

func TestApprovalCoordinatorEnsureAndReuse(t *testing.T) {
	t.Parallel()
	repo := newFakeExecRepo()
	coord := NewApprovalCoordinator(repo, 5*time.Millisecond)
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	coord.now = func() time.Time { return base }
	ctx := t.Context()

	info, err := coord.EnsureApproval(ctx, engine.ApprovalRequest{
		RunID: 10, NodeID: "approval_1", ApproverUserID: 7, Title: "确认", Description: "说明",
	})
	if err != nil {
		t.Fatalf("EnsureApproval() error = %v", err)
	}
	if info.ID <= 0 || info.Status != engine.ApprovalStatusPending {
		t.Fatalf("EnsureApproval() = %+v", info)
	}
	row, err := repo.FindApprovalByID(ctx, info.ID)
	if err != nil {
		t.Fatalf("FindApprovalByID() error = %v", err)
	}
	if row.RunID != 10 || row.NodeID != "approval_1" || row.ApproverUserID != 7 ||
		row.Status != ApprovalStatusPending || row.Title != "确认" || row.Description != "说明" ||
		row.DecisionComment != "" || row.DecidedAt != nil || !row.CreatedAt.Equal(base) || !row.UpdatedAt.Equal(base) {
		t.Errorf("created approval = %+v", row)
	}

	// Second Ensure reuses the pending row and does not create another.
	info2, err := coord.EnsureApproval(ctx, engine.ApprovalRequest{
		RunID: 10, NodeID: "approval_1", ApproverUserID: 7, Title: "另一个标题", Description: "",
	})
	if err != nil {
		t.Fatalf("second EnsureApproval() error = %v", err)
	}
	if info2.ID != info.ID || info2.Status != engine.ApprovalStatusPending {
		t.Errorf("second EnsureApproval() = %+v, want same pending ID %d", info2, info.ID)
	}
	rows, total, err := repo.ListApprovals(ctx, ApprovalListFilter{ApproverUserID: 7, Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(rows) != 1 {
		t.Errorf("approvals = %d total=%d err=%v, want 1", len(rows), total, err)
	}

	// Concurrent Ensure calls on the same key converge to one row.
	repo2 := newFakeExecRepo()
	coord2 := NewApprovalCoordinator(repo2, 5*time.Millisecond)
	var wg sync.WaitGroup
	ids := make(chan int64, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := coord2.EnsureApproval(ctx, engine.ApprovalRequest{
				RunID: 20, NodeID: "approval_1", ApproverUserID: 7, Title: "并发", Description: "",
			})
			if err != nil {
				t.Errorf("concurrent EnsureApproval() error = %v", err)
				return
			}
			ids <- res.ID
		}()
	}
	wg.Wait()
	close(ids)
	var first int64
	for id := range ids {
		if first == 0 {
			first = id
		} else if id != first {
			t.Errorf("concurrent Ensure returned different IDs %d and %d", first, id)
		}
	}
	rows, total, err = repo2.ListApprovals(ctx, ApprovalListFilter{ApproverUserID: 7, Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(rows) != 1 {
		t.Errorf("concurrent approvals = %d total=%d err=%v, want 1", len(rows), total, err)
	}

	// Approved and rejected decisions are reused directly.
	repo.seedApproval(&NodeApproval{
		ID: 50, RunID: 30, NodeID: "approval_1", ApproverUserID: 7,
		Status: ApprovalStatusApproved, Title: "同意", DecisionComment: "已同意", CreatedAt: base,
	})
	info, err = coord.EnsureApproval(ctx, engine.ApprovalRequest{RunID: 30, NodeID: "approval_1", ApproverUserID: 7, Title: "新标题"})
	if err != nil || info.ID != 50 || info.Status != engine.ApprovalStatusApproved || info.Comment != "已同意" {
		t.Errorf("EnsureApproval(approved) = %+v, %v", info, err)
	}
	rejectedAt := base.Add(time.Minute)
	repo.seedApproval(&NodeApproval{
		ID: 51, RunID: 31, NodeID: "approval_1", ApproverUserID: 7,
		Status: ApprovalStatusRejected, Title: "拒绝", DecisionComment: "不行", DecidedAt: &rejectedAt, CreatedAt: base,
	})
	info, err = coord.EnsureApproval(ctx, engine.ApprovalRequest{RunID: 31, NodeID: "approval_1", ApproverUserID: 7, Title: "新标题"})
	if err != nil || info.ID != 51 || info.Status != engine.ApprovalStatusRejected || info.Comment != "不行" {
		t.Errorf("EnsureApproval(rejected) = %+v, %v", info, err)
	}
	row, _ = repo.FindApprovalByID(ctx, 51)
	if row.Title != "拒绝" || row.DecisionComment != "不行" || row.DecidedAt == nil {
		t.Errorf("rejected row was modified: %+v", row)
	}

	// Canceled rows are reset to pending and wait again.
	repo.seedApproval(&NodeApproval{
		ID: 52, RunID: 32, NodeID: "approval_1", ApproverUserID: 7,
		Status: ApprovalStatusCanceled, Title: "旧标题", Description: "旧说明",
		DecisionComment: "旧意见", DecidedAt: &rejectedAt, CreatedAt: base,
	})
	info, err = coord.EnsureApproval(ctx, engine.ApprovalRequest{
		RunID: 32, NodeID: "approval_1", ApproverUserID: 7, Title: "新标题", Description: "新说明",
	})
	if err != nil || info.ID != 52 || info.Status != engine.ApprovalStatusPending || info.Comment != "" {
		t.Fatalf("EnsureApproval(canceled) = %+v, %v", info, err)
	}
	row, _ = repo.FindApprovalByID(ctx, 52)
	if row.Status != ApprovalStatusPending || row.Title != "新标题" || row.Description != "新说明" ||
		row.DecisionComment != "" || row.DecidedAt != nil || !row.UpdatedAt.Equal(base) {
		t.Errorf("reset approval = %+v", row)
	}
}

func TestApprovalCoordinatorWaitAndCancel(t *testing.T) {
	t.Parallel()
	repo := newFakeExecRepo()
	coord := NewApprovalCoordinator(repo, 5*time.Millisecond)
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	repo.seedApproval(&NodeApproval{
		ID: 60, RunID: 1, NodeID: "approval_1", ApproverUserID: 7,
		Status: ApprovalStatusPending, Title: "确认", CreatedAt: base,
	})
	ctx := t.Context()

	// A decision recorded while waiting is observed by WaitDecision.
	go func() {
		time.Sleep(15 * time.Millisecond)
		_, _ = repo.UpdateApprovalDecision(ctx, 60, ApprovalStatusApproved, "同意", base.Add(time.Second))
	}()
	info, err := coord.WaitDecision(ctx, 60)
	if err != nil {
		t.Fatalf("WaitDecision() error = %v", err)
	}
	if info.ID != 60 || info.Status != engine.ApprovalStatusApproved || info.Comment != "同意" {
		t.Errorf("WaitDecision() = %+v", info)
	}

	// Already non-pending returns immediately.
	info, err = coord.WaitDecision(ctx, 60)
	if err != nil || info.Status != engine.ApprovalStatusApproved || info.Comment != "同意" {
		t.Errorf("WaitDecision(decided) = %+v, %v", info, err)
	}

	// Context timeout returns ctx.Err and leaves the row pending.
	repo.seedApproval(&NodeApproval{
		ID: 61, RunID: 2, NodeID: "approval_1", ApproverUserID: 7,
		Status: ApprovalStatusPending, Title: "确认", CreatedAt: base,
	})
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := coord.WaitDecision(waitCtx, 61); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitDecision(timeout) error = %v, want DeadlineExceeded", err)
	}
	row, _ := repo.FindApprovalByID(ctx, 61)
	if row.Status != ApprovalStatusPending {
		t.Errorf("WaitDecision timeout modified status: %+v", row)
	}

	// CancelApproval conditionally moves pending -> canceled.
	if err := coord.CancelApproval(ctx, 61); err != nil {
		t.Fatalf("CancelApproval() error = %v", err)
	}
	row, _ = repo.FindApprovalByID(ctx, 61)
	if row.Status != ApprovalStatusCanceled || row.DecidedAt == nil {
		t.Errorf("canceled approval = %+v", row)
	}
	// Canceling again (or canceling an approved row) is a no-op.
	if err := coord.CancelApproval(ctx, 61); err != nil {
		t.Errorf("second CancelApproval() error = %v", err)
	}
	if err := coord.CancelApproval(ctx, 60); err != nil {
		t.Errorf("CancelApproval(approved) error = %v", err)
	}
	row, _ = repo.FindApprovalByID(ctx, 60)
	if row.Status != ApprovalStatusApproved {
		t.Errorf("approved approval was canceled: %+v", row)
	}
}

func TestServiceListApprovals(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	f.wfs.names[10] = "审批工作流"
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	f.repo.seedRun(&WorkflowRun{ID: 1, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "running", Input: JSONBlob(`{}`), CreatedAt: base, UpdatedAt: base})
	f.repo.seedRun(&WorkflowRun{ID: 2, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 1, Status: "running", Input: JSONBlob(`{}`), CreatedAt: base, UpdatedAt: base})
	decided := base.Add(time.Minute)
	f.repo.seedApproval(&NodeApproval{ID: 1, RunID: 1, NodeID: "approval_1", ApproverUserID: 1, Status: ApprovalStatusPending, Title: "待审批1", Description: "说明1", CreatedAt: base.Add(time.Second)})
	f.repo.seedApproval(&NodeApproval{ID: 2, RunID: 2, NodeID: "approval_1", ApproverUserID: 1, Status: ApprovalStatusApproved, Title: "已通过", DecisionComment: "同意", DecidedAt: &decided, CreatedAt: base.Add(2 * time.Second)})
	f.repo.seedApproval(&NodeApproval{ID: 3, RunID: 2, NodeID: "approval_2", ApproverUserID: 1, Status: ApprovalStatusCanceled, Title: "已取消", CreatedAt: base.Add(3 * time.Second)})
	f.repo.seedApproval(&NodeApproval{ID: 4, RunID: 1, NodeID: "approval_3", ApproverUserID: 2, Status: ApprovalStatusPending, Title: "别人的", CreatedAt: base.Add(4 * time.Second)})

	// Default status is pending and scoped to the approver.
	page, err := f.svc.ListApprovals(t.Context(), 1, "", 0, 1, 20)
	if err != nil {
		t.Fatalf("ListApprovals() error = %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Page != 1 || page.PageSize != 20 {
		t.Fatalf("page = %+v", page)
	}
	item := page.Items[0]
	if item.ID != 1 || item.RunID != 1 || item.WorkflowID != 10 || item.WorkflowName != "审批工作流" ||
		item.NodeID != "approval_1" || item.Title != "待审批1" || item.Description != "说明1" ||
		item.Status != ApprovalStatusPending || item.DecisionComment != "" || item.DecidedAt != nil ||
		item.CreatedAt != "2026-12-29T10:00:01.000Z" {
		t.Errorf("item = %+v", item)
	}

	// status=all includes all statuses for the user, newest first.
	all, err := f.svc.ListApprovals(t.Context(), 1, "all", 0, 1, 20)
	if err != nil {
		t.Fatalf("ListApprovals(all) error = %v", err)
	}
	if all.Total != 3 || len(all.Items) != 3 {
		t.Fatalf("all = %+v", all)
	}
	if all.Items[0].ID != 3 || all.Items[1].ID != 2 || all.Items[2].ID != 1 {
		t.Errorf("order = %d,%d,%d", all.Items[0].ID, all.Items[1].ID, all.Items[2].ID)
	}
	if all.Items[1].Status != ApprovalStatusApproved || all.Items[1].DecisionComment != "同意" ||
		all.Items[1].DecidedAt == nil || *all.Items[1].DecidedAt != "2026-12-29T10:01:00.000Z" {
		t.Errorf("approved item = %+v", all.Items[1])
	}
	if all.Items[0].Status != ApprovalStatusCanceled {
		t.Errorf("canceled item = %+v", all.Items[0])
	}

	// runId filter and pagination.
	byRun, err := f.svc.ListApprovals(t.Context(), 1, "all", 2, 1, 20)
	if err != nil || byRun.Total != 2 || len(byRun.Items) != 2 {
		t.Errorf("runId filter = %+v, %v", byRun, err)
	}
	p1, err := f.svc.ListApprovals(t.Context(), 1, "all", 0, 1, 2)
	if err != nil || p1.Total != 3 || len(p1.Items) != 2 || p1.Items[0].ID != 3 {
		t.Errorf("page1 = %+v, %v", p1, err)
	}
	p2, err := f.svc.ListApprovals(t.Context(), 1, "all", 0, 2, 2)
	if err != nil || len(p2.Items) != 1 || p2.Items[0].ID != 1 {
		t.Errorf("page2 = %+v, %v", p2, err)
	}
	// User 2 sees only their own approval.
	user2, err := f.svc.ListApprovals(t.Context(), 2, "", 0, 1, 20)
	if err != nil || user2.Total != 1 || user2.Items[0].ID != 4 {
		t.Errorf("user2 = %+v, %v", user2, err)
	}
	// Empty page returns non-nil items.
	empty, err := f.svc.ListApprovals(t.Context(), 3, "", 0, 1, 20)
	if err != nil || empty.Total != 0 || empty.Items == nil {
		t.Errorf("empty = %+v, %v", empty, err)
	}

	// Validation errors.
	for _, tc := range []struct {
		name     string
		status   string
		runID    int64
		page     int
		pageSize int
	}{
		{name: "bad status", status: "weird", page: 1, pageSize: 20},
		{name: "negative runId", runID: -1, page: 1, pageSize: 20},
		{name: "page zero", page: 0, pageSize: 20},
		{name: "pageSize zero", page: 1, pageSize: 0},
		{name: "pageSize too large", page: 1, pageSize: 101},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.svc.ListApprovals(t.Context(), 1, tc.status, tc.runID, tc.page, tc.pageSize)
			requireExecAppError(t, err, 400, response.CodeValidationFailed)
		})
	}
}

func TestServiceDecideApproval(t *testing.T) {
	t.Parallel()
	f := newExecFixture(t)
	f.setWorkflow(draftSource(t, 10, 1))
	f.wfs.names[10] = "审批工作流"
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	f.repo.seedRun(&WorkflowRun{ID: 1, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 2, Status: "running", Input: JSONBlob(`{}`), CreatedAt: base, UpdatedAt: base})
	f.repo.seedRun(&WorkflowRun{ID: 2, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 2, Status: "succeeded", Input: JSONBlob(`{}`), CreatedAt: base, UpdatedAt: base})
	f.repo.seedApproval(&NodeApproval{ID: 1, RunID: 1, NodeID: "approval_1", ApproverUserID: 2, Status: ApprovalStatusPending, Title: "确认", CreatedAt: base})
	f.repo.seedApproval(&NodeApproval{ID: 2, RunID: 2, NodeID: "approval_1", ApproverUserID: 2, Status: ApprovalStatusPending, Title: "终态运行", CreatedAt: base})
	f.repo.seedApproval(&NodeApproval{ID: 3, RunID: 1, NodeID: "approval_2", ApproverUserID: 2, Status: ApprovalStatusApproved, Title: "已处理", CreatedAt: base})
	f.repo.seedApproval(&NodeApproval{ID: 4, RunID: 1, NodeID: "approval_3", ApproverUserID: 2, Status: ApprovalStatusPending, Title: "拒绝", CreatedAt: base})

	// Validation and permissions.
	if _, err := f.svc.DecideApproval(t.Context(), 2, 1, "maybe", ""); err == nil {
		t.Error("expected invalid decision error")
	} else {
		requireExecAppError(t, err, 400, response.CodeValidationFailed)
	}
	if _, err := f.svc.DecideApproval(t.Context(), 2, 1, "approved", strings.Repeat("a", 501)); err == nil {
		t.Error("expected comment length error")
	} else {
		requireExecAppError(t, err, 400, response.CodeValidationFailed)
	}
	_, err := f.svc.DecideApproval(t.Context(), 2, 0, "approved", "")
	requireExecAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.DecideApproval(t.Context(), 2, 999, "approved", "")
	requireExecAppError(t, err, 404, response.CodeNotFound)
	// User 1 owns the workflow but is not the approver (triggerer) -> 404.
	_, err = f.svc.DecideApproval(t.Context(), 1, 1, "approved", "")
	requireExecAppError(t, err, 404, response.CodeNotFound)

	// Approval on a terminal run -> 40901.
	_, err = f.svc.DecideApproval(t.Context(), 2, 2, "approved", "")
	requireExecAppError(t, err, 409, response.CodeConflict)
	// Already decided approval -> 40901.
	_, err = f.svc.DecideApproval(t.Context(), 2, 3, "approved", "")
	requireExecAppError(t, err, 409, response.CodeConflict)

	// Successful approval.
	approval, err := f.svc.DecideApproval(t.Context(), 2, 1, ApprovalStatusApproved, "同意退款")
	if err != nil {
		t.Fatalf("DecideApproval() error = %v", err)
	}
	if approval.ID != 1 || approval.RunID != 1 || approval.WorkflowID != 10 || approval.WorkflowName != "审批工作流" ||
		approval.NodeID != "approval_1" || approval.Title != "确认" || approval.Status != ApprovalStatusApproved ||
		approval.DecisionComment != "同意退款" || approval.DecidedAt == nil || *approval.DecidedAt != "2026-12-29T10:00:00.000Z" {
		t.Errorf("approval = %+v", approval)
	}
	row, _ := f.repo.FindApprovalByID(t.Context(), 1)
	if row.Status != ApprovalStatusApproved || row.DecisionComment != "同意退款" || row.DecidedAt == nil {
		t.Errorf("stored approval = %+v", row)
	}
	// Second decision -> 40901 (already processed).
	_, err = f.svc.DecideApproval(t.Context(), 2, 1, ApprovalStatusRejected, "改主意")
	requireExecAppError(t, err, 409, response.CodeConflict)

	// Rejection with empty comment.
	rej, err := f.svc.DecideApproval(t.Context(), 2, 4, ApprovalStatusRejected, "")
	if err != nil {
		t.Fatalf("DecideApproval(reject) error = %v", err)
	}
	if rej.Status != ApprovalStatusRejected || rej.DecisionComment != "" {
		t.Errorf("rejected approval = %+v", rej)
	}
}

func TestExecutionAPI_Approvals(t *testing.T) {
	t.Parallel()
	r, f, _, _ := newExecTestRouter(t, 0)
	f.setWorkflow(draftSource(t, 10, 1))
	f.wfs.names[10] = "审批工作流"
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	f.repo.seedRun(&WorkflowRun{ID: 1, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 2, Status: "running", Input: JSONBlob(`{}`), CreatedAt: base, UpdatedAt: base})
	f.repo.seedRun(&WorkflowRun{ID: 2, WorkflowID: 10, RunMode: "debug", TriggerSource: "web_debug", TriggeredBy: 2, Status: "succeeded", Input: JSONBlob(`{}`), CreatedAt: base, UpdatedAt: base})
	f.repo.seedApproval(&NodeApproval{ID: 1, RunID: 1, NodeID: "approval_1", ApproverUserID: 2, Status: ApprovalStatusPending, Title: "确认", Description: "说明", CreatedAt: base})
	f.repo.seedApproval(&NodeApproval{ID: 2, RunID: 2, NodeID: "approval_1", ApproverUserID: 2, Status: ApprovalStatusPending, Title: "终态", CreatedAt: base})
	f.repo.seedApproval(&NodeApproval{ID: 3, RunID: 1, NodeID: "approval_2", ApproverUserID: 2, Status: ApprovalStatusApproved, Title: "已通过", CreatedAt: base})

	// List with defaults (pending) and all.
	w := execRequest(t, r, http.MethodGet, "/api/v1/approvals", 2, nil)
	env := requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	page := decodeExecMap(t, env.Data)
	if page["total"] != float64(2) || page["page"] != float64(1) || page["pageSize"] != float64(20) {
		t.Errorf("page = %v", page)
	}
	items := page["items"].([]any)
	first := items[0].(map[string]any)
	if first["workflowId"] != float64(10) || first["workflowName"] != "审批工作流" ||
		first["status"] != "pending" || first["decidedAt"] != nil {
		t.Errorf("item = %v", first)
	}
	for _, field := range []string{"id", "runId", "workflowId", "workflowName", "nodeId", "title", "description", "status", "decisionComment", "decidedAt", "createdAt"} {
		if _, ok := first[field]; !ok {
			t.Errorf("item missing field %q: %v", field, first)
		}
	}
	w = execRequest(t, r, http.MethodGet, "/api/v1/approvals?status=all&runId=1&page=1&pageSize=1", 2, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	all := decodeExecMap(t, env.Data)
	if all["total"] != float64(2) || len(all["items"].([]any)) != 1 {
		t.Errorf("filtered all = %v", all)
	}
	for _, q := range []string{"status=weird", "runId=abc", "runId=0", "page=0", "page=abc", "pageSize=101"} {
		w = execRequest(t, r, http.MethodGet, "/api/v1/approvals?"+q, 2, nil)
		requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	}
	w = execRequest(t, r, http.MethodGet, "/api/v1/approvals", 0, nil)
	requireExecEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
	// Other user sees nothing.
	w = execRequest(t, r, http.MethodGet, "/api/v1/approvals?status=all", 1, nil)
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	if decodeExecMap(t, env.Data)["total"] != float64(0) {
		t.Errorf("other user sees approvals: %s", env.Data)
	}

	// Decision endpoint.
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/1/decision", 2, []byte(`{"decision":"approved","comment":"同意"}`))
	env = requireExecEnvelope(t, w, http.StatusOK, response.CodeOK)
	res := decodeExecMap(t, env.Data)
	if res["id"] != float64(1) || res["status"] != "approved" || res["decisionComment"] != "同意" || res["decidedAt"] == nil {
		t.Errorf("decision response = %v", res)
	}
	// Already processed -> 409; terminal run -> 409.
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/1/decision", 2, []byte(`{"decision":"rejected"}`))
	requireExecEnvelope(t, w, http.StatusConflict, response.CodeConflict)
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/2/decision", 2, []byte(`{"decision":"approved"}`))
	requireExecEnvelope(t, w, http.StatusConflict, response.CodeConflict)
	// Not the approver -> 404; missing/invalid ID -> 404; bad body -> 400.
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/1/decision", 1, []byte(`{"decision":"approved"}`))
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/999/decision", 2, []byte(`{"decision":"approved"}`))
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/abc/decision", 2, []byte(`{"decision":"approved"}`))
	requireExecEnvelope(t, w, http.StatusNotFound, response.CodeNotFound)
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/2/decision", 2, []byte(`{bad`))
	requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/2/decision", 2, []byte(`{"decision":"maybe"}`))
	requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/2/decision", 2, []byte(`{"decision":"approved","comment":"`+strings.Repeat("x", 501)+`"}`))
	requireExecEnvelope(t, w, http.StatusBadRequest, response.CodeValidationFailed)
	w = execRequest(t, r, http.MethodPost, "/api/v1/approvals/2/decision", 0, []byte(`{"decision":"approved"}`))
	requireExecEnvelope(t, w, http.StatusUnauthorized, response.CodeUnauthenticated)
}
