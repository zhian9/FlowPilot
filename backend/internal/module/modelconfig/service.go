package modelconfig

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
	"github.com/zhian9/FlowPilot/backend/internal/platform/crypto"
	"github.com/zhian9/FlowPilot/backend/internal/response"
)

const (
	maxNameRunes        = 64
	maxBaseURLRunes     = 255
	minBaseURLLen       = 1
	maxModelRunes       = 128
	maxAPIKeyRunes      = 512
	minDimensions       = 1
	maxDimensions       = 8192
	connectivityTimeout = 15 * time.Second
)

// Repository is the persistence surface used by Service.
type Repository interface {
	ListByUser(ctx context.Context, userID int64, kind string) ([]ModelConfig, error)
	FindByID(ctx context.Context, userID, id int64) (*ModelConfig, error)
	Create(ctx context.Context, mc *ModelConfig) error
	Update(ctx context.Context, mc *ModelConfig) error
	Delete(ctx context.Context, userID, id int64) error
	FindByIDAny(ctx context.Context, id int64) (*ModelConfig, error)
}

// EmbeddingModelReferenceChecker reports whether a model config is
// referenced by a knowledge base (implemented by module/knowledge).
type EmbeddingModelReferenceChecker interface {
	IsEmbeddingModelInUse(ctx context.Context, modelConfigID int64) (bool, error)
}

// Service implements model config business rules.
type Service struct {
	repo             Repository
	cipher           *crypto.Cipher
	chat             aiclient.ChatClient
	embedder         aiclient.Embedder
	referenceChecker EmbeddingModelReferenceChecker
}

// SetEmbeddingModelReferenceChecker installs the knowledge-base reference
// checker used by Delete. It is called once during server wiring.
func (s *Service) SetEmbeddingModelReferenceChecker(c EmbeddingModelReferenceChecker) {
	s.referenceChecker = c
}

// EmbeddingModelInfo is the decrypted embedding model config used internally
// by the knowledge module (never exposed over HTTP).
type EmbeddingModelInfo struct {
	ID         int64
	Name       string
	Provider   string
	BaseURL    string
	Model      string
	APIKey     string
	Dimensions int
}

// GetEmbeddingModel returns the user's embedding model config by ID.
// Missing, foreign, non-embedding or dimension-less configs return ErrNotFound.
func (s *Service) GetEmbeddingModel(ctx context.Context, userID, id int64) (*EmbeddingModelInfo, error) {
	mc, err := s.repo.FindByID(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	return s.embeddingInfo(mc)
}

func (s *Service) embeddingInfo(mc *ModelConfig) (*EmbeddingModelInfo, error) {
	if mc.Kind != KindEmbedding || mc.Dimensions == nil || *mc.Dimensions <= 0 {
		return nil, ErrNotFound
	}
	apiKey, err := s.cipher.Decrypt(mc.APIKeyCipher)
	if err != nil {
		return nil, fmt.Errorf("decrypt api key: %w", err)
	}
	return &EmbeddingModelInfo{
		ID:         mc.ID,
		Name:       mc.Name,
		Provider:   mc.Provider,
		BaseURL:    mc.BaseURL,
		Model:      mc.Model,
		APIKey:     apiKey,
		Dimensions: *mc.Dimensions,
	}, nil
}

// ResolveChatConfig resolves a chat model config for the llm node executor.
// It enforces ownership (ownerID) and kind=chat; found=false means the config
// does not exist, belongs to someone else, or is not a chat config.
func (s *Service) ResolveChatConfig(ctx context.Context, ownerID, modelConfigID int64) (provider, baseURL, model, apiKey string, found bool, err error) {
	mc, err := s.repo.FindByID(ctx, ownerID, modelConfigID)
	if errors.Is(err, ErrNotFound) {
		return "", "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", "", false, err
	}
	if mc.Kind != KindChat {
		return "", "", "", "", false, nil
	}
	key, err := s.cipher.Decrypt(mc.APIKeyCipher)
	if err != nil {
		return "", "", "", "", false, fmt.Errorf("decrypt api key: %w", err)
	}
	return mc.Provider, mc.BaseURL, mc.Model, key, true, nil
}

// ResolveEmbeddingConfig resolves an embedding model config by ID (used by
// the knowledge node and doc worker; ownership is established by the
// knowledge base FK/reference).
func (s *Service) ResolveEmbeddingConfig(ctx context.Context, modelConfigID int64) (provider, baseURL, model, apiKey string, dimensions int, found bool, err error) {
	mc, err := s.repo.FindByIDAny(ctx, modelConfigID)
	if errors.Is(err, ErrNotFound) {
		return "", "", "", "", 0, false, nil
	}
	if err != nil {
		return "", "", "", "", 0, false, err
	}
	info, err := s.embeddingInfo(mc)
	if errors.Is(err, ErrNotFound) {
		return "", "", "", "", 0, false, nil
	}
	if err != nil {
		return "", "", "", "", 0, false, err
	}
	return info.Provider, info.BaseURL, info.Model, info.APIKey, info.Dimensions, true, nil
}

// NewService creates a Service.
func NewService(repo Repository, cipher *crypto.Cipher, chat aiclient.ChatClient, embedder aiclient.Embedder) *Service {
	return &Service{repo: repo, cipher: cipher, chat: chat, embedder: embedder}
}

// List returns the current user's configs ordered by createdAt ascending.
func (s *Service) List(ctx context.Context, userID int64, kind string) ([]ModelConfigDTO, error) {
	if kind != "" && kind != KindChat && kind != KindEmbedding {
		return nil, response.BadRequest("kind 必须为 chat 或 embedding")
	}
	rows, err := s.repo.ListByUser(ctx, userID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]ModelConfigDTO, 0, len(rows))
	for i := range rows {
		dto, err := s.toDTO(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, dto)
	}
	return out, nil
}

