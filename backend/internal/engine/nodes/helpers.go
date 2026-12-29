// Package nodes contains the built-in node executors for the v1 node types.
package nodes

import (
	"fmt"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/engine/template"
)

// evalTemplate parses and evaluates one template field, mapping failures to
// typed node errors with the node ID and field name in the message.
func evalTemplate(nodeID, field, raw string, scope map[string]any) (any, *engine.NodeError) {
	tmpl, err := template.Parse(raw)
	if err != nil {
		return nil, engine.NewNodeError(
			engine.CodeTemplateSyntax,
			fmt.Sprintf("节点 %s 的 %s 模板语法错误：%v", nodeID, field, err),
			false, err,
		)
	}
	value, err := tmpl.Eval(scope)
	if err != nil {
		return nil, engine.NewNodeError(
			engine.CodeTemplateResolveError,
			fmt.Sprintf("节点 %s 的 %s 模板求值失败（模板 %q）：%v", nodeID, field, raw, err),
			false, err,
		)
	}
	return value, nil
}

// evalTemplateString evaluates raw and converts the value to its string
// interpolation form.
func evalTemplateString(nodeID, field, raw string, scope map[string]any) (string, *engine.NodeError) {
	value, nerr := evalTemplate(nodeID, field, raw, scope)
	if nerr != nil {
		return "", nerr
	}
	s, err := template.Stringify(value)
	if err != nil {
		return "", engine.NewNodeError(
			engine.CodeTemplateResolveError,
			fmt.Sprintf("节点 %s 的 %s 模板值无法转换为字符串：%v", nodeID, field, err),
			false, err,
		)
	}
	return s, nil
}

// validateNoop is shared by executors whose configs are fully validated by
// the definition parser and validator.
func validateNoop() []definition.ValidationError { return nil }

func copyStringAnyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
