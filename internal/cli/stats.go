package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type logEntry struct {
	TS    string `json:"ts"`
	Level string `json:"level"`
	Msg   string `json:"msg"`
	Event string `json:"event"`
	Repo  string `json:"repo"`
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

func runStats(app *App, _ []string) error {
	dataDir := app.DataDir()
	logPath := filepath.Join(dataDir, "logs", "daemon.jsonl")

	f, err := os.Open(logPath)
	if err != nil {
		return fmt.Errorf("opening daemon log: %w", err)
	}
	defer f.Close()

	prMap := make(map[string]*prStats)
	var totalSessions, totalSuccess, totalFailed, totalKilled int
	var firstTS, lastTS time.Time

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 256*1024), 1024*1024)

	for scanner.Scan() {
		var entry logEntry
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			continue
		}

		if ts, err := time.Parse(time.RFC3339, entry.TS); err == nil {
			if firstTS.IsZero() || ts.Before(firstTS) {
				firstTS = ts
			}
			if ts.After(lastTS) {
				lastTS = ts
			}
		}

		if entry.Event != "session_finished" && entry.Event != "session_killed" {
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
		totalSessions++

		switch entry.Status {
		case "succeeded":
			ps.Success++
			totalSuccess++
		case "failed":
			ps.Failed++
			totalFailed++
		case "killed":
			ps.Killed++
			totalKilled++
		}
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

	if app.Opts.JSON {
		prs := make([]map[string]interface{}, 0, len(prMap))
		for _, ps := range prMap {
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

		keys := make([]string, 0, len(prMap))
		for k := range prMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			ps := prMap[k]
			app.Printf("  %-25s #%-5d %-8d %-8d %-8d %d\n",
				truncate(ps.Repo, 25), ps.PR, ps.Sessions, ps.Success, ps.Failed, ps.Killed)
		}
	}

	return nil
}
