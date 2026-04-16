package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

func baseParams() BuildParams {
	return BuildParams{
		RepoName:            "myrepo",
		RepoOwner:           "octocat",
		Repo:                "hello-world",
		PRNumber:            42,
		PRTitle:             "Fix the widget",
		HeadBranch:          "fix/widget",
		BaseBranch:          "main",
		WorktreePath:        "/tmp/worktrees/hello-world-42",
		InstructionsContent: "Run task pre-push before committing.",
	}
}

func TestBuild_IncludesPreamble(t *testing.T) {
	result := Build(baseParams())
	if !strings.Contains(result, "PR #42") {
		t.Error("expected preamble to contain PR number")
	}
	if !strings.Contains(result, "octocat/hello-world") {
		t.Error("expected preamble to contain repo owner/name")
	}
}

func TestBuild_IncludesInstructions(t *testing.T) {
	result := Build(baseParams())
	if !strings.Contains(result, "Run task pre-push before committing.") {
		t.Error("expected prompt to contain instructions content")
	}
	if !strings.Contains(result, "## Instructions") {
		t.Error("expected prompt to contain Instructions heading")
	}
}

func TestBuild_IncludesPRContext(t *testing.T) {
	result := Build(baseParams())
	if !strings.Contains(result, "**Number**: 42") {
		t.Error("expected PR number in context")
	}
	if !strings.Contains(result, "**Title**: Fix the widget") {
		t.Error("expected PR title in context")
	}
	if !strings.Contains(result, "**Head branch**: fix/widget") {
		t.Error("expected head branch in context")
	}
	if !strings.Contains(result, "**Base branch**: main") {
		t.Error("expected base branch in context")
	}
	if !strings.Contains(result, "**Repository**: octocat/hello-world") {
		t.Error("expected repository in context")
	}
}

func TestBuild_IncludesNamingConventions(t *testing.T) {
	p := baseParams()
	p.Naming = &model.NamingConfig{
		CommitStyle:        "conventional commits",
		PRDescriptionStyle: "bullet points",
		Voice:              "concise and professional",
	}

	result := Build(p)
	if !strings.Contains(result, "## Naming Conventions") {
		t.Error("expected naming conventions heading")
	}
	if !strings.Contains(result, "When writing commit messages: conventional commits") {
		t.Error("expected commit style")
	}
	if !strings.Contains(result, "When writing PR descriptions: bullet points") {
		t.Error("expected PR description style")
	}
	if !strings.Contains(result, "General tone: concise and professional") {
		t.Error("expected voice")
	}
}

func TestBuild_OmitsNamingWhenEmpty(t *testing.T) {
	p := baseParams()
	p.Naming = nil
	result := Build(p)
	if strings.Contains(result, "## Naming Conventions") {
		t.Error("expected no naming conventions section when nil")
	}

	p.Naming = &model.NamingConfig{}
	result = Build(p)
	if strings.Contains(result, "## Naming Conventions") {
		t.Error("expected no naming conventions section when all fields empty")
	}
}

func TestBuild_IncludesReviewComments(t *testing.T) {
	p := baseParams()
	p.Reviews = []model.ReviewThread{
		{
			IsBot: true,
			Comments: []model.ReviewComment{
				{
					Author: "cursor[bot]",
					Body:   "This variable is unused",
					Path:   "src/main.go",
					Line:   15,
				},
			},
		},
		{
			IsBot: false,
			ID:    "PRRT_abc123",
			Comments: []model.ReviewComment{
				{
					Author: "reviewer2",
					Body:   "Missing error handling",
					Path:   "src/handler.go",
					Line:   0,
				},
			},
		},
	}

	result := Build(p)

	if !strings.Contains(result, "## Bot Review Comments") {
		t.Error("expected bot review comments heading")
	}
	if !strings.Contains(result, "Fix all of the following") {
		t.Error("expected bot fix-all instruction")
	}
	if !strings.Contains(result, "cursor[bot]") {
		t.Error("expected bot author")
	}
	if !strings.Contains(result, "This variable is unused") {
		t.Error("expected bot comment body")
	}
	if !strings.Contains(result, "`src/main.go`") {
		t.Error("expected file path")
	}
	if !strings.Contains(result, "(line 15)") {
		t.Error("expected line number")
	}

	if !strings.Contains(result, "## Human Review Comments") {
		t.Error("expected human review comments heading")
	}
	if !strings.Contains(result, "Triage each") {
		t.Error("expected human triage instruction")
	}
	if !strings.Contains(result, "reviewer2") {
		t.Error("expected human reviewer author")
	}
	if !strings.Contains(result, "Missing error handling") {
		t.Error("expected human comment body")
	}
	if !strings.Contains(result, "PRRT_abc123") {
		t.Error("expected thread ID in human review section")
	}
}

