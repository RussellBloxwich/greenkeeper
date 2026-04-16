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
		_ = h.logFile.Close()
		h.logFile = nil
	}
	if h.promptFile != "" {
		_ = os.Remove(h.promptFile)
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

// --- Template-based provider (handles claude, codex, and custom) ---

type templateProvider struct {
	cfg model.ProviderConfig
}

func (p *templateProvider) Name() string {
	if p.cfg.Name != "" {
		return p.cfg.Name
	}
	return p.cfg.Command
}

const promptSentinel = "\x00__GK_PROMPT__\x00"

func (p *templateProvider) buildCmd(params model.LaunchParams) *exec.Cmd {
	command := p.cfg.Command
	if command == "" {
		command = p.cfg.Name
	}

	isBuiltIn := p.cfg.Name == "claude" || p.cfg.Name == "codex"
	if isBuiltIn {
		// For built-in providers: expand the template with a sentinel for
		// {{prompt}}, split on whitespace, then swap the sentinel for the
		// real prompt so it stays as one argument.
		safe := params
		safe.Prompt = promptSentinel
		expanded := expandTemplate(p.cfg.ArgsTemplate, safe, p.cfg.InstructionsFile)
		args := splitArgs(expanded)
		for i, a := range args {
			if a == promptSentinel {
				args[i] = params.Prompt
			}
		}
		cmd := exec.Command(command, args...)
		cmd.Dir = params.WorktreePath
		cmd.Env = buildEnv(params)
		return cmd
	}

	// Custom providers run via sh -c so users can use pipes and redirects.
	expanded := expandTemplate(p.cfg.ArgsTemplate, params, p.cfg.InstructionsFile)
	shellCmd := command + " " + expanded
	cmd := exec.Command("sh", "-c", shellCmd)
	cmd.Dir = params.WorktreePath
	cmd.Env = buildEnv(params)
	cmd.Env = append(cmd.Env, "GREENKEEPER_PROMPT="+params.Prompt)
	return cmd
}

func (p *templateProvider) Launch(params model.LaunchParams) (ProcessHandle, error) {
	isBuiltIn := p.cfg.Name == "claude" || p.cfg.Name == "codex"

	var promptFile string
	if !isBuiltIn {
		var err error
		promptFile, err = writePromptFile(params.Prompt)
		if err != nil {
			return nil, fmt.Errorf("writing prompt file: %w", err)
		}
		params.PromptFile = promptFile
	}

	cmd := p.buildCmd(params)
	logFile, err := redirectOutput(cmd, params.LogPath)
	if err != nil {
		if promptFile != "" {
			_ = os.Remove(promptFile)
		}
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		if promptFile != "" {
			_ = os.Remove(promptFile)
		}
		return nil, fmt.Errorf("start %s: %w", p.Name(), err)
	}
	return &osProcessHandle{cmd: cmd, logFile: logFile, promptFile: promptFile}, nil
}

// splitArgs does a simple shell-style split on spaces, respecting single and
// double quotes. Good enough for the arg templates we define.
func splitArgs(s string) []string {
	var args []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	for _, r := range s {
		switch {
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case r == ' ' && !inSingle && !inDouble:
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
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
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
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

// NewFromConfig creates a Provider from a ProviderConfig. All provider kinds
// (claude, codex, custom) use the same template-based implementation; built-in
// providers simply have sensible default ArgsTemplate values.
func NewFromConfig(cfg model.ProviderConfig) Provider {
	if cfg.Name == "" {
		cfg.Name = cfg.Command
	}
	return &templateProvider{cfg: cfg}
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
