package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
	"github.com/zhian9/FlowPilot/backend/internal/platform/qdrant"
)

// ---------- fakes ----------

type fakeChatClient struct {
	lastReq aiclient.ChatRequest
	calls   int
	resp    aiclient.ChatResponse
	err     error
}

func (f *fakeChatClient) Chat(_ context.Context, req aiclient.ChatRequest) (aiclient.ChatResponse, error) {
	f.calls++
	f.lastReq = req
	return f.resp, f.err
}

type fakeChatConfigs struct {
	lastOwnerID int64
	lastModelID int64
	calls       int
	provider    string
	baseURL     string
	model       string
	apiKey      string
	found       bool
	err         error
}

func (f *fakeChatConfigs) ResolveChatConfig(_ context.Context, ownerID, modelConfigID int64) (string, string, string, string, bool, error) {
	f.calls++
	f.lastOwnerID = ownerID
	f.lastModelID = modelConfigID
	if f.err != nil {
		return "", "", "", "", false, f.err
	}
	if !f.found {
		return "", "", "", "", false, nil
	}
	return f.provider, f.baseURL, f.model, f.apiKey, true, nil
}

type fakeKnowledgeResolver struct {
	lastKBID   int64
	lastOwner  int64
	calls      int
	collection string
	modelID    int64
	found      bool
	err        error
}

func (f *fakeKnowledgeResolver) ResolveForRun(_ context.Context, knowledgeBaseID, ownerID int64) (string, int64, bool, error) {
	f.calls++
	f.lastKBID = knowledgeBaseID
	f.lastOwner = ownerID
	if f.err != nil {
		return "", 0, false, f.err
	}
	if !f.found {
		return "", 0, false, nil
	}
	return f.collection, f.modelID, true, nil
}

type fakeEmbedConfigs struct {
	lastModelID int64
	calls       int
	provider    string
	baseURL     string
	model       string
	apiKey      string
	dimensions  int
	found       bool
	err         error
}

func (f *fakeEmbedConfigs) ResolveEmbeddingConfig(_ context.Context, modelConfigID int64) (string, string, string, string, int, bool, error) {
	f.calls++
	f.lastModelID = modelConfigID
	if f.err != nil {
		return "", "", "", "", 0, false, f.err
	}
	if !f.found {
		return "", "", "", "", 0, false, nil
	}
	return f.provider, f.baseURL, f.model, f.apiKey, f.dimensions, true, nil
}

type fakeNodeEmbedder struct {
	lastCfg   aiclient.EmbedConfig
	lastTexts []string
	calls     int
	vectors   [][]float32
	err       error
}

func (f *fakeNodeEmbedder) Embed(_ context.Context, cfg aiclient.EmbedConfig, texts []string) ([][]float32, error) {
	f.calls++
	f.lastCfg = cfg
	f.lastTexts = append([]string(nil), texts...)
	if f.err != nil {
		return nil, f.err
	}
	return f.vectors, nil
}

type fakeVectorSearcher struct {
	lastCollection string
	lastVector     []float32
	lastLimit      int
	lastThreshold  float64
	lastKBID       int64
	calls          int
	points         []qdrant.ScoredPoint
	err            error
}

func (f *fakeVectorSearcher) Search(_ context.Context, collection string, vector []float32, limit int, scoreThreshold float64, kbID int64) ([]qdrant.ScoredPoint, error) {
	f.calls++
	f.lastCollection = collection
	f.lastVector = vector
	f.lastLimit = limit
	f.lastThreshold = scoreThreshold
	f.lastKBID = kbID
	if f.err != nil {
		return nil, f.err
	}
	return f.points, nil
}

// ---------- LLM tests ----------

func TestLLMExecutorMetadata(t *testing.T) {
	ex := NewLLM(&fakeChatClient{}, &fakeChatConfigs{})
	if ex.Type() != definition.NodeTypeLLM {
		t.Fatalf("Type = %q", ex.Type())
	}
	if ex.DefaultTimeout() != 120*time.Second {
		t.Fatalf("DefaultTimeout = %v", ex.DefaultTimeout())
	}
	if errs := ex.Validate(definition.Node{}, &definition.ValidateContext{}); len(errs) != 0 {
		t.Fatalf("Validate = %v", errs)
	}
}

