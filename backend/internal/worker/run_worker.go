// Package worker implements the background run worker: Redis Streams
// consumption, lease heartbeats, crash recovery via XAUTOCLAIM, orphan
// pending-run re-enqueue and run execution through the scheduler.
package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/module/execution"
)

// RunStore is the persistence surface used by the worker. *execution.Repo
// implements it.
type RunStore interface {
	FindRun(ctx context.Context, id int64) (*execution.WorkflowRun, error)
	MarkRunRunning(ctx context.Context, runID int64, now time.Time) (bool, error)
	MarkPendingRunCanceled(ctx context.Context, runID int64, now time.Time) (bool, error)
	EnsureNodeRuns(ctx context.Context, runID int64, seeds []execution.NodeSeed, now time.Time) error
	ListNodeRuns(ctx context.Context, runID int64) ([]execution.NodeRun, error)
	NodeRunStarted(ctx context.Context, runID int64, ev execution.NodeRunStart) (int64, error)
	NodeRunFinished(ctx context.Context, runID int64, ev execution.NodeRunFinish) error
	FinalizeRun(ctx context.Context, runID int64, finish execution.RunFinish) (bool, error)
	CountLogs(ctx context.Context, runID int64) (int64, error)
	AppendLog(ctx context.Context, log *execution.RunLog) error
	IsCancelRequested(ctx context.Context, runID int64) (bool, error)
	ListOrphanPendingRuns(ctx context.Context, cutoff time.Time, limit int) ([]int64, error)
}

// WorkflowOwnerResolver resolves the owner of a workflow for node resource
// checks (implemented by module/workflow).
type WorkflowOwnerResolver interface {
	WorkflowOwnerID(ctx context.Context, workflowID int64) (ownerID int64, found bool, err error)
}

// Config holds RunWorker tuning. Zero values use production defaults.
type Config struct {
	Workers            int
	RunParallelism     int
	RunTimeout         time.Duration
	LeaseTTL           time.Duration
	LeaseRenewInterval time.Duration
	AutoClaimInterval  time.Duration
	AutoClaimMinIdle   time.Duration
	OrphanScanInterval time.Duration
	OrphanThreshold    time.Duration
	BlockTimeout       time.Duration
}

func (c Config) withDefaults() Config {
	if c.Workers <= 0 {
		c.Workers = 4
	}
	if c.RunParallelism <= 0 {
		c.RunParallelism = 4
	}
	if c.RunTimeout <= 0 {
		c.RunTimeout = 10 * time.Minute
	}
	if c.LeaseTTL <= 0 {
		c.LeaseTTL = 30 * time.Second
	}
	if c.LeaseRenewInterval <= 0 {
		c.LeaseRenewInterval = 10 * time.Second
	}
	if c.AutoClaimInterval <= 0 {
		c.AutoClaimInterval = 30 * time.Second
	}
	if c.AutoClaimMinIdle <= 0 {
		c.AutoClaimMinIdle = 90 * time.Second
	}
	if c.OrphanScanInterval <= 0 {
		c.OrphanScanInterval = 30 * time.Second
	}
	if c.OrphanThreshold <= 0 {
		c.OrphanThreshold = 60 * time.Second
	}
	if c.BlockTimeout <= 0 {
		c.BlockTimeout = 2 * time.Second
	}
	return c
}

// Worker consumes the runs stream and executes runs.
type Worker struct {
	cfg      Config
	store    RunStore
	owners   WorkflowOwnerResolver
	rdb      *goredis.Client
	registry *engine.Registry
	events   *execution.EventBus
	log      *slog.Logger
	consumer string
	now      func() time.Time

	loopCtx    context.Context
	loopCancel context.CancelFunc
	baseCtx    context.Context
	baseCancel context.CancelFunc
	wg         sync.WaitGroup
}

