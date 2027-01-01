// Package identity manages local device cryptographic identity, peer trust,
// Close Friends permissions, visibility modes, anti-spam limits, mutual pairing
// challenges, and private-key-free settings export/import.
package identity

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	VisibilityEveryone = "everyone"
	VisibilityTrusted  = "trusted"
	VisibilityHidden   = "hidden"

	MaxDisplayNameRunes = 48
	MaxTrustedPeers     = 256
	MaxReplayNonces     = 512
	MaxRateLimitPeers   = 256
	MaxImportBytes      = 256 << 10

	DefaultPairingTTL     = 2 * time.Minute
	DefaultSpamWindow     = time.Minute
	DefaultSpamMaxPerPeer = 12
	ExportFormatVersion   = 1

	pairingDomain  = "croccoc.pair.v1"
	presenceDomain = "croccoc.presence.v1"

	recordVersion   = 2
	maxPairingHosts = 4
)

var (
	ErrInvalidInput      = errors.New("INVALID_INPUT: dữ liệu danh tính hoặc thiết bị không hợp lệ")
	ErrInvalidSignature  = errors.New("PAIRING_INVALID: chữ ký xác thực ghép đôi không hợp lệ")
	ErrChallengeExpired  = errors.New("PAIRING_EXPIRED: mã ghép đôi đã hết hạn")
	ErrChallengeReplayed = errors.New("PAIRING_REPLAYED: mã ghép đôi đã được sử dụng")
	ErrIdentityChanged   = errors.New("IDENTITY_CHANGED: khóa thiết bị đã thay đổi, cần ghép đôi lại")
	ErrPeerBlocked       = errors.New("PEER_BLOCKED: thiết bị đang nằm trong danh sách chặn")
	ErrPeerNotFound      = errors.New("PEER_NOT_FOUND: không tìm thấy thiết bị")
	ErrRateLimited       = errors.New("RATE_LIMITED: quá nhiều yêu cầu từ thiết bị này")
	ErrPeerLimitReached  = errors.New("PEER_LIMIT: đã đạt giới hạn thiết bị lưu trữ")
	ErrPrivateKeyInFile  = errors.New("INVALID_IMPORT: tệp nhập không được phép chứa khóa riêng")
	ErrStorageFailed     = errors.New("IDENTITY_STORAGE_FAILED: không thể lưu an toàn danh tính thiết bị")
)

