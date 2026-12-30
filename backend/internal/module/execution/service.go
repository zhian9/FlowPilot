package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/module/workflow"
	"github.com/zhian9/FlowPilot/backend/internal/response"
)

const (
	minPageSize     = 1
	maxPageSize     = 100
	defaultPageSize = 20
)

// Repository is the persistence surface used by Service.
type Repository interface {
	CreateRun(ctx context.Context, run *WorkflowRun) error
	CountActiveRuns(ctx context.Context, userID int64) (int64, error)
	CountRunsCreatedSince(ctx context.Context, userID int64, since time.Time) (int64, error)
	FindRun(ctx context.Context, id int64) (*WorkflowRun, error)
	ListRuns(ctx context.Context, f RunListFilter) ([]WorkflowRun, int64, error)
	ListNodeRuns(ctx context.Context, runID int64) ([]NodeRun, error)
	ListLogs(ctx context.Context, runID, afterID int64, limit int) ([]RunLog, bool, error)
	MarkCancelRequested(ctx context.Context, id int64, now time.Time) (bool, error)
	FindApprovalByID(ctx context.Context, id int64) (*NodeApproval, error)
	ListApprovals(ctx context.Context, f ApprovalListFilter) ([]NodeApproval, int64, error)
	UpdateApprovalDecision(ctx context.Context, id int64, decision, comment string, now time.Time) (bool, error)
	ListChecklistTaskIDs(ctx context.Context, runID int64) ([]string, error)
	UpsertChecklistItem(ctx context.Context, item *RunChecklistItem) error
	DeleteChecklistItem(ctx context.Context, runID int64, taskID string) error
}

// WorkflowProvider is the subset of module/workflow used by run creation and
// visibility checks.
type WorkflowProvider interface {
	RunSource(ctx context.Context, workflowID int64) (*workflow.RunSource, error)
	ValidateForRun(ctx context.Context, userID int64, defBytes []byte) ([]definition.ValidationError, error)
	OwnedWorkflowIDs(ctx context.Context, userID int64) ([]int64, error)
	IsWorkflowOwner(ctx context.Context, userID, workflowID int64) (bool, error)
	WorkflowNames(ctx context.Context, ids []int64) (map[int64]string, error)
}

// RunQueue enqueues runs and publishes cancel control messages.
type RunQueue interface {
	EnqueueRun(ctx context.Context, runID int64) error
	PublishCancel(ctx context.Context, runID int64) error
}

// Limits configures run rate limits.
type Limits struct {
	MaxConcurrentRuns int
	DailyRuns         int
}

// Service implements run business rules.
type Service struct {
	repo      Repository
	workflows WorkflowProvider
	queue     RunQueue
	limits    Limits
	now       func() time.Time
}

// NewService creates a Service.
func NewService(repo Repository, workflows WorkflowProvider, queue RunQueue, limits Limits) *Service {
	if limits.MaxConcurrentRuns <= 0 {
		limits.MaxConcurrentRuns = 2
	}
	if limits.DailyRuns <= 0 {
		limits.DailyRuns = 200
	}
	return &Service{repo: repo, workflows: workflows, queue: queue, limits: limits, now: time.Now}
}

type validationErrorData struct {
	Errors []definition.ValidationError `json:"errors"`
}

func invalidDefinitionError(errs []definition.ValidationError) error {
	if errs == nil {
		errs = []definition.ValidationError{}
	}
	return &response.AppError{
		HTTPStatus: http.StatusBadRequest,
		Code:       response.CodeWorkflowInvalid,
		Message:    "工作流定义校验未通过",
		Details:    validationErrorData{Errors: errs},
	}
}

// IsTerminalRunStatus reports whether status is a terminal run status.
func IsTerminalRunStatus(status string) bool {
	switch status {
	case "succeeded", "failed", "canceled", "timed_out":
		return true
	default:
		return false
	}
}

