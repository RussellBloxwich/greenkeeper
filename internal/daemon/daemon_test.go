package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/github"
	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/process"
	"github.com/russellbloxwich/greenkeeper/internal/provider"
)

// ---------------------------------------------------------------------------
// Mock: provider.ProcessHandle
// ---------------------------------------------------------------------------

type mockProcessHandle struct {
	pid      int
	exitCode int
	waitErr  error
	killed   bool
}

func (h *mockProcessHandle) PID() int           { return h.pid }
func (h *mockProcessHandle) Wait() (int, error) { return h.exitCode, h.waitErr }
func (h *mockProcessHandle) Kill() error         { h.killed = true; return nil }

// ---------------------------------------------------------------------------
// Mock: provider.Provider
// ---------------------------------------------------------------------------

type mockProvider struct {
	name      string
	handle    provider.ProcessHandle
	launchErr error
	launched  []model.LaunchParams
}

func (p *mockProvider) Name() string { return p.name }

func (p *mockProvider) Launch(params model.LaunchParams) (provider.ProcessHandle, error) {
	p.launched = append(p.launched, params)
	return p.handle, p.launchErr
}

// ---------------------------------------------------------------------------
// Mock: github.Client
// ---------------------------------------------------------------------------

type mockGHClient struct {
	healthResponses map[string]*model.PRHealthSnapshot
	prListResponses map[string][]github.PRSummary
	username        string
	threads         []model.ReviewThread
}

func (c *mockGHClient) healthKey(owner, repo string, number int) string {
	return fmt.Sprintf("%s/%s/%d", owner, repo, number)
}

func (c *mockGHClient) GetPR(owner, repo string, number int) (*github.PRMetadata, error) {
	return &github.PRMetadata{Number: number}, nil
}

func (c *mockGHClient) GetPRHealth(owner, repo string, number int, _ []string) (*model.PRHealthSnapshot, error) {
	key := c.healthKey(owner, repo, number)
	if h, ok := c.healthResponses[key]; ok {
		return h, nil
	}
	return &model.PRHealthSnapshot{PRState: model.PROpen, Mergeable: model.Mergeable}, nil
}

func (c *mockGHClient) ListUserOpenPRs(owner, repo, _ string) ([]github.PRSummary, error) {
	key := fmt.Sprintf("%s/%s", owner, repo)
	if prs, ok := c.prListResponses[key]; ok {
		return prs, nil
	}
	return nil, nil
}

func (c *mockGHClient) GetUser() (string, error) { return c.username, nil }

func (c *mockGHClient) GetReviewThreads(_, _ string, _ int, _ []string) ([]model.ReviewThread, error) {
	return c.threads, nil
}

func (c *mockGHClient) GetCIJobLogs(_, _ string, _ int64) (string, error) { return "", nil }

func (c *mockGHClient) GetRepoMetadata(owner, repo string) (*github.RepoMeta, error) {
	return &github.RepoMeta{Owner: owner, Repo: repo, DefaultBranch: "main"}, nil
}

// ---------------------------------------------------------------------------
// Mock: WatchStorer
// ---------------------------------------------------------------------------

type mockStore struct {
	entries []model.WatchEntry
	removed []model.WatchKey
	added   []model.WatchEntry
	updated []model.WatchKey
}

func (s *mockStore) Load() ([]model.WatchEntry, error) { return s.entries, nil }
func (s *mockStore) List() ([]model.WatchEntry, error)  { return s.entries, nil }

func (s *mockStore) ListByRepo(repoName string) ([]model.WatchEntry, error) {
	var result []model.WatchEntry
	for _, e := range s.entries {
		if e.RepoName == repoName {
			result = append(result, e)
		}
	}
	return result, nil
}

func (s *mockStore) Add(entry model.WatchEntry) error {
	s.added = append(s.added, entry)
	s.entries = append(s.entries, entry)
	return nil
}

func (s *mockStore) Remove(key model.WatchKey) error {
	s.removed = append(s.removed, key)
	return nil
}

func (s *mockStore) Get(key model.WatchKey) (*model.WatchEntry, error) {
	for _, e := range s.entries {
		if e.WatchKey() == key {
			return &e, nil
		}
	}
	return nil, nil
}

