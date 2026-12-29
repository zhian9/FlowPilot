package knowledge

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/module/modelconfig"
	"github.com/flowpilot/flowpilot/backend/internal/platform/aiclient"
	"github.com/flowpilot/flowpilot/backend/internal/platform/qdrant"
	"github.com/flowpilot/flowpilot/backend/internal/response"
)

// ---------- fakes ----------

type fakeKnowledgeRepo struct {
	kbs          map[int64]*KnowledgeBase
	docs         map[int64]*Document
	chunks       map[int64][]Chunk
	nextKB       int64
	nextDoc      int64
	nextChunk    int64
	createKBFail error
}

func newFakeKnowledgeRepo() *fakeKnowledgeRepo {
	return &fakeKnowledgeRepo{
		kbs:       map[int64]*KnowledgeBase{},
		docs:      map[int64]*Document{},
		chunks:    map[int64][]Chunk{},
		nextChunk: 1,
	}
}

func (r *fakeKnowledgeRepo) CreateKB(_ context.Context, kb *KnowledgeBase) error {
	if r.createKBFail != nil {
		return r.createKBFail
	}
	for _, existing := range r.kbs {
		if existing.UserID == kb.UserID && existing.Name == kb.Name {
			return ErrNameTaken
		}
	}
	r.nextKB++
	kb.ID = r.nextKB
	kb.CollectionName = "kb_" + itoa(kb.ID)
	cp := *kb
	r.kbs[kb.ID] = &cp
	return nil
}

func (r *fakeKnowledgeRepo) FindOwnedKB(_ context.Context, userID, id int64) (*KnowledgeBase, error) {
	kb, ok := r.kbs[id]
	if !ok || kb.UserID != userID {
		return nil, ErrNotFound
	}
	cp := *kb
	return &cp, nil
}

