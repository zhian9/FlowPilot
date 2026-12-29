package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/flowpilot/flowpilot/backend/internal/module/knowledge"
	"github.com/flowpilot/flowpilot/backend/internal/platform/aiclient"
	"github.com/flowpilot/flowpilot/backend/internal/platform/qdrant"
)

// ---------- fakes ----------

type docFakeStore struct {
	mu       sync.Mutex
	docs     map[int64]*knowledge.Document
	kbs      map[int64]*knowledge.KnowledgeBase
	chunks   map[int64][]knowledge.Chunk
	nextID   int64
	claimErr error
}

func newDocFakeStore() *docFakeStore {
	return &docFakeStore{
		docs:   map[int64]*knowledge.Document{},
		kbs:    map[int64]*knowledge.KnowledgeBase{},
		chunks: map[int64][]knowledge.Chunk{},
		nextID: 100,
	}
}

func (s *docFakeStore) addKB(kb knowledge.KnowledgeBase) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := kb
	s.kbs[kb.ID] = &cp
}

func (s *docFakeStore) addDoc(doc knowledge.Document) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := doc
	s.docs[doc.ID] = &cp
}

func (s *docFakeStore) doc(id int64) knowledge.Document {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.docs[id]; ok {
		return *d
	}
	return knowledge.Document{}
}

func (s *docFakeStore) docChunks(id int64) []knowledge.Chunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]knowledge.Chunk(nil), s.chunks[id]...)
}

func (s *docFakeStore) setChunks(id int64, chunks []knowledge.Chunk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chunks[id] = append([]knowledge.Chunk(nil), chunks...)
}

func (s *docFakeStore) FindDocumentByID(_ context.Context, docID int64) (*knowledge.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[docID]
	if !ok {
		return nil, knowledge.ErrNotFound
	}
	cp := *d
	return &cp, nil
}

func (s *docFakeStore) FindKBByID(_ context.Context, id int64) (*knowledge.KnowledgeBase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kb, ok := s.kbs[id]
	if !ok {
		return nil, knowledge.ErrNotFound
	}
	cp := *kb
	return &cp, nil
}

func (s *docFakeStore) ClaimDocument(_ context.Context, docID int64, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.claimErr != nil {
		return false, s.claimErr
	}
	doc, ok := s.docs[docID]
	if !ok {
		return false, nil
	}
	if doc.Status != knowledge.DocStatusPending && doc.Status != knowledge.DocStatusProcessing {
		return false, nil
	}
	doc.Status = knowledge.DocStatusProcessing
	doc.ErrorMessage = ""
	doc.UpdatedAt = now
	return true, nil
}

func (s *docFakeStore) ReplaceChunks(_ context.Context, docID, kbID int64, chunks []knowledge.ChunkInput, now time.Time) ([]knowledge.Chunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.docs[docID]; !ok {
		return nil, errors.New("document missing")
	}
	rows := make([]knowledge.Chunk, 0, len(chunks))
	for i, c := range chunks {
		rows = append(rows, knowledge.Chunk{
			ID:         s.nextID,
			KBID:       kbID,
			DocumentID: docID,
			ChunkIndex: i,
			Content:    c.Content,
			CharCount:  c.CharCount,
			CreatedAt:  now,
		})
		s.nextID++
	}
	s.chunks[docID] = rows
	return append([]knowledge.Chunk(nil), rows...), nil
}

func (s *docFakeStore) DeleteChunksByDocument(_ context.Context, docID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.chunks, docID)
	return nil
}

func (s *docFakeStore) MarkDocumentReady(_ context.Context, docID int64, chunkCount int, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok || doc.Status != knowledge.DocStatusProcessing {
		return false, nil
	}
	doc.Status = knowledge.DocStatusReady
	doc.ChunkCount = chunkCount
	doc.ErrorMessage = ""
	doc.UpdatedAt = now
	return true, nil
}

