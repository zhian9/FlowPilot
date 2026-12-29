package definition

// Validation error codes (docs/workflow-engine.md section 8).
const (
	CodeSchemaInvalid         = "SCHEMA_INVALID"
	CodeSizeExceeded          = "SIZE_EXCEEDED"
	CodeInvalidNodeID         = "INVALID_NODE_ID"
	CodeDuplicateNodeID       = "DUPLICATE_NODE_ID"
	CodeUnknownNodeType       = "UNKNOWN_NODE_TYPE"
	CodeInvalidConfig         = "INVALID_CONFIG"
	CodeInvalidHandle         = "INVALID_HANDLE"
	CodeEdgeEndpointNotFound  = "EDGE_ENDPOINT_NOT_FOUND"
	CodeDuplicateEdge         = "DUPLICATE_EDGE"
	CodeSelfLoop              = "SELF_LOOP"
	CodeInvalidEdgeID         = "INVALID_EDGE_ID"
	CodeDuplicateEdgeID       = "DUPLICATE_EDGE_ID"
	CodeMissingStart          = "MISSING_START"
	CodeMultipleStart         = "MULTIPLE_START"
	CodeMissingEnd            = "MISSING_END"
	CodeTooManyEnd            = "TOO_MANY_END"
	CodeInvalidStartEdge      = "INVALID_START_EDGE"
	CodeInvalidEndEdge        = "INVALID_END_EDGE"
	CodeMissingIncoming       = "MISSING_INCOMING"
	CodeMissingOutgoing       = "MISSING_OUTGOING"
	CodeGraphCycle            = "GRAPH_CYCLE"
	CodeUnreachableNode       = "UNREACHABLE_NODE"
	CodeCannotReachEnd        = "CANNOT_REACH_END"
	CodeTemplateSyntax        = "TEMPLATE_SYNTAX"
	CodeNonAncestorRef        = "NON_ANCESTOR_REF"
	CodeInvalidVariableRef    = "INVALID_VARIABLE_REF"
	CodeModelConfigNotFound   = "MODEL_CONFIG_NOT_FOUND"
	CodeKnowledgeBaseNotFound = "KNOWLEDGE_BASE_NOT_FOUND"
	CodeInvalidCondition      = "INVALID_CONDITION"
)

// ValidationError is the structured validation error returned by the API
// (OpenAPI ValidationError schema).
type ValidationError struct {
	Code    string  `json:"code"`
	NodeID  *string `json:"nodeId"`
	EdgeID  *string `json:"edgeId"`
	Path    string  `json:"path"`
	Message string  `json:"message"`
}

// NewValidationError builds a ValidationError; empty nodeID/edgeID become nil.
func NewValidationError(code, nodeID, edgeID, path, message string) ValidationError {
	var nodePtr, edgePtr *string
	if nodeID != "" {
		v := nodeID
		nodePtr = &v
	}
	if edgeID != "" {
		v := edgeID
		edgePtr = &v
	}
	return ValidationError{
		Code:    code,
		NodeID:  nodePtr,
		EdgeID:  edgePtr,
		Path:    path,
		Message: message,
	}
}

// CapErrors truncates errs to at most MaxValidationErrors entries.
func CapErrors(errs []ValidationError) []ValidationError {
	if len(errs) > MaxValidationErrors {
		return errs[:MaxValidationErrors]
	}
	return errs
}