// ChatModelConfigIDs returns the IDs of the user's chat-kind configs. It is
// used by the workflow validator to check llm node references.
func (s *Service) ChatModelConfigIDs(ctx context.Context, userID int64) (map[int64]struct{}, error) {
	rows, err := s.repo.ListByUser(ctx, userID, KindChat)
	if err != nil {
		return nil, err
	}
	ids := make(map[int64]struct{}, len(rows))
	for i := range rows {
		ids[rows[i].ID] = struct{}{}
	}
	return ids, nil
}

// Get returns one config owned by userID.
func (s *Service) Get(ctx context.Context, userID, id int64) (ModelConfigDTO, error) {
	mc, err := s.repo.FindByID(ctx, userID, id)
	if errors.Is(err, ErrNotFound) {
		return ModelConfigDTO{}, response.NotFound("模型配置不存在")
	}
	if err != nil {
		return ModelConfigDTO{}, err
	}
	return s.toDTO(mc)
}

// Create validates and stores a new model config.
func (s *Service) Create(ctx context.Context, userID int64, req CreateRequest) (ModelConfigDTO, error) {
	if n := utf8.RuneCountInString(req.Name); n < 1 || n > maxNameRunes {
		return ModelConfigDTO{}, response.BadRequest("名称长度需为 1～64 个字符")
	}
	if err := validateKind(req.Kind); err != nil {
		return ModelConfigDTO{}, err
	}
	if err := validateProvider(req.Kind, req.Provider); err != nil {
		return ModelConfigDTO{}, err
	}
	baseURL, err := resolveBaseURL(req.Provider, req.BaseURL)
	if err != nil {
		return ModelConfigDTO{}, err
	}
	modelName := strings.TrimSpace(req.Model)
	if n := utf8.RuneCountInString(modelName); n < 1 || n > maxModelRunes {
		return ModelConfigDTO{}, response.BadRequest("模型名称长度需为 1～128 个字符")
	}
	apiKey, err := validateAPIKey(req.APIKey)
	if err != nil {
		return ModelConfigDTO{}, err
	}
	if err := validateDimensions(req.Kind, req.Dimensions, true); err != nil {
		return ModelConfigDTO{}, err
	}
	cipherText, err := s.cipher.Encrypt(apiKey)
	if err != nil {
		return ModelConfigDTO{}, fmt.Errorf("encrypt api key: %w", err)
	}
	_, last4 := maskAPIKey(apiKey)
	now := time.Now().UTC()
	mc := &ModelConfig{
		UserID:       userID,
		Name:         req.Name,
		Kind:         req.Kind,
		Provider:     req.Provider,
		BaseURL:      baseURL,
		Model:        modelName,
		APIKeyCipher: cipherText,
		APIKeyLast4:  last4,
		Dimensions:   cloneIntPtr(req.Dimensions),
		IsDefault:    req.IsDefault,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.repo.Create(ctx, mc); err != nil {
		if errors.Is(err, ErrNameTaken) {
			return ModelConfigDTO{}, response.Conflict("名称已存在")
		}
		return ModelConfigDTO{}, err
	}
	return s.toDTO(mc)
}

// Update applies the provided fields to a config owned by userID.
func (s *Service) Update(ctx context.Context, userID, id int64, req UpdateRequest) (ModelConfigDTO, error) {
	mc, err := s.repo.FindByID(ctx, userID, id)
	if errors.Is(err, ErrNotFound) {
		return ModelConfigDTO{}, response.NotFound("模型配置不存在")
	}
	if err != nil {
		return ModelConfigDTO{}, err
	}

	dirty := false
	if req.Name != nil {
		if n := utf8.RuneCountInString(*req.Name); n < 1 || n > maxNameRunes {
			return ModelConfigDTO{}, response.BadRequest("名称长度需为 1～64 个字符")
		}
		mc.Name = *req.Name
		dirty = true
	}
	if req.Provider != nil {
		if err := validateProvider(mc.Kind, *req.Provider); err != nil {
			return ModelConfigDTO{}, err
		}
		mc.Provider = *req.Provider
		dirty = true
	}
	if req.BaseURL != nil {
		baseURL, err := resolveBaseURL(mc.Provider, req.BaseURL)
		if err != nil {
			return ModelConfigDTO{}, err
		}
		mc.BaseURL = baseURL
		dirty = true
	}
	if req.Model != nil {
		modelName := strings.TrimSpace(*req.Model)
		if n := utf8.RuneCountInString(modelName); n < 1 || n > maxModelRunes {
			return ModelConfigDTO{}, response.BadRequest("模型名称长度需为 1～128 个字符")
		}
		mc.Model = modelName
		dirty = true
	}
	if req.APIKey != nil {
		apiKey, err := validateAPIKey(*req.APIKey)
		if err != nil {
			return ModelConfigDTO{}, err
		}
		cipherText, err := s.cipher.Encrypt(apiKey)
		if err != nil {
			return ModelConfigDTO{}, fmt.Errorf("encrypt api key: %w", err)
		}
		_, last4 := maskAPIKey(apiKey)
		mc.APIKeyCipher = cipherText
		mc.APIKeyLast4 = last4
		dirty = true
	}
	if req.Dimensions != nil {
		if err := validateDimensions(mc.Kind, req.Dimensions, false); err != nil {
			return ModelConfigDTO{}, err
		}
		mc.Dimensions = cloneIntPtr(req.Dimensions)
		dirty = true
	}
	if req.IsDefault != nil {
		mc.IsDefault = *req.IsDefault
		dirty = true
	}
	if !dirty {
		return s.toDTO(mc)
	}
	if err := s.repo.Update(ctx, mc); err != nil {
		if errors.Is(err, ErrNameTaken) {
			return ModelConfigDTO{}, response.Conflict("名称已存在")
		}
		if errors.Is(err, ErrNotFound) {
			return ModelConfigDTO{}, response.NotFound("模型配置不存在")
		}
		return ModelConfigDTO{}, err
	}
	return s.toDTO(mc)
}

// Delete removes a config owned by userID, rejecting configs referenced by a
// knowledge base.
func (s *Service) Delete(ctx context.Context, userID, id int64) error {
	if _, err := s.repo.FindByID(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return response.NotFound("模型配置不存在")
		}
		return err
	}
	if s.referenceChecker != nil {
		inUse, err := s.referenceChecker.IsEmbeddingModelInUse(ctx, id)
		if err != nil {
			return err
		}
		if inUse {
			return response.Conflict("模型配置正在被知识库引用，无法删除")
		}
	}
	if err := s.repo.Delete(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return response.NotFound("模型配置不存在")
		}
		return err
	}
	return nil
}

