package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"croccoc/backend/identity"
	"croccoc/backend/ring"
	"croccoc/backend/stats"
	"croccoc/backend/transfer"
)

const (
	routeSender   = "sender"
	routeReceiver = "receiver"
	routeDefault  = "default"

	finishDelay = 60 * time.Second

	offlineRetry = time.Minute
	busyRetry    = 5 * time.Second
)

// relaySessions is the part of the engine that can use a relay other than the
// configured one.
type relaySessions interface {
	StartSendWith(paths []string, options transfer.SessionOptions) (string, error)
	StartReceiveWith(code, outputDir string, options transfer.SessionOptions) (string, error)
	WaitSendReady(ctx context.Context, transferID string) error
}

// relayJoinDelay lets the sender enter the relay room first. The worker reports
// just before it connects.
const relayJoinDelay = 300 * time.Millisecond

// StartedTransfer describes a session that did not start from a button press in
// the send or receive form.
type StartedTransfer struct {
	TransferID string `json:"transferID"`
	Direction  string `json:"direction"`
	PeerID     string `json:"peerID"`
	PeerName   string `json:"peerName"`
	Route      string `json:"route"`
	Label      string `json:"label"`
}

type transferLink struct {
	StartedTransfer
	queueID    string
	code       string
	receiveDir string
	announced  bool
}

type transferTrack struct {
	state     transfer.State
	sent      bool
	startedAt time.Time
	bytes     int64
}

func (a *App) atCapacity() bool {
	active, ok := a.transfers.(interface {
		ActiveTransferSnapshots() []transfer.SessionSnapshot
	})
	return ok && len(active.ActiveTransferSnapshots()) >= a.currentPolicy().EffectiveConcurrency(false)
}

// defaultReceiveDir is the folder for transfers that start without a dialog.
func (a *App) defaultReceiveDir() (string, error) {
	if dir := a.currentPolicy().DefaultReceiveDir; dir != "" {
		return dir, nil
	}
	downloads, err := platformDownloadsDir()
	if err != nil {
		return "", transfer.ErrUnsupportedDestination
	}
	return filepath.Join(downloads, "CrocCoc"), nil
}

// GetReceiveDir returns the folder used when the user has not chosen one.
func (a *App) GetReceiveDir() (string, error) { return a.defaultReceiveDir() }

// organizedDir adds the sub folder chosen in the settings. The base folder must
// exist unless it is the default one.
func (a *App) organizedDir(base, peerName string) (string, error) {
	create := false
	if base == "" {
		dir, err := a.defaultReceiveDir()
		if err != nil {
			return "", err
		}
		base, create = dir, true
	}
	sub := ""
	switch a.currentPolicy().OrganizeMode {
	case transfer.OrganizeDate:
		sub = time.Now().Format("2006-01-02")
	case transfer.OrganizeDevice:
		sub = transfer.SafeFolderName(peerName)
	}
	if sub == "" && !create {
		return base, nil
	}
	if !create {
		if info, err := os.Stat(base); err != nil || !info.IsDir() {
			return "", transfer.ErrUnsupportedDestination
		}
	}
	dir := filepath.Join(base, sub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", transfer.ErrUnsupportedDestination
	}
	return dir, nil
}

func (a *App) rememberReceiveDir(id, dir string) {
	a.connect.links.Lock()
	defer a.connect.links.Unlock()
	if link := a.connect.linkByID[id]; link != nil {
		link.receiveDir = dir
		return
	}
	a.connect.linkByID[id] = &transferLink{StartedTransfer: StartedTransfer{TransferID: id}, receiveDir: dir}
}

// OpenReceivedFolder shows the folder of a finished receive in Explorer.
func (a *App) OpenReceivedFolder(transferID string) error {
	link := a.linkFor(transferID)
	if link.receiveDir == "" {
		return transfer.ErrInvalidInput
	}
	return platformOpenFolder(link.receiveDir)
}

