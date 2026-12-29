package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/template"
	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
	"github.com/zhian9/FlowPilot/backend/internal/platform/httpx"
)

const (
	agentToolCodeNotFound    = "TOOL_NOT_FOUND"
	agentToolCodeInvalidArgs = "TOOL_INVALID_ARGUMENTS"
	maxHTTPToolQueryParams   = 20
)

const (
	knowledgeToolSchema = `{"type":"object","properties":{"query":{"type":"string","description":"检索查询文本"},"topK":{"type":"integer","minimum":1,"maximum":10}},"required":["query"]}`
	httpToolSchema      = `{"type":"object","properties":{"query":{"type":"object","additionalProperties":{"type":"string"},"description":"附加查询参数"},"body":{}},"required":[]}`
)

// AgentExecutor executes agent nodes: a bounded model/tool loop using the
// project-owned ToolChatClient and the shared knowledge/http retrieval helpers.
type AgentExecutor struct {
	chat        aiclient.ToolChatClient
	models      ChatConfigResolver
	kbs         KnowledgeResolver
	embedModels EmbeddingConfigResolver
	embedder    aiclient.Embedder
	vectors     VectorSearcher
	http        *httpx.Client
}

// NewAgent creates an AgentExecutor. allowPrivate maps to HTTP_NODE_ALLOW_PRIVATE
// and must only be true for local debugging.
func NewAgent(chat aiclient.ToolChatClient, models ChatConfigResolver, kbs KnowledgeResolver, embedModels EmbeddingConfigResolver, embedder aiclient.Embedder, vectors VectorSearcher, allowPrivate bool) *AgentExecutor {
	return &AgentExecutor{
		chat:        chat,
		models:      models,
		kbs:         kbs,
		embedModels: embedModels,
		embedder:    embedder,
		vectors:     vectors,
		http:        httpx.NewClient(allowPrivate),
	}
}

// Type implements engine.Executor.
func (e *AgentExecutor) Type() string { return definition.NodeTypeAgent }

// DefaultTimeout implements engine.Executor.
func (e *AgentExecutor) DefaultTimeout() time.Duration { return 180 * time.Second }