func (s *mockStore) Update(key model.WatchKey, fn func(*model.WatchEntry)) error {
	for i, e := range s.entries {
		if e.WatchKey() == key {
			fn(&s.entries[i])
			s.updated = append(s.updated, key)
			return nil
		}
	}
	return fmt.Errorf("not found: %s #%d", key.RepoName, key.PRNumber)
}

// ---------------------------------------------------------------------------
// Mock: WorktreeManager
// ---------------------------------------------------------------------------

type mockWorktreeManager struct {
	created []string
	removed []string
}

func (m *mockWorktreeManager) Create(repoName string, prNumber int, _ string, _ string) (string, error) {
	path := fmt.Sprintf("/tmp/worktrees/%s/pr-%d", repoName, prNumber)
	m.created = append(m.created, path)
	return path, nil
}

func (m *mockWorktreeManager) Remove(repoName string, prNumber int, _ string) error {
	m.removed = append(m.removed, fmt.Sprintf("%s/pr-%d", repoName, prNumber))
	return nil
}

func (m *mockWorktreeManager) WorktreePath(repoName string, prNumber int) string {
	return fmt.Sprintf("/tmp/worktrees/%s/pr-%d", repoName, prNumber)
}

// ---------------------------------------------------------------------------
// Mock: ProcessTracker
// ---------------------------------------------------------------------------

type mockProcessTracker struct {
	sessions       map[model.WatchKey]*process.TrackedSession
	liveness       map[model.WatchKey]bool
	running        map[model.WatchKey]bool
	killCalled     []model.WatchKey
	killAllCalled  bool
	killAllTimeout time.Duration
	untracked      []model.WatchKey
	tracked        []model.FixSession
	globalActive   int
	repoActive     map[string]int
}

func newMockProcessTracker() *mockProcessTracker {
	return &mockProcessTracker{
		sessions:   make(map[model.WatchKey]*process.TrackedSession),
		liveness:   make(map[model.WatchKey]bool),
		running:    make(map[model.WatchKey]bool),
		repoActive: make(map[string]int),
	}
}

func (m *mockProcessTracker) Track(session model.FixSession, handle provider.ProcessHandle) {
	key := model.WatchKey{RepoName: session.RepoName, PRNumber: session.PRNumber}
	m.sessions[key] = &process.TrackedSession{Session: session, Handle: handle}
	m.tracked = append(m.tracked, session)
}

func (m *mockProcessTracker) Untrack(key model.WatchKey) {
	delete(m.sessions, key)
	m.untracked = append(m.untracked, key)
}

func (m *mockProcessTracker) Get(key model.WatchKey) *process.TrackedSession {
	return m.sessions[key]
}

func (m *mockProcessTracker) ActiveCount() int                     { return m.globalActive }
func (m *mockProcessTracker) ActiveCountForRepo(name string) int   { return m.repoActive[name] }
func (m *mockProcessTracker) IsRunning(key model.WatchKey) bool    { return m.running[key] }
func (m *mockProcessTracker) CheckLiveness(key model.WatchKey) bool { return m.liveness[key] }

func (m *mockProcessTracker) KillSession(key model.WatchKey, _ time.Duration) error {
	m.killCalled = append(m.killCalled, key)
	return nil
}

func (m *mockProcessTracker) KillAll(timeout time.Duration) {
	m.killAllCalled = true
	m.killAllTimeout = timeout
}

func (m *mockProcessTracker) AllSessions() []process.TrackedSession {
	result := make([]process.TrackedSession, 0, len(m.sessions))
	for _, ts := range m.sessions {
		result = append(result, *ts)
	}
	return result
}