// GetStartedTransfers returns device transfers of this run for a UI that loads
// after they started.
func (a *App) GetStartedTransfers() []StartedTransfer {
	a.connect.links.Lock()
	defer a.connect.links.Unlock()
	result := []StartedTransfer{}
	for id, link := range a.connect.linkByID {
		if update := a.GetTransferSnapshot(id); link.announced && update != nil && !transfer.IsTerminal(update.State) {
			result = append(result, link.StartedTransfer)
		}
	}
	return result
}

// startLinked starts a session and connects it to a device before any of its
// events are handled.
func (a *App) startLinked(link *transferLink, start func(relaySessions) (string, error)) (string, error) {
	engine, ok := a.transfers.(relaySessions)
	if !ok {
		return "", transfer.ErrNotIntegrated
	}
	a.connect.links.Lock()
	id, err := a.startSession(func() (string, error) { return start(engine) })
	if err == nil {
		link.TransferID, link.announced = id, true
		a.connect.linkByID[id] = link
	}
	a.connect.links.Unlock()
	if err != nil {
		return "", err
	}
	a.emitEvent(startedEvent, link.StartedTransfer)
	return id, nil
}

// acceptOffer joins a transfer that a paired device offers. It returns an error
// code for the other device, or "" when the session has started.
func (a *App) acceptOffer(ctx context.Context, peer identity.TrustedPeer, remoteIP string, request ring.Request) string {
	var options transfer.SessionOptions
	switch request.Relay {
	case routeSender:
		if !a.currentPolicy().LanDirect || !probeTCP(ctx, remoteIP, request.RelayPort) {
			return "RELAY_UNREACHABLE"
		}
		options = transfer.SessionOptions{
			RelayAddress:  net.JoinHostPort(remoteIP, strconv.Itoa(request.RelayPort)),
			RelayPassword: request.RelayPassword,
		}
	case routeReceiver:
		own, ok := a.ownRelay()
		if !ok {
			return "RELAY_UNREACHABLE"
		}
		options = own
	case routeDefault:
		if a.currentPolicy().RouteMode == transfer.RouteP2POnly {
			return "RELAY_UNREACHABLE"
		}
	default:
		return "FAILED"
	}
	if a.atCapacity() {
		return "BUSY"
	}
	dir, err := a.organizedDir("", peer.DisplayName)
	if err != nil {
		return "FAILED"
	}
	link := &transferLink{receiveDir: dir, code: request.Code, StartedTransfer: StartedTransfer{
		Direction: "receive", PeerID: peer.DeviceID, PeerName: peer.DisplayName,
		Route: request.Relay, Label: cleanLabel(request.Label),
	}}
	_, err = a.startLinked(link, func(engine relaySessions) (string, error) {
		return engine.StartReceiveWith(request.Code, dir, options)
	})
	switch {
	case errors.Is(err, transfer.ErrBusy):
		return "BUSY"
	case err != nil:
		return "FAILED"
	}
	return ""
}

func cleanLabel(label string) string {
	label = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, label)
	if runes := []rune(label); len(runes) > 120 {
		label = string(runes[:120])
	}
	return label
}

// ownRelay is the LAN relay of this computer as seen from this computer.
func (a *App) ownRelay() (transfer.SessionOptions, bool) {
	a.connect.mu.Lock()
	defer a.connect.mu.Unlock()
	if a.connect.relay == nil {
		return transfer.SessionOptions{}, false
	}
	return transfer.SessionOptions{
		RelayAddress:  net.JoinHostPort("127.0.0.1", strconv.Itoa(a.connect.relay.Port())),
		RelayPassword: a.connect.relayPassword,
	}, true
}

