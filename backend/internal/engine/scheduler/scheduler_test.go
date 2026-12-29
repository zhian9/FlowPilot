package scheduler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/nodes"
)

// ---- test doubles ----

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	sleeps  []time.Duration
	sleepFn func(d time.Duration)
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.sleeps = append(c.sleeps, d)
	c.now = c.now.Add(d)
	fn := c.sleepFn
	c.mu.Unlock()
	if fn != nil {
		fn(d)
	}
	return nil
}

func (c *fakeClock) sleepsCopy() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.sleeps...)
}

type fakeObserver struct {
	mu       sync.Mutex
	nextID   int64
	ids      map[string]int64
	started  []NodeEvent
	finished []NodeEvent
}

func newFakeObserver() *fakeObserver {
	return &fakeObserver{ids: make(map[string]int64)}
}

func (o *fakeObserver) NodeStarted(_ context.Context, ev NodeEvent) (int64, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.started = append(o.started, ev)
	if ev.NodeRunID == 0 {
		if id, ok := o.ids[ev.NodeID]; ok {
			return id, nil
		}
		o.nextID++
		o.ids[ev.NodeID] = o.nextID
		return o.nextID, nil
	}
	o.ids[ev.NodeID] = ev.NodeRunID
	return ev.NodeRunID, nil
}

func (o *fakeObserver) NodeFinished(_ context.Context, ev NodeEvent) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.finished = append(o.finished, ev)
	return nil
}

func (o *fakeObserver) finishedFor(nodeID string) []NodeEvent {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []NodeEvent
	for _, ev := range o.finished {
		if ev.NodeID == nodeID {
			out = append(out, ev)
		}
	}
	return out
}

func (o *fakeObserver) startedFor(nodeID string) []NodeEvent {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []NodeEvent
	for _, ev := range o.started {
		if ev.NodeID == nodeID {
			out = append(out, ev)
		}
	}
	return out
}

type logCollector struct {
	mu      sync.Mutex
	entries []LogEntry
}

func (l *logCollector) WriteLog(_ context.Context, entry LogEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, entry)
}

func (l *logCollector) snapshot() []LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]LogEntry(nil), l.entries...)
}

type fakeExecutor struct {
	nodeType string
	timeout  time.Duration
	fn       func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error)
	calls    atomic.Int64
}

func (f *fakeExecutor) Type() string { return f.nodeType }
func (f *fakeExecutor) DefaultTimeout() time.Duration {
	if f.timeout > 0 {
		return f.timeout
	}
	return 5 * time.Second
}
func (f *fakeExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return nil
}
func (f *fakeExecutor) Execute(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	f.calls.Add(1)
	return f.fn(ctx, req)
}

func testRegistry(t *testing.T, execs ...engine.Executor) *engine.Registry {
	t.Helper()
	r := engine.NewRegistry()
	r.MustRegister(nodes.NewStart())
	r.MustRegister(nodes.NewEnd())
	r.MustRegister(nodes.NewCondition())
	for _, e := range execs {
		if err := r.Register(e); err != nil {
			t.Fatalf("register: %v", err)
		}
	}
	return r
}

// ---- definition builders ----

func dStart(id string) definition.Node {
	return definition.Node{
		ID: id, Type: definition.NodeTypeStart, Name: id, TimeoutMs: 5000,
		Retry:  definition.Retry{MaxAttempts: 1, BackoffMs: 500},
		Config: &definition.StartConfig{Inputs: []definition.StartInput{{Name: "q", Type: definition.InputTypeString}}},
	}
}

func dEnd(id string, outputs ...definition.EndOutput) definition.Node {
	return definition.Node{
		ID: id, Type: definition.NodeTypeEnd, Name: id, TimeoutMs: 5000,
		Retry:  definition.Retry{MaxAttempts: 1, BackoffMs: 500},
		Config: &definition.EndConfig{Outputs: outputs},
	}
}

func dCond(id string, expr string) definition.Node {
	return definition.Node{
		ID: id, Type: definition.NodeTypeCondition, Name: id, TimeoutMs: 5000,
		Retry:  definition.Retry{MaxAttempts: 1, BackoffMs: 500},
		Config: &definition.ConditionConfig{Expression: []byte(expr)},
	}
}

func dNode(id, typ string, cfg definition.NodeConfig, timeoutMs int, retry definition.Retry) definition.Node {
	return definition.Node{ID: id, Type: typ, Name: id, TimeoutMs: timeoutMs, Retry: retry, Config: cfg}
}

func dEdge(id, src, sh, tgt string) definition.Edge {
	return definition.Edge{ID: id, Source: src, SourceHandle: sh, Target: tgt, TargetHandle: "in"}
}

func def(nodes []definition.Node, edges ...definition.Edge) *definition.Definition {
	return &definition.Definition{SchemaVersion: 1, Nodes: nodes, Edges: edges}
}

func retry1() definition.Retry { return definition.Retry{MaxAttempts: 1, BackoffMs: 500} }

func baseOpts(reg *engine.Registry, obs Observer, clock *fakeClock, d *definition.Definition) Options {
	opts := Options{
		RunID:         42,
		Mode:          "debug",
		TriggerSource: "web_debug",
		Definition:    d,
		Input:         map[string]any{"q": "hello"},
		RawInput:      map[string]any{"q": "hello"},
		Registry:      reg,
		Observer:      obs,
		Parallelism:   4,
		StartedAt:     time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC),
	}
	if clock != nil {
		opts.Now = clock.Now
		opts.Sleep = clock.Sleep
	}
	return opts
}

func constExecutor(typ string, output map[string]any) *fakeExecutor {
	return &fakeExecutor{nodeType: typ, fn: func(context.Context, engine.NodeRequest) (engine.NodeResult, error) {
		return engine.NodeResult{Input: map[string]any{"arg": "x"}, Output: output}, nil
	}}
}

