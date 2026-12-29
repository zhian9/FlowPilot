package nodes

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
)

func codeNodeReq(cfg *definition.CodeConfig, scope map[string]any, log func(string, string, map[string]any)) engine.NodeRequest {
	return engine.NodeRequest{
		Node:  definition.Node{ID: "code_1", Type: definition.NodeTypeCode, Name: "代码执行", Config: cfg},
		Scope: scope,
		Log:   log,
	}
}

func TestCodeExecutorMetadata(t *testing.T) {
	ex := NewCode()
	if ex.Type() != definition.NodeTypeCode {
		t.Fatalf("Type = %q", ex.Type())
	}
	if ex.DefaultTimeout() != 5*time.Second {
		t.Fatalf("DefaultTimeout = %v", ex.DefaultTimeout())
	}
	if errs := ex.Validate(definition.Node{}, &definition.ValidateContext{}); len(errs) != 0 {
		t.Fatalf("Validate = %v", errs)
	}
}

func TestCodeExecutorValuesAndInput(t *testing.T) {
	t.Parallel()
	ex := NewCode()
	scope := testScope()
	scope["start"].(map[string]any)["orderId"] = "A-1"
	scope["start"].(map[string]any)["items"] = []any{"x", "y", "z"}

	tests := []struct {
		name  string
		code  string
		input string
		check func(t *testing.T, value any)
	}{
		{
			name:  "object from input",
			input: "{{ start }}",
			code:  `return { message: input.orderId, total: input.items.length };`,
			check: func(t *testing.T, value any) {
				m, ok := value.(map[string]any)
				if !ok {
					t.Fatalf("value = %#v, want map", value)
				}
				if m["message"] != "A-1" || m["total"] != float64(3) {
					t.Errorf("value = %v", m)
				}
			},
		},
		{
			name: "array",
			code: `return [1, "two", true, null];`,
			check: func(t *testing.T, value any) {
				arr, ok := value.([]any)
				if !ok || len(arr) != 4 {
					t.Fatalf("value = %#v", value)
				}
				if arr[0] != float64(1) || arr[1] != "two" || arr[2] != true || arr[3] != nil {
					t.Errorf("array = %#v", arr)
				}
			},
		},
		{
			name: "primitives",
			code: `return {s: "ok", n: 42, f: 0.5, b: true, z: null, u: undefined};`,
			check: func(t *testing.T, value any) {
				m := value.(map[string]any)
				if m["s"] != "ok" || m["n"] != float64(42) || m["f"] != 0.5 ||
					m["b"] != true || m["z"] != nil || m["u"] != nil {
					t.Errorf("value = %#v", m)
				}
			},
		},
		{
			name:  "string return",
			code:  `return input + "!";`,
			input: "{{ start.q }}",
			check: func(t *testing.T, value any) {
				if value != "hello!" {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name:  "number input",
			input: "{{ start.n }}",
			code:  `return { type: typeof input, doubled: input * 2 };`,
			check: func(t *testing.T, value any) {
				m := value.(map[string]any)
				if m["type"] != "number" || m["doubled"] != float64(14) {
					t.Errorf("value = %v", m)
				}
			},
		},
		{
			name: "no return yields null",
			code: `var a = 1;`,
			check: func(t *testing.T, value any) {
				if value != nil {
					t.Errorf("value = %#v, want nil", value)
				}
			},
		},
		{
			name: "explicit undefined yields null",
			code: `return undefined;`,
			check: func(t *testing.T, value any) {
				if value != nil {
					t.Errorf("value = %#v, want nil", value)
				}
			},
		},
		{
			name: "json and math builtins",
			code: `return {
				parsed: JSON.parse('{"a":[1,2]}').a[1],
				max: Math.max(3, 9),
				floor: Math.floor(2.9),
				num: Number("12"),
				str: String(34),
				re: /ab+c/i.test("xABBC")
			};`,
			check: func(t *testing.T, value any) {
				m := value.(map[string]any)
				if m["parsed"] != float64(2) || m["max"] != float64(9) || m["floor"] != float64(2) ||
					m["num"] != float64(12) || m["str"] != "34" || m["re"] != true {
					t.Errorf("value = %#v", m)
				}
			},
		},
		{
			name:  "undefined object property becomes null",
			input: "{{ start.q }}",
			code:  `return {a: undefined, b: input};`,
			check: func(t *testing.T, value any) {
				m := value.(map[string]any)
				if v, ok := m["a"]; !ok || v != nil || m["b"] != "hello" {
					t.Errorf("value = %#v", m)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := &definition.CodeConfig{Input: tt.input, Code: tt.code}
			res, err := ex.Execute(context.Background(), codeNodeReq(cfg, scope, nil))
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			tt.check(t, res.Output["value"])
			if len(res.Output) != 1 {
				t.Errorf("Output keys = %v, want only value", res.Output)
			}
			if res.Input["input"] == nil && tt.input == "" && tt.code == "" {
				t.Errorf("unexpected input: %v", res.Input)
			}
			if res.Input["code"] != tt.code || len(res.Input) != 2 {
				t.Errorf("Input = %v", res.Input)
			}
			if tt.input == "{{ start.n }}" && res.Input["input"] != float64(7) {
				t.Errorf("Input.input = %#v, want 7", res.Input["input"])
			}
		})
	}

	t.Run("input is a deep copy and mutation does not leak", func(t *testing.T) {
		t.Parallel()
		s := map[string]any{"start": map[string]any{"obj": map[string]any{"a": float64(1)}}}
		cfg := &definition.CodeConfig{Input: "{{ start.obj }}", Code: `input.a = 999; input.b = 2; return input;`}
		res, err := ex.Execute(context.Background(), codeNodeReq(cfg, s, nil))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		out := res.Output["value"].(map[string]any)
		if out["a"] != float64(999) || out["b"] != float64(2) {
			t.Errorf("out = %v", out)
		}
		orig := s["start"].(map[string]any)["obj"].(map[string]any)
		if orig["a"] != float64(1) || len(orig) != 1 {
			t.Errorf("original input mutated: %v", orig)
		}
	})

	t.Run("input binding is read-only but object copy is mutable", func(t *testing.T) {
		t.Parallel()
		s := map[string]any{"start": map[string]any{"obj": map[string]any{"a": float64(2)}}}
		cfg := &definition.CodeConfig{Input: "{{ start.obj }}", Code: `input = 123; return input.a;`}
		res, err := ex.Execute(context.Background(), codeNodeReq(cfg, s, nil))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["value"] != float64(2) {
			t.Errorf("value = %#v, want original input object", res.Output["value"])
		}
	})

	t.Run("no business logs", func(t *testing.T) {
		t.Parallel()
		called := false
		log := func(string, string, map[string]any) { called = true }
		_, err := ex.Execute(context.Background(), codeNodeReq(&definition.CodeConfig{Input: "", Code: "return 1;"}, nil, log))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if called {
			t.Error("code node should not emit business logs")
		}
	})
}

func TestCodeExecutorSandboxIsolation(t *testing.T) {
	t.Parallel()
	ex := NewCode()
	scope := testScope()

	res, err := ex.Execute(context.Background(), codeNodeReq(&definition.CodeConfig{
		Input: "{{ start.q }}",
		Code: `return {
			eval: typeof eval,
			Function: typeof Function,
			require: typeof require,
			fetch: typeof fetch,
			XMLHttpRequest: typeof XMLHttpRequest,
			process: typeof process,
			setTimeout: typeof setTimeout,
			setInterval: typeof setInterval,
			console: typeof console,
			globalEval: typeof globalThis.eval,
			globalFunction: typeof globalThis.Function,
			fnCtorName: (function(){}).constructor.name,
			arrayCtorName: [].constructor.constructor.name,
			genCtorName: (function*(){}).constructor.name,
			asyncCtorName: (async function(){}).constructor.name
		};`,
	}, scope, nil))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	got := res.Output["value"].(map[string]any)
	for _, key := range []string{
		"eval", "Function", "require", "fetch", "XMLHttpRequest", "process",
		"setTimeout", "setInterval", "console", "globalEval", "globalFunction",
	} {
		if got[key] != "undefined" {
			t.Errorf("typeof %s = %v, want undefined (all: %v)", key, got[key], got)
		}
	}
	// Function.prototype.constructor no longer points at Function; property
	// lookup falls back to Object.prototype.constructor, which cannot compile
	// dynamic code.
	for _, key := range []string{"fnCtorName", "arrayCtorName", "genCtorName", "asyncCtorName"} {
		if got[key] != "Object" {
			t.Errorf("%s = %v, want Object (all: %v)", key, got[key], got)
		}
	}

	dynamicTests := []struct {
		name string
		code string
		want string
	}{
		{
			name: "eval blocked",
			code: `try { return eval("1+1"); } catch (e) { return "eval-blocked"; }`,
			want: "eval-blocked",
		},
		{
			name: "Function blocked",
			code: `try { return new Function("return 1")(); } catch (e) { return "function-blocked"; }`,
			want: "function-blocked",
		},
		{
			name: "function constructor blocked",
			code: `try { return (function(){}).constructor("return 1")(); } catch (e) { return "ctor-blocked"; }`,
			want: "ctor-blocked",
		},
		{
			name: "array constructor blocked",
			code: `try { return [].map.constructor("return 1")(); } catch (e) { return "array-ctor-blocked"; }`,
			want: "array-ctor-blocked",
		},
	}
	for _, tt := range dynamicTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res, err := ex.Execute(context.Background(), codeNodeReq(&definition.CodeConfig{Code: tt.code}, scope, nil))
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if res.Output["value"] != tt.want {
				t.Errorf("value = %#v, want %q", res.Output["value"], tt.want)
			}
		})
	}
}