// Test checks connectivity to the configured provider. Test outcomes
// (including failures) are returned as a TestResult with a nil error; only
// ownership/decryption problems return an error.
func (s *Service) Test(ctx context.Context, userID, id int64) (TestResult, error) {
	mc, err := s.repo.FindByID(ctx, userID, id)
	if errors.Is(err, ErrNotFound) {
		return TestResult{}, response.NotFound("模型配置不存在")
	}
	if err != nil {
		return TestResult{}, err
	}
	apiKey, err := s.cipher.Decrypt(mc.APIKeyCipher)
	if err != nil {
		return TestResult{}, fmt.Errorf("decrypt api key: %w", err)
	}

	testCtx, cancel := context.WithTimeout(ctx, connectivityTimeout)
	defer cancel()

	start := time.Now()
	var callErr error
	switch mc.Kind {
	case KindChat:
		_, callErr = s.chat.Chat(testCtx, aiclient.ChatRequest{
			Provider:  mc.Provider,
			BaseURL:   mc.BaseURL,
			APIKey:    apiKey,
			Model:     mc.Model,
			User:      "ping",
			SessionID: fmt.Sprintf("ses_flowpilot_test_%d", mc.ID),
			MaxTokens: 1,
		})
	case KindEmbedding:
		dimensions := 0
		if mc.Dimensions != nil {
			dimensions = *mc.Dimensions
		}
		_, callErr = s.embedder.Embed(testCtx, aiclient.EmbedConfig{
			Provider:   mc.Provider,
			BaseURL:    mc.BaseURL,
			APIKey:     apiKey,
			Model:      mc.Model,
			Dimensions: dimensions,
		}, []string{"ping"})
	default:
		return TestResult{}, fmt.Errorf("unsupported model config kind %q", mc.Kind)
	}
	result := TestResult{
		OK:        callErr == nil,
		LatencyMs: time.Since(start).Milliseconds(),
		Model:     mc.Model,
	}
	if callErr != nil {
		result.Error = aiclient.DescribeError(callErr)
	}
	return result, nil
}