func (r *fakeKnowledgeRepo) FindKBByID(_ context.Context, id int64) (*KnowledgeBase, error) {
	kb, ok := r.kbs[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *kb
	return &cp, nil
}

func (r *fakeKnowledgeRepo) ListKBByUser(_ context.Context, userID int64) ([]KnowledgeBase, error) {
	var out []KnowledgeBase
	for _, kb := range r.kbs {
		if kb.UserID == userID {
			out = append(out, *kb)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (r *fakeKnowledgeRepo) UpdateKB(_ context.Context, userID, id int64, updates map[string]any) error {
	kb, ok := r.kbs[id]
	if !ok || kb.UserID != userID {
		return ErrNotFound
	}
	if name, ok := updates["name"].(string); ok {
		for _, existing := range r.kbs {
			if existing.ID != id && existing.UserID == userID && existing.Name == name {
				return ErrNameTaken
			}
		}
		kb.Name = name
	}
	if desc, ok := updates["description"].(string); ok {
		kb.Description = desc
	}
	if at, ok := updates["updated_at"].(time.Time); ok {
		kb.UpdatedAt = at
	}
	return nil
}

func (r *fakeKnowledgeRepo) DeleteKB(_ context.Context, userID, id int64) error {
	kb, ok := r.kbs[id]
	if !ok || kb.UserID != userID {
		return ErrNotFound
	}
	r.deleteKBCascade(id)
	return nil
}

func (r *fakeKnowledgeRepo) DeleteKBByID(_ context.Context, id int64) error {
	r.deleteKBCascade(id)
	return nil
}

func (r *fakeKnowledgeRepo) deleteKBCascade(id int64) {
	delete(r.kbs, id)
	for docID, doc := range r.docs {
		if doc.KBID == id {
			delete(r.docs, docID)
			delete(r.chunks, docID)
		}
	}
}

func (r *fakeKnowledgeRepo) KBStats(_ context.Context, kbIDs []int64) (map[int64]int64, map[int64]int64, error) {
	docs := map[int64]int64{}
	chunks := map[int64]int64{}
	for _, id := range kbIDs {
		docs[id] = 0
		chunks[id] = 0
	}
	for _, doc := range r.docs {
		if _, ok := docs[doc.KBID]; ok {
			docs[doc.KBID]++
			chunks[doc.KBID] += int64(len(r.chunks[doc.ID]))
		}
	}
	return docs, chunks, nil
}

func (r *fakeKnowledgeRepo) IsEmbeddingModelInUse(_ context.Context, modelConfigID int64) (bool, error) {
	for _, kb := range r.kbs {
		if kb.EmbeddingModelID == modelConfigID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeKnowledgeRepo) KnowledgeBaseIDsByUser(_ context.Context, userID int64) ([]int64, error) {
	var ids []int64
	for _, kb := range r.kbs {
		if kb.UserID == userID {
			ids = append(ids, kb.ID)
		}
	}
	return ids, nil
}

func (r *fakeKnowledgeRepo) CreateDocument(_ context.Context, doc *Document) error {
	r.nextDoc++
	doc.ID = r.nextDoc
	cp := *doc
	r.docs[doc.ID] = &cp
	return nil
}

func (r *fakeKnowledgeRepo) FindDocumentOwned(_ context.Context, userID, docID int64) (*Document, error) {
	doc, ok := r.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	kb, ok := r.kbs[doc.KBID]
	if !ok || kb.UserID != userID {
		return nil, ErrNotFound
	}
	cp := *doc
	return &cp, nil
}

func (r *fakeKnowledgeRepo) FindDocumentByID(_ context.Context, docID int64) (*Document, error) {
	doc, ok := r.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *doc
	return &cp, nil
}

func (r *fakeKnowledgeRepo) ListDocuments(_ context.Context, kbID int64, status string, page, pageSize int) ([]Document, int64, error) {
	var all []Document
	for _, doc := range r.docs {
		if doc.KBID == kbID && (status == "" || doc.Status == status) {
			all = append(all, *doc)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].CreatedAt.After(all[j].CreatedAt)
		}
		return all[i].ID > all[j].ID
	})
	total := int64(len(all))
	start := (page - 1) * pageSize
	if start >= len(all) {
		return []Document{}, total, nil
	}
	end := start + pageSize
	if end > len(all) {
		end = len(all)
	}
	return all[start:end], total, nil
}

func (r *fakeKnowledgeRepo) DeleteDocument(_ context.Context, docID int64) error {
	delete(r.docs, docID)
	delete(r.chunks, docID)
	return nil
}

func (r *fakeKnowledgeRepo) ResetDocumentForReprocess(_ context.Context, docID int64, now time.Time) (bool, error) {
	doc, ok := r.docs[docID]
	if !ok || doc.Status != DocStatusFailed {
		return false, nil
	}
	doc.Status = DocStatusPending
	doc.ErrorMessage = ""
	doc.ChunkCount = 0
	doc.UpdatedAt = now
	return true, nil
}

type fakeModelProvider struct {
	models map[int64]*modelconfig.EmbeddingModelInfo
}

func (f *fakeModelProvider) GetEmbeddingModel(_ context.Context, userID, id int64) (*modelconfig.EmbeddingModelInfo, error) {
	info, ok := f.models[id]
	if !ok {
		return nil, modelconfig.ErrNotFound
	}
	cp := *info
	return &cp, nil
}

type fakeVectorStore struct {
	created       []string
	createdDims   []int
	createErr     error
	deletedCols   []string
	deleteColErr  error
	searchResult  []qdrant.ScoredPoint
	searchErr     error
	searchCalls   int
	lastLimit     int
	lastThreshold float64
	lastKBID      int64
	deletedPoints []int64
	deletePtErr   error
}

func (f *fakeVectorStore) CreateCollection(_ context.Context, collection string, dimensions int) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.created = append(f.created, collection)
	f.createdDims = append(f.createdDims, dimensions)
	return nil
}

func (f *fakeVectorStore) DeleteCollection(_ context.Context, collection string) error {
	f.deletedCols = append(f.deletedCols, collection)
	return f.deleteColErr
}

func (f *fakeVectorStore) Search(_ context.Context, collection string, _ []float32, limit int, scoreThreshold float64, kbID int64) ([]qdrant.ScoredPoint, error) {
	f.searchCalls++
	f.lastLimit = limit
	f.lastThreshold = scoreThreshold
	f.lastKBID = kbID
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.searchResult, nil
}

func (f *fakeVectorStore) DeletePointsByDocument(_ context.Context, _ string, documentID int64) error {
	f.deletedPoints = append(f.deletedPoints, documentID)
	return f.deletePtErr
}

type fakeBlobStore struct {
	objects     map[string][]byte
	putErr      error
	removeErr   error
	prefixErr   error
	removedObjs []string
	removedPref []string
}

func (f *fakeBlobStore) PutObject(_ context.Context, key string, data []byte, _ string) error {
	if f.putErr != nil {
		return f.putErr
	}
	if f.objects == nil {
		f.objects = map[string][]byte{}
	}
	f.objects[key] = append([]byte(nil), data...)
	return nil
}

func (f *fakeBlobStore) RemoveObject(_ context.Context, key string) error {
	f.removedObjs = append(f.removedObjs, key)
	if f.removeErr != nil {
		return f.removeErr
	}
	delete(f.objects, key)
	return nil
}

func (f *fakeBlobStore) RemovePrefix(_ context.Context, prefix string) error {
	f.removedPref = append(f.removedPref, prefix)
	return f.prefixErr
}

type fakeDocQueue struct {
	enqueued []int64
	err      error
}

func (f *fakeDocQueue) EnqueueDocument(_ context.Context, id int64) error {
	f.enqueued = append(f.enqueued, id)
	return f.err
}

type fakeEmbedder struct {
	vectors   [][]float32
	err       error
	calls     int
	lastCfg   aiclient.EmbedConfig
	lastTexts []string
}

func (f *fakeEmbedder) Embed(_ context.Context, cfg aiclient.EmbedConfig, texts []string) ([][]float32, error) {
	f.calls++
	f.lastCfg = cfg
	f.lastTexts = append([]string(nil), texts...)
	if f.err != nil {
		return nil, f.err
	}
	if f.vectors != nil {
		return f.vectors, nil
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{0.1, 0.2}
	}
	return out, nil
}

type knowledgeFixture struct {
	svc    *Service
	repo   *fakeKnowledgeRepo
	models *fakeModelProvider
	vec    *fakeVectorStore
	blobs  *fakeBlobStore
	queue  *fakeDocQueue
	embed  *fakeEmbedder
	now    time.Time
}

func newKnowledgeFixture() *knowledgeFixture {
	f := &knowledgeFixture{
		repo:   newFakeKnowledgeRepo(),
		models: &fakeModelProvider{models: map[int64]*modelconfig.EmbeddingModelInfo{}},
		vec:    &fakeVectorStore{},
		blobs:  &fakeBlobStore{objects: map[string][]byte{}},
		queue:  &fakeDocQueue{},
		embed:  &fakeEmbedder{},
		now:    time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC),
	}
	f.svc = NewService(f.repo, f.models, f.vec, f.blobs, f.queue, f.embed)
	f.svc.now = func() time.Time { return f.now }
	return f
}

func (f *knowledgeFixture) addModel(id, userID int64, dims int) {
	f.models.models[id] = &modelconfig.EmbeddingModelInfo{
		ID: id, Name: "embed-" + itoa(id), Provider: "openai_compatible",
		BaseURL: "http://embed.local/v1", Model: "text-embedding-3-small", APIKey: "sk-test", Dimensions: dims,
	}
}

func (f *knowledgeFixture) createKB(t *testing.T, userID int64) KnowledgeBaseDTO {
	t.Helper()
	if len(f.models.models) == 0 {
		f.addModel(10, userID, 2)
	}
	cs := 200
	ov := 20
	dto, err := f.svc.CreateKnowledgeBase(context.Background(), userID, CreateKBRequest{
		Name: "kb-" + itoa(userID) + "-" + itoa(int64(len(f.repo.kbs)+1)), EmbeddingModelID: 10, ChunkSize: &cs, ChunkOverlap: &ov,
	})
	if err != nil {
		t.Fatalf("createKB: %v", err)
	}
	return dto
}

func assertAppErr(t *testing.T, err error, status, code int) {
	t.Helper()
	var appErr *response.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("got err %v (%T), want AppError %d/%d", err, err, status, code)
	}
	if appErr.HTTPStatus != status || appErr.Code != code {
		t.Fatalf("got AppError %d/%d (%s), want %d/%d", appErr.HTTPStatus, appErr.Code, appErr.Message, status, code)
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// ---------- knowledge base tests ----------

func TestCreateKnowledgeBaseValidation(t *testing.T) {
	f := newKnowledgeFixture()
	f.addModel(10, 1, 1536)
	ctx := context.Background()
	valid := func() CreateKBRequest {
		return CreateKBRequest{Name: "kb", EmbeddingModelID: 10}
	}
	cases := []struct {
		name string
		mod  func(*CreateKBRequest)
		code int
	}{
		{"empty name", func(r *CreateKBRequest) { r.Name = "" }, 40001},
		{"name too long", func(r *CreateKBRequest) { r.Name = strings.Repeat("a", 101) }, 40001},
		{"desc too long", func(r *CreateKBRequest) { r.Description = strings.Repeat("d", 501) }, 40001},
		{"missing model", func(r *CreateKBRequest) { r.EmbeddingModelID = 0 }, 40001},
		{"foreign model", func(r *CreateKBRequest) { r.EmbeddingModelID = 999 }, 40001},
		{"chunk size low", func(r *CreateKBRequest) { v := 99; r.ChunkSize = &v }, 40001},
		{"chunk size high", func(r *CreateKBRequest) { v := 2001; r.ChunkSize = &v }, 40001},
		{"overlap negative", func(r *CreateKBRequest) { v := -1; r.ChunkOverlap = &v }, 40001},
		{"overlap above half", func(r *CreateKBRequest) { cs, ov := 200, 101; r.ChunkSize = &cs; r.ChunkOverlap = &ov }, 40001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := valid()
			tc.mod(&req)
			_, err := f.svc.CreateKnowledgeBase(ctx, 1, req)
			assertAppErr(t, err, http.StatusBadRequest, tc.code)
		})
	}
	if len(f.repo.kbs) != 0 {
		t.Fatalf("invalid creates should not persist records, got %d", len(f.repo.kbs))
	}
	if len(f.vec.created) != 0 {
		t.Fatalf("invalid creates should not create collections")
	}
}

func TestCreateKnowledgeBaseDefaultsAndConflicts(t *testing.T) {
	f := newKnowledgeFixture()
	f.addModel(10, 1, 1536)
	f.addModel(11, 1, 0) // invalid dimensions
	ctx := context.Background()

	dto, err := f.svc.CreateKnowledgeBase(ctx, 1, CreateKBRequest{Name: "first", EmbeddingModelID: 10})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if dto.ChunkSize != 500 || dto.ChunkOverlap != 80 {
		t.Fatalf("defaults = %d/%d, want 500/80", dto.ChunkSize, dto.ChunkOverlap)
	}
	if dto.Dimensions != 1536 || dto.EmbeddingModelName != "embed-10" || dto.DocumentCount != 0 || dto.ChunkCount != 0 {
		t.Fatalf("unexpected dto: %+v", dto)
	}
	if len(f.vec.created) != 1 || f.vec.created[0] != "kb_1" || f.vec.createdDims[0] != 1536 {
		t.Fatalf("qdrant create = %v dims %v", f.vec.created, f.vec.createdDims)
	}

	// Same name by same user -> 40901.
	_, err = f.svc.CreateKnowledgeBase(ctx, 1, CreateKBRequest{Name: "first", EmbeddingModelID: 10})
	assertAppErr(t, err, http.StatusConflict, 40901)

	// Same name by another user is allowed.
	if _, err := f.svc.CreateKnowledgeBase(ctx, 2, CreateKBRequest{Name: "first", EmbeddingModelID: 10}); err != nil {
		t.Fatalf("other user same name: %v", err)
	}

	// Explicit chunk size smaller than default overlap clamps default overlap.
	cs := 120
	dto, err = f.svc.CreateKnowledgeBase(ctx, 1, CreateKBRequest{Name: "small", EmbeddingModelID: 10, ChunkSize: &cs})
	if err != nil {
		t.Fatalf("create small: %v", err)
	}
	if dto.ChunkOverlap != 60 {
		t.Fatalf("default overlap for chunkSize 120 = %d, want 60", dto.ChunkOverlap)
	}

	// Embedding model without dimensions is rejected.
	_, err = f.svc.CreateKnowledgeBase(ctx, 1, CreateKBRequest{Name: "bad-model", EmbeddingModelID: 11})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
}

func TestCreateKnowledgeBaseRollsBackOnQdrantFailure(t *testing.T) {
	f := newKnowledgeFixture()
	f.addModel(10, 1, 8)
	f.vec.createErr = errors.New("qdrant down")
	_, err := f.svc.CreateKnowledgeBase(context.Background(), 1, CreateKBRequest{Name: "rollback", EmbeddingModelID: 10})
	assertAppErr(t, err, http.StatusServiceUnavailable, 50301)
	if len(f.repo.kbs) != 0 {
		t.Fatalf("record should be rolled back, got %d", len(f.repo.kbs))
	}
}

func TestKnowledgeBaseCRUDAndOwnership(t *testing.T) {
	f := newKnowledgeFixture()
	ctx := context.Background()
	dto := f.createKB(t, 1)
	f.createKB(t, 2) // user 2's kb id=2

	// Other user's KB is 40401 for get/update/delete/search/list docs.
	_, err := f.svc.GetKnowledgeBase(ctx, 2, dto.ID)
	assertAppErr(t, err, http.StatusNotFound, 40401)
	_, err = f.svc.UpdateKnowledgeBase(ctx, 2, dto.ID, UpdateKBRequest{})
	assertAppErr(t, err, http.StatusNotFound, 40401)
	assertAppErr(t, f.svc.DeleteKnowledgeBase(ctx, 2, dto.ID), http.StatusNotFound, 40401)
	_, err = f.svc.Search(ctx, 2, dto.ID, SearchRequest{Query: "q"})
	assertAppErr(t, err, http.StatusNotFound, 40401)
	_, err = f.svc.ListDocuments(ctx, 2, dto.ID, "", 1, 20)
	assertAppErr(t, err, http.StatusNotFound, 40401)

	// List returns only the user's KBs.
	list, err := f.svc.ListKnowledgeBases(ctx, 1)
	if err != nil || len(list) != 1 || list[0].ID != dto.ID {
		t.Fatalf("list user 1 = %+v err %v", list, err)
	}

	// Update name/description; empty body returns current view.
	newName := "renamed"
	newDesc := "desc"
	updated, err := f.svc.UpdateKnowledgeBase(ctx, 1, dto.ID, UpdateKBRequest{Name: &newName, Description: &newDesc})
	if err != nil || updated.Name != "renamed" || updated.Description != "desc" {
		t.Fatalf("update = %+v err %v", updated, err)
	}
	// Duplicate rename -> 40901.
	dup := "placeholder"
	_, err = f.svc.UpdateKnowledgeBase(ctx, 1, dto.ID, UpdateKBRequest{Name: &dup})
	if err != nil {
		// user 1 has no kb-2, so this succeeds; rename back and test conflict properly.
		t.Fatalf("rename to unique failed: %v", err)
	}
	other, err := f.svc.CreateKnowledgeBase(ctx, 1, CreateKBRequest{Name: "other", EmbeddingModelID: 10})
	if err != nil {
		t.Fatalf("create other: %v", err)
	}
	_, err = f.svc.UpdateKnowledgeBase(ctx, 1, other.ID, UpdateKBRequest{Name: &dup})
	assertAppErr(t, err, http.StatusConflict, 40901)

	// Invalid update fields.
	empty := ""
	_, err = f.svc.UpdateKnowledgeBase(ctx, 1, dto.ID, UpdateKBRequest{Name: &empty})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	long := strings.Repeat("x", 501)
	_, err = f.svc.UpdateKnowledgeBase(ctx, 1, dto.ID, UpdateKBRequest{Description: &long})
	assertAppErr(t, err, http.StatusBadRequest, 40001)

	// Delete cascades DB rows and external cleanup; failures are logged and
	// do not block deletion.
	f.vec.deleteColErr = errors.New("qdrant down")
	f.blobs.prefixErr = errors.New("minio down")
	if err := f.svc.DeleteKnowledgeBase(ctx, 1, dto.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := f.repo.kbs[dto.ID]; ok {
		t.Fatal("kb should be deleted")
	}
	if len(f.vec.deletedCols) != 1 || f.vec.deletedCols[0] != "kb_1" {
		t.Fatalf("deleted collections = %v", f.vec.deletedCols)
	}
	if len(f.blobs.removedPref) != 1 || f.blobs.removedPref[0] != "kb/1/" {
		t.Fatalf("removed prefixes = %v", f.blobs.removedPref)
	}
}

func TestKnowledgeBaseIDs(t *testing.T) {
	f := newKnowledgeFixture()
	ctx := context.Background()
	f.createKB(t, 1)
	f.createKB(t, 2)
	ids, err := f.svc.KnowledgeBaseIDs(ctx, 1)
	if err != nil || len(ids) != 1 {
		t.Fatalf("ids = %v err %v", ids, err)
	}
	inUse, err := f.svc.IsEmbeddingModelInUse(ctx, 10)
	if err != nil || !inUse {
		t.Fatalf("in use = %v err %v", inUse, err)
	}
	inUse, _ = f.svc.IsEmbeddingModelInUse(ctx, 99)
	if inUse {
		t.Fatal("model 99 should not be in use")
	}
}

// ---------- search tests ----------

func TestSearch(t *testing.T) {
	f := newKnowledgeFixture()
	ctx := context.Background()
	dto := f.createKB(t, 1)
	f.vec.searchResult = []qdrant.ScoredPoint{
		{ID: 1, Score: 0.92, Payload: qdrant.ChunkPayload{ChunkID: 11, DocumentID: 2, DocumentName: "doc", ChunkIndex: 0, Content: "hi"}},
		{ID: 2, Score: 1.5, Payload: qdrant.ChunkPayload{ChunkID: 12, DocumentID: 2, DocumentName: "doc", ChunkIndex: 1, Content: "clamp"}},
		{ID: 3, Score: -0.2, Payload: qdrant.ChunkPayload{ChunkID: 13, DocumentID: 2, DocumentName: "doc", ChunkIndex: 2, Content: "neg"}},
	}
	res, err := f.svc.Search(ctx, 1, dto.ID, SearchRequest{Query: "query"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Chunks) != 3 {
		t.Fatalf("chunks = %d, want 3", len(res.Chunks))
	}
	if res.Chunks[0].Score != 1.0 || res.Chunks[1].Score != 0.92 || res.Chunks[2].Score != 0 {
		t.Fatalf("scores = %+v", res.Chunks)
	}
	if res.Chunks[0].ChunkID != 12 || res.Chunks[0].DocumentName != "doc" {
		t.Fatalf("chunk mapping wrong: %+v", res.Chunks[0])
	}
	if f.embed.calls != 1 || len(f.embed.lastTexts) != 1 || f.embed.lastTexts[0] != "query" {
		t.Fatalf("embed calls = %d texts %v", f.embed.calls, f.embed.lastTexts)
	}
	if f.embed.lastCfg.Dimensions != 2 || f.embed.lastCfg.APIKey != "sk-test" || f.embed.lastCfg.Model != "text-embedding-3-small" {
		t.Fatalf("embed cfg = %+v", f.embed.lastCfg)
	}
	if f.vec.lastLimit != 4 || f.vec.lastThreshold != 0 || f.vec.lastKBID != dto.ID {
		t.Fatalf("search args = limit %d threshold %v kb %d", f.vec.lastLimit, f.vec.lastThreshold, f.vec.lastKBID)
	}

	// Custom topK/threshold forwarded.
	topK := 7
	thr := 0.5
	if _, err := f.svc.Search(ctx, 1, dto.ID, SearchRequest{Query: "q", TopK: &topK, ScoreThreshold: &thr}); err != nil {
		t.Fatalf("search custom: %v", err)
	}
	if f.vec.lastLimit != 7 || f.vec.lastThreshold != 0.5 {
		t.Fatalf("custom args = %d/%v", f.vec.lastLimit, f.vec.lastThreshold)
	}

	// Validation.
	badTopK := 0
	badHigh := 11
	badThr := 1.1
	negThr := -0.1
	for _, req := range []SearchRequest{
		{Query: ""},
		{Query: strings.Repeat("q", 1001)},
		{Query: "q", TopK: &badTopK},
		{Query: "q", TopK: &badHigh},
		{Query: "q", ScoreThreshold: &badThr},
		{Query: "q", ScoreThreshold: &negThr},
	} {
		_, err := f.svc.Search(ctx, 1, dto.ID, req)
		assertAppErr(t, err, http.StatusBadRequest, 40001)
	}

	// Embedding failure -> 50301.
	f.embed.err = errors.New("upstream failed")
	_, err = f.svc.Search(ctx, 1, dto.ID, SearchRequest{Query: "q"})
	assertAppErr(t, err, http.StatusServiceUnavailable, 50301)
	f.embed.err = nil

	// Empty embedding -> 50301.
	f.embed.vectors = [][]float32{{}}
	_, err = f.svc.Search(ctx, 1, dto.ID, SearchRequest{Query: "q"})
	assertAppErr(t, err, http.StatusServiceUnavailable, 50301)
	f.embed.vectors = nil

	// Qdrant failure -> 50301.
	f.vec.searchErr = errors.New("qdrant down")
	_, err = f.svc.Search(ctx, 1, dto.ID, SearchRequest{Query: "q"})
	assertAppErr(t, err, http.StatusServiceUnavailable, 50301)
	f.vec.searchErr = nil

	// Missing embedding model config -> 50301.
	f2 := newKnowledgeFixture()
	f2.addModel(10, 1, 2)
	kb2, err := f2.svc.CreateKnowledgeBase(ctx, 1, CreateKBRequest{Name: "x", EmbeddingModelID: 10})
	if err != nil {
		t.Fatal(err)
	}
	delete(f2.models.models, 10)
	_, err = f2.svc.Search(ctx, 1, kb2.ID, SearchRequest{Query: "q"})
	assertAppErr(t, err, http.StatusServiceUnavailable, 50301)
}

// ---------- documents tests ----------

func TestDocumentValidationAndCreation(t *testing.T) {
	f := newKnowledgeFixture()
	ctx := context.Background()
	dto := f.createKB(t, 1)
	f.createKB(t, 2)

	// Upload validation.
	_, err := f.svc.CreateFileDocument(ctx, 1, dto.ID, FileUpload{FileName: "a.exe", Data: []byte("x")})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.CreateFileDocument(ctx, 1, dto.ID, FileUpload{FileName: "a.txt", Data: nil})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.CreateFileDocument(ctx, 1, dto.ID, FileUpload{FileName: "a.txt", Data: make([]byte, MaxUploadBytes+1)})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	longName := strings.Repeat("n", 256)
	_, err = f.svc.CreateFileDocument(ctx, 1, dto.ID, FileUpload{FileName: "a.txt", Name: longName, Data: []byte("hi")})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	// Foreign KB -> 40401.
	_, err = f.svc.CreateFileDocument(ctx, 1, 2, FileUpload{FileName: "a.txt", Data: []byte("hi")})
	assertAppErr(t, err, http.StatusNotFound, 40401)

	// Success file upload: default name from filename without extension.
	doc, err := f.svc.CreateFileDocument(ctx, 1, dto.ID, FileUpload{FileName: "My Notes.md", Data: []byte("# Hi")})
	if err != nil {
		t.Fatalf("create file doc: %v", err)
	}
	if doc.Name != "My Notes" || doc.SourceType != SourceTypeFile || doc.Status != DocStatusPending || doc.FileSize != 4 || doc.FileName != "My Notes.md" {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	docRow := f.repo.docs[doc.ID]
	if !strings.HasPrefix(docRow.ObjectKey, "kb/") || !strings.HasSuffix(docRow.ObjectKey, ".md") {
		t.Fatalf("unexpected file object key %q", docRow.ObjectKey)
	}
	if len(f.queue.enqueued) != 1 || f.queue.enqueued[0] != doc.ID {
		t.Fatalf("enqueued = %v", f.queue.enqueued)
	}
	if string(f.blobs.objects[docRow.ObjectKey]) != "# Hi" {
		t.Fatalf("blob content mismatch")
	}

	// Custom name and explicit mime override.
	doc2, err := f.svc.CreateFileDocument(ctx, 1, dto.ID, FileUpload{FileName: "x.txt", Name: "Custom", Data: []byte("text"), MimeType: "text/x-custom"})
	if err != nil || doc2.Name != "Custom" || doc2.MimeType != "text/x-custom" {
		t.Fatalf("custom doc = %+v err %v", doc2, err)
	}

	// Text validation.
	_, err = f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "", Content: "x"})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "   ", Content: "x"})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "n", Content: ""})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "n", Content: strings.Repeat("c", MaxTextContentRunes+1)})
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.CreateTextDocument(ctx, 1, 2, TextDocumentRequest{Name: "n", Content: "x"})
	assertAppErr(t, err, http.StatusNotFound, 40401)

	textDoc, err := f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "pasted", Content: "hello"})
	if err != nil {
		t.Fatalf("create text doc: %v", err)
	}
	if textDoc.SourceType != SourceTypeText || textDoc.Status != DocStatusPending || textDoc.FileSize != 5 {
		t.Fatalf("unexpected text doc: %+v", textDoc)
	}
	textRow := f.repo.docs[textDoc.ID]
	if !strings.HasPrefix(textRow.ObjectKey, "kb/") || !strings.Contains(textRow.ObjectKey, "/text/") || !strings.HasSuffix(textRow.ObjectKey, ".txt") {
		t.Fatalf("unexpected text object key %q", textRow.ObjectKey)
	}
	if len(f.queue.enqueued) != 3 {
		t.Fatalf("expected 3 enqueues, got %v", f.queue.enqueued)
	}
}