func (s *docFakeStore) MarkDocumentFailed(_ context.Context, docID int64, message string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok || doc.Status != knowledge.DocStatusProcessing {
		return false, nil
	}
	doc.Status = knowledge.DocStatusFailed
	doc.ErrorMessage = message
	doc.UpdatedAt = now
	return true, nil
}

func (s *docFakeStore) ListOrphanPendingDocuments(_ context.Context, cutoff time.Time, limit int) ([]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []int64
	for id, doc := range s.docs {
		if doc.Status == knowledge.DocStatusPending && doc.UpdatedAt.Before(cutoff) {
			ids = append(ids, id)
		}
	}
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

type docFakeBlobs struct {
	mu      sync.Mutex
	objects map[string][]byte
	getErr  error
	gets    []string
}

func (b *docFakeBlobs) GetObject(_ context.Context, key string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gets = append(b.gets, key)
	if b.getErr != nil {
		return nil, b.getErr
	}
	data, ok := b.objects[key]
	if !ok {
		return nil, fmt.Errorf("object %s not found", key)
	}
	return append([]byte(nil), data...), nil
}

type docFakeVectors struct {
	mu           sync.Mutex
	deleted      []int64
	deleteErr    error
	upserted     map[string][]qdrant.Point
	upsertCalls  int
	upsertErr    error
	deletePoints int
}

func newDocFakeVectors() *docFakeVectors {
	return &docFakeVectors{upserted: map[string][]qdrant.Point{}}
}

func (v *docFakeVectors) DeletePointsByDocument(_ context.Context, _ string, documentID int64) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.deleted = append(v.deleted, documentID)
	v.deletePoints++
	if v.deleteErr != nil {
		return v.deleteErr
	}
	for col, pts := range v.upserted {
		kept := pts[:0]
		for _, p := range pts {
			if docID, _ := p.Payload["document_id"].(int64); docID == documentID {
				continue
			}
			kept = append(kept, p)
		}
		v.upserted[col] = kept
	}
	return nil
}

func (v *docFakeVectors) UpsertPoints(_ context.Context, collection string, points []qdrant.Point) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.upsertCalls++
	if v.upsertErr != nil {
		return v.upsertErr
	}
	v.upserted[collection] = append(v.upserted[collection], points...)
	return nil
}

type docFakeEmbedder struct {
	mu      sync.Mutex
	calls   int
	batches [][]string
	cfgs    []aiclient.EmbedConfig
	fn      func(cfg aiclient.EmbedConfig, texts []string) ([][]float32, error)
}

func (e *docFakeEmbedder) Embed(_ context.Context, cfg aiclient.EmbedConfig, texts []string) ([][]float32, error) {
	e.mu.Lock()
	e.calls++
	e.batches = append(e.batches, append([]string(nil), texts...))
	e.cfgs = append(e.cfgs, cfg)
	fn := e.fn
	e.mu.Unlock()
	if fn != nil {
		return fn(cfg, texts)
	}
	out := make([][]float32, len(texts))
	for i, text := range texts {
		vec := make([]float32, cfg.Dimensions)
		for j := range vec {
			vec[j] = float32(utf8.RuneCountInString(text) + j)
		}
		out[i] = vec
	}
	return out, nil
}

type docFakeModels struct {
	mu         sync.Mutex
	provider   string
	baseURL    string
	model      string
	apiKey     string
	dimensions int
	found      bool
	err        error
	calls      []int64
}

func (m *docFakeModels) ResolveEmbeddingConfig(_ context.Context, modelConfigID int64) (string, string, string, string, int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, modelConfigID)
	if m.err != nil {
		return "", "", "", "", 0, false, m.err
	}
	if !m.found {
		return "", "", "", "", 0, false, nil
	}
	return m.provider, m.baseURL, m.model, m.apiKey, m.dimensions, true, nil
}

type docWorkerFixture struct {
	mr      *miniredis.Miniredis
	rdb     *goredis.Client
	store   *docFakeStore
	blobs   *docFakeBlobs
	vectors *docFakeVectors
	embed   *docFakeEmbedder
	models  *docFakeModels
	worker  *DocWorker
}

