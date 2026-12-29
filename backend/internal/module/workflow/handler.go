package workflow

import (
	"bytes"
	"encoding/json"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

// Handler exposes the workflow HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterRoutes mounts the workflow routes on api (/api/v1). auth is the
// authentication middleware applied to every route in this group.
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, auth gin.HandlerFunc) {
	g := api.Group("/workflows", auth)
	g.GET("", h.list)
	g.POST("", h.create)
	g.GET("/:id", h.get)
	g.PATCH("/:id", h.update)
	g.DELETE("/:id", h.delete)
	g.GET("/:id/draft", h.getDraft)
	g.PUT("/:id/draft", h.saveDraft)
	g.POST("/:id/validate", h.validate)
	g.POST("/:id/publish", h.publish)
	g.POST("/:id/offline", h.offline)
	g.GET("/:id/versions", h.listVersions)
	g.GET("/:id/versions/:version", h.getVersion)
	g.POST("/:id/duplicate", h.duplicate)

	pub := api.Group("/published-workflows", auth)
	pub.GET("", h.listPublished)
	pub.GET("/:id", h.getPublished)
}

func (h *Handler) listPublished(c *gin.Context) {
	page, ok := intQuery(c, "page", 1)
	if !ok {
		return
	}
	pageSize, ok := intQuery(c, "pageSize", defaultPageSize)
	if !ok {
		return
	}
	result, err := h.svc.ListPublished(c.Request.Context(), c.Query("keyword"), page, pageSize)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) getPublished(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("已发布工作流不存在"))
		return
	}
	dto, err := h.svc.GetPublished(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) list(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	page, ok := intQuery(c, "page", 1)
	if !ok {
		return
	}
	pageSize, ok := intQuery(c, "pageSize", defaultPageSize)
	if !ok {
		return
	}
	result, err := h.svc.List(c.Request.Context(), userID, c.Query("keyword"), c.Query("status"), page, pageSize)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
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

func (h *Handler) getDraft(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	dto, err := h.svc.GetDraft(c.Request.Context(), userID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) saveDraft(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	var req SaveDraftRequest
	if !bindJSON(c, &req) {
		return
	}
	if len(req.Definition) == 0 || definition.IsJSONNull(req.Definition) {
		response.Fail(c, response.BadRequest("缺少 definition"))
		return
	}
	if req.Revision == nil {
		response.Fail(c, response.BadRequest("缺少 revision"))
		return
	}
	dto, err := h.svc.SaveDraft(c.Request.Context(), userID, id, req.Definition, *req.Revision)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) validate(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	var req ValidateRequest
	if !bindJSON(c, &req) {
		return
	}
	if len(req.Definition) == 0 || definition.IsJSONNull(req.Definition) {
		response.Fail(c, response.BadRequest("缺少 definition"))
		return
	}
	result, err := h.svc.ValidateDefinition(c.Request.Context(), userID, id, req.Definition)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) publish(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	changelog := ""
	raw, err := c.GetRawData()
	if err != nil {
		response.Fail(c, response.BadRequest("请求参数格式错误"))
		return
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 {
		var req PublishRequest
		if err := json.Unmarshal(trimmed, &req); err != nil {
			response.Fail(c, response.BadRequest("请求参数格式错误"))
			return
		}
		changelog = req.Changelog
	}
	result, err := h.svc.Publish(c.Request.Context(), userID, id, changelog)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, result)
}

func (h *Handler) offline(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	dto, err := h.svc.Offline(c.Request.Context(), userID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) listVersions(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	items, err := h.svc.ListVersions(c.Request.Context(), userID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, items)
}

func (h *Handler) getVersion(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	version, err := strconv.Atoi(c.Param("version"))
	if err != nil || version <= 0 {
		response.Fail(c, response.NotFound("版本不存在"))
		return
	}
	dto, err := h.svc.GetVersion(c.Request.Context(), userID, id, version)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) duplicate(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}
	dto, err := h.svc.Duplicate(c.Request.Context(), userID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, dto)
}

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

func parseID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("工作流不存在"))
		return 0, false
	}
	return id, true
}

func intQuery(c *gin.Context, key string, def int) (int, bool) {
	raw := c.Query(key)
	if raw == "" {
		return def, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		response.Fail(c, response.BadRequest("分页参数必须为整数"))
		return 0, false
	}
	return v, true
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		response.Fail(c, response.BadRequest("请求参数格式错误"))
		return false
	}
	return true
}
