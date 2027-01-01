// Package ring is the small authenticated LAN channel between paired devices.
// It carries connection codes, quick texts and "find my device" requests, never
// file data. Both sides prove their device key before a request is read.
package ring

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"croccoc/backend/identity"
)

const (
	DefaultPort = 47920

	MaxTextBytes = 16384

	maxFrame         = 65536
	maxConnections   = 8
	maxPerMinute     = 30
	dialTimeout      = 3 * time.Second
	handshakeTimeout = 5 * time.Second
	exchangeTimeout  = 15 * time.Second
	closeTimeout     = 2 * time.Second

	signatureDomain = "croccoc.ring.v1"
	keyInfo         = "croccoc.ring.v1 keys"
)

const (
	TypePing  = "ping"
	TypeOffer = "offer"
	TypeText  = "text"
	TypeFind  = "find"
	// TypeEnd tells a sender that the other side declined or stopped a transfer.
	TypeEnd  = "end"
	TypePair = "pair"
)

var (
	ErrUnreachable = errors.New("PEER_UNREACHABLE: không kết nối được tới thiết bị trong mạng nội bộ")
	ErrUntrusted   = errors.New("PEER_UNTRUSTED: thiết bị trả lời không đúng khóa đã ghép đôi")
	ErrProtocol    = errors.New("PEER_PROTOCOL: thiết bị trả lời không đúng giao thức")
)

// Peer is the device a caller expects to answer.
type Peer struct {
	DeviceID  string
	PublicKey string
}

// Self is the local device key.
type Self struct {
	DeviceID  string
	PublicKey string
	Sign      func([]byte) (string, error)
}

// Caller is the authenticated device behind an incoming request. Known is false
// for a device that is not paired; it may only ask to pair.
type Caller struct {
	DeviceID  string
	PublicKey string
	RemoteIP  string
	Known     bool
}

// Request is one message to a peer. The fields used depend on Type.
type Request struct {
	Type          string `json:"type"`
	Code          string `json:"code,omitempty"`
	Relay         string `json:"relay,omitempty"`
	RelayPort     int    `json:"relayPort,omitempty"`
	RelayPassword string `json:"relayPassword,omitempty"`
	Count         int    `json:"count,omitempty"`
	Bytes         int64  `json:"bytes,omitempty"`
	Label         string `json:"label,omitempty"`
	Kind          string `json:"kind,omitempty"`
	Body          string `json:"body,omitempty"`
	Payload       string `json:"payload,omitempty"`
	Nonce         string `json:"nonce,omitempty"`
	ProbePort     int    `json:"probePort,omitempty"`
}

// RelayInfo is the LAN relay hosted by the answering device.
type RelayInfo struct {
	Port     int    `json:"port"`
	Password string `json:"password"`
}

// Response answers a Request. Error holds a short code when OK is false.
type Response struct {
	OK        bool       `json:"ok"`
	Error     string     `json:"error,omitempty"`
	Name      string     `json:"name,omitempty"`
	Platform  string     `json:"platform,omitempty"`
	Busy      bool       `json:"busy,omitempty"`
	Relay     *RelayInfo `json:"relay,omitempty"`
	Reachable bool       `json:"reachable,omitempty"`
}

type helloFrame struct {
	Version   int    `json:"v"`
	Ephemeral string `json:"e"`
}

type proofFrame struct {
	ID        string `json:"id"`
	To        string `json:"to,omitempty"`
	PublicKey string `json:"pk"`
	Signature string `json:"sig"`
}

// Config connects a Server to the identity store and the app.
type Config struct {
	Port   int
	Self   func() (Self, error)
	Lookup func(deviceID string) (peer Peer, allowed, found bool)
	Handle func(context.Context, Caller, Request) Response
}

// Server answers authenticated requests from the local network.
type Server struct {
	cfg      Config
	listener net.Listener
	ctx      context.Context
	cancel   context.CancelFunc
	limiter  *identity.RateLimiter
	slots    chan struct{}
	wg       sync.WaitGroup
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
}

// Listen starts the server on every IPv4 interface.
func Listen(cfg Config) (*Server, error) {
	listener, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, ErrUnreachable
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg: cfg, listener: listener, ctx: ctx, cancel: cancel,
		limiter: identity.NewRateLimiter(maxPerMinute, time.Minute, nil),
		slots:   make(chan struct{}, maxConnections),
		conns:   make(map[net.Conn]struct{}),
	}
	s.wg.Add(1)
	go s.accept()
	return s, nil
}

