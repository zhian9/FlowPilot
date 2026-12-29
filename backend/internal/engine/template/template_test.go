package template

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestParseValid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		raw          string
		wantRefs     int
		wantSingle   bool
		wantRoots    []string
		wantFirstRef string
	}{
		{name: "empty", raw: "", wantRefs: 0, wantSingle: false},
		{name: "plain text", raw: "hello {world}", wantRefs: 0, wantSingle: false},
		{name: "single ref", raw: "{{ start.q }}", wantRefs: 1, wantSingle: true, wantRoots: []string{"start"}, wantFirstRef: "start.q"},
		{name: "single ref with whitespace", raw: "  {{start.q}}  ", wantRefs: 1, wantSingle: true, wantRoots: []string{"start"}, wantFirstRef: "start.q"},
		{name: "interpolation", raw: "Hi {{ start.q }}!", wantRefs: 1, wantSingle: false, wantRoots: []string{"start"}, wantFirstRef: "start.q"},
		{name: "two refs", raw: "{{ a.x }} and {{ b.y }}", wantRefs: 2, wantSingle: false, wantRoots: []string{"a", "b"}, wantFirstRef: "a.x"},
		{name: "nested path", raw: "{{ http_1.body.data.items[0].name }}", wantRefs: 1, wantSingle: true, wantRoots: []string{"http_1"}, wantFirstRef: "http_1.body.data.items[0].name"},
		{name: "run root", raw: "{{ run.id }}", wantRefs: 1, wantSingle: true, wantRoots: []string{"run"}, wantFirstRef: "run.id"},
		{name: "json literal braces", raw: `{"a": 1}`, wantRefs: 0, wantSingle: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tmpl, err := Parse(tt.raw)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if tmpl.SingleRef != tt.wantSingle {
				t.Errorf("SingleRef = %v, want %v", tmpl.SingleRef, tt.wantSingle)
			}
			refs := tmpl.References()
			if len(refs) != tt.wantRefs {
				t.Fatalf("refs = %d (%+v), want %d", len(refs), refs, tt.wantRefs)
			}
			for i, root := range tt.wantRoots {
				if refs[i].Root != root {
					t.Errorf("refs[%d].Root = %q, want %q", i, refs[i].Root, root)
				}
			}
			if tt.wantFirstRef != "" && refs[0].Path() != tt.wantFirstRef {
				t.Errorf("refs[0].Path() = %q, want %q", refs[0].Path(), tt.wantFirstRef)
			}
		})
	}
}

func TestParseSyntaxErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
	}{
		{name: "unclosed", raw: "{{ start.q"},
		{name: "unclosed in middle", raw: "prefix {{ start.q }} suffix {{ broken"},
		{name: "empty ref", raw: "{{}}"},
		{name: "whitespace ref", raw: "{{   }}"},
		{name: "empty key", raw: "{{ start. }}"},
		{name: "double dot", raw: "{{ start..q }}"},
		{name: "empty index", raw: "{{ start[] }}"},
		{name: "unclosed index", raw: "{{ start[0 }}"},
		{name: "negative index", raw: "{{ start[-1] }}"},
		{name: "non-numeric index", raw: "{{ start[a] }}"},
		{name: "index overflow", raw: "{{ start[999999999999999999999999] }}"},
		{name: "root starts with digit", raw: "{{ 1start.q }}"},
		{name: "space inside path", raw: "{{ start . q }}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse(tt.raw)
			if err == nil {
				t.Fatalf("Parse(%q) error = nil, want syntax error", tt.raw)
			}
			var syntaxErr *SyntaxError
			if !errors.As(err, &syntaxErr) {
				t.Errorf("error type = %T, want *SyntaxError", err)
			}
		})
	}
}

func testScope() map[string]any {
	return map[string]any{
		"start": map[string]any{
			"q":    "hello",
			"n":    float64(3),
			"f":    1.5,
			"b":    true,
			"nilv": nil,
			"obj":  map[string]any{"k": "v", "n": float64(2)},
			"arr":  []any{float64(1), map[string]any{"x": "y"}},
			"strs": []string{"a", "b"},
		},
		"run": map[string]any{
			"id":            float64(1024),
			"mode":          "debug",
			"triggerSource": "web_debug",
		},
	}
}

func TestEvalSingleRefPreservesType(t *testing.T) {
	t.Parallel()
	scope := testScope()
	tests := []struct {
		name  string
		raw   string
		check func(v any) bool
	}{
		{name: "string", raw: "{{ start.q }}", check: func(v any) bool { s, ok := v.(string); return ok && s == "hello" }},
		{name: "whitespace", raw: "  {{ start.q }}\n", check: func(v any) bool { s, ok := v.(string); return ok && s == "hello" }},
		{name: "number", raw: "{{ start.n }}", check: func(v any) bool { f, ok := v.(float64); return ok && f == 3 }},
		{name: "boolean", raw: "{{ start.b }}", check: func(v any) bool { b, ok := v.(bool); return ok && b }},
		{name: "null", raw: "{{ start.nilv }}", check: func(v any) bool { return v == nil }},
		{name: "object", raw: "{{ start.obj }}", check: func(v any) bool { _, ok := v.(map[string]any); return ok }},
		{name: "array", raw: "{{ start.arr }}", check: func(v any) bool { _, ok := v.([]any); return ok }},
		{name: "index result", raw: "{{ start.arr[1].x }}", check: func(v any) bool { s, ok := v.(string); return ok && s == "y" }},
		{name: "whole node output", raw: "{{ start }}", check: func(v any) bool { _, ok := v.(map[string]any); return ok }},
		{name: "run id", raw: "{{ run.id }}", check: func(v any) bool { f, ok := v.(float64); return ok && f == 1024 }},
		{name: "run mode", raw: "{{ run.mode }}", check: func(v any) bool { s, ok := v.(string); return ok && s == "debug" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tmpl, err := Parse(tt.raw)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			got, err := tmpl.Eval(scope)
			if err != nil {
				t.Fatalf("Eval() error = %v", err)
			}
			if !tt.check(got) {
				t.Errorf("Eval() = %#v (%T)", got, got)
			}
		})
	}
}

