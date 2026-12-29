// Package aiclient is the single boundary for calling LLM and embedding
// providers. It exposes narrow project-owned interfaces (ChatClient,
// Embedder) implemented internally with Eino chat/embedding components.
package aiclient

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	embeddingopenai "github.com/cloudwego/eino-ext/components/embedding/openai"
	modeldeepseek "github.com/cloudwego/eino-ext/components/model/deepseek"
	modelopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const (
	defaultHTTPTimeout = 30 * time.Second
	maxErrorTextRunes  = 200
)

// Provider names (mirroring model_configs.provider).
const (
	ProviderDeepSeek         = "deepseek"
	ProviderOpenAICompatible = "openai_compatible"
	ProviderOpenCodeGo       = "opencode_go"
)

// OpenCode Go requires clients to identify themselves with their own
// User-Agent and to send a stable per-conversation session ID header.
const (
	openCodeGoUserAgent   = "FlowPilot/1.0"
	openCodeSessionHeader = "x-opencode-session"
)

// ChatRequest describes one non-streaming chat completion call.
type ChatRequest struct {
	Provider  string
	BaseURL   string
	APIKey    string
	Model     string
	System    string
	User      string
	SessionID string
	// Temperature and MaxTokens control generation when non-zero.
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
	Provider   string
	BaseURL    string
	APIKey     string
	Model      string
	Dimensions int
}

// ChatClient calls a chat completion provider through Eino.
type ChatClient interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// Embedder calls an OpenAI-compatible embeddings provider through Eino.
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

type chatGenerator interface {
	Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error)
}

// Client implements ChatClient and Embedder over Eino components.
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

func (c *Client) newChatModel(ctx context.Context, req ChatRequest) (chatGenerator, error) {
	httpClient := c.chatHTTPClient(req.Provider, req.SessionID)
	if strings.EqualFold(req.Provider, ProviderDeepSeek) {
		return modeldeepseek.NewChatModel(ctx, &modeldeepseek.ChatModelConfig{
			APIKey:      req.APIKey,
			BaseURL:     req.BaseURL,
			Model:       req.Model,
			MaxTokens:   req.MaxTokens,
			Temperature: float32(req.Temperature),
			HTTPClient:  httpClient,
		})
	}
	cfg := &modelopenai.ChatModelConfig{
		APIKey:     req.APIKey,
		BaseURL:    req.BaseURL,
		Model:      req.Model,
		HTTPClient: httpClient,
	}
	if req.MaxTokens > 0 {
		maxTokens := req.MaxTokens
		cfg.MaxTokens = &maxTokens
	}
	temperature := float32(req.Temperature)
	cfg.Temperature = &temperature
	return modelopenai.NewChatModel(ctx, cfg)
}

// Chat performs a non-streaming chat completion call.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	chatModel, err := c.newChatModel(ctx, req)
	if err != nil {
		return ChatResponse{}, c.mapProviderError(err)
	}
	messages := make([]*schema.Message, 0, 2)
	if req.System != "" {
		messages = append(messages, schema.SystemMessage(req.System))
	}
	messages = append(messages, schema.UserMessage(req.User))

	out, err := chatModel.Generate(ctx, messages)
	if err != nil {
		return ChatResponse{}, c.mapProviderError(err)
	}
	resp := ChatResponse{Text: out.Content}
	if out.ResponseMeta != nil && out.ResponseMeta.Usage != nil {
		resp.PromptTokens = out.ResponseMeta.Usage.PromptTokens
		resp.CompletionTokens = out.ResponseMeta.Usage.CompletionTokens
	}
	return resp, nil
}

// Embed requests embeddings for texts and preserves input order.
func (c *Client) Embed(ctx context.Context, cfg EmbedConfig, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	// Dimensions is validated locally rather than sent upstream so that
	// providers that reject the OpenAI "dimensions" parameter keep working.
	embedder, err := embeddingopenai.NewEmbedder(ctx, &embeddingopenai.EmbeddingConfig{
		APIKey:     cfg.APIKey,
		BaseURL:    cfg.BaseURL,
		Model:      cfg.Model,
		HTTPClient: c.embedHTTPClient(cfg.Provider),
	})
	if err != nil {
		return nil, c.mapProviderError(err)
	}
	vectors, err := embedder.EmbedStrings(ctx, texts)
	if err != nil {
		return nil, c.mapProviderError(err)
	}
	if len(vectors) != len(texts) {
		return nil, fmt.Errorf("embeddings response has %d items, want %d", len(vectors), len(texts))
	}
	out := make([][]float32, len(vectors))
	for i, vec := range vectors {
		if cfg.Dimensions > 0 && len(vec) != cfg.Dimensions {
			return nil, fmt.Errorf("向量维度不匹配：期望 %d，实际 %d", cfg.Dimensions, len(vec))
		}
		converted := make([]float32, len(vec))
		for j, v := range vec {
			converted[j] = float32(v)
		}
		out[i] = converted
	}
	return out, nil
}

