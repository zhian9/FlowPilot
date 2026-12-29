package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
)

func jsonParseNodeReq(cfg *definition.JSONParseConfig, scope map[string]any, log func(string, string, map[string]any)) engine.NodeRequest {
	return engine.NodeRequest{
		Node:  definition.Node{ID: "json_1", Type: definition.NodeTypeJSONParse, Name: "JSON 解析", Config: cfg},
		Scope: scope,
		Log:   log,
	}
}

func rawJSONScope(raw string) map[string]any {
	return map[string]any{"start": map[string]any{"raw": raw}}
}

func TestJSONParseExecutorMetadata(t *testing.T) {
	ex := NewJSONParse()
	if ex.Type() != definition.NodeTypeJSONParse {
		t.Fatalf("Type = %q", ex.Type())
	}
	if ex.DefaultTimeout() != 5*time.Second {
		t.Fatalf("DefaultTimeout = %v", ex.DefaultTimeout())
	}
	if errs := ex.Validate(definition.Node{}, &definition.ValidateContext{}); len(errs) != 0 {
		t.Fatalf("Validate = %v", errs)
	}
}

func TestJSONParseExecutorValuesAndPaths(t *testing.T) {
	t.Parallel()
	ex := NewJSONParse()
	doc := `{"intent":"refund","score":0.9,"ok":true,"none":null,"arr":[1,2,3],"obj":{"x":"y"},"_a1":{"b2":[{"c3":10}]}}`

	tests := []struct {
		name      string
		input     string
		path      string
		check     func(t *testing.T, value any)
		wantInput string
	}{
		{
			name: "whole document object", input: doc, path: "",
			check: func(t *testing.T, value any) {
				m, ok := value.(map[string]any)
				if !ok {
					t.Fatalf("value type = %T, want map", value)
				}
				if m["intent"] != "refund" || m["ok"] != true || m["none"] != nil {
					t.Errorf("value = %v", m)
				}
				if m["score"] != json.Number("0.9") {
					t.Errorf("score = %#v, want json.Number(0.9)", m["score"])
				}
				arr, ok := m["arr"].([]any)
				if !ok || len(arr) != 3 || arr[0] != json.Number("1") {
					t.Errorf("arr = %#v", m["arr"])
				}
			},
		},
		{
			name: "string field", input: doc, path: "intent",
			check: func(t *testing.T, value any) {
				if value != "refund" {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "number field", input: doc, path: "score",
			check: func(t *testing.T, value any) {
				if value != json.Number("0.9") {
					t.Errorf("value = %#v, want json.Number(0.9)", value)
				}
			},
		},
		{
			name: "boolean field", input: doc, path: "ok",
			check: func(t *testing.T, value any) {
				if value != true {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "null field", input: doc, path: "none",
			check: func(t *testing.T, value any) {
				if value != nil {
					t.Errorf("value = %#v, want nil", value)
				}
			},
		},
		{
			name: "array index", input: doc, path: "arr[1]",
			check: func(t *testing.T, value any) {
				if value != json.Number("2") {
					t.Errorf("value = %#v, want json.Number(2)", value)
				}
			},
		},
		{
			name: "nested object key", input: doc, path: "obj.x",
			check: func(t *testing.T, value any) {
				if value != "y" {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "underscore and digits key", input: doc, path: "_a1.b2[0].c3",
			check: func(t *testing.T, value any) {
				if value != json.Number("10") {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "nested arrays", input: `{"a":[[1,2],[3,{"b":"v"}]]}`, path: "a[1][1].b",
			check: func(t *testing.T, value any) {
				if value != "v" {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "large integer precision", input: `{"id":123456789012345678901234567890}`, path: "id",
			check: func(t *testing.T, value any) {
				if value != json.Number("123456789012345678901234567890") {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "scalar root string", input: `"hello"`, path: "",
			check: func(t *testing.T, value any) {
				if value != "hello" {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "scalar root number", input: `42`, path: "",
			check: func(t *testing.T, value any) {
				if value != json.Number("42") {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "scalar root bool", input: `true`, path: "",
			check: func(t *testing.T, value any) {
				if value != true {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "scalar root null", input: `null`, path: "",
			check: func(t *testing.T, value any) {
				if value != nil {
					t.Errorf("value = %#v", value)
				}
			},
		},
		{
			name: "whitespace around document", input: "  {\"a\":1}\n", path: "a",
			check: func(t *testing.T, value any) {
				if value != json.Number("1") {
					t.Errorf("value = %#v", value)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res, err := ex.Execute(context.Background(), jsonParseNodeReq(&definition.JSONParseConfig{
				Input: tt.input, Path: tt.path,
			}, nil, nil))
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			tt.check(t, res.Output["value"])
			if len(res.Output) != 1 {
				t.Errorf("output keys = %v, want only value", res.Output)
			}
			if res.Input["input"] != tt.input || res.Input["path"] != tt.path || len(res.Input) != 2 {
				t.Errorf("input = %v", res.Input)
			}
		})
	}

	t.Run("template evaluated from scope", func(t *testing.T) {
		t.Parallel()
		scope := rawJSONScope(`{"a":{"b":[10,20]}}`)
		cfg := &definition.JSONParseConfig{Input: "{{ start.raw }}", Path: "a.b[1]"}
		res, err := ex.Execute(context.Background(), jsonParseNodeReq(cfg, scope, nil))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["value"] != json.Number("20") {
			t.Errorf("value = %#v", res.Output["value"])
		}
		if res.Input["input"] != `{"a":{"b":[10,20]}}` || res.Input["path"] != "a.b[1]" {
			t.Errorf("input = %v", res.Input)
		}
	})

	t.Run("does not produce business logs", func(t *testing.T) {
		t.Parallel()
		called := false
		log := func(string, string, map[string]any) { called = true }
		_, err := ex.Execute(context.Background(), jsonParseNodeReq(&definition.JSONParseConfig{Input: `{"a":1}`}, nil, log))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if called {
			t.Error("json_parse should not emit business logs")
		}
	})
}

func TestJSONParseExecutorErrors(t *testing.T) {
	t.Parallel()
	ex := NewJSONParse()

	tests := []struct {
		name          string
		cfg           *definition.JSONParseConfig
		scope         map[string]any
		wantCode      string
		wantInput     bool
		wantInputText string
	}{
		{
			name: "non string object input",
			cfg:  &definition.JSONParseConfig{Input: "{{ start.obj }}"},
			scope: map[string]any{"start": map[string]any{
				"obj": map[string]any{"a": 1},
			}},
			wantCode: engine.CodeJSONParseFailed,
		},
		{
			name:     "non string number input",
			cfg:      &definition.JSONParseConfig{Input: "{{ start.n }}"},
			wantCode: engine.CodeJSONParseFailed,
		},
		{
			name:          "empty input",
			cfg:           &definition.JSONParseConfig{Input: ""},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: "",
		},
		{
			name:          "whitespace input",
			cfg:           &definition.JSONParseConfig{Input: "   \n\t"},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: "   \n\t",
		},
		{
			name:          "invalid json",
			cfg:           &definition.JSONParseConfig{Input: "{bad"},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: "{bad",
		},
		{
			name:          "trailing garbage",
			cfg:           &definition.JSONParseConfig{Input: `{"a":1} trailing`},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: `{"a":1} trailing`,
		},
		{
			name:          "two json documents",
			cfg:           &definition.JSONParseConfig{Input: `{} {}`},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: `{} {}`,
		},
		{
			name:          "trailing comma",
			cfg:           &definition.JSONParseConfig{Input: `{"a":1,}`},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: `{"a":1,}`,
		},
		{
			name:          "unterminated string",
			cfg:           &definition.JSONParseConfig{Input: `"unterminated`},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: `"unterminated`,
		},
		{
			name:          "single quotes",
			cfg:           &definition.JSONParseConfig{Input: `{'a':1}`},
			wantCode:      engine.CodeJSONParseFailed,
			wantInput:     true,
			wantInputText: `{'a':1}`,
		},
		{
			name:     "template syntax error",
			cfg:      &definition.JSONParseConfig{Input: "{{ bad"},
			wantCode: engine.CodeTemplateSyntax,
		},
		{
			name:     "template resolve error",
			cfg:      &definition.JSONParseConfig{Input: "{{ start.missing }}"},
			wantCode: engine.CodeTemplateResolveError,
		},
		{
			name:          "missing key",
			cfg:           &definition.JSONParseConfig{Input: `{"a":1}`, Path: "b"},
			wantCode:      engine.CodeJSONPathNotFound,
			wantInput:     true,
			wantInputText: `{"a":1}`,
		},
		{
			name:          "key on non object",
			cfg:           &definition.JSONParseConfig{Input: `{"a":1}`, Path: "a.b"},
			wantCode:      engine.CodeJSONPathNotFound,
			wantInput:     true,
			wantInputText: `{"a":1}`,
		},
		{
			name:          "index on non array",
			cfg:           &definition.JSONParseConfig{Input: `{"a":{"b":1}}`, Path: "a[0]"},
			wantCode:      engine.CodeJSONPathNotFound,
			wantInput:     true,
			wantInputText: `{"a":{"b":1}}`,
		},
		{
			name:          "index out of range",
			cfg:           &definition.JSONParseConfig{Input: `{"a":[1]}`, Path: "a[1]"},
			wantCode:      engine.CodeJSONPathNotFound,
			wantInput:     true,
			wantInputText: `{"a":[1]}`,
		},
		{
			name:          "nested field of null",
			cfg:           &definition.JSONParseConfig{Input: `{"a":null}`, Path: "a.b"},
			wantCode:      engine.CodeJSONPathNotFound,
			wantInput:     true,
			wantInputText: `{"a":null}`,
		},
		{
			name:          "path on null root",
			cfg:           &definition.JSONParseConfig{Input: `null`, Path: "a"},
			wantCode:      engine.CodeJSONPathNotFound,
			wantInput:     true,
			wantInputText: `null`,
		},
		{
			name:          "invalid runtime path",
			cfg:           &definition.JSONParseConfig{Input: `{"a":1}`, Path: "a..b"},
			wantCode:      engine.CodeJSONPathNotFound,
			wantInput:     true,
			wantInputText: `{"a":1}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			scope := tt.scope
			if scope == nil {
				scope = testScope()
			}
			res, err := ex.Execute(context.Background(), jsonParseNodeReq(tt.cfg, scope, nil))
			var nerr *engine.NodeError
			if !errors.As(err, &nerr) {
				t.Fatalf("err = %v, want NodeError", err)
			}
			if nerr.Code != tt.wantCode || nerr.Retryable {
				t.Fatalf("NodeError = %+v, want non-retryable %s", nerr, tt.wantCode)
			}
			if tt.wantInput {
				if res.Input == nil || res.Input["input"] != tt.wantInputText || res.Input["path"] != tt.cfg.Path {
					t.Errorf("input = %v, want input=%q path=%q", res.Input, tt.wantInputText, tt.cfg.Path)
				}
			} else if len(res.Input) != 0 {
				t.Errorf("input = %v, want empty", res.Input)
			}
		})
	}

	t.Run("invalid config", func(t *testing.T) {
		t.Parallel()
		_, err := ex.Execute(context.Background(), jsonParseNodeReq(nil, nil, nil))
		var nerr *engine.NodeError
		if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
	})
}

func TestJSONParseExecutorCancellationAndTimeout(t *testing.T) {
	t.Parallel()
	ex := NewJSONParse()
	cfg := &definition.JSONParseConfig{Input: `{"a":1}`, Path: "a"}

	t.Run("canceled context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := ex.Execute(ctx, jsonParseNodeReq(cfg, testScope(), nil))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		var nerr *engine.NodeError
		if errors.As(err, &nerr) {
			t.Fatalf("context error should not be wrapped as NodeError: %+v", nerr)
		}
	})

	t.Run("expired context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		_, err := ex.Execute(ctx, jsonParseNodeReq(cfg, testScope(), nil))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		var nerr *engine.NodeError
		if errors.As(err, &nerr) {
			t.Fatalf("timeout error should not be wrapped as NodeError: %+v", nerr)
		}
	})
}
