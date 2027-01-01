package lanrelay

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/tcp"
)

func freeBlock(t *testing.T) int {
	t.Helper()
	for port := 49500; port < 60000; port += 50 {
		if listeners, err := listen(port); err == nil {
			for _, listener := range listeners {
				_ = listener.Close()
			}
			return port
		}
	}
	t.Skip("no free ports")
	return 0
}

func TestRelayPairsTwoClientsAndChecksThePassword(t *testing.T) {
	relay, err := Start(freeBlock(t), "right")
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(relay.Port()))

	first, banner, _, err := tcp.ConnectToTCPServer(address, "right", "room", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if ports := strings.Split(banner, ","); len(ports) != transferPorts || ports[0] != strconv.Itoa(relay.Port()+1) {
		t.Fatalf("banner %q", banner)
	}
	second, _, _, err := tcp.ConnectToTCPServer(address, "right", "room", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := first.Send([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	for {
		got, err := second.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if string(got) == "hello" {
			break
		}
	}
	if conn, _, _, err := tcp.ConnectToTCPServer(address, "wrong", "other", 5*time.Second); err == nil {
		conn.Close()
		t.Fatal("wrong password accepted")
	}
}

func TestRelayTakesTheNextBlockAndFreesItsPorts(t *testing.T) {
	base := freeBlock(t)
	busy, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(base+2)))
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	relay, err := Start(base, "p")
	if err != nil {
		t.Fatal(err)
	}
	if relay.Port() != base+transferPorts+1 {
		t.Fatalf("port %d", relay.Port())
	}
	relay.Close()
	if conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(relay.Port())), time.Second); err == nil {
		conn.Close()
		t.Fatal("relay still accepts connections")
	}
}
