package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/engine/validator"
	"github.com/flowpilot/flowpilot/backend/internal/response"
)

const (
	maxNameRunes        = 100
	maxDescriptionRunes = 500
	maxChangelogRunes   = 500
	maxKeywordRunes     = 100
	minPageSize         = 1
	maxPageSize         = 100
	defaultPageSize     = 20
	duplicateNameSuffix = " 副本"
)

// Repository is the persistence surface used by Service.
type Repository interface {
	Create(ctx context.Context, wf *Workflow) error
	FindOwned(ctx context.Context, userID, id int64) (*Workflow, error)
	List(ctx context.Context, f ListFilter) ([]Workflow, int64, error)
	UpdateMeta(ctx context.Context, userID, id int64, updates map[string]any) error
	SaveDraft(ctx context.Context, userID, id, expectedRevision int64, def JSONBlob, now time.Time) (int64, error)
	Delete(ctx context.Context, userID, id int64, now time.Time) error
	VersionNumbers(ctx context.Context, ids []int64) (map[int64]int, error)
	ListVersions(ctx context.Context, workflowID int64) ([]WorkflowVersion, error)
	FindVersion(ctx context.Context, workflowID int64, version int) (*WorkflowVersion, error)
	Publish(ctx context.Context, workflowID, userID int64, def JSONBlob, changelog string, now time.Time) (int, int64, time.Time, error)
	FindByIDAny(ctx context.Context, id int64) (*Workflow, error)
	FindVersionByID(ctx context.Context, id int64) (*WorkflowVersion, error)
	OwnedWorkflowIDs(ctx context.Context, userID int64) ([]int64, error)
	IsOwnerIncludingDeleted(ctx context.Context, userID, workflowID int64) (bool, error)
	NamesIncludingDeleted(ctx context.Context, ids []int64) (map[int64]string, error)
	OwnerIDIncludingDeleted(ctx context.Context, workflowID int64) (int64, error)
	ListPublished(ctx context.Context, keyword string, page, pageSize int) ([]PublishedRow, int64, error)
	GetPublished(ctx context.Context, id int64) (*PublishedRow, error)
}

// ModelConfigProvider resolves the user's chat model config IDs for
// validation. In P2 it is implemented by module/modelconfig.
type ModelConfigProvider interface {
	ChatModelConfigIDs(ctx context.Context, userID int64) (map[int64]struct{}, error)
}

// KnowledgeBaseProvider resolves the user's knowledge base IDs for
// validation. Nil means the empty set (until P4).
type KnowledgeBaseProvider interface {
	KnowledgeBaseIDs(ctx context.Context, userID int64) (map[int64]struct{}, error)
}

// UserDirectory resolves user nicknames for published workflow listings.
type UserDirectory interface {
	NicknamesByIDs(ctx context.Context, ids []int64) (map[int64]string, error)
}

// Service implements workflow business rules.
type Service struct {
	repo      Repository
	models    ModelConfigProvider
	knowledge KnowledgeBaseProvider
	users     UserDirectory
	now       func() time.Time
}

// NewService creates a Service.
func NewService(repo Repository, models ModelConfigProvider, knowledge KnowledgeBaseProvider, users UserDirectory) *Service {
	return &Service{repo: repo, models: models, knowledge: knowledge, users: users, now: time.Now}
}

// RunSource is the workflow data needed to create or execute a run.
type RunSource struct {
	WorkflowID             int64
	OwnerID                int64
	Name                   string
	Status                 string
	DraftDefinition        []byte
	PublishedVersionID     *int64
	PublishedVersionNumber *int
	PublishedDefinition    []byte
}

// RunSource returns the current state of a live workflow for run creation.
func (s *Service) RunSource(ctx context.Context, workflowID int64) (*RunSource, error) {
	wf, err := s.repo.FindByIDAny(ctx, workflowID)
	if err != nil {
		return nil, mapRepoErr(err, "工作流不存在")
	}
	src := &RunSource{
		WorkflowID:      wf.ID,
		OwnerID:         wf.UserID,
		Name:            wf.Name,
		Status:          wf.Status,
		DraftDefinition: append([]byte(nil), wf.DraftDefinition...),
	}
	if wf.PublishedVersionID != nil {
		version, verr := s.repo.FindVersionByID(ctx, *wf.PublishedVersionID)
		if verr != nil && !errors.Is(verr, ErrNotFound) {
			return nil, verr
		}
		if verr == nil {
			id := *wf.PublishedVersionID
			num := version.Version
			src.PublishedVersionID = &id
			src.PublishedVersionNumber = &num
			src.PublishedDefinition = append([]byte(nil), version.Definition...)
		}
	}
	return src, nil
}

