package aiclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
		// Return items out of order to verify index-based sorting.
		_, _ = w.Write([]byte(`{"data":[
			{"index":1,"embedding":[0.3,0.4]},
			{"index":0,"embedding":[0.1,0.2]}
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
