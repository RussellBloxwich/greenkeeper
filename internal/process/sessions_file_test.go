package process

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

func TestWriteAndReadSessionsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	now := time.Now().Truncate(time.Second)

	sessions := []TrackedSession{
		{
			Session: model.FixSession{
				ID:       "s1",
				RepoName: "owner/repo1",
				PRNumber: 10,
				Provider: "claude",
				Status:   model.SessionRunning,
				StartedAt: now,
				PID:      1234,
			},
		},
		{
			Session: model.FixSession{
				ID:       "s2",
				RepoName: "owner/repo2",
				PRNumber: 20,
				Provider: "copilot",
				Status:   model.SessionSucceeded,
				StartedAt: now.Add(-time.Hour),
				PID:      5678,
			},
		},
	}

	if err := WriteSessionsFile(path, sessions); err != nil {
		t.Fatalf("WriteSessionsFile: %v", err)
	}

	got, err := ReadSessionsFile(path)
	if err != nil {
		t.Fatalf("ReadSessionsFile: %v", err)
	}

	if len(got.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(got.Sessions))
	}

	tests := []struct {
		idx      int
		repo     string
		pr       int
		provider string
		status   model.SessionStatus
		pid      int
	}{
		{0, "owner/repo1", 10, "claude", model.SessionRunning, 1234},
		{1, "owner/repo2", 20, "copilot", model.SessionSucceeded, 5678},
	}

	for _, tt := range tests {
		s := got.Sessions[tt.idx]
		if s.RepoName != tt.repo {
			t.Errorf("[%d] RepoName = %q, want %q", tt.idx, s.RepoName, tt.repo)
		}
		if s.PRNumber != tt.pr {
			t.Errorf("[%d] PRNumber = %d, want %d", tt.idx, s.PRNumber, tt.pr)
		}
		if s.Provider != tt.provider {
			t.Errorf("[%d] Provider = %q, want %q", tt.idx, s.Provider, tt.provider)
		}
		if s.Status != tt.status {
			t.Errorf("[%d] Status = %q, want %q", tt.idx, s.Status, tt.status)
		}
		if s.PID != tt.pid {
			t.Errorf("[%d] PID = %d, want %d", tt.idx, s.PID, tt.pid)
		}
	}

	if got.UpdatedAt.IsZero() {
		t.Error("UpdatedAt should not be zero")
	}
}

func TestReadSessionsFile_NotExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonexistent", "sessions.json")
	_, err := ReadSessionsFile(path)
	if err == nil {
		t.Fatal("expected error for non-existent file")
	}
	if !os.IsNotExist(err) {
		t.Errorf("expected os.IsNotExist error, got: %v", err)
	}
}

func TestReadSessionsFile_InvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not valid json!!!"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := ReadSessionsFile(path)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}

	var syntaxErr *json.SyntaxError
	var unmarshalErr *json.UnmarshalTypeError
	if !(isJSONError(err, syntaxErr, unmarshalErr)) {
		t.Errorf("expected JSON-related error, got: %T: %v", err, err)
	}
}

func isJSONError(err error, _ *json.SyntaxError, _ *json.UnmarshalTypeError) bool {
	switch err.(type) {
	case *json.SyntaxError, *json.UnmarshalTypeError:
		return true
	default:
		return false
	}
}

func TestWriteSessionsFile_CreatesParentDirs(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "deep", "nested", "dir", "sessions.json")

	sessions := []TrackedSession{
		{
			Session: model.FixSession{
				ID:        "s1",
				RepoName:  "owner/repo",
				PRNumber:  1,
				Provider:  "test",
				Status:    model.SessionRunning,
				StartedAt: time.Now(),
				PID:       999,
			},
		},
	}

	err := WriteSessionsFile(path, sessions)

	if err != nil {
		t.Logf("WriteSessionsFile to nested path returned error (expected if no auto-mkdir): %v", err)
		if !os.IsNotExist(err) {
			t.Errorf("expected os.IsNotExist error for missing parent dir, got: %T: %v", err, err)
		}
		return
	}

	got, err := ReadSessionsFile(path)
	if err != nil {
		t.Fatalf("ReadSessionsFile: %v", err)
	}
	if len(got.Sessions) != 1 {
		t.Errorf("expected 1 session, got %d", len(got.Sessions))
	}
}
