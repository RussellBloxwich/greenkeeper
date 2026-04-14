package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

func newTestStore(t *testing.T) *WatchStore {
	t.Helper()
	dir := t.TempDir()
	return New(filepath.Join(dir, "watchlist.json"))
}

func makeEntry(repo string, pr int, title string) model.WatchEntry {
	return model.WatchEntry{
		RepoName:   repo,
		PRNumber:   pr,
		Branch:     "fix-" + title,
		BaseBranch: "main",
		Title:      title,
		AddedAt:    time.Now().Truncate(time.Second),
	}
}

func TestAddAndGet(t *testing.T) {
	s := newTestStore(t)
	entry := makeEntry("owner/repo", 42, "fix tests")

	if err := s.Add(entry); err != nil {
		t.Fatalf("Add: %v", err)
	}

	got, err := s.Get(entry.WatchKey())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got == nil {
		t.Fatal("Get returned nil for existing entry")
	}
	if got.PRNumber != 42 || got.RepoName != "owner/repo" {
		t.Errorf("unexpected entry: %+v", got)
	}
}

func TestAddIdempotentUpdatesMetadata(t *testing.T) {
	s := newTestStore(t)
	entry := makeEntry("owner/repo", 42, "original title")

	if err := s.Add(entry); err != nil {
		t.Fatalf("Add: %v", err)
	}

	entry.Title = "updated title"
	entry.Branch = "new-branch"
	if err := s.Add(entry); err != nil {
		t.Fatalf("Add (idempotent): %v", err)
	}

	entries, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Title != "updated title" {
		t.Errorf("title not updated: %q", entries[0].Title)
	}
	if entries[0].Branch != "new-branch" {
		t.Errorf("branch not updated: %q", entries[0].Branch)
	}
}

func TestRemove(t *testing.T) {
	s := newTestStore(t)
	entry := makeEntry("owner/repo", 42, "fix tests")

	if err := s.Add(entry); err != nil {
		t.Fatalf("Add: %v", err)
	}

	if err := s.Remove(entry.WatchKey()); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	got, err := s.Get(entry.WatchKey())
	if err != nil {
		t.Fatalf("Get after remove: %v", err)
	}
	if got != nil {
		t.Error("expected nil after remove")
	}
}

func TestRemoveNonExistent(t *testing.T) {
	s := newTestStore(t)
	key := model.WatchKey{RepoName: "owner/repo", PRNumber: 999}

	if err := s.Remove(key); err != nil {
		t.Fatalf("Remove non-existent should not error: %v", err)
	}
}

func TestGetNonExistent(t *testing.T) {
	s := newTestStore(t)
	key := model.WatchKey{RepoName: "owner/repo", PRNumber: 999}

	got, err := s.Get(key)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != nil {
		t.Error("expected nil for non-existent entry")
	}
}

func TestListByRepo(t *testing.T) {
	s := newTestStore(t)

	entries := []model.WatchEntry{
		makeEntry("owner/alpha", 1, "a1"),
		makeEntry("owner/alpha", 2, "a2"),
		makeEntry("owner/beta", 3, "b1"),
	}
	for _, e := range entries {
		if err := s.Add(e); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}

	alpha, err := s.ListByRepo("owner/alpha")
	if err != nil {
		t.Fatalf("ListByRepo: %v", err)
	}
	if len(alpha) != 2 {
		t.Errorf("expected 2 entries for owner/alpha, got %d", len(alpha))
	}

	beta, err := s.ListByRepo("owner/beta")
	if err != nil {
		t.Fatalf("ListByRepo: %v", err)
	}
	if len(beta) != 1 {
		t.Errorf("expected 1 entry for owner/beta, got %d", len(beta))
	}

	empty, err := s.ListByRepo("owner/gamma")
	if err != nil {
		t.Fatalf("ListByRepo: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("expected 0 entries for owner/gamma, got %d", len(empty))
	}
}

func TestMultipleEntriesAcrossRepos(t *testing.T) {
	s := newTestStore(t)

	repos := []string{"r1", "r2", "r3"}
	for i, repo := range repos {
		if err := s.Add(makeEntry(repo, i+1, "pr")); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}

	all, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(all))
	}
}