func TestDocumentStorageFailures(t *testing.T) {
	f := newKnowledgeFixture()
	ctx := context.Background()
	dto := f.createKB(t, 1)

	f.blobs.putErr = errors.New("minio down")
	_, err := f.svc.CreateFileDocument(ctx, 1, dto.ID, FileUpload{FileName: "a.txt", Data: []byte("x")})
	assertAppErr(t, err, http.StatusServiceUnavailable, 50301)
	_, err = f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "n", Content: "x"})
	assertAppErr(t, err, http.StatusServiceUnavailable, 50301)
	if len(f.repo.docs) != 0 || len(f.queue.enqueued) != 0 {
		t.Fatalf("no document or enqueue should exist after minio failure")
	}
}

func TestDocumentListGetDeleteReprocess(t *testing.T) {
	f := newKnowledgeFixture()
	ctx := context.Background()
	dto := f.createKB(t, 1)
	otherKB := f.createKB(t, 1)

	f.now = f.now.Add(time.Minute)
	doc1, err := f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "one", Content: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	doc2, err := f.svc.CreateTextDocument(ctx, 1, dto.ID, TextDocumentRequest{Name: "two", Content: "beta"})
	if err != nil {
		t.Fatal(err)
	}
	// Mark doc1 failed in the fake repo.
	repoDoc := f.repo.docs[doc1.ID]
	repoDoc.Status = DocStatusFailed
	repoDoc.ErrorMessage = "boom"
	repoDoc.ChunkCount = 1
	_ = otherKB

	// List ordering (createdAt desc) and filters/pagination.
	page, err := f.svc.ListDocuments(ctx, 1, dto.ID, "", 1, 20)
	if err != nil || page.Total != 2 || len(page.Items) != 2 || page.Items[0].ID != doc2.ID || page.Items[1].ID != doc1.ID {
		t.Fatalf("list = %+v err %v", page, err)
	}
	page, err = f.svc.ListDocuments(ctx, 1, dto.ID, DocStatusFailed, 1, 20)
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != doc1.ID {
		t.Fatalf("filtered list = %+v err %v", page, err)
	}
	page, err = f.svc.ListDocuments(ctx, 1, dto.ID, "", 2, 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != doc1.ID {
		t.Fatalf("page 2 = %+v err %v", page, err)
	}
	_, err = f.svc.ListDocuments(ctx, 1, dto.ID, "bogus", 1, 20)
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.ListDocuments(ctx, 1, dto.ID, "", 0, 20)
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.ListDocuments(ctx, 1, dto.ID, "", 1, 101)
	assertAppErr(t, err, http.StatusBadRequest, 40001)
	_, err = f.svc.ListDocuments(ctx, 1, otherKB.ID, "", 1, 20)
	if err != nil {
		t.Fatalf("empty other KB list: %v", err)
	}

	// Get owned / not owned.
	got, err := f.svc.GetDocument(ctx, 1, doc1.ID)
	if err != nil || got.ID != doc1.ID || got.Status != DocStatusFailed || got.ErrorMessage != "boom" {
		t.Fatalf("get doc = %+v err %v", got, err)
	}
	_, err = f.svc.GetDocument(ctx, 2, doc1.ID)
	assertAppErr(t, err, http.StatusNotFound, 40401)

	// Reprocess only failed docs.
	_, err = f.svc.ReprocessDocument(ctx, 1, doc2.ID)
	assertAppErr(t, err, http.StatusConflict, 40901)
	_, err = f.svc.ReprocessDocument(ctx, 2, doc1.ID)
	assertAppErr(t, err, http.StatusNotFound, 40401)
	reprocessed, err := f.svc.ReprocessDocument(ctx, 1, doc1.ID)
	if err != nil {
		t.Fatalf("reprocess: %v", err)
	}
	if reprocessed.Status != DocStatusPending || reprocessed.ErrorMessage != "" || reprocessed.ChunkCount != 0 {
		t.Fatalf("reprocessed = %+v", reprocessed)
	}
	if f.queue.enqueued[len(f.queue.enqueued)-1] != doc1.ID {
		t.Fatalf("reprocess should enqueue doc, enqueued=%v", f.queue.enqueued)
	}

	// Delete with external cleanup failures still removes record.
	doc1Key := f.repo.docs[doc1.ID].ObjectKey
	f.vec.deletePtErr = errors.New("qdrant down")
	f.blobs.removeErr = errors.New("minio down")
	if err := f.svc.DeleteDocument(ctx, 2, doc1.ID); err == nil {
		t.Fatal("expected 404 for foreign delete")
	}
	if err := f.svc.DeleteDocument(ctx, 1, doc1.ID); err != nil {
		t.Fatalf("delete doc: %v", err)
	}
	if _, ok := f.repo.docs[doc1.ID]; ok {
		t.Fatal("doc should be deleted")
	}
	if len(f.vec.deletedPoints) != 1 || f.vec.deletedPoints[0] != doc1.ID {
		t.Fatalf("deleted points = %v", f.vec.deletedPoints)
	}
	if len(f.blobs.removedObjs) != 1 || f.blobs.removedObjs[0] != doc1Key {
		t.Fatalf("removed objects = %v", f.blobs.removedObjs)
	}
}

func TestResolveForRun(t *testing.T) {
	f := newKnowledgeFixture()
	ctx := context.Background()
	dto := f.createKB(t, 1)

	collection, modelID, found, err := f.svc.ResolveForRun(ctx, dto.ID, 1)
	if err != nil || !found || collection != dto.CollectionName() || modelID != 10 {
		t.Fatalf("resolve owned = %q %d %v %v", collection, modelID, found, err)
	}
	_, _, found, err = f.svc.ResolveForRun(ctx, dto.ID, 2)
	if err != nil || found {
		t.Fatalf("resolve foreign = found %v err %v", found, err)
	}
	_, _, found, err = f.svc.ResolveForRun(ctx, 999, 1)
	if err != nil || found {
		t.Fatalf("resolve missing = found %v err %v", found, err)
	}
}

// CollectionName returns the expected collection name for a DTO.
func (d KnowledgeBaseDTO) CollectionName() string { return "kb_" + itoa(d.ID) }
