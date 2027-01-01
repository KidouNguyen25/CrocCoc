package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"croccoc/backend/identity"
	"croccoc/backend/smartzip"
	"croccoc/backend/transfer"
	"croccoc/backend/watchfolder"
)

const (
	maxPastedImage = 32 << 20
	zipTimeout     = 30 * time.Minute
)

// JunkResult is what smart ZIP would leave out.
type JunkResult struct {
	Entries int   `json:"entries"`
	Bytes   int64 `json:"bytes"`
}

// SmartZipResult is a staged archive that is ready to send.
type SmartZipResult struct {
	Path string `json:"path"`
	smartzip.Result
}

// DiagnosticCheck is one line of the connection check. Level is "ok", "warn" or
// "fail"; the interface translates ID and shows Detail as it is.
type DiagnosticCheck struct {
	ID     string `json:"id"`
	Level  string `json:"level"`
	Detail string `json:"detail"`
}

// SendToDevices queues files or folders for paired devices. The queue sends at
// once to devices that are online and later to the others.
func (a *App) SendToDevices(deviceIDs, paths []string, zip bool) (transfer.QueueItem, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return transfer.QueueItem{}, err
	}
	var recipients []transfer.QueueRecipient
	for _, id := range deviceIDs {
		peer, found := mgr.Peer(id)
		if !found || !usablePeer(peer) {
			return transfer.QueueItem{}, identity.ErrPeerNotFound
		}
		recipients = append(recipients, transfer.QueueRecipient{DeviceID: id, Label: peer.DisplayName})
	}
	if len(recipients) == 0 || len(paths) == 0 {
		return transfer.QueueItem{}, transfer.ErrInvalidInput
	}
	label := filepath.Base(paths[0])
	if len(paths) > 1 {
		label += " +" + strconv.Itoa(len(paths)-1)
	}
	if zip {
		archive, err := a.PrepareSmartZip(paths)
		if err != nil {
			return transfer.QueueItem{}, err
		}
		paths, label = []string{archive.Path}, filepath.Base(archive.Path)
	} else if _, err := transfer.InspectDroppedSources(paths); err != nil {
		return transfer.QueueItem{}, err
	}
	kind := transfer.QueueKindFile
	if info, err := os.Stat(paths[0]); err == nil && info.IsDir() {
		kind = transfer.QueueKindFolder
	}
	item, err := a.EnqueueSendItems(kind, label, paths, recipients, transfer.PriorityNormal, false)
	if err != nil {
		a.removeStaged(paths)
		return transfer.QueueItem{}, err
	}
	a.startConnect()
	return item, nil
}

// outgoingDir returns a new private folder for a file made by CrocCoc.
func (a *App) outgoingDir() (string, error) {
	if _, err := a.ensurePolicy(); err != nil {
		return "", err
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	dir := filepath.Join(a.outgoingRoot(), hex.EncodeToString(raw[:]))
	return dir, os.MkdirAll(dir, 0o700)
}

func (a *App) outgoingRoot() string {
	a.productMu.Lock()
	defer a.productMu.Unlock()
	return filepath.Join(a.productDir, "outgoing")
}

// removeStaged deletes files that CrocCoc made for a send that is over. Files
// of the user are never inside these folders.
func (a *App) removeStaged(paths []string) {
	outgoing := a.outgoingRoot()
	text := filepath.Join(filepath.Dir(outgoing), "text-stage")
	for _, path := range paths {
		dir := filepath.Dir(path)
		switch {
		case strings.EqualFold(filepath.Dir(dir), outgoing):
			_ = os.RemoveAll(dir)
		case strings.EqualFold(dir, text):
			_ = os.Remove(path)
		}
	}
}

// PrepareSmartZip packs the selection into one archive without build output,
// caches and version control folders.
func (a *App) PrepareSmartZip(paths []string) (SmartZipResult, error) {
	if len(paths) == 0 {
		return SmartZipResult{}, transfer.ErrInvalidInput
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return SmartZipResult{}, transfer.ErrInvalidInput
		}
	}
	dir, err := a.outgoingDir()
	if err != nil {
		return SmartZipResult{}, transfer.ErrResourceLimit
	}
	name := transfer.SafeFolderName(strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0])))
	if name == "" {
		name = "CrocCoc"
	}
	target := filepath.Join(dir, name+".zip")
	ctx, cancel := context.WithTimeout(context.Background(), zipTimeout)
	defer cancel()
	result, err := smartzip.Create(ctx, target, paths)
	if err != nil {
		_ = os.RemoveAll(dir)
		return SmartZipResult{}, transfer.ErrSourceUnavailable
	}
	return SmartZipResult{Path: target, Result: result}, nil
}

// CountJunk tells how much smart ZIP would save.
func (a *App) CountJunk(paths []string) (JunkResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	entries, bytes, err := smartzip.CountJunk(ctx, paths)
	if err != nil {
		return JunkResult{}, transfer.ErrSourceUnavailable
	}
	return JunkResult{Entries: entries, Bytes: bytes}, nil
}

