package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"time"

	"github.com/dop251/goja"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/template"
)

const (
	codeMaxErrRunes     = 500
	codeMaxCallStack    = 1024
	codeProgramName     = "flowpilot_code"
	codeInputGlobalName = "input"
)

// CodeExecutor executes a sandboxed JavaScript function body with goja. No
// Go objects or functions are injected into the runtime.
type CodeExecutor struct{}

// NewCode creates a CodeExecutor.
func NewCode() *CodeExecutor { return &CodeExecutor{} }

// Type implements engine.Executor.
func (e *CodeExecutor) Type() string { return definition.NodeTypeCode }

// DefaultTimeout implements engine.Executor.
func (e *CodeExecutor) DefaultTimeout() time.Duration { return 5 * time.Second }

// Validate implements engine.Executor.
func (e *CodeExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *CodeExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.CodeConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	if err := ctx.Err(); err != nil {
		return engine.NodeResult{}, err
	}
	nodeID := req.Node.ID

	inputValue, nerr := evalTemplate(nodeID, "input", cfg.Input, req.Scope)
	if nerr != nil {
		return engine.NodeResult{}, nerr
	}
	input := map[string]any{
		"input": inputValue,
		"code":  cfg.Code,
	}
	if err := ctx.Err(); err != nil {
		return engine.NodeResult{Input: input}, err
	}

	value, err := executeCode(ctx, cfg.Code, inputValue)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return engine.NodeResult{Input: input}, ctxErr
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return engine.NodeResult{Input: input}, err
		}
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeCodeExecutionFailed,
			fmt.Sprintf("节点 %s 执行代码失败：%s", nodeID, truncateRunes(err.Error(), codeMaxErrRunes)),
			false, err)
	}
	return engine.NodeResult{
		Input:  input,
		Output: map[string]any{"value": value},
	}, nil
}

func executeCode(ctx context.Context, code string, inputValue any) (any, error) {
	program, err := goja.Compile(codeProgramName, "(function() {\n"+code+"\n})()", false)
	if err != nil {
		return nil, err
	}
	rt := goja.New()
	rt.SetMaxCallStackSize(codeMaxCallStack)
	lockDownSandbox(rt)

	rawInput, err := json.Marshal(inputValue)
	if err != nil {
		s, stringifyErr := template.Stringify(inputValue)
		if stringifyErr != nil {
			return nil, fmt.Errorf("input 无法转换为 JSON：%w", err)
		}
		rawInput, err = json.Marshal(s)
		if err != nil {
			return nil, fmt.Errorf("input 无法转换为 JSON：%w", err)
		}
	}
	jsInput, err := parseJSONInRuntime(rt, string(rawInput))
	if err != nil {
		return nil, fmt.Errorf("input 无法传入脚本：%w", err)
	}
	if err := rt.GlobalObject().DefineDataProperty(
		codeInputGlobalName, jsInput, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE,
	); err != nil {
		return nil, fmt.Errorf("设置 input 失败：%w", err)
	}

	return runWithInterrupt(ctx, rt, func() (any, error) {
		result, err := rt.RunProgram(program)
		if err != nil {
			return nil, err
		}
		var out any
		var convErr error
		exc := rt.Try(func() {
			out, convErr = exportJSONValue(ctx, result, make(map[*goja.Object]bool))
		})
		if convErr != nil {
			return nil, convErr
		}
		if exc != nil {
			return nil, exc
		}
		return out, nil
	})
}

// lockDownSandbox removes dynamic code capabilities while keeping ES5.1 and
// pure-computation builtins (JSON, Math, Date, RegExp, etc.).
func lockDownSandbox(rt *goja.Runtime) {
	// Function constructor variants are reachable through each function
	// flavour's prototype.constructor; delete those before removing the
	// global Function/eval bindings.
	for _, expr := range []string{
		`(function(){})`,
		`(function*(){})`,
		`(async function(){})`,
		`(async function*(){})`,
	} {
		v, err := rt.RunString(expr)
		if err != nil {
			continue
		}
		obj, ok := v.(*goja.Object)
		if !ok {
			continue
		}
		if proto := obj.Prototype(); proto != nil {
			// Materialize the lazy template property before deleting it.
			_ = proto.Get("constructor")
			_ = proto.Delete("constructor")
		}
	}
	global := rt.GlobalObject()
	for _, name := range []string{
		"eval", "Function",
		"AsyncFunction", "GeneratorFunction", "AsyncGeneratorFunction",
	} {
		_ = global.Delete(name)
	}
}

func parseJSONInRuntime(rt *goja.Runtime, raw string) (goja.Value, error) {
	jsonValue := rt.Get("JSON")
	if jsonValue == nil {
		return nil, errors.New("JSON 内建不可用")
	}
	jsonObj, ok := jsonValue.(*goja.Object)
	if !ok {
		return nil, errors.New("JSON 内建不可用")
	}
	parseFn, ok := goja.AssertFunction(jsonObj.Get("parse"))
	if !ok {
		return nil, errors.New("JSON.parse 不可用")
	}
	return parseFn(goja.Undefined(), rt.ToValue(raw))
}

func runWithInterrupt(ctx context.Context, rt *goja.Runtime, fn func() (any, error)) (any, error) {
	interruptDone := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(interruptDone)
		select {
		case <-ctx.Done():
			rt.Interrupt(ctx.Err())
		case <-stop:
		}
	}()

	var out any
	var err error
	func() {
		defer func() { <-interruptDone }()
		defer close(stop)
		out, err = fn()
	}()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

func exportJSONValue(ctx context.Context, v goja.Value, seen map[*goja.Object]bool) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, nil
	}
	if _, ok := v.(*goja.Symbol); ok {
		return nil, errors.New("返回值不能包含 Symbol")
	}
	if _, ok := goja.AssertFunction(v); ok {
		return nil, errors.New("返回值不能包含函数")
	}
	if _, ok := goja.AssertConstructor(v); ok {
		return nil, errors.New("返回值不能包含函数")
	}

	obj, ok := v.(*goja.Object)
	if !ok {
		switch x := v.Export().(type) {
		case nil:
			return nil, nil
		case string:
			return x, nil
		case bool:
			return x, nil
		case int64:
			return float64(x), nil
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, errors.New("返回值不能包含非有限数字")
			}
			return x, nil
		case *big.Int:
			return nil, errors.New("返回值不能是 BigInt")
		default:
			return nil, fmt.Errorf("返回值类型不可 JSON 序列化（%T）", v.Export())
		}
	}

	if seen[obj] {
		return nil, errors.New("返回值存在循环引用")
	}
	seen[obj] = true
	defer delete(seen, obj)

	if obj.ClassName() == "Array" {
		length := obj.Get("length").ToInteger()
		items := make([]any, 0)
		for i := int64(0); i < length; i++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			elem, err := exportJSONValue(ctx, obj.Get(strconv.FormatInt(i, 10)), seen)
			if err != nil {
				return nil, err
			}
			items = append(items, elem)
		}
		return items, nil
	}

	keys := obj.Keys()
	result := make(map[string]any, len(keys))
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		val, err := exportJSONValue(ctx, obj.Get(key), seen)
		if err != nil {
			return nil, err
		}
		result[key] = val
	}
	return result, nil
}
