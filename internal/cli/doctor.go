package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/provider"
)

func runDoctor(app *App, _ []string) error {
	pass := 0
	fail := 0

	check := func(name string, fn func() (string, error)) {
		detail, err := fn()
		if err != nil {
			app.Printf("  %s %s: %s\n", app.FailIcon(), name, err)
			fail++
		} else {
			if detail != "" {
				app.Printf("  %s %s (%s)\n", app.SuccessIcon(), name, detail)
			} else {
				app.Printf("  %s %s\n", app.SuccessIcon(), name)
			}
			pass++
		}
	}

	app.Printf("%s\n\n", app.Bold("Prerequisites"))

	check("git installed", func() (string, error) {
		out, err := exec.Command("git", "--version").Output()
		if err != nil {
			return "", fmt.Errorf("not found; install from https://git-scm.com/")
		}
		return strings.TrimSpace(string(out)), nil
	})

	check("gh installed", func() (string, error) {
		out, err := exec.Command("gh", "--version").Output()
		if err != nil {
			return "", fmt.Errorf("not found; install from https://cli.github.com/")
		}
		first := strings.Split(strings.TrimSpace(string(out)), "\n")[0]
		return first, nil
	})

	check("gh authenticated", func() (string, error) {
		out, err := exec.Command("gh", "auth", "status").CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("not authenticated; run 'gh auth login'")
		}
		output := string(out)
		if strings.Contains(output, "Logged in to") {
			return "authenticated", nil
		}
		return "", fmt.Errorf("auth check returned unexpected output; run 'gh auth status' manually")
	})

	app.Printf("\n%s\n\n", app.Bold("Configuration"))

	cfgPath := app.ConfigPath()
	var cfg *config.Config

	check("config file", func() (string, error) {
		var err error
		cfg, err = config.Load(cfgPath)
		if err != nil {
			if os.IsNotExist(err) {
				return "", fmt.Errorf("not found at %s; run 'greenkeeper init'", cfgPath)
			}
			return "", fmt.Errorf("invalid: %v", err)
		}
		return cfgPath, nil
	})

	if cfg != nil {
		check("repos resolvable", func() (string, error) {
			bad := config.ValidateRepos(cfg)
			if len(bad) > 0 {
				return "", fmt.Errorf("cannot resolve owner/repo for: %s; add owner/repo to the config key or set explicit owner+repo fields", strings.Join(bad, ", "))
			}
			return fmt.Sprintf("%d registered", len(cfg.Repos)), nil
		})
	}

	app.Printf("\n%s\n\n", app.Bold("AI Providers"))

	detected := provider.DetectAvailable()
	if len(detected) == 0 {
		app.Printf("  %s No AI provider CLIs found on PATH\n", app.FailIcon())
		app.Printf("    Install claude (https://docs.anthropic.com/en/docs/claude-code) or codex\n")
		fail++
	} else {
		for _, name := range detected {
			check(name+" CLI", func() (string, error) {
				return "found on PATH", nil
			})
		}
	}

	if cfg != nil {
		defaultProv := cfg.Default.Provider
		if defaultProv != "" {
			check("default provider '"+defaultProv+"'", func() (string, error) {
				if _, ok := cfg.Providers[defaultProv]; !ok {
					return "", fmt.Errorf("not defined in [providers] section")
				}
				pc := cfg.Providers[defaultProv]
				if !provider.IsAvailable(pc.Command) {
					return "", fmt.Errorf("command %q not found on PATH", pc.Command)
				}
				return "configured and available", nil
			})
		}
	}

	app.Printf("\n")
	if fail > 0 {
		app.Printf("%d passed, %d failed\n", pass, fail)
		return fmt.Errorf("%d check(s) failed", fail)
	}
	app.Printf("All %d checks passed.\n", pass)
	return nil
}
