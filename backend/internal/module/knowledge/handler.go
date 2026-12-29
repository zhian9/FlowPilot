package knowledge

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

// Handler exposes the knowledge base and document HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterRoutes mounts the knowledge routes on api (/api/v1).
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, auth gin.HandlerFunc) {
	kb := api.Group("/knowledge-bases", auth)
	kb.GET("", h.list)
	kb.POST("", h.create)
	kb.GET("/:id", h.get)
	kb.PATCH("/:id", h.update)
	kb.DELETE("/:id", h.delete)
	kb.POST("/:id/search", h.search)
	kb.GET("/:id/documents", h.listDocuments)
	kb.POST("/:id/documents", h.createDocumentFromFile)
	kb.POST("/:id/documents/text", h.createTextDocument)

	docs := api.Group("/documents", auth)
	docs.GET("/:id", h.getDocument)
	docs.DELETE("/:id", h.deleteDocument)
	docs.POST("/:id/reprocess", h.reprocessDocument)
}

func (h *Handler) list(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	items, err := h.svc.ListKnowledgeBases(c.Request.Context(), userID)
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
	var req CreateKBRequest
	if !bindJSON(c, &req) {
		return
	}
	dto, err := h.svc.CreateKnowledgeBase(c.Request.Context(), userID, req)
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
	id, ok := parseKBID(c)
	if !ok {
		return
	}
	dto, err := h.svc.GetKnowledgeBase(c.Request.Context(), userID, id)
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
	id, ok := parseKBID(c)
	if !ok {
		return
	}
	var req UpdateKBRequest
	if !bindJSON(c, &req) {
		return
	}
	dto, err := h.svc.UpdateKnowledgeBase(c.Request.Context(), userID, id, req)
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
	id, ok := parseKBID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteKnowledgeBase(c.Request.Context(), userID, id); err != nil {
		response.Fail(c, err)
		return
	}
	response.OKNull(c)
}

func (h *Handler) search(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	id, ok := parseKBID(c)
	if !ok {
		return
	}
	var req SearchRequest
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.Search(c.Request.Context(), userID, id, req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) listDocuments(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	kbID, ok := parseKBID(c)
	if !ok {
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
	result, err := h.svc.ListDocuments(c.Request.Context(), userID, kbID, c.Query("status"), page, pageSize)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) createDocumentFromFile(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	kbID, ok := parseKBID(c)
	if !ok {
		return
	}
	// Verify ownership before reading a potentially large upload.
	if _, err := h.svc.GetKnowledgeBase(c.Request.Context(), userID, kbID); err != nil {
		response.Fail(c, err)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxUploadBytes+1<<20)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			response.Fail(c, response.BadRequest("文件大小不能超过 20MB"))
			return
		}
		response.Fail(c, response.BadRequest("缺少上传文件 file"))
		return
	}
	if fileHeader.Size > MaxUploadBytes {
		response.Fail(c, response.BadRequest("文件大小不能超过 20MB"))
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		response.Fail(c, response.BadRequest("读取上传文件失败"))
		return
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, MaxUploadBytes+1))
	if err != nil {
		response.Fail(c, response.BadRequest("读取上传文件失败"))
		return
	}
	if len(data) > MaxUploadBytes {
		response.Fail(c, response.BadRequest("文件大小不能超过 20MB"))
		return
	}
	name := c.PostForm("name")
	dto, err := h.svc.CreateFileDocument(c.Request.Context(), userID, kbID, FileUpload{
		FileName: fileHeader.Filename,
		Name:     name,
		Data:     data,
	})
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, dto)
}

func (h *Handler) createTextDocument(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	kbID, ok := parseKBID(c)
	if !ok {
		return
	}
	var req TextDocumentRequest
	if !bindJSON(c, &req) {
		return
	}
	dto, err := h.svc.CreateTextDocument(c.Request.Context(), userID, kbID, req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, dto)
}

func (h *Handler) getDocument(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	docID, ok := parseDocumentID(c)
	if !ok {
		return
	}
	dto, err := h.svc.GetDocument(c.Request.Context(), userID, docID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) deleteDocument(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	docID, ok := parseDocumentID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteDocument(c.Request.Context(), userID, docID); err != nil {
		response.Fail(c, err)
		return
	}
	response.OKNull(c)
}

func (h *Handler) reprocessDocument(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	docID, ok := parseDocumentID(c)
	if !ok {
		return
	}
	dto, err := h.svc.ReprocessDocument(c.Request.Context(), userID, docID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Accepted(c, dto)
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

func parseKBID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("知识库不存在"))
		return 0, false
	}
	return id, true
}

func parseDocumentID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("文档不存在"))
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
