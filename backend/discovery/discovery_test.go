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