// Port is the TCP port in use.
func (s *Server) Port() int { return s.listener.Addr().(*net.TCPAddr).Port }

// Close stops listening and drops open connections.
func (s *Server) Close() {
	s.cancel()
	_ = s.listener.Close()
	s.mu.Lock()
	for conn := range s.conns {
		_ = conn.Close()
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(closeTimeout):
	}
}

func (s *Server) accept() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		ip := conn.RemoteAddr().(*net.TCPAddr).IP
		if !localAddress(ip) || !s.limiter.Allow(ip.String()) {
			_ = conn.Close()
			continue
		}
		select {
		case s.slots <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		s.mu.Lock()
		if s.ctx.Err() != nil {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			defer func() { <-s.slots }()
			defer func() {
				_ = conn.Close()
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
			}()
			s.serve(conn, ip.String())
		}()
	}
}

func localAddress(ip net.IP) bool {
	return ip.To4() != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

func (s *Server) serve(conn net.Conn, remoteIP string) {
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	self, err := s.cfg.Self()
	if err != nil {
		return
	}
	first, err := readFrame(conn)
	if err != nil {
		return
	}
	channel, err := respond(conn, first)
	if err != nil {
		return
	}
	var proof proofFrame
	if channel.receive(&proof) != nil || proof.To != self.DeviceID || !validProof("initiator", channel.transcript, proof, proof.ID, self.DeviceID) {
		return
	}
	peer, allowed, found := s.cfg.Lookup(proof.ID)
	if found && (!allowed || peer.PublicKey != proof.PublicKey) {
		return
	}
	signature, err := self.Sign(proofBytes("responder", channel.transcript, proof.ID, self.DeviceID))
	if err != nil || channel.send(proofFrame{ID: self.DeviceID, PublicKey: self.PublicKey, Signature: signature}) != nil {
		return
	}
	_ = conn.SetDeadline(time.Now().Add(exchangeTimeout))
	var request Request
	if channel.receive(&request) != nil || (!found && request.Type != TypePair) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, exchangeTimeout)
	defer cancel()
	_ = channel.send(s.cfg.Handle(ctx, Caller{
		DeviceID: proof.ID, PublicKey: proof.PublicKey, RemoteIP: remoteIP, Known: found,
	}, request))
}

// Address adds the default port to an "IPv4" or "IPv4:port" peer address.
func Address(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	host, port, err := net.SplitHostPort(raw)
	if err != nil {
		host, port = raw, strconv.Itoa(DefaultPort)
	}
	ip := net.ParseIP(host)
	number, err := strconv.Atoi(port)
	if ip == nil || !localAddress(ip) || err != nil || number < 1 || number > 65535 {
		return "", false
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(number)), true
}

// Call sends one request to a peer and returns its answer. The answer counts
// only if the device at address holds the key in peer.
func Call(ctx context.Context, address string, self Self, peer Peer, request Request) (Response, error) {
	target, ok := Address(address)
	if !ok {
		return Response{}, ErrUnreachable
	}
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp4", target)
	if err != nil {
		return Response{}, ErrUnreachable
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))

	channel, err := initiate(conn)
	if err != nil {
		return Response{}, err
	}
	signature, err := self.Sign(proofBytes("initiator", channel.transcript, self.DeviceID, peer.DeviceID))
	if err != nil {
		return Response{}, err
	}
	if channel.send(proofFrame{ID: self.DeviceID, To: peer.DeviceID, PublicKey: self.PublicKey, Signature: signature}) != nil {
		return Response{}, ErrProtocol
	}
	var proof proofFrame
	// A peer that does not know or trust this device closes here.
	if err := channel.receive(&proof); err != nil {
		return Response{}, ErrUntrusted
	}
	if proof.ID != peer.DeviceID || proof.PublicKey != peer.PublicKey ||
		!validProof("responder", channel.transcript, proof, self.DeviceID, peer.DeviceID) {
		return Response{}, ErrUntrusted
	}
	_ = conn.SetDeadline(time.Now().Add(exchangeTimeout))
	if channel.send(request) != nil {
		return Response{}, ErrProtocol
	}
	var response Response
	if channel.receive(&response) != nil {
		return Response{}, ErrProtocol
	}
	return response, nil
}

func proofBytes(role string, transcript []byte, initiatorID, responderID string) []byte {
	return []byte(strings.Join([]string{signatureDomain, role, hex.EncodeToString(transcript), initiatorID, responderID}, "|"))
}

