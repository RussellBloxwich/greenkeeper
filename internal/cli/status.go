package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/process"
	"github.com/russellbloxwich/greenkeeper/internal/store"
)

func runStatus(app *App, args []string) error {
	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	dataDir := app.DataDir()
	daemonRunning, daemonPID := isDaemonRunning(dataDir)
	repoCount := len(cfg.Repos)

	ws := store.New(app.WatchStorePath())
	entries, err := ws.List()
	if err != nil {
		app.Errorf("Warning: could not read watchlist: %v\n", err)
	}
	watchedCount := len(entries)

	globalLimit := cfg.Daemon.MaxConcurrent

	sessionsPath := filepath.Join(dataDir, "sessions.json")
	sessionsData, sessionsErr := process.ReadSessionsFile(sessionsPath)
	var activeCount int
	hasSessionInfo := sessionsErr == nil && sessionsData != nil
	if hasSessionInfo {
		activeCount = len(sessionsData.Sessions)
	}

	if app.Opts.JSON {
		result := map[string]interface{}{
			"daemon_running": daemonRunning,
			"daemon_pid":     daemonPID,
			"repos":          repoCount,
			"watched_prs":    watchedCount,
			"data_dir":       dataDir,
			"max_concurrent": globalLimit,
		}
		if hasSessionInfo {
			result["sessions_active"] = activeCount
		} else {
			result["sessions_active"] = nil
		}
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(result)
	}

	if daemonRunning {
		uptime := daemonUptime(dataDir)
		if uptime != "" {
			app.Printf("%-10s %s (PID %d, uptime %s)\n", "Daemon", app.Green("running"), daemonPID, uptime)
		} else {
			app.Printf("%-10s %s (PID %d)\n", "Daemon", app.Green("running"), daemonPID)
		}
	} else {
		app.Printf("%-10s %s\n", "Daemon", app.Red("stopped"))
	}

	app.Printf("%-10s %d registered\n", "Repos", repoCount)
	app.Printf("%-10s %d PRs\n", "Watched", watchedCount)

	if hasSessionInfo {
		countStr := fmt.Sprintf("%d/%d", activeCount, globalLimit)
		if activeCount > 0 {
			countStr = app.Green(countStr)
		}
		app.Printf("%-10s %s active (global limit: %d)\n", "Sessions", countStr, globalLimit)
	} else {
		app.Printf("%-10s %s (global limit: %d)\n", "Sessions", app.Dim("N/A"), globalLimit)
	}

	if hasSessionInfo && len(sessionsData.Sessions) > 0 {
		app.Printf("\nActive Sessions:\n")
		for _, s := range sessionsData.Sessions {
			dur := time.Since(s.StartedAt).Truncate(time.Second)
			statusStr := string(s.Status)
			switch s.Status {
			case model.SessionRunning:
				statusStr = app.Green("running")
			case model.SessionKilled:
				statusStr = app.Red("killed")
			case model.SessionFailed:
				statusStr = app.Red("failed")
			}
			app.Printf("  %-20s #%-5d %-10s %-10s %s\n",
				s.RepoName, s.PRNumber, app.Dim(s.Provider), statusStr, formatDuration(dur))
		}
	}

	return nil
}

func isDaemonRunning(dataDir string) (bool, int) {
	pidPath := filepath.Join(dataDir, "daemon.pid")
	data, err := os.ReadFile(pidPath)
	if err != nil {
		return false, 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return false, 0
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return false, 0
	}
	return true, pid
}

func daemonUptime(dataDir string) string {
	pidPath := filepath.Join(dataDir, "daemon.pid")
	info, err := os.Stat(pidPath)
	if err != nil {
		return ""
	}
	dur := time.Since(info.ModTime()).Truncate(time.Second)
	return formatDuration(dur)
}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

func formatDurationShort(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}
