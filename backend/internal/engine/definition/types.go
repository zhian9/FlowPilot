// Package definition defines the workflow definition data model, strict
// parsing and default filling. It is pure logic with no IO.
package definition

import (
	"encoding/json"
	"strings"
)

// Known node types in schemaVersion 1 (agent added in v2, see
// docs/workflow-engine.md 4.7).
const (
	NodeTypeStart         = "start"
	NodeTypeEnd           = "end"
	NodeTypeLLM           = "llm"
	NodeTypeCondition     = "condition"
	NodeTypeHTTP          = "http"
	NodeTypeKnowledge     = "knowledge"
	NodeTypeAgent         = "agent"
	NodeTypeJSONParse     = "json_parse"
	NodeTypeHumanApproval = "human_approval"
	NodeTypeCode          = "code"
)

// Reserved node IDs and template roots.
const (
	ReservedRootRun = "run"
	ReservedRootSys = "sys"
)

// Definition limits (docs/workflow-engine.md section 10).
const (
	SchemaVersionV1     = 1
	MaxDefinitionBytes  = 512 * 1024
	MaxNodes            = 100
	MinNodes            = 1
	MaxEdges            = 200
	MaxRetryMaxAttempts = 3
	MaxValidationErrors = 100
)

// Definition is the parsed workflow definition shared by validation and the
// execution engine.
type Definition struct {
	SchemaVersion int    `json:"schemaVersion"`
	Nodes         []Node `json:"nodes"`
	Edges         []Edge `json:"edges"`
}

// ValidateContext carries the resource IDs owned by the current user for
// validation (and the Executor.Validate hook).
type ValidateContext struct {
	ChatModelConfigIDs map[int64]struct{}
	KnowledgeBaseIDs   map[int64]struct{}
}

// Node is a parsed node with its type-specific configuration.
type Node struct {
	ID        string     `json:"id"`
	Type      string     `json:"type"`
	Name      string     `json:"name"`
	Position  Position   `json:"position"`
	TimeoutMs int        `json:"timeoutMs"`
	Retry     Retry      `json:"retry"`
	Config    NodeConfig `json:"config"`
	// ConfigValid is true when the node type is known and its config parsed
	// without structural errors. Validation skips config-based checks when false.
	ConfigValid bool `json:"-"`
}

// IsCondition reports whether the node is a condition branch node.
func (n *Node) IsCondition() bool { return n.Type == NodeTypeCondition }

// Position is the editor-only canvas position.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Retry configures node-level retries.
type Retry struct {
	MaxAttempts int `json:"maxAttempts"`
	BackoffMs   int `json:"backoffMs"`
}

// NodeConfig is implemented by all typed node configs.
type NodeConfig interface {
	NodeType() string
}

// Edge connects two nodes. SourceHandle is "out" for non-condition nodes or
// "true"/"false" for condition nodes; TargetHandle is always "in".
type Edge struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	SourceHandle string `json:"sourceHandle"`
	Target       string `json:"target"`
	TargetHandle string `json:"targetHandle"`
}

// Input types allowed on start inputs.
const (
	InputTypeString  = "string"
	InputTypeNumber  = "number"
	InputTypeBoolean = "boolean"
	InputTypeObject  = "object"
	InputTypeArray   = "array"
)

// StartConfig is the typed config of a start node.
type StartConfig struct {
	Inputs []StartInput
}

// NodeType implements NodeConfig.
func (*StartConfig) NodeType() string { return NodeTypeStart }

// StartInput declares one workflow run input.
type StartInput struct {
	Name     string
	Type     string
	Required bool
	// Default holds the raw JSON default value (nil when omitted; may be
	// the literal "null").
	Default     json.RawMessage
	Description string
}

// HasNonNullDefault reports whether a non-null default value was provided.
func (in StartInput) HasNonNullDefault() bool {
	return len(in.Default) > 0 && !IsJSONNull(in.Default)
}

// EndConfig is the typed config of an end node.
type EndConfig struct {
	Outputs []EndOutput
}