func TestLLMExecutorSuccess(t *testing.T) {
	chat := &fakeChatClient{resp: aiclient.ChatResponse{Text: "the answer", PromptTokens: 12, CompletionTokens: 8}}
	configs := &fakeChatConfigs{provider: "deepseek", baseURL: "https://api.deepseek.com", model: "deepseek-chat", apiKey: "sk-x", found: true}
	ex := NewLLM(chat, configs)
	node := definition.Node{
		ID: "llm_1", Type: definition.NodeTypeLLM,
		Config: &definition.LLMConfig{
			ModelConfigID: 5,
			SystemPrompt:  "你是助手 {{ start.n }}",
			UserPrompt:    "问题：{{ start.q }}",
			Temperature:   0.3,
			MaxTokens:     200,
		},
	}
	var logs []struct {
		level  string
		msg    string
		fields map[string]any
	}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{
		RunID: 42, Node: node, OwnerID: 77, Scope: testScope(),
		Log: func(level, msg string, fields map[string]any) {
			logs = append(logs, struct {
				level  string
				msg    string
				fields map[string]any
			}{level, msg, fields})
		},
	})
	if err != nil {
		t.Fatalf("Execute err = %v", err)
	}
	if res.Output["text"] != "the answer" {
		t.Fatalf("output = %v", res.Output)
	}
	if res.Input["modelConfigId"] != int64(5) || res.Input["systemPrompt"] != "你是助手 7" || res.Input["userPrompt"] != "问题：hello" ||
		res.Input["temperature"] != 0.3 || res.Input["maxTokens"] != 200 {
		t.Fatalf("input = %v", res.Input)
	}
	if len(res.Input) != 5 {
		t.Fatalf("input should have exactly 5 keys, got %v", res.Input)
	}
	if configs.lastOwnerID != 77 || configs.lastModelID != 5 {
		t.Fatalf("resolver args = owner %d model %d", configs.lastOwnerID, configs.lastModelID)
	}
	if chat.lastReq.Provider != "deepseek" || chat.lastReq.BaseURL != "https://api.deepseek.com" || chat.lastReq.APIKey != "sk-x" ||
		chat.lastReq.Model != "deepseek-chat" || chat.lastReq.System != "你是助手 7" || chat.lastReq.User != "问题：hello" ||
		chat.lastReq.SessionID != "ses_flowpilot_42_llm_1" ||
		chat.lastReq.Temperature != 0.3 || chat.lastReq.MaxTokens != 200 {
		t.Fatalf("chat request = %+v", chat.lastReq)
	}
	if len(logs) != 1 || logs[0].level != "info" || logs[0].msg != "LLM 调用完成" {
		t.Fatalf("logs = %+v", logs)
	}
	if logs[0].fields["promptTokens"] != 12 || logs[0].fields["completionTokens"] != 8 || logs[0].fields["totalTokens"] != 20 {
		t.Fatalf("log fields = %+v", logs[0].fields)
	}
	if logs[0].fields["modelConfigId"] != int64(5) || logs[0].fields["model"] != "deepseek-chat" {
		t.Fatalf("log fields = %+v", logs[0].fields)
	}
	// Logging must not leak the API key.
	raw, _ := json.Marshal(logs)
	if strings.Contains(string(raw), "sk-x") {
		t.Fatalf("log leaked api key: %s", raw)
	}
}

func TestLLMExecutorEmptySystemPrompt(t *testing.T) {
	chat := &fakeChatClient{resp: aiclient.ChatResponse{Text: "ok"}}
	configs := &fakeChatConfigs{found: true, provider: "openai_compatible"}
	ex := NewLLM(chat, configs)
	node := definition.Node{ID: "llm", Type: definition.NodeTypeLLM, Config: &definition.LLMConfig{
		ModelConfigID: 1, SystemPrompt: "", UserPrompt: "hi",
	}}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 1})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if res.Input["systemPrompt"] != "" || chat.lastReq.System != "" {
		t.Fatalf("system prompt should be empty: input=%v req=%+v", res.Input, chat.lastReq)
	}
	// Nil Log callback must be tolerated.
	if _, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 1}); err != nil {
		t.Fatalf("nil log err = %v", err)
	}
}

