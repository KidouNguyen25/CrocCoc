package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"croccoc/backend/identity"
	"croccoc/backend/lanrelay"
	"croccoc/backend/ring"
	"croccoc/backend/stats"
	"croccoc/backend/transfer"
	"croccoc/backend/watchfolder"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	devicesEvent   = "devices:update"
	inboxEvent     = "inbox:text"
	startedEvent   = "transfer:started"
	queueEvent     = "queue:update"
	findEvent      = "find:ring"
	finishEvent    = "finish:countdown"
	watchedEvent   = "watch:queued"
	watchFailed    = "watch:failed"
	backgroundTick = 5 * time.Second

	// A device that answers is asked again after onlineRefresh and counts as
	// offline after onlineTimeout without an answer.
	onlineRefresh = 15 * time.Second
	onlineTimeout = 40 * time.Second
	knownHostWait = 30 * time.Second
	probeTimeout  = 2 * time.Second
	findDuration  = 30 * time.Second
	maxInbox      = 50
)

var (
	errPeerOffline  = errors.New("PEER_OFFLINE: thiết bị chưa trực tuyến; CrocCoc sẽ gửi khi thiết bị xuất hiện")
	errQueueStopped = errors.New("QUEUE_STOPPED: mục gửi đã được dừng")
	errPeerBusy     = errors.New("PEER_BUSY: thiết bị đang bận; CrocCoc sẽ thử lại")
	errPeerHidden   = errors.New("PEER_HIDDEN: thiết bị đang ẩn")
	errNoLANRoute   = errors.New("LAN_ROUTE_UNAVAILABLE: không có đường truyền trực tiếp trong mạng nội bộ")
	errNotAccepted  = errors.New("NOT_ACCEPTED: thiết bị nhận chưa chấp nhận")
)

// DeviceView is one paired device as shown in the interface.
type DeviceView struct {
	identity.TrustedPeer
	Online bool `json:"online"`
	Busy   bool `json:"busy"`
}

// InboxItem is a quick text from a paired device. It is kept in memory only.
type InboxItem struct {
	ID         string    `json:"id"`
	PeerID     string    `json:"peerID"`
	PeerName   string    `json:"peerName"`
	Kind       string    `json:"kind"`
	Body       string    `json:"body"`
	ReceivedAt time.Time `json:"receivedAt"`
}

// PairResult tells whether the other device stored this one as well.
type PairResult struct {
	Peer   identity.TrustedPeer `json:"peer"`
	Mutual bool                 `json:"mutual"`
}

type onlineDevice struct {
	address string
	seenAt  time.Time
	busy    bool
}

type connectState struct {
	mu            sync.Mutex
	running       bool // background work is allowed (never in unit tests)
	ringPort      int
	relayPort     int
	ring          *ring.Server
	ringErr       error
	relay         *lanrelay.Relay
	relayPassword string
	online        map[string]onlineDevice
	lastTry       map[string]time.Time
	inbox         []InboxItem
	stopFind      func()
	stop          chan struct{}
	kick          chan struct{}
	done          chan struct{}

	watch       sync.Mutex // one change of the watch folder at a time
	watcher     *watchfolder.Watcher
	watchedDir  string
	watchedPeer string

	// links is held while a session starts, so an early event of that session
	// waits until the session is linked to its device.
	links    sync.Mutex
	linkByID map[string]*transferLink
	dispatch sync.Mutex

	observed sync.Mutex
	tracks   map[string]*transferTrack
	stats    *stats.Store
	awake    bool
	finish   *time.Timer
}

func newConnectState() connectState {
	return connectState{
		ringPort: ring.DefaultPort, relayPort: lanrelay.DefaultPort,
		online: make(map[string]onlineDevice), lastTry: make(map[string]time.Time),
		linkByID: make(map[string]*transferLink), tracks: make(map[string]*transferTrack),
		kick: make(chan struct{}, 1),
	}
}

func (a *App) emitEvent(name string, payload any) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx != nil {
		wailsruntime.EventsEmit(ctx, name, payload)
	}
}

