package engine

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
)

type stubExecutor struct{ typ string }

func (s *stubExecutor) Type() string { return s.typ }
func (s *stubExecutor) DefaultTimeout() time.Duration {
	return 0
}
func (s *stubExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return nil
}
func (s *stubExecutor) Execute(context.Context, NodeRequest) (NodeResult, error) {
	return NodeResult{}, nil
}

func TestRegistry(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	if _, ok := r.Get("missing"); ok {
		t.Error("Get(missing) ok = true")
	}
	if err := r.Register(nil); err == nil {
		t.Error("Register(nil) error = nil")
	}
	if err := r.Register(&stubExecutor{typ: ""}); err == nil {
		t.Error("Register(empty type) error = nil")
	}
	if err := r.Register(&stubExecutor{typ: "llm"}); err != nil {
		t.Fatalf("Register(llm) error = %v", err)
	}
	if err := r.Register(&stubExecutor{typ: "llm"}); err == nil {
		t.Error("duplicate Register error = nil")
	}
	e, ok := r.Get("llm")
	if !ok || e.Type() != "llm" {
		t.Errorf("Get(llm) = %v, %v", e, ok)
	}
	if types := r.Types(); len(types) != 1 || types[0] != "llm" {
		t.Errorf("Types() = %v", types)
	}
	r.MustRegister(&stubExecutor{typ: "http"})
	if _, ok := r.Get("http"); !ok {
		t.Error("MustRegister(http) not found")
	}
}

func TestTruncateValue(t *testing.T) {
	t.Parallel()
	t.Run("nil", func(t *testing.T) {
		v, truncated, err := TruncateValue(nil)
		if err != nil || v != nil || truncated {
			t.Errorf("TruncateValue(nil) = %v, %v, %v", v, truncated, err)
		}
	})
	t.Run("small value unchanged", func(t *testing.T) {
		in := map[string]any{"text": "hello"}
		v, truncated, err := TruncateValue(in)
		if err != nil || truncated {
			t.Fatalf("TruncateValue(small) = %v, %v, %v", v, truncated, err)
		}
		m, ok := v.(map[string]any)
		if !ok || m["text"] != "hello" {
			t.Errorf("value = %#v", v)
		}
	})
	t.Run("large value truncated to preview", func(t *testing.T) {
		big := strings.Repeat("a", MaxStoredBytes)
		v, truncated, err := TruncateValue(map[string]any{"body": big})
		if err != nil {
			t.Fatalf("TruncateValue(large) error = %v", err)
		}
		if !truncated {
			t.Fatal("truncated = false, want true")
		}
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("value type = %T, want map", v)
		}
		if m["truncated"] != true {
			t.Errorf("truncated field = %v", m["truncated"])
		}
		preview, _ := m["preview"].(string)
		if len(preview) == 0 || len(preview) > TruncatedPreviewBytes || !utf8.ValidString(preview) {
			t.Errorf("preview length = %d", len(preview))
		}
	})
	t.Run("preview keeps valid utf8", func(t *testing.T) {
		// 3-byte Chinese characters make the 4096-byte cut land inside a rune.
		big := strings.Repeat("中", MaxStoredBytes/3+10)
		v, truncated, err := TruncateValue(map[string]any{"s": big})
		if err != nil || !truncated {
			t.Fatalf("TruncateValue() truncated=%v err=%v", truncated, err)
		}
		m := v.(map[string]any)
		preview, _ := m["preview"].(string)
		if !utf8.ValidString(preview) {
			t.Errorf("preview is not valid UTF-8")
		}
		if len(preview) > TruncatedPreviewBytes {
			t.Errorf("preview length = %d > %d", len(preview), TruncatedPreviewBytes)
		}
	})
}

func TestTruncateValueMarshalError(t *testing.T) {
	t.Parallel()
	if _, _, err := TruncateValue(map[string]any{"ch": make(chan int)}); err == nil {
		t.Error("TruncateValue(unmarshalable) error = nil")
	}
}
