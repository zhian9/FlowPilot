package modelconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
	"github.com/zhian9/FlowPilot/backend/internal/platform/crypto"
	"github.com/zhian9/FlowPilot/backend/internal/response"
)

type fakeMCRepo struct {
	mu     sync.Mutex
	nextID int64
	items  map[int64]*ModelConfig
}

func newFakeMCRepo() *fakeMCRepo {
	return &fakeMCRepo{items: make(map[int64]*ModelConfig)}
}

func cloneMC(mc *ModelConfig) *ModelConfig {
	cp := *mc
	if mc.Dimensions != nil {
		d := *mc.Dimensions
		cp.Dimensions = &d
	}
	if mc.Extra != nil {
		cp.Extra = append([]byte(nil), mc.Extra...)
	}
	return &cp
}

func (r *fakeMCRepo) nameTaken(userID int64, name string, exceptID int64) bool {
	for _, item := range r.items {
		if item.UserID == userID && item.ID != exceptID && strings.EqualFold(item.Name, name) {
			return true
		}
	}
	return false
}

func (r *fakeMCRepo) ListByUser(_ context.Context, userID int64, kind string) ([]ModelConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ModelConfig, 0)
	for _, item := range r.items {
		if item.UserID != userID {
			continue
		}
		if kind != "" && item.Kind != kind {
			continue
		}
		out = append(out, *cloneMC(item))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (r *fakeMCRepo) FindByID(_ context.Context, userID, id int64) (*ModelConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok || item.UserID != userID {
		return nil, ErrNotFound
	}
	return cloneMC(item), nil
}

func (r *fakeMCRepo) FindByIDAny(_ context.Context, id int64) (*ModelConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneMC(item), nil
}

func (r *fakeMCRepo) Create(_ context.Context, mc *ModelConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nameTaken(mc.UserID, mc.Name, 0) {
		return ErrNameTaken
	}
	if mc.IsDefault {
		for _, item := range r.items {
			if item.UserID == mc.UserID && item.Kind == mc.Kind {
				item.IsDefault = false
			}
		}
	}
	r.nextID++
	mc.ID = r.nextID
	if mc.CreatedAt.IsZero() {
		mc.CreatedAt = time.Now().UTC()
	}
	if mc.UpdatedAt.IsZero() {
		mc.UpdatedAt = mc.CreatedAt
	}
	r.items[mc.ID] = cloneMC(mc)
	return nil
}

func (r *fakeMCRepo) Update(_ context.Context, mc *ModelConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.items[mc.ID]
	if !ok || existing.UserID != mc.UserID {
		return ErrNotFound
	}
	if r.nameTaken(mc.UserID, mc.Name, mc.ID) {
		return ErrNameTaken
	}
	if mc.IsDefault {
		for _, item := range r.items {
			if item.UserID == mc.UserID && item.Kind == mc.Kind && item.ID != mc.ID {
				item.IsDefault = false
			}
		}
	}
	r.items[mc.ID] = cloneMC(mc)
	return nil
}

func (r *fakeMCRepo) Delete(_ context.Context, userID, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok || item.UserID != userID {
		return ErrNotFound
	}
	delete(r.items, id)
	return nil
}

func (r *fakeMCRepo) raw(id int64) *ModelConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneMC(r.items[id])
}

type fakeChatClient struct {
	mu    sync.Mutex
	calls []aiclient.ChatRequest
	resp  aiclient.ChatResponse
	err   error
}

func (f *fakeChatClient) Chat(_ context.Context, req aiclient.ChatRequest) (aiclient.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	return f.resp, f.err
}

func (f *fakeChatClient) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

type fakeEmbedder struct {
	mu    sync.Mutex
	calls []struct {
		cfg   aiclient.EmbedConfig
		texts []string
	}
	resp [][]float32
	err  error
}

func (f *fakeEmbedder) Embed(_ context.Context, cfg aiclient.EmbedConfig, texts []string) ([][]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, struct {
		cfg   aiclient.EmbedConfig
		texts []string
	}{cfg: cfg, texts: append([]string(nil), texts...)})
	return f.resp, f.err
}

type mcFixture struct {
	svc      *Service
	repo     *fakeMCRepo
	chat     *fakeChatClient
	embedder *fakeEmbedder
	cipher   *crypto.Cipher
}

