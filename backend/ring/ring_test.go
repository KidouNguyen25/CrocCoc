package ring

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"croccoc/backend/identity"
)

type device struct {
	manager *identity.Manager
}

func newDevice(t *testing.T, name string) device {
	t.Helper()
	manager, err := identity.OpenManager(identity.Options{DefaultDisplayName: name, SpamMaxPerPeer: 100})
	if err != nil {
		t.Fatal(err)
	}
	return device{manager}
}

func (d device) self() Self {
	id := d.manager.Identity()
	return Self{DeviceID: id.DeviceID, PublicKey: id.PublicKey, Sign: d.manager.Sign}
}

func (d device) peer() Peer {
	id := d.manager.Identity()
	return Peer{DeviceID: id.DeviceID, PublicKey: id.PublicKey}
}

func (d device) trust(t *testing.T, other device) {
	t.Helper()
	challenge, err := other.manager.CreatePairingChallenge(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.manager.VerifyAndPairPeer(challenge); err != nil {
		t.Fatal(err)
	}
}

func (d device) lookup(deviceID string) (Peer, bool, bool) {
	stored, found := d.manager.Peer(deviceID)
	return Peer{DeviceID: stored.DeviceID, PublicKey: stored.PublicKey},
		!stored.Blocked && !stored.RequiresRevalidation && !stored.IdentityChanged, found
}

func serve(t *testing.T, d device, handle func(context.Context, Caller, Request) Response) string {
	t.Helper()
	server, err := Listen(Config{
		Self:   func() (Self, error) { return d.self(), nil },
		Lookup: d.lookup,
		Handle: handle,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(server.Port()))
}

func TestPairedDevicesExchangeOneRequest(t *testing.T) {
	pc, phone := newDevice(t, "PC"), newDevice(t, "Phone")
	pc.trust(t, phone)
	phone.trust(t, pc)
	var caller Caller
	address := serve(t, pc, func(_ context.Context, from Caller, request Request) Response {
		caller = from
		return Response{OK: true, Name: request.Body, Relay: &RelayInfo{Port: 47921, Password: "p"}}
	})
	text := strings.Repeat("xin chào ", 1500)
	response, err := Call(t.Context(), address, phone.self(), pc.peer(), Request{Type: TypeText, Body: text})
	if err != nil || !response.OK || response.Name != text || response.Relay.Port != 47921 {
		t.Fatalf("response %+v err %v", response.OK, err)
	}
	if !caller.Known || caller.DeviceID != phone.peer().DeviceID || caller.RemoteIP != "127.0.0.1" {
		t.Fatalf("caller %+v", caller)
	}
}

func TestStrangerMayOnlyPair(t *testing.T) {
	pc, stranger := newDevice(t, "PC"), newDevice(t, "Stranger")
	var calls atomic.Int32
	address := serve(t, pc, func(_ context.Context, from Caller, _ Request) Response {
		calls.Add(1)
		return Response{OK: !from.Known}
	})
	if _, err := Call(t.Context(), address, stranger.self(), pc.peer(), Request{Type: TypeOffer, Code: "x"}); err == nil {
		t.Fatal("stranger sent an offer")
	}
	if calls.Load() != 0 {
		t.Fatal("handler saw a stranger's offer")
	}
	response, err := Call(t.Context(), address, stranger.self(), pc.peer(), Request{Type: TypePair})
	if err != nil || !response.OK {
		t.Fatalf("pair request: %+v %v", response, err)
	}
}

func TestWrongOrBlockedDevicesAreRefused(t *testing.T) {
	pc, phone, other := newDevice(t, "PC"), newDevice(t, "Phone"), newDevice(t, "Other")
	pc.trust(t, phone)
	address := serve(t, pc, func(context.Context, Caller, Request) Response { return Response{OK: true} })

	if _, err := Call(t.Context(), address, phone.self(), other.peer(), Request{Type: TypePing}); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("answer from another device accepted: %v", err)
	}
	impostor := other.self()
	impostor.DeviceID = phone.peer().DeviceID
	if _, err := Call(t.Context(), address, impostor, pc.peer(), Request{Type: TypePing}); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("impostor accepted: %v", err)
	}
	if _, err := pc.manager.SetPeerBlocked(phone.peer().DeviceID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := Call(t.Context(), address, phone.self(), pc.peer(), Request{Type: TypePair}); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("blocked device accepted: %v", err)
	}
}

