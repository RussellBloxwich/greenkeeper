# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- Go module path is now `github.com/russellbloxwich/greenkeeper` (update `go install` and imports).
- All provider kinds (claude, codex, custom) now honor `args_template` and `env` from config. Built-in providers are no longer hardcoded; the default templates live in `config.toml`.
- `daemon start` now returns a non-zero exit code if the daemon fails to become healthy within 5 seconds.
- `clean --all` no longer removes worktrees with a running session.
- `daemon stop` is now idempotent: exits 0 when the daemon is already stopped.
- `watch` and `unwatch` accept PR URLs (`https://github.com/owner/repo/pull/N`) and `owner/repo#N` shorthand in addition to bare PR numbers.
- Agent prompts now include a "Current Health" section with merge state, CI pass/fail counts, failing check names, and unresolved comment counts.
- Daemon tracks attempt count per PR and injects it into agent prompts so retries have full context.

### Fixed

- `list` command now uses per-repo `owner`, `repo`, and `review_bot_usernames` from config instead of deriving them from the watchlist key.
- Review-thread bot classification is now consistent between health checks (daemon) and prompt generation. Configured `review_bot_usernames` are respected everywhere, including for accounts without the `[bot]` suffix.
- Sessions file (`sessions.json`) is now written atomically via temp-file + rename, matching the watchlist store.
- `log_level` config setting now actually filters daemon log output.

### Added

- `greenkeeper doctor` command: checks git/gh availability, gh auth, config validity, repo resolvability, and provider CLI presence.
- `greenkeeper stats` command: derives session success rate, per-PR breakdown, and attempt counts from daemon JSONL logs.
- `greenkeeper completion <bash|zsh|fish>` command: generates shell completion scripts.
- Configurable retry cap (`max_retries` in daemon config, default 5) with automatic pause state for PRs that exhaust retries. Re-watching a paused PR resets and resumes it.
- Configurable notifications on session completion: desktop notifications (macOS/Linux) and webhook POST.
- `--json` output on `unwatch`, `clean`, `daemon start`, and `daemon stop`.
- `config.ValidateRepos` helper that detects repos with unresolvable `owner`/`repo` values.
- Dependabot configuration for Go module and GitHub Actions dependency updates.
- PR template checklist for tests, lint, changelog, and spec updates.
- Core CLI with `init`, `watch`, `unwatch`, `list`, `status`, `logs`, `clean`, `version` commands
- Background daemon with configurable poll interval, concurrency limits, and auto-watch
- Multi-repo support with per-repo configuration
- AI provider abstraction: built-in Claude Code and Codex adapters, generic shell provider
- Human review comment triage: evaluates merit, fixes valid issues, resolves nits
- Git worktree isolation for all fix sessions
- Interactive first-time setup (`greenkeeper init`)
- TOML configuration with global defaults and per-repo overrides
- Structured JSONL daemon logging with rotation
- Consistent CLI output coloring and formatting
- Daemon PATH resolution from user's interactive shell for non-interactive contexts
- Provider name backfill from config map keys