// KeySealer wraps and unwraps the serialized private identity seed at rest.
type KeySealer interface {
	Seal(plain []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}

// Identity is the public, non-secret representation of the local device.
type Identity struct {
	DeviceID    string    `json:"deviceID"`
	DisplayName string    `json:"displayName"`
	Label       string    `json:"label"`
	PublicKey   string    `json:"publicKey"`
	KeyVersion  int       `json:"keyVersion"`
	Visibility  string    `json:"visibility"`
	CreatedAt   time.Time `json:"createdAt"`
}

// PeerPermissions stores granular opt-in authorizations for a trusted peer.
type PeerPermissions struct {
	AutoReceive   bool  `json:"autoReceive"`
	ClipboardSync bool  `json:"clipboardSync"`
	MaxAutoBytes  int64 `json:"maxAutoBytes"`
}

// TrustedPeer represents a known, blocked, or imported remote device.
type TrustedPeer struct {
	DeviceID             string          `json:"deviceID"`
	DisplayName          string          `json:"displayName"`
	Label                string          `json:"label"`
	PublicKey            string          `json:"publicKey"`
	CloseFriend          bool            `json:"closeFriend"`
	Permissions          PeerPermissions `json:"permissions"`
	Blocked              bool            `json:"blocked"`
	RequiresRevalidation bool            `json:"requiresRevalidation"`
	IdentityChanged      bool            `json:"identityChanged"`
	PairedAt             time.Time       `json:"pairedAt"`
	LastSeenAt           time.Time       `json:"lastSeenAt"`
	Platform             string          `json:"platform,omitempty"`
	LastHost             string          `json:"lastHost,omitempty"`
}

// PairingChallenge is an authenticated, expiring QR/mutual pairing payload.
// The Android app signs and parses the same fields. Hosts is an unsigned hint.
type PairingChallenge struct {
	Version     int      `json:"version"`
	DeviceID    string   `json:"deviceID"`
	DisplayName string   `json:"displayName"`
	PublicKey   string   `json:"publicKey"`
	Nonce       string   `json:"nonce"`
	IssuedAtMs  int64    `json:"issuedAtMs"`
	ExpiresAtMs int64    `json:"expiresAtMs"`
	Signature   string   `json:"signature"`
	Hosts       []string `json:"hosts,omitempty"`
}

// ExportedPeer omits local trust state that could bypass confirmation after restore.
type ExportedPeer struct {
	DeviceID    string `json:"deviceID"`
	DisplayName string `json:"displayName"`
	PublicKey   string `json:"publicKey"`
	CloseFriend bool   `json:"closeFriend"`
}

// ExportBundle stores portable settings and peer directory without private keys.
type ExportBundle struct {
	Version     int            `json:"version"`
	ExportedAt  time.Time      `json:"exportedAt"`
	DisplayName string         `json:"displayName"`
	Visibility  string         `json:"visibility"`
	Peers       []ExportedPeer `json:"peers"`
}

// OfferCheckResult reports whether an offer is permitted and whether Close Friend
// auto-receive applies.
type OfferCheckResult struct {
	Allowed     bool
	AutoReceive bool
	Reason      string
}

type persistedRecord struct {
	Version     int           `json:"version"`
	DisplayName string        `json:"displayName"`
	Visibility  string        `json:"visibility"`
	KeyVersion  int           `json:"keyVersion"`
	CreatedAt   time.Time     `json:"createdAt"`
	SealedSeed  string        `json:"sealedSeed"`
	Peers       []TrustedPeer `json:"peers"`
}

// Options configures a Manager instance.
type Options struct {
	Path               string
	DefaultDisplayName string
	Sealer             KeySealer
	Now                func() time.Time
	SpamWindow         time.Duration
	SpamMaxPerPeer     int
}

// Manager owns the local device identity, trust database, pairing replay cache,
// and per-peer anti-spam limiter.
type Manager struct {
	mu           sync.Mutex
	path         string
	sealer       KeySealer
	now          func() time.Time
	privateKey   *ecdsa.PrivateKey
	publicKey    string
	deviceID     string
	displayName  string
	visibility   string
	keyVersion   int
	createdAt    time.Time
	peers        map[string]*TrustedPeer
	seenNonces   map[string]time.Time
	issuedNonces map[string]time.Time
	rateLimiter  *RateLimiter
}

// DeriveDeviceID returns the 16-char lowercase hex identifier of a public key
// in X.509 SubjectPublicKeyInfo DER form.
func DeriveDeviceID(spki []byte) string {
	sum := sha256.Sum256(spki)
	return hex.EncodeToString(sum[:8])
}

// DeviceIDFromPublicKey validates a base64 P-256 key and returns its device ID.
func DeviceIDFromPublicKey(encoded string) (string, error) {
	_, spki, err := parsePublicKey(encoded)
	if err != nil {
		return "", err
	}
	return DeriveDeviceID(spki), nil
}

// VerifySignature checks an ECDSA/SHA-256 signature made by a device key.
func VerifySignature(publicKey string, data []byte, signature string) bool {
	key, _, err := parsePublicKey(publicKey)
	if err != nil {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(data)
	return ecdsa.VerifyASN1(key, sum[:], sig)
}

// PresenceID is the hourly rotating ID a device announces on the LAN. Only
// peers that know the public key can link it to the device.
func PresenceID(publicKey string, now time.Time) string {
	return presenceIDAt(publicKey, now.UnixMilli()/3_600_000)
}

func presenceIDAt(publicKey string, epoch int64) string {
	sum := sha256.Sum256([]byte(presenceDomain + "|" + publicKey + "|" + strconv.FormatInt(epoch, 10)))
	return hex.EncodeToString(sum[:8])
}

// FormatLabel returns a human-readable uppercase code matching LAN discovery labels.
func FormatLabel(deviceID string) string {
	if len(deviceID) != 16 {
		return "CrocCoc"
	}
	upper := strings.ToUpper(deviceID)
	return "CrocCoc-" + upper[:8] + "-" + upper[8:]
}

// ValidVisibility reports whether mode is one of the supported visibility policies.
func ValidVisibility(mode string) bool {
	return mode == VisibilityEveryone || mode == VisibilityTrusted || mode == VisibilityHidden
}

// SanitizeDisplayName validates and trims a user-provided device name.
func SanitizeDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || strings.ContainsAny(name, "\x00\r\n\t|") {
		return "", ErrInvalidInput
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", ErrInvalidInput
		}
	}
	if utf8.RuneCountInString(name) > MaxDisplayNameRunes {
		return "", ErrInvalidInput
	}
	return name, nil
}

