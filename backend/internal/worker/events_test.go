package worker

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/zhian9/FlowPilot/backend/internal/module/execution"
)

func TestWorkerPublishesPipelineEvents(t *testing.T) {
	t.Parallel()
	f := newWorkerFixture(t, nil)
	ctx := context.Background()
	pubsub := f.rdb.Subscribe(ctx, execution.RunEventsChannel(1200))
	defer func() { _ = pubsub.Close() }()
	if _, err := pubsub.Receive(ctx); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	messages := pubsub.Channel()

	f.store.seedRun(newPendingRun(t, 1200))
	done := make(chan error, 1)
	go func() { done <- f.worker.processRun(ctx, 1200) }()

	var events []execution.EventEnvelope
	deadline := time.After(3 * time.Second)
collect:
	for {
		select {
		case msg, ok := <-messages:
			if !ok {
				t.Fatal("event channel closed early")
			}
			var env execution.EventEnvelope
			if err := json.Unmarshal([]byte(msg.Payload), &env); err != nil {
				t.Fatalf("decode event envelope %q: %v", msg.Payload, err)
			}
			events = append(events, env)
			if env.Event == execution.EventRunFinished {
				break collect
			}
		case <-deadline:
			t.Fatalf("timed out waiting for run.finished; got %d events", len(events))
		}
	}
	if err := <-done; err != nil {
		t.Fatalf("processRun() error = %v", err)
	}

	counts := map[string]int{}
	for _, ev := range events {
		counts[ev.Event]++
		if ev.ID <= 0 {
			t.Errorf("event %s has non-positive id %d", ev.Event, ev.ID)
		}
	}
	wantCounts := map[string]int{
		execution.EventRunStarted:   1,
		execution.EventNodeStarted:  3,
		execution.EventNodeFinished: 3,
		// 运行开始 + 3 节点 × (开始执行 + 执行完成) + 执行器日志 + 运行结束
		execution.EventRunLog:      9,
		execution.EventRunFinished: 1,
	}
	for name, want := range wantCounts {
		if counts[name] != want {
			t.Errorf("event %s count = %d, want %d (events: %v)", name, counts[name], want, eventNames(events))
		}
	}
	if events[0].Event != execution.EventRunStarted {
		t.Errorf("first event = %s, want run.started", events[0].Event)
	}
	if last := events[len(events)-1]; last.Event != execution.EventRunFinished {
		t.Errorf("last event = %s, want run.finished", last.Event)
	}

	var startedData map[string]any
	if err := json.Unmarshal(events[0].Data, &startedData); err != nil {
		t.Fatalf("decode run.started: %v", err)
	}
	if startedData["runId"] != float64(1200) || startedData["startedAt"] == nil || startedData["at"] == nil {
		t.Errorf("run.started data = %v", startedData)
	}

	var logEnvelope execution.EventEnvelope
	var logData map[string]any
	logFound := false
	for _, ev := range events {
		if ev.Event != execution.EventRunLog {
			continue
		}
		var candidate map[string]any
		if err := json.Unmarshal(ev.Data, &candidate); err != nil {
			t.Fatalf("decode run.log: %v", err)
		}
		if candidate["message"] == "llm called" {
			logEnvelope = ev
			logData = candidate
			logFound = true
			break
		}
	}
	if !logFound {
		t.Fatal("run.log events missing llm called entry")
	}
	if logData["message"] != "llm called" || logData["nodeId"] != "llm_1" || logData["level"] != "info" {
		t.Errorf("run.log data = %v", logData)
	}
	if int64(logData["id"].(float64)) != logEnvelope.ID {
		t.Errorf("run.log envelope id = %d, data.id = %v; want equal log IDs", logEnvelope.ID, logData["id"])
	}

	var finishedData map[string]any
	if err := json.Unmarshal(events[len(events)-1].Data, &finishedData); err != nil {
		t.Fatalf("decode run.finished: %v", err)
	}
	if finishedData["runId"] != float64(1200) || finishedData["status"] != "succeeded" {
		t.Errorf("run.finished data = %v", finishedData)
	}
	if ec, present := finishedData["errorCode"]; !present || ec != nil {
		t.Errorf("errorCode = %v (present=%v), want explicit null", ec, present)
	}
	if em, present := finishedData["errorMessage"]; !present || em != nil {
		t.Errorf("errorMessage = %v (present=%v), want explicit null", em, present)
	}
	if _, ok := finishedData["durationMs"]; !ok {
		t.Errorf("run.finished missing durationMs: %v", finishedData)
	}
	if _, ok := finishedData["finishedAt"]; !ok {
		t.Errorf("run.finished missing finishedAt: %v", finishedData)
	}
	out, _ := finishedData["output"].(map[string]any)
	if out == nil || out["result"] != "L" {
		t.Errorf("run.finished output = %v, want result=L", finishedData["output"])
	}

	// node.started / node.finished payload shape for llm_1.
	var nodeStarted map[string]any
	var nodeFinished map[string]any
	for _, ev := range events {
		if ev.Event == execution.EventNodeStarted {
			var m map[string]any
			if err := json.Unmarshal(ev.Data, &m); err != nil {
				t.Fatalf("decode node.started: %v", err)
			}
			if m["nodeId"] == "llm_1" {
				nodeStarted = m
			}
		}
		if ev.Event == execution.EventNodeFinished {
			var m map[string]any
			if err := json.Unmarshal(ev.Data, &m); err != nil {
				t.Fatalf("decode node.finished: %v", err)
			}
			if m["nodeId"] == "llm_1" {
				nodeFinished = m
			}
		}
	}
	if nodeStarted == nil || nodeStarted["nodeType"] != "llm" || nodeStarted["attempt"] != float64(1) || nodeStarted["at"] == nil {
		t.Errorf("node.started(llm_1) = %v", nodeStarted)
	}
	if nodeFinished == nil || nodeFinished["status"] != "succeeded" || nodeFinished["attempt"] != float64(1) {
		t.Errorf("node.finished(llm_1) = %v", nodeFinished)
	}
	if _, ok := nodeFinished["durationMs"]; !ok {
		t.Errorf("node.finished missing durationMs: %v", nodeFinished)
	}
	if _, hasErr := nodeFinished["errorCode"]; hasErr {
		t.Errorf("successful node.finished should omit errorCode: %v", nodeFinished)
	}
}

func eventNames(events []execution.EventEnvelope) []string {
	out := make([]string, len(events))
	for i, ev := range events {
		out[i] = ev.Event
	}
	return out
}
