// Package scheduler implements the DAG run scheduler (workflow-engine.md
// section 7): readiness (strict AND / end OR), skip propagation, bounded
// concurrency, retries with backoff, timeout, cancellation and fast failure.
// Shared scheduling state is only mutated by the scheduling goroutine; node
// attempts run in goroutines and report results over a channel.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
)

// Edge states.
const (
	edgeUnresolved = "unresolved"
	edgeFired      = "fired"
	edgeSkipped    = "skipped"
)

// Termination reasons (internal).
const (
	reasonFailed   = "failed"
	reasonCanceled = "canceled"
	reasonTimeout  = "timeout"
)

// NodeState is a persisted node run snapshot, also used to pass previous
// attempts into a resumed run.
type NodeState struct {
	NodeRunID       int64
	NodeID          string
	NodeType        string
	NodeName        string
	Status          string
	Attempt         int
	Input           map[string]any
	Output          map[string]any
	OutputTruncated bool
	ErrorCode       string
	ErrorMessage    string
	StartedAt       *time.Time
	FinishedAt      *time.Time
	DurationMs      *int64
}

// NodeEvent is emitted to the Observer when a node starts an attempt or
// reaches a terminal state.
type NodeEvent struct {
	RunID        int64
	NodeRunID    int64
	NodeID       string
	NodeType     string
	NodeName     string
	Status       string
	Attempt      int
	Input        map[string]any
	Output       map[string]any
	ErrorCode    string
	ErrorMessage string
	StartedAt    *time.Time
	FinishedAt   *time.Time
	DurationMs   *int64
	At           time.Time
}

// Observer persists node state changes and publishes events. NodeStarted may
// be called concurrently from node goroutines for different nodes.
type Observer interface {
	// NodeStarted records the start of an attempt (status running) and returns
	// the node_runs ID (creating the row if NodeRunID is 0).
	NodeStarted(ctx context.Context, ev NodeEvent) (nodeRunID int64, err error)
	// NodeFinished records a terminal node state (succeeded/failed/skipped/canceled).
	NodeFinished(ctx context.Context, ev NodeEvent) error
}

// LogEntry is one user-visible run log line produced during execution.
type LogEntry struct {
	RunID     int64
	NodeRunID int64
	NodeID    string
	Level     string
	Message   string
	Fields    map[string]any
	At        time.Time
}

// LogWriter persists and publishes run logs. It may be called concurrently.
type LogWriter interface {
	WriteLog(ctx context.Context, entry LogEntry)
}

type noopObserver struct{}

func (noopObserver) NodeStarted(context.Context, NodeEvent) (int64, error) { return 0, nil }
func (noopObserver) NodeFinished(context.Context, NodeEvent) error         { return nil }

// Options configures one scheduler run.
type Options struct {
	RunID int64
	// OwnerID is the workflow owner passed to node executors for resource
	// ownership checks.
	OwnerID int64
	// TriggeredBy is the user who triggered the run; passed to node
	// executors (human_approval uses it as the approver).
	TriggeredBy   int64
	Mode          string
	TriggerSource string
	Definition    *definition.Definition
	// Input is the validated/defaulted run input (start node output).
	Input map[string]any
	// RawInput is the raw run input recorded as the start node's input.
	RawInput    map[string]any
	Registry    *engine.Registry
	Observer    Observer
	Logs        LogWriter
	Parallelism int
	// RunTimeout is the overall run timeout; 0 means no run-level timeout.
	RunTimeout time.Duration
	// StartedAt is the run start time (defaults to Now when zero).
	StartedAt time.Time
	// Now and Sleep are injectable for deterministic tests.
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
	// Existing holds node states from a previous interrupted attempt.
	Existing map[string]*NodeState
	// CancelCheck is an optional DB-backed cancellation fallback checked on
	// every state change.
	CancelCheck func(ctx context.Context) (bool, error)
}

// Result is the terminal outcome of a scheduler run.
type Result struct {
	Status       string
	ErrorCode    string
	ErrorMessage string
	Output       map[string]any
	StartedAt    time.Time
	FinishedAt   time.Time
	DurationMs   int64
}

