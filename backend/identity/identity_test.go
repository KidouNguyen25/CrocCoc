package identity

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

type xorSealer struct{}

func (xorSealer) Seal(plain []byte) ([]byte, error) {
	out := make([]byte, len(plain))
	for i, b := range plain {
		out[i] = b ^ 0xA5
	}
	return out, nil
}
func (xorSealer) Open(sealed []byte) ([]byte, error) {
	out := make([]byte, len(sealed))
	for i, b := range sealed {
		out[i] = b ^ 0xA5
	}
	return out, nil
}

func newTestManager(t *testing.T, clock *fakeClock, name, path string) *Manager {
	t.Helper()
	mgr, err := OpenManager(Options{
		Path:               path,
		DefaultDisplayName: name,
		Sealer:             xorSealer{},
		Now:                clock.Now,
		SpamWindow:         time.Minute,
		SpamMaxPerPeer:     3,
	})
	if err != nil {
		t.Fatalf("OpenManager: %v", err)
	}
	return mgr
}

func TestPairingVerifyReplayExpiryAndTamper(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	alice := newTestManager(t, clock, "Alice PC", "")
	bob := newTestManager(t, clock, "Bob Phone", "")

	challenge, err := bob.CreatePairingChallenge(2 * time.Minute)
	if err != nil {
		t.Fatalf("CreatePairingChallenge: %v", err)
	}
	tampered := challenge
	tampered.DisplayName = "Mallory"
	if _, err := alice.VerifyAndPairPeer(tampered); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature for tampered name, got %v", err)
	}

	paired, err := alice.VerifyAndPairPeer(challenge)
	if err != nil {
		t.Fatalf("VerifyAndPairPeer: %v", err)
	}
	if paired.CloseFriend || paired.Permissions.AutoReceive || paired.Permissions.ClipboardSync {
		t.Fatalf("expected default-deny permissions on fresh pair: %+v", paired)
	}

	if _, err := alice.VerifyAndPairPeer(challenge); !errors.Is(err, ErrChallengeReplayed) {
		t.Fatalf("expected ErrChallengeReplayed, got %v", err)
	}

	expired, _ := bob.CreatePairingChallenge(time.Minute)
	clock.Advance(2 * time.Minute)
	if _, err := alice.VerifyAndPairPeer(expired); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("expected ErrChallengeExpired, got %v", err)
	}
}

func TestIdentityRotationAndChangedPeerKeyRequireRepair(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	alice, err := OpenManager(Options{
		Path:               filepath.Join(t.TempDir(), "alice.json"),
		DefaultDisplayName: "Alice",
		Sealer:             xorSealer{},
		Now:                clock.Now,
		SpamWindow:         time.Minute,
		SpamMaxPerPeer:     10,
	})
	if err != nil {
		t.Fatalf("OpenManager: %v", err)
	}
	bob := newTestManager(t, clock, "Bob", "")

	c1, _ := bob.CreatePairingChallenge(2 * time.Minute)
	peer, err := alice.VerifyAndPairPeer(c1)
	if err != nil {
		t.Fatalf("pair: %v", err)
	}
	if _, err := alice.SetPeerTrust(peer.DeviceID, true, PeerPermissions{AutoReceive: true, ClipboardSync: true, MaxAutoBytes: 1024}); err != nil {
		t.Fatalf("SetPeerTrust: %v", err)
	}
	check := alice.EvaluateIncomingOffer(peer.DeviceID, peer.PublicKey, 512, false)
	if !check.Allowed || !check.AutoReceive {
		t.Fatalf("expected Close Friend auto-receive, got %+v", check)
	}
	overLimit := alice.EvaluateIncomingOffer(peer.DeviceID, peer.PublicKey, 2048, false)
	if !overLimit.Allowed || overLimit.AutoReceive {
		t.Fatalf("expected manual confirmation above MaxAutoBytes, got %+v", overLimit)
	}

	// Simulate spoofed public key claiming same deviceID.
	fake := newTestManager(t, clock, "Mallory", "")
	spoof := alice.EvaluateIncomingOffer(peer.DeviceID, fake.PublicKey(), 128, false)
	if spoof.Allowed || spoof.AutoReceive {
		t.Fatalf("expected identity mismatch rejection, got %+v", spoof)
	}
	peers := alice.ListPeers()
	if !peers[0].IdentityChanged || !peers[0].RequiresRevalidation || peers[0].Permissions.AutoReceive {
		t.Fatalf("expected peer downgraded on identity mismatch: %+v", peers[0])
	}

	// Rotating local identity forces all peers to revalidate.
	if _, err := alice.RotateIdentity(); err != nil {
		t.Fatalf("RotateIdentity: %v", err)
	}
	if reloaded, err := OpenManager(Options{Path: alice.path, Sealer: xorSealer{}, Now: clock.Now}); err != nil {
		t.Fatalf("reload after rotate: %v", err)
	} else if reloaded.Identity().KeyVersion != 2 {
		t.Fatalf("expected persisted keyVersion=2, got %d", reloaded.Identity().KeyVersion)
	}
}

