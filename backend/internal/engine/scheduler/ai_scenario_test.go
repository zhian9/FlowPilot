package scheduler

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/engine/nodes"
	"github.com/flowpilot/flowpilot/backend/internal/platform/aiclient"
	"github.com/flowpilot/flowpilot/backend/internal/platform/qdrant"
)

type scnChat struct {
	mu    sync.Mutex
	calls []aiclient.ChatRequest
	fn    func(int, aiclient.ChatRequest) (aiclient.ChatResponse, error)
}

func (c *scnChat) Chat(_ context.Context, req aiclient.ChatRequest) (aiclient.ChatResponse, error) {
	c.mu.Lock()
	c.calls = append(c.calls, req)
	n := len(c.calls)
	fn := c.fn
	c.mu.Unlock()
	return fn(n, req)
}

type scnChatConfigs struct {
	lastOwnerID int64
}

func (c *scnChatConfigs) ResolveChatConfig(_ context.Context, ownerID, modelConfigID int64) (string, string, string, string, bool, error) {
	c.lastOwnerID = ownerID
	if modelConfigID != 5 {
		return "", "", "", "", false, nil
	}
	return "deepseek", "https://api.deepseek.com", "deepseek-chat", "sk-chat", true, nil
}

type scnKBResolver struct {
	lastOwnerID int64
	lastKBID    int64
}

func (r *scnKBResolver) ResolveForRun(_ context.Context, knowledgeBaseID, ownerID int64) (string, int64, bool, error) {
	r.lastOwnerID = ownerID
	r.lastKBID = knowledgeBaseID
	if knowledgeBaseID != 3 {
		return "", 0, false, nil
	}
	return "kb_3", 8, true, nil
}

type scnEmbedModels struct{}

func (scnEmbedModels) ResolveEmbeddingConfig(_ context.Context, modelConfigID int64) (string, string, string, string, int, bool, error) {
	if modelConfigID != 8 {
		return "", "", "", "", 0, false, nil
	}
	return "openai_compatible", "http://embed.local/v1", "embed-model", "sk-embed", 2, true, nil
}

type scnEmbedder struct {
	lastTexts []string
	err       error
}

func (e *scnEmbedder) Embed(_ context.Context, cfg aiclient.EmbedConfig, texts []string) ([][]float32, error) {
	e.lastTexts = append([]string(nil), texts...)
	if e.err != nil {
		return nil, e.err
	}
	return [][]float32{{0.6, 0.8}}, nil
}

type scnVectors struct {
	lastCollection string
	lastLimit      int
	lastThreshold  float64
	lastKBID       int64
	points         []qdrant.ScoredPoint
	err            error
}

func (v *scnVectors) Search(_ context.Context, collection string, _ []float32, limit int, scoreThreshold float64, kbID int64) ([]qdrant.ScoredPoint, error) {
	v.lastCollection = collection
	v.lastLimit = limit
	v.lastThreshold = scoreThreshold
	v.lastKBID = kbID
	if v.err != nil {
		return nil, v.err
	}
	return v.points, nil
}

func scenarioDefinition() *definition.Definition {
	return def(
		[]definition.Node{
			dStart("start_1"),
			dNode("knowledge_1", definition.NodeTypeKnowledge, &definition.KnowledgeConfig{
				KnowledgeBaseID: 3, Query: "检索：{{ start_1.q }}", TopK: 2, ScoreThreshold: 0.1,
			}, 5000, retry1()),
			dNode("llm_1", definition.NodeTypeLLM, &definition.LLMConfig{
				ModelConfigID: 5,
				SystemPrompt:  "你是知识库助手",
				UserPrompt:    "参考资料：\n{{ knowledge_1.context }}\n问题：{{ start_1.q }}",
				Temperature:   0.2,
				MaxTokens:     256,
			}, 5000, definition.Retry{MaxAttempts: 2, BackoffMs: 100}),
			dEnd("end_1",
				definition.EndOutput{Name: "answer", Value: "{{ llm_1.text }}"},
				definition.EndOutput{Name: "context", Value: "{{ knowledge_1.context }}"},
			),
		},
		dEdge("e1", "start_1", "out", "knowledge_1"),
		dEdge("e2", "knowledge_1", "out", "llm_1"),
		dEdge("e3", "llm_1", "out", "end_1"),
	)
}