// ---- tests ----

func TestSchedulerLinearChain(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t,
		constExecutor(definition.NodeTypeLLM, map[string]any{"text": "L"}),
		constExecutor(definition.NodeTypeHTTP, map[string]any{"body": "H"}),
	)
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("llm_1", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "answer", Value: "{{ llm_1.text }}-{{ http_1.body }}"}),
		},
		dEdge("e1", "start_1", "out", "llm_1"),
		dEdge("e2", "llm_1", "out", "http_1"),
		dEdge("e3", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	clock := newFakeClock()
	res, err := Run(context.Background(), baseOpts(reg, obs, clock, d))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded || res.ErrorCode != "" || res.ErrorMessage != "" {
		t.Fatalf("Result = %+v", res)
	}
	if res.Output["answer"] != "L-H" {
		t.Errorf("Output = %v, want answer=L-H", res.Output)
	}
	if res.DurationMs != 0 {
		t.Errorf("DurationMs = %d, want 0 with fake clock", res.DurationMs)
	}
	for _, id := range []string{"start_1", "llm_1", "http_1", "end_1"} {
		fin := obs.finishedFor(id)
		if len(fin) != 1 || fin[0].Status != engine.NodeStatusSucceeded {
			t.Errorf("finished[%s] = %+v, want one succeeded", id, fin)
		}
		if fin[0].NodeRunID == 0 {
			t.Errorf("finished[%s].NodeRunID = 0", id)
		}
		if fin[0].Attempt != 1 {
			t.Errorf("finished[%s].Attempt = %d, want 1", id, fin[0].Attempt)
		}
	}
	// End node input and output are the evaluated outputs object.
	endFin := obs.finishedFor("end_1")[0]
	if endFin.Input["answer"] != "L-H" || endFin.Output["answer"] != "L-H" {
		t.Errorf("end input/output = %v / %v", endFin.Input, endFin.Output)
	}
	// Start node records raw input and normalized output.
	startFin := obs.finishedFor("start_1")[0]
	if startFin.Input["q"] != "hello" || startFin.Output["q"] != "hello" {
		t.Errorf("start input/output = %v / %v", startFin.Input, startFin.Output)
	}
}

func TestSchedulerDiamondParallel(t *testing.T) {
	t.Parallel()
	aStarted := make(chan struct{})
	bStarted := make(chan struct{})
	reg := testRegistry(t,
		&fakeExecutor{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			close(aStarted)
			select {
			case <-bStarted:
			case <-time.After(2 * time.Second):
				return engine.NodeResult{}, errors.New("b did not start concurrently")
			}
			return engine.NodeResult{Output: map[string]any{"text": "A"}}, nil
		}},
		&fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			close(bStarted)
			<-aStarted
			return engine.NodeResult{Output: map[string]any{"body": "B"}}, nil
		}},
		constExecutor(definition.NodeTypeKnowledge, map[string]any{"context": "M"}),
	)
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("a", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dNode("b", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dNode("m", definition.NodeTypeKnowledge, &definition.KnowledgeConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "answer", Value: "{{ m.context }}"}),
		},
		dEdge("e1", "start_1", "out", "a"),
		dEdge("e2", "start_1", "out", "b"),
		dEdge("e3", "a", "out", "m"),
		dEdge("e4", "b", "out", "m"),
		dEdge("e5", "m", "out", "end_1"),
	)
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Parallelism = 2
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded || res.Output["answer"] != "M" {
		t.Fatalf("Result = %+v", res)
	}
	for _, id := range []string{"a", "b", "m", "end_1"} {
		fin := obs.finishedFor(id)
		if len(fin) != 1 || fin[0].Status != engine.NodeStatusSucceeded {
			t.Errorf("finished[%s] = %+v", id, fin)
		}
	}
}

