package modelconfig

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

// Handler exposes the model config HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterRoutes mounts the model config routes on api (/api/v1). auth is
// the authentication middleware applied to every route in this group.
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, auth gin.HandlerFunc) {
	g := api.Group("/model-configs", auth)
	g.GET("", h.list)
	g.POST("", h.create)
	g.GET("/:id", h.get)
	g.PATCH("/:id", h.update)
	g.DELETE("/:id", h.delete)
	g.POST("/:id/test", h.test)
}

func (h *Handler) list(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	items, err := h.svc.List(c.Request.Context(), userID, c.Query("kind"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, items)
}

func (h *Handler) create(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	var req CreateRequest
	if !bindJSON(c, &req) {
		return
	}
	dto, err := h.svc.Create(c.Request.Context(), userID, req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, dto)
}

func (h *Handler) get(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	dto, err := h.svc.Get(c.Request.Context(), userID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) update(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	var req UpdateRequest
	if !bindJSON(c, &req) {
		return
	}
	dto, err := h.svc.Update(c.Request.Context(), userID, id, req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) delete(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	if err := h.svc.Delete(c.Request.Context(), userID, id); err != nil {
		response.Fail(c, err)
		return
	}
	response.OKNull(c)
}

func (h *Handler) test(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.svc.Test(c.Request.Context(), userID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

// parseID parses the {id} path parameter. Malformed IDs are reported as
// 40401: to clients the resource simply does not exist.
func parseID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("模型配置不存在"))
		return 0, false
	}
	return id, true
}

// currentUserID reads the authenticated user ID set by the auth middleware.
func currentUserID(c *gin.Context) (int64, bool) {
	v, ok := c.Get(middleware.ContextKeyUserID)
	if !ok {
		return 0, false
	}
	id, ok := v.(int64)
	if !ok || id <= 0 {
		return 0, false
	}
	return id, true
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		response.Fail(c, response.BadRequest("请求参数格式错误"))
		return false
	}
	return true
}
