package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/provider"
)

func runInit(app *App, args []string) error {
	yesFlag, args := extractBoolFlag(args, "--yes")
	if !yesFlag {
		yesFlag, args = extractBoolFlag(args, "-y")
	}
	providerFlag, args := extractFlag(args, "--provider")
	_ = args

	cfgPath := app.ConfigPath()
	interactive := stdinIsTerminal() && !yesFlag
	scanner := bufio.NewScanner(os.Stdin)

	if _, err := os.Stat(cfgPath); err == nil {
		if !interactive && !yesFlag {
			return fmt.Errorf("config already exists at %s; run interactively to reconfigure", cfgPath)
		}
		if interactive {
			app.Printf("Existing configuration found at %s\n", cfgPath)
			app.Printf("Reconfigure? [y/N] ")
			if !scanner.Scan() || !isYes(scanner.Text()) {
				app.Printf("Keeping existing configuration.\n")
				return nil
			}
		}
	}

	cfg := config.DefaultConfig()

	available := provider.DetectAvailable()
	if len(available) == 0 {
		app.Printf("%s No AI providers found on PATH (checked: claude, codex)\n", app.PendingIcon())
		app.Printf("  Install one and re-run 'greenkeeper init', or configure manually.\n")
	} else {
		app.Printf("%s Found providers: %s\n", app.SuccessIcon(), strings.Join(available, ", "))
	}

	if providerFlag != "" {
		cfg.Default.Provider = providerFlag
	} else if interactive && len(available) > 0 {
		app.Printf("\nDefault provider [%s]: ", available[0])
		if scanner.Scan() {
			choice := strings.TrimSpace(scanner.Text())
			if choice != "" {
				cfg.Default.Provider = choice
			} else {
				cfg.Default.Provider = available[0]
			}
		}
	} else if len(available) > 0 {
		cfg.Default.Provider = available[0]
	}

	gitRoot, gitErr := detectGitRoot()
	if gitErr == nil {
		remoteURL, remoteErr := detectGitRemoteURL()
		if remoteErr == nil {
			owner, repo, ok := parseGitHubRemote(remoteURL)
			if ok {
				repoKey := filepath.Base(gitRoot)
				app.Printf("\n%s Detected GitHub repo: %s (at %s)\n", app.SuccessIcon(), repoKey, gitRoot)

				register := true
				if interactive {
					app.Printf("Register this repository? [Y/n] ")
					if scanner.Scan() {
						register = !isNo(scanner.Text())
					}
				}

				if register {
					cfg.Repos[repoKey] = config.RepoConfig{
						Path:  gitRoot,
						Owner: owner,
						Repo:  repo,
					}
					app.Printf("  %s Registered %s\n", app.SuccessIcon(), repoKey)
				}
			}
		}
	}

	if interactive {
		app.Printf("\n--- Naming Preferences (press Enter to skip) ---\n")

		app.Printf("Commit message style (e.g., 'conventional commits'): ")
		if scanner.Scan() {
			if v := strings.TrimSpace(scanner.Text()); v != "" {
				cfg.Naming.CommitStyle = v
			}
		}

		app.Printf("Branch naming style (e.g., 'kebab-case with ticket prefix'): ")
		if scanner.Scan() {
			if v := strings.TrimSpace(scanner.Text()); v != "" {
				cfg.Naming.BranchStyle = v
			}
		}

		app.Printf("PR description style (e.g., 'concise with bullet points'): ")
		if scanner.Scan() {
			if v := strings.TrimSpace(scanner.Text()); v != "" {
				cfg.Naming.PRDescriptionStyle = v
			}
		}

		app.Printf("General voice/tone (e.g., 'professional and concise'): ")
		if scanner.Scan() {
			if v := strings.TrimSpace(scanner.Text()); v != "" {
				cfg.Naming.Voice = v
			}
		}
	}

	if err := config.Save(cfg, cfgPath); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}

	dataDir := app.DataDir()
	for _, sub := range []string{"logs", "logs/sessions", "worktrees"} {
		if err := os.MkdirAll(filepath.Join(dataDir, sub), 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", sub, err)
		}
	}

	app.Printf("\n%s Configuration written to %s\n", app.SuccessIcon(), cfgPath)
	app.Printf("\nSummary:\n")
	app.Printf("  Provider:     %s\n", cfg.Default.Provider)
	app.Printf("  Data dir:     %s\n", dataDir)
	app.Printf("  Repos:        %d registered\n", len(cfg.Repos))
	if cfg.Naming.HasContent() {
		app.Printf("  Naming:       configured\n")
	}
	app.Printf("\nNext steps:\n")
	if len(cfg.Repos) == 0 {
		app.Printf("  1. Register a repo:  greenkeeper repo add\n")
	}
	app.Printf("  2. Start the daemon: greenkeeper daemon start\n")
	app.Printf("  3. Watch a PR:       greenkeeper watch <pr_number>\n")

	return nil
}

func isYes(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return s == "y" || s == "yes"
}

func isNo(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return s == "n" || s == "no"
}