// currentPolicy never creates files, so it is safe before initProduct.
func (a *App) currentPolicy() transfer.RuntimePolicy {
	a.productMu.Lock()
	store := a.policyStore
	a.productMu.Unlock()
	if store == nil {
		return transfer.DefaultRuntimePolicy()
	}
	return store.Get()
}

// startBackground starts the queue and, when devices are paired, the local
// network features.
func (a *App) startBackground() {
	c := &a.connect
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return
	}
	c.running = true
	c.stop, c.done = make(chan struct{}), make(chan struct{})
	stop, done := c.stop, c.done
	c.mu.Unlock()
	if queue, err := a.ensureQueue(); err == nil {
		// Finished items stay visible until the next start or until the user
		// clears them.
		queue.PruneExpired()
	}
	a.applyPolicy(a.currentPolicy())
	go func() {
		defer close(done)
		ticker := time.NewTicker(backgroundTick)
		defer ticker.Stop()
		for {
			a.refreshDevices()
			a.dispatchQueue()
			select {
			case <-stop:
				return
			case <-c.kick:
			case <-ticker.C:
			}
		}
	}()
}

func (a *App) stopBackground() {
	c := &a.connect
	c.mu.Lock()
	running, stop, done, watcher := c.running, c.stop, c.done, c.watcher
	c.running, c.watcher, c.watchedDir = false, nil, ""
	c.mu.Unlock()
	a.CancelFinishAction()
	a.StopFinding()
	a.setKeepAwake(false)
	if !running {
		return
	}
	close(stop)
	watcher.Close()
	a.stopConnect()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (a *App) kickBackground() {
	select {
	case a.connect.kick <- struct{}{}:
	default:
	}
}

// applyPolicy brings the background services in line with the settings.
func (a *App) applyPolicy(policy transfer.RuntimePolicy) {
	c := &a.connect
	c.mu.Lock()
	running := c.running
	c.mu.Unlock()
	if !running {
		return
	}
	mgr, err := a.ensureIdentity()
	if err != nil {
		return
	}
	switch {
	case !policy.AutoDiscovery:
		a.stopConnect()
	case len(mgr.ListPeers()) > 0:
		// Nothing listens before the first pairing, so Windows Firewall asks
		// only when the user starts to use paired devices.
		a.startConnect()
	}
	a.applyWatchFolder(policy)
	a.kickBackground()
}

// startConnect opens the ring, the LAN relay and discovery. Each part is
// optional: sending still works through the public relay when one is missing.
func (a *App) startConnect() {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return
	}
	lan := a.currentPolicy().LanDirect
	c := &a.connect
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	if c.ring == nil {
		c.ring, c.ringErr = ring.Listen(ring.Config{
			Port: c.ringPort, Self: a.ringSelf, Lookup: a.ringLookup, Handle: a.handleRing,
		})
	}
	if lan && c.relay == nil {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err == nil {
			password := hex.EncodeToString(raw[:])
			if relay, err := lanrelay.Start(c.relayPort, password); err == nil {
				c.relay, c.relayPassword = relay, password
			}
		}
	}
	var unused *lanrelay.Relay
	if !lan {
		unused, c.relay = c.relay, nil
	}
	c.mu.Unlock()
	if unused != nil {
		unused.Close()
	}
	if a.currentPolicy().AutoDiscovery {
		a.discovery.SetPresence(func(now time.Time) string { return identity.PresenceID(mgr.PublicKey(), now) })
		_ = a.discovery.Enable()
	}
	a.kickBackground()
}

func (a *App) stopConnect() {
	c := &a.connect
	c.mu.Lock()
	server, relay := c.ring, c.relay
	c.ring, c.relay, c.ringErr = nil, nil, nil
	changed := len(c.online) > 0
	clear(c.online)
	clear(c.lastTry)
	c.mu.Unlock()
	a.discovery.Disable()
	if server != nil {
		server.Close()
	}
	if relay != nil {
		relay.Close()
	}
	if changed {
		a.emitDevices()
	}
}

