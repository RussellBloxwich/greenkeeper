package process

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

// --- Mock ProcessHandle ---

type mockHandle struct {
	pid      int
	alive    bool
	exitCode int
}

func (h *mockHandle) PID() int               { return h.pid }
func (h *mockHandle) Wait() (int, error)      { return h.exitCode, nil }
func (h *mockHandle) Kill() error             { return nil }

// --- Real process handle for kill tests ---

type execHandle struct {
	cmd *exec.Cmd
}

func (h *execHandle) PID() int {
	if h.cmd.Process != nil {
		return h.cmd.Process.Pid
	}
	return 0
}

func (h *execHandle) Wait() (int, error) {
	err := h.cmd.Wait()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode(), nil
		}
		return -1, err
	}
	return 0, nil
}

func (h *execHandle) Kill() error {
	if h.cmd.Process != nil {
		return h.cmd.Process.Signal(syscall.SIGTERM)
	}
	return nil
}

// --- Helpers ---

func makeSession(repo string, pr int) model.FixSession {
	return model.FixSession{
		ID:        fmt.Sprintf("%s-%d-%d", repo, pr, time.Now().Unix()),
		RepoName:  repo,
		PRNumber:  pr,
		StartedAt: time.Now(),
		Status:    model.SessionRunning,
	}
}

func makeKey(repo string, pr int) model.WatchKey {
	return model.WatchKey{RepoName: repo, PRNumber: pr}
}

const deadPID = 4194304 // well above typical PID range, guaranteed not to exist

// --- Tests ---

func TestTrackAndGet(t *testing.T) {
	mgr := New(t.TempDir())
	session := makeSession("myrepo", 42)
	handle := &mockHandle{pid: os.Getpid(), alive: true}

	mgr.Track(session, handle)

	got := mgr.Get(makeKey("myrepo", 42))
	if got == nil {
		t.Fatal("expected tracked session, got nil")
	}
	if got.Session.ID != session.ID {
		t.Errorf("session ID = %q, want %q", got.Session.ID, session.ID)
	}
	if got.Handle.PID() != os.Getpid() {
		t.Errorf("PID = %d, want %d", got.Handle.PID(), os.Getpid())
	}
}

func TestGetReturnsNilForUnknownKey(t *testing.T) {
	mgr := New(t.TempDir())
	if got := mgr.Get(makeKey("nope", 999)); got != nil {
		t.Errorf("expected nil for unknown key, got %v", got)
	}
}

func TestUntrack(t *testing.T) {
	mgr := New(t.TempDir())
	session := makeSession("myrepo", 1)
	mgr.Track(session, &mockHandle{pid: os.Getpid()})

	key := makeKey("myrepo", 1)
	mgr.Untrack(key)

	if mgr.Get(key) != nil {
		t.Error("expected nil after Untrack")
	}
	if mgr.ActiveCount() != 0 {
		t.Errorf("ActiveCount = %d, want 0 after Untrack", mgr.ActiveCount())
	}
}

func TestActiveCount(t *testing.T) {
	mgr := New(t.TempDir())
	if mgr.ActiveCount() != 0 {
		t.Errorf("ActiveCount = %d, want 0", mgr.ActiveCount())
	}

	mgr.Track(makeSession("repo", 1), &mockHandle{pid: os.Getpid()})
	mgr.Track(makeSession("repo", 2), &mockHandle{pid: os.Getpid()})

	if mgr.ActiveCount() != 2 {
		t.Errorf("ActiveCount = %d, want 2", mgr.ActiveCount())
	}
}

func TestActiveCountForRepo(t *testing.T) {
	mgr := New(t.TempDir())
	mgr.Track(makeSession("alpha", 1), &mockHandle{pid: os.Getpid()})
	mgr.Track(makeSession("alpha", 2), &mockHandle{pid: os.Getpid()})
	mgr.Track(makeSession("beta", 1), &mockHandle{pid: os.Getpid()})

	if got := mgr.ActiveCountForRepo("alpha"); got != 2 {
		t.Errorf("ActiveCountForRepo(alpha) = %d, want 2", got)
	}
	if got := mgr.ActiveCountForRepo("beta"); got != 1 {
		t.Errorf("ActiveCountForRepo(beta) = %d, want 1", got)
	}
	if got := mgr.ActiveCountForRepo("gamma"); got != 0 {
		t.Errorf("ActiveCountForRepo(gamma) = %d, want 0", got)
	}
}

func TestIsRunning(t *testing.T) {
	mgr := New(t.TempDir())
	key := makeKey("repo", 1)

	if mgr.IsRunning(key) {
		t.Error("expected IsRunning=false for untracked key")
	}

	mgr.Track(makeSession("repo", 1), &mockHandle{pid: os.Getpid()})

	if !mgr.IsRunning(key) {
		t.Error("expected IsRunning=true after Track")
	}
}

