package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"croccoc/backend/discovery"
	"croccoc/backend/identity"
	"croccoc/backend/transfer"
)

// DangerCheckResult reports whether a filename requires a warning before opening.
type DangerCheckResult struct {
	Name      string `json:"name"`
	Dangerous bool   `json:"dangerous"`
}

// ManualPeerResult returns a validated direct LAN/hotspot endpoint.
type ManualPeerResult struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

func defaultProductDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		return "", identity.ErrStorageFailed
	}
	return filepath.Join(base, "CrocCoc"), nil
}

func (a *App) initProduct() error {
	a.productMu.Lock()
	defer a.productMu.Unlock()
	return a.initProductLocked()
}

func (a *App) initProductLocked() error {
	if a.identityMgr != nil && a.policyStore != nil && a.sendQueue != nil {
		return nil
	}
	dir := a.productDir
	if dir == "" {
		resolved, err := defaultProductDir()
		if err != nil {
			return err
		}
		dir = resolved
		a.productDir = dir
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return identity.ErrStorageFailed
	}
	if a.identityMgr == nil {
		mgr, err := identity.OpenManager(identity.Options{
			Path: filepath.Join(dir, "identity.json"),
		})
		if err != nil {
			return err
		}
		a.identityMgr = mgr
		a.discovery.SetVisibility(mgr.Identity().Visibility)
	}
	if a.policyStore == nil {
		store, err := transfer.OpenRuntimePolicyStore(filepath.Join(dir, "policy.json"))
		if err != nil {
			return err
		}
		a.policyStore = store
		a.notifications.applyPrefs(store.Get().Notifications)
		a.notifications.mu.Lock()
		a.notifications.quiet = func() bool { return store.Get().InQuietHours(time.Now()) }
		a.notifications.mu.Unlock()
	}
	if a.sendQueue == nil {
		queue, err := transfer.OpenSendQueue(filepath.Join(dir, "queue.json"), time.Now)
		if err != nil {
			return err
		}
		a.sendQueue = queue
	}
	// Clean stale text/staging subfolders older than 7 days (never touches active dirs).
	for _, stage := range []string{"text-stage", "outgoing"} {
		_, _ = transfer.CleanupStaleStaging(filepath.Join(dir, stage), transfer.StaleStagingTTL, time.Now(), nil)
	}
	return nil
}

func (a *App) ensureIdentity() (*identity.Manager, error) {
	a.productMu.Lock()
	defer a.productMu.Unlock()
	if err := a.initProductLocked(); err != nil {
		return nil, err
	}
	return a.identityMgr, nil
}

func (a *App) ensurePolicy() (*transfer.RuntimePolicyStore, error) {
	a.productMu.Lock()
	defer a.productMu.Unlock()
	if err := a.initProductLocked(); err != nil {
		return nil, err
	}
	return a.policyStore, nil
}

func (a *App) ensureQueue() (*transfer.SendQueue, error) {
	a.productMu.Lock()
	defer a.productMu.Unlock()
	if err := a.initProductLocked(); err != nil {
		return nil, err
	}
	return a.sendQueue, nil
}

// GetDeviceIdentity returns the non-secret public representation of this device.
func (a *App) GetDeviceIdentity() (identity.Identity, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.Identity{}, err
	}
	return mgr.Identity(), nil
}

// SetDeviceName updates and persists the human-readable device name.
func (a *App) SetDeviceName(name string) (identity.Identity, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.Identity{}, err
	}
	return mgr.SetDisplayName(name)
}

// SetVisibilityMode updates discovery visibility ("everyone" | "trusted" | "hidden").
func (a *App) SetVisibilityMode(mode string) (identity.Identity, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.Identity{}, err
	}
	id, err := mgr.SetVisibility(mode)
	if err != nil {
		return identity.Identity{}, err
	}
	a.discovery.SetVisibility(id.Visibility)
	a.applyPolicy(a.currentPolicy())
	return id, nil
}

