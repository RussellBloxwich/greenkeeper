package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// cmdRecord stores the program name and arguments for a single invocation.
type cmdRecord struct {
	Name string
	Args []string
}

// fakeRunner returns a CommandRunner that logs every invocation and produces
// a command that exits 0 (or returns the configured error via the helper
// binary trick).
func fakeRunner(mu *sync.Mutex, log *[]cmdRecord) CommandRunner {
	return func(name string, args ...string) *exec.Cmd {
		mu.Lock()
		*log = append(*log, cmdRecord{Name: name, Args: args})
		mu.Unlock()
		return exec.Command("echo", "ok")
	}
}

// failingRunner returns a CommandRunner whose Nth call (0-indexed) fails.
func failingRunner(mu *sync.Mutex, log *[]cmdRecord, failAt int) CommandRunner {
	callIdx := 0
	return func(name string, args ...string) *exec.Cmd {
		mu.Lock()
		idx := callIdx
		callIdx++
		*log = append(*log, cmdRecord{Name: name, Args: args})
		mu.Unlock()
		if idx == failAt {
			return exec.Command("false")
		}
		return exec.Command("echo", "ok")
	}
}

func TestWorktreePath(t *testing.T) {
	m := New("/data")
	got := m.WorktreePath("myrepo", 42)
	want := filepath.Join("/data", "worktrees", "myrepo", "pr-42")
	if got != want {
		t.Errorf("WorktreePath = %q, want %q", got, want)
	}
}

func TestValidatePath_Valid(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)
	validPath := filepath.Join(dir, "worktrees", "repo", "pr-1")
	if err := m.ValidatePath(validPath); err != nil {
		t.Errorf("ValidatePath(%q) unexpected error: %v", validPath, err)
	}
}

func TestValidatePath_RejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)
	bad := filepath.Join(dir, "worktrees", "..", "..", "etc", "passwd")
	if err := m.ValidatePath(bad); err == nil {
		t.Error("ValidatePath should reject path traversal, got nil")
	}
}

func TestValidatePath_RejectsOutsidePath(t *testing.T) {
	m := New("/data")
	if err := m.ValidatePath("/other/place"); err == nil {
		t.Error("ValidatePath should reject path outside worktree root, got nil")
	}
}

func TestExists_ReturnsFalseForMissing(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)
	if m.Exists("nope", 999) {
		t.Error("Exists should return false for non-existent worktree")
	}
}

func TestExists_ReturnsTrueWhenPresent(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)
	wtDir := m.WorktreePath("repo", 1)
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !m.Exists("repo", 1) {
		t.Error("Exists should return true for existing worktree directory")
	}
}

func TestCreate_NewWorktree(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)

	var mu sync.Mutex
	var log []cmdRecord
	m.SetCommandRunner(fakeRunner(&mu, &log))

	repoPath := "/repos/myrepo"
	got, err := m.Create("myrepo", 7, "fix-ci", repoPath)
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	wantPath := m.WorktreePath("myrepo", 7)
	if got != wantPath {
		t.Errorf("Create returned %q, want %q", got, wantPath)
	}

	if len(log) != 3 {
		t.Fatalf("expected 3 git commands, got %d: %+v", len(log), log)
	}

	assertGitArgs(t, log[0], "-C", repoPath, "fetch", "origin", "fix-ci")
	assertGitArgs(t, log[1], "-C", repoPath, "worktree", "add", "--detach", wantPath, "origin/fix-ci")
	assertGitArgs(t, log[2], "-C", wantPath, "checkout", "-B", "fix-ci", "origin/fix-ci")
}

func TestCreate_ExistingWorktree(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)

	wtDir := m.WorktreePath("myrepo", 7)
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var log []cmdRecord
	m.SetCommandRunner(fakeRunner(&mu, &log))

	repoPath := "/repos/myrepo"
	got, err := m.Create("myrepo", 7, "fix-ci", repoPath)
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if got != wtDir {
		t.Errorf("Create returned %q, want %q", got, wtDir)
	}

	if len(log) != 3 {
		t.Fatalf("expected 3 git commands, got %d: %+v", len(log), log)
	}

	assertGitArgs(t, log[0], "-C", repoPath, "fetch", "origin", "fix-ci")
	assertGitArgs(t, log[1], "-C", wtDir, "checkout", "fix-ci")
	assertGitArgs(t, log[2], "-C", wtDir, "pull", "--rebase", "origin", "fix-ci")
}

func TestRemove_Success(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)

	wtDir := m.WorktreePath("myrepo", 3)
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var log []cmdRecord
	m.SetCommandRunner(fakeRunner(&mu, &log))

	if err := m.Remove("myrepo", 3, "/repos/myrepo"); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}

	if len(log) != 1 {
		t.Fatalf("expected 1 git command, got %d: %+v", len(log), log)
	}
	assertGitArgs(t, log[0], "-C", "/repos/myrepo", "worktree", "remove", "--force", wtDir)
}

func TestRemove_FallbackToRmRf(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)

	wtDir := m.WorktreePath("myrepo", 3)
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Write a sentinel file so we can verify it gets removed.
	sentinel := filepath.Join(wtDir, "file.txt")
	if err := os.WriteFile(sentinel, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var log []cmdRecord
	// The first (and only git) call fails, triggering the rm -rf fallback.
	m.SetCommandRunner(failingRunner(&mu, &log, 0))

	if err := m.Remove("myrepo", 3, "/repos/myrepo"); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}

	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Errorf("worktree directory should have been removed, but still exists")
	}
}

func TestRemove_CleansEmptyParents(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)

	wtDir := m.WorktreePath("myrepo", 3)
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var log []cmdRecord
	m.SetCommandRunner(fakeRunner(&mu, &log))

	if err := m.Remove("myrepo", 3, "/repos/myrepo"); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}

	repoDir := filepath.Dir(wtDir)
	if _, err := os.Stat(repoDir); !os.IsNotExist(err) {
		t.Errorf("empty parent directory %q should have been cleaned up", repoDir)
	}
}

// assertGitArgs verifies that a recorded command invoked "git" with the
// expected arguments.
func assertGitArgs(t *testing.T, rec cmdRecord, wantArgs ...string) {
	t.Helper()
	if rec.Name != "git" {
		t.Errorf("command name = %q, want %q", rec.Name, "git")
	}
	got := strings.Join(rec.Args, " ")
	want := strings.Join(wantArgs, " ")
	if got != want {
		t.Errorf("git args = %q, want %q", got, want)
	}
}