func newMCFixture(t *testing.T) *mcFixture {
	t.Helper()
	c, err := crypto.New(bytes.Repeat([]byte{7}, crypto.KeySize))
	if err != nil {
		t.Fatalf("crypto.New() error = %v", err)
	}
	repo := newFakeMCRepo()
	chat := &fakeChatClient{}
	embedder := &fakeEmbedder{}
	return &mcFixture{
		svc:      NewService(repo, c, chat, embedder),
		repo:     repo,
		chat:     chat,
		embedder: embedder,
		cipher:   c,
	}
}

func requireMCAppError(t *testing.T, err error, wantStatus, wantCode int) *response.AppError {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want AppError %d/%d", wantStatus, wantCode)
	}
	var appErr *response.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("err = %v (%T), want *response.AppError", err, err)
	}
	if appErr.HTTPStatus != wantStatus || appErr.Code != wantCode {
		t.Fatalf("AppError = %d/%d (%s), want %d/%d", appErr.HTTPStatus, appErr.Code, appErr.Message, wantStatus, wantCode)
	}
	return appErr
}

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func validChatCreate(name, key string) CreateRequest {
	return CreateRequest{
		Name:     name,
		Kind:     KindChat,
		Provider: ProviderDeepSeek,
		Model:    "deepseek-chat",
		APIKey:   key,
	}
}

func validEmbeddingCreate(name, key string) CreateRequest {
	return CreateRequest{
		Name:       name,
		Kind:       KindEmbedding,
		Provider:   ProviderOpenAICompatible,
		BaseURL:    strPtr("https://api.siliconflow.cn/v1"),
		Model:      "BAAI/bge-m3",
		APIKey:     key,
		Dimensions: intPtr(1024),
	}
}

func TestServiceCreateValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		req  CreateRequest
	}{
		{name: "empty name", req: CreateRequest{Name: "", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "k"}},
		{name: "long name", req: CreateRequest{Name: strings.Repeat("a", 65), Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "k"}},
		{name: "invalid kind", req: CreateRequest{Name: "n", Kind: "vision", Provider: ProviderDeepSeek, Model: "m", APIKey: "k"}},
		{name: "chat invalid provider", req: CreateRequest{Name: "n", Kind: KindChat, Provider: "anthropic", Model: "m", APIKey: "k"}},
		{name: "embedding rejects deepseek", req: CreateRequest{Name: "n", Kind: KindEmbedding, Provider: ProviderDeepSeek, Model: "m", APIKey: "k", Dimensions: intPtr(8)}},
		{name: "embedding requires base url", req: CreateRequest{Name: "n", Kind: KindEmbedding, Provider: ProviderOpenAICompatible, Model: "m", APIKey: "k", Dimensions: intPtr(8)}},
		{name: "base url wrong scheme", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderOpenAICompatible, BaseURL: strPtr("ftp://example.com/v1"), Model: "m", APIKey: "k"}},
		{name: "base url not a url", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderOpenAICompatible, BaseURL: strPtr("not-a-url"), Model: "m", APIKey: "k"}},
		{name: "base url without host", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderOpenAICompatible, BaseURL: strPtr("https://"), Model: "m", APIKey: "k"}},
		{name: "base url too long", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderOpenAICompatible, BaseURL: strPtr("https://" + strings.Repeat("a", 250)), Model: "m", APIKey: "k"}},
		{name: "empty model", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderDeepSeek, Model: "   ", APIKey: "k"}},
		{name: "long model", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderDeepSeek, Model: strings.Repeat("a", 129), APIKey: "k"}},
		{name: "empty api key", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: ""}},
		{name: "whitespace api key", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "   "}},
		{name: "long api key", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: strings.Repeat("k", 513)}},
		{name: "chat with dimensions", req: CreateRequest{Name: "n", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "k", Dimensions: intPtr(3)}},
		{name: "embedding missing dimensions", req: CreateRequest{Name: "n", Kind: KindEmbedding, Provider: ProviderOpenAICompatible, BaseURL: strPtr("https://e.com/v1"), Model: "m", APIKey: "k"}},
		{name: "embedding dimensions zero", req: CreateRequest{Name: "n", Kind: KindEmbedding, Provider: ProviderOpenAICompatible, BaseURL: strPtr("https://e.com/v1"), Model: "m", APIKey: "k", Dimensions: intPtr(0)}},
		{name: "embedding dimensions too large", req: CreateRequest{Name: "n", Kind: KindEmbedding, Provider: ProviderOpenAICompatible, BaseURL: strPtr("https://e.com/v1"), Model: "m", APIKey: "k", Dimensions: intPtr(8193)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newMCFixture(t)
			_, err := f.svc.Create(t.Context(), 1, tt.req)
			requireMCAppError(t, err, 400, response.CodeValidationFailed)
			if len(f.repo.items) != 0 {
				t.Errorf("invalid config was persisted: %d rows", len(f.repo.items))
			}
		})
	}
}

