package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/github"
	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/process"
	"github.com/russellbloxwich/greenkeeper/internal/store"
)

type listEntry struct {
	RepoName   string `json:"repo_name"`
	PRNumber   int    `json:"pr_number"`
	Title      string `json:"title"`
	Branch     string `json:"branch"`
	BaseBranch string `json:"base_branch"`
	CIStatus   string `json:"ci_status"`
	Mergeable  string `json:"mergeable"`
	PRState    string `json:"pr_state"`
	Session    string `json:"session"`
}

func runList(app *App, args []string) error {
	repoFilter, _ := extractFlag(args, "--repo")

	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	ws := store.New(app.WatchStorePath())
	var entries []model.WatchEntry

	if repoFilter != "" {
		entries, err = ws.ListByRepo(repoFilter)
	} else {
		entries, err = ws.List()
	}
	if err != nil {
		return fmt.Errorf("reading watchlist: %w", err)
	}

	if len(entries) == 0 {
		if app.Opts.JSON {
			app.Printf("[]\n")
			return nil
		}
		app.Printf("No PRs being watched.\n")
		return nil
	}

	sessionsPath := filepath.Join(app.DataDir(), "sessions.json")
	sessionsData, _ := process.ReadSessionsFile(sessionsPath)
	sessionMap := make(map[string]*process.SessionSnapshot)
	if sessionsData != nil {
		for i := range sessionsData.Sessions {
			s := &sessionsData.Sessions[i]
			key := fmt.Sprintf("%s#%d", s.RepoName, s.PRNumber)
			sessionMap[key] = s
		}
	}

	gh := github.NewClient()

	type displayEntry struct {
		entry  model.WatchEntry
		health *model.PRHealthSnapshot
	}

	grouped := make(map[string][]displayEntry)
	var jsonEntries []listEntry

	for _, e := range entries {
		resolved := config.ResolveRepoConfig(cfg, e.RepoName, "")
		health, _ := gh.GetPRHealth(resolved.Owner, resolved.Repo, e.PRNumber, resolved.ReviewBotUsernames)

		de := displayEntry{entry: e, health: health}
		grouped[e.RepoName] = append(grouped[e.RepoName], de)

		if app.Opts.JSON {
			le := listEntry{
				RepoName:   e.RepoName,
				PRNumber:   e.PRNumber,
				Title:      e.Title,
				Branch:     e.Branch,
				BaseBranch: e.BaseBranch,
				Session:    sessionStatusStrPlain(sessionMap, e.RepoName, e.PRNumber),
			}
			if health != nil {
				le.CIStatus = formatCIStatusPlain(health)
				le.Mergeable = string(health.Mergeable)
				le.PRState = string(health.PRState)
			}
			jsonEntries = append(jsonEntries, le)
		}
	}

	if app.Opts.JSON {
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(jsonEntries)
	}

	repoNames := make([]string, 0, len(grouped))
	for name := range grouped {
		repoNames = append(repoNames, name)
	}
	sort.Strings(repoNames)

	for _, repoName := range repoNames {
		des := grouped[repoName]
		app.Printf("%s\n", app.Bold(repoName))
		app.Printf("  %-6s %-24s %-16s %s\n", "PR", "BRANCH", "CI", "SESSION")
		for _, de := range des {
			ciStr := app.InactiveIcon() + " unknown"
			if de.health != nil {
				ciStr = formatCIStatus(app, de.health)
			}
			sessStr := sessionStatusStr(app, sessionMap, de.entry.RepoName, de.entry.PRNumber)
			app.Printf("  #%-5d %-24s %-16s %s\n",
				de.entry.PRNumber,
				truncate(de.entry.Branch, 24),
				ciStr,
				sessStr,
			)
		}
		app.Printf("\n")
	}

	return nil
}

func sessionStatusStr(app *App, sessionMap map[string]*process.SessionSnapshot, repoName string, prNumber int) string {
	key := fmt.Sprintf("%s#%d", repoName, prNumber)
	if s, ok := sessionMap[key]; ok {
		dur := time.Since(s.StartedAt).Truncate(time.Second)
		switch s.Status {
		case model.SessionRunning:
			return app.Green(fmt.Sprintf("running (%s)", formatDurationShort(dur)))
		case model.SessionKilled:
			return app.Red("killed")
		default:
			return app.Dim(string(s.Status))
		}
	}
	return app.Dim("idle")
}

func formatCIStatus(app *App, h *model.PRHealthSnapshot) string {
	if h.Mergeable == model.Conflicting {
		return app.ActiveIcon() + " conflict"
	}
	if h.CIFailures > 0 {
		return app.FailIcon() + fmt.Sprintf(" %d failing", h.CIFailures)
	}
	if h.CIPending > 0 {
		return app.PendingIcon() + fmt.Sprintf(" %d pending", h.CIPending)
	}
	if h.CITotal > 0 {
		return app.SuccessIcon() + " clean"
	}
	return app.InactiveIcon() + " no checks"
}

func formatCIStatusPlain(h *model.PRHealthSnapshot) string {
	if h.Mergeable == model.Conflicting {
		return "conflict"
	}
	if h.CIFailures > 0 {
		return fmt.Sprintf("%d failing", h.CIFailures)
	}
	if h.CIPending > 0 {
		return fmt.Sprintf("%d pending", h.CIPending)
	}
	if h.CITotal > 0 {
		return "clean"
	}
	return "no checks"
}

func sessionStatusStrPlain(sessionMap map[string]*process.SessionSnapshot, repoName string, prNumber int) string {
	key := fmt.Sprintf("%s#%d", repoName, prNumber)
	if s, ok := sessionMap[key]; ok {
		dur := time.Since(s.StartedAt).Truncate(time.Second)
		switch s.Status {
		case model.SessionRunning:
			return fmt.Sprintf("running (%s)", formatDurationShort(dur))
		case model.SessionKilled:
			return "killed"
		default:
			return string(s.Status)
		}
	}
	return "idle"
}
