package nodes

import (
	"context"
	"fmt"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/engine/template"
)

// EndExecutor evaluates the end node's output templates.
type EndExecutor struct{}

// NewEnd creates an EndExecutor.
func NewEnd() *EndExecutor { return &EndExecutor{} }

// Type implements engine.Executor.
func (e *EndExecutor) Type() string { return definition.NodeTypeEnd }

// DefaultTimeout implements engine.Executor.
func (e *EndExecutor) DefaultTimeout() time.Duration { return 5 * time.Second }

// Validate implements engine.Executor.
func (e *EndExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *EndExecutor) Execute(_ context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.EndConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	outputs := make(map[string]any, len(cfg.Outputs))
	for _, o := range cfg.Outputs {
		tmpl, err := template.Parse(o.Value)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeTemplateSyntax,
				fmt.Sprintf("节点 %s 的 outputs.%s 模板语法错误：%v", req.Node.ID, o.Name, err),
				false, err,
			)
		}
		value, err := tmpl.Eval(req.Scope)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeTemplateResolveError,
				fmt.Sprintf("节点 %s 的 outputs.%s 模板求值失败（模板 %q）：%v", req.Node.ID, o.Name, o.Value, err),
				false, err,
			)
		}
		outputs[o.Name] = value
	}
	return engine.NodeResult{Input: outputs, Output: outputs}, nil
}
