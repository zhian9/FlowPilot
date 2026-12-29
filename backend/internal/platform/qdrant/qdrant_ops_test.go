package qdrant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type recordedRequest struct {
	method string
	path   string
	query  string
	apiKey string
	body   map[string]any
}

func newRecordingServer(t *testing.T, status int, responses map[string]string) (*httptest.Server, *[]recordedRequest) {
	t.Helper()
	var mu sync.Mutex
	var reqs []recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		mu.Lock()
		reqs = append(reqs, recordedRequest{
			method: r.Method, path: r.URL.Path, query: r.URL.RawQuery,
			apiKey: r.Header.Get("api-key"), body: body,
		})
		mu.Unlock()
		key := r.Method + " " + r.URL.Path
		if resp, ok := responses[key]; ok {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(resp))
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"result":true,"status":"ok"}`))
	}))
	t.Cleanup(server.Close)
	return server, &reqs
}

func TestCreateCollection(t *testing.T) {
	server, reqs := newRecordingServer(t, http.StatusOK, nil)
	client := New(server.URL, "secret-key")
	if err := client.CreateCollection(context.Background(), "kb_1", 1536); err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	if len(*reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(*reqs))
	}
	create := (*reqs)[0]
	if create.method != http.MethodPut || create.path != "/collections/kb_1" || create.apiKey != "secret-key" {
		t.Fatalf("create request = %+v", create)
	}
	vectors := create.body["vectors"].(map[string]any)
	if vectors["size"] != float64(1536) || vectors["distance"] != "Cosine" {
		t.Fatalf("vectors body = %v", vectors)
	}
	for i, field := range []string{"kb_id", "document_id"} {
		idx := (*reqs)[i+1]
		if idx.method != http.MethodPut || idx.path != "/collections/kb_1/index" || idx.query != "wait=true" {
			t.Fatalf("index request %d = %+v", i, idx)
		}
		if idx.body["field_name"] != field || idx.body["field_schema"] != "integer" {
			t.Fatalf("index body = %v", idx.body)
		}
	}

	if err := client.CreateCollection(context.Background(), "kb_1", 0); err == nil {
		t.Fatal("dimensions 0 should fail")
	}
}

func TestCreateCollectionErrorStatus(t *testing.T) {
	server, _ := newRecordingServer(t, http.StatusInternalServerError, map[string]string{
		"PUT /collections/kb_1": "internal error",
	})
	err := New(server.URL, "").CreateCollection(context.Background(), "kb_1", 4)
	if err == nil || !strings.Contains(err.Error(), "status 500") || !strings.Contains(err.Error(), "internal error") {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteCollection(t *testing.T) {
	server, reqs := newRecordingServer(t, http.StatusOK, nil)
	if err := New(server.URL, "").DeleteCollection(context.Background(), "kb_2"); err != nil {
		t.Fatalf("DeleteCollection: %v", err)
	}
	if len(*reqs) != 1 || (*reqs)[0].method != http.MethodDelete || (*reqs)[0].path != "/collections/kb_2" {
		t.Fatalf("requests = %+v", *reqs)
	}

	// 404 is treated as success.
	notFound, _ := newRecordingServer(t, http.StatusNotFound, map[string]string{
		"DELETE /collections/kb_2": `{"status":{"error":"Not found"}}`,
	})
	if err := New(notFound.URL, "").DeleteCollection(context.Background(), "kb_2"); err != nil {
		t.Fatalf("404 DeleteCollection error = %v, want nil", err)
	}
	// 500 is an error.
	bad, _ := newRecordingServer(t, http.StatusInternalServerError, map[string]string{
		"DELETE /collections/kb_2": "boom",
	})
	if err := New(bad.URL, "").DeleteCollection(context.Background(), "kb_2"); err == nil {
		t.Fatal("500 DeleteCollection should fail")
	}
}

func TestUpsertPoints(t *testing.T) {
	server, reqs := newRecordingServer(t, http.StatusOK, nil)
	client := New(server.URL, "")
	points := []Point{{
		ID: 101, Vector: []float32{0.1, 0.2},
		Payload: map[string]any{"kb_id": 1, "document_id": 2, "chunk_id": 101, "chunk_index": 0, "document_name": "d", "content": "c", "char_count": 1},
	}}
	if err := client.UpsertPoints(context.Background(), "kb_1", points); err != nil {
		t.Fatalf("UpsertPoints: %v", err)
	}
	if len(*reqs) != 1 {
		t.Fatalf("requests = %d", len(*reqs))
	}
	req := (*reqs)[0]
	if req.method != http.MethodPut || req.path != "/collections/kb_1/points" || req.query != "wait=true" {
		t.Fatalf("request = %+v", req)
	}
	bodyPoints := req.body["points"].([]any)
	if len(bodyPoints) != 1 {
		t.Fatalf("points = %v", bodyPoints)
	}
	p := bodyPoints[0].(map[string]any)
	if p["id"] != float64(101) || p["vector"].([]any)[0] != 0.1 {
		t.Fatalf("point = %v", p)
	}
	if p["payload"].(map[string]any)["document_name"] != "d" {
		t.Fatalf("payload = %v", p["payload"])
	}

	// Empty slice makes no request.
	before := len(*reqs)
	if err := client.UpsertPoints(context.Background(), "kb_1", nil); err != nil {
		t.Fatalf("empty upsert: %v", err)
	}
	if len(*reqs) != before {
		t.Fatalf("empty upsert should not call qdrant")
	}
}

func TestDeletePointsByDocument(t *testing.T) {
	server, reqs := newRecordingServer(t, http.StatusOK, nil)
	if err := New(server.URL, "k").DeletePointsByDocument(context.Background(), "kb_1", 42); err != nil {
		t.Fatalf("DeletePointsByDocument: %v", err)
	}
	if len(*reqs) != 1 {
		t.Fatalf("requests = %d", len(*reqs))
	}
	req := (*reqs)[0]
	if req.method != http.MethodPost || req.path != "/collections/kb_1/points/delete" || req.query != "wait=true" || req.apiKey != "k" {
		t.Fatalf("request = %+v", req)
	}
	must := req.body["filter"].(map[string]any)["must"].([]any)
	cond := must[0].(map[string]any)
	if cond["key"] != "document_id" || cond["match"].(map[string]any)["value"] != float64(42) {
		t.Fatalf("filter = %v", req.body["filter"])
	}

	bad, _ := newRecordingServer(t, http.StatusBadRequest, map[string]string{
		"POST /collections/kb_1/points/delete": "bad filter",
	})
	if err := New(bad.URL, "").DeletePointsByDocument(context.Background(), "kb_1", 1); err == nil {
		t.Fatal("400 should fail")
	}
}

func TestSearch(t *testing.T) {
	respBody := `{"result":[{"id":101,"score":0.87,"payload":{"kb_id":1,"document_id":2,"chunk_id":101,"chunk_index":3,"document_name":"doc","content":"hello","char_count":5}}],"status":"ok"}`
	server, reqs := newRecordingServer(t, http.StatusOK, map[string]string{
		"POST /collections/kb_1/points/search": respBody,
	})
	hits, err := New(server.URL, "secret").Search(context.Background(), "kb_1", []float32{0.25, 0.75}, 4, 0.5, 7)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %d, want 1", len(hits))
	}
	h := hits[0]
	if h.ID != 101 || h.Score != 0.87 || h.Payload.ChunkID != 101 || h.Payload.DocumentID != 2 ||
		h.Payload.KBID != 1 || h.Payload.ChunkIndex != 3 || h.Payload.DocumentName != "doc" ||
		h.Payload.Content != "hello" || h.Payload.CharCount != 5 {
		t.Fatalf("hit = %+v", h)
	}
	req := (*reqs)[0]
	if req.method != http.MethodPost || req.path != "/collections/kb_1/points/search" || req.apiKey != "secret" {
		t.Fatalf("request = %+v", req)
	}
	if req.body["limit"] != float64(4) || req.body["score_threshold"] != 0.5 || req.body["with_payload"] != true {
		t.Fatalf("body = %v", req.body)
	}
	vec := req.body["vector"].([]any)
	if len(vec) != 2 || vec[0] != 0.25 || vec[1] != 0.75 {
		t.Fatalf("vector = %v", vec)
	}
	cond := req.body["filter"].(map[string]any)["must"].([]any)[0].(map[string]any)
	if cond["key"] != "kb_id" || cond["match"].(map[string]any)["value"] != float64(7) {
		t.Fatalf("filter = %v", req.body["filter"])
	}

	// Error status surfaces as error.
	bad, _ := newRecordingServer(t, http.StatusServiceUnavailable, map[string]string{
		"POST /collections/kb_1/points/search": "unavailable",
	})
	if _, err := New(bad.URL, "").Search(context.Background(), "kb_1", []float32{1}, 1, 0, 1); err == nil {
		t.Fatal("503 search should fail")
	}
	// Malformed JSON response surfaces as error.
	garbage, _ := newRecordingServer(t, http.StatusOK, map[string]string{
		"POST /collections/kb_1/points/search": "not json",
	})
	if _, err := New(garbage.URL, "").Search(context.Background(), "kb_1", []float32{1}, 1, 0, 1); err == nil {
		t.Fatal("malformed response should fail")
	}
}

func TestDoJSONErrorSnippetTruncated(t *testing.T) {
	long := strings.Repeat("e", 1000)
	server, _ := newRecordingServer(t, http.StatusInternalServerError, map[string]string{
		"GET /healthz": long,
	})
	_, err := New(server.URL, "").doJSON(context.Background(), http.MethodGet, "/healthz", nil, nil, false)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), strings.Repeat("e", maxErrorBodySize+1)) {
		t.Fatalf("error snippet not truncated: len %d", len(err.Error()))
	}
}