func TestBuild_BotOnlyReviews(t *testing.T) {
	p := baseParams()
	p.Reviews = []model.ReviewThread{
		{
			IsBot: true,
			Comments: []model.ReviewComment{
				{Author: "bot[bot]", Body: "lint issue", Path: "a.go", Line: 1},
			},
		},
	}

	result := Build(p)
	if !strings.Contains(result, "## Bot Review Comments") {
		t.Error("expected bot review comments heading")
	}
	if strings.Contains(result, "## Human Review Comments") {
		t.Error("expected no human section when only bot threads")
	}
}

func TestBuild_HumanOnlyReviews(t *testing.T) {
	p := baseParams()
	p.Reviews = []model.ReviewThread{
		{
			IsBot: false,
			ID:    "PRRT_xyz",
			Comments: []model.ReviewComment{
				{Author: "alice", Body: "consider renaming this", Path: "b.go", Line: 5},
			},
		},
	}

	result := Build(p)
	if strings.Contains(result, "## Bot Review Comments") {
		t.Error("expected no bot section when only human threads")
	}
	if !strings.Contains(result, "## Human Review Comments") {
		t.Error("expected human review comments heading")
	}
	if !strings.Contains(result, "PRRT_xyz") {
		t.Error("expected thread ID for human thread")
	}
}

func TestBuild_IncludesAttemptNumber(t *testing.T) {
	p := baseParams()
	p.AttemptNum = 3
	result := Build(p)
	if !strings.Contains(result, "**Attempt**: 3") {
		t.Error("expected attempt number")
	}
	if !strings.Contains(result, "(retry)") {
		t.Error("expected retry indicator")
	}
}

func TestBuild_OmitsAttemptWhenZero(t *testing.T) {
	p := baseParams()
	p.AttemptNum = 0
	result := Build(p)
	if strings.Contains(result, "**Attempt**") {
		t.Error("expected no attempt line for first attempt")
	}
}

func TestBuild_IncludesHealthSnapshot(t *testing.T) {
	p := baseParams()
	p.Health = &model.PRHealthSnapshot{
		Mergeable:         model.Conflicting,
		CITotal:           5,
		CIFailures:        2,
		CIPending:         1,
		FailingChecks:     []string{"unit-tests", "lint"},
		BotCommentCount:   3,
		HumanCommentCount: 1,
	}
	result := Build(p)

	if !strings.Contains(result, "## Current Health") {
		t.Error("expected Current Health heading")
	}
	if !strings.Contains(result, "conflicting") {
		t.Error("expected merge state in health section")
	}
	if !strings.Contains(result, "unit-tests") || !strings.Contains(result, "lint") {
		t.Error("expected failing check names")
	}
}

func TestBuild_OmitsHealthWhenNil(t *testing.T) {
	result := Build(baseParams())
	if strings.Contains(result, "## Current Health") {
		t.Error("expected no Current Health section when Health is nil")
	}
}

func TestBuild_IncludesWorktreePath(t *testing.T) {
	result := Build(baseParams())
	if !strings.Contains(result, "**Worktree**: /tmp/worktrees/hello-world-42") {
		t.Error("expected worktree path in output")
	}
}

