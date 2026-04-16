# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability, please report it responsibly by opening a [GitHub security advisory](https://github.com/RussellBloxwich/greenkeeper/security/advisories/new) rather than a public issue.

Include:

- Description of the vulnerability
- Steps to reproduce
- Potential impact
- Suggested fix (if any)

You should receive a response within 7 days.

## Security Considerations

Greenkeeper runs AI agent subprocesses that have read/write access to your git worktrees and can execute shell commands. By design, it trusts the configured AI provider to operate within the scope of fixing PR issues.

Key things to be aware of:

- **Provider commands are user-configured.** The generic provider executes shell commands via `sh -c`. Only configure providers you trust.
- **Prompts include PR content.** Review comments (including those from other users) are embedded in the prompt sent to the AI agent. Malicious review comments could theoretically influence agent behavior.
- **Session logs may contain sensitive data.** AI agent stdout/stderr is written to log files under `~/.config/greenkeeper/logs/sessions/`. These may contain code, secrets, or PII depending on what the agent outputs.
- **Local only.** Greenkeeper does not phone home or send telemetry. All communication is between your machine, GitHub (via `gh`), and your AI provider CLI.