// NodeType implements NodeConfig.
func (*EndConfig) NodeType() string { return NodeTypeEnd }

// EndOutput maps an output name to a template value.
type EndOutput struct {
	Name  string
	Value string
}

// LLMConfig is the typed config of an llm node.
type LLMConfig struct {
	ModelConfigID int64
	SystemPrompt  string
	UserPrompt    string
	Temperature   float64
	MaxTokens     int
}

// NodeType implements NodeConfig.
func (*LLMConfig) NodeType() string { return NodeTypeLLM }

// ConditionConfig is the typed config of a condition node.
type ConditionConfig struct {
	// Expression is the raw JSON expression tree; see package condition.
	Expression json.RawMessage
}

// NodeType implements NodeConfig.
func (*ConditionConfig) NodeType() string { return NodeTypeCondition }

// HTTP methods allowed by http nodes.
const (
	HTTPMethodGet    = "GET"
	HTTPMethodPost   = "POST"
	HTTPMethodPut    = "PUT"
	HTTPMethodPatch  = "PATCH"
	HTTPMethodDelete = "DELETE"
)

// HTTP body types.
const (
	BodyTypeNone = "none"
	BodyTypeJSON = "json"
	BodyTypeText = "text"
	BodyTypeForm = "form"
)

// HTTPConfig is the typed config of an http node.
type HTTPConfig struct {
	Method   string
	URL      string
	Headers  []HTTPKeyValue
	Query    []HTTPKeyValue
	BodyType string
	// BodyRaw is the raw JSON body when BodyType is json.
	BodyRaw json.RawMessage
	// TextBody is the (evaluated later) text body when BodyType is text.
	TextBody string
	// Form is the form fields when BodyType is form.
	Form            []HTTPKeyValue
	FailOnHTTPError bool
}

// NodeType implements NodeConfig.
func (*HTTPConfig) NodeType() string { return NodeTypeHTTP }

// HTTPKeyValue is a static key with a template value.
type HTTPKeyValue struct {
	Key   string
	Value string
}

// KnowledgeConfig is the typed config of a knowledge node.
type KnowledgeConfig struct {
	KnowledgeBaseID int64
	Query           string
	TopK            int
	ScoreThreshold  float64
}

// NodeType implements NodeConfig.
func (*KnowledgeConfig) NodeType() string { return NodeTypeKnowledge }

// Agent tool types.
const (
	AgentToolTypeKnowledge = "knowledge"
	AgentToolTypeHTTP      = "http"
)

// AgentKnowledgeTool is the config of an agent knowledge tool.
type AgentKnowledgeTool struct {
	KnowledgeBaseID int64
	TopK            int
	ScoreThreshold  float64
}

// AgentTool is one tool exposed to the model by an agent node.
type AgentTool struct {
	Type        string
	Name        string
	Description string
	Knowledge   *AgentKnowledgeTool
	HTTP        *HTTPConfig
}

// AgentConfig is the typed config of an agent node.
type AgentConfig struct {
	ModelConfigID int64
	SystemPrompt  string
	UserPrompt    string
	Temperature   float64
	MaxTokens     int
	MaxIterations int
	Tools         []AgentTool
}

// NodeType implements NodeConfig.
func (*AgentConfig) NodeType() string { return NodeTypeAgent }

// JSONParseConfig is the typed config of a json_parse node.
type JSONParseConfig struct {
	Input string
	Path  string
}

// NodeType implements NodeConfig.
func (*JSONParseConfig) NodeType() string { return NodeTypeJSONParse }

// HumanApprovalConfig is the typed config of a human_approval node.
type HumanApprovalConfig struct {
	Title       string
	Description string
}

// NodeType implements NodeConfig.
func (*HumanApprovalConfig) NodeType() string { return NodeTypeHumanApproval }

// CodeConfig is the typed config of a code node.
type CodeConfig struct {
	Input string
	Code  string
}

// NodeType implements NodeConfig.
func (*CodeConfig) NodeType() string { return NodeTypeCode }

