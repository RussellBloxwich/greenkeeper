# Greenkeeper Specification

Status: Draft v2

Purpose: Define a CLI tool that autonomously maintains GitHub pull requests by dispatching
pluggable AI coding agents to fix CI failures, resolve merge conflicts, and address review
comments.

## 1. Problem Statement

Greenkeeper is a single-binary CLI tool and background daemon that monitors GitHub pull requests
across multiple repositories and dispatches AI coding agents to fix problems that block merging.

The tool solves five operational problems:

- It turns PR maintenance into a repeatable daemon workflow instead of manual developer
  intervention. Developers should never have to manually fix a lint error, rebase a branch, or
  re-run a flaky test.
- It isolates agent execution in per-PR git worktrees so agents operate on independent working
  copies without interfering with the developer's local checkout.
- It supports multiple AI coding agent backends (Claude Code, Codex, or arbitrary shell commands)
  through a pluggable provider interface, so teams are not locked into a single vendor.
- It supports multiple repositories with per-repo configuration, so a single daemon can maintain
  PRs across an entire development workflow.
- It provides enough observability (structured logs, status commands, live state) to operate and
  debug multiple concurrent fix sessions.

The tool addresses these categories of PR problems:

1. **Merge conflicts** -- the PR branch has diverged from its base branch and cannot be merged
   without rebasing.
2. **CI failures** -- one or more status checks (lint, type checking, tests, builds) are failing.
3. **Automated review comments** -- a review bot has left unresolved review threads identifying
   potential bugs. The bot username is configurable (default: `cursor[bot]`).
4. **Human review comments** -- a human reviewer has left unresolved comments that the agent should
   evaluate and address if appropriate.

Important boundary:

- Greenkeeper is a fixer and monitor. It does not merge PRs.
- The human developer retains full control over merge decisions.
- A successful run means the PR is in a clean state (CI green, mergeable, no unresolved bot
  comments), not that it has been merged.

## 2. Goals and Non-Goals

### 2.1 Goals

- Ship as a single static binary with no runtime dependencies beyond `git` and at least one AI
  provider CLI. Installable via `brew install RussellBloxwich/tap/greenkeeper`.
- Provide an interactive setup flow (`greenkeeper init`) that walks the user through first-time
  configuration: provider selection, repo registration, and naming preferences.
- Support multiple registered repositories, each with independent provider, concurrency, and naming
  settings.
- Support pluggable AI providers through a subprocess-based interface. Ship built-in adapters for
  Claude Code and Codex CLI, plus a generic shell command adapter.
- Run a native background daemon without external dependencies like tmux or screen.
- Monitor GitHub PRs on a configurable polling cadence and dispatch fix sessions with bounded
  concurrency (global and per-repo).
- Maintain a persistent watchlist of PRs requiring attention across all registered repos.
- Create deterministic per-PR git worktrees and preserve them across fix sessions.
- Detect and resolve merge conflicts by rebasing onto the base branch.
- Investigate CI failures by fetching job logs and dispatching the AI agent with context.
- Resolve unresolved review bot comments by dispatching the AI agent with comment context.
- Evaluate unresolved human review comments; address valid ones and leave others untouched.
- Allow users to configure naming conventions (commit messages, branch names, PR descriptions) via
  natural-language style prompts injected into agent instructions.
- Stop fix sessions when the PR reaches a clean state.
- Kill stale fix sessions that exceed the maximum runtime.
- Recover from agent crashes by re-spawning on the next daemon poll cycle.
- Automatically discover the user's open PRs that need attention across registered repos.
- Expose observability through structured JSON logs and CLI status/list commands.

### 2.2 Non-Goals

- Auto-merging PRs. The tool never merges; the human must approve and merge.
- Replacing CI. The tool reacts to CI results; it does not run CI pipelines itself.
- Built-in knowledge of specific build systems. Build tool invocations (`task pre-push`,
  `npm test`, etc.) are defined in the agent prompt, not hardcoded in the binary.
- Web UI or dashboard. Observability is through CLI commands and log files.
- Direct LLM API integration. The tool delegates to CLI-based coding agents (Claude Code, Codex)
  via subprocess. It does not call OpenAI/Anthropic APIs directly.
- Multi-tenant or team-wide deployment. This is a single-user developer tool.

## 3. System Overview

### 3.1 Main Components

1. **CLI Dispatcher**
   - Parses commands and flags using standard Go CLI patterns (subcommands, `--flags`).
   - Routes to the appropriate command handler.
   - Provides the user-facing interface for all operations.

2. **Configuration Layer**
   - Reads global config from `~/.config/greenkeeper/config.toml`.
   - Merges config with precedence: per-repo `[repos.X]` section > global defaults > built-in.
   - Exposes typed getters for all config values.

3. **Repository Registry**
   - Tracks registered repositories by name.
   - Each repo entry stores: local path, remote URL, default branch, provider override, naming
     overrides, agent instructions path.
   - Supports auto-detection of repo metadata from the git remote.

4. **Watch Store**
   - Reads and writes a JSON file tracking which PRs are being monitored.
   - Entries are keyed by `(repo_name, pr_number)`.
   - Uses atomic writes (temp file + rename) to prevent corruption.
   - Protected by file locking for concurrent CLI/daemon access.

5. **Daemon**
   - Native background process (the binary re-execs itself with an internal `daemon-run` command).
   - Managed via PID file at `~/.config/greenkeeper/daemon.pid`.
   - Owns the poll tick, cleanup, watchlist processing, and auto-discovery.
   - Logs to structured JSON log file.

6. **Scheduler**
   - Runs inside the daemon.
   - Determines which PRs are eligible for dispatch.
   - Enforces global and per-repo concurrency limits.
   - Manages retry/re-spawn logic for failed sessions.

7. **Worktree Manager**
   - Maps `(repo_name, pr_number)` to worktree paths.
   - Creates new git worktrees or syncs existing ones.
   - Tears down worktrees on unwatch or cleanup.

8. **Process Manager**
   - Tracks active agent processes via in-memory state backed by PID files.
   - Detects dead processes and cleans up.
   - Enforces maximum runtime limits.

9. **Provider Abstraction**
   - Defines a common interface for launching AI agent subprocesses.
   - Ships built-in adapters: Claude Code, Codex CLI, Generic Shell.
   - Resolves provider per-session from repo config or global default.

10. **Prompt Builder**
    - Assembles the agent prompt from: agent instructions file, PR context, naming conventions,
      and review comment context.
    - Resolves the instructions file per-provider and per-repo.
    - Injects user voice/naming preferences into the prompt.

11. **GitHub Integration**
    - Wraps `gh` CLI calls for PR metadata, CI status, merge state, and review comments.
    - Abstracts behind an interface for future direct-API support.

### 3.2 External Dependencies

| Dependency | Purpose | Required |
|------------|---------|----------|
| `git` | Worktree management, fetch, rebase, push | Yes |
| `gh` (GitHub CLI) | PR metadata, CI status, GraphQL, API calls | Yes |
| AI provider CLI | At least one: `claude`, `codex`, or custom | Yes (at least one) |

