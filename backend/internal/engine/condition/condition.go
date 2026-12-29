// Package condition implements parsing, structural validation and evaluation
// of condition expression trees (docs/workflow-engine.md section 6.2).
package condition

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/flowpilot/flowpilot/backend/internal/engine/template"
)

// Maximum expression limits.
const (
	MaxDepth    = 3
	MaxLeaves   = 20
	MaxChildren = 20
)

// Expression node types.
const (
	TypeGroup     = "group"
	TypeCondition = "condition"
)

// Group logic operators.
const (
	LogicAnd = "and"
	LogicOr  = "or"
)

// Leaf operators.
const (
	OpEq          = "eq"
	OpNeq         = "neq"
	OpGt          = "gt"
	OpGte         = "gte"
	OpLt          = "lt"
	OpLte         = "lte"
	OpContains    = "contains"
	OpNotContains = "not_contains"
	OpStartsWith  = "starts_with"
	OpEndsWith    = "ends_with"
	OpIn          = "in"
	OpNotIn       = "not_in"
	OpIsEmpty     = "is_empty"
	OpIsNotEmpty  = "is_not_empty"
)

// Expr is a parsed expression tree node.
type Expr struct {
	Type     string
	Logic    string
	Children []*Expr
	Left     string
	Operator string
	Right    *string
	// Path is the node's path relative to the expression root,
	// e.g. "conditions[0]" (empty for the root).
	Path string
}

// Problem is a structural validation problem with a path relative to the
// expression root.
type Problem struct {
	Path    string
	Message string
}

// TemplateField is a template string found in a condition leaf.
type TemplateField struct {
	// Path is relative to the expression root plus a field suffix,
	// e.g. "conditions[0].left".
	Path  string
	Value string
}

func operatorNeedsRight(op string) (needs bool, known bool) {
	switch op {
	case OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte,
		OpContains, OpNotContains, OpStartsWith, OpEndsWith,
		OpIn, OpNotIn:
		return true, true
	case OpIsEmpty, OpIsNotEmpty:
		return false, true
	default:
		return false, false
	}
}

type parser struct {
	problems  []Problem
	leaves    int
	leafLimit bool
}

func (p *parser) add(path, message string) {
	p.problems = append(p.problems, Problem{Path: path, Message: message})
}

// Parse parses and validates the raw expression JSON. It always returns the
// best-effort parsed tree (may be nil when the root is unusable) together
// with all structural problems.
func Parse(raw json.RawMessage) (*Expr, []Problem) {
	p := &parser{}
	if len(raw) == 0 || isNullRaw(raw) {
		return nil, []Problem{{Path: "", Message: "expression 不能为空"}}
	}
	root := p.parseNode(raw, "", 1)
	if root != nil && root.Type != TypeGroup {
		p.add("", "根节点必须是 group")
	}
	if p.leaves > MaxLeaves && !p.leafLimit {
		// Defensive: limit is normally reported while counting leaves.
		p.add("", fmt.Sprintf("条件表达式叶子总数不能超过 %d", MaxLeaves))
	}
	return root, p.problems
}

func (p *parser) parseNode(raw json.RawMessage, path string, depth int) *Expr {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		p.add(path, "表达式节点必须是对象")
		return nil
	}
	var nodeType string
	if r, ok := obj["type"]; !ok {
		p.add(joinPath(path, "type"), "缺少 type")
		return nil
	} else if err := json.Unmarshal(r, &nodeType); err != nil {
		p.add(joinPath(path, "type"), "type 必须是字符串")
		return nil
	}

	switch nodeType {
	case TypeGroup:
		return p.parseGroup(obj, path, depth)
	case TypeCondition:
		return p.parseConditionLeaf(obj, path)
	default:
		p.add(joinPath(path, "type"), "type 必须为 group 或 condition")
		return nil
	}
}

func (p *parser) checkUnknown(obj map[string]json.RawMessage, allowed map[string]struct{}, path string) {
	for key := range obj {
		if _, ok := allowed[key]; !ok {
			p.add(joinPath(path, key), fmt.Sprintf("未知字段 %s", key))
		}
	}
}

var (
	groupKeys     = map[string]struct{}{"type": {}, "logic": {}, "conditions": {}}
	conditionKeys = map[string]struct{}{"type": {}, "left": {}, "operator": {}, "right": {}}
)