func TestServiceCreateSuccessAndMasking(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		key        string
		wantMasked string
		wantLast4  string
	}{
		{name: "typical key", key: "sk-1234567890abcd", wantMasked: "sk-****abcd", wantLast4: "abcd"},
		{name: "exactly 8", key: "12345678", wantMasked: "123****5678", wantLast4: "5678"},
		{name: "7 chars", key: "1234567", wantMasked: "****4567", wantLast4: "4567"},
		{name: "short key", key: "abc", wantMasked: "****abc", wantLast4: "abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newMCFixture(t)
			req := validChatCreate("DeepSeek", tt.key)
			dto, err := f.svc.Create(t.Context(), 1, req)
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if dto.APIKeyMasked != tt.wantMasked || dto.APIKeyLast4 != tt.wantLast4 {
				t.Errorf("masked/last4 = %q/%q, want %q/%q", dto.APIKeyMasked, dto.APIKeyLast4, tt.wantMasked, tt.wantLast4)
			}
			if dto.BaseURL != DefaultDeepSeekBaseURL {
				t.Errorf("BaseURL = %q, want %q", dto.BaseURL, DefaultDeepSeekBaseURL)
			}
			if dto.Dimensions != nil || dto.IsDefault {
				t.Errorf("Dimensions/IsDefault = %v/%v, want nil/false", dto.Dimensions, dto.IsDefault)
			}
			if dto.CreatedAt == "" || dto.UpdatedAt == "" {
				t.Errorf("timestamps missing: %+v", dto)
			}

			stored := f.repo.raw(dto.ID)
			if stored.APIKeyCipher == tt.key || strings.Contains(stored.APIKeyCipher, tt.key) {
				t.Error("api key stored in plaintext")
			}
			plain, err := f.cipher.Decrypt(stored.APIKeyCipher)
			if err != nil || plain != tt.key {
				t.Errorf("stored cipher decrypts to %q, %v; want %q", plain, err, tt.key)
			}
			if stored.APIKeyLast4 != tt.wantLast4 {
				t.Errorf("stored last4 = %q", stored.APIKeyLast4)
			}

			// The DTO JSON must never contain a plaintext apiKey field.
			rawJSON, err := json.Marshal(dto)
			if err != nil {
				t.Fatalf("marshal dto: %v", err)
			}
			var obj map[string]any
			if err := json.Unmarshal(rawJSON, &obj); err != nil {
				t.Fatalf("unmarshal dto: %v", err)
			}
			if _, leaked := obj["apiKey"]; leaked {
				t.Errorf("DTO JSON includes apiKey field: %s", rawJSON)
			}
			if len([]rune(tt.key)) > 4 && strings.Contains(string(rawJSON), `"`+tt.key+`"`) {
				t.Errorf("DTO JSON contains plaintext key: %s", rawJSON)
			}
			for _, field := range []string{"id", "name", "kind", "provider", "baseUrl", "model", "apiKeyMasked", "apiKeyLast4", "dimensions", "isDefault", "createdAt", "updatedAt"} {
				if _, ok := obj[field]; !ok {
					t.Errorf("DTO JSON missing field %q: %s", field, rawJSON)
				}
			}
			if dims, present := obj["dimensions"]; !present || dims != nil {
				t.Errorf("dimensions = %v (present=%v), want explicit null", dims, present)
			}
		})
	}
}

func TestServiceCreateEmbeddingAndDuplicateName(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)

	emb, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("Embedding", "sk-embed-1234"))
	if err != nil {
		t.Fatalf("Create(embedding) error = %v", err)
	}
	if emb.Dimensions == nil || *emb.Dimensions != 1024 {
		t.Errorf("Dimensions = %v, want 1024", emb.Dimensions)
	}
	if emb.BaseURL != "https://api.siliconflow.cn/v1" {
		t.Errorf("BaseURL = %q", emb.BaseURL)
	}

	_, err = f.svc.Create(t.Context(), 1, validChatCreate("Embedding", "sk-other"))
	requireMCAppError(t, err, 409, response.CodeConflict)

	// Same name is allowed for a different user.
	if _, err := f.svc.Create(t.Context(), 2, validChatCreate("Embedding", "sk-other")); err != nil {
		t.Errorf("Create(other user, same name) error = %v", err)
	}
}

