package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	goredis "github.com/redis/go-redis/v9"

	"github.com/flowpilot/flowpilot/backend/internal/module/knowledge"
	"github.com/flowpilot/flowpilot/backend/internal/platform/aiclient"
	"github.com/flowpilot/flowpilot/backend/internal/platform/qdrant"
)

const (
	docLeaseKeyPrefix   = "flowpilot:lease:doc:"
	defaultDocBatchSize = 16
	maxDocErrorRunes    = 1000
)

var errDocLeaseHeld = errors.New("document lease held by another worker")

// DocStore is the persistence surface used by DocWorker.
// *knowledge.Repo implements it.
type DocStore interface {
	FindDocumentByID(ctx context.Context, docID int64) (*knowledge.Document, error)
	FindKBByID(ctx context.Context, id int64) (*knowledge.KnowledgeBase, error)
	ClaimDocument(ctx context.Context, docID int64, now time.Time) (bool, error)
	ReplaceChunks(ctx context.Context, docID, kbID int64, chunks []knowledge.ChunkInput, now time.Time) ([]knowledge.Chunk, error)
	DeleteChunksByDocument(ctx context.Context, docID int64) error
	MarkDocumentReady(ctx context.Context, docID int64, chunkCount int, now time.Time) (bool, error)
	MarkDocumentFailed(ctx context.Context, docID int64, message string, now time.Time) (bool, error)
	ListOrphanPendingDocuments(ctx context.Context, cutoff time.Time, limit int) ([]int64, error)
}

// DocBlobStore is the object storage surface used by DocWorker.
type DocBlobStore interface {
	GetObject(ctx context.Context, key string) ([]byte, error)
}

// DocVectorStore is the vector storage surface used by DocWorker.
type DocVectorStore interface {
	DeletePointsByDocument(ctx context.Context, collection string, documentID int64) error
	UpsertPoints(ctx context.Context, collection string, points []qdrant.Point) error
}

// DocEmbeddingResolver resolves embedding model configs at runtime.
type DocEmbeddingResolver interface {
	ResolveEmbeddingConfig(ctx context.Context, modelConfigID int64) (provider, baseURL, model, apiKey string, dimensions int, found bool, err error)
}

// DocConfig holds DocWorker tuning. Zero values use production defaults.
type DocConfig struct {
	Workers            int
	BatchSize          int
	LeaseTTL           time.Duration
	LeaseRenewInterval time.Duration
	AutoClaimInterval  time.Duration
	AutoClaimMinIdle   time.Duration
	OrphanScanInterval time.Duration
	OrphanThreshold    time.Duration
	BlockTimeout       time.Duration
}

func (c DocConfig) withDefaults() DocConfig {
	if c.Workers <= 0 {
		c.Workers = 2
	}
	if c.BatchSize <= 0 {
		c.BatchSize = defaultDocBatchSize
	}
	if c.LeaseTTL <= 0 {
		c.LeaseTTL = 30 * time.Second
	}
	if c.LeaseRenewInterval <= 0 {
		c.LeaseRenewInterval = 10 * time.Second
	}
	if c.AutoClaimInterval <= 0 {
		c.AutoClaimInterval = 30 * time.Second
	}
	if c.AutoClaimMinIdle <= 0 {
		c.AutoClaimMinIdle = 90 * time.Second
	}
	if c.OrphanScanInterval <= 0 {
		c.OrphanScanInterval = 30 * time.Second
	}
	if c.OrphanThreshold <= 0 {
		c.OrphanThreshold = 60 * time.Second
	}
	if c.BlockTimeout <= 0 {
		c.BlockTimeout = 2 * time.Second
	}
	return c
}

// DocWorker consumes the documents stream and processes uploaded documents
// into chunks, embeddings and Qdrant points.
type DocWorker struct {
	cfg        DocConfig
	store      DocStore
	blobs      DocBlobStore
	vectors    DocVectorStore
	embedder   aiclient.Embedder
	models     DocEmbeddingResolver
	rdb        *goredis.Client
	log        *slog.Logger
	consumer   string
	now        func() time.Time
	loopCtx    context.Context
	loopCancel context.CancelFunc
	baseCtx    context.Context
	baseCancel context.CancelFunc
	wg         sync.WaitGroup
}

