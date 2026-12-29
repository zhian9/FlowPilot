package minio

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeS3 struct {
	mu      sync.Mutex
	bucket  string
	objects map[string][]byte
	creates int
}

// decodeAWSChunked strips the aws-chunked streaming signature framing used by
// minio-go PutObject.
func decodeAWSChunked(raw []byte) []byte {
	if !bytes.Contains(raw, []byte(";chunk-signature=")) {
		return raw
	}
	var out []byte
	rest := raw
	for {
		idx := bytes.Index(rest, []byte("\r\n"))
		if idx < 0 {
			return raw
		}
		header := string(rest[:idx])
		sizeHex := strings.SplitN(header, ";", 2)[0]
		size, err := strconv.ParseInt(strings.TrimSpace(sizeHex), 16, 64)
		if err != nil || size < 0 {
			return raw
		}
		rest = rest[idx+2:]
		if size == 0 {
			return out
		}
		if int64(len(rest)) < size {
			return raw
		}
		out = append(out, rest[:size]...)
		rest = rest[size:]
		if bytes.HasPrefix(rest, []byte("\r\n")) {
			rest = rest[2:]
		}
	}
}

func newFakeS3Server(t *testing.T, bucket string) (*httptest.Server, *fakeS3) {
	t.Helper()
	f := &fakeS3{bucket: bucket, objects: map[string][]byte{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.Trim(r.URL.Path, "/")
		switch r.Method {
		case http.MethodHead:
			if path == bucket {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case http.MethodPut:
			if path == bucket {
				f.mu.Lock()
				f.creates++
				f.mu.Unlock()
				w.WriteHeader(http.StatusOK)
				return
			}
			if strings.HasPrefix(path, bucket+"/") {
				body, _ := io.ReadAll(r.Body)
				body = decodeAWSChunked(body)
				f.mu.Lock()
				f.objects[strings.TrimPrefix(path, bucket+"/")] = body
				f.mu.Unlock()
				w.Header().Set("ETag", `"etag-1"`)
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case http.MethodGet:
			if path == bucket && r.URL.Query().Get("list-type") != "2" {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>`))
				return
			}
			if path == bucket && r.URL.Query().Get("list-type") == "2" {
				prefix := r.URL.Query().Get("prefix")
				f.mu.Lock()
				var keys []string
				for k := range f.objects {
					if strings.HasPrefix(k, prefix) {
						keys = append(keys, k)
					}
				}
				sort.Strings(keys)
				f.mu.Unlock()
				type content struct {
					Key  string `xml:"Key"`
					Size int    `xml:"Size"`
				}
				type result struct {
					XMLName     xml.Name  `xml:"ListBucketResult"`
					Xmlns       string    `xml:"xmlns,attr"`
					Name        string    `xml:"Name"`
					Prefix      string    `xml:"Prefix"`
					KeyCount    int       `xml:"KeyCount"`
					MaxKeys     int       `xml:"MaxKeys"`
					IsTruncated bool      `xml:"IsTruncated"`
					Contents    []content `xml:"Contents"`
				}
				res := result{Xmlns: "http://s3.amazonaws.com/doc/2006-03-01/", Name: bucket, Prefix: prefix, KeyCount: len(keys), MaxKeys: 1000}
				f.mu.Lock()
				for _, k := range keys {
					res.Contents = append(res.Contents, content{Key: k, Size: len(f.objects[k])})
				}
				f.mu.Unlock()
				w.Header().Set("Content-Type", "application/xml")
				_ = xml.NewEncoder(w).Encode(res)
				return
			}
			if strings.HasPrefix(path, bucket+"/") {
				key := strings.TrimPrefix(path, bucket+"/")
				f.mu.Lock()
				data, ok := f.objects[key]
				f.mu.Unlock()
				if !ok {
					w.Header().Set("Content-Type", "application/xml")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("<Error><Code>NoSuchKey</Code><Message>not found</Message></Error>"))
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(data)))
				w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
				w.Header().Set("ETag", `"etag-1"`)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case http.MethodDelete:
			if strings.HasPrefix(path, bucket+"/") {
				f.mu.Lock()
				delete(f.objects, strings.TrimPrefix(path, bucket+"/"))
				f.mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	return server, f
}

func newTestMinioClient(t *testing.T, server *httptest.Server, bucket string) *Client {
	t.Helper()
	endpoint := strings.TrimPrefix(server.URL, "http://")
	c, err := New(endpoint, "ak", "sk", false, bucket, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestClientEnsureBucketAndHealthCheck(t *testing.T) {
	server, fake := newFakeS3Server(t, "flowpilot-kb")
	c := newTestMinioClient(t, server, "flowpilot-kb")
	if err := c.EnsureBucket(context.Background()); err != nil {
		t.Fatalf("EnsureBucket: %v", err)
	}
	if err := c.HealthCheck(context.Background()); err != nil {
		t.Fatalf("HealthCheck: %v", err)
	}
	if fake.creates != 0 {
		t.Fatalf("bucket already exists, creates = %d", fake.creates)
	}
}

func TestClientObjectLifecycle(t *testing.T) {
	server, fake := newFakeS3Server(t, "flowpilot-kb")
	c := newTestMinioClient(t, server, "flowpilot-kb")
	ctx := context.Background()

	key := "kb/1/abc.txt"
	if err := c.PutObject(ctx, key, []byte("hello minio"), "text/plain"); err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if !bytes.Equal(fake.objects[key], []byte("hello minio")) {
		t.Fatalf("stored object = %q", fake.objects[key])
	}
	data, err := c.GetObject(ctx, key)
	if err != nil || string(data) != "hello minio" {
		t.Fatalf("GetObject = %q err %v", data, err)
	}

	// Missing object -> error.
	if _, err := c.GetObject(ctx, "kb/1/missing.txt"); err == nil {
		t.Fatal("GetObject missing should fail")
	}
	// Remove missing object is not an error.
	if err := c.RemoveObject(ctx, "kb/1/missing.txt"); err != nil {
		t.Fatalf("RemoveObject missing: %v", err)
	}
	if err := c.RemoveObject(ctx, key); err != nil {
		t.Fatalf("RemoveObject: %v", err)
	}
	if _, ok := fake.objects[key]; ok {
		t.Fatal("object should be removed")
	}
}

func TestClientRemovePrefix(t *testing.T) {
	server, fake := newFakeS3Server(t, "flowpilot-kb")
	c := newTestMinioClient(t, server, "flowpilot-kb")
	ctx := context.Background()
	fake.objects["kb/1/a.txt"] = []byte("a")
	fake.objects["kb/1/text/b.txt"] = []byte("b")
	fake.objects["kb/2/c.txt"] = []byte("c")

	if err := c.RemovePrefix(ctx, "kb/1/"); err != nil {
		t.Fatalf("RemovePrefix: %v", err)
	}
	if len(fake.objects) != 1 || len(fake.objects["kb/2/c.txt"]) == 0 {
		t.Fatalf("remaining objects = %v", fake.objects)
	}
	if err := c.RemovePrefix(ctx, ""); err == nil {
		t.Fatal("empty prefix should fail")
	}
}

func TestClientErrorsOnUnreachableEndpoint(t *testing.T) {
	c, err := New("127.0.0.1:1", "ak", "sk", false, "flowpilot-kb", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if err := c.PutObject(ctx, "k", []byte("x"), "text/plain"); err == nil {
		t.Error("PutObject unreachable should fail")
	}
	if _, err := c.GetObject(ctx, "k"); err == nil {
		t.Error("GetObject unreachable should fail")
	}
	if err := c.RemoveObject(ctx, "k"); err == nil {
		t.Error("RemoveObject unreachable should fail")
	}
	if err := c.EnsureBucket(ctx); err == nil {
		t.Error("EnsureBucket unreachable should fail")
	}
	if err := c.HealthCheck(ctx); err == nil {
		t.Error("HealthCheck unreachable should fail")
	}
}
