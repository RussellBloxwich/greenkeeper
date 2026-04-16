package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/process"
	"github.com/russellbloxwich/greenkeeper/internal/store"
)

func runClean(app *App, args []string) error {
	repoFilter, args := extractFlag(args, "--repo")
	all, args := extractBoolFlag(args, "--all")
	dryRun, _ := extractBoolFlag(args, "--dry-run")

	dataDir := app.DataDir()
	ws := store.New(app.WatchStorePath())

	entries, err := ws.List()
	if err != nil {
		return fmt.Errorf("reading watchlist: %w", err)
	}

	activeWorktrees := make(map[string]bool)
	for _, e := range entries {
		key := filepath.Join(e.RepoName, fmt.Sprintf("pr-%d", e.PRNumber))
		activeWorktrees[key] = true
	}

	// Track worktrees with a running session so --all does not kill them.
	runningWorktrees := make(map[string]bool)
	sessionsPath := filepath.Join(dataDir, "sessions.json")
	if sd, err := process.ReadSessionsFile(sessionsPath); err == nil {
		for _, s := range sd.Sessions {
			if s.Status == model.SessionRunning {
				key := filepath.Join(s.RepoName, fmt.Sprintf("pr-%d", s.PRNumber))
				runningWorktrees[key] = true
			}
		}
	}

	worktreeRoot := filepath.Join(dataDir, "worktrees")
	removedWorktrees := 0

	if info, err := os.Stat(worktreeRoot); err == nil && info.IsDir() {
		err := filepath.Walk(worktreeRoot, func(path string, info os.FileInfo, err error) error {
			if err != nil || !info.IsDir() {
				return nil
			}

			rel, err := filepath.Rel(worktreeRoot, path)
			if err != nil || rel == "." {
				return nil
			}

			parts := strings.Split(rel, string(filepath.Separator))
			dirName := parts[len(parts)-1]
			if !strings.HasPrefix(dirName, "pr-") {
				return nil
			}

			repoName := strings.Join(parts[:len(parts)-1], "/")
			if repoFilter != "" && repoName != repoFilter {
				return filepath.SkipDir
			}

			if !activeWorktrees[rel] || (all && !runningWorktrees[rel]) {
				if dryRun {
					app.Printf("  %s Would remove worktree: %s\n", app.Dim("(dry-run)"), rel)
				} else {
					_ = os.RemoveAll(path)
					app.Printf("  %s Removed worktree: %s\n", app.SuccessIcon(), rel)
				}
				removedWorktrees++
				return filepath.SkipDir
			}

			return filepath.SkipDir
		})
		if err != nil {
			app.Errorf("%s Error walking worktrees: %v\n", app.WarnIcon(), err)
		}
	}

	removedLogs := 0
	sessLogDir := filepath.Join(dataDir, "logs", "sessions")
	if info, err := os.Stat(sessLogDir); err == nil && info.IsDir() {
		logEntries, _ := os.ReadDir(sessLogDir)
		cutoff := time.Now().Add(-7 * 24 * time.Hour)

		for _, entry := range logEntries {
			if entry.IsDir() {
				continue
			}
			finfo, err := entry.Info()
			if err != nil {
				continue
			}
			staleLog := finfo.ModTime().Before(cutoff)
		if staleLog || all {
				logPath := filepath.Join(sessLogDir, entry.Name())
				if dryRun {
					app.Printf("  %s Would remove log: %s\n", app.Dim("(dry-run)"), entry.Name())
				} else {
					_ = os.Remove(logPath)
					app.Printf("  %s Removed log: %s\n", app.SuccessIcon(), entry.Name())
				}
				removedLogs++
			}
		}
	}

	if app.Opts.JSON {
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]interface{}{
			"worktrees_removed": removedWorktrees,
			"logs_removed":      removedLogs,
			"dry_run":           dryRun,
		})
	}

	if removedWorktrees == 0 && removedLogs == 0 {
		app.Printf("Nothing to clean.\n")
	} else {
		summary := fmt.Sprintf("%d worktree(s), %d log file(s)", removedWorktrees, removedLogs)
		if dryRun {
			app.Printf("\n%s %s\n", app.Dim("Would remove"), app.Dim(summary))
		} else {
			app.Printf("\n%s %s\n", app.Green("Removed"), summary)
		}
	}

	return nil
}