func validProof(role string, transcript []byte, proof proofFrame, initiatorID, responderID string) bool {
	id, err := identity.DeviceIDFromPublicKey(proof.PublicKey)
	return err == nil && id == proof.ID &&
		identity.VerifySignature(proof.PublicKey, proofBytes(role, transcript, initiatorID, responderID), proof.Signature)
}

// channel is the encrypted part of a connection. Nonces are counters, so each
// direction has its own key and frames cannot be replayed or reordered.
type channel struct {
	conn       net.Conn
	transcript []byte
	out, in    cipher.AEAD
	sent, read uint64
}

func initiate(conn net.Conn) (*channel, error) {
	private, first, err := newHello()
	if err != nil {
		return nil, err
	}
	// Something else can own the address now. Without an answer the device is
	// not there.
	if writeFrame(conn, first) != nil {
		return nil, ErrUnreachable
	}
	second, err := readFrame(conn)
	if err != nil {
		return nil, ErrUnreachable
	}
	return newChannel(conn, private, second, first, second, true)
}

func respond(conn net.Conn, first []byte) (*channel, error) {
	private, second, err := newHello()
	if err != nil {
		return nil, err
	}
	result, err := newChannel(conn, private, first, first, second, false)
	if err != nil {
		return nil, err
	}
	return result, writeFrame(conn, second)
}

func newHello() (*ecdh.PrivateKey, []byte, error) {
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	spki, err := x509.MarshalPKIXPublicKey(private.PublicKey())
	if err != nil {
		return nil, nil, err
	}
	frame, err := json.Marshal(helloFrame{Version: 1, Ephemeral: base64.StdEncoding.EncodeToString(spki)})
	return private, frame, err
}

func newChannel(conn net.Conn, private *ecdh.PrivateKey, remote, first, second []byte, initiator bool) (*channel, error) {
	var hello helloFrame
	if json.Unmarshal(remote, &hello) != nil || hello.Version != 1 {
		return nil, ErrProtocol
	}
	spki, err := base64.StdEncoding.DecodeString(hello.Ephemeral)
	if err != nil {
		return nil, ErrProtocol
	}
	parsed, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return nil, ErrProtocol
	}
	remoteKey, ok := parsed.(*ecdsa.PublicKey)
	if !ok {
		return nil, ErrProtocol
	}
	public, err := remoteKey.ECDH()
	if err != nil {
		return nil, ErrProtocol
	}
	secret, err := private.ECDH(public)
	if err != nil {
		return nil, ErrProtocol
	}
	hash := sha256.New()
	hash.Write(first)
	hash.Write(second)
	transcript := hash.Sum(nil)
	keys, err := hkdf.Key(sha256.New, secret, transcript, keyInfo, 64)
	if err != nil {
		return nil, err
	}
	toResponder, err := newAEAD(keys[:32])
	if err != nil {
		return nil, err
	}
	toInitiator, err := newAEAD(keys[32:])
	if err != nil {
		return nil, err
	}
	result := &channel{conn: conn, transcript: transcript, out: toResponder, in: toInitiator}
	if !initiator {
		result.out, result.in = toInitiator, toResponder
	}
	return result, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func counterNonce(counter uint64) []byte {
	nonce := make([]byte, 12)
	binary.BigEndian.PutUint64(nonce[4:], counter)
	return nonce
}

func (c *channel) send(value any) error {
	plain, err := json.Marshal(value)
	if err != nil {
		return err
	}
	sealed := c.out.Seal(nil, counterNonce(c.sent), plain, nil)
	c.sent++
	return writeFrame(c.conn, sealed)
}

func (c *channel) receive(target any) error {
	sealed, err := readFrame(c.conn)
	if err != nil {
		return err
	}
	plain, err := c.in.Open(nil, counterNonce(c.read), sealed, nil)
	if err != nil {
		return ErrProtocol
	}
	c.read++
	return json.Unmarshal(plain, target)
}

func writeFrame(w io.Writer, body []byte) error {
	if len(body) == 0 || len(body) > maxFrame {
		return ErrProtocol
	}
	frame := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(frame, uint32(len(body)))
	copy(frame[4:], body)
	_, err := w.Write(frame)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > maxFrame {
		return nil, ErrProtocol
	}
	body := make([]byte, size)
	_, err := io.ReadFull(r, body)
	return body, err
}
