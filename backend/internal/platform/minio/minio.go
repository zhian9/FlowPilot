// Package minio wraps the MinIO client used for knowledge base source files.
package minio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	miniogo "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// maxObjectReadBytes bounds objects read back into memory (uploads are capped
// at 20MB by the knowledge module).
const maxObjectReadBytes = 25 << 20

// Client is a thin wrapper around the MinIO Go client scoped to one bucket.
type Client struct {
	client *miniogo.Client
	bucket string
	log    *slog.Logger
}

// New creates a MinIO client. It does not perform any network call.
func New(endpoint, accessKey, secretKey string, useSSL bool, bucket string, log *slog.Logger) (*Client, error) {
	if log == nil {
		log = slog.Default()
	}
	client, err := miniogo.New(endpoint, &miniogo.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}
	return &Client{client: client, bucket: bucket, log: log}, nil
}

// EnsureBucket creates the configured bucket when it does not exist yet.
func (c *Client) EnsureBucket(ctx context.Context) error {
	exists, err := c.client.BucketExists(ctx, c.bucket)
	if err != nil {
		return fmt.Errorf("check minio bucket %q: %w", c.bucket, err)
	}
	if exists {
		return nil
	}
	if err := c.client.MakeBucket(ctx, c.bucket, miniogo.MakeBucketOptions{}); err != nil {
		// Another process may have created the bucket concurrently.
		if ok, checkErr := c.client.BucketExists(ctx, c.bucket); checkErr == nil && ok {
			return nil
		}
		return fmt.Errorf("create minio bucket %q: %w", c.bucket, err)
	}
	c.log.InfoContext(ctx, "created minio bucket", "bucket", c.bucket)
	return nil
}

// HealthCheck verifies that MinIO is reachable and the bucket exists.
func (c *Client) HealthCheck(ctx context.Context) error {
	exists, err := c.client.BucketExists(ctx, c.bucket)
	if err != nil {
		return fmt.Errorf("minio bucket check: %w", err)
	}
	if !exists {
		return fmt.Errorf("minio bucket %q does not exist", c.bucket)
	}
	return nil
}

// PutObject uploads data under key in the configured bucket.
func (c *Client) PutObject(ctx context.Context, key string, data []byte, contentType string) error {
	_, err := c.client.PutObject(ctx, c.bucket, key, bytes.NewReader(data), int64(len(data)), miniogo.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return fmt.Errorf("minio put object %q: %w", key, err)
	}
	return nil
}

// GetObject downloads key from the configured bucket.
func (c *Client) GetObject(ctx context.Context, key string) ([]byte, error) {
	obj, err := c.client.GetObject(ctx, c.bucket, key, miniogo.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("minio get object %q: %w", key, err)
	}
	defer func() { _ = obj.Close() }()
	data, err := io.ReadAll(io.LimitReader(obj, maxObjectReadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("minio get object %q: %w", key, err)
	}
	if len(data) > maxObjectReadBytes {
		return nil, fmt.Errorf("minio get object %q: object exceeds %d bytes", key, maxObjectReadBytes)
	}
	return data, nil
}

// RemoveObject deletes key from the configured bucket. Deleting a missing
// object is not an error.
func (c *Client) RemoveObject(ctx context.Context, key string) error {
	if err := c.client.RemoveObject(ctx, c.bucket, key, miniogo.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("minio remove object %q: %w", key, err)
	}
	return nil
}

// RemovePrefix deletes every object whose key starts with prefix.
func (c *Client) RemovePrefix(ctx context.Context, prefix string) error {
	if prefix == "" {
		return errors.New("minio remove prefix: prefix must not be empty")
	}
	var keys []string
	for obj := range c.client.ListObjects(ctx, c.bucket, miniogo.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if obj.Err != nil {
			return fmt.Errorf("minio list objects %q: %w", prefix, obj.Err)
		}
		keys = append(keys, obj.Key)
	}
	var errs []error
	for _, key := range keys {
		if err := c.RemoveObject(ctx, key); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}