No other runtime dependencies. No `jq`, `tmux`, `python`, or shell utilities.

### 3.3 Abstraction Levels

1. **User Interface Layer** (CLI + Interactive Setup)
2. **Configuration Layer** (TOML config + env vars)
3. **Scheduling Layer** (Daemon + Scheduler + Watch Store)
4. **Execution Layer** (Worktree Manager + Process Manager + Provider)
5. **Prompt Layer** (Prompt Builder + Agent Instructions + Naming)
6. **Integration Layer** (GitHub client via `gh`)
7. **Observability Layer** (Structured logs + status commands)

## 4. Core Domain Model

### 4.1 Entities

#### 4.1.1 Repository

A registered repository that greenkeeper monitors.

Fields:

- `name` (string)
  - Short identifier for the repo (e.g., `"myapp"`). Derived from the directory name by default.
  - Must match `[a-zA-Z0-9._-]+`.
- `path` (string)
  - Absolute path to the local git repository root.
- `remote_url` (string)
  - The GitHub remote URL (e.g., `git@github.com:user/repo.git`).
- `owner` (string)
  - GitHub repository owner, parsed from remote URL.
- `repo` (string)
  - GitHub repository name, parsed from remote URL.
- `default_branch` (string)
  - The default branch (e.g., `main`). Auto-detected.
- `provider` (string or null)
  - Provider override for this repo. If null, uses the global default.
- `agent_instructions` (string or null)
  - Path to the agent instructions file, relative to the repo root. If null, uses the provider's
    default resolution.
- `naming` (NamingConfig or null)
  - Per-repo naming convention overrides.
- `review_bot_usernames` (list of strings or null)
  - Bot usernames whose unresolved review threads trigger fixes. If null, uses the global default
    (`["cursor"]`).

#### 4.1.2 Watch Entry

A PR under active monitoring.

Fields:

- `repo_name` (string)
  - The registered repository name.
- `pr_number` (integer)
  - The GitHub PR number.
- `branch` (string)
  - The head branch name of the PR.
- `base_branch` (string)
  - The base branch name of the PR.
- `title` (string)
  - The PR title, for display purposes.
- `added_at` (ISO 8601 timestamp)
  - When the PR was added to the watchlist.
- `last_checked_at` (ISO 8601 timestamp or null)
  - When the PR's state was last polled.
- `last_session_id` (string or null)
  - ID of the most recent fix session for this entry.

Composite key: `(repo_name, pr_number)`.

#### 4.1.3 Fix Session

One agent execution attempt for one PR.

Fields:

- `id` (string)
  - Unique session identifier (UUID or `<repo_name>-<pr_number>-<timestamp>`).
- `repo_name` (string)
- `pr_number` (integer)
- `provider` (string)
  - Which provider was used for this session.
- `pid` (integer)
  - OS process ID of the agent subprocess.
- `worktree_path` (string)
  - Absolute path to the worktree used.
- `started_at` (ISO 8601 timestamp)
- `status` (enum: `running`, `succeeded`, `failed`, `killed`)
- `exit_code` (integer or null)
  - Set when the process exits.
- `error` (string or null)
  - Human-readable error description if failed/killed.

#### 4.1.4 PR Health Snapshot

An ephemeral view of a PR's current health, queried from GitHub.

Fields:

- `mergeable` (enum: `mergeable`, `conflicting`, `unknown`)
- `ci_failures` (integer)
  - Count of status checks with conclusion `FAILURE`.
- `ci_pending` (integer)
  - Count of status checks with status `IN_PROGRESS`, `QUEUED`, or `PENDING`.
- `ci_total` (integer)
  - Total count of status checks.
- `bot_comment_count` (integer)
  - Count of unresolved review threads from configured bot usernames.
- `human_comment_count` (integer)
  - Count of unresolved review threads from human reviewers.
- `pr_state` (enum: `open`, `closed`, `merged`)

A PR is considered **fully clean** when all of:
- `ci_failures == 0`
- `ci_pending == 0`
- `mergeable == mergeable`
- `bot_comment_count == 0`
- `human_comment_count == 0`

A PR **needs fixing** when any of:
- `ci_failures > 0`
- `mergeable == conflicting`
- `bot_comment_count > 0`
- `human_comment_count > 0`

#### 4.1.5 Provider Config

Configuration for an AI provider backend.

Fields:

- `name` (string)
  - Identifier (e.g., `"claude"`, `"codex"`, `"custom"`).
- `command` (string)
  - The executable to invoke (e.g., `"claude"`, `"codex"`).
- `args_template` (string)
  - Template for command arguments. Supports variables: `{{prompt}}`, `{{worktree}}`,
    `{{pr_number}}`, `{{instructions_file}}`.
- `env` (map of string to string)
  - Additional environment variables to set for the subprocess.
- `instructions_file` (string)
  - Default agent instructions filename (e.g., `"greenkeeper.md"` for Claude,
    `"AGENTS.md"` for Codex).
- `capabilities` (list of strings)
  - Advertised capabilities: `"file_read"`, `"file_write"`, `"shell"`, `"edit"`.

#### 4.1.6 Naming Config

User voice and naming convention preferences.

Fields:

- `commit_style` (string or null)
  - Natural-language description of commit message style.
  - Example: `"conventional commits, lowercase, no trailing period"`.
- `branch_style` (string or null)
  - Natural-language description of branch naming convention.
  - Example: `"kebab-case, prefix with type like fix/ or feat/"`.
- `pr_description_style` (string or null)
  - Natural-language description of PR description style.
  - Example: `"concise bullet points, no emojis"`.
- `voice` (string or null)
  - General voice/tone prompt for the AI.
  - Example: `"terse, no filler words, technical"`.

### 4.2 Identifiers and Path Conventions

- **Repo Name**: lowercase string matching `[a-zA-Z0-9._-]+`. Used as directory name and config
  key.
- **Watch Key**: composite `(repo_name, pr_number)`. Unique across the watchlist.
- **Session ID**: `<repo_name>-<pr_number>-<unix_timestamp>`.
- **Worktree Path**: `<data_dir>/worktrees/<repo_name>/pr-<pr_number>`.
- **Session Log Path**: `<data_dir>/logs/sessions/<session_id>.log`.
- **Daemon Log Path**: `<data_dir>/logs/daemon.jsonl`.
- **Daemon PID Path**: `<data_dir>/daemon.pid`.
- **Watch Store Path**: `<data_dir>/watchlist.json`.

Where `<data_dir>` is `~/.config/greenkeeper` (or `$XDG_CONFIG_HOME/greenkeeper` on Linux, or
`$GREENKEEPER_DATA_DIR` if set).

## 5. Configuration

### 5.1 Config File Locations

**Global config**: `<data_dir>/config.toml`

Created by `greenkeeper init` or manually. This is the primary configuration file.

All per-repo configuration lives in the global config's `[repos.<name>]` section. No
configuration files are placed inside repositories, ensuring greenkeeper use is not exposed
in the repo.

### 5.2 Global Config Schema