// sendToPeer starts a send and hands its code to the device over the ring. The
// session belongs to the queue item until it ends.
func (a *App) sendToPeer(ctx context.Context, peer identity.TrustedPeer, item transfer.QueueItem) error {
	address := a.peerAddress(peer)
	if address == "" {
		return errPeerOffline
	}
	policy := a.currentPolicy()
	own, hosting := a.ownRelay()
	probePort := 0
	if hosting && policy.LanDirect {
		_, port, _ := net.SplitHostPort(own.RelayAddress)
		probePort, _ = strconv.Atoi(port)
	}
	status, err := a.pingPeer(ctx, peer, address, probePort)
	if err != nil {
		if errors.Is(err, ring.ErrUnreachable) {
			return errPeerOffline
		}
		return err
	}
	if status.Busy {
		return errPeerBusy
	}
	target, _ := ring.Address(address)
	host, _, _ := net.SplitHostPort(target)
	offer := ring.Request{Type: ring.TypeOffer, Relay: routeDefault, Count: len(item.SourceRefs), Label: cleanLabel(item.Label)}
	var options transfer.SessionOptions
	switch {
	case probePort > 0 && status.Reachable:
		options = own
		offer.Relay, offer.RelayPort, offer.RelayPassword = routeSender, probePort, own.RelayPassword
	case policy.LanDirect && status.Relay != nil && probeTCP(ctx, host, status.Relay.Port):
		options = transfer.SessionOptions{
			RelayAddress:  net.JoinHostPort(host, strconv.Itoa(status.Relay.Port)),
			RelayPassword: status.Relay.Password,
		}
		offer.Relay = routeReceiver
	case policy.RouteMode == transfer.RouteP2POnly:
		return errNoLANRoute
	}
	link := &transferLink{StartedTransfer: StartedTransfer{
		Direction: "send", PeerID: peer.DeviceID, PeerName: peer.DisplayName, Route: offer.Relay, Label: item.Label,
	}}
	id, err := a.startLinked(link, func(engine relaySessions) (string, error) {
		return engine.StartSendWith(item.SourceRefs, options)
	})
	if err != nil {
		return err
	}
	if update := a.GetTransferSnapshot(id); update != nil {
		offer.Code = update.ConnectionCode
	}
	if offer.Code == "" {
		return a.abandonSend(id, ring.ErrProtocol)
	}
	if err := a.transfers.(relaySessions).WaitSendReady(ctx, id); err != nil {
		return a.abandonSend(id, err)
	}
	time.Sleep(relayJoinDelay)
	queue, err := a.ensureQueue()
	if err != nil {
		return a.abandonSend(id, err)
	}
	// From here on the end of the session decides the queue item. Before, this
	// function reports every failure. The user may have stopped the item while
	// the session was starting; stopQueued could not see it then.
	a.connect.links.Lock()
	wanted := queue.IsSending(item.ID)
	if wanted {
		link.code, link.queueID = offer.Code, item.ID
	}
	a.connect.links.Unlock()
	if !wanted {
		return a.abandonSend(id, errQueueStopped)
	}
	if _, err := a.callPeer(ctx, peer, address, offer); err != nil {
		return a.abandonSend(id, err)
	}
	// Stopped while the offer was on its way: the other device may have got the
	// end of the session before the offer.
	a.connect.links.Lock()
	sent := *link
	a.connect.links.Unlock()
	if sent.queueID == "" {
		go a.reportEnd(sent)
		return errQueueStopped
	}
	return nil
}

// abandonSend cancels a send whose code never reached the other device. The
// caller reports the error to the queue, so the session is unlinked first.
func (a *App) abandonSend(id string, cause error) error {
	a.connect.links.Lock()
	if link := a.connect.linkByID[id]; link != nil {
		link.queueID = ""
	}
	a.connect.links.Unlock()
	_, _ = a.transfers.CancelTransfer(id)
	return cause
}

// endedByPeer stops the transfer that the other device declined or stopped. The
// engine does not notice that on its own and would keep waiting.
func (a *App) endedByPeer(deviceID, code string) {
	if code == "" {
		return
	}
	var ended []string
	a.connect.links.Lock()
	for id, link := range a.connect.linkByID {
		if link.PeerID == deviceID && link.code == code {
			link.code = "" // the other device knows already
			ended = append(ended, id)
		}
	}
	a.connect.links.Unlock()
	for _, id := range ended {
		_, _ = a.transfers.CancelTransfer(id)
	}
}

