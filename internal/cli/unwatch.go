package cli

import (
	"fmt"
	"strconv"
	"syscall"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/process"
	"github.com/russellbloxwich/greenkeeper/internal/store"
	"github.com/russellbloxwich/greenkeeper/internal/worktree"
)

func runUnwatch(app *App, args []string) error {
	repoFlag, args := extractFlag(args, "--repo")
	keepWorktree, args := extractBoolFlag(args, "--keep-worktree")

	if len(args) == 0 {
		return fmt.Errorf("usage: greenkeeper unwatch <pr_number> [--repo <owner/repo>] [--keep-worktree]")
	}

	prNumber, err := strconv.Atoi(args[0])
	if err != nil || prNumber <= 0 {
		return fmt.Errorf("invalid PR number: %s", args[0])
	}

	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	repo, err := resolveRepo(cfg, repoFlag)
	if err != nil {
		return err
	}

	key := model.WatchKey{RepoName: repo.Name, PRNumber: prNumber}

	ws := store.New(app.WatchStorePath())
	if err := ws.Remove(key); err != nil {
		return fmt.Errorf("removing from watchlist: %w", err)
	}

	killActiveSession(app, repo.Name, prNumber)

	if !keepWorktree {
		wm := worktree.New(app.DataDir())
		if wm.Exists(repo.Name, prNumber) {
			if err := wm.Remove(repo.Name, prNumber, repo.Path); err != nil {
				app.Errorf("%s Failed to remove worktree: %v\n", app.WarnIcon(), err)
			} else {
				app.Printf("  %s Removed worktree\n", app.SuccessIcon())
			}
		}
	}

	app.Printf("%s Unwatched PR #%d in %s\n", app.SuccessIcon(), prNumber, repo.Name)
	return nil
}

// killActiveSession reads the daemon's sessions file and sends SIGTERM to any
// active agent process for this PR, waiting up to 10 seconds for exit.
func killActiveSession(app *App, repoName string, prNumber int) {
	path := process.SessionsFilePath(app.DataDir())
	data, err := process.ReadSessionsFile(path)
	if err != nil || data == nil {
		return
	}

	for _, s := range data.Sessions {
		if s.RepoName != repoName || s.PRNumber != prNumber || s.PID <= 0 {
			continue
		}

		if err := syscall.Kill(s.PID, 0); err != nil {
			return
		}
		if err := syscall.Kill(s.PID, syscall.SIGTERM); err != nil {
			app.Errorf("%s Failed to terminate session process (PID %d): %v\n", app.WarnIcon(), s.PID, err)
			return
		}

		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(s.PID, 0); err != nil {
				app.Printf("  %s Terminated active session (PID %d)\n", app.SuccessIcon(), s.PID)
				return
			}
			time.Sleep(200 * time.Millisecond)
		}

		_ = syscall.Kill(s.PID, syscall.SIGKILL)
		app.Printf("  %s Force-killed active session (PID %d)\n", app.SuccessIcon(), s.PID)
		return
	}
}
