package nodes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/template"
)

const approvalCancelTimeout = 2 * time.Second

// HumanApprovalExecutor implements the human_approval node: it creates or
// reuses the node_approvals record and waits for the approver's decision.
type HumanApprovalExecutor struct {
	coordinator engine.ApprovalCoordinator
}

// NewHumanApproval creates a HumanApprovalExecutor.
func NewHumanApproval(coordinator engine.ApprovalCoordinator) *HumanApprovalExecutor {
	return &HumanApprovalExecutor{coordinator: coordinator}
}

// Type implements engine.Executor.
func (e *HumanApprovalExecutor) Type() string { return definition.NodeTypeHumanApproval }

// DefaultTimeout implements engine.Executor.
func (e *HumanApprovalExecutor) DefaultTimeout() time.Duration { return 300 * time.Second }

// Validate implements engine.Executor.
func (e *HumanApprovalExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *HumanApprovalExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.HumanApprovalConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	if err := ctx.Err(); err != nil {
		return engine.NodeResult{}, err
	}
	nodeID := req.Node.ID

	titleValue, nerr := evalTemplate(nodeID, "title", cfg.Title, req.Scope)
	if nerr != nil {
		return engine.NodeResult{}, nerr
	}
	title, err := template.Stringify(titleValue)
	if err != nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeTemplateResolveError,
			fmt.Sprintf("节点 %s 的 title 模板值无法转换为字符串", nodeID), false, err)
	}
	description := ""
	if cfg.Description != "" {
		descValue, nerr := evalTemplate(nodeID, "description", cfg.Description, req.Scope)
		if nerr != nil {
			return engine.NodeResult{}, nerr
		}
		s, err := template.Stringify(descValue)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeTemplateResolveError,
				fmt.Sprintf("节点 %s 的 description 模板值无法转换为字符串", nodeID), false, err)
		}
		description = s
	}
	input := map[string]any{
		"title":       title,
		"description": description,
	}
	if strings.TrimSpace(title) == "" {
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed,
			fmt.Sprintf("节点 %s 的审批标题不能为空", nodeID), false, nil)
	}
	if err := ctx.Err(); err != nil {
		return engine.NodeResult{Input: input}, err
	}
	if e.coordinator == nil {
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed,
			fmt.Sprintf("节点 %s 未配置审批协调器", nodeID), false, nil)
	}

	info, err := e.coordinator.EnsureApproval(ctx, engine.ApprovalRequest{
		RunID:          req.RunID,
		NodeID:         nodeID,
		ApproverUserID: req.TriggeredBy,
		Title:          title,
		Description:    description,
	})
	if err != nil {
		if ctx.Err() != nil {
			return engine.NodeResult{Input: input}, ctx.Err()
		}
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed,
			fmt.Sprintf("节点 %s 创建审批失败：%v", nodeID, err), false, err)
	}

	switch info.Status {
	case engine.ApprovalStatusApproved:
		return approvedApprovalResult(input, info.Comment), nil
	case engine.ApprovalStatusRejected:
		return engine.NodeResult{Input: input}, approvalRejectedError(info.Comment)
	case engine.ApprovalStatusPending:
		// Wait for a decision below.
	default:
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed,
			fmt.Sprintf("节点 %s 审批状态异常：%s", nodeID, info.Status), false, nil)
	}

	decision, err := e.coordinator.WaitDecision(ctx, info.ID)
	if err != nil {
		cause := ctx.Err()
		if cause == nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			cause = err
		}
		if cause != nil {
			cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), approvalCancelTimeout)
			_ = e.coordinator.CancelApproval(cancelCtx, info.ID)
			cancel()
			return engine.NodeResult{Input: input}, cause
		}
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed,
			fmt.Sprintf("节点 %s 等待审批失败：%v", nodeID, err), false, err)
	}
	switch decision.Status {
	case engine.ApprovalStatusApproved:
		return approvedApprovalResult(input, decision.Comment), nil
	case engine.ApprovalStatusRejected:
		return engine.NodeResult{Input: input}, approvalRejectedError(decision.Comment)
	default:
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed,
			fmt.Sprintf("节点 %s 审批状态异常：%s", nodeID, decision.Status), false, nil)
	}
}

func approvedApprovalResult(input map[string]any, comment string) engine.NodeResult {
	return engine.NodeResult{
		Input: input,
		Output: map[string]any{
			"approved": true,
			"comment":  comment,
		},
	}
}

func approvalRejectedError(comment string) *engine.NodeError {
	message := "人工审批被拒绝"
	if comment != "" {
		message += "：" + comment
	}
	return engine.NewNodeError(engine.CodeApprovalRejected, message, false, nil)
}