func TestSchedulerParallelismLimit(t *testing.T) {
	t.Parallel()
	var active, maxActive atomic.Int64
	var wg sync.WaitGroup
	wg.Add(3)
	release := make(chan struct{})
	mk := func(typ string) *fakeExecutor {
		return &fakeExecutor{nodeType: typ, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			cur := active.Add(1)
			for {
				old := maxActive.Load()
				if cur <= old || maxActive.CompareAndSwap(old, cur) {
					break
				}
			}
			<-release
			active.Add(-1)
			wg.Done()
			return engine.NodeResult{Output: map[string]any{}}, nil
		}}
	}
	reg := testRegistry(t,
		mk(definition.NodeTypeLLM),
		mk(definition.NodeTypeHTTP),
		mk(definition.NodeTypeKnowledge),
	)
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("n1", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dNode("n2", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dNode("n3", definition.NodeTypeKnowledge, &definition.KnowledgeConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "n1"),
		dEdge("e2", "start_1", "out", "n2"),
		dEdge("e3", "start_1", "out", "n3"),
		dEdge("e4", "n1", "out", "end_1"),
		dEdge("e5", "n2", "out", "end_1"),
		dEdge("e6", "n3", "out", "end_1"),
	)
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Parallelism = 2
	done := make(chan struct{})
	var res Result
	var runErr error
	go func() {
		res, runErr = Run(context.Background(), opts)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for active.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	close(release)
	<-done
	if runErr != nil || res.Status != engine.RunStatusSucceeded {
		t.Fatalf("Run() = %+v, %v", res, runErr)
	}
	if maxActive.Load() > 2 {
		t.Errorf("max concurrent nodes = %d, want <= 2", maxActive.Load())
	}
	if maxActive.Load() < 2 {
		t.Errorf("max concurrent nodes = %d, want 2 (parallel execution)", maxActive.Load())
	}
}

func condExpr(op, left, right string) string {
	return fmt.Sprintf(`{"type":"group","logic":"and","conditions":[{"type":"condition","operator":%q,"left":%q,"right":%q}]}`, op, left, right)
}

func TestSchedulerConditionBranches(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t,
		constExecutor(definition.NodeTypeHTTP, map[string]any{"body": "T"}),
		constExecutor(definition.NodeTypeLLM, map[string]any{"text": "F"}),
	)
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dCond("cond_1", condExpr("eq", "{{ start_1.q }}", "yes")),
			dNode("http_t", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_t", definition.EndOutput{Name: "r", Value: "{{ start_1.q }}-t"}),
			dNode("llm_f", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dEnd("end_f", definition.EndOutput{Name: "r", Value: "{{ start_1.q }}-f"}),
		},
		dEdge("e1", "start_1", "out", "cond_1"),
		dEdge("e2", "cond_1", "true", "http_t"),
		dEdge("e3", "http_t", "out", "end_t"),
		dEdge("e4", "cond_1", "false", "llm_f"),
		dEdge("e5", "llm_f", "out", "end_f"),
	)

	tests := []struct {
		name       string
		input      string
		wantOutput string
		wantTaken  string
		wantSkip   []string
	}{
		{name: "true branch", input: "yes", wantOutput: "yes-t", wantTaken: "http_t", wantSkip: []string{"llm_f", "end_f"}},
		{name: "false branch", input: "no", wantOutput: "no-f", wantTaken: "llm_f", wantSkip: []string{"http_t", "end_t"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			obs := newFakeObserver()
			logs := &logCollector{}
			opts := baseOpts(reg, obs, newFakeClock(), d)
			opts.Input = map[string]any{"q": tt.input}
			opts.RawInput = map[string]any{"q": tt.input}
			opts.Logs = logs
			res, err := Run(context.Background(), opts)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if res.Status != engine.RunStatusSucceeded {
				t.Fatalf("Result = %+v", res)
			}
			if res.Output["r"] != tt.wantOutput {
				t.Errorf("Output = %v, want r=%s", res.Output, tt.wantOutput)
			}
			condFin := obs.finishedFor("cond_1")[0]
			if condFin.Output["result"] != (tt.input == "yes") {
				t.Errorf("condition output = %v", condFin.Output)
			}
			if condFin.Input["expression"] == nil {
				t.Error("condition input.expression is nil")
			}
			if fin := obs.finishedFor(tt.wantTaken); len(fin) != 1 || fin[0].Status != engine.NodeStatusSucceeded {
				t.Errorf("taken %s finished = %+v", tt.wantTaken, fin)
			}
			for _, id := range tt.wantSkip {
				fin := obs.finishedFor(id)
				if len(fin) != 1 || fin[0].Status != engine.NodeStatusSkipped {
					t.Errorf("skipped %s finished = %+v", id, fin)
				}
				if fin[0].Attempt != 0 || fin[0].StartedAt != nil || fin[0].FinishedAt != nil || fin[0].Input != nil || fin[0].Output != nil {
					t.Errorf("skipped %s state = %+v, want attempt 0 and nil fields", id, fin[0])
				}
			}
			if len(obs.startedFor("llm_f")) != 0 && tt.input == "yes" {
				t.Error("skipped llm_f was started")
			}
			skipLogged := make(map[string]bool)
			for _, e := range logs.snapshot() {
				if strings.HasSuffix(e.Message, " 被跳过（分支未命中）") {
					skipLogged[e.NodeID] = true
					if e.Level != "info" || e.RunID != 42 || e.Fields["nodeType"] == "" {
						t.Errorf("skip log = %+v", e)
					}
				}
			}
			for _, id := range tt.wantSkip {
				if !skipLogged[id] {
					t.Errorf("missing skip log for %s in %+v", id, logs.snapshot())
				}
			}
		})
	}
}

func TestSchedulerNestedCondition(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t, constExecutor(definition.NodeTypeHTTP, map[string]any{"body": "x"}))
	outer := condExpr("contains", "{{ start_1.q }}", "go")
	inner := condExpr("eq", "{{ start_1.q }}", "go-a")
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dCond("outer", outer),
			dCond("inner", inner),
			dNode("http_a", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_a", definition.EndOutput{Name: "r", Value: "a"}),
			dEnd("end_inner_false", definition.EndOutput{Name: "r", Value: "inner-false"}),
			dEnd("end_outer_false", definition.EndOutput{Name: "r", Value: "outer-false"}),
		},
		dEdge("e1", "start_1", "out", "outer"),
		dEdge("e2", "outer", "true", "inner"),
		dEdge("e3", "inner", "true", "http_a"),
		dEdge("e4", "http_a", "out", "end_a"),
		dEdge("e5", "inner", "false", "end_inner_false"),
		dEdge("e6", "outer", "false", "end_outer_false"),
	)
	tests := []struct {
		q        string
		wantOut  string
		wantSkip []string
	}{
		{q: "go-a", wantOut: "a", wantSkip: []string{"end_inner_false", "end_outer_false"}},
		{q: "go-b", wantOut: "inner-false", wantSkip: []string{"http_a", "end_a", "end_outer_false"}},
		{q: "stop", wantOut: "outer-false", wantSkip: []string{"inner", "http_a", "end_a", "end_inner_false"}},
	}
	for _, tt := range tests {
		t.Run(tt.q, func(t *testing.T) {
			t.Parallel()
			obs := newFakeObserver()
			opts := baseOpts(reg, obs, newFakeClock(), d)
			opts.Input = map[string]any{"q": tt.q}
			opts.RawInput = map[string]any{"q": tt.q}
			res, err := Run(context.Background(), opts)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if res.Status != engine.RunStatusSucceeded || res.Output["r"] != tt.wantOut {
				t.Fatalf("Result = %+v, want output %q", res, tt.wantOut)
			}
			for _, id := range tt.wantSkip {
				fin := obs.finishedFor(id)
				if len(fin) != 1 || fin[0].Status != engine.NodeStatusSkipped {
					t.Errorf("skipped %s = %+v", id, fin)
				}
			}
		})
	}
}