func TestServiceListAndGetOwnership(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)

	c1, err := f.svc.Create(t.Context(), 1, validChatCreate("chat-1", "sk-111111"))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	e1, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed-1", "sk-222222"))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	c2, err := f.svc.Create(t.Context(), 2, validChatCreate("chat-1", "sk-333333"))
	if err != nil {
		t.Fatalf("Create(other user) error = %v", err)
	}

	all, err := f.svc.List(t.Context(), 1, "")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(all) != 2 || all[0].ID != c1.ID || all[1].ID != e1.ID {
		t.Errorf("List(user1) = %+v, want [%d %d] in creation order", all, c1.ID, e1.ID)
	}
	chats, err := f.svc.List(t.Context(), 1, KindChat)
	if err != nil || len(chats) != 1 || chats[0].ID != c1.ID {
		t.Errorf("List(user1, chat) = %+v, %v", chats, err)
	}
	embeddings, err := f.svc.List(t.Context(), 1, KindEmbedding)
	if err != nil || len(embeddings) != 1 || embeddings[0].ID != e1.ID {
		t.Errorf("List(user1, embedding) = %+v, %v", embeddings, err)
	}
	other, err := f.svc.List(t.Context(), 2, "")
	if err != nil || len(other) != 1 || other[0].ID != c2.ID {
		t.Errorf("List(user2) = %+v, %v", other, err)
	}
	_, err = f.svc.List(t.Context(), 1, "vision")
	requireMCAppError(t, err, 400, response.CodeValidationFailed)

	empty, err := f.svc.List(t.Context(), 999, "")
	if err != nil {
		t.Fatalf("List(empty) error = %v", err)
	}
	if empty == nil {
		t.Fatal("List(empty) = nil, want non-nil empty slice")
	}
	rawEmpty, _ := json.Marshal(empty)
	if string(rawEmpty) != "[]" {
		t.Errorf("List(empty) JSON = %s, want []", rawEmpty)
	}

	// Ownership: user cannot see or fetch another user's config.
	_, err = f.svc.Get(t.Context(), 2, c1.ID)
	requireMCAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.Get(t.Context(), 1, 999)
	requireMCAppError(t, err, 404, response.CodeNotFound)
	got, err := f.svc.Get(t.Context(), 1, c1.ID)
	if err != nil || got.ID != c1.ID {
		t.Errorf("Get(owner) = %+v, %v", got, err)
	}
}