func TestLoadNonExistentFile(t *testing.T) {
	s := newTestStore(t)

	entries, err := s.Load()
	if err != nil {
		t.Fatalf("Load from non-existent file should not error: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected empty list, got %d entries", len(entries))
	}
}

func TestUpdate(t *testing.T) {
	s := newTestStore(t)
	entry := makeEntry("owner/repo", 42, "fix tests")

	if err := s.Add(entry); err != nil {
		t.Fatalf("Add: %v", err)
	}

	now := time.Now().Truncate(time.Second)
	if err := s.Update(entry.WatchKey(), func(e *model.WatchEntry) {
		e.LastCheckedAt = &now
		e.LastSessionID = "session-123"
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err := s.Get(entry.WatchKey())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.LastSessionID != "session-123" {
		t.Errorf("LastSessionID not updated: %q", got.LastSessionID)
	}
	if got.LastCheckedAt == nil || !got.LastCheckedAt.Equal(now) {
		t.Errorf("LastCheckedAt not updated: %v", got.LastCheckedAt)
	}
}

func TestUpdateNonExistent(t *testing.T) {
	s := newTestStore(t)
	key := model.WatchKey{RepoName: "owner/repo", PRNumber: 999}

	err := s.Update(key, func(e *model.WatchEntry) {
		e.Title = "should not work"
	})
	if err == nil {
		t.Fatal("Update non-existent should return error")
	}
}

func TestConcurrentAccess(t *testing.T) {
	s := newTestStore(t)
	const goroutines = 20

	var wg sync.WaitGroup
	wg.Add(goroutines)

	for i := 0; i < goroutines; i++ {
		go func(n int) {
			defer wg.Done()
			entry := makeEntry("owner/repo", n, "concurrent")
			if err := s.Add(entry); err != nil {
				t.Errorf("concurrent Add(%d): %v", n, err)
			}
		}(i)
	}
	wg.Wait()

	entries, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != goroutines {
		t.Errorf("expected %d entries, got %d", goroutines, len(entries))
	}
}

func TestEntriesKeyedByRepoNameAndPRNumber(t *testing.T) {
	s := newTestStore(t)

	// Same PR number in different repos → distinct entries
	if err := s.Add(makeEntry("repo-a", 42, "in repo A")); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(makeEntry("repo-b", 42, "in repo B")); err != nil {
		t.Fatal(err)
	}

	entries, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries (same PR, different repos), got %d", len(entries))
	}

	// Same repo + same PR → updates existing (no new entry)
	if err := s.Add(makeEntry("repo-a", 42, "updated in repo A")); err != nil {
		t.Fatal(err)
	}
	entries, err = s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected still 2 entries after same-key update, got %d", len(entries))
	}

	got, err := s.Get(model.WatchKey{RepoName: "repo-a", PRNumber: 42})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "updated in repo A" {
		t.Errorf("title = %q, want %q", got.Title, "updated in repo A")
	}

	// Different PR in same repo → new entry
	if err := s.Add(makeEntry("repo-a", 43, "another in repo A")); err != nil {
		t.Fatal(err)
	}
	entries, err = s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries after adding new PR to same repo, got %d", len(entries))
	}
}

func TestRemoveByRepo(t *testing.T) {
	s := newTestStore(t)

	if err := s.Add(makeEntry("repo-a", 1, "a1")); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(makeEntry("repo-a", 2, "a2")); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(makeEntry("repo-b", 1, "b1")); err != nil {
		t.Fatal(err)
	}

	if err := s.RemoveByRepo("repo-a"); err != nil {
		t.Fatalf("RemoveByRepo: %v", err)
	}

	entries, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry after RemoveByRepo, got %d", len(entries))
	}
	if entries[0].RepoName != "repo-b" {
		t.Errorf("remaining entry repo = %q, want %q", entries[0].RepoName, "repo-b")
	}

	// RemoveByRepo on non-existent repo is a no-op
	if err := s.RemoveByRepo("nonexistent"); err != nil {
		t.Fatalf("RemoveByRepo(nonexistent) should not error: %v", err)
	}
}
