package provider

import (
	"os/exec"
	"strconv"
	"testing"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

func extractCmd(t *testing.T, p Provider, params model.LaunchParams) *exec.Cmd {
	t.Helper()
	b, ok := p.(cmdBuilder)
	if !ok {
		t.Fatalf("provider %q does not implement cmdBuilder", p.Name())
	}
	return b.buildCmd(params)
}

var testParams = model.LaunchParams{
	WorktreePath: "/tmp/worktrees/myrepo-42",
	Prompt:       "Fix the failing CI checks",
	PRNumber:     42,
	RepoName:     "myorg/myrepo",
	Env:          map[string]string{"EXTRA_VAR": "value"},
	LogPath:      "/tmp/logs/session.log",
}

// --- NewFromConfig ---

func TestNewFromConfig_Claude(t *testing.T) {
	p := NewFromConfig(model.ProviderConfig{Name: "claude", Command: "claude"})
	if _, ok := p.(*templateProvider); !ok {
		t.Fatalf("expected *templateProvider, got %T", p)
	}
}

func TestNewFromConfig_Codex(t *testing.T) {
	p := NewFromConfig(model.ProviderConfig{Name: "codex", Command: "codex"})
	if _, ok := p.(*templateProvider); !ok {
		t.Fatalf("expected *templateProvider, got %T", p)
	}
}

func TestNewFromConfig_Custom(t *testing.T) {
	p := NewFromConfig(model.ProviderConfig{Name: "my-agent", Command: "my-agent"})
	if _, ok := p.(*templateProvider); !ok {
		t.Fatalf("expected *templateProvider, got %T", p)
	}
}

// --- Provider.Name() ---

func TestProviderName(t *testing.T) {
	tests := []struct {
		cfgName  string
		wantName string
	}{
		{"claude", "claude"},
		{"codex", "codex"},
		{"my-agent", "my-agent"},
	}
	for _, tt := range tests {
		p := NewFromConfig(model.ProviderConfig{Name: tt.cfgName})
		if got := p.Name(); got != tt.wantName {
			t.Errorf("NewFromConfig(%q).Name() = %q, want %q", tt.cfgName, got, tt.wantName)
		}
	}
}

// --- Claude command construction ---

func TestClaudeBuildCmd(t *testing.T) {
	p := NewFromConfig(model.ProviderConfig{
		Name:         "claude",
		Command:      "claude",
		ArgsTemplate: "-p {{prompt}} --allowedTools 'Bash,Read,Write,Edit'",
	})
	cmd := extractCmd(t, p, testParams)

	if cmd.Path == "" && len(cmd.Args) == 0 {
		t.Fatal("cmd is empty")
	}

	wantArgs := []string{"claude", "-p", testParams.Prompt, "--allowedTools", "Bash,Read,Write,Edit"}
	if len(cmd.Args) != len(wantArgs) {
		t.Fatalf("args length = %d, want %d; got %v", len(cmd.Args), len(wantArgs), cmd.Args)
	}
	for i, want := range wantArgs {
		if cmd.Args[i] != want {
			t.Errorf("arg[%d] = %q, want %q", i, cmd.Args[i], want)
		}
	}

	if cmd.Dir != testParams.WorktreePath {
		t.Errorf("Dir = %q, want %q", cmd.Dir, testParams.WorktreePath)
	}

	assertEnvContains(t, cmd.Env, "GREENKEEPER_PR", "42")
	assertEnvContains(t, cmd.Env, "GREENKEEPER_REPO", testParams.RepoName)
	assertEnvContains(t, cmd.Env, "EXTRA_VAR", "value")
}

// --- Codex command construction ---

func TestCodexBuildCmd(t *testing.T) {
	p := NewFromConfig(model.ProviderConfig{
		Name:         "codex",
		Command:      "codex",
		ArgsTemplate: "--quiet --auto-edit {{prompt}}",
	})
	cmd := extractCmd(t, p, testParams)

	wantArgs := []string{"codex", "--quiet", "--auto-edit", testParams.Prompt}
	if len(cmd.Args) != len(wantArgs) {
		t.Fatalf("args length = %d, want %d; got %v", len(cmd.Args), len(wantArgs), cmd.Args)
	}
	for i, want := range wantArgs {
		if cmd.Args[i] != want {
			t.Errorf("arg[%d] = %q, want %q", i, cmd.Args[i], want)
		}
	}

	if cmd.Dir != testParams.WorktreePath {
		t.Errorf("Dir = %q, want %q", cmd.Dir, testParams.WorktreePath)
	}

	assertEnvContains(t, cmd.Env, "GREENKEEPER_PR", "42")
	assertEnvContains(t, cmd.Env, "GREENKEEPER_REPO", testParams.RepoName)
}

// --- Generic provider template substitution ---

func TestGenericBuildCmd_TemplateSubstitution(t *testing.T) {
	cfg := model.ProviderConfig{
		Name:             "my-agent",
		Command:          "my-agent",
		ArgsTemplate:     "--prompt '{{prompt}}' --dir {{worktree}} --pr {{pr_number}} --instructions {{instructions_file}} --repo {{repo_name}}",
		InstructionsFile: "/etc/greenkeeper/instructions.md",
	}
	p := NewFromConfig(cfg)
	cmd := extractCmd(t, p, testParams)

	// Generic provider wraps via sh -c
	if cmd.Args[0] != "sh" || cmd.Args[1] != "-c" {
		t.Fatalf("expected sh -c invocation, got %v", cmd.Args[:2])
	}

	shellCmd := cmd.Args[2]
	expectations := []struct {
		placeholder string
		value       string
	}{
		{"{{prompt}}", testParams.Prompt},
		{"{{worktree}}", testParams.WorktreePath},
		{"{{pr_number}}", strconv.Itoa(testParams.PRNumber)},
		{"{{instructions_file}}", cfg.InstructionsFile},
		{"{{repo_name}}", testParams.RepoName},
	}
	for _, e := range expectations {
		if !containsStr(shellCmd, e.value) {
			t.Errorf("shell command missing substitution for %s: expected %q in %q", e.placeholder, e.value, shellCmd)
		}
		if containsStr(shellCmd, e.placeholder) {
			t.Errorf("shell command still contains unsubstituted %s in %q", e.placeholder, shellCmd)
		}
	}

	if cmd.Dir != testParams.WorktreePath {
		t.Errorf("Dir = %q, want %q", cmd.Dir, testParams.WorktreePath)
	}
}

func TestGenericBuildCmd_AllVariables(t *testing.T) {
	cfg := model.ProviderConfig{
		Name:             "test-agent",
		Command:          "run",
		ArgsTemplate:     "{{prompt}} {{worktree}} {{pr_number}} {{instructions_file}} {{repo_name}}",
		InstructionsFile: "agent.md",
	}
	p := NewFromConfig(cfg)
	cmd := extractCmd(t, p, testParams)

	shellCmd := cmd.Args[2]
	want := "run " + testParams.Prompt + " " + testParams.WorktreePath + " 42 agent.md " + testParams.RepoName
	if shellCmd != want {
		t.Errorf("shell command = %q, want %q", shellCmd, want)
	}
}

// --- ResolveProvider precedence ---

func TestResolveProvider_PerRepoPrecedence(t *testing.T) {
	providers := map[string]model.ProviderConfig{
		"claude":   {Name: "claude", Command: "claude"},
		"codex":    {Name: "codex", Command: "codex"},
		"my-agent": {Name: "my-agent", Command: "my-agent"},
	}

	p, err := ResolveProvider(providers, "my-agent", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name() != "my-agent" {
		t.Errorf("expected my-agent provider for per-repo, got %q", p.Name())
	}
	if _, ok := p.(*templateProvider); !ok {
		t.Errorf("expected *templateProvider, got %T", p)
	}
}

func TestResolveProvider_DefaultFallback(t *testing.T) {
	providers := map[string]model.ProviderConfig{
		"claude": {Name: "claude", Command: "claude"},
		"codex":  {Name: "codex", Command: "codex"},
	}

	p, err := ResolveProvider(providers, "", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name() != "codex" {
		t.Errorf("expected codex, got %q", p.Name())
	}
}

func TestResolveProvider_NoProviderAvailable(t *testing.T) {
	if len(DetectAvailable()) > 0 {
		t.Skip("skipping: a known provider CLI is available on PATH")
	}
	_, err := ResolveProvider(map[string]model.ProviderConfig{}, "nonexistent", "also-nonexistent")
	if err == nil {
		t.Fatal("expected error when no provider available")
	}
}

// --- IsAvailable ---

func TestIsAvailable_Exists(t *testing.T) {
	if !IsAvailable("go") {
		t.Error("expected 'go' to be available on PATH")
	}
}

func TestIsAvailable_NotExists(t *testing.T) {
	if IsAvailable("greenkeeper-nonexistent-binary-xyz") {
		t.Error("expected nonexistent binary to not be available")
	}
}

// --- expandTemplate ---

func TestExpandTemplate_AllPlaceholders(t *testing.T) {
	tmpl := "{{prompt}} | {{worktree}} | {{pr_number}} | {{instructions_file}} | {{repo_name}}"
	params := model.LaunchParams{
		Prompt:       "fix it",
		WorktreePath: "/work",
		PRNumber:     7,
		RepoName:     "org/repo",
	}
	got := expandTemplate(tmpl, params, "inst.md")
	want := "fix it | /work | 7 | inst.md | org/repo"
	if got != want {
		t.Errorf("expandTemplate = %q, want %q", got, want)
	}
}

func TestExpandTemplate_NoPlaceholders(t *testing.T) {
	tmpl := "no placeholders here"
	got := expandTemplate(tmpl, model.LaunchParams{}, "")
	if got != tmpl {
		t.Errorf("expandTemplate = %q, want %q", got, tmpl)
	}
}

func TestExpandTemplate_RepeatedPlaceholders(t *testing.T) {
	tmpl := "{{prompt}} and {{prompt}}"
	params := model.LaunchParams{Prompt: "hello"}
	got := expandTemplate(tmpl, params, "")
	want := "hello and hello"
	if got != want {
		t.Errorf("expandTemplate = %q, want %q", got, want)
	}
}

// --- buildEnv ---

func TestBuildEnv_ContainsRequiredVars(t *testing.T) {
	env := buildEnv(testParams)
	assertEnvContains(t, env, "GREENKEEPER_PR", "42")
	assertEnvContains(t, env, "GREENKEEPER_REPO", "myorg/myrepo")
	assertEnvContains(t, env, "EXTRA_VAR", "value")
}

func TestProviderCommandOnPATHValidation(t *testing.T) {
	// Missing command should be detected as unavailable
	if IsAvailable("greenkeeper-nonexistent-provider-xyz-99999") {
		t.Fatal("expected missing command to be detected as unavailable")
	}

	// DetectAvailable should only return commands that are actually on PATH
	available := DetectAvailable()
	for _, name := range available {
		if !IsAvailable(name) {
			t.Errorf("DetectAvailable returned %q but IsAvailable reports it as missing", name)
		}
	}

	// ResolveProvider with a configured but missing provider should still
	// succeed if the config entry exists (PATH check happens at launch, not resolve)
	providers := map[string]model.ProviderConfig{
		"missing-cmd": {Name: "missing-cmd", Command: "greenkeeper-nonexistent-xyz-99999"},
	}
	p, err := ResolveProvider(providers, "missing-cmd", "")
	if err != nil {
		t.Fatalf("ResolveProvider should succeed for configured provider even if not on PATH: %v", err)
	}
	if p.Name() != "missing-cmd" {
		t.Errorf("expected missing-cmd provider, got %q", p.Name())
	}
}

// --- Helpers ---

func assertEnvContains(t *testing.T, env []string, key, value string) {
	t.Helper()
	needle := key + "=" + value
	for _, e := range env {
		if e == needle {
			return
		}
	}
	t.Errorf("env missing %s=%s", key, value)
}

func containsStr(s, substr string) bool {
	return len(substr) > 0 && len(s) >= len(substr) && (s == substr || len(s) > 0 && stringContains(s, substr))
}

func stringContains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
