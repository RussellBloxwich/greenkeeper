package process

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

// SessionsFilePath returns the path to the sessions state file within the data dir.
func SessionsFilePath(dataDir string) string {
	return filepath.Join(dataDir, "sessions.json")
}

// SessionSnapshot is a point-in-time view of a running session, serialized to
// disk so the CLI can display session state without accessing daemon memory.
type SessionSnapshot struct {
	RepoName  string              `json:"repo_name"`
	PRNumber  int                 `json:"pr_number"`
	Provider  string              `json:"provider"`
	Status    model.SessionStatus `json:"status"`
	StartedAt time.Time           `json:"started_at"`
	PID       int                 `json:"pid"`
}

// SessionsFileData is the top-level structure written to the sessions file.
type SessionsFileData struct {
	Sessions  []SessionSnapshot `json:"sessions"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// WriteSessionsFile persists the current set of tracked sessions to a JSON file.
func WriteSessionsFile(path string, sessions []TrackedSession) error {
	snapshots := make([]SessionSnapshot, 0, len(sessions))
	for _, ts := range sessions {
		snapshots = append(snapshots, SessionSnapshot{
			RepoName:  ts.Session.RepoName,
			PRNumber:  ts.Session.PRNumber,
			Provider:  ts.Session.Provider,
			Status:    ts.Session.Status,
			StartedAt: ts.Session.StartedAt,
			PID:       ts.Session.PID,
		})
	}
	data := SessionsFileData{
		Sessions:  snapshots,
		UpdatedAt: time.Now(),
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".sessions-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpName := tmp.Name()

	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("writing sessions: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("closing temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("renaming sessions file: %w", err)
	}
	return nil
}

// ReadSessionsFile reads the sessions file from disk.
func ReadSessionsFile(path string) (*SessionsFileData, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var data SessionsFileData
	if err := json.Unmarshal(b, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
