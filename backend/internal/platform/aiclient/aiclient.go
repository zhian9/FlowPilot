// Package aiclient is the single boundary for calling LLM and embedding
// providers. P1 implements the OpenAI-compatible HTTP protocol directly;
// later phases may back these interfaces with Eino without touching callers.
package aiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	defaultHTTPTimeout = 30 * time.Second
	maxResponseBytes   = 8 << 20
	maxErrorTextRunes  = 200
)

// ChatRequest describes one non-streaming chat completion call.
type ChatRequest struct {
	BaseURL     string
	APIKey      string
	Model       string
	System      string
	User        string
	Temperature float64
	MaxTokens   int
}

// ChatResponse is the normalized result of a chat completion call.
type ChatResponse struct {
	Text             string
	PromptTokens     int
	CompletionTokens int
}

// EmbedConfig describes one embeddings call.
type EmbedConfig struct {
	BaseURL    string
	APIKey     string
	Model      string
	Dimensions int
}

// ChatClient calls an OpenAI-compatible /chat/completions endpoint.
type ChatClient interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// Embedder calls an OpenAI-compatible /embeddings endpoint.
type Embedder interface {
	Embed(ctx context.Context, cfg EmbedConfig, texts []string) ([][]float32, error)
}

// APIError is returned when the upstream provider responds with a non-2xx
// HTTP status.
type APIError struct {
	StatusCode int
	Message    string
}

// Error implements the error interface. The upstream message is included for
// logs only; use DescribeError for user-facing text.
func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("model provider returned status %d", e.StatusCode)
	}
	return fmt.Sprintf("model provider returned status %d: %s", e.StatusCode, e.Message)
}

// Client implements ChatClient and Embedder over HTTP.
type Client struct {
	http *http.Client
}

// New creates a Client. When httpClient is nil, a client with a 30s total
// timeout is used.
func New(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &Client{http: httpClient}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Chat performs a non-streaming chat completion call.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	messages := make([]chatMessage, 0, 2)
	if req.System != "" {
		messages = append(messages, chatMessage{Role: "system", Content: req.System})
	}
	messages = append(messages, chatMessage{Role: "user", Content: req.User})

	payload := chatCompletionRequest{
		Model:       req.Model,
		Messages:    messages,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
	}
	body, err := c.doJSON(ctx, req.BaseURL, "/chat/completions", req.APIKey, payload)
	if err != nil {
		return ChatResponse{}, err
	}
	var parsed chatCompletionResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ChatResponse{}, fmt.Errorf("decode chat response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return ChatResponse{}, errors.New("chat response has no choices")
	}
	return ChatResponse{
		Text:             parsed.Choices[0].Message.Content,
		PromptTokens:     parsed.Usage.PromptTokens,
		CompletionTokens: parsed.Usage.CompletionTokens,
	}, nil
}

type embeddingsRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embeddingsResponse struct {
	Data []struct {
		Embedding []float64 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
}

// Embed requests embeddings for texts and preserves input order.
func (c *Client) Embed(ctx context.Context, cfg EmbedConfig, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	body, err := c.doJSON(ctx, cfg.BaseURL, "/embeddings", cfg.APIKey, embeddingsRequest{
		Model: cfg.Model,
		Input: texts,
	})
	if err != nil {
		return nil, err
	}
	var parsed embeddingsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode embeddings response: %w", err)
	}
	if len(parsed.Data) != len(texts) {
		return nil, fmt.Errorf("embeddings response has %d items, want %d", len(parsed.Data), len(texts))
	}
	sort.Slice(parsed.Data, func(i, j int) bool { return parsed.Data[i].Index < parsed.Data[j].Index })

	vectors := make([][]float32, len(parsed.Data))
	for i, item := range parsed.Data {
		if cfg.Dimensions > 0 && len(item.Embedding) != cfg.Dimensions {
			return nil, fmt.Errorf("向量维度不匹配：期望 %d，实际 %d", cfg.Dimensions, len(item.Embedding))
		}
		vec := make([]float32, len(item.Embedding))
		for j, v := range item.Embedding {
			vec[j] = float32(v)
		}
		vectors[i] = vec
	}
	return vectors, nil
}

// doJSON posts payload as JSON and returns the response body of a 2xx
// response. Non-2xx responses are converted to *APIError.
func (c *Client) doJSON(ctx context.Context, baseURL, path, apiKey string, payload any) ([]byte, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, errors.New("base url is empty")
	}
	reqBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	endpoint := strings.TrimRight(baseURL, "/") + path
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("model provider request: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read model provider response: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, errors.New("model provider response is too large")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{StatusCode: resp.StatusCode, Message: extractErrorMessage(body)}
	}
	return body, nil
}

func extractErrorMessage(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil {
		if parsed.Error.Message != "" {
			return truncateRunes(strings.TrimSpace(parsed.Error.Message), maxErrorTextRunes)
		}
		if parsed.Message != "" {
			return truncateRunes(strings.TrimSpace(parsed.Message), maxErrorTextRunes)
		}
	}
	return truncateRunes(strings.TrimSpace(string(body)), maxErrorTextRunes)
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// DescribeError converts an error from Chat/Embed into a readable,
// user-facing Chinese message for the connectivity test result. It never
// includes API keys or raw response bodies.
func DescribeError(err error) string {
	if err == nil {
		return ""
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusBadRequest:
			return "请求参数错误（400），请检查模型名称与参数"
		case http.StatusUnauthorized:
			return "认证失败（401）：API Key 无效"
		case http.StatusForbidden:
			return "认证失败（403）：无权访问该模型"
		case http.StatusNotFound:
			return "接口或模型不存在（404），请检查 Base URL 与模型名称"
		case http.StatusTooManyRequests:
			return "请求过于频繁（429），请稍后重试"
		}
		if apiErr.StatusCode >= 500 {
			return fmt.Sprintf("模型服务暂时不可用（%d）", apiErr.StatusCode)
		}
		return fmt.Sprintf("模型服务返回错误（%d）", apiErr.StatusCode)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "请求模型服务超时"
	}
	if errors.Is(err, context.Canceled) {
		return "请求已取消"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return "请求模型服务超时"
	}
	if strings.Contains(err.Error(), "向量维度不匹配") {
		return "向量维度与配置不一致：" + err.Error()
	}
	if strings.Contains(err.Error(), "response has no choices") || strings.Contains(err.Error(), "decode ") {
		return "模型服务响应格式异常"
	}
	return "无法连接到模型服务"
}