// ValidateForRun runs the full definition validation with the user's
// resources (used when creating debug runs).
func (s *Service) ValidateForRun(ctx context.Context, userID int64, defBytes []byte) ([]definition.ValidationError, error) {
	vctx, err := s.validateContext(ctx, userID)
	if err != nil {
		return nil, err
	}
	_, errs := validator.ValidateJSON(defBytes, vctx)
	return errs, nil
}

// OwnedWorkflowIDs returns all workflow IDs owned by userID (soft-deleted
// workflows included) for run visibility checks.
func (s *Service) OwnedWorkflowIDs(ctx context.Context, userID int64) ([]int64, error) {
	return s.repo.OwnedWorkflowIDs(ctx, userID)
}

// IsWorkflowOwner reports whether userID owns workflowID (soft-deleted
// workflows included).
func (s *Service) IsWorkflowOwner(ctx context.Context, userID, workflowID int64) (bool, error) {
	return s.repo.IsOwnerIncludingDeleted(ctx, userID, workflowID)
}

// WorkflowOwnerID returns the owner of a workflow (soft-deleted included).
// found=false when the workflow does not exist.
func (s *Service) WorkflowOwnerID(ctx context.Context, workflowID int64) (ownerID int64, found bool, err error) {
	id, err := s.repo.OwnerIDIncludingDeleted(ctx, workflowID)
	if errors.Is(err, ErrNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// WorkflowNames maps workflow IDs to their current names, including
// soft-deleted workflows.
func (s *Service) WorkflowNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	return s.repo.NamesIncludingDeleted(ctx, ids)
}

// ListPublished returns published workflows across all users ordered by
// publish time desc.
func (s *Service) ListPublished(ctx context.Context, keyword string, page, pageSize int) (PublishedWorkflowPageDTO, error) {
	if utf8.RuneCountInString(keyword) > maxKeywordRunes {
		return PublishedWorkflowPageDTO{}, response.BadRequest("keyword 长度不能超过 100 个字符")
	}
	if page < 1 {
		return PublishedWorkflowPageDTO{}, response.BadRequest("page 必须大于等于 1")
	}
	if pageSize < minPageSize || pageSize > maxPageSize {
		return PublishedWorkflowPageDTO{}, response.BadRequest("pageSize 取值范围为 1～100")
	}
	rows, total, err := s.repo.ListPublished(ctx, keyword, page, pageSize)
	if err != nil {
		return PublishedWorkflowPageDTO{}, err
	}
	ownerIDs := make([]int64, 0, len(rows))
	for i := range rows {
		ownerIDs = append(ownerIDs, rows[i].UserID)
	}
	nicknames, err := s.nicknames(ctx, ownerIDs)
	if err != nil {
		return PublishedWorkflowPageDTO{}, err
	}
	items := make([]PublishedWorkflowDTO, 0, len(rows))
	for i := range rows {
		items = append(items, publishedDTO(&rows[i], nicknames[rows[i].UserID]))
	}
	return PublishedWorkflowPageDTO{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// GetPublished returns one published workflow detail.
func (s *Service) GetPublished(ctx context.Context, workflowID int64) (PublishedWorkflowDTO, error) {
	row, err := s.repo.GetPublished(ctx, workflowID)
	if err != nil {
		return PublishedWorkflowDTO{}, mapRepoErr(err, "已发布工作流不存在")
	}
	nicknames, err := s.nicknames(ctx, []int64{row.UserID})
	if err != nil {
		return PublishedWorkflowDTO{}, err
	}
	return publishedDTO(row, nicknames[row.UserID]), nil
}

func (s *Service) nicknames(ctx context.Context, ids []int64) (map[int64]string, error) {
	if s.users == nil {
		return map[int64]string{}, nil
	}
	return s.users.NicknamesByIDs(ctx, ids)
}

func publishedDTO(row *PublishedRow, ownerNickname string) PublishedWorkflowDTO {
	return PublishedWorkflowDTO{
		ID:               row.ID,
		Name:             row.Name,
		Description:      row.Description,
		OwnerNickname:    ownerNickname,
		PublishedVersion: row.PublishedVersion,
		PublishedAt:      response.FormatTime(row.PublishedAt),
		Inputs:           buildInputSchema([]byte(row.PublishedDefinition)),
	}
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

func (s *Service) validateContext(ctx context.Context, userID int64) (validator.ValidateContext, error) {
	vc := validator.ValidateContext{}
	if s.models != nil {
		ids, err := s.models.ChatModelConfigIDs(ctx, userID)
		if err != nil {
			return vc, fmt.Errorf("load chat model config ids: %w", err)
		}
		vc.ChatModelConfigIDs = ids
	}
	if s.knowledge != nil {
		ids, err := s.knowledge.KnowledgeBaseIDs(ctx, userID)
		if err != nil {
			return vc, fmt.Errorf("load knowledge base ids: %w", err)
		}
		vc.KnowledgeBaseIDs = ids
	}
	return vc, nil
}

// List returns the user's non-deleted workflows ordered by updatedAt desc.
func (s *Service) List(ctx context.Context, userID int64, keyword, status string, page, pageSize int) (WorkflowPageDTO, error) {
	if utf8.RuneCountInString(keyword) > maxKeywordRunes {
		return WorkflowPageDTO{}, response.BadRequest("keyword 长度不能超过 100 个字符")
	}
	if status != "" && status != StatusDraft && status != StatusPublished {
		return WorkflowPageDTO{}, response.BadRequest("status 必须为 draft 或 published")
	}
	if page < 1 {
		return WorkflowPageDTO{}, response.BadRequest("page 必须大于等于 1")
	}
	if pageSize < minPageSize || pageSize > maxPageSize {
		return WorkflowPageDTO{}, response.BadRequest("pageSize 取值范围为 1～100")
	}

	items, total, err := s.repo.List(ctx, ListFilter{
		UserID:   userID,
		Keyword:  keyword,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return WorkflowPageDTO{}, err
	}

	versionIDs := make([]int64, 0, len(items))
	for i := range items {
		if items[i].PublishedVersionID != nil {
			versionIDs = append(versionIDs, *items[i].PublishedVersionID)
		}
	}
	versions, err := s.repo.VersionNumbers(ctx, versionIDs)
	if err != nil {
		return WorkflowPageDTO{}, err
	}

	out := make([]WorkflowSummaryDTO, 0, len(items))
	for i := range items {
		out = append(out, toSummaryDTO(&items[i], versions))
	}
	return WorkflowPageDTO{Items: out, Total: total, Page: page, PageSize: pageSize}, nil
}

// Create creates a workflow; an omitted/null definition gets the default
// start_1 -> end_1 definition.
func (s *Service) Create(ctx context.Context, userID int64, req CreateRequest) (WorkflowDetailDTO, error) {
	if err := validateName(req.Name); err != nil {
		return WorkflowDetailDTO{}, err
	}
	if err := validateDescription(req.Description); err != nil {
		return WorkflowDetailDTO{}, err
	}
	var defBytes []byte
	if len(req.Definition) > 0 && !definition.IsJSONNull(req.Definition) {
		_, parseErrs := definition.Parse(req.Definition)
		if len(parseErrs) > 0 {
			return WorkflowDetailDTO{}, invalidDefinitionError(parseErrs)
		}
		defBytes = append([]byte(nil), req.Definition...)
	} else {
		defBytes = definition.DefaultDefinition()
	}

	now := s.now().UTC()
	wf := &Workflow{
		UserID:          userID,
		Name:            req.Name,
		Description:     req.Description,
		Status:          StatusDraft,
		DraftDefinition: JSONBlob(defBytes),
		DraftRevision:   1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.repo.Create(ctx, wf); err != nil {
		return WorkflowDetailDTO{}, err
	}
	return detailFromWorkflow(wf, nil), nil
}

// Get returns the workflow detail.
func (s *Service) Get(ctx context.Context, userID, id int64) (WorkflowDetailDTO, error) {
	wf, err := s.loadOwned(ctx, userID, id)
	if err != nil {
		return WorkflowDetailDTO{}, err
	}
	return s.detailWithVersions(ctx, wf)
}

// Update updates name and/or description without touching draftRevision.
func (s *Service) Update(ctx context.Context, userID, id int64, req UpdateRequest) (WorkflowDetailDTO, error) {
	if req.Name != nil {
		if err := validateName(*req.Name); err != nil {
			return WorkflowDetailDTO{}, err
		}
	}
	if req.Description != nil {
		if err := validateDescription(*req.Description); err != nil {
			return WorkflowDetailDTO{}, err
		}
	}
	wf, err := s.loadOwned(ctx, userID, id)
	if err != nil {
		return WorkflowDetailDTO{}, err
	}
	if req.Name == nil && req.Description == nil {
		return s.detailWithVersions(ctx, wf)
	}
	now := s.now().UTC()
	updates := map[string]any{"updated_at": now}
	if req.Name != nil {
		updates["name"] = *req.Name
		wf.Name = *req.Name
	}
	if req.Description != nil {
		updates["description"] = *req.Description
		wf.Description = *req.Description
	}
	if err := s.repo.UpdateMeta(ctx, userID, id, updates); err != nil {
		return WorkflowDetailDTO{}, mapRepoErr(err, "工作流不存在")
	}
	wf.UpdatedAt = now
	return s.detailWithVersions(ctx, wf)
}

// Delete soft-deletes the workflow and takes it offline.
func (s *Service) Delete(ctx context.Context, userID, id int64) error {
	if err := s.repo.Delete(ctx, userID, id, s.now().UTC()); err != nil {
		return mapRepoErr(err, "工作流不存在")
	}
	return nil
}

// GetDraft returns the stored draft definition and revision.
func (s *Service) GetDraft(ctx context.Context, userID, id int64) (WorkflowDraftDTO, error) {
	wf, err := s.loadOwned(ctx, userID, id)
	if err != nil {
		return WorkflowDraftDTO{}, err
	}
	return WorkflowDraftDTO{
		Definition: json.RawMessage(append([]byte(nil), wf.DraftDefinition...)),
		Revision:   wf.DraftRevision,
		UpdatedAt:  response.FormatTime(wf.UpdatedAt),
	}, nil
}

// SaveDraft validates structural correctness, applies optimistic locking and
// returns the full validation result of the newly saved draft.
func (s *Service) SaveDraft(ctx context.Context, userID, id int64, defBytes []byte, revision int64) (SaveDraftResultDTO, error) {
	if len(defBytes) == 0 || definition.IsJSONNull(defBytes) {
		return SaveDraftResultDTO{}, response.BadRequest("definition 不能为空")
	}
	wf, err := s.loadOwned(ctx, userID, id)
	if err != nil {
		return SaveDraftResultDTO{}, err
	}
	def, parseErrs := definition.Parse(defBytes)
	if len(parseErrs) > 0 {
		return SaveDraftResultDTO{}, invalidDefinitionError(parseErrs)
	}
	vctx, err := s.validateContext(ctx, userID)
	if err != nil {
		return SaveDraftResultDTO{}, err
	}
	valErrs := validator.Validate(def, vctx)

	now := s.now().UTC()
	newRevision, err := s.repo.SaveDraft(ctx, userID, wf.ID, revision, JSONBlob(defBytes), now)
	if err != nil {
		if errors.Is(err, ErrRevisionConflict) {
			return SaveDraftResultDTO{}, response.NewAppError(http.StatusConflict, response.CodeRevisionConflict, "草稿已被修改，请刷新后重试")
		}
		return SaveDraftResultDTO{}, mapRepoErr(err, "工作流不存在")
	}
	return SaveDraftResultDTO{
		Revision:  newRevision,
		UpdatedAt: response.FormatTime(now),
		Validation: ValidationResultDTO{
			Valid:  len(valErrs) == 0,
			Errors: nonNilErrors(valErrs),
		},
	}, nil
}

// ValidateDefinition fully validates the supplied definition without saving.
func (s *Service) ValidateDefinition(ctx context.Context, userID, id int64, defBytes []byte) (ValidationResultDTO, error) {
	if len(defBytes) == 0 || definition.IsJSONNull(defBytes) {
		return ValidationResultDTO{}, response.BadRequest("definition 不能为空")
	}
	if _, err := s.loadOwned(ctx, userID, id); err != nil {
		return ValidationResultDTO{}, err
	}
	vctx, err := s.validateContext(ctx, userID)
	if err != nil {
		return ValidationResultDTO{}, err
	}
	_, errs := validator.ValidateJSON(defBytes, vctx)
	return ValidationResultDTO{
		Valid:  len(errs) == 0,
		Errors: nonNilErrors(errs),
	}, nil
}

// Publish validates the saved draft and creates an immutable version.
func (s *Service) Publish(ctx context.Context, userID, id int64, changelog string) (PublishResultDTO, error) {
	if utf8.RuneCountInString(changelog) > maxChangelogRunes {
		return PublishResultDTO{}, response.BadRequest("changelog 长度不能超过 500 个字符")
	}
	wf, err := s.loadOwned(ctx, userID, id)
	if err != nil {
		return PublishResultDTO{}, err
	}
	defBytes := []byte(wf.DraftDefinition)
	def, parseErrs := definition.Parse(defBytes)
	if len(parseErrs) > 0 {
		return PublishResultDTO{}, invalidDefinitionError(parseErrs)
	}
	vctx, err := s.validateContext(ctx, userID)
	if err != nil {
		return PublishResultDTO{}, err
	}
	valErrs := validator.Validate(def, vctx)
	if len(valErrs) > 0 {
		return PublishResultDTO{}, invalidDefinitionError(valErrs)
	}

	now := s.now().UTC()
	version, versionID, publishedAt, err := s.repo.Publish(ctx, wf.ID, userID, JSONBlob(defBytes), changelog, now)
	if err != nil {
		return PublishResultDTO{}, mapRepoErr(err, "工作流不存在")
	}
	return PublishResultDTO{
		Version:     version,
		VersionID:   versionID,
		PublishedAt: response.FormatTime(publishedAt),
	}, nil
}

// Offline takes a published workflow offline, keeping version history.
func (s *Service) Offline(ctx context.Context, userID, id int64) (WorkflowDetailDTO, error) {
	wf, err := s.loadOwned(ctx, userID, id)
	if err != nil {
		return WorkflowDetailDTO{}, err
	}
	if wf.Status != StatusPublished || wf.PublishedVersionID == nil {
		return WorkflowDetailDTO{}, response.Conflict("工作流未发布")
	}
	now := s.now().UTC()
	updates := map[string]any{
		"status":               StatusDraft,
		"published_version_id": nil,
		"updated_at":           now,
	}
	if err := s.repo.UpdateMeta(ctx, userID, id, updates); err != nil {
		return WorkflowDetailDTO{}, mapRepoErr(err, "工作流不存在")
	}
	wf.Status = StatusDraft
	wf.PublishedVersionID = nil
	wf.UpdatedAt = now
	return detailFromWorkflow(wf, nil), nil
}

// ListVersions returns version summaries ordered by version desc.
func (s *Service) ListVersions(ctx context.Context, userID, id int64) ([]VersionSummaryDTO, error) {
	if _, err := s.loadOwned(ctx, userID, id); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListVersions(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]VersionSummaryDTO, 0, len(rows))
	for i := range rows {
		out = append(out, toVersionSummaryDTO(&rows[i]))
	}
	return out, nil
}

// GetVersion returns one immutable version including its definition.
func (s *Service) GetVersion(ctx context.Context, userID, id int64, version int) (VersionDetailDTO, error) {
	if _, err := s.loadOwned(ctx, userID, id); err != nil {
		return VersionDetailDTO{}, err
	}
	row, err := s.repo.FindVersion(ctx, id, version)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return VersionDetailDTO{}, response.NotFound("版本不存在")
		}
		return VersionDetailDTO{}, err
	}
	return VersionDetailDTO{
		VersionSummaryDTO: toVersionSummaryDTO(row),
		Definition:        json.RawMessage(append([]byte(nil), row.Definition...)),
	}, nil
}

// Duplicate creates a copy of the workflow from its current draft.
func (s *Service) Duplicate(ctx context.Context, userID, id int64) (WorkflowDetailDTO, error) {
	src, err := s.loadOwned(ctx, userID, id)
	if err != nil {
		return WorkflowDetailDTO{}, err
	}
	name := duplicateName(src.Name)
	now := s.now().UTC()
	wf := &Workflow{
		UserID:          userID,
		Name:            name,
		Description:     src.Description,
		Status:          StatusDraft,
		DraftDefinition: JSONBlob(append([]byte(nil), src.DraftDefinition...)),
		DraftRevision:   1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.repo.Create(ctx, wf); err != nil {
		return WorkflowDetailDTO{}, err
	}
	return detailFromWorkflow(wf, nil), nil
}

func (s *Service) loadOwned(ctx context.Context, userID, id int64) (*Workflow, error) {
	wf, err := s.repo.FindOwned(ctx, userID, id)
	if err != nil {
		return nil, mapRepoErr(err, "工作流不存在")
	}
	return wf, nil
}

func (s *Service) detailWithVersions(ctx context.Context, wf *Workflow) (WorkflowDetailDTO, error) {
	var versions map[int64]int
	if wf.PublishedVersionID != nil {
		loaded, err := s.repo.VersionNumbers(ctx, []int64{*wf.PublishedVersionID})
		if err != nil {
			return WorkflowDetailDTO{}, err
		}
		versions = loaded
	}
	return detailFromWorkflow(wf, versions), nil
}

func mapRepoErr(err error, notFoundMessage string) error {
	if errors.Is(err, ErrNotFound) {
		return response.NotFound(notFoundMessage)
	}
	return err
}

func validateName(name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > maxNameRunes {
		return response.BadRequest("名称长度需为 1～100 个字符")
	}
	return nil
}

func validateDescription(desc string) error {
	if utf8.RuneCountInString(desc) > maxDescriptionRunes {
		return response.BadRequest("描述长度不能超过 500 个字符")
	}
	return nil
}

func nonNilErrors(errs []definition.ValidationError) []definition.ValidationError {
	if errs == nil {
		return []definition.ValidationError{}
	}
	return errs
}

func toSummaryDTO(wf *Workflow, versions map[int64]int) WorkflowSummaryDTO {
	var publishedVersion *int
	if wf.PublishedVersionID != nil {
		if v, ok := versions[*wf.PublishedVersionID]; ok {
			vv := v
			publishedVersion = &vv
		}
	}
	return WorkflowSummaryDTO{
		ID:               wf.ID,
		Name:             wf.Name,
		Description:      wf.Description,
		Status:           wf.Status,
		PublishedVersion: publishedVersion,
		DraftRevision:    wf.DraftRevision,
		CreatedAt:        response.FormatTime(wf.CreatedAt),
		UpdatedAt:        response.FormatTime(wf.UpdatedAt),
	}
}

func detailFromWorkflow(wf *Workflow, versions map[int64]int) WorkflowDetailDTO {
	return WorkflowDetailDTO{
		WorkflowSummaryDTO: toSummaryDTO(wf, versions),
		InputSchema:        buildInputSchema([]byte(wf.DraftDefinition)),
	}
}

func toVersionSummaryDTO(v *WorkflowVersion) VersionSummaryDTO {
	return VersionSummaryDTO{
		ID:        v.ID,
		Version:   v.Version,
		Changelog: v.Changelog,
		CreatedBy: v.CreatedBy,
		CreatedAt: response.FormatTime(v.CreatedAt),
	}
}

// buildInputSchema extracts StartInput entries from the draft's start node.
// It returns an empty slice when the draft cannot be parsed or has no valid
// start config.
func buildInputSchema(raw []byte) []StartInputDTO {
	out := []StartInputDTO{}
	def, _ := definition.Parse(raw)
	if def == nil {
		return out
	}
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.Type != definition.NodeTypeStart || !n.ConfigValid {
			continue
		}
		cfg, ok := n.Config.(*definition.StartConfig)
		if !ok || cfg == nil {
			continue
		}
		for _, in := range cfg.Inputs {
			dto := StartInputDTO{
				Name:        in.Name,
				Type:        in.Type,
				Required:    in.Required,
				Description: in.Description,
			}
			if len(in.Default) > 0 {
				dto.Default = append(json.RawMessage(nil), in.Default...)
			}
			out = append(out, dto)
		}
		return out
	}
	return out
}

// duplicateName appends " 副本", truncating the base name so that the result
// (including the suffix) fits within 100 runes.
func duplicateName(name string) string {
	suffix := []rune(duplicateNameSuffix)
	base := []rune(name)
	if maxBase := maxNameRunes - len(suffix); len(base) > maxBase {
		base = base[:maxBase]
	}
	return string(base) + duplicateNameSuffix
}
