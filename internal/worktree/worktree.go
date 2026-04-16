package worktree

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CommandRunner creates an *exec.Cmd for the given program and arguments.
// Inject a custom implementation in tests to capture or stub git invocations.
type CommandRunner func(name string, args ...string) *exec.Cmd

// Manager manages per-PR git worktrees under a data directory.
type Manager struct {
	dataDir    string
	runCommand CommandRunner
}

// New returns a Manager that stores worktrees under dataDir.
func New(dataDir string) *Manager {
	return &Manager{
		dataDir:    dataDir,
		runCommand: exec.Command,
	}
}

// SetCommandRunner overrides the function used to create exec.Cmd values.
func (m *Manager) SetCommandRunner(r CommandRunner) {
	m.runCommand = r
}

func (m *Manager) worktreeRoot() string {
	return filepath.Join(m.dataDir, "worktrees")
}

// WorktreePath returns the filesystem path for a given repo and PR number.
// Layout: <dataDir>/worktrees/<repoName>/pr-<prNumber>
func (m *Manager) WorktreePath(repoName string, prNumber int) string {
	return filepath.Join(m.worktreeRoot(), repoName, fmt.Sprintf("pr-%d", prNumber))
}

// ValidatePath ensures path is strictly under the worktrees root, rejecting
// any traversal attempts.
func (m *Manager) ValidatePath(path string) error {
	root := m.worktreeRoot()
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolving worktree root: %w", err)
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
	}
	// The cleaned absolute path must be a child of the root.
	if !strings.HasPrefix(absPath, absRoot+string(filepath.Separator)) && absPath != absRoot {
		return fmt.Errorf("path %q is not under worktree root %q", absPath, absRoot)
	}
	return nil
}

// Exists returns true when the worktree directory for the given repo/PR
// already exists on disk.
func (m *Manager) Exists(repoName string, prNumber int) bool {
	info, err := os.Stat(m.WorktreePath(repoName, prNumber))
	return err == nil && info.IsDir()
}

// Create sets up (or syncs) a worktree for a PR.
//
// For a NEW worktree the sequence is:
//  1. git -C <repoPath> fetch origin <branch>
//  2. git -C <repoPath> worktree add --detach <wtPath> origin/<branch>
//  3. git -C <wtPath> checkout -B <branch> origin/<branch>
//
// For an EXISTING worktree the sequence is:
//  1. git -C <repoPath> fetch origin <branch>
//  2. git -C <wtPath> checkout <branch>
//  3. git -C <wtPath> pull --rebase origin <branch>
func (m *Manager) Create(repoName string, prNumber int, branch string, repoPath string) (string, error) {
	wtPath := m.WorktreePath(repoName, prNumber)
	if err := m.ValidatePath(wtPath); err != nil {
		return "", err
	}

	// Always fetch first.
	if out, err := m.git("-C", repoPath, "fetch", "origin", branch); err != nil {
		return "", fmt.Errorf("fetch: %s: %w", out, err)
	}

	if m.Exists(repoName, prNumber) {
		return m.syncExisting(wtPath, branch)
	}
	return m.createNew(repoPath, wtPath, branch)
}

func (m *Manager) createNew(repoPath, wtPath, branch string) (string, error) {
	if out, err := m.git("-C", repoPath, "worktree", "add", "--detach", wtPath, "origin/"+branch); err != nil {
		return "", fmt.Errorf("worktree add: %s: %w", out, err)
	}
	if out, err := m.git("-C", wtPath, "checkout", "-B", branch, "origin/"+branch); err != nil {
		return "", fmt.Errorf("checkout: %s: %w", out, err)
	}
	return wtPath, nil
}

func (m *Manager) syncExisting(wtPath, branch string) (string, error) {
	if out, err := m.git("-C", wtPath, "checkout", branch); err != nil {
		return "", fmt.Errorf("checkout: %s: %w", out, err)
	}
	if out, err := m.git("-C", wtPath, "pull", "--rebase", "origin", branch); err != nil {
		return "", fmt.Errorf("pull --rebase: %s: %w", out, err)
	}
	return wtPath, nil
}

// Remove tears down a worktree for a PR.
// It first tries `git worktree remove --force`; if that fails it falls back
// to removing the directory tree directly. Empty parent directories are
// cleaned up afterwards.
func (m *Manager) Remove(repoName string, prNumber int, repoPath string) error {
	wtPath := m.WorktreePath(repoName, prNumber)
	if err := m.ValidatePath(wtPath); err != nil {
		return err
	}

	_, gitErr := m.git("-C", repoPath, "worktree", "remove", "--force", wtPath)
	if gitErr != nil {
		if err := os.RemoveAll(wtPath); err != nil {
			return fmt.Errorf("fallback rm -rf: %w", err)
		}
	} else {
		// Belt-and-suspenders: ensure the directory is gone even if git
		// reported success but left artifacts behind.
		_ = os.RemoveAll(wtPath)
	}

	m.cleanEmptyParents(wtPath)
	return nil
}

// cleanEmptyParents removes empty directories between wtPath's parent and
// the worktree root.
func (m *Manager) cleanEmptyParents(wtPath string) {
	root := m.worktreeRoot()
	dir := filepath.Dir(wtPath)
	for dir != root && strings.HasPrefix(dir, root) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			break
		}
		_ = os.Remove(dir)
		dir = filepath.Dir(dir)
	}
}

// git runs a git command and returns its combined output.
func (m *Manager) git(args ...string) (string, error) {
	cmd := m.runCommand("git", args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
