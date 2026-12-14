package main

import (
	"strings"
	"testing"
)

func TestCleanTrayLabel(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "fallback"},
		{"   ", "fallback"},
		{"Open CrocCoc", "Open CrocCoc"},
		{"  Mở CrocCoc ", "Mở CrocCoc"},
		{"Q&uit", "Quit"},
		{"a\x00b\nc", "abc"},
		{"\x01\x02", "fallback"},
		{"\xff\xfe", "fallback"},
		{strings.Repeat("x", 100), strings.Repeat("x", maxTrayLabelRunes)},
	}
	for _, test := range tests {
		if got := cleanTrayLabel(test.in, "fallback"); got != test.want {
			t.Errorf("cleanTrayLabel(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

func TestHideInsteadOfCloseFailsClosed(t *testing.T) {
	var s trayState
	if s.hideInsteadOfClose() {
		t.Fatal("must not hide when the user did not enable it")
	}
	s.enabled = true
	if s.hideInsteadOfClose() {
		t.Fatal("must not hide when the icon is not installed")
	}
	s.installed = true
	if !s.hideInsteadOfClose() {
		t.Fatal("must hide when enabled and the icon is installed")
	}
	s.quitting = true
	if s.hideInsteadOfClose() {
		t.Fatal("must close when the user chose Quit")
	}
}

func TestQuitFromTrayCanBeCancelled(t *testing.T) {
	app := newApp(nil)
	app.tray.enabled, app.tray.installed = true, true
	app.tray.quitting = true
	app.cancelTrayQuit()
	if !app.tray.hideInsteadOfClose() {
		t.Fatal("declining the confirmation must keep the app in the tray")
	}
}

func TestSetRunInTrayDisableIsHarmless(t *testing.T) {
	app := newApp(nil)
	if nativeTraySupported && !app.SetRunInTray(false, "Open", "Quit") {
		t.Fatal("turning the tray off must succeed")
	}
	if app.tray.hideInsteadOfClose() {
		t.Fatal("tray off must never hide on close")
	}
}