func TestLLMExecutorModelConfigNotFound(t *testing.T) {
	chat := &fakeChatClient{}
	ex := NewLLM(chat, &fakeChatConfigs{found: false})
	node := definition.Node{ID: "llm", Type: definition.NodeTypeLLM, Config: &definition.LLMConfig{
		ModelConfigID: 99, UserPrompt: "hi",
	}}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 5})
	var nerr *engine.NodeError
	if !errors.As(err, &nerr) {
		t.Fatalf("err = %v, want NodeError", err)
	}
	if nerr.Code != engine.CodeModelConfigNotFound || nerr.Retryable {
		t.Fatalf("NodeError = %+v", nerr)
	}
	if chat.calls != 0 {
		t.Fatalf("chat should not be called")
	}
	if res.Input["modelConfigId"] != int64(99) {
		t.Fatalf("input should be recorded, got %v", res.Input)
	}
}

func TestLLMExecutorErrors(t *testing.T) {
	node := definition.Node{ID: "llm", Type: definition.NodeTypeLLM, Config: &definition.LLMConfig{
		ModelConfigID: 1, UserPrompt: "hi",
	}}
	tests := []struct {
		name      string
		setup     func() (*LLMExecutor, context.Context)
		wantCode  string
		retryable bool
	}{
		{
			name: "resolver error retryable",
			setup: func() (*LLMExecutor, context.Context) {
				return NewLLM(&fakeChatClient{}, &fakeChatConfigs{err: errors.New("db down")}), context.Background()
			},
			wantCode: engine.CodeLLMCallFailed, retryable: true,
		},
		{
			name: "401 non retryable",
			setup: func() (*LLMExecutor, context.Context) {
				return NewLLM(&fakeChatClient{err: &aiclient.APIError{StatusCode: 401, Message: "unauthorized"}}, &fakeChatConfigs{found: true}), context.Background()
			},
			wantCode: engine.CodeLLMCallFailed, retryable: false,
		},
		{
			name: "400 non retryable",
			setup: func() (*LLMExecutor, context.Context) {
				return NewLLM(&fakeChatClient{err: &aiclient.APIError{StatusCode: 400, Message: "bad request"}}, &fakeChatConfigs{found: true}), context.Background()
			},
			wantCode: engine.CodeLLMCallFailed, retryable: false,
		},
		{
			name: "429 retryable",
			setup: func() (*LLMExecutor, context.Context) {
				return NewLLM(&fakeChatClient{err: &aiclient.APIError{StatusCode: 429, Message: "rate limit"}}, &fakeChatConfigs{found: true}), context.Background()
			},
			wantCode: engine.CodeLLMCallFailed, retryable: true,
		},
		{
			name: "500 retryable",
			setup: func() (*LLMExecutor, context.Context) {
				return NewLLM(&fakeChatClient{err: &aiclient.APIError{StatusCode: 500, Message: "oops"}}, &fakeChatConfigs{found: true}), context.Background()
			},
			wantCode: engine.CodeLLMCallFailed, retryable: true,
		},
		{
			name: "network error retryable",
			setup: func() (*LLMExecutor, context.Context) {
				return NewLLM(&fakeChatClient{err: errors.New("dial tcp: connection refused")}, &fakeChatConfigs{found: true}), context.Background()
			},
			wantCode: engine.CodeLLMCallFailed, retryable: true,
		},
		{
			name: "template syntax error",
			setup: func() (*LLMExecutor, context.Context) {
				bad := definition.Node{ID: "llm", Type: definition.NodeTypeLLM, Config: &definition.LLMConfig{
					ModelConfigID: 1, UserPrompt: "{{ unclosed",
				}}
				_ = bad
				return NewLLM(&fakeChatClient{}, &fakeChatConfigs{found: true}), context.Background()
			},
			wantCode: engine.CodeTemplateSyntax, retryable: false,
		},
		{
			name: "context canceled raw error",
			setup: func() (*LLMExecutor, context.Context) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return NewLLM(&fakeChatClient{err: context.Canceled}, &fakeChatConfigs{found: true}), ctx
			},
			wantCode: "", retryable: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ex, ctx := tc.setup()
			n := node
			if tc.wantCode == engine.CodeTemplateSyntax {
				n = definition.Node{ID: "llm", Type: definition.NodeTypeLLM, Config: &definition.LLMConfig{
					ModelConfigID: 1, UserPrompt: "{{ unclosed",
				}}
			}
			res, err := ex.Execute(ctx, engine.NodeRequest{Node: n, OwnerID: 1})
			if tc.wantCode == "" {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("err = %v, want context.Canceled", err)
				}
				return
			}
			var nerr *engine.NodeError
			if !errors.As(err, &nerr) {
				t.Fatalf("err = %v, want NodeError", err)
			}
			if nerr.Code != tc.wantCode || nerr.Retryable != tc.retryable {
				t.Fatalf("NodeError = %+v, want code %s retryable %v", nerr, tc.wantCode, tc.retryable)
			}
			if tc.wantCode == engine.CodeLLMCallFailed && res.Input == nil {
				t.Fatalf("input should be recorded on LLM failure")
			}
		})
	}
}

