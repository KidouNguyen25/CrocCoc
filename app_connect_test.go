//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"croccoc/backend/identity"
	"croccoc/backend/transfer"
)

// fakeEngine records sessions and lets a test drive their state.
type fakeEngine struct {
	transfer.EngineController
	name string
	sink func(transfer.Update)

	mu       sync.Mutex
	next     int
	sessions map[string]*fakeSession
	started  chan *fakeSession
	accepted chan string

	ready  func(id string) error // runs while a send waits for the relay
	joined func()                // runs while a receive starts
}

type fakeSession struct {
	id, code, dir string
	paths         []string
	options       transfer.SessionOptions
	state         transfer.State
}

func newFakeEngine(name string) *fakeEngine {
	return &fakeEngine{
		name: name, sessions: make(map[string]*fakeSession),
		started: make(chan *fakeSession, 16), accepted: make(chan string, 16),
	}
}

func (f *fakeEngine) GetCrocInfo() transfer.CrocInfo { return transfer.CrocInfo{Available: true} }
func (f *fakeEngine) Shutdown()                      {}

func (f *fakeEngine) begin(session *fakeSession) string {
	f.mu.Lock()
	f.next++
	session.id, session.state = f.name+"-"+strconv.Itoa(f.next), transfer.WaitingForPeer
	f.sessions[session.id] = session
	f.mu.Unlock()
	f.sink(transfer.Update{TransferID: session.id, State: transfer.WaitingForPeer, ConnectionCode: session.code})
	f.started <- session
	return session.id
}

func (f *fakeEngine) StartSendWith(paths []string, options transfer.SessionOptions) (string, error) {
	return f.begin(&fakeSession{paths: paths, options: options, code: "code-" + f.name}), nil
}

func (f *fakeEngine) StartReceiveWith(code, dir string, options transfer.SessionOptions) (string, error) {
	id := f.begin(&fakeSession{dir: dir, options: options})
	if f.joined != nil {
		f.joined()
	}
	return id, nil
}

func (f *fakeEngine) WaitSendReady(_ context.Context, id string) error {
	if f.ready != nil {
		return f.ready(id)
	}
	return nil
}

func (f *fakeEngine) GetTransferUpdate(id string) (transfer.Update, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session := f.sessions[id]
	if session == nil {
		return transfer.Update{}, false
	}
	return transfer.Update{TransferID: id, State: session.state, ConnectionCode: session.code}, true
}

func (f *fakeEngine) ActiveTransferSnapshots() []transfer.SessionSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	var active []transfer.SessionSnapshot
	for id, session := range f.sessions {
		if !transfer.IsTerminal(session.state) {
			active = append(active, transfer.SessionSnapshot{TransferID: id, State: session.state})
		}
	}
	return active
}

func (f *fakeEngine) DecideReceive(id, _ string, accept bool) (bool, error) {
	if accept {
		f.accepted <- id
	}
	return true, nil
}

func (f *fakeEngine) CancelTransfer(id string) (bool, error) {
	f.advance(id, transfer.Cancelled, nil)
	return true, nil
}

func (f *fakeEngine) advance(id string, state transfer.State, offer *transfer.ReceiveOffer) {
	f.mu.Lock()
	f.sessions[id].state = state
	f.mu.Unlock()
	f.sink(transfer.Update{TransferID: id, State: state, ReceiveOffer: offer, BytesTotal: "3"})
}

func startTestApp(t *testing.T, name string, engine transfer.Service) *App {
	t.Helper()
	app := newApp(engine)
	startApp(t, app, name)
	return app
}

func startApp(t *testing.T, app *App, name string) {
	t.Helper()
	engine := app.transfers
	app.productDir = t.TempDir()
	app.connect.ringPort = 0
	app.connect.relayPort = 48121
	if fake, ok := engine.(*fakeEngine); ok {
		fake.sink = app.emitTransferUpdate
	}
	if _, err := app.SetDeviceName(name); err != nil {
		t.Fatal(err)
	}
	policy := transfer.DefaultRuntimePolicy()
	policy.DefaultReceiveDir = t.TempDir()
	if _, err := app.SetRuntimePolicy(policy); err != nil {
		t.Fatal(err)
	}
	app.startBackground()
	t.Cleanup(app.shutdown)
}

