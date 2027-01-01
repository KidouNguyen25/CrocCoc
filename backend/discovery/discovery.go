// Package discovery implements opt-in, unauthenticated local discovery only.
// It does not connect to discovered peers, exchange codes or grant consent.
package discovery

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

const (
	serviceName = "_croccoc._udp.local."
	advertisedTTL = 30
	interval = 10 * time.Second
	maxPeers = 64
	maxInterfaces = 8
	maxPacket = 2048
)

var (
	group = &net.UDPAddr{IP: net.IPv4(224,0,0,251),Port:5353}
	service = dnsmessage.MustNewName(serviceName)
	ErrUnavailable = errors.New("LAN_DISCOVERY_UNAVAILABLE")
)

type Peer struct {
	Label string `json:"label"`
}
// Sighting is a visible instance with its source address. It stays in the
// backend, which uses it to reach paired devices.
type Sighting struct {
	ID string
	IP string
}

type Snapshot struct {
	Enabled    bool   `json:"enabled"`
	Visibility string `json:"visibility"`
	LocalLabel string `json:"localLabel,omitempty"`
	Peers      []Peer `json:"peers"`
}

// ValidateManualPeer parses a direct LAN/hotspot host:port entry without DNS lookups.
func ValidateManualPeer(raw string) (string, int, error) {
	addr := strings.TrimSpace(raw)
	if len(addr) == 0 || len(addr) > 255 || strings.ContainsAny(addr, "\x00\r\n") {
		return "", 0, ErrUnavailable
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil || host == "" || portStr == "" {
		return "", 0, ErrUnavailable
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, ErrUnavailable
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
			return "", 0, ErrUnavailable
		}
		return ip.String(), port, nil
	}
	if strings.ContainsAny(addr, "[]") || len(host) > 253 {
		return "", 0, ErrUnavailable
	}
	return host, port, nil
}

type record struct {
	id string
	ttl uint32
	ip string
}

func validID(id string) bool {
	if len(id)!=16 || strings.ToLower(id)!=id { return false }
	raw,err:=hex.DecodeString(id)
	return err==nil && len(raw)==8
}

func advertisement(id string) ([]byte,error) {
	if !validID(id) { return nil,ErrUnavailable }
	instance,err:=dnsmessage.NewName(id+"."+serviceName)
	if err!=nil { return nil,err }
	msg:=dnsmessage.Message{
		Header:dnsmessage.Header{Response:true,Authoritative:true},
		Answers:[]dnsmessage.Resource{{
			Header:dnsmessage.ResourceHeader{Name:service,Type:dnsmessage.TypePTR,Class:dnsmessage.ClassINET,TTL:advertisedTTL},
			Body:&dnsmessage.PTRResource{PTR:instance},
		}},
	}
	return msg.Pack()
}

func query() []byte {
	msg:=dnsmessage.Message{Questions:[]dnsmessage.Question{{Name:service,Type:dnsmessage.TypePTR,Class:dnsmessage.ClassINET}}}
	b,_:=msg.Pack()
	return b
}

// Parse only the one discovery record we use. Never surface arbitrary TXT,
// hostnames, URLs, ports or addresses supplied by other devices.
func parsePacket(raw []byte) (bool,[]record) {
	if len(raw)<12 || len(raw)>maxPacket { return false,nil }
	count:=0
	for _,off:=range []int{4,6,8,10} { count+=int(binary.BigEndian.Uint16(raw[off:off+2])) }
	if count>64 { return false,nil }
	var msg dnsmessage.Message
	if msg.Unpack(raw)!=nil || msg.Header.ID!=0 || msg.Header.OpCode!=0 || msg.Header.Truncated || msg.Header.RCode!=dnsmessage.RCodeSuccess {
		return false,nil
	}
	if !msg.Header.Response {
		for _,q:=range msg.Questions {
			if strings.EqualFold(q.Name.String(),serviceName) && q.Type==dnsmessage.TypePTR && uint16(q.Class)&0x7fff==uint16(dnsmessage.ClassINET) {
				return true,nil
			}
		}
		return false,nil
	}
	if !msg.Header.Authoritative { return false,nil }
	var records []record
	for _,answer:=range msg.Answers {
		if !strings.EqualFold(answer.Header.Name.String(),serviceName) || uint16(answer.Header.Class)&0x7fff!=uint16(dnsmessage.ClassINET) { continue }
		ptr,ok:=answer.Body.(*dnsmessage.PTRResource)
		if !ok { continue }
		name:=strings.ToLower(ptr.PTR.String())
		id,ok:=strings.CutSuffix(name,"."+serviceName)
		if !ok || !validID(id) { continue }
		ttl:=min(answer.Header.TTL,uint32(advertisedTTL))
		records=append(records,record{id:id,ttl:ttl})
	}
	return false,records
}

