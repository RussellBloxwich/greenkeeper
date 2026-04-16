package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/store"
)

func TestVersionCommand(t *testing.T) {
	Version = "1.2.3"
	Commit = "abc123"
	BuildDate = "2025-01-01"
	defer func() {
		Version = "dev"
		Commit = "unknown"
		BuildDate = "unknown"
	}()

	var stdout, stderr bytes.Buffer
	code := Run([]string{"version"}, &stdout, &stderr)

	if code != 0 {
		t.Errorf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "1.2.3") {
		t.Errorf("expected version in output, got: %s", out)
	}
	if !strings.Contains(out, "abc123") {
		t.Errorf("expected commit in output, got: %s", out)
	}
	if !strings.Contains(out, "2025-01-01") {
		t.Errorf("expected build date in output, got: %s", out)
	}
}

func TestVersionCommandJSON(t *testing.T) {
	Version = "2.0.0"
	Commit = "def456"
	BuildDate = "2025-06-15"
	defer func() {
		Version = "dev"
		Commit = "unknown"
		BuildDate = "unknown"
	}()

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--json", "version"}, &stdout, &stderr)

	if code != 0 {
		t.Errorf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, `"version"`) || !strings.Contains(out, "2.0.0") {
		t.Errorf("expected JSON version output, got: %s", out)
	}
}

func TestUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"nonexistent"}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}

	errOut := stderr.String()
	if !strings.Contains(errOut, "Unknown command") {
		t.Errorf("expected unknown command error, got: %s", errOut)
	}
}

func TestNoArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("expected exit code 1 for no args, got %d", code)
	}

	out := stdout.String()
	if !strings.Contains(out, "greenkeeper") {
		t.Errorf("expected usage output, got: %s", out)
	}
}

func TestHelpOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--help"}, &stdout, &stderr)

	if code != 0 {
		t.Errorf("expected exit code 0, got %d", code)
	}

	out := stdout.String()
	expectedCommands := []string{
		"init", "watch", "unwatch", "list", "status",
		"daemon", "logs", "repo", "config", "clean", "version",
	}
	for _, cmd := range expectedCommands {
		if !strings.Contains(out, cmd) {
			t.Errorf("help output missing command %q in:\n%s", cmd, out)
		}
	}

	if !strings.Contains(out, "--config") {
		t.Errorf("help output missing --config flag")
	}
	if !strings.Contains(out, "--json") {
		t.Errorf("help output missing --json flag")
	}
}

func TestHelpCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"help"}, &stdout, &stderr)

	if code != 0 {
		t.Errorf("expected exit code 0, got %d", code)
	}

	out := stdout.String()
	if !strings.Contains(out, "greenkeeper") {
		t.Errorf("expected usage output, got: %s", out)
	}
}

func TestResolveRepoFromFlag(t *testing.T) {
	cfg := &config.Config{
		Repos: map[string]config.RepoConfig{
			"myrepo": {
				Path:     "/tmp/myrepo",
				Owner:    "owner",
				Repo:     "myrepo",
				Provider: "claude",
			},
		},
	}

	repo, err := resolveRepo(cfg, "myrepo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if repo.Name != "myrepo" {
		t.Errorf("expected name 'myrepo', got %q", repo.Name)
	}
	if repo.Owner != "owner" {
		t.Errorf("expected owner 'owner', got %q", repo.Owner)
	}
	if repo.Repo != "myrepo" {
		t.Errorf("expected repo 'myrepo', got %q", repo.Repo)
	}
	if repo.Path != "/tmp/myrepo" {
		t.Errorf("expected path '/tmp/myrepo', got %q", repo.Path)
	}
	if repo.Provider != "claude" {
		t.Errorf("expected provider 'claude', got %q", repo.Provider)
	}
}

func TestResolveRepoFromFlagLegacyFormat(t *testing.T) {
	cfg := &config.Config{
		Repos: map[string]config.RepoConfig{
			"owner/myrepo": {
				Path:     "/tmp/myrepo",
				Provider: "claude",
			},
		},
	}

	repo, err := resolveRepo(cfg, "owner/myrepo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if repo.Name != "owner/myrepo" {
		t.Errorf("expected name 'owner/myrepo', got %q", repo.Name)
	}
	if repo.Owner != "owner" {
		t.Errorf("expected owner 'owner', got %q", repo.Owner)
	}
	if repo.Repo != "myrepo" {
		t.Errorf("expected repo 'myrepo', got %q", repo.Repo)
	}
}