func (a *App) ringSelf() (ring.Self, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return ring.Self{}, err
	}
	id := mgr.Identity()
	return ring.Self{DeviceID: id.DeviceID, PublicKey: id.PublicKey, Sign: mgr.Sign}, nil
}

func usablePeer(peer identity.TrustedPeer) bool {
	return !peer.Blocked && !peer.RequiresRevalidation && !peer.IdentityChanged
}

func (a *App) ringLookup(deviceID string) (ring.Peer, bool, bool) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return ring.Peer{}, false, true
	}
	peer, found := mgr.Peer(deviceID)
	// A device that must be paired again counts as unknown, so it may only ask
	// to pair. A blocked one gets no answer.
	if found && !peer.Blocked && !usablePeer(peer) {
		return ring.Peer{}, false, false
	}
	return ring.Peer{DeviceID: peer.DeviceID, PublicKey: peer.PublicKey}, usablePeer(peer), found
}

func (a *App) callPeer(ctx context.Context, peer identity.TrustedPeer, address string, request ring.Request) (ring.Response, error) {
	if !usablePeer(peer) {
		return ring.Response{}, ring.ErrUntrusted
	}
	self, err := a.ringSelf()
	if err != nil {
		return ring.Response{}, err
	}
	response, err := ring.Call(ctx, address, self, ring.Peer{DeviceID: peer.DeviceID, PublicKey: peer.PublicKey}, request)
	if err != nil {
		return ring.Response{}, err
	}
	if !response.OK {
		return response, peerError(response.Error)
	}
	return response, nil
}

func peerError(code string) error {
	switch code {
	case "BUSY":
		return errPeerBusy
	case "HIDDEN":
		return errPeerHidden
	case "BLOCKED":
		return identity.ErrPeerBlocked
	case "RATE_LIMITED":
		return identity.ErrRateLimited
	case "RELAY_UNREACHABLE":
		return errNoLANRoute
	default:
		return ring.ErrProtocol
	}
}

func (a *App) pingPeer(ctx context.Context, peer identity.TrustedPeer, address string, probePort int) (ring.Response, error) {
	response, err := a.callPeer(ctx, peer, address, ring.Request{Type: ring.TypePing, ProbePort: probePort})
	if err != nil {
		return response, err
	}
	a.markOnline(peer.DeviceID, address, response.Name, response.Platform, response.Busy)
	return response, nil
}

func (a *App) markOnline(deviceID, address, name, platform string, busy bool) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return
	}
	before, _ := mgr.Peer(deviceID)
	_ = mgr.UpdatePeerContact(deviceID, name, platform, address)
	after, _ := mgr.Peer(deviceID)
	c := &a.connect
	c.mu.Lock()
	old, wasOnline := c.online[deviceID]
	c.online[deviceID] = onlineDevice{address: address, seenAt: time.Now(), busy: busy}
	c.mu.Unlock()
	if !wasOnline {
		if queue, err := a.ensureQueue(); err == nil {
			queue.WakeRecipient(deviceID)
			a.kickBackground()
		}
	}
	if !wasOnline || old.busy != busy || before.DisplayName != after.DisplayName || before.Platform != after.Platform {
		a.emitDevices()
	}
}

// peerAddress prefers the address that answered last.
func (a *App) peerAddress(peer identity.TrustedPeer) string {
	a.connect.mu.Lock()
	defer a.connect.mu.Unlock()
	if device, ok := a.connect.online[peer.DeviceID]; ok {
		return device.address
	}
	return peer.LastHost
}