type socket struct {
	conn *net.UDPConn
	networks []*net.IPNet
	mu sync.Mutex
	lastAdvertisement time.Time
}

func (s *socket) announce(raw []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now:=time.Now()
	if now.Sub(s.lastAdvertisement)<2*time.Second { return }
	s.lastAdvertisement=now
	_ = s.conn.SetWriteDeadline(now.Add(500*time.Millisecond))
	_,_ = s.conn.WriteToUDP(raw,group)
}

func (s *socket) localSource(ip net.IP) bool {
	if ip.To4()==nil || !(ip.IsPrivate() || ip.IsLinkLocalUnicast()) { return false }
	for _,network:=range s.networks {
		if network.Contains(ip) { return true }
	}
	return false
}

func openSockets() []*socket {
	ifaces,err:=net.Interfaces()
	if err!=nil { return nil }
	var result []*socket
	for _,iface:=range ifaces {
		if len(result)>=maxInterfaces { break }
		if iface.Flags&net.FlagUp==0 || iface.Flags&net.FlagMulticast==0 || iface.Flags&net.FlagLoopback!=0 { continue }
		addrs,err:=iface.Addrs()
		if err!=nil { continue }
		var networks []*net.IPNet
		for _,address:=range addrs {
			n,ok:=address.(*net.IPNet)
			if ok && n.IP.To4()!=nil && (n.IP.IsPrivate() || n.IP.IsLinkLocalUnicast()) {
				networks=append(networks,n)
			}
		}
		if len(networks)==0 { continue }
		conn,err:=net.ListenMulticastUDP("udp4",&iface,group)
		if err!=nil { continue }
		pc:=ipv4.NewPacketConn(conn)
		if pc.SetMulticastTTL(255)!=nil || pc.SetMulticastInterface(&iface)!=nil {
			conn.Close()
			continue
		}
		result=append(result,&socket{conn:conn,networks:networks})
	}
	return result
}

type run struct {
	ctx context.Context
	cancel context.CancelFunc
	id string
	sockets []*socket
	peers map[string]time.Time
	addresses map[string]string
	wg sync.WaitGroup
}

type Service struct {
	// Serializes lifecycle changes while network goroutines use mu only.
	lifecycle  sync.Mutex
	mu         sync.Mutex
	visibility string
	presence   func(time.Time) string
	active     *run
}

// SetPresence replaces the random instance ID with one that paired devices can
// recognise. It is asked before every announcement, so the ID can rotate.
func (s *Service) SetPresence(presence func(time.Time) string) {
	s.mu.Lock()
	s.presence = presence
	s.mu.Unlock()
}

func (s *Service) announcement(r *run) []byte {
	s.mu.Lock()
	presence := s.presence
	s.mu.Unlock()
	id := ""
	if presence != nil {
		id = presence(time.Now())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if validID(id) {
		r.id = id
	}
	raw, _ := advertisement(r.id)
	return raw
}

// SetVisibility stores the desired visibility ("everyone", "trusted", "hidden").
// Switching to "hidden" stops multicast discovery announcements immediately.
func (s *Service) SetVisibility(mode string) {
	if mode != "everyone" && mode != "trusted" && mode != "hidden" {
		return
	}
	s.mu.Lock()
	s.visibility = mode
	s.mu.Unlock()
	if mode == "hidden" {
		s.Disable()
	}
}

func (s *Service) Enable() error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	if s.visibility == "hidden" {
		s.mu.Unlock()
		return ErrUnavailable
	}
	if s.active!=nil { s.mu.Unlock();return nil }
	s.mu.Unlock()
	var entropy [8]byte
	if _,err:=rand.Read(entropy[:]);err!=nil {return ErrUnavailable}
	id:=hex.EncodeToString(entropy[:])
	sockets:=openSockets()
	if len(sockets)==0 {return ErrUnavailable}
	ctx,cancel:=context.WithCancel(context.Background())
	r:=&run{ctx:ctx,cancel:cancel,id:id,sockets:sockets,peers:make(map[string]time.Time),addresses:make(map[string]string)}
	s.mu.Lock()
	s.active=r
	s.mu.Unlock()
	for _,sock:=range sockets {
		r.wg.Add(2)
		go s.receive(r,sock)
		go s.advertise(r,sock)
	}
	return nil
}