func TestAnAddressThatDoesNotAnswerIsUnreachable(t *testing.T) {
	pc, phone := newDevice(t, "PC"), newDevice(t, "Phone")
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	if _, err := Call(t.Context(), listener.Addr().String(), phone.self(), pc.peer(), Request{Type: TypePing}); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

// A recorded first flight cannot be reused: the server's fresh key changes the
// transcript, so the recorded proof does not decrypt.
func TestReplayedAndTamperedFramesAreDropped(t *testing.T) {
	pc, phone := newDevice(t, "PC"), newDevice(t, "Phone")
	pc.trust(t, phone)
	var calls atomic.Int32
	address := serve(t, pc, func(context.Context, Caller, Request) Response {
		calls.Add(1)
		return Response{OK: true}
	})
	recorded := recordCall(t, address, phone, pc)
	before := calls.Load()

	conn, err := net.Dial("tcp4", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	hello := 4 + binary.BigEndian.Uint32(recorded)
	_, _ = conn.Write(recorded[:hello])
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := readFrame(conn); err != nil {
		t.Fatalf("server hello: %v", err)
	}
	_, _ = conn.Write(recorded[hello:])
	if _, err := readFrame(conn); err == nil {
		t.Fatal("server answered a replayed proof")
	}
	if calls.Load() != before {
		t.Fatal("handler ran for a replay")
	}
}

func recordCall(t *testing.T, address string, from, to device) []byte {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	sent := make(chan []byte, 1)
	go func() {
		client, err := listener.Accept()
		if err != nil {
			sent <- nil
			return
		}
		server, err := net.Dial("tcp4", address)
		if err != nil {
			sent <- nil
			return
		}
		var log bytes.Buffer
		done := make(chan struct{})
		go func() { _, _ = io.Copy(client, server); _ = client.Close(); close(done) }()
		_, _ = io.Copy(io.MultiWriter(server, &log), client)
		_ = server.Close()
		<-done
		sent <- log.Bytes()
	}()
	if _, err := Call(t.Context(), listener.Addr().String(), from.self(), to.peer(), Request{Type: TypePing}); err != nil {
		t.Fatal(err)
	}
	return <-sent
}

func TestServerDropsOversizedFramesAndLimitsCallers(t *testing.T) {
	pc, phone := newDevice(t, "PC"), newDevice(t, "Phone")
	pc.trust(t, phone)
	address := serve(t, pc, func(context.Context, Caller, Request) Response { return Response{OK: true} })
	conn, err := net.Dial("tcp4", address)
	if err != nil {
		t.Fatal(err)
	}
	_ = binary.Write(conn, binary.BigEndian, uint32(maxFrame+1))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("server answered an oversized frame")
	}
	conn.Close()

	failed := false
	for range maxPerMinute + 1 {
		if _, err := Call(t.Context(), address, phone.self(), pc.peer(), Request{Type: TypePing}); err != nil {
			failed = true
		}
	}
	if !failed {
		t.Fatal("caller was never limited")
	}
}

func TestAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"192.168.1.5":     "192.168.1.5:47920",
		" 10.0.2.2:5000 ": "10.0.2.2:5000",
		"127.0.0.1":       "127.0.0.1:47920",
		"8.8.8.8":         "",
		"example.org":     "",
		"192.168.1.5:0":   "",
		"":                "",
	} {
		if got, ok := Address(raw); got != want || ok != (want != "") {
			t.Fatalf("%q: got %q %v", raw, got, ok)
		}
	}
}
