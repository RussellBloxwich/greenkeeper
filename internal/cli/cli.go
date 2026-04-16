package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/model"
)

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

// GlobalOptions holds flags available on all commands.
type GlobalOptions struct {
	ConfigPath string
	DataDir    string
	LogLevel   string
	NoColor    bool
	JSON       bool
	Help       bool
}

// App holds shared state for all command handlers.
type App struct {
	Opts   GlobalOptions
	stdout io.Writer
	stderr io.Writer
	color  bool
}

const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorBlue   = "\033[34m"
	colorDim    = "\033[2m"
	colorBold   = "\033[1m"
)

func (a *App) Printf(format string, args ...interface{}) {
	_, _ = fmt.Fprintf(a.stdout, format, args...)
}

func (a *App) Errorf(format string, args ...interface{}) {
	_, _ = fmt.Fprintf(a.stderr, format, args...)
}

func (a *App) colorize(code, s string) string {
	if !a.color {
		return s
	}
	return code + s + colorReset
}

func (a *App) Green(s string) string  { return a.colorize(colorGreen, s) }
func (a *App) Red(s string) string    { return a.colorize(colorRed, s) }
func (a *App) Yellow(s string) string { return a.colorize(colorYellow, s) }
func (a *App) Blue(s string) string   { return a.colorize(colorBlue, s) }
func (a *App) Dim(s string) string    { return a.colorize(colorDim, s) }
func (a *App) Bold(s string) string   { return a.colorize(colorBold, s) }

func (a *App) SuccessIcon() string  { return a.Green("✓") }
func (a *App) FailIcon() string     { return a.Red("✗") }
func (a *App) PendingIcon() string  { return a.Yellow("●") }
func (a *App) ActiveIcon() string   { return a.Red("⚡") }
func (a *App) InactiveIcon() string { return a.Dim("-") }
func (a *App) WarnIcon() string     { return a.Yellow("!") }
func (a *App) InfoIcon() string     { return a.Blue("i") }

func (a *App) DataDir() string {
	if a.Opts.DataDir != "" {
		return a.Opts.DataDir
	}
	return config.DataDir()
}

func (a *App) ConfigPath() string {
	if a.Opts.ConfigPath != "" {
		return a.Opts.ConfigPath
	}
	return filepath.Join(a.DataDir(), "config.toml")
}

func (a *App) LoadConfig() (*config.Config, error) {
	cfg, err := config.Load(a.ConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("config not found at %s; run 'greenkeeper init' first", a.ConfigPath())
		}
		return nil, err
	}
	return cfg, nil
}

func (a *App) WatchStorePath() string {
	return filepath.Join(a.DataDir(), "watchlist.json")
}

type command struct {
	name    string
	summary string
	usage   string
	run     func(app *App, args []string) error
}

var commands = []command{
	{"init", "Initialize greenkeeper configuration", "greenkeeper init [--yes] [--provider <name>]", runInit},
	{"watch", "Watch a PR for fixes", "greenkeeper watch <pr_number> [--repo <name>]", runWatch},
	{"unwatch", "Stop watching a PR", "greenkeeper unwatch <pr_number> [--repo <name>]", runUnwatch},
	{"list", "List watched PRs", "greenkeeper list [--repo <name>]", runList},
	{"status", "Show daemon and session status", "greenkeeper status", runStatus},
	{"daemon", "Manage the background daemon", "greenkeeper daemon <start|stop|status> [--foreground]", runDaemon},
	{"logs", "View logs", "greenkeeper logs [--pr <N>] [--follow]", runLogs},
	{"repo", "Manage registered repositories", "greenkeeper repo <add|remove|list>", runRepo},
	{"config", "View or modify configuration", "greenkeeper config <show|edit|set> [key] [value]", runConfigCmd},
	{"clean", "Remove stale worktrees and logs", "greenkeeper clean [--dry-run]", runClean},
	{"stats", "Show session statistics from daemon logs", "greenkeeper stats", runStats},
	{"doctor", "Check prerequisites and configuration", "greenkeeper doctor", runDoctor},
	{"version", "Print version information", "greenkeeper version", runVersion},
}