func newDocWorkerFixture(t *testing.T) *docWorkerFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	f := &docWorkerFixture{
		mr:      mr,
		rdb:     rdb,
		store:   newDocFakeStore(),
		blobs:   &docFakeBlobs{objects: map[string][]byte{}},
		vectors: newDocFakeVectors(),
		embed:   &docFakeEmbedder{},
		models: &docFakeModels{
			provider: "openai_compatible", baseURL: "http://embed.local/v1",
			model: "embed-model", apiKey: "sk-secret", dimensions: 3, found: true,
		},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	f.worker = NewDocWorker(DocConfig{Workers: 1, BatchSize: 16, BlockTimeout: 20 * time.Millisecond}, f.store, f.blobs, f.vectors, f.embed, f.models, rdb, log)
	f.store.addKB(knowledge.KnowledgeBase{
		ID: 1, UserID: 1, Name: "kb", EmbeddingModelID: 7, CollectionName: "kb_1",
		Dimensions: 3, ChunkSize: 100, ChunkOverlap: 10,
	})
	return f
}

// seedDoc adds a document (pending by default) and stores its text object.
func (f *docWorkerFixture) seedDoc(id int64, sourceType, name, key, content string) knowledge.Document {
	if sourceType == knowledge.SourceTypeText {
		f.blobs.objects[key] = []byte(content)
	} else {
		f.blobs.objects[key] = []byte(content)
	}
	doc := knowledge.Document{
		ID: id, KBID: 1, Name: name, SourceType: sourceType, ObjectKey: key,
		FileName: "doc.txt", FileSize: int64(len(content)), MimeType: "text/plain",
		Status: knowledge.DocStatusPending,
	}
	f.store.addDoc(doc)
	return doc
}

// ---------- tests ----------

func TestDocProcessSuccess(t *testing.T) {
	f := newDocWorkerFixture(t)
	content := strings.Repeat("a", 150) // chunkSize=100, overlap=10 -> chunks 100 + 60
	doc := f.seedDoc(10, knowledge.SourceTypeText, "文本一", "kb/1/text/abc.txt", content)

	if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
		t.Fatalf("processDocument: %v", err)
	}
	got := f.store.doc(doc.ID)
	if got.Status != knowledge.DocStatusReady || got.ChunkCount != 2 || got.ErrorMessage != "" {
		t.Fatalf("doc after success = %+v", got)
	}
	chunks := f.store.docChunks(doc.ID)
	if len(chunks) != 2 {
		t.Fatalf("chunks = %d, want 2", len(chunks))
	}
	if len(chunks[0].Content) != 100 || chunks[0].CharCount != 100 || chunks[1].CharCount != 60 || chunks[0].KBID != 1 || chunks[0].DocumentID != doc.ID {
		t.Fatalf("unexpected chunk rows: %+v", chunks)
	}
	if len(f.models.calls) != 1 || f.models.calls[0] != 7 {
		t.Fatalf("embedding model calls = %v, want [7]", f.models.calls)
	}
	if f.embed.calls != 1 || len(f.embed.batches[0]) != 2 || f.embed.cfgs[0].APIKey != "sk-secret" || f.embed.cfgs[0].Dimensions != 3 {
		t.Fatalf("embed calls=%d cfg=%+v", f.embed.calls, f.embed.cfgs)
	}
	pts := f.vectors.upserted["kb_1"]
	if len(pts) != 2 {
		t.Fatalf("upserted points = %d, want 2", len(pts))
	}
	for i, p := range pts {
		if p.ID != uint64(chunks[i].ID) || len(p.Vector) != 3 {
			t.Fatalf("point %d id=%d vec=%d", i, p.ID, len(p.Vector))
		}
		if p.Payload["kb_id"] != int64(1) || p.Payload["document_id"] != int64(10) || p.Payload["chunk_id"] != chunks[i].ID ||
			p.Payload["chunk_index"] != i || p.Payload["document_name"] != "文本一" ||
			p.Payload["content"] != chunks[i].Content || p.Payload["char_count"] != chunks[i].CharCount {
			t.Fatalf("point %d payload = %+v", i, p.Payload)
		}
	}
	// Lease released.
	if exists, err := f.rdb.Exists(context.Background(), docLeaseKey(doc.ID)).Result(); err != nil || exists != 0 {
		t.Fatalf("lease exists=%d err=%v", exists, err)
	}
}

