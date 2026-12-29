package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/template"
	"github.com/zhian9/FlowPilot/backend/internal/platform/httpx"
)

const (
	httpMaxResponseBytes = 1 << 20 // 1MB
	httpMaxErrorRunes    = 500
)

// HTTPExecutor implements the http node.
type HTTPExecutor struct {
	client *httpx.Client
}

// NewHTTP creates an HTTPExecutor. allowPrivate maps to
// HTTP_NODE_ALLOW_PRIVATE and must only be true for local debugging.
func NewHTTP(allowPrivate bool) *HTTPExecutor {
	return &HTTPExecutor{client: httpx.NewClient(allowPrivate)}
}

// Type implements engine.Executor.
func (e *HTTPExecutor) Type() string { return definition.NodeTypeHTTP }

// DefaultTimeout implements engine.Executor.
func (e *HTTPExecutor) DefaultTimeout() time.Duration { return 30 * time.Second }

// Validate implements engine.Executor.
func (e *HTTPExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

type evaluatedKV struct {
	Key   string
	Value any
}

// Execute implements engine.Executor.
func (e *HTTPExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.HTTPConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	nodeID := req.Node.ID
	logf := func(level, msg string, fields map[string]any) {
		if req.Log != nil {
			req.Log(level, msg, fields)
		}
	}

	rawURLValue, nerr := evalTemplate(nodeID, "url", cfg.URL, req.Scope)
	if nerr != nil {
		return engine.NodeResult{}, nerr
	}
	rawURL, err := template.Stringify(rawURLValue)
	if err != nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeTemplateResolveError, fmt.Sprintf("节点 %s 的 url 模板值无法转换为字符串", nodeID), false, err)
	}
	if strings.TrimSpace(rawURL) == "" {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeHTTPRequestFailed, fmt.Sprintf("节点 %s 的 URL 求值结果为空", nodeID), false, nil)
	}
	queryValues := make([]evaluatedKV, 0, len(cfg.Query))
	queryParams := make([]httpRequestParam, 0, len(cfg.Query))
	for _, q := range cfg.Query {
		value, nerr := evalTemplate(nodeID, "query."+q.Key, q.Value, req.Scope)
		if nerr != nil {
			return engine.NodeResult{}, nerr
		}
		queryValues = append(queryValues, evaluatedKV{Key: q.Key, Value: value})
		if value == nil {
			continue
		}
		s, err := template.Stringify(value)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeTemplateResolveError, fmt.Sprintf("节点 %s 的 query.%s 无法转换为字符串", nodeID, q.Key), false, err)
		}
		queryParams = append(queryParams, httpRequestParam{Key: q.Key, Value: s})
	}

	// Evaluate headers.
	headerValues := make([]evaluatedKV, 0, len(cfg.Headers))
	requestHeaders := make([]httpRequestHeader, 0, len(cfg.Headers))
	for _, h := range cfg.Headers {
		value, nerr := evalTemplate(nodeID, "headers."+h.Key, h.Value, req.Scope)
		if nerr != nil {
			return engine.NodeResult{}, nerr
		}
		s, err := template.Stringify(value)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeTemplateResolveError, fmt.Sprintf("节点 %s 的 headers.%s 无法转换为字符串", nodeID, h.Key), false, err)
		}
		headerValues = append(headerValues, evaluatedKV{Key: h.Key, Value: s})
		requestHeaders = append(requestHeaders, httpRequestHeader{Key: h.Key, Value: s})
	}

	// Evaluate body.
	var bodyBytes []byte
	var inputBody any
	defaultContentType := ""
	switch cfg.BodyType {
	case definition.BodyTypeNone:
		inputBody = nil
	case definition.BodyTypeJSON:
		parsed, err := decodeJSONUseNumber(cfg.BodyRaw)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeHTTPRequestFailed, fmt.Sprintf("节点 %s 的 JSON body 无法解析", nodeID), false, err)
		}
		evaluated, nerr := evalJSONValue(nodeID, parsed, req.Scope)
		if nerr != nil {
			return engine.NodeResult{}, nerr
		}
		encoded, err := json.Marshal(evaluated)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的 JSON body 无法序列化", nodeID), false, err)
		}
		bodyBytes = encoded
		inputBody = evaluated
		defaultContentType = "application/json"
	case definition.BodyTypeText:
		s, nerr := evalTemplateString(nodeID, "body", cfg.TextBody, req.Scope)
		if nerr != nil {
			return engine.NodeResult{}, nerr
		}
		bodyBytes = []byte(s)
		inputBody = s
		defaultContentType = "text/plain; charset=utf-8"
	case definition.BodyTypeForm:
		formValues := url.Values{}
		formInput := make([]map[string]any, 0, len(cfg.Form))
		for _, f := range cfg.Form {
			value, nerr := evalTemplate(nodeID, "body."+f.Key, f.Value, req.Scope)
			if nerr != nil {
				return engine.NodeResult{}, nerr
			}
			formInput = append(formInput, map[string]any{"key": f.Key, "value": value})
			if value == nil {
				continue
			}
			s, err := template.Stringify(value)
			if err != nil {
				return engine.NodeResult{}, engine.NewNodeError(
					engine.CodeTemplateResolveError, fmt.Sprintf("节点 %s 的表单字段 %s 无法转换为字符串", nodeID, f.Key), false, err)
			}
			formValues.Add(f.Key, s)
		}
		bodyBytes = []byte(formValues.Encode())
		inputBody = formInput
		defaultContentType = "application/x-www-form-urlencoded"
	}

	headersInput := make([]map[string]any, 0, len(headerValues))
	for _, h := range headerValues {
		headersInput = append(headersInput, map[string]any{"key": h.Key, "value": h.Value})
	}
	queryInput := make([]map[string]any, 0, len(queryValues))
	for _, q := range queryValues {
		queryInput = append(queryInput, map[string]any{"key": q.Key, "value": q.Value})
	}
	recordedInput := map[string]any{
		"method":  cfg.Method,
		"url":     rawURL,
		"headers": headersInput,
		"query":   queryInput,
		"body":    inputBody,
	}

	output, callErr := executeHTTPRequest(ctx, e.client, nodeID, httpRequestSpec{
		Method:             cfg.Method,
		URL:                rawURL,
		Query:              queryParams,
		Headers:            requestHeaders,
		Body:               bodyBytes,
		DefaultContentType: defaultContentType,
		FailOnHTTPError:    cfg.FailOnHTTPError,
		Log:                logf,
	})
	if callErr != nil {
		return engine.NodeResult{Input: recordedInput}, callErr
	}
	return engine.NodeResult{Input: recordedInput, Output: output}, nil
}