func validRunStatus(status string) bool {
	switch status {
	case "pending", "running", "succeeded", "failed", "canceled", "timed_out":
		return true
	default:
		return false
	}
}

// CreateRun validates permissions/input, enforces rate limits, persists a
// pending run with its definition snapshot and enqueues it.
func (s *Service) CreateRun(ctx context.Context, userID, workflowID int64, mode string, rawInput json.RawMessage, clientHeader string) (RunCreatedDTO, error) {
	if mode != "debug" && mode != "published" {
		return RunCreatedDTO{}, response.BadRequest("mode 必须为 debug 或 published")
	}
	input, err := decodeRunInput(rawInput)
	if err != nil {
		return RunCreatedDTO{}, err
	}

	src, err := s.workflows.RunSource(ctx, workflowID)
	if err != nil {
		return RunCreatedDTO{}, err
	}

	var (
		defBytes      []byte
		runMode       string
		triggerSource string
		versionID     *int64
	)
	switch mode {
	case "debug":
		if src.OwnerID != userID {
			return RunCreatedDTO{}, response.NotFound("工作流不存在")
		}
		defBytes = src.DraftDefinition
		runMode = "debug"
		triggerSource = "web_debug"
		// Debug runs execute the current draft and require full validation.
		valErrs, verr := s.workflows.ValidateForRun(ctx, userID, defBytes)
		if verr != nil {
			return RunCreatedDTO{}, verr
		}
		if len(valErrs) > 0 {
			return RunCreatedDTO{}, invalidDefinitionError(valErrs)
		}
	case "published":
		if src.Status != workflow.StatusPublished || len(src.PublishedDefinition) == 0 || src.PublishedVersionID == nil {
			return RunCreatedDTO{}, response.NotFound("工作流不存在或未发布")
		}
		defBytes = src.PublishedDefinition
		runMode = "published"
		if clientHeader == "miniprogram" {
			triggerSource = "miniprogram"
		} else {
			triggerSource = "web_published"
		}
		versionID = src.PublishedVersionID
	}

	def, parseErrs := definition.Parse(defBytes)
	if len(parseErrs) > 0 {
		return RunCreatedDTO{}, invalidDefinitionError(parseErrs)
	}
	inputs := def.StartInputs()
	if len(inputs) == 0 {
		return RunCreatedDTO{}, fmt.Errorf("workflow %d has no valid start inputs", workflowID)
	}
	normalized, err := validateRunInput(input, inputs)
	if err != nil {
		return RunCreatedDTO{}, err
	}

	now := s.now().UTC()
	active, err := s.repo.CountActiveRuns(ctx, userID)
	if err != nil {
		return RunCreatedDTO{}, err
	}
	if active >= int64(s.limits.MaxConcurrentRuns) {
		return RunCreatedDTO{}, response.NewAppError(http.StatusTooManyRequests, response.CodeRateLimited, "同时运行的运行数已达上限，请稍后再试")
	}
	daily, err := s.repo.CountRunsCreatedSince(ctx, userID, startOfUTCDay(now))
	if err != nil {
		return RunCreatedDTO{}, err
	}
	if daily >= int64(s.limits.DailyRuns) {
		return RunCreatedDTO{}, response.NewAppError(http.StatusTooManyRequests, response.CodeRateLimited, "今日创建运行数已达上限")
	}

	normalizedBytes, err := json.Marshal(normalized)
	if err != nil {
		return RunCreatedDTO{}, fmt.Errorf("marshal normalized run input: %w", err)
	}
	run := &WorkflowRun{
		WorkflowID:         src.WorkflowID,
		WorkflowVersionID:  versionID,
		RunMode:            runMode,
		TriggerSource:      triggerSource,
		TriggeredBy:        userID,
		DefinitionSnapshot: JSONBlob(append([]byte(nil), defBytes...)),
		Status:             "pending",
		Input:              JSONBlob(normalizedBytes),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.repo.CreateRun(ctx, run); err != nil {
		return RunCreatedDTO{}, err
	}
	if s.queue != nil {
		if err := s.queue.EnqueueRun(ctx, run.ID); err != nil {
			// The run stays pending; the orphan scanner re-enqueues it.
			slog.WarnContext(ctx, "enqueue run failed", "runId", run.ID, "err", err)
		}
	}
	return RunCreatedDTO{
		ID:         run.ID,
		WorkflowID: run.WorkflowID,
		RunMode:    run.RunMode,
		Status:     run.Status,
		CreatedAt:  response.FormatTime(run.CreatedAt),
	}, nil
}

func decodeRunInput(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 || definition.IsJSONNull(raw) {
		return nil, response.BadRequest("input 必须为对象")
	}
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil || input == nil {
		return nil, response.BadRequest("input 必须为对象")
	}
	return input, nil
}

func startOfUTCDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

func validateRunInput(input map[string]any, inputs []definition.StartInput) (map[string]any, error) {
	out := make(map[string]any, len(inputs))
	for _, in := range inputs {
		value, exists := input[in.Name]
		if !exists || value == nil {
			if in.Required {
				return nil, response.BadRequest(fmt.Sprintf("缺少必填输入：%s", in.Name))
			}
			if in.HasNonNullDefault() {
				var defVal any
				if err := json.Unmarshal(in.Default, &defVal); err != nil {
					return nil, fmt.Errorf("decode default for input %s: %w", in.Name, err)
				}
				out[in.Name] = defVal
			} else {
				out[in.Name] = nil
			}
			continue
		}
		if !matchesInputType(value, in.Type) {
			return nil, response.BadRequest(fmt.Sprintf("输入 %s 类型应为 %s", in.Name, in.Type))
		}
		out[in.Name] = value
	}
	return out, nil
}

func matchesInputType(value any, typ string) bool {
	switch typ {
	case definition.InputTypeString:
		_, ok := value.(string)
		return ok
	case definition.InputTypeNumber:
		switch value.(type) {
		case float64, float32, json.Number, int, int32, int64:
			return true
		default:
			return false
		}
	case definition.InputTypeBoolean:
		_, ok := value.(bool)
		return ok
	case definition.InputTypeObject:
		_, ok := value.(map[string]any)
		return ok
	case definition.InputTypeArray:
		_, ok := value.([]any)
		return ok
	default:
		return false
	}
}

func (s *Service) canViewRun(ctx context.Context, userID int64, run *WorkflowRun) (bool, error) {
	if run.TriggeredBy == userID {
		return true, nil
	}
	return s.workflows.IsWorkflowOwner(ctx, userID, run.WorkflowID)
}

func (s *Service) loadVisibleRun(ctx context.Context, userID, runID int64) (*WorkflowRun, error) {
	run, err := s.repo.FindRun(ctx, runID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, response.NotFound("运行不存在")
		}
		return nil, err
	}
	visible, err := s.canViewRun(ctx, userID, run)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, response.NotFound("运行不存在")
	}
	return run, nil
}