func pairTestApps(t *testing.T, sender, receiver *App) (receiverID, senderID string) {
	t.Helper()
	challenge, err := receiver.CreatePairingChallenge()
	if err != nil {
		t.Fatal(err)
	}
	if len(challenge.Hosts) == 0 {
		t.Skip("no private IPv4 address on this computer")
	}
	payload, _ := json.Marshal(challenge)
	result, err := sender.PairFromPayload(string(payload))
	if err != nil || !result.Mutual {
		t.Fatalf("pairing: %+v %v", result, err)
	}
	peers, err := receiver.ListPeers()
	if err != nil || len(peers) != 1 {
		t.Fatalf("the other device did not store this one: %+v %v", peers, err)
	}
	return result.Peer.DeviceID, peers[0].DeviceID
}

func waitFor(t *testing.T, what string, limit time.Duration, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func nextSession(t *testing.T, engine *fakeEngine) *fakeSession {
	t.Helper()
	select {
	case session := <-engine.started:
		return session
	case <-time.After(15 * time.Second):
		t.Fatalf("no session on %s", engine.name)
		return nil
	}
}

func queueState(t *testing.T, app *App, id string) string {
	t.Helper()
	items, err := app.GetSendQueue()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == id {
			return item.State
		}
	}
	return ""
}