func TestSchedulerScenarioA_StartKnowledgeLLMEnd(t *testing.T) {
	t.Parallel()
	chat := &scnChat{fn: func(_ int, req aiclient.ChatRequest) (aiclient.ChatResponse, error) {
		return aiclient.ChatResponse{Text: "最终答案", PromptTokens: 20, CompletionTokens: 5}, nil
	}}
	chatCfg := &scnChatConfigs{}
	kbs := &scnKBResolver{}
	embed := &scnEmbedder{}
	vectors := &scnVectors{points: []qdrant.ScoredPoint{
		{ID: 1, Score: 0.77, Payload: qdrant.ChunkPayload{
			KBID: 3, DocumentID: 12, ChunkID: 21, ChunkIndex: 0, DocumentName: "手册", Content: "FlowPilot 支持工作流编排。", CharCount: 18,
		}},
	}}
	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewKnowledge(kbs, scnEmbedModels{}, embed, vectors))
	reg.MustRegister(nodes.NewLLM(chat, chatCfg))
	reg.MustRegister(nodes.NewEnd())

	obs := newFakeObserver()
	clock := newFakeClock()
	opts := baseOpts(reg, obs, clock, scenarioDefinition())
	opts.OwnerID = 77
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded {
		t.Fatalf("Result = %+v, want succeeded", res)
	}
	if res.Output["answer"] != "最终答案" {
		t.Fatalf("answer = %v", res.Output["answer"])
	}
	wantCtx := "[1] (来源: 手册#0)\nFlowPilot 支持工作流编排。"
	if res.Output["context"] != wantCtx {
		t.Fatalf("context = %q, want %q", res.Output["context"], wantCtx)
	}
	if kbs.lastOwnerID != 77 || kbs.lastKBID != 3 {
		t.Fatalf("kb resolver args = owner %d kb %d", kbs.lastOwnerID, kbs.lastKBID)
	}
	if chatCfg.lastOwnerID != 77 {
		t.Fatalf("chat config owner = %d, want 77", chatCfg.lastOwnerID)
	}
	if len(embed.lastTexts) != 1 || embed.lastTexts[0] != "检索：hello" {
		t.Fatalf("embed texts = %v", embed.lastTexts)
	}
	if vectors.lastCollection != "kb_3" || vectors.lastLimit != 2 || vectors.lastThreshold != 0.1 || vectors.lastKBID != 3 {
		t.Fatalf("search args = %+v", vectors)
	}
	if len(chat.calls) != 1 {
		t.Fatalf("chat calls = %d", len(chat.calls))
	}
	req := chat.calls[0]
	if req.User != "参考资料：\n[1] (来源: 手册#0)\nFlowPilot 支持工作流编排。\n问题：hello" || req.Model != "deepseek-chat" || req.System != "你是知识库助手" {
		t.Fatalf("chat request = %+v", req)
	}
	// Knowledge node input and LLM input recorded for observability.
	kFin := obs.finishedFor("knowledge_1")
	if len(kFin) != 1 || kFin[0].Input["knowledgeBaseId"] != int64(3) || kFin[0].Input["query"] != "检索：hello" {
		t.Fatalf("knowledge finish = %+v", kFin)
	}
	lFin := obs.finishedFor("llm_1")
	if len(lFin) != 1 || lFin[0].Input["modelConfigId"] != int64(5) || lFin[0].Input["maxTokens"] != 256 {
		t.Fatalf("llm finish = %+v", lFin)
	}
	if out, ok := lFin[0].Output["text"]; !ok || out != "最终答案" {
		t.Fatalf("llm output = %v", lFin[0].Output)
	}
}

func TestSchedulerScenarioALLMRetries429ThenSucceeds(t *testing.T) {
	t.Parallel()
	chat := &scnChat{fn: func(n int, _ aiclient.ChatRequest) (aiclient.ChatResponse, error) {
		if n == 1 {
			return aiclient.ChatResponse{}, &aiclient.APIError{StatusCode: 429, Message: "rate limit"}
		}
		return aiclient.ChatResponse{Text: "ok after retry"}, nil
	}}
	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewKnowledge(&scnKBResolver{}, scnEmbedModels{}, &scnEmbedder{}, &scnVectors{points: []qdrant.ScoredPoint{
		{ID: 1, Score: 0.5, Payload: qdrant.ChunkPayload{ChunkID: 1, DocumentName: "d", Content: "c"}},
	}}))
	reg.MustRegister(nodes.NewLLM(chat, &scnChatConfigs{}))
	reg.MustRegister(nodes.NewEnd())
	obs := newFakeObserver()
	clock := newFakeClock()
	opts := baseOpts(reg, obs, clock, scenarioDefinition())
	opts.OwnerID = 77
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded || res.Output["answer"] != "ok after retry" {
		t.Fatalf("Result = %+v", res)
	}
	if len(chat.calls) != 2 {
		t.Fatalf("chat calls = %d, want 2", len(chat.calls))
	}
	if sleeps := clock.sleepsCopy(); len(sleeps) != 1 || sleeps[0] != 100*time.Millisecond {
		t.Fatalf("sleeps = %v", sleeps)
	}
}

