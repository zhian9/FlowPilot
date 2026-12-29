package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
	"github.com/zhian9/FlowPilot/backend/internal/platform/qdrant"
)

type fakeToolChat struct {
	mu     sync.Mutex
	calls  int
	reqs   []aiclient.ToolChatRequest
	stepFn func(ctx context.Context, call int, req aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error)
}

func (f *fakeToolChat) ChatWithTools(ctx context.Context, req aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.reqs = append(f.reqs, cloneToolChatRequest(req))
	fn := f.stepFn
	f.mu.Unlock()
	if fn == nil {
		return aiclient.ToolChatResponse{}, errors.New("no scripted response")
	}
	return fn(ctx, call, req)
}

func cloneToolChatRequest(req aiclient.ToolChatRequest) aiclient.ToolChatRequest {
	cp := req
	cp.Tools = append([]aiclient.ToolDefinition(nil), req.Tools...)
	cp.Messages = make([]aiclient.ToolChatMessage, len(req.Messages))
	for i := range req.Messages {
		m := req.Messages[i]
		m.ToolCalls = append([]aiclient.ToolCall(nil), m.ToolCalls...)
		cp.Messages[i] = m
	}
	return cp
}

func (f *fakeToolChat) requests() []aiclient.ToolChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]aiclient.ToolChatRequest, len(f.reqs))
	copy(out, f.reqs)
	return out
}

func (f *fakeToolChat) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type agentLogEntry struct {
	level  string
	msg    string
	fields map[string]any
}

func newAgentFixture(chat *fakeToolChat, allowPrivate bool) (*AgentExecutor, *fakeChatConfigs, *fakeKnowledgeResolver, *fakeEmbedConfigs, *fakeNodeEmbedder, *fakeVectorSearcher) {
	configs := &fakeChatConfigs{
		found: true, provider: aiclient.ProviderOpenCodeGo,
		baseURL: "https://opencode.ai/inference/go/openai/v1",
		model:   "deepseek-v4.1-flash", apiKey: "oc_sk-secret",
	}
	kbs := &fakeKnowledgeResolver{found: true, collection: "kb_9", modelID: 8}
	embedModels := &fakeEmbedConfigs{
		found: true, provider: aiclient.ProviderOpenCodeGo,
		baseURL: "https://opencode.ai/inference/go/openai/v1",
		model:   "text-embedding-3-small", apiKey: "sk-embed-secret", dimensions: 2,
	}
	embed := &fakeNodeEmbedder{vectors: [][]float32{{0.1, 0.2}}}
	vectors := &fakeVectorSearcher{points: []qdrant.ScoredPoint{
		{ID: 1, Score: 0.9, Payload: qdrant.ChunkPayload{ChunkID: 11, DocumentID: 2, DocumentName: "docA", ChunkIndex: 0, Content: "policy content"}},
	}}
	ex := NewAgent(chat, configs, kbs, embedModels, embed, vectors, allowPrivate)
	return ex, configs, kbs, embedModels, embed, vectors
}

func agentNodeReq(nodeID string, cfg *definition.AgentConfig, scope map[string]any, logs *[]agentLogEntry) engine.NodeRequest {
	req := engine.NodeRequest{
		RunID:   42,
		OwnerID: 77,
		Node:    definition.Node{ID: nodeID, Type: definition.NodeTypeAgent, Name: "Agent", Config: cfg},
		Scope:   scope,
	}
	if logs != nil {
		req.Log = func(level, msg string, fields map[string]any) {
			cp := make(map[string]any, len(fields))
			for k, v := range fields {
				cp[k] = v
			}
			*logs = append(*logs, agentLogEntry{level: level, msg: msg, fields: cp})
		}
	}
	return req
}

func knowledgeAgentTool(name string) definition.AgentTool {
	return definition.AgentTool{
		Type:        definition.AgentToolTypeKnowledge,
		Name:        name,
		Description: "检索政策",
		Knowledge:   &definition.AgentKnowledgeTool{KnowledgeBaseID: 9, TopK: 4, ScoreThreshold: 0.2},
	}
}

func TestAgentExecutorMetadata(t *testing.T) {
	ex, _, _, _, _, _ := newAgentFixture(&fakeToolChat{}, true)
	if ex.Type() != definition.NodeTypeAgent {
		t.Fatalf("Type = %q", ex.Type())
	}
	if ex.DefaultTimeout() != 180*time.Second {
		t.Fatalf("DefaultTimeout = %v", ex.DefaultTimeout())
	}
	if errs := ex.Validate(definition.Node{}, &definition.ValidateContext{}); len(errs) != 0 {
		t.Fatalf("Validate = %v", errs)
	}
}

