package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Daemon.PollInterval != 300 {
		t.Errorf("PollInterval = %d, want 300", cfg.Daemon.PollInterval)
	}
	if cfg.Daemon.MaxConcurrent != 2 {
		t.Errorf("MaxConcurrent = %d, want 2", cfg.Daemon.MaxConcurrent)
	}
	if cfg.Daemon.MaxSessionRuntime != 32400 {
		t.Errorf("MaxSessionRuntime = %d, want 32400", cfg.Daemon.MaxSessionRuntime)
	}
	if cfg.Daemon.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.Daemon.LogLevel, "info")
	}
	if !cfg.Daemon.AutoWatch {
		t.Error("AutoWatch = false, want true")
	}

	if len(cfg.Providers) != 2 {
		t.Fatalf("Providers count = %d, want 2", len(cfg.Providers))
	}
	claude := cfg.Providers["claude"]
	if claude.Command != "claude" {
		t.Errorf("claude.Command = %q, want %q", claude.Command, "claude")
	}
	if claude.InstructionsFile != "greenkeeper.md" {
		t.Errorf("claude.InstructionsFile = %q, want %q", claude.InstructionsFile, "greenkeeper.md")
	}
	if len(claude.Capabilities) != 4 {
		t.Errorf("claude.Capabilities count = %d, want 4", len(claude.Capabilities))
	}

	codex := cfg.Providers["codex"]
	if codex.Command != "codex" {
		t.Errorf("codex.Command = %q, want %q", codex.Command, "codex")
	}
	if codex.InstructionsFile != "AGENTS.md" {
		t.Errorf("codex.InstructionsFile = %q, want %q", codex.InstructionsFile, "AGENTS.md")
	}

	if cfg.Default.Provider != "claude" {
		t.Errorf("Default.Provider = %q, want %q", cfg.Default.Provider, "claude")
	}
	if len(cfg.Default.ReviewBotUsernames) != 1 || cfg.Default.ReviewBotUsernames[0] != "cursor" {
		t.Errorf("Default.ReviewBotUsernames = %v, want [cursor]", cfg.Default.ReviewBotUsernames)
	}

	if cfg.Repos == nil {
		t.Error("Repos is nil, want empty map")
	}
	if len(cfg.Repos) != 0 {
		t.Errorf("Repos count = %d, want 0", len(cfg.Repos))
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
[daemon]
poll_interval = 60
max_concurrent = 4
log_level = "debug"

[naming]
commit_style = "conventional commits"
voice = "terse"

[default]
provider = "codex"
review_bot_usernames = ["bot1", "bot2"]

[repos.myapp]
path = "/tmp/myapp"
provider = "claude"
max_concurrent = 1
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing test config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Daemon.PollInterval != 60 {
		t.Errorf("PollInterval = %d, want 60", cfg.Daemon.PollInterval)
	}
	if cfg.Daemon.MaxConcurrent != 4 {
		t.Errorf("MaxConcurrent = %d, want 4", cfg.Daemon.MaxConcurrent)
	}
	if cfg.Daemon.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want %q", cfg.Daemon.LogLevel, "debug")
	}

	// Fields not in TOML should preserve defaults
	if !cfg.Daemon.AutoWatch {
		t.Error("AutoWatch = false, want true (default preserved)")
	}
	if cfg.Daemon.MaxSessionRuntime != 32400 {
		t.Errorf("MaxSessionRuntime = %d, want 32400 (default preserved)", cfg.Daemon.MaxSessionRuntime)
	}

	if cfg.Naming.CommitStyle != "conventional commits" {
		t.Errorf("Naming.CommitStyle = %q, want %q", cfg.Naming.CommitStyle, "conventional commits")
	}
	if cfg.Naming.Voice != "terse" {
		t.Errorf("Naming.Voice = %q, want %q", cfg.Naming.Voice, "terse")
	}
	if cfg.Default.Provider != "codex" {
		t.Errorf("Default.Provider = %q, want %q", cfg.Default.Provider, "codex")
	}
	if len(cfg.Default.ReviewBotUsernames) != 2 {
		t.Errorf("Default.ReviewBotUsernames = %v, want [bot1 bot2]", cfg.Default.ReviewBotUsernames)
	}

	rc, ok := cfg.Repos["myapp"]
	if !ok {
		t.Fatal("missing myapp repo")
	}
	if rc.Path != "/tmp/myapp" {
		t.Errorf("myapp.Path = %q, want %q", rc.Path, "/tmp/myapp")
	}
	if rc.Provider != "claude" {
		t.Errorf("myapp.Provider = %q, want %q", rc.Provider, "claude")
	}
	if rc.MaxConcurrent != 1 {
		t.Errorf("myapp.MaxConcurrent = %d, want 1", rc.MaxConcurrent)
	}

	// Built-in providers should survive when the file has no [providers] section
	if _, ok := cfg.Providers["claude"]; !ok {
		t.Error("claude provider missing after load")
	}
	if _, ok := cfg.Providers["codex"]; !ok {
		t.Error("codex provider missing after load")
	}
}

