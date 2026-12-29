package nodes

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
)

type fakeApprovalCoordinator struct {
	mu            sync.Mutex
	ensureReqs    []engine.ApprovalRequest
	ensureInfo    engine.ApprovalInfo
	ensureErr     error
	waitCalls     []int64
	waitInfo      engine.ApprovalInfo
	waitErr       error
	waitFn        func(ctx context.Context, id int64) (engine.ApprovalInfo, error)
	cancelCalls   []int64
	cancelCtxErrs []error
	cancelErr     error
}

func (f *fakeApprovalCoordinator) EnsureApproval(_ context.Context, req engine.ApprovalRequest) (engine.ApprovalInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureReqs = append(f.ensureReqs, req)
	return f.ensureInfo, f.ensureErr
}

func (f *fakeApprovalCoordinator) WaitDecision(ctx context.Context, approvalID int64) (engine.ApprovalInfo, error) {
	f.mu.Lock()
	f.waitCalls = append(f.waitCalls, approvalID)
	fn := f.waitFn
	info := f.waitInfo
	err := f.waitErr
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, approvalID)
	}
	return info, err
}

func (f *fakeApprovalCoordinator) CancelApproval(ctx context.Context, approvalID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelCalls = append(f.cancelCalls, approvalID)
	f.cancelCtxErrs = append(f.cancelCtxErrs, ctx.Err())
	return f.cancelErr
}

func (f *fakeApprovalCoordinator) ensureCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.ensureReqs)
}

func (f *fakeApprovalCoordinator) waitCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.waitCalls)
}

func (f *fakeApprovalCoordinator) cancelCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cancelCalls)
}

func approvalNodeReq(cfg *definition.HumanApprovalConfig, triggeredBy int64, scope map[string]any, log func(string, string, map[string]any)) engine.NodeRequest {
	return engine.NodeRequest{
		RunID:       42,
		OwnerID:     77,
		TriggeredBy: triggeredBy,
		Node:        definition.Node{ID: "approval_1", Type: definition.NodeTypeHumanApproval, Name: "人工审批", Config: cfg},
		Scope:       scope,
		Log:         log,
	}
}

func TestHumanApprovalExecutorMetadata(t *testing.T) {
	ex := NewHumanApproval(&fakeApprovalCoordinator{})
	if ex.Type() != definition.NodeTypeHumanApproval {
		t.Fatalf("Type = %q", ex.Type())
	}
	if ex.DefaultTimeout() != 300*time.Second {
		t.Fatalf("DefaultTimeout = %v", ex.DefaultTimeout())
	}
	if errs := ex.Validate(definition.Node{}, &definition.ValidateContext{}); len(errs) != 0 {
		t.Fatalf("Validate = %v", errs)
	}
}

func TestHumanApprovalExecutorApproved(t *testing.T) {
	t.Parallel()
	coord := &fakeApprovalCoordinator{
		ensureInfo: engine.ApprovalInfo{ID: 15, Status: engine.ApprovalStatusPending},
		waitInfo:   engine.ApprovalInfo{ID: 15, Status: engine.ApprovalStatusApproved, Comment: "同意"},
	}
	ex := NewHumanApproval(coord)
	var logs []string
	log := func(level, msg string, _ map[string]any) { logs = append(logs, level+":"+msg) }
	cfg := &definition.HumanApprovalConfig{
		Title:       "确认 {{ start.q }}",
		Description: "问题 {{ start.id }}",
	}
	res, err := ex.Execute(context.Background(), approvalNodeReq(cfg, 7, testScope(), log))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Output["approved"] != true || res.Output["comment"] != "同意" || len(res.Output) != 2 {
		t.Errorf("Output = %v", res.Output)
	}
	if res.Input["title"] != "确认 hello" || res.Input["description"] != "问题 123" || len(res.Input) != 2 {
		t.Errorf("Input = %v", res.Input)
	}
	if len(coord.ensureReqs) != 1 {
		t.Fatalf("ensure calls = %d, want 1", len(coord.ensureReqs))
	}
	got := coord.ensureReqs[0]
	if got != (engine.ApprovalRequest{
		RunID: 42, NodeID: "approval_1", ApproverUserID: 7,
		Title: "确认 hello", Description: "问题 123",
	}) {
		t.Errorf("EnsureApproval request = %+v", got)
	}
	if coord.waitCount() != 1 || coord.waitCalls[0] != 15 {
		t.Errorf("wait calls = %v", coord.waitCalls)
	}
	if coord.cancelCount() != 0 {
		t.Errorf("cancel calls = %v", coord.cancelCalls)
	}
	if len(logs) != 0 {
		t.Errorf("human_approval should not emit business logs: %v", logs)
	}

	// Empty comment is returned as an empty string.
	coord2 := &fakeApprovalCoordinator{
		ensureInfo: engine.ApprovalInfo{ID: 16, Status: engine.ApprovalStatusPending},
		waitInfo:   engine.ApprovalInfo{ID: 16, Status: engine.ApprovalStatusApproved, Comment: ""},
	}
	res, err = NewHumanApproval(coord2).Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "标题"}, 7, nil, nil))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if comment, ok := res.Output["comment"]; !ok || comment != "" {
		t.Errorf("Output = %v, want empty comment", res.Output)
	}
	if coord2.ensureReqs[0].Description != "" || res.Input["description"] != "" {
		t.Errorf("default description not empty: ensure=%+v input=%v", coord2.ensureReqs[0], res.Input)
	}
}

