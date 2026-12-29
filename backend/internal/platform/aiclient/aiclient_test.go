package aiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestChatSuccess(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotContentType string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{"message":{"role":"assistant","content":"pong"}}],
			"usage":{"prompt_tokens":3,"completion_tokens":1}
		}`))
	}))
	defer server.Close()

	client := New(server.Client())
	resp, err := client.Chat(context.Background(), ChatRequest{
		BaseURL:   server.URL + "/v1/",
		APIKey:    "sk-test",
		Model:     "deepseek-chat",
		System:    "sys",
		User:      "ping",
		MaxTokens: 1,
	})
	if err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	if resp.Text != "pong" || resp.PromptTokens != 3 || resp.CompletionTokens != 1 {
		t.Errorf("Chat() = %+v", resp)
	}
	if gotPath != "/v1/chat/completions" {
		t.Errorf("path = %q, want /v1/chat/completions", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if !strings.HasPrefix(gotContentType, "application/json") {
		t.Errorf("Content-Type = %q", gotContentType)
	}
	if gotBody["model"] != "deepseek-chat" || gotBody["max_tokens"] != float64(1) {
		t.Errorf("body = %v", gotBody)
	}
	messages, ok := gotBody["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %v, want system+user", gotBody["messages"])
	}
	first := messages[0].(map[string]any)
	second := messages[1].(map[string]any)
	if first["role"] != "system" || first["content"] != "sys" {
		t.Errorf("messages[0] = %v", first)
	}
	if second["role"] != "user" || second["content"] != "ping" {
		t.Errorf("messages[1] = %v", second)
	}
}

func TestChatWithoutSystemPrompt(t *testing.T) {
	t.Parallel()
	var gotMessages []any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotMessages, _ = body["messages"].([]any)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	if _, err := New(server.Client()).Chat(context.Background(), ChatRequest{
		BaseURL: server.URL, Model: "m", User: "ping", MaxTokens: 1,
	}); err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	if len(gotMessages) != 1 {
		t.Fatalf("messages = %v, want only user message", gotMessages)
	}
}

func TestChatAPIErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		status     int
		body       string
		wantInDesc string
	}{
		{name: "400", status: 400, body: `{"error":{"message":"bad request"}}`, wantInDesc: "请求参数错误（400）"},
		{name: "401", status: 401, body: `{"error":{"message":"invalid api key"}}`, wantInDesc: "认证失败（401）：API Key 无效"},
		{name: "403", status: 403, body: `{"error":{"message":"forbidden"}}`, wantInDesc: "认证失败（403）"},
		{name: "404", status: 404, body: `{"error":{"message":"model not found"}}`, wantInDesc: "接口或模型不存在（404）"},
		{name: "429", status: 429, body: `{"error":{"message":"rate limited"}}`, wantInDesc: "请求过于频繁（429）"},
		{name: "500", status: 500, body: `{"error":{"message":"boom"}}`, wantInDesc: "模型服务暂时不可用（500）"},
		{name: "502 plain text", status: 502, body: `bad gateway`, wantInDesc: "模型服务暂时不可用（502）"},
		{name: "418 other", status: 418, body: `{"message":"teapot"}`, wantInDesc: "模型服务返回错误（418）"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			_, err := New(server.Client()).Chat(context.Background(), ChatRequest{
				BaseURL: server.URL, APIKey: "sk-secret", Model: "m", User: "ping",
			})
			if err == nil {
				t.Fatal("Chat() error = nil, want APIError")
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != tt.status {
				t.Fatalf("Chat() error = %v, want *APIError with status %d", err, tt.status)
			}
			if strings.Contains(err.Error(), "sk-secret") {
				t.Errorf("error leaks api key: %v", err)
			}
			if desc := DescribeError(err); !strings.Contains(desc, tt.wantInDesc) {
				t.Errorf("DescribeError() = %q, want containing %q", desc, tt.wantInDesc)
			}
		})
	}
}

func TestChatMalformedResponses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
	}{
		{name: "invalid json", body: `not json`},
		{name: "no choices", body: `{"choices":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			_, err := New(server.Client()).Chat(context.Background(), ChatRequest{BaseURL: server.URL, User: "ping"})
			if err == nil {
				t.Fatal("Chat() error = nil")
			}
			if desc := DescribeError(err); desc != "模型服务响应格式异常" {
				t.Errorf("DescribeError() = %q", desc)
			}
		})
	}
}