func TestResolveInstructions_AgentInstructionsFile(t *testing.T) {
	dir := t.TempDir()
	content := "custom agent instructions"
	if err := os.WriteFile(filepath.Join(dir, "agent.md"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ResolveInstructions(dir, "agent.md", "default.md", "/nonexistent")
	if result != content {
		t.Errorf("expected %q, got %q", content, result)
	}
}

func TestResolveInstructions_DefaultInRepoRoot(t *testing.T) {
	dir := t.TempDir()
	content := "repo-root default instructions"
	if err := os.WriteFile(filepath.Join(dir, "AGENT.md"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ResolveInstructions(dir, "", "AGENT.md", "/nonexistent")
	if result != content {
		t.Errorf("expected %q, got %q", content, result)
	}
}

func TestResolveInstructions_DefaultInDataDir(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "agents"), 0755); err != nil {
		t.Fatal(err)
	}
	content := "data-dir default instructions"
	if err := os.WriteFile(filepath.Join(dataDir, "agents", "AGENT.md"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	result := ResolveInstructions("/nonexistent/repo", "", "AGENT.md", dataDir)
	if result != content {
		t.Errorf("expected %q, got %q", content, result)
	}
}

func TestResolveInstructions_FallbackOrder(t *testing.T) {
	repoDir := t.TempDir()
	dataDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(repoDir, "custom.md"), []byte("level1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "AGENT.md"), []byte("level2"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "agents"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "agents", "AGENT.md"), []byte("level3"), 0644); err != nil {
		t.Fatal(err)
	}

	// Level 1 wins when present
	result := ResolveInstructions(repoDir, "custom.md", "AGENT.md", dataDir)
	if result != "level1" {
		t.Errorf("expected level1, got %q", result)
	}

	// Level 2 wins when level 1 missing
	result = ResolveInstructions(repoDir, "missing.md", "AGENT.md", dataDir)
	if result != "level2" {
		t.Errorf("expected level2, got %q", result)
	}

	// Level 3 wins when level 1 and 2 missing
	result = ResolveInstructions("/nonexistent", "", "AGENT.md", dataDir)
	if result != "level3" {
		t.Errorf("expected level3, got %q", result)
	}
}

func TestResolveInstructions_BuiltInDefault(t *testing.T) {
	result := ResolveInstructions("/nonexistent", "", "", "")
	if result != DefaultPrompt {
		t.Error("expected built-in default prompt when no files found")
	}
}

func TestDefaultPrompt_MentionsGitAndGh(t *testing.T) {
	if !strings.Contains(DefaultPrompt, "git") {
		t.Error("built-in default prompt should mention git")
	}
	if !strings.Contains(DefaultPrompt, "gh") {
		t.Error("built-in default prompt should mention gh")
	}
}

func TestResolveInstructionsForProvider_FollowsProviderPaths(t *testing.T) {
	repoDir := t.TempDir()
	dataDir := t.TempDir()

	// Create provider-specific instructions (e.g., .claude/agents/greenkeeper.md)
	providerDir := filepath.Join(repoDir, ".claude", "agents")
	if err := os.MkdirAll(providerDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(providerDir, "greenkeeper.md"), []byte("claude-specific instructions"), 0644); err != nil {
		t.Fatal(err)
	}

	// Also create the default instructions file (lower priority)
	if err := os.WriteFile(filepath.Join(repoDir, "greenkeeper.md"), []byte("default instructions"), 0644); err != nil {
		t.Fatal(err)
	}

	// Provider-specific path should win over the default file
	result := ResolveInstructionsForProvider(repoDir, "", "greenkeeper.md", dataDir, []string{".claude/agents/greenkeeper.md"})
	if result != "claude-specific instructions" {
		t.Errorf("expected provider-specific instructions, got %q", result)
	}

	// Without provider paths, should fall back to the default file
	result = ResolveInstructionsForProvider(repoDir, "", "greenkeeper.md", dataDir, nil)
	if result != "default instructions" {
		t.Errorf("expected default instructions, got %q", result)
	}

	// agentInstructions takes priority over provider-specific paths
	if err := os.WriteFile(filepath.Join(repoDir, "custom.md"), []byte("custom agent"), 0644); err != nil {
		t.Fatal(err)
	}
	result = ResolveInstructionsForProvider(repoDir, "custom.md", "greenkeeper.md", dataDir, []string{".claude/agents/greenkeeper.md"})
	if result != "custom agent" {
		t.Errorf("expected custom agent instructions, got %q", result)
	}

	// When nothing exists, falls back to built-in default
	result = ResolveInstructionsForProvider("/nonexistent", "", "", "", nil)
	if result != DefaultPrompt {
		t.Error("expected built-in default when no files found")
	}
}
