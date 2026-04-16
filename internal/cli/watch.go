package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/config"
	"github.com/russellbloxwich/greenkeeper/internal/github"
	"github.com/russellbloxwich/greenkeeper/internal/model"
	"github.com/russellbloxwich/greenkeeper/internal/process"
	"github.com/russellbloxwich/greenkeeper/internal/prompt"
	"github.com/russellbloxwich/greenkeeper/internal/provider"
	"github.com/russellbloxwich/greenkeeper/internal/store"
	"github.com/russellbloxwich/greenkeeper/internal/worktree"
)

func runWatch(app *App, args []string) error {
	repoFlag, args := extractFlag(args, "--repo")

	if len(args) == 0 {
		return fmt.Errorf("usage: greenkeeper watch <pr_number|url|owner/repo#N> [--repo <name>]")
	}

	ref, err := parsePRRef(args[0])
	if err != nil {
		return err
	}
	prNumber := ref.Number

	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}

	// If the PR ref includes owner/repo, try to find the matching registered repo.
	if ref.Owner != "" && ref.Repo != "" && repoFlag == "" {
		slug := ref.Owner + "/" + ref.Repo
		for name, rc := range cfg.Repos {
			resolved := config.ResolveRepoConfig(cfg, name, rc.Path)
			if resolved.Owner == ref.Owner && resolved.Repo == ref.Repo {
				repoFlag = name
				break
			}
		}
		if repoFlag == "" {
			return fmt.Errorf("repository %s is not registered; run 'greenkeeper repo add' first", slug)
		}
	}

	repo, err := resolveRepo(cfg, repoFlag)
	if err != nil {
		return err
	}

	gh := github.NewClient()
	pr, err := gh.GetPR(repo.Owner, repo.Repo, prNumber)
	if err != nil {
		return fmt.Errorf("fetching PR #%d: %w", prNumber, err)
	}

	ws := store.New(app.WatchStorePath())

	// If the PR is already watched and paused, re-watching unpauses it.
	existing, _ := ws.Get(model.WatchKey{RepoName: repo.Name, PRNumber: prNumber})
	if existing != nil && existing.Paused {
		_ = ws.Update(existing.WatchKey(), func(e *model.WatchEntry) {
			e.Paused = false
			e.AttemptCount = 0
		})
		app.Printf("%s Resumed PR #%d in %s (was paused after %d attempts)\n", app.SuccessIcon(), prNumber, repo.Name, existing.AttemptCount)
		return nil
	}

	entry := model.WatchEntry{
		RepoName:   repo.Name,
		PRNumber:   prNumber,
		Branch:     pr.HeadBranch,
		BaseBranch: pr.BaseBranch,
		Title:      pr.Title,
		AddedAt:    time.Now(),
	}

	if err := ws.Add(entry); err != nil {
		return fmt.Errorf("adding to watchlist: %w", err)
	}

	// Check if a fix session is already running for this PR (SPEC 6.2.2 step 6)
	sessData, sessErr := process.ReadSessionsFile(process.SessionsFilePath(app.DataDir()))
	if sessErr != nil && !os.IsNotExist(sessErr) {
		app.Errorf("Warning: could not read sessions file: %v\n", sessErr)
	}
	if sessData != nil {
		for _, s := range sessData.Sessions {
			if s.RepoName == repo.Name && s.PRNumber == prNumber && s.Status == model.SessionRunning {
				app.Printf("%s PR #%d is already being fixed (PID %d)\n",
					app.PendingIcon(), prNumber, s.PID)
				return nil
			}
		}
	}

	if app.Opts.JSON {
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]interface{}{
			"repo":   repo.Name,
			"pr":     prNumber,
			"title":  pr.Title,
			"branch": pr.HeadBranch,
			"base":   pr.BaseBranch,
			"state":  pr.State,
			"status": "watching",
		})
	}

	app.Printf("%s Watching PR #%d in %s\n", app.SuccessIcon(), prNumber, repo.Name)
	app.Printf("  Title:  %s\n", pr.Title)
	app.Printf("  Branch: %s → %s\n", pr.HeadBranch, pr.BaseBranch)
	app.Printf("  State:  %s\n", pr.State)

	// If daemon is not running, offer to start it or run one-shot fix (SPEC 6.2.2 step 8)
	if running, _ := isDaemonRunning(app.DataDir()); !running {
		app.Printf("\n%s Daemon is not running.\n", app.PendingIcon())
		if stdinIsTerminal() {
			app.Printf("  [1] Start the daemon\n")
			app.Printf("  [2] Run a one-shot fix now\n")
			app.Printf("  [3] Do nothing\n")
			app.Printf("Choice [1]: ")
			scanner := bufio.NewScanner(os.Stdin)
			choice := "1"
			if scanner.Scan() {
				if c := scanner.Text(); c != "" {
					choice = c
				}
			}
			switch choice {
			case "1":
				return runDaemonStart(app, nil)
			case "2":
				return runOneShotFix(app, cfg, repo, entry)
			}
		} else {
			app.Printf("  Run 'greenkeeper daemon start' to begin processing.\n")
		}
	} else {
		app.Printf("  Daemon will pick this up on the next poll cycle.\n")
	}

	return nil
}