func TestSchedulerMultipleEndsPickLexicographicallySmallest(t *testing.T) {
	t.Parallel()
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var once sync.Once
	reg := testRegistry(t,
		&fakeExecutor{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			// Ensure end_2 finishes before end_1.
			once.Do(func() { close(firstStarted) })
			<-releaseFirst
			return engine.NodeResult{Output: map[string]any{"v": "from_llm"}}, nil
		}},
		&fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			<-firstStarted
			close(releaseFirst)
			return engine.NodeResult{Output: map[string]any{"v": "from_http"}}, nil
		}},
	)
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("slow", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dNode("fast", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_a", definition.EndOutput{Name: "which", Value: "A"}),
			dEnd("end_b", definition.EndOutput{Name: "which", Value: "B"}),
		},
		dEdge("e1", "start_1", "out", "slow"),
		dEdge("e2", "start_1", "out", "fast"),
		dEdge("e3", "slow", "out", "end_a"),
		dEdge("e4", "fast", "out", "end_b"),
	)
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Parallelism = 2
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded {
		t.Fatalf("Result = %+v", res)
	}
	if res.Output["which"] != "A" {
		t.Errorf("Output = %v, want output from end_a (smallest ID)", res.Output)
	}
	for _, id := range []string{"end_a", "end_b"} {
		if fin := obs.finishedFor(id); len(fin) != 1 || fin[0].Status != engine.NodeStatusSucceeded {
			t.Errorf("%s finished = %+v", id, fin)
		}
	}
}

func TestSchedulerFailureFastTermination(t *testing.T) {
	t.Parallel()
	slowStarted := make(chan struct{})
	var slowCanceled atomic.Bool
	reg := testRegistry(t,
		&fakeExecutor{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			close(slowStarted)
			<-ctx.Done()
			slowCanceled.Store(true)
			return engine.NodeResult{}, ctx.Err()
		}},
		&fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			<-slowStarted
			return engine.NodeResult{}, engine.NewNodeError(engine.CodeHTTPRequestFailed, "boom", false, nil)
		}},
		&fakeExecutor{nodeType: definition.NodeTypeKnowledge, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			t.Error("downstream node must not execute after failure")
			return engine.NodeResult{}, nil
		}},
	)
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("slow", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dNode("bad", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dNode("unstarted", definition.NodeTypeKnowledge, &definition.KnowledgeConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "slow"),
		dEdge("e2", "start_1", "out", "bad"),
		dEdge("e3", "bad", "out", "unstarted"),
		dEdge("e4", "unstarted", "out", "end_1"),
	)
	obs := newFakeObserver()
	logs := &logCollector{}
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Parallelism = 2
	opts.Logs = logs
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeHTTPRequestFailed {
		t.Fatalf("Result = %+v", res)
	}
	if res.ErrorMessage != "节点「bad」执行失败：boom" {
		t.Errorf("ErrorMessage = %q", res.ErrorMessage)
	}
	if !slowCanceled.Load() {
		t.Error("in-flight node context was not canceled")
	}
	fin := obs.finishedFor("slow")
	if len(fin) != 1 || fin[0].Status != engine.NodeStatusCanceled {
		t.Errorf("slow finished = %+v, want canceled", fin)
	}
	if fin[0].NodeRunID == 0 || fin[0].Attempt != 1 {
		t.Errorf("slow state = %+v", fin[0])
	}
	badFin := obs.finishedFor("bad")
	if len(badFin) != 1 || badFin[0].Status != engine.NodeStatusFailed || badFin[0].ErrorCode != engine.CodeHTTPRequestFailed || badFin[0].ErrorMessage != "boom" {
		t.Errorf("bad finished = %+v", badFin)
	}
	if fin := obs.finishedFor("unstarted"); len(fin) != 0 {
		t.Errorf("unstarted node finished events = %+v, want none (stays pending)", fin)
	}
	if fin := obs.finishedFor("end_1"); len(fin) != 0 {
		t.Errorf("end_1 finished events = %+v, want none", fin)
	}
	var badErrLog, slowCancelLog *LogEntry
	for _, e := range logs.snapshot() {
		if e.NodeID == "bad" && e.Message == "bad 执行失败：boom" {
			cp := e
			badErrLog = &cp
		}
		if e.NodeID == "slow" && e.Message == "slow 已取消" {
			cp := e
			slowCancelLog = &cp
		}
	}
	if badErrLog == nil || badErrLog.Level != "error" || badErrLog.Fields["errorCode"] != engine.CodeHTTPRequestFailed ||
		badErrLog.NodeRunID == 0 || badErrLog.NodeRunID != badFin[0].NodeRunID {
		t.Errorf("bad failure log = %+v", badErrLog)
	}
	if slowCancelLog == nil || slowCancelLog.Level != "info" || slowCancelLog.NodeRunID == 0 ||
		slowCancelLog.NodeRunID != fin[0].NodeRunID || slowCancelLog.Fields["durationMs"] == nil {
		t.Errorf("slow cancel log = %+v", slowCancelLog)
	}
}

