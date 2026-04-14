package process

import (
	"fmt"
	"sync"
	"syscall"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/provider"
)

// Manager tracks active agent processes via in-memory state,
// detects dead processes, and enforces maximum runtime limits.
type Manager struct {
	mu       sync.Mutex
	sessions map[model.WatchKey]*TrackedSession
	dataDir  string
}

// TrackedSession pairs a fix session with its live process handle.
// Handle is nil if the process has died.
type TrackedSession struct {
	Session model.FixSession
	Handle  provider.ProcessHandle
}

// New creates a new process manager.
func New(dataDir string) *Manager {
	return &Manager{
		sessions: make(map[model.WatchKey]*TrackedSession),
		dataDir:  dataDir,
	}
}

// Track adds a new running session to tracking.
func (m *Manager) Track(session model.FixSession, handle provider.ProcessHandle) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := model.WatchKey{RepoName: session.RepoName, PRNumber: session.PRNumber}
	m.sessions[key] = &TrackedSession{Session: session, Handle: handle}
}

// Untrack removes a session from tracking.
func (m *Manager) Untrack(key model.WatchKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, key)
}

// Get returns the tracked session for a key, or nil.
func (m *Manager) Get(key model.WatchKey) *TrackedSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[key]
}

// ActiveCount returns the total number of active sessions.
func (m *Manager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// ActiveCountForRepo returns the number of active sessions for a specific repo.
func (m *Manager) ActiveCountForRepo(repoName string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, ts := range m.sessions {
		if ts.Session.RepoName == repoName {
			count++
		}
	}
	return count
}

// IsRunning checks if a session is active for a given PR.
func (m *Manager) IsRunning(key model.WatchKey) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.sessions[key]
	return ok
}

// CheckLiveness checks if a tracked process is still alive.
// Returns true if alive, false if dead or not tracked.
func (m *Manager) CheckLiveness(key model.WatchKey) bool {
	m.mu.Lock()
	ts, ok := m.sessions[key]
	m.mu.Unlock()
	if !ok || ts.Handle == nil {
		return false
	}
	return isProcessAlive(ts.Handle.PID())
}

// KillSession sends SIGTERM to the agent process for a PR.
// Waits up to timeout for the process to exit.
func (m *Manager) KillSession(key model.WatchKey, timeout time.Duration) error {
	m.mu.Lock()
	ts, ok := m.sessions[key]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("no session for key %v", key)
	}
	if ts.Handle == nil {
		return fmt.Errorf("session has no process handle")
	}
	if err := ts.Handle.Kill(); err != nil {
		return fmt.Errorf("kill process: %w", err)
	}

	done := make(chan struct{})
	go func() {
		_, _ = ts.Handle.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		return fmt.Errorf("timeout waiting for process to exit")
	}
}

// KillAll sends SIGTERM to all active agent sessions and waits up to timeout.
func (m *Manager) KillAll(timeout time.Duration) {
	m.mu.Lock()
	keys := make([]model.WatchKey, 0, len(m.sessions))
	for k := range m.sessions {
		keys = append(keys, k)
	}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, key := range keys {
		wg.Add(1)
		go func(k model.WatchKey) {
			defer wg.Done()
			_ = m.KillSession(k, timeout)
		}(key)
	}
	wg.Wait()
}

// CleanupDead removes sessions whose processes are no longer alive.
// Returns the list of dead sessions for the caller to handle.
func (m *Manager) CleanupDead() []model.FixSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	var dead []model.FixSession
	for key, ts := range m.sessions {
		if ts.Handle == nil || !isProcessAlive(ts.Handle.PID()) {
			dead = append(dead, ts.Session)
			delete(m.sessions, key)
		}
	}
	return dead
}

// CheckExpired returns sessions that have exceeded maxRuntime.
func (m *Manager) CheckExpired(maxRuntime time.Duration) []model.WatchKey {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	var expired []model.WatchKey
	for key, ts := range m.sessions {
		if now.Sub(ts.Session.StartedAt) > maxRuntime {
			expired = append(expired, key)
		}
	}
	return expired
}

// AllSessions returns all tracked sessions.
func (m *Manager) AllSessions() []TrackedSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]TrackedSession, 0, len(m.sessions))
	for _, ts := range m.sessions {
		result = append(result, *ts)
	}
	return result
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}
