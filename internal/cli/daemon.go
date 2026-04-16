package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/daemon"
)

func runDaemon(app *App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: greenkeeper daemon <start|stop|status>")
	}

	sub := args[0]
	subArgs := args[1:]

	switch sub {
	case "start":
		return runDaemonStart(app, subArgs)
	case "stop":
		return runDaemonStop(app, subArgs)
	case "status":
		return runDaemonStatusCmd(app, subArgs)
	default:
		return fmt.Errorf("unknown daemon subcommand: %s (expected start, stop, or status)", sub)
	}
}

func runDaemonStart(app *App, args []string) error {
	foreground, _ := extractBoolFlag(args, "--foreground")
	dataDir := app.DataDir()

	if running, pid := isDaemonRunning(dataDir); running {
		app.Printf("Daemon is already running (PID %d)\n", pid)
		return fmt.Errorf("daemon is already running (PID %d)", pid)
	}

	if foreground {
		return runDaemonInForeground(app)
	}

	binPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolving executable path: %w", err)
	}

	daemonArgs := []string{"daemon-run"}
	if app.Opts.ConfigPath != "" {
		daemonArgs = append(daemonArgs, "--config", app.Opts.ConfigPath)
	}
	if app.Opts.DataDir != "" {
		daemonArgs = append(daemonArgs, "--data-dir", app.Opts.DataDir)
	}
	if app.Opts.LogLevel != "" {
		daemonArgs = append(daemonArgs, "--log-level", app.Opts.LogLevel)
	}

	cmd := exec.Command(binPath, daemonArgs...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting daemon: %w", err)
	}
	_ = cmd.Process.Release()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		if running, pid := isDaemonRunning(dataDir); running {
			if app.Opts.JSON {
				return json.NewEncoder(app.stdout).Encode(map[string]interface{}{
					"started": true, "pid": pid,
				})
			}
			app.Printf("%s Daemon started (PID %d)\n", app.SuccessIcon(), pid)
			return nil
		}
	}

	app.Errorf("%s Daemon failed to start; check logs at %s\n",
		app.FailIcon(), filepath.Join(dataDir, "logs", "daemon.jsonl"))
	return fmt.Errorf("daemon did not become healthy within 5 seconds")
}

func runDaemonStop(app *App, _ []string) error {
	dataDir := app.DataDir()
	pidPath := filepath.Join(dataDir, "daemon.pid")

	jsonResult := func(stopped bool) error {
		if app.Opts.JSON {
			return json.NewEncoder(app.stdout).Encode(map[string]interface{}{
				"stopped": stopped,
			})
		}
		return nil
	}

	data, err := os.ReadFile(pidPath)
	if err != nil {
		if app.Opts.JSON {
			return jsonResult(true)
		}
		app.Printf("Daemon is not running.\n")
		return nil
	}

	pid, err := parsePID(data)
	if err != nil {
		_ = os.Remove(pidPath)
		if app.Opts.JSON {
			return jsonResult(true)
		}
		app.Printf("Daemon is not running (cleaned up invalid PID file).\n")
		return nil
	}

	if err := syscall.Kill(pid, 0); err != nil {
		_ = os.Remove(pidPath)
		if app.Opts.JSON {
			return jsonResult(true)
		}
		app.Printf("Daemon is not running (cleaned up stale PID file).\n")
		return nil
	}

	if !app.Opts.JSON {
		app.Printf("Stopping daemon (PID %d)...\n", pid)
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		if err := syscall.Kill(pid, 0); err != nil {
			_ = os.Remove(pidPath)
			if app.Opts.JSON {
				return jsonResult(true)
			}
			app.Printf("%s Daemon stopped\n", app.SuccessIcon())
			return nil
		}
	}

	_ = syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(500 * time.Millisecond)
	_ = os.Remove(pidPath)
	if app.Opts.JSON {
		return jsonResult(true)
	}
	app.Printf("%s Daemon killed (did not stop gracefully)\n", app.PendingIcon())
	return nil
}

func runDaemonStatusCmd(app *App, _ []string) error {
	dataDir := app.DataDir()
	running, pid := isDaemonRunning(dataDir)

	if app.Opts.JSON {
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]interface{}{
			"running": running,
			"pid":     pid,
		})
	}

	if running {
		app.Printf("%s Daemon is running (PID %d)\n", app.SuccessIcon(), pid)
		return nil
	}
	app.Printf("%s Daemon is not running\n", app.FailIcon())
	return fmt.Errorf("daemon is not running")
}

func runDaemonInForeground(app *App) error {
	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	if app.Opts.LogLevel != "" {
		cfg.Daemon.LogLevel = app.Opts.LogLevel
	}

	d, err := daemon.New(cfg, app.DataDir())
	if err != nil {
		return fmt.Errorf("initializing daemon: %w", err)
	}

	app.Printf("Starting daemon in foreground...\n")
	return d.Run(context.Background())
}

// runDaemonProcess is the entry point for the backgrounded daemon (daemon-run).
func runDaemonProcess(args []string, stderr io.Writer) int {
	opts, _ := parseGlobalFlags(args)

	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir = config.DataDir()
	}

	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		cfgPath = filepath.Join(dataDir, "config.toml")
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Error loading config: %v\n", err)
		return 1
	}

	if opts.LogLevel != "" {
		cfg.Daemon.LogLevel = opts.LogLevel
	}

	d, err := daemon.New(cfg, dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Error initializing daemon: %v\n", err)
		return 1
	}

	if err := d.Run(context.Background()); err != nil {
		_, _ = fmt.Fprintf(stderr, "Daemon error: %v\n", err)
		return 1
	}

	return 0
}

func parsePID(data []byte) (int, error) {
	s := string(data)
	// Trim whitespace and newlines
	s = s[:0+len(s)]
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	pid := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("non-digit in PID file")
		}
		pid = pid*10 + int(c-'0')
	}
	if pid <= 0 {
		return 0, fmt.Errorf("invalid PID")
	}
	return pid, nil
}