func (p *parser) parseGroup(obj map[string]json.RawMessage, path string, depth int) *Expr {
	expr := &Expr{Type: TypeGroup, Path: path}
	if depth > MaxDepth {
		p.add(path, fmt.Sprintf("条件表达式嵌套深度不能超过 %d", MaxDepth))
		return expr
	}
	p.checkUnknown(obj, groupKeys, path)

	if r, ok := obj["logic"]; !ok {
		p.add(joinPath(path, "logic"), "缺少 logic")
	} else if err := json.Unmarshal(r, &expr.Logic); err != nil {
		p.add(joinPath(path, "logic"), "logic 必须是字符串")
	} else if expr.Logic != LogicAnd && expr.Logic != LogicOr {
		p.add(joinPath(path, "logic"), "logic 必须为 and 或 or")
	}

	r, ok := obj["conditions"]
	if !ok {
		p.add(joinPath(path, "conditions"), "缺少 conditions")
		return expr
	}
	var items []json.RawMessage
	if err := json.Unmarshal(r, &items); err != nil || items == nil {
		p.add(joinPath(path, "conditions"), "conditions 必须是数组")
		return expr
	}
	if len(items) < 1 || len(items) > MaxChildren {
		p.add(joinPath(path, "conditions"), fmt.Sprintf("conditions 数量需为 1～%d", MaxChildren))
	}
	for i, item := range items {
		childPath := joinPath(joinPath(path, "conditions"), fmt.Sprintf("[%d]", i))
		child := p.parseNode(item, childPath, depth+1)
		if child != nil {
			expr.Children = append(expr.Children, child)
		}
	}
	return expr
}

func (p *parser) parseConditionLeaf(obj map[string]json.RawMessage, path string) *Expr {
	expr := &Expr{Type: TypeCondition, Path: path}
	p.leaves++
	if p.leaves > MaxLeaves && !p.leafLimit {
		p.leafLimit = true
		p.add(path, fmt.Sprintf("条件表达式叶子总数不能超过 %d", MaxLeaves))
	}
	p.checkUnknown(obj, conditionKeys, path)

	if r, ok := obj["left"]; !ok {
		p.add(joinPath(path, "left"), "缺少 left")
	} else if err := json.Unmarshal(r, &expr.Left); err != nil {
		p.add(joinPath(path, "left"), "left 必须是模板字符串")
	}

	if r, ok := obj["operator"]; !ok {
		p.add(joinPath(path, "operator"), "缺少 operator")
	} else if err := json.Unmarshal(r, &expr.Operator); err != nil {
		p.add(joinPath(path, "operator"), "operator 必须是字符串")
	} else if needs, known := operatorNeedsRight(expr.Operator); !known {
		p.add(joinPath(path, "operator"), fmt.Sprintf("不支持的运算符 %s", expr.Operator))
	} else {
		rightRaw, hasRight := obj["right"]
		if needs {
			if !hasRight || isNullRaw(rightRaw) {
				p.add(joinPath(path, "right"), fmt.Sprintf("运算符 %s 需要 right", expr.Operator))
			} else {
				var right string
				if err := json.Unmarshal(rightRaw, &right); err != nil {
					p.add(joinPath(path, "right"), "right 必须是模板字符串")
				} else {
					expr.Right = &right
				}
			}
		} else if hasRight {
			p.add(joinPath(path, "right"), fmt.Sprintf("运算符 %s 不需要 right", expr.Operator))
		}
	}
	return expr
}

func isNullRaw(raw []byte) bool {
	return strings.TrimSpace(string(raw)) == "null"
}

func joinPath(base, elem string) string {
	if base == "" {
		return strings.TrimPrefix(elem, ".")
	}
	if strings.HasPrefix(elem, ".") {
		return base + elem
	}
	if strings.HasPrefix(elem, "[") {
		return base + elem
	}
	return base + "." + elem
}

// TemplateFields returns every template string in the tree (left and right
// of each condition leaf) with its path relative to the expression root.
func (e *Expr) TemplateFields() []TemplateField {
	if e == nil {
		return nil
	}
	var out []TemplateField
	e.collectTemplates(&out)
	return out
}

func (e *Expr) collectTemplates(out *[]TemplateField) {
	if e.Type == TypeCondition {
		*out = append(*out, TemplateField{Path: joinPath(e.Path, "left"), Value: e.Left})
		if e.Right != nil {
			*out = append(*out, TemplateField{Path: joinPath(e.Path, "right"), Value: *e.Right})
		}
		return
	}
	for _, child := range e.Children {
		if child != nil {
			child.collectTemplates(out)
		}
	}
}

// Eval evaluates the expression against scope.
func (e *Expr) Eval(scope map[string]any) (bool, error) {
	_, ok, err := e.EvalTree(scope)
	return ok, err
}

// EvalTree evaluates the expression and also returns the evaluated tree with
// each condition leaf's left/right replaced by their resolved values. This
// tree is what condition node_runs.input.expression records.
func (e *Expr) EvalTree(scope map[string]any) (map[string]any, bool, error) {
	if e == nil {
		return nil, false, errors.New("condition expression is nil")
	}
	switch e.Type {
	case TypeGroup:
		return e.evalGroup(scope)
	case TypeCondition:
		return e.evalLeaf(scope)
	default:
		return nil, false, fmt.Errorf("unknown expression node type %q", e.Type)
	}
}

func (e *Expr) evalGroup(scope map[string]any) (map[string]any, bool, error) {
	switch e.Logic {
	case LogicAnd, LogicOr:
	default:
		return nil, false, fmt.Errorf("unknown group logic %q", e.Logic)
	}
	children := make([]any, 0, len(e.Children))
	result := e.Logic == LogicAnd
	for _, child := range e.Children {
		tree, ok, err := child.EvalTree(scope)
		if err != nil {
			return nil, false, err
		}
		children = append(children, tree)
		if e.Logic == LogicAnd {
			result = result && ok
		} else {
			result = result || ok
		}
	}
	return map[string]any{
		"type":       TypeGroup,
		"logic":      e.Logic,
		"conditions": children,
	}, result, nil
}