func TestServiceUpdate(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)

	created, err := f.svc.Create(t.Context(), 1, CreateRequest{
		Name:     "chat",
		Kind:     KindChat,
		Provider: ProviderOpenAICompatible,
		BaseURL:  strPtr("https://api.example.com/v1"),
		Model:    "model-a",
		APIKey:   "sk-original-1111",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	originalCipher := f.repo.raw(created.ID).APIKeyCipher

	dims := 4
	updated, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{
		Name:     strPtr("renamed"),
		Model:    strPtr("model-b"),
		BaseURL:  strPtr("https://api2.example.com/v1"),
		Provider: strPtr(ProviderDeepSeek),
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Name != "renamed" || updated.Model != "model-b" || updated.BaseURL != "https://api2.example.com/v1" || updated.Provider != ProviderDeepSeek {
		t.Errorf("Update() = %+v", updated)
	}
	if updated.APIKeyLast4 != "1111" || updated.APIKeyMasked != "sk-****1111" {
		t.Errorf("apiKey changed unexpectedly: %+v", updated)
	}
	if f.repo.raw(created.ID).APIKeyCipher != originalCipher {
		t.Error("apiKey ciphertext changed when apiKey was omitted")
	}
	if updated.CreatedAt != created.CreatedAt {
		t.Errorf("CreatedAt changed: %q -> %q", created.CreatedAt, updated.CreatedAt)
	}

	// Updating apiKey re-encrypts and changes last4/mask.
	withKey, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{APIKey: strPtr("sk-rotated-9876")})
	if err != nil {
		t.Fatalf("Update(apiKey) error = %v", err)
	}
	if withKey.APIKeyLast4 != "9876" || withKey.APIKeyMasked != "sk-****9876" {
		t.Errorf("mask after key change = %q/%q", withKey.APIKeyMasked, withKey.APIKeyLast4)
	}
	plain, err := f.cipher.Decrypt(f.repo.raw(created.ID).APIKeyCipher)
	if err != nil || plain != "sk-rotated-9876" {
		t.Errorf("new cipher decrypts to %q, %v", plain, err)
	}

	// Explicit deepseek empty baseUrl resets to the default.
	reset, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{BaseURL: strPtr("")})
	if err != nil || reset.BaseURL != DefaultDeepSeekBaseURL {
		t.Errorf("Update(reset baseUrl) = %q, %v", reset.BaseURL, err)
	}
	// openai_compatible with empty baseUrl is rejected.
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Provider: strPtr(ProviderOpenAICompatible), BaseURL: strPtr("")})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)

	// chat does not accept dimensions.
	err = nil
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Dimensions: &dims})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)

	// Validation errors.
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Name: strPtr("")})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Model: strPtr("")})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{APIKey: strPtr("  ")})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Provider: strPtr("bad")})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{BaseURL: strPtr("ftp://x")})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)

	// Duplicate name.
	if _, err := f.svc.Create(t.Context(), 1, validChatCreate("other", "sk-222222")); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Name: strPtr("other")})
	requireMCAppError(t, err, 409, response.CodeConflict)

	// Unknown / foreign config.
	_, err = f.svc.Update(t.Context(), 2, created.ID, UpdateRequest{Name: strPtr("x")})
	requireMCAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.Update(t.Context(), 1, 999, UpdateRequest{Name: strPtr("x")})
	requireMCAppError(t, err, 404, response.CodeNotFound)

	// Empty update is a no-op.
	same, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{})
	if err != nil || same.Name != "renamed" {
		t.Errorf("Update(empty) = %+v, %v", same, err)
	}
}

func TestServiceUpdateEmbeddingDimensions(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	created, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed", "sk-embed-1234"))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	updated, err := f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Dimensions: intPtr(768)})
	if err != nil || updated.Dimensions == nil || *updated.Dimensions != 768 {
		t.Fatalf("Update(dimensions) = %+v, %v", updated, err)
	}
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Dimensions: intPtr(0)})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.Update(t.Context(), 1, created.ID, UpdateRequest{Dimensions: intPtr(8193)})
	requireMCAppError(t, err, 400, response.CodeValidationFailed)
}

func TestServiceUpdateIsDefaultIsScopedByUserAndKind(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)

	a, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "a", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "k1", IsDefault: true})
	if err != nil {
		t.Fatalf("Create(a) error = %v", err)
	}
	b, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "b", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "k2"})
	if err != nil {
		t.Fatalf("Create(b) error = %v", err)
	}
	e, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "e", Kind: KindEmbedding, Provider: ProviderOpenAICompatible, BaseURL: strPtr("https://e.com/v1"), Model: "m", APIKey: "k3", Dimensions: intPtr(8), IsDefault: true})
	if err != nil {
		t.Fatalf("Create(e) error = %v", err)
	}
	other, err := f.svc.Create(t.Context(), 2, CreateRequest{Name: "a", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "k4", IsDefault: true})
	if err != nil {
		t.Fatalf("Create(other) error = %v", err)
	}

	check := func(label string, want map[int64]bool) {
		t.Helper()
		for id, wantDefault := range want {
			got, err := f.svc.Get(t.Context(), f.repo.raw(id).UserID, id)
			if err != nil {
				t.Fatalf("%s: Get(%d) error = %v", label, id, err)
			}
			if got.IsDefault != wantDefault {
				t.Errorf("%s: config %d IsDefault = %v, want %v", label, id, got.IsDefault, wantDefault)
			}
		}
	}
	check("initial", map[int64]bool{a.ID: true, b.ID: false, e.ID: true, other.ID: true})

	// Creating a second default chat for user 1 clears a, leaves embedding and user 2 untouched.
	bDefault, err := f.svc.Update(t.Context(), 1, b.ID, UpdateRequest{IsDefault: boolPtr(true)})
	if err != nil || !bDefault.IsDefault {
		t.Fatalf("Update(b default) = %+v, %v", bDefault, err)
	}
	check("after b default", map[int64]bool{a.ID: false, b.ID: true, e.ID: true, other.ID: true})

	// Making a default again clears b.
	if _, err := f.svc.Update(t.Context(), 1, a.ID, UpdateRequest{IsDefault: boolPtr(true)}); err != nil {
		t.Fatalf("Update(a default) error = %v", err)
	}
	check("after a default", map[int64]bool{a.ID: true, b.ID: false, e.ID: true, other.ID: true})

	// Creating through Create() with IsDefault clears existing default of same kind only.
	c, err := f.svc.Create(t.Context(), 1, CreateRequest{Name: "c", Kind: KindChat, Provider: ProviderDeepSeek, Model: "m", APIKey: "k5", IsDefault: true})
	if err != nil {
		t.Fatalf("Create(c) error = %v", err)
	}
	check("after c default create", map[int64]bool{a.ID: false, b.ID: false, c.ID: true, e.ID: true, other.ID: true})

	// Setting isDefault=false does not promote another config.
	if _, err := f.svc.Update(t.Context(), 1, c.ID, UpdateRequest{IsDefault: boolPtr(false)}); err != nil {
		t.Fatalf("Update(c not default) error = %v", err)
	}
	check("after c cleared", map[int64]bool{a.ID: false, b.ID: false, c.ID: false, e.ID: true, other.ID: true})
}