// StagePastedImage stores a pasted screenshot as a file that can be sent.
func (a *App) StagePastedImage(encoded string) (string, error) {
	if len(encoded) == 0 || len(encoded) > maxPastedImage*4/3+4 {
		return "", transfer.ErrResourceLimit
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", transfer.ErrInvalidInput
	}
	extension := ""
	switch {
	case strings.HasPrefix(string(raw), "\x89PNG\r\n\x1a\n"):
		extension = ".png"
	case strings.HasPrefix(string(raw), "\xff\xd8\xff"):
		extension = ".jpg"
	default:
		return "", transfer.ErrInvalidInput
	}
	dir, err := a.outgoingDir()
	if err != nil {
		return "", transfer.ErrResourceLimit
	}
	path := filepath.Join(dir, "Screenshot "+time.Now().Format("2006-01-02 15-04-05")+extension)
	return path, os.WriteFile(path, raw, 0o600)
}

// PasteFiles returns files and folders copied in Explorer. It reads the
// clipboard only when the user pastes.
func (a *App) PasteFiles() []string {
	paths := platformClipboardFiles()
	if paths == nil {
		paths = []string{}
	}
	return paths
}

// applyWatchFolder starts, moves or stops the folder that sends new files to
// one device.
func (a *App) applyWatchFolder(policy transfer.RuntimePolicy) {
	dir, peerID := policy.WatchDir, policy.WatchPeerID
	if dir == "" || peerID == "" {
		dir, peerID = "", ""
	}
	c := &a.connect
	c.watch.Lock()
	defer c.watch.Unlock()
	c.mu.Lock()
	if !c.running || (c.watchedDir == dir && c.watchedPeer == peerID) {
		c.mu.Unlock()
		return
	}
	old := c.watcher
	c.watcher, c.watchedDir, c.watchedPeer = nil, dir, peerID
	c.mu.Unlock()
	old.Close()
	if dir == "" {
		return
	}
	watcher := watchfolder.Start(dir, func(paths []string) {
		if item, err := a.SendToDevices([]string{peerID}, paths, false); err == nil {
			a.emitEvent(watchedEvent, item)
		} else {
			a.emitEvent(watchFailed, err.Error())
		}
	})
	c.mu.Lock()
	if c.running && c.watchedDir == dir && c.watchedPeer == peerID {
		c.watcher, watcher = watcher, nil
	}
	c.mu.Unlock()
	watcher.Close()
}

// RunDiagnostics checks everything a transfer needs and reports each part.
func (a *App) RunDiagnostics() []DiagnosticCheck {
	var checks []DiagnosticCheck
	add := func(id, level, detail string) {
		checks = append(checks, DiagnosticCheck{ID: id, Level: level, Detail: detail})
	}
	info := a.transfers.GetCrocInfo()
	if info.Available {
		add("engine", "ok", "Croc "+info.Version)
	} else {
		add("engine", "fail", info.Message)
	}

	relay, _, _, _ := resolveRelayConfig()
	if engine, ok := a.transfers.(interface {
		RelayConfiguration() (string, string, bool)
	}); ok {
		relay, _, _ = engine.RelayConfiguration()
	}
	started := time.Now()
	if conn, err := net.DialTimeout("tcp", relay, 5*time.Second); err == nil {
		_ = conn.Close()
		add("relay", "ok", relay+" · "+strconv.FormatInt(time.Since(started).Milliseconds(), 10)+" ms")
	} else {
		add("relay", "fail", relay)
	}

	if addresses := lanAddresses(); len(addresses) > 0 {
		add("network", "ok", strings.Join(addresses[:min(3, len(addresses))], ", "))
	} else {
		add("network", "warn", "")
	}

	c := &a.connect
	c.mu.Lock()
	server, lan, online := c.ring, c.relay, len(c.online)
	ringFailed := c.ringErr != nil
	c.mu.Unlock()
	switch {
	case server != nil:
		add("ring", "ok", "TCP "+strconv.Itoa(server.Port()))
	case ringFailed:
		add("ring", "fail", "TCP "+strconv.Itoa(c.ringPort))
	default:
		add("ring", "warn", "")
	}
	if lan != nil {
		add("lanRelay", "ok", "TCP "+strconv.Itoa(lan.Port()))
	} else {
		add("lanRelay", "warn", "")
	}
	paired := 0
	if mgr, err := a.ensureIdentity(); err == nil {
		paired = len(mgr.ListPeers())
	}
	level := "ok"
	if online == 0 {
		level = "warn"
	}
	add("devices", level, strconv.Itoa(online)+"/"+strconv.Itoa(paired))

	dir, err := a.organizedDir("", "")
	if err == nil {
		err = transfer.CheckReceiveDestinationEligibility(dir)
	}
	if err == nil {
		add("receiveDir", "ok", dir)
	} else {
		add("receiveDir", "fail", dir)
	}
	return checks
}