func (e *Expr) evalLeaf(scope map[string]any) (map[string]any, bool, error) {
	left, err := evalTemplate(e.Left, scope)
	if err != nil {
		return nil, false, fmt.Errorf("condition left at %s: %w", e.Path, err)
	}
	needsRight, known := operatorNeedsRight(e.Operator)
	if !known {
		return nil, false, fmt.Errorf("unsupported operator %q", e.Operator)
	}
	var right any
	tree := map[string]any{
		"type":     TypeCondition,
		"operator": e.Operator,
		"left":     left,
	}
	if needsRight {
		if e.Right == nil {
			return nil, false, fmt.Errorf("operator %q requires right", e.Operator)
		}
		right, err = evalTemplate(*e.Right, scope)
		if err != nil {
			return nil, false, fmt.Errorf("condition right at %s: %w", e.Path, err)
		}
		tree["right"] = right
	}
	ok, err := applyOperator(e.Operator, left, right)
	if err != nil {
		return nil, false, err
	}
	return tree, ok, nil
}

func evalTemplate(s string, scope map[string]any) (any, error) {
	tmpl, err := template.Parse(s)
	if err != nil {
		return nil, err
	}
	return tmpl.Eval(scope)
}

func applyOperator(op string, left, right any) (bool, error) {
	switch op {
	case OpEq:
		return valuesEqual(left, right), nil
	case OpNeq:
		return !valuesEqual(left, right), nil
	case OpGt, OpGte, OpLt, OpLte:
		ln, okL := toNumber(left)
		rn, okR := toNumber(right)
		if !okL || !okR {
			return false, nil
		}
		switch op {
		case OpGt:
			return ln > rn, nil
		case OpGte:
			return ln >= rn, nil
		case OpLt:
			return ln < rn, nil
		default:
			return ln <= rn, nil
		}
	case OpContains:
		return contains(left, right), nil
	case OpNotContains:
		return !contains(left, right), nil
	case OpStartsWith:
		ls, okL := left.(string)
		rs, okR := right.(string)
		return okL && okR && strings.HasPrefix(ls, rs), nil
	case OpEndsWith:
		ls, okL := left.(string)
		rs, okR := right.(string)
		return okL && okR && strings.HasSuffix(ls, rs), nil
	case OpIn:
		return inArray(left, right), nil
	case OpNotIn:
		return !inArray(left, right), nil
	case OpIsEmpty:
		return isEmpty(left), nil
	case OpIsNotEmpty:
		return !isEmpty(left), nil
	default:
		return false, fmt.Errorf("unsupported operator %q", op)
	}
}

func contains(left, right any) bool {
	switch l := left.(type) {
	case string:
		rs, err := template.Stringify(right)
		if err != nil {
			return false
		}
		return strings.Contains(l, rs)
	case []any:
		for _, item := range l {
			if valuesEqual(item, right) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func inArray(left, right any) bool {
	arr, ok := right.([]any)
	if !ok {
		return false
	}
	for _, item := range arr {
		if valuesEqual(item, left) {
			return true
		}
	}
	return false
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	default:
		return false
	}
}

// valuesEqual implements the eq rules from workflow-engine.md section 6.2.
func valuesEqual(a, b any) bool {
	if an, ok := numericValue(a); ok {
		if bn, ok := numericValue(b); ok {
			return an == bn
		}
		if bs, ok := b.(string); ok {
			if bn, ok := parseNumericString(bs); ok {
				return an == bn
			}
		}
		return false
	}
	if bn, ok := numericValue(b); ok {
		if as, ok := a.(string); ok {
			if an, ok := parseNumericString(as); ok {
				return an == bn
			}
		}
		return false
	}
	if ab, ok := a.(bool); ok {
		bb, ok := b.(bool)
		return ok && ab == bb
	}
	if as, ok := a.(string); ok {
		bs, ok := b.(string)
		return ok && as == bs
	}
	if isObject(a) && isObject(b) {
		return reflect.DeepEqual(a, b)
	}
	if isArray(a) && isArray(b) {
		return reflect.DeepEqual(a, b)
	}
	return false
}

func isObject(v any) bool {
	switch v.(type) {
	case map[string]any, map[string]string:
		return true
	default:
		return false
	}
}

func isArray(v any) bool {
	_, ok := v.([]any)
	return ok
}

// numericValue converts Go numeric types to float64 (strings are not accepted).
func numericValue(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func parseNumericString(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// toNumber accepts both numbers and decimal numeric strings (for ordering
// comparisons). Booleans and other types are rejected.
func toNumber(v any) (float64, bool) {
	if n, ok := numericValue(v); ok {
		return n, true
	}
	if s, ok := v.(string); ok {
		return parseNumericString(s)
	}
	return 0, false
}