func TestLoadInvalidTOML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("this is not valid toml [[["), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load() expected error for invalid TOML")
	}
}

func TestLoadFileNotFound(t *testing.T) {
	if _, err := Load("/nonexistent/path/config.toml"); err == nil {
		t.Fatal("Load() expected error for missing file")
	}
}

func TestEnvVarOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
[daemon]
poll_interval = 300
max_concurrent = 2
log_level = "info"
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GREENKEEPER_LOG_LEVEL", "debug")
	t.Setenv("GREENKEEPER_POLL_INTERVAL", "60")
	t.Setenv("GREENKEEPER_MAX_CONCURRENT", "8")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Daemon.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want %q (env override)", cfg.Daemon.LogLevel, "debug")
	}
	if cfg.Daemon.PollInterval != 60 {
		t.Errorf("PollInterval = %d, want 60 (env override)", cfg.Daemon.PollInterval)
	}
	if cfg.Daemon.MaxConcurrent != 8 {
		t.Errorf("MaxConcurrent = %d, want 8 (env override)", cfg.Daemon.MaxConcurrent)
	}
}

func TestEnvVarOverridesInvalidValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[daemon]\npoll_interval = 300\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GREENKEEPER_POLL_INTERVAL", "not-a-number")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Daemon.PollInterval != 300 {
		t.Errorf("PollInterval = %d, want 300 (invalid env ignored)", cfg.Daemon.PollInterval)
	}
}

func TestDataDir(t *testing.T) {
	t.Run("GREENKEEPER_DATA_DIR", func(t *testing.T) {
		t.Setenv("GREENKEEPER_DATA_DIR", "/custom/data")
		if got := DataDir(); got != "/custom/data" {
			t.Errorf("DataDir() = %q, want %q", got, "/custom/data")
		}
	})

	t.Run("XDG_CONFIG_HOME", func(t *testing.T) {
		t.Setenv("GREENKEEPER_DATA_DIR", "")
		t.Setenv("XDG_CONFIG_HOME", "/custom/xdg")
		if got := DataDir(); got != "/custom/xdg/greenkeeper" {
			t.Errorf("DataDir() = %q, want %q", got, "/custom/xdg/greenkeeper")
		}
	})

	t.Run("default_home", func(t *testing.T) {
		t.Setenv("GREENKEEPER_DATA_DIR", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		home, _ := os.UserHomeDir()
		want := filepath.Join(home, ".config", "greenkeeper")
		if got := DataDir(); got != want {
			t.Errorf("DataDir() = %q, want %q", got, want)
		}
	})
}

func TestSaveAndLoadRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	original := DefaultConfig()
	original.Daemon.PollInterval = 120
	original.Daemon.AutoWatch = false
	original.Naming.CommitStyle = "conventional"
	original.Repos["myapp"] = RepoConfig{
		Path:     "/tmp/myapp",
		Provider: "codex",
	}

	if err := Save(original, path); err != nil {
		t.Fatalf("Save() error: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if loaded.Daemon.PollInterval != 120 {
		t.Errorf("PollInterval = %d, want 120", loaded.Daemon.PollInterval)
	}
	if loaded.Daemon.AutoWatch != false {
		t.Error("AutoWatch = true, want false")
	}
	if loaded.Daemon.MaxSessionRuntime != 32400 {
		t.Errorf("MaxSessionRuntime = %d, want 32400", loaded.Daemon.MaxSessionRuntime)
	}
	if loaded.Naming.CommitStyle != "conventional" {
		t.Errorf("CommitStyle = %q, want %q", loaded.Naming.CommitStyle, "conventional")
	}
	if loaded.Default.Provider != "claude" {
		t.Errorf("Default.Provider = %q, want %q", loaded.Default.Provider, "claude")
	}

	rc, ok := loaded.Repos["myapp"]
	if !ok {
		t.Fatal("missing myapp repo after roundtrip")
	}
	if rc.Path != "/tmp/myapp" {
		t.Errorf("myapp.Path = %q, want %q", rc.Path, "/tmp/myapp")
	}
	if rc.Provider != "codex" {
		t.Errorf("myapp.Provider = %q, want %q", rc.Provider, "codex")
	}
}

func TestSaveCreatesDirectories(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "nested", "config.toml")

	if err := Save(DefaultConfig(), path); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatal("config file was not created")
	}
}

