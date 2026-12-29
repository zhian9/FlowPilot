package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

// Recovery converts panics into the unified 50001 response and logs the
// panic value with a stack trace.
func Recovery(log *slog.Logger) gin.HandlerFunc {
	if log == nil {
		log = slog.Default()
	}
	return func(c *gin.Context) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				c.Abort()
				return
			}
			log.ErrorContext(c.Request.Context(), "panic recovered",
				"requestId", response.RequestID(c),
				"method", c.Request.Method,
				"path", c.Request.URL.Path,
				"panic", fmt.Sprint(rec),
				"stack", string(debug.Stack()),
			)
			if !c.Writer.Written() {
				response.JSON(c, http.StatusInternalServerError, response.CodeInternalError, "服务器内部错误", nil)
			}
			c.Abort()
		}()
		c.Next()
	}
}