func TestServiceDelete(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	created, err := f.svc.Create(t.Context(), 1, validChatCreate("chat", "sk-12345678"))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	// Foreign user cannot delete.
	err = f.svc.Delete(t.Context(), 2, created.ID)
	requireMCAppError(t, err, 404, response.CodeNotFound)
	if _, err := f.svc.Get(t.Context(), 1, created.ID); err != nil {
		t.Fatalf("config disappeared after foreign delete: %v", err)
	}

	err = f.svc.Delete(t.Context(), 1, 999)
	requireMCAppError(t, err, 404, response.CodeNotFound)

	if err := f.svc.Delete(t.Context(), 1, created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	_, err = f.svc.Get(t.Context(), 1, created.ID)
	requireMCAppError(t, err, 404, response.CodeNotFound)
	if err := f.svc.Delete(t.Context(), 1, created.ID); err == nil {
		t.Error("second Delete() error = nil, want 40401")
	}
}

func boolPtr(b bool) *bool { return &b }

func TestServiceConnectivityTest(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	chatCfg, err := f.svc.Create(t.Context(), 1, validChatCreate("chat", "sk-chat-secret-abcd"))
	if err != nil {
		t.Fatalf("Create(chat) error = %v", err)
	}
	embCfg, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed", "sk-embed-secret-1234"))
	if err != nil {
		t.Fatalf("Create(embedding) error = %v", err)
	}

	// Chat success.
	result, err := f.svc.Test(t.Context(), 1, chatCfg.ID)
	if err != nil {
		t.Fatalf("Test(chat) error = %v", err)
	}
	if !result.OK || result.Model != "deepseek-chat" || result.Error != "" || result.LatencyMs < 0 {
		t.Errorf("Test(chat) = %+v", result)
	}
	if len(f.chat.calls) != 1 {
		t.Fatalf("chat calls = %d, want 1", len(f.chat.calls))
	}
	call := f.chat.calls[0]
	if call.User != "ping" || call.MaxTokens != 1 || call.Model != "deepseek-chat" ||
		call.BaseURL != DefaultDeepSeekBaseURL || call.APIKey != "sk-chat-secret-abcd" {
		t.Errorf("chat call = %+v", call)
	}
	if call.SessionID != "ses_flowpilot_test_1" {
		t.Errorf("chat session id = %q, want ses_flowpilot_test_1", call.SessionID)
	}

	// Chat failure is reported as ok=false with a readable reason, not an HTTP error.
	f.chat.setErr(&aiclient.APIError{StatusCode: 401, Message: "invalid api key"})
	result, err = f.svc.Test(t.Context(), 1, chatCfg.ID)
	if err != nil {
		t.Fatalf("Test(chat failure) returned error = %v, want nil", err)
	}
	if result.OK || result.Error != "认证失败（401）：API Key 无效" {
		t.Errorf("Test(chat failure) = %+v", result)
	}
	if strings.Contains(result.Error, "sk-chat-secret") {
		t.Errorf("error leaks api key: %q", result.Error)
	}

	f.chat.setErr(errors.New("dial tcp: connection refused"))
	result, err = f.svc.Test(t.Context(), 1, chatCfg.ID)
	if err != nil || result.OK || result.Error != "无法连接到模型服务" {
		t.Errorf("Test(chat network failure) = %+v, %v", result, err)
	}

	// Embedding success.
	result, err = f.svc.Test(t.Context(), 1, embCfg.ID)
	if err != nil {
		t.Fatalf("Test(embedding) error = %v", err)
	}
	if !result.OK || result.Model != "BAAI/bge-m3" || result.Error != "" {
		t.Errorf("Test(embedding) = %+v", result)
	}
	if len(f.embedder.calls) != 1 {
		t.Fatalf("embedder calls = %d, want 1", len(f.embedder.calls))
	}
	embCall := f.embedder.calls[0]
	if len(embCall.texts) != 1 || embCall.texts[0] != "ping" {
		t.Errorf("embedding texts = %v, want [ping]", embCall.texts)
	}
	if embCall.cfg.APIKey != "sk-embed-secret-1234" || embCall.cfg.Dimensions != 1024 ||
		embCall.cfg.Model != "BAAI/bge-m3" || embCall.cfg.BaseURL != "https://api.siliconflow.cn/v1" {
		t.Errorf("embedding cfg = %+v", embCall.cfg)
	}

	// Embedding failure.
	f.embedder.err = &aiclient.APIError{StatusCode: 500, Message: "boom"}
	result, err = f.svc.Test(t.Context(), 1, embCfg.ID)
	if err != nil || result.OK || !strings.Contains(result.Error, "模型服务暂时不可用（500）") {
		t.Errorf("Test(embedding failure) = %+v, %v", result, err)
	}

	// Ownership: other users get 40401 and the provider is not called.
	callsBefore := len(f.chat.calls)
	_, err = f.svc.Test(t.Context(), 2, chatCfg.ID)
	requireMCAppError(t, err, 404, response.CodeNotFound)
	_, err = f.svc.Test(t.Context(), 1, 999)
	requireMCAppError(t, err, 404, response.CodeNotFound)
	if len(f.chat.calls) != callsBefore {
		t.Error("provider was called for a config the user does not own")
	}
}

func TestServiceOpenCodeGoProvider(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)

	chat, err := f.svc.Create(t.Context(), 1, CreateRequest{
		Name:     "OpenCode Go 对话",
		Kind:     KindChat,
		Provider: ProviderOpenCodeGo,
		Model:    "deepseek-v4.1-flash",
		APIKey:   "oc_sk-chat-1234",
	})
	if err != nil {
		t.Fatalf("Create(opencode_go chat) error = %v", err)
	}
	if chat.Provider != ProviderOpenCodeGo || chat.BaseURL != DefaultOpenCodeGoBaseURL {
		t.Errorf("chat = %+v, want provider opencode_go with default baseUrl", chat)
	}

	embed, err := f.svc.Create(t.Context(), 1, CreateRequest{
		Name:       "OpenCode Go 向量",
		Kind:       KindEmbedding,
		Provider:   ProviderOpenCodeGo,
		Model:      "text-embedding-3-small",
		APIKey:     "oc_sk-embed-5678",
		Dimensions: intPtr(1536),
	})
	if err != nil {
		t.Fatalf("Create(opencode_go embedding) error = %v", err)
	}
	if embed.Provider != ProviderOpenCodeGo || embed.BaseURL != DefaultOpenCodeGoBaseURL || embed.Dimensions == nil || *embed.Dimensions != 1536 {
		t.Errorf("embedding = %+v, want provider opencode_go with default baseUrl", embed)
	}

	// Explicit baseUrl is preserved for opencode_go.
	custom, err := f.svc.Create(t.Context(), 1, CreateRequest{
		Name:     "OpenCode Go 自定义地址",
		Kind:     KindChat,
		Provider: ProviderOpenCodeGo,
		BaseURL:  strPtr("https://gateway.example.com/go/openai/v1"),
		Model:    "kimi-k3",
		APIKey:   "oc_sk-chat-9999",
	})
	if err != nil {
		t.Fatalf("Create(opencode_go custom baseUrl) error = %v", err)
	}
	if custom.BaseURL != "https://gateway.example.com/go/openai/v1" {
		t.Errorf("custom baseUrl = %q", custom.BaseURL)
	}

	// Connectivity test uses the stored provider/baseUrl and a stable session ID.
	if _, err := f.svc.Test(t.Context(), 1, chat.ID); err != nil {
		t.Fatalf("Test(opencode_go chat) error = %v", err)
	}
	if len(f.chat.calls) != 1 {
		t.Fatalf("chat calls = %d, want 1", len(f.chat.calls))
	}
	call := f.chat.calls[0]
	if call.Provider != ProviderOpenCodeGo || call.BaseURL != DefaultOpenCodeGoBaseURL ||
		call.SessionID != "ses_flowpilot_test_1" {
		t.Errorf("opencode_go chat call = %+v", call)
	}

	// Connectivity test for opencode_go embedding passes provider/baseUrl/dimensions.
	if _, err := f.svc.Test(t.Context(), 1, embed.ID); err != nil {
		t.Fatalf("Test(opencode_go embedding) error = %v", err)
	}
	if len(f.embedder.calls) != 1 {
		t.Fatalf("embedder calls = %d, want 1", len(f.embedder.calls))
	}
	embedCall := f.embedder.calls[0]
	if embedCall.cfg.Provider != ProviderOpenCodeGo || embedCall.cfg.BaseURL != DefaultOpenCodeGoBaseURL ||
		embedCall.cfg.APIKey != "oc_sk-embed-5678" || embedCall.cfg.Model != "text-embedding-3-small" ||
		embedCall.cfg.Dimensions != 1536 {
		t.Errorf("opencode_go embedding call = %+v", embedCall.cfg)
	}
	if len(embedCall.texts) != 1 || embedCall.texts[0] != "ping" {
		t.Errorf("opencode_go embedding texts = %v, want [ping]", embedCall.texts)
	}

	// Updating to opencode_go with an empty baseUrl resets to its default.
	reset, err := f.svc.Update(t.Context(), 1, custom.ID, UpdateRequest{
		Provider: strPtr(ProviderOpenCodeGo),
		BaseURL:  strPtr(""),
	})
	if err != nil || reset.BaseURL != DefaultOpenCodeGoBaseURL {
		t.Errorf("Update(reset opencode_go baseUrl) = %q, %v", reset.BaseURL, err)
	}
}

