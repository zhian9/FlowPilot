// Package server builds the Gin router, middleware chain and health
// endpoints. Business routes are registered by their modules in later phases.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

const (
	defaultCheckTimeout = 3 * time.Second
	maxCheckErrorLength = 300
)

// ReadyCheck is one named dependency probe used by GET /readyz.
type ReadyCheck struct {
	Name  string
	Check func(context.Context) error
}

// Deps are the dependencies needed to build the HTTP router.
type Deps struct {
	Logger             *slog.Logger
	CORSAllowedOrigins []string
	ReadyChecks        []ReadyCheck
	// CheckTimeout bounds each readiness probe. Defaults to 3s.
	CheckTimeout time.Duration
	// RegisterAPIRoutes mounts business routes on the /api/v1 group. It is
	// nil in tests that only exercise health endpoints.
	RegisterAPIRoutes func(api *gin.RouterGroup)
}

// HealthStatus is the body of GET /healthz (no envelope).
type HealthStatus struct {
	Status string `json:"status"`
}

// ReadyzStatus is the body of GET /readyz (no envelope).
type ReadyzStatus struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

// NewRouter builds the Gin engine with the shared middleware chain and the
// health endpoints.
func NewRouter(deps Deps) *gin.Engine {
	log := deps.Logger
	if log == nil {
		log = slog.Default()
	}
	checkTimeout := deps.CheckTimeout
	if checkTimeout <= 0 {
		checkTimeout = defaultCheckTimeout
	}

	r := gin.New()
	// No reverse proxy is trusted by default; X-Forwarded-For is ignored
	// until deployment topology defines trusted proxies.
	_ = r.SetTrustedProxies(nil)
	r.Use(
		middleware.RequestID(),
		middleware.AccessLog(log),
		middleware.Recovery(log),
		middleware.CORS(deps.CORSAllowedOrigins),
	)

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, HealthStatus{Status: "ok"})
	})
	r.GET("/readyz", readyzHandler(deps.ReadyChecks, checkTimeout))

	// Business routes are mounted under /api/v1 by the owning modules.
	// JSON request bodies are capped at 1MB per docs/api/README.md.
	api := r.Group("/api/v1")
	api.Use(middleware.JSONBodyLimit(1 << 20))
	if deps.RegisterAPIRoutes != nil {
		deps.RegisterAPIRoutes(api)
	}
	return r
}

func readyzHandler(checks []ReadyCheck, checkTimeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		results := make([]string, len(checks))
		var wg sync.WaitGroup
		wg.Add(len(checks))
		for i, check := range checks {
			go func() {
				defer wg.Done()
				results[i] = runCheck(c.Request.Context(), check, checkTimeout)
			}()
		}
		wg.Wait()

		body := ReadyzStatus{
			Status: "ok",
			Checks: make(map[string]string, len(checks)),
		}
		for i, check := range checks {
			body.Checks[check.Name] = results[i]
			if results[i] != "ok" {
				body.Status = "unavailable"
			}
		}
		if body.Status != "ok" {
			c.JSON(http.StatusServiceUnavailable, body)
			return
		}
		c.JSON(http.StatusOK, body)
	}
}

func runCheck(parent context.Context, check ReadyCheck, timeout time.Duration) string {
	if check.Check == nil {
		return "ok"
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if err := check.Check(ctx); err != nil {
		return summarizeError(err)
	}
	return "ok"
}

func summarizeError(err error) string {
	msg := strings.Join(strings.Fields(err.Error()), " ")
	if msg == "" {
		return "unavailable"
	}
	if len(msg) > maxCheckErrorLength {
		msg = msg[:maxCheckErrorLength]
	}
	return msg
}
