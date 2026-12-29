package knowledge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flowpilot/flowpilot/backend/internal/module/modelconfig"
	"github.com/flowpilot/flowpilot/backend/internal/platform/aiclient"
	"github.com/flowpilot/flowpilot/backend/internal/platform/qdrant"
	"github.com/flowpilot/flowpilot/backend/internal/response"
)

const (
	// MaxUploadBytes is the maximum upload size for a document file (20MB).
	MaxUploadBytes = 20 << 20
	// MaxTextContentRunes is the maximum character count for pasted text.
	MaxTextContentRunes = 1_000_000

	minChunkSize     = 100
	maxChunkSize     = 2000
	defaultChunkSize = 500
	defaultOverlap   = 80
	defaultTopK      = 4
	minTopK          = 1
	maxTopK          = 10
	maxQueryRunes    = 1000
	maxNameRunes     = 100
	maxDescRunes     = 500
	maxDocNameRunes  = 255
	minPageSize      = 1
	maxPageSize      = 100
	defaultPageSize  = 20
)

var allowedExtensions = map[string]string{
	".txt": "text/plain; charset=utf-8",
	".md":  "text/markdown; charset=utf-8",
	".pdf": "application/pdf",
}

// Repository is the persistence surface used by Service.
type Repository interface {
	CreateKB(ctx context.Context, kb *KnowledgeBase) error
	FindOwnedKB(ctx context.Context, userID, id int64) (*KnowledgeBase, error)
	FindKBByID(ctx context.Context, id int64) (*KnowledgeBase, error)
	ListKBByUser(ctx context.Context, userID int64) ([]KnowledgeBase, error)
	UpdateKB(ctx context.Context, userID, id int64, updates map[string]any) error
	DeleteKB(ctx context.Context, userID, id int64) error
	DeleteKBByID(ctx context.Context, id int64) error
	KBStats(ctx context.Context, kbIDs []int64) (map[int64]int64, map[int64]int64, error)
	KnowledgeBaseIDsByUser(ctx context.Context, userID int64) ([]int64, error)
	CreateDocument(ctx context.Context, doc *Document) error
	FindDocumentOwned(ctx context.Context, userID, docID int64) (*Document, error)
	ListDocuments(ctx context.Context, kbID int64, status string, page, pageSize int) ([]Document, int64, error)
	DeleteDocument(ctx context.Context, docID int64) error
	ResetDocumentForReprocess(ctx context.Context, docID int64, now time.Time) (bool, error)
	IsEmbeddingModelInUse(ctx context.Context, modelConfigID int64) (bool, error)
}

// EmbeddingModelProvider resolves embedding model configs through the
// modelconfig module (never by reading its tables).
type EmbeddingModelProvider interface {
	GetEmbeddingModel(ctx context.Context, userID, id int64) (*modelconfig.EmbeddingModelInfo, error)
}

// VectorStore is the Qdrant surface used by the knowledge module.
type VectorStore interface {
	CreateCollection(ctx context.Context, collection string, dimensions int) error
	DeleteCollection(ctx context.Context, collection string) error
	Search(ctx context.Context, collection string, vector []float32, limit int, scoreThreshold float64, kbID int64) ([]qdrant.ScoredPoint, error)
	DeletePointsByDocument(ctx context.Context, collection string, documentID int64) error
}

// BlobStore is the MinIO surface used by the knowledge module.
type BlobStore interface {
	PutObject(ctx context.Context, key string, data []byte, contentType string) error
	RemoveObject(ctx context.Context, key string) error
	RemovePrefix(ctx context.Context, prefix string) error
}

// DocumentQueue enqueues document IDs for asynchronous processing.
type DocumentQueue interface {
	EnqueueDocument(ctx context.Context, documentID int64) error
}