// RotateDeviceIdentity replaces the local key and forces all peers to re-pair.
func (a *App) RotateDeviceIdentity() (identity.Identity, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.Identity{}, err
	}
	return mgr.RotateIdentity()
}

// CreatePairingChallenge emits an expiring signed challenge for mutual
// confirmation/QR. It names the addresses where the other device can confirm.
func (a *App) CreatePairingChallenge() (identity.PairingChallenge, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.PairingChallenge{}, err
	}
	a.startConnect()
	return mgr.CreatePairingChallengeWithHosts(identity.DefaultPairingTTL, a.pairingHosts())
}

// VerifyAndPairPeer verifies a signed pairing challenge from another device.
func (a *App) VerifyAndPairPeer(challengeJSON string) (identity.TrustedPeer, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.TrustedPeer{}, err
	}
	var challenge identity.PairingChallenge
	if len(challengeJSON) > 8192 || json.Unmarshal([]byte(challengeJSON), &challenge) != nil {
		return identity.TrustedPeer{}, identity.ErrInvalidInput
	}
	return mgr.VerifyAndPairPeer(challenge)
}

// RevalidateAndRepairPeer explicitly re-pairs a peer whose key changed.
func (a *App) RevalidateAndRepairPeer(challengeJSON string) (identity.TrustedPeer, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.TrustedPeer{}, err
	}
	var challenge identity.PairingChallenge
	if len(challengeJSON) > 8192 || json.Unmarshal([]byte(challengeJSON), &challenge) != nil {
		return identity.TrustedPeer{}, identity.ErrInvalidInput
	}
	return mgr.RevalidateAndRepair(challenge)
}

// ListPeers returns known trusted/blocked/imported peers sorted cleanly.
func (a *App) ListPeers() ([]identity.TrustedPeer, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return nil, err
	}
	return mgr.ListPeers(), nil
}

// SetPeerTrust updates manual Close Friend flag and granular permissions.
func (a *App) SetPeerTrust(deviceID string, closeFriend bool, perms identity.PeerPermissions) (identity.TrustedPeer, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.TrustedPeer{}, err
	}
	return mgr.SetPeerTrust(deviceID, closeFriend, perms)
}

// SetPeerBlocked toggles blocklist status and immediately revokes permissions.
func (a *App) SetPeerBlocked(deviceID string, blocked bool) (identity.TrustedPeer, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return identity.TrustedPeer{}, err
	}
	return mgr.SetPeerBlocked(deviceID, blocked)
}

// RemovePeer deletes a peer record.
func (a *App) RemovePeer(deviceID string) error {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return err
	}
	return mgr.RemovePeer(deviceID)
}

// ExportSettingsBundle returns JSON settings + peer directory with NO private keys.
func (a *App) ExportSettingsBundle() (string, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return "", err
	}
	raw, err := json.MarshalIndent(mgr.ExportBundle(), "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ImportSettingsBundle imports portable settings + peers requiring revalidation.
func (a *App) ImportSettingsBundle(rawJSON string) (int, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return 0, err
	}
	count, err := mgr.ImportBundleJSON([]byte(rawJSON))
	if err != nil {
		return 0, err
	}
	a.discovery.SetVisibility(mgr.Identity().Visibility)
	return count, nil
}

// GetRuntimePolicy returns cross-platform policy settings.
func (a *App) GetRuntimePolicy() (transfer.RuntimePolicy, error) {
	store, err := a.ensurePolicy()
	if err != nil {
		return transfer.RuntimePolicy{}, err
	}
	return store.Get(), nil
}

// SetRuntimePolicy validates, persists, and applies runtime policy settings.
func (a *App) SetRuntimePolicy(policy transfer.RuntimePolicy) (transfer.RuntimePolicy, error) {
	store, err := a.ensurePolicy()
	if err != nil {
		return transfer.RuntimePolicy{}, err
	}
	saved, err := store.Set(policy)
	if err != nil {
		return transfer.RuntimePolicy{}, err
	}
	a.notifications.applyPrefs(saved.Notifications)
	a.applyPolicy(saved)
	return saved, nil
}