func TestEmbedSuccessAndOrdering(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"data":[
			{"index":0,"embedding":[0.1,0.2]},
			{"index":1,"embedding":[0.3,0.4]}
		]}`))
	}))
	defer server.Close()

	client := New(server.Client())
	vectors, err := client.Embed(context.Background(), EmbedConfig{
		BaseURL:    server.URL + "/v1",
		APIKey:     "sk-embed",
		Model:      "bge-m3",
		Dimensions: 2,
	}, []string{"first", "second"})
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}
	if gotPath != "/v1/embeddings" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer sk-embed" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotBody["model"] != "bge-m3" {
		t.Errorf("model = %v", gotBody["model"])
	}
	input, ok := gotBody["input"].([]any)
	if !ok || len(input) != 2 || input[0] != "first" || input[1] != "second" {
		t.Errorf("input = %v", gotBody["input"])
	}
	if len(vectors) != 2 || len(vectors[0]) != 2 || vectors[0][0] != float32(0.1) || vectors[1][0] != float32(0.3) {
		t.Errorf("vectors = %v", vectors)
	}
}

func TestEmbedDimensionMismatch(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.1,0.2,0.3]}]}`))
	}))
	defer server.Close()

	_, err := New(server.Client()).Embed(context.Background(), EmbedConfig{
		BaseURL: server.URL, Model: "m", Dimensions: 4,
	}, []string{"ping"})
	if err == nil {
		t.Fatal("Embed() error = nil, want dimension mismatch")
	}
	if !strings.Contains(err.Error(), "向量维度不匹配") || !strings.Contains(err.Error(), "期望 4") || !strings.Contains(err.Error(), "实际 3") {
		t.Errorf("Embed() error = %v", err)
	}
	if desc := DescribeError(err); !strings.Contains(desc, "向量维度") {
		t.Errorf("DescribeError() = %q", desc)
	}
}

func TestEmbedCountMismatch(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.1]}]}`))
	}))
	defer server.Close()

	_, err := New(server.Client()).Embed(context.Background(), EmbedConfig{
		BaseURL: server.URL, Model: "m", Dimensions: 1,
	}, []string{"a", "b"})
	if err == nil || !strings.Contains(err.Error(), "has 1 items") {
		t.Fatalf("Embed() error = %v, want count mismatch", err)
	}
}

func TestEmbedEmptyInput(t *testing.T) {
	t.Parallel()
	// A nil http.Client would panic if a request were attempted.
	client := &Client{}
	vectors, err := client.Embed(context.Background(), EmbedConfig{BaseURL: "http://127.0.0.1:1"}, nil)
	if err != nil {
		t.Fatalf("Embed(nil) error = %v", err)
	}
	if len(vectors) != 0 {
		t.Errorf("Embed(nil) = %v, want empty", vectors)
	}
}

func TestNetworkErrorAndTimeout(t *testing.T) {
	t.Parallel()
	t.Run("connection refused", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := server.URL
		server.Close()

		_, err := New(nil).Chat(context.Background(), ChatRequest{BaseURL: url, User: "ping"})
		if err == nil {
			t.Fatal("Chat() error = nil")
		}
		if desc := DescribeError(err); desc != "无法连接到模型服务" {
			t.Errorf("DescribeError() = %q", desc)
		}
	})

	t.Run("context deadline", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err := New(server.Client()).Chat(ctx, ChatRequest{BaseURL: server.URL, User: "ping"})
		if err == nil {
			t.Fatal("Chat() error = nil")
		}
		if desc := DescribeError(err); desc != "请求模型服务超时" {
			t.Errorf("DescribeError() = %q", desc)
		}
	})
}

func TestDescribeErrorNil(t *testing.T) {
	t.Parallel()
	if got := DescribeError(nil); got != "" {
		t.Errorf("DescribeError(nil) = %q, want empty", got)
	}
}

func TestChatDeepSeekProvider(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"chatcmpl-1",
			"object":"chat.completion",
			"created":1700000000,
			"model":"deepseek-chat",
			"choices":[{"index":0,"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],
			"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}
		}`))
	}))
	defer server.Close()

	resp, err := New(server.Client()).Chat(context.Background(), ChatRequest{
		Provider:    ProviderDeepSeek,
		BaseURL:     server.URL,
		APIKey:      "sk-deepseek",
		Model:       "deepseek-chat",
		User:        "ping",
		MaxTokens:   1,
		Temperature: 0.7,
	})
	if err != nil {
		t.Fatalf("Chat(deepseek) error = %v", err)
	}
	if resp.Text != "pong" || resp.PromptTokens != 4 || resp.CompletionTokens != 2 {
		t.Errorf("Chat(deepseek) = %+v", resp)
	}
	if gotPath != "/chat/completions" {
		t.Errorf("path = %q, want /chat/completions", gotPath)
	}
	if gotAuth != "Bearer sk-deepseek" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotBody["model"] != "deepseek-chat" {
		t.Errorf("body model = %v", gotBody["model"])
	}
}

