// Package engine defines the node execution contract, registry and shared
// runtime types. It contains no IO and does not depend on Eino.
package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
)

// Run status values (workflow_runs.status).
const (
	RunStatusPending   = "pending"
	RunStatusRunning   = "running"
	RunStatusSucceeded = "succeeded"
	RunStatusFailed    = "failed"
	RunStatusCanceled  = "canceled"
	RunStatusTimedOut  = "timed_out"
)

// Node run status values (node_runs.status).
const (
	NodeStatusPending   = "pending"
	NodeStatusRunning   = "running"
	NodeStatusSucceeded = "succeeded"
	NodeStatusFailed    = "failed"
	NodeStatusSkipped   = "skipped"
	NodeStatusCanceled  = "canceled"
)

// Node and run error codes (docs/workflow-engine.md section 7.5).
const (
	CodeTemplateSyntax        = "TEMPLATE_SYNTAX"
	CodeTemplateResolveError  = "TEMPLATE_RESOLVE_ERROR"
	CodeNodeTimeout           = "NODE_TIMEOUT"
	CodeNodeExecutionFailed   = "NODE_EXECUTION_FAILED"
	CodeModelConfigNotFound   = "MODEL_CONFIG_NOT_FOUND"
	CodeLLMCallFailed         = "LLM_CALL_FAILED"
	CodeAgentMaxIterations    = "AGENT_MAX_ITERATIONS"
	CodeJSONParseFailed       = "JSON_PARSE_FAILED"
	CodeJSONPathNotFound      = "JSON_PATH_NOT_FOUND"
	CodeApprovalRejected      = "APPROVAL_REJECTED"
	CodeCodeExecutionFailed   = "CODE_EXECUTION_FAILED"
	CodeHTTPRequestFailed     = "HTTP_REQUEST_FAILED"
	CodeSSRFBlocked           = "SSRF_BLOCKED"
	CodeKnowledgeBaseNotFound = "KNOWLEDGE_BASE_NOT_FOUND"
	CodeKnowledgeRetrieveFail = "KNOWLEDGE_RETRIEVE_FAILED"
	CodeRunTimeout            = "RUN_TIMEOUT"
	CodeRunCanceled           = "RUN_CANCELED"
	CodeNoExecutableEnd       = "NO_EXECUTABLE_END"
	CodeInternalError         = "INTERNAL_ERROR"
)

// NodeError is the typed error returned by node executors. The scheduler uses
// Retryable to decide whether another attempt is allowed; Code and Message
// are persisted to node_runs / workflow_runs.
type NodeError struct {
	Code      string
	Message   string
	Retryable bool
	Cause     error
}

// Error implements the error interface.
func (e *NodeError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap returns the wrapped cause.
func (e *NodeError) Unwrap() error { return e.Cause }

// NewNodeError creates a NodeError.
func NewNodeError(code, message string, retryable bool, cause error) *NodeError {
	return &NodeError{Code: code, Message: message, Retryable: retryable, Cause: cause}
}

// NodeRequest is the input passed to Executor.Execute for one attempt.
type NodeRequest struct {
	RunID int64
	// OwnerID is the workflow owner (used for resource ownership checks
	// by resource-using nodes such as llm and knowledge).
	OwnerID int64
	// TriggeredBy is the user who triggered the run (the human_approval
	// approver).
	TriggeredBy   int64
	Mode          string // debug / published
	TriggerSource string
	Node          definition.Node
	// Inputs is the validated run input for start nodes; nil otherwise.
	Inputs map[string]any
	// RawInput is the raw (pre-default) run input for start nodes.
	RawInput map[string]any
	// Scope holds the outputs of succeeded nodes keyed by node ID plus "run".
	Scope map[string]any
	Log   func(level, msg string, fields map[string]any)
	Emit  func(event string, data any)
}

// NodeResult is the outcome of one successful attempt.
type NodeResult struct {
	// Input is the actual resolved input recorded in node_runs.input.
	// When nil, no input is recorded for the attempt.
	Input map[string]any
	// Output is the node output map.
	Output map[string]any
}

// Executor executes one node type.
type Executor interface {
	// Type returns the node type this executor handles.
	Type() string
	// DefaultTimeout returns the default node timeout for this type.
	DefaultTimeout() time.Duration
	// Validate optionally validates a node config. The definition parser and
	// validator already enforce the full contract; executors return any
	// additional checks (usually nil).
	Validate(node definition.Node, vc *definition.ValidateContext) []definition.ValidationError
	// Execute runs one attempt. Timeouts and retries are driven by the
	// scheduler through ctx and NodeError.Retryable.
	Execute(ctx context.Context, req NodeRequest) (NodeResult, error)
}
