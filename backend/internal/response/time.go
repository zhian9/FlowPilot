package response

import "time"

const isoTimestampMillis = "2006-01-02T15:04:05.000Z"

// FormatTime formats t as the UTC ISO 8601 timestamp with millisecond
// precision required by the API contract (for example 2026-12-29T10:00:00.000Z).
func FormatTime(t time.Time) string {
	return t.UTC().Format(isoTimestampMillis)
}
