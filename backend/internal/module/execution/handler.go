package execution

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	goredis "github.com/redis/go-redis/v9"

	"github.com/zhian9/FlowPilot/backend/internal/response"
	"github.com/zhian9/FlowPilot/backend/internal/server/middleware"
)

const (
	defaultLogLimit     = 200
	defaultSSEHeartbeat = 15 * time.Second
)

// Handler exposes the run HTTP endpoints (REST + SSE).
type Handler struct {
	svc       *Service
	rdb       *goredis.Client
	heartbeat time.Duration
}

// NewHandler creates a Handler. rdb is used for SSE Pub/Sub subscriptions.
func NewHandler(svc *Service, rdb *goredis.Client) *Handler {
	return &Handler{svc: svc, rdb: rdb, heartbeat: defaultSSEHeartbeat}
}

// RegisterRoutes mounts the run routes on api (/api/v1).
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, auth gin.HandlerFunc) {
	workflows := api.Group("/workflows", auth)
	workflows.POST("/:id/runs", h.createRun)

	runs := api.Group("/runs", auth)
	runs.GET("", h.listRuns)
	runs.GET("/:id", h.getRun)
	runs.GET("/:id/logs", h.listLogs)
	runs.GET("/:id/events", h.events)
	runs.POST("/:id/cancel", h.cancel)
	runs.GET("/:id/checklist", h.getChecklist)
	runs.PUT("/:id/checklist/:taskId", h.toggleChecklistItem)

	approvals := api.Group("/approvals", auth)
	approvals.GET("", h.listApprovals)
	approvals.POST("/:id/decision", h.decideApproval)
}

func (h *Handler) createRun(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	workflowID, ok := parseWorkflowID(c)
	if !ok {
		return
	}
	var req CreateRunRequest
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.CreateRun(c.Request.Context(), userID, workflowID, req.Mode, req.Input, c.GetHeader("X-Client"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Accepted(c, result)
}

func (h *Handler) listRuns(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	var workflowID int64
	if raw := c.Query("workflowId"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			response.Fail(c, response.BadRequest("workflowId 必须为正整数"))
			return
		}
		workflowID = v
	}
	page, ok := intQuery(c, "page", 1)
	if !ok {
		return
	}
	pageSize, ok := intQuery(c, "pageSize", defaultPageSize)
	if !ok {
		return
	}
	result, err := h.svc.ListRuns(c.Request.Context(), userID, workflowID, c.Query("status"), c.Query("scope"), page, pageSize)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) getRun(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	runID, ok := parseRunID(c)
	if !ok {
		return
	}
	dto, err := h.svc.GetRun(c.Request.Context(), userID, runID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, dto)
}

func (h *Handler) listLogs(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	runID, ok := parseRunID(c)
	if !ok {
		return
	}
	var afterID int64
	if raw := c.Query("afterId"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			response.Fail(c, response.BadRequest("afterId 必须为非负整数"))
			return
		}
		afterID = v
	}
	limit := defaultLogLimit
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			response.Fail(c, response.BadRequest("limit 必须为整数"))
			return
		}
		limit = v
	}
	result, err := h.svc.ListLogs(c.Request.Context(), userID, runID, afterID, limit)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) cancel(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	runID, ok := parseRunID(c)
	if !ok {
		return
	}
	result, err := h.svc.CancelRun(c.Request.Context(), userID, runID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) getChecklist(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	runID, ok := parseRunID(c)
	if !ok {
		return
	}
	result, err := h.svc.GetChecklist(c.Request.Context(), userID, runID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) toggleChecklistItem(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	runID, ok := parseRunID(c)
	if !ok {
		return
	}
	var req ChecklistToggleRequest
	if !bindJSON(c, &req) {
		return
	}
	if req.Checked == nil {
		response.Fail(c, response.BadRequest("checked 必须为布尔值"))
		return
	}
	taskID := c.Param("taskId")
	if taskID == "" {
		response.Fail(c, response.BadRequest("taskId 不能为空"))
		return
	}
	result, err := h.svc.ToggleChecklistItem(c.Request.Context(), userID, runID, taskID, *req.Checked)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) listApprovals(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	var runID int64
	if raw := c.Query("runId"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			response.Fail(c, response.BadRequest("runId 必须为正整数"))
			return
		}
		runID = v
	}
	page, ok := intQuery(c, "page", 1)
	if !ok {
		return
	}
	pageSize, ok := intQuery(c, "pageSize", defaultPageSize)
	if !ok {
		return
	}
	result, err := h.svc.ListApprovals(c.Request.Context(), userID, c.Query("status"), runID, page, pageSize)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) decideApproval(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	approvalID, ok := parseApprovalID(c)
	if !ok {
		return
	}
	var req ApprovalDecisionRequest
	if !bindJSON(c, &req) {
		return
	}
	result, err := h.svc.DecideApproval(c.Request.Context(), userID, approvalID, req.Decision, req.Comment)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, result)
}

// events implements GET /runs/{id}/events (SSE). It subscribes before reading
// the snapshot so incremental events are not missed, sends run.snapshot, then
// forwards events until run.finished or client disconnect.
func (h *Handler) events(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		response.Fail(c, response.Unauthorized("未登录"))
		return
	}
	runID, ok := parseRunID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	visible, err := h.svc.CanViewRun(ctx, userID, runID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	if !visible {
		response.Fail(c, response.NotFound("运行不存在"))
		return
	}
	if h.rdb == nil {
		response.Fail(c, response.DependencyUnavailable("实时事件服务不可用"))
		return
	}

	pubsub := h.rdb.Subscribe(ctx, RunEventsChannel(runID))
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		response.Fail(c, response.DependencyUnavailable("实时事件订阅失败"))
		return
	}
	defer func() { _ = pubsub.Close() }()

	detail, err := h.svc.GetRun(ctx, userID, runID)
	if err != nil {
		response.Fail(c, err)
		return
	}

	header := c.Writer.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	if err := writeSSEEvent(c.Writer, 0, EventRunSnapshot, detail); err != nil {
		return
	}
	c.Writer.Flush()
	if IsTerminalRunStatus(detail.Status) {
		return
	}

	messages := pubsub.Channel()
	heartbeat := h.heartbeat
	if heartbeat <= 0 {
		heartbeat = defaultSSEHeartbeat
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := io.WriteString(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case msg, ok := <-messages:
			if !ok {
				return
			}
			var env EventEnvelope
			if err := json.Unmarshal([]byte(msg.Payload), &env); err != nil {
				continue
			}
			if err := writeRawSSE(c.Writer, env.ID, env.Event, env.Data); err != nil {
				return
			}
			c.Writer.Flush()
			if env.Event == EventRunFinished {
				return
			}
		}
	}
}

func writeSSEEvent(w io.Writer, id int64, event string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return writeRawSSE(w, id, event, raw)
}

func writeRawSSE(w io.Writer, id int64, event string, data json.RawMessage) error {
	_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", id, event, data)
	return err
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

func parseWorkflowID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("工作流不存在"))
		return 0, false
	}
	return id, true
}

func parseRunID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("运行不存在"))
		return 0, false
	}
	return id, true
}

func parseApprovalID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, response.NotFound("审批不存在"))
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
