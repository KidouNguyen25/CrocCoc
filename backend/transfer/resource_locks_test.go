package transfer

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestResourceLockTableRejectsSameAndOverlappingPaths(t *testing.T) {
	table := newResourceLockTable()
	root := filepath.Join(t.TempDir(), "shared")
	child := filepath.Join(root, "nested")
	other := filepath.Join(t.TempDir(), "other")
	if err := table.Acquire("send-1", []string{root}); err != nil {
		t.Fatal(err)
	}
	for _, paths := range [][]string{{root}, {child}} {
		if err := table.Acquire("receive-conflict", paths); !errors.Is(err, ErrBusy) {
			t.Fatalf("overlapping path admitted: %v", err)
		}
	}
	if err := table.Acquire("independent", []string{other}); err != nil {
		t.Fatalf("independent path blocked: %v", err)
	}
	table.Release("send-1")
	if err := table.Acquire("receive-after-release", []string{child}); err != nil {
		t.Fatalf("released path remained locked: %v", err)
	}
}
func TestResourceLockTableIsAtomicAndRejectsOverlappingRoots(t *testing.T) {
	table := newResourceLockTable()
	root := filepath.Join(t.TempDir(), "tree")
	child := filepath.Join(root, "child")
	if err := table.Acquire("invalid", []string{root, child}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("overlapping roots accepted: %v", err)
	}
	if err := table.Acquire("valid", []string{root}); err != nil {
		t.Fatal(err)
	}
	free := filepath.Join(t.TempDir(), "free")
	if err := table.Acquire("partial", []string{free, child}); !errors.Is(err, ErrBusy) {
		t.Fatalf("partial conflict: %v", err)
	}
	if err := table.Acquire("free", []string{free}); err != nil {
		t.Fatalf("partial acquisition leaked lock: %v", err)
	}
}
func TestResourceLockTableReleaseIsIdempotent(t *testing.T) {
	table := newResourceLockTable()
	path := filepath.Join(t.TempDir(), "file")
	if err := table.Acquire("session", []string{path}); err != nil {
		t.Fatal(err)
	}
	table.Release("session")
	table.Release("session")
	if err := table.Acquire("next", []string{path}); err != nil {
		t.Fatal(err)
	}
}
