package daemon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/github"
	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/notify"
	"github.com/russellbloxwich/greenkeeper/internal/process"
	"github.com/russellbloxwich/greenkeeper/internal/prompt"
	"github.com/russellbloxwich/greenkeeper/internal/provider"
	"github.com/russellbloxwich/greenkeeper/internal/store"
	"github.com/russellbloxwich/greenkeeper/internal/worktree"
)

// ---------------------------------------------------------------------------
// Dependency interfaces – concrete types satisfy these; tests use mocks.
// ---------------------------------------------------------------------------

// WatchStorer is the interface for watchlist persistence.
type WatchStorer interface {
	Load() ([]model.WatchEntry, error)
	Add(entry model.WatchEntry) error
	Remove(key model.WatchKey) error
	Get(key model.WatchKey) (*model.WatchEntry, error)
	Update(key model.WatchKey, fn func(*model.WatchEntry)) error
	List() ([]model.WatchEntry, error)
	ListByRepo(repoName string) ([]model.WatchEntry, error)
}

// WorktreeManager is the interface for git worktree operations.
type WorktreeManager interface {
	Create(repoName string, prNumber int, branch string, repoPath string) (string, error)
	Remove(repoName string, prNumber int, repoPath string) error
	WorktreePath(repoName string, prNumber int) string
}

// ProcessTracker is the interface for managing tracked agent sessions.
type ProcessTracker interface {
	Track(session model.FixSession, handle provider.ProcessHandle)
	Untrack(key model.WatchKey)
	Get(key model.WatchKey) *process.TrackedSession
	ActiveCount() int
	ActiveCountForRepo(repoName string) int
	IsRunning(key model.WatchKey) bool
	CheckLiveness(key model.WatchKey) bool
	KillSession(key model.WatchKey, timeout time.Duration) error
	KillAll(timeout time.Duration)
	AllSessions() []process.TrackedSession
	CheckExpired(maxRuntime time.Duration) []model.WatchKey
}

// ProviderFactory resolves which AI provider to use for a session.
type ProviderFactory func(providers map[string]model.ProviderConfig, repoProvider, defaultProvider string) (provider.Provider, error)

// Compile-time interface satisfaction checks.
var (
	_ WatchStorer     = (*store.WatchStore)(nil)
	_ WorktreeManager = (*worktree.Manager)(nil)
	_ ProcessTracker  = (*process.Manager)(nil)
)

// ---------------------------------------------------------------------------
// Daemon
// ---------------------------------------------------------------------------

// Daemon is the main background controller that polls GitHub, manages the
// watchlist, and launches AI agent fix sessions.
type Daemon struct {
	cfg             *config.Config
	store           WatchStorer
	gh              github.Client
	worktrees       WorktreeManager
	procs           ProcessTracker
	providerFactory ProviderFactory
	notifier        *notify.Notifier
	dataDir         string
	username        string
	stopCh          chan struct{}
	logger          *Logger
}

