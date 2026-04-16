# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

Initial public release of Greenkeeper.

### Features

- Core CLI: `init`, `watch`, `unwatch`, `list`, `status`, `logs`, `clean`, `repo`, `config`, `doctor`, `stats`, `completion`, `version`.
- `watch` / `unwatch` accept bare PR numbers, full GitHub PR URLs (including `/files`, `?tab=...`, `#fragment` variants), and `owner/repo#N` shorthand.
- Background daemon with configurable poll interval, global and per-repo concurrency caps, max session runtime, auto-watch, and structured JSONL logs with rotation.
- `daemon start` waits for a health signal and reports startup failure. `daemon stop` is idempotent.
- Multi-repo registry with per-repo provider, review-bot list, naming conventions, and concurrency.
- AI provider abstraction: built-in Claude Code and Codex adapters, plus a generic shell provider driven by `args_template` (`{{prompt}}`, `{{prompt_file}}`, `{{repo_name}}`, `{{worktree}}`) and `env`.
- Agent prompts include current PR health (merge state, CI pass/fail/pending, failing check names) and unresolved bot and human review context. Attempt count is surfaced so retries have full context.
- Human review comment triage in prompts: valid issues fixed, nits resolved, invalid comments replied to and resolved.
- Git worktree isolation per session, with safe rebase + `--force-with-lease` and never auto-merge.
- Configurable retry cap (`max_retries`, default 5) with automatic pause on exhaustion; re-watching a paused PR resets and resumes.
- Configurable notifications on session outcome: desktop (macOS / Linux) and webhook POST. Fired on success, failure, max-runtime kill, and unwatch-driven kill.
- `stats` derives success rate, per-PR breakdown, and attempt counts from daemon JSONL logs across rotated files, with deterministic `--json` ordering.
- `doctor` validates `git`, `gh`, `gh` auth, config file, repo resolvability, and provider CLI presence.
- `--json` and `--no-color` output on supported commands for scripting.
- Shell completions for bash, zsh, and fish.
- Atomic writes for the watchlist and sessions files, and consistent bot classification across health checks and prompt generation.
- Homebrew tap (`brew install RussellBloxwich/tap/greenkeeper`), GoReleaser cross-builds (darwin / linux × amd64 / arm64), CI on GitHub Actions, Dependabot for Go modules and Actions, issue and PR templates.