type nodeRuntime struct {
	node         *definition.Node
	status       string
	nodeRunID    int64
	attempt      int
	input        map[string]any
	output       map[string]any
	errorCode    string
	errorMessage string
	startedAt    *time.Time
	finishedAt   *time.Time
	durationMs   *int64
}

type nodeOutcome struct {
	node        *definition.Node
	nodeRunID   int64
	success     bool
	failed      bool
	interrupted bool
	err         *engine.NodeError
	fatalErr    error
	input       map[string]any
	output      map[string]any
	attempt     int
	started     bool
	startedAt   time.Time
	finishedAt  time.Time
	duration    time.Duration
	durationMs  int64
}

type scheduler struct {
	opts        Options
	hookCtx     context.Context
	rts         map[string]*nodeRuntime
	order       []string
	inEdges     map[string][]*definition.Edge
	outEdges    map[string][]*definition.Edge
	edgeState   map[string]string
	endOutputs  map[string]map[string]any
	observer    Observer
	parallelism int
	startedAt   time.Time
}

// Run executes the workflow definition to a terminal state. It returns an
// error only for internal failures (for example observer persistence errors);
// workflow-level failures are returned as a Result with Status failed.
func Run(parent context.Context, opts Options) (Result, error) {
	if opts.Definition == nil {
		return Result{}, errors.New("scheduler: definition is nil")
	}
	if opts.Registry == nil {
		return Result{}, errors.New("scheduler: registry is nil")
	}
	parallelism := opts.Parallelism
	if parallelism < 1 {
		parallelism = 1
	}
	observer := opts.Observer
	if observer == nil {
		observer = noopObserver{}
	}

	s := &scheduler{
		opts:        opts,
		hookCtx:     context.WithoutCancel(parent),
		rts:         make(map[string]*nodeRuntime, len(opts.Definition.Nodes)),
		inEdges:     make(map[string][]*definition.Edge),
		outEdges:    make(map[string][]*definition.Edge),
		edgeState:   make(map[string]string, len(opts.Definition.Edges)),
		endOutputs:  make(map[string]map[string]any),
		observer:    observer,
		parallelism: parallelism,
	}
	s.init()
	return s.run(parent)
}

func (s *scheduler) init() {
	for i := range s.opts.Definition.Nodes {
		n := &s.opts.Definition.Nodes[i]
		if _, exists := s.rts[n.ID]; exists {
			continue
		}
		s.rts[n.ID] = &nodeRuntime{node: n, status: engine.NodeStatusPending}
		s.order = append(s.order, n.ID)
	}
	sort.Strings(s.order)

	for i := range s.opts.Definition.Edges {
		e := &s.opts.Definition.Edges[i]
		s.edgeState[e.ID] = edgeUnresolved
		if _, ok := s.rts[e.Source]; !ok {
			continue
		}
		if _, ok := s.rts[e.Target]; !ok {
			continue
		}
		s.outEdges[e.Source] = append(s.outEdges[e.Source], e)
		s.inEdges[e.Target] = append(s.inEdges[e.Target], e)
	}

	for nodeID, prev := range s.opts.Existing {
		rt, ok := s.rts[nodeID]
		if !ok || prev == nil {
			continue
		}
		rt.nodeRunID = prev.NodeRunID
		switch prev.Status {
		case engine.NodeStatusSucceeded:
			rt.status = engine.NodeStatusSucceeded
			rt.attempt = prev.Attempt
			rt.input = prev.Input
			rt.output = prev.Output
			rt.startedAt = prev.StartedAt
			rt.finishedAt = prev.FinishedAt
			rt.durationMs = prev.DurationMs
			s.resolveOutgoing(rt.node, engine.NodeStatusSucceeded, prev.Output)
			if rt.node.Type == definition.NodeTypeEnd {
				s.endOutputs[rt.node.ID] = prev.Output
			}
		case engine.NodeStatusSkipped:
			rt.status = engine.NodeStatusSkipped
			s.resolveOutgoing(rt.node, engine.NodeStatusSkipped, nil)
		default:
			// pending / running / failed / canceled: restart from pending while
			// reusing the existing node_runs row.
			rt.status = engine.NodeStatusPending
		}
	}
}

