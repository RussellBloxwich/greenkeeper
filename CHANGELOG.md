# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- Go module path is now `github.com/russellbloxwich/greenkeeper` (update `go install` and imports).

### Added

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
