package workflow

import (
	"encoding/json"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
)

// CreateRequest is the body of POST /workflows.
type CreateRequest struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Definition  json.RawMessage `json:"definition"`
}

// UpdateRequest is the body of PATCH /workflows/{id}.
type UpdateRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

// SaveDraftRequest is the body of PUT /workflows/{id}/draft.
type SaveDraftRequest struct {
	Definition json.RawMessage `json:"definition"`
	Revision   *int64          `json:"revision"`
}

// ValidateRequest is the body of POST /workflows/{id}/validate.
type ValidateRequest struct {
	Definition json.RawMessage `json:"definition"`
}

// PublishRequest is the optional body of POST /workflows/{id}/publish.
type PublishRequest struct {
	Changelog string `json:"changelog"`
}

// StartInputDTO is the API representation of a start input (OpenAPI StartInput).
type StartInputDTO struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Required    bool            `json:"required"`
	Default     json.RawMessage `json:"default,omitempty"`
	Description string          `json:"description"`
}

// WorkflowSummaryDTO is the API representation of a workflow list item
// (OpenAPI WorkflowSummary).
type WorkflowSummaryDTO struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	Status           string `json:"status"`
	PublishedVersion *int   `json:"publishedVersion"`
	DraftRevision    int64  `json:"draftRevision"`
	CreatedAt        string `json:"createdAt"`
	UpdatedAt        string `json:"updatedAt"`
}

// WorkflowDetailDTO is the API representation of a workflow detail (OpenAPI
// WorkflowDetail).
type WorkflowDetailDTO struct {
	WorkflowSummaryDTO
	InputSchema []StartInputDTO `json:"inputSchema"`
}

// WorkflowPageDTO is the paginated workflow list (OpenAPI WorkflowSummaryPage).
type WorkflowPageDTO struct {
	Items    []WorkflowSummaryDTO `json:"items"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
}

// WorkflowDraftDTO is the API representation of a draft (OpenAPI WorkflowDraft).
type WorkflowDraftDTO struct {
	Definition json.RawMessage `json:"definition"`
	Revision   int64           `json:"revision"`
	UpdatedAt  string          `json:"updatedAt"`
}

// ValidationResultDTO is the API representation of a validation result
// (OpenAPI ValidationResult).
type ValidationResultDTO struct {
	Valid  bool                         `json:"valid"`
	Errors []definition.ValidationError `json:"errors"`
}

// SaveDraftResultDTO is the body of PUT /workflows/{id}/draft (OpenAPI
// SaveDraftResult).
type SaveDraftResultDTO struct {
	Revision   int64               `json:"revision"`
	UpdatedAt  string              `json:"updatedAt"`
	Validation ValidationResultDTO `json:"validation"`
}

// PublishResultDTO is the body of POST /workflows/{id}/publish (OpenAPI
// PublishResult).
type PublishResultDTO struct {
	Version     int    `json:"version"`
	VersionID   int64  `json:"versionId"`
	PublishedAt string `json:"publishedAt"`
}

// VersionSummaryDTO is the API representation of a version summary (OpenAPI
// WorkflowVersionSummary).
type VersionSummaryDTO struct {
	ID        int64  `json:"id"`
	Version   int    `json:"version"`
	Changelog string `json:"changelog"`
	CreatedBy int64  `json:"createdBy"`
	CreatedAt string `json:"createdAt"`
}

// VersionDetailDTO is the API representation of a version detail (OpenAPI
// WorkflowVersionDetail).
type VersionDetailDTO struct {
	VersionSummaryDTO
	Definition json.RawMessage `json:"definition"`
}

// PublishedWorkflowDTO is the API representation of a published workflow
// (OpenAPI PublishedWorkflow). It only exposes inputs, never definitions.
type PublishedWorkflowDTO struct {
	ID               int64           `json:"id"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	OwnerNickname    string          `json:"ownerNickname"`
	PublishedVersion int             `json:"publishedVersion"`
	PublishedAt      string          `json:"publishedAt"`
	Inputs           []StartInputDTO `json:"inputs"`
}

// PublishedWorkflowPageDTO is the paginated published workflow list.
type PublishedWorkflowPageDTO struct {
	Items    []PublishedWorkflowDTO `json:"items"`
	Total    int64                  `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"pageSize"`
}
