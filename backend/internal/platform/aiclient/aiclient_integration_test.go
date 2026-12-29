//go:build integration

package aiclient

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Real-provider integration tests. They are skipped unless the corresponding
// environment variables are set:
//
//	AICLIENT_TEST_CHAT_BASE_URL, AICLIENT_TEST_CHAT_API_KEY,
//	AICLIENT_TEST_CHAT_MODEL, optional AICLIENT_TEST_CHAT_PROVIDER (default deepseek)
//	AICLIENT_TEST_EMBED_BASE_URL, AICLIENT_TEST_EMBED_API_KEY,
//	AICLIENT_TEST_EMBED_MODEL, optional AICLIENT_TEST_EMBED_DIMENSIONS
func TestIntegrationChat(t *testing.T) {
	baseURL := os.Getenv("AICLIENT_TEST_CHAT_BASE_URL")
	apiKey := os.Getenv("AICLIENT_TEST_CHAT_API_KEY")
	modelName := os.Getenv("AICLIENT_TEST_CHAT_MODEL")
	if baseURL == "" || apiKey == "" || modelName == "" {
		t.Skip("AICLIENT_TEST_CHAT_* not set; skipping real chat provider test")
	}
	provider := os.Getenv("AICLIENT_TEST_CHAT_PROVIDER")
	if provider == "" {
		provider = ProviderDeepSeek
	}
	client := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	resp, err := client.Chat(ctx, ChatRequest{
		Provider:    provider,
		BaseURL:     baseURL,
		APIKey:      apiKey,
		Model:       modelName,
		System:      "You are a concise assistant.",
		User:        "Reply with exactly: pong",
		Temperature: 0,
		MaxTokens:   16,
	})
	if err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	if strings.TrimSpace(resp.Text) == "" {
		t.Fatal("Chat() returned empty text")
	}
	if resp.PromptTokens <= 0 || resp.CompletionTokens <= 0 {
		t.Errorf("usage tokens = %d/%d, want positive", resp.PromptTokens, resp.CompletionTokens)
	}
}

func TestIntegrationEmbed(t *testing.T) {
	baseURL := os.Getenv("AICLIENT_TEST_EMBED_BASE_URL")
	apiKey := os.Getenv("AICLIENT_TEST_EMBED_API_KEY")
	modelName := os.Getenv("AICLIENT_TEST_EMBED_MODEL")
	if baseURL == "" || apiKey == "" || modelName == "" {
		t.Skip("AICLIENT_TEST_EMBED_* not set; skipping real embedding provider test")
	}
	dims := 1024
	if raw := os.Getenv("AICLIENT_TEST_EMBED_DIMENSIONS"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			t.Fatalf("invalid AICLIENT_TEST_EMBED_DIMENSIONS %q", raw)
		}
		dims = v
	}
	client := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	vecs, err := client.Embed(ctx, EmbedConfig{
		Provider:   ProviderOpenAICompatible,
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Model:      modelName,
		Dimensions: dims,
	}, []string{"FlowPilot 知识库检索测试", "second text"})
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}
	if len(vecs) != 2 {
		t.Fatalf("vectors = %d, want 2", len(vecs))
	}
	for i, v := range vecs {
		if len(v) != dims {
			t.Errorf("vector %d dims = %d, want %d", i, len(v), dims)
		}
	}
}