func (s *scheduler) nowTime() time.Time {
	var t time.Time
	if s.opts.Now != nil {
		t = s.opts.Now()
	} else {
		t = time.Now()
	}
	return t.UTC()
}

func (s *scheduler) sleep(ctx context.Context, d time.Duration) error {
	if s.opts.Sleep != nil {
		return s.opts.Sleep(ctx, d)
	}
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *scheduler) buildScope() map[string]any {
	scope := make(map[string]any, len(s.rts)+1)
	for id, rt := range s.rts {
		if rt.status == engine.NodeStatusSucceeded {
			scope[id] = rt.output
		}
	}
	scope["run"] = map[string]any{
		"id":            s.opts.RunID,
		"mode":          s.opts.Mode,
		"triggerSource": s.opts.TriggerSource,
	}
	return scope
}

func (s *scheduler) resolveOutgoing(node *definition.Node, nodeStatus string, output map[string]any) {
	for _, e := range s.outEdges[node.ID] {
		if nodeStatus == engine.NodeStatusSkipped {
			s.edgeState[e.ID] = edgeSkipped
			continue
		}
		if node.Type == definition.NodeTypeCondition {
			result, _ := output["result"].(bool)
			firedHandle := "false"
			if result {
				firedHandle = "true"
			}
			if e.SourceHandle == firedHandle {
				s.edgeState[e.ID] = edgeFired
			} else {
				s.edgeState[e.ID] = edgeSkipped
			}
			continue
		}
		s.edgeState[e.ID] = edgeFired
	}
}

func (s *scheduler) incomingSummary(nodeID string) (allResolved, anyFired, allFired bool) {
	allResolved = true
	allFired = true
	for _, e := range s.inEdges[nodeID] {
		switch s.edgeState[e.ID] {
		case edgeUnresolved:
			allResolved = false
		case edgeFired:
			anyFired = true
		case edgeSkipped:
			allFired = false
		default:
			allResolved = false
		}
	}
	if len(s.inEdges[nodeID]) == 0 {
		allResolved = true
		allFired = true
	}
	return allResolved, anyFired, allFired
}

func executable(node *definition.Node, anyFired, allFired bool) bool {
	if node.Type == definition.NodeTypeEnd {
		return anyFired
	}
	return allFired
}

func (s *scheduler) resolveReady() ([]*nodeRuntime, error) {
	for {
		skippedAny := false
		for _, id := range s.order {
			rt := s.rts[id]
			if rt.status != engine.NodeStatusPending {
				continue
			}
			allResolved, anyFired, allFired := s.incomingSummary(id)
			if !allResolved {
				continue
			}
			if executable(rt.node, anyFired, allFired) {
				continue
			}
			now := s.nowTime()
			rt.status = engine.NodeStatusSkipped
			rt.attempt = 0
			rt.input = nil
			rt.output = nil
			rt.startedAt = nil
			rt.finishedAt = nil
			rt.durationMs = nil
			ev := s.finishedEvent(rt, now)
			if err := s.observer.NodeFinished(s.hookCtx, ev); err != nil {
				return nil, fmt.Errorf("persist skipped node %s: %w", id, err)
			}
			s.writeLog(rt.nodeRunID, id, "info", nodeLabel(rt.node)+" 被跳过（分支未命中）", map[string]any{
				"nodeType": rt.node.Type,
			})
			s.resolveOutgoing(rt.node, engine.NodeStatusSkipped, nil)
			skippedAny = true
		}
		if !skippedAny {
			break
		}
	}

	ready := make([]*nodeRuntime, 0)
	for _, id := range s.order {
		rt := s.rts[id]
		if rt.status != engine.NodeStatusPending {
			continue
		}
		allResolved, anyFired, allFired := s.incomingSummary(id)
		if allResolved && executable(rt.node, anyFired, allFired) {
			ready = append(ready, rt)
		}
	}
	return ready, nil
}

