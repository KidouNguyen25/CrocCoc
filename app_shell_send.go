package main

import (
	"path/filepath"
	"strings"
	"sync"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// shellSendEvent tells the frontend that Explorer handed over paths. The event
// carries no data: the frontend pulls them with TakePendingShellSend.
const shellSendEvent = "croccoc:shell-send"

const (
	maxShellSendPaths = 256
	maxShellPathBytes = 32768
)

type shellSendQueue struct {
	mu    sync.Mutex
	paths []string
}

// parseShellSendArgs returns the absolute paths given as `--send <path>`. Other
// arguments are ignored. The result is only a provisional list: the frontend
// previews it like a drag-and-drop and StartSend still validates every source.
func parseShellSendArgs(args []string) []string {
	var paths []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] != "--send" {
			continue
		}
		i++
		path := args[i]
		if len(path) > maxShellPathBytes || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
			continue
		}
		paths = append(paths, filepath.Clean(path))
		if len(paths) == maxShellSendPaths {
			break
		}
	}
	return paths
}

// queueShellSend stores paths and tells the frontend when it is running.
func (a *App) queueShellSend(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.shellSend.mu.Lock()
	for _, path := range paths {
		if len(a.shellSend.paths) >= maxShellSendPaths {
			break
		}
		a.shellSend.paths = append(a.shellSend.paths, path)
	}
	a.shellSend.mu.Unlock()

	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx != nil {
		wailsruntime.EventsEmit(ctx, shellSendEvent)
	}
}

// TakePendingShellSend returns the paths received from the Explorer context menu
// and clears them, so each path is offered to the user once.
func (a *App) TakePendingShellSend() []string {
	a.shellSend.mu.Lock()
	defer a.shellSend.mu.Unlock()
	paths := a.shellSend.paths
	a.shellSend.paths = nil
	if paths == nil {
		return []string{}
	}
	return paths
}