func TestHumanApprovalExecutorRejected(t *testing.T) {
	t.Parallel()
	tests := []struct {
		comment string
		wantMsg string
	}{
		{comment: "", wantMsg: "人工审批被拒绝"},
		{comment: "风险太高", wantMsg: "人工审批被拒绝：风险太高"},
	}
	for _, tt := range tests {
		t.Run("comment="+tt.comment, func(t *testing.T) {
			t.Parallel()
			coord := &fakeApprovalCoordinator{
				ensureInfo: engine.ApprovalInfo{ID: 15, Status: engine.ApprovalStatusPending},
				waitInfo:   engine.ApprovalInfo{ID: 15, Status: engine.ApprovalStatusRejected, Comment: tt.comment},
			}
			ex := NewHumanApproval(coord)
			res, err := ex.Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
			var nerr *engine.NodeError
			if !errors.As(err, &nerr) {
				t.Fatalf("err = %v, want NodeError", err)
			}
			if nerr.Code != engine.CodeApprovalRejected || nerr.Retryable || nerr.Message != tt.wantMsg {
				t.Fatalf("NodeError = %+v, want %q", nerr, tt.wantMsg)
			}
			if res.Input["title"] != "确认" {
				t.Errorf("input = %v", res.Input)
			}
			if coord.cancelCount() != 0 {
				t.Errorf("cancel calls = %v", coord.cancelCalls)
			}
		})
	}
}

func TestHumanApprovalExecutorReusesExistingDecision(t *testing.T) {
	t.Parallel()
	t.Run("approved reused", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{
			ensureInfo: engine.ApprovalInfo{ID: 20, Status: engine.ApprovalStatusApproved, Comment: "已同意"},
			waitFn: func(context.Context, int64) (engine.ApprovalInfo, error) {
				t.Error("WaitDecision must not be called for an existing approved approval")
				return engine.ApprovalInfo{}, nil
			},
		}
		res, err := NewHumanApproval(coord).Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["approved"] != true || res.Output["comment"] != "已同意" {
			t.Errorf("Output = %v", res.Output)
		}
		if coord.waitCount() != 0 || coord.cancelCount() != 0 {
			t.Errorf("wait=%d cancel=%d, want 0/0", coord.waitCount(), coord.cancelCount())
		}
	})

	t.Run("rejected reused", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{
			ensureInfo: engine.ApprovalInfo{ID: 21, Status: engine.ApprovalStatusRejected, Comment: "不行"},
			waitFn: func(context.Context, int64) (engine.ApprovalInfo, error) {
				t.Error("WaitDecision must not be called for an existing rejected approval")
				return engine.ApprovalInfo{}, nil
			},
		}
		_, err := NewHumanApproval(coord).Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeApprovalRejected ||
			nerr.Retryable || nerr.Message != "人工审批被拒绝：不行" {
			t.Fatalf("err = %v, want APPROVAL_REJECTED", err)
		}
		if coord.waitCount() != 0 {
			t.Errorf("wait calls = %d", coord.waitCount())
		}
	})

	t.Run("canceled reset to pending then approved", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{
			ensureInfo: engine.ApprovalInfo{ID: 22, Status: engine.ApprovalStatusPending},
			waitInfo:   engine.ApprovalInfo{ID: 22, Status: engine.ApprovalStatusApproved, Comment: "重审通过"},
		}
		res, err := NewHumanApproval(coord).Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["comment"] != "重审通过" || coord.waitCount() != 1 {
			t.Errorf("output=%v wait=%d", res.Output, coord.waitCount())
		}
	})
}

