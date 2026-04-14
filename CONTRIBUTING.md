# Contributing to Greenkeeper

Thanks for your interest. This document covers how to report bugs, suggest features, and submit code.

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md).

## Reporting Bugs

Open a [bug report](../../issues/new?template=bug_report.md) with:

- Steps to reproduce.
- Expected vs actual behavior.
- Environment: OS, Go version, `gh` version, AI provider version.
- Relevant log output (`greenkeeper logs` or `greenkeeper logs --pr <N>`).

## Suggesting Features

Open a [feature request](../../issues/new?template=feature_request.md) describing the problem, your proposed solution, and alternatives you considered.

## Development Setup

### Prerequisites

- [Go](https://go.dev/) 1.26+
- [GitHub CLI](https://cli.github.com/) (`gh`) -- authenticated
- At least one AI provider CLI (e.g. `claude`, `codex`)

### Getting Started

```bash
git clone https://github.com/RussellBloxwich/greenkeeper.git
cd greenkeeper
go build -o greenkeeper ./cmd/greenkeeper
```

### Running Tests

```bash
make test
# or directly
go test ./...
```

### Building

```bash
make build
# or directly
go build -o greenkeeper ./cmd/greenkeeper
```

### Full Check (vet + lint + test)

```bash
make check
```

## Project Structure

```
greenkeeper/
├── cmd/greenkeeper/       # Binary entry point
├── internal/
│   ├── cli/               # CLI commands and output formatting
│   ├── config/            # TOML configuration loading and merging
│   ├── daemon/            # Background daemon loop and logging
│   ├── github/            # GitHub API client (wraps gh CLI)
│   ├── model/             # Core domain types
│   ├── process/           # Session tracking and process management
│   ├── prompt/            # AI agent prompt assembly
│   ├── provider/          # AI provider abstraction (claude, codex, generic)
│   ├── store/             # Watchlist persistence (JSON + file locking)
│   └── worktree/          # Git worktree lifecycle management
├── SPEC.md                # Exhaustive behavior specification
├── README.md
├── CONTRIBUTING.md        # This file
├── CODE_OF_CONDUCT.md
└── LICENSE
```

## Pull Request Process

1. **Branch** from `main`.
2. **Make focused changes** -- one concern per PR.
3. **Write tests** for new behavior. Run `go test ./...` and ensure everything passes.
4. **Update docs** if you change CLI commands, configuration, or user-facing behavior. Update `SPEC.md` for behavioral changes.
5. **Open a PR** with a clear description of what and why.

See [RELEASING.md](RELEASING.md) for tagging releases and the Homebrew tap.

### PR Checklist

- [ ] `go test ./...` passes
- [ ] `go vet ./...` clean
- [ ] New behavior has test coverage
- [ ] `SPEC.md` updated (if behavioral change)
- [ ] `README.md` updated (if user-facing change)

## Code Style

- Standard Go conventions. Run `gofmt` before committing.
- Keep packages focused. Each `internal/` package has a clear responsibility.
- Prefer table-driven tests.
- Use the `App` struct's color helpers for any CLI output (ensures `--no-color` works everywhere).
- No comments that just narrate what the code does.

## Questions?

Open an [issue](../../issues). We're happy to help.