// Service implements knowledge base and document business rules.
type Service struct {
	repo     Repository
	models   EmbeddingModelProvider
	vectors  VectorStore
	blobs    BlobStore
	queue    DocumentQueue
	embedder aiclient.Embedder
	now      func() time.Time
	log      *slog.Logger
}

// NewService creates a Service.
func NewService(repo Repository, models EmbeddingModelProvider, vectors VectorStore, blobs BlobStore, queue DocumentQueue, embedder aiclient.Embedder) *Service {
	return &Service{
		repo:     repo,
		models:   models,
		vectors:  vectors,
		blobs:    blobs,
		queue:    queue,
		embedder: embedder,
		now:      time.Now,
		log:      slog.Default(),
	}
}

// ListKnowledgeBases returns the user's knowledge bases ordered by createdAt
// desc.
func (s *Service) ListKnowledgeBases(ctx context.Context, userID int64) ([]KnowledgeBaseDTO, error) {
	rows, err := s.repo.ListKBByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	modelIDs := make([]int64, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].ID)
		modelIDs = append(modelIDs, rows[i].EmbeddingModelID)
	}
	docCounts, chunkCounts, err := s.repo.KBStats(ctx, ids)
	if err != nil {
		return nil, err
	}
	modelNames, err := s.modelNames(ctx, userID, modelIDs)
	if err != nil {
		return nil, err
	}
	out := make([]KnowledgeBaseDTO, 0, len(rows))
	for i := range rows {
		kb := &rows[i]
		out = append(out, toKnowledgeBaseDTO(kb, modelNames[kb.EmbeddingModelID], docCounts[kb.ID], chunkCounts[kb.ID]))
	}
	return out, nil
}

// GetKnowledgeBase returns one owned knowledge base.
func (s *Service) GetKnowledgeBase(ctx context.Context, userID, id int64) (KnowledgeBaseDTO, error) {
	kb, err := s.loadOwnedKB(ctx, userID, id)
	if err != nil {
		return KnowledgeBaseDTO{}, err
	}
	return s.kbDTO(ctx, userID, kb)
}

