package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
	"github.com/russellbloxwich/greenkeeper/internal/model"
)

// WatchStore manages a JSON file of PR watch entries with file locking and
// atomic writes.
type WatchStore struct {
	path     string
	lockPath string
}

// New creates a WatchStore that persists to the given file path.
func New(path string) *WatchStore {
	return &WatchStore{
		path:     path,
		lockPath: path + ".lock",
	}
}

// Load reads all watch entries from disk. A missing file is treated as an
// empty list.
func (s *WatchStore) Load() ([]model.WatchEntry, error) {
	fl := flock.New(s.lockPath)
	if err := fl.RLock(); err != nil {
		return nil, fmt.Errorf("acquiring read lock: %w", err)
	}
	defer func() { _ = fl.Unlock() }()

	return s.readFile()
}

// Add inserts a new watch entry. If the entry already exists (same repo_name
// and pr_number), the title and branch are updated in place (idempotent).
func (s *WatchStore) Add(entry model.WatchEntry) error {
	return s.withExclusiveLock(func() error {
		entries, err := s.readFile()
		if err != nil {
			return err
		}

		key := entry.WatchKey()
		for i, e := range entries {
			if e.WatchKey() == key {
				entries[i].Title = entry.Title
				entries[i].Branch = entry.Branch
				entries[i].BaseBranch = entry.BaseBranch
				return s.writeFile(entries)
			}
		}

		entries = append(entries, entry)
		return s.writeFile(entries)
	})
}

// Remove deletes the entry matching key. Removing a non-existent entry is a
// no-op.
func (s *WatchStore) Remove(key model.WatchKey) error {
	return s.withExclusiveLock(func() error {
		entries, err := s.readFile()
		if err != nil {
			return err
		}

		filtered := entries[:0]
		for _, e := range entries {
			if e.WatchKey() != key {
				filtered = append(filtered, e)
			}
		}

		return s.writeFile(filtered)
	})
}

// Get returns the entry matching key, or nil if not found.
func (s *WatchStore) Get(key model.WatchKey) (*model.WatchEntry, error) {
	fl := flock.New(s.lockPath)
	if err := fl.RLock(); err != nil {
		return nil, fmt.Errorf("acquiring read lock: %w", err)
	}
	defer func() { _ = fl.Unlock() }()

	entries, err := s.readFile()
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		if e.WatchKey() == key {
			return &e, nil
		}
	}
	return nil, nil
}

// Update applies fn to the entry matching key in place and writes the result.
// Returns an error if the entry does not exist.
func (s *WatchStore) Update(key model.WatchKey, fn func(*model.WatchEntry)) error {
	return s.withExclusiveLock(func() error {
		entries, err := s.readFile()
		if err != nil {
			return err
		}

		for i, e := range entries {
			if e.WatchKey() == key {
				fn(&entries[i])
				return s.writeFile(entries)
			}
		}

		return fmt.Errorf("watch entry not found: %s #%d", key.RepoName, key.PRNumber)
	})
}

// List returns all watch entries.
func (s *WatchStore) List() ([]model.WatchEntry, error) {
	return s.Load()
}

// ListByRepo returns all watch entries for the given repository name.
func (s *WatchStore) ListByRepo(repoName string) ([]model.WatchEntry, error) {
	entries, err := s.Load()
	if err != nil {
		return nil, err
	}

	var result []model.WatchEntry
	for _, e := range entries {
		if e.RepoName == repoName {
			result = append(result, e)
		}
	}
	return result, nil
}

// RemoveByRepo removes all watch entries for the given repository name.
func (s *WatchStore) RemoveByRepo(repoName string) error {
	return s.withExclusiveLock(func() error {
		entries, err := s.readFile()
		if err != nil {
			return err
		}
		filtered := entries[:0]
		for _, e := range entries {
			if e.RepoName != repoName {
				filtered = append(filtered, e)
			}
		}
		return s.writeFile(filtered)
	})
}

// readFile reads and decodes the JSON watchlist. Must be called while holding
// at least a shared lock.
func (s *WatchStore) readFile() ([]model.WatchEntry, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading watchlist: %w", err)
	}

	var entries []model.WatchEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("decoding watchlist: %w", err)
	}
	return entries, nil
}

// writeFile atomically writes entries to disk via a temp file and rename.
// Must be called while holding an exclusive lock.
func (s *WatchStore) writeFile(entries []model.WatchEntry) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating data directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".watchlist-*.json.tmp")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpName := tmp.Name()

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(entries); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("encoding watchlist: %w", err)
	}

	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("closing temp file: %w", err)
	}

	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("renaming temp file: %w", err)
	}

	return nil
}

func (s *WatchStore) withExclusiveLock(fn func() error) error {
	fl := flock.New(s.lockPath)
	if err := fl.Lock(); err != nil {
		return fmt.Errorf("acquiring exclusive lock: %w", err)
	}
	defer func() { _ = fl.Unlock() }()
	return fn()
}
