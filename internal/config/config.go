package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/russellbloxwich/greenkeeper/internal/model"
)

// DaemonConfig holds daemon-related settings.
type DaemonConfig struct {
	PollInterval      int              `toml:"poll_interval"`
	MaxConcurrent     int              `toml:"max_concurrent"`
	MaxSessionRuntime int              `toml:"max_session_runtime"`
	MaxRetries        int              `toml:"max_retries"`
	LogLevel          string           `toml:"log_level"`
	AutoWatch         bool             `toml:"auto_watch"`
	Notifications     NotificationConfig `toml:"notifications"`
}

// NotificationConfig controls how the daemon reports session outcomes.
type NotificationConfig struct {
	WebhookURL string `toml:"webhook_url,omitempty"`
	Desktop    bool   `toml:"desktop,omitempty"`
}

// GitHubConfig is reserved for future direct-API support.
type GitHubConfig struct{}

// DefaultSection holds the [default] section of the global config.
type DefaultSection struct {
	Provider           string   `toml:"provider"`
	ReviewBotUsernames []string `toml:"review_bot_usernames"`
}

// RepoConfig is one entry under [repos.<name>] in the global config.
type RepoConfig struct {
	Path               string              `toml:"path"`
	Owner              string              `toml:"owner,omitempty"`
	Repo               string              `toml:"repo,omitempty"`
	Provider           string              `toml:"provider,omitempty"`
	DefaultBranch      string              `toml:"default_branch,omitempty"`
	AgentInstructions  string              `toml:"agent_instructions,omitempty"`
	ReviewBotUsernames []string            `toml:"review_bot_usernames,omitempty"`
	MaxConcurrent      int                 `toml:"max_concurrent,omitempty"`
	Naming             *model.NamingConfig `toml:"naming,omitempty"`
}

// Config is the top-level global configuration.
type Config struct {
	Daemon    DaemonConfig                    `toml:"daemon"`
	GitHub    GitHubConfig                    `toml:"github"`
	Naming    model.NamingConfig              `toml:"naming"`
	Providers map[string]model.ProviderConfig `toml:"providers"`
	Default   DefaultSection                  `toml:"default"`
	Repos     map[string]RepoConfig           `toml:"repos"`
}

// ResolvedRepoConfig is the fully merged configuration for a specific repository,
// after applying all precedence layers.
type ResolvedRepoConfig struct {
	Name               string
	Owner              string
	Repo               string
	Path               string
	Provider           string
	AgentInstructions  string
	ReviewBotUsernames []string
	MaxConcurrent      int
	Naming             model.NamingConfig
}

// DefaultConfig returns a Config populated with built-in defaults.
func DefaultConfig() *Config {
	return &Config{
		Daemon: DaemonConfig{
			PollInterval:      300,
			MaxConcurrent:     2,
			MaxSessionRuntime: 32400,
			MaxRetries:        5,
			LogLevel:          "info",
			AutoWatch:         true,
		},
		Providers: map[string]model.ProviderConfig{
			"claude": {
				Command:          "claude",
				ArgsTemplate:     "-p {{prompt}} --allowedTools 'Bash,Read,Write,Edit'",
				InstructionsFile: "greenkeeper.md",
				Capabilities:     []string{"file_read", "file_write", "shell", "edit"},
			},
			"codex": {
				Command:          "codex",
				ArgsTemplate:     "--quiet --auto-edit {{prompt}}",
				InstructionsFile: "AGENTS.md",
				Capabilities:     []string{"file_read", "file_write", "shell", "edit"},
			},
		},
		Default: DefaultSection{
			Provider:           "claude",
			ReviewBotUsernames: []string{"cursor"},
		},
		Repos: make(map[string]RepoConfig),
	}
}

// DataDir returns the resolved data directory path.
// Precedence: $GREENKEEPER_DATA_DIR > $XDG_CONFIG_HOME/greenkeeper > ~/.config/greenkeeper.
func DataDir() string {
	if dir := os.Getenv("GREENKEEPER_DATA_DIR"); dir != "" {
		return dir
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "greenkeeper")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".config", "greenkeeper")
	}
	return filepath.Join(home, ".config", "greenkeeper")
}

