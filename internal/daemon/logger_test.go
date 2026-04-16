package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogger_BasicLogging(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "basic.log")
	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.Info("hello world", Field("key1", "val1"), Field("count", 7))
	logger.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("reading log: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(lines))
	}

	var entry map[string]interface{}
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("invalid JSONL: %v", err)
	}

	for _, field := range []string{"ts", "level", "msg"} {
		if _, ok := entry[field]; !ok {
			t.Errorf("missing required field %q", field)
		}
	}
	if entry["level"] != "info" {
		t.Errorf("level = %v, want info", entry["level"])
	}
	if entry["msg"] != "hello world" {
		t.Errorf("msg = %v, want \"hello world\"", entry["msg"])
	}
	if entry["key1"] != "val1" {
		t.Errorf("key1 = %v, want \"val1\"", entry["key1"])
	}
	if entry["count"] != float64(7) {
		t.Errorf("count = %v, want 7", entry["count"])
	}
}

func TestLogger_LogRotation(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "rotate.log")
	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.maxSize = 100

	for i := 0; i < 50; i++ {
		logger.Info("rotation test entry with padding to exceed the small size limit",
			Field("i", i))
	}
	logger.Close()

	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		t.Error("main log file should exist")
	}
	if _, err := os.Stat(logPath + ".1"); os.IsNotExist(err) {
		t.Error("rotated file .1 should exist")
	}
	if _, err := os.Stat(logPath + ".2"); os.IsNotExist(err) {
		t.Error("rotated file .2 should exist")
	}
}

func TestLogger_WriteError(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "writeerr.log")
	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	_ = logger.file.Close()

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("logging to closed file panicked: %v", r)
		}
	}()

	logger.Info("should not panic", Field("a", "b"))

	logger.file = nil
	logger.Info("after nil file should also not panic")
}

func TestLogger_CloseIdempotent(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "idempotent.log")
	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("double Close() panicked: %v", r)
		}
	}()

	logger.Close()
	logger.Close()
}

func TestLogger_AllLevels(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "levels.log")
	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	logger.SetLevel(LevelDebug)

	tests := []struct {
		fn    func(string, ...LogField)
		level string
	}{
		{logger.Info, "info"},
		{logger.Warn, "warn"},
		{logger.Error, "error"},
		{logger.Debug, "debug"},
	}

	for _, tt := range tests {
		tt.fn(fmt.Sprintf("%s message", tt.level))
	}
	logger.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("reading log: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(tests) {
		t.Fatalf("expected %d lines, got %d", len(tests), len(lines))
	}

	for i, tt := range tests {
		var entry map[string]interface{}
		if err := json.Unmarshal([]byte(lines[i]), &entry); err != nil {
			t.Fatalf("line %d: invalid JSON: %v", i, err)
		}
		if entry["level"] != tt.level {
			t.Errorf("line %d: level = %v, want %s", i, entry["level"], tt.level)
		}
	}
}