func TestLLMExecutorInvalidConfig(t *testing.T) {
	ex := NewLLM(&fakeChatClient{}, &fakeChatConfigs{found: true})
	node := definition.Node{ID: "llm", Type: definition.NodeTypeLLM, Config: nil}
	_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node})
	var nerr *engine.NodeError
	if !errors.As(err, &nerr) || nerr.Code != engine.CodeNodeExecutionFailed || nerr.Retryable {
		t.Fatalf("err = %v", err)
	}
}

func TestLLMExecutorSystemTemplateError(t *testing.T) {
	ex := NewLLM(&fakeChatClient{}, &fakeChatConfigs{found: true})
	node := definition.Node{ID: "llm", Type: definition.NodeTypeLLM, Config: &definition.LLMConfig{
		ModelConfigID: 1, SystemPrompt: "{{ bad", UserPrompt: "ok",
	}}
	_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node})
	var nerr *engine.NodeError
	if !errors.As(err, &nerr) || nerr.Code != engine.CodeTemplateSyntax {
		t.Fatalf("err = %v", err)
	}
}

// ---------- knowledge tests ----------

func newKnowledgeTestExecutor() (*KnowledgeExecutor, *fakeKnowledgeResolver, *fakeEmbedConfigs, *fakeNodeEmbedder, *fakeVectorSearcher) {
	kbs := &fakeKnowledgeResolver{found: true, collection: "kb_9", modelID: 8}
	models := &fakeEmbedConfigs{
		found: true, provider: "openai_compatible", baseURL: "http://embed.local/v1",
		model: "embed-model", apiKey: "sk-embed", dimensions: 2,
	}
	embed := &fakeNodeEmbedder{vectors: [][]float32{{0.1, 0.2}}}
	vectors := &fakeVectorSearcher{points: []qdrant.ScoredPoint{
		{ID: 1, Score: 0.4, Payload: qdrant.ChunkPayload{ChunkID: 11, DocumentID: 2, DocumentName: "docA", ChunkIndex: 0, Content: "second"}},
		{ID: 2, Score: 0.9, Payload: qdrant.ChunkPayload{ChunkID: 12, DocumentID: 3, DocumentName: "docB", ChunkIndex: 1, Content: "first"}},
	}}
	return NewKnowledge(kbs, models, embed, vectors), kbs, models, embed, vectors
}

