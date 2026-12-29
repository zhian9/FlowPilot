package mysql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestGormLoggerNeverLogsSQLText(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	l := newGormLogger(log)

	secretSQL := "SELECT api_key_cipher FROM model_configs WHERE api_key_cipher = 'TOP_SECRET_VALUE'"
	l.Trace(
		context.Background(),
		time.Now(),
		func() (string, int64) { return secretSQL, 1 },
		errors.New("db unavailable"),
	)

	output := buf.String()
	if strings.Contains(output, "TOP_SECRET_VALUE") || strings.Contains(output, "SELECT") {
		t.Errorf("log output leaks SQL or parameters: %s", output)
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("decode log line %q: %v", output, err)
	}
	if line["msg"] != "sql error" {
		t.Errorf("msg = %v, want sql error", line["msg"])
	}
	if line["rows"] != float64(1) {
		t.Errorf("rows = %v, want 1", line["rows"])
	}
	if !strings.Contains(line["err"].(string), "db unavailable") {
		t.Errorf("err = %v", line["err"])
	}
	if _, ok := line["durationMs"]; !ok {
		t.Error("log line missing durationMs")
	}
}

func TestGormLoggerSlowSQL(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	l := newGormLogger(log)

	l.Trace(
		context.Background(),
		time.Now().Add(-time.Second),
		func() (string, int64) { return "SELECT 1", 1 },
		nil,
	)

	if !strings.Contains(buf.String(), "slow sql") {
		t.Errorf("log output = %s, want slow sql warning", buf.String())
	}
}

func TestGormLoggerInfoLevelLogsQueryMetadata(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	l := newGormLogger(log).LogMode(gormlogger.Info)

	l.Trace(
		context.Background(),
		time.Now(),
		func() (string, int64) { return "SELECT 'secret'", 2 },
		nil,
	)

	output := buf.String()
	if strings.Contains(output, "secret") {
		t.Errorf("log output leaks SQL: %s", output)
	}
	if !strings.Contains(output, `"msg":"sql"`) || !strings.Contains(output, `"rows":2`) {
		t.Errorf("log output = %s, want sql debug line with rows", output)
	}
}

func TestGormLoggerRecordNotFoundIsNotError(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	l := newGormLogger(log)

	l.Trace(
		context.Background(),
		time.Now(),
		func() (string, int64) { return "SELECT 1", 0 },
		gorm.ErrRecordNotFound,
	)

	if strings.Contains(buf.String(), "sql error") {
		t.Errorf("record-not-found should not be logged as sql error: %s", buf.String())
	}
}