func (m *mockProcessTracker) CheckExpired(maxRuntime time.Duration) []model.WatchKey {
	var expired []model.WatchKey
	for key, ts := range m.sessions {
		if time.Since(ts.Session.StartedAt) > maxRuntime {
			expired = append(expired, key)
		}
	}
	return expired
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func testConfig() *config.Config {
	return &config.Config{
		Daemon: config.DaemonConfig{
			PollInterval:      10,
			MaxConcurrent:     2,
			MaxSessionRuntime: 3600,
			LogLevel:          "info",
			AutoWatch:         true,
		},
		Repos: map[string]config.RepoConfig{
			"testowner/testrepo": {Path: "/tmp/testrepo"},
		},
		Providers: map[string]model.ProviderConfig{
			"test": {Name: "test", Command: "echo", InstructionsFile: "test.md"},
		},
		Default: config.DefaultSection{
			Provider:           "test",
			ReviewBotUsernames: []string{"bot"},
		},
	}
}

func newTestDaemon(t *testing.T) (*Daemon, *mockStore, *mockGHClient, *mockWorktreeManager, *mockProcessTracker) {
	t.Helper()
	tmpDir := t.TempDir()

	for _, sub := range []string{"logs", "logs/sessions", "worktrees"} {
		if err := os.MkdirAll(filepath.Join(tmpDir, sub), 0o755); err != nil {
			t.Fatalf("creating directory: %v", err)
		}
	}

	logger, err := NewLogger(filepath.Join(tmpDir, "logs", "daemon.log"))
	if err != nil {
		t.Fatalf("creating test logger: %v", err)
	}

	ms := &mockStore{}
	gh := &mockGHClient{
		healthResponses: make(map[string]*model.PRHealthSnapshot),
		prListResponses: make(map[string][]github.PRSummary),
		username:        "testuser",
	}
	wt := &mockWorktreeManager{}
	pt := newMockProcessTracker()

	mockHandle := &mockProcessHandle{pid: 100}
	mockProv := &mockProvider{name: "test", handle: mockHandle}

	d := &Daemon{
		cfg:       testConfig(),
		store:     ms,
		gh:        gh,
		worktrees: wt,
		procs:     pt,
		providerFactory: func(providers map[string]model.ProviderConfig, _, _ string) (provider.Provider, error) {
			return mockProv, nil
		},
		dataDir:  tmpDir,
		username: "testuser",
		stopCh:   make(chan struct{}),
		logger:   logger,
	}

	t.Cleanup(func() { d.logger.Close() })
	return d, ms, gh, wt, pt
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestLoggerWritesJSONL(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "test.log")

	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.SetLevel(LevelDebug)
	logger.Info("test message", RepoField("myrepo"), PRField(42))
	logger.Warn("warning msg", EventField("test_event"))
	logger.Error("error msg", ErrField(fmt.Errorf("something broke")))
	logger.Debug("debug msg")
	logger.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("reading log file: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 log lines, got %d", len(lines))
	}

	for i, line := range lines {
		var entry map[string]interface{}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line %d: invalid JSON: %v\n  content: %s", i, err, line)
		}
		for _, required := range []string{"ts", "level", "msg"} {
			if _, ok := entry[required]; !ok {
				t.Errorf("line %d: missing %q field", i, required)
			}
		}
	}

	var first map[string]interface{}
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if first["level"] != "info" {
		t.Errorf("first line level: got %v, want info", first["level"])
	}
	if first["repo"] != "myrepo" {
		t.Errorf("first line repo: got %v, want myrepo", first["repo"])
	}
	if first["pr"] != float64(42) {
		t.Errorf("first line pr: got %v, want 42", first["pr"])
	}
}

func TestLoggerRotation(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "test.log")

	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.maxSize = 1024 // 1 KB threshold for fast rotation

	for i := 0; i < 200; i++ {
		logger.Info("Padded log message for rotation test purposes with some extra data",
			Field("iteration", i), Field("extra", "padding-value-for-size"))
	}
	logger.Close()

	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		t.Error("main log file should exist after rotation")
	}
	if _, err := os.Stat(logPath + ".1"); os.IsNotExist(err) {
		t.Error("rotated log file .1 should exist")
	}

	// The current file should be smaller than the threshold (freshly rotated).
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("stat main log: %v", err)
	}
	if info.Size() > 2048 {
		t.Errorf("main log after rotation is %d bytes, expected < 2048", info.Size())
	}
}

func TestLoggerLevelFiltering(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "test.log")

	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.SetLevel(LevelWarn)
	logger.Debug("should be filtered")
	logger.Info("should be filtered")
	logger.Warn("should appear")
	logger.Error("should appear")
	logger.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("reading log: %v", err)
	}
	content := string(data)

	if strings.Contains(content, "should be filtered") {
		t.Error("debug/info messages should be filtered at warn level")
	}
	if !strings.Contains(content, "should appear") {
		t.Error("warn/error messages should pass through at warn level")
	}
}