func TestBlocklistVisibilityAndAntiSpam(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	alice := newTestManager(t, clock, "Alice", "")
	bob := newTestManager(t, clock, "Bob", "")

	c, _ := bob.CreatePairingChallenge(2 * time.Minute)
	p, _ := alice.VerifyAndPairPeer(c)

	if _, err := alice.SetVisibility(VisibilityTrusted); err != nil {
		t.Fatalf("SetVisibility: %v", err)
	}
	stranger := alice.EvaluateIncomingOffer("deadbeefdeadbeef", "", 10, false)
	if stranger.Allowed {
		t.Fatalf("expected trusted-only to reject stranger unsolicited offer")
	}
	byCode := alice.EvaluateIncomingOffer("deadbeefdeadbeef", "", 10, true)
	if !byCode.Allowed || byCode.AutoReceive {
		t.Fatalf("expected explicit code allowed with manual consent in trusted-only")
	}

	if _, err := alice.SetVisibility(VisibilityHidden); err != nil {
		t.Fatalf("SetVisibility hidden: %v", err)
	}
	hidden := alice.EvaluateIncomingOffer(p.DeviceID, p.PublicKey, 10, false)
	if hidden.Allowed {
		t.Fatalf("expected hidden mode to block unsolicited offer")
	}
	hiddenCode := alice.EvaluateIncomingOffer(p.DeviceID, p.PublicKey, 10, true)
	if !hiddenCode.Allowed {
		t.Fatalf("expected hidden mode to still accept explicit code/QR")
	}

	if _, err := alice.SetPeerBlocked(p.DeviceID, true); err != nil {
		t.Fatalf("SetPeerBlocked: %v", err)
	}
	blocked := alice.EvaluateIncomingOffer(p.DeviceID, p.PublicKey, 10, true)
	if blocked.Allowed {
		t.Fatalf("expected blocked peer denied even with explicit code")
	}

	// Rate limiter allows 3 calls/min per peer (already used 2 for spammer test fresh ID).
	for i := 0; i < 3; i++ {
		if !alice.EvaluateIncomingOffer("0011223344556677", "", 1, true).Allowed {
			t.Fatalf("attempt %d should be allowed", i)
		}
	}
	if alice.EvaluateIncomingOffer("0011223344556677", "", 1, true).Allowed {
		t.Fatalf("4th attempt inside window must be rate limited")
	}
}

func TestExportImportExcludesPrivateKeyAndRequiresRevalidation(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	src := newTestManager(t, clock, "Source PC", "")
	peerMgr := newTestManager(t, clock, "Friend", "")

	ch, _ := peerMgr.CreatePairingChallenge(2 * time.Minute)
	peer, _ := src.VerifyAndPairPeer(ch)
	_, _ = src.SetPeerTrust(peer.DeviceID, true, PeerPermissions{AutoReceive: true, ClipboardSync: true})
	_, _ = src.SetVisibility(VisibilityTrusted)

	bundle := src.ExportBundle()
	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "private") || strings.Contains(strings.ToLower(string(raw)), "seed") {
		t.Fatalf("export leaked private key field: %s", raw)
	}

	dst := newTestManager(t, clock, "Fresh PC", "")
	count, err := dst.ImportBundleJSON(raw)
	if err != nil || count != 1 {
		t.Fatalf("ImportBundleJSON count=%d err=%v", count, err)
	}
	restored := dst.ListPeers()
	if len(restored) != 1 || !restored[0].RequiresRevalidation || restored[0].Permissions.AutoReceive || restored[0].Permissions.ClipboardSync {
		t.Fatalf("restored peer must require revalidation with no auto-receive: %+v", restored)
	}

	smuggled := []byte(`{"version":1,"exportedAt":"2026-12-19T10:00:00Z","displayName":"X","visibility":"everyone","peers":[],"privateKey":"abc"}`)
	if _, err := dst.ImportBundleJSON(smuggled); !errors.Is(err, ErrPrivateKeyInFile) {
		t.Fatalf("expected ErrPrivateKeyInFile, got %v", err)
	}
}

func TestOpenManagerWithDefaultSealerPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	m1, err := OpenManager(Options{Path: path, DefaultDisplayName: "WinBox"})
	if err != nil {
		t.Fatalf("OpenManager m1: %v", err)
	}
	m2, err := OpenManager(Options{Path: path, DefaultDisplayName: "Ignored"})
	if err != nil {
		t.Fatalf("OpenManager m2: %v", err)
	}
	if m1.Identity().DeviceID != m2.Identity().DeviceID {
		t.Fatalf("identity changed across restart: %s vs %s", m1.Identity().DeviceID, m2.Identity().DeviceID)
	}
}

func TestMutualPairingNeedsTheIssuedNonceOnce(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	pc := newTestManager(t, clock, "PC", "")
	phone := newTestManager(t, clock, "Phone", "")

	shown, err := pc.CreatePairingChallengeWithHosts(time.Minute, []string{"192.168.1.5"})
	if err != nil || len(shown.Hosts) != 1 {
		t.Fatalf("challenge %+v err %v", shown, err)
	}
	reply, _ := phone.CreatePairingChallenge(time.Minute)
	phoneID := phone.Identity().DeviceID
	if _, err := pc.AcceptPairRequest(reply, strings.Repeat("0", 32), phoneID); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("unknown nonce accepted: %v", err)
	}
	if _, err := pc.AcceptPairRequest(reply, shown.Nonce, "0011223344556677"); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("payload of another device accepted: %v", err)
	}
	if _, err := pc.AcceptPairRequest(reply, shown.Nonce, phoneID); err != nil {
		t.Fatalf("mutual pairing: %v", err)
	}
	second, _ := phone.CreatePairingChallenge(time.Minute)
	if _, err := pc.AcceptPairRequest(second, shown.Nonce, phoneID); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("nonce worked twice: %v", err)
	}
	late, _ := pc.CreatePairingChallengeWithHosts(time.Minute, nil)
	clock.Advance(2 * time.Minute)
	third, _ := phone.CreatePairingChallenge(time.Minute)
	if _, err := pc.AcceptPairRequest(third, late.Nonce, phoneID); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("expired nonce accepted: %v", err)
	}
}

func TestPresenceIsRecognisedOnlyByPeersWithinAnHour(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 19, 10, 30, 0, 0, time.UTC)}
	pc := newTestManager(t, clock, "PC", "")
	phone := newTestManager(t, clock, "Phone", "")
	announced := PresenceID(phone.PublicKey(), clock.now)
	if _, found := pc.PeerByPresence(announced, clock.now); found {
		t.Fatal("a stranger was recognised")
	}
	challenge, _ := phone.CreatePairingChallenge(time.Minute)
	if _, err := pc.VerifyAndPairPeer(challenge); err != nil {
		t.Fatal(err)
	}
	for offset, want := range map[time.Duration]bool{0: true, time.Hour: true, -time.Hour: true, 3 * time.Hour: false} {
		if _, found := pc.PeerByPresence(announced, clock.now.Add(offset)); found != want {
			t.Fatalf("offset %v: found=%v", offset, found)
		}
	}
	if PresenceID(phone.PublicKey(), clock.now) == PresenceID(phone.PublicKey(), clock.now.Add(time.Hour)) {
		t.Fatal("presence did not rotate")
	}
}

func TestVersionOneIdentityKeepsNameAndGetsNewKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	seed, _ := xorSealer{}.Seal(make([]byte, 32))
	old := `{"version":1,"displayName":"Old PC","visibility":"trusted","keyVersion":3,"createdAt":"2026-12-19T10:00:00Z","sealedSeed":"` +
		base64.StdEncoding.EncodeToString(seed) + `","peers":[]}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{now: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	first := newTestManager(t, clock, "ignored", path)
	if id := first.Identity(); id.DisplayName != "Old PC" || id.Visibility != VisibilityTrusted {
		t.Fatalf("settings lost: %+v", id)
	}
	if second := newTestManager(t, clock, "ignored", path); second.PublicKey() != first.PublicKey() {
		t.Fatal("migrated key was not saved")
	}
}

func TestUpdatePeerContactKeepsOldValues(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	pc := newTestManager(t, clock, "PC", "")
	phone := newTestManager(t, clock, "Phone", "")
	challenge, _ := phone.CreatePairingChallenge(time.Minute)
	peer, _ := pc.VerifyAndPairPeer(challenge)
	if err := pc.UpdatePeerContact(peer.DeviceID, "Pixel", "android", "192.168.1.9"); err != nil {
		t.Fatal(err)
	}
	if err := pc.UpdatePeerContact(peer.DeviceID, "", "toaster", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := pc.Peer(peer.DeviceID); got.DisplayName != "Pixel" || got.Platform != "android" || got.LastHost != "192.168.1.9" {
		t.Fatalf("unexpected contact %+v", got)
	}
}