// IsKnownNodeType reports whether t is a supported node type.
func IsKnownNodeType(t string) bool {
	switch t {
	case NodeTypeStart, NodeTypeEnd, NodeTypeLLM, NodeTypeCondition, NodeTypeHTTP, NodeTypeKnowledge, NodeTypeAgent, NodeTypeJSONParse, NodeTypeHumanApproval, NodeTypeCode:
		return true
	default:
		return false
	}
}

// IsValidNodeID reports whether id matches the node ID rules (including the
// reserved IDs run and sys) and is not empty.
func IsValidNodeID(id string) bool {
	if id == "" || id == ReservedRootRun || id == ReservedRootSys {
		return false
	}
	return nodeIDPattern.MatchString(id)
}

// IsValidEdgeID reports whether id matches ^[a-zA-Z0-9_-]{1,64}$.
func IsValidEdgeID(id string) bool {
	return edgeIDPattern.MatchString(id)
}

// NodeAllowsRetry reports whether the node type supports retry configuration.
func NodeAllowsRetry(t string) bool {
	switch t {
	case NodeTypeLLM, NodeTypeHTTP, NodeTypeKnowledge, NodeTypeAgent:
		return true
	default:
		return false
	}
}

// DefaultTimeoutMs returns the default timeout for a node type.
func DefaultTimeoutMs(t string) int {
	switch t {
	case NodeTypeStart, NodeTypeEnd, NodeTypeCondition, NodeTypeJSONParse, NodeTypeCode:
		return 5000
	case NodeTypeHTTP:
		return 30000
	case NodeTypeLLM:
		return 120000
	case NodeTypeKnowledge:
		return 30000
	case NodeTypeAgent:
		return 180000
	case NodeTypeHumanApproval:
		return 300000
	default:
		return 5000
	}
}

// DefaultNodeName returns the default display name for a node type.
func DefaultNodeName(t string) string {
	switch t {
	case NodeTypeStart:
		return "开始"
	case NodeTypeEnd:
		return "结束"
	case NodeTypeLLM:
		return "大语言模型"
	case NodeTypeCondition:
		return "条件判断"
	case NodeTypeHTTP:
		return "HTTP 请求"
	case NodeTypeKnowledge:
		return "知识库检索"
	case NodeTypeAgent:
		return "Agent 工具调用"
	case NodeTypeJSONParse:
		return "JSON 解析"
	case NodeTypeHumanApproval:
		return "人工审批"
	case NodeTypeCode:
		return "代码执行"
	default:
		return t
	}
}

// DefaultDefinition returns the default start_1 -> end_1 definition created
// by POST /workflows when no definition is supplied.
func DefaultDefinition() []byte {
	return []byte(`{
  "schemaVersion": 1,
  "nodes": [
    {
      "id": "start_1",
      "type": "start",
      "name": "开始",
      "position": {"x": 0, "y": 0},
      "config": {
        "inputs": [
          {"name": "query", "type": "string", "required": true, "description": ""}
        ]
      }
    },
    {
      "id": "end_1",
      "type": "end",
      "name": "结束",
      "position": {"x": 320, "y": 0},
      "config": {
        "outputs": [{"name": "result", "value": "{{ start_1.query }}"}]
      }
    }
  ],
  "edges": [
    {"id": "e_1", "source": "start_1", "sourceHandle": "out", "target": "end_1", "targetHandle": "in"}
  ]
}`)
}

// StartInputs returns the inputs of the first valid start node, or nil when
// the definition has none.
func (d *Definition) StartInputs() []StartInput {
	for i := range d.Nodes {
		n := &d.Nodes[i]
		if n.Type != NodeTypeStart || !n.ConfigValid {
			continue
		}
		cfg, ok := n.Config.(*StartConfig)
		if !ok || cfg == nil {
			continue
		}
		out := make([]StartInput, len(cfg.Inputs))
		copy(out, cfg.Inputs)
		return out
	}
	return nil
}

// IsJSONNull reports whether raw is the JSON literal null (or empty).
func IsJSONNull(raw []byte) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed == "" || trimmed == "null"
}
