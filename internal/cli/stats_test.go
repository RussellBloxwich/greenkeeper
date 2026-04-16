package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClassifyEntry(t *testing.T) {
	tests := []struct {
		name  string
		entry logEntry
		want  sessionOutcome
	}{
		{"finished_succeeded", logEntry{Event: "session_finished", Status: "succeeded"}, outcomeSucceeded},
		{"finished_failed", logEntry{Event: "session_finished", Status: "failed"}, outcomeFailed},
		{"finished_killed", logEntry{Event: "session_finished", Status: "killed"}, outcomeKilled},
		{"finished_unknown_status", logEntry{Event: "session_finished", Status: ""}, outcomeFailed},
		{"killed_event", logEntry{Event: "session_killed"}, outcomeKilled},
		{"killed_with_status", logEntry{Event: "session_killed", Status: "killed"}, outcomeKilled},
		{"orphaned_event", logEntry{Event: "session_orphaned"}, outcomeKilled},
		{"launched_is_not_terminal", logEntry{Event: "session_launched"}, outcomeUnknown},
		{"unrelated_event", logEntry{Event: "poll_tick"}, outcomeUnknown},
	}
	for _, tt := range tests {
		if got := classifyEntry(tt.entry); got != tt.want {
			t.Errorf("classifyEntry(%q/%q) = %d, want %d", tt.entry.Event, tt.entry.Status, got, tt.want)
		}
	}
}

func TestScanDaemonLog_ClassifiesTerminalEvents(t *testing.T) {
	// Build a JSONL stream that exercises each terminal event once, plus noise.
	lines := []string{
		`{"ts":"2026-04-10T10:00:00Z","event":"session_launched","repo":"a","pr":1}`,
		`{"ts":"2026-04-10T10:05:00Z","event":"session_finished","repo":"a","pr":1,"status":"succeeded"}`,
		`{"ts":"2026-04-10T11:00:00Z","event":"session_launched","repo":"a","pr":2}`,
		`{"ts":"2026-04-10T11:05:00Z","event":"session_finished","repo":"a","pr":2,"status":"failed"}`,
		`{"ts":"2026-04-11T09:00:00Z","event":"session_killed","repo":"b","pr":3,"status":"killed"}`,
		`{"ts":"2026-04-11T09:10:00Z","event":"session_orphaned","repo":"b","pr":4,"status":"killed"}`,
		// A launched event that must NOT inflate counts.
		`{"ts":"2026-04-11T09:20:00Z","event":"session_launched","repo":"b","pr":5}`,
		// A malformed line that must be skipped.
		`not json`,
	}
	r := bytes.NewBufferString(join(lines))

	prMap := map[string]*prStats{}
	var total, ok, fail, kill int
	var firstTS, lastTS time.Time

	if err := scanDaemonLog(r, prMap, &total, &ok, &fail, &kill, &firstTS, &lastTS); err != nil {
		t.Fatalf("scanDaemonLog: %v", err)
	}

	if total != 4 || ok != 1 || fail != 1 || kill != 2 {
		t.Errorf("totals wrong: total=%d ok=%d fail=%d kill=%d", total, ok, fail, kill)
	}
	if got := prMap["a#1"]; got == nil || got.Success != 1 || got.Sessions != 1 {
		t.Errorf("a#1 wrong: %+v", got)
	}
	if got := prMap["b#3"]; got == nil || got.Killed != 1 {
		t.Errorf("b#3 wrong: %+v", got)
	}
	if got := prMap["b#4"]; got == nil || got.Killed != 1 {
		t.Errorf("b#4 (orphaned) wrong: %+v", got)
	}
	if _, ok := prMap["b#5"]; ok {
		t.Errorf("b#5 should not have been counted (only launched)")
	}
	if firstTS.IsZero() || lastTS.IsZero() || !firstTS.Before(lastTS) {
		t.Errorf("timestamps wrong: first=%v last=%v", firstTS, lastTS)
	}
}

func TestDaemonLogPaths_IncludesRotatedOldestFirst(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}

	base := filepath.Join(logDir, "daemon.jsonl")
	for _, name := range []string{base, base + ".1", base + ".2"} {
		if err := os.WriteFile(name, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	paths := daemonLogPaths(dir)
	want := []string{base + ".2", base + ".1", base}
	if len(paths) != len(want) {
		t.Fatalf("got %d paths, want %d (%v)", len(paths), len(want), paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("paths[%d] = %q, want %q", i, paths[i], want[i])
		}
	}
}

func TestDaemonLogPaths_OnlyActive(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}

	base := filepath.Join(logDir, "daemon.jsonl")
	if err := os.WriteFile(base, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	paths := daemonLogPaths(dir)
	if len(paths) != 1 || paths[0] != base {
		t.Errorf("paths = %v, want just %q", paths, base)
	}
}

func join(lines []string) string {
	var b bytes.Buffer
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return b.String()
}
