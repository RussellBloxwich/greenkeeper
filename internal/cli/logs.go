package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func runLogs(app *App, args []string) error {
	daemonFlag, args := extractBoolFlag(args, "--daemon")
	prFlag, args := extractFlag(args, "--pr")
	sessionFlag, args := extractFlag(args, "--session")
	followFlag, args := extractBoolFlag(args, "--follow")
	if !followFlag {
		followFlag, args = extractBoolFlag(args, "-f")
	}
	linesFlag, args := extractFlag(args, "--lines")
	if linesFlag == "" {
		linesFlag, args = extractFlag(args, "-n")
	}

	numLines := 50
	if linesFlag != "" {
		n, err := strconv.Atoi(linesFlag)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid --lines value: %s", linesFlag)
		}
		numLines = n
	}

	dataDir := app.DataDir()

	if daemonFlag {
		logPath := filepath.Join(dataDir, "logs", "daemon.jsonl")
		return showLog(app, logPath, numLines, followFlag)
	}

	if sessionFlag != "" {
		logPath := filepath.Join(dataDir, "logs", "sessions", sessionFlag+".log")
		return showLog(app, logPath, numLines, followFlag)
	}

	if prFlag != "" {
		repoFlag, _ := extractFlag(args, "--repo")
		logs, err := findSessionLogs(dataDir, prFlag, repoFlag)
		if err != nil {
			return err
		}
		if len(logs) == 0 {
			return fmt.Errorf("no session logs found for PR %s", prFlag)
		}
		return showLog(app, logs[len(logs)-1], numLines, followFlag)
	}

	// Default to daemon log when no flags specified (SPEC 6.2.9)
	logPath := filepath.Join(dataDir, "logs", "daemon.jsonl")
	return showLog(app, logPath, numLines, followFlag)
}

func findSessionLogs(dataDir, prNumber, repoName string) ([]string, error) {
	sessDir := filepath.Join(dataDir, "logs", "sessions")
	entries, err := os.ReadDir(sessDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("scanning session logs: %w", err)
	}

	prefix := fmt.Sprintf("-%s-", prNumber)
	var result []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".log") {
			continue
		}
		if repoName != "" {
			if strings.HasPrefix(name, repoName+prefix) {
				result = append(result, filepath.Join(sessDir, name))
			}
		} else if strings.Contains(name, prefix) {
			result = append(result, filepath.Join(sessDir, name))
		}
	}

	sort.Strings(result)
	return result, nil
}

func showLog(app *App, path string, numLines int, follow bool) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return fmt.Errorf("log file not found: %s", path)
	}

	if follow {
		app.Printf("%s\n", app.Dim(fmt.Sprintf("-- following %s --", filepath.Base(path))))
	} else {
		app.Printf("%s\n", app.Dim(fmt.Sprintf("-- %s (last %d lines) --", filepath.Base(path), numLines)))
	}

	lines, err := tailLines(path, numLines)
	if err != nil {
		return fmt.Errorf("reading log: %w", err)
	}

	for _, line := range lines {
		app.Printf("%s\n", line)
	}

	if follow {
		return tailFollow(path, app.stdout)
	}

	return nil
}

func tailLines(path string, n int) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if n > 0 && n < len(lines) {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

func tailFollow(path string, w io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return err
	}

	buf := make([]byte, 4096)
	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
		}
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		time.Sleep(200 * time.Millisecond)
	}
}