func TestSchedulerRetryThenSuccess(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int64
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		n := attempts.Add(1)
		if n < 3 {
			return engine.NodeResult{Input: map[string]any{"attempt": n}}, engine.NewNodeError(engine.CodeHTTPRequestFailed, "temporary", true, nil)
		}
		return engine.NodeResult{Input: map[string]any{"attempt": n}, Output: map[string]any{"body": "ok"}}, nil
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, definition.Retry{MaxAttempts: 3, BackoffMs: 100}),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "{{ http_1.body }}"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	clock := newFakeClock()
	logs := &logCollector{}
	opts := baseOpts(reg, obs, clock, d)
	opts.Logs = logs
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded || res.Output["r"] != "ok" {
		t.Fatalf("Result = %+v", res)
	}
	if got := attempts.Load(); got != 3 {
		t.Errorf("attempts = %d, want 3", got)
	}
	sleeps := clock.sleepsCopy()
	if len(sleeps) != 2 || sleeps[0] != 100*time.Millisecond || sleeps[1] != 200*time.Millisecond {
		t.Errorf("backoff sleeps = %v, want [100ms 200ms]", sleeps)
	}
	starts := obs.startedFor("http_1")
	if len(starts) != 3 {
		t.Fatalf("node.started events = %d, want 3", len(starts))
	}
	for i, st := range starts {
		if st.Attempt != i+1 {
			t.Errorf("start[%d].Attempt = %d, want %d", i, st.Attempt, i+1)
		}
		if i > 0 && (st.NodeRunID == 0 || st.NodeRunID != starts[1].NodeRunID) {
			t.Errorf("start[%d].NodeRunID = %d, want %d", i, st.NodeRunID, starts[1].NodeRunID)
		}
	}
	fin := obs.finishedFor("http_1")
	if len(fin) != 1 {
		t.Fatalf("finished events = %d, want 1", len(fin))
	}
	if fin[0].Status != engine.NodeStatusSucceeded || fin[0].Attempt != 3 || fin[0].ErrorCode != "" {
		t.Errorf("finished = %+v", fin[0])
	}
	if fin[0].Input["attempt"] != int64(3) {
		t.Errorf("finished input = %v, want last attempt input", fin[0].Input)
	}
	if fin[0].StartedAt == nil || fin[0].FinishedAt == nil || fin[0].DurationMs == nil {
		t.Errorf("finished times = %+v", fin[0])
	}
	var startLogs, retryLogs []LogEntry
	var finishLog *LogEntry
	for _, e := range logs.snapshot() {
		if e.NodeID != "http_1" {
			continue
		}
		if e.RunID != 42 || e.NodeRunID == 0 || e.NodeRunID != fin[0].NodeRunID {
			t.Errorf("http_1 lifecycle log = %+v, want runID 42 nodeRunID %d", e, fin[0].NodeRunID)
		}
		switch {
		case e.Message == "http_1 开始执行":
			startLogs = append(startLogs, e)
		case strings.HasPrefix(e.Message, "http_1 执行失败，准备重试"):
			retryLogs = append(retryLogs, e)
		case e.Message == "http_1 执行完成":
			cp := e
			finishLog = &cp
		}
	}
	if len(startLogs) != 3 {
		t.Fatalf("http_1 start logs = %+v, want 3", startLogs)
	}
	for i, e := range startLogs {
		if e.Level != "info" || e.Fields["attempt"] != i+1 || e.Fields["nodeType"] != definition.NodeTypeHTTP {
			t.Errorf("start log[%d] = %+v", i, e)
		}
	}
	if len(retryLogs) != 2 {
		t.Fatalf("http_1 retry logs = %+v, want 2", retryLogs)
	}
	for i, e := range retryLogs {
		if e.Level != "warn" || e.Fields["attempt"] != i+1 || e.Fields["nextAttempt"] != i+2 ||
			e.Fields["errorCode"] != engine.CodeHTTPRequestFailed {
			t.Errorf("retry log[%d] = %+v", i, e)
		}
	}
	if finishLog == nil || finishLog.Level != "info" || finishLog.Fields["attempt"] != 3 || finishLog.Fields["durationMs"] == nil {
		t.Errorf("finish log = %+v", finishLog)
	}
}

func TestSchedulerRetryExhaustedAndNonRetryable(t *testing.T) {
	t.Parallel()
	t.Run("retry exhausted", func(t *testing.T) {
		t.Parallel()
		var attempts atomic.Int64
		reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			n := attempts.Add(1)
			return engine.NodeResult{Input: map[string]any{"attempt": n}}, engine.NewNodeError(engine.CodeHTTPRequestFailed, fmt.Sprintf("fail-%d", n), true, nil)
		}})
		d := def(
			[]definition.Node{
				dStart("start_1"),
				dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, definition.Retry{MaxAttempts: 3, BackoffMs: 100}),
				dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
			},
			dEdge("e1", "start_1", "out", "http_1"),
			dEdge("e2", "http_1", "out", "end_1"),
		)
		obs := newFakeObserver()
		clock := newFakeClock()
		res, err := Run(context.Background(), baseOpts(reg, obs, clock, d))
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeHTTPRequestFailed {
			t.Fatalf("Result = %+v", res)
		}
		if res.ErrorMessage != "节点「http_1」执行失败：fail-3" {
			t.Errorf("ErrorMessage = %q", res.ErrorMessage)
		}
		if attempts.Load() != 3 {
			t.Errorf("attempts = %d, want 3", attempts.Load())
		}
		sleeps := clock.sleepsCopy()
		if len(sleeps) != 2 || sleeps[0] != 100*time.Millisecond || sleeps[1] != 200*time.Millisecond {
			t.Errorf("sleeps = %v", sleeps)
		}
		fin := obs.finishedFor("http_1")[0]
		if fin.Status != engine.NodeStatusFailed || fin.Attempt != 3 || fin.ErrorCode != engine.CodeHTTPRequestFailed || fin.ErrorMessage != "fail-3" {
			t.Errorf("finished = %+v", fin)
		}
		if fin.Input["attempt"] != int64(3) {
			t.Errorf("input = %v, want last attempt", fin.Input)
		}
	})

	t.Run("non retryable stops after first attempt", func(t *testing.T) {
		t.Parallel()
		var attempts atomic.Int64
		reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			attempts.Add(1)
			return engine.NodeResult{}, engine.NewNodeError(engine.CodeLLMCallFailed, "bad key", false, nil)
		}})
		d := def(
			[]definition.Node{
				dStart("start_1"),
				dNode("llm_1", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, definition.Retry{MaxAttempts: 3, BackoffMs: 100}),
				dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
			},
			dEdge("e1", "start_1", "out", "llm_1"),
			dEdge("e2", "llm_1", "out", "end_1"),
		)
		obs := newFakeObserver()
		clock := newFakeClock()
		res, err := Run(context.Background(), baseOpts(reg, obs, clock, d))
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeLLMCallFailed {
			t.Fatalf("Result = %+v", res)
		}
		if attempts.Load() != 1 || len(clock.sleepsCopy()) != 0 {
			t.Errorf("attempts=%d sleeps=%v, want 1 and no sleeps", attempts.Load(), clock.sleepsCopy())
		}
		if fin := obs.finishedFor("llm_1")[0]; fin.Attempt != 1 {
			t.Errorf("attempt = %d, want 1", fin.Attempt)
		}
	})

	t.Run("plain error is wrapped as non retryable execution failed", func(t *testing.T) {
		t.Parallel()
		reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			return engine.NodeResult{}, errors.New("kaboom")
		}})
		d := def(
			[]definition.Node{
				dStart("start_1"),
				dNode("llm_1", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, definition.Retry{MaxAttempts: 3, BackoffMs: 100}),
				dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
			},
			dEdge("e1", "start_1", "out", "llm_1"),
			dEdge("e2", "llm_1", "out", "end_1"),
		)
		obs := newFakeObserver()
		res, err := Run(context.Background(), baseOpts(reg, obs, newFakeClock(), d))
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeNodeExecutionFailed {
			t.Fatalf("Result = %+v", res)
		}
	})
}

