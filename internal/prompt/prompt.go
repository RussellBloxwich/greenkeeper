package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

const DefaultPrompt = `You are an autonomous code-fixing agent. Your job is to get this pull request into a mergeable, CI-passing state with no unresolved review comments.

## Steps

1. **Merge conflicts**: If the branch has conflicts with the base branch, rebase it:
   git fetch origin
   git rebase origin/<base_branch>
   git push --force-with-lease

2. **CI failures**: Investigate failing checks using gh and fix the code:
   gh pr checks <pr_number> --repo <owner>/<repo>
   Review the failing logs, identify the root cause, and apply fixes.
   Commit and push your changes.

3. **Bot review comments**: Fix all unresolved bot review comments.
   Read each comment carefully, apply the requested changes, and commit.

4. **Human review comments**: Triage each unresolved human review comment.
   For each comment, evaluate whether it is:
   - A genuine bug or correctness issue -- fix it.
   - A trivial improvement that is clearly correct -- fix it.
   - A style nit, subjective preference, or false positive -- resolve the thread
     with a brief one-line reply explaining why you are skipping it.

   To resolve a thread you decide not to fix, use:
   gh api graphql -f query='mutation { resolveReviewThread(input: {threadId: "<THREAD_ID>"}) { thread { isResolved } } }'

## Tools

- Use git for all version control operations.
- Use gh for GitHub interactions (PR metadata, CI status, review threads).
- Run any build/test commands described in the repo to verify your fixes locally before pushing.

## Rules

- Use --force-with-lease for post-rebase pushes. Never use --force.
- Never amend commits. Always create new commits.
- Make minimal, focused changes. Do not fix unrelated warnings or issues.
- If a fix is too large or risky, log the issue and exit.
- Follow existing project conventions (code style, linting config, import patterns).
- Verify your fixes locally before pushing (run the project's build/test commands).
- Use git push --no-verify for fix pushes (local verification is already done).
- Write clear commit messages describing what was fixed and why.
- If you cannot fix an issue, leave a comment explaining why.
`

// BuildParams holds all inputs needed to assemble a prompt for a fix session.
type BuildParams struct {
	RepoName            string
	RepoOwner           string
	Repo                string
	PRNumber            int
	PRTitle             string
	HeadBranch          string
	BaseBranch          string
	Health              *model.PRHealthSnapshot
	Naming              *model.NamingConfig
	Reviews             []model.ReviewThread
	AttemptNum          int
	WorktreePath        string
	InstructionsContent string
}

// Build assembles the full prompt from components.
func Build(params BuildParams) string {
	var b strings.Builder

	// 1. System preamble
	fmt.Fprintf(&b, "# Greenkeeper Fix Agent\n\n")
	fmt.Fprintf(&b, "You are an autonomous agent fixing PR #%d in %s/%s.\n\n", params.PRNumber, params.RepoOwner, params.Repo)

	// 2. Instructions file content
	if params.InstructionsContent != "" {
		fmt.Fprintf(&b, "## Instructions\n\n%s\n\n", params.InstructionsContent)
	}

	// 3. PR context
	fmt.Fprintf(&b, "## PR Context\n\n")
	fmt.Fprintf(&b, "- **Number**: %d\n", params.PRNumber)
	fmt.Fprintf(&b, "- **Title**: %s\n", params.PRTitle)
	fmt.Fprintf(&b, "- **Repository**: %s/%s\n", params.RepoOwner, params.Repo)
	fmt.Fprintf(&b, "- **Head branch**: %s\n", params.HeadBranch)
	fmt.Fprintf(&b, "- **Base branch**: %s\n", params.BaseBranch)
	b.WriteString("\n")

	// 4. Current health status
	if params.Health != nil {
		h := params.Health
		b.WriteString("## Current Health\n\n")
		fmt.Fprintf(&b, "- **Merge state**: %s\n", h.Mergeable)
		fmt.Fprintf(&b, "- **CI**: %d/%d passing", h.CITotal-h.CIFailures-h.CIPending, h.CITotal)
		if h.CIFailures > 0 {
			fmt.Fprintf(&b, ", %d failing", h.CIFailures)
		}
		if h.CIPending > 0 {
			fmt.Fprintf(&b, ", %d pending", h.CIPending)
		}
		b.WriteString("\n")
		if len(h.FailingChecks) > 0 {
			b.WriteString("- **Failing checks**:")
			for _, name := range h.FailingChecks {
				fmt.Fprintf(&b, " `%s`", name)
			}
			b.WriteString("\n")
		}
		if h.BotCommentCount > 0 {
			fmt.Fprintf(&b, "- **Unresolved bot comments**: %d\n", h.BotCommentCount)
		}
		if h.HumanCommentCount > 0 {
			fmt.Fprintf(&b, "- **Unresolved human comments**: %d\n", h.HumanCommentCount)
		}
		b.WriteString("\n")
	}

	if params.Naming.HasContent() {
		b.WriteString("## Naming Conventions\n\n")
		if params.Naming.CommitStyle != "" {
			fmt.Fprintf(&b, "When writing commit messages: %s\n", params.Naming.CommitStyle)
		}
		if params.Naming.BranchStyle != "" {
			fmt.Fprintf(&b, "When naming branches: %s\n", params.Naming.BranchStyle)
		}
		if params.Naming.PRDescriptionStyle != "" {
			fmt.Fprintf(&b, "When writing PR descriptions: %s\n", params.Naming.PRDescriptionStyle)
		}
		if params.Naming.Voice != "" {
			fmt.Fprintf(&b, "General tone: %s\n", params.Naming.Voice)
		}
		b.WriteString("\n")
	}

	// 6. Review comment context -- split by bot vs human
	if len(params.Reviews) > 0 {
		var botThreads, humanThreads []model.ReviewThread
		for _, t := range params.Reviews {
			if t.IsBot {
				botThreads = append(botThreads, t)
			} else {
				humanThreads = append(humanThreads, t)
			}
		}

		if len(botThreads) > 0 {
			b.WriteString("## Bot Review Comments\n\n")
			b.WriteString("Fix all of the following unresolved bot review threads:\n\n")
			writeThreads(&b, botThreads, false)
		}

		if len(humanThreads) > 0 {
			b.WriteString("## Human Review Comments\n\n")
			b.WriteString("Triage each of the following unresolved human review threads.\n")
			b.WriteString("Fix genuine bugs and clearly correct improvements. ")
			b.WriteString("For style nits, subjective preferences, or false positives, resolve the thread with a brief reply explaining why.\n\n")
			writeThreads(&b, humanThreads, true)
		}
	}

	// 7. Session metadata
	b.WriteString("## Session\n\n")
	if params.AttemptNum > 0 {
		fmt.Fprintf(&b, "- **Attempt**: %d (retry)\n", params.AttemptNum)
	}
	fmt.Fprintf(&b, "- **Worktree**: %s\n", params.WorktreePath)

	return b.String()
}

