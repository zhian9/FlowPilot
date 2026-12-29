package aiclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatWithToolsSchemaToolCallsAndOpenCodeHeaders(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotUA, gotSession string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotUA = r.Header.Get("User-Agent")
		gotSession = r.Header.Get("x-opencode-session")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{"message":{"role":"assistant","content":"","tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"search_policy","arguments":"{\"query\":\"退款政策\"}"}}
			]}}],
			"usage":{"prompt_tokens":10,"completion_tokens":5}
		}`))
	}))
	defer server.Close()

	resp, err := New(server.Client()).ChatWithTools(context.Background(), ToolChatRequest{
		Provider:    ProviderOpenCodeGo,
		BaseURL:     server.URL + "/inference/go/openai/v1",
		APIKey:      "oc_sk_secret",
		Model:       "deepseek-v4.1-flash",
		SessionID:   "ses_flowpilot_42_agent_1",
		Temperature: 0.3,
		MaxTokens:   512,
		Messages: []ToolChatMessage{
			{Role: ToolChatRoleSystem, Content: "sys"},
			{Role: ToolChatRoleUser, Content: "查退款政策"},
		},
		Tools: []ToolDefinition{
			{
				Name:        "search_policy",
				Description: "检索政策",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"检索查询文本"},"topK":{"type":"integer","minimum":1,"maximum":10}},"required":["query"]}`),
			},
			{
				Name:        "query_order",
				Description: "查询订单",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"object","additionalProperties":{"type":"string"},"description":"附加查询参数"},"body":{}},"required":[]}`),
			},
		},
	})
	if err != nil {
		t.Fatalf("ChatWithTools() error = %v", err)
	}
	if gotPath != "/inference/go/openai/v1/chat/completions" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer oc_sk_secret" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotUA != openCodeGoUserAgent {
		t.Errorf("User-Agent = %q, want %q", gotUA, openCodeGoUserAgent)
	}
	if gotSession != "ses_flowpilot_42_agent_1" {
		t.Errorf("x-opencode-session = %q", gotSession)
	}
	if gotBody["model"] != "deepseek-v4.1-flash" || gotBody["temperature"] != 0.3 || gotBody["max_tokens"] != float64(512) {
		t.Errorf("request body = %v", gotBody)
	}

	messages, ok := gotBody["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %v", gotBody["messages"])
	}
	if m := messages[0].(map[string]any); m["role"] != "system" || m["content"] != "sys" {
		t.Errorf("messages[0] = %v", m)
	}
	if m := messages[1].(map[string]any); m["role"] != "user" || m["content"] != "查退款政策" {
		t.Errorf("messages[1] = %v", m)
	}

	tools, ok := gotBody["tools"].([]any)
	if !ok || len(tools) != 2 {
		t.Fatalf("tools = %v", gotBody["tools"])
	}
	knowledge := tools[0].(map[string]any)
	if knowledge["type"] != "function" {
		t.Errorf("knowledge tool type = %v", knowledge["type"])
	}
	kfn := knowledge["function"].(map[string]any)
	if kfn["name"] != "search_policy" || kfn["description"] != "检索政策" {
		t.Errorf("knowledge function = %v", kfn)
	}
	kparams, ok := kfn["parameters"].(map[string]any)
	if !ok {
		t.Fatalf("knowledge parameters = %#v", kfn["parameters"])
	}
	if kparams["type"] != "object" {
		t.Errorf("knowledge parameters.type = %v", kparams["type"])
	}
	kprops, ok := kparams["properties"].(map[string]any)
	if !ok {
		t.Fatalf("knowledge properties = %#v", kparams["properties"])
	}
	query := kprops["query"].(map[string]any)
	if query["type"] != "string" || query["description"] != "检索查询文本" {
		t.Errorf("query schema = %v", query)
	}
	topK := kprops["topK"].(map[string]any)
	if topK["type"] != "integer" || topK["minimum"] != float64(1) || topK["maximum"] != float64(10) {
		t.Errorf("topK schema = %v", topK)
	}
	required, _ := kparams["required"].([]any)
	if len(required) != 1 || required[0] != "query" {
		t.Errorf("knowledge required = %v", kparams["required"])
	}

	httpTool := tools[1].(map[string]any)
	hfn := httpTool["function"].(map[string]any)
	hparams, ok := hfn["parameters"].(map[string]any)
	if !ok {
		t.Fatalf("http parameters = %#v", hfn["parameters"])
	}
	hprops, ok := hparams["properties"].(map[string]any)
	if !ok {
		t.Fatalf("http properties = %#v", hparams["properties"])
	}
	hquery := hprops["query"].(map[string]any)
	if hquery["type"] != "object" || hquery["description"] != "附加查询参数" {
		t.Errorf("http query schema = %v", hquery)
	}
	addl := hquery["additionalProperties"].(map[string]any)
	if addl["type"] != "string" {
		t.Errorf("http query additionalProperties = %v", addl)
	}
	bodySchema, ok := hprops["body"].(map[string]any)
	if !ok || len(bodySchema) != 0 {
		t.Errorf("http body schema = %#v, want empty object", hprops["body"])
	}

	if resp.Content != "" || len(resp.ToolCalls) != 1 {
		t.Fatalf("ChatWithTools() = %+v", resp)
	}
	tc := resp.ToolCalls[0]
	if tc.ID != "call_1" || tc.Name != "search_policy" || tc.Arguments != `{"query":"退款政策"}` {
		t.Errorf("tool call = %+v", tc)
	}
	if resp.PromptTokens != 10 || resp.CompletionTokens != 5 {
		t.Errorf("usage = %d/%d", resp.PromptTokens, resp.CompletionTokens)
	}
	if strings.Contains(errString(resp), "oc_sk_secret") {
		t.Error("response leaked api key")
	}
}

func errString(resp ToolChatResponse) string {
	raw, _ := json.Marshal(resp)
	return string(raw)
}

func TestChatWithToolsMultiTurnMessages(t *testing.T) {
	t.Parallel()
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{"message":{"role":"assistant","content":"done"}}],
			"usage":{"prompt_tokens":7,"completion_tokens":3}
		}`))
	}))
	defer server.Close()

	resp, err := New(server.Client()).ChatWithTools(context.Background(), ToolChatRequest{
		Provider: ProviderOpenAICompatible,
		BaseURL:  server.URL + "/v1",
		APIKey:   "sk-test",
		Model:    "m",
		Messages: []ToolChatMessage{
			{Role: ToolChatRoleSystem, Content: "sys"},
			{Role: ToolChatRoleUser, Content: "question"},
			{Role: ToolChatRoleAssistant, Content: "", ToolCalls: []ToolCall{{ID: "call_1", Name: "search_policy", Arguments: `{"query":"q"}`}}},
			{Role: ToolChatRoleTool, ToolCallID: "call_1", Content: `{"chunks":[],"context":""}`},
		},
	})
	if err != nil {
		t.Fatalf("ChatWithTools() error = %v", err)
	}
	if resp.Content != "done" || len(resp.ToolCalls) != 0 || resp.PromptTokens != 7 || resp.CompletionTokens != 3 {
		t.Errorf("ChatWithTools() = %+v", resp)
	}
	if _, hasTools := gotBody["tools"]; hasTools {
		t.Errorf("request without tools should not send tools: %v", gotBody["tools"])
	}
	messages, ok := gotBody["messages"].([]any)
	if !ok || len(messages) != 4 {
		t.Fatalf("messages = %v", gotBody["messages"])
	}
	assistant := messages[2].(map[string]any)
	if assistant["role"] != "assistant" {
		t.Errorf("assistant message = %v", assistant)
	}
	calls, ok := assistant["tool_calls"].([]any)
	if !ok || len(calls) != 1 {
		t.Fatalf("assistant tool_calls = %v", assistant["tool_calls"])
	}
	call := calls[0].(map[string]any)
	if call["id"] != "call_1" || call["type"] != "function" {
		t.Errorf("tool_call = %v", call)
	}
	fn := call["function"].(map[string]any)
	if fn["name"] != "search_policy" || fn["arguments"] != `{"query":"q"}` {
		t.Errorf("tool_call.function = %v", fn)
	}
	toolMsg := messages[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_1" || toolMsg["content"] != `{"chunks":[],"context":""}` {
		t.Errorf("tool message = %v", toolMsg)
	}
}