func (s *scheduler) run(parent context.Context) (Result, error) {
	var runCtx context.Context
	var cancel context.CancelFunc
	if s.opts.RunTimeout > 0 {
		runCtx, cancel = context.WithTimeout(parent, s.opts.RunTimeout)
	} else {
		runCtx, cancel = context.WithCancel(parent)
	}
	defer cancel()

	startedAt := s.opts.StartedAt
	if startedAt.IsZero() {
		startedAt = s.nowTime()
	}
	s.startedAt = startedAt.UTC()

	results := make(chan nodeOutcome, len(s.order))
	inFlight := 0
	termReason := ""
	var rootNode *definition.Node
	var rootErr *engine.NodeError

	triggerTerm := func(reason string) {
		if termReason == "" {
			termReason = reason
		}
		cancel()
	}

	for {
		if termReason == "" {
			if reason := contextTermReason(parent, runCtx); reason != "" {
				triggerTerm(reason)
			} else if s.opts.CancelCheck != nil {
				canceled, err := s.opts.CancelCheck(s.hookCtx)
				if err != nil {
					cancel()
					return Result{}, fmt.Errorf("check run cancellation: %w", err)
				}
				if canceled {
					triggerTerm(reasonCanceled)
				}
			}
		}

		if termReason != "" {
			for inFlight > 0 {
				out := <-results
				inFlight--
				if err := s.applyOutcomeDuringTermination(out); err != nil {
					cancel()
					return Result{}, err
				}
			}
			break
		}

		ready, err := s.resolveReady()
		if err != nil {
			cancel()
			return Result{}, err
		}
		if len(ready) == 0 && inFlight == 0 {
			break
		}
		for _, rt := range ready {
			if inFlight >= s.parallelism {
				break
			}
			s.launch(rt, runCtx, results)
			inFlight++
		}

		select {
		case out := <-results:
			inFlight--
			if out.fatalErr != nil {
				cancel()
				return Result{}, out.fatalErr
			}
			if out.interrupted {
				if termReason == "" {
					reason := contextTermReason(parent, runCtx)
					if reason == "" {
						reason = reasonCanceled
					}
					triggerTerm(reason)
				}
				if err := s.applyCanceledOutcome(out); err != nil {
					cancel()
					return Result{}, err
				}
				continue
			}
			if out.success {
				if err := s.recordSucceeded(out); err != nil {
					cancel()
					return Result{}, err
				}
				continue
			}
			if out.failed {
				if err := s.recordFailed(out); err != nil {
					cancel()
					return Result{}, err
				}
				if termReason == "" {
					rootNode = out.node
					rootErr = out.err
					triggerTerm(reasonFailed)
				}
			}
		case <-runCtx.Done():
			triggerTerm(contextTermReason(parent, runCtx))
		}
	}

	return s.finalize(termReason, rootNode, rootErr), nil
}

func contextTermReason(parent, runCtx context.Context) string {
	if parent.Err() != nil {
		return reasonCanceled
	}
	if runCtx.Err() != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return reasonTimeout
		}
		return reasonCanceled
	}
	return ""
}

func (s *scheduler) launch(rt *nodeRuntime, runCtx context.Context, results chan<- nodeOutcome) {
	rt.status = engine.NodeStatusRunning
	node := rt.node
	scope := s.buildScope()
	nodeRunID := rt.nodeRunID
	go func() {
		results <- s.executeNode(runCtx, node, scope, nodeRunID)
	}()
}