// chatHTTPClient returns the HTTP client to use for a chat call. For
// OpenCode Go it injects the required client identity and session headers.
func (c *Client) chatHTTPClient(provider, sessionID string) *http.Client {
	base := c.baseHTTPClient()
	if !strings.EqualFold(provider, ProviderOpenCodeGo) {
		return base
	}
	if sessionID == "" {
		sessionID = newOpenCodeSessionID()
	}
	return httpClientWithHeaders(base, map[string]string{
		"User-Agent":          openCodeGoUserAgent,
		openCodeSessionHeader: sessionID,
	})
}

// embedHTTPClient returns the HTTP client to use for an embeddings call.
// OpenCode Go does not require a session header for embeddings, but still
// expects a non-generic User-Agent.
func (c *Client) embedHTTPClient(provider string) *http.Client {
	base := c.baseHTTPClient()
	if !strings.EqualFold(provider, ProviderOpenCodeGo) {
		return base
	}
	return httpClientWithHeaders(base, map[string]string{
		"User-Agent": openCodeGoUserAgent,
	})
}

func (c *Client) baseHTTPClient() *http.Client {
	if c.http != nil {
		return c.http
	}
	return &http.Client{Timeout: defaultHTTPTimeout}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func httpClientWithHeaders(base *http.Client, headers map[string]string) *http.Client {
	transport := base.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			cloned := req.Clone(req.Context())
			for key, value := range headers {
				cloned.Header.Set(key, value)
			}
			return transport.RoundTrip(cloned)
		}),
		CheckRedirect: base.CheckRedirect,
		Jar:           base.Jar,
		Timeout:       base.Timeout,
	}
}

func newOpenCodeSessionID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("ses_%d", time.Now().UnixNano())
	}
	return "ses_" + hex.EncodeToString(buf[:])
}

// mapProviderError converts provider HTTP errors into *APIError and leaves
// network/context errors wrapped so callers can inspect them with errors.Is.
func (c *Client) mapProviderError(err error) error {
	if err == nil {
		return nil
	}
	if status := extractHTTPStatus(err); status > 0 {
		return &APIError{StatusCode: status, Message: truncateRunes(strings.Join(strings.Fields(err.Error()), " "), maxErrorTextRunes)}
	}
	return err
}

// extractHTTPStatus walks the error chain (including reflection over wrapped
// provider error structs from Eino components) to find an HTTP status code.
func extractHTTPStatus(err error) int {
	for e := err; e != nil; e = errors.Unwrap(e) {
		v := reflect.ValueOf(e)
		for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
			if v.IsNil() {
				break
			}
			v = v.Elem()
		}
		if !v.IsValid() || v.Kind() != reflect.Struct {
			continue
		}
		for _, field := range []string{"HTTPStatusCode", "StatusCode"} {
			f := v.FieldByName(field)
			if !f.IsValid() || f.Kind() != reflect.Int {
				continue
			}
			if code := int(f.Int()); code >= 400 && code <= 599 {
				return code
			}
		}
	}
	return 0
}

// IsRetryable classifies an error from Chat/Embed: network errors, timeouts,
// HTTP 408/429 and 5xx are retryable; other HTTP statuses and malformed
// responses are not.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusRequestTimeout ||
			apiErr.StatusCode == http.StatusTooManyRequests ||
			apiErr.StatusCode >= 500
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return isNetworkError(err)
}

func isNetworkError(err error) bool {
	if err == nil {
		return false
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{
		"dial tcp", "connection refused", "connection reset", "no such host",
		"network is unreachable", "broken pipe", "i/o timeout", "tls handshake",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "context deadline exceeded") || strings.Contains(lower, "client.timeout") || strings.Contains(lower, "timeout")
}

func looksLikeDecodeError(err error) bool {
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{
		"decode", "unmarshal", "invalid character", "no choices", "empty choices",
		"choices is empty", "invalid response", "unexpected end of json",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// DescribeError converts an error from Chat/Embed into a readable,
// user-facing Chinese message for connectivity tests. It never includes API
// keys or raw response bodies.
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
	if errors.Is(err, context.Canceled) {
		return "请求已取消"
	}
	if isTimeoutError(err) {
		return "请求模型服务超时"
	}
	if strings.Contains(err.Error(), "向量维度不匹配") {
		return "向量维度与配置不一致：" + err.Error()
	}
	if strings.Contains(err.Error(), "embeddings response has") {
		return "模型服务响应格式异常"
	}
	if looksLikeDecodeError(err) {
		return "模型服务响应格式异常"
	}
	if isNetworkError(err) {
		return "无法连接到模型服务"
	}
	return "调用模型服务失败"
}