// New creates a new Daemon with production dependencies.
func New(cfg *config.Config, dataDir string) (*Daemon, error) {
	for _, sub := range []string{"logs", "logs/sessions", "worktrees"} {
		if err := os.MkdirAll(filepath.Join(dataDir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("creating %s directory: %w", sub, err)
		}
	}

	logger, err := NewLogger(filepath.Join(dataDir, "logs", "daemon.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("creating logger: %w", err)
	}

	ghClient := github.NewClient()
	username, err := ghClient.GetUser()
	if err != nil {
		logger.Close()
		return nil, fmt.Errorf("resolving GitHub username: %w", err)
	}

	logger.SetLevel(ParseLogLevel(cfg.Daemon.LogLevel))

	notif := notify.New(cfg.Daemon.Notifications.WebhookURL, cfg.Daemon.Notifications.Desktop)

	return &Daemon{
		cfg:             cfg,
		store:           store.New(filepath.Join(dataDir, "watchlist.json")),
		gh:              ghClient,
		worktrees:       worktree.New(dataDir),
		procs:           process.New(dataDir),
		providerFactory: provider.ResolveProvider,
		notifier:        notif,
		dataDir:         dataDir,
		username:        username,
		stopCh:          make(chan struct{}),
		logger:          logger,
	}, nil
}

// resolveUserShellPath augments the current process PATH with entries from the
// user's interactive shell. When the daemon is spawned from a non-interactive
// context (e.g. an IDE), $HOME/.local/bin and similar directories may be
// missing. Running the user's shell interactively sources .zshrc/.bashrc and
// captures the full PATH.
func resolveUserShellPath(logger *Logger) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return
	}

	sentinel := "__GK_PATH__:"
	cmd := exec.Command(shell, "-ic", fmt.Sprintf(`printf '%s%%s' "$PATH"`, sentinel))
	devNull, err := os.Open(os.DevNull)
	if err == nil {
		cmd.Stdin = devNull
		defer func() { _ = devNull.Close() }()
	}
	cmd.Stderr = nil
	out, err := cmd.Output()
	if err != nil {
		if logger != nil {
			logger.Warn("Failed to resolve user shell PATH", ErrField(err))
		}
		return
	}

	output := string(out)
	idx := strings.LastIndex(output, sentinel)
	if idx < 0 {
		return
	}
	shellPath := strings.TrimSpace(output[idx+len(sentinel):])
	if shellPath == "" {
		return
	}

	currentPath := os.Getenv("PATH")
	currentEntries := make(map[string]bool)
	for _, entry := range strings.Split(currentPath, ":") {
		currentEntries[entry] = true
	}

	var extras []string
	for _, entry := range strings.Split(shellPath, ":") {
		if entry != "" && !currentEntries[entry] {
			extras = append(extras, entry)
		}
	}

	if len(extras) > 0 {
		merged := currentPath + ":" + strings.Join(extras, ":")
		_ = os.Setenv("PATH", merged)
		if logger != nil {
			logger.Info("Augmented PATH with user shell entries",
				Field("added", strings.Join(extras, ":")),
				EventField("path_resolved"),
			)
		}
	}
}

// Run starts the daemon poll loop (blocking). Called by daemon-run.
func (d *Daemon) Run(ctx context.Context) error {
	pidPath := filepath.Join(d.dataDir, "daemon.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		return fmt.Errorf("writing PID file: %w", err)
	}
	defer func() { _ = os.Remove(pidPath) }()
	defer d.logger.Close()

	resolveUserShellPath(d.logger)

	d.logger.Info("Daemon starting",
		Field("pid", os.Getpid()),
		Field("poll_interval", d.cfg.Daemon.PollInterval),
		Field("max_concurrent", d.cfg.Daemon.MaxConcurrent),
		Field("repos", len(d.cfg.Repos)),
		Field("username", d.username),
		EventField("startup"),
	)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		select {
		case sig := <-sigCh:
			d.logger.Info("Received signal", Field("signal", sig.String()))
			d.Stop()
		case <-d.stopCh:
		}
		signal.Stop(sigCh)
	}()

	d.cleanupFinished()

	pollInterval := time.Duration(d.cfg.Daemon.PollInterval) * time.Second
	for {
		d.tick()

		select {
		case <-time.After(pollInterval):
		case <-d.stopCh:
			d.shutdown()
			return nil
		case <-ctx.Done():
			d.shutdown()
			return ctx.Err()
		}
	}
}

// Stop signals the daemon to shut down gracefully.
func (d *Daemon) Stop() {
	select {
	case <-d.stopCh:
	default:
		close(d.stopCh)
	}
}

// ---------------------------------------------------------------------------
// Poll loop phases
// ---------------------------------------------------------------------------

func (d *Daemon) tick() {
	d.cleanupFinished()

	for repoName := range d.cfg.Repos {
		d.processWatchlistEntries(repoName)
	}

	if d.cfg.Daemon.AutoWatch {
		for repoName := range d.cfg.Repos {
			d.autoWatchDiscovery(repoName)
		}
	}

	d.writeSessionsFile()
}