// NewDocWorker creates a DocWorker.
func NewDocWorker(cfg DocConfig, store DocStore, blobs DocBlobStore, vectors DocVectorStore, embedder aiclient.Embedder, models DocEmbeddingResolver, rdb *goredis.Client, log *slog.Logger) *DocWorker {
	if log == nil {
		log = slog.Default()
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	var randBytes [4]byte
	_, _ = rand.Read(randBytes[:])
	consumer := fmt.Sprintf("doc-%s-%d-%s", host, os.Getpid(), hex.EncodeToString(randBytes[:]))
	return &DocWorker{
		cfg:      cfg.withDefaults(),
		store:    store,
		blobs:    blobs,
		vectors:  vectors,
		embedder: embedder,
		models:   models,
		rdb:      rdb,
		log:      log,
		consumer: consumer,
		now:      time.Now,
	}
}

func docLeaseKey(docID int64) string {
	return fmt.Sprintf("%s%d", docLeaseKeyPrefix, docID)
}

// Start ensures the consumer group and starts consumer, recovery and orphan
// scanner goroutines.
func (w *DocWorker) Start(ctx context.Context) error {
	if err := w.ensureGroup(ctx); err != nil {
		return err
	}
	w.baseCtx, w.baseCancel = context.WithCancel(ctx)
	w.loopCtx, w.loopCancel = context.WithCancel(w.baseCtx)

	w.wg.Add(w.cfg.Workers + 2)
	for i := 0; i < w.cfg.Workers; i++ {
		go w.consumeLoop()
	}
	go w.recoveryLoop()
	go w.orphanLoop()
	w.log.Info("doc worker started", "workers", w.cfg.Workers, "consumer", w.consumer, "stream", knowledge.DocsStream, "group", knowledge.DocGroup)
	return nil
}

// Stop stops consuming new documents and waits for in-flight work until ctx
// is done; when ctx expires in-flight processing is canceled.
func (w *DocWorker) Stop(ctx context.Context) error {
	if w.loopCancel != nil {
		w.loopCancel()
	}
	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		if w.baseCancel != nil {
			w.baseCancel()
		}
		w.log.Info("doc worker stopped")
		return nil
	case <-ctx.Done():
		if w.baseCancel != nil {
			w.baseCancel()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		w.log.Warn("doc worker stopped after shutdown timeout")
		return ctx.Err()
	}
}

func (w *DocWorker) ensureGroup(ctx context.Context) error {
	err := w.rdb.XGroupCreateMkStream(ctx, knowledge.DocsStream, knowledge.DocGroup, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("create doc consumer group: %w", err)
	}
	return nil
}

func (w *DocWorker) consumeLoop() {
	defer w.wg.Done()
	ctx := w.loopCtx
	for {
		if ctx.Err() != nil {
			return
		}
		streams, err := w.rdb.XReadGroup(ctx, &goredis.XReadGroupArgs{
			Group:    knowledge.DocGroup,
			Consumer: w.consumer,
			Streams:  []string{knowledge.DocsStream, ">"},
			Count:    1,
			Block:    w.cfg.BlockTimeout,
		}).Result()
		if err != nil {
			if errors.Is(err, goredis.Nil) {
				continue
			}
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			if strings.Contains(err.Error(), "NOGROUP") {
				if groupErr := w.ensureGroup(ctx); groupErr != nil {
					w.log.Warn("recreate doc consumer group failed", "err", groupErr)
				}
				continue
			}
			w.log.Warn("doc xreadgroup failed", "err", err)
			sleepCtx(ctx, 500*time.Millisecond)
			continue
		}
		for _, stream := range streams {
			for _, msg := range stream.Messages {
				w.handleStreamMessage(w.baseCtx, msg)
			}
		}
	}
}

func (w *DocWorker) handleStreamMessage(ctx context.Context, msg goredis.XMessage) {
	raw, ok := msg.Values["documentId"]
	if !ok {
		w.ack(ctx, msg.ID)
		return
	}
	s, ok := raw.(string)
	if !ok {
		s = fmt.Sprint(raw)
	}
	docID, err := strconv.ParseInt(s, 10, 64)
	if err != nil || docID <= 0 {
		w.ack(ctx, msg.ID)
		return
	}
	if err := w.processDocument(ctx, docID); err != nil {
		if errors.Is(err, errDocLeaseHeld) {
			return
		}
		w.log.Error("process document failed", "documentId", docID, "messageId", msg.ID, "err", err)
		return
	}
	w.ack(ctx, msg.ID)
}

func (w *DocWorker) ack(ctx context.Context, messageID string) {
	ackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := w.rdb.XAck(ackCtx, knowledge.DocsStream, knowledge.DocGroup, messageID).Err(); err != nil {
		w.log.Warn("doc xack failed", "messageId", messageID, "err", err)
	}
}

func (w *DocWorker) recoveryLoop() {
	defer w.wg.Done()
	ctx := w.loopCtx
	w.runAutoClaim()
	ticker := time.NewTicker(w.cfg.AutoClaimInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runAutoClaim()
		}
	}
}