// New creates a Worker. *execution.Repo satisfies RunStore.
func New(cfg Config, store RunStore, owners WorkflowOwnerResolver, rdb *goredis.Client, registry *engine.Registry, events *execution.EventBus, log *slog.Logger) *Worker {
	if log == nil {
		log = slog.Default()
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	var randBytes [4]byte
	_, _ = rand.Read(randBytes[:])
	consumer := fmt.Sprintf("%s-%d-%s", host, os.Getpid(), hex.EncodeToString(randBytes[:]))
	return &Worker{
		cfg:      cfg.withDefaults(),
		store:    store,
		owners:   owners,
		rdb:      rdb,
		registry: registry,
		events:   events,
		log:      log,
		consumer: consumer,
		now:      time.Now,
	}
}

// Start ensures the consumer group and starts consumer, recovery and orphan
// scanner goroutines. It returns once the goroutines are running.
func (w *Worker) Start(ctx context.Context) error {
	if err := w.ensureGroup(ctx); err != nil {
		return err
	}
	w.baseCtx, w.baseCancel = context.WithCancel(ctx)
	w.loopCtx, w.loopCancel = context.WithCancel(w.baseCtx)

	w.wg.Add(w.cfg.Workers + 2)
	for i := 0; i < w.cfg.Workers; i++ {
		go w.consumeLoop()
	}
	go w.recoveryLoop()
	go w.orphanLoop()
	w.log.Info("run worker started", "workers", w.cfg.Workers, "consumer", w.consumer, "stream", execution.RunsStream, "group", execution.EngineGroup)
	return nil
}

// Stop stops consuming new messages and waits for in-flight runs until ctx
// is done; when ctx expires the remaining runs are canceled.
func (w *Worker) Stop(ctx context.Context) error {
	if w.loopCancel != nil {
		w.loopCancel()
	}
	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		if w.baseCancel != nil {
			w.baseCancel()
		}
		w.log.Info("run worker stopped")
		return nil
	case <-ctx.Done():
		if w.baseCancel != nil {
			w.baseCancel()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		w.log.Warn("run worker stopped after shutdown timeout")
		return ctx.Err()
	}
}

func (w *Worker) ensureGroup(ctx context.Context) error {
	err := w.rdb.XGroupCreateMkStream(ctx, execution.RunsStream, execution.EngineGroup, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("create consumer group: %w", err)
	}
	return nil
}

func (w *Worker) consumeLoop() {
	defer w.wg.Done()
	ctx := w.loopCtx
	for {
		if ctx.Err() != nil {
			return
		}
		streams, err := w.rdb.XReadGroup(ctx, &goredis.XReadGroupArgs{
			Group:    execution.EngineGroup,
			Consumer: w.consumer,
			Streams:  []string{execution.RunsStream, ">"},
			Count:    1,
			Block:    w.cfg.BlockTimeout,
		}).Result()
		if err != nil {
			if errors.Is(err, goredis.Nil) {
				continue
			}
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			if strings.Contains(err.Error(), "NOGROUP") {
				if groupErr := w.ensureGroup(ctx); groupErr != nil {
					w.log.Warn("recreate consumer group failed", "err", groupErr)
				}
				continue
			}
			w.log.Warn("xreadgroup failed", "err", err)
			sleepCtx(ctx, 500*time.Millisecond)
			continue
		}
		for _, stream := range streams {
			for _, msg := range stream.Messages {
				w.handleStreamMessage(w.baseCtx, msg)
			}
		}
	}
}

func (w *Worker) handleStreamMessage(ctx context.Context, msg goredis.XMessage) {
	raw, ok := msg.Values["runId"]
	if !ok {
		w.ack(ctx, msg.ID)
		return
	}
	s, ok := raw.(string)
	if !ok {
		s = fmt.Sprint(raw)
	}
	runID, err := strconv.ParseInt(s, 10, 64)
	if err != nil || runID <= 0 {
		w.ack(ctx, msg.ID)
		return
	}
	if err := w.processRun(ctx, runID); err != nil {
		if errors.Is(err, errLeaseHeld) {
			// Another worker is processing this run; leave the message pending
			// so it can be reclaimed later if needed.
			return
		}
		w.log.Error("process run failed", "runId", runID, "messageId", msg.ID, "err", err)
		return
	}
	w.ack(ctx, msg.ID)
}

func (w *Worker) ack(ctx context.Context, messageID string) {
	ackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := w.rdb.XAck(ackCtx, execution.RunsStream, execution.EngineGroup, messageID).Err(); err != nil {
		w.log.Warn("xack failed", "messageId", messageID, "err", err)
	}
}

// recoveryLoop periodically reclaims idle pending messages via XAUTOCLAIM.
func (w *Worker) recoveryLoop() {
	defer w.wg.Done()
	ctx := w.loopCtx
	w.runAutoClaim()
	ticker := time.NewTicker(w.cfg.AutoClaimInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runAutoClaim()
		}
	}
}

func (w *Worker) runAutoClaim() {
	ctx := w.baseCtx
	start := "0-0"
	for {
		if ctx.Err() != nil {
			return
		}
		messages, next, err := w.rdb.XAutoClaim(ctx, &goredis.XAutoClaimArgs{
			Stream:   execution.RunsStream,
			Group:    execution.EngineGroup,
			Consumer: w.consumer,
			MinIdle:  w.cfg.AutoClaimMinIdle,
			Start:    start,
			Count:    10,
		}).Result()
		if err != nil {
			if ctx.Err() == nil {
				w.log.Warn("xautoclaim failed", "err", err)
			}
			return
		}
		for _, msg := range messages {
			// Claims are processed sequentially by the recovery goroutine.
			w.handleStreamMessage(ctx, msg)
		}
		if len(messages) == 0 || next == "" || next == "0-0" {
			return
		}
		start = next
	}
}

// orphanLoop periodically re-enqueues pending runs older than the threshold.
func (w *Worker) orphanLoop() {
	defer w.wg.Done()
	ctx := w.loopCtx
	ticker := time.NewTicker(w.cfg.OrphanScanInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.scanOrphans()
		}
	}
}

func (w *Worker) scanOrphans() {
	ctx := w.loopCtx
	now := w.now().UTC()
	ids, err := w.store.ListOrphanPendingRuns(ctx, now.Add(-w.cfg.OrphanThreshold), 100)
	if err != nil {
		if ctx.Err() == nil {
			w.log.Warn("scan orphan pending runs failed", "err", err)
		}
		return
	}
	for _, id := range ids {
		if err := w.rdb.XAdd(ctx, &goredis.XAddArgs{
			Stream: execution.RunsStream,
			Values: map[string]any{"runId": strconv.FormatInt(id, 10)},
		}).Err(); err != nil {
			if ctx.Err() == nil {
				w.log.Warn("re-enqueue orphan run failed", "runId", id, "err", err)
			}
			continue
		}
		w.log.Info("re-enqueued orphan pending run", "runId", id)
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