func TestCleanupHandlesDeadSessions(t *testing.T) {
	d, ms, gh, wt, pt := newTestDaemon(t)

	key := model.WatchKey{RepoName: "testowner/testrepo", PRNumber: 1}
	handle := &mockProcessHandle{pid: 123, exitCode: 0}
	pt.sessions[key] = &process.TrackedSession{
		Session: model.FixSession{
			ID:        "session-1",
			RepoName:  "testowner/testrepo",
			PRNumber:  1,
			StartedAt: time.Now().Add(-10 * time.Minute),
			Status:    model.SessionRunning,
		},
		Handle: handle,
	}
	pt.liveness[key] = false

	ms.entries = []model.WatchEntry{
		{RepoName: "testowner/testrepo", PRNumber: 1, Branch: "fix-1", BaseBranch: "main"},
	}

	// PR is fully clean after the fix session.
	gh.healthResponses["testowner/testrepo/1"] = &model.PRHealthSnapshot{
		PRState:   model.PROpen,
		Mergeable: model.Mergeable,
	}

	d.cleanupFinished()

	if len(ms.removed) != 1 || ms.removed[0] != key {
		t.Errorf("expected store.Remove(%v), got %v", key, ms.removed)
	}
	if len(wt.removed) != 1 {
		t.Errorf("expected worktree.Remove called once, got %d", len(wt.removed))
	}
	if len(pt.untracked) != 1 || pt.untracked[0] != key {
		t.Errorf("expected Untrack(%v), got %v", key, pt.untracked)
	}
}

func TestCleanupKillsExpiredSessions(t *testing.T) {
	d, _, _, _, pt := newTestDaemon(t)
	d.cfg.Daemon.MaxSessionRuntime = 60

	key := model.WatchKey{RepoName: "testowner/testrepo", PRNumber: 2}
	pt.sessions[key] = &process.TrackedSession{
		Session: model.FixSession{
			ID:        "session-2",
			RepoName:  "testowner/testrepo",
			PRNumber:  2,
			StartedAt: time.Now().Add(-2 * time.Minute),
			Status:    model.SessionRunning,
		},
		Handle: &mockProcessHandle{pid: 456},
	}
	pt.liveness[key] = true

	d.cleanupFinished()

	if len(pt.killCalled) != 1 || pt.killCalled[0] != key {
		t.Errorf("expected KillSession(%v), got %v", key, pt.killCalled)
	}
	if len(pt.untracked) != 1 || pt.untracked[0] != key {
		t.Errorf("expected Untrack(%v), got %v", key, pt.untracked)
	}
}

func TestWatchlistSkipsActiveSessions(t *testing.T) {
	d, ms, gh, _, pt := newTestDaemon(t)

	ms.entries = []model.WatchEntry{
		{RepoName: "testowner/testrepo", PRNumber: 1, Branch: "fix-1", BaseBranch: "main", Title: "Fix 1"},
		{RepoName: "testowner/testrepo", PRNumber: 2, Branch: "fix-2", BaseBranch: "main", Title: "Fix 2"},
	}

	// PR 1 has an active session.
	pt.running[model.WatchKey{RepoName: "testowner/testrepo", PRNumber: 1}] = true

	// PR 2 needs fixing.
	gh.healthResponses["testowner/testrepo/2"] = &model.PRHealthSnapshot{
		PRState:    model.PROpen,
		Mergeable:  model.Mergeable,
		CIFailures: 1,
		CITotal:    5,
	}

	d.processWatchlistEntries("testowner/testrepo")

	if len(pt.tracked) != 1 {
		t.Fatalf("expected 1 session launched, got %d", len(pt.tracked))
	}
	if pt.tracked[0].PRNumber != 2 {
		t.Errorf("expected session for PR 2, got PR %d", pt.tracked[0].PRNumber)
	}
}

func TestWatchlistRemovesClosedPRs(t *testing.T) {
	d, ms, gh, wt, _ := newTestDaemon(t)

	ms.entries = []model.WatchEntry{
		{RepoName: "testowner/testrepo", PRNumber: 3, Branch: "fix-3", BaseBranch: "main", Title: "Fix 3"},
	}

	gh.healthResponses["testowner/testrepo/3"] = &model.PRHealthSnapshot{
		PRState: model.PRMerged,
	}

	d.processWatchlistEntries("testowner/testrepo")

	key := model.WatchKey{RepoName: "testowner/testrepo", PRNumber: 3}
	if len(ms.removed) != 1 || ms.removed[0] != key {
		t.Errorf("expected store.Remove(%v), got %v", key, ms.removed)
	}
	if len(wt.removed) != 1 {
		t.Errorf("expected worktree.Remove called once, got %d", len(wt.removed))
	}
}

