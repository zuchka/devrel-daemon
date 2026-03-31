package state

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// Store maps "<platform>:<account_id>" to the last-seen post ID.
// Backed by an atomic JSON file on disk.
type Store struct {
	mu   sync.RWMutex
	data map[string]string
	path string
}

// Load reads the state file at path. If the file does not exist, an empty
// store is returned. The file is created on the first Set call.
func Load(path string) (*Store, error) {
	s := &Store{
		data: make(map[string]string),
		path: path,
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, fmt.Errorf("reading state file: %w", err)
	}

	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, fmt.Errorf("parsing state file: %w", err)
	}

	return s, nil
}

// Get returns the last-seen ID for the given key and whether it was present.
func (s *Store) Get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	return v, ok
}

// Set updates the last-seen ID for key and flushes the state to disk atomically.
func (s *Store) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.data[key] = value
	return s.flush()
}

// flush writes the current in-memory state to disk via an atomic rename.
// Must be called with s.mu held for writing.
func (s *Store) flush() error {
	raw, err := json.Marshal(s.data)
	if err != nil {
		return fmt.Errorf("marshaling state: %w", err)
	}

	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("writing state tmp file: %w", err)
	}

	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("renaming state file: %w", err)
	}

	return nil
}
