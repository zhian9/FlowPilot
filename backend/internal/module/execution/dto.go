package execution

import (
	"encoding/json"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/response"
)

// CreateRunRequest is the body of POST /workflows/{id}/runs.
type CreateRunRequest struct {
	Mode  string          `json:"mode"`
	Input json.RawMessage `json:"input"`
}

// RunCreatedDTO is the 202 body of POST /workflows/{id}/runs.
type RunCreatedDTO struct {
	ID         int64  `json:"id"`
	WorkflowID int64  `json:"workflowId"`
	RunMode    string `json:"runMode"`
	Status     string `json:"status"`
	CreatedAt  string `json:"createdAt"`
}

// RunSummaryDTO is the API representation of a run list item (OpenAPI
// RunSummary). workflowName is the workflow's current name (also available
// after soft delete).
type RunSummaryDTO struct {
	ID              int64   `json:"id"`
	WorkflowID      int64   `json:"workflowId"`
	WorkflowName    string  `json:"workflowName"`
	RunMode         string  `json:"runMode"`
	TriggerSource   string  `json:"triggerSource"`
	TriggeredBy     int64   `json:"triggeredBy"`
	Status          string  `json:"status"`
	ErrorCode       *string `json:"errorCode"`
	ErrorMessage    *string `json:"errorMessage"`
	CancelRequested bool    `json:"cancelRequested"`
	StartedAt       *string `json:"startedAt"`
	FinishedAt      *string `json:"finishedAt"`
	DurationMs      *int64  `json:"durationMs"`
	CreatedAt       string  `json:"createdAt"`
}

// NodeRunDTO is the API representation of a node run (OpenAPI NodeRun).
type NodeRunDTO struct {
	ID              int64           `json:"id"`
	NodeID          string          `json:"nodeId"`
	NodeType        string          `json:"nodeType"`
	NodeName        string          `json:"nodeName"`
	Status          string          `json:"status"`
	Attempt         int             `json:"attempt"`
	Input           json.RawMessage `json:"input"`
	Output          json.RawMessage `json:"output"`
	OutputTruncated bool            `json:"outputTruncated"`
	ErrorCode       *string         `json:"errorCode"`
	ErrorMessage    *string         `json:"errorMessage"`
	StartedAt       *string         `json:"startedAt"`
	FinishedAt      *string         `json:"finishedAt"`
	DurationMs      *int64          `json:"durationMs"`
}

// RunDetailDTO is the API representation of a run detail (OpenAPI RunDetail).
type RunDetailDTO struct {
	RunSummaryDTO
	WorkflowVersionID *int64          `json:"workflowVersionId"`
	Input             json.RawMessage `json:"input"`
	Output            json.RawMessage `json:"output"`
	NodeRuns          []NodeRunDTO    `json:"nodeRuns"`
}

// RunLogDTO is the API representation of a run log (OpenAPI RunLog).
type RunLogDTO struct {
	ID        int64           `json:"id"`
	RunID     int64           `json:"runId"`
	NodeRunID *int64          `json:"nodeRunId"`
	NodeID    string          `json:"nodeId"`
	Level     string          `json:"level"`
	Message   string          `json:"message"`
	Fields    json.RawMessage `json:"fields"`
	CreatedAt string          `json:"createdAt"`
}

// RunLogsResultDTO is the body of GET /runs/{id}/logs.
type RunLogsResultDTO struct {
	Items   []RunLogDTO `json:"items"`
	HasMore bool        `json:"hasMore"`
	LastID  int64       `json:"lastId"`
}