func TestChatOpenCodeGoHeaders(t *testing.T) {
	t.Parallel()

	type seenHeaders struct {
		userAgent string
		session   string
		path      string
	}
	var seen []seenHeaders
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, seenHeaders{
			userAgent: r.Header.Get("User-Agent"),
			session:   r.Header.Get("x-opencode-session"),
			path:      r.URL.Path,
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"pong"}}]}`))
	}))
	defer server.Close()

	client := New(server.Client())
	baseURL := server.URL + "/inference/go/openai/v1"

	// Explicit session ID is forwarded and the request targets the
	// OpenAI-compatible chat completions path.
	if _, err := client.Chat(context.Background(), ChatRequest{
		Provider:  ProviderOpenCodeGo,
		BaseURL:   baseURL,
		APIKey:    "oc_sk_test",
		Model:     "deepseek-v4.1-flash",
		User:      "ping",
		SessionID: "ses_flowpilot_42_llm_1",
		MaxTokens: 1,
	}); err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	// An omitted session ID is generated (ses_ prefix) for direct callers.
	if _, err := client.Chat(context.Background(), ChatRequest{
		Provider: ProviderOpenCodeGo,
		BaseURL:  baseURL,
		APIKey:   "oc_sk_test",
		Model:    "deepseek-v4.1-flash",
		User:     "ping",
	}); err != nil {
		t.Fatalf("Chat(no session) error = %v", err)
	}
	// Other providers do not receive OpenCode Go headers.
	if _, err := client.Chat(context.Background(), ChatRequest{
		Provider: ProviderOpenAICompatible,
		BaseURL:  baseURL,
		APIKey:   "sk-test",
		Model:    "m",
		User:     "ping",
	}); err != nil {
		t.Fatalf("Chat(openai_compatible) error = %v", err)
	}

	if len(seen) != 3 {
		t.Fatalf("requests = %d, want 3", len(seen))
	}
	if seen[0].path != "/inference/go/openai/v1/chat/completions" {
		t.Errorf("path = %q", seen[0].path)
	}
	if seen[0].userAgent != openCodeGoUserAgent {
		t.Errorf("User-Agent = %q, want %q", seen[0].userAgent, openCodeGoUserAgent)
	}
	if seen[0].session != "ses_flowpilot_42_llm_1" {
		t.Errorf("x-opencode-session = %q, want explicit session", seen[0].session)
	}
	if !strings.HasPrefix(seen[1].session, "ses_") || len(seen[1].session) <= len("ses_") {
		t.Errorf("generated x-opencode-session = %q, want ses_ prefix", seen[1].session)
	}
	if seen[1].userAgent != openCodeGoUserAgent {
		t.Errorf("User-Agent = %q, want %q", seen[1].userAgent, openCodeGoUserAgent)
	}
	if seen[2].session != "" {
		t.Errorf("non-opencode_go x-opencode-session = %q, want empty", seen[2].session)
	}
	if seen[2].userAgent == openCodeGoUserAgent {
		t.Errorf("non-opencode_go User-Agent = %q, should not be overridden", seen[2].userAgent)
	}
}

func TestEmbedOpenCodeGoUserAgent(t *testing.T) {
	t.Parallel()
	var gotUA, gotSession, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotSession = r.Header.Get("x-opencode-session")
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.1,0.2]}]}`))
	}))
	defer server.Close()

	_, err := New(server.Client()).Embed(context.Background(), EmbedConfig{
		Provider:   ProviderOpenCodeGo,
		BaseURL:    server.URL + "/inference/go/openai/v1",
		APIKey:     "oc_sk_test",
		Model:      "text-embedding-3-small",
		Dimensions: 2,
	}, []string{"ping"})
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}
	if gotPath != "/inference/go/openai/v1/embeddings" {
		t.Errorf("path = %q", gotPath)
	}
	if gotUA != openCodeGoUserAgent {
		t.Errorf("User-Agent = %q, want %q", gotUA, openCodeGoUserAgent)
	}
	if gotSession != "" {
		t.Errorf("embeddings x-opencode-session = %q, want empty", gotSession)
	}
}