func (s *scheduler) executeNode(runCtx context.Context, node *definition.Node, scope map[string]any, existingNodeRunID int64) nodeOutcome {
	name := nodeLabel(node)
	exec, ok := s.opts.Registry.Get(node.Type)
	if !ok {
		now := s.nowTime()
		err := engine.NewNodeError(engine.CodeNodeExecutionFailed, fmt.Sprintf("节点类型 %s 未注册执行器", node.Type), false, nil)
		s.writeLog(existingNodeRunID, node.ID, "error", name+" 执行失败："+err.Message, map[string]any{
			"attempt":    1,
			"durationMs": 0,
			"errorCode":  err.Code,
			"nodeType":   node.Type,
		})
		return nodeOutcome{
			node:       node,
			nodeRunID:  existingNodeRunID,
			failed:     true,
			err:        err,
			attempt:    1,
			started:    false,
			startedAt:  now,
			finishedAt: now,
			durationMs: 0,
		}
	}

	timeout := time.Duration(node.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = exec.DefaultTimeout()
	}
	maxAttempts := node.Retry.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	firstStart := s.nowTime()
	var lastInput map[string]any
	var lastDuration time.Duration
	nodeRunID := existingNodeRunID

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if runCtx.Err() != nil {
			return nodeOutcome{
				node:        node,
				nodeRunID:   nodeRunID,
				interrupted: true,
				attempt:     attempt - 1,
				started:     attempt > 1,
				startedAt:   firstStart,
				duration:    lastDuration,
				input:       lastInput,
			}
		}
		attemptStart := s.nowTime()
		ev := NodeEvent{
			RunID:     s.opts.RunID,
			NodeRunID: nodeRunID,
			NodeID:    node.ID,
			NodeType:  node.Type,
			NodeName:  node.Name,
			Status:    engine.NodeStatusRunning,
			Attempt:   attempt,
			StartedAt: &firstStart,
			At:        attemptStart,
		}
		id, err := s.observer.NodeStarted(s.hookCtx, ev)
		if err != nil {
			return nodeOutcome{fatalErr: fmt.Errorf("persist node start %s: %w", node.ID, err)}
		}
		if id > 0 {
			nodeRunID = id
		}
		s.writeLog(nodeRunID, node.ID, "info", name+" 开始执行", map[string]any{
			"attempt":  attempt,
			"nodeType": node.Type,
		})

		attemptCtx, cancel := context.WithTimeout(runCtx, timeout)
		req := engine.NodeRequest{
			RunID:         s.opts.RunID,
			OwnerID:       s.opts.OwnerID,
			TriggeredBy:   s.opts.TriggeredBy,
			Mode:          s.opts.Mode,
			TriggerSource: s.opts.TriggerSource,
			Node:          *node,
			Inputs:        s.opts.Input,
			RawInput:      s.opts.RawInput,
			Scope:         scope,
			Log:           s.logFunc(nodeRunID, node.ID),
			Emit:          func(string, any) {},
		}
		res, execErr := exec.Execute(attemptCtx, req)
		timedOut := attemptCtx.Err() == context.DeadlineExceeded && runCtx.Err() == nil
		cancel()
		attemptEnd := s.nowTime()
		lastDuration = attemptEnd.Sub(attemptStart)
		if res.Input != nil {
			lastInput = res.Input
		}
		if runCtx.Err() != nil {
			return nodeOutcome{
				node:        node,
				nodeRunID:   nodeRunID,
				interrupted: true,
				attempt:     attempt,
				started:     true,
				startedAt:   firstStart,
				duration:    lastDuration,
				input:       lastInput,
			}
		}
		if timedOut {
			execErr = engine.NewNodeError(engine.CodeNodeTimeout, "节点执行超时", true, nil)
		}
		if execErr == nil {
			s.writeLog(nodeRunID, node.ID, "info", name+" 执行完成", map[string]any{
				"attempt":    attempt,
				"durationMs": lastDuration.Milliseconds(),
				"nodeType":   node.Type,
			})
			return nodeOutcome{
				node:       node,
				nodeRunID:  nodeRunID,
				success:    true,
				input:      res.Input,
				output:     res.Output,
				attempt:    attempt,
				started:    true,
				startedAt:  firstStart,
				finishedAt: attemptEnd,
				durationMs: lastDuration.Milliseconds(),
			}
		}
		nodeErr := toNodeError(execErr)
		if !nodeErr.Retryable || attempt >= maxAttempts {
			s.writeLog(nodeRunID, node.ID, "error", name+" 执行失败："+nodeErr.Message, map[string]any{
				"attempt":    attempt,
				"durationMs": lastDuration.Milliseconds(),
				"errorCode":  nodeErr.Code,
				"nodeType":   node.Type,
			})
			return nodeOutcome{
				node:       node,
				nodeRunID:  nodeRunID,
				failed:     true,
				err:        nodeErr,
				input:      lastInput,
				attempt:    attempt,
				started:    true,
				startedAt:  firstStart,
				finishedAt: attemptEnd,
				durationMs: lastDuration.Milliseconds(),
			}
		}
		delay := time.Duration(node.Retry.BackoffMs) * time.Millisecond * (1 << (attempt - 1))
		s.writeLog(nodeRunID, node.ID, "warn", name+" 执行失败，准备重试："+nodeErr.Message, map[string]any{
			"attempt":     attempt,
			"nextAttempt": attempt + 1,
			"backoffMs":   delay.Milliseconds(),
			"durationMs":  lastDuration.Milliseconds(),
			"errorCode":   nodeErr.Code,
			"nodeType":    node.Type,
		})
		if delay > 0 {
			if err := s.sleep(runCtx, delay); err != nil {
				return nodeOutcome{
					node:        node,
					nodeRunID:   nodeRunID,
					interrupted: true,
					attempt:     attempt,
					started:     true,
					startedAt:   firstStart,
					duration:    lastDuration,
					input:       lastInput,
				}
			}
		}
	}

	return nodeOutcome{
		node:       node,
		nodeRunID:  nodeRunID,
		failed:     true,
		err:        engine.NewNodeError(engine.CodeNodeExecutionFailed, "节点执行失败", false, nil),
		attempt:    maxAttempts,
		started:    true,
		startedAt:  firstStart,
		finishedAt: s.nowTime(),
		durationMs: lastDuration.Milliseconds(),
		input:      lastInput,
	}
}