// runOneShotFix sets up the worktree and spawns the agent in the foreground.
func runOneShotFix(app *App, cfg *config.Config, repo *model.Repository, entry model.WatchEntry) error {
	resolved := config.ResolveRepoConfig(cfg, repo.Name, repo.Path)

	wm := worktree.New(app.DataDir())
	wtPath, err := wm.Create(repo.Name, entry.PRNumber, entry.Branch, repo.Path)
	if err != nil {
		return fmt.Errorf("creating worktree: %w", err)
	}
	app.Printf("%s Worktree ready at %s\n", app.SuccessIcon(), wtPath)

	prov, err := provider.ResolveProvider(cfg.Providers, resolved.Provider, cfg.Default.Provider)
	if err != nil {
		return fmt.Errorf("resolving provider: %w", err)
	}

	var instructionsFile string
	if pc, ok := cfg.Providers[resolved.Provider]; ok {
		instructionsFile = pc.InstructionsFile
	}

	var providerPaths []string
	if resolved.Provider == "claude" {
		providerPaths = []string{".claude/agents/greenkeeper.md"}
	}
	instructions := prompt.ResolveInstructionsForProvider(repo.Path, resolved.AgentInstructions, instructionsFile, app.DataDir(), providerPaths)

	gh := github.NewClient()
	reviews, err := gh.GetReviewThreads(repo.Owner, repo.Repo, entry.PRNumber, resolved.ReviewBotUsernames)
	if err != nil {
		app.Errorf("%s Failed to fetch review threads, continuing without: %v\n", app.PendingIcon(), err)
	}

	health, err := gh.GetPRHealth(repo.Owner, repo.Repo, entry.PRNumber, resolved.ReviewBotUsernames)
	if err != nil {
		app.Errorf("%s Failed to fetch PR health, continuing without: %v\n", app.PendingIcon(), err)
		health = nil
	}

	promptText := prompt.Build(prompt.BuildParams{
		RepoName:            repo.Name,
		RepoOwner:           repo.Owner,
		Repo:                repo.Repo,
		PRNumber:            entry.PRNumber,
		PRTitle:             entry.Title,
		HeadBranch:          entry.Branch,
		BaseBranch:          entry.BaseBranch,
		Health:              health,
		Naming:              &resolved.Naming,
		Reviews:             reviews,
		AttemptNum:          entry.AttemptCount,
		WorktreePath:        wtPath,
		InstructionsContent: instructions,
	})

	sessionID := fmt.Sprintf("%s-%d-%d", repo.Name, entry.PRNumber, time.Now().Unix())
	logPath := fmt.Sprintf("%s/logs/sessions/%s.log", app.DataDir(), sessionID)

	app.Printf("%s Launching %s agent for PR #%d...\n", app.PendingIcon(), prov.Name(), entry.PRNumber)

	handle, err := prov.Launch(model.LaunchParams{
		WorktreePath: wtPath,
		Prompt:       promptText,
		PRNumber:     entry.PRNumber,
		RepoName:     repo.Name,
		LogPath:      logPath,
	})
	if err != nil {
		return fmt.Errorf("launching agent: %w", err)
	}

	exitCode, err := handle.Wait()
	if err != nil {
		return fmt.Errorf("agent error: %w", err)
	}

	if exitCode == 0 {
		app.Printf("%s Agent completed successfully\n", app.SuccessIcon())
	} else {
		app.Printf("%s Agent exited with code %d\n", app.FailIcon(), exitCode)
	}
	return nil
}