func TestKnowledgeExecutorMetadata(t *testing.T) {
	ex, _, _, _, _ := newKnowledgeTestExecutor()
	if ex.Type() != definition.NodeTypeKnowledge {
		t.Fatalf("Type = %q", ex.Type())
	}
	if ex.DefaultTimeout() != 30*time.Second {
		t.Fatalf("DefaultTimeout = %v", ex.DefaultTimeout())
	}
	if errs := ex.Validate(definition.Node{}, &definition.ValidateContext{}); len(errs) != 0 {
		t.Fatalf("Validate = %v", errs)
	}
}

func TestKnowledgeExecutorSuccess(t *testing.T) {
	ex, kbs, models, embed, vectors := newKnowledgeTestExecutor()
	node := definition.Node{ID: "kb_1", Type: definition.NodeTypeKnowledge, Config: &definition.KnowledgeConfig{
		KnowledgeBaseID: 9, Query: "查一下 {{ start.q }}", TopK: 3, ScoreThreshold: 0.5,
	}}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 77, Scope: testScope()})
	if err != nil {
		t.Fatalf("Execute err = %v", err)
	}
	if kbs.lastKBID != 9 || kbs.lastOwner != 77 {
		t.Fatalf("resolver args = kb %d owner %d", kbs.lastKBID, kbs.lastOwner)
	}
	if models.lastModelID != 8 {
		t.Fatalf("embedding model id = %d, want 8", models.lastModelID)
	}
	if embed.lastTexts[0] != "查一下 hello" || embed.lastCfg.Dimensions != 2 || embed.lastCfg.APIKey != "sk-embed" || embed.lastCfg.Model != "embed-model" {
		t.Fatalf("embed call = texts %v cfg %+v", embed.lastTexts, embed.lastCfg)
	}
	if vectors.calls != 1 || vectors.lastCollection != "kb_9" || vectors.lastLimit != 3 || vectors.lastThreshold != 0.5 || vectors.lastKBID != 9 {
		t.Fatalf("vector search args = calls %d col %q limit %d threshold %v kb %d", vectors.calls, vectors.lastCollection, vectors.lastLimit, vectors.lastThreshold, vectors.lastKBID)
	}
	if len(vectors.lastVector) != 2 || vectors.lastVector[0] != 0.1 {
		t.Fatalf("search vector = %v", vectors.lastVector)
	}
	if res.Input["knowledgeBaseId"] != int64(9) || res.Input["query"] != "查一下 hello" || res.Input["topK"] != 3 || res.Input["scoreThreshold"] != 0.5 {
		t.Fatalf("input = %v", res.Input)
	}
	chunks, ok := res.Output["chunks"].([]any)
	if !ok || len(chunks) != 2 {
		t.Fatalf("chunks = %#v", res.Output["chunks"])
	}
	first := chunks[0].(map[string]any)
	if first["chunkId"] != int64(12) || first["documentId"] != int64(3) || first["documentName"] != "docB" ||
		first["chunkIndex"] != 1 || first["content"] != "first" || first["score"] != 0.9 {
		t.Fatalf("first chunk = %v", first)
	}
	second := chunks[1].(map[string]any)
	if second["chunkId"] != int64(11) || second["score"] != 0.4 {
		t.Fatalf("second chunk = %v", second)
	}
	wantContext := "[1] (来源: docB#1)\nfirst\n\n[2] (来源: docA#0)\nsecond"
	if res.Output["context"] != wantContext {
		t.Fatalf("context = %q, want %q", res.Output["context"], wantContext)
	}
}

func TestKnowledgeExecutorScoreClampAndEmptyResults(t *testing.T) {
	ex, _, _, _, vectors := newKnowledgeTestExecutor()
	vectors.points = []qdrant.ScoredPoint{
		{ID: 1, Score: 1.7, Payload: qdrant.ChunkPayload{ChunkID: 1, DocumentName: "d", Content: "x"}},
		{ID: 2, Score: -0.5, Payload: qdrant.ChunkPayload{ChunkID: 2, DocumentName: "d", Content: "y"}},
	}
	node := definition.Node{ID: "kb", Type: definition.NodeTypeKnowledge, Config: &definition.KnowledgeConfig{
		KnowledgeBaseID: 9, Query: "q", TopK: 4,
	}}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 1})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	chunks := res.Output["chunks"].([]any)
	if chunks[0].(map[string]any)["score"] != 1.0 || chunks[1].(map[string]any)["score"] != 0.0 {
		t.Fatalf("scores not clamped: %v", chunks)
	}

	// No hits -> empty chunks and empty context.
	vectors.points = nil
	res, err = ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 1})
	if err != nil {
		t.Fatalf("empty err = %v", err)
	}
	if chunks := res.Output["chunks"].([]any); len(chunks) != 0 {
		t.Fatalf("chunks = %v, want empty", chunks)
	}
	if res.Output["context"] != "" {
		t.Fatalf("context = %q, want empty", res.Output["context"])
	}
}