// reportEnd tells the other device that this side stopped the transfer. The
// engine alone leaves it waiting, for example on an open question to its user.
func (a *App) reportEnd(link transferLink) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return
	}
	peer, found := mgr.Peer(link.PeerID)
	if !found {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = a.callPeer(ctx, peer, a.peerAddress(peer), ring.Request{Type: ring.TypeEnd, Code: link.code})
}

// dispatchQueue starts ready items. Sources are locked by a running send, so
// one item goes to its devices one after the other.
func (a *App) dispatchQueue() {
	c := &a.connect
	c.dispatch.Lock()
	defer c.dispatch.Unlock()
	queue, err := a.ensureQueue()
	if err != nil {
		return
	}
	mgr, err := a.ensureIdentity()
	if err != nil {
		return
	}
	changed := false
	for !a.atCapacity() {
		item, ok := queue.NextReady()
		if !ok || !queue.MarkSending(item.ID) {
			break
		}
		changed = true
		cause := errPeerOffline
		for _, recipient := range item.Recipients {
			if recipient.State == transfer.QueueStateCompleted || recipient.State == transfer.QueueStateCancelled {
				continue
			}
			peer, found := mgr.Peer(recipient.DeviceID)
			if !found || !usablePeer(peer) {
				_, _ = queue.UpdateRecipient(item.ID, recipient.DeviceID, transfer.QueueStateCancelled, identity.ErrPeerNotFound.Error())
				continue
			}
			if !queue.IsSending(item.ID) {
				cause = errQueueStopped
				break
			}
			// Set before the send, because a small file can be complete on return.
			_, _ = queue.UpdateRecipient(item.ID, recipient.DeviceID, transfer.QueueStateSending, "")
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			sendErr := a.sendToPeer(ctx, peer, item)
			cancel()
			if sendErr == nil {
				cause = nil
				break
			}
			_, _ = queue.UpdateRecipient(item.ID, recipient.DeviceID, transfer.QueueStatePending, sendErr.Error())
			if !errors.Is(sendErr, errPeerOffline) {
				cause = sendErr
			}
			if errors.Is(sendErr, errQueueStopped) {
				break
			}
		}
		switch {
		case cause == nil, errors.Is(cause, errQueueStopped):
		case errors.Is(cause, errPeerOffline):
			queue.ReturnToPending(item.ID, offlineRetry)
		case errors.Is(cause, errPeerBusy), errors.Is(cause, transfer.ErrBusy), errors.Is(cause, identity.ErrRateLimited):
			queue.ReturnToPending(item.ID, busyRetry)
		default:
			_, _ = queue.RecordAttemptFailed(item.ID, cause.Error())
		}
	}
	if changed {
		a.emitQueue()
	}
}

func (a *App) emitQueue() {
	if items, err := a.GetSendQueue(); err == nil {
		a.emitEvent(queueEvent, items)
	}
}

// stopQueued cancels the running session of an item that the user stopped.
func (a *App) stopQueued(queueID string) {
	a.connect.links.Lock()
	var running []string
	for id, link := range a.connect.linkByID {
		if link.queueID == queueID {
			link.queueID = ""
			running = append(running, id)
		}
	}
	a.connect.links.Unlock()
	for _, id := range running {
		_, _ = a.transfers.CancelTransfer(id)
	}
}