func TestSchedulerNodeTimeout(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		<-ctx.Done()
		return engine.NodeResult{}, ctx.Err()
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 20, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	res, err := Run(context.Background(), baseOpts(reg, obs, newFakeClock(), d))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeNodeTimeout {
		t.Fatalf("Result = %+v, want failed NODE_TIMEOUT", res)
	}
	if res.ErrorMessage != "节点「http_1」执行失败：节点执行超时" {
		t.Errorf("ErrorMessage = %q", res.ErrorMessage)
	}
	fin := obs.finishedFor("http_1")[0]
	if fin.Status != engine.NodeStatusFailed || fin.ErrorCode != engine.CodeNodeTimeout || fin.Attempt != 1 {
		t.Errorf("finished = %+v", fin)
	}
}

func TestSchedulerNodeTimeoutRetries(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int64
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		attempts.Add(1)
		<-ctx.Done()
		return engine.NodeResult{}, ctx.Err()
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 20, definition.Retry{MaxAttempts: 2, BackoffMs: 100}),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	clock := newFakeClock()
	res, err := Run(context.Background(), baseOpts(reg, obs, clock, d))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeNodeTimeout {
		t.Fatalf("Result = %+v", res)
	}
	if attempts.Load() != 2 {
		t.Errorf("attempts = %d, want 2", attempts.Load())
	}
	if sleeps := clock.sleepsCopy(); len(sleeps) != 1 || sleeps[0] != 100*time.Millisecond {
		t.Errorf("sleeps = %v, want [100ms]", sleeps)
	}
	fin := obs.finishedFor("http_1")[0]
	if fin.Attempt != 2 || fin.ErrorCode != engine.CodeNodeTimeout {
		t.Errorf("finished = %+v", fin)
	}
}

func TestSchedulerRunTimeout(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		<-ctx.Done()
		return engine.NodeResult{}, ctx.Err()
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.RunTimeout = 30 * time.Millisecond
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusTimedOut || res.ErrorCode != engine.CodeRunTimeout {
		t.Fatalf("Result = %+v, want timed_out RUN_TIMEOUT", res)
	}
	fin := obs.finishedFor("http_1")
	if len(fin) != 1 || fin[0].Status != engine.NodeStatusCanceled {
		t.Errorf("in-flight node = %+v, want canceled", fin)
	}
}

func TestSchedulerParentCancel(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		close(started)
		<-ctx.Done()
		return engine.NodeResult{}, ctx.Err()
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	logs := &logCollector{}
	ctx, cancel := context.WithCancel(context.Background())
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Logs = logs
	done := make(chan struct{})
	var res Result
	var runErr error
	go func() {
		res, runErr = Run(ctx, opts)
		close(done)
	}()
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
	if runErr != nil {
		t.Fatalf("Run() error = %v", runErr)
	}
	if res.Status != engine.RunStatusCanceled || res.ErrorCode != engine.CodeRunCanceled {
		t.Fatalf("Result = %+v, want canceled RUN_CANCELED", res)
	}
	fin := obs.finishedFor("http_1")
	if len(fin) != 1 || fin[0].Status != engine.NodeStatusCanceled {
		t.Errorf("in-flight node = %+v, want canceled", fin)
	}
	cancelLogged := false
	for _, e := range logs.snapshot() {
		if e.NodeID == "http_1" && e.Message == "http_1 已取消" && e.Level == "info" && e.NodeRunID == fin[0].NodeRunID {
			cancelLogged = true
		}
	}
	if !cancelLogged {
		t.Errorf("missing cancel log in %+v", logs.snapshot())
	}
}

func TestSchedulerCancelCheckFallback(t *testing.T) {
	t.Parallel()
	var cancelFlag atomic.Bool
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		cancelFlag.Store(true) // cancellation requested while the node ran
		return engine.NodeResult{Output: map[string]any{"body": "ok"}}, nil
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.CancelCheck = func(context.Context) (bool, error) { return cancelFlag.Load(), nil }
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusCanceled || res.ErrorCode != engine.CodeRunCanceled {
		t.Fatalf("Result = %+v, want canceled", res)
	}
	if fin := obs.finishedFor("http_1"); len(fin) != 1 || fin[0].Status != engine.NodeStatusSucceeded {
		t.Errorf("completed node should stay succeeded: %+v", fin)
	}
	if fin := obs.finishedFor("end_1"); len(fin) != 0 {
		t.Errorf("end_1 should remain pending: %+v", fin)
	}
}