// refreshDevices asks paired devices that were seen on the network, and known
// addresses now and then, whether they are there.
func (a *App) refreshDevices() {
	c := &a.connect
	c.mu.Lock()
	active := c.ring != nil
	c.mu.Unlock()
	if !active {
		return
	}
	mgr, err := a.ensureIdentity()
	if err != nil {
		return
	}
	now := time.Now()
	seen := make(map[string]string)
	for _, sighting := range a.discovery.Sightings() {
		if peer, ok := mgr.PeerByPresence(sighting.ID, now); ok {
			seen[peer.DeviceID] = sighting.IP
		}
	}
	var wg sync.WaitGroup
	for _, peer := range mgr.ListPeers() {
		if !usablePeer(peer) {
			continue
		}
		address, visible := seen[peer.DeviceID]
		if !visible || sameHost(peer.LastHost, address) {
			address = peer.LastHost
		}
		if address == "" {
			continue
		}
		c.mu.Lock()
		device, online := c.online[peer.DeviceID]
		wait := knownHostWait
		if visible || online {
			wait = onlineRefresh
		}
		due := now.Sub(c.lastTry[peer.DeviceID]) >= wait && now.Sub(device.seenAt) >= onlineRefresh
		if due {
			c.lastTry[peer.DeviceID] = now
		}
		c.mu.Unlock()
		if !due {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = a.pingPeer(ctx, peer, address, 0)
		}()
	}
	wg.Wait()
	c.mu.Lock()
	changed := false
	for id, device := range c.online {
		if time.Since(device.seenAt) > onlineTimeout {
			delete(c.online, id)
			changed = true
		}
	}
	c.mu.Unlock()
	if changed {
		a.emitDevices()
	}
}

func isOwnAddress(ip string) bool {
	own, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(own, func(address net.Addr) bool {
		network, ok := address.(*net.IPNet)
		return ok && network.IP.Equal(net.ParseIP(ip))
	})
}

func sameHost(address, ip string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	return host == ip
}

func (a *App) emitDevices() {
	if devices, err := a.ListDevices(); err == nil {
		a.emitEvent(devicesEvent, devices)
	}
}

// ListDevices returns paired devices with their real network state.
func (a *App) ListDevices() ([]DeviceView, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return nil, err
	}
	peers := mgr.ListPeers()
	devices := make([]DeviceView, 0, len(peers))
	a.connect.mu.Lock()
	for _, peer := range peers {
		device, online := a.connect.online[peer.DeviceID]
		devices = append(devices, DeviceView{TrustedPeer: peer, Online: online, Busy: device.busy})
	}
	a.connect.mu.Unlock()
	sort.SliceStable(devices, func(i, j int) bool { return devices[i].Online && !devices[j].Online })
	return devices, nil
}

// SetPeerAddress stores an address typed by the user after the device there
// has proved its key.
func (a *App) SetPeerAddress(deviceID, address string) error {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return err
	}
	peer, found := mgr.Peer(deviceID)
	if !found {
		return identity.ErrPeerNotFound
	}
	if _, ok := ring.Address(address); !ok {
		return identity.ErrInvalidInput
	}
	_, err = a.pingPeer(context.Background(), peer, strings.TrimSpace(address), 0)
	return err
}

// PairFromPayload stores the device whose QR code or pairing text was read and
// asks it, over the local network, to store this device too.
func (a *App) PairFromPayload(raw string) (PairResult, error) {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return PairResult{}, err
	}
	var challenge identity.PairingChallenge
	if len(raw) > 8192 || json.Unmarshal([]byte(raw), &challenge) != nil {
		return PairResult{}, identity.ErrInvalidInput
	}
	peer, err := mgr.VerifyAndPairPeer(challenge)
	if err != nil {
		return PairResult{}, err
	}
	a.startConnect()
	own, err := a.CreatePairingChallenge()
	if err != nil {
		return PairResult{Peer: peer}, nil
	}
	payload, err := json.Marshal(own)
	if err != nil {
		return PairResult{Peer: peer}, nil
	}
	result := PairResult{Peer: peer}
	for _, host := range challenge.Hosts[:min(len(challenge.Hosts), 4)] {
		if _, ok := ring.Address(host); !ok {
			continue
		}
		_, err := a.callPeer(context.Background(), peer, host, ring.Request{
			Type: ring.TypePair, Payload: string(payload), Nonce: challenge.Nonce,
		})
		if err == nil {
			result.Mutual = true
			_, _ = a.pingPeer(context.Background(), peer, host, 0)
			break
		}
	}
	if stored, ok := mgr.Peer(peer.DeviceID); ok {
		result.Peer = stored
	}
	a.emitDevices()
	return result, nil
}

