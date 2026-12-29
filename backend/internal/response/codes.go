// Package response defines the unified JSON envelope, business error codes
// and helpers used by every /api/v1 handler.
package response

// Business error codes, mirroring docs/api/README.md section 2.1.
const (
	CodeOK                    = 0
	CodeValidationFailed      = 40001
	CodeWorkflowInvalid       = 40002
	CodeUnauthenticated       = 40101
	CodeTokenExpired          = 40102
	CodeForbidden             = 40301
	CodeNotFound              = 40401
	CodeConflict              = 40901
	CodeRevisionConflict      = 40902
	CodeRateLimited           = 42901
	CodeInternalError         = 50001
	CodeDependencyUnavailable = 50301
)

// ContextKeyRequestID is the gin context key under which the request ID
// middleware stores the current request ID.
const ContextKeyRequestID = "requestId"

// Envelope is the response body for every /api/v1 endpoint.
type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data,omitempty"`
	RequestID string `json:"requestId"`
}
