package modelconfig

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

type fakeRefChecker struct {
	mu    sync.Mutex
	ids   []int64
	inUse bool
	err   error
}

func (f *fakeRefChecker) IsEmbeddingModelInUse(_ context.Context, modelConfigID int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, modelConfigID)
	if f.err != nil {
		return false, f.err
	}
	return f.inUse, nil
}

func TestResolveChatConfig(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	chat, err := f.svc.Create(t.Context(), 1, validChatCreate("chat", "sk-chat-secret-1234"))
	if err != nil {
		t.Fatal(err)
	}
	embed, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed", "sk-embed-secret-5678"))
	if err != nil {
		t.Fatal(err)
	}

	provider, baseURL, model, key, found, err := f.svc.ResolveChatConfig(t.Context(), 1, chat.ID)
	if err != nil || !found {
		t.Fatalf("ResolveChatConfig = found %v err %v", found, err)
	}
	if provider != ProviderDeepSeek || baseURL != DefaultDeepSeekBaseURL || model != "deepseek-chat" || key != "sk-chat-secret-1234" {
		t.Fatalf("resolved = %q %q %q %q", provider, baseURL, model, key)
	}

	// Foreign owner, missing config and non-chat kind all yield found=false.
	if _, _, _, _, found, err := f.svc.ResolveChatConfig(t.Context(), 2, chat.ID); err != nil || found {
		t.Fatalf("foreign = found %v err %v", found, err)
	}
	if _, _, _, _, found, err := f.svc.ResolveChatConfig(t.Context(), 1, 9999); err != nil || found {
		t.Fatalf("missing = found %v err %v", found, err)
	}
	if _, _, _, _, found, err := f.svc.ResolveChatConfig(t.Context(), 1, embed.ID); err != nil || found {
		t.Fatalf("embedding kind = found %v err %v", found, err)
	}
}

func TestResolveEmbeddingConfig(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	embed, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed", "sk-embed-secret-5678"))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := f.svc.Create(t.Context(), 1, validChatCreate("chat", "sk-chat-secret-1234"))
	if err != nil {
		t.Fatal(err)
	}

	provider, baseURL, model, key, dims, found, err := f.svc.ResolveEmbeddingConfig(t.Context(), embed.ID)
	if err != nil || !found {
		t.Fatalf("ResolveEmbeddingConfig = found %v err %v", found, err)
	}
	if provider != ProviderOpenAICompatible || baseURL != "https://api.siliconflow.cn/v1" || model != "BAAI/bge-m3" || key != "sk-embed-secret-5678" || dims != 1024 {
		t.Fatalf("resolved = %q %q %q %q dims %d", provider, baseURL, model, key, dims)
	}

	// Runtime resolution by ID does not filter by owner (used by workers after
	// ownership was established by the KB FK); wrong kind / missing => false.
	if _, _, _, _, _, found, err := f.svc.ResolveEmbeddingConfig(t.Context(), chat.ID); err != nil || found {
		t.Fatalf("chat kind = found %v err %v", found, err)
	}
	if _, _, _, _, _, found, err := f.svc.ResolveEmbeddingConfig(t.Context(), 9999); err != nil || found {
		t.Fatalf("missing = found %v err %v", found, err)
	}
	// Embedding config with dimensions cleared is unusable.
	raw := f.repo.items[embed.ID]
	zeroDims := 0
	raw.Dimensions = &zeroDims
	if _, _, _, _, _, found, err := f.svc.ResolveEmbeddingConfig(t.Context(), embed.ID); err != nil || found {
		t.Fatalf("zero dims = found %v err %v", found, err)
	}
	raw.Dimensions = nil
	if _, _, _, _, _, found, err := f.svc.ResolveEmbeddingConfig(t.Context(), embed.ID); err != nil || found {
		t.Fatalf("nil dims = found %v err %v", found, err)
	}
}

func TestGetEmbeddingModel(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	embed, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed", "sk-embed-secret-5678"))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := f.svc.Create(t.Context(), 1, validChatCreate("chat", "sk-chat-secret-1234"))
	if err != nil {
		t.Fatal(err)
	}

	info, err := f.svc.GetEmbeddingModel(t.Context(), 1, embed.ID)
	if err != nil {
		t.Fatalf("GetEmbeddingModel: %v", err)
	}
	if info.ID != embed.ID || info.Name != "embed" || info.Provider != ProviderOpenAICompatible ||
		info.BaseURL != "https://api.siliconflow.cn/v1" || info.Model != "BAAI/bge-m3" ||
		info.APIKey != "sk-embed-secret-5678" || info.Dimensions != 1024 {
		t.Fatalf("info = %+v", info)
	}
	if _, err := f.svc.GetEmbeddingModel(t.Context(), 2, embed.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.GetEmbeddingModel(t.Context(), 1, chat.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("chat kind err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.GetEmbeddingModel(t.Context(), 1, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v, want ErrNotFound", err)
	}
}

func TestDeleteProtectedByKnowledgeBaseReference(t *testing.T) {
	t.Parallel()
	f := newMCFixture(t)
	embed, err := f.svc.Create(t.Context(), 1, validEmbeddingCreate("embed", "sk-embed-secret-5678"))
	if err != nil {
		t.Fatal(err)
	}
	checker := &fakeRefChecker{inUse: true}
	f.svc.SetEmbeddingModelReferenceChecker(checker)

	err = f.svc.Delete(t.Context(), 1, embed.ID)
	requireMCAppError(t, err, http.StatusConflict, response.CodeConflict)
	if len(checker.ids) != 1 || checker.ids[0] != embed.ID {
		t.Fatalf("checker ids = %v", checker.ids)
	}
	if _, err := f.svc.Get(t.Context(), 1, embed.ID); err != nil {
		t.Fatalf("referenced config must not be deleted: %v", err)
	}

	// Checker error aborts deletion.
	checker.inUse = false
	checker.err = errors.New("db down")
	if err := f.svc.Delete(t.Context(), 1, embed.ID); err == nil {
		t.Fatal("delete should fail when reference check fails")
	}
	if _, err := f.svc.Get(t.Context(), 1, embed.ID); err != nil {
		t.Fatalf("config must remain after checker error: %v", err)
	}

	// Not referenced -> delete succeeds.
	checker.err = nil
	if err := f.svc.Delete(t.Context(), 1, embed.ID); err != nil {
		t.Fatalf("delete unreferenced: %v", err)
	}
	if _, err := f.svc.Get(t.Context(), 1, embed.ID); err == nil {
		t.Fatal("config should be deleted")
	}
}