// CanViewRun reports whether userID may view the run (false when missing).
func (s *Service) CanViewRun(ctx context.Context, userID, runID int64) (bool, error) {
	run, err := s.repo.FindRun(ctx, runID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return s.canViewRun(ctx, userID, run)
}

// ListRuns returns the visible runs (workflow owner sees all runs of their
// workflows; other users only see runs they triggered).
func (s *Service) ListRuns(ctx context.Context, userID int64, workflowID int64, status, scope string, page, pageSize int) (RunPageDTO, error) {
	if workflowID < 0 {
		return RunPageDTO{}, response.BadRequest("workflowId 必须为正整数")
	}
	if status != "" && !validRunStatus(status) {
		return RunPageDTO{}, response.BadRequest("status 不合法")
	}
	if scope != "" && scope != "all" && scope != "mine" {
		return RunPageDTO{}, response.BadRequest("scope 必须为 all 或 mine")
	}
	if page < 1 {
		return RunPageDTO{}, response.BadRequest("page 必须大于等于 1")
	}
	if pageSize < minPageSize || pageSize > maxPageSize {
		return RunPageDTO{}, response.BadRequest("pageSize 取值范围为 1～100")
	}

	filter := RunListFilter{
		UserID:     userID,
		MineOnly:   scope == "mine",
		WorkflowID: workflowID,
		Status:     status,
		Page:       page,
		PageSize:   pageSize,
	}
	if !filter.MineOnly {
		owned, err := s.workflows.OwnedWorkflowIDs(ctx, userID)
		if err != nil {
			return RunPageDTO{}, err
		}
		filter.OwnedWorkflowIDs = owned
	}
	rows, total, err := s.repo.ListRuns(ctx, filter)
	if err != nil {
		return RunPageDTO{}, err
	}
	ids := make([]int64, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].WorkflowID)
	}
	names, err := s.workflows.WorkflowNames(ctx, ids)
	if err != nil {
		return RunPageDTO{}, err
	}
	items := make([]RunSummaryDTO, 0, len(rows))
	for i := range rows {
		items = append(items, toRunSummaryDTO(&rows[i], names[rows[i].WorkflowID]))
	}
	return RunPageDTO{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// GetRun returns the run detail including node runs.
func (s *Service) GetRun(ctx context.Context, userID, runID int64) (RunDetailDTO, error) {
	run, err := s.loadVisibleRun(ctx, userID, runID)
	if err != nil {
		return RunDetailDTO{}, err
	}
	nodeRuns, err := s.repo.ListNodeRuns(ctx, run.ID)
	if err != nil {
		return RunDetailDTO{}, err
	}
	names, err := s.workflows.WorkflowNames(ctx, []int64{run.WorkflowID})
	if err != nil {
		return RunDetailDTO{}, err
	}
	return toRunDetailDTO(run, names[run.WorkflowID], nodeRuns), nil
}

// ListLogs returns incremental logs (id > afterID) for a visible run.
func (s *Service) ListLogs(ctx context.Context, userID, runID, afterID int64, limit int) (RunLogsResultDTO, error) {
	if afterID < 0 {
		return RunLogsResultDTO{}, response.BadRequest("afterId 不能为负数")
	}
	if limit < 1 || limit > 500 {
		return RunLogsResultDTO{}, response.BadRequest("limit 取值范围为 1～500")
	}
	if _, err := s.loadVisibleRun(ctx, userID, runID); err != nil {
		return RunLogsResultDTO{}, err
	}
	rows, hasMore, err := s.repo.ListLogs(ctx, runID, afterID, limit)
	if err != nil {
		return RunLogsResultDTO{}, err
	}
	items := make([]RunLogDTO, 0, len(rows))
	lastID := afterID
	for i := range rows {
		items = append(items, toRunLogDTO(&rows[i]))
		lastID = rows[i].ID
	}
	return RunLogsResultDTO{Items: items, HasMore: hasMore, LastID: lastID}, nil
}

func terminalRunError() error {
	return response.Conflict("运行已结束，无法取消")
}

// CancelRun records a cancellation request for a pending/running run owned by
// the triggering user and publishes the control message.
func (s *Service) CancelRun(ctx context.Context, userID, runID int64) (CancelResultDTO, error) {
	run, err := s.repo.FindRun(ctx, runID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return CancelResultDTO{}, response.NotFound("运行不存在")
		}
		return CancelResultDTO{}, err
	}
	// Only the user who triggered the run may cancel it.
	if run.TriggeredBy != userID {
		return CancelResultDTO{}, response.NotFound("运行不存在")
	}
	if IsTerminalRunStatus(run.Status) {
		return CancelResultDTO{}, terminalRunError()
	}

	now := s.now().UTC()
	if _, err := s.repo.MarkCancelRequested(ctx, runID, now); err != nil {
		return CancelResultDTO{}, err
	}
	reloaded, err := s.repo.FindRun(ctx, runID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return CancelResultDTO{}, response.NotFound("运行不存在")
		}
		return CancelResultDTO{}, err
	}
	if IsTerminalRunStatus(reloaded.Status) {
		return CancelResultDTO{}, terminalRunError()
	}
	if s.queue != nil {
		if err := s.queue.PublishCancel(ctx, runID); err != nil {
			// The DB flag is the source of truth; the scheduler checks it on
			// every state change, so publish failures are non-fatal.
			slog.WarnContext(ctx, "publish run cancel failed", "runId", runID, "err", err)
		}
	}
	return CancelResultDTO{
		ID:              reloaded.ID,
		Status:          reloaded.Status,
		CancelRequested: true,
	}, nil
}