func TestResolveRepoNotFound(t *testing.T) {
	cfg := &config.Config{
		Repos: map[string]config.RepoConfig{},
	}

	_, err := resolveRepo(cfg, "nonexistent/repo")
	if err == nil {
		t.Fatal("expected error for nonexistent repo")
	}
	if !strings.Contains(err.Error(), "not registered") {
		t.Errorf("expected 'not registered' in error, got: %v", err)
	}
}

func TestColorDetectionNoColorFlag(t *testing.T) {
	if detectColor(os.Stdout, true) {
		t.Error("expected color disabled with --no-color flag")
	}
}

func TestColorDetectionNoColorEnv(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	if detectColor(os.Stdout, false) {
		t.Error("expected color disabled with NO_COLOR env")
	}
}

func TestColorDetectionNonFile(t *testing.T) {
	var buf bytes.Buffer
	if detectColor(&buf, false) {
		t.Error("expected color disabled for non-file writer")
	}
}

func TestParseGlobalFlags(t *testing.T) {
	opts, rest := parseGlobalFlags([]string{
		"--config", "/tmp/cfg.toml",
		"--no-color",
		"--json",
		"watch",
		"42",
		"--repo", "owner/repo",
	})

	if opts.ConfigPath != "/tmp/cfg.toml" {
		t.Errorf("expected config path '/tmp/cfg.toml', got %q", opts.ConfigPath)
	}
	if !opts.NoColor {
		t.Error("expected NoColor to be true")
	}
	if !opts.JSON {
		t.Error("expected JSON to be true")
	}
	if len(rest) != 4 || rest[0] != "watch" {
		t.Errorf("unexpected remaining args: %v", rest)
	}
}

func TestParseGlobalFlagsDataDir(t *testing.T) {
	opts, rest := parseGlobalFlags([]string{
		"--data-dir", "/tmp/data",
		"--log-level", "debug",
		"status",
	})

	if opts.DataDir != "/tmp/data" {
		t.Errorf("expected data dir '/tmp/data', got %q", opts.DataDir)
	}
	if opts.LogLevel != "debug" {
		t.Errorf("expected log level 'debug', got %q", opts.LogLevel)
	}
	if len(rest) != 1 || rest[0] != "status" {
		t.Errorf("unexpected remaining args: %v", rest)
	}
}

func TestExtractFlag(t *testing.T) {
	value, rest := extractFlag([]string{"42", "--repo", "owner/repo", "--dry-run"}, "--repo")
	if value != "owner/repo" {
		t.Errorf("expected 'owner/repo', got %q", value)
	}
	if len(rest) != 2 || rest[0] != "42" || rest[1] != "--dry-run" {
		t.Errorf("unexpected remaining args: %v", rest)
	}
}

func TestExtractBoolFlag(t *testing.T) {
	found, rest := extractBoolFlag([]string{"42", "--dry-run", "--repo"}, "--dry-run")
	if !found {
		t.Error("expected flag to be found")
	}
	if len(rest) != 2 || rest[0] != "42" || rest[1] != "--repo" {
		t.Errorf("unexpected remaining args: %v", rest)
	}
}

func TestParseGitHubRemote(t *testing.T) {
	tests := []struct {
		url   string
		owner string
		repo  string
		ok    bool
	}{
		{"git@github.com:owner/repo.git", "owner", "repo", true},
		{"https://github.com/owner/repo.git", "owner", "repo", true},
		{"https://github.com/owner/repo", "owner", "repo", true},
		{"git@github.com:owner/repo", "owner", "repo", true},
		{"https://gitlab.com/owner/repo", "", "", false},
		{"not-a-url", "", "", false},
	}

	for _, tt := range tests {
		owner, repo, ok := parseGitHubRemote(tt.url)
		if ok != tt.ok {
			t.Errorf("parseGitHubRemote(%q): ok=%v, want %v", tt.url, ok, tt.ok)
		}
		if owner != tt.owner {
			t.Errorf("parseGitHubRemote(%q): owner=%q, want %q", tt.url, owner, tt.owner)
		}
		if repo != tt.repo {
			t.Errorf("parseGitHubRemote(%q): repo=%q, want %q", tt.url, repo, tt.repo)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 10); got != "short" {
		t.Errorf("expected 'short', got %q", got)
	}
	if got := truncate("a very long string here", 10); got != "a very ..." {
		t.Errorf("expected 'a very ...', got %q", got)
	}
}

func TestInitCreatesValidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "init", "--yes"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s; stdout: %s", code, stderr.String(), stdout.String())
	}

	cfgPath := filepath.Join(tmpDir, "config.toml")
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		t.Fatal("config.toml not created")
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("failed to load created config: %v", err)
	}

	if len(cfg.Providers) < 2 {
		t.Errorf("expected at least 2 built-in providers, got %d", len(cfg.Providers))
	}
	if cfg.Default.Provider == "" {
		t.Error("expected a default provider to be set")
	}

	for _, sub := range []string{"logs", "logs/sessions", "worktrees"} {
		if _, err := os.Stat(filepath.Join(tmpDir, sub)); os.IsNotExist(err) {
			t.Errorf("expected directory %s to be created", sub)
		}
	}
}

