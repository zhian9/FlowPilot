package condition

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/flowpilot/flowpilot/backend/internal/engine/template"
)

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func leafRaw(op, left string, right *string) json.RawMessage {
	var b strings.Builder
	b.WriteString(`{"type":"condition","operator":`)
	b.WriteString(jsonString(op))
	b.WriteString(`,"left":`)
	b.WriteString(jsonString(left))
	if right != nil {
		b.WriteString(`,"right":`)
		b.WriteString(jsonString(*right))
	}
	b.WriteString("}")
	return json.RawMessage(b.String())
}

func groupRaw(logic string, children ...json.RawMessage) json.RawMessage {
	var b strings.Builder
	b.WriteString(`{"type":"group","logic":`)
	b.WriteString(jsonString(logic))
	b.WriteString(`,"conditions":[`)
	for i, child := range children {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(child)
	}
	b.WriteString("]}")
	return json.RawMessage(b.String())
}

func mustParse(t *testing.T, raw json.RawMessage) *Expr {
	t.Helper()
	expr, problems := Parse(raw)
	if len(problems) > 0 {
		t.Fatalf("Parse(%s) problems = %+v", raw, problems)
	}
	return expr
}

func TestParseValid(t *testing.T) {
	t.Parallel()
	right := "订单"
	tests := []struct {
		name    string
		raw     json.RawMessage
		leaves  int
		tmplCnt int
	}{
		{
			name:    "single leaf",
			raw:     groupRaw("and", leafRaw("contains", "{{ llm_1.text }}", &right)),
			leaves:  1,
			tmplCnt: 2,
		},
		{
			name: "nested or",
			raw: groupRaw("or",
				leafRaw("eq", "{{ a }}", &right),
				groupRaw("and", leafRaw("is_empty", "{{ b }}", nil), leafRaw("gt", "1", strPtr("0"))),
			),
			leaves:  3,
			tmplCnt: 5,
		},
		{
			name: "depth 3 allowed",
			raw: groupRaw("and",
				groupRaw("or",
					groupRaw("and", leafRaw("eq", "{{ a }}", strPtr("1"))),
				),
			),
			leaves:  1,
			tmplCnt: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expr := mustParse(t, tt.raw)
			if expr.Type != TypeGroup {
				t.Errorf("root type = %q", expr.Type)
			}
			fields := expr.TemplateFields()
			if len(fields) != tt.tmplCnt {
				t.Errorf("TemplateFields() = %d (%+v), want %d", len(fields), fields, tt.tmplCnt)
			}
			if got := countLeaves(expr); got != tt.leaves {
				t.Errorf("leaf count = %d, want %d", got, tt.leaves)
			}
		})
	}
}

func strPtr(s string) *string { return &s }

func countLeaves(e *Expr) int {
	if e.Type == TypeCondition {
		return 1
	}
	n := 0
	for _, c := range e.Children {
		n += countLeaves(c)
	}
	return n
}

func TestParseInvalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		raw     string
		path    string
		wantSub string
	}{
		{name: "empty", raw: ``, path: "", wantSub: "不能为空"},
		{name: "null", raw: `null`, path: "", wantSub: "不能为空"},
		{name: "not object", raw: `[]`, path: "", wantSub: "必须是对象"},
		{name: "missing type", raw: `{"logic":"and","conditions":[]}`, path: "type", wantSub: "缺少 type"},
		{name: "bad type", raw: `{"type":"foo"}`, path: "type", wantSub: "group 或 condition"},
		{name: "root condition leaf", raw: string(leafRaw("eq", "1", strPtr("1"))), path: "", wantSub: "根节点必须是 group"},
		{name: "missing logic", raw: `{"type":"group","conditions":[{"type":"condition","left":"a","operator":"is_empty"}]}`, path: "logic", wantSub: "缺少 logic"},
		{name: "bad logic", raw: `{"type":"group","logic":"xor","conditions":[{"type":"condition","left":"a","operator":"is_empty"}]}`, path: "logic", wantSub: "and 或 or"},
		{name: "missing conditions", raw: `{"type":"group","logic":"and"}`, path: "conditions", wantSub: "缺少 conditions"},
		{name: "empty conditions", raw: `{"type":"group","logic":"and","conditions":[]}`, path: "conditions", wantSub: "1～20"},
		{name: "unknown group field", raw: `{"type":"group","logic":"and","extra":1,"conditions":[{"type":"condition","left":"a","operator":"is_empty"}]}`, path: "extra", wantSub: "未知字段"},
		{name: "too deep", raw: string(groupRaw("and", groupRaw("or", groupRaw("and", groupRaw("or", leafRaw("is_empty", "a", nil)))))), path: "conditions[0].conditions[0].conditions[0]", wantSub: "嵌套深度"},
		{name: "missing left", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","operator":"is_empty"}]}`, path: "conditions[0].left", wantSub: "缺少 left"},
		{name: "missing operator", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","left":"a"}]}`, path: "conditions[0].operator", wantSub: "缺少 operator"},
		{name: "unknown operator", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","left":"a","operator":"matches"}]}`, path: "conditions[0].operator", wantSub: "不支持的运算符"},
		{name: "missing right", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","left":"a","operator":"eq"}]}`, path: "conditions[0].right", wantSub: "需要 right"},
		{name: "null right", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","left":"a","operator":"eq","right":null}]}`, path: "conditions[0].right", wantSub: "需要 right"},
		{name: "non-string right", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","left":"a","operator":"eq","right":5}]}`, path: "conditions[0].right", wantSub: "必须是模板字符串"},
		{name: "unexpected right", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","left":"a","operator":"is_empty","right":"x"}]}`, path: "conditions[0].right", wantSub: "不需要 right"},
		{name: "unknown condition field", raw: `{"type":"group","logic":"and","conditions":[{"type":"condition","left":"a","operator":"is_empty","extra":true}]}`, path: "conditions[0].extra", wantSub: "未知字段"},
		{name: "too many leaves", raw: string(manyLeaves(21)), path: "conditions[20]", wantSub: "叶子总数不能超过 20"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var raw json.RawMessage
			if tt.raw != "" {
				raw = json.RawMessage(tt.raw)
			}
			_, problems := Parse(raw)
			if len(problems) == 0 {
				t.Fatalf("Parse(%s) problems = none, want containing %q", tt.raw, tt.wantSub)
			}
			found := false
			for _, p := range problems {
				if p.Path == tt.path && strings.Contains(p.Message, tt.wantSub) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("problems = %+v, want path=%q containing %q", problems, tt.path, tt.wantSub)
			}
		})
	}
}

func manyLeaves(n int) json.RawMessage {
	children := make([]json.RawMessage, n)
	for i := range children {
		children[i] = leafRaw("is_empty", "{{ x }}", nil)
	}
	return groupRaw("and", children...)
}

func evalCase(t *testing.T, op, leftKey string, rightKey *string, values map[string]any) bool {
	t.Helper()
	right := rightKey
	expr := mustParse(t, groupRaw("and", leafRaw(op, "{{ v."+leftKey+" }}", right)))
	ok, err := expr.Eval(map[string]any{"v": values})
	if err != nil {
		t.Fatalf("Eval(%s) error = %v", op, err)
	}
	return ok
}

func TestEvalOperators(t *testing.T) {
	t.Parallel()
	objA := map[string]any{"a": float64(1), "b": "x"}
	objB := map[string]any{"a": float64(1), "b": "x"}
	arrA := []any{float64(1), "two"}
	arrB := []any{float64(1), "two"}

	tests := []struct {
		name  string
		op    string
		left  any
		right any
		want  bool
	}{
		// eq / neq
		{name: "eq numbers", op: OpEq, left: float64(1), right: float64(1.0), want: true},
		{name: "eq number and numeric string", op: OpEq, left: float64(1), right: "1", want: true},
		{name: "eq numeric string and number", op: OpEq, left: "01", right: float64(1), want: true},
		{name: "eq two strings byte compare", op: OpEq, left: "01", right: "1", want: false},
		{name: "eq strings", op: OpEq, left: "abc", right: "abc", want: true},
		{name: "eq bools", op: OpEq, left: true, right: true, want: true},
		{name: "eq bools differ", op: OpEq, left: true, right: false, want: false},
		{name: "eq bool and string", op: OpEq, left: true, right: "true", want: false},
		{name: "eq objects deep", op: OpEq, left: objA, right: objB, want: true},
		{name: "eq objects deep differ", op: OpEq, left: map[string]any{"a": float64(1)}, right: map[string]any{"a": float64(2)}, want: false},
		{name: "eq arrays deep", op: OpEq, left: arrA, right: arrB, want: true},
		{name: "eq arrays differ", op: OpEq, left: []any{float64(1)}, right: []any{float64(2)}, want: false},
		{name: "eq object vs array", op: OpEq, left: objA, right: arrA, want: false},
		{name: "eq number vs non numeric string", op: OpEq, left: float64(1), right: "one", want: false},
		{name: "neq numbers", op: OpNeq, left: float64(1), right: float64(2), want: true},
		{name: "neq equal", op: OpNeq, left: float64(1), right: float64(1), want: false},
		{name: "neq cross type", op: OpNeq, left: float64(1), right: "x", want: true},
		// ordering
		{name: "gt true", op: OpGt, left: float64(2), right: float64(1), want: true},
		{name: "gt equal", op: OpGt, left: float64(1), right: float64(1), want: false},
		{name: "gt numeric string", op: OpGt, left: "10", right: float64(2), want: true},
		{name: "gt non numeric string", op: OpGt, left: "abc", right: float64(2), want: false},
		{name: "gt bool", op: OpGt, left: true, right: float64(0), want: false},
		{name: "gte equal", op: OpGte, left: float64(2), right: float64(2), want: true},
		{name: "gte lower", op: OpGte, left: float64(1), right: float64(2), want: false},
		{name: "lt true", op: OpLt, left: float64(1), right: float64(2), want: true},
		{name: "lt equal", op: OpLt, left: float64(2), right: float64(2), want: false},
		{name: "lte equal", op: OpLte, left: float64(2), right: float64(2), want: true},
		{name: "lte greater", op: OpLte, left: float64(3), right: float64(2), want: false},
		{name: "lt negative numbers", op: OpLt, left: "-5", right: "-1", want: true},
		// contains / not_contains
		{name: "contains string", op: OpContains, left: "这是一个订单问题", right: "订单", want: true},
		{name: "contains string missing", op: OpContains, left: "hello", right: "world", want: false},
		{name: "contains string number right", op: OpContains, left: "order-123", right: float64(123), want: true},
		{name: "contains array eq element", op: OpContains, left: []any{float64(1), "x"}, right: "1", want: true},
		{name: "contains array missing", op: OpContains, left: []any{float64(1), "x"}, right: float64(2), want: false},
		{name: "contains non container", op: OpContains, left: float64(1), right: float64(1), want: false},
		{name: "not contains string", op: OpNotContains, left: "hello", right: "z", want: true},
		{name: "not contains present", op: OpNotContains, left: "hello", right: "ell", want: false},
		{name: "not contains non container", op: OpNotContains, left: float64(1), right: float64(1), want: true},
		// starts_with / ends_with
		{name: "starts_with true", op: OpStartsWith, left: "hello world", right: "hello", want: true},
		{name: "starts_with false", op: OpStartsWith, left: "hello world", right: "world", want: false},
		{name: "starts_with non string", op: OpStartsWith, left: float64(1), right: "1", want: false},
		{name: "ends_with true", op: OpEndsWith, left: "hello world", right: "world", want: true},
		{name: "ends_with false", op: OpEndsWith, left: "hello world", right: "hello", want: false},
		{name: "ends_with right non string", op: OpEndsWith, left: "123", right: float64(3), want: false},
		// in / not_in
		{name: "in array", op: OpIn, left: "b", right: []any{"a", "b", "c"}, want: true},
		{name: "in array numeric eq", op: OpIn, left: float64(2), right: []any{"1", "2"}, want: true},
		{name: "in array missing", op: OpIn, left: "z", right: []any{"a"}, want: false},
		{name: "in non array", op: OpIn, left: "a", right: "a", want: false},
		{name: "not_in missing", op: OpNotIn, left: "z", right: []any{"a"}, want: true},
		{name: "not_in non array", op: OpNotIn, left: "a", right: "a", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expr := mustParse(t, groupRaw("and", leafRaw(tt.op, "{{ v.left }}", strPtr("{{ v.right }}"))))
			got, err := expr.Eval(map[string]any{"v": map[string]any{"left": tt.left, "right": tt.right}})
			if err != nil {
				t.Fatalf("Eval() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("Eval() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEvalLiteralRight(t *testing.T) {
	t.Parallel()
	// A right side without {{ }} is a literal string.
	expr := mustParse(t, groupRaw("and", leafRaw(OpEq, "{{ v.x }}", strPtr("100"))))
	ok, err := expr.Eval(map[string]any{"v": map[string]any{"x": float64(100)}})
	if err != nil || !ok {
		t.Errorf("Eval() = %v, %v; want true", ok, err)
	}
}

func TestEvalIsEmpty(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		val  any
		want bool
	}{
		{name: "nil", val: nil, want: true},
		{name: "empty string", val: "", want: true},
		{name: "non-empty string", val: "x", want: false},
		{name: "empty array", val: []any{}, want: true},
		{name: "non-empty array", val: []any{float64(1)}, want: false},
		{name: "empty object", val: map[string]any{}, want: true},
		{name: "non-empty object", val: map[string]any{"a": 1}, want: false},
		{name: "zero number", val: float64(0), want: false},
		{name: "false bool", val: false, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expr := mustParse(t, groupRaw("and", leafRaw(OpIsEmpty, "{{ v.x }}", nil)))
			got, err := expr.Eval(map[string]any{"v": map[string]any{"x": tt.val}})
			if err != nil {
				t.Fatalf("Eval(is_empty) error = %v", err)
			}
			if got != tt.want {
				t.Errorf("is_empty = %v, want %v", got, tt.want)
			}

			notExpr := mustParse(t, groupRaw("and", leafRaw(OpIsNotEmpty, "{{ v.x }}", nil)))
			gotNot, err := notExpr.Eval(map[string]any{"v": map[string]any{"x": tt.val}})
			if err != nil {
				t.Fatalf("Eval(is_not_empty) error = %v", err)
			}
			if gotNot != !tt.want {
				t.Errorf("is_not_empty = %v, want %v", gotNot, !tt.want)
			}
		})
	}
}

func TestEvalGroups(t *testing.T) {
	t.Parallel()
	scope := map[string]any{"v": map[string]any{"a": float64(1), "b": float64(2), "s": "hello"}}
	trueLeaf := leafRaw(OpEq, "{{ v.a }}", strPtr("1"))
	falseLeaf := leafRaw(OpEq, "{{ v.b }}", strPtr("1"))

	tests := []struct {
		name string
		raw  json.RawMessage
		want bool
	}{
		{name: "and all true", raw: groupRaw("and", trueLeaf, leafRaw(OpContains, "{{ v.s }}", strPtr("ell"))), want: true},
		{name: "and one false", raw: groupRaw("and", trueLeaf, falseLeaf), want: false},
		{name: "or one true", raw: groupRaw("or", falseLeaf, trueLeaf), want: true},
		{name: "or all false", raw: groupRaw("or", falseLeaf, falseLeaf), want: false},
		{name: "nested", raw: groupRaw("and", groupRaw("or", falseLeaf, trueLeaf), leafRaw(OpGte, "{{ v.b }}", strPtr("2"))), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expr := mustParse(t, tt.raw)
			got, err := expr.Eval(scope)
			if err != nil {
				t.Fatalf("Eval() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("Eval() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEvalTemplateErrors(t *testing.T) {
	t.Parallel()
	t.Run("left resolve error", func(t *testing.T) {
		expr := mustParse(t, groupRaw("and", leafRaw(OpIsEmpty, "{{ v.missing }}", nil)))
		_, err := expr.Eval(map[string]any{"v": map[string]any{}})
		if err == nil {
			t.Fatal("Eval() error = nil, want error")
		}
		var resolveErr *template.ResolveError
		if !errors.As(err, &resolveErr) {
			t.Errorf("error = %v (%T), want wrapping *template.ResolveError", err, err)
		}
	})
	t.Run("right resolve error", func(t *testing.T) {
		expr := mustParse(t, groupRaw("and", leafRaw(OpEq, "{{ v.a }}", strPtr("{{ v.missing }}"))))
		_, err := expr.Eval(map[string]any{"v": map[string]any{"a": 1}})
		var resolveErr *template.ResolveError
		if err == nil || !errors.As(err, &resolveErr) {
			t.Errorf("Eval() error = %v, want *template.ResolveError", err)
		}
	})
	t.Run("left syntax error at eval time", func(t *testing.T) {
		expr := mustParse(t, groupRaw("and", leafRaw(OpIsEmpty, "{{ bad", nil)))
		_, err := expr.Eval(map[string]any{})
		var syntaxErr *template.SyntaxError
		if err == nil || !errors.As(err, &syntaxErr) {
			t.Errorf("Eval() error = %v, want *template.SyntaxError", err)
		}
	})
}

func TestEvalInvalidExpression(t *testing.T) {
	t.Parallel()
	var nilExpr *Expr
	if _, err := nilExpr.Eval(map[string]any{}); err == nil {
		t.Error("nil Eval() error = nil")
	}
	if _, err := (&Expr{Type: "weird"}).Eval(map[string]any{}); err == nil {
		t.Error("unknown type Eval() error = nil")
	}
	if _, err := (&Expr{Type: TypeGroup, Logic: "xor"}).Eval(map[string]any{}); err == nil {
		t.Error("unknown logic Eval() error = nil")
	}
	if _, err := (&Expr{Type: TypeCondition, Operator: "nope", Left: "x"}).Eval(map[string]any{}); err == nil {
		t.Error("unsupported operator Eval() error = nil")
	}
	if _, err := (&Expr{Type: TypeCondition, Operator: OpEq, Left: "x"}).Eval(map[string]any{}); err == nil {
		t.Error("missing right Eval() error = nil")
	}
	if _, err := applyOperator("nope", nil, nil); err == nil {
		t.Error("applyOperator(nope) error = nil")
	}
}

func TestTemplateFieldsPaths(t *testing.T) {
	t.Parallel()
	right := "{{ llm_1.text }}"
	expr := mustParse(t, groupRaw("or",
		leafRaw("contains", "{{ start.q }}", &right),
		groupRaw("and", leafRaw("is_empty", "{{ start.x }}", nil)),
	))
	fields := expr.TemplateFields()
	wantPaths := []string{"conditions[0].left", "conditions[0].right", "conditions[1].conditions[0].left"}
	if len(fields) != len(wantPaths) {
		t.Fatalf("fields = %+v, want %d entries", fields, len(wantPaths))
	}
	for i, want := range wantPaths {
		if fields[i].Path != want {
			t.Errorf("fields[%d].Path = %q, want %q", i, fields[i].Path, want)
		}
	}
	if got := fmt.Sprint(fields[0].Value); got != "{{ start.q }}" {
		t.Errorf("fields[0].Value = %q", got)
	}
}
