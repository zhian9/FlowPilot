package nodes

import (
	"context"
	"time"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
)

// StartExecutor implements the start node. Run input validation and default
// filling happen when the run is created; Execute records the raw input as
// node input and outputs the validated/defaulted input object.
type StartExecutor struct{}

// NewStart creates a StartExecutor.
func NewStart() *StartExecutor { return &StartExecutor{} }

// Type implements engine.Executor.
func (e *StartExecutor) Type() string { return definition.NodeTypeStart }

// DefaultTimeout implements engine.Executor.
func (e *StartExecutor) DefaultTimeout() time.Duration { return 5 * time.Second }

// Validate implements engine.Executor.
func (e *StartExecutor) Validate(definition.Node, *definition.ValidateContext) []definition.ValidationError {
	return validateNoop()
}

// Execute implements engine.Executor.
func (e *StartExecutor) Execute(_ context.Context, req engine.NodeRequest) (engine.NodeResult, error) {
	output := copyStringAnyMap(req.Inputs)
	input := output
	if req.RawInput != nil {
		input = copyStringAnyMap(req.RawInput)
	}
	return engine.NodeResult{Input: input, Output: output}, nil
}
