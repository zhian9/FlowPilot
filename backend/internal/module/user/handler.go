package user

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

const contextKeyAuth = "authUser"

// Handler exposes the user and auth HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterRoutes mounts the auth and user routes on api (/api/v1).
func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	auth := api.Group("/auth")
	auth.POST("/register", h.register)
	auth.POST("/login", h.login)
	auth.POST("/refresh", h.refresh)
	auth.POST("/logout", h.AuthMiddleware(), h.logout)
	auth.POST("/wechat/login", h.wechatLogin)

	users := api.Group("/users", h.AuthMiddleware())
	users.GET("/me", h.getMe)
	users.PATCH("/me", h.updateMe)
}

// AuthMiddleware validates the Bearer access token and stores the
// authenticated user on the gin context.
func (h *Handler) AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok {
			response.Fail(c, response.Unauthorized("未登录"))
			c.Abort()
			return
		}
		authUser, err := h.svc.Authenticate(c.Request.Context(), token)
		if err != nil {
			response.Fail(c, err)
			c.Abort()
			return
		}
		c.Set(contextKeyAuth, authUser)
		c.Set(middleware.ContextKeyUserID, authUser.ID)
		c.Next()
	}
}

// CurrentUserID returns the authenticated user ID set by AuthMiddleware.
func CurrentUserID(c *gin.Context) (int64, bool) {
	v, ok := c.Get(contextKeyAuth)
	if !ok {
		return 0, false
	}
	authUser, ok := v.(AuthUser)
	if !ok || authUser.ID <= 0 {
		return 0, false
	}
	return authUser.ID, true
}

func (h *Handler) register(c *gin.Context) {
	var req RegisterRequest
	if !bindJSON(c, &req) {
		return
	}
	dto, err := h.svc.Register(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, dto)
}

func (h *Handler) login(c *gin.Context) {
	var req LoginRequest
	if !bindJSON(c, &req) {
		return
	}
	pair, err := h.svc.Login(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, pair)
}

func (h *Handler) refresh(c *gin.Context) {
	var req RefreshRequest
	if !bindJSON(c, &req) {
		return
	}
	pair, err := h.svc.Refresh(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, pair)
}

func (h *Handler) logout(c *gin.Context) {
	userID, ok := CurrentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	var req RefreshRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.Logout(c.Request.Context(), userID, req); err != nil {
		response.Fail(c, err)
		return
	}
	response.OKNull(c)
}

// wechatLogin is reserved by contract; WeChat mini-program support is
// deferred for v1 and the endpoint always returns 50301.
func (h *Handler) wechatLogin(c *gin.Context) {
	response.Fail(c, response.NewAppError(
		http.StatusServiceUnavailable,
		response.CodeDependencyUnavailable,
		"微信小程序登录暂缓或未配置，请使用账号密码登录",
	))
}

func (h *Handler) getMe(c *gin.Context) {
	userID, ok := CurrentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	dto, err := h.svc.GetMe(c.Request.Context(), userID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) updateMe(c *gin.Context) {
	userID, ok := CurrentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	var req UpdateMeRequest
	if !bindJSON(c, &req) {
		return
	}
	dto, err := h.svc.UpdateMe(c.Request.Context(), userID, req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		response.Fail(c, response.BadRequest("请求参数格式错误"))
		return false
	}
	return true
}

func bearerToken(header string) (string, bool) {
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}
