package transfer

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

type resourceLockTable struct {
	mu        sync.Mutex
	owners    map[string]string
	bySession map[string][]string
}

func newResourceLockTable() *resourceLockTable {
	return &resourceLockTable{owners: make(map[string]string), bySession: make(map[string][]string)}
}

// Acquire atomically locks canonical source/destination roots. Ancestor and
// descendant paths conflict, preventing one session from writing into another
// session's source or destination tree.
func (t *resourceLockTable) Acquire(sessionID string, paths []string) error {
	if t == nil || sessionID == "" || len(paths) == 0 {
		return ErrInvalidInput
	}
	normalized := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, raw := range paths {
		path, err := normalizeResourcePath(raw)
		if err != nil {
			return ErrInvalidInput
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		normalized = append(normalized, path)
	}
	for i := range normalized {
		for j := i + 1; j < len(normalized); j++ {
			if resourcePathsOverlap(normalized[i], normalized[j]) {
				return ErrInvalidInput
			}
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, exists := t.bySession[sessionID]; exists {
		return ErrBusy
	}
	for _, candidate := range normalized {
		for held, owner := range t.owners {
			if owner != sessionID && resourcePathsOverlap(candidate, held) {
				return ErrBusy
			}
		}
	}
	for _, path := range normalized {
		t.owners[path] = sessionID
	}
	t.bySession[sessionID] = normalized
	return nil
}
func (t *resourceLockTable) Release(sessionID string) {
	if t == nil || sessionID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, path := range t.bySession[sessionID] {
		if t.owners[path] == sessionID {
			delete(t.owners, path)
		}
	}
	delete(t.bySession, sessionID)
}
func normalizeResourcePath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" || strings.ContainsRune(raw, 0) {
		return "", ErrInvalidInput
	}
	path, err := filepath.Abs(raw)
	if err != nil {
		return "", ErrInvalidInput
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path, nil
}
func resourcePathsOverlap(a, b string) bool {
	if a == b {
		return true
	}
	within := func(parent, child string) bool {
		rel, err := filepath.Rel(parent, child)
		if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
			return false
		}
		return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	return within(a, b) || within(b, a)
}