// Validate implements engine.Executor.
func (e *AgentExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

type agentHTTPTool struct {
	method             string
	url                string
	headers            []httpRequestHeader
	inputHeaders       []map[string]any
	configQuery        []httpRequestParam
	inputQuery         []map[string]any
	bodyType           string
	configBody         []byte
	defaultContentType string
	failOnHTTPError    bool
}

type agentPreparedTool struct {
	def       definition.AgentTool
	schema    aiclient.ToolDefinition
	knowledge *definition.AgentKnowledgeTool
	http      *agentHTTPTool
}

type agentToolResult struct {
	content   string
	errorCode string
	abortErr  error
}

// Execute implements engine.Executor.
func (e *AgentExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.AgentConfig)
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

	systemPrompt := ""
	if cfg.SystemPrompt != "" {
		value, nerr := evalTemplate(nodeID, "systemPrompt", cfg.SystemPrompt, req.Scope)
		if nerr != nil {
			return engine.NodeResult{}, nerr
		}
		s, err := template.Stringify(value)
		if err != nil {
			return engine.NodeResult{}, engine.NewNodeError(
				engine.CodeTemplateResolveError,
				fmt.Sprintf("节点 %s 的 systemPrompt 模板值无法转换为字符串", nodeID), false, err)
		}
		systemPrompt = s
	}
	userValue, nerr := evalTemplate(nodeID, "userPrompt", cfg.UserPrompt, req.Scope)
	if nerr != nil {
		return engine.NodeResult{}, nerr
	}
	userPrompt, err := template.Stringify(userValue)
	if err != nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeTemplateResolveError,
			fmt.Sprintf("节点 %s 的 userPrompt 模板值无法转换为字符串", nodeID), false, err)
	}

	prepared, inputTools, nerr := prepareAgentTools(nodeID, cfg.Tools, req.Scope)
	if nerr != nil {
		return engine.NodeResult{}, nerr
	}
	toolDefs := make([]aiclient.ToolDefinition, 0, len(prepared))
	for _, t := range prepared {
		toolDefs = append(toolDefs, t.schema)
	}
	input := map[string]any{
		"modelConfigId": cfg.ModelConfigID,
		"systemPrompt":  systemPrompt,
		"userPrompt":    userPrompt,
		"temperature":   cfg.Temperature,
		"maxTokens":     cfg.MaxTokens,
		"maxIterations": cfg.MaxIterations,
		"tools":         inputTools,
	}

	provider, baseURL, modelName, apiKey, found, err := e.models.ResolveChatConfig(ctx, req.OwnerID, cfg.ModelConfigID)
	if err != nil {
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeLLMCallFailed, fmt.Sprintf("加载模型配置失败：%v", err), true, err)
	}
	if !found {
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeModelConfigNotFound,
			fmt.Sprintf("模型配置 %d 不存在或不属于当前用户", cfg.ModelConfigID), false, nil)
	}

	toolsByName := make(map[string]*agentPreparedTool, len(prepared))
	for i := range prepared {
		toolsByName[prepared[i].def.Name] = &prepared[i]
	}

	messages := make([]aiclient.ToolChatMessage, 0, 1+2*cfg.MaxIterations)
	if systemPrompt != "" {
		messages = append(messages, aiclient.ToolChatMessage{Role: aiclient.ToolChatRoleSystem, Content: systemPrompt})
	}
	messages = append(messages, aiclient.ToolChatMessage{Role: aiclient.ToolChatRoleUser, Content: userPrompt})

	sessionID := fmt.Sprintf("ses_flowpilot_%d_%s", req.RunID, nodeID)
	toolCallCount := 0
	for iteration := 1; iteration <= cfg.MaxIterations; iteration++ {
		resp, callErr := e.chat.ChatWithTools(ctx, aiclient.ToolChatRequest{
			Provider:    provider,
			BaseURL:     baseURL,
			APIKey:      apiKey,
			Model:       modelName,
			SessionID:   sessionID,
			Temperature: cfg.Temperature,
			MaxTokens:   cfg.MaxTokens,
			Messages:    messages,
			Tools:       toolDefs,
		})
		if callErr != nil {
			if ctx.Err() != nil {
				return engine.NodeResult{Input: input}, ctx.Err()
			}
			return engine.NodeResult{Input: input}, engine.NewNodeError(
				engine.CodeLLMCallFailed,
				fmt.Sprintf("LLM 调用失败：%s", aiclient.DescribeError(callErr)),
				aiclient.IsRetryable(callErr), callErr)
		}
		logf("info", fmt.Sprintf("Agent 第 %d 轮模型调用完成", iteration), map[string]any{
			"iteration":        iteration,
			"promptTokens":     resp.PromptTokens,
			"completionTokens": resp.CompletionTokens,
			"toolCallCount":    len(resp.ToolCalls),
		})

		if len(resp.ToolCalls) == 0 {
			return engine.NodeResult{
				Input: input,
				Output: map[string]any{
					"text":          resp.Content,
					"iterations":    iteration,
					"toolCallCount": toolCallCount,
				},
			}, nil
		}
		if iteration == cfg.MaxIterations {
			return engine.NodeResult{Input: input}, engine.NewNodeError(
				engine.CodeAgentMaxIterations,
				fmt.Sprintf("Agent 节点 %s 达到最大迭代轮数（%d）后模型仍请求调用工具", nodeID, cfg.MaxIterations),
				false, nil)
		}

		assistantCalls := make([]aiclient.ToolCall, 0, len(resp.ToolCalls))
		for _, tc := range resp.ToolCalls {
			assistantCalls = append(assistantCalls, aiclient.ToolCall{ID: tc.ID, Name: tc.Name, Arguments: tc.Arguments})
		}
		messages = append(messages, aiclient.ToolChatMessage{
			Role:      aiclient.ToolChatRoleAssistant,
			Content:   resp.Content,
			ToolCalls: assistantCalls,
		})

		for _, tc := range resp.ToolCalls {
			toolCallCount++
			toolStart := time.Now()
			tool, known := toolsByName[tc.Name]
			var result agentToolResult
			toolType := ""
			if !known {
				result = agentToolResult{
					content:   toolErrorJSON(agentToolCodeNotFound, fmt.Sprintf("未知工具 %s", tc.Name)),
					errorCode: agentToolCodeNotFound,
				}
			} else {
				toolType = tool.def.Type
				result = e.dispatchTool(ctx, req, nodeID, tool, tc.Arguments)
			}
			if result.abortErr != nil {
				return engine.NodeResult{Input: input}, result.abortErr
			}
			fields := map[string]any{
				"iteration":  iteration,
				"tool":       tc.Name,
				"toolType":   toolType,
				"durationMs": time.Since(toolStart).Milliseconds(),
			}
			if result.errorCode != "" {
				fields["errorCode"] = result.errorCode
				logf("warn", "Agent 工具调用失败", fields)
			} else {
				logf("info", "Agent 工具调用完成", fields)
			}
			messages = append(messages, aiclient.ToolChatMessage{
				Role:       aiclient.ToolChatRoleTool,
				Content:    result.content,
				ToolCallID: tc.ID,
			})
		}
	}

	return engine.NodeResult{Input: input}, engine.NewNodeError(
		engine.CodeAgentMaxIterations,
		fmt.Sprintf("Agent 节点 %s 达到最大迭代轮数（%d）后模型仍请求调用工具", nodeID, cfg.MaxIterations),
		false, nil)
}