// finishQueued records the outcome of one device and frees the item for the next.
func (a *App) finishQueued(link transferLink, update transfer.Update, reachedPayload bool) {
	queue, err := a.ensureQueue()
	if err != nil {
		return
	}
	switch {
	case update.State == transfer.Completed:
		_, _ = queue.UpdateRecipient(link.queueID, link.PeerID, transfer.QueueStateCompleted, "")
	case update.State == transfer.Cancelled:
		_, _ = queue.UpdateRecipient(link.queueID, link.PeerID, transfer.QueueStateCancelled, "")
	case !reachedPayload:
		// Declined or ignored on the other side. Do not ask again.
		_, _ = queue.UpdateRecipient(link.queueID, link.PeerID, transfer.QueueStateCancelled, errNotAccepted.Error())
	default:
		reason := transfer.ErrTransferFailed.Error()
		if update.Error != nil {
			reason = update.Error.Code + ": " + update.Error.Message
		}
		_, _ = queue.UpdateRecipient(link.queueID, link.PeerID, transfer.QueueStateFailed, reason)
		_, _ = queue.RecordAttemptFailed(link.queueID, reason)
	}
	queue.ReturnToPending(link.queueID, 0)
	for _, item := range queue.List() {
		if item.ID == link.queueID && (item.State == transfer.QueueStateCompleted || item.State == transfer.QueueStateCancelled) {
			a.removeStaged(item.SourceRefs)
		}
	}
	a.emitQueue()
	a.kickBackground()
}

// observeTransfer follows every session for the background features. It runs on
// the engine's event path, so slow work moves to another goroutine.
func (a *App) observeTransfer(update transfer.Update) {
	if update.TransferID == "" {
		return
	}
	c := &a.connect
	c.observed.Lock()
	track := c.tracks[update.TransferID]
	if track == nil {
		if transfer.IsTerminal(update.State) {
			c.observed.Unlock()
			return
		}
		track = &transferTrack{}
		c.tracks[update.TransferID] = track
	}
	if update.ConnectionCode != "" {
		track.sent = true
	}
	if total, err := strconv.ParseInt(update.BytesTotal, 10, 64); err == nil {
		track.bytes = total
	}
	changed := track.state != update.State
	track.state = update.State
	if changed && update.State == transfer.Transferring {
		track.startedAt = time.Now()
	}
	finished := *track
	terminal := transfer.IsTerminal(update.State)
	if terminal {
		delete(c.tracks, update.TransferID)
	}
	moving, open := 0, len(c.tracks)
	for _, other := range c.tracks {
		if other.state == transfer.Transferring || other.state == transfer.Finalizing {
			moving++
		}
	}
	c.observed.Unlock()
	if !changed {
		return
	}
	a.setKeepAwake(moving > 0 && a.currentPolicy().KeepAwake)
	switch {
	case update.State == transfer.AwaitingAcceptance:
		go a.receiveOffered(update)
	case terminal:
		go a.sessionEnded(update, finished, open)
	default:
		a.CancelFinishAction()
	}
}

func (a *App) linkFor(id string) transferLink {
	a.connect.links.Lock()
	defer a.connect.links.Unlock()
	if link := a.connect.linkByID[id]; link != nil {
		return *link
	}
	return transferLink{}
}

func (a *App) receiveOffered(update transfer.Update) {
	link := a.linkFor(update.TransferID)
	if link.PeerID != "" && update.ReceiveOffer != nil && a.mayAutoReceive(link.PeerID, *update.ReceiveOffer) {
		if ok, err := a.DecideReceive(update.TransferID, update.ReceiveOffer.OfferID, true); ok && err == nil {
			return
		}
	}
	a.notifications.send(update)
}

// mayAutoReceive decides on the real offer of the session, not on what the
// other device announced before.
func (a *App) mayAutoReceive(deviceID string, offer transfer.ReceiveOffer) bool {
	mgr, err := a.ensureIdentity()
	if err != nil || a.currentPolicy().InQuietHours(time.Now()) {
		return false
	}
	peer, found := mgr.Peer(deviceID)
	if !found || !usablePeer(peer) || !peer.CloseFriend || !peer.Permissions.AutoReceive {
		return false
	}
	total := int64(0)
	for _, item := range offer.Items {
		if transfer.IsDangerousFileName(item.Path) {
			return false
		}
		if item.Type != "directory" {
			size, err := strconv.ParseInt(item.SizeBytes, 10, 64)
			if err != nil {
				return false
			}
			total += size
		}
	}
	limit := peer.Permissions.MaxAutoBytes
	return limit <= 0 || total <= limit
}