type httpRequestParam struct {
	Key   string
	Value string
}

type httpRequestHeader struct {
	Key   string
	Value string
}

type httpRequestSpec struct {
	Method             string
	URL                string
	Query              []httpRequestParam
	Headers            []httpRequestHeader
	Body               []byte
	DefaultContentType string
	FailOnHTTPError    bool
	Log                func(level, msg string, fields map[string]any)
}

// executeHTTPRequest performs the shared HTTP node / agent HTTP tool request:
// SSRF checks and redirect revalidation are enforced by httpx.Client, the
// response body is capped at 1MB, and errors are mapped to node error codes.
func executeHTTPRequest(ctx context.Context, client *httpx.Client, nodeID string, spec httpRequestSpec) (map[string]any, error) {
	if strings.TrimSpace(spec.URL) == "" {
		return nil, engine.NewNodeError(
			engine.CodeHTTPRequestFailed, fmt.Sprintf("节点 %s 的 URL 求值结果为空", nodeID), false, nil)
	}
	u, err := url.Parse(spec.URL)
	if err != nil {
		return nil, engine.NewNodeError(
			engine.CodeHTTPRequestFailed, fmt.Sprintf("节点 %s 的 URL 不合法：%v", nodeID, err), false, err)
	}
	if len(spec.Query) > 0 {
		qs := u.Query()
		for _, q := range spec.Query {
			qs.Add(q.Key, q.Value)
		}
		u.RawQuery = qs.Encode()
	}

	var bodyReader io.Reader
	if spec.Body != nil {
		bodyReader = bytes.NewReader(spec.Body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, spec.Method, u.String(), bodyReader)
	if err != nil {
		return nil, engine.NewNodeError(
			engine.CodeHTTPRequestFailed, fmt.Sprintf("节点 %s 构建请求失败：%v", nodeID, err), false, err)
	}
	hasContentType := false
	for _, h := range spec.Headers {
		if strings.ContainsAny(h.Value, "\r\n") {
			return nil, engine.NewNodeError(
				engine.CodeHTTPRequestFailed, fmt.Sprintf("节点 %s 的请求头 %s 包含非法换行符", nodeID, h.Key), false, nil)
		}
		if strings.EqualFold(h.Key, "Content-Type") {
			hasContentType = true
		}
	}
	if spec.DefaultContentType != "" && !hasContentType {
		httpReq.Header.Set("Content-Type", spec.DefaultContentType)
	}
	for _, h := range spec.Headers {
		httpReq.Header.Set(h.Key, h.Value)
	}

	start := time.Now()
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, mapHTTPError(nodeID, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(resp.Body, httpMaxResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, engine.NewNodeError(
			engine.CodeHTTPRequestFailed, fmt.Sprintf("读取 HTTP 响应失败：%s", truncateRunes(err.Error(), httpMaxErrorRunes)), true, err)
	}
	truncated := len(data) > httpMaxResponseBytes
	if truncated {
		data = data[:httpMaxResponseBytes]
	}

	responseHeaders := make(map[string]string, len(resp.Header))
	for key, values := range resp.Header {
		if len(values) == 0 {
			continue
		}
		lower := strings.ToLower(key)
		if _, exists := responseHeaders[lower]; exists {
			continue
		}
		responseHeaders[lower] = values[0]
	}

	var bodyValue any
	if !truncated && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json") {
		var parsed any
		if err := json.Unmarshal(data, &parsed); err == nil {
			bodyValue = parsed
		} else {
			bodyValue = string(data)
		}
	} else {
		bodyValue = string(data)
	}

	if spec.FailOnHTTPError && resp.StatusCode >= 400 {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if spec.Log != nil {
			spec.Log("warn", "HTTP 请求返回错误状态码", map[string]any{
				"statusCode": resp.StatusCode,
				"durationMs": time.Since(start).Milliseconds(),
			})
		}
		return nil, engine.NewNodeError(
			engine.CodeHTTPRequestFailed, fmt.Sprintf("HTTP 请求失败：状态码 %d", resp.StatusCode), retryable, nil)
	}

	if spec.Log != nil {
		spec.Log("info", "HTTP 请求完成", map[string]any{
			"statusCode": resp.StatusCode,
			"durationMs": time.Since(start).Milliseconds(),
			"truncated":  truncated,
		})
	}
	return map[string]any{
		"statusCode": resp.StatusCode,
		"headers":    responseHeaders,
		"body":       bodyValue,
		"truncated":  truncated,
	}, nil
}

func mapHTTPError(nodeID string, err error) *engine.NodeError {
	var blocked *httpx.BlockedError
	if errors.As(err, &blocked) {
		return engine.NewNodeError(
			engine.CodeSSRFBlocked,
			fmt.Sprintf("节点 %s 的请求被 SSRF 策略拒绝：%s", nodeID, blocked.Reason),
			false, err)
	}
	if errors.Is(err, httpx.ErrTooManyRedirects) {
		return engine.NewNodeError(
			engine.CodeHTTPRequestFailed,
			fmt.Sprintf("节点 %s 的 HTTP 请求重定向次数超过上限（最多 3 次）", nodeID),
			false, err)
	}
	if errors.Is(err, context.Canceled) {
		return engine.NewNodeError(
			engine.CodeHTTPRequestFailed,
			fmt.Sprintf("节点 %s 的 HTTP 请求已取消", nodeID),
			false, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return engine.NewNodeError(
			engine.CodeNodeTimeout,
			fmt.Sprintf("节点 %s 的 HTTP 请求超时", nodeID),
			true, err)
	}
	return engine.NewNodeError(
		engine.CodeHTTPRequestFailed,
		fmt.Sprintf("节点 %s 的 HTTP 请求失败：%s", nodeID, truncateRunes(err.Error(), httpMaxErrorRunes)),
		true, err)
}

func decodeJSONUseNumber(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// evalJSONValue evaluates every string leaf of a JSON value as a template.
func evalJSONValue(nodeID string, v any, scope map[string]any) (any, *engine.NodeError) {
	switch x := v.(type) {
	case string:
		return evalTemplate(nodeID, "body", x, scope)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, child := range x {
			evaluated, nerr := evalJSONValue(nodeID, child, scope)
			if nerr != nil {
				return nil, nerr
			}
			out[k] = evaluated
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, child := range x {
			evaluated, nerr := evalJSONValue(nodeID, child, scope)
			if nerr != nil {
				return nil, nerr
			}
			out[i] = evaluated
		}
		return out, nil
	default:
		return v, nil
	}
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