func TestAgentMultiRoundKnowledgeLoop(t *testing.T) {
	t.Parallel()
	chat := &fakeToolChat{stepFn: func(_ context.Context, call int, req aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
		if call == 1 {
			return aiclient.ToolChatResponse{
				PromptTokens: 10, CompletionTokens: 5,
				ToolCalls: []aiclient.ToolCall{{ID: "call_1", Name: "search_policy", Arguments: `{"query":"退款政策"}`}},
			}, nil
		}
		return aiclient.ToolChatResponse{Content: "最终回答", PromptTokens: 12, CompletionTokens: 3}, nil
	}}
	ex, configs, kbs, embedModels, embed, vectors := newAgentFixture(chat, true)
	var logs []agentLogEntry
	cfg := &definition.AgentConfig{
		ModelConfigID: 5,
		SystemPrompt:  "你是助手 {{ start.id }}",
		UserPrompt:    "{{ start.q }}",
		Temperature:   0.3,
		MaxTokens:     256,
		MaxIterations: 5,
		Tools:         []definition.AgentTool{knowledgeAgentTool("search_policy")},
	}
	res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), &logs))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Output["text"] != "最终回答" || res.Output["iterations"] != 2 || res.Output["toolCallCount"] != 1 {
		t.Fatalf("Output = %v", res.Output)
	}
	if res.Input["modelConfigId"] != int64(5) || res.Input["systemPrompt"] != "你是助手 123" ||
		res.Input["userPrompt"] != "hello" || res.Input["temperature"] != 0.3 ||
		res.Input["maxTokens"] != 256 || res.Input["maxIterations"] != 5 {
		t.Errorf("Input = %v", res.Input)
	}
	inputTools, ok := res.Input["tools"].([]map[string]any)
	if !ok || len(inputTools) != 1 {
		t.Fatalf("Input tools = %#v", res.Input["tools"])
	}
	if inputTools[0]["type"] != "knowledge" || inputTools[0]["name"] != "search_policy" ||
		inputTools[0]["knowledgeBaseId"] != int64(9) || inputTools[0]["topK"] != 4 ||
		inputTools[0]["scoreThreshold"] != 0.2 {
		t.Errorf("input tool = %v", inputTools[0])
	}

	if configs.lastOwnerID != 77 || configs.lastModelID != 5 {
		t.Errorf("chat resolver args = %d/%d", configs.lastOwnerID, configs.lastModelID)
	}
	if kbs.lastKBID != 9 || kbs.lastOwner != 77 || embedModels.lastModelID != 8 {
		t.Errorf("knowledge resolver args kb=%d owner=%d embed=%d", kbs.lastKBID, kbs.lastOwner, embedModels.lastModelID)
	}
	if len(embed.lastTexts) != 1 || embed.lastTexts[0] != "退款政策" || embed.lastCfg.APIKey != "sk-embed-secret" {
		t.Errorf("embed call = %v %+v", embed.lastTexts, embed.lastCfg)
	}
	if vectors.calls != 1 || vectors.lastLimit != 4 || vectors.lastThreshold != 0.2 || vectors.lastKBID != 9 {
		t.Errorf("vector search = calls %d limit %d threshold %v kb %d", vectors.calls, vectors.lastLimit, vectors.lastThreshold, vectors.lastKBID)
	}

	reqs := chat.requests()
	if len(reqs) != 2 {
		t.Fatalf("chat calls = %d, want 2", len(reqs))
	}
	first := reqs[0]
	if first.Provider != aiclient.ProviderOpenCodeGo || first.BaseURL != "https://opencode.ai/inference/go/openai/v1" ||
		first.APIKey != "oc_sk-secret" || first.Model != "deepseek-v4.1-flash" ||
		first.Temperature != 0.3 || first.MaxTokens != 256 ||
		first.SessionID != "ses_flowpilot_42_agent_1" {
		t.Errorf("chat request = %+v", first)
	}
	if len(first.Tools) != 1 || first.Tools[0].Name != "search_policy" ||
		first.Tools[0].Description != "检索政策" || string(first.Tools[0].Parameters) != knowledgeToolSchema {
		t.Errorf("tools = %+v", first.Tools)
	}
	if len(first.Messages) != 2 || first.Messages[0].Role != aiclient.ToolChatRoleSystem ||
		first.Messages[0].Content != "你是助手 123" ||
		first.Messages[1].Role != aiclient.ToolChatRoleUser || first.Messages[1].Content != "hello" {
		t.Errorf("initial messages = %+v", first.Messages)
	}
	second := reqs[1]
	if second.SessionID != first.SessionID || len(second.Messages) != 4 {
		t.Fatalf("second request = %+v", second)
	}
	assistant := second.Messages[2]
	if assistant.Role != aiclient.ToolChatRoleAssistant || len(assistant.ToolCalls) != 1 ||
		assistant.ToolCalls[0].ID != "call_1" || assistant.ToolCalls[0].Name != "search_policy" ||
		assistant.ToolCalls[0].Arguments != `{"query":"退款政策"}` {
		t.Errorf("assistant message = %+v", assistant)
	}
	toolMsg := second.Messages[3]
	if toolMsg.Role != aiclient.ToolChatRoleTool || toolMsg.ToolCallID != "call_1" {
		t.Errorf("tool message = %+v", toolMsg)
	}
	var toolContent map[string]any
	if err := json.Unmarshal([]byte(toolMsg.Content), &toolContent); err != nil {
		t.Fatalf("tool content = %q: %v", toolMsg.Content, err)
	}
	chunks, _ := toolContent["chunks"].([]any)
	if len(chunks) != 1 || toolContent["context"] != "[1] (来源: docA#0)\npolicy content" {
		t.Errorf("tool content = %v", toolContent)
	}

	// Logs: per-round model call info + tool call info with required fields.
	var modelLogs []agentLogEntry
	var toolLog *agentLogEntry
	for i := range logs {
		switch {
		case strings.HasPrefix(logs[i].msg, "Agent 第 "):
			modelLogs = append(modelLogs, logs[i])
		case logs[i].msg == "Agent 工具调用完成":
			cp := logs[i]
			toolLog = &cp
		}
	}
	if len(modelLogs) != 2 {
		t.Fatalf("model logs = %+v", logs)
	}
	if modelLogs[0].level != "info" || modelLogs[0].msg != "Agent 第 1 轮模型调用完成" ||
		modelLogs[0].fields["iteration"] != 1 || modelLogs[0].fields["promptTokens"] != 10 ||
		modelLogs[0].fields["completionTokens"] != 5 || modelLogs[0].fields["toolCallCount"] != 1 {
		t.Errorf("model log[0] = %+v", modelLogs[0])
	}
	if modelLogs[1].fields["iteration"] != 2 || modelLogs[1].fields["toolCallCount"] != 0 ||
		modelLogs[1].fields["promptTokens"] != 12 || modelLogs[1].fields["completionTokens"] != 3 {
		t.Errorf("model log[1] = %+v", modelLogs[1])
	}
	if toolLog == nil || toolLog.level != "info" || toolLog.fields["iteration"] != 1 ||
		toolLog.fields["tool"] != "search_policy" || toolLog.fields["toolType"] != "knowledge" {
		t.Errorf("tool log = %+v", toolLog)
	}
	if _, ok := toolLog.fields["durationMs"]; !ok {
		t.Errorf("tool log missing durationMs: %+v", toolLog)
	}
	rawLogs, _ := json.Marshal(logs)
	if strings.Contains(string(rawLogs), "oc_sk-secret") || strings.Contains(string(rawLogs), "sk-embed-secret") {
		t.Errorf("logs leaked secrets: %s", rawLogs)
	}
}

