// Package qdrant provides the Qdrant REST client used for knowledge base
// collections, vector upserts and similarity search (over QDRANT_URL).
package qdrant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultTimeout   = 30 * time.Second
	maxErrorBodySize = 256
)

// Client talks to the Qdrant HTTP API.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New creates a Qdrant client for baseURL (for example http://127.0.0.1:6333).
// apiKey may be empty when Qdrant runs without authentication.
func New(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		http:    &http.Client{Timeout: defaultTimeout},
	}
}

// Point is one vector point to upsert.
type Point struct {
	ID      uint64         `json:"id"`
	Vector  []float32      `json:"vector"`
	Payload map[string]any `json:"payload,omitempty"`
}

// ChunkPayload mirrors the payload fields stored on each knowledge chunk
// point (docs/database.md section 3).
type ChunkPayload struct {
	KBID         int64  `json:"kb_id"`
	DocumentID   int64  `json:"document_id"`
	ChunkID      int64  `json:"chunk_id"`
	ChunkIndex   int    `json:"chunk_index"`
	DocumentName string `json:"document_name"`
	Content      string `json:"content"`
	CharCount    int    `json:"char_count"`
}

// ScoredPoint is one search hit.
type ScoredPoint struct {
	ID      uint64
	Score   float64
	Payload ChunkPayload
}

// HealthCheck calls GET /healthz on Qdrant.
func (c *Client) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("build qdrant health request: %w", err)
	}
	if c.apiKey != "" {
		req.Header.Set("api-key", c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("qdrant health check: %w", err)
	}
	defer drainClose(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("qdrant health check: unexpected status %d", resp.StatusCode)
	}
	return nil
}

// CreateCollection creates a Cosine collection with the given vector size
// and explicitly creates integer payload indexes on kb_id and document_id.
func (c *Client) CreateCollection(ctx context.Context, collection string, dimensions int) error {
	if dimensions <= 0 {
		return fmt.Errorf("qdrant create collection %q: dimensions must be positive", collection)
	}
	body := map[string]any{
		"vectors": map[string]any{
			"size":     dimensions,
			"distance": "Cosine",
		},
	}
	if _, err := c.doJSON(ctx, http.MethodPut, "/collections/"+url.PathEscape(collection), nil, body, false); err != nil {
		return err
	}
	for _, field := range []string{"kb_id", "document_id"} {
		indexBody := map[string]any{
			"field_name":   field,
			"field_schema": "integer",
		}
		if _, err := c.doJSON(ctx, http.MethodPut, "/collections/"+url.PathEscape(collection)+"/index", url.Values{"wait": {"true"}}, indexBody, false); err != nil {
			return err
		}
	}
	return nil
}

// DeleteCollection deletes a collection; a missing collection is treated as
// already deleted.
func (c *Client) DeleteCollection(ctx context.Context, collection string) error {
	_, err := c.doJSON(ctx, http.MethodDelete, "/collections/"+url.PathEscape(collection), nil, nil, true)
	return err
}

// UpsertPoints writes points with wait=true so the next operation observes
// them.
func (c *Client) UpsertPoints(ctx context.Context, collection string, points []Point) error {
	if len(points) == 0 {
		return nil
	}
	body := map[string]any{"points": points}
	_, err := c.doJSON(ctx, http.MethodPut, "/collections/"+url.PathEscape(collection)+"/points", url.Values{"wait": {"true"}}, body, false)
	return err
}

// DeletePointsByDocument removes all points whose payload document_id matches.
func (c *Client) DeletePointsByDocument(ctx context.Context, collection string, documentID int64) error {
	body := map[string]any{
		"filter": map[string]any{
			"must": []map[string]any{
				{"key": "document_id", "match": map[string]any{"value": documentID}},
			},
		},
	}
	_, err := c.doJSON(ctx, http.MethodPost, "/collections/"+url.PathEscape(collection)+"/points/delete", url.Values{"wait": {"true"}}, body, false)
	return err
}

// Search performs a filtered vector similarity search in the collection.
func (c *Client) Search(ctx context.Context, collection string, vector []float32, limit int, scoreThreshold float64, kbID int64) ([]ScoredPoint, error) {
	body := map[string]any{
		"vector":          vector,
		"limit":           limit,
		"with_payload":    true,
		"score_threshold": scoreThreshold,
		"filter": map[string]any{
			"must": []map[string]any{
				{"key": "kb_id", "match": map[string]any{"value": kbID}},
			},
		},
	}
	raw, err := c.doJSON(ctx, http.MethodPost, "/collections/"+url.PathEscape(collection)+"/points/search", nil, body, false)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Result []struct {
			ID      uint64          `json:"id"`
			Score   float64         `json:"score"`
			Payload json.RawMessage `json:"payload"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("qdrant search %q: decode response: %w", collection, err)
	}
	out := make([]ScoredPoint, 0, len(parsed.Result))
	for _, item := range parsed.Result {
		point := ScoredPoint{ID: item.ID, Score: item.Score}
		if len(item.Payload) > 0 {
			if err := json.Unmarshal(item.Payload, &point.Payload); err != nil {
				return nil, fmt.Errorf("qdrant search %q: decode payload: %w", collection, err)
			}
		}
		out = append(out, point)
	}
	return out, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, body any, allowNotFound bool) ([]byte, error) {
	if query != nil {
		path += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("qdrant %s %s: encode request: %w", method, path, err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("qdrant %s %s: build request: %w", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set("api-key", c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qdrant %s %s: %w", method, path, err)
	}
	defer drainClose(resp.Body)
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("qdrant %s %s: read response: %w", method, path, err)
	}
	if resp.StatusCode == http.StatusNotFound && allowNotFound {
		return data, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.Join(strings.Fields(string(data)), " ")
		if len(snippet) > maxErrorBodySize {
			snippet = snippet[:maxErrorBodySize]
		}
		if snippet != "" {
			return nil, fmt.Errorf("qdrant %s %s: status %d: %s", method, path, resp.StatusCode, snippet)
		}
		return nil, fmt.Errorf("qdrant %s %s: status %d", method, path, resp.StatusCode)
	}
	return data, nil
}

func drainClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 1<<16))
	_ = body.Close()
}
