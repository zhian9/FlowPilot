package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
)

// JSONParseExecutor parses a JSON string and extracts an optional static path.
type JSONParseExecutor struct{}

// NewJSONParse creates a JSONParseExecutor.
func NewJSONParse() *JSONParseExecutor { return &JSONParseExecutor{} }

// Type implements engine.Executor.
func (e *JSONParseExecutor) Type() string { return definition.NodeTypeJSONParse }

// DefaultTimeout implements engine.Executor.
func (e *JSONParseExecutor) DefaultTimeout() time.Duration { return 5 * time.Second }

// Validate implements engine.Executor.
func (e *JSONParseExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *JSONParseExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.JSONParseConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	if err := ctx.Err(); err != nil {
		return engine.NodeResult{}, err
	}
	nodeID := req.Node.ID

	value, nerr := evalTemplate(nodeID, "input", cfg.Input, req.Scope)
	if nerr != nil {
		return engine.NodeResult{}, nerr
	}
	raw, ok := value.(string)
	if !ok {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeJSONParseFailed,
			fmt.Sprintf("节点 %s 的 input 模板求值结果必须为字符串", nodeID),
			false, nil)
	}
	input := map[string]any{
		"input": raw,
		"path":  cfg.Path,
	}
	if err := ctx.Err(); err != nil {
		return engine.NodeResult{Input: input}, err
	}

	parsed, err := parseJSONDocument(raw)
	if err != nil {
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeJSONParseFailed,
			fmt.Sprintf("节点 %s 的 input 不是合法 JSON：%v", nodeID, err),
			false, err)
	}

	segments, ok := parseJSONPathSegments(cfg.Path)
	if !ok {
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeJSONPathNotFound,
			fmt.Sprintf("节点 %s 的 path %q 格式不合法", nodeID, cfg.Path),
			false, nil)
	}
	current := parsed
	walked := ""
	for _, seg := range segments {
		if seg.isIndex {
			arr, ok := current.([]any)
			if !ok {
				return engine.NodeResult{Input: input}, jsonPathError(nodeID, cfg.Path, walked,
					fmt.Sprintf("[%d] 的当前值不是数组", seg.index))
			}
			if seg.index < 0 || seg.index >= len(arr) {
				return engine.NodeResult{Input: input}, jsonPathError(nodeID, cfg.Path, walked,
					fmt.Sprintf("[%d] 数组下标越界", seg.index))
			}
			current = arr[seg.index]
			walked += fmt.Sprintf("[%d]", seg.index)
			continue
		}
		obj, ok := current.(map[string]any)
		if !ok {
			return engine.NodeResult{Input: input}, jsonPathError(nodeID, cfg.Path, walked,
				fmt.Sprintf(".%s 的当前值不是对象", seg.key))
		}
		next, exists := obj[seg.key]
		if !exists {
			return engine.NodeResult{Input: input}, jsonPathError(nodeID, cfg.Path, walked,
				fmt.Sprintf("字段 %s 不存在", seg.key))
		}
		current = next
		if walked == "" {
			walked = seg.key
		} else {
			walked += "." + seg.key
		}
	}
	return engine.NodeResult{
		Input:  input,
		Output: map[string]any{"value": current},
	}, nil
}

func jsonPathError(nodeID, path, walked, reason string) *engine.NodeError {
	location := ""
	if walked != "" {
		location = fmt.Sprintf("（已解析到 %s）", walked)
	}
	return engine.NewNodeError(
		engine.CodeJSONPathNotFound,
		fmt.Sprintf("节点 %s 的 JSON 路径 %q 无法解析%s：%s", nodeID, path, location, reason),
		false, nil)
}

// parseJSONDocument parses exactly one RFC 8259 JSON value, preserving numbers
// as json.Number and rejecting empty input or trailing tokens.
func parseJSONDocument(raw string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("存在多余内容")
		}
		return nil, err
	}
	return value, nil
}

type jsonPathSegment struct {
	key     string
	index   int
	isIndex bool
}

// parseJSONPathSegments parses the static path grammar
// ^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*|\[\d+\])*$.
// An empty path yields no segments.
func parseJSONPathSegments(path string) ([]jsonPathSegment, bool) {
	if path == "" {
		return nil, true
	}
	i := 0
	readKey := func() (string, bool) {
		if i >= len(path) || !isJSONPathKeyStart(path[i]) {
			return "", false
		}
		start := i
		i++
		for i < len(path) && isJSONPathKeyPart(path[i]) {
			i++
		}
		return path[start:i], true
	}
	first, ok := readKey()
	if !ok {
		return nil, false
	}
	segments := []jsonPathSegment{{key: first}}
	for i < len(path) {
		switch path[i] {
		case '.':
			i++
			key, ok := readKey()
			if !ok {
				return nil, false
			}
			segments = append(segments, jsonPathSegment{key: key})
		case '[':
			i++
			start := i
			for i < len(path) && path[i] >= '0' && path[i] <= '9' {
				i++
			}
			if i == start || i >= len(path) || path[i] != ']' {
				return nil, false
			}
			index, err := strconv.Atoi(path[start:i])
			if err != nil || index < 0 {
				return nil, false
			}
			i++
			segments = append(segments, jsonPathSegment{index: index, isIndex: true})
		default:
			return nil, false
		}
	}
	return segments, true
}

func isJSONPathKeyStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isJSONPathKeyPart(b byte) bool {
	return isJSONPathKeyStart(b) || (b >= '0' && b <= '9')
}
