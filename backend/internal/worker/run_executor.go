package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/scheduler"
	"github.com/zhian9/FlowPilot/backend/internal/module/execution"
	"github.com/zhian9/FlowPilot/backend/internal/response"
)

const (
	maxRunLogs          = 2000
	maxLogMessageLen    = 1000
	leaseKeyPrefix      = "flowpilot:lease:run:"
	eventPublishTimeout = 3 * time.Second
)

var (
	errLeaseHeld = errors.New("run lease held by another worker")

	releaseLeaseScript = goredis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
  return redis.call("del", KEYS[1])
end
return 0`)
)

func leaseKey(runID int64) string {
	return fmt.Sprintf("%s%d", leaseKeyPrefix, runID)
}

// processRun claims and executes one run. Returning nil means the stream
// message can be acknowledged; errLeaseHeld means another worker owns the run.
func (w *Worker) processRun(ctx context.Context, runID int64) error {
	acquired, err := w.rdb.SetNX(ctx, leaseKey(runID), w.consumer, w.cfg.LeaseTTL).Result()
	if err != nil {
		return fmt.Errorf("acquire run lease: %w", err)
	}
	if !acquired {
		return errLeaseHeld
	}
	defer w.releaseLease(runID)

	run, err := w.store.FindRun(ctx, runID)
	if err != nil {
		if errors.Is(err, execution.ErrNotFound) {
			return nil
		}
		return err
	}
	if execution.IsTerminalRunStatus(run.Status) {
		return nil
	}
	now := w.now().UTC()

	// A pending run canceled before being claimed is finalized immediately.
	if run.Status == "pending" && run.CancelRequestedAt != nil {
		updated, err := w.store.MarkPendingRunCanceled(ctx, runID, now)
		if err != nil {
			return err
		}
		if updated {
			logWriter := w.newRunLogWriter(ctx, runID)
			writeRunFinishedLog(logWriter, ctx, runID, engine.RunStatusCanceled, engine.CodeRunCanceled, 0, now)
			w.publishRunFinished(ctx, runID, "canceled", engine.CodeRunCanceled, "运行已取消", 0, now, nil)
		}
		return nil
	}

	newlyStarted := false
	if run.Status == "pending" {
		claimed, err := w.store.MarkRunRunning(ctx, runID, now)
		if err != nil {
			return err
		}
		newlyStarted = claimed
		reloaded, err := w.store.FindRun(ctx, runID)
		if err != nil {
			if errors.Is(err, execution.ErrNotFound) {
				return nil
			}
			return err
		}
		run = reloaded
		if execution.IsTerminalRunStatus(run.Status) || run.Status != "running" {
			return nil
		}
	} else if run.Status != "running" {
		return nil
	}

	startedAt := now
	if run.StartedAt != nil {
		startedAt = run.StartedAt.UTC()
	}
	if newlyStarted {
		w.events.Publish(ctx, runID, execution.EventRunStarted, execution.RunStartedEvent{
			RunID:     runID,
			StartedAt: response.FormatTime(startedAt),
			At:        response.FormatTime(now),
		})
	}

	logWriter := w.newRunLogWriter(ctx, runID)
	if newlyStarted {
		logWriter.WriteLog(context.WithoutCancel(ctx), scheduler.LogEntry{
			RunID:   runID,
			Level:   "info",
			Message: "运行开始",
			Fields: map[string]any{
				"workflowId":    run.WorkflowID,
				"mode":          run.RunMode,
				"triggerSource": run.TriggerSource,
			},
			At: startedAt,
		})
	}

	def, parseErrs := definition.Parse(run.DefinitionSnapshot)
	if len(parseErrs) > 0 {
		w.log.Error("run definition snapshot is invalid", "runId", runID, "errors", len(parseErrs))
		finishedAt := w.now().UTC()
		dur := finishedAt.Sub(startedAt).Milliseconds()
		if dur < 0 {
			dur = 0
		}
		writeRunFinishedLog(logWriter, ctx, runID, engine.RunStatusFailed, engine.CodeInternalError, dur, finishedAt)
		return w.finalizeRun(ctx, runID, "failed", engine.CodeInternalError, "运行定义快照无效",
			dur, finishedAt, nil, nil)
	}

	// Ensure every node has a node_runs row (pending) and reset interrupted
	// running rows from a previous crashed attempt.
	seeds := make([]execution.NodeSeed, 0, len(def.Nodes))
	seenSeeds := make(map[string]struct{}, len(def.Nodes))
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.ID == "" {
			continue
		}
		if _, dup := seenSeeds[n.ID]; dup {
			continue
		}
		seenSeeds[n.ID] = struct{}{}
		seeds = append(seeds, execution.NodeSeed{NodeID: n.ID, NodeType: n.Type, NodeName: n.Name})
	}
	if err := w.store.EnsureNodeRuns(ctx, runID, seeds, now); err != nil {
		return err
	}
	nodeRuns, err := w.store.ListNodeRuns(ctx, runID)
	if err != nil {
		return err
	}
	existing := make(map[string]*scheduler.NodeState, len(nodeRuns))
	for i := range nodeRuns {
		nr := &nodeRuns[i]
		state := &scheduler.NodeState{
			NodeRunID:  nr.ID,
			NodeID:     nr.NodeID,
			NodeType:   nr.NodeType,
			NodeName:   nr.NodeName,
			Status:     nr.Status,
			Attempt:    nr.Attempt,
			Input:      decodeMapBytes(nr.Input),
			Output:     decodeMapBytes(nr.Output),
			StartedAt:  nr.StartedAt,
			FinishedAt: nr.FinishedAt,
			DurationMs: nr.DurationMs,
		}
		if nr.Status == engine.NodeStatusSucceeded || nr.Status == engine.NodeStatusSkipped {
			existing[nr.NodeID] = state
		} else {
			// Pending/running/failed/canceled rows are restarted by the scheduler
			// while reusing the same node_runs row ID.
			state.Status = engine.NodeStatusPending
			existing[nr.NodeID] = state
		}
	}

	inputMap := decodeMapBytes(run.Input)
	if inputMap == nil {
		inputMap = map[string]any{}
	}

	ownerID := int64(0)
	if w.owners != nil {
		id, found, err := w.owners.WorkflowOwnerID(ctx, run.WorkflowID)
		if err != nil {
			return fmt.Errorf("resolve workflow owner: %w", err)
		}
		if found {
			ownerID = id
		} else {
			w.log.Warn("workflow owner not found for run", "runId", runID, "workflowId", run.WorkflowID)
		}
	}

	// Run-scoped context is canceled on cancel control messages or when the
	// worker's base context is force-canceled.
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	controlPubsub, controlDone := w.subscribeCancel(runCtx, runID, runCancel)
	defer func() {
		if controlPubsub != nil {
			_ = controlPubsub.Close()
		}
		<-controlDone
	}()

	leaseCtx, leaseStop := context.WithCancel(ctx)
	leaseDone := make(chan struct{})
	go func() {
		defer close(leaseDone)
		w.renewLeaseLoop(leaseCtx, runID)
	}()
	defer func() {
		leaseStop()
		<-leaseDone
	}()

	observer := &runObserver{worker: w, runID: runID}

	res, schedErr := scheduler.Run(runCtx, scheduler.Options{
		RunID:         runID,
		OwnerID:       ownerID,
		TriggeredBy:   run.TriggeredBy,
		Mode:          run.RunMode,
		TriggerSource: run.TriggerSource,
		Definition:    def,
		Input:         inputMap,
		RawInput:      inputMap,
		Registry:      w.registry,
		Observer:      observer,
		Logs:          logWriter,
		Parallelism:   w.cfg.RunParallelism,
		RunTimeout:    w.cfg.RunTimeout,
		StartedAt:     startedAt,
		Existing:      existing,
		CancelCheck:   func(checkCtx context.Context) (bool, error) { return w.store.IsCancelRequested(checkCtx, runID) },
	})
	if schedErr != nil {
		w.log.Error("scheduler internal error", "runId", runID, "err", schedErr)
		finishedAt := w.now().UTC()
		dur := finishedAt.Sub(startedAt).Milliseconds()
		if dur < 0 {
			dur = 0
		}
		writeRunFinishedLog(logWriter, ctx, runID, engine.RunStatusFailed, engine.CodeInternalError, dur, finishedAt)
		return w.finalizeRun(ctx, runID, "failed", engine.CodeInternalError, "引擎内部错误", dur, finishedAt, nil, nil)
	}

	var outputBytes []byte
	var outputForEvent any
	if res.Status == engine.RunStatusSucceeded && res.Output != nil {
		val, truncated, truncErr := engine.TruncateValue(res.Output)
		if truncErr != nil {
			w.log.Warn("truncate run output failed", "runId", runID, "err", truncErr)
			val = res.Output
		}
		outputBytes, err = json.Marshal(val)
		if err != nil {
			return fmt.Errorf("marshal run output: %w", err)
		}
		outputForEvent = res.Output
		if truncated {
			outputForEvent = val
		}
	}
	writeRunFinishedLog(logWriter, ctx, runID, res.Status, res.ErrorCode, res.DurationMs, res.FinishedAt)
	return w.finalizeRun(ctx, runID, res.Status, res.ErrorCode, res.ErrorMessage, res.DurationMs, res.FinishedAt, outputBytes, outputForEvent)
}

func (w *Worker) newRunLogWriter(ctx context.Context, runID int64) *runLogWriter {
	logCount, err := w.store.CountLogs(ctx, runID)
	if err != nil {
		w.log.Warn("count run logs failed", "runId", runID, "err", err)
		logCount = 0
	}
	return &runLogWriter{
		store:  w.store,
		events: w.events,
		runID:  runID,
		count:  logCount,
		log:    w.log,
	}
}

// writeRunFinishedLog records a run-level summary log before finalization so
// even very fast runs always leave at least start/finish logs behind.
func writeRunFinishedLog(logWriter *runLogWriter, ctx context.Context, runID int64, status, errorCode string, durationMs int64, finishedAt time.Time) {
	level := "info"
	if status == engine.RunStatusFailed {
		level = "warn"
	}
	message := "运行结束：" + status
	if errorCode != "" {
		message += "（" + errorCode + "）"
	}
	fields := map[string]any{
		"status":     status,
		"durationMs": durationMs,
	}
	if errorCode != "" {
		fields["errorCode"] = errorCode
	}
	logWriter.WriteLog(context.WithoutCancel(ctx), scheduler.LogEntry{
		RunID:   runID,
		Level:   level,
		Message: message,
		Fields:  fields,
		At:      finishedAt,
	})
}

func (w *Worker) finalizeRun(ctx context.Context, runID int64, status, errorCode, errorMessage string, durationMs int64, finishedAt time.Time, outputBytes []byte, outputForEvent any) error {
	if outputForEvent == nil && status == engine.RunStatusSucceeded && len(outputBytes) > 0 {
		var parsed any
		if json.Unmarshal(outputBytes, &parsed) == nil {
			outputForEvent = parsed
		}
	}
	var ecPtr, emPtr *string
	if errorCode != "" {
		c := errorCode
		ecPtr = &c
	}
	if errorMessage != "" {
		m := errorMessage
		emPtr = &m
	}
	finish := execution.RunFinish{
		Status:       status,
		Output:       outputBytes,
		ErrorCode:    ecPtr,
		ErrorMessage: emPtr,
		FinishedAt:   finishedAt,
		DurationMs:   durationMs,
	}
	updated, err := w.store.FinalizeRun(ctx, runID, finish)
	if err != nil {
		return err
	}
	if !updated {
		w.log.Warn("run finalize skipped because status was no longer running", "runId", runID, "status", status)
	}
	w.publishRunFinished(ctx, runID, status, errorCode, errorMessage, durationMs, finishedAt, outputForEvent)
	return nil
}

func (w *Worker) publishRunFinished(ctx context.Context, runID int64, status, errorCode, errorMessage string, durationMs int64, finishedAt time.Time, output any) {
	var ecPtr, emPtr *string
	if errorCode != "" {
		c := errorCode
		ecPtr = &c
	}
	if errorMessage != "" {
		m := errorMessage
		emPtr = &m
	}
	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), eventPublishTimeout)
	defer cancel()
	w.events.Publish(pubCtx, runID, execution.EventRunFinished, execution.RunFinishedEvent{
		RunID:        runID,
		Status:       status,
		ErrorCode:    ecPtr,
		ErrorMessage: emPtr,
		DurationMs:   durationMs,
		FinishedAt:   response.FormatTime(finishedAt),
		Output:       output,
	})
}

func (w *Worker) releaseLease(runID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := releaseLeaseScript.Run(ctx, w.rdb, []string{leaseKey(runID)}, w.consumer).Err(); err != nil {
		w.log.Warn("release run lease failed", "runId", runID, "err", err)
	}
}

func (w *Worker) renewLeaseLoop(ctx context.Context, runID int64) {
	ticker := time.NewTicker(w.cfg.LeaseRenewInterval)
	defer ticker.Stop()
	key := leaseKey(runID)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			err := w.rdb.Set(rctx, key, w.consumer, w.cfg.LeaseTTL).Err()
			cancel()
			if err != nil && ctx.Err() == nil {
				w.log.Warn("renew run lease failed", "runId", runID, "err", err)
			}
		}
	}
}

func (w *Worker) subscribeCancel(runCtx context.Context, runID int64, cancel context.CancelFunc) (*goredis.PubSub, chan struct{}) {
	pubsub := w.rdb.Subscribe(runCtx, execution.RunControlChannel(runID))
	readyCtx, cancelReady := context.WithTimeout(runCtx, 2*time.Second)
	defer cancelReady()
	if _, err := pubsub.Receive(readyCtx); err != nil {
		w.log.Warn("subscribe run control channel failed", "runId", runID, "err", err)
		_ = pubsub.Close()
		done := make(chan struct{})
		close(done)
		return nil, done
	}
	done := make(chan struct{})
	ch := pubsub.Channel()
	go func() {
		defer close(done)
		for {
			select {
			case <-runCtx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				var payload struct {
					Action string `json:"action"`
				}
				if json.Unmarshal([]byte(msg.Payload), &payload) == nil && payload.Action == "cancel" {
					cancel()
				}
			}
		}
	}()
	return pubsub, done
}

func decodeMapBytes(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

// runObserver implements scheduler.Observer by persisting node states and
// publishing node events.
type runObserver struct {
	worker *Worker
	runID  int64
}

func (o *runObserver) NodeStarted(ctx context.Context, ev scheduler.NodeEvent) (int64, error) {
	id, err := o.worker.store.NodeRunStarted(ctx, o.runID, execution.NodeRunStart{
		NodeRunID: ev.NodeRunID,
		NodeID:    ev.NodeID,
		NodeType:  ev.NodeType,
		NodeName:  ev.NodeName,
		Attempt:   ev.Attempt,
		StartedAt: ev.StartedAt,
		At:        ev.At,
	})
	if err != nil {
		return 0, err
	}
	o.worker.events.Publish(ctx, o.runID, execution.EventNodeStarted, execution.NodeStartedEvent{
		RunID:    o.runID,
		NodeID:   ev.NodeID,
		NodeType: ev.NodeType,
		NodeName: ev.NodeName,
		Attempt:  ev.Attempt,
		At:       response.FormatTime(ev.At),
	})
	return id, nil
}

func (o *runObserver) NodeFinished(ctx context.Context, ev scheduler.NodeEvent) error {
	inputJSON, _, err := marshalTruncatedMap(ev.Input)
	if err != nil {
		return fmt.Errorf("marshal node input: %w", err)
	}
	outputJSON, outputTruncated, err := marshalTruncatedMap(ev.Output)
	if err != nil {
		return fmt.Errorf("marshal node output: %w", err)
	}
	var ecPtr, emPtr *string
	if ev.ErrorCode != "" {
		c := ev.ErrorCode
		ecPtr = &c
	}
	if ev.ErrorMessage != "" {
		m := ev.ErrorMessage
		emPtr = &m
	}
	err = o.worker.store.NodeRunFinished(ctx, o.runID, execution.NodeRunFinish{
		NodeRunID:       ev.NodeRunID,
		NodeID:          ev.NodeID,
		NodeType:        ev.NodeType,
		NodeName:        ev.NodeName,
		Status:          ev.Status,
		Attempt:         ev.Attempt,
		Input:           inputJSON,
		Output:          outputJSON,
		OutputTruncated: outputTruncated,
		ErrorCode:       ecPtr,
		ErrorMessage:    emPtr,
		StartedAt:       ev.StartedAt,
		FinishedAt:      ev.FinishedAt,
		DurationMs:      ev.DurationMs,
		At:              ev.At,
	})
	if err != nil {
		return err
	}
	durationMs := int64(0)
	if ev.DurationMs != nil {
		durationMs = *ev.DurationMs
	}
	o.worker.events.Publish(ctx, o.runID, execution.EventNodeFinished, execution.NodeFinishedEvent{
		RunID:        o.runID,
		NodeID:       ev.NodeID,
		NodeType:     ev.NodeType,
		NodeName:     ev.NodeName,
		Status:       ev.Status,
		Attempt:      ev.Attempt,
		DurationMs:   durationMs,
		ErrorCode:    ev.ErrorCode,
		ErrorMessage: ev.ErrorMessage,
		At:           response.FormatTime(ev.At),
	})
	return nil
}

func marshalTruncatedMap(m map[string]any) ([]byte, bool, error) {
	if m == nil {
		return nil, false, nil
	}
	val, truncated, err := engine.TruncateValue(m)
	if err != nil {
		return nil, false, err
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, false, err
	}
	return raw, truncated, nil
}

// runLogWriter persists run logs (capped at 2000 per run) and publishes
// run.log events.
type runLogWriter struct {
	store  RunStore
	events *execution.EventBus
	runID  int64
	log    *slog.Logger

	mu            sync.Mutex
	count         int64
	droppedWarned bool
}

func (w *runLogWriter) WriteLog(ctx context.Context, entry scheduler.LogEntry) {
	w.mu.Lock()
	if w.count >= maxRunLogs {
		if w.droppedWarned {
			w.mu.Unlock()
			return
		}
		w.droppedWarned = true
		w.mu.Unlock()
		w.appendLog(ctx, execution.RunLog{
			RunID:     w.runID,
			Level:     "warn",
			Message:   "日志数量超过上限（2000 条），后续日志已丢弃",
			Fields:    execution.JSONBlob(`{"dropped":true}`),
			CreatedAt: entry.At,
		})
		return
	}
	w.count++
	w.mu.Unlock()

	level := entry.Level
	switch level {
	case "debug", "info", "warn", "error":
	default:
		level = "info"
	}
	var fields execution.JSONBlob
	if len(entry.Fields) > 0 {
		if raw, err := json.Marshal(entry.Fields); err == nil {
			fields = execution.JSONBlob(raw)
		}
	}
	row := execution.RunLog{
		RunID:     w.runID,
		NodeID:    entry.NodeID,
		Level:     level,
		Message:   truncateRunes(entry.Message, maxLogMessageLen),
		Fields:    fields,
		CreatedAt: entry.At,
	}
	if entry.NodeRunID > 0 {
		id := entry.NodeRunID
		row.NodeRunID = &id
	}
	w.appendLog(ctx, row)
}

func (w *runLogWriter) appendLog(ctx context.Context, row execution.RunLog) {
	if err := w.store.AppendLog(ctx, &row); err != nil {
		w.log.Warn("append run log failed", "runId", w.runID, "err", err)
		return
	}
	var fields json.RawMessage
	if len(row.Fields) > 0 {
		fields = json.RawMessage(append([]byte(nil), row.Fields...))
	}
	w.events.PublishWithID(ctx, w.runID, row.ID, execution.EventRunLog, execution.RunLogDTO{
		ID:        row.ID,
		RunID:     row.RunID,
		NodeRunID: row.NodeRunID,
		NodeID:    row.NodeID,
		Level:     row.Level,
		Message:   row.Message,
		Fields:    fields,
		CreatedAt: response.FormatTime(row.CreatedAt),
	})
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