func TestDocProcessFileAndBatching(t *testing.T) {
	f := newDocWorkerFixture(t)
	f.worker.cfg.BatchSize = 2
	// 5 chunks: 450 runes, chunkSize 100 overlap 10 -> starts 0,90,180,270,360 => 5 chunks.
	content := strings.Repeat("b", 450)
	doc := f.seedDoc(11, knowledge.SourceTypeFile, "file-doc", "kb/1/file.txt", content)
	if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
		t.Fatalf("processDocument: %v", err)
	}
	if got := f.store.doc(doc.ID); got.Status != knowledge.DocStatusReady || got.ChunkCount != 5 {
		t.Fatalf("doc = %+v", got)
	}
	if f.embed.calls != 3 {
		t.Fatalf("embed calls = %d, want 3 batches (2+2+1)", f.embed.calls)
	}
	if len(f.embed.batches[0]) != 2 || len(f.embed.batches[2]) != 1 {
		t.Fatalf("batches = %v", f.embed.batches)
	}
}

func TestDocProcessSkipsTerminalStates(t *testing.T) {
	f := newDocWorkerFixture(t)
	for _, status := range []string{knowledge.DocStatusReady, knowledge.DocStatusFailed, "unknown"} {
		doc := f.seedDoc(20, knowledge.SourceTypeText, "skip", fmt.Sprintf("kb/1/text/%s.txt", status), "hello")
		f.store.docs[doc.ID].Status = status
		if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
			t.Fatalf("process %s: %v", status, err)
		}
		if got := f.store.doc(doc.ID); got.Status != status {
			t.Fatalf("status changed for %s: %+v", status, got)
		}
	}
	if f.embed.calls != 0 {
		t.Fatalf("embed should not be called for terminal docs, calls=%d", f.embed.calls)
	}
	// Missing document is ignored.
	if err := f.worker.processDocument(context.Background(), 9999); err != nil {
		t.Fatalf("missing doc: %v", err)
	}
}

