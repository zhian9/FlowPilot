package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"

	goredis "github.com/redis/go-redis/v9"
)

const (
	// RunsStream is the Redis Stream consumed by RunWorker.
	RunsStream = "flowpilot:stream:runs"
	// EngineGroup is the consumer group used by RunWorker.
	EngineGroup = "engine-workers"
)

// SSE event names (docs/api/README.md section 5).
const (
	EventRunSnapshot  = "run.snapshot"
	EventRunStarted   = "run.started"
	EventNodeStarted  = "node.started"
	EventNodeFinished = "node.finished"
	EventRunLog       = "run.log"
	EventRunFinished  = "run.finished"
)

// RunEventsChannel returns the Pub/Sub channel for a run's SSE events.
func RunEventsChannel(runID int64) string {
	return fmt.Sprintf("flowpilot:run:events:%d", runID)
}

// RunControlChannel returns the Pub/Sub channel for a run's control commands.
func RunControlChannel(runID int64) string {
	return fmt.Sprintf("flowpilot:run:control:%d", runID)
}

func runEventSeqKey(runID int64) string {
	return fmt.Sprintf("flowpilot:run:eventseq:%d", runID)
}

// EventEnvelope is the JSON payload published on run event channels and
// forwarded by the SSE handler.
type EventEnvelope struct {
	ID    int64           `json:"id"`
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

// Event payloads (docs/api/README.md section 5).

// RunStartedEvent is the data of run.started.
type RunStartedEvent struct {
	RunID     int64  `json:"runId"`
	StartedAt string `json:"startedAt"`
	At        string `json:"at"`
}

// NodeStartedEvent is the data of node.started.
type NodeStartedEvent struct {
	RunID    int64  `json:"runId"`
	NodeID   string `json:"nodeId"`
	NodeType string `json:"nodeType"`
	NodeName string `json:"nodeName"`
	Attempt  int    `json:"attempt"`
	At       string `json:"at"`
}

// NodeFinishedEvent is the data of node.finished.
type NodeFinishedEvent struct {
	RunID        int64  `json:"runId"`
	NodeID       string `json:"nodeId"`
	NodeType     string `json:"nodeType"`
	NodeName     string `json:"nodeName"`
	Status       string `json:"status"`
	Attempt      int    `json:"attempt"`
	DurationMs   int64  `json:"durationMs"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
	At           string `json:"at"`
}

// RunFinishedEvent is the data of run.finished.
type RunFinishedEvent struct {
	RunID        int64   `json:"runId"`
	Status       string  `json:"status"`
	ErrorCode    *string `json:"errorCode"`
	ErrorMessage *string `json:"errorMessage"`
	DurationMs   int64   `json:"durationMs"`
	FinishedAt   string  `json:"finishedAt"`
	Output       any     `json:"output,omitempty"`
}

// EventBus publishes run events and computes per-run incrementing event IDs.
// Publishing is best-effort: failures are logged and never fail a run.
type EventBus struct {
	rdb *goredis.Client
	log *slog.Logger
}

// NewEventBus creates an EventBus.
func NewEventBus(rdb *goredis.Client, log *slog.Logger) *EventBus {
	if log == nil {
		log = slog.Default()
	}
	return &EventBus{rdb: rdb, log: log}
}

// Publish allocates the next sequence ID and publishes data as event.
func (b *EventBus) Publish(ctx context.Context, runID int64, event string, data any) (int64, error) {
	id, err := b.rdb.Incr(ctx, runEventSeqKey(runID)).Result()
	if err != nil {
		b.log.WarnContext(ctx, "allocate run event id failed", "runId", runID, "event", event, "err", err)
		return 0, err
	}
	if err := b.PublishWithID(ctx, runID, id, event, data); err != nil {
		return id, err
	}
	return id, nil
}

// PublishWithID publishes data with an explicit event ID (run.log uses the
// run_logs row ID).
func (b *EventBus) PublishWithID(ctx context.Context, runID, id int64, event string, data any) error {
	rawData, err := json.Marshal(data)
	if err != nil {
		b.log.WarnContext(ctx, "marshal run event data failed", "runId", runID, "event", event, "err", err)
		return err
	}
	payload, err := json.Marshal(EventEnvelope{ID: id, Event: event, Data: rawData})
	if err != nil {
		b.log.WarnContext(ctx, "marshal run event envelope failed", "runId", runID, "event", event, "err", err)
		return err
	}
	if err := b.rdb.Publish(ctx, RunEventsChannel(runID), payload).Err(); err != nil {
		b.log.WarnContext(ctx, "publish run event failed", "runId", runID, "event", event, "err", err)
		return err
	}
	return nil
}

// RedisQueue implements RunQueue over Redis.
type RedisQueue struct {
	rdb *goredis.Client
	log *slog.Logger
}

// NewRedisQueue creates a RedisQueue.
func NewRedisQueue(rdb *goredis.Client, log *slog.Logger) *RedisQueue {
	if log == nil {
		log = slog.Default()
	}
	return &RedisQueue{rdb: rdb, log: log}
}

// EnqueueRun adds a run ID to the runs stream.
func (q *RedisQueue) EnqueueRun(ctx context.Context, runID int64) error {
	err := q.rdb.XAdd(ctx, &goredis.XAddArgs{
		Stream: RunsStream,
		Values: map[string]any{"runId": strconv.FormatInt(runID, 10)},
	}).Err()
	if err != nil {
		return fmt.Errorf("enqueue run %d: %w", runID, err)
	}
	return nil
}

// PublishCancel publishes a cancel control message for the run.
func (q *RedisQueue) PublishCancel(ctx context.Context, runID int64) error {
	if err := q.rdb.Publish(ctx, RunControlChannel(runID), `{"action":"cancel"}`).Err(); err != nil {
		return fmt.Errorf("publish cancel for run %d: %w", runID, err)
	}
	return nil
}
