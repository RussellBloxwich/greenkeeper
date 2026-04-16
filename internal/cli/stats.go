package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type logEntry struct {
	TS    string  `json:"ts"`
	Level string  `json:"level"`
	Msg   string  `json:"msg"`
	Event string  `json:"event"`
	Repo  string  `json:"repo"`
	PR    float64 `json:"pr"`

	ExitCode float64 `json:"exit_code"`
	Status   string  `json:"status"`
	Provider string  `json:"provider"`
	Session  string  `json:"session"`
}

type prStats struct {
	Repo     string
	PR       int
	Sessions int
	Success  int
	Failed   int
	Killed   int
}

// sessionOutcome is the final classification for a terminal session event.
type sessionOutcome int

const (
	outcomeUnknown sessionOutcome = iota
	outcomeSucceeded
	outcomeFailed
	outcomeKilled
)

// classifyEntry returns the outcome for a terminal session event. For non-terminal
// events it returns outcomeUnknown (caller should skip).
//
// Terminal events emitted by the daemon:
//   - session_finished: natural exit; status field distinguishes succeeded/failed.
//   - session_killed:   exceeded max_session_runtime and was killed.
//   - session_orphaned: PR was unwatched while a session was running and was killed.
func classifyEntry(e logEntry) sessionOutcome {
	switch e.Event {
	case "session_killed", "session_orphaned":
		return outcomeKilled
	case "session_finished":
		switch e.Status {
		case "succeeded":
			return outcomeSucceeded
		case "killed":
			return outcomeKilled
		case "failed":
			return outcomeFailed
		default:
			return outcomeFailed
		}
	default:
		return outcomeUnknown
	}
}

// daemonLogPaths returns the active daemon log followed by its rotated siblings
// (daemon.jsonl.1, daemon.jsonl.2, ...) in chronological order (oldest first).
func daemonLogPaths(dataDir string) []string {
	base := filepath.Join(dataDir, "logs", "daemon.jsonl")

	var rotated []string
	for i := 1; ; i++ {
		p := fmt.Sprintf("%s.%d", base, i)
		if _, err := os.Stat(p); err != nil {
			break
		}
		rotated = append(rotated, p)
	}

	// Oldest first, then active. That way a scanner sees events in time order.
	paths := make([]string, 0, len(rotated)+1)
	for i := len(rotated) - 1; i >= 0; i-- {
		paths = append(paths, rotated[i])
	}
	paths = append(paths, base)
	return paths
}

func runStats(app *App, _ []string) error {
	paths := daemonLogPaths(app.DataDir())

	prMap := make(map[string]*prStats)
	var totalSessions, totalSuccess, totalFailed, totalKilled int
	var firstTS, lastTS time.Time
	openedAny := false

	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("opening %s: %w", path, err)
		}
		openedAny = true

		if err := scanDaemonLog(f, prMap, &totalSessions, &totalSuccess, &totalFailed, &totalKilled, &firstTS, &lastTS); err != nil {
			_ = f.Close()
			return err
		}
		_ = f.Close()
	}

	if !openedAny {
		return fmt.Errorf("no daemon log found in %s", filepath.Join(app.DataDir(), "logs"))
	}

	if totalSessions == 0 {
		if app.Opts.JSON {
			return json.NewEncoder(app.stdout).Encode(map[string]interface{}{
				"total_sessions": 0,
			})
		}
		app.Printf("No session data found in daemon logs.\n")
		return nil
	}

	successRate := float64(totalSuccess) / float64(totalSessions) * 100

	keys := make([]string, 0, len(prMap))
	for k := range prMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	if app.Opts.JSON {
		prs := make([]map[string]interface{}, 0, len(prMap))
		for _, k := range keys {
			ps := prMap[k]
			prs = append(prs, map[string]interface{}{
				"repo":     ps.Repo,
				"pr":       ps.PR,
				"sessions": ps.Sessions,
				"success":  ps.Success,
				"failed":   ps.Failed,
				"killed":   ps.Killed,
			})
		}
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]interface{}{
			"total_sessions": totalSessions,
			"succeeded":      totalSuccess,
			"failed":         totalFailed,
			"killed":         totalKilled,
			"success_rate":   fmt.Sprintf("%.1f%%", successRate),
			"log_range":      fmt.Sprintf("%s to %s", firstTS.Format("2006-01-02"), lastTS.Format("2006-01-02")),
			"prs":            prs,
		})
	}

	app.Printf("%s\n\n", app.Bold("Session Statistics"))
	app.Printf("  Log period:     %s to %s\n", firstTS.Format("2006-01-02"), lastTS.Format("2006-01-02"))
	app.Printf("  Total sessions: %d\n", totalSessions)
	app.Printf("  Succeeded:      %s\n", app.Green(fmt.Sprintf("%d", totalSuccess)))
	app.Printf("  Failed:         %s\n", app.Red(fmt.Sprintf("%d", totalFailed)))
	app.Printf("  Killed:         %s\n", app.Yellow(fmt.Sprintf("%d", totalKilled)))
	app.Printf("  Success rate:   %.1f%%\n", successRate)

	if len(prMap) > 0 {
		app.Printf("\n%s\n\n", app.Bold("Per-PR Breakdown"))
		app.Printf("  %-25s %-6s %-8s %-8s %-8s %s\n", "REPO", "PR", "TOTAL", "OK", "FAIL", "KILL")

		for _, k := range keys {
			ps := prMap[k]
			app.Printf("  %-25s #%-5d %-8d %-8d %-8d %d\n",
				truncate(ps.Repo, 25), ps.PR, ps.Sessions, ps.Success, ps.Failed, ps.Killed)
		}
	}

	return nil
}

// scanDaemonLog parses one daemon JSONL stream and updates the aggregate counters.
// A session is only counted once per terminal event (session_finished OR session_killed,
// never both, since the daemon emits exactly one terminal event per session).
func scanDaemonLog(
	r io.Reader,
	prMap map[string]*prStats,
	totalSessions, totalSuccess, totalFailed, totalKilled *int,
	firstTS, lastTS *time.Time,
) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 256*1024), 1024*1024)

	for scanner.Scan() {
		var entry logEntry
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			continue
		}

		if ts, err := time.Parse(time.RFC3339, entry.TS); err == nil {
			if firstTS.IsZero() || ts.Before(*firstTS) {
				*firstTS = ts
			}
			if ts.After(*lastTS) {
				*lastTS = ts
			}
		}

		outcome := classifyEntry(entry)
		if outcome == outcomeUnknown {
			continue
		}

		prNum := int(entry.PR)
		key := fmt.Sprintf("%s#%d", entry.Repo, prNum)

		ps, ok := prMap[key]
		if !ok {
			ps = &prStats{Repo: entry.Repo, PR: prNum}
			prMap[key] = ps
		}

		ps.Sessions++
		*totalSessions++

		switch outcome {
		case outcomeSucceeded:
			ps.Success++
			*totalSuccess++
		case outcomeFailed:
			ps.Failed++
			*totalFailed++
		case outcomeKilled:
			ps.Killed++
			*totalKilled++
		}
	}

	return scanner.Err()
}