func toNodeError(err error) *engine.NodeError {
	var nodeErr *engine.NodeError
	if errors.As(err, &nodeErr) {
		if nodeErr.Message == "" {
			nodeErr.Message = nodeErr.Code
		}
		return nodeErr
	}
	return engine.NewNodeError(engine.CodeNodeExecutionFailed, err.Error(), false, err)
}

func (s *scheduler) logFunc(nodeRunID int64, nodeID string) func(level, msg string, fields map[string]any) {
	return func(level, msg string, fields map[string]any) {
		s.writeLog(nodeRunID, nodeID, level, msg, fields)
	}
}

func (s *scheduler) writeLog(nodeRunID int64, nodeID, level, msg string, fields map[string]any) {
	if s.opts.Logs == nil {
		return
	}
	s.opts.Logs.WriteLog(s.hookCtx, LogEntry{
		RunID:     s.opts.RunID,
		NodeRunID: nodeRunID,
		NodeID:    nodeID,
		Level:     level,
		Message:   msg,
		Fields:    fields,
		At:        s.nowTime(),
	})
}

func nodeLabel(node *definition.Node) string {
	if node == nil {
		return ""
	}
	if node.Name != "" {
		return node.Name
	}
	return node.ID
}

func (s *scheduler) finishedEvent(rt *nodeRuntime, at time.Time) NodeEvent {
	return NodeEvent{
		RunID:        s.opts.RunID,
		NodeRunID:    rt.nodeRunID,
		NodeID:       rt.node.ID,
		NodeType:     rt.node.Type,
		NodeName:     rt.node.Name,
		Status:       rt.status,
		Attempt:      rt.attempt,
		Input:        rt.input,
		Output:       rt.output,
		ErrorCode:    rt.errorCode,
		ErrorMessage: rt.errorMessage,
		StartedAt:    rt.startedAt,
		FinishedAt:   rt.finishedAt,
		DurationMs:   rt.durationMs,
		At:           at,
	}
}

func (s *scheduler) recordSucceeded(out nodeOutcome) error {
	rt := s.rts[out.node.ID]
	rt.status = engine.NodeStatusSucceeded
	rt.nodeRunID = out.nodeRunID
	rt.attempt = out.attempt
	rt.input = out.input
	rt.output = out.output
	rt.errorCode = ""
	rt.errorMessage = ""
	started := out.startedAt
	finished := out.finishedAt
	duration := out.durationMs
	rt.startedAt = &started
	rt.finishedAt = &finished
	rt.durationMs = &duration
	if err := s.observer.NodeFinished(s.hookCtx, s.finishedEvent(rt, out.finishedAt)); err != nil {
		return fmt.Errorf("persist node finish %s: %w", out.node.ID, err)
	}
	if out.node.Type == definition.NodeTypeEnd {
		s.endOutputs[out.node.ID] = out.output
	}
	s.resolveOutgoing(out.node, engine.NodeStatusSucceeded, out.output)
	return nil
}