func TestTrackMultipleSessions(t *testing.T) {
	mgr := New(t.TempDir())
	repos := []string{"alpha", "beta", "gamma"}
	for _, repo := range repos {
		mgr.Track(makeSession(repo, 1), &mockHandle{pid: os.Getpid()})
		mgr.Track(makeSession(repo, 2), &mockHandle{pid: os.Getpid()})
	}

	if mgr.ActiveCount() != 6 {
		t.Errorf("ActiveCount = %d, want 6", mgr.ActiveCount())
	}
	for _, repo := range repos {
		if got := mgr.ActiveCountForRepo(repo); got != 2 {
			t.Errorf("ActiveCountForRepo(%s) = %d, want 2", repo, got)
		}
	}
}

func TestCleanupDead(t *testing.T) {
	mgr := New(t.TempDir())

	aliveSession := makeSession("repo", 1)
	mgr.Track(aliveSession, &mockHandle{pid: os.Getpid(), alive: true})

	deadSession := makeSession("repo", 2)
	mgr.Track(deadSession, &mockHandle{pid: deadPID, alive: false})

	nilHandleSession := makeSession("repo", 3)
	mgr.Track(nilHandleSession, nil)

	dead := mgr.CleanupDead()

	if len(dead) != 2 {
		t.Fatalf("CleanupDead returned %d sessions, want 2", len(dead))
	}
	if mgr.ActiveCount() != 1 {
		t.Errorf("ActiveCount after cleanup = %d, want 1", mgr.ActiveCount())
	}
	if mgr.Get(makeKey("repo", 1)) == nil {
		t.Error("alive session should still be tracked")
	}
}

func TestCheckExpired(t *testing.T) {
	mgr := New(t.TempDir())

	recentSession := makeSession("repo", 1)
	mgr.Track(recentSession, &mockHandle{pid: os.Getpid()})

	oldSession := makeSession("repo", 2)
	oldSession.StartedAt = time.Now().Add(-2 * time.Hour)
	mgr.Track(oldSession, &mockHandle{pid: os.Getpid()})

	expired := mgr.CheckExpired(1 * time.Hour)

	if len(expired) != 1 {
		t.Fatalf("CheckExpired returned %d keys, want 1", len(expired))
	}
	if expired[0].PRNumber != 2 {
		t.Errorf("expired key PR = %d, want 2", expired[0].PRNumber)
	}
}

func TestKillSession(t *testing.T) {
	mgr := New(t.TempDir())

	cmd := exec.Command("sleep", "100")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	handle := &execHandle{cmd: cmd}
	session := makeSession("repo", 1)
	session.PID = cmd.Process.Pid
	mgr.Track(session, handle)

	key := makeKey("repo", 1)
	if err := mgr.KillSession(key, 5*time.Second); err != nil {
		t.Fatalf("KillSession error: %v", err)
	}

	// After kill + wait, the process should no longer be alive.
	if isProcessAlive(cmd.Process.Pid) {
		t.Error("expected process to be dead after KillSession")
	}
}

func TestKillSessionNotFound(t *testing.T) {
	mgr := New(t.TempDir())
	err := mgr.KillSession(makeKey("nope", 1), time.Second)
	if err == nil {
		t.Error("expected error for unknown key")
	}
}

func TestAllSessions(t *testing.T) {
	mgr := New(t.TempDir())

	mgr.Track(makeSession("repo", 1), &mockHandle{pid: os.Getpid()})
	mgr.Track(makeSession("repo", 2), &mockHandle{pid: os.Getpid()})
	mgr.Track(makeSession("other", 3), &mockHandle{pid: os.Getpid()})

	all := mgr.AllSessions()
	if len(all) != 3 {
		t.Errorf("AllSessions returned %d, want 3", len(all))
	}

	found := map[int]bool{}
	for _, ts := range all {
		found[ts.Session.PRNumber] = true
	}
	for _, pr := range []int{1, 2, 3} {
		if !found[pr] {
			t.Errorf("AllSessions missing PR %d", pr)
		}
	}
}

func TestCheckLiveness(t *testing.T) {
	mgr := New(t.TempDir())

	mgr.Track(makeSession("repo", 1), &mockHandle{pid: os.Getpid()})
	mgr.Track(makeSession("repo", 2), &mockHandle{pid: deadPID})

	if !mgr.CheckLiveness(makeKey("repo", 1)) {
		t.Error("expected alive for current process PID")
	}
	if mgr.CheckLiveness(makeKey("repo", 2)) {
		t.Error("expected dead for non-existent PID")
	}
	if mgr.CheckLiveness(makeKey("repo", 999)) {
		t.Error("expected false for untracked key")
	}
}

func TestConcurrentAccess(t *testing.T) {
	mgr := New(t.TempDir())

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			session := makeSession("repo", n)
			mgr.Track(session, &mockHandle{pid: os.Getpid()})
			mgr.Get(makeKey("repo", n))
			mgr.IsRunning(makeKey("repo", n))
			mgr.ActiveCount()
			mgr.ActiveCountForRepo("repo")
		}(i)
	}
	wg.Wait()

	if mgr.ActiveCount() != 100 {
		t.Errorf("ActiveCount = %d, want 100", mgr.ActiveCount())
	}
}
