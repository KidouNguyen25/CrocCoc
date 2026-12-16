package main

import (
	"context"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const maxTrayLabelRunes = 40

type trayState struct {
	mu        sync.Mutex
	enabled   bool // the user chose to keep running in the notification area
	installed bool // the native icon and its click handler are active
	quitting  bool // the user chose Quit from the tray menu
	openLabel string
	quitLabel string
}

// cleanTrayLabel keeps menu text short and printable. The labels come from the
// frontend only so the menu follows the interface language.
func cleanTrayLabel(label, fallback string) string {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) {
		return fallback
	}
	var out []rune
	for _, r := range label {
		if unicode.IsControl(r) || r == '&' {
			continue
		}
		out = append(out, r)
		if len(out) == maxTrayLabelRunes {
			break
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return string(out)
}

// hideInsteadOfClose is true when closing the window must only hide it. It is
// false whenever the tray icon is not working, so the window can never be lost.
func (t *trayState) hideInsteadOfClose() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.enabled && t.installed && !t.quitting
}

func (t *trayState) labels() (string, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.openLabel, t.quitLabel
}

// SetRunInTray turns "keep running in the notification area when the window is
// closed" on or off and reports whether it is active. It fails closed: when the
// icon cannot be created, closing the window quits as before.
func (a *App) SetRunInTray(enabled bool, openLabel, quitLabel string) bool {
	t := &a.tray
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.quitting || !nativeTraySupported {
		return false
	}
	t.openLabel = cleanTrayLabel(openLabel, "Open CrocCoc")
	t.quitLabel = cleanTrayLabel(quitLabel, "Quit")
	if !enabled {
		t.enabled = false
		if t.installed {
			platformTrayRemove()
			t.installed = false
		}
		return true
	}
	if !t.installed {
		t.installed = platformTrayInstall(a)
	}
	t.enabled = t.installed
	return t.installed
}

// hideToTray hides the window after the close request was cancelled.
func (a *App) hideToTray(ctx context.Context) {
	if ctx == nil {
		a.mu.RLock()
		ctx = a.ctx
		a.mu.RUnlock()
	}
	if ctx == nil {
		return
	}
	go wailsruntime.WindowHide(ctx)
}

// quitFromTray runs the normal close flow, including the confirmation shown
// while a transfer is still active.
func (a *App) quitFromTray() {
	a.tray.mu.Lock()
	a.tray.quitting = true
	a.tray.mu.Unlock()
	a.focusWindow()
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx != nil {
		wailsruntime.Quit(ctx)
	}
}

// cancelTrayQuit lets the user keep the app running when they decline the
// confirmation that is shown during an active transfer.
func (a *App) cancelTrayQuit() {
	a.tray.mu.Lock()
	a.tray.quitting = false
	a.tray.mu.Unlock()
}

func (a *App) closeTray() {
	t := &a.tray
	t.mu.Lock()
	defer t.mu.Unlock()
	t.enabled = false
	if t.installed {
		platformTrayRemove()
		t.installed = false
	}
}