```toml
# ~/.config/greenkeeper/config.toml

[daemon]
poll_interval = 300          # seconds between poll cycles (default: 300)
max_concurrent = 2           # global max concurrent agent sessions (default: 2)
max_session_runtime = 32400  # max seconds per session before kill (default: 32400 / 9h)
max_retries = 5              # max fix attempts per PR before pausing (0 = unlimited, default: 5)
log_level = "info"           # "debug", "info", "warn", "error" (default: "info")
auto_watch = true            # auto-discover failing PRs (default: true)

[daemon.notifications]
# desktop = true             # post a native desktop notification per session outcome
# webhook_url = "https://hooks.example.com/greenkeeper"  # HTTP POST with JSON payload

[github]
# Auth is delegated to `gh` CLI. No tokens stored here.
# This section reserved for future direct-API support.

[naming]
commit_style = "conventional commits, lowercase, no trailing period"
branch_style = ""
pr_description_style = ""
voice = ""

[providers.claude]
command = "claude"
args_template = "-p {{prompt}} --allowedTools 'Bash,Read,Write,Edit'"
instructions_file = "greenkeeper.md"
capabilities = ["file_read", "file_write", "shell", "edit"]

[providers.codex]
command = "codex"
args_template = "--quiet --auto-edit {{prompt}}"
instructions_file = "AGENTS.md"
capabilities = ["file_read", "file_write", "shell", "edit"]

# Generic provider example:
# [providers.custom]
# command = "/usr/local/bin/my-agent"
# args_template = "--prompt {{prompt}} --cwd {{worktree}}"
# instructions_file = "agent-instructions.md"
# capabilities = ["file_read", "file_write", "shell"]

[default]
provider = "claude"                   # default provider name
review_bot_usernames = ["cursor"]     # bot usernames to watch

[repos.myapp]
path = "/Users/dev/myapp"
provider = "claude"                   # override provider for this repo
# agent_instructions = ".claude/agents/greenkeeper.md"
# review_bot_usernames = ["cursor", "coderabbit"]

# [repos.myapp.naming]
# commit_style = "gitmoji style"
```

### 5.3 Config Precedence

For any setting, the resolution order is:

1. `[repos.<name>]` section in global config (highest priority).
2. Top-level global config defaults (e.g., `[naming]`, `[default]`).
3. Built-in defaults (lowest priority).

### 5.4 Provider Name Backfill

When loading config, any `[providers.<key>]` entry with an empty `name` field is automatically
backfilled with the TOML map key. For example, `[providers.claude]` without an explicit `name`
gets `name = "claude"`.

When selecting a provider at runtime, if `name` is still empty after backfill, the provider's
`command` field is used as a fallback identifier to match against built-in adapters.

### 5.5 Environment Variable Overrides

| Variable | Overrides | Description |
|----------|-----------|-------------|
| `GREENKEEPER_DATA_DIR` | `<data_dir>` | Base directory for all greenkeeper state |
| `GREENKEEPER_LOG_LEVEL` | `daemon.log_level` | Log verbosity |
| `GREENKEEPER_POLL_INTERVAL` | `daemon.poll_interval` | Poll interval in seconds |
| `GREENKEEPER_MAX_CONCURRENT` | `daemon.max_concurrent` | Global concurrency limit |

Environment variables take highest precedence, overriding all config file values.

### 5.6 Data Directory Layout

```
<data_dir>/
├── config.toml                    # Global config
├── daemon.pid                     # Daemon PID file
├── watchlist.json                 # Watch store
├── logs/
│   ├── daemon.jsonl               # Daemon structured log
│   └── sessions/
│       ├── myapp-123-1710000000.log    # Session log
│       └── myapp-456-1710000100.log
└── worktrees/
    ├── myapp/
    │   ├── pr-123/                # Worktree for myapp PR #123
    │   └── pr-456/
    └── otherrepo/
        └── pr-789/
```

## 6. CLI Interface

### 6.1 Invocation

```
greenkeeper <command> [subcommand] [flags] [args]
```

The binary name is `greenkeeper`. If no command is given, print usage and exit `1`.

Global flags (available on all commands):

- `--config <path>` -- override global config file path.
- `--data-dir <path>` -- override data directory.
- `--log-level <level>` -- override log level.
- `--no-color` -- disable color output.
- `--json` -- output in JSON format where applicable.

### 6.2 Commands

#### 6.2.1 `init`

Interactive first-time setup.

Behavior:

1. Check if `<data_dir>/config.toml` already exists. If so, ask whether to reconfigure or abort.
2. Detect available AI providers on `$PATH` (check for `claude`, `codex`).
3. Prompt the user to select a default provider from detected providers, or configure a custom one.
4. If the current directory is a git repo with a GitHub remote, offer to register it.
5. Prompt for naming convention preferences (or accept defaults).
6. Write `<data_dir>/config.toml`.
7. Print a summary of what was configured and next steps.

Interactive prompts use standard terminal input. No TUI framework dependency.

Exit codes:

- `0` on success.
- `1` on user abort or error.

#### 6.2.2 `watch <PR>`

Add a PR to the watchlist and start fixing.

`<PR>` accepts any of:

- A bare positive integer (`42`), requires `--repo` or cwd auto-detection.
- A full GitHub PR URL (`https://github.com/owner/repo/pull/42`), including trailing segments
  like `/files` or `/commits`, query strings (`?tab=checks`), and fragments
  (`#issuecomment-123`).
- The `owner/repo#N` shorthand. Owner/repo is used to resolve the registered repo, so the URL
  and shorthand forms do not require `--repo` or a matching cwd.

Flags:

- `--repo <name>` -- specify which registered repo (the config key under `[repos.*]`, not an
  `owner/repo` string). If omitted and the PR argument does not carry owner/repo, auto-detect
  from cwd.

Behavior:

