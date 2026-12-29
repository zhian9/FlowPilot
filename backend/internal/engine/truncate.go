package engine

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const (
	// MaxStoredBytes is the maximum serialized size of node input/output and
	// run output stored in MySQL (docs/workflow-engine.md section 10).
	MaxStoredBytes = 64 * 1024
	// TruncatedPreviewBytes is the number of leading bytes kept in preview.
	TruncatedPreviewBytes = 4 * 1024
)

// TruncateValue serializes v as JSON and, when it exceeds MaxStoredBytes,
// replaces it with {"truncated": true, "preview": "<first 4KB>"}.
// It returns the value to store (the original v or the placeholder map) and
// whether truncation happened.
func TruncateValue(v any) (any, bool, error) {
	if v == nil {
		return nil, false, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false, fmt.Errorf("marshal value for truncation: %w", err)
	}
	if len(raw) <= MaxStoredBytes {
		return v, false, nil
	}
	preview := raw
	if len(preview) > TruncatedPreviewBytes {
		preview = preview[:TruncatedPreviewBytes]
	}
	for len(preview) > 0 && !utf8.Valid(preview) {
		preview = preview[:len(preview)-1]
	}
	return map[string]any{
		"truncated": true,
		"preview":   string(preview),
	}, true, nil
}