func (s *Service) advertise(r *run,sock *socket) {
	defer r.wg.Done()
	if r.ctx.Err()!=nil {return}
	_ = sock.conn.SetWriteDeadline(time.Now().Add(500*time.Millisecond))
	_,_ = sock.conn.WriteToUDP(query(),group)
	sock.announce(s.announcement(r))
	ticker:=time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done(): return
		case <-ticker.C: sock.announce(s.announcement(r))
		}
	}
}

func (s *Service) receive(r *run,sock *socket) {
	defer r.wg.Done()
	buf:=make([]byte,maxPacket+1)
	for {
		n,from,err:=sock.conn.ReadFromUDP(buf)
		if err!=nil { return }
		if r.ctx.Err()!=nil { return }
		if from==nil || from.Port!=5353 || !sock.localSource(from.IP) {continue}
		ask,records:=parsePacket(buf[:n])
		if ask {sock.announce(s.announcement(r))}
		for i:=range records {records[i].ip=from.IP.String()}
		if len(records)>0 {s.merge(r,records,time.Now())}
	}
}

func prune(peers map[string]time.Time,now time.Time) {
	for id,expires:=range peers {
		if !expires.After(now) {delete(peers,id)}
	}
}

func (s *Service) merge(r *run,records []record,now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active!=r || r.ctx.Err()!=nil {return}
	prune(r.peers,now)
	for _,entry:=range records {
		if !validID(entry.id) || entry.id==r.id {continue}
		if entry.ttl==0 {delete(r.peers,entry.id);continue}
		if _,exists:=r.peers[entry.id];!exists && len(r.peers)>=maxPeers {continue}
		r.peers[entry.id]=now.Add(time.Duration(min(entry.ttl,uint32(advertisedTTL)))*time.Second)
		if entry.ip!="" {r.addresses[entry.id]=entry.ip}
	}
	for id:=range r.addresses {
		if _,visible:=r.peers[id];!visible {delete(r.addresses,id)}
	}
}

func label(id string) string { return "CrocCoc-"+strings.ToUpper(id[:8])+"-"+strings.ToUpper(id[8:]) }

func (s *Service) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	vis := s.visibility
	if vis == "" {
		vis = "everyone"
	}
	result:=Snapshot{Visibility:vis,Peers:[]Peer{}}
	r:=s.active
	if r==nil {return result}
	prune(r.peers,time.Now())
	result.Enabled=true
	result.LocalLabel=label(r.id)
	for id:=range r.peers {result.Peers=append(result.Peers,Peer{Label:label(id)})}
	sort.Slice(result.Peers,func(i,j int)bool{return result.Peers[i].Label<result.Peers[j].Label})
	return result
}

// Sightings lists the visible instances with their addresses.
func (s *Service) Sightings() []Sighting {
	s.mu.Lock()
	defer s.mu.Unlock()
	r:=s.active
	if r==nil {return nil}
	prune(r.peers,time.Now())
	var result []Sighting
	for id:=range r.peers {
		if ip:=r.addresses[id];ip!="" {result=append(result,Sighting{ID:id,IP:ip})}
	}
	return result
}

func (s *Service) Disable() {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	r:=s.active
	s.active=nil
	s.mu.Unlock()
	if r==nil {return}
	r.cancel()
	for _,sock:=range r.sockets { _ = sock.conn.Close() }
	r.wg.Wait()
}