func (a *App) sessionEnded(update transfer.Update, track transferTrack, open int) {
	// The queue event makes the UI read the totals again, so they come first.
	if update.State != transfer.Cancelled {
		event := stats.Event{Sent: track.sent, OK: update.State == transfer.Completed, Bytes: track.bytes, At: time.Now()}
		if elapsed := time.Since(track.startedAt); !track.startedAt.IsZero() && elapsed >= time.Second {
			event.BytesPerSecond = int64(float64(track.bytes) / elapsed.Seconds())
		}
		if store := a.statsStore(); store != nil {
			_ = store.Record(event)
		}
	}
	link := a.linkFor(update.TransferID)
	if link.queueID != "" {
		a.finishQueued(link, update, !track.startedAt.IsZero())
	}
	stopped := update.State == transfer.Cancelled || link.Direction == "receive" && update.State != transfer.Completed
	if stopped && link.PeerID != "" && link.code != "" {
		go a.reportEnd(link)
	}
	if update.State == transfer.Completed && open == 0 {
		a.startFinishCountdown()
	}
}

// statsStore is nil until the product folder is known.
func (a *App) statsStore() *stats.Store {
	a.productMu.Lock()
	dir := a.productDir
	a.productMu.Unlock()
	if dir == "" {
		return nil
	}
	a.connect.observed.Lock()
	defer a.connect.observed.Unlock()
	if a.connect.stats == nil {
		a.connect.stats = stats.Open(filepath.Join(dir, "stats.json"))
	}
	return a.connect.stats
}

// GetTransferStats returns totals without names, codes or devices.
func (a *App) GetTransferStats() (stats.Snapshot, error) {
	if _, err := a.ensurePolicy(); err != nil {
		return stats.Snapshot{}, err
	}
	return a.statsStore().Snapshot(time.Now()), nil
}

// ResetTransferStats clears the totals.
func (a *App) ResetTransferStats() error {
	if _, err := a.ensurePolicy(); err != nil {
		return err
	}
	return a.statsStore().Reset()
}

func (a *App) setKeepAwake(on bool) {
	a.connect.observed.Lock()
	defer a.connect.observed.Unlock()
	if a.connect.awake != on {
		a.connect.awake = on
		platformKeepAwake(on)
	}
}

// startFinishCountdown runs the chosen action once, after a delay in which the
// user can stop it. The setting returns to "none" afterwards.
func (a *App) startFinishCountdown() {
	action := a.currentPolicy().FinishAction
	if action == transfer.FinishNone {
		return
	}
	queue, err := a.ensureQueue()
	if err != nil {
		return
	}
	for _, item := range queue.List() {
		if item.State == transfer.QueueStateSending {
			return
		}
	}
	c := &a.connect
	c.observed.Lock()
	if c.finish != nil {
		c.finish.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(finishDelay, func() {
		c.observed.Lock()
		current := c.finish == timer
		if current {
			c.finish = nil
		}
		c.observed.Unlock()
		if !current {
			return
		}
		a.emitEvent(finishEvent, map[string]any{"active": false})
		policy := a.currentPolicy()
		policy.FinishAction = transfer.FinishNone
		if _, err := a.SetRuntimePolicy(policy); err == nil {
			platformFinish(action)
		}
	})
	c.finish = timer
	c.observed.Unlock()
	a.emitEvent(finishEvent, map[string]any{"active": true, "action": action, "seconds": int(finishDelay.Seconds())})
}

// CancelFinishAction stops a running countdown.
func (a *App) CancelFinishAction() {
	c := &a.connect
	c.observed.Lock()
	timer := c.finish
	c.finish = nil
	c.observed.Unlock()
	if timer != nil {
		timer.Stop()
		a.emitEvent(finishEvent, map[string]any{"active": false})
	}
}
