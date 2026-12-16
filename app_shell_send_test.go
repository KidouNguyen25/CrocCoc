package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseShellSendArgs(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "a.txt")
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"none", nil, 0},
		{"single", []string{"--send", abs}, 1},
		{"several in one call", []string{"--send", abs, "--send", abs + "2"}, 2},
		{"relative path is ignored", []string{"--send", "relative.txt"}, 0},
		{"missing value", []string{"--send"}, 0},
		{"unknown flag is ignored", []string{"--other", abs}, 0},
		{"embedded NUL is ignored", []string{"--send", abs + "\x00x"}, 0},
		{"too long is ignored", []string{"--send", abs + strings.Repeat("a", maxShellPathBytes)}, 0},
	}
	for _, test := range tests {
		if got := parseShellSendArgs(test.args); len(got) != test.want {
			t.Errorf("%s: got %d paths %v, want %d", test.name, len(got), got, test.want)
		}
	}
}

func TestParseShellSendArgsIsBounded(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "f")
	var args []string
	for i := 0; i < maxShellSendPaths+50; i++ {
		args = append(args, "--send", abs)
	}
	if got := parseShellSendArgs(args); len(got) != maxShellSendPaths {
		t.Fatalf("got %d paths, want %d", len(got), maxShellSendPaths)
	}
}

func TestShellSendPathsAreCleanedAndQueuedOnce(t *testing.T) {
	app := newApp(nil)
	dir := t.TempDir()
	parsed := parseShellSendArgs([]string{"--send", filepath.Join(dir, "x", "..", "y.txt")})
	if len(parsed) != 1 || parsed[0] != filepath.Join(dir, "y.txt") {
		t.Fatalf("path not cleaned: %v", parsed)
	}
	app.queueShellSend(parsed)
	app.queueShellSend(nil)
	if got := app.TakePendingShellSend(); len(got) != 1 {
		t.Fatalf("first take got %v", got)
	}
	if got := app.TakePendingShellSend(); got == nil || len(got) != 0 {
		t.Fatalf("second take must be an empty, non-nil list, got %#v", got)
	}
}

func TestShellSendQueueIsBounded(t *testing.T) {
	app := newApp(nil)
	dir := t.TempDir()
	paths := make([]string, 0, maxShellSendPaths)
	for i := 0; i < maxShellSendPaths; i++ {
		paths = append(paths, filepath.Join(dir, "f"))
	}
	app.queueShellSend(paths)
	app.queueShellSend(paths)
	if got := app.TakePendingShellSend(); len(got) != maxShellSendPaths {
		t.Fatalf("queue holds %d paths, want %d", len(got), maxShellSendPaths)
	}
}