// Run is the main CLI entry point. Returns an exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "daemon-run" {
		return runDaemonProcess(args[1:], stderr)
	}

	opts, rest := parseGlobalFlags(args)
	colorEnabled := detectColor(stdout, opts.NoColor)

	app := &App{
		Opts:   opts,
		stdout: stdout,
		stderr: stderr,
		color:  colorEnabled,
	}

	if opts.Help || len(rest) == 0 {
		printUsage(app)
		if opts.Help {
			return 0
		}
		return 1
	}

	cmdName := rest[0]
	cmdArgs := rest[1:]

	if cmdName == "help" {
		printUsage(app)
		return 0
	}

	if cmdName == "completion" {
		if err := runCompletion(app, cmdArgs); err != nil {
			app.Errorf("Error: %v\n", err)
			return 1
		}
		return 0
	}

	if cmdName != "version" && cmdName != "doctor" {
		if err := CheckPrerequisites(); err != nil {
			app.Errorf("Error: %v\n", err)
			return 1
		}
	}

	for _, cmd := range commands {
		if cmd.name == cmdName {
			if hasHelpFlag(cmdArgs) {
				app.Printf("%s\n\n  %s\n\n%s %s\n", app.Bold(cmd.name), cmd.summary, app.Bold("Usage:"), cmd.usage)
				return 0
			}
			if err := cmd.run(app, cmdArgs); err != nil {
				app.Errorf("Error: %v\n", err)
				return 1
			}
			return 0
		}
	}

	app.Errorf("Unknown command: %s\n\n", cmdName)
	printUsage(app)
	return 1
}

func parseGlobalFlags(args []string) (GlobalOptions, []string) {
	var opts GlobalOptions
	var rest []string

	i := 0
	for i < len(args) {
		switch args[i] {
		case "--config":
			if i+1 < len(args) {
				opts.ConfigPath = args[i+1]
				i += 2
				continue
			}
		case "--data-dir":
			if i+1 < len(args) {
				opts.DataDir = args[i+1]
				i += 2
				continue
			}
		case "--log-level":
			if i+1 < len(args) {
				opts.LogLevel = args[i+1]
				i += 2
				continue
			}
		case "--no-color":
			opts.NoColor = true
			i++
			continue
		case "--json":
			opts.JSON = true
			i++
			continue
		case "--help", "-h":
			opts.Help = true
			i++
			continue
		}
		rest = append(rest, args[i])
		i++
	}

	return opts, rest
}

