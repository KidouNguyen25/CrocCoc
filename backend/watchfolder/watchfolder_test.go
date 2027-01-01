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
	readyCh := make(chan []string, 8)
	w := start(dir, 40*time.Millisecond, 80*time.Millisecond, func(paths []string) {
		readyCh <- paths
	})
	defer w.Close()

	// Create two files simultaneously so they settle in the same scan.
	bPath := filepath.Join(dir, "b.txt")
	aPath := filepath.Join(dir, "a.txt")
	mustWriteFile(t, bPath, "beta")
	mustWriteFile(t, aPath, "alpha")

	got := waitBatch(t, readyCh, time.Second)
	want := []string{aPath, bPath}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want sorted %v", got, want)
	}
}

func TestContinuousGrowthDelaysSettle(t *testing.T) {
	dir := t.TempDir()
	readyCh := make(chan []string, 8)
	w := start(dir, 15*time.Millisecond, 60*time.Millisecond, func(paths []string) {
		readyCh <- paths
	})
	defer w.Close()

	p := filepath.Join(dir, "growing.bin")
	mustWriteFile(t, p, "1")
	time.Sleep(30 * time.Millisecond)
	mustWriteFile(t, p, "12")
	time.Sleep(30 * time.Millisecond)
	mustWriteFile(t, p, "123")

	// Still shouldn't be reported immediately after the last write.
	select {
	case got := <-readyCh:
		t.Fatalf("reported before settle: %v", got)
	case <-time.After(25 * time.Millisecond):
	}

	got := waitBatch(t, readyCh, time.Second)
	if !reflect.DeepEqual(got, []string{p}) {
		t.Fatalf("got %v, want %v", got, []string{p})
	}
}

func TestMissingFolderRecovers(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "watchme")

	readyCh := make(chan []string, 8)
	w := start(dir, 15*time.Millisecond, 40*time.Millisecond, func(paths []string) {
		readyCh <- paths
	})
	defer w.Close()

	// Wait past a couple of scans while folder is missing.
	time.Sleep(45 * time.Millisecond)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// Allow the first successful scan on the empty folder before creating the new file.
	time.Sleep(35 * time.Millisecond)

	p := filepath.Join(dir, "arrived.txt")
	mustWriteFile(t, p, "hello")
	got := waitBatch(t, readyCh, time.Second)
	if !reflect.DeepEqual(got, []string{p}) {
		t.Fatalf("got %v, want %v", got, []string{p})
	}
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