// GetSendQueue returns queued items sorted by priority then FIFO creation order.
func (a *App) GetSendQueue() ([]transfer.QueueItem, error) {
	q, err := a.ensureQueue()
	if err != nil {
		return nil, err
	}
	return q.List(), nil
}

// EnqueueSendItems adds file/folder references for offline or multi-recipient send.
func (a *App) EnqueueSendItems(kind, label string, sourceRefs []string, recipients []transfer.QueueRecipient, priority int, keepCopy bool) (transfer.QueueItem, error) {
	q, err := a.ensureQueue()
	if err != nil {
		return transfer.QueueItem{}, err
	}
	item, err := q.Enqueue(kind, label, sourceRefs, recipients, priority, keepCopy)
	if err == nil {
		a.emitQueue()
		a.kickBackground()
	}
	return item, err
}

// EnqueueTextPayload stages bounded UTF-8 text/URL/contact and adds it to the queue.
func (a *App) EnqueueTextPayload(kind, title, body string, recipients []transfer.QueueRecipient, priority int) (transfer.QueueItem, error) {
	q, err := a.ensureQueue()
	if err != nil {
		return transfer.QueueItem{}, err
	}
	a.productMu.Lock()
	stageRoot := filepath.Join(a.productDir, "text-stage")
	a.productMu.Unlock()
	stagedPath, err := transfer.StageTextPayload(stageRoot, kind, title, body)
	if err != nil {
		return transfer.QueueItem{}, err
	}
	label := strings.TrimSpace(title)
	if label == "" {
		label = filepath.Base(stagedPath)
	}
	item, err := q.Enqueue(kind, label, []string{stagedPath}, recipients, priority, true)
	if err == nil {
		a.emitQueue()
		a.kickBackground()
	}
	return item, err
}

// UpdateQueueItem pauses, resumes, retries, cancels, deletes, or reprioritizes an item.
func (a *App) UpdateQueueItem(id, action string, priority int) (transfer.QueueItem, error) {
	q, err := a.ensureQueue()
	if err != nil {
		return transfer.QueueItem{}, err
	}
	item, err := q.UpdateAction(id, action, priority)
	if err != nil {
		return item, err
	}
	switch action {
	case "delete", "cancel", "pause":
		a.stopQueued(id)
		if action != "pause" {
			a.removeStaged(item.SourceRefs)
		}
	case "resume", "retry_now":
		a.kickBackground()
	}
	a.emitQueue()
	return item, nil
}

// PruneSendQueue removes expired and cancelled items from the queue.
func (a *App) PruneSendQueue() (int, error) {
	q, err := a.ensureQueue()
	if err != nil {
		return 0, err
	}
	count := q.PruneExpired()
	a.emitQueue()
	return count, nil
}

// SendTextPayload stages a text, URL, or vCard contact message and sends it
// through the existing transfer service. Never reads clipboard silently.
func (a *App) SendTextPayload(kind, title, body string) (string, error) {
	if _, err := a.ensurePolicy(); err != nil {
		return "", err
	}
	a.productMu.Lock()
	stageRoot := filepath.Join(a.productDir, "text-stage")
	a.productMu.Unlock()
	stagedPath, err := transfer.StageTextPayload(stageRoot, kind, title, body)
	if err != nil {
		return "", err
	}
	return a.StartSend([]string{stagedPath})
}

// CheckDangerousFile classifies a filename before opening so the UI warns the user.
func (a *App) CheckDangerousFile(name string) DangerCheckResult {
	return DangerCheckResult{
		Name:      filepath.Base(name),
		Dangerous: transfer.IsDangerousFileName(name),
	}
}

// ValidateManualPeer validates a manual IP/hotspot host:port entry.
func (a *App) ValidateManualPeer(address string) (ManualPeerResult, error) {
	host, port, err := discovery.ValidateManualPeer(address)
	if err != nil {
		return ManualPeerResult{}, err
	}
	return ManualPeerResult{Host: host, Port: port}, nil
}
