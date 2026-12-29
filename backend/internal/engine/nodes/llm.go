package nodes

import (
	"context"
	"fmt"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/template"
	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
)

// ChatConfigResolver resolves the chat model config owned by the workflow
// owner (implemented by module/modelconfig).
type ChatConfigResolver interface {
	ResolveChatConfig(ctx context.Context, ownerID, modelConfigID int64) (provider, baseURL, model, apiKey string, found bool, err error)
}

// LLMExecutor executes llm nodes through the ChatClient boundary.
type LLMExecutor struct {
	chat   aiclient.ChatClient
	models ChatConfigResolver
}

// NewLLM creates an LLMExecutor.
func NewLLM(chat aiclient.ChatClient, models ChatConfigResolver) *LLMExecutor {
	return &LLMExecutor{chat: chat, models: models}
}

// Type implements engine.Executor.
func (e *LLMExecutor) Type() string { return definition.NodeTypeLLM }

// DefaultTimeout implements engine.Executor.
func (e *LLMExecutor) DefaultTimeout() time.Duration { return 120 * time.Second }

// Validate implements engine.Executor.
func (e *LLMExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *LLMExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.LLMConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	nodeID := req.Node.ID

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

	input := map[string]any{
		"modelConfigId": cfg.ModelConfigID,
		"systemPrompt":  systemPrompt,
		"userPrompt":    userPrompt,
		"temperature":   cfg.Temperature,
		"maxTokens":     cfg.MaxTokens,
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

	start := time.Now()
	resp, err := e.chat.Chat(ctx, aiclient.ChatRequest{
		Provider:    provider,
		BaseURL:     baseURL,
		APIKey:      apiKey,
		Model:       modelName,
		System:      systemPrompt,
		User:        userPrompt,
		SessionID:   fmt.Sprintf("ses_flowpilot_%d_%s", req.RunID, nodeID),
		Temperature: cfg.Temperature,
		MaxTokens:   cfg.MaxTokens,
	})
	if err != nil {
		if ctx.Err() != nil {
			return engine.NodeResult{Input: input}, err
		}
		retryable := aiclient.IsRetryable(err)
		return engine.NodeResult{Input: input}, engine.NewNodeError(
			engine.CodeLLMCallFailed,
			fmt.Sprintf("LLM 调用失败：%s", aiclient.DescribeError(err)),
			retryable, err)
	}
	if req.Log != nil {
		req.Log("info", "LLM 调用完成", map[string]any{
			"modelConfigId":    cfg.ModelConfigID,
			"model":            modelName,
			"promptTokens":     resp.PromptTokens,
			"completionTokens": resp.CompletionTokens,
			"totalTokens":      resp.PromptTokens + resp.CompletionTokens,
			"durationMs":       time.Since(start).Milliseconds(),
		})
	}
	return engine.NodeResult{
		Input:  input,
		Output: map[string]any{"text": resp.Text},
	}, nil
}