func TestHumanApprovalExecutorTitleAndDescriptionErrors(t *testing.T) {
	t.Parallel()
	t.Run("blank evaluated title", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{}
		res, err := NewHumanApproval(coord).Execute(context.Background(),
			approvalNodeReq(&definition.HumanApprovalConfig{Title: "  {{ start.nilval }}  "}, 7, testScope(), nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want non-retryable NODE_EXECUTION_FAILED", err)
		}
		if coord.ensureCount() != 0 {
			t.Error("EnsureApproval must not be called for blank title")
		}
		if res.Input["title"] != "" {
			t.Errorf("input = %v", res.Input)
		}
	})

	t.Run("empty literal title", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{}
		_, err := NewHumanApproval(coord).Execute(context.Background(),
			approvalNodeReq(&definition.HumanApprovalConfig{Title: ""}, 7, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
		if coord.ensureCount() != 0 {
			t.Error("EnsureApproval must not be called for empty title")
		}
	})

	t.Run("template errors", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name     string
			cfg      *definition.HumanApprovalConfig
			wantCode string
		}{
			{name: "title syntax", cfg: &definition.HumanApprovalConfig{Title: "{{ bad"}, wantCode: engine.CodeTemplateSyntax},
			{name: "title resolve", cfg: &definition.HumanApprovalConfig{Title: "{{ start.missing }}"}, wantCode: engine.CodeTemplateResolveError},
			{name: "description syntax", cfg: &definition.HumanApprovalConfig{Title: "ok", Description: "{{ bad"}, wantCode: engine.CodeTemplateSyntax},
			{name: "description resolve", cfg: &definition.HumanApprovalConfig{Title: "ok", Description: "{{ start.missing }}"}, wantCode: engine.CodeTemplateResolveError},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				coord := &fakeApprovalCoordinator{}
				_, err := NewHumanApproval(coord).Execute(context.Background(), approvalNodeReq(tt.cfg, 7, testScope(), nil))
				var nerr *engine.NodeError
				if !errors.As(err, &nerr) || nerr.Code != tt.wantCode || nerr.Retryable {
					t.Fatalf("err = %v, want %s", err, tt.wantCode)
				}
				if coord.ensureCount() != 0 {
					t.Error("EnsureApproval must not be called on template error")
				}
			})
		}
	})
}

func TestHumanApprovalExecutorWaitErrorsAndCancellation(t *testing.T) {
	t.Parallel()
	t.Run("timeout cancels pending approval", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{
			ensureInfo: engine.ApprovalInfo{ID: 30, Status: engine.ApprovalStatusPending},
			waitFn: func(ctx context.Context, _ int64) (engine.ApprovalInfo, error) {
				<-ctx.Done()
				return engine.ApprovalInfo{}, ctx.Err()
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := NewHumanApproval(coord).Execute(ctx, approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		var nerr *engine.NodeError
		if errors.As(err, &nerr) {
			t.Fatalf("timeout should return raw context error, got %+v", nerr)
		}
		if coord.cancelCount() != 1 || coord.cancelCalls[0] != 30 {
			t.Fatalf("cancel calls = %v, want [30]", coord.cancelCalls)
		}
		if coord.cancelCtxErrs[0] != nil {
			t.Errorf("CancelApproval context should be detached from cancellation, err = %v", coord.cancelCtxErrs[0])
		}
	})

	t.Run("cancel cancels pending approval", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		coord := &fakeApprovalCoordinator{
			ensureInfo: engine.ApprovalInfo{ID: 31, Status: engine.ApprovalStatusPending},
			waitFn: func(waitCtx context.Context, _ int64) (engine.ApprovalInfo, error) {
				cancel()
				<-waitCtx.Done()
				return engine.ApprovalInfo{}, waitCtx.Err()
			},
		}
		_, err := NewHumanApproval(coord).Execute(ctx, approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		var nerr *engine.NodeError
		if errors.As(err, &nerr) {
			t.Fatalf("cancel should return raw context error, got %+v", nerr)
		}
		if coord.cancelCount() != 1 || coord.cancelCalls[0] != 31 {
			t.Fatalf("cancel calls = %v, want [31]", coord.cancelCalls)
		}
		if coord.cancelCtxErrs[0] != nil {
			t.Errorf("CancelApproval context should not be canceled, err = %v", coord.cancelCtxErrs[0])
		}
	})

	t.Run("wait non-context error", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{
			ensureInfo: engine.ApprovalInfo{ID: 32, Status: engine.ApprovalStatusPending},
			waitErr:    errors.New("db down"),
		}
		_, err := NewHumanApproval(coord).Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
		if coord.cancelCount() != 0 {
			t.Errorf("cancel calls = %v, want none", coord.cancelCalls)
		}
	})

	t.Run("ensure error", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{ensureErr: errors.New("db down")}
		res, err := NewHumanApproval(coord).Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
		if res.Input["title"] != "确认" {
			t.Errorf("input = %v", res.Input)
		}
	})

	t.Run("already canceled context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		coord := &fakeApprovalCoordinator{}
		_, err := NewHumanApproval(coord).Execute(ctx, approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if coord.ensureCount() != 0 {
			t.Error("EnsureApproval must not be called with a canceled context")
		}
	})

	t.Run("nil coordinator and invalid config", func(t *testing.T) {
		t.Parallel()
		ex := NewHumanApproval(nil)
		_, err := ex.Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
		_, err = ex.Execute(context.Background(), engine.NodeRequest{Node: definition.Node{ID: "approval_1", Type: definition.NodeTypeHumanApproval}})
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
	})

	t.Run("unknown status", func(t *testing.T) {
		t.Parallel()
		coord := &fakeApprovalCoordinator{ensureInfo: engine.ApprovalInfo{ID: 1, Status: "weird"}}
		_, err := NewHumanApproval(coord).Execute(context.Background(), approvalNodeReq(&definition.HumanApprovalConfig{Title: "确认"}, 7, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
	})
}