// pairingHosts lists addresses where another device can reach the ring.
func (a *App) pairingHosts() []string {
	c := &a.connect
	c.mu.Lock()
	server := c.ring
	c.mu.Unlock()
	if server == nil {
		return nil
	}
	hosts := lanAddresses()
	if port := server.Port(); port != ring.DefaultPort {
		for i, host := range hosts {
			hosts[i] = net.JoinHostPort(host, strconv.Itoa(port))
		}
	}
	return hosts
}

// lanAddresses lists private IPv4 addresses, home network ranges first because
// virtual adapters mostly use the others.
func lanAddresses() []string {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var hosts []string
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil && network.IP.IsPrivate() {
			hosts = append(hosts, network.IP.String())
		}
	}
	rank := func(host string) int {
		switch {
		case strings.HasPrefix(host, "192.168."):
			return 0
		case strings.HasPrefix(host, "10."):
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(hosts, func(i, j int) bool { return rank(hosts[i]) < rank(hosts[j]) })
	return hosts
}

// SendTextToDevice sends a short text, link or clipboard content at once.
func (a *App) SendTextToDevice(deviceID, kind, body string) error {
	if body == "" || len(body) > ring.MaxTextBytes || !utf8.ValidString(body) || !validTextKind(kind) {
		return transfer.ErrPolicyInvalid
	}
	return a.requestDevice(deviceID, ring.Request{Type: ring.TypeText, Kind: kind, Body: body})
}

func validTextKind(kind string) bool {
	return kind == "text" || kind == "url" || kind == "clipboard"
}

// FindDevice makes a paired device play a sound.
func (a *App) FindDevice(deviceID string) error {
	return a.requestDevice(deviceID, ring.Request{Type: ring.TypeFind})
}

func (a *App) requestDevice(deviceID string, request ring.Request) error {
	mgr, err := a.ensureIdentity()
	if err != nil {
		return err
	}
	peer, found := mgr.Peer(deviceID)
	if !found {
		return identity.ErrPeerNotFound
	}
	address := a.peerAddress(peer)
	if address == "" {
		return errPeerOffline
	}
	_, err = a.callPeer(context.Background(), peer, address, request)
	if errors.Is(err, ring.ErrUnreachable) {
		return errPeerOffline
	}
	return err
}

// GetInbox returns quick texts received in this run, newest first.
func (a *App) GetInbox() []InboxItem {
	a.connect.mu.Lock()
	defer a.connect.mu.Unlock()
	return append([]InboxItem{}, a.connect.inbox...)
}

// ClearInbox removes one text, or all of them when id is empty.
func (a *App) ClearInbox(id string) []InboxItem {
	a.connect.mu.Lock()
	kept := []InboxItem{}
	for _, item := range a.connect.inbox {
		if id != "" && item.ID != id {
			kept = append(kept, item)
		}
	}
	a.connect.inbox = kept
	a.connect.mu.Unlock()
	return a.GetInbox()
}

// StopFinding silences the "find my device" sound.
func (a *App) StopFinding() {
	a.connect.mu.Lock()
	stop := a.connect.stopFind
	a.connect.stopFind = nil
	a.connect.mu.Unlock()
	if stop != nil {
		stop()
		a.emitEvent(findEvent, map[string]any{"active": false})
	}
}

func (a *App) ringBell(name string) {
	a.StopFinding()
	platformPlayFindSound()
	timer := time.AfterFunc(findDuration, a.StopFinding)
	a.connect.mu.Lock()
	a.connect.stopFind = func() {
		timer.Stop()
		platformStopSound()
	}
	a.connect.mu.Unlock()
	a.focusWindow()
	a.emitEvent(findEvent, map[string]any{"active": true, "name": name})
}

// handleRing answers one authenticated request from another device.
func (a *App) handleRing(ctx context.Context, from ring.Caller, request ring.Request) ring.Response {
	refuse := func(code string) ring.Response { return ring.Response{Error: code} }
	mgr, err := a.ensureIdentity()
	if err != nil {
		return refuse("FAILED")
	}
	self := mgr.Identity()
	if request.Type == ring.TypePair {
		var challenge identity.PairingChallenge
		if json.Unmarshal([]byte(request.Payload), &challenge) != nil {
			return refuse("FAILED")
		}
		peer, err := mgr.AcceptPairRequest(challenge, request.Nonce, from.DeviceID)
		if err != nil {
			return refuse("FAILED")
		}
		address := from.RemoteIP
		for _, host := range challenge.Hosts {
			if sameHost(host, from.RemoteIP) {
				address = host
			}
		}
		a.markOnline(peer.DeviceID, address, "", "", false)
		a.emitDevices()
		return ring.Response{OK: true, Name: self.DisplayName, Platform: "windows"}
	}
	if self.Visibility == identity.VisibilityHidden {
		return refuse("HIDDEN")
	}
	peer, found := mgr.Peer(from.DeviceID)
	if !found {
		return refuse("FAILED")
	}
	// A call through a forwarded port comes from this computer, so it does not
	// tell where the device is.
	address := from.RemoteIP
	if sameHost(peer.LastHost, from.RemoteIP) || isOwnAddress(from.RemoteIP) {
		address = peer.LastHost
	}
	a.markOnline(peer.DeviceID, address, "", "", false)

	switch request.Type {
	case ring.TypePing:
		response := ring.Response{OK: true, Name: self.DisplayName, Platform: "windows", Busy: a.atCapacity()}
		a.connect.mu.Lock()
		if a.connect.relay != nil {
			response.Relay = &ring.RelayInfo{Port: a.connect.relay.Port(), Password: a.connect.relayPassword}
		}
		a.connect.mu.Unlock()
		if request.ProbePort > 0 {
			response.Reachable = probeTCP(ctx, from.RemoteIP, request.ProbePort)
		}
		return response
	case ring.TypeOffer:
		check := mgr.EvaluateIncomingOffer(from.DeviceID, from.PublicKey, request.Bytes, false)
		if !check.Allowed {
			if check.Reason == identity.ErrRateLimited.Error() {
				return refuse("RATE_LIMITED")
			}
			return refuse("BLOCKED")
		}
		if code := a.acceptOffer(ctx, peer, from.RemoteIP, request); code != "" {
			return refuse(code)
		}
		return ring.Response{OK: true}
	case ring.TypeText:
		if request.Body == "" || len(request.Body) > ring.MaxTextBytes || !utf8.ValidString(request.Body) || !validTextKind(request.Kind) {
			return refuse("FAILED")
		}
		a.receiveText(peer, request)
		return ring.Response{OK: true}
	case ring.TypeFind:
		a.ringBell(peer.DisplayName)
		return ring.Response{OK: true}
	case ring.TypeEnd:
		a.endedByPeer(peer.DeviceID, request.Code)
		return ring.Response{OK: true}
	default:
		return refuse("FAILED")
	}
}

func (a *App) receiveText(peer identity.TrustedPeer, request ring.Request) {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	item := InboxItem{
		ID: hex.EncodeToString(raw[:]), PeerID: peer.DeviceID, PeerName: peer.DisplayName,
		Kind: request.Kind, Body: request.Body, ReceivedAt: time.Now().UTC(),
	}
	a.connect.mu.Lock()
	a.connect.inbox = append([]InboxItem{item}, a.connect.inbox...)
	if len(a.connect.inbox) > maxInbox {
		a.connect.inbox = a.connect.inbox[:maxInbox]
	}
	a.connect.mu.Unlock()
	if request.Kind == "clipboard" && peer.Permissions.ClipboardSync {
		a.mu.RLock()
		ctx := a.ctx
		a.mu.RUnlock()
		if ctx != nil {
			_ = wailsruntime.ClipboardSetText(ctx, request.Body)
		}
	}
	a.emitEvent(inboxEvent, item)
	a.notifications.showText()
}

func probeTCP(ctx context.Context, ip string, port int) bool {
	dialer := net.Dialer{Timeout: probeTimeout}
	conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