1. Parse the PR argument. Reject anything that does not match the accepted forms.
2. Resolve the repo (explicit `--repo`, PR argument's owner/repo, or cwd). Error if not a
   registered repo.
3. Query GitHub for PR metadata via `gh`. If not found, print error and exit `1`.
4. Add to the watchlist (idempotent). If the PR is already watched and paused from exhausting
   `max_retries`, reset attempt count and resume.
5. If a fix session is already running for this PR, print status and return.
6. If the daemon is running, it picks up the new entry on its next tick. Print that the PR has
   been queued.
7. If the daemon is not running, offer to start it or run a one-shot fix. The one-shot path
   sets up the worktree and spawns the agent in the foreground, using the same health and
   attempt context the daemon injects.

Exit codes:

- `0` on success.
- `1` on missing or malformed PR argument, PR not found, or repo not registered.

#### 6.2.3 `unwatch <PR>`

Remove a PR from the watchlist and stop any active session.

`<PR>` accepts the same forms as `watch`.

Flags:

- `--repo <name>` -- specify repo. If omitted and the PR argument does not carry owner/repo,
  auto-detect from cwd.
- `--keep-worktree` -- do not tear down the worktree.
- `--json` -- machine-readable output.

Behavior:

1. Resolve the repo.
2. If the PR is not in the watchlist, print a message and return `0`.
3. If a fix session is active, send `SIGTERM` to the agent process and wait up to 10 seconds for
   exit.
4. Remove the PR from the watchlist.
5. Unless `--keep-worktree`, tear down the worktree.

Exit codes:

- `0` always.

#### 6.2.4 `list`

Show all watched PRs across all repos with live status.

Flags:

- `--repo <name>` -- filter to a single repo.
- `--json` -- output as JSON array.

Behavior:

1. Read the watchlist.
2. If empty, print a hint and return.
3. For each entry, query live PR state from GitHub.
4. Print a table grouped by repo:

```
myapp
  PR     Branch                  CI           Session
  #123   feature-xyz             ✓ clean      running (5m)
  #456   fix-login               ✗ 2 failing  idle

otherrepo
  #789   update-deps             ● pending    waiting
```

Column definitions:

- **CI**: `✓ clean`, `✗ N failing`, `● N pending`, `⚡ conflict`, `- unknown`.
- **Session**: `running (duration)`, `idle`, `waiting`, `killed`.

Exit codes:

- `0` always.

#### 6.2.5 `status`

Show daemon state and session overview.

Flags:

- `--json` -- output as JSON.

Output:

```
Daemon     running (PID 12345, uptime 2h 15m)
Repos      3 registered
Watched    5 PRs
Sessions   2/4 active (global limit: 4)
Next poll  in 45s

Active Sessions:
  myapp #123     claude    running  5m 12s
  myapp #456     codex     running  1m 03s
```

Exit codes:

- `0` always.

#### 6.2.6 `daemon start`

Start the background daemon.

Behavior:

1. Check if daemon is already running (PID file + liveness check). If so, print message and
   return `1`.
2. Load and validate config. If invalid, print errors and exit `1`.
3. Fork to background: the binary re-execs itself with an internal `daemon-run` flag, detaching
   from the terminal.
4. The child writes its PID to `<data_dir>/daemon.pid`.
5. The parent waits briefly to confirm the child started successfully (reads PID file, checks
   liveness).
6. Print start confirmation.

Flags:

- `--foreground` -- run in the foreground instead of daemonizing. Useful for debugging.

Exit codes:

- `0` on success.
- `1` if already running or config invalid.

#### 6.2.7 `daemon stop`

Stop the background daemon.

Behavior:

1. Read PID from `<data_dir>/daemon.pid`.
2. If the process is alive, send `SIGTERM` and wait up to 30 seconds for exit.
3. If the process does not exit, send `SIGKILL`.
4. Remove PID file.
5. Print confirmation.

Active agent sessions are also terminated on daemon stop. The daemon sends `SIGTERM` to all
child agent processes during graceful shutdown.

Exit codes:

- `0` on success or if daemon was not running.

#### 6.2.8 `daemon status`

Show whether the daemon is running.

Output: `running (PID N, uptime Xh Ym)` or `stopped`.

Exit codes:

- `0` if running.
- `1` if stopped.

#### 6.2.9 `logs`

View logs.

Flags:

- `--daemon` -- show daemon log.
- `--pr <number>` -- show the latest session log for a PR.
- `--repo <name>` -- scope to a repo (used with `--pr`).
- `--session <id>` -- show a specific session log.
- `--follow` / `-f` -- continuously follow the log (like `tail -f`).
- `--lines <N>` / `-n <N>` -- show last N lines (default: 50).

Default behavior (no flags): show the daemon log.

Exit codes:

- `0` on success.
- `1` if log file not found.

#### 6.2.10 `repo add [path]`

Register a repository.

Behavior:

1. If `path` is omitted, use the current directory.
2. Validate the path is a git repo with a GitHub remote.
3. Auto-detect: repo name (from directory name), remote URL, owner, repo name, default branch.
4. Prompt for confirmation and optional overrides (name, provider).
5. Add to `[repos.<name>]` in global config.

Flags:

- `--name <name>` -- override the repo name.
- `--provider <name>` -- set the provider for this repo.
- `--yes` / `-y` -- skip confirmation prompts.

Exit codes:

- `0` on success.
- `1` if not a git repo, no GitHub remote, or name collision.

#### 6.2.11 `repo remove <name>`

Unregister a repository.

Behavior:

1. Remove from `[repos.<name>]` in global config.
2. Optionally remove all watchlist entries and worktrees for this repo.

Flags:

- `--keep-data` -- do not remove worktrees and watchlist entries.

Exit codes:

- `0` on success.
- `1` if repo not found.

#### 6.2.12 `repo list`

List registered repositories.

Output:

```
Name          Path                        Provider    PRs Watched
myapp         /Users/dev/myapp            claude      3
otherrepo     /Users/dev/otherrepo        codex       1
```

Exit codes:

- `0` always.

#### 6.2.13 `config show`

Print the effective merged configuration as TOML.

#### 6.2.14 `config edit`

Open the global config file in `$EDITOR`.

#### 6.2.15 `config set <key> <value>`

Set a config value. Supports dotted keys: `greenkeeper config set daemon.poll_interval 120`.

#### 6.2.16 `clean`

Remove worktrees, logs, and stale state for PRs not in the watchlist.

Flags:

- `--repo <name>` -- scope to a single repo.
- `--all` -- also remove worktrees for watched PRs that are merged/closed.
- `--dry-run` -- print what would be removed without doing it.

Exit codes:

- `0` always.

#### 6.2.17 `version`

Print version, commit hash, and build date.

### 6.3 Output Formatting

- Color output is enabled when stdout is a TTY. Disabled when piped, redirected, or `--no-color`.
- `--json` flag on applicable commands produces machine-readable JSON output.
- Unicode symbols:
  - `✓` (green) for success/clean.
  - `✗` (red) for failure.
  - `●` (yellow) for pending.
  - `⚡` (red) for conflict.
  - `-` (dim) for unknown/inactive.

## 7. Multi-Repo Registry

### 7.1 Registration

Repos are registered via `greenkeeper repo add` or `greenkeeper init`. Each repo gets a section
in the global config:

```toml
[repos.myapp]
path = "/Users/dev/myapp"
```

### 7.2 Auto-Detection

On `repo add`, greenkeeper auto-detects from the git repo:

- `remote_url`: from `git remote get-url origin`.
- `owner` and `repo`: parsed from the remote URL (supports both SSH and HTTPS formats).
- `default_branch`: from `git symbolic-ref refs/remotes/origin/HEAD` or the GitHub API.
- `name`: from the directory name, unless overridden.

### 7.3 Repo Resolution

When a command needs a repo context (e.g., `watch`, `unwatch`):

1. If `--repo <name>` is provided, use that.
2. Otherwise, determine cwd's git root (`git rev-parse --show-toplevel`).
3. Search registered repos for a matching `path`.
4. If no match, print an error suggesting `greenkeeper repo add`.

### 7.4 Per-Repo Config Merge

When greenkeeper resolves config for a repo:

1. Start with built-in defaults.
2. Apply `[default]` section from global config.
3. Apply `[repos.<name>]` section from global config.
4. Apply environment variable overrides.

## 8. AI Provider Abstraction

### 8.1 Provider Interface

Every provider must implement this logical contract:

```
Launch(session LaunchParams) -> (ProcessHandle, error)
```

Where `LaunchParams` contains:

- `worktree_path` (string) -- absolute path to the git worktree.
- `prompt` (string) -- the assembled prompt text.
- `pr_number` (integer)
- `repo_name` (string)
- `env` (map) -- additional env vars to set.
- `log_path` (string) -- path for stdout/stderr capture.

And `ProcessHandle` provides:

- `PID() int` -- the OS process ID.
- `Wait() (exit_code int, err error)` -- block until the process exits.
- `Kill()` -- send SIGTERM.

### 8.2 Built-In Providers

#### 8.2.1 Claude Code (`claude`)

Command: `claude`

Default args: `-p <prompt> --allowedTools 'Bash,Read,Write,Edit'`

Instructions file: `greenkeeper.md`

Resolution order for instructions file:

1. `<repo_root>/<agent_instructions>` (from repo config).
2. `<repo_root>/.claude/agents/greenkeeper.md`.
3. `<data_dir>/agents/greenkeeper.md` (global).
4. Built-in default prompt (embedded in binary).

Environment: `GREENKEEPER_PR=<pr_number>` is set.

Working directory: the worktree path.

#### 8.2.2 Codex CLI (`codex`)

Command: `codex`

Default args: `--quiet --auto-edit <prompt>`

Instructions file: `AGENTS.md`

Resolution order for instructions file:

1. `<repo_root>/<agent_instructions>` (from repo config).
2. `<repo_root>/AGENTS.md`.
3. `<data_dir>/agents/AGENTS.md` (global).
4. Built-in default prompt.

Environment: `GREENKEEPER_PR=<pr_number>`.

Working directory: the worktree path.

#### 8.2.3 Generic Shell (`custom`)

Command: user-defined.

Args template supports variables: `{{prompt}}`, `{{worktree}}`, `{{pr_number}}`,
`{{instructions_file}}`, `{{repo_name}}`.

The generic provider invokes the command via `sh -c` with variable substitution.

### 8.3 Provider Selection

For each fix session, the provider is resolved:

1. `[repos.<name>] provider` in global config.
3. `[default] provider` in global config.
4. First available provider found on `$PATH`.

### 8.4 Provider Capability Validation

Before launching a session, greenkeeper validates:

- The provider's `command` is on `$PATH`. If not, log error and skip this session.
- The instructions file can be resolved. If not, fall back to the built-in prompt.

## 9. Daemon Specification

### 9.1 Daemonization

The daemon is the greenkeeper binary itself, re-executed with an internal flag:

```
greenkeeper daemon-run
```

The `daemon-run` command is not advertised in help output. It is used internally by
`daemon start`.

Daemonization steps:

1. The parent process (`daemon start`) forks by re-executing the binary with `daemon-run`, using
   OS-level process detachment (setsid on Linux, or equivalent).
2. The child redirects stdout/stderr to the daemon log file.
3. The child writes its PID to `<data_dir>/daemon.pid`.
4. The parent reads the PID file to confirm startup, then exits.

### 9.2 Startup Sequence

1. Load and validate config.
2. Ensure data directories exist.
3. Write PID file.
4. Resolve the user's full interactive shell PATH by running `$SHELL -ic` with a sentinel marker
   and parsing the output. This augments the daemon's `$PATH` with entries from the user's
   `.zshrc`/`.bashrc`, ensuring provider CLIs (e.g. `claude` in `~/.local/bin`) are found even
   when the daemon is started from a non-interactive context such as an IDE.
5. Resolve the authenticated GitHub user (`gh api user --jq '.login'`).
6. Log startup: PID, poll interval, max concurrent, registered repos count.
7. Install signal handlers (SIGTERM, SIGINT) for graceful shutdown.
8. Run initial cleanup (remove stale PID files, check for dead sessions).
9. Enter the poll loop.

### 9.3 Poll Loop

The daemon runs an infinite loop. Each tick:

```
tick():
  1. cleanup_finished_sessions()
  2. for each registered repo:
       process_watchlist_entries(repo)
  3. if auto_watch enabled:
       for each registered repo:
         auto_watch_discovery(repo)
  4. sleep(poll_interval)
```

### 9.4 Cleanup Phase

For each tracked session:

1. Check process liveness (via PID).
2. If dead:
   a. Read exit code if available.
   b. Update session status to `succeeded` (exit 0) or `failed` (non-zero).
   c. Query the PR's current state.
   d. If fully clean: remove from watchlist, optionally tear down worktree.
   e. If still needs fixing: leave in watchlist for re-spawn.
3. If alive:
   a. Check elapsed time.
   b. If elapsed > `max_session_runtime`: send SIGTERM, mark as `killed`.

### 9.5 Watchlist Processing Phase

For each watchlist entry in a given repo:

1. If a session is already running for this PR, skip.
2. Query PR health snapshot.
3. If the PR is closed or merged: remove from watchlist, tear down worktree, skip.
4. If fully clean: remove from watchlist, tear down worktree, skip.
5. If needs fixing:
   a. Check global concurrency: `active_sessions < max_concurrent`.
   b. Check per-repo concurrency if configured.
   c. If slots available: set up worktree, build prompt, launch provider.
   d. If no slots: log deferral, skip.

### 9.6 Auto-Watch Discovery Phase

For each registered repo:

1. Query open PRs authored by the authenticated user via `gh pr list`.
2. For each PR not already in the watchlist:
   a. Query PR health snapshot.
   b. If needs fixing: add to watchlist with reason logged.

### 9.7 Graceful Shutdown

On SIGTERM or SIGINT:

1. Log "Daemon shutting down".
2. Stop accepting new poll ticks.
3. Send SIGTERM to all active agent sessions.
4. Wait up to 30 seconds for agents to exit.
5. Send SIGKILL to any remaining agents.
6. Remove PID file.
7. Exit 0.

### 9.8 Concurrency Control

Two levels of concurrency limiting:

**Global limit**: `daemon.max_concurrent` (default `2`).
- Total number of agent sessions across all repos.

**Per-repo limit**: `repos.<name>.max_concurrent` in the global config.
- If set, caps sessions for that specific repo.
- The effective limit for a repo is `min(per_repo_limit, remaining_global_slots)`.

## 10. Worktree Management

### 10.1 Layout

Each PR gets a dedicated git worktree at:

```
<data_dir>/worktrees/<repo_name>/pr-<pr_number>/
```

The parent repo for the worktree is the registered repo at `repos.<name>.path`.

### 10.2 Creation

Input: `repo_name`, `pr_number`, `branch`

1. Compute worktree path.
2. If the directory exists (reuse):
   a. Fetch the branch: `git -C <repo_path> fetch origin <branch>`.
   b. In the worktree: `git checkout <branch>`, then `git pull --rebase origin <branch>`.
3. If the directory does not exist (create):
   a. Fetch: `git -C <repo_path> fetch origin <branch>`.
   b. Create: `git -C <repo_path> worktree add --detach <worktree_path> origin/<branch>`.
   c. Checkout: `git -C <worktree_path> checkout -B <branch> origin/<branch>`.

Return: the worktree path on success, error on failure.

### 10.3 Teardown

Input: `repo_name`, `pr_number`

1. Compute worktree path.
2. If the directory exists:
   a. `git -C <repo_path> worktree remove --force <worktree_path>`.
   b. If that fails: `rm -rf <worktree_path>`.
3. Remove any associated session state.

### 10.4 Safety Invariants

1. **Confinement**: agent subprocesses run with cwd set to the worktree. They never operate on the
   developer's main checkout.
2. **Independence**: each PR has its own worktree directory. No shared branches or state.
3. **Persistence**: worktrees survive across sessions. They are only removed on explicit unwatch,
   auto-remove (PR clean), or `clean` command.
4. **Path containment**: worktree paths are always under `<data_dir>/worktrees/`. The worktree
   manager rejects any path that would escape this prefix.

## 11. Agent Behavior Specification

This section defines the *desired behavior* of the AI agent. This behavior is communicated to the
agent via the instructions file and the assembled prompt. The greenkeeper binary does not implement
this logic -- it delegates entirely to the AI agent subprocess.

The instructions file (e.g., `greenkeeper.md`) is the contract between greenkeeper and the AI
agent. Different providers may need different instruction formats, but the intended behavior is
the same.

### 11.1 Agent Goal

Get the PR into a state where: CI is green, the branch is mergeable (no conflicts), all
unresolved review bot comments are addressed, and all human review comments are resolved.

### 11.2 Three-Step Loop

The agent executes an iterative loop with three steps in strict order:

**Step 1: Merge State** (always first)

- Query merge status.
- If conflicting: fetch base branch, rebase, resolve conflicts, push with `--force-with-lease`.
- If unknown: wait and re-check.
- If mergeable: proceed.

**Step 2: CI Status**

- Query status check rollup.
- If all passing: proceed to step 3.
- If pending with no failures: wait and re-poll.
- If failures: fetch job logs, classify the failure, apply fix, verify locally, commit, push.

**Step 3: Review Comments**

- Query unresolved review threads from configured bot usernames.
- For each: read the comment, read the referenced code, determine if valid.
- Fix valid bugs. Skip false positives.
- After bot comments are handled, triage unresolved human review comments:
  - **Genuine bugs or correctness issues**: fix them.
  - **Trivial improvements that are clearly correct**: fix them.
  - **Style nits, subjective preferences, or false positives**: resolve the thread with a brief
    one-line reply explaining why the change is being skipped, using `gh api graphql` to call the
    `resolveReviewThread` mutation.
- After fixes: commit, push, return to step 1.

### 11.3 Exit Conditions

- PR is fully clean (CI green, mergeable, no unresolved bot or human review comments).
- Iteration limit reached (configurable, default ~270 iterations / ~9 hours).
- Fix would require excessively large or risky changes.

### 11.4 Agent Rules

These rules are injected into the agent prompt:

1. Use `--force-with-lease` for post-rebase pushes. Never `--force`.
2. Never amend commits.
3. Minimal changes only. Do not fix unrelated warnings.
4. If a fix is too large/risky, log the issue and exit.
5. Follow project conventions (code style, linting config, import patterns).
6. Verify locally before pushing (run the project's verification command).
7. Use `git push --no-verify` for fix pushes (local verification already done).

### 11.5 Naming Convention Injection

When naming config is present, the prompt builder appends a section to the agent prompt:

```
## Naming Conventions

When writing commit messages: <commit_style>
When writing PR descriptions: <pr_description_style>
General tone: <voice>
```

The AI agent uses these instructions to match the developer's preferred style.

## 12. Prompt Builder

### 12.1 Prompt Assembly

For each fix session, the prompt builder assembles the full prompt from these components in order:

1. **System preamble**: identifies the agent role and the PR being fixed.
2. **Instructions file content**: the full text of the resolved instructions file.
3. **PR context**: number, title, base branch, head branch, repo owner/name.
4. **Naming conventions**: from the merged naming config (if any non-empty fields).
5. **Review comment context**: if the session was triggered by review comments, include the
   relevant comment bodies and file locations.
6. **Session metadata**: attempt number (if this is a retry), worktree path.

### 12.2 Instructions File Resolution

For a given `(repo, provider)`:

1. Explicit `agent_instructions` path from repo config -> read from `<repo_root>/<path>`.
2. Provider's default `instructions_file` in the repo root -> read from
   `<repo_root>/<instructions_file>`.
3. Provider's default `instructions_file` in data dir -> read from
   `<data_dir>/agents/<instructions_file>`.
4. Built-in default prompt embedded in the binary.

The first file found wins. If no file is found, the built-in prompt is used.

### 12.3 Built-In Default Prompt

The binary embeds a minimal but functional default prompt covering all three steps of the fix
loop. This ensures greenkeeper works out of the box without any instructions file. The default
prompt is provider-agnostic and references only standard tools (`git`, `gh`).

## 13. GitHub Integration

### 13.1 Client

All GitHub interaction goes through the `gh` CLI. Greenkeeper invokes `gh` as a subprocess and
parses JSON output.

This is wrapped in an internal GitHub client interface so that a future direct-API implementation
can be swapped in without changing calling code.

### 13.2 Required Operations

| Operation | Command | Used By |
|-----------|---------|---------|
| PR metadata | `gh pr view <N> --repo <owner/repo> --json ...` | watch, prompt builder |
| Merge status | `gh pr view <N> --repo <owner/repo> --json mergeable,mergeStateStatus` | scheduler, agent |
| CI status | `gh pr view <N> --repo <owner/repo> --json statusCheckRollup` | scheduler, list |
| Review threads | `gh api graphql ...` | scheduler, agent |
| User open PRs | `gh pr list --author <user> --state open --repo <owner/repo> --json ...` | auto-watch |
| User identity | `gh api user --jq '.login'` | daemon startup |
| CI job logs | `gh api repos/<owner>/<repo>/actions/jobs/<id>/logs` | agent |
| Repo metadata | `gh repo view --json nameWithOwner` | repo add |

### 13.3 Review Thread Query

The review thread query fetches unresolved threads and checks authorship:

```graphql
query($owner: String!, $repo: String!, $pr: Int!) {
  repository(owner: $owner, name: $repo) {
    pullRequest(number: $pr) {
      reviewThreads(first: 100) {
        nodes {
          isResolved
          comments(first: 5) {
            nodes {
              author { login }
              body
              path
              line
            }
          }
        }
      }
    }
  }
}
```

Greenkeeper filters threads where `isResolved == false` and the first comment's author login is
in `review_bot_usernames`.

Human review comments are threads where `isResolved == false` and the author is *not* a bot.
These are passed to the agent as additional context but with lower priority.

### 13.4 Error Handling

All `gh` invocations are wrapped with error handling:

- Parse errors and non-zero exit codes are caught.
- On failure, the operation returns a typed error with context.
- The caller decides whether to retry, skip, or propagate.
- Transient failures (network, rate limit) do not crash the daemon. The affected PR is skipped
  for this tick and retried on the next cycle.

### 13.5 Repo Scoping

All `gh` commands that support it use `--repo <owner>/<repo>` to avoid relying on cwd for repo
context. This is critical for multi-repo support since the daemon process may not be in any
particular repo directory.

## 14. Logging and Observability

### 14.1 Daemon Log

Path: `<data_dir>/logs/daemon.jsonl`

Format: newline-delimited JSON (one JSON object per line).

Fields per line:

- `ts` (ISO 8601 timestamp)
- `level` (`debug`, `info`, `warn`, `error`)
- `msg` (string)
- `repo` (string, optional)
- `pr` (integer, optional)
- `session_id` (string, optional)
- `event` (string, optional -- structured event type)

Example:

```json
{"ts":"2025-03-15T10:00:00Z","level":"info","msg":"Daemon started","event":"daemon_start","pid":12345}
{"ts":"2025-03-15T10:00:01Z","level":"info","msg":"Session started","event":"session_start","repo":"myapp","pr":123,"session_id":"myapp-123-1710500400","provider":"claude"}
{"ts":"2025-03-15T10:05:12Z","level":"info","msg":"Session completed","event":"session_end","repo":"myapp","pr":123,"session_id":"myapp-123-1710500400","exit_code":0}
```

### 14.2 Session Logs

Path: `<data_dir>/logs/sessions/<session_id>.log`

Contains the raw stdout and stderr of the agent subprocess. This is unstructured text -- whatever
the AI agent produces.

### 14.3 Log Rotation

The daemon log is rotated when it exceeds 50 MB. The old file is renamed with a `.1` suffix.
At most 3 rotated files are kept.

Session logs are not rotated. They are cleaned up by `greenkeeper clean` or when the associated
worktree is removed.

### 14.4 CLI Observability

- `greenkeeper list` -- live PR status table.
- `greenkeeper status` -- daemon and session overview.
- `greenkeeper logs` -- tail daemon or session logs with `--follow`.

### 14.5 Color and Formatting

Terminal color is auto-detected (isatty check) and respects `--no-color` and `NO_COLOR` env var.

## 15. Failure Model and Recovery

### 15.1 Agent Session Crash

The agent subprocess exits with non-zero code, is killed by signal, or disappears.

**Recovery**: daemon detects on next cleanup phase. PR stays in watchlist. A new session is
spawned on the next eligible tick. The worktree is preserved.

### 15.2 Agent Session Stall

The agent process hangs or runs beyond `max_session_runtime`.

**Recovery**: daemon sends SIGTERM on the cleanup phase. Session marked as `killed`. PR stays in
watchlist for re-spawn.

### 15.3 Worktree Creation Failure

`git worktree add` fails.

**Recovery**: error is logged. Session is not spawned. PR stays in watchlist. Retried next tick.

### 15.4 GitHub API Failure

`gh` command fails (network, auth, rate limit).

**Recovery**: error is logged. The affected PR is skipped for this tick. Retried next tick.
The daemon does not crash.

### 15.5 Daemon Crash

The daemon process itself dies.

**Recovery**: PID file becomes stale. `greenkeeper daemon start` detects stale PID and allows
restart. Agent sessions that were running continue as orphaned processes (they will complete or
eventually be cleaned by the OS). On restart, the daemon re-reads the watchlist and resumes.

### 15.6 Config Error

Config file is malformed or contains invalid values.

**Recovery**: on daemon startup, config is validated and errors are reported. The daemon refuses
to start with invalid config. On daemon reload (future), invalid config is rejected and the
previous valid config is retained.

### 15.7 Recovery Summary

| Failure | Detection | Recovery | Data Loss |
|---------|-----------|----------|-----------|
| Agent crash | PID liveness check | Re-spawn next tick | None |
| Agent stall | Elapsed > max runtime | SIGTERM + re-spawn | None |
| Worktree failure | Error from `git worktree` | Retry next tick | None |
| GitHub API failure | Non-zero exit / parse error | Skip + retry next tick | None |
| Daemon crash | Stale PID file | `daemon start` restarts | Orphan sessions continue |
| Config error | Validation on startup | Refuse to start | None |

## 16. Security and Operational Safety

### 16.1 Worktree Isolation

Agent subprocesses run exclusively in per-PR worktree directories under
`<data_dir>/worktrees/`. The developer's main checkout is never modified.

### 16.2 Push Safety

The agent instructions mandate `--force-with-lease` for post-rebase pushes. This ensures pushes
only succeed if the remote branch has not been updated since the last fetch. `--force` is
prohibited. Commit amending is prohibited.

### 16.3 Agent Permissions

The agent subprocess inherits a controlled environment:

- Working directory is set to the worktree.
- `GREENKEEPER_PR` and `GREENKEEPER_REPO` are set.
- Provider-specific env vars are set.
- The rest of the environment is inherited from the daemon (which inherits from the shell that
  started it).

For Claude Code specifically, the `--allowedTools` flag restricts the agent to `Bash`, `Read`,
`Write`, and `Edit`.

### 16.4 No Auto-Merge

Greenkeeper never merges PRs. Even when a PR is fully clean, the tool only removes it from the
watchlist. The developer must merge through GitHub.

### 16.5 No Secrets in Config

The global config file stores no tokens or secrets. GitHub auth is delegated to `gh`. AI provider
auth is delegated to the provider CLI's own credential management.

### 16.6 Path Containment

The worktree manager validates that all worktree paths are under `<data_dir>/worktrees/`. Any
path that would escape this prefix is rejected.

## 17. Interactive Setup (`greenkeeper init`)

### 17.1 Flow

The `init` command walks the user through first-time setup using standard terminal prompts
(stdin/stdout, no TUI framework).

**Step 1: Check existing config**

- If `<data_dir>/config.toml` exists, ask: "Config already exists. Reconfigure? [y/N]".
- If no, exit 0.

**Step 2: Detect providers**

- Check `$PATH` for known provider CLIs: `claude`, `codex`.
- Print what was found.
- If none found, warn the user and offer to configure a custom provider.

**Step 3: Select default provider**

- If one provider found, confirm it as the default.
- If multiple found, prompt user to select.
- If none found, prompt for custom command.

**Step 4: Register current repo (optional)**

- If cwd is a git repo with a GitHub remote, offer to register it.
- Auto-detect name, remote, default branch.
- Confirm with user.

**Step 5: Naming preferences (optional)**

- Prompt: "How should commit messages be styled? (press Enter for default)".
- Default: `"conventional commits, lowercase, no trailing period"`.
- Prompt: "Any general voice/tone preferences? (press Enter for none)".

**Step 6: Write config**

- Write `<data_dir>/config.toml`.
- Print summary and next steps:

```
Config written to ~/.config/greenkeeper/config.toml

  Provider:  claude
  Repo:      myapp (/Users/dev/myapp)

Next steps:
  greenkeeper watch 123         Watch a PR
  greenkeeper daemon start      Start the background daemon
  greenkeeper repo add          Register another repo
```

### 17.2 Non-Interactive Mode

If stdin is not a TTY (piped input, CI, etc.), `init` uses defaults for all prompts and does not
ask questions. This allows scripted setup:

```bash
greenkeeper init --yes --provider claude
```

## 18. Test and Validation Matrix

### 18.1 CLI Commands

- `init` creates valid config file with detected providers.
- `init` is idempotent (re-running does not corrupt existing config).
- `watch` adds to watchlist and reports queued status.
- `watch` auto-detects repo from cwd.
- `watch` with `--repo` flag uses specified repo.
- `watch` errors on unregistered repo.
- `unwatch` removes from watchlist and kills active session.
- `unwatch` with `--keep-worktree` preserves worktree.
- `list` shows correct CI/session status for all repos.
- `list` with `--repo` filters correctly.
- `list` with `--json` produces valid JSON.
- `status` reports daemon running/stopped.
- `status` reports correct session counts.
- `daemon start` creates background process and PID file.
- `daemon start` when already running returns error.
- `daemon start --foreground` runs in foreground.
- `daemon stop` kills daemon and all sessions.
- `daemon stop` when not running is a no-op.
- `daemon status` returns correct exit code.
- `logs --daemon` shows daemon log.
- `logs --pr N` shows correct session log.
- `logs --follow` continuously follows.
- `repo add` auto-detects repo metadata.
- `repo add` rejects non-git directories.
- `repo remove` removes from config and optionally cleans data.
- `repo list` shows all registered repos.
- `config show` prints merged config.
- `config set` updates config file.
- `clean` removes stale worktrees and logs.
- `clean --dry-run` does not modify anything.
- Unknown command prints usage and exits 1.
- `--json` flag works on all applicable commands.
- `--no-color` suppresses ANSI escape codes.

### 18.2 Configuration

- Global config is parsed correctly.
- Config precedence: global repos section > global defaults > built-in.
- Environment variables override config values.
- Invalid config is rejected with clear errors.
- Missing config file triggers helpful message suggesting `greenkeeper init`.

### 18.3 Multi-Repo

- Multiple repos can be registered.
- Watch entries are scoped by repo name.
- Auto-watch runs across all repos.
- Concurrency is enforced globally and per-repo.
- Repo resolution from cwd works correctly.
- `--repo` flag overrides cwd detection.

### 18.4 Provider Abstraction

- Claude Code adapter launches correctly with expected args.
- Codex adapter launches correctly with expected args.
- Generic adapter substitutes template variables.
- Provider selection follows precedence: per-repo > global default.
- Missing provider command is detected and reported.
- Instructions file resolution follows the fallback chain.
- Built-in default prompt is used when no file found.

### 18.5 Daemon Lifecycle

- `daemon start` forks to background and writes PID file.
- `daemon stop` sends SIGTERM and waits for exit.
- Graceful shutdown terminates all agent sessions.
- Stale PID file is detected and handled on next start.
- Poll loop runs at configured interval.
- Cleanup phase detects dead sessions.
- Cleanup phase enforces max runtime.
- Auto-watch discovers failing PRs.
- Auto-watch respects `auto_watch = false`.
- Concurrency limit is enforced.

### 18.6 Worktree Management

- New worktree is created at the correct path under `<data_dir>/worktrees/<repo>/`.
- Existing worktree is synced.
- Teardown removes worktree and cleans git state.
- Path containment is enforced.

### 18.7 Watch Store

- Add is idempotent.
- Remove works correctly.
- Concurrent access from CLI and daemon does not corrupt the file.
- Entries are keyed by `(repo_name, pr_number)`.

### 18.8 Prompt Builder

- Prompt includes all components in correct order.
- Naming conventions are injected when present.
- Review comment context is included when relevant.
- Instructions file resolution follows fallback chain.

### 18.9 Error Handling

- GitHub API failures do not crash the daemon.
- Worktree creation failures do not crash the daemon.
- Agent crashes are detected and recovered.
- Missing log files are handled gracefully.
- Invalid PR numbers are rejected.

## 19. Implementation Checklist

### 19.1 Phase 1: MVP

Minimum viable product. Single provider, basic daemon.

- [x] CLI skeleton with command routing and global flags.
- [x] `greenkeeper init` with provider detection and config writing.
- [x] `greenkeeper repo add` / `repo remove` / `repo list`.
- [x] Config layer: global TOML parsing with defaults.
- [x] Watch store: JSON file with atomic writes and file locking.
- [x] `greenkeeper watch` / `unwatch` / `list`.
- [x] Worktree manager: create, sync, teardown.
- [x] Claude Code provider adapter.
- [x] Prompt builder with instructions file resolution and built-in fallback.
- [x] Process manager: launch, track, liveness check, kill.
- [x] `greenkeeper daemon start` / `stop` / `status` with native daemonization.
- [x] Daemon poll loop: cleanup, watchlist processing, auto-watch.
- [x] `greenkeeper logs` with `--follow`.
- [x] `greenkeeper status` with session overview.
- [x] `greenkeeper clean`.
- [x] Structured JSON daemon log with rotation.
- [x] GitHub integration via `gh` CLI.
- [x] Signal handling and graceful shutdown.
- [x] `greenkeeper version`.
- [x] PID file lifecycle.
- [x] sessions.json persistence.

### 19.2 Phase 2: Multi-Provider and Polish

- [x] Codex CLI provider adapter.
- [x] Generic shell provider adapter.
- [x] Per-repo configuration via `[repos.X]` sections.
- [x] Per-repo concurrency limits.
- [x] Naming convention config and prompt injection.
- [x] `greenkeeper config show` / `config edit` / `config set`.
- [x] `--json` output on all applicable commands.
- [x] Log rotation.
- [x] Human review comment triage in prompts.
- [x] `--dry-run` on `clean`.
- [x] Multi-repo registry.
- [x] Auto-watch discovery.
- [x] Watch by PR URL and `owner/repo#N` shorthand.
- [x] Retry awareness: attempt count, configurable max retries, paused state.
- [x] PR health snapshot and failing check names injected into agent prompts.
- [x] `daemon stop` is idempotent (exit 0 when already stopped).
- [x] `greenkeeper doctor` prerequisite and config validation command.
- [x] `greenkeeper stats` local session metrics from daemon logs.
- [x] Configurable notifications (desktop and webhook) on session completion.

### 19.3 Phase 3: Distribution

- [x] Homebrew formula (published to `RussellBloxwich/homebrew-tap`).
- [x] Goreleaser config for cross-platform builds (darwin/linux × amd64/arm64).
- [ ] Man page generation.
- [x] Shell completions (bash, zsh, fish).
- [x] CI/CD workflows (GitHub Actions).

### 19.4 Future Extensions (Not Required)

- Webhook-based event triggers instead of polling.
- Direct GitHub API support (bypass `gh` CLI).
- Team-wide shared config.
- Persistent session history database.
- Per-failure-type prompt customization (different instructions for CI vs. reviews vs. conflicts).
- Structured log viewer (`logs --pretty` with colorized, formatted output).
- `config show` showing effective merged config (shows raw file today).
- `config set` for arbitrary dotted keys (fixed allowlist today).
- Graceful shutdown SIGKILL after SIGTERM timeout (only SIGTERM today).

____