func (w *DocWorker) runAutoClaim() {
	ctx := w.baseCtx
	start := "0-0"
	for {
		if ctx.Err() != nil {
			return
		}
		messages, next, err := w.rdb.XAutoClaim(ctx, &goredis.XAutoClaimArgs{
			Stream:   knowledge.DocsStream,
			Group:    knowledge.DocGroup,
			Consumer: w.consumer,
			MinIdle:  w.cfg.AutoClaimMinIdle,
			Start:    start,
			Count:    10,
		}).Result()
		if err != nil {
			if ctx.Err() == nil {
				w.log.Warn("doc xautoclaim failed", "err", err)
			}
			return
		}
		for _, msg := range messages {
			w.handleStreamMessage(ctx, msg)
		}
		if len(messages) == 0 || next == "" || next == "0-0" {
			return
		}
		start = next
	}
}

func (w *DocWorker) orphanLoop() {
	defer w.wg.Done()
	ctx := w.loopCtx
	ticker := time.NewTicker(w.cfg.OrphanScanInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.scanOrphans()
		}
	}
}

func (w *DocWorker) scanOrphans() {
	ctx := w.loopCtx
	now := w.now().UTC()
	ids, err := w.store.ListOrphanPendingDocuments(ctx, now.Add(-w.cfg.OrphanThreshold), 100)
	if err != nil {
		if ctx.Err() == nil {
			w.log.Warn("scan orphan pending documents failed", "err", err)
		}
		return
	}
	for _, id := range ids {
		if err := w.rdb.XAdd(ctx, &goredis.XAddArgs{
			Stream: knowledge.DocsStream,
			Values: map[string]any{"documentId": strconv.FormatInt(id, 10)},
		}).Err(); err != nil {
			if ctx.Err() == nil {
				w.log.Warn("re-enqueue orphan document failed", "documentId", id, "err", err)
			}
			continue
		}
		w.log.Info("re-enqueued orphan pending document", "documentId", id)
	}
}