func TestSchedulerCancelCheckError(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)
	d := def([]definition.Node{dStart("start_1"), dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"})},
		dEdge("e1", "start_1", "out", "end_1"))
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.CancelCheck = func(context.Context) (bool, error) { return false, errors.New("db down") }
	if _, err := Run(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("Run() error = %v, want cancel check error", err)
	}
}

func TestSchedulerNoExecutableEnd(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t, constExecutor(definition.NodeTypeHTTP, map[string]any{"body": "x"}))
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dCond("cond_1", condExpr("eq", "{{ start_1.q }}", "never")),
			dEnd("end_true", definition.EndOutput{Name: "r", Value: "true"}),
			dNode("http_false", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
		},
		dEdge("e1", "start_1", "out", "cond_1"),
		dEdge("e2", "cond_1", "true", "end_true"),
		dEdge("e3", "cond_1", "false", "http_false"),
	)
	obs := newFakeObserver()
	res, err := Run(context.Background(), baseOpts(reg, obs, newFakeClock(), d))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeNoExecutableEnd {
		t.Fatalf("Result = %+v, want failed NO_EXECUTABLE_END", res)
	}
	if fin := obs.finishedFor("end_true"); len(fin) != 1 || fin[0].Status != engine.NodeStatusSkipped {
		t.Errorf("end_true = %+v, want skipped", fin)
	}
	if fin := obs.finishedFor("http_false"); len(fin) != 1 || fin[0].Status != engine.NodeStatusSucceeded {
		t.Errorf("http_false = %+v, want succeeded", fin)
	}
}

func TestSchedulerUnregisteredExecutor(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t) // no llm executor
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("llm_1", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "llm_1"),
		dEdge("e2", "llm_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	logs := &logCollector{}
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Logs = logs
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusFailed || res.ErrorCode != engine.CodeNodeExecutionFailed {
		t.Fatalf("Result = %+v", res)
	}
	fin := obs.finishedFor("llm_1")
	if len(fin) != 1 || fin[0].Status != engine.NodeStatusFailed || fin[0].Attempt != 1 {
		t.Errorf("llm_1 = %+v", fin)
	}
	var failureLog *LogEntry
	for _, e := range logs.snapshot() {
		if e.NodeID == "llm_1" && strings.HasPrefix(e.Message, "llm_1 执行失败") {
			cp := e
			failureLog = &cp
		}
	}
	if failureLog == nil || failureLog.Level != "error" ||
		failureLog.Message != "llm_1 执行失败：节点类型 llm 未注册执行器" ||
		failureLog.Fields["errorCode"] != engine.CodeNodeExecutionFailed {
		t.Errorf("unregistered executor log = %+v", failureLog)
	}
}

func TestSchedulerRecoverySkipsSucceededNodes(t *testing.T) {
	t.Parallel()
	var aCalls, bCalls atomic.Int64
	reg := testRegistry(t,
		&fakeExecutor{nodeType: definition.NodeTypeLLM, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			aCalls.Add(1)
			return engine.NodeResult{Output: map[string]any{"text": "A2"}}, nil
		}},
		&fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
			bCalls.Add(1)
			if req.Scope["a"] == nil {
				t.Errorf("scope missing recovered node output: %v", req.Scope)
			}
			return engine.NodeResult{Output: map[string]any{"body": "B"}, Input: map[string]any{"recovered": true}}, nil
		}},
	)
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("a", definition.NodeTypeLLM, &definition.LLMConfig{}, 5000, retry1()),
			dNode("b", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "{{ a.text }}-{{ b.body }}"}),
		},
		dEdge("e1", "start_1", "out", "a"),
		dEdge("e2", "a", "out", "b"),
		dEdge("e3", "b", "out", "end_1"),
	)
	startAt := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	finishAt := startAt.Add(time.Second)
	dur := int64(1000)
	existing := map[string]*NodeState{
		"start_1": {
			NodeRunID: 1, NodeID: "start_1", Status: engine.NodeStatusSucceeded, Attempt: 1,
			Input: map[string]any{"q": "hi"}, Output: map[string]any{"q": "hi"},
			StartedAt: &startAt, FinishedAt: &finishAt, DurationMs: &dur,
		},
		"a": {
			NodeRunID: 2, NodeID: "a", Status: engine.NodeStatusSucceeded, Attempt: 1,
			Input: map[string]any{"arg": "x"}, Output: map[string]any{"text": "A"},
			StartedAt: &startAt, FinishedAt: &finishAt, DurationMs: &dur,
		},
		"b": {NodeRunID: 3, NodeID: "b", Status: engine.NodeStatusRunning, Attempt: 2},
	}
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Existing = existing
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded || res.Output["r"] != "A-B" {
		t.Fatalf("Result = %+v", res)
	}
	if aCalls.Load() != 0 {
		t.Errorf("succeeded node a executed %d times, want 0", aCalls.Load())
	}
	if bCalls.Load() != 1 {
		t.Errorf("b executed %d times, want 1", bCalls.Load())
	}
	if len(obs.startedFor("start_1")) != 0 || len(obs.startedFor("a")) != 0 {
		t.Errorf("recovered succeeded nodes must not emit node.started")
	}
	bStarts := obs.startedFor("b")
	if len(bStarts) != 1 || bStarts[0].NodeRunID != 3 || bStarts[0].Attempt != 1 {
		t.Errorf("b starts = %+v, want row 3 attempt 1", bStarts)
	}
	bFin := obs.finishedFor("b")
	if len(bFin) != 1 || bFin[0].NodeRunID != 3 || bFin[0].Attempt != 1 || bFin[0].Input["recovered"] != true {
		t.Errorf("b finished = %+v", bFin)
	}
	aFin := obs.finishedFor("a")
	if len(aFin) != 0 {
		t.Errorf("recovered a must not emit node.finished: %+v", aFin)
	}
}