func TestResolveRepoConfig_DefaultsOnly(t *testing.T) {
	cfg := DefaultConfig()
	resolved := ResolveRepoConfig(cfg, "myapp", "/tmp/myapp")

	if resolved.Name != "myapp" {
		t.Errorf("Name = %q, want %q", resolved.Name, "myapp")
	}
	if resolved.Path != "/tmp/myapp" {
		t.Errorf("Path = %q, want %q", resolved.Path, "/tmp/myapp")
	}
	if resolved.Provider != "claude" {
		t.Errorf("Provider = %q, want %q", resolved.Provider, "claude")
	}
	if len(resolved.ReviewBotUsernames) != 1 || resolved.ReviewBotUsernames[0] != "cursor" {
		t.Errorf("ReviewBotUsernames = %v, want [cursor]", resolved.ReviewBotUsernames)
	}
	if resolved.MaxConcurrent != 2 {
		t.Errorf("MaxConcurrent = %d, want 2", resolved.MaxConcurrent)
	}
	if resolved.AgentInstructions != "" {
		t.Errorf("AgentInstructions = %q, want empty", resolved.AgentInstructions)
	}
}

func TestResolveRepoConfig_GlobalRepoOverride(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Naming.CommitStyle = "global style"
	cfg.Repos["myapp"] = RepoConfig{
		Path:               "/tmp/myapp",
		Provider:           "codex",
		AgentInstructions:  "agent.md",
		ReviewBotUsernames: []string{"bot1"},
		MaxConcurrent:      3,
		Naming: &model.NamingConfig{
			Voice: "formal",
		},
	}

	repoRoot := t.TempDir()
	resolved := ResolveRepoConfig(cfg, "myapp", repoRoot)

	if resolved.Provider != "codex" {
		t.Errorf("Provider = %q, want %q", resolved.Provider, "codex")
	}
	if resolved.AgentInstructions != "agent.md" {
		t.Errorf("AgentInstructions = %q, want %q", resolved.AgentInstructions, "agent.md")
	}
	if len(resolved.ReviewBotUsernames) != 1 || resolved.ReviewBotUsernames[0] != "bot1" {
		t.Errorf("ReviewBotUsernames = %v, want [bot1]", resolved.ReviewBotUsernames)
	}
	if resolved.MaxConcurrent != 3 {
		t.Errorf("MaxConcurrent = %d, want 3", resolved.MaxConcurrent)
	}
	if resolved.Naming.CommitStyle != "global style" {
		t.Errorf("Naming.CommitStyle = %q, want %q", resolved.Naming.CommitStyle, "global style")
	}
	if resolved.Naming.Voice != "formal" {
		t.Errorf("Naming.Voice = %q, want %q", resolved.Naming.Voice, "formal")
	}
}

func TestResolveRepoConfig_FullPrecedence(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Naming.CommitStyle = "global style"
	cfg.Naming.BranchStyle = "global branch"
	cfg.Naming.Voice = "global voice"
	cfg.Default.Provider = "claude"
	cfg.Default.ReviewBotUsernames = []string{"cursor"}

	cfg.Repos["myapp"] = RepoConfig{
		Path:               "/tmp/myapp",
		Provider:           "codex",
		AgentInstructions:  "global-agent.md",
		ReviewBotUsernames: []string{"bot-repo"},
		MaxConcurrent:      3,
		Naming: &model.NamingConfig{
			CommitStyle: "repo section style",
			Voice:       "repo section voice",
		},
	}

	resolved := ResolveRepoConfig(cfg, "myapp", "/tmp/myapp")

	// [repos.X] provider wins over [default]
	if resolved.Provider != "codex" {
		t.Errorf("Provider = %q, want %q", resolved.Provider, "codex")
	}
	if resolved.AgentInstructions != "global-agent.md" {
		t.Errorf("AgentInstructions = %q, want %q", resolved.AgentInstructions, "global-agent.md")
	}
	// [repos.X] review_bot_usernames wins over [default]
	if len(resolved.ReviewBotUsernames) != 1 || resolved.ReviewBotUsernames[0] != "bot-repo" {
		t.Errorf("ReviewBotUsernames = %v, want [bot-repo]", resolved.ReviewBotUsernames)
	}
	if resolved.MaxConcurrent != 3 {
		t.Errorf("MaxConcurrent = %d, want 3", resolved.MaxConcurrent)
	}
	// [repos.X].naming.commit_style wins over global [naming]
	if resolved.Naming.CommitStyle != "repo section style" {
		t.Errorf("Naming.CommitStyle = %q, want %q", resolved.Naming.CommitStyle, "repo section style")
	}
	// global [naming] branch_style (no repo override)
	if resolved.Naming.BranchStyle != "global branch" {
		t.Errorf("Naming.BranchStyle = %q, want %q", resolved.Naming.BranchStyle, "global branch")
	}
	// [repos.X].naming.voice wins
	if resolved.Naming.Voice != "repo section voice" {
		t.Errorf("Naming.Voice = %q, want %q", resolved.Naming.Voice, "repo section voice")
	}
}