// cleanupFinished handles dead, expired, and orphaned agent sessions.
func (d *Daemon) cleanupFinished() {
	sessions := d.procs.AllSessions()
	maxRuntime := time.Duration(d.cfg.Daemon.MaxSessionRuntime) * time.Second

	for _, ts := range sessions {
		key := model.WatchKey{RepoName: ts.Session.RepoName, PRNumber: ts.Session.PRNumber}

		// Kill sessions for PRs no longer in the watchlist (unwatch coordination)
		entry, err := d.store.Get(key)
		if err != nil {
			d.logger.Error("Failed to query watchlist for session",
				RepoField(ts.Session.RepoName),
				PRField(ts.Session.PRNumber),
				ErrField(err),
			)
			continue
		}
		if entry == nil {
			d.logger.Info("Session for unwatched PR, killing",
				RepoField(ts.Session.RepoName),
				PRField(ts.Session.PRNumber),
				SessionField(ts.Session.ID),
				Field("status", string(model.SessionKilled)),
				EventField("session_orphaned"),
			)
			_ = d.procs.KillSession(key, 10*time.Second)
			d.procs.Untrack(key)
			d.writeSessionsFile()
			continue
		}

		if !d.procs.CheckLiveness(key) {
			var exitCode int
			if ts.Handle != nil {
				exitCode, _ = ts.Handle.Wait()
			}

			status := model.SessionFailed
			if exitCode == 0 {
				status = model.SessionSucceeded
			}

			d.logger.Info("Session finished",
				RepoField(ts.Session.RepoName),
				PRField(ts.Session.PRNumber),
				SessionField(ts.Session.ID),
				Field("exit_code", exitCode),
				Field("status", string(status)),
				EventField("session_finished"),
			)

			if d.notifier.Enabled() {
				if err := d.notifier.Send(notify.Event{
					RepoName:  ts.Session.RepoName,
					PRNumber:  ts.Session.PRNumber,
					SessionID: ts.Session.ID,
					Status:    string(status),
					Provider:  ts.Session.Provider,
				}); err != nil {
					d.logger.Warn("Failed to send notification", ErrField(err))
				}
			}

			d.handleDeadSession(key, ts.Session)
			d.procs.Untrack(key)
			d.writeSessionsFile()

		} else if time.Since(ts.Session.StartedAt) > maxRuntime {
			d.logger.Warn("Session exceeded max runtime, killing",
				RepoField(ts.Session.RepoName),
				PRField(ts.Session.PRNumber),
				SessionField(ts.Session.ID),
				Field("status", string(model.SessionKilled)),
				EventField("session_killed"),
			)
			_ = d.procs.KillSession(key, 10*time.Second)

			if d.notifier.Enabled() {
				if err := d.notifier.Send(notify.Event{
					RepoName:  ts.Session.RepoName,
					PRNumber:  ts.Session.PRNumber,
					SessionID: ts.Session.ID,
					Status:    string(model.SessionKilled),
					Provider:  ts.Session.Provider,
				}); err != nil {
					d.logger.Warn("Failed to send notification", ErrField(err))
				}
			}

			d.procs.Untrack(key)
			d.writeSessionsFile()
		}
	}
}

func (d *Daemon) handleDeadSession(key model.WatchKey, session model.FixSession) {
	rc, ok := d.cfg.Repos[session.RepoName]
	if !ok {
		d.logger.Warn("Repo config not found for dead session", RepoField(session.RepoName))
		return
	}

	resolved := config.ResolveRepoConfig(d.cfg, session.RepoName, rc.Path)

	health, err := d.gh.GetPRHealth(resolved.Owner, resolved.Repo, session.PRNumber, resolved.ReviewBotUsernames)
	if err != nil {
		d.logger.Error("Failed to query PR health for dead session",
			RepoField(session.RepoName), PRField(session.PRNumber), ErrField(err))
		return
	}

	if health.IsFullyClean() {
		d.logger.Info("PR is fully clean after session, removing from watchlist",
			RepoField(session.RepoName), PRField(session.PRNumber), EventField("pr_clean"))
		_ = d.store.Remove(key)
		_ = d.worktrees.Remove(session.RepoName, session.PRNumber, rc.Path)
	}
}