func TestDocProcessFailures(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(f *docWorkerFixture, doc *knowledge.Document)
		wantSub  string
		wantErr  error
		wantNoPt bool
	}{
		{
			name: "kb missing",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.store.kbs = map[int64]*knowledge.KnowledgeBase{}
			},
			wantSub: "知识库不存在",
		},
		{
			name: "embedding config missing",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.models.found = false
			},
			wantSub: "嵌入模型配置不存在",
		},
		{
			name: "embedding config error",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.models.err = errors.New("db down")
			},
			wantSub: "加载嵌入模型配置失败",
		},
		{
			name: "embedding config dimension mismatch",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.models.dimensions = 4
			},
			wantSub: "向量维度不匹配",
		},
		{
			name: "object missing",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				delete(f.blobs.objects, doc.ObjectKey)
			},
			wantSub: "读取文档原文件失败",
		},
		{
			name: "unsupported extension",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.store.docs[doc.ID].SourceType = knowledge.SourceTypeFile
				f.store.docs[doc.ID].FileName = "a.docx"
			},
			wantSub: "不支持的文件类型",
		},
		{
			name: "empty text",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.blobs.objects[doc.ObjectKey] = []byte("   \n\t ")
			},
			wantSub: "未提取到文本",
		},
		{
			name: "delete old points fails",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.vectors.deleteErr = errors.New("qdrant down")
			},
			wantSub: "清理旧向量数据失败",
		},
		{
			name: "embedder error",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.embed.fn = func(aiclient.EmbedConfig, []string) ([][]float32, error) {
					return nil, &aiclient.APIError{StatusCode: 401, Message: "invalid api key sk-secret"}
				}
			},
			wantSub: "调用 Embedding 服务失败",
			// HTTP 401 is non-retryable; DescribeError should not echo the key.
		},
		{
			name: "embedder wrong count",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.embed.fn = func(aiclient.EmbedConfig, []string) ([][]float32, error) {
					return nil, nil
				}
			},
			wantSub: "调用 Embedding 服务失败",
		},
		{
			name: "embedder wrong dimension",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.embed.fn = func(aiclient.EmbedConfig, []string) ([][]float32, error) {
					return [][]float32{{1, 2}}, nil // 2 dims, kb expects 3
				}
			},
			wantSub: "向量维度不匹配",
		},
		{
			name: "qdrant upsert fails",
			setup: func(f *docWorkerFixture, doc *knowledge.Document) {
				f.vectors.upsertErr = errors.New("qdrant down")
			},
			wantSub: "写入向量数据失败",
		},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newDocWorkerFixture(t)
			doc := f.seedDoc(int64(100+i), knowledge.SourceTypeText, "doc", fmt.Sprintf("kb/1/text/%d.txt", i), "一些用于切分的文本内容")
			tc.setup(f, &doc)
			if err := f.worker.processDocument(context.Background(), doc.ID); !errors.Is(err, tc.wantErr) {
				t.Fatalf("processDocument err = %v, want %v", err, tc.wantErr)
			}
			got := f.store.doc(doc.ID)
			if got.Status != knowledge.DocStatusFailed {
				t.Fatalf("status = %q, want failed", got.Status)
			}
			if !strings.Contains(got.ErrorMessage, tc.wantSub) {
				t.Fatalf("errorMessage = %q, want contains %q", got.ErrorMessage, tc.wantSub)
			}
			if utf8.RuneCountInString(got.ErrorMessage) > maxDocErrorRunes {
				t.Fatalf("errorMessage too long: %d", utf8.RuneCountInString(got.ErrorMessage))
			}
			if strings.Contains(got.ErrorMessage, "sk-secret") {
				t.Fatalf("errorMessage leaked api key: %q", got.ErrorMessage)
			}
		})
	}
}

func TestDocProcessFailureCleansPartialData(t *testing.T) {
	f := newDocWorkerFixture(t)
	doc := f.seedDoc(30, knowledge.SourceTypeText, "doc", "kb/1/text/30.txt", strings.Repeat("x", 150))
	f.embed.fn = func(aiclient.EmbedConfig, []string) ([][]float32, error) {
		return nil, errors.New("embed down")
	}
	if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
		t.Fatalf("process: %v", err)
	}
	if got := f.store.doc(doc.ID); got.Status != knowledge.DocStatusFailed {
		t.Fatalf("status = %q", got.Status)
	}
	if chunks := f.store.docChunks(doc.ID); len(chunks) != 0 {
		t.Fatalf("partial chunks should be cleaned, got %d", len(chunks))
	}
	if len(f.vectors.upserted["kb_1"]) != 0 {
		t.Fatalf("no points should remain")
	}
	// delete old points called at start + cleanup.
	if len(f.vectors.deleted) < 2 {
		t.Fatalf("deleted calls = %v", f.vectors.deleted)
	}
	if f.models.calls[0] != 7 {
		t.Fatalf("model calls = %v", f.models.calls)
	}
}

