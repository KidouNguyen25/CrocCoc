package watchfolder

import (
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestIgnoreRulesAndPreexistingFiles(t *testing.T) {
	dir := t.TempDir()

	preexisting := filepath.Join(dir, "existing.txt")
	mustWriteFile(t, preexisting, "v1")
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}

	ignoredNames := []string{
		".hidden",
		"~$doc.docx",
		"a.tmp",
		"b.PART",
		"c.partial",
		"d.CrDownload",
		"e.download",
	}

	readyCh := make(chan []string, 8)
	w := start(dir, 15*time.Millisecond, 45*time.Millisecond, func(paths []string) {
		readyCh <- paths
	})
	defer w.Close()

	for _, name := range ignoredNames {
		mustWriteFile(t, filepath.Join(dir, name), "ignored")
	}

	select {
	case got := <-readyCh:
		t.Fatalf("expected no ready files, got %v", got)
	case <-time.After(110 * time.Millisecond):
	}

	// Modifying a pre-existing file reports it after settling.
	mustWriteFile(t, preexisting, "v2-updated")
	got := waitBatch(t, readyCh, time.Second)
	want := []string{preexisting}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	// Same version is not reported again.
	select {
	case extra := <-readyCh:
		t.Fatalf("unexpected duplicate report %v", extra)
	case <-time.After(100 * time.Millisecond):
	}

	// A later change reports the file again.
	mustWriteFile(t, preexisting, "v3-updated-again")
	got = waitBatch(t, readyCh, time.Second)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSettleAndSortedBatch(t *testing.T) {
	dir := t.TempDir()
	w := newManual(dir)
	w.scan()

	bPath := filepath.Join(dir, "b.txt")
	aPath := filepath.Join(dir, "a.txt")
	mustWriteFile(t, bPath, "beta")
	mustWriteFile(t, aPath, "alpha")
	w.scan()
	w.expect(t, nil)

	w.age()
	w.scan()
	w.expect(t, []string{aPath, bPath})
}

func TestContinuousGrowthDelaysSettle(t *testing.T) {
	dir := t.TempDir()
	w := newManual(dir)
	w.scan()

	p := filepath.Join(dir, "growing.bin")
	for _, content := range []string{"1", "12", "123"} {
		// The time since the change before would be enough to report the file.
		w.age()
		mustWriteFile(t, p, content)
		w.scan()
		w.scan()
		w.expect(t, nil)
	}

	w.age()
	w.scan()
	w.expect(t, []string{p})
}

func TestMissingFolderRecovers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "watchme")
	w := newManual(dir)
	w.scan()
	w.scan()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// The first successful scan only records what is there.
	w.scan()

	p := filepath.Join(dir, "arrived.txt")
	mustWriteFile(t, p, "hello")
	w.scan()
	w.age()
	w.scan()
	w.expect(t, []string{p})
}

func TestSymlinkIgnored(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "watch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	target := filepath.Join(base, "outside.txt")
	mustWriteFile(t, target, "secret")

	readyCh := make(chan []string, 4)
	w := start(dir, 15*time.Millisecond, 40*time.Millisecond, func(paths []string) {
		readyCh <- paths
	})
	defer w.Close()

	if err := os.Symlink(target, filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable in this environment: %v", err)
	}

	select {
	case got := <-readyCh:
		t.Fatalf("expected symlink to be ignored, got %v", got)
	case <-time.After(110 * time.Millisecond):
	}
}

func TestCloseWaitsAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	inCallback := make(chan struct{})
	releaseCallback := make(chan struct{})
	var closed atomic.Bool
	var afterClose atomic.Bool

	w := start(dir, 15*time.Millisecond, 30*time.Millisecond, func(_ []string) {
		if closed.Load() {
			afterClose.Store(true)
		}
		select {
		case <-inCallback:
		default:
			close(inCallback)
		}
		<-releaseCallback
	})

	mustWriteFile(t, filepath.Join(dir, "trigger.txt"), "go")

	select {
	case <-inCallback:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for callback")
	}

	closeDone := make(chan struct{})
	go func() {
		w.Close()
		closed.Store(true)
		w.Close()
		close(closeDone)
	}()

	// Close must not return while callback is still running.
	select {
	case <-closeDone:
		t.Fatal("Close returned before active callback finished")
	case <-time.After(40 * time.Millisecond):
	}

	close(releaseCallback)
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("Close did not return after callback finished")
	}

	if afterClose.Load() {
		t.Fatal("onReady called after Close returned")
	}
}

// manual is a watcher without its own clock: the test scans and lets time pass.
type manual struct {
	*Watcher
	ready []string
}

func newManual(dir string) *manual {
	m := &manual{}
	m.Watcher = &Watcher{
		dir: dir, settle: time.Hour, files: make(map[string]fileState), stopCh: make(chan struct{}),
		onReady: func(paths []string) { m.ready = append(m.ready, paths...) },
	}
	return m
}

func (m *manual) age() {
	for path, state := range m.files {
		state.stableAt = state.stableAt.Add(-2 * time.Hour)
		m.files[path] = state
	}
}

func (m *manual) expect(t *testing.T, want []string) {
	t.Helper()
	if !reflect.DeepEqual(m.ready, want) {
		t.Fatalf("got %v, want %v", m.ready, want)
	}
}

func waitBatch(t *testing.T, ch <-chan []string, timeout time.Duration) []string {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for ready batch after %v", timeout)
		return nil
	}
}

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", p, err)
	}
}
