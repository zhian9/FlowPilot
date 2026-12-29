// Package minio wraps the MinIO client used for knowledge base source files.
package minio

import (
	"context"
	"fmt"
	"log/slog"

	miniogo "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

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