func (s *Service) toDTO(mc *ModelConfig) (ModelConfigDTO, error) {
	apiKey, err := s.cipher.Decrypt(mc.APIKeyCipher)
	if err != nil {
		return ModelConfigDTO{}, fmt.Errorf("decrypt api key: %w", err)
	}
	masked, last4 := maskAPIKey(apiKey)
	// The stored last4 is what is exposed; it is derived from the same key.
	if mc.APIKeyLast4 != "" {
		last4 = mc.APIKeyLast4
	}
	return ModelConfigDTO{
		ID:           mc.ID,
		Name:         mc.Name,
		Kind:         mc.Kind,
		Provider:     mc.Provider,
		BaseURL:      mc.BaseURL,
		Model:        mc.Model,
		APIKeyMasked: masked,
		APIKeyLast4:  last4,
		Dimensions:   cloneIntPtr(mc.Dimensions),
		IsDefault:    mc.IsDefault,
		CreatedAt:    response.FormatTime(mc.CreatedAt),
		UpdatedAt:    response.FormatTime(mc.UpdatedAt),
	}, nil
}

func validateKind(kind string) error {
	if kind != KindChat && kind != KindEmbedding {
		return response.BadRequest("kind 必须为 chat 或 embedding")
	}
	return nil
}

func validateProvider(kind, provider string) error {
	switch kind {
	case KindChat:
		if provider != ProviderDeepSeek && provider != ProviderOpenAICompatible && provider != ProviderOpenCodeGo {
			return response.BadRequest("provider 必须为 deepseek、openai_compatible 或 opencode_go")
		}
	case KindEmbedding:
		if provider != ProviderOpenAICompatible && provider != ProviderOpenCodeGo {
			return response.BadRequest("embedding 类型仅支持 openai_compatible 或 opencode_go 供应商")
		}
	default:
		return response.BadRequest("kind 必须为 chat 或 embedding")
	}
	return nil
}

// resolveBaseURL validates raw (omitted/null/empty means "reset") and applies
// provider defaults when applicable.
func resolveBaseURL(provider string, raw *string) (string, error) {
	value := ""
	if raw != nil {
		value = strings.TrimSpace(*raw)
	}
	if value == "" {
		switch provider {
		case ProviderDeepSeek:
			return DefaultDeepSeekBaseURL, nil
		case ProviderOpenCodeGo:
			return DefaultOpenCodeGoBaseURL, nil
		}
		return "", response.BadRequest("baseUrl 不能为空")
	}
	if n := utf8.RuneCountInString(value); n < minBaseURLLen || n > maxBaseURLRunes {
		return "", response.BadRequest("baseUrl 长度不能超过 255 个字符")
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", response.BadRequest("baseUrl 必须以 http:// 或 https:// 开头")
	}
	return value, nil
}

func validateAPIKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", response.BadRequest("apiKey 不能为空")
	}
	if utf8.RuneCountInString(key) > maxAPIKeyRunes {
		return "", response.BadRequest("apiKey 长度不能超过 512 个字符")
	}
	return key, nil
}

// validateDimensions enforces: chat must not set dimensions; embedding must
// set dimensions within 1..8192 (required on create, optional on update).
func validateDimensions(kind string, dims *int, required bool) error {
	switch kind {
	case KindChat:
		if dims != nil {
			return response.BadRequest("chat 类型不支持 dimensions")
		}
		return nil
	case KindEmbedding:
		if dims == nil {
			if required {
				return response.BadRequest("embedding 类型必须填写 dimensions")
			}
			return nil
		}
		if *dims < minDimensions || *dims > maxDimensions {
			return response.BadRequest("dimensions 取值范围为 1～8192")
		}
		return nil
	default:
		return response.BadRequest("kind 必须为 chat 或 embedding")
	}
}

// maskAPIKey mirrors the contract example sk-****abcd: keys of at least 8
// characters keep a 3-character prefix; shorter keys only keep the last 4.
func maskAPIKey(key string) (masked, last4 string) {
	runes := []rune(key)
	if len(runes) <= 4 {
		last4 = key
	} else {
		last4 = string(runes[len(runes)-4:])
	}
	if len(runes) >= 8 {
		return string(runes[:3]) + "****" + last4, last4
	}
	return "****" + last4, last4
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
