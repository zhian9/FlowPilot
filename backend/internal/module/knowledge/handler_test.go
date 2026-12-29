package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	goredis "github.com/redis/go-redis/v9"

	"github.com/flowpilot/flowpilot/backend/internal/response"
	"github.com/flowpilot/flowpilot/backend/internal/server/middleware"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type kbTestEnvelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	RequestID string          `json:"requestId"`
}

func newKBTestRouter(t *testing.T) (*gin.Engine, *knowledgeFixture) {
	t.Helper()
	f := newKnowledgeFixture()
	h := NewHandler(f.svc)
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.AccessLog(log), middleware.Recovery(log))
	auth := func(c *gin.Context) {
		id, err := strconv.ParseInt(c.GetHeader("X-Test-User"), 10, 64)
		if err != nil || id <= 0 {
			response.Fail(c, response.Unauthorized("未登录"))
			c.Abort()
			return
		}
		c.Set(middleware.ContextKeyUserID, id)
		c.Next()
	}
	api := r.Group("/api/v1")
	h.RegisterRoutes(api, auth)
	return r, f
}

func doKBRequest(t *testing.T, h http.Handler, method, path string, userID int64, body []byte, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if userID > 0 {
		req.Header.Set("X-Test-User", strconv.FormatInt(userID, 10))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func kvJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func decodeKBEnvelope(t *testing.T, w *httptest.ResponseRecorder) kbTestEnvelope {
	t.Helper()
	var env kbTestEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope %q: %v", w.Body.String(), err)
	}
	return env
}

func multipartUpload(t *testing.T, fileName, content, name string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if fileName != "" {
		fw, err := mw.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatalf("write form file: %v", err)
		}
	}
	if name != "" {
		if err := mw.WriteField("name", name); err != nil {
			t.Fatalf("write name: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

func TestKnowledgeHandlerKBLifecycle(t *testing.T) {
	r, f := newKBTestRouter(t)
	f.addModel(10, 1, 8)
	ctx := context.Background()

	// Unauthenticated -> 401/40101.
	w := doKBRequest(t, r, http.MethodGet, "/api/v1/knowledge-bases", 0, nil, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d", w.Code)
	}

	// Create 201.
	body := kvJSON(t, CreateKBRequest{Name: "kb", EmbeddingModelID: 10})
	w = doKBRequest(t, r, http.MethodPost, "/api/v1/knowledge-bases", 1, body, "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", w.Code, w.Body.String())
	}
	env := decodeKBEnvelope(t, w)
	if env.Code != 0 || env.RequestID == "" {
		t.Fatalf("envelope = %+v", env)
	}
	var created KnowledgeBaseDTO
	if err := json.Unmarshal(env.Data, &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID == 0 || created.ChunkSize != 500 || created.ChunkOverlap != 80 {
		t.Fatalf("created = %+v", created)
	}

	// Duplicate -> 409/40901.
	w = doKBRequest(t, r, http.MethodPost, "/api/v1/knowledge-bases", 1, body, "application/json")
	if w.Code != http.StatusConflict || decodeKBEnvelope(t, w).Code != response.CodeConflict {
		t.Fatalf("duplicate status=%d body=%s", w.Code, w.Body.String())
	}

	// Invalid JSON -> 400/40001.
	w = doKBRequest(t, r, http.MethodPost, "/api/v1/knowledge-bases", 1, []byte("{"), "application/json")
	if w.Code != http.StatusBadRequest || decodeKBEnvelope(t, w).Code != response.CodeValidationFailed {
		t.Fatalf("invalid json status=%d body=%s", w.Code, w.Body.String())
	}

	// List -> array.
	w = doKBRequest(t, r, http.MethodGet, "/api/v1/knowledge-bases", 1, nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("list status = %d", w.Code)
	}
	var list []KnowledgeBaseDTO
	if err := json.Unmarshal(decodeKBEnvelope(t, w).Data, &list); err != nil || len(list) != 1 {
		t.Fatalf("list = %v err %v", list, err)
	}

	// Get 200; bad id 404/40401; other user 404/40401.
	path := "/api/v1/knowledge-bases/" + itoa(created.ID)
	if w := doKBRequest(t, r, http.MethodGet, path, 1, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("get status = %d body=%s", w.Code, w.Body.String())
	}
	if w := doKBRequest(t, r, http.MethodGet, "/api/v1/knowledge-bases/abc", 1, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("bad id status = %d", w.Code)
	}
	if w := doKBRequest(t, r, http.MethodGet, path, 2, nil, ""); w.Code != http.StatusNotFound || decodeKBEnvelope(t, w).Code != response.CodeNotFound {
		t.Fatalf("foreign get status=%d body=%s", w.Code, w.Body.String())
	}

	// PATCH 200.
	desc := "updated"
	w = doKBRequest(t, r, http.MethodPatch, path, 1, kvJSON(t, UpdateKBRequest{Description: &desc}), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("patch status = %d body=%s", w.Code, w.Body.String())
	}
	var patched KnowledgeBaseDTO
	if err := json.Unmarshal(decodeKBEnvelope(t, w).Data, &patched); err != nil || patched.Description != "updated" {
		t.Fatalf("patched = %+v err %v", patched, err)
	}

	// Search 200 and 400.
	w = doKBRequest(t, r, http.MethodPost, path+"/search", 1, kvJSON(t, SearchRequest{Query: "hello"}), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", w.Code, w.Body.String())
	}
	w = doKBRequest(t, r, http.MethodPost, path+"/search", 1, kvJSON(t, SearchRequest{Query: ""}), "application/json")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("search invalid status = %d", w.Code)
	}

	// Delete -> 200 code 0 data null.
	w = doKBRequest(t, r, http.MethodDelete, path, 1, nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s", w.Code, w.Body.String())
	}
	env = decodeKBEnvelope(t, w)
	if env.Code != 0 || string(env.Data) != "null" {
		t.Fatalf("delete envelope = %+v data=%s", env, string(env.Data))
	}
	_ = ctx
}

func TestKnowledgeHandlerDocuments(t *testing.T) {
	r, f := newKBTestRouter(t)
	f.addModel(10, 1, 8)
	kb := f.createKB(t, 1)
	kbPath := "/api/v1/knowledge-bases/" + itoa(kb.ID)

	// Multipart upload success 201 pending, default name from filename.
	body, ctype := multipartUpload(t, "guide.md", "# Guide", "")
	w := doKBRequest(t, r, http.MethodPost, kbPath+"/documents", 1, body, ctype)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload status = %d body=%s", w.Code, w.Body.String())
	}
	var doc DocumentDTO
	if err := json.Unmarshal(decodeKBEnvelope(t, w).Data, &doc); err != nil {
		t.Fatalf("decode doc: %v", err)
	}
	if doc.ID == 0 || doc.Name != "guide" || doc.SourceType != "file" || doc.Status != "pending" || doc.FileName != "guide.md" || doc.FileSize != 7 {
		t.Fatalf("doc = %+v", doc)
	}

	// Missing file -> 400.
	body, ctype = multipartUpload(t, "", "", "name-only")
	w = doKBRequest(t, r, http.MethodPost, kbPath+"/documents", 1, body, ctype)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing file status = %d body=%s", w.Code, w.Body.String())
	}

	// Unsupported extension -> 400.
	body, ctype = multipartUpload(t, "bad.exe", "MZ", "")
	w = doKBRequest(t, r, http.MethodPost, kbPath+"/documents", 1, body, ctype)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad ext status = %d body=%s", w.Code, w.Body.String())
	}

	// Foreign KB -> 404 before parsing upload.
	otherKB := f.createKB(t, 2)
	body, ctype = multipartUpload(t, "a.txt", "x", "")
	w = doKBRequest(t, r, http.MethodPost, "/api/v1/knowledge-bases/"+itoa(otherKB.ID)+"/documents", 1, body, ctype)
	if w.Code != http.StatusNotFound || decodeKBEnvelope(t, w).Code != response.CodeNotFound {
		t.Fatalf("foreign upload status=%d body=%s", w.Code, w.Body.String())
	}

	// Text document 201.
	w = doKBRequest(t, r, http.MethodPost, kbPath+"/documents/text", 1, kvJSON(t, TextDocumentRequest{Name: "text-doc", Content: "some content"}), "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("text doc status = %d body=%s", w.Code, w.Body.String())
	}
	var textDoc DocumentDTO
	if err := json.Unmarshal(decodeKBEnvelope(t, w).Data, &textDoc); err != nil || textDoc.SourceType != "text" || textDoc.Name != "text-doc" {
		t.Fatalf("text doc = %+v err %v", textDoc, err)
	}

	// List documents with pagination and status filter.
	w = doKBRequest(t, r, http.MethodGet, kbPath+"/documents?page=1&pageSize=1", 1, nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("list docs status = %d body=%s", w.Code, w.Body.String())
	}
	var page DocumentPageDTO
	if err := json.Unmarshal(decodeKBEnvelope(t, w).Data, &page); err != nil || page.Total != 2 || len(page.Items) != 1 || page.Page != 1 || page.PageSize != 1 {
		t.Fatalf("page = %+v err %v", page, err)
	}
	w = doKBRequest(t, r, http.MethodGet, kbPath+"/documents?status=failed", 1, nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("filtered docs status = %d", w.Code)
	}
	if err := json.Unmarshal(decodeKBEnvelope(t, w).Data, &page); err != nil || page.Total != 0 {
		t.Fatalf("filtered page = %+v err %v", page, err)
	}
	for _, q := range []string{"status=bad", "page=0", "page=x", "pageSize=101", "pageSize=0"} {
		w = doKBRequest(t, r, http.MethodGet, kbPath+"/documents?"+q, 1, nil, "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("query %q status = %d body=%s", q, w.Code, w.Body.String())
		}
	}

	// Get document, bad id, foreign user.
	docPath := "/api/v1/documents/" + itoa(doc.ID)
	if w := doKBRequest(t, r, http.MethodGet, docPath, 1, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("get doc status = %d", w.Code)
	}
	if w := doKBRequest(t, r, http.MethodGet, "/api/v1/documents/xyz", 1, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("bad doc id status = %d", w.Code)
	}
	if w := doKBRequest(t, r, http.MethodGet, docPath, 2, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("foreign doc status = %d", w.Code)
	}

	// Reprocess non-failed -> 409; mark failed then 202.
	w = doKBRequest(t, r, http.MethodPost, docPath+"/reprocess", 1, nil, "")
	if w.Code != http.StatusConflict || decodeKBEnvelope(t, w).Code != response.CodeConflict {
		t.Fatalf("reprocess pending status=%d body=%s", w.Code, w.Body.String())
	}
	f.repo.docs[doc.ID].Status = DocStatusFailed
	w = doKBRequest(t, r, http.MethodPost, docPath+"/reprocess", 1, nil, "")
	if w.Code != http.StatusAccepted {
		t.Fatalf("reprocess failed status=%d body=%s", w.Code, w.Body.String())
	}
	var reprocessed DocumentDTO
	if err := json.Unmarshal(decodeKBEnvelope(t, w).Data, &reprocessed); err != nil || reprocessed.Status != DocStatusPending {
		t.Fatalf("reprocessed = %+v err %v", reprocessed, err)
	}

	// Delete document -> 200 null; unknown -> 404.
	w = doKBRequest(t, r, http.MethodDelete, docPath, 1, nil, "")
	if w.Code != http.StatusOK || string(decodeKBEnvelope(t, w).Data) != "null" {
		t.Fatalf("delete doc status=%d body=%s", w.Code, w.Body.String())
	}
	w = doKBRequest(t, r, http.MethodDelete, docPath, 1, nil, "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("delete missing doc status=%d", w.Code)
	}
}

func TestRedisDocQueue(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	q := NewRedisDocQueue(rdb, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := q.EnqueueDocument(context.Background(), 42); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	msgs, err := rdb.XRange(context.Background(), DocsStream, "-", "+").Result()
	if err != nil || len(msgs) != 1 {
		t.Fatalf("xrange = %v err %v", msgs, err)
	}
	if got := msgs[0].Values["documentId"]; got != "42" {
		t.Fatalf("documentId = %v, want 42", got)
	}
}

func TestObjectKeyGeneration(t *testing.T) {
	k1, err := newObjectKey(5, ".pdf")
	if err != nil || !strings.HasPrefix(k1, "kb/5/") || !strings.HasSuffix(k1, ".pdf") {
		t.Fatalf("k1 = %q err %v", k1, err)
	}
	k2, _ := newObjectKey(5, ".pdf")
	if k1 == k2 {
		t.Fatal("object keys should be unique")
	}
	tk, err := newTextObjectKey(5)
	if err != nil || !strings.HasPrefix(tk, "kb/5/text/") || !strings.HasSuffix(tk, ".txt") {
		t.Fatalf("tk = %q err %v", tk, err)
	}
}
