package aiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
)

// ToolChatMessage roles.
const (
	ToolChatRoleSystem    = "system"
	ToolChatRoleUser      = "user"
	ToolChatRoleAssistant = "assistant"
	ToolChatRoleTool      = "tool"
)

// ToolCall is one function call requested by the model or echoed back in an
// assistant message. Arguments is the raw JSON argument string.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// ToolDefinition describes a function tool exposed to the model. Parameters
// is a JSON Schema object.
type ToolDefinition struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// ToolChatMessage is one message in a tool-calling conversation.
type ToolChatMessage struct {
	Role       string
	Content    string
	ToolCalls  []ToolCall // assistant messages
	ToolCallID string     // tool messages
}

// ToolChatRequest describes one non-streaming tool-calling chat completion.
type ToolChatRequest struct {
	Provider    string
	BaseURL     string
	APIKey      string
	Model       string
	SessionID   string
	Temperature float64
	MaxTokens   int
	Messages    []ToolChatMessage
	Tools       []ToolDefinition
}

// ToolChatResponse is the normalized result of a tool-calling chat call.
type ToolChatResponse struct {
	Content          string
	ToolCalls        []ToolCall
	PromptTokens     int
	CompletionTokens int
}

// ToolChatClient calls a chat model that supports OpenAI-compatible tool
// calling through Eino.
type ToolChatClient interface {
	ChatWithTools(ctx context.Context, req ToolChatRequest) (ToolChatResponse, error)
}

// ChatWithTools performs one non-streaming chat completion with optional tool
// definitions. All providers use the OpenAI-compatible Eino component so tool
// calling behaves consistently; OpenCode Go header injection is shared with
// Chat.
func (c *Client) ChatWithTools(ctx context.Context, req ToolChatRequest) (ToolChatResponse, error) {
	cfg := &openai.ChatModelConfig{
		APIKey:     req.APIKey,
		BaseURL:    req.BaseURL,
		Model:      req.Model,
		HTTPClient: c.chatHTTPClient(req.Provider, req.SessionID),
	}
	if req.MaxTokens > 0 {
		maxTokens := req.MaxTokens
		cfg.MaxTokens = &maxTokens
	}
	temperature := float32(req.Temperature)
	cfg.Temperature = &temperature
	chatModel, err := openai.NewChatModel(ctx, cfg)
	if err != nil {
		return ToolChatResponse{}, c.mapProviderError(err)
	}

	var generator chatGenerator = chatModel
	if len(req.Tools) > 0 {
		tools, err := toSchemaTools(req.Tools)
		if err != nil {
			return ToolChatResponse{}, err
		}
		withTools, err := chatModel.WithTools(tools)
		if err != nil {
			return ToolChatResponse{}, c.mapProviderError(err)
		}
		generator = withTools
	}

	messages, err := toSchemaMessages(req.Messages)
	if err != nil {
		return ToolChatResponse{}, err
	}
	out, err := generator.Generate(ctx, messages)
	if err != nil {
		return ToolChatResponse{}, c.mapProviderError(err)
	}

	resp := ToolChatResponse{Content: out.Content}
	for _, tc := range out.ToolCalls {
		resp.ToolCalls = append(resp.ToolCalls, ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: tc.Function.Arguments,
		})
	}
	if out.ResponseMeta != nil && out.ResponseMeta.Usage != nil {
		resp.PromptTokens = out.ResponseMeta.Usage.PromptTokens
		resp.CompletionTokens = out.ResponseMeta.Usage.CompletionTokens
	}
	return resp, nil
}

func toSchemaMessages(msgs []ToolChatMessage) ([]*schema.Message, error) {
	out := make([]*schema.Message, 0, len(msgs))
	for i, msg := range msgs {
		switch msg.Role {
		case ToolChatRoleSystem:
			out = append(out, schema.SystemMessage(msg.Content))
		case ToolChatRoleUser:
			out = append(out, schema.UserMessage(msg.Content))
		case ToolChatRoleAssistant:
			toolCalls := make([]schema.ToolCall, 0, len(msg.ToolCalls))
			for _, tc := range msg.ToolCalls {
				toolCalls = append(toolCalls, schema.ToolCall{
					ID:   tc.ID,
					Type: "function",
					Function: schema.FunctionCall{
						Name:      tc.Name,
						Arguments: tc.Arguments,
					},
				})
			}
			out = append(out, schema.AssistantMessage(msg.Content, toolCalls))
		case ToolChatRoleTool:
			if msg.ToolCallID == "" {
				return nil, fmt.Errorf("messages[%d]: tool message missing tool_call_id", i)
			}
			out = append(out, schema.ToolMessage(msg.Content, msg.ToolCallID))
		default:
			return nil, fmt.Errorf("messages[%d]: unsupported role %q", i, msg.Role)
		}
	}
	return out, nil
}

func toSchemaTools(defs []ToolDefinition) ([]*schema.ToolInfo, error) {
	out := make([]*schema.ToolInfo, 0, len(defs))
	for i, def := range defs {
		name := strings.TrimSpace(def.Name)
		if name == "" {
			return nil, fmt.Errorf("tools[%d]: name is empty", i)
		}
		var params jsonschema.Schema
		raw := strings.TrimSpace(string(def.Parameters))
		if raw == "" || raw == "null" {
			params.Type = string(schema.Object)
		} else if err := json.Unmarshal(def.Parameters, &params); err != nil {
			return nil, fmt.Errorf("tool %s: invalid parameters schema: %w", name, err)
		}
		preserveEmptySchemas(&params)
		info := &schema.ToolInfo{
			Name:        name,
			Desc:        def.Description,
			ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&params),
		}
		out = append(out, info)
	}
	return out, nil
}

// preserveEmptySchemas forces empty object schemas ({}) to stay as {} instead
// of being marshaled as JSON Schema boolean true by jsonschema. This keeps the
// exact schema shape exposed to providers, e.g. the http tool's "body": {}.
func preserveEmptySchemas(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if reflect.DeepEqual(*s, jsonschema.Schema{}) {
		s.Extras = map[string]any{}
		return
	}
	if s.Properties != nil {
		for pair := s.Properties.Oldest(); pair != nil; pair = pair.Next() {
			preserveEmptySchemas(pair.Value)
		}
	}
	preserveEmptySchemas(s.AdditionalProperties)
	preserveEmptySchemas(s.Items)
}