func detectColor(w io.Writer, noColor bool) bool {
	if noColor {
		return false
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if f, ok := w.(*os.File); ok {
		return isTerminal(f)
	}
	return false
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func stdinIsTerminal() bool {
	return isTerminal(os.Stdin)
}

func printUsage(app *App) {
	app.Printf("%s - autonomous PR maintenance tool\n\n", app.Bold("greenkeeper"))
	app.Printf("%s\n", app.Bold("Usage:"))
	app.Printf("  greenkeeper <command> [flags] [args]\n\n")
	app.Printf("%s\n", app.Bold("Commands:"))
	for _, cmd := range commands {
		app.Printf("  %-12s %s\n", cmd.name, app.Dim(cmd.summary))
	}
	app.Printf("  %-12s %s\n", "completion", app.Dim("Generate shell completions (bash|zsh|fish)"))
	app.Printf("\n%s\n", app.Bold("Global Flags:"))
	app.Printf("  --config <path>     %s\n", app.Dim("Override config file path"))
	app.Printf("  --data-dir <path>   %s\n", app.Dim("Override data directory"))
	app.Printf("  --log-level <level> %s\n", app.Dim("Override log level"))
	app.Printf("  --no-color          %s\n", app.Dim("Disable color output"))
	app.Printf("  --json              %s\n", app.Dim("Output in JSON format"))
	app.Printf("\n%s\n", app.Dim("Run 'greenkeeper <command> --help' for command-specific help."))
}

// resolveRepo finds the repository config from --repo flag or cwd git detection.
func resolveRepo(cfg *config.Config, repoFlag string) (*model.Repository, error) {
	if repoFlag != "" {
		rc, ok := cfg.Repos[repoFlag]
		if !ok {
			return nil, fmt.Errorf("repository %q not registered; run 'greenkeeper repo add'", repoFlag)
		}
		return repoFromConfig(repoFlag, rc), nil
	}

	gitRoot, err := detectGitRoot()
	if err != nil {
		return nil, fmt.Errorf("not in a git repository and --repo not specified")
	}

	absGitRoot, err := filepath.Abs(gitRoot)
	if err != nil {
		return nil, fmt.Errorf("resolving git root: %w", err)
	}

	for name, rc := range cfg.Repos {
		absPath, err := filepath.Abs(rc.Path)
		if err != nil {
			continue
		}
		if absPath == absGitRoot {
			return repoFromConfig(name, rc), nil
		}
	}

	return nil, fmt.Errorf("current directory is not a registered repository; use --repo or run 'greenkeeper repo add'")
}

func repoFromConfig(name string, rc config.RepoConfig) *model.Repository {
	owner := rc.Owner
	repo := rc.Repo
	if owner == "" || repo == "" {
		owner, repo = splitOwnerRepo(name)
	}
	return &model.Repository{
		Name:     name,
		Path:     rc.Path,
		Owner:    owner,
		Repo:     repo,
		Provider: rc.Provider,
	}
}

func splitOwnerRepo(name string) (string, string) {
	owner, repo, ok := strings.Cut(name, "/")
	if !ok {
		return name, name
	}
	return owner, repo
}

func detectGitRoot() (string, error) {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func detectGitRemoteURL() (string, error) {
	cmd := exec.Command("git", "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func parseGitHubRemote(rawURL string) (owner, repo string, ok bool) {
	rawURL = strings.TrimSuffix(rawURL, ".git")

	if strings.HasPrefix(rawURL, "git@github.com:") {
		parts := strings.SplitN(strings.TrimPrefix(rawURL, "git@github.com:"), "/", 2)
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			return parts[0], parts[1], true
		}
	}

	if idx := strings.Index(rawURL, "github.com/"); idx >= 0 {
		rest := rawURL[idx+len("github.com/"):]
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			return parts[0], parts[1], true
		}
	}

	return "", "", false
}

func extractFlag(args []string, name string) (string, []string) {
	var rest []string
	var value string
	for i := 0; i < len(args); i++ {
		if args[i] == name && i+1 < len(args) {
			value = args[i+1]
			i++
		} else {
			rest = append(rest, args[i])
		}
	}
	return value, rest
}

func extractBoolFlag(args []string, name string) (bool, []string) {
	var rest []string
	found := false
	for _, arg := range args {
		if arg == name {
			found = true
		} else {
			rest = append(rest, arg)
		}
	}
	return found, rest
}

func hasHelpFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

// CheckPrerequisites verifies that required external tools are available on PATH.
func CheckPrerequisites() error {
	if _, err := exec.LookPath("gh"); err != nil {
		return fmt.Errorf("GitHub CLI (gh) is not installed or not on PATH.\n  Install it from https://cli.github.com/")
	}
	if _, err := exec.LookPath("git"); err != nil {
		return fmt.Errorf("git is not installed or not on PATH.\n  Install it from https://git-scm.com/")
	}
	return nil
}

// PRRef is a parsed PR reference from user input.
type PRRef struct {
	Number int
	Owner  string
	Repo   string
}

// parsePRRef parses a PR reference from user input. Supported formats:
//   - 123 (bare PR number)
//   - https://github.com/owner/repo/pull/123 (and URL variants with trailing
//     path segments like /files, query strings like ?tab=checks, and fragments)
//   - owner/repo#123
func parsePRRef(s string) (PRRef, error) {
	s = strings.TrimSpace(s)

	// GitHub URL. We accept anything containing "github.com/<owner>/<repo>/pull/<N>".
	// This intentionally covers github.com and GitHub Enterprise hosts, and tolerates
	// trailing segments (/files, /commits), query strings, and fragments.
	if idx := strings.Index(s, "github.com/"); idx >= 0 && strings.Contains(s, "/pull/") {
		rest := s[idx+len("github.com/"):]
		// Strip everything after the first '?' or '#'.
		if q := strings.IndexAny(rest, "?#"); q >= 0 {
			rest = rest[:q]
		}
		parts := strings.SplitN(rest, "/", 5) // owner/repo/pull/<N>[/...]
		if len(parts) >= 4 && parts[2] == "pull" {
			numStr := strings.TrimRight(parts[3], "/")
			if n, err := strconv.Atoi(numStr); err == nil && n > 0 {
				return PRRef{Number: n, Owner: parts[0], Repo: parts[1]}, nil
			}
		}
		return PRRef{}, fmt.Errorf("could not parse PR URL: %s", s)
	}

	// owner/repo#123
	if idx := strings.Index(s, "#"); idx > 0 {
		slug := s[:idx]
		numStr := s[idx+1:]
		if o, r, ok := strings.Cut(slug, "/"); ok && o != "" && r != "" {
			n, err := strconv.Atoi(numStr)
			if err == nil && n > 0 {
				return PRRef{Number: n, Owner: o, Repo: r}, nil
			}
		}
		return PRRef{}, fmt.Errorf("could not parse PR reference: %s (expected owner/repo#N)", s)
	}

	// Bare integer
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return PRRef{}, fmt.Errorf("invalid PR number: %s (expected a number, URL, or owner/repo#N)", s)
	}
	return PRRef{Number: n}, nil
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