// processDocument claims and processes one document. Returning nil means the
// stream message can be acknowledged.
func (w *DocWorker) processDocument(ctx context.Context, docID int64) error {
	acquired, err := w.rdb.SetNX(ctx, docLeaseKey(docID), w.consumer, w.cfg.LeaseTTL).Result()
	if err != nil {
		return fmt.Errorf("acquire document lease: %w", err)
	}
	if !acquired {
		return errDocLeaseHeld
	}
	defer w.releaseLease(docID)

	doc, err := w.store.FindDocumentByID(ctx, docID)
	if err != nil {
		if errors.Is(err, knowledge.ErrNotFound) {
			return nil
		}
		return err
	}
	if doc.Status == knowledge.DocStatusReady || doc.Status == knowledge.DocStatusFailed {
		return nil
	}
	now := w.now().UTC()
	claimed, err := w.store.ClaimDocument(ctx, docID, now)
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}

	renewCtx, cancelRenew := context.WithCancel(ctx)
	defer cancelRenew()
	go w.renewLeaseLoop(renewCtx, docID)

	kb, err := w.store.FindKBByID(ctx, doc.KBID)
	if err != nil {
		if errors.Is(err, knowledge.ErrNotFound) {
			w.failDocument(ctx, docID, "所属知识库不存在或已删除")
			return nil
		}
		return err
	}

	provider, baseURL, modelName, apiKey, dimensions, found, err := w.models.ResolveEmbeddingConfig(ctx, kb.EmbeddingModelID)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log.Warn("resolve embedding config failed", "documentId", docID, "kbId", kb.ID, "err", err)
		w.failDocument(ctx, docID, "加载嵌入模型配置失败，请检查模型配置后重新处理")
		return nil
	}
	if !found {
		w.failDocument(ctx, docID, "嵌入模型配置不存在或不可用，请检查后重新处理")
		return nil
	}
	if dimensions > 0 && dimensions != kb.Dimensions {
		w.failDocument(ctx, docID, fmt.Sprintf("向量维度不匹配：知识库期望 %d，模型配置为 %d", kb.Dimensions, dimensions))
		return nil
	}

	data, err := w.blobs.GetObject(ctx, doc.ObjectKey)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log.Warn("read document object failed", "documentId", docID, "key", doc.ObjectKey, "err", err)
		w.failDocument(ctx, docID, "读取文档原文件失败，请重新上传或稍后重新处理")
		return nil
	}

	fileName := doc.FileName
	if doc.SourceType == knowledge.SourceTypeText || fileName == "" {
		fileName = "document.txt"
	}
	text, err := knowledge.ExtractTextFromFile(fileName, data)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log.Info("extract document text failed", "documentId", docID, "name", doc.Name, "err", err)
		msg := err.Error()
		if !utf8.ValidString(msg) || msg == "" {
			msg = "文档解析失败"
		}
		w.failDocument(ctx, docID, msg)
		return nil
	}

	chunks := knowledge.SplitChunks(text, kb.ChunkSize, kb.ChunkOverlap)
	if len(chunks) == 0 {
		w.failDocument(ctx, docID, "未提取到文本")
		return nil
	}
	inputs := make([]knowledge.ChunkInput, len(chunks))
	for i, c := range chunks {
		inputs[i] = knowledge.ChunkInput{Content: c, CharCount: utf8.RuneCountInString(c)}
	}

	// Idempotency: remove old vector points before rebuilding chunks.
	if err := w.vectors.DeletePointsByDocument(ctx, kb.CollectionName, doc.ID); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log.Warn("delete old document points failed", "documentId", docID, "collection", kb.CollectionName, "err", err)
		w.failDocument(ctx, docID, "清理旧向量数据失败，请稍后重新处理")
		return nil
	}

	records, err := w.store.ReplaceChunks(ctx, doc.ID, kb.ID, inputs, w.now().UTC())
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log.Error("replace document chunks failed", "documentId", docID, "err", err)
		w.failDocument(ctx, docID, "保存文档分块失败，请稍后重新处理")
		return nil
	}

	vectors := make([][]float32, 0, len(records))
	cfg := aiclient.EmbedConfig{
		Provider:   provider,
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Model:      modelName,
		Dimensions: kb.Dimensions,
	}
	for start := 0; start < len(records); start += w.cfg.BatchSize {
		end := start + w.cfg.BatchSize
		if end > len(records) {
			end = len(records)
		}
		batchTexts := make([]string, end-start)
		for i := start; i < end; i++ {
			batchTexts[i-start] = inputs[i].Content
		}
		vecs, embedErr := w.embedder.Embed(ctx, cfg, batchTexts)
		if embedErr != nil || len(vecs) != len(batchTexts) {
			if ctx.Err() != nil {
				w.cleanupPartial(ctx, doc.ID, kb.CollectionName)
				return ctx.Err()
			}
			reason := "调用 Embedding 服务失败，请稍后重新处理"
			if embedErr != nil {
				w.log.Warn("embed document chunks failed", "documentId", docID, "err", embedErr)
				reason = "调用 Embedding 服务失败：" + aiclient.DescribeError(embedErr)
			} else {
				w.log.Warn("embed document chunks returned wrong count", "documentId", docID, "expected", len(batchTexts), "got", len(vecs))
			}
			w.cleanupPartial(ctx, doc.ID, kb.CollectionName)
			w.failDocument(ctx, docID, reason)
			return nil
		}
		for offset, vec := range vecs {
			if len(vec) != kb.Dimensions {
				reason := fmt.Sprintf("向量维度不匹配：期望 %d，实际 %d", kb.Dimensions, len(vec))
				w.cleanupPartial(ctx, doc.ID, kb.CollectionName)
				w.failDocument(ctx, docID, reason)
				return nil
			}
			vectors = append(vectors, vec)
			_ = offset
		}
	}

	points := make([]qdrant.Point, 0, len(records))
	for i := range records {
		rec := records[i]
		points = append(points, qdrant.Point{
			ID:     uint64(rec.ID),
			Vector: vectors[i],
			Payload: map[string]any{
				"kb_id":         rec.KBID,
				"document_id":   rec.DocumentID,
				"chunk_id":      rec.ID,
				"chunk_index":   rec.ChunkIndex,
				"document_name": doc.Name,
				"content":       rec.Content,
				"char_count":    rec.CharCount,
			},
		})
	}
	if err := w.vectors.UpsertPoints(ctx, kb.CollectionName, points); err != nil {
		if ctx.Err() != nil {
			w.cleanupPartial(ctx, doc.ID, kb.CollectionName)
			return ctx.Err()
		}
		w.log.Warn("upsert document points failed", "documentId", docID, "collection", kb.CollectionName, "err", err)
		w.cleanupPartial(ctx, doc.ID, kb.CollectionName)
		w.failDocument(ctx, docID, "写入向量数据失败，请稍后重新处理")
		return nil
	}

	updated, err := w.store.MarkDocumentReady(ctx, doc.ID, len(records), w.now().UTC())
	if err != nil {
		return err
	}
	if !updated {
		// The document was deleted or otherwise changed while processing.
		w.cleanupPartial(ctx, doc.ID, kb.CollectionName)
	}
	return nil
}