func TestWatchErrorsOnUnregisteredRepo(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := config.DefaultConfig()
	if err := config.Save(cfg, filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "watch", "42", "--repo", "nonexistent/repo"}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}

	errOut := stderr.String()
	if !strings.Contains(errOut, "not registered") {
		t.Errorf("expected 'not registered' error, got: %s", errOut)
	}
}

func TestListRepoFilters(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := config.DefaultConfig()
	cfg.Repos["alpha/repo1"] = config.RepoConfig{Path: "/tmp/repo1"}
	cfg.Repos["beta/repo2"] = config.RepoConfig{Path: "/tmp/repo2"}
	if err := config.Save(cfg, filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	ws := store.New(filepath.Join(tmpDir, "watchlist.json"))
	for _, e := range []model.WatchEntry{
		{RepoName: "alpha/repo1", PRNumber: 1, Branch: "fix-1", BaseBranch: "main", Title: "Fix 1", AddedAt: time.Now()},
		{RepoName: "alpha/repo1", PRNumber: 2, Branch: "fix-2", BaseBranch: "main", Title: "Fix 2", AddedAt: time.Now()},
		{RepoName: "beta/repo2", PRNumber: 3, Branch: "fix-3", BaseBranch: "main", Title: "Fix 3", AddedAt: time.Now()},
	} {
		if err := ws.Add(e); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "--json", "list", "--repo", "alpha/repo1"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	var entries []listEntry
	if err := json.Unmarshal(stdout.Bytes(), &entries); err != nil {
		t.Fatalf("JSON decode: %v; output: %s", err, stdout.String())
	}

	if len(entries) != 2 {
		t.Fatalf("expected 2 entries for alpha/repo1, got %d", len(entries))
	}
	for _, e := range entries {
		if e.RepoName != "alpha/repo1" {
			t.Errorf("unexpected repo in filtered list: %s", e.RepoName)
		}
	}
}

func TestDaemonStatusRunning(t *testing.T) {
	tmpDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(tmpDir, "daemon.pid"), []byte(strconv.Itoa(os.Getpid())), 0644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "daemon", "status"}, &stdout, &stderr)

	if code != 0 {
		t.Errorf("expected exit code 0 when daemon running, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "running") {
		t.Errorf("expected 'running' in output, got: %s", out)
	}
}

func TestDaemonStatusStopped(t *testing.T) {
	tmpDir := t.TempDir()

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "daemon", "status"}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("expected exit code 1 when daemon stopped, got %d", code)
	}

	errOut := stderr.String()
	if !strings.Contains(errOut, "not running") {
		t.Errorf("expected 'not running' in output, got: %s", errOut)
	}
}