func TestChatWithToolsDeepSeekProvider(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()

	resp, err := New(server.Client()).ChatWithTools(context.Background(), ToolChatRequest{
		Provider: ProviderDeepSeek,
		BaseURL:  server.URL,
		APIKey:   "sk-deepseek",
		Model:    "deepseek-chat",
		Messages: []ToolChatMessage{{Role: ToolChatRoleUser, Content: "ping"}},
	})
	if err != nil {
		t.Fatalf("ChatWithTools() error = %v", err)
	}
	if resp.Content != "ok" {
		t.Errorf("resp = %+v", resp)
	}
	if gotPath != "/chat/completions" || gotAuth != "Bearer sk-deepseek" {
		t.Errorf("path=%q auth=%q", gotPath, gotAuth)
	}
	if gotBody["model"] != "deepseek-chat" {
		t.Errorf("body = %v", gotBody)
	}
	if _, hasTools := gotBody["tools"]; hasTools {
		t.Errorf("body should not send tools when none provided: %v", gotBody)
	}
}

func TestChatWithToolsErrorsAndRetryClassification(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		status    int
		body      string
		retryable bool
		desc      string
	}{
		{name: "401", status: 401, body: `{"error":{"message":"invalid key"}}`, retryable: false, desc: "认证失败（401）"},
		{name: "400", status: 400, body: `{"error":{"message":"bad"}}`, retryable: false, desc: "请求参数错误（400）"},
		{name: "429", status: 429, body: `{"error":{"message":"slow"}}`, retryable: true, desc: "请求过于频繁（429）"},
		{name: "500", status: 500, body: `{"error":{"message":"boom"}}`, retryable: true, desc: "模型服务暂时不可用（500）"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			_, err := New(server.Client()).ChatWithTools(context.Background(), ToolChatRequest{
				Provider: ProviderOpenAICompatible,
				BaseURL:  server.URL,
				APIKey:   "sk-secret",
				Model:    "m",
				Messages: []ToolChatMessage{{Role: ToolChatRoleUser, Content: "ping"}},
			})
			if err == nil {
				t.Fatal("ChatWithTools() error = nil, want APIError")
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != tt.status {
				t.Fatalf("err = %v, want APIError status %d", err, tt.status)
			}
			if IsRetryable(err) != tt.retryable {
				t.Errorf("IsRetryable = %v, want %v", IsRetryable(err), tt.retryable)
			}
			if desc := DescribeError(err); !strings.Contains(desc, tt.desc) {
				t.Errorf("DescribeError = %q, want containing %q", desc, tt.desc)
			}
			if strings.Contains(err.Error(), "sk-secret") {
				t.Errorf("error leaked api key: %v", err)
			}
		})
	}

	t.Run("malformed response", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[]}`))
		}))
		defer server.Close()
		_, err := New(server.Client()).ChatWithTools(context.Background(), ToolChatRequest{
			BaseURL: server.URL, Model: "m",
			Messages: []ToolChatMessage{{Role: ToolChatRoleUser, Content: "ping"}},
		})
		if err == nil {
			t.Fatal("ChatWithTools() error = nil")
		}
		if IsRetryable(err) {
			t.Errorf("malformed response should not be retryable: %v", err)
		}
		if desc := DescribeError(err); desc != "模型服务响应格式异常" {
			t.Errorf("DescribeError = %q", desc)
		}
	})

	t.Run("invalid tool schema", func(t *testing.T) {
		t.Parallel()
		hits := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits++
		}))
		defer server.Close()
		_, err := New(server.Client()).ChatWithTools(context.Background(), ToolChatRequest{
			BaseURL: server.URL, Model: "m",
			Messages: []ToolChatMessage{{Role: ToolChatRoleUser, Content: "ping"}},
			Tools:    []ToolDefinition{{Name: "bad", Parameters: json.RawMessage(`{bad`)}},
		})
		if err == nil || !strings.Contains(err.Error(), "invalid parameters schema") {
			t.Fatalf("err = %v, want invalid parameters schema", err)
		}
		if hits != 0 {
			t.Errorf("server hits = %d, want 0", hits)
		}
	})

	t.Run("unsupported role", func(t *testing.T) {
		t.Parallel()
		_, err := New(nil).ChatWithTools(context.Background(), ToolChatRequest{
			BaseURL: "http://127.0.0.1:1", Model: "m",
			Messages: []ToolChatMessage{{Role: "bad", Content: "x"}},
		})
		if err == nil || !strings.Contains(err.Error(), "unsupported role") {
			t.Fatalf("err = %v, want unsupported role", err)
		}
	})
}
