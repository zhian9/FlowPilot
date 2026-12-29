package response

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

// AppError is a business error that maps directly to an HTTP response.
// Handlers and services return it (possibly wrapped) and Fail translates it
// into the unified envelope.
type AppError struct {
	HTTPStatus int
	Code       int
	Message    string
	Details    any
}

// Error implements the error interface.
func (e *AppError) Error() string {
	return fmt.Sprintf("app error %d: %s", e.Code, e.Message)
}

// NewAppError creates an AppError.
func NewAppError(httpStatus, code int, message string) *AppError {
	return &AppError{HTTPStatus: httpStatus, Code: code, Message: message}
}

// WithDetails returns a copy of e with structured details attached.
func (e *AppError) WithDetails(details any) *AppError {
	clone := *e
	clone.Details = details
	return &clone
}

// WithMessage returns a copy of e with a different user-facing message.
func (e *AppError) WithMessage(message string) *AppError {
	clone := *e
	clone.Message = message
	return &clone
}

// BadRequest returns a 40001 validation error.
func BadRequest(message string) *AppError {
	return NewAppError(http.StatusBadRequest, CodeValidationFailed, message)
}

// Unauthorized returns a 40101 authentication error.
func Unauthorized(message string) *AppError {
	return NewAppError(http.StatusUnauthorized, CodeUnauthenticated, message)
}

// Forbidden returns a 40301 permission error.
func Forbidden(message string) *AppError {
	return NewAppError(http.StatusForbidden, CodeForbidden, message)
}

// NotFound returns a 40401 not-found error.
func NotFound(message string) *AppError {
	return NewAppError(http.StatusNotFound, CodeNotFound, message)
}

// Conflict returns a 40901 conflict error.
func Conflict(message string) *AppError {
	return NewAppError(http.StatusConflict, CodeConflict, message)
}

// DependencyUnavailable returns a 50301 dependency error.
func DependencyUnavailable(message string) *AppError {
	return NewAppError(http.StatusServiceUnavailable, CodeDependencyUnavailable, message)
}

// RequestID returns the request ID stored by the request-ID middleware.
func RequestID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	return c.GetString(ContextKeyRequestID)
}

// OK writes a 200 envelope with code 0.
func OK(c *gin.Context, data any) {
	JSON(c, http.StatusOK, CodeOK, "ok", data)
}

// Created writes a 201 envelope with code 0.
func Created(c *gin.Context, data any) {
	JSON(c, http.StatusCreated, CodeOK, "ok", data)
}

// Accepted writes a 202 envelope with code 0.
func Accepted(c *gin.Context, data any) {
	JSON(c, http.StatusAccepted, CodeOK, "ok", data)
}

// nullEnvelope always includes the data field (as null). It backs the
// NullDataResponse schema used by endpoints such as logout and delete.
type nullEnvelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data"`
	RequestID string `json:"requestId"`
}

// OKNull writes a 200 envelope with an explicit "data": null.
func OKNull(c *gin.Context) {
	c.JSON(http.StatusOK, nullEnvelope{
		Code:      CodeOK,
		Message:   "ok",
		Data:      nil,
		RequestID: RequestID(c),
	})
}

// JSON writes an arbitrary envelope. data is omitted from the JSON when nil.
func JSON(c *gin.Context, httpStatus, code int, message string, data any) {
	c.JSON(httpStatus, Envelope{
		Code:      code,
		Message:   message,
		Data:      data,
		RequestID: RequestID(c),
	})
}

// Fail converts err into the unified error envelope. *AppError values keep
// their status, code, message and details; any other error is logged and
// reported as 50001 without leaking internal details.
func Fail(c *gin.Context, err error) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		if appErr.HTTPStatus >= http.StatusInternalServerError {
			logFailure(c, appErr.Code, err)
		}
		JSON(c, appErr.HTTPStatus, appErr.Code, appErr.Message, appErr.Details)
		return
	}
	logFailure(c, CodeInternalError, err)
	JSON(c, http.StatusInternalServerError, CodeInternalError, "服务器内部错误", nil)
}

func logFailure(c *gin.Context, code int, err error) {
	attrs := []any{
		"code", code,
		"err", err,
	}
	if c == nil {
		slog.Error("request failed", attrs...)
		return
	}
	attrs = append(attrs, "requestId", RequestID(c), "method", c.Request.Method, "path", c.Request.URL.Path)
	slog.ErrorContext(c.Request.Context(), "request failed", attrs...)
}