// Load reads a config file at the given path, merging values on top of
// built-in defaults. Environment variable overrides are applied last.
func Load(path string) (*Config, error) {
	cfg := DefaultConfig()
	if _, err := toml.DecodeFile(path, cfg); err != nil {
		return nil, fmt.Errorf("loading config from %s: %w", path, err)
	}
	applyEnvOverrides(cfg)
	backfillProviderNames(cfg)
	return cfg, nil
}

// LoadDefault loads the config from the default location (<DataDir>/config.toml).
func LoadDefault() (*Config, error) {
	return Load(filepath.Join(DataDir(), "config.toml"))
}

// Save writes the config to the given path, creating parent directories as needed.
func Save(cfg *Config, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("creating config file: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := toml.NewEncoder(f).Encode(cfg); err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}
	return nil
}

// ResolveRepoConfig merges configuration from all layers for a specific repo.
// Precedence: global [repos.X] > global defaults > built-in.
// All configuration lives in the global config file to avoid exposing
// greenkeeper artifacts inside repositories.
func ResolveRepoConfig(cfg *Config, repoName string, repoRoot string) ResolvedRepoConfig {
	resolved := ResolvedRepoConfig{
		Name:               repoName,
		Path:               repoRoot,
		Provider:           cfg.Default.Provider,
		ReviewBotUsernames: cfg.Default.ReviewBotUsernames,
		MaxConcurrent:      cfg.Daemon.MaxConcurrent,
		Naming:             cfg.Naming,
	}

	if rc, ok := cfg.Repos[repoName]; ok {
		if rc.Path != "" {
			resolved.Path = rc.Path
		}
		if rc.Owner != "" {
			resolved.Owner = rc.Owner
		}
		if rc.Repo != "" {
			resolved.Repo = rc.Repo
		}
		if rc.Provider != "" {
			resolved.Provider = rc.Provider
		}
		if rc.AgentInstructions != "" {
			resolved.AgentInstructions = rc.AgentInstructions
		}
		if rc.ReviewBotUsernames != nil {
			resolved.ReviewBotUsernames = rc.ReviewBotUsernames
		}
		if rc.MaxConcurrent > 0 {
			resolved.MaxConcurrent = rc.MaxConcurrent
		}
		if rc.Naming != nil {
			mergeNaming(&resolved.Naming, rc.Naming)
		}
	}

	// Fallback: derive Owner/Repo from the repo name if not explicitly set
	// (supports legacy "owner/repo" key format).
	if resolved.Owner == "" || resolved.Repo == "" {
		if o, r, ok := strings.Cut(repoName, "/"); ok {
			if resolved.Owner == "" {
				resolved.Owner = o
			}
			if resolved.Repo == "" {
				resolved.Repo = r
			}
		}
	}

	return resolved
}

// ValidateRepos checks that every registered repo can resolve to non-empty
// Owner and Repo values. Returns a list of names that fail the check.
func ValidateRepos(cfg *Config) []string {
	var bad []string
	for name, rc := range cfg.Repos {
		resolved := ResolveRepoConfig(cfg, name, rc.Path)
		if resolved.Owner == "" || resolved.Repo == "" {
			bad = append(bad, name)
		}
	}
	return bad
}

func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("GREENKEEPER_LOG_LEVEL"); v != "" {
		cfg.Daemon.LogLevel = v
	}
	if v := os.Getenv("GREENKEEPER_POLL_INTERVAL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Daemon.PollInterval = n
		}
	}
	if v := os.Getenv("GREENKEEPER_MAX_CONCURRENT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Daemon.MaxConcurrent = n
		}
	}
}

// backfillProviderNames ensures each ProviderConfig.Name is set to the map
// key when the user omits it from the TOML file.
func backfillProviderNames(cfg *Config) {
	for key, pc := range cfg.Providers {
		if pc.Name == "" {
			pc.Name = key
			cfg.Providers[key] = pc
		}
	}
}

func mergeNaming(dst *model.NamingConfig, src *model.NamingConfig) {
	if src.CommitStyle != "" {
		dst.CommitStyle = src.CommitStyle
	}
	if src.BranchStyle != "" {
		dst.BranchStyle = src.BranchStyle
	}
	if src.PRDescriptionStyle != "" {
		dst.PRDescriptionStyle = src.PRDescriptionStyle
	}
	if src.Voice != "" {
		dst.Voice = src.Voice
	}
}