// OpenManager loads or initializes a durable device identity at opts.Path.
// If opts.Path is empty, the manager operates strictly in memory.
func OpenManager(opts Options) (*Manager, error) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	sealer := opts.Sealer
	if sealer == nil {
		sealer = defaultSealer()
	}
	defaultName := strings.TrimSpace(opts.DefaultDisplayName)
	if defaultName == "" {
		host, err := os.Hostname()
		if err == nil && strings.TrimSpace(host) != "" {
			defaultName = strings.TrimSpace(host)
		} else {
			defaultName = "CrocCoc Device"
		}
	}
	if clean, err := SanitizeDisplayName(defaultName); err == nil {
		defaultName = clean
	} else {
		defaultName = "CrocCoc Device"
	}
	spamWindow := opts.SpamWindow
	if spamWindow <= 0 {
		spamWindow = DefaultSpamWindow
	}
	spamMax := opts.SpamMaxPerPeer
	if spamMax <= 0 {
		spamMax = DefaultSpamMaxPerPeer
	}

	m := &Manager{
		path:         opts.Path,
		sealer:       sealer,
		now:          nowFn,
		displayName:  defaultName,
		visibility:   VisibilityEveryone,
		keyVersion:   1,
		peers:        make(map[string]*TrustedPeer),
		seenNonces:   make(map[string]time.Time),
		issuedNonces: make(map[string]time.Time),
		rateLimiter:  NewRateLimiter(spamMax, spamWindow, nowFn),
	}

	if opts.Path != "" {
		if loaded, err := m.loadFromDisk(); err != nil {
			return nil, err
		} else if loaded {
			return m, nil
		}
	}

	if err := m.generateKey(nowFn().UTC()); err != nil {
		return nil, err
	}
	if opts.Path != "" {
		if err := m.saveLocked(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Manager) generateKey(createdAt time.Time) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return ErrStorageFailed
	}
	if err := m.useKeyLocked(key); err != nil {
		return err
	}
	m.createdAt = createdAt
	return nil
}

func (m *Manager) useKeyLocked(key *ecdsa.PrivateKey) error {
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return ErrStorageFailed
	}
	m.privateKey = key
	m.publicKey = base64.StdEncoding.EncodeToString(spki)
	m.deviceID = DeriveDeviceID(spki)
	return nil
}

func (m *Manager) loadFromDisk() (bool, error) {
	info, err := os.Lstat(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxImportBytes*4 {
		return false, ErrStorageFailed
	}
	raw, err := os.ReadFile(m.path)
	if err != nil {
		return false, ErrStorageFailed
	}
	var rec persistedRecord
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rec); err != nil {
		return false, ErrStorageFailed
	}
	if (rec.Version != 1 && rec.Version != recordVersion) || !ValidVisibility(rec.Visibility) || rec.KeyVersion < 1 {
		return false, ErrStorageFailed
	}
	name, err := SanitizeDisplayName(rec.DisplayName)
	if err != nil {
		return false, ErrStorageFailed
	}
	if rec.Version == 1 {
		// Version 1 used a key type the Android app cannot verify. Its peers can
		// never authenticate again, so only the name and visibility carry over.
		m.displayName = name
		m.visibility = rec.Visibility
		return false, nil
	}
	sealedSeed, err := base64.StdEncoding.DecodeString(rec.SealedSeed)
	if err != nil || len(sealedSeed) == 0 {
		return false, ErrStorageFailed
	}
	seed, err := m.sealer.Open(sealedSeed)
	if err != nil {
		return false, ErrStorageFailed
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), seed)
	clear(seed)
	if err != nil {
		return false, ErrStorageFailed
	}

	peers := make(map[string]*TrustedPeer, len(rec.Peers))
	for _, p := range rec.Peers {
		peerCopy := p
		if !validStoredPeer(&peerCopy) {
			return false, ErrStorageFailed
		}
		peers[peerCopy.DeviceID] = &peerCopy
	}
	if err := m.useKeyLocked(key); err != nil {
		return false, err
	}
	m.displayName = name
	m.visibility = rec.Visibility
	m.keyVersion = rec.KeyVersion
	m.createdAt = rec.CreatedAt
	m.peers = peers
	return true, nil
}

func validStoredPeer(p *TrustedPeer) bool {
	if id, err := DeviceIDFromPublicKey(p.PublicKey); err != nil || id != p.DeviceID {
		return false
	}
	name, err := SanitizeDisplayName(p.DisplayName)
	if err != nil {
		return false
	}
	p.DisplayName = name
	p.Label = FormatLabel(p.DeviceID)
	if p.Permissions.MaxAutoBytes < 0 {
		p.Permissions.MaxAutoBytes = 0
	}
	return true
}

func (m *Manager) saveLocked() error {
	if m.path == "" {
		return nil
	}
	seed, err := m.privateKey.Bytes()
	if err != nil {
		return ErrStorageFailed
	}
	sealedSeed, err := m.sealer.Seal(seed)
	clear(seed)
	if err != nil {
		return ErrStorageFailed
	}
	peers := m.sortedPeersLocked()
	rec := persistedRecord{
		Version:     recordVersion,
		DisplayName: m.displayName,
		Visibility:  m.visibility,
		KeyVersion:  m.keyVersion,
		CreatedAt:   m.createdAt,
		SealedSeed:  base64.StdEncoding.EncodeToString(sealedSeed),
		Peers:       peers,
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return ErrStorageFailed
	}
	dir := filepath.Dir(m.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ErrStorageFailed
	}
	tmp, err := os.CreateTemp(dir, ".identity-*.tmp")
	if err != nil {
		return ErrStorageFailed
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return ErrStorageFailed
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return ErrStorageFailed
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return ErrStorageFailed
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return ErrStorageFailed
	}
	if err := os.Rename(tmpName, m.path); err != nil {
		_ = os.Remove(tmpName)
		return ErrStorageFailed
	}
	return nil
}

