package knowledge

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"

	goredis "github.com/redis/go-redis/v9"
)

const (
	// DocsStream is the Redis Stream consumed by DocWorker.
	DocsStream = "flowpilot:stream:docs"
	// DocGroup is the consumer group used by DocWorker.
	DocGroup = "doc-workers"
)

// RedisDocQueue enqueues document IDs for asynchronous processing.
type RedisDocQueue struct {
	rdb *goredis.Client
	log *slog.Logger
}

// NewRedisDocQueue creates a RedisDocQueue.
func NewRedisDocQueue(rdb *goredis.Client, log *slog.Logger) *RedisDocQueue {
	if log == nil {
		log = slog.Default()
	}
	return &RedisDocQueue{rdb: rdb, log: log}
}

// EnqueueDocument adds a document ID to the documents stream.
func (q *RedisDocQueue) EnqueueDocument(ctx context.Context, documentID int64) error {
	err := q.rdb.XAdd(ctx, &goredis.XAddArgs{
		Stream: DocsStream,
		Values: map[string]any{"documentId": strconv.FormatInt(documentID, 10)},
	}).Err()
	if err != nil {
		return fmt.Errorf("enqueue document %d: %w", documentID, err)
	}
	return nil
}