func TestLogsDefaultsToDaemonLog(t *testing.T) {
	tmpDir := t.TempDir()

	logDir := filepath.Join(tmpDir, "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	logContent := `{"ts":"2025-01-01T00:00:00Z","level":"info","msg":"test daemon message"}` + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "daemon.jsonl"), []byte(logContent), 0644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "logs"}, &stdout, &stderr)

	if code != 0 {
		t.Errorf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "test daemon message") {
		t.Errorf("expected daemon log content in output, got: %s", out)
	}
}

func TestConfigSetUpdatesFile(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := config.DefaultConfig()
	cfgPath := filepath.Join(tmpDir, "config.toml")
	if err := config.Save(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "config", "set", "daemon.poll_interval", "60"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	updated, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("failed to reload config: %v", err)
	}

	if updated.Daemon.PollInterval != 60 {
		t.Errorf("PollInterval = %d, want 60", updated.Daemon.PollInterval)
	}
}

func TestCleanDryRunDoesNotModify(t *testing.T) {
	tmpDir := t.TempDir()

	if err := config.Save(config.DefaultConfig(), filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	staleDir := filepath.Join(tmpDir, "worktrees", "stale-repo", "pr-1")
	if err := os.MkdirAll(staleDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "file.txt"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "clean", "--dry-run"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	if _, err := os.Stat(staleDir); os.IsNotExist(err) {
		t.Error("dry-run should not have removed the worktree")
	}

	out := stdout.String()
	if !strings.Contains(out, "Would remove") {
		t.Errorf("expected 'Would remove' in dry-run output, got: %s", out)
	}
}

func TestNoColorSuppressesANSI(t *testing.T) {
	tmpDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(tmpDir, "daemon.pid"), []byte(strconv.Itoa(os.Getpid())), 0644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "--no-color", "daemon", "status"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	if strings.Contains(out, "\033[") {
		t.Errorf("expected no ANSI escape codes with --no-color, got: %q", out)
	}
	if !strings.Contains(out, "running") {
		t.Errorf("expected 'running' in output, got: %s", out)
	}
}

func TestRepoAddRejectsNonGitDir(t *testing.T) {
	tmpDir := t.TempDir()
	nonGitDir := t.TempDir()

	if err := config.Save(config.DefaultConfig(), filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "repo", "add", "--yes", nonGitDir}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("expected exit code 1 for non-git dir, got %d", code)
	}

	errOut := stderr.String()
	if !strings.Contains(errOut, "not a git repository") {
		t.Errorf("expected 'not a git repository' error, got: %s", errOut)
	}
}

func TestListSortedRepoOrder(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := config.DefaultConfig()
	cfg.Repos["zulu/repo"] = config.RepoConfig{Path: "/tmp/zulu"}
	cfg.Repos["alpha/repo"] = config.RepoConfig{Path: "/tmp/alpha"}
	cfg.Repos["mike/repo"] = config.RepoConfig{Path: "/tmp/mike"}
	if err := config.Save(cfg, filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	ws := store.New(filepath.Join(tmpDir, "watchlist.json"))
	for _, e := range []model.WatchEntry{
		{RepoName: "zulu/repo", PRNumber: 1, Branch: "fix-z", BaseBranch: "main", Title: "Z", AddedAt: time.Now()},
		{RepoName: "alpha/repo", PRNumber: 2, Branch: "fix-a", BaseBranch: "main", Title: "A", AddedAt: time.Now()},
		{RepoName: "mike/repo", PRNumber: 3, Branch: "fix-m", BaseBranch: "main", Title: "M", AddedAt: time.Now()},
	} {
		if err := ws.Add(e); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "--no-color", "list"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	alphaIdx := strings.Index(out, "alpha/repo")
	mikeIdx := strings.Index(out, "mike/repo")
	zuluIdx := strings.Index(out, "zulu/repo")

	if alphaIdx < 0 || mikeIdx < 0 || zuluIdx < 0 {
		t.Fatalf("expected all repos in output, got: %s", out)
	}
	if alphaIdx >= mikeIdx || mikeIdx >= zuluIdx {
		t.Errorf("repos not in sorted order: alpha@%d, mike@%d, zulu@%d\noutput: %s", alphaIdx, mikeIdx, zuluIdx, out)
	}
}

func TestRepoListSortedOrder(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := config.DefaultConfig()
	cfg.Repos["zulu"] = config.RepoConfig{Path: "/tmp/zulu", Owner: "o", Repo: "zulu"}
	cfg.Repos["alpha"] = config.RepoConfig{Path: "/tmp/alpha", Owner: "o", Repo: "alpha"}
	cfg.Repos["mike"] = config.RepoConfig{Path: "/tmp/mike", Owner: "o", Repo: "mike"}
	if err := config.Save(cfg, filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "--no-color", "repo", "list"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	alphaIdx := strings.Index(out, "alpha")
	mikeIdx := strings.Index(out, "mike")
	zuluIdx := strings.Index(out, "zulu")

	if alphaIdx < 0 || mikeIdx < 0 || zuluIdx < 0 {
		t.Fatalf("expected all repos in output, got: %s", out)
	}
	if alphaIdx >= mikeIdx || mikeIdx >= zuluIdx {
		t.Errorf("repos not in sorted order: alpha@%d, mike@%d, zulu@%d\noutput: %s", alphaIdx, mikeIdx, zuluIdx, out)
	}
}

func TestListHeadersAllCaps(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := config.DefaultConfig()
	cfg.Repos["test/repo"] = config.RepoConfig{Path: "/tmp/test"}
	if err := config.Save(cfg, filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	ws := store.New(filepath.Join(tmpDir, "watchlist.json"))
	if err := ws.Add(model.WatchEntry{RepoName: "test/repo", PRNumber: 1, Branch: "fix", BaseBranch: "main", Title: "T", AddedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "--no-color", "list"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	for _, hdr := range []string{"PR", "BRANCH", "CI", "SESSION"} {
		if !strings.Contains(out, hdr) {
			t.Errorf("expected ALL CAPS header %q in output:\n%s", hdr, out)
		}
	}
}

func TestLogsFramingHeader(t *testing.T) {
	tmpDir := t.TempDir()

	logDir := filepath.Join(tmpDir, "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	logContent := `{"ts":"2025-01-01T00:00:00Z","level":"info","msg":"test message"}` + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "daemon.jsonl"), []byte(logContent), 0644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "--no-color", "logs", "--lines", "10"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "-- daemon.jsonl (last 10 lines) --") {
		t.Errorf("expected framing header in output, got: %s", out)
	}
}

func TestCleanDryRunPrefix(t *testing.T) {
	tmpDir := t.TempDir()

	if err := config.Save(config.DefaultConfig(), filepath.Join(tmpDir, "config.toml")); err != nil {
		t.Fatal(err)
	}

	staleDir := filepath.Join(tmpDir, "worktrees", "stale-repo", "pr-1")
	if err := os.MkdirAll(staleDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "file.txt"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--data-dir", tmpDir, "--no-color", "clean", "--dry-run"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr: %s", code, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "(dry-run)") {
		t.Errorf("expected '(dry-run)' prefix in output, got: %s", out)
	}
	if !strings.Contains(out, "Would remove") {
		t.Errorf("expected 'Would remove' in summary, got: %s", out)
	}
}

func TestPerCommandHelp(t *testing.T) {
	tests := []struct {
		cmd      string
		wantText string
	}{
		{"watch", "watch"},
		{"unwatch", "unwatch"},
		{"list", "list"},
		{"daemon", "daemon"},
		{"logs", "logs"},
		{"config", "config"},
	}
	for _, tt := range tests {
		t.Run(tt.cmd, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run([]string{tt.cmd, "--help"}, &stdout, &stderr)

			if code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr: %s", code, stderr.String())
			}

			out := stdout.String()
			if !strings.Contains(out, tt.wantText) {
				t.Errorf("output missing %q:\n%s", tt.wantText, out)
			}
			if !strings.Contains(out, "Usage:") {
				t.Errorf("output missing 'Usage:' line:\n%s", out)
			}
		})
	}
}

func TestWarnIconExists(t *testing.T) {
	app := &App{color: false}
	icon := app.WarnIcon()
	if icon != "!" {
		t.Errorf("expected '!' for WarnIcon without color, got %q", icon)
	}

	app.color = true
	icon = app.WarnIcon()
	if !strings.Contains(icon, "!") {
		t.Errorf("expected '!' in colored WarnIcon, got %q", icon)
	}
	if !strings.Contains(icon, "\033[") {
		t.Errorf("expected ANSI code in colored WarnIcon, got %q", icon)
	}
}

func TestParsePRRef(t *testing.T) {
	tests := []struct {
		input   string
		want    PRRef
		wantErr bool
	}{
		{"42", PRRef{Number: 42}, false},
		{"https://github.com/acme/app/pull/123", PRRef{Number: 123, Owner: "acme", Repo: "app"}, false},
		{"https://github.com/acme/app/pull/123/", PRRef{Number: 123, Owner: "acme", Repo: "app"}, false},
		// Trailing path segments (GitHub tabs)
		{"https://github.com/acme/app/pull/123/files", PRRef{Number: 123, Owner: "acme", Repo: "app"}, false},
		{"https://github.com/acme/app/pull/123/commits", PRRef{Number: 123, Owner: "acme", Repo: "app"}, false},
		// Query strings and fragments
		{"https://github.com/acme/app/pull/123?tab=checks", PRRef{Number: 123, Owner: "acme", Repo: "app"}, false},
		{"https://github.com/acme/app/pull/123#issuecomment-456", PRRef{Number: 123, Owner: "acme", Repo: "app"}, false},
		{"https://github.com/acme/app/pull/123/files?w=1#diff-abc", PRRef{Number: 123, Owner: "acme", Repo: "app"}, false},
		// Leading/trailing whitespace
		{"  42  ", PRRef{Number: 42}, false},
		// owner/repo#N shorthand
		{"acme/app#99", PRRef{Number: 99, Owner: "acme", Repo: "app"}, false},
		// Error cases
		{"0", PRRef{}, true},
		{"-5", PRRef{}, true},
		{"notanumber", PRRef{}, true},
		{"acme/app#notanumber", PRRef{}, true},
		{"https://github.com/bad-url", PRRef{}, true},
	}
	for _, tt := range tests {
		got, err := parsePRRef(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("parsePRRef(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			continue
		}
		if !tt.wantErr && got != tt.want {
			t.Errorf("parsePRRef(%q) = %+v, want %+v", tt.input, got, tt.want)
		}
	}
}