func (s *scheduler) recordFailed(out nodeOutcome) error {
	rt := s.rts[out.node.ID]
	rt.status = engine.NodeStatusFailed
	rt.nodeRunID = out.nodeRunID
	rt.attempt = out.attempt
	rt.input = out.input
	rt.output = nil
	if out.err != nil {
		rt.errorCode = out.err.Code
		rt.errorMessage = out.err.Message
	}
	finished := out.finishedAt
	duration := out.durationMs
	if out.started {
		started := out.startedAt
		rt.startedAt = &started
		rt.durationMs = &duration
	}
	rt.finishedAt = &finished
	if err := s.observer.NodeFinished(s.hookCtx, s.finishedEvent(rt, out.finishedAt)); err != nil {
		return fmt.Errorf("persist node finish %s: %w", out.node.ID, err)
	}
	return nil
}

func (s *scheduler) applyCanceledOutcome(out nodeOutcome) error {
	rt := s.rts[out.node.ID]
	rt.status = engine.NodeStatusCanceled
	rt.nodeRunID = out.nodeRunID
	rt.attempt = out.attempt
	rt.input = out.input
	rt.output = nil
	rt.errorCode = ""
	rt.errorMessage = ""
	finished := s.nowTime()
	rt.finishedAt = &finished
	if out.started && !out.startedAt.IsZero() {
		started := out.startedAt
		duration := out.duration.Milliseconds()
		rt.startedAt = &started
		rt.durationMs = &duration
	} else {
		rt.startedAt = nil
		rt.durationMs = nil
	}
	if err := s.observer.NodeFinished(s.hookCtx, s.finishedEvent(rt, finished)); err != nil {
		return fmt.Errorf("persist node cancel %s: %w", out.node.ID, err)
	}
	fields := map[string]any{
		"attempt":  out.attempt,
		"nodeType": out.node.Type,
	}
	if rt.durationMs != nil {
		fields["durationMs"] = *rt.durationMs
	}
	s.writeLog(rt.nodeRunID, out.node.ID, "info", nodeLabel(out.node)+" 已取消", fields)
	return nil
}

func (s *scheduler) applyOutcomeDuringTermination(out nodeOutcome) error {
	if out.fatalErr != nil {
		return out.fatalErr
	}
	if out.interrupted {
		return s.applyCanceledOutcome(out)
	}
	if out.success {
		return s.recordSucceeded(out)
	}
	if out.failed {
		return s.recordFailed(out)
	}
	return nil
}

func (s *scheduler) finalize(termReason string, rootNode *definition.Node, rootErr *engine.NodeError) Result {
	finishedAt := s.nowTime()
	durationMs := finishedAt.Sub(s.startedAt).Milliseconds()
	if durationMs < 0 {
		durationMs = 0
	}
	res := Result{
		StartedAt:  s.startedAt,
		FinishedAt: finishedAt,
		DurationMs: durationMs,
	}
	switch termReason {
	case reasonFailed:
		res.Status = engine.RunStatusFailed
		if rootErr != nil {
			res.ErrorCode = rootErr.Code
			name := ""
			if rootNode != nil {
				name = rootNode.Name
			}
			res.ErrorMessage = fmt.Sprintf("节点「%s」执行失败：%s", name, rootErr.Message)
		} else {
			res.ErrorCode = engine.CodeInternalError
			res.ErrorMessage = "运行失败"
		}
	case reasonCanceled:
		res.Status = engine.RunStatusCanceled
		res.ErrorCode = engine.CodeRunCanceled
		res.ErrorMessage = "运行已取消"
	case reasonTimeout:
		res.Status = engine.RunStatusTimedOut
		res.ErrorCode = engine.CodeRunTimeout
		res.ErrorMessage = "运行超时"
	default:
		if len(s.endOutputs) > 0 {
			ids := make([]string, 0, len(s.endOutputs))
			for id := range s.endOutputs {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			res.Status = engine.RunStatusSucceeded
			res.Output = s.endOutputs[ids[0]]
		} else {
			res.Status = engine.RunStatusFailed
			res.ErrorCode = engine.CodeNoExecutableEnd
			res.ErrorMessage = "没有任何 end 节点执行成功"
		}
	}
	return res
}
