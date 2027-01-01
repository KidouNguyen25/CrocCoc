package discovery

import (
	"context"
	"fmt"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestDiscoveryWireContainsOnlyEphemeralID(t *testing.T) {
	id:="0011223344556677"
	packet,err:=advertisement(id)
	if err!=nil {t.Fatal(err)}
	ask,records:=parsePacket(packet)
	if ask||len(records)!=1||records[0].id!=id||records[0].ttl!=advertisedTTL {t.Fatalf("records=%v",records)}
	ask,records=parsePacket(query())
	if !ask||len(records)!=0 {t.Fatal("query did not parse")}
	for _,raw:=range [][]byte{nil,make([]byte,maxPacket+1),{1,2,3},append([]byte{0,0,0,0,255,255},make([]byte,6)...)} {
		if ask,records:=parsePacket(raw);ask||len(records)>0 {t.Fatal("accepted malformed packet")}
	}
	var message dnsmessage.Message
	if err:=message.Unpack(packet);err!=nil {t.Fatal(err)}
	message.Answers[0].Header.TTL=9999
	raw,err:=message.Pack()
	if err!=nil {t.Fatal(err)}
	_,records=parsePacket(raw)
	if len(records)!=1||records[0].ttl!=advertisedTTL {t.Fatal("TTL not capped")}
	message.Answers[0].Body=&dnsmessage.PTRResource{PTR:dnsmessage.MustNewName("arbitrary-name._croccoc._udp.local.")}
	raw,err=message.Pack()
	if err!=nil {t.Fatal(err)}
	if _,records:=parsePacket(raw);len(records)!=0 {t.Fatal("accepted arbitrary identity")}
}

func TestDiscoveryCacheBoundsExpiryAndStop(t *testing.T) {
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	r:=&run{ctx:ctx,cancel:cancel,id:"0011223344556677",peers:map[string]time.Time{}}
	s:=&Service{active:r}
	now:=time.Now()
	s.merge(r,[]record{{id:r.id,ttl:30},{id:"aabbccdd00112233",ttl:30},{id:"invalid",ttl:30}},now)
	if len(r.peers)!=1||len(s.Snapshot().Peers)!=1 {t.Fatal("self or malformed peer retained")}
	prune(r.peers,now.Add(31*time.Second))
	if len(r.peers)!=0 {t.Fatal("expired peer retained")}
	s.merge(r,[]record{{id:"aabbccdd00112233",ttl:30}},now)
	s.merge(r,[]record{{id:"aabbccdd00112233",ttl:0}},now)
	if len(r.peers)!=0 {t.Fatal("goodbye ignored")}
	for i:=0;i<maxPeers+4;i++ {s.merge(r,[]record{{id:fmt.Sprintf("%016x",i+1),ttl:30}},now)}
	if len(r.peers)!=maxPeers {t.Fatalf("cache size %d",len(r.peers))}
	s.Disable()
	s.merge(r,[]record{{id:"aabbccdd00112233",ttl:30}},now)
	if snap:=s.Snapshot();snap.Enabled||len(snap.Peers)!=0 {t.Fatal("disabled discovery still active")}
}

func TestDiscoveryVisibilityAndManualPeerValidation(t *testing.T) {
	s := &Service{}
	s.SetVisibility("hidden")
	if err := s.Enable(); err != ErrUnavailable {
		t.Fatalf("expected hidden mode to refuse advertising, got %v", err)
	}
	if snap := s.Snapshot(); snap.Visibility != "hidden" || snap.Enabled {
		t.Fatalf("unexpected snapshot in hidden mode: %+v", snap)
	}
	s.SetVisibility("trusted")
	if snap := s.Snapshot(); snap.Visibility != "trusted" {
		t.Fatalf("expected trusted visibility, got %+v", snap)
	}
	if host, port, err := ValidateManualPeer("192.168.1.42:9009"); err != nil || host != "192.168.1.42" || port != 9009 {
		t.Fatalf("expected valid LAN peer, got host=%q port=%d err=%v", host, port, err)
	}
	for _, bad := range []string{"", "0.0.0.0:9009", "224.0.0.1:9009", "192.168.1.1:0", "192.168.1.1:99999", "host\nname:9009"} {
		if _, _, err := ValidateManualPeer(bad); err == nil {
			t.Fatalf("expected invalid manual peer %q rejected", bad)
		}
	}
}

func TestPresenceIDIsAnnouncedAndSightingsKeepTheAddress(t *testing.T) {
	r := &run{id: "0011223344556677", peers: map[string]time.Time{}, addresses: map[string]string{}, ctx: context.Background()}
	s := &Service{active: r}
	id := "aaaaaaaaaaaaaaaa"
	s.SetPresence(func(time.Time) string { return id })
	for _, want := range []string{"aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"} {
		id = want
		if _, records := parsePacket(s.announcement(r)); len(records) != 1 || records[0].id != want {
			t.Fatalf("announced %v, want %s", records, want)
		}
	}
	id = "not an id"
	if _, records := parsePacket(s.announcement(r)); records[0].id != "bbbbbbbbbbbbbbbb" {
		t.Fatal("an invalid presence ID was announced")
	}
	s.merge(r, []record{{id: "cccccccccccccccc", ttl: 30, ip: "192.168.1.7"}}, time.Now())
	if got := s.Sightings(); len(got) != 1 || got[0].IP != "192.168.1.7" {
		t.Fatalf("sightings %v", got)
	}
	s.merge(r, []record{{id: "cccccccccccccccc", ttl: 0}}, time.Now())
	if len(s.Sightings()) != 0 || len(r.addresses) != 0 {
		t.Fatal("a departed device kept its address")
	}
}