func TestDocProcessIdempotentAndRecovery(t *testing.T) {
	f := newDocWorkerFixture(t)
	doc := f.seedDoc(40, knowledge.SourceTypeText, "doc", "kb/1/text/40.txt", strings.Repeat("y", 150))
	// Simulate an interrupted previous attempt: old chunks + old points,
	// status=processing.
	f.store.setChunks(doc.ID, []knowledge.Chunk{{ID: 1, KBID: 1, DocumentID: doc.ID, ChunkIndex: 0, Content: "stale"}})
	f.vectors.upserted["kb_1"] = []qdrant.Point{{ID: 1, Payload: map[string]any{"document_id": int64(40)}}}
	f.store.docs[doc.ID].Status = knowledge.DocStatusProcessing

	if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
		t.Fatalf("process: %v", err)
	}
	got := f.store.doc(doc.ID)
	if got.Status != knowledge.DocStatusReady || got.ChunkCount != 2 {
		t.Fatalf("doc = %+v", got)
	}
	chunks := f.store.docChunks(doc.ID)
	if len(chunks) != 2 {
		t.Fatalf("chunks = %d, want 2 (old replaced)", len(chunks))
	}
	pts := f.vectors.upserted["kb_1"]
	if len(pts) != 2 {
		t.Fatalf("points = %d, want 2 (old deleted)", len(pts))
	}
	for i, p := range pts {
		if p.ID != uint64(chunks[i].ID) {
			t.Fatalf("point %d id=%d, want chunk id %d", i, p.ID, chunks[i].ID)
		}
	}
	// Second processing is a no-op because document is ready.
	callsBefore := f.embed.calls
	if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
		t.Fatalf("second process: %v", err)
	}
	if f.embed.calls != callsBefore {
		t.Fatalf("ready doc should not be reprocessed")
	}
}

func TestDocProcessReprocessAfterFailure(t *testing.T) {
	f := newDocWorkerFixture(t)
	doc := f.seedDoc(41, knowledge.SourceTypeText, "doc", "kb/1/text/41.txt", "hello reprocess")
	f.embed.fn = func(aiclient.EmbedConfig, []string) ([][]float32, error) {
		return nil, errors.New("temporary")
	}
	if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
		t.Fatal(err)
	}
	if f.store.doc(doc.ID).Status != knowledge.DocStatusFailed {
		t.Fatal("expected failed")
	}
	// Simulate POST /documents/{id}/reprocess: reset pending and clear error.
	f.store.mu.Lock()
	d := f.store.docs[doc.ID]
	d.Status = knowledge.DocStatusPending
	d.ErrorMessage = ""
	d.ChunkCount = 0
	f.store.mu.Unlock()
	f.embed.fn = nil

	if err := f.worker.processDocument(context.Background(), doc.ID); err != nil {
		t.Fatal(err)
	}
	got := f.store.doc(doc.ID)
	if got.Status != knowledge.DocStatusReady || got.ErrorMessage != "" || got.ChunkCount != 1 {
		t.Fatalf("doc after reprocess = %+v", got)
	}
}

func TestFailDocumentTruncatesMessage(t *testing.T) {
	f := newDocWorkerFixture(t)
	doc := f.seedDoc(50, knowledge.SourceTypeText, "doc", "kb/1/text/50.txt", "text")
	f.store.docs[doc.ID].Status = knowledge.DocStatusProcessing
	f.worker.failDocument(context.Background(), doc.ID, strings.Repeat("错", 1500))
	got := f.store.doc(doc.ID)
	if got.Status != knowledge.DocStatusFailed {
		t.Fatalf("status = %q", got.Status)
	}
	if n := utf8.RuneCountInString(got.ErrorMessage); n != maxDocErrorRunes {
		t.Fatalf("message runes = %d, want %d", n, maxDocErrorRunes)
	}
}