// Identity returns the safe public view of the local device identity.
func (m *Manager) Identity() Identity {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.identityLocked()
}

// SetDisplayName updates and persists the human-readable device name.
func (m *Manager) SetDisplayName(raw string) (Identity, error) {
	name, err := SanitizeDisplayName(raw)
	if err != nil {
		return Identity{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.displayName
	m.displayName = name
	if err := m.saveLocked(); err != nil {
		m.displayName = prev
		return Identity{}, err
	}
	return m.identityLocked(), nil
}

// SetVisibility changes the discovery/incoming visibility policy.
func (m *Manager) SetVisibility(mode string) (Identity, error) {
	if !ValidVisibility(mode) {
		return Identity{}, ErrInvalidInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.visibility
	m.visibility = mode
	if err := m.saveLocked(); err != nil {
		m.visibility = prev
		return Identity{}, err
	}
	return m.identityLocked(), nil
}

// RotateIdentity replaces the local keypair and marks all existing peers as
// requiring re-pairing (revoking auto-receive and clipboard sync immediately).
func (m *Manager) RotateIdentity() (Identity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	oldPriv, oldPub, oldID := m.privateKey, m.publicKey, m.deviceID
	oldVer, oldCreated := m.keyVersion, m.createdAt
	type peerBackup struct {
		reval bool
		auto  bool
		clip  bool
	}
	backups := make(map[string]peerBackup, len(m.peers))
	for id, p := range m.peers {
		backups[id] = peerBackup{p.RequiresRevalidation, p.Permissions.AutoReceive, p.Permissions.ClipboardSync}
		p.RequiresRevalidation = true
		p.Permissions.AutoReceive = false
		p.Permissions.ClipboardSync = false
	}
	if err := m.generateKey(m.now().UTC()); err != nil {
		for id, b := range backups {
			if p := m.peers[id]; p != nil {
				p.RequiresRevalidation = b.reval
				p.Permissions.AutoReceive = b.auto
				p.Permissions.ClipboardSync = b.clip
			}
		}
		return Identity{}, err
	}
	m.keyVersion++
	clear(m.seenNonces)
	clear(m.issuedNonces)
	if err := m.saveLocked(); err != nil {
		m.privateKey, m.publicKey, m.deviceID = oldPriv, oldPub, oldID
		m.keyVersion, m.createdAt = oldVer, oldCreated
		for id, b := range backups {
			if p := m.peers[id]; p != nil {
				p.RequiresRevalidation = b.reval
				p.Permissions.AutoReceive = b.auto
				p.Permissions.ClipboardSync = b.clip
			}
		}
		return Identity{}, err
	}
	return m.identityLocked(), nil
}

func (m *Manager) identityLocked() Identity {
	return Identity{
		DeviceID:    m.deviceID,
		DisplayName: m.displayName,
		Label:       FormatLabel(m.deviceID),
		PublicKey:   m.publicKey,
		KeyVersion:  m.keyVersion,
		Visibility:  m.visibility,
		CreatedAt:   m.createdAt,
	}
}

func canonicalPairingBytes(c PairingChallenge) []byte {
	var buf bytes.Buffer
	buf.WriteString(pairingDomain)
	buf.WriteByte('|')
	buf.WriteString(c.DeviceID)
	buf.WriteByte('|')
	buf.WriteString(c.PublicKey)
	buf.WriteByte('|')
	buf.WriteString(c.Nonce)
	buf.WriteByte('|')
	buf.WriteString(strconv.FormatInt(c.IssuedAtMs, 10))
	buf.WriteByte('|')
	buf.WriteString(strconv.FormatInt(c.ExpiresAtMs, 10))
	buf.WriteByte('|')
	buf.WriteString(c.DisplayName)
	return buf.Bytes()
}

// CreatePairingChallenge produces a signed, expiring challenge suitable for QR
// display or manual mutual confirmation.
func (m *Manager) CreatePairingChallenge(ttl time.Duration) (PairingChallenge, error) {
	return m.CreatePairingChallengeWithHosts(ttl, nil)
}

// CreatePairingChallengeWithHosts also names LAN addresses where the scanning
// device can confirm the pairing, and remembers the nonce for AcceptPairRequest.
func (m *Manager) CreatePairingChallengeWithHosts(ttl time.Duration, hosts []string) (PairingChallenge, error) {
	if ttl <= 0 {
		ttl = DefaultPairingTTL
	}
	if ttl > 15*time.Minute {
		ttl = 15 * time.Minute
	}
	var nonceBytes [16]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		return PairingChallenge{}, ErrStorageFailed
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now().UTC()
	challenge := PairingChallenge{
		Version:     1,
		DeviceID:    m.deviceID,
		DisplayName: m.displayName,
		PublicKey:   m.publicKey,
		Nonce:       hex.EncodeToString(nonceBytes[:]),
		IssuedAtMs:  now.UnixMilli(),
		ExpiresAtMs: now.Add(ttl).UnixMilli(),
		Hosts:       append([]string(nil), hosts[:min(len(hosts), maxPairingHosts)]...),
	}
	sig, err := m.signLocked(canonicalPairingBytes(challenge))
	if err != nil {
		return PairingChallenge{}, err
	}
	challenge.Signature = sig
	pruneNonces(m.issuedNonces, now)
	m.issuedNonces[challenge.Nonce] = now.Add(ttl)
	return challenge, nil
}

// PublicKey returns this device's public key as stored by its peers.
func (m *Manager) PublicKey() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.publicKey
}

// Sign signs data with the device key.
func (m *Manager) Sign(data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.signLocked(data)
}

func (m *Manager) signLocked(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	sig, err := ecdsa.SignASN1(rand.Reader, m.privateKey, sum[:])
	if err != nil {
		return "", ErrStorageFailed
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

// AcceptPairRequest stores a device that scanned this device's QR code.
// ownNonce proves that the caller saw a challenge issued here; it works once.
// initiatorID is the device that authenticated the channel carrying the request.
func (m *Manager) AcceptPairRequest(challenge PairingChallenge, ownNonce, initiatorID string) (TrustedPeer, error) {
	if challenge.DeviceID != initiatorID {
		return TrustedPeer{}, ErrInvalidSignature
	}
	m.mu.Lock()
	expires, issued := m.issuedNonces[ownNonce]
	delete(m.issuedNonces, ownNonce)
	now := m.now().UTC()
	m.mu.Unlock()
	if !issued {
		return TrustedPeer{}, ErrInvalidSignature
	}
	if !expires.After(now) {
		return TrustedPeer{}, ErrChallengeExpired
	}
	return m.RevalidateAndRepair(challenge)
}

// Peer returns one stored peer.
func (m *Manager) Peer(deviceID string) (TrustedPeer, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.peers[deviceID]; p != nil {
		return *p, true
	}
	return TrustedPeer{}, false
}

// UpdatePeerContact stores what an authenticated peer last reported about
// itself. Empty values keep the stored ones.
func (m *Manager) UpdatePeerContact(deviceID, displayName, platform, lastHost string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.peers[deviceID]
	if p == nil {
		return ErrPeerNotFound
	}
	previous := *p
	if name, err := SanitizeDisplayName(displayName); err == nil {
		p.DisplayName = name
	}
	if platform == "windows" || platform == "android" {
		p.Platform = platform
	}
	if lastHost != "" {
		p.LastHost = lastHost
	}
	changed := p.DisplayName != previous.DisplayName || p.Platform != previous.Platform || p.LastHost != previous.LastHost
	p.LastSeenAt = m.now().UTC()
	// The time alone is not worth a disk write on every ping.
	if !changed && p.LastSeenAt.Sub(previous.LastSeenAt) < time.Hour {
		return nil
	}
	if err := m.saveLocked(); err != nil {
		*p = previous
		return err
	}
	return nil
}

// PeerByPresence finds the paired peer behind an announced presence ID. One
// hour of clock difference on either side is tolerated.
func (m *Manager) PeerByPresence(presenceID string, now time.Time) (TrustedPeer, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	epoch := now.UnixMilli() / 3_600_000
	for _, p := range m.peers {
		for _, e := range []int64{epoch, epoch - 1, epoch + 1} {
			if presenceIDAt(p.PublicKey, e) == presenceID {
				return *p, true
			}
		}
	}
	return TrustedPeer{}, false
}

// VerifyAndPairPeer verifies a remote device's signed pairing challenge, guards
// against replay and expiry, rejects key mismatches for an existing device ID,
// and stores the peer as trusted (with default-deny Close Friend permissions).
func (m *Manager) VerifyAndPairPeer(challenge PairingChallenge) (TrustedPeer, error) {
	if challenge.Version != 1 || len(challenge.Nonce) != 32 || strings.ToLower(challenge.Nonce) != challenge.Nonce {
		return TrustedPeer{}, ErrInvalidSignature
	}
	if _, err := hex.DecodeString(challenge.Nonce); err != nil {
		return TrustedPeer{}, ErrInvalidSignature
	}
	cleanName, err := SanitizeDisplayName(challenge.DisplayName)
	if err != nil {
		return TrustedPeer{}, ErrInvalidInput
	}
	challenge.DisplayName = cleanName

	derivedID, err := DeviceIDFromPublicKey(challenge.PublicKey)
	if err != nil || derivedID != challenge.DeviceID {
		return TrustedPeer{}, ErrInvalidSignature
	}
	if !VerifySignature(challenge.PublicKey, canonicalPairingBytes(challenge), challenge.Signature) {
		return TrustedPeer{}, ErrInvalidSignature
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if derivedID == m.deviceID {
		return TrustedPeer{}, ErrInvalidInput
	}
	now := m.now().UTC()
	nowMs := now.UnixMilli()
	if challenge.ExpiresAtMs < nowMs || challenge.IssuedAtMs > nowMs+time.Minute.Milliseconds() || challenge.ExpiresAtMs <= challenge.IssuedAtMs {
		return TrustedPeer{}, ErrChallengeExpired
	}
	pruneNonces(m.seenNonces, now)
	replayKey := derivedID + ":" + challenge.Nonce
	if _, seen := m.seenNonces[replayKey]; seen {
		return TrustedPeer{}, ErrChallengeReplayed
	}
	if !m.rateLimiter.Allow(derivedID) {
		return TrustedPeer{}, ErrRateLimited
	}

	existing := m.peers[derivedID]
	if existing != nil && existing.Blocked {
		return TrustedPeer{}, ErrPeerBlocked
	}
	if existing != nil && existing.PublicKey != challenge.PublicKey {
		existing.IdentityChanged = true
		existing.RequiresRevalidation = true
		existing.Permissions.AutoReceive = false
		existing.Permissions.ClipboardSync = false
		_ = m.saveLocked()
		return TrustedPeer{}, ErrIdentityChanged
	}
	if existing == nil && len(m.peers) >= MaxTrustedPeers {
		return TrustedPeer{}, ErrPeerLimitReached
	}

	if len(m.seenNonces) >= MaxReplayNonces {
		pruneNonces(m.seenNonces, now)
		for k := range m.seenNonces {
			if len(m.seenNonces) < MaxReplayNonces {
				break
			}
			delete(m.seenNonces, k)
		}
	}
	m.seenNonces[replayKey] = time.UnixMilli(challenge.ExpiresAtMs)

	var peer *TrustedPeer
	if existing != nil {
		peer = existing
		peer.DisplayName = cleanName
		peer.RequiresRevalidation = false
		peer.IdentityChanged = false
		peer.LastSeenAt = now
		peer.PairedAt = now
	} else {
		peer = &TrustedPeer{
			DeviceID:             derivedID,
			DisplayName:          cleanName,
			Label:                FormatLabel(derivedID),
			PublicKey:            challenge.PublicKey,
			CloseFriend:          false,
			Permissions:          PeerPermissions{},
			Blocked:              false,
			RequiresRevalidation: false,
			IdentityChanged:      false,
			PairedAt:             now,
			LastSeenAt:           now,
		}
		m.peers[derivedID] = peer
	}
	if err := m.saveLocked(); err != nil {
		if existing == nil {
			delete(m.peers, derivedID)
		}
		return TrustedPeer{}, err
	}
	return *peer, nil
}

// RevalidateAndRepair replaces a peer whose key changed only after explicit
// user confirmation on a freshly signed pairing challenge.
func (m *Manager) RevalidateAndRepair(challenge PairingChallenge) (TrustedPeer, error) {
	derivedID, err := DeviceIDFromPublicKey(challenge.PublicKey)
	if err != nil || derivedID != challenge.DeviceID {
		return TrustedPeer{}, ErrInvalidSignature
	}
	m.mu.Lock()
	if existing := m.peers[derivedID]; existing != nil && existing.PublicKey != challenge.PublicKey {
		// Remove stale record temporarily so VerifyAndPairPeer performs full check cleanly.
		backup := *existing
		delete(m.peers, derivedID)
		m.mu.Unlock()
		paired, err := m.VerifyAndPairPeer(challenge)
		if err != nil {
			m.mu.Lock()
			if m.peers[derivedID] == nil {
				m.peers[derivedID] = &backup
			}
			m.mu.Unlock()
			return TrustedPeer{}, err
		}
		return paired, nil
	}
	m.mu.Unlock()
	return m.VerifyAndPairPeer(challenge)
}

func pruneNonces(nonces map[string]time.Time, now time.Time) {
	for k, exp := range nonces {
		if !exp.After(now) {
			delete(nonces, k)
		}
	}
}

// ListPeers returns all known peers sorted by display name then device ID.
func (m *Manager) ListPeers() []TrustedPeer {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sortedPeersLocked()
}

func (m *Manager) sortedPeersLocked() []TrustedPeer {
	out := make([]TrustedPeer, 0, len(m.peers))
	for _, p := range m.peers {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DisplayName != out[j].DisplayName {
			return out[i].DisplayName < out[j].DisplayName
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	return out
}

// SetPeerTrust updates manual Close Friend status and granular permissions.
// AutoReceive and ClipboardSync are forcibly denied unless CloseFriend is true
// and the peer is neither blocked nor awaiting revalidation.
func (m *Manager) SetPeerTrust(deviceID string, closeFriend bool, perms PeerPermissions) (TrustedPeer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.peers[deviceID]
	if p == nil {
		return TrustedPeer{}, ErrPeerNotFound
	}
	if p.Blocked {
		return TrustedPeer{}, ErrPeerBlocked
	}
	if perms.MaxAutoBytes < 0 {
		return TrustedPeer{}, ErrInvalidInput
	}
	if !closeFriend || p.RequiresRevalidation || p.IdentityChanged {
		perms.AutoReceive = false
		perms.ClipboardSync = false
	}
	prevFriend, prevPerms := p.CloseFriend, p.Permissions
	p.CloseFriend = closeFriend
	p.Permissions = perms
	if err := m.saveLocked(); err != nil {
		p.CloseFriend, p.Permissions = prevFriend, prevPerms
		return TrustedPeer{}, err
	}
	return *p, nil
}

// SetPeerBlocked toggles blocklist membership. Blocking immediately revokes
// Close Friend authorization and permissions.
func (m *Manager) SetPeerBlocked(deviceID string, blocked bool) (TrustedPeer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.peers[deviceID]
	if p == nil {
		return TrustedPeer{}, ErrPeerNotFound
	}
	prevBlocked, prevFriend, prevPerms := p.Blocked, p.CloseFriend, p.Permissions
	p.Blocked = blocked
	if blocked {
		p.CloseFriend = false
		p.Permissions = PeerPermissions{}
	}
	if err := m.saveLocked(); err != nil {
		p.Blocked, p.CloseFriend, p.Permissions = prevBlocked, prevFriend, prevPerms
		return TrustedPeer{}, err
	}
	return *p, nil
}

// RemovePeer deletes a peer record permanently.
func (m *Manager) RemovePeer(deviceID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	backup := m.peers[deviceID]
	if backup == nil {
		return ErrPeerNotFound
	}
	delete(m.peers, deviceID)
	if err := m.saveLocked(); err != nil {
		m.peers[deviceID] = backup
		return err
	}
	return nil
}

// EvaluateIncomingOffer enforces blocklist, anti-spam rate limiting, visibility,
// identity continuity, and Close Friends auto-receive authorization.
func (m *Manager) EvaluateIncomingOffer(deviceID, publicKey string, totalBytes int64, viaExplicitCode bool) OfferCheckResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.rateLimiter.Allow(deviceID) {
		return OfferCheckResult{Allowed: false, Reason: ErrRateLimited.Error()}
	}
	peer := m.peers[deviceID]
	if peer != nil && peer.Blocked {
		return OfferCheckResult{Allowed: false, Reason: ErrPeerBlocked.Error()}
	}
	if peer != nil && publicKey != "" && peer.PublicKey != publicKey {
		peer.IdentityChanged = true
		peer.RequiresRevalidation = true
		peer.Permissions.AutoReceive = false
		peer.Permissions.ClipboardSync = false
		_ = m.saveLocked()
		return OfferCheckResult{Allowed: false, Reason: ErrIdentityChanged.Error()}
	}
	if m.visibility == VisibilityHidden && !viaExplicitCode {
		return OfferCheckResult{Allowed: false, Reason: "HIDDEN_MODE"}
	}
	if m.visibility == VisibilityTrusted && !viaExplicitCode {
		if peer == nil || peer.RequiresRevalidation || peer.IdentityChanged {
			return OfferCheckResult{Allowed: false, Reason: "TRUSTED_ONLY"}
		}
	}
	auto := peer != nil &&
		!peer.Blocked &&
		!peer.RequiresRevalidation &&
		!peer.IdentityChanged &&
		publicKey != "" &&
		peer.PublicKey == publicKey &&
		peer.CloseFriend &&
		peer.Permissions.AutoReceive &&
		(peer.Permissions.MaxAutoBytes <= 0 || totalBytes <= peer.Permissions.MaxAutoBytes)
	if auto {
		peer.LastSeenAt = m.now().UTC()
	}
	return OfferCheckResult{Allowed: true, AutoReceive: auto}
}

// ExportBundle exports portable display settings and known peers strictly
// without private keys or active auto-receive authorizations.
func (m *Manager) ExportBundle() ExportBundle {
	m.mu.Lock()
	defer m.mu.Unlock()
	sorted := m.sortedPeersLocked()
	peers := make([]ExportedPeer, 0, len(sorted))
	for _, p := range sorted {
		if p.Blocked {
			continue
		}
		peers = append(peers, ExportedPeer{
			DeviceID:    p.DeviceID,
			DisplayName: p.DisplayName,
			PublicKey:   p.PublicKey,
			CloseFriend: p.CloseFriend,
		})
	}
	return ExportBundle{
		Version:     ExportFormatVersion,
		ExportedAt:  m.now().UTC(),
		DisplayName: m.displayName,
		Visibility:  m.visibility,
		Peers:       peers,
	}
}

// ImportBundleJSON validates and restores settings and peer directory without
// ever accepting private keys or restoring silent auto-receive authorization.
func (m *Manager) ImportBundleJSON(raw []byte) (int, error) {
	if len(raw) == 0 || len(raw) > MaxImportBytes {
		return 0, ErrInvalidInput
	}
	// Reject any payload that smuggles private key fields anywhere at top level.
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return 0, ErrInvalidInput
	}
	for k := range probe {
		lower := strings.ToLower(k)
		if strings.Contains(lower, "private") || strings.Contains(lower, "secret") || strings.Contains(lower, "seed") {
			return 0, ErrPrivateKeyInFile
		}
	}
	var bundle ExportBundle
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&bundle); err != nil {
		return 0, ErrInvalidInput
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		return 0, ErrInvalidInput
	}
	if bundle.Version != ExportFormatVersion || !ValidVisibility(bundle.Visibility) || len(bundle.Peers) > MaxTrustedPeers {
		return 0, ErrInvalidInput
	}
	name, err := SanitizeDisplayName(bundle.DisplayName)
	if err != nil {
		return 0, ErrInvalidInput
	}
	validated := make([]TrustedPeer, 0, len(bundle.Peers))
	seenIDs := make(map[string]struct{}, len(bundle.Peers))
	for _, ep := range bundle.Peers {
		if id, err := DeviceIDFromPublicKey(ep.PublicKey); err != nil || id != ep.DeviceID {
			return 0, ErrInvalidInput
		}
		peerName, err := SanitizeDisplayName(ep.DisplayName)
		if err != nil {
			return 0, ErrInvalidInput
		}
		if _, dup := seenIDs[ep.DeviceID]; dup {
			return 0, ErrInvalidInput
		}
		seenIDs[ep.DeviceID] = struct{}{}
		validated = append(validated, TrustedPeer{
			DeviceID:             ep.DeviceID,
			DisplayName:          peerName,
			Label:                FormatLabel(ep.DeviceID),
			PublicKey:            ep.PublicKey,
			CloseFriend:          ep.CloseFriend,
			Permissions:          PeerPermissions{}, // Always stripped on restore
			Blocked:              false,
			RequiresRevalidation: true, // Always requires revalidation after restore
		})
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	prevName, prevVis := m.displayName, m.visibility
	prevPeers := make(map[string]*TrustedPeer, len(m.peers))
	for id, p := range m.peers {
		cp := *p
		prevPeers[id] = &cp
	}

	m.displayName = name
	m.visibility = bundle.Visibility
	imported := 0
	for _, vp := range validated {
		if vp.DeviceID == m.deviceID {
			continue
		}
		if existing := m.peers[vp.DeviceID]; existing != nil {
			if existing.Blocked {
				continue
			}
			if existing.PublicKey != vp.PublicKey {
				existing.IdentityChanged = true
			}
			existing.RequiresRevalidation = true
			existing.Permissions = PeerPermissions{}
			imported++
			continue
		}
		if len(m.peers) >= MaxTrustedPeers {
			break
		}
		cp := vp
		m.peers[vp.DeviceID] = &cp
		imported++
	}
	if err := m.saveLocked(); err != nil {
		m.displayName, m.visibility, m.peers = prevName, prevVis, prevPeers
		return 0, err
	}
	return imported, nil
}

func parsePublicKey(encoded string) (*ecdsa.PublicKey, []byte, error) {
	if len(encoded) > 256 {
		return nil, nil, ErrInvalidSignature
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, nil, ErrInvalidSignature
	}
	parsed, err := x509.ParsePKIXPublicKey(raw)
	if err != nil {
		return nil, nil, ErrInvalidSignature
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, nil, ErrInvalidSignature
	}
	return key, raw, nil
}

// RateLimiter implements a bounded sliding-window rate limiter per peer ID.
type RateLimiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	now     func() time.Time
	entries map[string][]time.Time
}

// NewRateLimiter creates a per-peer sliding-window limiter.
func NewRateLimiter(maxRequests int, window time.Duration, now func() time.Time) *RateLimiter {
	if maxRequests < 1 {
		maxRequests = DefaultSpamMaxPerPeer
	}
	if window <= 0 {
		window = DefaultSpamWindow
	}
	if now == nil {
		now = time.Now
	}
	return &RateLimiter{
		max:     maxRequests,
		window:  window,
		now:     now,
		entries: make(map[string][]time.Time),
	}
}

// Allow records an attempt from key and reports whether it fits inside the window.
func (r *RateLimiter) Allow(key string) bool {
	if key == "" {
		key = "_unknown"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now().UTC()
	cutoff := now.Add(-r.window)
	if len(r.entries) >= MaxRateLimitPeers {
		for k, times := range r.entries {
			kept := times[:0]
			for _, ts := range times {
				if ts.After(cutoff) {
					kept = append(kept, ts)
				}
			}
			if len(kept) == 0 {
				delete(r.entries, k)
			} else {
				r.entries[k] = kept
			}
		}
		if _, exists := r.entries[key]; !exists && len(r.entries) >= MaxRateLimitPeers {
			return false
		}
	}
	times := r.entries[key]
	kept := times[:0]
	for _, ts := range times {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= r.max {
		r.entries[key] = kept
		return false
	}
	r.entries[key] = append(kept, now)
	return true
}
