package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/russellbloxwich/greenkeeper/internal/config"
)

func runConfigCmd(app *App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: greenkeeper config <show|edit|set>")
	}

	sub := args[0]
	subArgs := args[1:]

	switch sub {
	case "show":
		return runConfigShow(app, subArgs)
	case "edit":
		return runConfigEdit(app, subArgs)
	case "set":
		return runConfigSet(app, subArgs)
	default:
		return fmt.Errorf("unknown config subcommand: %s (expected show, edit, or set)", sub)
	}
}

func runConfigShow(app *App, _ []string) error {
	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	if app.Opts.JSON {
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(cfg)
	}

	enc := toml.NewEncoder(app.stdout)
	return enc.Encode(cfg)
}

func runConfigEdit(app *App, _ []string) error {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = os.Getenv("VISUAL")
	}
	if editor == "" {
		editor = "vi"
	}

	cfgPath := app.ConfigPath()
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		return fmt.Errorf("config not found at %s; run 'greenkeeper init' first", cfgPath)
	}

	cmd := exec.Command(editor, cfgPath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func runConfigSet(app *App, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: greenkeeper config set <key> <value>")
	}

	key := args[0]
	value := strings.Join(args[1:], " ")

	cfg, err := app.LoadConfig()
	if err != nil {
		cfg = config.DefaultConfig()
	}

	if err := setConfigValue(cfg, key, value); err != nil {
		return err
	}

	if err := config.Save(cfg, app.ConfigPath()); err != nil {
		return fmt.Errorf("saving config: %w", err)
	}

	app.Printf("%s Set %s = %s\n", app.SuccessIcon(), key, value)
	return nil
}

func setConfigValue(cfg *config.Config, key, value string) error {
	switch key {
	case "daemon.poll_interval":
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid integer: %s", value)
		}
		cfg.Daemon.PollInterval = n
	case "daemon.max_concurrent":
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid integer: %s", value)
		}
		cfg.Daemon.MaxConcurrent = n
	case "daemon.max_session_runtime":
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid integer: %s", value)
		}
		cfg.Daemon.MaxSessionRuntime = n
	case "daemon.log_level":
		cfg.Daemon.LogLevel = value
	case "daemon.auto_watch":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("invalid boolean: %s", value)
		}
		cfg.Daemon.AutoWatch = b
	case "default.provider":
		cfg.Default.Provider = value
	case "naming.commit_style":
		cfg.Naming.CommitStyle = value
	case "naming.branch_style":
		cfg.Naming.BranchStyle = value
	case "naming.pr_description_style":
		cfg.Naming.PRDescriptionStyle = value
	case "naming.voice":
		cfg.Naming.Voice = value
	default:
		return fmt.Errorf("unknown config key: %s\nSupported keys: daemon.poll_interval, daemon.max_concurrent, daemon.max_session_runtime, daemon.log_level, daemon.auto_watch, default.provider, naming.commit_style, naming.branch_style, naming.pr_description_style, naming.voice", key)
	}
	return nil
}