func TestKnowledgeExecutorContextTruncation(t *testing.T) {
	ex, _, _, _, vectors := newKnowledgeTestExecutor()
	big := strings.Repeat("长", 5000)
	vectors.points = []qdrant.ScoredPoint{
		{ID: 1, Score: 0.9, Payload: qdrant.ChunkPayload{ChunkID: 1, DocumentName: "d1", Content: big}},
		{ID: 2, Score: 0.8, Payload: qdrant.ChunkPayload{ChunkID: 2, DocumentName: "d2", Content: big}},
	}
	node := definition.Node{ID: "kb", Type: definition.NodeTypeKnowledge, Config: &definition.KnowledgeConfig{
		KnowledgeBaseID: 9, Query: "q", TopK: 2,
	}}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 1})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	ctxText := res.Output["context"].(string)
	if !strings.HasSuffix(ctxText, "\n...(已截断)") {
		t.Fatalf("context should be truncated with suffix")
	}
	prefix := strings.TrimSuffix(ctxText, "\n...(已截断)")
	if n := utf8.RuneCountInString(prefix); n != maxKnowledgeContextRunes {
		t.Fatalf("prefix runes = %d, want %d", n, maxKnowledgeContextRunes)
	}
	// Full chunks output is not truncated.
	chunks := res.Output["chunks"].([]any)
	if len(chunks[0].(map[string]any)["content"].(string)) != len(big) {
		t.Fatalf("chunks content should be full")
	}
}

func TestKnowledgeExecutorValidationAndQueryErrors(t *testing.T) {
	ex, kbs, _, _, _ := newKnowledgeTestExecutor()
	tests := []struct {
		name      string
		node      definition.Node
		wantCode  string
		retryable bool
	}{
		{
			name:     "empty query",
			node:     definition.Node{ID: "kb", Type: definition.NodeTypeKnowledge, Config: &definition.KnowledgeConfig{KnowledgeBaseID: 9, Query: "   ", TopK: 4}},
			wantCode: engine.CodeNodeExecutionFailed,
		},
		{
			name:     "template syntax",
			node:     definition.Node{ID: "kb", Type: definition.NodeTypeKnowledge, Config: &definition.KnowledgeConfig{KnowledgeBaseID: 9, Query: "{{ bad", TopK: 4}},
			wantCode: engine.CodeTemplateSyntax,
		},
		{
			name:     "invalid config",
			node:     definition.Node{ID: "kb", Type: definition.NodeTypeKnowledge, Config: nil},
			wantCode: engine.CodeNodeExecutionFailed,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: tc.node, OwnerID: 1})
			var nerr *engine.NodeError
			if !errors.As(err, &nerr) || nerr.Code != tc.wantCode || nerr.Retryable {
				t.Fatalf("err = %v", err)
			}
		})
	}
	if kbs.calls != 0 {
		t.Fatalf("resolver should not be called for invalid query")
	}
}