const maxApprovalCommentRunes = 500

// ListApprovals returns approvals where the current user is the approver.
// status defaults to pending; "all" returns every status.
func (s *Service) ListApprovals(ctx context.Context, userID int64, status string, runID int64, page, pageSize int) (ApprovalPageDTO, error) {
	if status == "" {
		status = "pending"
	}
	if status != "pending" && status != "all" {
		return ApprovalPageDTO{}, response.BadRequest("status 必须为 pending 或 all")
	}
	if runID < 0 {
		return ApprovalPageDTO{}, response.BadRequest("runId 必须为正整数")
	}
	if page < 1 {
		return ApprovalPageDTO{}, response.BadRequest("page 必须大于等于 1")
	}
	if pageSize < minPageSize || pageSize > maxPageSize {
		return ApprovalPageDTO{}, response.BadRequest("pageSize 取值范围为 1～100")
	}
	filterStatus := ""
	if status == "pending" {
		filterStatus = ApprovalStatusPending
	}
	rows, total, err := s.repo.ListApprovals(ctx, ApprovalListFilter{
		ApproverUserID: userID,
		Status:         filterStatus,
		RunID:          runID,
		Page:           page,
		PageSize:       pageSize,
	})
	if err != nil {
		return ApprovalPageDTO{}, err
	}
	runWorkflow := make(map[int64]int64, len(rows))
	workflowIDs := make([]int64, 0)
	seenWorkflows := make(map[int64]struct{})
	for i := range rows {
		runID := rows[i].RunID
		if _, ok := runWorkflow[runID]; ok {
			continue
		}
		run, err := s.repo.FindRun(ctx, runID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				runWorkflow[runID] = 0
				continue
			}
			return ApprovalPageDTO{}, err
		}
		runWorkflow[runID] = run.WorkflowID
		if _, seen := seenWorkflows[run.WorkflowID]; !seen {
			seenWorkflows[run.WorkflowID] = struct{}{}
			workflowIDs = append(workflowIDs, run.WorkflowID)
		}
	}
	names, err := s.workflows.WorkflowNames(ctx, workflowIDs)
	if err != nil {
		return ApprovalPageDTO{}, err
	}
	items := make([]ApprovalDTO, 0, len(rows))
	for i := range rows {
		wfID := runWorkflow[rows[i].RunID]
		items = append(items, toApprovalDTO(&rows[i], wfID, names[wfID]))
	}
	return ApprovalPageDTO{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// DecideApproval records the approver's decision for a pending approval.
func (s *Service) DecideApproval(ctx context.Context, userID, approvalID int64, decision, comment string) (ApprovalDTO, error) {
	if decision != ApprovalStatusApproved && decision != ApprovalStatusRejected {
		return ApprovalDTO{}, response.BadRequest("decision 必须为 approved 或 rejected")
	}
	if utf8.RuneCountInString(comment) > maxApprovalCommentRunes {
		return ApprovalDTO{}, response.BadRequest("comment 长度不能超过 500 个字符")
	}
	if approvalID <= 0 {
		return ApprovalDTO{}, response.NotFound("审批不存在")
	}
	approval, err := s.repo.FindApprovalByID(ctx, approvalID)
	if err != nil {
		if errors.Is(err, ErrApprovalNotFound) || errors.Is(err, ErrNotFound) {
			return ApprovalDTO{}, response.NotFound("审批不存在")
		}
		return ApprovalDTO{}, err
	}
	if approval.ApproverUserID != userID {
		return ApprovalDTO{}, response.NotFound("审批不存在")
	}
	if approval.Status != ApprovalStatusPending {
		return ApprovalDTO{}, response.Conflict("审批已处理")
	}
	run, err := s.repo.FindRun(ctx, approval.RunID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ApprovalDTO{}, response.Conflict("运行已结束，无法审批")
		}
		return ApprovalDTO{}, err
	}
	if run.Status != "pending" && run.Status != "running" {
		return ApprovalDTO{}, response.Conflict("运行已结束，无法审批")
	}
	now := s.now().UTC()
	updated, err := s.repo.UpdateApprovalDecision(ctx, approvalID, decision, comment, now)
	if err != nil {
		return ApprovalDTO{}, err
	}
	if !updated {
		return ApprovalDTO{}, response.Conflict("审批已处理")
	}
	reloaded, err := s.repo.FindApprovalByID(ctx, approvalID)
	if err != nil {
		return ApprovalDTO{}, err
	}
	names, err := s.workflows.WorkflowNames(ctx, []int64{run.WorkflowID})
	if err != nil {
		return ApprovalDTO{}, err
	}
	return toApprovalDTO(reloaded, run.WorkflowID, names[run.WorkflowID]), nil
}

var checklistTaskIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

const (
	maxChecklistTasks  = 200
	maxChecklistTitle  = 200
	maxChecklistDate   = 64
	maxChecklistDetail = 1000
)

func isJSONNullBytes(raw []byte) bool {
	return strings.TrimSpace(string(raw)) == "null"
}

// parseRunChecklistTasks validates run.output.tasks (workflow-engine.md 7.6)
// and returns the set of valid task IDs.
func parseRunChecklistTasks(output []byte) (map[string]struct{}, error) {
	if strings.TrimSpace(string(output)) == "" {
		return nil, errors.New("运行输出为空")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(output, &root); err != nil || root == nil {
		return nil, errors.New("运行输出不是合法 JSON 对象")
	}
	rawTasks, ok := root["tasks"]
	if !ok {
		return nil, errors.New("运行输出不包含 tasks")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawTasks, &items); err != nil || items == nil {
		return nil, errors.New("tasks 必须是数组")
	}
	if len(items) > maxChecklistTasks {
		return nil, fmt.Errorf("tasks 数量不能超过 %d", maxChecklistTasks)
	}
	ids := make(map[string]struct{}, len(items))
	for i, item := range items {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(item, &obj); err != nil || obj == nil {
			return nil, fmt.Errorf("tasks[%d] 必须是对象", i)
		}
		id, err := decodeChecklistTaskString(obj, "id")
		if err != nil {
			return nil, fmt.Errorf("tasks[%d].id %w", i, err)
		}
		if !checklistTaskIDPattern.MatchString(id) {
			return nil, fmt.Errorf("tasks[%d].id 不符合 ^[A-Za-z0-9_.:-]{1,64}$", i)
		}
		if _, dup := ids[id]; dup {
			return nil, fmt.Errorf("tasks[%d].id 重复：%s", i, id)
		}
		title, err := decodeChecklistTaskString(obj, "title")
		if err != nil {
			return nil, fmt.Errorf("tasks[%d].title %w", i, err)
		}
		if n := utf8.RuneCountInString(title); n < 1 || n > maxChecklistTitle {
			return nil, fmt.Errorf("tasks[%d].title 长度需为 1～%d 个字符", i, maxChecklistTitle)
		}
		if raw, ok := obj["date"]; ok {
			date, err := decodeChecklistTaskRawString(raw, "date")
			if err != nil {
				return nil, fmt.Errorf("tasks[%d].date %w", i, err)
			}
			if utf8.RuneCountInString(date) > maxChecklistDate {
				return nil, fmt.Errorf("tasks[%d].date 长度不能超过 %d 个字符", i, maxChecklistDate)
			}
		}
		if raw, ok := obj["detail"]; ok {
			detail, err := decodeChecklistTaskRawString(raw, "detail")
			if err != nil {
				return nil, fmt.Errorf("tasks[%d].detail %w", i, err)
			}
			if utf8.RuneCountInString(detail) > maxChecklistDetail {
				return nil, fmt.Errorf("tasks[%d].detail 长度不能超过 %d 个字符", i, maxChecklistDetail)
			}
		}
		ids[id] = struct{}{}
	}
	return ids, nil
}

func decodeChecklistTaskString(obj map[string]json.RawMessage, field string) (string, error) {
	raw, ok := obj[field]
	if !ok {
		return "", fmt.Errorf("缺少必填字段 %s", field)
	}
	return decodeChecklistTaskRawString(raw, field)
}

func decodeChecklistTaskRawString(raw json.RawMessage, field string) (string, error) {
	if isJSONNullBytes(raw) {
		return "", fmt.Errorf("%s 必须是字符串", field)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("%s 必须是字符串", field)
	}
	return s, nil
}

// GetChecklist returns the checked task IDs of a run visible to userID.
func (s *Service) GetChecklist(ctx context.Context, userID, runID int64) (RunChecklistDTO, error) {
	if _, err := s.loadVisibleRun(ctx, userID, runID); err != nil {
		return RunChecklistDTO{}, err
	}
	ids, err := s.repo.ListChecklistTaskIDs(ctx, runID)
	if err != nil {
		return RunChecklistDTO{}, err
	}
	if ids == nil {
		ids = []string{}
	}
	return RunChecklistDTO{CheckedTaskIDs: ids}, nil
}

// ToggleChecklistItem checks or unchecks a task in a run's task list. Only the
// user who triggered the run may modify its checklist.
func (s *Service) ToggleChecklistItem(ctx context.Context, userID, runID int64, taskID string, checked bool) (ChecklistToggleResultDTO, error) {
	run, err := s.repo.FindRun(ctx, runID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ChecklistToggleResultDTO{}, response.NotFound("运行不存在")
		}
		return ChecklistToggleResultDTO{}, err
	}
	if run.TriggeredBy != userID {
		return ChecklistToggleResultDTO{}, response.NotFound("运行不存在")
	}
	if !checklistTaskIDPattern.MatchString(taskID) {
		return ChecklistToggleResultDTO{}, response.BadRequest("taskId 格式不合法")
	}
	taskIDs, err := parseRunChecklistTasks(run.Output)
	if err != nil {
		return ChecklistToggleResultDTO{}, response.BadRequest("运行输出不包含合法的任务清单：" + err.Error())
	}
	if _, ok := taskIDs[taskID]; !ok {
		return ChecklistToggleResultDTO{}, response.BadRequest("taskId 不存在于运行输出的任务清单中")
	}
	now := s.now().UTC()
	if checked {
		item := &RunChecklistItem{
			RunID:     runID,
			TaskID:    taskID,
			CheckedAt: now,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.repo.UpsertChecklistItem(ctx, item); err != nil {
			return ChecklistToggleResultDTO{}, err
		}
	} else {
		if err := s.repo.DeleteChecklistItem(ctx, runID, taskID); err != nil {
			return ChecklistToggleResultDTO{}, err
		}
	}
	return ChecklistToggleResultDTO{
		TaskID:    taskID,
		Checked:   checked,
		UpdatedAt: response.FormatTime(now),
	}, nil
}