func prepareAgentTools(nodeID string, tools []definition.AgentTool, scope map[string]any) ([]agentPreparedTool, []map[string]any, *engine.NodeError) {
	prepared := make([]agentPreparedTool, 0, len(tools))
	inputTools := make([]map[string]any, 0, len(tools))
	for i := range tools {
		tool := tools[i]
		pt := agentPreparedTool{def: tool}
		switch tool.Type {
		case definition.AgentToolTypeKnowledge:
			if tool.Knowledge == nil {
				return nil, nil, engine.NewNodeError(
					engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的工具 %s 配置无效", nodeID, tool.Name), false, nil)
			}
			kt := *tool.Knowledge
			pt.knowledge = &kt
			pt.schema = aiclient.ToolDefinition{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  json.RawMessage(knowledgeToolSchema),
			}
			inputTools = append(inputTools, map[string]any{
				"type":            definition.AgentToolTypeKnowledge,
				"name":            tool.Name,
				"description":     tool.Description,
				"knowledgeBaseId": kt.KnowledgeBaseID,
				"topK":            kt.TopK,
				"scoreThreshold":  kt.ScoreThreshold,
			})
		case definition.AgentToolTypeHTTP:
			if tool.HTTP == nil {
				return nil, nil, engine.NewNodeError(
					engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的工具 %s 配置无效", nodeID, tool.Name), false, nil)
			}
			ht, inputTool, nerr := prepareAgentHTTPTool(nodeID, i, tool.Name, tool.Description, tool.HTTP, scope)
			if nerr != nil {
				return nil, nil, nerr
			}
			pt.http = ht
			pt.schema = aiclient.ToolDefinition{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  json.RawMessage(httpToolSchema),
			}
			inputTools = append(inputTools, inputTool)
		default:
			return nil, nil, engine.NewNodeError(
				engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的工具 %s 类型无效", nodeID, tool.Name), false, nil)
		}
		prepared = append(prepared, pt)
	}
	return prepared, inputTools, nil
}

func prepareAgentHTTPTool(nodeID string, index int, toolName, description string, cfg *definition.HTTPConfig, scope map[string]any) (*agentHTTPTool, map[string]any, *engine.NodeError) {
	prefix := fmt.Sprintf("tools[%d]", index)
	urlValue, nerr := evalTemplate(nodeID, prefix+".url", cfg.URL, scope)
	if nerr != nil {
		return nil, nil, nerr
	}
	urlStr, err := template.Stringify(urlValue)
	if err != nil {
		return nil, nil, engine.NewNodeError(
			engine.CodeTemplateResolveError,
			fmt.Sprintf("节点 %s 的工具 %s url 模板值无法转换为字符串", nodeID, toolName), false, err)
	}

	bodyType := cfg.BodyType
	if bodyType == "" {
		bodyType = definition.BodyTypeNone
	}
	ht := &agentHTTPTool{
		method:             cfg.Method,
		url:                urlStr,
		headers:            make([]httpRequestHeader, 0, len(cfg.Headers)),
		inputHeaders:       make([]map[string]any, 0, len(cfg.Headers)),
		configQuery:        make([]httpRequestParam, 0, len(cfg.Query)),
		inputQuery:         make([]map[string]any, 0, len(cfg.Query)),
		bodyType:           bodyType,
		failOnHTTPError:    cfg.FailOnHTTPError,
		defaultContentType: defaultContentTypeFor(bodyType),
	}
	for _, h := range cfg.Headers {
		value, nerr := evalTemplate(nodeID, prefix+".headers."+h.Key, h.Value, scope)
		if nerr != nil {
			return nil, nil, nerr
		}
		s, err := template.Stringify(value)
		if err != nil {
			return nil, nil, engine.NewNodeError(
				engine.CodeTemplateResolveError,
				fmt.Sprintf("节点 %s 的工具 %s headers.%s 无法转换为字符串", nodeID, toolName, h.Key), false, err)
		}
		ht.headers = append(ht.headers, httpRequestHeader{Key: h.Key, Value: s})
		ht.inputHeaders = append(ht.inputHeaders, map[string]any{"key": h.Key, "value": s})
	}
	for _, q := range cfg.Query {
		value, nerr := evalTemplate(nodeID, prefix+".query."+q.Key, q.Value, scope)
		if nerr != nil {
			return nil, nil, nerr
		}
		ht.inputQuery = append(ht.inputQuery, map[string]any{"key": q.Key, "value": value})
		if value == nil {
			continue
		}
		s, err := template.Stringify(value)
		if err != nil {
			return nil, nil, engine.NewNodeError(
				engine.CodeTemplateResolveError,
				fmt.Sprintf("节点 %s 的工具 %s query.%s 无法转换为字符串", nodeID, toolName, q.Key), false, err)
		}
		ht.configQuery = append(ht.configQuery, httpRequestParam{Key: q.Key, Value: s})
	}

	var inputBody any
	switch bodyType {
	case definition.BodyTypeNone:
		inputBody = nil
	case definition.BodyTypeJSON:
		parsed, err := decodeJSONUseNumber(cfg.BodyRaw)
		if err != nil {
			return nil, nil, engine.NewNodeError(
				engine.CodeHTTPRequestFailed, fmt.Sprintf("节点 %s 的工具 %s JSON body 无法解析", nodeID, toolName), false, err)
		}
		evaluated, nerr := evalJSONValue(nodeID, parsed, scope)
		if nerr != nil {
			return nil, nil, nerr
		}
		encoded, err := json.Marshal(evaluated)
		if err != nil {
			return nil, nil, engine.NewNodeError(
				engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的工具 %s JSON body 无法序列化", nodeID, toolName), false, err)
		}
		ht.configBody = encoded
		inputBody = evaluated
	case definition.BodyTypeText:
		s, nerr := evalTemplateString(nodeID, prefix+".body", cfg.TextBody, scope)
		if nerr != nil {
			return nil, nil, nerr
		}
		ht.configBody = []byte(s)
		inputBody = s
	case definition.BodyTypeForm:
		formValues := url.Values{}
		formInput := make([]map[string]any, 0, len(cfg.Form))
		for _, f := range cfg.Form {
			value, nerr := evalTemplate(nodeID, prefix+".body."+f.Key, f.Value, scope)
			if nerr != nil {
				return nil, nil, nerr
			}
			formInput = append(formInput, map[string]any{"key": f.Key, "value": value})
			if value == nil {
				continue
			}
			s, err := template.Stringify(value)
			if err != nil {
				return nil, nil, engine.NewNodeError(
					engine.CodeTemplateResolveError,
					fmt.Sprintf("节点 %s 的工具 %s 表单字段 %s 无法转换为字符串", nodeID, toolName, f.Key), false, err)
			}
			formValues.Add(f.Key, s)
		}
		ht.configBody = []byte(formValues.Encode())
		inputBody = formInput
	}

	inputTool := map[string]any{
		"type":            definition.AgentToolTypeHTTP,
		"name":            toolName,
		"description":     description,
		"method":          ht.method,
		"url":             ht.url,
		"headers":         ht.inputHeaders,
		"query":           ht.inputQuery,
		"bodyType":        ht.bodyType,
		"body":            inputBody,
		"failOnHttpError": ht.failOnHTTPError,
	}
	return ht, inputTool, nil
}

func defaultContentTypeFor(bodyType string) string {
	switch bodyType {
	case definition.BodyTypeJSON:
		return "application/json"
	case definition.BodyTypeText:
		return "text/plain; charset=utf-8"
	case definition.BodyTypeForm:
		return "application/x-www-form-urlencoded"
	default:
		return ""
	}
}

func (e *AgentExecutor) dispatchTool(ctx context.Context, req engine.NodeRequest, nodeID string, tool *agentPreparedTool, rawArgs string) agentToolResult {
	args, err := parseToolArguments(rawArgs)
	if err != nil {
		return agentToolResult{
			content:   toolErrorJSON(agentToolCodeInvalidArgs, err.Error()),
			errorCode: agentToolCodeInvalidArgs,
		}
	}
	switch tool.def.Type {
	case definition.AgentToolTypeKnowledge:
		return e.executeKnowledgeTool(ctx, req, nodeID, tool.knowledge, args)
	case definition.AgentToolTypeHTTP:
		return e.executeHTTPTool(ctx, nodeID, tool.http, args)
	default:
		return agentToolResult{
			content:   toolErrorJSON(agentToolCodeInvalidArgs, "未知工具类型"),
			errorCode: agentToolCodeInvalidArgs,
		}
	}
}

func (e *AgentExecutor) executeKnowledgeTool(ctx context.Context, req engine.NodeRequest, nodeID string, cfg *definition.AgentKnowledgeTool, args map[string]json.RawMessage) agentToolResult {
	for key := range args {
		if key != "query" && key != "topK" {
			return agentToolResult{
				content:   toolErrorJSON(agentToolCodeInvalidArgs, fmt.Sprintf("未知参数 %s", key)),
				errorCode: agentToolCodeInvalidArgs,
			}
		}
	}
	queryRaw, ok := args["query"]
	if !ok {
		return agentToolResult{
			content:   toolErrorJSON(agentToolCodeInvalidArgs, "缺少参数 query"),
			errorCode: agentToolCodeInvalidArgs,
		}
	}
	var query string
	if err := json.Unmarshal(queryRaw, &query); err != nil {
		return agentToolResult{
			content:   toolErrorJSON(agentToolCodeInvalidArgs, "参数 query 必须是字符串"),
			errorCode: agentToolCodeInvalidArgs,
		}
	}
	if strings.TrimSpace(query) == "" {
		return agentToolResult{
			content:   toolErrorJSON(agentToolCodeInvalidArgs, "参数 query 不能为空"),
			errorCode: agentToolCodeInvalidArgs,
		}
	}
	topK := cfg.TopK
	if rawTopK, ok := args["topK"]; ok {
		v, ok := parseToolInt(rawTopK, 1, 10)
		if !ok {
			return agentToolResult{
				content:   toolErrorJSON(agentToolCodeInvalidArgs, "参数 topK 必须是 1～10 的整数"),
				errorCode: agentToolCodeInvalidArgs,
			}
		}
		topK = v
	}

	output, err := runKnowledgeRetrieval(ctx, e.kbs, e.embedModels, e.embedder, e.vectors, nodeID, cfg.KnowledgeBaseID, req.OwnerID, query, topK, cfg.ScoreThreshold)
	if err != nil {
		if ctx.Err() != nil {
			return agentToolResult{abortErr: ctx.Err()}
		}
		var nodeErr *engine.NodeError
		if errors.As(err, &nodeErr) {
			return agentToolResult{
				content:   toolErrorJSON(nodeErr.Code, nodeErr.Message),
				errorCode: nodeErr.Code,
			}
		}
		return agentToolResult{
			content:   toolErrorJSON(engine.CodeKnowledgeRetrieveFail, err.Error()),
			errorCode: engine.CodeKnowledgeRetrieveFail,
		}
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return agentToolResult{
			content:   toolErrorJSON(engine.CodeKnowledgeRetrieveFail, "序列化工具结果失败"),
			errorCode: engine.CodeKnowledgeRetrieveFail,
		}
	}
	return agentToolResult{content: string(encoded)}
}

func (e *AgentExecutor) executeHTTPTool(ctx context.Context, nodeID string, ht *agentHTTPTool, args map[string]json.RawMessage) agentToolResult {
	for key := range args {
		if key != "query" && key != "body" {
			return agentToolResult{
				content:   toolErrorJSON(agentToolCodeInvalidArgs, fmt.Sprintf("未知参数 %s", key)),
				errorCode: agentToolCodeInvalidArgs,
			}
		}
	}

	mergedQuery := append([]httpRequestParam(nil), ht.configQuery...)
	if rawQuery, ok := args["query"]; ok && !isJSONNullRaw(rawQuery) {
		var queryObj map[string]json.RawMessage
		if err := json.Unmarshal(rawQuery, &queryObj); err != nil || queryObj == nil {
			return agentToolResult{
				content:   toolErrorJSON(agentToolCodeInvalidArgs, "参数 query 必须是对象"),
				errorCode: agentToolCodeInvalidArgs,
			}
		}
		keys := make([]string, 0, len(queryObj))
		for k := range queryObj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if k == "" {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, "参数 query 的键不能为空"),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
			rawValue := queryObj[k]
			if isJSONNullRaw(rawValue) {
				continue
			}
			value, err := decodeJSONValueRaw(rawValue)
			if err != nil {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, fmt.Sprintf("参数 query.%s 无效", k)),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
			s, ok := toolScalarToString(value)
			if !ok {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, fmt.Sprintf("参数 query.%s 必须是字符串、数字或布尔值", k)),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
			filtered := mergedQuery[:0]
			for _, q := range mergedQuery {
				if q.Key != k {
					filtered = append(filtered, q)
				}
			}
			mergedQuery = append(filtered, httpRequestParam{Key: k, Value: s})
		}
	}
	if len(mergedQuery) > maxHTTPToolQueryParams {
		return agentToolResult{
			content:   toolErrorJSON(agentToolCodeInvalidArgs, "合并后的 query 参数不能超过 20 个"),
			errorCode: agentToolCodeInvalidArgs,
		}
	}

	body := ht.configBody
	if rawBody, hasBody := args["body"]; hasBody {
		switch ht.bodyType {
		case definition.BodyTypeNone:
			if !isJSONNullRaw(rawBody) {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, "bodyType=none 时不允许提供 body"),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
		case definition.BodyTypeJSON:
			value, err := decodeJSONValueRaw(rawBody)
			if err != nil {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, "参数 body 必须是合法 JSON"),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, "参数 body 无法序列化"),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
			body = encoded
		case definition.BodyTypeText:
			var s string
			if isJSONNullRaw(rawBody) || json.Unmarshal(rawBody, &s) != nil {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, "bodyType=text 时参数 body 必须是字符串"),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
			body = []byte(s)
		case definition.BodyTypeForm:
			var formObj map[string]json.RawMessage
			if isJSONNullRaw(rawBody) || json.Unmarshal(rawBody, &formObj) != nil || formObj == nil {
				return agentToolResult{
					content:   toolErrorJSON(agentToolCodeInvalidArgs, "bodyType=form 时参数 body 必须是 string -> string 对象"),
					errorCode: agentToolCodeInvalidArgs,
				}
			}
			values := url.Values{}
			for k, vRaw := range formObj {
				var s string
				if isJSONNullRaw(vRaw) || json.Unmarshal(vRaw, &s) != nil {
					return agentToolResult{
						content:   toolErrorJSON(agentToolCodeInvalidArgs, fmt.Sprintf("参数 body.%s 必须是字符串", k)),
						errorCode: agentToolCodeInvalidArgs,
					}
				}
				values.Add(k, s)
			}
			body = []byte(values.Encode())
		}
	}

	output, err := executeHTTPRequest(ctx, e.http, nodeID, httpRequestSpec{
		Method:             ht.method,
		URL:                ht.url,
		Query:              mergedQuery,
		Headers:            ht.headers,
		Body:               body,
		DefaultContentType: ht.defaultContentType,
		FailOnHTTPError:    ht.failOnHTTPError,
	})
	if err != nil {
		if ctx.Err() != nil {
			return agentToolResult{abortErr: ctx.Err()}
		}
		var nodeErr *engine.NodeError
		if errors.As(err, &nodeErr) {
			code := nodeErr.Code
			if code != engine.CodeSSRFBlocked && code != engine.CodeHTTPRequestFailed {
				code = engine.CodeHTTPRequestFailed
			}
			return agentToolResult{
				content:   toolErrorJSON(code, nodeErr.Message),
				errorCode: code,
			}
		}
		return agentToolResult{
			content:   toolErrorJSON(engine.CodeHTTPRequestFailed, err.Error()),
			errorCode: engine.CodeHTTPRequestFailed,
		}
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return agentToolResult{
			content:   toolErrorJSON(engine.CodeHTTPRequestFailed, "序列化工具结果失败"),
			errorCode: engine.CodeHTTPRequestFailed,
		}
	}
	return agentToolResult{content: string(encoded)}
}

func toolErrorJSON(code, message string) string {
	raw, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
	return string(raw)
}

func parseToolArguments(raw string) (map[string]json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("参数必须是 JSON 对象")
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	var obj map[string]json.RawMessage
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return nil, errors.New("参数必须是 JSON 对象")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("参数包含多余的 JSON 内容")
	}
	return obj, nil
}

func decodeJSONValueRaw(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("多余的 JSON 内容")
	}
	return v, nil
}

func parseToolInt(raw json.RawMessage, min, max int) (int, bool) {
	v, err := decodeJSONValueRaw(raw)
	if err != nil {
		return 0, false
	}
	num, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(num.String(), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, false
	}
	if f < float64(min) || f > float64(max) {
		return 0, false
	}
	return int(f), true
}

func toolScalarToString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case bool:
		if x {
			return "true", true
		}
		return "false", true
	default:
		return "", false
	}
}

func isJSONNullRaw(raw json.RawMessage) bool {
	return strings.TrimSpace(string(raw)) == "null"
}