// processWatchlistEntries evaluates each watched PR for a repo and either
// cleans it up or launches a fix session.
func (d *Daemon) processWatchlistEntries(repoName string) {
	entries, err := d.store.ListByRepo(repoName)
	if err != nil {
		d.logger.Error("Failed to list watchlist entries", RepoField(repoName), ErrField(err))
		return
	}

	rc, ok := d.cfg.Repos[repoName]
	if !ok {
		return
	}
	resolved := config.ResolveRepoConfig(d.cfg, repoName, rc.Path)

	maxRetries := d.cfg.Daemon.MaxRetries

	for _, entry := range entries {
		key := entry.WatchKey()

		if d.procs.IsRunning(key) {
			continue
		}

		if entry.Paused {
			continue
		}

		health, err := d.gh.GetPRHealth(resolved.Owner, resolved.Repo, entry.PRNumber, resolved.ReviewBotUsernames)
		if err != nil {
			d.logger.Error("Failed to query PR health",
				RepoField(repoName), PRField(entry.PRNumber), ErrField(err))
			continue
		}

		if health.PRState == model.PRClosed || health.PRState == model.PRMerged {
			d.logger.Info("PR closed/merged, removing from watchlist",
				RepoField(repoName), PRField(entry.PRNumber),
				Field("state", string(health.PRState)), EventField("pr_removed"))
			_ = d.store.Remove(key)
			_ = d.worktrees.Remove(repoName, entry.PRNumber, rc.Path)
			continue
		}

		if health.IsFullyClean() {
			d.logger.Info("PR is fully clean, removing from watchlist",
				RepoField(repoName), PRField(entry.PRNumber), EventField("pr_clean"))
			_ = d.store.Remove(key)
			_ = d.worktrees.Remove(repoName, entry.PRNumber, rc.Path)
			continue
		}

		if !health.NeedsFixing() {
			if health.Mergeable == model.Unknown {
				d.logger.Debug("PR merge state is UNKNOWN, deferring until next poll",
					RepoField(repoName), PRField(entry.PRNumber))
			}
			continue
		}

		if maxRetries > 0 && entry.AttemptCount >= maxRetries {
			d.logger.Warn("PR exceeded max retries, pausing",
				RepoField(repoName), PRField(entry.PRNumber),
				Field("attempts", entry.AttemptCount), EventField("pr_paused"))
			_ = d.store.Update(key, func(e *model.WatchEntry) {
				e.Paused = true
			})
			continue
		}

		if !d.canLaunchSession(repoName, resolved.MaxConcurrent) {
			d.logger.Debug("Concurrency limit reached, deferring",
				RepoField(repoName), PRField(entry.PRNumber))
			continue
		}

		d.launchSession(repoName, entry, resolved, health)
	}
}

// autoWatchDiscovery discovers open PRs by the authenticated user and adds
// those that need fixing to the watchlist.
func (d *Daemon) autoWatchDiscovery(repoName string) {
	rc, ok := d.cfg.Repos[repoName]
	if !ok {
		return
	}
	resolved := config.ResolveRepoConfig(d.cfg, repoName, rc.Path)

	prs, err := d.gh.ListUserOpenPRs(resolved.Owner, resolved.Repo, d.username)
	if err != nil {
		d.logger.Error("Failed to list user PRs for auto-watch",
			RepoField(repoName), ErrField(err))
		return
	}

	for _, pr := range prs {
		key := model.WatchKey{RepoName: repoName, PRNumber: pr.Number}

		existing, err := d.store.Get(key)
		if err != nil {
			d.logger.Error("Failed to check watchlist",
				RepoField(repoName), PRField(pr.Number), ErrField(err))
			continue
		}
		if existing != nil {
			continue
		}

		health, err := d.gh.GetPRHealth(resolved.Owner, resolved.Repo, pr.Number, resolved.ReviewBotUsernames)
		if err != nil {
			d.logger.Error("Failed to query PR health for auto-watch",
				RepoField(repoName), PRField(pr.Number), ErrField(err))
			continue
		}

		if health.NeedsFixing() {
			d.logger.Info("Auto-watch: adding PR to watchlist",
				RepoField(repoName), PRField(pr.Number), EventField("auto_watch_add"))
			_ = d.store.Add(model.WatchEntry{
				RepoName:   repoName,
				PRNumber:   pr.Number,
				Branch:     pr.HeadBranch,
				BaseBranch: pr.BaseBranch,
				Title:      pr.Title,
				AddedAt:    time.Now(),
			})
		}
	}
}

// ---------------------------------------------------------------------------
// Concurrency
// ---------------------------------------------------------------------------