func TestResolveRepoConfig_NoRepoSection(t *testing.T) {
	cfg := DefaultConfig()

	resolved := ResolveRepoConfig(cfg, "myapp", "/tmp/myapp")

	if resolved.Provider != "claude" {
		t.Errorf("Provider = %q, want %q", resolved.Provider, "claude")
	}
	if resolved.MaxConcurrent != 2 {
		t.Errorf("MaxConcurrent = %d, want 2", resolved.MaxConcurrent)
	}
}

func TestResolveRepoConfig_EmptyReviewBotUsernames(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Repos["myapp"] = RepoConfig{
		Path:               "/tmp/myapp",
		ReviewBotUsernames: []string{},
	}

	repoRoot := t.TempDir()
	resolved := ResolveRepoConfig(cfg, "myapp", repoRoot)

	// Explicitly empty list should override the default ["cursor"]
	if len(resolved.ReviewBotUsernames) != 0 {
		t.Errorf("ReviewBotUsernames = %v, want empty", resolved.ReviewBotUsernames)
	}
}

func TestResolveRepoConfig_OwnerRepoFromConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Repos["myapp"] = RepoConfig{
		Path:  "/tmp/myapp",
		Owner: "acme",
		Repo:  "myapp",
	}

	resolved := ResolveRepoConfig(cfg, "myapp", "/tmp/myapp")
	if resolved.Owner != "acme" {
		t.Errorf("Owner = %q, want %q", resolved.Owner, "acme")
	}
	if resolved.Repo != "myapp" {
		t.Errorf("Repo = %q, want %q", resolved.Repo, "myapp")
	}
}

func TestResolveRepoConfig_OwnerRepoFallbackFromSlashKey(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Repos["acme/frontend"] = RepoConfig{Path: "/tmp/frontend"}

	resolved := ResolveRepoConfig(cfg, "acme/frontend", "/tmp/frontend")
	if resolved.Owner != "acme" {
		t.Errorf("Owner = %q, want %q", resolved.Owner, "acme")
	}
	if resolved.Repo != "frontend" {
		t.Errorf("Repo = %q, want %q", resolved.Repo, "frontend")
	}
}

func TestValidateRepos_BadKey(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Repos["myapp"] = RepoConfig{Path: "/tmp/myapp"}

	bad := ValidateRepos(cfg)
	if len(bad) != 1 || bad[0] != "myapp" {
		t.Errorf("ValidateRepos = %v, want [myapp]", bad)
	}
}

func TestValidateRepos_AllGood(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Repos["acme/app"] = RepoConfig{Path: "/tmp/app"}

	bad := ValidateRepos(cfg)
	if len(bad) != 0 {
		t.Errorf("ValidateRepos = %v, want empty", bad)
	}
}

func TestLoadDefault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GREENKEEPER_DATA_DIR", dir)

	content := `
[daemon]
poll_interval = 99

[default]
provider = "codex"
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() error: %v", err)
	}
	if cfg.Daemon.PollInterval != 99 {
		t.Errorf("PollInterval = %d, want 99", cfg.Daemon.PollInterval)
	}
	if cfg.Default.Provider != "codex" {
		t.Errorf("Default.Provider = %q, want %q", cfg.Default.Provider, "codex")
	}
}

func TestLoadDefaultMissingFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GREENKEEPER_DATA_DIR", dir)

	if _, err := LoadDefault(); err == nil {
		t.Fatal("LoadDefault() expected error for missing config.toml")
	}
}