func TestServiceChatModelConfigIDs(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	chat, err := f.svc.Create(t.Context(), 1, validChatCreate("chat", "sk-12345678"))
	if err != nil {
		t.Fatalf("Create(chat) error = %v", err)
	}
	if _, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed", "sk-embed-1234")); err != nil {
		t.Fatalf("Create(embedding) error = %v", err)
	}
	other, err := f.svc.Create(t.Context(), 2, validChatCreate("other", "sk-other-1234"))
	if err != nil {
		t.Fatalf("Create(other) error = %v", err)
	}

	ids, err := f.svc.ChatModelConfigIDs(t.Context(), 1)
	if err != nil {
		t.Fatalf("ChatModelConfigIDs() error = %v", err)
	}
	if len(ids) != 1 {
		t.Fatalf("ids = %v, want only chat config %d", ids, chat.ID)
	}
	if _, ok := ids[chat.ID]; !ok {
		t.Errorf("ids = %v, missing chat config %d", ids, chat.ID)
	}
	if _, ok := ids[other.ID]; ok {
		t.Errorf("ids = %v, should not include other user's config", ids)
	}

	empty, err := f.svc.ChatModelConfigIDs(t.Context(), 999)
	if err != nil || len(empty) != 0 {
		t.Errorf("ChatModelConfigIDs(empty) = %v, %v", empty, err)
	}
}

func TestMaskAPIKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		key        string
		wantMasked string
		wantLast4  string
	}{
		{key: "", wantMasked: "****", wantLast4: ""},
		{key: "a", wantMasked: "****a", wantLast4: "a"},
		{key: "abcd", wantMasked: "****abcd", wantLast4: "abcd"},
		{key: "abcde", wantMasked: "****bcde", wantLast4: "bcde"},
		{key: "1234567", wantMasked: "****4567", wantLast4: "4567"},
		{key: "12345678", wantMasked: "123****5678", wantLast4: "5678"},
		{key: "sk-1234567890abcd", wantMasked: "sk-****abcd", wantLast4: "abcd"},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()
			masked, last4 := maskAPIKey(tt.key)
			if masked != tt.wantMasked || last4 != tt.wantLast4 {
				t.Errorf("maskAPIKey(%q) = %q, %q; want %q, %q", tt.key, masked, last4, tt.wantMasked, tt.wantLast4)
			}
		})
	}
}