func (w *DocWorker) cleanupPartial(ctx context.Context, docID int64, collection string) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := w.store.DeleteChunksByDocument(cleanupCtx, docID); err != nil {
		w.log.Warn("cleanup document chunks failed", "documentId", docID, "err", err)
	}
	if err := w.vectors.DeletePointsByDocument(cleanupCtx, collection, docID); err != nil {
		w.log.Warn("cleanup document points failed", "documentId", docID, "collection", collection, "err", err)
	}
}

func (w *DocWorker) failDocument(ctx context.Context, docID int64, message string) {
	message = truncateRunes(message, maxDocErrorRunes)
	failCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := w.store.MarkDocumentFailed(failCtx, docID, message, w.now().UTC()); err != nil {
		w.log.Error("mark document failed", "documentId", docID, "err", err)
	}
}

func (w *DocWorker) releaseLease(docID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := releaseLeaseScript.Run(ctx, w.rdb, []string{docLeaseKey(docID)}, w.consumer).Err(); err != nil {
		w.log.Warn("release document lease failed", "documentId", docID, "err", err)
	}
}

func (w *DocWorker) renewLeaseLoop(ctx context.Context, docID int64) {
	ticker := time.NewTicker(w.cfg.LeaseRenewInterval)
	defer ticker.Stop()
	key := docLeaseKey(docID)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			err := w.rdb.Set(rctx, key, w.consumer, w.cfg.LeaseTTL).Err()
			cancel()
			if err != nil && ctx.Err() == nil {
				w.log.Warn("renew document lease failed", "documentId", docID, "err", err)
			}
		}
	}
}
