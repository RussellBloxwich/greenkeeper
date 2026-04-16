package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/store"
)

var validRepoName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func runRepo(app *App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: greenkeeper repo <add|remove|list>")
	}

	sub := args[0]
	subArgs := args[1:]

	switch sub {
	case "add":
		return runRepoAdd(app, subArgs)
	case "remove":
		return runRepoRemove(app, subArgs)
	case "list":
		return runRepoList(app, subArgs)
	default:
		return fmt.Errorf("unknown repo subcommand: %s (expected add, remove, or list)", sub)
	}
}

func runRepoAdd(app *App, args []string) error {
	nameFlag, args := extractFlag(args, "--name")
	providerFlag, args := extractFlag(args, "--provider")
	yes, args := extractBoolFlag(args, "--yes")
	if !yes {
		yes, args = extractBoolFlag(args, "-y")
	}

	pathArg := "."
	if len(args) > 0 && !strings.HasPrefix(args[0], "--") {
		pathArg = args[0]
	}

	absPath, err := filepath.Abs(pathArg)
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
	}

	if _, err := os.Stat(filepath.Join(absPath, ".git")); os.IsNotExist(err) {
		return fmt.Errorf("%s is not a git repository", absPath)
	}

	remoteURL, err := detectGitRemoteURLInDir(absPath)
	if err != nil {
		return fmt.Errorf("no git remote found: %w", err)
	}

	owner, repo, ok := parseGitHubRemote(remoteURL)
	if !ok {
		return fmt.Errorf("could not parse GitHub remote URL: %s", remoteURL)
	}

	repoKey := filepath.Base(absPath)
	if nameFlag != "" {
		repoKey = nameFlag
	}

	if !validRepoName.MatchString(repoKey) {
		return fmt.Errorf("invalid repo name %q: must match [a-zA-Z0-9._-]+", repoKey)
	}

	cfg, err := app.LoadConfig()
	if err != nil {
		cfg = config.DefaultConfig()
	}

	if _, exists := cfg.Repos[repoKey]; exists {
		app.Printf("Repository %s is already registered\n", repoKey)
		return nil
	}

	defaultBranch := detectDefaultBranch(absPath)

	rc := config.RepoConfig{
		Path:          absPath,
		DefaultBranch: defaultBranch,
		Owner:         owner,
		Repo:          repo,
	}
	if providerFlag != "" {
		rc.Provider = providerFlag
	}

	if !yes && stdinIsTerminal() {
		app.Printf("Register %s (%s)?\n", repoKey, absPath)
		app.Printf("  Default branch: %s\n", defaultBranch)
		if providerFlag != "" {
			app.Printf("  Provider: %s\n", providerFlag)
		}
		app.Printf("Confirm? [Y/n] ")
		scanner := bufio.NewScanner(os.Stdin)
		if scanner.Scan() && isNo(scanner.Text()) {
			app.Printf("Aborted.\n")
			return nil
		}
	}

	cfg.Repos[repoKey] = rc

	if err := config.Save(cfg, app.ConfigPath()); err != nil {
		return fmt.Errorf("saving config: %w", err)
	}

	app.Printf("%s Registered %s (%s)\n", app.SuccessIcon(), repoKey, absPath)
	return nil
}

func runRepoRemove(app *App, args []string) error {
	keepData, args := extractBoolFlag(args, "--keep-data")

	if len(args) == 0 {
		return fmt.Errorf("usage: greenkeeper repo remove <owner/repo> [--keep-data]")
	}

	repoName := args[0]

	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	if _, exists := cfg.Repos[repoName]; !exists {
		return fmt.Errorf("repository %q is not registered", repoName)
	}

	delete(cfg.Repos, repoName)

	if err := config.Save(cfg, app.ConfigPath()); err != nil {
		return fmt.Errorf("saving config: %w", err)
	}

	app.Printf("%s Removed %s\n", app.SuccessIcon(), repoName)

	if !keepData {
		wtDir := filepath.Join(app.DataDir(), "worktrees", repoName)
		if _, err := os.Stat(wtDir); err == nil {
			_ = os.RemoveAll(wtDir)
			app.Printf("  %s Cleaned worktree data\n", app.SuccessIcon())
		}

		ws := store.New(app.WatchStorePath())
		if err := ws.RemoveByRepo(repoName); err == nil {
			app.Printf("  %s Removed watchlist entries\n", app.SuccessIcon())
		}
	}

	return nil
}

func runRepoList(app *App, _ []string) error {
	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	if len(cfg.Repos) == 0 {
		if app.Opts.JSON {
			app.Printf("[]\n")
			return nil
		}
		app.Printf("No repositories registered. Run 'greenkeeper repo add' to register one.\n")
		return nil
	}

	ws := store.New(app.WatchStorePath())
	allEntries, _ := ws.List()
	prCountByRepo := make(map[string]int)
	for _, e := range allEntries {
		prCountByRepo[e.RepoName]++
	}

	if app.Opts.JSON {
		type repoEntry struct {
			Name       string `json:"name"`
			Path       string `json:"path"`
			Provider   string `json:"provider,omitempty"`
			PRsWatched int    `json:"prs_watched"`
		}
		var names []string
		for name := range cfg.Repos {
			names = append(names, name)
		}
		sort.Strings(names)
		var entries []repoEntry
		for _, name := range names {
			rc := cfg.Repos[name]
			entries = append(entries, repoEntry{
				Name:       name,
				Path:       rc.Path,
				Provider:   rc.Provider,
				PRsWatched: prCountByRepo[name],
			})
		}
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(entries)
	}

	app.Printf("%-30s %-50s %-12s %s\n", "REPO", "PATH", "PROVIDER", "PRs WATCHED")

	repoNames := make([]string, 0, len(cfg.Repos))
	for name := range cfg.Repos {
		repoNames = append(repoNames, name)
	}
	sort.Strings(repoNames)

	for _, name := range repoNames {
		rc := cfg.Repos[name]
		prov := rc.Provider
		if prov == "" {
			prov = app.Dim("(default)")
		}
		app.Printf("%-30s %-50s %-12s %d\n", name, rc.Path, prov, prCountByRepo[name])
	}

	return nil
}

func detectGitRemoteURLInDir(dir string) (string, error) {
	cmd := exec.Command("git", "-C", dir, "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func detectDefaultBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "symbolic-ref", "refs/remotes/origin/HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "main"
	}
	ref := strings.TrimSpace(string(out))
	if parts := strings.SplitN(ref, "/", 4); len(parts) == 4 {
		return parts[3]
	}
	return "main"
}
