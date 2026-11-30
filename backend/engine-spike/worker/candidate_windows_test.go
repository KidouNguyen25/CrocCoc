//go:build windows && croc_no_tailcat

package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"croccoc/backend/transfer"
	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/tcp"
)

// TestWorkerCandidateSelectiveIPC exercises the exact candidate, not the
// test executable or a mocked pipe. The relay stays on the loopback interface.
func TestWorkerCandidateSelectiveIPC(t *testing.T) {
	exe := os.Getenv("CROCCOC_TEST_CANDIDATE")
	if exe == "" {
		t.Skip("candidate binary not provided")
	}
	if !filepath.IsAbs(exe) {
		t.Fatal("candidate path must be absolute")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	listen := func() net.Listener {
		t.Helper()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		return l
	}
	control, data := listen(), listen()
	_, dataPort, err := net.SplitHostPort(data.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	const password = "candidate-loopback-relay-secret"
	const code = "point-frost-candidate-selection-fixture"
	go tcp.RunWithListener(data, password, tcp.WithCtx(ctx), tcp.WithLogLevel("error"))
	go tcp.RunWithListener(control, password, tcp.WithCtx(ctx), tcp.WithLogLevel("error"), tcp.WithBanner(dataPort))
	source := filepath.Join(t.TempDir(), "Album")
	for _, dir := range []string{"KeepEmpty", "SkipEmpty"} {
		if err := os.MkdirAll(filepath.Join(source, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{"keep.txt": "must not be received", "skip.txt": "selected exact bytes"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, folders, count, err := croc.GetFilesInfo([]string{source}, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	originalStderr := os.Stderr
	sender, err := croc.NewCtx(ctx, croc.Options{
		IsSender: true, SharedSecret: code, RelayAddress: control.Addr().String(), RelayPassword: password,
		RelayPorts: []string{dataPort}, DisableLocal: true, DisableClipboard: true, NoUpdateCheck: true,
		Curve: "siec", Transport: croc.TransportRelay, Quiet: true,
	})
	quietStderr := os.Stderr
	t.Cleanup(func() {
		os.Stderr = originalStderr
		if quietStderr != originalStderr {
			_ = quietStderr.Close()
		}
	})
	if err != nil {
		t.Fatal("create sender", err)
	}
	sent := make(chan error, 1)
	go func() { sent <- sender.Send(files, folders, count) }()
	defer func() {
		cancel()
		// The send goroutine must finish before the relay listeners and
		// temporary source are torn down.
		select {
		case <-sent:
		case <-time.After(3 * time.Second):
			t.Error("sender did not stop")
		}
	}()
	dest, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var selected []transfer.ManifestEntry
	offered := false
	var progress int64
	err = transfer.NewWorkerClient(exe).ReceiveAndContinueSelected(ctx, code, control.Addr().String(), password,
		func(offer transfer.ReceiveOffer) (bool, string, error) {
			if offered || !offer.Selective || len(offer.Items) != 5 {
				return false, "", errors.New("unexpected or unsupported offer")
			}
			offered = true
			entries, err := os.ReadDir(dest)
			if err != nil || len(entries) != 0 {
				return false, "", errors.New("payload before consent")
			}
			manifest := make([]transfer.ManifestEntry, 0, len(offer.Items))
			for _, item := range offer.Items {
				if item.Type == "directory" {
					manifest = append(manifest, transfer.ManifestEntry{Path: item.Path, Directory: true})
					continue
				}
				if item.Type != "file" {
					return false, "", errors.New("unknown item type")
				}
				info, err := os.Stat(filepath.Join(filepath.Dir(source), filepath.FromSlash(item.Path)))
				if err != nil {
					return false, "", err
				}
				manifest = append(manifest, transfer.ManifestEntry{Path: item.Path, SizeBytes: info.Size()})
			}
			selected, err = transfer.SelectReceiveManifest(manifest, []string{"Album/skip.txt", "Album/SkipEmpty"})
			if err != nil {
				return false, "", err
			}
			return true, dest, nil
		}, func(delta int64) { progress += delta }, func() []transfer.ManifestEntry { return selected })
	if err != nil {
		t.Fatal("candidate receive failed", err)
	}
	if !offered {
		t.Fatal("missing consent")
	}
	b, err := os.ReadFile(filepath.Join(dest, "Album", "skip.txt"))
	if err != nil || string(b) != "selected exact bytes" {
		t.Fatal("selected file differs", err)
	}
	if info, err := os.Stat(filepath.Join(dest, "Album", "SkipEmpty")); err != nil || !info.IsDir() {
		t.Fatal("selected directory missing", err)
	}
	for _, name := range []string{"keep.txt", "KeepEmpty"} {
		if _, err := os.Lstat(filepath.Join(dest, "Album", name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unselected entry created", name, err)
		}
	}
	if progress != int64(len(b)) {
		t.Fatalf("progress=%d want=%d", progress, len(b))
	}
	select {
	case err := <-sent:
		// Preserve the result for deferred cleanup.
		sent <- err
		if err != nil {
			t.Fatal("sender failed", err)
		}
	case <-ctx.Done():
		t.Fatal("sender did not complete")
	}
}
