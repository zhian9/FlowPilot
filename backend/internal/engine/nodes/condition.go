package nodes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/engine/condition"
	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/engine/template"
)

// ConditionExecutor evaluates a condition expression tree.
type ConditionExecutor struct{}

// NewCondition creates a ConditionExecutor.
func NewCondition() *ConditionExecutor { return &ConditionExecutor{} }

// Type implements engine.Executor.
func (e *ConditionExecutor) Type() string { return definition.NodeTypeCondition }

// DefaultTimeout implements engine.Executor.
func (e *ConditionExecutor) DefaultTimeout() time.Duration { return 5 * time.Second }

// Validate implements engine.Executor.
func (e *ConditionExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *ConditionExecutor) Execute(_ context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.ConditionConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	expr, problems := condition.Parse(cfg.Expression)
	if len(problems) > 0 || expr == nil {
		msg := "条件表达式结构非法"
		if len(problems) > 0 {
			msg = fmt.Sprintf("%s：%s", msg, problems[0].Message)
		}
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s %s", req.Node.ID, msg), false, nil)
	}
	tree, result, err := expr.EvalTree(req.Scope)
	if err != nil {
		code := engine.CodeTemplateResolveError
		var syntaxErr *template.SyntaxError
		var resolveErr *template.ResolveError
		switch {
		case errors.As(err, &syntaxErr):
			code = engine.CodeTemplateSyntax
		case errors.As(err, &resolveErr):
			code = engine.CodeTemplateResolveError
		default:
			code = engine.CodeNodeExecutionFailed
		}
		return engine.NodeResult{}, engine.NewNodeError(
			code, fmt.Sprintf("节点 %s 的条件求值失败：%v", req.Node.ID, err), false, err)
	}
	return engine.NodeResult{
		Input:  map[string]any{"expression": tree},
		Output: map[string]any{"result": result},
	}, nil
}