func TestSchedulerRecoveryPropagatesSkipped(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		t.Error("skipped-descendant node must not execute")
		return engine.NodeResult{}, nil
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dCond("cond_1", condExpr("eq", "{{ start_1.q }}", "x")),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "cond_1"),
		dEdge("e2", "cond_1", "true", "http_1"),
		dEdge("e3", "cond_1", "false", "end_1"),
		dEdge("e4", "http_1", "out", "end_2"),
	)
	d.Nodes = append(d.Nodes, dEnd("end_2", definition.EndOutput{Name: "r", Value: "y"}))
	startAt := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	finishAt := startAt.Add(time.Second)
	dur := int64(1000)
	existing := map[string]*NodeState{
		"start_1": {NodeRunID: 1, NodeID: "start_1", Status: engine.NodeStatusSucceeded, Attempt: 1,
			Output: map[string]any{"q": "x"}, StartedAt: &startAt, FinishedAt: &finishAt, DurationMs: &dur},
		"cond_1": {NodeRunID: 2, NodeID: "cond_1", Status: engine.NodeStatusSucceeded, Attempt: 1,
			Output: map[string]any{"result": false}, StartedAt: &startAt, FinishedAt: &finishAt, DurationMs: &dur},
	}
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Existing = existing
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Status != engine.RunStatusSucceeded || res.Output["r"] != "x" {
		t.Fatalf("Result = %+v", res)
	}
	if fin := obs.finishedFor("http_1"); len(fin) != 1 || fin[0].Status != engine.NodeStatusSkipped {
		t.Errorf("http_1 = %+v, want skipped", fin)
	}
	if fin := obs.finishedFor("end_2"); len(fin) != 1 || fin[0].Status != engine.NodeStatusSkipped {
		t.Errorf("end_2 = %+v, want skipped", fin)
	}
}

func TestSchedulerLogsForwardedWithNodeRunID(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(ctx context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		req.Log("info", "doing http", map[string]any{"url": "https://example.com"})
		if req.Emit == nil {
			t.Error("req.Emit is nil")
		}
		return engine.NodeResult{Output: map[string]any{"body": "ok"}}, nil
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	logs := &logCollector{}
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.Logs = logs
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	entries := logs.snapshot()
	var found *LogEntry
	lifecycle := make(map[string]bool)
	for i := range entries {
		if entries[i].Message == "doing http" {
			found = &entries[i]
		}
		lifecycle[entries[i].Message] = true
	}
	if found == nil {
		t.Fatalf("logs = %+v, want entry with message %q", entries, "doing http")
	}
	e := *found
	if e.RunID != 42 || e.NodeID != "http_1" || e.Level != "info" || e.Message != "doing http" {
		t.Errorf("log entry = %+v", e)
	}
	if e.NodeRunID == 0 || e.NodeRunID != obs.finishedFor("http_1")[0].NodeRunID {
		t.Errorf("log nodeRunID = %d, finished nodeRunID = %d", e.NodeRunID, obs.finishedFor("http_1")[0].NodeRunID)
	}
	if e.Fields["url"] != "https://example.com" {
		t.Errorf("fields = %v", e.Fields)
	}
	// Every node attempt now emits lifecycle logs around executor logs.
	for _, msg := range []string{"start_1 开始执行", "start_1 执行完成", "http_1 开始执行", "http_1 执行完成", "end_1 开始执行", "end_1 执行完成"} {
		if !lifecycle[msg] {
			t.Errorf("missing lifecycle log %q in %+v", msg, entries)
		}
	}
}

func TestSchedulerRunStartedAndFinishedTimestamps(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)
	d := def([]definition.Node{dStart("start_1"), dEnd("end_1", definition.EndOutput{Name: "r", Value: "x"})},
		dEdge("e1", "start_1", "out", "end_1"))
	obs := newFakeObserver()
	start := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.StartedAt = start
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !res.StartedAt.Equal(start) || !res.FinishedAt.Equal(start) || res.DurationMs != 0 {
		t.Errorf("Result timestamps = %+v", res)
	}
	if res.Output["r"] != "x" {
		t.Errorf("Output = %v", res.Output)
	}
}

func TestRunInvalidOptions(t *testing.T) {
	t.Parallel()
	if _, err := Run(context.Background(), Options{}); err == nil {
		t.Error("Run(no definition) error = nil")
	}
	if _, err := Run(context.Background(), Options{Definition: &definition.Definition{}}); err == nil {
		t.Error("Run(no registry) error = nil")
	}
}

func TestSchedulerPassesTriggeredByToExecutor(t *testing.T) {
	t.Parallel()
	var gotTriggeredBy atomic.Int64
	gotTriggeredBy.Store(-1)
	var gotOwnerID atomic.Int64
	reg := testRegistry(t, &fakeExecutor{nodeType: definition.NodeTypeHTTP, fn: func(_ context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
		gotTriggeredBy.Store(req.TriggeredBy)
		gotOwnerID.Store(req.OwnerID)
		return engine.NodeResult{Output: map[string]any{"body": "ok"}}, nil
	}})
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{}, 5000, retry1()),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "{{ http_1.body }}"}),
		},
		dEdge("e1", "start_1", "out", "http_1"),
		dEdge("e2", "http_1", "out", "end_1"),
	)
	obs := newFakeObserver()
	opts := baseOpts(reg, obs, newFakeClock(), d)
	opts.OwnerID = 77
	opts.TriggeredBy = 9
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if gotTriggeredBy.Load() != 9 || gotOwnerID.Load() != 77 {
		t.Errorf("NodeRequest TriggeredBy/OwnerID = %d/%d, want 9/77", gotTriggeredBy.Load(), gotOwnerID.Load())
	}
}