func TestAgentHTTPToolsAndTemplateEvaluationOnce(t *testing.T) {
	t.Parallel()
	type recordedRequest struct {
		path    string
		query   string
		token   string
		body    map[string]any
		rawBody string
	}
	var mu sync.Mutex
	var recorded []recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		recorded = append(recorded, recordedRequest{
			path: r.URL.Path, query: r.URL.RawQuery, token: r.Header.Get("X-Token"),
			body: body, rawBody: string(raw),
		})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"shipped"}`))
	}))
	defer server.Close()

	scope := testScope()
	chat := &fakeToolChat{stepFn: func(_ context.Context, call int, req aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
		if call == 1 {
			// Mutating the scope after the first model call must not affect the
			// already-evaluated tool config used by later rounds.
			scope["start"].(map[string]any)["q"] = "changed"
			scope["start"].(map[string]any)["id"] = "999"
			return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{
				{ID: "call_1", Name: "query_order", Arguments: `{"query":{"orderId":"M-1","extra":"v"},"body":{"fromModel":true}}`},
				{ID: "call_2", Name: "query_order", Arguments: `{"query":{"orderId":"M-2"}}`},
			}}, nil
		}
		return aiclient.ToolChatResponse{Content: "OK"}, nil
	}}
	ex, _, _, _, _, _ := newAgentFixture(chat, true)
	var logs []agentLogEntry
	cfg := &definition.AgentConfig{
		ModelConfigID: 5,
		UserPrompt:    "查订单 {{ start.id }}",
		Temperature:   0.7,
		MaxTokens:     1024,
		MaxIterations: 4,
		Tools: []definition.AgentTool{{
			Type: definition.AgentToolTypeHTTP, Name: "query_order", Description: "查询订单",
			HTTP: &definition.HTTPConfig{
				Method:          definition.HTTPMethodPost,
				URL:             server.URL + "/orders/{{ start.id }}",
				Headers:         []definition.HTTPKeyValue{{Key: "X-Token", Value: "{{ start.tok }}"}},
				Query:           []definition.HTTPKeyValue{{Key: "detail", Value: "true"}, {Key: "orderId", Value: "{{ start.q }}"}},
				BodyType:        definition.BodyTypeJSON,
				BodyRaw:         []byte(`{"q":"{{ start.q }}","n":"{{ start.n }}"}`),
				FailOnHTTPError: true,
			},
		}},
	}
	res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, scope, &logs))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Output["text"] != "OK" || res.Output["iterations"] != 2 || res.Output["toolCallCount"] != 2 {
		t.Fatalf("Output = %v", res.Output)
	}
	mu.Lock()
	got := append([]recordedRequest(nil), recorded...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("recorded requests = %d, want 2", len(got))
	}
	if got[0].path != "/orders/123" {
		t.Errorf("request[0] path = %q, want /orders/123 (evaluated once)", got[0].path)
	}
	for _, part := range []string{"detail=true", "orderId=M-1", "extra=v"} {
		if !strings.Contains(got[0].query, part) {
			t.Errorf("request[0] query = %q, missing %q", got[0].query, part)
		}
	}
	if got[0].token != "tok-abc" {
		t.Errorf("request[0] X-Token = %q", got[0].token)
	}
	if got[0].body["fromModel"] != true {
		t.Errorf("request[0] body = %v, want model body override", got[0].body)
	}
	if got[1].path != "/orders/123" || !strings.Contains(got[1].query, "orderId=M-2") ||
		!strings.Contains(got[1].query, "detail=true") {
		t.Errorf("request[1] = %+v", got[1])
	}
	if got[1].body["q"] != "hello" || got[1].body["n"] != float64(7) {
		t.Errorf("request[1] body = %v, want config body", got[1].body)
	}

	reqs := chat.requests()
	if len(reqs) != 2 || len(reqs[0].Tools) != 1 ||
		string(reqs[0].Tools[0].Parameters) != httpToolSchema {
		t.Fatalf("chat tools = %+v", reqs[0].Tools)
	}
	if len(reqs[1].Messages) != 4 { // initial user + assistant + two tool results
		t.Fatalf("second request messages = %+v", reqs[1].Messages)
	}
	// Parse the first tool result content.
	var toolContent map[string]any
	if err := json.Unmarshal([]byte(reqs[1].Messages[2].Content), &toolContent); err != nil {
		t.Fatalf("tool result = %q: %v", reqs[1].Messages[2].Content, err)
	}
	if toolContent["statusCode"] != float64(200) || toolContent["truncated"] != false {
		t.Errorf("tool result = %v", toolContent)
	}
	bodyMap, _ := toolContent["body"].(map[string]any)
	if bodyMap["status"] != "shipped" {
		t.Errorf("tool result body = %v", toolContent["body"])
	}
	// Input tools record evaluated config once (original values).
	inputTools := res.Input["tools"].([]map[string]any)
	if inputTools[0]["url"] != server.URL+"/orders/123" {
		t.Errorf("input tool url = %v", inputTools[0]["url"])
	}
	// Two successful tool logs.
	toolLogs := 0
	for _, l := range logs {
		if l.msg == "Agent 工具调用完成" && l.level == "info" && l.fields["toolType"] == "http" {
			toolLogs++
		}
	}
	if toolLogs != 2 {
		t.Errorf("http tool logs = %d, want 2", toolLogs)
	}
}

func TestAgentMaxIterations(t *testing.T) {
	t.Parallel()
	chat := &fakeToolChat{stepFn: func(_ context.Context, _ int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
		return aiclient.ToolChatResponse{
			ToolCalls: []aiclient.ToolCall{{ID: "call_1", Name: "search_policy", Arguments: `{"query":"q"}`}},
		}, nil
	}}
	ex, _, kbs, _, _, _ := newAgentFixture(chat, true)
	var logs []agentLogEntry
	cfg := &definition.AgentConfig{
		ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 2,
		Tools: []definition.AgentTool{knowledgeAgentTool("search_policy")},
	}
	res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), &logs))
	var nodeErr *engine.NodeError
	if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeAgentMaxIterations || nodeErr.Retryable {
		t.Fatalf("err = %v, want non-retryable AGENT_MAX_ITERATIONS", err)
	}
	if res.Input["modelConfigId"] != int64(5) {
		t.Errorf("input should be recorded on failure: %v", res.Input)
	}
	if chat.callCount() != 2 {
		t.Errorf("chat calls = %d, want 2", chat.callCount())
	}
	if kbs.calls != 1 {
		t.Errorf("knowledge calls = %d, want 1 (second round tools must not execute)", kbs.calls)
	}
	modelLogs, toolLogs := 0, 0
	for _, l := range logs {
		if strings.HasPrefix(l.msg, "Agent 第 ") {
			modelLogs++
		}
		if l.msg == "Agent 工具调用完成" || l.msg == "Agent 工具调用失败" {
			toolLogs++
		}
	}
	if modelLogs != 2 || toolLogs != 1 {
		t.Errorf("modelLogs=%d toolLogs=%d, want 2 and 1", modelLogs, toolLogs)
	}
}

func TestAgentUnknownToolAndInvalidArguments(t *testing.T) {
	t.Parallel()
	chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
		if call == 1 {
			return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{
				{ID: "c1", Name: "missing_tool", Arguments: `{}`},
				{ID: "c2", Name: "search_policy", Arguments: `{"query":123}`},
				{ID: "c3", Name: "search_policy", Arguments: `{bad`},
			}}, nil
		}
		return aiclient.ToolChatResponse{Content: "done"}, nil
	}}
	ex, _, kbs, _, _, _ := newAgentFixture(chat, true)
	var logs []agentLogEntry
	cfg := &definition.AgentConfig{
		ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 4,
		Tools: []definition.AgentTool{knowledgeAgentTool("search_policy")},
	}
	res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), &logs))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Output["text"] != "done" || res.Output["iterations"] != 2 || res.Output["toolCallCount"] != 3 {
		t.Fatalf("Output = %v", res.Output)
	}
	if kbs.calls != 0 {
		t.Errorf("knowledge calls = %d, want 0", kbs.calls)
	}
	reqs := chat.requests()
	if len(reqs) != 2 || len(reqs[1].Messages) != 5 {
		t.Fatalf("second request messages = %+v", reqs)
	}
	wantCodes := []string{agentToolCodeNotFound, agentToolCodeInvalidArgs, agentToolCodeInvalidArgs}
	for i, want := range wantCodes {
		content := reqs[1].Messages[2+i].Content
		var parsed struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(content), &parsed); err != nil {
			t.Fatalf("tool result %d = %q: %v", i, content, err)
		}
		if parsed.Error.Code != want || parsed.Error.Message == "" {
			t.Errorf("tool result %d = %+v, want code %s", i, parsed, want)
		}
		if reqs[1].Messages[2+i].Role != aiclient.ToolChatRoleTool ||
			reqs[1].Messages[2+i].ToolCallID == "" {
			t.Errorf("tool result message %d = %+v", i, reqs[1].Messages[2+i])
		}
	}
	warnCount := 0
	for _, l := range logs {
		if l.level == "warn" && l.msg == "Agent 工具调用失败" && l.fields["errorCode"] != "" {
			warnCount++
		}
	}
	if warnCount != 3 {
		t.Errorf("warn tool logs = %d, want 3", warnCount)
	}
}

func TestAgentToolErrorsReturnedToModel(t *testing.T) {
	t.Parallel()

	t.Run("knowledge base not found", func(t *testing.T) {
		t.Parallel()
		chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
			if call == 1 {
				return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "search_policy", Arguments: `{"query":"q"}`}}}, nil
			}
			return aiclient.ToolChatResponse{Content: "recovered"}, nil
		}}
		ex, _, kbs, _, _, _ := newAgentFixture(chat, true)
		kbs.found = false
		var logs []agentLogEntry
		cfg := &definition.AgentConfig{ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3, Tools: []definition.AgentTool{knowledgeAgentTool("search_policy")}}
		res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), &logs))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["text"] != "recovered" || res.Output["toolCallCount"] != 1 {
			t.Errorf("Output = %v", res.Output)
		}
		checkToolErrorCode(t, chat, engine.CodeKnowledgeBaseNotFound)
		checkToolWarnLog(t, logs, engine.CodeKnowledgeBaseNotFound, "knowledge")
	})

	t.Run("knowledge retrieve failed", func(t *testing.T) {
		t.Parallel()
		chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
			if call == 1 {
				return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "search_policy", Arguments: `{"query":"q"}`}}}, nil
			}
			return aiclient.ToolChatResponse{Content: "recovered"}, nil
		}}
		ex, _, _, _, embed, _ := newAgentFixture(chat, true)
		embed.err = errors.New("embed down")
		cfg := &definition.AgentConfig{ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3, Tools: []definition.AgentTool{knowledgeAgentTool("search_policy")}}
		if _, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil)); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		checkToolErrorCode(t, chat, engine.CodeKnowledgeRetrieveFail)
	})

	t.Run("http status error", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		}))
		defer server.Close()
		chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
			if call == 1 {
				return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "query_order", Arguments: `{}`}}}, nil
			}
			return aiclient.ToolChatResponse{Content: "recovered"}, nil
		}}
		ex, _, _, _, _, _ := newAgentFixture(chat, true)
		var logs []agentLogEntry
		cfg := &definition.AgentConfig{
			ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3,
			Tools: []definition.AgentTool{{
				Type: definition.AgentToolTypeHTTP, Name: "query_order", Description: "查询订单",
				HTTP: &definition.HTTPConfig{Method: "GET", URL: server.URL, BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			}},
		}
		res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), &logs))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["text"] != "recovered" {
			t.Errorf("Output = %v", res.Output)
		}
		checkToolErrorCode(t, chat, engine.CodeHTTPRequestFailed)
		checkToolWarnLog(t, logs, engine.CodeHTTPRequestFailed, "http")
	})

	t.Run("http ssrf blocked", func(t *testing.T) {
		t.Parallel()
		hits := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits++
			_, _ = w.Write([]byte("should not reach"))
		}))
		defer server.Close()
		chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
			if call == 1 {
				return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "query_order", Arguments: `{}`}}}, nil
			}
			return aiclient.ToolChatResponse{Content: "recovered"}, nil
		}}
		ex, _, _, _, _, _ := newAgentFixture(chat, false)
		cfg := &definition.AgentConfig{
			ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3,
			Tools: []definition.AgentTool{{
				Type: definition.AgentToolTypeHTTP, Name: "query_order", Description: "查询订单",
				HTTP: &definition.HTTPConfig{Method: "GET", URL: server.URL, BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			}},
		}
		res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["text"] != "recovered" {
			t.Errorf("Output = %v", res.Output)
		}
		if hits != 0 {
			t.Errorf("local server reached %d times despite SSRF block", hits)
		}
		checkToolErrorCode(t, chat, engine.CodeSSRFBlocked)
	})

	t.Run("http invalid arguments", func(t *testing.T) {
		t.Parallel()
		chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
			if call == 1 {
				return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "query_order", Arguments: `{"query":{"a":{"nested":1}}}`}}}, nil
			}
			return aiclient.ToolChatResponse{Content: "recovered"}, nil
		}}
		ex, _, _, _, _, _ := newAgentFixture(chat, true)
		cfg := &definition.AgentConfig{
			ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3,
			Tools: []definition.AgentTool{{
				Type: definition.AgentToolTypeHTTP, Name: "query_order", Description: "查询订单",
				HTTP: &definition.HTTPConfig{Method: "GET", URL: "https://example.com", BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			}},
		}
		if _, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil)); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		checkToolErrorCode(t, chat, agentToolCodeInvalidArgs)
	})
}

func checkToolErrorCode(t *testing.T, chat *fakeToolChat, wantCode string) {
	t.Helper()
	reqs := chat.requests()
	if len(reqs) < 2 {
		t.Fatalf("chat requests = %d, want >=2", len(reqs))
	}
	var found bool
	for _, m := range reqs[1].Messages {
		if m.Role != aiclient.ToolChatRoleTool {
			continue
		}
		var parsed struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(m.Content), &parsed); err != nil {
			t.Fatalf("tool content = %q: %v", m.Content, err)
		}
		if parsed.Error.Code == wantCode && parsed.Error.Message != "" {
			found = true
		}
	}
	if !found {
		t.Errorf("tool error code %q not found in second request messages %+v", wantCode, reqs[1].Messages)
	}
}

func checkToolWarnLog(t *testing.T, logs []agentLogEntry, wantCode, wantType string) {
	t.Helper()
	for _, l := range logs {
		if l.msg == "Agent 工具调用失败" && l.level == "warn" && l.fields["errorCode"] == wantCode &&
			l.fields["toolType"] == wantType {
			if _, ok := l.fields["durationMs"]; !ok {
				t.Errorf("warn log missing durationMs: %+v", l)
			}
			return
		}
	}
	t.Errorf("warn log with errorCode %q toolType %q not found in %+v", wantCode, wantType, logs)
}

func TestAgentModelConfigAndLLMErrors(t *testing.T) {
	t.Parallel()
	cfg := &definition.AgentConfig{ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 2}

	t.Run("model config not found", func(t *testing.T) {
		t.Parallel()
		chat := &fakeToolChat{}
		ex, configs, _, _, _, _ := newAgentFixture(chat, true)
		configs.found = false
		res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil))
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeModelConfigNotFound || nodeErr.Retryable {
			t.Fatalf("err = %v, want non-retryable MODEL_CONFIG_NOT_FOUND", err)
		}
		if res.Input == nil || res.Input["modelConfigId"] != int64(5) {
			t.Errorf("input = %v", res.Input)
		}
		if chat.callCount() != 0 {
			t.Errorf("chat should not be called")
		}
	})

	t.Run("config resolver error retryable", func(t *testing.T) {
		t.Parallel()
		chat := &fakeToolChat{}
		ex, configs, _, _, _, _ := newAgentFixture(chat, true)
		configs.err = errors.New("db down")
		_, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil))
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeLLMCallFailed || !nodeErr.Retryable {
			t.Fatalf("err = %v, want retryable LLM_CALL_FAILED", err)
		}
	})

	chatErrors := []struct {
		name      string
		err       error
		retryable bool
	}{
		{name: "401", err: &aiclient.APIError{StatusCode: 401, Message: "unauthorized"}, retryable: false},
		{name: "400", err: &aiclient.APIError{StatusCode: 400, Message: "bad"}, retryable: false},
		{name: "429", err: &aiclient.APIError{StatusCode: 429, Message: "limit"}, retryable: true},
		{name: "500", err: &aiclient.APIError{StatusCode: 500, Message: "boom"}, retryable: true},
		{name: "network", err: errors.New("dial tcp: connection refused"), retryable: true},
	}
	for _, tc := range chatErrors {
		t.Run("chat "+tc.name, func(t *testing.T) {
			t.Parallel()
			chat := &fakeToolChat{stepFn: func(context.Context, int, aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
				return aiclient.ToolChatResponse{}, tc.err
			}}
			ex, _, _, _, _, _ := newAgentFixture(chat, true)
			res, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil))
			var nodeErr *engine.NodeError
			if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeLLMCallFailed || nodeErr.Retryable != tc.retryable {
				t.Fatalf("err = %v, want LLM_CALL_FAILED retryable=%v", err, tc.retryable)
			}
			if res.Input == nil {
				t.Errorf("input should be recorded on LLM failure")
			}
		})
	}

	t.Run("invalid config", func(t *testing.T) {
		t.Parallel()
		ex, _, _, _, _, _ := newAgentFixture(&fakeToolChat{}, true)
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: definition.Node{ID: "agent_1", Type: definition.NodeTypeAgent}})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeNodeExecutionFailed || nodeErr.Retryable {
			t.Fatalf("err = %v, want NODE_EXECUTION_FAILED", err)
		}
	})
}

func TestAgentTemplateErrors(t *testing.T) {
	t.Parallel()
	baseCfg := func() *definition.AgentConfig {
		return &definition.AgentConfig{ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 2}
	}
	tests := []struct {
		name     string
		mutate   func(*definition.AgentConfig)
		wantCode string
	}{
		{name: "user prompt syntax", mutate: func(c *definition.AgentConfig) { c.UserPrompt = "{{ bad" }, wantCode: engine.CodeTemplateSyntax},
		{name: "system prompt resolve", mutate: func(c *definition.AgentConfig) { c.SystemPrompt = "{{ start.missing }}" }, wantCode: engine.CodeTemplateResolveError},
		{name: "http tool url syntax", mutate: func(c *definition.AgentConfig) {
			c.Tools = []definition.AgentTool{{
				Type: definition.AgentToolTypeHTTP, Name: "h", Description: "d",
				HTTP: &definition.HTTPConfig{Method: "GET", URL: "{{ bad", BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			}}
		}, wantCode: engine.CodeTemplateSyntax},
		{name: "http tool body resolve", mutate: func(c *definition.AgentConfig) {
			c.Tools = []definition.AgentTool{{
				Type: definition.AgentToolTypeHTTP, Name: "h", Description: "d",
				HTTP: &definition.HTTPConfig{Method: "POST", URL: "https://example.com", BodyType: definition.BodyTypeJSON, BodyRaw: []byte(`{"x":"{{ start.missing }}"}`), FailOnHTTPError: true},
			}}
		}, wantCode: engine.CodeTemplateResolveError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			chat := &fakeToolChat{}
			ex, _, _, _, _, _ := newAgentFixture(chat, true)
			cfg := baseCfg()
			tt.mutate(cfg)
			_, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil))
			var nodeErr *engine.NodeError
			if !errors.As(err, &nodeErr) || nodeErr.Code != tt.wantCode || nodeErr.Retryable {
				t.Fatalf("err = %v, want %s", err, tt.wantCode)
			}
			if chat.callCount() != 0 {
				t.Errorf("chat should not be called on template error")
			}
		})
	}
}

func TestAgentTimeoutAndCancellation(t *testing.T) {
	t.Parallel()
	cfg := &definition.AgentConfig{ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 2}

	t.Run("timeout during model call", func(t *testing.T) {
		t.Parallel()
		chat := &fakeToolChat{stepFn: func(ctx context.Context, _ int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
			<-ctx.Done()
			return aiclient.ToolChatResponse{}, ctx.Err()
		}}
		ex, _, _, _, _, _ := newAgentFixture(chat, true)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := ex.Execute(ctx, agentNodeReq("agent_1", cfg, testScope(), nil))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		var nodeErr *engine.NodeError
		if errors.As(err, &nodeErr) {
			t.Fatalf("context error should not be wrapped as NodeError: %v", nodeErr)
		}
	})

	t.Run("cancel during http tool", func(t *testing.T) {
		t.Parallel()
		hit := make(chan struct{})
		var once sync.Once
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			once.Do(func() { close(hit) })
			<-r.Context().Done()
		}))
		defer server.Close()
		chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
			if call == 1 {
				return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "query_order", Arguments: `{}`}}}, nil
			}
			return aiclient.ToolChatResponse{Content: "never"}, nil
		}}
		ex, _, _, _, _, _ := newAgentFixture(chat, true)
		toolCfg := &definition.AgentConfig{
			ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3,
			Tools: []definition.AgentTool{{
				Type: definition.AgentToolTypeHTTP, Name: "query_order", Description: "查询订单",
				HTTP: &definition.HTTPConfig{Method: "GET", URL: server.URL, BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			}},
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := ex.Execute(ctx, agentNodeReq("agent_1", toolCfg, testScope(), nil))
			done <- err
		}()
		select {
		case <-hit:
		case <-time.After(2 * time.Second):
			t.Fatal("http tool did not reach server")
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
			var nodeErr *engine.NodeError
			if errors.As(err, &nodeErr) {
				t.Fatalf("canceled tool should return raw context error, got %+v", nodeErr)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Execute did not return after cancel")
		}
	})
}

func TestAgentHTTPToolArgumentValidation(t *testing.T) {
	t.Parallel()
	query19 := make([]definition.HTTPKeyValue, 0, 19)
	for i := 0; i < 19; i++ {
		query19 = append(query19, definition.HTTPKeyValue{Key: "k" + string(rune('a'+i)), Value: "v"})
	}
	tests := []struct {
		name    string
		cfg     *definition.HTTPConfig
		args    string
		wantErr string
	}{
		{
			name:    "query over 20 after merge",
			cfg:     &definition.HTTPConfig{Method: "GET", URL: "https://example.com", Query: query19, BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			args:    `{"query":{"x":"1","y":"2"}}`,
			wantErr: agentToolCodeInvalidArgs,
		},
		{
			name:    "body provided when none",
			cfg:     &definition.HTTPConfig{Method: "POST", URL: "https://example.com", BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			args:    `{"body":{"a":1}}`,
			wantErr: agentToolCodeInvalidArgs,
		},
		{
			name:    "text body not string",
			cfg:     &definition.HTTPConfig{Method: "POST", URL: "https://example.com", BodyType: definition.BodyTypeText, FailOnHTTPError: true},
			args:    `{"body":123}`,
			wantErr: agentToolCodeInvalidArgs,
		},
		{
			name:    "form body not string map",
			cfg:     &definition.HTTPConfig{Method: "POST", URL: "https://example.com", BodyType: definition.BodyTypeForm, FailOnHTTPError: true},
			args:    `{"body":{"a":1}}`,
			wantErr: agentToolCodeInvalidArgs,
		},
		{
			name:    "form body null value",
			cfg:     &definition.HTTPConfig{Method: "POST", URL: "https://example.com", BodyType: definition.BodyTypeForm, FailOnHTTPError: true},
			args:    `{"body":{"a":null}}`,
			wantErr: agentToolCodeInvalidArgs,
		},
		{
			name:    "unknown argument",
			cfg:     &definition.HTTPConfig{Method: "GET", URL: "https://example.com", BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			args:    `{"url":"https://evil.example.com"}`,
			wantErr: agentToolCodeInvalidArgs,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
				if call == 1 {
					return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "h", Arguments: tt.args}}}, nil
				}
				return aiclient.ToolChatResponse{Content: "done"}, nil
			}}
			ex, _, _, _, _, _ := newAgentFixture(chat, true)
			cfg := &definition.AgentConfig{
				ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3,
				Tools: []definition.AgentTool{{Type: definition.AgentToolTypeHTTP, Name: "h", Description: "d", HTTP: tt.cfg}},
			}
			if _, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil)); err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			checkToolErrorCode(t, chat, tt.wantErr)
		})
	}
}

func TestAgentKnowledgeToolTopKOverride(t *testing.T) {
	t.Parallel()
	chat := &fakeToolChat{stepFn: func(_ context.Context, call int, _ aiclient.ToolChatRequest) (aiclient.ToolChatResponse, error) {
		if call == 1 {
			return aiclient.ToolChatResponse{ToolCalls: []aiclient.ToolCall{{ID: "c1", Name: "search_policy", Arguments: `{"query":"q","topK":2}`}}}, nil
		}
		return aiclient.ToolChatResponse{Content: "done"}, nil
	}}
	ex, _, _, _, _, vectors := newAgentFixture(chat, true)
	cfg := &definition.AgentConfig{
		ModelConfigID: 5, UserPrompt: "hi", MaxIterations: 3,
		Tools: []definition.AgentTool{knowledgeAgentTool("search_policy")},
	}
	if _, err := ex.Execute(context.Background(), agentNodeReq("agent_1", cfg, testScope(), nil)); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if vectors.lastLimit != 2 || vectors.lastThreshold != 0.2 {
		t.Errorf("vector search limit=%d threshold=%v, want 2 and 0.2", vectors.lastLimit, vectors.lastThreshold)
	}
}