// CreateKnowledgeBase validates input, stores the record and creates the
// Qdrant collection (rolling back the record on failure).
func (s *Service) CreateKnowledgeBase(ctx context.Context, userID int64, req CreateKBRequest) (KnowledgeBaseDTO, error) {
	if n := utf8.RuneCountInString(req.Name); n < 1 || n > maxNameRunes {
		return KnowledgeBaseDTO{}, response.BadRequest("名称长度需为 1～100 个字符")
	}
	if utf8.RuneCountInString(req.Description) > maxDescRunes {
		return KnowledgeBaseDTO{}, response.BadRequest("描述长度不能超过 500 个字符")
	}
	if req.EmbeddingModelID <= 0 {
		return KnowledgeBaseDTO{}, response.BadRequest("embeddingModelId 为必填项")
	}
	chunkSize := defaultChunkSize
	if req.ChunkSize != nil {
		chunkSize = *req.ChunkSize
	}
	if chunkSize < minChunkSize || chunkSize > maxChunkSize {
		return KnowledgeBaseDTO{}, response.BadRequest("chunkSize 取值范围为 100～2000")
	}
	overlap := defaultOverlap
	if req.ChunkOverlap != nil {
		overlap = *req.ChunkOverlap
	} else if maxOverlap := chunkSize / 2; overlap > maxOverlap {
		overlap = maxOverlap
	}
	if overlap < 0 || overlap > chunkSize/2 {
		return KnowledgeBaseDTO{}, response.BadRequest("chunkOverlap 取值范围为 0～chunkSize/2")
	}

	info, err := s.models.GetEmbeddingModel(ctx, userID, req.EmbeddingModelID)
	if err != nil {
		if errors.Is(err, modelconfig.ErrNotFound) {
			return KnowledgeBaseDTO{}, response.BadRequest("embeddingModelId 无效或不属于当前用户")
		}
		return KnowledgeBaseDTO{}, err
	}
	if info.Dimensions <= 0 {
		return KnowledgeBaseDTO{}, response.BadRequest("embeddingModelId 无效：模型未配置向量维度")
	}

	now := s.now().UTC()
	kb := &KnowledgeBase{
		UserID:           userID,
		Name:             req.Name,
		Description:      req.Description,
		EmbeddingModelID: req.EmbeddingModelID,
		Dimensions:       info.Dimensions,
		ChunkSize:        chunkSize,
		ChunkOverlap:     overlap,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.repo.CreateKB(ctx, kb); err != nil {
		if errors.Is(err, ErrNameTaken) {
			return KnowledgeBaseDTO{}, response.Conflict("名称已存在")
		}
		return KnowledgeBaseDTO{}, err
	}
	if err := s.vectors.CreateCollection(ctx, kb.CollectionName, kb.Dimensions); err != nil {
		s.log.WarnContext(ctx, "create qdrant collection failed, rolling back knowledge base",
			"kbId", kb.ID, "collection", kb.CollectionName, "err", err)
		if cleanupErr := s.repo.DeleteKBByID(ctx, kb.ID); cleanupErr != nil {
			s.log.ErrorContext(ctx, "rollback knowledge base failed", "kbId", kb.ID, "err", cleanupErr)
		}
		return KnowledgeBaseDTO{}, response.DependencyUnavailable("向量服务暂时不可用，请稍后重试")
	}
	return toKnowledgeBaseDTO(kb, info.Name, 0, 0), nil
}

// UpdateKnowledgeBase updates name/description only.
func (s *Service) UpdateKnowledgeBase(ctx context.Context, userID, id int64, req UpdateKBRequest) (KnowledgeBaseDTO, error) {
	if req.Name != nil {
		if n := utf8.RuneCountInString(*req.Name); n < 1 || n > maxNameRunes {
			return KnowledgeBaseDTO{}, response.BadRequest("名称长度需为 1～100 个字符")
		}
	}
	if req.Description != nil {
		if utf8.RuneCountInString(*req.Description) > maxDescRunes {
			return KnowledgeBaseDTO{}, response.BadRequest("描述长度不能超过 500 个字符")
		}
	}
	kb, err := s.loadOwnedKB(ctx, userID, id)
	if err != nil {
		return KnowledgeBaseDTO{}, err
	}
	if req.Name == nil && req.Description == nil {
		return s.kbDTO(ctx, userID, kb)
	}
	now := s.now().UTC()
	updates := map[string]any{"updated_at": now}
	if req.Name != nil {
		updates["name"] = *req.Name
		kb.Name = *req.Name
	}
	if req.Description != nil {
		updates["description"] = *req.Description
		kb.Description = *req.Description
	}
	if err := s.repo.UpdateKB(ctx, userID, id, updates); err != nil {
		if errors.Is(err, ErrNameTaken) {
			return KnowledgeBaseDTO{}, response.Conflict("名称已存在")
		}
		return KnowledgeBaseDTO{}, mapRepoErr(err, "知识库不存在")
	}
	kb.UpdatedAt = now
	return s.kbDTO(ctx, userID, kb)
}

// DeleteKnowledgeBase deletes the Qdrant collection, MinIO prefix and DB
// records, logging and continuing past external cleanup failures.
func (s *Service) DeleteKnowledgeBase(ctx context.Context, userID, id int64) error {
	kb, err := s.loadOwnedKB(ctx, userID, id)
	if err != nil {
		return err
	}
	if err := s.vectors.DeleteCollection(ctx, kb.CollectionName); err != nil {
		s.log.WarnContext(ctx, "delete qdrant collection failed", "kbId", kb.ID, "collection", kb.CollectionName, "err", err)
	}
	if err := s.blobs.RemovePrefix(ctx, fmt.Sprintf("kb/%d/", kb.ID)); err != nil {
		s.log.WarnContext(ctx, "remove minio prefix failed", "kbId", kb.ID, "err", err)
	}
	if err := s.repo.DeleteKB(ctx, userID, id); err != nil {
		return mapRepoErr(err, "知识库不存在")
	}
	return nil
}

// Search embeds the query and performs a filtered vector search.
func (s *Service) Search(ctx context.Context, userID, kbID int64, req SearchRequest) (SearchResultDTO, error) {
	if n := utf8.RuneCountInString(req.Query); n < 1 || n > maxQueryRunes {
		return SearchResultDTO{}, response.BadRequest("query 长度需为 1～1000 个字符")
	}
	topK := defaultTopK
	if req.TopK != nil {
		topK = *req.TopK
	}
	if topK < minTopK || topK > maxTopK {
		return SearchResultDTO{}, response.BadRequest("topK 取值范围为 1～10")
	}
	threshold := 0.0
	if req.ScoreThreshold != nil {
		threshold = *req.ScoreThreshold
	}
	if threshold < 0 || threshold > 1 {
		return SearchResultDTO{}, response.BadRequest("scoreThreshold 取值范围为 0～1")
	}

	kb, err := s.loadOwnedKB(ctx, userID, kbID)
	if err != nil {
		return SearchResultDTO{}, err
	}
	info, err := s.models.GetEmbeddingModel(ctx, userID, kb.EmbeddingModelID)
	if err != nil {
		if errors.Is(err, modelconfig.ErrNotFound) {
			return SearchResultDTO{}, response.DependencyUnavailable("嵌入模型配置不可用")
		}
		return SearchResultDTO{}, err
	}
	start := time.Now()
	vectors, err := s.embedder.Embed(ctx, aiclient.EmbedConfig{
		Provider:   info.Provider,
		BaseURL:    info.BaseURL,
		APIKey:     info.APIKey,
		Model:      info.Model,
		Dimensions: info.Dimensions,
	}, []string{req.Query})
	if err != nil || len(vectors) == 0 || len(vectors[0]) == 0 {
		if err != nil {
			s.log.WarnContext(ctx, "knowledge search embedding failed", "kbId", kb.ID, "err", err)
		}
		return SearchResultDTO{}, response.DependencyUnavailable("检索服务暂时不可用，请稍后重试")
	}
	points, err := s.vectors.Search(ctx, kb.CollectionName, vectors[0], topK, threshold, kb.ID)
	if err != nil {
		s.log.WarnContext(ctx, "knowledge search qdrant failed", "kbId", kb.ID, "err", err)
		return SearchResultDTO{}, response.DependencyUnavailable("检索服务暂时不可用，请稍后重试")
	}
	chunks := make([]ChunkDTO, 0, len(points))
	for _, p := range points {
		score := clampScore(p.Score)
		chunks = append(chunks, ChunkDTO{
			ChunkID:      p.Payload.ChunkID,
			DocumentID:   p.Payload.DocumentID,
			DocumentName: p.Payload.DocumentName,
			ChunkIndex:   p.Payload.ChunkIndex,
			Content:      p.Payload.Content,
			Score:        score,
		})
	}
	sort.SliceStable(chunks, func(i, j int) bool { return chunks[i].Score > chunks[j].Score })
	return SearchResultDTO{Chunks: chunks, LatencyMs: time.Since(start).Milliseconds()}, nil
}

// KnowledgeBaseIDs returns the user's knowledge base IDs for workflow
// validation (implements workflow.KnowledgeBaseProvider).
func (s *Service) KnowledgeBaseIDs(ctx context.Context, userID int64) (map[int64]struct{}, error) {
	ids, err := s.repo.KnowledgeBaseIDsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out, nil
}

// IsEmbeddingModelInUse reports whether any knowledge base references the
// model config (implements modelconfig.EmbeddingModelReferenceChecker).
func (s *Service) IsEmbeddingModelInUse(ctx context.Context, modelConfigID int64) (bool, error) {
	return s.repo.IsEmbeddingModelInUse(ctx, modelConfigID)
}

// ResolveForRun resolves runtime retrieval parameters for the knowledge node.
// found=false means the KB does not exist or is not owned by ownerID.
func (s *Service) ResolveForRun(ctx context.Context, knowledgeBaseID, ownerID int64) (collection string, embeddingModelID int64, found bool, err error) {
	kb, err := s.repo.FindKBByID(ctx, knowledgeBaseID)
	if errors.Is(err, ErrNotFound) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	if kb.UserID != ownerID {
		return "", 0, false, nil
	}
	return kb.CollectionName, kb.EmbeddingModelID, true, nil
}

// GetDocument returns one document owned by userID.
func (s *Service) GetDocument(ctx context.Context, userID, docID int64) (DocumentDTO, error) {
	doc, err := s.loadOwnedDocument(ctx, userID, docID)
	if err != nil {
		return DocumentDTO{}, err
	}
	return toDocumentDTO(doc), nil
}

// ListDocuments returns one page of documents in an owned knowledge base.
func (s *Service) ListDocuments(ctx context.Context, userID, kbID int64, status string, page, pageSize int) (DocumentPageDTO, error) {
	if status != "" && status != DocStatusPending && status != DocStatusProcessing && status != DocStatusReady && status != DocStatusFailed {
		return DocumentPageDTO{}, response.BadRequest("status 必须为 pending/processing/ready/failed")
	}
	if page < 1 {
		return DocumentPageDTO{}, response.BadRequest("page 必须大于等于 1")
	}
	if pageSize < minPageSize || pageSize > maxPageSize {
		return DocumentPageDTO{}, response.BadRequest("pageSize 取值范围为 1～100")
	}
	if _, err := s.loadOwnedKB(ctx, userID, kbID); err != nil {
		return DocumentPageDTO{}, err
	}
	rows, total, err := s.repo.ListDocuments(ctx, kbID, status, page, pageSize)
	if err != nil {
		return DocumentPageDTO{}, err
	}
	items := make([]DocumentDTO, 0, len(rows))
	for i := range rows {
		items = append(items, toDocumentDTO(&rows[i]))
	}
	return DocumentPageDTO{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// CreateFileDocument stores an uploaded file in MinIO and creates a pending
// document record (the DocWorker processes it asynchronously).
func (s *Service) CreateFileDocument(ctx context.Context, userID, kbID int64, upload FileUpload) (DocumentDTO, error) {
	if _, err := s.loadOwnedKB(ctx, userID, kbID); err != nil {
		return DocumentDTO{}, err
	}
	fileName := filepath.Base(strings.ReplaceAll(upload.FileName, "\\", "/"))
	if fileName == "" || fileName == "." || fileName == "/" {
		return DocumentDTO{}, response.BadRequest("文件名不能为空")
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	mime, ok := allowedExtensions[ext]
	if !ok {
		return DocumentDTO{}, response.BadRequest("仅支持 .txt、.md、.pdf 文件")
	}
	if len(upload.Data) == 0 {
		return DocumentDTO{}, response.BadRequest("文件内容不能为空")
	}
	if len(upload.Data) > MaxUploadBytes {
		return DocumentDTO{}, response.BadRequest("文件大小不能超过 20MB")
	}
	name := upload.Name
	if name == "" {
		name = strings.TrimSuffix(fileName, filepath.Ext(fileName))
		if name == "" {
			name = fileName
		}
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > maxDocNameRunes {
		return DocumentDTO{}, response.BadRequest("文档名称长度需为 1～255 个字符")
	}
	if upload.MimeType != "" {
		mime = upload.MimeType
	}
	objectKey, err := newObjectKey(kbID, ext)
	if err != nil {
		return DocumentDTO{}, err
	}
	if err := s.blobs.PutObject(ctx, objectKey, upload.Data, mime); err != nil {
		s.log.WarnContext(ctx, "store document object failed", "kbId", kbID, "err", err)
		return DocumentDTO{}, response.DependencyUnavailable("文件存储服务暂时不可用，请稍后重试")
	}
	now := s.now().UTC()
	doc := &Document{
		KBID:       kbID,
		Name:       name,
		SourceType: SourceTypeFile,
		ObjectKey:  objectKey,
		FileName:   fileName,
		FileSize:   int64(len(upload.Data)),
		MimeType:   mime,
		Status:     DocStatusPending,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.repo.CreateDocument(ctx, doc); err != nil {
		if cleanupErr := s.blobs.RemoveObject(ctx, objectKey); cleanupErr != nil {
			s.log.WarnContext(ctx, "cleanup uploaded object failed", "kbId", kbID, "key", objectKey, "err", cleanupErr)
		}
		return DocumentDTO{}, err
	}
	s.enqueueDocument(ctx, doc.ID)
	return toDocumentDTO(doc), nil
}

// CreateTextDocument stores pasted text as a .txt object in MinIO and creates
// a pending document record.
func (s *Service) CreateTextDocument(ctx context.Context, userID, kbID int64, req TextDocumentRequest) (DocumentDTO, error) {
	if n := utf8.RuneCountInString(req.Name); n < 1 || n > maxDocNameRunes || strings.TrimSpace(req.Name) == "" {
		return DocumentDTO{}, response.BadRequest("文档名称长度需为 1～255 个字符")
	}
	if n := utf8.RuneCountInString(req.Content); n < 1 || n > MaxTextContentRunes {
		return DocumentDTO{}, response.BadRequest("content 长度需为 1～1000000 个字符")
	}
	if _, err := s.loadOwnedKB(ctx, userID, kbID); err != nil {
		return DocumentDTO{}, err
	}
	objectKey, err := newTextObjectKey(kbID)
	if err != nil {
		return DocumentDTO{}, err
	}
	data := []byte(req.Content)
	mime := "text/plain; charset=utf-8"
	if err := s.blobs.PutObject(ctx, objectKey, data, mime); err != nil {
		s.log.WarnContext(ctx, "store text document failed", "kbId", kbID, "err", err)
		return DocumentDTO{}, response.DependencyUnavailable("文件存储服务暂时不可用，请稍后重试")
	}
	now := s.now().UTC()
	doc := &Document{
		KBID:       kbID,
		Name:       req.Name,
		SourceType: SourceTypeText,
		ObjectKey:  objectKey,
		FileName:   "",
		FileSize:   int64(len(data)),
		MimeType:   mime,
		Status:     DocStatusPending,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.repo.CreateDocument(ctx, doc); err != nil {
		if cleanupErr := s.blobs.RemoveObject(ctx, objectKey); cleanupErr != nil {
			s.log.WarnContext(ctx, "cleanup text object failed", "kbId", kbID, "key", objectKey, "err", cleanupErr)
		}
		return DocumentDTO{}, err
	}
	s.enqueueDocument(ctx, doc.ID)
	return toDocumentDTO(doc), nil
}

// DeleteDocument removes Qdrant points, the MinIO object and the DB record.
func (s *Service) DeleteDocument(ctx context.Context, userID, docID int64) error {
	doc, err := s.loadOwnedDocument(ctx, userID, docID)
	if err != nil {
		return err
	}
	kb, kbErr := s.repo.FindKBByID(ctx, doc.KBID)
	if kbErr != nil {
		s.log.WarnContext(ctx, "load knowledge base for document delete failed", "docId", doc.ID, "kbId", doc.KBID, "err", kbErr)
	}
	if kb != nil {
		if err := s.vectors.DeletePointsByDocument(ctx, kb.CollectionName, doc.ID); err != nil {
			s.log.WarnContext(ctx, "delete qdrant points failed", "docId", doc.ID, "err", err)
		}
	}
	if doc.ObjectKey != "" {
		if err := s.blobs.RemoveObject(ctx, doc.ObjectKey); err != nil {
			s.log.WarnContext(ctx, "delete minio object failed", "docId", doc.ID, "key", doc.ObjectKey, "err", err)
		}
	}
	if err := s.repo.DeleteDocument(ctx, doc.ID); err != nil {
		return err
	}
	return nil
}

// ReprocessDocument moves a failed document back to pending and re-enqueues it.
func (s *Service) ReprocessDocument(ctx context.Context, userID, docID int64) (DocumentDTO, error) {
	doc, err := s.loadOwnedDocument(ctx, userID, docID)
	if err != nil {
		return DocumentDTO{}, err
	}
	if doc.Status != DocStatusFailed {
		return DocumentDTO{}, response.Conflict("仅失败状态的文档可以重新处理")
	}
	now := s.now().UTC()
	updated, err := s.repo.ResetDocumentForReprocess(ctx, doc.ID, now)
	if err != nil {
		return DocumentDTO{}, err
	}
	if !updated {
		return DocumentDTO{}, response.Conflict("仅失败状态的文档可以重新处理")
	}
	doc.Status = DocStatusPending
	doc.ErrorMessage = ""
	doc.ChunkCount = 0
	doc.UpdatedAt = now
	s.enqueueDocument(ctx, doc.ID)
	return toDocumentDTO(doc), nil
}

func (s *Service) enqueueDocument(ctx context.Context, docID int64) {
	if s.queue == nil {
		return
	}
	if err := s.queue.EnqueueDocument(ctx, docID); err != nil {
		// The document stays pending; the DocWorker orphan scan re-enqueues it.
		s.log.WarnContext(ctx, "enqueue document failed", "docId", docID, "err", err)
	}
}

func (s *Service) loadOwnedKB(ctx context.Context, userID, id int64) (*KnowledgeBase, error) {
	kb, err := s.repo.FindOwnedKB(ctx, userID, id)
	if err != nil {
		return nil, mapRepoErr(err, "知识库不存在")
	}
	return kb, nil
}

func (s *Service) loadOwnedDocument(ctx context.Context, userID, docID int64) (*Document, error) {
	doc, err := s.repo.FindDocumentOwned(ctx, userID, docID)
	if err != nil {
		return nil, mapRepoErr(err, "文档不存在")
	}
	return doc, nil
}

func (s *Service) kbDTO(ctx context.Context, userID int64, kb *KnowledgeBase) (KnowledgeBaseDTO, error) {
	docCounts, chunkCounts, err := s.repo.KBStats(ctx, []int64{kb.ID})
	if err != nil {
		return KnowledgeBaseDTO{}, err
	}
	modelNames, err := s.modelNames(ctx, userID, []int64{kb.EmbeddingModelID})
	if err != nil {
		return KnowledgeBaseDTO{}, err
	}
	return toKnowledgeBaseDTO(kb, modelNames[kb.EmbeddingModelID], docCounts[kb.ID], chunkCounts[kb.ID]), nil
}

func (s *Service) modelNames(ctx context.Context, userID int64, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		info, err := s.models.GetEmbeddingModel(ctx, userID, id)
		if errors.Is(err, modelconfig.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = info.Name
	}
	return out, nil
}

func mapRepoErr(err error, notFoundMessage string) error {
	if errors.Is(err, ErrNotFound) {
		return response.NotFound(notFoundMessage)
	}
	return err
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

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate object key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func newObjectKey(kbID int64, ext string) (string, error) {
	id, err := randomHex(16)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("kb/%d/%s%s", kbID, id, ext), nil
}

func newTextObjectKey(kbID int64) (string, error) {
	id, err := randomHex(16)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("kb/%d/text/%s.txt", kbID, id), nil
}
