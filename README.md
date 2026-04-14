# Greenkeeper

**Your PRs, quietly maintained.** A background daemon that watches your GitHub pull requests and dispatches AI agents to fix CI failures, rebase merge conflicts, and resolve review comments -- so you can focus on the work that matters.

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8.svg)](https://go.dev/)
[![Platform: macOS | Linux](https://img.shields.io/badge/Platform-macOS%20%7C%20Linux-lightgrey.svg)]()

---

## Why

Open a few PRs across a couple of repos and suddenly you're spending half your day rebasing branches, re-running flaky tests, and fixing lint errors that didn't exist when you pushed. Greenkeeper handles that loop for you, autonomously and in the background.

It's especially useful when you'd rather not broadcast that your PRs are being maintained by an AI -- maybe your org doesn't have a shared tool for this, or maybe you just prefer to keep your workflow to yourself. Greenkeeper runs locally, touches only your PRs, and the commits look like yours.

## What It Fixes

| Problem | Detection | Strategy |
|---------|-----------|----------|
| Merge conflict | `mergeable == CONFLICTING` | Rebase onto base branch, resolve, push |
| CI failure | Failing status checks | Fetch logs, diagnose, fix source, push |
| Review bot comments | Unresolved bot threads | Read comment, fix valid issues, push |
| Human review comments | Unresolved reviewer threads | Evaluate merit, address valid ones, skip the rest |

Each fix runs in an isolated [git worktree](https://git-scm.com/docs/git-worktree), so your local checkout is never touched.

## Install

```bash
# Homebrew (macOS / Linux)
brew install RussellBloxwich/tap/greenkeeper

# Or build from source
go install github.com/russellhaering/greenkeeper/cmd/greenkeeper@latest

# Or clone and build
git clone https://github.com/russellhaering/greenkeeper.git
cd greenkeeper
go build -o greenkeeper ./cmd/greenkeeper
```

### Prerequisites

| Tool | Required | Purpose |
|------|----------|---------|
| [Go](https://go.dev/) 1.26+ | Build only | Compiling from source |
| [GitHub CLI](https://cli.github.com/) (`gh`) | Yes | PR metadata, CI status, GraphQL queries |
| At least one AI provider CLI | Yes | Agent backend (see [Providers](#providers)) |

## Quick Start

```bash
# First-time setup (interactive)
greenkeeper init

# Register a repo
cd ~/code/my-project
greenkeeper repo add

# Watch a PR
greenkeeper watch 42

# Start the background daemon
greenkeeper daemon start

# Check on things
greenkeeper list
greenkeeper status
```

That's it. The daemon polls every five minutes by default, picks up failing PRs, dispatches agents, and pushes fixes. You can close your terminal -- it runs natively in the background.

## How It Works

```
                    ┌──────────────────────────┐
                    │     Daemon Poll Loop      │
                    │  (every 5min, background) │
                    └────────────┬─────────────┘
                                 │
              ┌──────────────────┼──────────────────┐
              ▼                  ▼                   ▼
       ┌─────────────┐  ┌──────────────┐   ┌──────────────┐
       │ Auto-discover│  │  Process     │   │   Cleanup    │
       │ failing PRs  │  │  watchlist   │   │   finished   │
       └─────────────┘  └──────┬───────┘   │   sessions   │
                               │            └──────────────┘
                               ▼
                    ┌──────────────────────┐
                    │  For each watched PR │
                    │  ─────────────────── │
                    │  1. Check merge state│
                    │  2. Check CI status  │
                    │  3. Check comments   │
                    │  4. Launch AI agent  │
                    │     in worktree      │
                    └──────────────────────┘
```

### Multi-repo, multi-agent

Greenkeeper manages PRs across multiple repositories simultaneously. Each repo can use a different AI provider and its own concurrency limits. The daemon enforces a global cap on active sessions so your machine doesn't melt.

## Providers

Greenkeeper supports pluggable AI backends via a subprocess interface. Built-in adapters:

| Provider | CLI | Notes |
|----------|-----|-------|
| **Claude Code** | `claude` | Default. Uses `-p` flag with assembled prompt |
| **Codex** | `codex` | OpenAI's Codex CLI |
| **Generic** | Any shell command | Template substitution for `{{prompt}}`, `{{repo_name}}`, `{{worktree}}` |

Configure your provider during `greenkeeper init` or in `~/.config/greenkeeper/config.toml`:

```toml
[providers.claude]
command = "claude"
args_template = "-p {{prompt}} --allowedTools 'Bash,Read,Write,Edit'"

[default]
provider = "claude"
```

## Commands

| Command | Description |
|---------|-------------|
| `greenkeeper init` | Interactive first-time setup |
| `greenkeeper watch <PR>` | Watch a PR for fixes |
| `greenkeeper unwatch <PR>` | Stop watching a PR and clean up |
| `greenkeeper list` | List watched PRs with live CI and session status |
| `greenkeeper status` | Show daemon state, repos, and active sessions |
| `greenkeeper daemon start\|stop\|status` | Manage the background daemon |
| `greenkeeper logs [--pr N] [--follow]` | View daemon or session logs |
| `greenkeeper repo add\|remove\|list` | Manage registered repositories |
| `greenkeeper config show\|edit\|set` | View or modify configuration |
| `greenkeeper clean [--dry-run]` | Remove stale worktrees and old logs |
| `greenkeeper version` | Print version info |

All commands support `--json` for machine-readable output and `--no-color` to suppress ANSI codes.

## Configuration

Global configuration lives in `~/.config/greenkeeper/config.toml`. Per-repo overrides are set via `[repos.<name>]` sections -- nothing is written to your repositories.

Key settings:

```toml
[daemon]
poll_interval = 300        # seconds between polls (default 5 minutes)
max_concurrent = 2         # global active session limit
max_session_runtime = 32400  # seconds before a session is killed (default 9h)
auto_watch = true          # discover your failing PRs automatically

[default]
provider = "claude"
review_bot_usernames = ["cursor"]

[naming]
# Natural language prompts for how the agent names things
commit_style = "conventional commits, lowercase, concise"
branch_style = "kebab-case, prefix with fix/ or chore/"
```

## Safety

- **No auto-merge.** Greenkeeper fixes PRs. You decide when to merge.
- **Worktree isolation.** Every PR gets its own git worktree. Your local checkout is untouched.
- **Safe pushes.** Always `--force-with-lease`, never `--force`. Never amends existing commits.
- **Minimal changes.** The agent fixes what's broken. No drive-by refactoring.
- **Bounded sessions.** Agents are killed after the configured timeout (default 9 hours).
- **Local only.** No telemetry, no external services beyond GitHub and your chosen AI provider.

## Disabling co-author attribution

If your AI provider adds `Co-authored-by` trailers and you'd prefer it didn't:

```json
// ~/.claude/settings.json (for Claude Code)
{
  "attribution": {
    "commit": "",
    "pr": ""
  }
}
```

## Documentation

- [**SPEC.md**](SPEC.md) -- Exhaustive specification of all behavior, domain model, and configuration
- [**CONTRIBUTING.md**](CONTRIBUTING.md) -- Development setup and contribution guidelines
- [**RELEASING.md**](RELEASING.md) -- Version tags, Homebrew tap, and CI release flow
- [**SECURITY.md**](SECURITY.md) -- Vulnerability reporting
- [**CHANGELOG.md**](CHANGELOG.md) -- Release history
- [**LICENSE**](LICENSE) -- MIT

## License

[MIT](LICENSE)
