package model

import "time"

// Repository represents a registered repository that greenkeeper monitors.
type Repository struct {
	Name              string       `json:"name" toml:"name"`
	Path              string       `json:"path" toml:"path"`
	RemoteURL         string       `json:"remote_url" toml:"remote_url"`
	Owner             string       `json:"owner" toml:"owner"`
	Repo              string       `json:"repo" toml:"repo"`
	DefaultBranch     string       `json:"default_branch" toml:"default_branch"`
	Provider          string       `json:"provider,omitempty" toml:"provider,omitempty"`
	AgentInstructions string       `json:"agent_instructions,omitempty" toml:"agent_instructions,omitempty"`
	Naming            *NamingConfig `json:"naming,omitempty" toml:"naming,omitempty"`
	ReviewBotUsers    []string     `json:"review_bot_usernames,omitempty" toml:"review_bot_usernames,omitempty"`
	MaxConcurrent     int          `json:"max_concurrent,omitempty" toml:"max_concurrent,omitempty"`
}

// WatchEntry is a PR under active monitoring.
type WatchEntry struct {
	RepoName      string     `json:"repo_name"`
	PRNumber      int        `json:"pr_number"`
	Branch        string     `json:"branch"`
	BaseBranch    string     `json:"base_branch"`
	Title         string     `json:"title"`
	AddedAt       time.Time  `json:"added_at"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	LastSessionID string     `json:"last_session_id,omitempty"`
	AttemptCount  int        `json:"attempt_count,omitempty"`
	Paused        bool       `json:"paused,omitempty"`
}

// WatchKey returns the composite key for this entry.
func (w *WatchEntry) WatchKey() WatchKey {
	return WatchKey{RepoName: w.RepoName, PRNumber: w.PRNumber}
}

// WatchKey is the composite key for a watch entry.
type WatchKey struct {
	RepoName string
	PRNumber int
}

// SessionStatus represents the status of a fix session.
type SessionStatus string

const (
	SessionRunning   SessionStatus = "running"
	SessionSucceeded SessionStatus = "succeeded"
	SessionFailed    SessionStatus = "failed"
	SessionKilled    SessionStatus = "killed"
)

// FixSession is one agent execution attempt for one PR.
type FixSession struct {
	ID           string        `json:"id"`
	RepoName     string        `json:"repo_name"`
	PRNumber     int           `json:"pr_number"`
	Provider     string        `json:"provider"`
	PID          int           `json:"pid"`
	WorktreePath string        `json:"worktree_path"`
	StartedAt    time.Time     `json:"started_at"`
	Status       SessionStatus `json:"status"`
	ExitCode     *int          `json:"exit_code,omitempty"`
	Error        string        `json:"error,omitempty"`
}

// MergeableStatus represents the merge state of a PR.
type MergeableStatus string

const (
	Mergeable   MergeableStatus = "mergeable"
	Conflicting MergeableStatus = "conflicting"
	Unknown     MergeableStatus = "unknown"
)

// PRState represents the state of a pull request.
type PRState string

const (
	PROpen   PRState = "open"
	PRClosed PRState = "closed"
	PRMerged PRState = "merged"
)

// PRHealthSnapshot is an ephemeral view of a PR's current health from GitHub.
type PRHealthSnapshot struct {
	Mergeable         MergeableStatus `json:"mergeable"`
	CIFailures        int             `json:"ci_failures"`
	CIPending         int             `json:"ci_pending"`
	CITotal           int             `json:"ci_total"`
	FailingChecks     []string        `json:"failing_checks,omitempty"`
	BotCommentCount   int             `json:"bot_comment_count"`
	HumanCommentCount int             `json:"human_comment_count"`
	PRState           PRState         `json:"pr_state"`
}

// IsFullyClean returns true when the PR needs no fixing.
func (h *PRHealthSnapshot) IsFullyClean() bool {
	return h.CIFailures == 0 &&
		h.CIPending == 0 &&
		h.Mergeable == Mergeable &&
		h.BotCommentCount == 0 &&
		h.HumanCommentCount == 0
}

// NeedsFixing returns true when the PR has issues that need attention.
func (h *PRHealthSnapshot) NeedsFixing() bool {
	return h.CIFailures > 0 ||
		h.Mergeable == Conflicting ||
		h.BotCommentCount > 0 ||
		h.HumanCommentCount > 0
}

// ProviderConfig is the configuration for an AI provider backend.
type ProviderConfig struct {
	Name             string            `json:"name" toml:"name"`
	Command          string            `json:"command" toml:"command"`
	ArgsTemplate     string            `json:"args_template" toml:"args_template"`
	Env              map[string]string `json:"env,omitempty" toml:"env,omitempty"`
	InstructionsFile string            `json:"instructions_file" toml:"instructions_file"`
	Capabilities     []string          `json:"capabilities,omitempty" toml:"capabilities,omitempty"`
}

// NamingConfig holds user voice and naming convention preferences.
type NamingConfig struct {
	CommitStyle        string `json:"commit_style,omitempty" toml:"commit_style,omitempty"`
	BranchStyle        string `json:"branch_style,omitempty" toml:"branch_style,omitempty"`
	PRDescriptionStyle string `json:"pr_description_style,omitempty" toml:"pr_description_style,omitempty"`
	Voice              string `json:"voice,omitempty" toml:"voice,omitempty"`
}

// HasContent returns true if any naming config field is set.
func (n *NamingConfig) HasContent() bool {
	if n == nil {
		return false
	}
	return n.CommitStyle != "" || n.BranchStyle != "" || n.PRDescriptionStyle != "" || n.Voice != ""
}

// ReviewThread represents a review thread on a PR.
type ReviewThread struct {
	ID         string          `json:"id"`
	IsResolved bool            `json:"is_resolved"`
	Comments   []ReviewComment `json:"comments"`
	IsBot      bool            `json:"is_bot"`
}

// ReviewComment is a single comment in a review thread.
type ReviewComment struct {
	Author string `json:"author"`
	Body   string `json:"body"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
}

// LaunchParams contains the parameters for launching an AI provider.
type LaunchParams struct {
	WorktreePath string
	Prompt       string
	PromptFile   string
	PRNumber     int
	RepoName     string
	Env          map[string]string
	LogPath      string
}
