# Contributing to Greenkeeper

Thank you for your interest in contributing to Greenkeeper. This document explains how to report bugs, suggest features, and submit code changes.

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md). By participating, you are expected to uphold this code.

## Reporting Bugs

Open a [bug report issue](../../issues/new?template=bug_report.md) with:

- Steps to reproduce the problem.
- Expected vs actual behavior.
- Your environment: OS, bash version (`bash --version`), `gh` version, `claude` version.
- Relevant log output (`prwatch logs <PR>` or `prwatch logs` for daemon logs).

## Suggesting Features

Open a [feature request issue](../../issues/new?template=feature_request.md) describing:

- The problem you are trying to solve.
- Your proposed solution.
- Any alternatives you considered.

## Development Setup

### Prerequisites

- Bash 4.0+ (macOS ships with 3.x; install newer via `brew install bash`)
- [GitHub CLI](https://cli.github.com/) (`gh`) -- authenticated
- [Claude Code CLI](https://docs.anthropic.com/en/docs/claude-code) (`claude`) -- authenticated
- `jq` -- `brew install jq` or `apt-get install jq`
- `tmux` (optional) -- `brew install tmux` or `apt-get install tmux`
- [ShellCheck](https://www.shellcheck.net/) -- for linting (`brew install shellcheck`)

### Getting Started

```bash
git clone https://github.com/your-username/greenkeeper.git
cd greenkeeper
chmod +x pr-watcher
```

### Running Locally

```bash
# Run directly
./pr-watcher watch 123

# Or alias it
alias prwatch='./pr-watcher'
prwatch watch 123
```

### Linting

Run ShellCheck before submitting changes:

```bash
shellcheck pr-watcher
```

Fix all warnings and errors. ShellCheck is the primary code quality gate for this project.

## Code Style

Greenkeeper is a single Bash script. Follow these conventions:

- **Strict mode**: The script uses `set -euo pipefail`. All code must work under this mode.
- **Functions**: Use `snake_case` for function names (e.g., `setup_worktree`, `cleanup_finished`).
- **Variables**: Use `UPPER_SNAKE_CASE` for global configuration, `lower_snake_case` for locals.
- **Local variables**: Declare with `local` inside functions.
- **Quoting**: Always quote variables (`"$var"`) unless specifically requiring word splitting.
- **Error handling**: Use `2>/dev/null || <fallback>` for external commands that may fail.
- **Atomic writes**: Use `mktemp` + `mv` pattern for writing to shared files (watchlist).
- **Logging**: Use the `log()` function for daemon messages. Include the PR number for context.
- **Sections**: Group related functions under comment headers (e.g., `# --- Worktree management ---`).

## Project Structure

```
greenkeeper/
├── pr-watcher              # Main script (CLI + daemon + all logic)
├── greenkeeper.md          # Claude Code agent instructions (full)
├── greenkeeper-skill.md    # Cursor skill (condensed for interactive use)
├── SPEC.md                 # Exhaustive behavior specification
├── README.md               # Project documentation
├── CONTRIBUTING.md         # This file
├── CODE_OF_CONDUCT.md      # Contributor Covenant
├── LICENSE                 # MIT License
└── CHANGELOG.md            # Release history
```

## Pull Request Process

1. **Fork** the repository and create a feature branch from `main`.
2. **Make your changes.** Keep them focused -- one concern per PR.
3. **Lint** with ShellCheck: `shellcheck pr-watcher`.
4. **Test manually** against a real PR if your change affects fix behavior, daemon logic, or worktree management.
5. **Update documentation** if you change CLI commands, configuration, or behavior. Update SPEC.md for behavioral changes.
6. **Open a PR** with a clear description of what changed and why.

### PR Checklist

- [ ] ShellCheck passes with no warnings
- [ ] Tested manually against a real PR (if applicable)
- [ ] SPEC.md updated (if behavioral change)
- [ ] README.md updated (if user-facing change)
- [ ] CHANGELOG.md updated

### What Makes a Good PR

- **Small and focused**: one logical change per PR.
- **Well-described**: explain the problem and your solution.
- **Tested**: describe how you verified the change works.
- **Documented**: update docs for user-facing changes.

## Architecture

The entire tool is a single Bash script (`pr-watcher`) organized into sections:

| Section | Lines | Purpose |
|---------|-------|---------|
| Config | Top | Paths, environment variables, defaults |
| Utilities | Early | Logging, GitHub API helpers, formatting |
| Watchlist | Mid | JSON file operations for tracking PRs |
| Process management | Mid | PID file tracking, liveness checks |
| Worktree management | Mid | Git worktree create/sync/teardown |
| Fixer spawning | Mid | Claude Code launch and prompt resolution |
| Daemon loop | Mid | Poll loop, cleanup, auto-watch |
| Commands | Late | CLI command handlers |
| Main | Bottom | Command dispatch |

See [SPEC.md](SPEC.md) for exhaustive behavioral documentation.

## Questions?

Open a [discussion](../../discussions) or an issue. We are happy to help.
