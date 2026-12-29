package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

// HeaderRequestID is the request/response header carrying the request ID.
const HeaderRequestID = "X-Request-ID"

// ContextKeyUserID is the gin context key under which the auth middleware
// stores the authenticated user ID (as int64).
const ContextKeyUserID = "userId"

var (
	validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	fallbackSeq    atomic.Uint64
)

type requestIDKey struct{}

// WithRequestID stores id in ctx.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestIDFromContext returns the request ID stored in ctx, if any.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID reuses a valid incoming X-Request-ID or generates a new one,
// stores it on the gin context and request context, and echoes it back.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(HeaderRequestID)
		if !validRequestID.MatchString(id) {
			id = generateRequestID()
		}
		c.Set(response.ContextKeyRequestID, id)
		c.Writer.Header().Set(HeaderRequestID, id)
		c.Request = c.Request.WithContext(WithRequestID(c.Request.Context(), id))
		c.Next()
	}
}

func generateRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "req_" + hex.EncodeToString(b[:])
	}
	// crypto/rand failing is practically impossible; keep serving with a
	// unique-enough fallback rather than failing the request.
	seq := fallbackSeq.Add(1)
	return fmt.Sprintf("req_%x_%d", time.Now().UnixNano(), seq)
}