func (d *Daemon) canLaunchSession(repoName string, repoMaxConcurrent int) bool {
	if d.procs.ActiveCount() >= d.cfg.Daemon.MaxConcurrent {
		return false
	}
	if repoMaxConcurrent > 0 && d.procs.ActiveCountForRepo(repoName) >= repoMaxConcurrent {
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Session launch
// ---------------------------------------------------------------------------

func (d *Daemon) launchSession(repoName string, entry model.WatchEntry, resolved config.ResolvedRepoConfig, health *model.PRHealthSnapshot) {
	prov, err := d.providerFactory(d.cfg.Providers, resolved.Provider, d.cfg.Default.Provider)
	if err != nil {
		d.logger.Error("Failed to resolve provider",
			RepoField(repoName), PRField(entry.PRNumber), ErrField(err))
		return
	}

	wtPath, err := d.worktrees.Create(repoName, entry.PRNumber, entry.Branch, resolved.Path)
	if err != nil {
		d.logger.Error("Failed to create worktree",
			RepoField(repoName), PRField(entry.PRNumber), ErrField(err))
		return
	}

	var instructionsFile string
	if pc, ok := d.cfg.Providers[resolved.Provider]; ok {
		instructionsFile = pc.InstructionsFile
	}
	var providerPaths []string
	if resolved.Provider == "claude" {
		providerPaths = []string{".claude/agents/greenkeeper.md"}
	}
	instructions := prompt.ResolveInstructionsForProvider(resolved.Path, resolved.AgentInstructions, instructionsFile, d.dataDir, providerPaths)

	reviews, err := d.gh.GetReviewThreads(resolved.Owner, resolved.Repo, entry.PRNumber, resolved.ReviewBotUsernames)
	if err != nil {
		d.logger.Warn("Failed to fetch review threads, continuing without",
			RepoField(repoName), PRField(entry.PRNumber), ErrField(err))
	}

	promptText := prompt.Build(prompt.BuildParams{
		RepoName:            repoName,
		RepoOwner:           resolved.Owner,
		Repo:                resolved.Repo,
		PRNumber:            entry.PRNumber,
		PRTitle:             entry.Title,
		HeadBranch:          entry.Branch,
		BaseBranch:          entry.BaseBranch,
		Health:              health,
		Naming:              &resolved.Naming,
		Reviews:             reviews,
		AttemptNum:          entry.AttemptCount,
		WorktreePath:        wtPath,
		InstructionsContent: instructions,
	})

	sessionID := fmt.Sprintf("%s-%d-%d", repoName, entry.PRNumber, time.Now().Unix())
	logPath := filepath.Join(d.dataDir, "logs", "sessions", sessionID+".log")

	var providerEnv map[string]string
	if pc, ok := d.cfg.Providers[resolved.Provider]; ok {
		providerEnv = pc.Env
	}

	handle, err := prov.Launch(model.LaunchParams{
		WorktreePath: wtPath,
		Prompt:       promptText,
		PRNumber:     entry.PRNumber,
		RepoName:     repoName,
		LogPath:      logPath,
		Env:          providerEnv,
	})
	if err != nil {
		d.logger.Error("Failed to launch provider",
			RepoField(repoName), PRField(entry.PRNumber), ErrField(err))
		return
	}

	session := model.FixSession{
		ID:           sessionID,
		RepoName:     repoName,
		PRNumber:     entry.PRNumber,
		Provider:     prov.Name(),
		PID:          handle.PID(),
		WorktreePath: wtPath,
		StartedAt:    time.Now(),
		Status:       model.SessionRunning,
	}

	d.procs.Track(session, handle)
	d.writeSessionsFile()

	_ = d.store.Update(entry.WatchKey(), func(e *model.WatchEntry) {
		e.LastSessionID = sessionID
		e.AttemptCount++
		now := time.Now()
		e.LastCheckedAt = &now
	})

	d.logger.Info("Launched fix session",
		RepoField(repoName), PRField(entry.PRNumber), SessionField(sessionID),
		Field("provider", prov.Name()), Field("pid", handle.PID()),
		EventField("session_launched"))
}

// ---------------------------------------------------------------------------
// Shutdown
// ---------------------------------------------------------------------------

func (d *Daemon) shutdown() {
	d.logger.Info("Daemon shutting down", EventField("shutdown"))
	d.procs.KillAll(30 * time.Second)
	d.writeSessionsFile()
	d.logger.Info("Daemon stopped", EventField("shutdown_complete"))
}

func (d *Daemon) writeSessionsFile() {
	sessions := d.procs.AllSessions()
	path := process.SessionsFilePath(d.dataDir)
	if err := process.WriteSessionsFile(path, sessions); err != nil {
		d.logger.Error("Failed to write sessions file", ErrField(err))
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

