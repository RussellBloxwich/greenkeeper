# Greenkeeper

**Autonomous PR maintenance daemon.** Watches your GitHub pull requests and uses [Claude Code](https://docs.anthropic.com/en/docs/claude-code) to rebase merge conflicts, fix CI failures, and resolve [cursor[bot]](https://cursor.sh) review comments -- then pushes and monitors until the PR is clean.

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Shell: Bash](https://img.shields.io/badge/Shell-Bash-4EAA25.svg)](https://www.gnu.org/software/bash/)
[![Platform: macOS | Linux](https://img.shields.io/badge/Platform-macOS%20%7C%20Linux-lightgrey.svg)]()

---

## How It Works

Greenkeeper runs a three-step fix loop for each PR, repeating until the PR is fully clean or ~9 hours have elapsed:

```
┌─────────────────────────────────────────────────────┐
│                   Per-PR Fix Loop                   │
│                                                     │
│  Step 1: Check merge state                          │
│    └─ CONFLICTING? → rebase onto base branch, push  │
│                                                     │
│  Step 2: Check CI status                            │
│    └─ FAILING? → fetch logs, classify, fix, push    │
│                                                     │
│  Step 3: Check bugbot comments                      │
│    └─ UNRESOLVED? → read, fix valid bugs, push      │
│                                                     │
│  All clean? → exit                                  │
└─────────────────────────────────────────────────────┘
```

Each PR gets its own isolated [git worktree](https://git-scm.com/docs/git-worktree), so fixes never touch your local checkout.

### Architecture

```mermaid
graph TD
    subgraph cli [CLI]
        Watch["prwatch watch 123"]
        Start["prwatch start"]
        List["prwatch list"]
    end

    subgraph daemon [Daemon Loop]
        Poll["Poll every 5 min"]
        Cleanup["Cleanup finished fixers"]
        AutoWatch["Auto-watch failing PRs"]
    end

    subgraph execution [Execution]
        Worktree["Git Worktree\n~/.pr-worktrees/pr-123/"]
        Claude["Claude Code Agent\nclaude -p"]
    end

    subgraph external [External Services]
        GitHub["GitHub API\nPR status, CI checks, comments"]
    end

    Watch --> Worktree
    Start --> Poll
    Poll --> Cleanup
    Poll --> AutoWatch
    Cleanup --> GitHub
    AutoWatch --> GitHub
    Worktree --> Claude
    Claude --> GitHub
    Claude -->|"fix, commit, push"| Worktree
```

## Prerequisites

| Tool | Required | Purpose |
|------|----------|---------|
| [GitHub CLI](https://cli.github.com/) (`gh`) | Yes | PR metadata, CI status, GraphQL queries |
| [Claude Code CLI](https://docs.anthropic.com/en/docs/claude-code) (`claude`) | Yes | AI agent for code investigation and fixes |
| [`jq`](https://jqlang.github.io/jq/) | Yes | JSON processing |
| [`tmux`](https://github.com/tmux/tmux) | No | Background daemon session (falls back to foreground) |

All tools must be authenticated and available on `$PATH`.

## Installation

```bash
# Clone the repository
git clone https://github.com/your-username/greenkeeper.git
cd greenkeeper

# Make the script executable (if not already)
chmod +x pr-watcher

# Add a shell alias
echo "alias prwatch='$(pwd)/pr-watcher'" >> ~/.zshrc
source ~/.zshrc
```

### Agent file

Claude Code reads `greenkeeper.md` for its fix instructions. The script looks for it in this order:

1. Next to `pr-watcher` (`$SCRIPT_DIR/greenkeeper.md`) -- works out of the box if you run from this repo.
2. `~/.claude/agents/greenkeeper.md` -- for system-wide access:
   ```bash
   mkdir -p ~/.claude/agents
   cp greenkeeper.md ~/.claude/agents/greenkeeper.md
   ```
3. `<worktree>/.claude/agents/greenkeeper.md` -- per-project override.
4. Built-in fallback prompt (no file needed, but less tailored).

### Cursor skill (optional)

For interactive use within Cursor:

```bash
mkdir -p ~/.cursor/skills-cursor/greenkeeper
cp greenkeeper-skill.md ~/.cursor/skills-cursor/greenkeeper/SKILL.md
```

## Quick Start

```bash
# Fix a single PR right now
prwatch watch 123

# Tail the fix logs
prwatch logs 123

# Or start the daemon to auto-watch all your PRs
prwatch start
```

## Command Reference

| Command | Description |
|---------|-------------|
| `prwatch watch <PR>` | Add a PR to the watchlist and start fixing immediately |
| `prwatch unwatch <PR>` | Remove a PR, stop its fixer, and clean up the worktree |
| `prwatch list` | Show all watched PRs with live CI status and fixer state |
| `prwatch status` | Show daemon state and per-PR fixer details |
| `prwatch start` | Start the background daemon (via tmux) |
| `prwatch stop` | Stop the daemon |
| `prwatch logs [PR]` | Tail fixer logs for a PR, or the daemon log if no PR given |
| `prwatch clean` | Remove worktrees, logs, and lock files for unwatched PRs |

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `GREENKEEPER_POLL_INTERVAL` | `300` | Daemon poll interval in seconds |
| `GREENKEEPER_MAX_CONCURRENT` | `2` | Maximum concurrent fixer processes |
| `GREENKEEPER_WORKTREE_DIR` | `~/.pr-worktrees` | Base directory for worktrees and state files |

## What It Fixes

| Failure Type | Detection | Fix Strategy |
|-------------|-----------|--------------|
| Merge conflict | `mergeable == "CONFLICTING"` | Rebase onto base branch, resolve conflicts, push |
| Flaky test | Playwright + TimeoutError in logs | `gh run rerun --failed` (once per check) |
| Lint / format | `prettier` or `eslint` in logs | `task prettier`, `task eslint -- --fix` |
| Type error | `error TS` in logs | Read file, fix types, verify with `task tsbuild` |
| Test failure | `FAIL` or assertion errors in logs | Read test + source, fix source code |
| Build error | Other CI failures | Read logs, identify root cause, targeted fix |
| Bugbot comment | Unresolved `cursor[bot]` threads | Read comment, fix valid bugs, skip false positives |

## Daemon Mode

The daemon (`prwatch start`) adds continuous monitoring on top of manual `watch`:

- Polls every 5 minutes (configurable via `GREENKEEPER_POLL_INTERVAL`)
- Re-spawns fixers when they exit with remaining work
- Auto-watches your open PRs when they develop CI failures, merge conflicts, or new bugbot comments
- Removes PRs from the watchlist once fully clean (CI green + mergeable + no bugbot comments)
- Enforces a 9-hour maximum runtime per fixer session

## Safety

- **No auto-merge**: Greenkeeper never merges PRs. You retain full control.
- **Worktree isolation**: Each PR gets its own git worktree. Your local checkout is never touched.
- **Safe pushes**: Always uses `--force-with-lease`, never `--force`.
- **Minimal changes**: The agent only fixes what is broken, no drive-by refactoring.
- **Bounded runtime**: Fixers are killed after 9 hours to prevent runaway sessions.

## Troubleshooting

**"Could not find PR #N"** -- Make sure you are in a git repository with a GitHub remote, and that `gh` is authenticated.

**Fixer exits immediately** -- Check the fixer log: `prwatch logs <PR>`. Common causes: `claude` not on PATH, not authenticated, or the agent file is missing.

**Daemon won't start** -- Check if it is already running: `prwatch status`. If it says "stopped" but `prwatch start` fails, run `prwatch clean` to remove stale PID files.

**Worktree errors** -- Run `prwatch clean` to remove stale worktrees. If git worktree state is corrupted, you may need to run `git worktree prune` in the parent repository.

## Disabling co-author attribution

To prevent Claude Code from adding `Co-authored-by` trailers to commits:

```json
// ~/.claude/settings.json
{ "includeCoAuthoredBy": false }
```

## Documentation

- [**SPEC.md**](SPEC.md) -- Exhaustive specification of all behavior, algorithms, and domain model
- [**CONTRIBUTING.md**](CONTRIBUTING.md) -- How to contribute
- [**LICENSE**](LICENSE) -- MIT License

## License

[MIT](LICENSE)
