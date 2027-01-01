// Package watchfolder polls a directory and reports newly settled files.
package watchfolder

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultInterval = 2 * time.Second
	defaultSettle   = 3 * time.Second
)

var ignoredExts = map[string]struct{}{
	".tmp":        {},
	".part":       {},
	".partial":    {},
	".crdownload": {},
	".download":   {},
}

type fileState struct {
	size     int64
	modTime  time.Time
	stableAt time.Time
	reported bool
}

// Watcher polls a folder for settled new or modified files.
type Watcher struct {
	dir           string
	interval      time.Duration
	settle        time.Duration
	onReady       func([]string)
	firstScanDone bool
	files         map[string]fileState

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// Start begins polling dir every 2 seconds and calls onReady with sorted paths
// of files whose size and modification time remain unchanged for 3 seconds.
func Start(dir string, onReady func(paths []string)) *Watcher {
	return start(dir, defaultInterval, defaultSettle, onReady)
}

func start(dir string, interval, settle time.Duration, onReady func([]string)) *Watcher {
	if interval <= 0 {
		interval = time.Millisecond
	}
	w := &Watcher{
		dir:      dir,
		interval: interval,
		settle:   settle,
		onReady:  onReady,
		files:    make(map[string]fileState),
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}

	// Baseline pre-existing files synchronously so files written right after Start are detected.
	w.scan()
	go w.loop()
	return w
}

// Close stops polling and waits until the background goroutine and any active callback return.
// Close may be called multiple times.
func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
	<-w.doneCh
}

func (w *Watcher) loop() {
	defer close(w.doneCh)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-w.stopCh:
			return
		case <-ticker.C:
			w.scan()
		}
	}
}

func (w *Watcher) scan() {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}

	now := time.Now()
	seen := make(map[string]struct{}, len(entries))
	var ready []string

	for _, d := range entries {
		name := d.Name()
		if isIgnoredName(name) || d.IsDir() || !d.Type().IsRegular() {
			continue
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}

		fullPath := filepath.Join(w.dir, name)
		seen[fullPath] = struct{}{}

		if !w.firstScanDone {
			w.files[fullPath] = fileState{
				size:     info.Size(),
				modTime:  info.ModTime(),
				stableAt: now,
				reported: true,
			}
			continue
		}

		st, exists := w.files[fullPath]
		if !exists || info.Size() != st.size || !info.ModTime().Equal(st.modTime) {
			w.files[fullPath] = fileState{
				size:     info.Size(),
				modTime:  info.ModTime(),
				stableAt: now,
				reported: false,
			}
			continue
		}

		if !st.reported && now.Sub(st.stableAt) >= w.settle && canOpenForRead(fullPath) {
			st.reported = true
			w.files[fullPath] = st
			ready = append(ready, fullPath)
		}
	}

	for p := range w.files {
		if _, ok := seen[p]; !ok {
			delete(w.files, p)
		}
	}

	if !w.firstScanDone {
		w.firstScanDone = true
		return
	}

	if len(ready) == 0 || w.onReady == nil {
		return
	}
	sort.Strings(ready)

	select {
	case <-w.stopCh:
		return
	default:
		w.onReady(ready)
	}
}

func isIgnoredName(name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
		return true
	}
	_, ignored := ignoredExts[strings.ToLower(filepath.Ext(name))]
	return ignored
}

func canOpenForRead(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