func TestDocProcessLeaseConflict(t *testing.T) {
	f := newDocWorkerFixture(t)
	doc := f.seedDoc(60, knowledge.SourceTypeText, "doc", "kb/1/text/60.txt", "text")
	if err := f.rdb.Set(context.Background(), docLeaseKey(doc.ID), "other-worker", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	err := f.worker.processDocument(context.Background(), doc.ID)
	if !errors.Is(err, errDocLeaseHeld) {
		t.Fatalf("err = %v, want errDocLeaseHeld", err)
	}
	if f.store.doc(doc.ID).Status != knowledge.DocStatusPending {
		t.Fatal("doc should remain pending when lease held")
	}
}

func TestDocWorkerStartConsumesAndAcks(t *testing.T) {
	f := newDocWorkerFixture(t)
	doc := f.seedDoc(70, knowledge.SourceTypeText, "doc", "kb/1/text/70.txt", "stream consumed document")
	if err := f.rdb.XAdd(context.Background(), &goredis.XAddArgs{
		Stream: knowledge.DocsStream,
		Values: map[string]any{"documentId": "70"},
	}).Err(); err != nil {
		t.Fatalf("xadd: %v", err)
	}
	if err := f.worker.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitDocStatus(t, f.store, doc.ID, knowledge.DocStatusReady, 3*time.Second)
	// Wait for ack.
	deadline := time.Now().Add(2 * time.Second)
	for {
		pending, err := f.rdb.XPending(context.Background(), knowledge.DocsStream, knowledge.DocGroup).Result()
		if err == nil && pending.Count == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("message not acked, pending=%+v err=%v", pending, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.worker.Stop(stopCtx); err != nil {
		t.Errorf("Stop: %v", err)
	}
}

func TestDocWorkerOrphanScan(t *testing.T) {
	f := newDocWorkerFixture(t)
	f.worker.cfg.OrphanScanInterval = 15 * time.Millisecond
	f.worker.cfg.OrphanThreshold = time.Minute
	f.worker.cfg.BlockTimeout = 10 * time.Millisecond
	oldTime := time.Now().UTC().Add(-2 * time.Hour)
	f.store.addDoc(knowledge.Document{
		ID: 80, KBID: 1, Name: "orphan", SourceType: knowledge.SourceTypeText,
		ObjectKey: "kb/1/text/80.txt", FileSize: 5, Status: knowledge.DocStatusPending,
		CreatedAt: oldTime, UpdatedAt: oldTime,
	})
	f.blobs.objects["kb/1/text/80.txt"] = []byte("orphan doc text")

	if err := f.worker.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitDocStatus(t, f.store, 80, knowledge.DocStatusReady, 3*time.Second)
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.worker.Stop(stopCtx); err != nil {
		t.Errorf("Stop: %v", err)
	}
}

func TestDocWorkerXAUTOCLAIMRecovery(t *testing.T) {
	f := newDocWorkerFixture(t)
	f.seedDoc(90, knowledge.SourceTypeText, "doc", "kb/1/text/90.txt", "recovered doc")
	f.worker.cfg.AutoClaimInterval = 20 * time.Millisecond
	f.worker.cfg.AutoClaimMinIdle = 30 * time.Millisecond
	f.worker.cfg.BlockTimeout = 10 * time.Millisecond
	ctx := context.Background()
	if err := f.rdb.XGroupCreateMkStream(ctx, knowledge.DocsStream, knowledge.DocGroup, "0").Err(); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := f.rdb.XAdd(ctx, &goredis.XAddArgs{
		Stream: knowledge.DocsStream,
		Values: map[string]any{"documentId": "90"},
	}).Err(); err != nil {
		t.Fatalf("xadd: %v", err)
	}
	read, err := f.rdb.XReadGroup(ctx, &goredis.XReadGroupArgs{
		Group: knowledge.DocGroup, Consumer: "dead-consumer",
		Streams: []string{knowledge.DocsStream, ">"}, Count: 1, Block: -1,
	}).Result()
	if err != nil || len(read) == 0 || len(read[0].Messages) != 1 {
		t.Fatalf("dead consumer read = %v err=%v", read, err)
	}
	time.Sleep(40 * time.Millisecond)
	if err := f.worker.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitDocStatus(t, f.store, 90, knowledge.DocStatusReady, 3*time.Second)
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.worker.Stop(stopCtx); err != nil {
		t.Errorf("Stop: %v", err)
	}
}

func waitDocStatus(t *testing.T, store *docFakeStore, docID int64, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if got := store.doc(docID); got.Status == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("document %d status = %q, want %q", docID, store.doc(docID).Status, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