func TestSchedulerScenarioALLMNonRetryableStopsRun(t *testing.T) {
	t.Parallel()
	chat := &scnChat{fn: func(int, aiclient.ChatRequest) (aiclient.ChatResponse, error) {
		return aiclient.ChatResponse{}, &aiclient.APIError{StatusCode: 401, Message: "unauthorized"}
	}}
	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewKnowledge(&scnKBResolver{}, scnEmbedModels{}, &scnEmbedder{}, &scnVectors{points: nil}))
	reg.MustRegister(nodes.NewLLM(chat, &scnChatConfigs{}))
	reg.MustRegister(nodes.NewEnd())
	obs := newFakeObserver()
	res, err := Run(context.Background(), baseOpts(reg, obs, newFakeClock(), scenarioDefinition()))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeLLMCallFailed {
		t.Fatalf("Result = %+v, want failed LLM_CALL_FAILED", res)
	}
	if len(chat.calls) != 1 {
		t.Fatalf("401 must not retry, calls = %d", len(chat.calls))
	}
	endFin := obs.finishedFor("end_1")
	if len(endFin) != 0 {
		t.Fatalf("end node should not run after llm failure")
	}
}

func TestSchedulerScenarioALLMNotFoundNonRetryable(t *testing.T) {
	t.Parallel()
	chat := &scnChat{fn: func(int, aiclient.ChatRequest) (aiclient.ChatResponse, error) {
		t.Fatal("chat should not be called when model config missing")
		return aiclient.ChatResponse{}, nil
	}}
	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewKnowledge(&scnKBResolver{}, scnEmbedModels{}, &scnEmbedder{}, &scnVectors{}))
	// Resolver rejects modelConfigID != 5 by returning found=false.
	reg.MustRegister(nodes.NewLLM(chat, &scnChatConfigs{}))
	reg.MustRegister(nodes.NewEnd())
	d := scenarioDefinition()
	for i := range d.Nodes {
		if d.Nodes[i].ID == "llm_1" {
			d.Nodes[i].Config.(*definition.LLMConfig).ModelConfigID = 999
		}
	}
	obs := newFakeObserver()
	res, err := Run(context.Background(), baseOpts(reg, obs, newFakeClock(), d))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeModelConfigNotFound {
		t.Fatalf("Result = %+v, want MODEL_CONFIG_NOT_FOUND", res)
	}
	if len(chat.calls) != 0 {
		t.Fatalf("chat calls = %d", len(chat.calls))
	}
}

func TestSchedulerScenarioAKnowledgeMissingNonRetryable(t *testing.T) {
	t.Parallel()
	chat := &scnChat{fn: func(int, aiclient.ChatRequest) (aiclient.ChatResponse, error) { return aiclient.ChatResponse{}, nil }}
	km := &scnKBMissing{}
	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewKnowledge(km, scnEmbedModels{}, &scnEmbedder{}, &scnVectors{}))
	reg.MustRegister(nodes.NewLLM(chat, &scnChatConfigs{}))
	reg.MustRegister(nodes.NewEnd())
	obs := newFakeObserver()
	res, err := Run(context.Background(), baseOpts(reg, obs, newFakeClock(), scenarioDefinition()))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeKnowledgeBaseNotFound {
		t.Fatalf("Result = %+v, want KNOWLEDGE_BASE_NOT_FOUND", res)
	}
	if km.calls != 1 {
		t.Fatalf("kb resolver calls = %d, want 1 (not retryable)", km.calls)
	}
	if len(chat.calls) != 0 {
		t.Fatalf("chat calls = %d, want 0", len(chat.calls))
	}
}

type scnKBMissing struct{ calls int }

func (k *scnKBMissing) ResolveForRun(context.Context, int64, int64) (string, int64, bool, error) {
	k.calls++
	return "", 0, false, nil
}

func TestSchedulerScenarioAKnowledgeRetrieveRetries(t *testing.T) {
	t.Parallel()
	// Embed failure is retryable; with MaxAttempts=1 on knowledge node the
	// run fails with KNOWLEDGE_RETRIEVE_FAILED after one attempt.
	embed := &scnEmbedder{err: errors.New("dial tcp: connection refused")}
	chat := &scnChat{fn: func(int, aiclient.ChatRequest) (aiclient.ChatResponse, error) { return aiclient.ChatResponse{}, nil }}
	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewKnowledge(&scnKBResolver{}, scnEmbedModels{}, embed, &scnVectors{}))
	reg.MustRegister(nodes.NewLLM(chat, &scnChatConfigs{}))
	reg.MustRegister(nodes.NewEnd())
	obs := newFakeObserver()
	res, err := Run(context.Background(), baseOpts(reg, obs, newFakeClock(), scenarioDefinition()))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeKnowledgeRetrieveFail {
		t.Fatalf("Result = %+v, want KNOWLEDGE_RETRIEVE_FAILED", res)
	}
	kFin := obs.finishedFor("knowledge_1")
	if len(kFin) != 1 || kFin[0].ErrorCode != engine.CodeKnowledgeRetrieveFail || !strings.Contains(kFin[0].ErrorMessage, "知识库检索失败") {
		t.Fatalf("knowledge finish = %+v", kFin)
	}
}