func TestEvalInterpolation(t *testing.T) {
	t.Parallel()
	scope := testScope()
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "string", raw: "问题：{{ start.q }}！", want: "问题：hello！"},
		{name: "mixed types", raw: "n={{ start.n }}, f={{ start.f }}, b={{ start.b }}, nil=[{{ start.nilv }}]", want: "n=3, f=1.5, b=true, nil=[]"},
		{name: "object compact json", raw: "obj={{ start.obj }}", want: `obj={"k":"v","n":2}`},
		{name: "array compact json", raw: "arr={{ start.arr }}", want: `arr=[1,{"x":"y"}]`},
		{name: "multiple refs", raw: "{{ start.q }}-{{ run.mode }}", want: "hello-debug"},
		{name: "empty template", raw: "", want: ""},
		{name: "plain text unchanged", raw: `keep {"a": 1} and } lone`, want: `keep {"a": 1} and } lone`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tmpl, err := Parse(tt.raw)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			got, err := tmpl.Eval(scope)
			if err != nil {
				t.Fatalf("Eval() error = %v", err)
			}
			s, ok := got.(string)
			if !ok {
				t.Fatalf("Eval() type = %T, want string", got)
			}
			if s != tt.want {
				t.Errorf("Eval() = %q, want %q", s, tt.want)
			}
		})
	}
}

func TestEvalResolveErrors(t *testing.T) {
	t.Parallel()
	scope := testScope()
	tests := []struct {
		name     string
		raw      string
		wantPath string
		wantText string
	}{
		{name: "missing root", raw: "{{ nope.x }}", wantPath: "nope", wantText: "不存在"},
		{name: "missing key", raw: "{{ start.missing }}", wantPath: "start.missing", wantText: "不存在"},
		{name: "nested missing key", raw: "{{ start.obj.missing.deep }}", wantPath: "start.obj.missing", wantText: "不存在"},
		{name: "field on null", raw: "{{ start.nilv.x }}", wantPath: "start.nilv.x", wantText: "null"},
		{name: "field on string", raw: "{{ start.q.x }}", wantPath: "start.q.x", wantText: "对象"},
		{name: "index out of range", raw: "{{ start.arr[5] }}", wantPath: "start.arr[5]", wantText: "越界"},
		{name: "index on object", raw: "{{ start.obj[0] }}", wantPath: "start.obj[0]", wantText: "数组"},
		{name: "key on array", raw: "{{ start.arr.x }}", wantPath: "start.arr.x", wantText: "对象"},
		{name: "interpolation resolve error", raw: "value={{ start.missing }}", wantPath: "start.missing", wantText: "不存在"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tmpl, err := Parse(tt.raw)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			_, err = tmpl.Eval(scope)
			if err == nil {
				t.Fatal("Eval() error = nil, want ResolveError")
			}
			var resolveErr *ResolveError
			if !errors.As(err, &resolveErr) {
				t.Fatalf("error type = %T, want *ResolveError", err)
			}
			if resolveErr.Path != tt.wantPath {
				t.Errorf("Path = %q, want %q", resolveErr.Path, tt.wantPath)
			}
			if !strings.Contains(resolveErr.Reason, tt.wantText) {
				t.Errorf("Reason = %q, want containing %q", resolveErr.Reason, tt.wantText)
			}
			if resolveErr.Template != tt.raw {
				t.Errorf("Template = %q, want %q", resolveErr.Template, tt.raw)
			}
		})
	}
}

func TestStringify(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      any
		want    string
		wantErr bool
	}{
		{name: "nil", in: nil, want: ""},
		{name: "string", in: "abc", want: "abc"},
		{name: "true", in: true, want: "true"},
		{name: "false", in: false, want: "false"},
		{name: "whole float", in: float64(3), want: "3"},
		{name: "decimal float", in: float64(1.25), want: "1.25"},
		{name: "float32", in: float32(2.5), want: "2.5"},
		{name: "int", in: int(7), want: "7"},
		{name: "int64", in: int64(-9), want: "-9"},
		{name: "uint", in: uint(4), want: "4"},
		{name: "json number", in: json.Number("42"), want: "42"},
		{name: "map", in: map[string]any{"b": float64(2), "a": "x"}, want: `{"a":"x","b":2}`},
		{name: "slice", in: []any{"x", float64(1)}, want: `["x",1]`},
		{name: "unmarshalable", in: make(chan int), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Stringify(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Stringify() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Stringify() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("Stringify() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEvalMapStringString(t *testing.T) {
	t.Parallel()
	tmpl, err := Parse("{{ headers.content }}")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got, err := tmpl.Eval(map[string]any{"headers": map[string]string{"content": "text/plain"}})
	if err != nil || got != "text/plain" {
		t.Errorf("Eval() = %v, %v", got, err)
	}
}