func TestPairedDevicesSendTextFindAndTransfer(t *testing.T) {
	pcEngine, laptopEngine := newFakeEngine("pc"), newFakeEngine("laptop")
	pc, laptop := startTestApp(t, "PC", pcEngine), startTestApp(t, "Laptop", laptopEngine)
	laptopID, pcID := pairTestApps(t, pc, laptop)

	devices, err := pc.ListDevices()
	if err != nil || len(devices) != 1 || !devices[0].Online || devices[0].DisplayName != "Laptop" || devices[0].Platform != "windows" {
		t.Fatalf("devices: %+v %v", devices, err)
	}
	if err := pc.SendTextToDevice(laptopID, "url", "https://example.org"); err != nil {
		t.Fatal(err)
	}
	inbox := laptop.GetInbox()
	if len(inbox) != 1 || inbox[0].Body != "https://example.org" || inbox[0].PeerName != "PC" {
		t.Fatalf("inbox: %+v", inbox)
	}
	if left := laptop.ClearInbox(inbox[0].ID); len(left) != 0 {
		t.Fatalf("inbox not cleared: %+v", left)
	}
	if err := pc.SendTextToDevice(laptopID, "script", "x"); err == nil {
		t.Fatal("unknown text kind accepted")
	}

	source := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(source, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	item, err := pc.SendToDevices([]string{laptopID}, []string{source}, false)
	if err != nil {
		t.Fatal(err)
	}
	sent, received := nextSession(t, pcEngine), nextSession(t, laptopEngine)
	if sent.options.RelayAddress == "" || !strings.HasPrefix(sent.options.RelayAddress, "127.0.0.1:") ||
		received.options.RelayPassword != sent.options.RelayPassword {
		t.Fatalf("transfer does not use the LAN relay: %+v %+v", sent.options, received.options)
	}
	offer := &transfer.ReceiveOffer{OfferID: "o", Items: []transfer.OfferItem{{Path: "a.txt", Type: "file", SizeBytes: "3"}}}

	// Without the close friend permission the user decides.
	laptopEngine.advance(received.id, transfer.AwaitingAcceptance, offer)
	select {
	case <-laptopEngine.accepted:
		t.Fatal("accepted without permission")
	case <-time.After(200 * time.Millisecond):
	}
	pcEngine.advance(sent.id, transfer.Transferring, nil)
	pcEngine.advance(sent.id, transfer.Completed, nil)
	laptopEngine.advance(received.id, transfer.Completed, nil)
	waitFor(t, "queue completed", 5*time.Second, func() bool { return queueState(t, pc, item.ID) == transfer.QueueStateCompleted })
	waitFor(t, "stats", 5*time.Second, func() bool {
		snapshot, err := pc.GetTransferStats()
		return err == nil && snapshot.Total.SentCount == 1
	})

	// A close friend with the permission is accepted, but never for a program.
	if _, err := laptop.SetPeerTrust(pcID, true, identity.PeerPermissions{AutoReceive: true, MaxAutoBytes: 10}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, size string
		want       bool
	}{{"a.txt", "3", true}, {"setup.exe", "3", false}, {"big.bin", "11", false}} {
		if got := laptop.mayAutoReceive(pcID, transfer.ReceiveOffer{Items: []transfer.OfferItem{{Path: test.name, Type: "file", SizeBytes: test.size}}}); got != test.want {
			t.Errorf("%s of %s bytes: auto receive %t", test.name, test.size, got)
		}
	}
	item, err = pc.SendToDevices([]string{laptopID}, []string{source}, true)
	if err != nil {
		t.Fatal(err)
	}
	sent, received = nextSession(t, pcEngine), nextSession(t, laptopEngine)
	if filepath.Ext(sent.paths[0]) != ".zip" {
		t.Fatalf("not zipped: %v", sent.paths)
	}
	laptopEngine.advance(received.id, transfer.AwaitingAcceptance, offer)
	select {
	case <-laptopEngine.accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("not accepted automatically")
	}
	// The other side declines: the send fails before any payload.
	pcEngine.advance(sent.id, transfer.Failed, nil)
	waitFor(t, "declined item leaves the queue", 5*time.Second, func() bool {
		return queueState(t, pc, item.ID) == transfer.QueueStateCancelled
	})
	// The archive is removed just after the item changes.
	waitFor(t, "staged archive removed", 5*time.Second, func() bool {
		_, err := os.Stat(sent.paths[0])
		return os.IsNotExist(err)
	})
}

func TestQueueWaitsForAnOfflineDevice(t *testing.T) {
	pcEngine, laptopEngine := newFakeEngine("pc"), newFakeEngine("laptop")
	pc, laptop := startTestApp(t, "PC", pcEngine), startTestApp(t, "Laptop", laptopEngine)
	laptopID, _ := pairTestApps(t, pc, laptop)
	if _, err := laptop.SetVisibilityMode(identity.VisibilityHidden); err != nil {
		t.Fatal(err)
	}
	if err := pc.FindDevice(laptopID); err == nil {
		t.Fatal("a hidden device answered")
	}
	source := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(source, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Drop the known address, as if the device had left the network.
	pc.connect.mu.Lock()
	address := pc.connect.online[laptopID].address
	delete(pc.connect.online, laptopID)
	pc.connect.mu.Unlock()
	if err := pc.identityMgr.UpdatePeerContact(laptopID, "", "", "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	item, err := pc.SendToDevices([]string{laptopID}, []string{source}, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "offline attempt", 15*time.Second, func() bool {
		items, _ := pc.GetSendQueue()
		return len(items) == 1 && items[0].State == transfer.QueueStatePending && len(items[0].Recipients) == 1 && items[0].Recipients[0].LastError != ""
	})
	if _, err := laptop.SetVisibilityMode(identity.VisibilityTrusted); err != nil {
		t.Fatal(err)
	}
	if err := pc.SetPeerAddress(laptopID, address); err != nil {
		t.Fatal(err)
	}
	nextSession(t, pcEngine)
	nextSession(t, laptopEngine)
	if _, err := pc.UpdateQueueItem(item.ID, "cancel", 0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled session", 5*time.Second, func() bool { return len(pcEngine.ActiveTransferSnapshots()) == 0 })
}

func testSource(t *testing.T) string {
	t.Helper()
	source := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(source, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	return source
}

func TestQueueItemStoppedWhileItsSessionStarts(t *testing.T) {
	pcEngine, laptopEngine := newFakeEngine("pc"), newFakeEngine("laptop")
	pc, laptop := startTestApp(t, "PC", pcEngine), startTestApp(t, "Laptop", laptopEngine)
	laptopID, _ := pairTestApps(t, pc, laptop)
	pcEngine.ready = func(string) error {
		items, err := pc.GetSendQueue()
		if err != nil || len(items) != 1 {
			t.Errorf("queue: %+v %v", items, err)
			return nil
		}
		_, err = pc.UpdateQueueItem(items[0].ID, "pause", 0)
		return err
	}
	item, err := pc.SendToDevices([]string{laptopID}, []string{testSource(t)}, false)
	if err != nil {
		t.Fatal(err)
	}
	sent := nextSession(t, pcEngine)
	waitFor(t, "stopped session", 5*time.Second, func() bool { return len(pcEngine.ActiveTransferSnapshots()) == 0 })
	select {
	case <-laptopEngine.started:
		t.Fatalf("session %s was offered after the pause", sent.id)
	case <-time.After(300 * time.Millisecond):
	}
	if state := queueState(t, pc, item.ID); state != transfer.QueueStatePaused {
		t.Fatalf("item is %s", state)
	}
}

func TestCancelledSendEndsOnTheOtherDevice(t *testing.T) {
	pcEngine, laptopEngine := newFakeEngine("pc"), newFakeEngine("laptop")
	pc, laptop := startTestApp(t, "PC", pcEngine), startTestApp(t, "Laptop", laptopEngine)
	laptopID, _ := pairTestApps(t, pc, laptop)
	item, err := pc.SendToDevices([]string{laptopID}, []string{testSource(t)}, false)
	if err != nil {
		t.Fatal(err)
	}
	nextSession(t, pcEngine)
	received := nextSession(t, laptopEngine)
	laptopEngine.advance(received.id, transfer.AwaitingAcceptance, &transfer.ReceiveOffer{OfferID: "o"})
	if _, err := pc.UpdateQueueItem(item.ID, "cancel", 0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "end of the question", 5*time.Second, func() bool { return len(laptopEngine.ActiveTransferSnapshots()) == 0 })
}

func TestSendThatFailsBeforeTheOfferIsTriedAgain(t *testing.T) {
	pcEngine, laptopEngine := newFakeEngine("pc"), newFakeEngine("laptop")
	pc, laptop := startTestApp(t, "PC", pcEngine), startTestApp(t, "Laptop", laptopEngine)
	laptopID, _ := pairTestApps(t, pc, laptop)
	pcEngine.ready = func(id string) error {
		pcEngine.advance(id, transfer.Failed, nil)
		time.Sleep(200 * time.Millisecond) // the end of the session is handled first
		return transfer.ErrTransferFailed
	}
	item, err := pc.SendToDevices([]string{laptopID}, []string{testSource(t)}, false)
	if err != nil {
		t.Fatal(err)
	}
	nextSession(t, pcEngine)
	waitFor(t, "failed attempt", 5*time.Second, func() bool { return queueState(t, pc, item.ID) == transfer.QueueStateFailed })
}

func TestFastTransferIsNotSentTwice(t *testing.T) {
	pcEngine, laptopEngine := newFakeEngine("pc"), newFakeEngine("laptop")
	pc, laptop := startTestApp(t, "PC", pcEngine), startTestApp(t, "Laptop", laptopEngine)
	tablet := startTestApp(t, "Tablet", newFakeEngine("tablet"))
	laptopID, _ := pairTestApps(t, pc, laptop)
	tabletID, _ := pairTestApps(t, pc, tablet)
	tablet.stopConnect() // offline, so the item stays in the queue
	// The transfer is complete before the sender has the answer to its offer.
	laptopEngine.joined = func() {
		pcEngine.advance((<-pcEngine.started).id, transfer.Completed, nil)
		time.Sleep(200 * time.Millisecond)
	}
	item, err := pc.SendToDevices([]string{laptopID, tabletID}, []string{testSource(t)}, false)
	if err != nil {
		t.Fatal(err)
	}
	nextSession(t, laptopEngine)
	waitFor(t, "attempt for the offline device", 15*time.Second, func() bool {
		items, _ := pc.GetSendQueue()
		return len(items) == 1 && items[0].ID == item.ID && items[0].Recipients[1].LastError != ""
	})
	items, _ := pc.GetSendQueue()
	if got := items[0].Recipients[0].State; got != transfer.QueueStateCompleted {
		t.Fatalf("finished device is %s", got)
	}
	select {
	case <-laptopEngine.started:
		t.Fatal("the same item arrived twice")
	default:
	}
}

func TestCallFromAForwardedPortKeepsTheKnownAddress(t *testing.T) {
	pc, laptop := startTestApp(t, "PC", newFakeEngine("pc")), startTestApp(t, "Laptop", newFakeEngine("laptop"))
	laptopID, pcID := pairTestApps(t, pc, laptop)
	pc.markOnline(laptopID, "10.255.255.1:47999", "", "", false)
	if err := laptop.SendTextToDevice(pcID, "text", "x"); err != nil {
		t.Fatal(err)
	}
	peer, _ := pc.identityMgr.Peer(laptopID)
	if address := pc.peerAddress(peer); address != "10.255.255.1:47999" {
		t.Fatalf("address replaced by %s", address)
	}
}

func TestDevicesPairAgainAfterANewIdentity(t *testing.T) {
	pc, laptop := startTestApp(t, "PC", newFakeEngine("pc")), startTestApp(t, "Laptop", newFakeEngine("laptop"))
	oldID, pcID := pairTestApps(t, pc, laptop)
	if _, err := laptop.RotateDeviceIdentity(); err != nil {
		t.Fatal(err)
	}
	if err := laptop.SendTextToDevice(pcID, "text", "x"); err == nil {
		t.Fatal("a device that must be paired again was used")
	}
	newID, _ := pairTestApps(t, pc, laptop)
	if newID == oldID {
		t.Fatal("the identity did not change")
	}
	if err := laptop.SendTextToDevice(pcID, "text", "x"); err != nil {
		t.Fatal(err)
	}
}

// TestRealTransferBetweenTwoApps moves real files with the pinned engine. Set
// CROCCOC_E2E_WORKER to the path of the engine to run it.
func TestRealTransferBetweenTwoApps(t *testing.T) {
	worker := os.Getenv("CROCCOC_E2E_WORKER")
	if worker == "" {
		t.Skip("CROCCOC_E2E_WORKER is not set")
	}
	start := func(name string) *App {
		app := newApp(transfer.NewUnavailableService())
		app.transfers = transfer.NewEngineService(transfer.EngineServiceConfig{
			// The configured relay does not exist: only the LAN relay can work.
			WorkerPath: worker, RelayAddress: "127.0.0.1:9", RelayPassword: "unused",
			EventSink: app.emitTransferUpdate, Policy: app.currentPolicy,
		})
		if info := app.GetCrocInfo(); !info.Available {
			t.Fatal(info.Message)
		}
		startApp(t, app, name)
		return app
	}
	pc, laptop := start("PC"), start("Laptop")
	laptopID, pcID := pairTestApps(t, pc, laptop)
	if _, err := laptop.SetPeerTrust(pcID, true, identity.PeerPermissions{AutoReceive: true}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "Ảnh chuyến đi")
	if err := os.MkdirAll(filepath.Join(folder, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := make([]byte, 24<<20)
	_, _ = rand.Read(content)
	if err := os.WriteFile(filepath.Join(folder, "sub", "large.bin"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := laptop.currentPolicy().DefaultReceiveDir
	for round, want := range []string{"Ảnh chuyến đi", "Ảnh chuyến đi (1)"} {
		started := time.Now()
		item, err := pc.SendToDevices([]string{laptopID}, []string{folder}, false)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "round "+strconv.Itoa(round), 60*time.Second, func() bool {
			return queueState(t, pc, item.ID) == transfer.QueueStateCompleted
		})
		var got []byte
		waitFor(t, "published file", 10*time.Second, func() bool {
			got, err = os.ReadFile(filepath.Join(dir, want, "sub", "large.bin"))
			return err == nil
		})
		if !bytes.Equal(got, content) {
			t.Fatal("content differs")
		}
		t.Logf("round %d: %s", round, time.Since(started))
	}
	item, err := pc.SendToDevices([]string{laptopID}, []string{folder}, true)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "archive sent", 60*time.Second, func() bool { return queueState(t, pc, item.ID) == transfer.QueueStateCompleted })
	waitFor(t, "staged archive removed", 5*time.Second, func() bool {
		_, err := os.Stat(item.SourceRefs[0])
		return os.IsNotExist(err)
	})
}