func TestConcurrencyLimitsEnforced(t *testing.T) {
	t.Run("global limit", func(t *testing.T) {
		d, ms, gh, _, pt := newTestDaemon(t)
		d.cfg.Daemon.MaxConcurrent = 2
		pt.globalActive = 2

		ms.entries = []model.WatchEntry{
			{RepoName: "testowner/testrepo", PRNumber: 10, Branch: "fix-10", BaseBranch: "main", Title: "Fix 10"},
		}
		gh.healthResponses["testowner/testrepo/10"] = &model.PRHealthSnapshot{
			PRState:    model.PROpen,
			Mergeable:  model.Mergeable,
			CIFailures: 1,
			CITotal:    5,
		}

		d.processWatchlistEntries("testowner/testrepo")

		if len(pt.tracked) > 0 {
			t.Error("should not launch session when at global concurrency limit")
		}
	})

	t.Run("per-repo limit", func(t *testing.T) {
		d, ms, gh, _, pt := newTestDaemon(t)
		d.cfg.Daemon.MaxConcurrent = 10
		d.cfg.Repos["testowner/testrepo"] = config.RepoConfig{
			Path:          "/tmp/testrepo",
			MaxConcurrent: 1,
		}
		pt.globalActive = 1
		pt.repoActive["testowner/testrepo"] = 1

		ms.entries = []model.WatchEntry{
			{RepoName: "testowner/testrepo", PRNumber: 11, Branch: "fix-11", BaseBranch: "main", Title: "Fix 11"},
		}
		gh.healthResponses["testowner/testrepo/11"] = &model.PRHealthSnapshot{
			PRState:    model.PROpen,
			Mergeable:  model.Mergeable,
			CIFailures: 1,
			CITotal:    5,
		}

		d.processWatchlistEntries("testowner/testrepo")

		if len(pt.tracked) > 0 {
			t.Error("should not launch session when at per-repo concurrency limit")
		}
	})
}

func TestGracefulShutdown(t *testing.T) {
	d, _, _, _, pt := newTestDaemon(t)

	d.shutdown()

	if !pt.killAllCalled {
		t.Error("expected KillAll to be called during shutdown")
	}
	if pt.killAllTimeout != 30*time.Second {
		t.Errorf("expected KillAll timeout 30s, got %v", pt.killAllTimeout)
	}
}

func TestAutoWatchRespectsDisabled(t *testing.T) {
	d, ms, gh, _, _ := newTestDaemon(t)
	d.cfg.Daemon.AutoWatch = false

	// Set up PR data that would trigger auto-watch if it ran
	gh.prListResponses["testowner/testrepo"] = []github.PRSummary{
		{Number: 10, Title: "Failing PR", HeadBranch: "fix-10", BaseBranch: "main"},
	}
	gh.healthResponses["testowner/testrepo/10"] = &model.PRHealthSnapshot{
		PRState:    model.PROpen,
		Mergeable:  model.Mergeable,
		CIFailures: 1,
		CITotal:    5,
	}

	d.tick()

	if len(ms.added) > 0 {
		t.Errorf("expected no entries added when auto_watch is false, got %d", len(ms.added))
	}
}

func TestStalePIDFileHandling(t *testing.T) {
	d, _, _, _, _ := newTestDaemon(t)
	pidPath := filepath.Join(d.dataDir, "daemon.pid")

	// Write a stale PID file with a non-existent process
	stalePID := 4194304
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d", stalePID)), 0644); err != nil {
		t.Fatal(err)
	}

	// Verify the stale PID is not running
	if err := syscall.Kill(stalePID, 0); err == nil {
		t.Skip("PID 4194304 unexpectedly corresponds to a running process")
	}

	// Run the daemon with an immediately-cancelled context.
	// The daemon overwrites the stale PID file and cleans up on exit.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := d.Run(ctx)
	d.Stop() // unblock signal handler goroutine

	if err != context.Canceled {
		t.Errorf("expected context.Canceled, got %v", err)
	}

	// After daemon shutdown, the PID file should be removed (deferred os.Remove in Run)
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Error("PID file should be removed after daemon shutdown")
	}
}
