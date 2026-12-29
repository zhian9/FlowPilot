package engine

import (
	"fmt"
	"sync"
)

// Registry maps node types to executors. It is safe for concurrent reads
// after startup registration.
type Registry struct {
	mu        sync.RWMutex
	executors map[string]Executor
}

// NewRegistry creates an empty Registry.
func NewRegistry() *Registry {
	return &Registry{executors: make(map[string]Executor)}
}

// Register adds an executor; registering the same type twice is an error.
func (r *Registry) Register(e Executor) error {
	if e == nil {
		return fmt.Errorf("cannot register nil executor")
	}
	t := e.Type()
	if t == "" {
		return fmt.Errorf("executor type is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.executors[t]; exists {
		return fmt.Errorf("executor for node type %q already registered", t)
	}
	r.executors[t] = e
	return nil
}

// MustRegister registers e and panics on error.
func (r *Registry) MustRegister(e Executor) {
	if err := r.Register(e); err != nil {
		panic(err)
	}
}

// Get returns the executor for nodeType.
func (r *Registry) Get(nodeType string) (Executor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.executors[nodeType]
	return e, ok
}

// Types returns the registered node types (useful for diagnostics/tests).
func (r *Registry) Types() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.executors))
	for t := range r.executors {
		out = append(out, t)
	}
	return out
}
