package nodes

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/template"
	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
	"github.com/zhian9/FlowPilot/backend/internal/platform/qdrant"
)

const maxKnowledgeContextRunes = 8000

// KnowledgeResolver resolves a knowledge base for a run (implemented by
// module/knowledge).
type KnowledgeResolver interface {
	ResolveForRun(ctx context.Context, knowledgeBaseID, ownerID int64) (collection string, embeddingModelID int64, found bool, err error)
}

// EmbeddingConfigResolver resolves an embedding model config by ID
// (implemented by module/modelconfig).
type EmbeddingConfigResolver interface {
	ResolveEmbeddingConfig(ctx context.Context, modelConfigID int64) (provider, baseURL, model, apiKey string, dimensions int, found bool, err error)
}

// VectorSearcher performs the filtered Qdrant similarity search.
type VectorSearcher interface {
	Search(ctx context.Context, collection string, vector []float32, limit int, scoreThreshold float64, kbID int64) ([]qdrant.ScoredPoint, error)
}

// KnowledgeExecutor executes knowledge retrieval nodes.
type KnowledgeExecutor struct {
	kbs      KnowledgeResolver
	models   EmbeddingConfigResolver
	embedder aiclient.Embedder
	vectors  VectorSearcher
}

// NewKnowledge creates a KnowledgeExecutor.
func NewKnowledge(kbs KnowledgeResolver, models EmbeddingConfigResolver, embedder aiclient.Embedder, vectors VectorSearcher) *KnowledgeExecutor {
	return &KnowledgeExecutor{kbs: kbs, models: models, embedder: embedder, vectors: vectors}
}

// Type implements engine.Executor.
func (e *KnowledgeExecutor) Type() string { return definition.NodeTypeKnowledge }

// DefaultTimeout implements engine.Executor.
func (e *KnowledgeExecutor) DefaultTimeout() time.Duration { return 30 * time.Second }

// Validate implements engine.Executor.
func (e *KnowledgeExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *KnowledgeExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	cfg, ok := req.Node.Config.(*definition.KnowledgeConfig)
	if !ok || cfg == nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的配置无效", req.Node.ID), false, nil)
	}
	nodeID := req.Node.ID
	queryValue, nerr := evalTemplate(nodeID, "query", cfg.Query, req.Scope)
	if nerr != nil {
		return engine.NodeResult{}, nerr
	}
	query, err := template.Stringify(queryValue)
	if err != nil {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeTemplateResolveError, fmt.Sprintf("节点 %s 的 query 模板值无法转换为字符串", nodeID), false, err)
	}
	if strings.TrimSpace(query) == "" {
		return engine.NodeResult{}, engine.NewNodeError(
			engine.CodeNodeExecutionFailed, fmt.Sprintf("节点 %s 的检索查询不能为空", nodeID), false, nil)
	}
	input := map[string]any{
		"knowledgeBaseId": cfg.KnowledgeBaseID,
		"query":           query,
		"topK":            cfg.TopK,
		"scoreThreshold":  cfg.ScoreThreshold,
	}

	output, err := runKnowledgeRetrieval(ctx, e.kbs, e.models, e.embedder, e.vectors, nodeID, cfg.KnowledgeBaseID, req.OwnerID, query, cfg.TopK, cfg.ScoreThreshold)
	if err != nil {
		return engine.NodeResult{Input: input}, err
	}
	return engine.NodeResult{Input: input, Output: output}, nil
}

// runKnowledgeRetrieval performs the shared vector retrieval used by the
// knowledge node and the agent knowledge tool. It returns the node output map
// or a *engine.NodeError (or the raw context error on cancellation/timeout).
func runKnowledgeRetrieval(ctx context.Context, kbs KnowledgeResolver, models EmbeddingConfigResolver, embedder aiclient.Embedder, vectors VectorSearcher, nodeID string, knowledgeBaseID, ownerID int64, query string, topK int, scoreThreshold float64) (map[string]any, error) {
	collection, embeddingModelID, found, err := kbs.ResolveForRun(ctx, knowledgeBaseID, ownerID)
	if err != nil {
		return nil, engine.NewNodeError(
			engine.CodeKnowledgeRetrieveFail, fmt.Sprintf("节点 %s 加载知识库失败：%v", nodeID, err), true, err)
	}
	if !found {
		return nil, engine.NewNodeError(
			engine.CodeKnowledgeBaseNotFound,
			fmt.Sprintf("知识库 %d 不存在或不属于当前用户", knowledgeBaseID), false, nil)
	}

	provider, baseURL, modelName, apiKey, dimensions, found, err := models.ResolveEmbeddingConfig(ctx, embeddingModelID)
	if err != nil {
		return nil, engine.NewNodeError(
			engine.CodeKnowledgeRetrieveFail, fmt.Sprintf("节点 %s 加载嵌入模型配置失败：%v", nodeID, err), true, err)
	}
	if !found {
		return nil, engine.NewNodeError(
			engine.CodeKnowledgeBaseNotFound,
			fmt.Sprintf("知识库 %d 的嵌入模型配置不存在", knowledgeBaseID), false, nil)
	}

	vecs, err := embedder.Embed(ctx, aiclient.EmbedConfig{
		Provider:   provider,
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Model:      modelName,
		Dimensions: dimensions,
	}, []string{query})
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, engine.NewNodeError(
			engine.CodeKnowledgeRetrieveFail,
			fmt.Sprintf("知识库检索失败：%s", aiclient.DescribeError(err)), true, err)
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, engine.NewNodeError(
			engine.CodeKnowledgeRetrieveFail, "知识库检索失败：嵌入服务返回空向量", true, nil)
	}

	points, err := vectors.Search(ctx, collection, vecs[0], topK, scoreThreshold, knowledgeBaseID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, engine.NewNodeError(
			engine.CodeKnowledgeRetrieveFail, "知识库检索失败：向量检索服务暂时不可用", true, err)
	}
	sort.SliceStable(points, func(i, j int) bool { return points[i].Score > points[j].Score })

	chunks := make([]any, 0, len(points))
	entries := make([]string, 0, len(points))
	for i, p := range points {
		score := clampScore(p.Score)
		chunks = append(chunks, map[string]any{
			"chunkId":      p.Payload.ChunkID,
			"documentId":   p.Payload.DocumentID,
			"documentName": p.Payload.DocumentName,
			"chunkIndex":   p.Payload.ChunkIndex,
			"content":      p.Payload.Content,
			"score":        score,
		})
		entries = append(entries, fmt.Sprintf("[%d] (来源: %s#%d)\n%s",
			i+1, p.Payload.DocumentName, p.Payload.ChunkIndex, p.Payload.Content))
	}
	contextText := strings.Join(entries, "\n\n")
	if utf8.RuneCountInString(contextText) > maxKnowledgeContextRunes {
		runes := []rune(contextText)
		contextText = string(runes[:maxKnowledgeContextRunes]) + "\n...(已截断)"
	}
	return map[string]any{
		"chunks":  chunks,
		"context": contextText,
	}, nil
}

func clampScore(score float64) float64 {
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
}
