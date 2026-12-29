package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
	"github.com/flowpilot/flowpilot/backend/internal/engine/nodes"
)

func TestSchedulerHTTPNodeRetries500ThenSucceeds(t *testing.T) {
	t.Parallel()
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("temporary failure"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":{"status":"shipped"}}`))
	}))
	defer server.Close()

	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewHTTP(true)) // allow loopback httptest server
	reg.MustRegister(nodes.NewEnd())
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{
				Method: definition.HTTPMethodGet, URL: server.URL, BodyType: definition.BodyTypeNone,
				FailOnHTTPError: true,
			}, 5000, definition.Retry{MaxAttempts: 2, BackoffMs: 100}),
			dEnd("end_1", definition.EndOutput{Name: "r", Value: "{{ http_1.body.ok }}"}, definition.EndOutput{Name: "status", Value: "{{ http_1.body.data.status }}"}),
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
	if res.Status != engine.RunStatusSucceeded {
		t.Fatalf("Result = %+v, want succeeded after retry", res)
	}
	if res.Output["r"] != true || res.Output["status"] != "shipped" {
		t.Errorf("Output = %v, want r=true status=shipped", res.Output)
	}
	if calls.Load() != 2 {
		t.Errorf("http calls = %d, want 2", calls.Load())
	}
	if sleeps := clock.sleepsCopy(); len(sleeps) != 1 || sleeps[0].Milliseconds() != 100 {
		t.Errorf("sleeps = %v, want [100ms]", sleeps)
	}
	starts := obs.startedFor("http_1")
	if len(starts) != 2 || starts[0].Attempt != 1 || starts[1].Attempt != 2 {
		t.Errorf("http node starts = %+v", starts)
	}
	fin := obs.finishedFor("http_1")
	if len(fin) != 1 || fin[0].Status != engine.NodeStatusSucceeded || fin[0].Attempt != 2 {
		t.Errorf("http node finished = %+v", fin)
	}
	if fin[0].Input == nil || fin[0].Input["method"] != "GET" || fin[0].Output == nil {
		t.Errorf("http node input/output not recorded: %+v", fin[0])
	}
}

func TestSchedulerHTTPNodeNonRetryable404(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("missing"))
	}))
	defer server.Close()

	reg := engine.NewRegistry()
	reg.MustRegister(nodes.NewStart())
	reg.MustRegister(nodes.NewHTTP(true))
	reg.MustRegister(nodes.NewEnd())
	d := def(
		[]definition.Node{
			dStart("start_1"),
			dNode("http_1", definition.NodeTypeHTTP, &definition.HTTPConfig{
				Method: definition.HTTPMethodGet, URL: server.URL, BodyType: definition.BodyTypeNone,
				FailOnHTTPError: true,
			}, 5000, definition.Retry{MaxAttempts: 3, BackoffMs: 100}),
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
		t.Fatalf("Result = %+v, want failed HTTP_REQUEST_FAILED", res)
	}
	if got := len(obs.startedFor("http_1")); got != 1 {
		t.Errorf("http attempts = %d, want 1 (404 not retryable)", got)
	}
	if len(clock.sleepsCopy()) != 0 {
		t.Errorf("unexpected retry sleeps: %v", clock.sleepsCopy())
	}
}