func TestIsRetryable(t *testing.T) {
	t.Parallel()
	netErr := &url.Error{Op: "Post", URL: "http://example.com", Err: errors.New("dial tcp: connection refused")}
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "400", err: &APIError{StatusCode: 400}, want: false},
		{name: "401", err: &APIError{StatusCode: 401}, want: false},
		{name: "403", err: &APIError{StatusCode: 403}, want: false},
		{name: "404", err: &APIError{StatusCode: 404}, want: false},
		{name: "408", err: &APIError{StatusCode: 408}, want: true},
		{name: "429", err: &APIError{StatusCode: 429}, want: true},
		{name: "500", err: &APIError{StatusCode: 500}, want: true},
		{name: "503", err: &APIError{StatusCode: 503}, want: true},
		{name: "wrapped api error", err: fmt.Errorf("call: %w", &APIError{StatusCode: 502}), want: true},
		{name: "deadline", err: context.DeadlineExceeded, want: true},
		{name: "wrapped deadline", err: fmt.Errorf("request: %w", context.DeadlineExceeded), want: true},
		{name: "canceled", err: context.Canceled, want: false},
		{name: "network url error", err: netErr, want: true},
		{name: "wrapped network", err: fmt.Errorf("provider: %w", netErr), want: true},
		{name: "generic", err: errors.New("bad response format"), want: false},
		{name: "dimension mismatch", err: errors.New("向量维度不匹配：期望 4，实际 3"), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := IsRetryable(tt.err); got != tt.want {
				t.Errorf("IsRetryable(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestChatDeepSeekAPIErrorClassification(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status    int
		retryable bool
		desc      string
	}{
		{401, false, "认证失败（401）"},
		{400, false, "请求参数错误（400）"},
		{429, true, "请求过于频繁（429）"},
		{500, true, "模型服务暂时不可用（500）"},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("status_%d", tc.status), func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"code":1001,"message":"upstream error"}`))
			}))
			defer server.Close()
			_, err := New(server.Client()).Chat(context.Background(), ChatRequest{
				Provider: ProviderDeepSeek,
				BaseURL:  server.URL,
				APIKey:   "sk-deepseek-secret",
				Model:    "deepseek-chat",
				User:     "ping",
			})
			if err == nil {
				t.Fatal("Chat() error = nil")
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != tc.status {
				t.Fatalf("err = %v (%T), want APIError status %d", err, err, tc.status)
			}
			if got := IsRetryable(err); got != tc.retryable {
				t.Errorf("IsRetryable = %v, want %v", got, tc.retryable)
			}
			if desc := DescribeError(err); !strings.Contains(desc, tc.desc) {
				t.Errorf("DescribeError = %q, want contains %q", desc, tc.desc)
			}
			if strings.Contains(DescribeError(err), "sk-deepseek-secret") {
				t.Errorf("DescribeError leaked API key: %q", DescribeError(err))
			}
		})
	}
}
