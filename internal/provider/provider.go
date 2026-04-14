package provider

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

// ProcessHandle represents a running agent process.
type ProcessHandle interface {
	PID() int
	Wait() (exitCode int, err error)
	Kill() error
}

// Provider launches AI agent subprocesses.
type Provider interface {
	Name() string
	Launch(params model.LaunchParams) (ProcessHandle, error)
}

// cmdBuilder is implemented by providers that expose command construction for testing.
type cmdBuilder interface {
	buildCmd(params model.LaunchParams) *exec.Cmd
}

type osProcessHandle struct {
	cmd        *exec.Cmd
	logFile    *os.File
	promptFile string
}

func (h *osProcessHandle) PID() int {
	if h.cmd.Process != nil {
		return h.cmd.Process.Pid
	}
	return 0
}

func (h *osProcessHandle) Wait() (int, error) {
	err := h.cmd.Wait()
	if h.logFile != nil {
		h.logFile.Close()
		h.logFile = nil
	}
	if h.promptFile != "" {
		os.Remove(h.promptFile)
		h.promptFile = ""
	}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode(), nil
		}
		return -1, err
	}
	return 0, nil
}

func (h *osProcessHandle) Kill() error {
	if h.cmd.Process != nil {
		return h.cmd.Process.Signal(syscall.SIGTERM)
	}
	return nil
}

// --- Claude Code provider ---

type claudeProvider struct {
	cfg model.ProviderConfig
}

func (p *claudeProvider) Name() string { return "claude" }

func (p *claudeProvider) buildCmd(params model.LaunchParams) *exec.Cmd {
	args := []string{"-p", params.Prompt, "--allowedTools", "Bash,Read,Write,Edit"}
	cmd := exec.Command("claude", args...)
	cmd.Dir = params.WorktreePath
	cmd.Env = buildEnv(params)
	return cmd
}

func (p *claudeProvider) Launch(params model.LaunchParams) (ProcessHandle, error) {
	cmd := p.buildCmd(params)
	logFile, err := redirectOutput(cmd, params.LogPath)
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return nil, fmt.Errorf("start claude: %w", err)
	}
	return &osProcessHandle{cmd: cmd, logFile: logFile}, nil
}

// --- Codex CLI provider ---

type codexProvider struct {
	cfg model.ProviderConfig
}

func (p *codexProvider) Name() string { return "codex" }

func (p *codexProvider) buildCmd(params model.LaunchParams) *exec.Cmd {
	args := []string{"--quiet", "--auto-edit", params.Prompt}
	cmd := exec.Command("codex", args...)
	cmd.Dir = params.WorktreePath
	cmd.Env = buildEnv(params)
	return cmd
}

func (p *codexProvider) Launch(params model.LaunchParams) (ProcessHandle, error) {
	cmd := p.buildCmd(params)
	logFile, err := redirectOutput(cmd, params.LogPath)
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return nil, fmt.Errorf("start codex: %w", err)
	}
	return &osProcessHandle{cmd: cmd, logFile: logFile}, nil
}

// --- Generic Shell provider ---

type genericProvider struct {
	cfg model.ProviderConfig
}

func (p *genericProvider) Name() string { return "custom" }

func (p *genericProvider) buildCmd(params model.LaunchParams) *exec.Cmd {
	expanded := expandTemplate(p.cfg.ArgsTemplate, params, p.cfg.InstructionsFile)
	shellCmd := p.cfg.Command + " " + expanded
	cmd := exec.Command("sh", "-c", shellCmd)
	cmd.Dir = params.WorktreePath
	env := buildEnv(params)
	env = append(env, "GREENKEEPER_PROMPT="+params.Prompt)
	cmd.Env = env
	return cmd
}

func (p *genericProvider) Launch(params model.LaunchParams) (ProcessHandle, error) {
	promptFile, err := writePromptFile(params.Prompt)
	if err != nil {
		return nil, fmt.Errorf("writing prompt file: %w", err)
	}
	params.PromptFile = promptFile

	cmd := p.buildCmd(params)
	logFile, err := redirectOutput(cmd, params.LogPath)
	if err != nil {
		os.Remove(promptFile)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		os.Remove(promptFile)
		return nil, fmt.Errorf("start generic provider: %w", err)
	}
	return &osProcessHandle{cmd: cmd, logFile: logFile, promptFile: promptFile}, nil
}

// --- Helpers ---

func expandTemplate(tmpl string, params model.LaunchParams, instructionsFile string) string {
	r := strings.NewReplacer(
		"{{prompt}}", params.Prompt,
		"{{prompt_file}}", params.PromptFile,
		"{{worktree}}", params.WorktreePath,
		"{{pr_number}}", strconv.Itoa(params.PRNumber),
		"{{instructions_file}}", instructionsFile,
		"{{repo_name}}", params.RepoName,
	)
	return r.Replace(tmpl)
}

func buildEnv(params model.LaunchParams) []string {
	env := os.Environ()
	env = append(env, "GREENKEEPER_PR="+strconv.Itoa(params.PRNumber))
	env = append(env, "GREENKEEPER_REPO="+params.RepoName)
	for k, v := range params.Env {
		env = append(env, k+"="+v)
	}
	return env
}

func writePromptFile(prompt string) (string, error) {
	f, err := os.CreateTemp("", "greenkeeper-prompt-*.txt")
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(prompt); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	f.Close()
	return f.Name(), nil
}

func redirectOutput(cmd *exec.Cmd, logPath string) (*os.File, error) {
	if logPath == "" {
		return nil, nil
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	return logFile, nil
}

// NewFromConfig creates a Provider from a ProviderConfig.
func NewFromConfig(cfg model.ProviderConfig) Provider {
	name := cfg.Name
	if name == "" {
		name = cfg.Command
	}
	switch name {
	case "claude":
		return &claudeProvider{cfg: cfg}
	case "codex":
		return &codexProvider{cfg: cfg}
	default:
		return &genericProvider{cfg: cfg}
	}
}

// IsAvailable checks if a provider's command is on $PATH.
func IsAvailable(command string) bool {
	_, err := exec.LookPath(command)
	return err == nil
}

// DetectAvailable returns names of provider CLIs found on $PATH (checks "claude", "codex").
func DetectAvailable() []string {
	var available []string
	for _, name := range []string{"claude", "codex"} {
		if IsAvailable(name) {
			available = append(available, name)
		}
	}
	return available
}

// ResolveProvider selects the provider for a session following precedence:
// 1. Per-repo provider
// 2. Global default provider
// 3. First available on $PATH
func ResolveProvider(providers map[string]model.ProviderConfig, repoProvider, defaultProvider string) (Provider, error) {
	if repoProvider != "" {
		if cfg, ok := providers[repoProvider]; ok {
			return NewFromConfig(cfg), nil
		}
	}

	if defaultProvider != "" {
		if cfg, ok := providers[defaultProvider]; ok {
			return NewFromConfig(cfg), nil
		}
	}

	available := DetectAvailable()
	if len(available) > 0 {
		name := available[0]
		if cfg, ok := providers[name]; ok {
			return NewFromConfig(cfg), nil
		}
		return NewFromConfig(model.ProviderConfig{Name: name, Command: name}), nil
	}

	return nil, fmt.Errorf("no AI provider available: install claude or codex, or configure a custom provider")
}