func TestCodeExecutorErrors(t *testing.T) {
	t.Parallel()
	ex := NewCode()
	tests := []struct {
		name      string
		cfg       *definition.CodeConfig
		scope     map[string]any
		wantCode  string
		wantMsgIn string
	}{
		{
			name:      "syntax error",
			cfg:       &definition.CodeConfig{Code: `return {`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "code_1",
		},
		{
			name:      "runtime throw",
			cfg:       &definition.CodeConfig{Code: `throw new Error("boom");`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "boom",
		},
		{
			name:      "runtime type error",
			cfg:       &definition.CodeConfig{Code: `return missingVar.value;`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "missingVar",
		},
		{
			name:      "return function",
			cfg:       &definition.CodeConfig{Code: `return function() {};`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "函数",
		},
		{
			name:      "return nested function",
			cfg:       &definition.CodeConfig{Code: `return { fn: function() {} };`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "函数",
		},
		{
			name:      "return symbol",
			cfg:       &definition.CodeConfig{Code: `return Symbol("x");`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "Symbol",
		},
		{
			name:      "return bigint",
			cfg:       &definition.CodeConfig{Code: `return 1n;`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "BigInt",
		},
		{
			name:      "return circular object",
			cfg:       &definition.CodeConfig{Code: `var a = {}; a.self = a; return a;`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "循环引用",
		},
		{
			name:      "return NaN",
			cfg:       &definition.CodeConfig{Code: `return NaN;`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "非有限",
		},
		{
			name:      "return Infinity",
			cfg:       &definition.CodeConfig{Code: `return Infinity;`},
			wantCode:  engine.CodeCodeExecutionFailed,
			wantMsgIn: "非有限",
		},
		{
			name:      "template syntax error",
			cfg:       &definition.CodeConfig{Input: "{{ bad", Code: "return 1;"},
			wantCode:  engine.CodeTemplateSyntax,
			wantMsgIn: "code_1",
		},
		{
			name:      "template resolve error",
			cfg:       &definition.CodeConfig{Input: "{{ start.missing }}", Code: "return 1;"},
			wantCode:  engine.CodeTemplateResolveError,
			wantMsgIn: "start.missing",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			scope := tt.scope
			if scope == nil {
				scope = testScope()
			}
			res, err := ex.Execute(context.Background(), codeNodeReq(tt.cfg, scope, nil))
			var nerr *engine.NodeError
			if !errors.As(err, &nerr) {
				t.Fatalf("err = %v, want NodeError", err)
			}
			if nerr.Code != tt.wantCode || nerr.Retryable {
				t.Fatalf("NodeError = %+v, want non-retryable %s", nerr, tt.wantCode)
			}
			if tt.wantMsgIn != "" && !strings.Contains(nerr.Message, tt.wantMsgIn) {
				t.Errorf("message = %q, want containing %q", nerr.Message, tt.wantMsgIn)
			}
			if len([]rune(nerr.Message)) > codeMaxErrRunes+80 {
				t.Errorf("message too long (%d runes): %q", len([]rune(nerr.Message)), nerr.Message)
			}
			if tt.wantCode == engine.CodeCodeExecutionFailed && res.Input["code"] != tt.cfg.Code {
				t.Errorf("Input = %v", res.Input)
			}
		})
	}

	t.Run("invalid config", func(t *testing.T) {
		t.Parallel()
		_, err := ex.Execute(context.Background(), codeNodeReq(nil, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
	})
}

func TestCodeExecutorTimeoutAndCancellation(t *testing.T) {
	t.Parallel()
	ex := NewCode()

	t.Run("timeout interrupts infinite loop", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer cancel()
		res, err := ex.Execute(ctx, codeNodeReq(&definition.CodeConfig{Code: `while (true) {}`}, testScope(), nil))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		var nerr *engine.NodeError
		if errors.As(err, &nerr) {
			t.Fatalf("timeout should return raw context error, got %+v", nerr)
		}
		if res.Input["code"] != `while (true) {}` {
			t.Errorf("Input = %v", res.Input)
		}
	})

	t.Run("cancel interrupts infinite loop", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(30 * time.Millisecond)
			cancel()
		}()
		_, err := ex.Execute(ctx, codeNodeReq(&definition.CodeConfig{Code: `while (true) {}`}, testScope(), nil))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		var nerr *engine.NodeError
		if errors.As(err, &nerr) {
			t.Fatalf("cancel should return raw context error, got %+v", nerr)
		}
	})

	t.Run("already canceled context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := ex.Execute(ctx, codeNodeReq(&definition.CodeConfig{Code: `return 1;`}, testScope(), nil))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})

	t.Run("repeated timeouts exit cleanly", func(t *testing.T) {
		t.Parallel()
		for i := 0; i < 3; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			_, err := ex.Execute(ctx, codeNodeReq(&definition.CodeConfig{Code: `while (true) {}`}, testScope(), nil))
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("iteration %d: err = %v, want DeadlineExceeded", i, err)
			}
		}
		// A subsequent normal execution still works.
		res, err := ex.Execute(context.Background(), codeNodeReq(&definition.CodeConfig{Code: `return 7;`}, testScope(), nil))
		if err != nil || res.Output["value"] != float64(7) {
			t.Errorf("after timeouts: res=%+v err=%v", res.Output, err)
		}
	})
}