// RunPageDTO is the paginated run list.
type RunPageDTO struct {
	Items    []RunSummaryDTO `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
}

// CancelResultDTO is the body of POST /runs/{id}/cancel.
type CancelResultDTO struct {
	ID              int64  `json:"id"`
	Status          string `json:"status"`
	CancelRequested bool   `json:"cancelRequested"`
}

func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := response.FormatTime(*t)
	return &s
}

func toRunSummaryDTO(run *WorkflowRun, workflowName string) RunSummaryDTO {
	return RunSummaryDTO{
		ID:              run.ID,
		WorkflowID:      run.WorkflowID,
		WorkflowName:    workflowName,
		RunMode:         run.RunMode,
		TriggerSource:   run.TriggerSource,
		TriggeredBy:     run.TriggeredBy,
		Status:          run.Status,
		ErrorCode:       run.ErrorCode,
		ErrorMessage:    run.ErrorMessage,
		CancelRequested: run.CancelRequestedAt != nil,
		StartedAt:       formatTimePtr(run.StartedAt),
		FinishedAt:      formatTimePtr(run.FinishedAt),
		DurationMs:      run.DurationMs,
		CreatedAt:       response.FormatTime(run.CreatedAt),
	}
}

func toNodeRunDTO(nr *NodeRun) NodeRunDTO {
	var input, output json.RawMessage
	if len(nr.Input) > 0 {
		input = json.RawMessage(append([]byte(nil), nr.Input...))
	}
	if len(nr.Output) > 0 {
		output = json.RawMessage(append([]byte(nil), nr.Output...))
	}
	return NodeRunDTO{
		ID:              nr.ID,
		NodeID:          nr.NodeID,
		NodeType:        nr.NodeType,
		NodeName:        nr.NodeName,
		Status:          nr.Status,
		Attempt:         nr.Attempt,
		Input:           input,
		Output:          output,
		OutputTruncated: nr.OutputTruncated,
		ErrorCode:       nr.ErrorCode,
		ErrorMessage:    nr.ErrorMessage,
		StartedAt:       formatTimePtr(nr.StartedAt),
		FinishedAt:      formatTimePtr(nr.FinishedAt),
		DurationMs:      nr.DurationMs,
	}
}

func toRunDetailDTO(run *WorkflowRun, workflowName string, nodeRuns []NodeRun) RunDetailDTO {
	input := json.RawMessage(append([]byte(nil), run.Input...))
	var output json.RawMessage
	if len(run.Output) > 0 {
		output = json.RawMessage(append([]byte(nil), run.Output...))
	}
	nodes := make([]NodeRunDTO, 0, len(nodeRuns))
	for i := range nodeRuns {
		nodes = append(nodes, toNodeRunDTO(&nodeRuns[i]))
	}
	return RunDetailDTO{
		RunSummaryDTO:     toRunSummaryDTO(run, workflowName),
		WorkflowVersionID: run.WorkflowVersionID,
		Input:             input,
		Output:            output,
		NodeRuns:          nodes,
	}
}

func toRunLogDTO(log *RunLog) RunLogDTO {
	var fields json.RawMessage
	if len(log.Fields) > 0 {
		fields = json.RawMessage(append([]byte(nil), log.Fields...))
	}
	return RunLogDTO{
		ID:        log.ID,
		RunID:     log.RunID,
		NodeRunID: log.NodeRunID,
		NodeID:    log.NodeID,
		Level:     log.Level,
		Message:   log.Message,
		Fields:    fields,
		CreatedAt: response.FormatTime(log.CreatedAt),
	}
}

// ApprovalDTO is the API representation of an approval (OpenAPI Approval).
type ApprovalDTO struct {
	ID              int64   `json:"id"`
	RunID           int64   `json:"runId"`
	WorkflowID      int64   `json:"workflowId"`
	WorkflowName    string  `json:"workflowName"`
	NodeID          string  `json:"nodeId"`
	Title           string  `json:"title"`
	Description     string  `json:"description"`
	Status          string  `json:"status"`
	DecisionComment string  `json:"decisionComment"`
	DecidedAt       *string `json:"decidedAt"`
	CreatedAt       string  `json:"createdAt"`
}

// ApprovalPageDTO is the paginated approval list.
type ApprovalPageDTO struct {
	Items    []ApprovalDTO `json:"items"`
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
}

// ApprovalDecisionRequest is the body of POST /approvals/{id}/decision.
type ApprovalDecisionRequest struct {
	Decision string `json:"decision"`
	Comment  string `json:"comment"`
}

func toApprovalDTO(a *NodeApproval, workflowID int64, workflowName string) ApprovalDTO {
	return ApprovalDTO{
		ID:              a.ID,
		RunID:           a.RunID,
		WorkflowID:      workflowID,
		WorkflowName:    workflowName,
		NodeID:          a.NodeID,
		Title:           a.Title,
		Description:     a.Description,
		Status:          a.Status,
		DecisionComment: a.DecisionComment,
		DecidedAt:       formatTimePtr(a.DecidedAt),
		CreatedAt:       response.FormatTime(a.CreatedAt),
	}
}

// RunChecklistDTO is the body of GET /runs/{id}/checklist (OpenAPI RunChecklist).
type RunChecklistDTO struct {
	CheckedTaskIDs []string `json:"checkedTaskIds"`
}

// ChecklistToggleRequest is the body of PUT /runs/{id}/checklist/{taskId}.
// Checked is a pointer so a missing/null field is distinguishable from false.
type ChecklistToggleRequest struct {
	Checked *bool `json:"checked"`
}

// ChecklistToggleResultDTO is the body of PUT /runs/{id}/checklist/{taskId}.
type ChecklistToggleResultDTO struct {
	TaskID    string `json:"taskId"`
	Checked   bool   `json:"checked"`
	UpdatedAt string `json:"updatedAt"`
}