func writeThreads(b *strings.Builder, threads []model.ReviewThread, includeID bool) {
	for i, thread := range threads {
		fmt.Fprintf(b, "### Thread %d", i+1)
		if includeID && thread.ID != "" {
			fmt.Fprintf(b, " (thread ID: `%s`)", thread.ID)
		}
		b.WriteString("\n\n")
		for _, comment := range thread.Comments {
			if comment.Path != "" {
				fmt.Fprintf(b, "**%s** on `%s`", comment.Author, comment.Path)
				if comment.Line > 0 {
					fmt.Fprintf(b, " (line %d)", comment.Line)
				}
				b.WriteString(":\n")
			} else {
				fmt.Fprintf(b, "**%s**:\n", comment.Author)
			}
			fmt.Fprintf(b, "> %s\n\n", comment.Body)
		}
	}
}

// ResolveInstructionsForProvider finds the instructions file content with
// provider-specific fallback paths inserted between the explicit agent_instructions
// and the default instructions file (e.g., .claude/agents/greenkeeper.md for Claude).
//
// Resolution order:
//  1. <repoRoot>/<agentInstructions> (from repo config)
//  2. providerPaths (e.g., .claude/agents/greenkeeper.md)
//  3. <repoRoot>/<defaultInstructionsFile> (provider's default)
//  4. <dataDir>/agents/<defaultInstructionsFile> (global)
//  5. Built-in default prompt (embedded in binary)
func ResolveInstructionsForProvider(repoRoot, agentInstructions, defaultInstructionsFile, dataDir string, providerPaths []string) string {
	if agentInstructions != "" {
		if content, err := os.ReadFile(filepath.Join(repoRoot, agentInstructions)); err == nil {
			return string(content)
		}
	}

	for _, p := range providerPaths {
		if content, err := os.ReadFile(filepath.Join(repoRoot, p)); err == nil {
			return string(content)
		}
	}

	if defaultInstructionsFile != "" {
		if content, err := os.ReadFile(filepath.Join(repoRoot, defaultInstructionsFile)); err == nil {
			return string(content)
		}
	}

	if defaultInstructionsFile != "" && dataDir != "" {
		if content, err := os.ReadFile(filepath.Join(dataDir, "agents", defaultInstructionsFile)); err == nil {
			return string(content)
		}
	}

	return DefaultPrompt
}

// ResolveInstructions finds the instructions file content following the fallback chain:
//  1. <repoRoot>/<agentInstructions> (from repo config)
//  2. <repoRoot>/<defaultInstructionsFile> (provider's default)
//  3. <dataDir>/agents/<defaultInstructionsFile> (global)
//  4. Built-in default prompt (embedded in binary)
func ResolveInstructions(repoRoot, agentInstructions, defaultInstructionsFile, dataDir string) string {
	// 1. Explicit agent_instructions from repo config
	if agentInstructions != "" {
		if content, err := os.ReadFile(filepath.Join(repoRoot, agentInstructions)); err == nil {
			return string(content)
		}
	}

	// 2. Provider's default instructions file in the repo root
	if defaultInstructionsFile != "" {
		if content, err := os.ReadFile(filepath.Join(repoRoot, defaultInstructionsFile)); err == nil {
			return string(content)
		}
	}

	// 3. Provider's default instructions file in data dir
	if defaultInstructionsFile != "" && dataDir != "" {
		if content, err := os.ReadFile(filepath.Join(dataDir, "agents", defaultInstructionsFile)); err == nil {
			return string(content)
		}
	}

	// 4. Built-in default
	return DefaultPrompt
}