func TestKnowledgeExecutorErrorClassification(t *testing.T) {
	node := definition.Node{ID: "kb", Type: definition.NodeTypeKnowledge, Config: &definition.KnowledgeConfig{
		KnowledgeBaseID: 9, Query: "q", TopK: 4,
	}}
	tests := []struct {
		name      string
		setup     func(*KnowledgeExecutor, *fakeKnowledgeResolver, *fakeEmbedConfigs, *fakeNodeEmbedder, *fakeVectorSearcher)
		wantCode  string
		retryable bool
	}{
		{
			name: "kb not found",
			setup: func(_ *KnowledgeExecutor, kbs *fakeKnowledgeResolver, _ *fakeEmbedConfigs, _ *fakeNodeEmbedder, _ *fakeVectorSearcher) {
				kbs.found = false
			},
			wantCode: engine.CodeKnowledgeBaseNotFound, retryable: false,
		},
		{
			name: "kb resolve error",
			setup: func(_ *KnowledgeExecutor, kbs *fakeKnowledgeResolver, _ *fakeEmbedConfigs, _ *fakeNodeEmbedder, _ *fakeVectorSearcher) {
				kbs.err = errors.New("db down")
			},
			wantCode: engine.CodeKnowledgeRetrieveFail, retryable: true,
		},
		{
			name: "embedding config missing",
			setup: func(_ *KnowledgeExecutor, _ *fakeKnowledgeResolver, models *fakeEmbedConfigs, _ *fakeNodeEmbedder, _ *fakeVectorSearcher) {
				models.found = false
			},
			wantCode: engine.CodeKnowledgeBaseNotFound, retryable: false,
		},
		{
			name: "embedding config error",
			setup: func(_ *KnowledgeExecutor, _ *fakeKnowledgeResolver, models *fakeEmbedConfigs, _ *fakeNodeEmbedder, _ *fakeVectorSearcher) {
				models.err = errors.New("db down")
			},
			wantCode: engine.CodeKnowledgeRetrieveFail, retryable: true,
		},
		{
			name: "embed error",
			setup: func(_ *KnowledgeExecutor, _ *fakeKnowledgeResolver, _ *fakeEmbedConfigs, embed *fakeNodeEmbedder, _ *fakeVectorSearcher) {
				embed.err = &aiclient.APIError{StatusCode: 401, Message: "unauthorized"}
			},
			wantCode: engine.CodeKnowledgeRetrieveFail, retryable: true,
		},
		{
			name: "embed empty vector",
			setup: func(_ *KnowledgeExecutor, _ *fakeKnowledgeResolver, _ *fakeEmbedConfigs, embed *fakeNodeEmbedder, _ *fakeVectorSearcher) {
				embed.vectors = [][]float32{{}}
			},
			wantCode: engine.CodeKnowledgeRetrieveFail, retryable: true,
		},
		{
			name: "q dran t error",
			setup: func(_ *KnowledgeExecutor, _ *fakeKnowledgeResolver, _ *fakeEmbedConfigs, _ *fakeNodeEmbedder, vectors *fakeVectorSearcher) {
				vectors.err = errors.New("qdrant down")
			},
			wantCode: engine.CodeKnowledgeRetrieveFail, retryable: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ex, kbs, models, embed, vectors := newKnowledgeTestExecutor()
			tc.setup(ex, kbs, models, embed, vectors)
			res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, OwnerID: 1})
			var nerr *engine.NodeError
			if !errors.As(err, &nerr) {
				t.Fatalf("err = %v, want NodeError", err)
			}
			if nerr.Code != tc.wantCode || nerr.Retryable != tc.retryable {
				t.Fatalf("NodeError = %+v, want code %s retryable %v", nerr, tc.wantCode, tc.retryable)
			}
			if res.Input["query"] != "q" {
				t.Fatalf("input should be recorded, got %v", res.Input)
			}
		})
	}
}

func TestKnowledgeExecutorContextCanceled(t *testing.T) {
	ex, _, _, _, vectors := newKnowledgeTestExecutor()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	vectors.err = context.Canceled
	node := definition.Node{ID: "kb", Type: definition.NodeTypeKnowledge, Config: &definition.KnowledgeConfig{
		KnowledgeBaseID: 9, Query: "q", TopK: 4,
	}}
	_, err := ex.Execute(ctx, engine.NodeRequest{Node: node, OwnerID: 1})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	var nerr *engine.NodeError
	if errors.As(err, &nerr) {
		t.Fatalf("context cancellation should not be wrapped as NodeError: %v", nerr)
	}
	_ = fmt.Sprint()
}
