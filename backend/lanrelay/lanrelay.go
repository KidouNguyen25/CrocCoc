// Package lanrelay hosts the transfer relay on this computer so that devices in
// the same network can exchange files without the public relay. File data stays
// end-to-end encrypted between the two devices either way.
package lanrelay

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/tcp"
)

const (
	DefaultPort = 47921

	transferPorts = 4
	portBlocks    = 4
	closeTimeout  = 2 * time.Second
)

var ErrNoPort = errors.New("LAN_RELAY_UNAVAILABLE: không mở được cổng truyền trong mạng nội bộ")

// Relay is a running relay. Its port is the control port; the transfer ports
// directly follow it.
type Relay struct {
	port      int
	listeners []net.Listener
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// Start listens on basePort and the ports after it, or on the next free block.
func Start(basePort int, password string) (*Relay, error) {
	for block := range portBlocks {
		if listeners, err := listen(basePort + block*(transferPorts+1)); err == nil {
			return serve(listeners, password), nil
		}
	}
	return nil, ErrNoPort
}

func listen(port int) ([]net.Listener, error) {
	var listeners []net.Listener
	for offset := range transferPorts + 1 {
		listener, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port+offset)))
		if err != nil {
			for _, open := range listeners {
				_ = open.Close()
			}
			return nil, err
		}
		listeners = append(listeners, localListener{listener})
	}
	return listeners, nil
}

func serve(listeners []net.Listener, password string) *Relay {
	ctx, cancel := context.WithCancel(context.Background())
	relay := &Relay{listeners: listeners, cancel: cancel}
	var ports []string
	for i, listener := range listeners {
		port := listener.Addr().(*net.TCPAddr).Port
		if i == 0 {
			relay.port = port
		} else {
			ports = append(ports, strconv.Itoa(port))
		}
	}
	for i, listener := range listeners {
		banner := "ok"
		if i == 0 {
			banner = strings.Join(ports, ",")
		}
		relay.wg.Add(1)
		go func() {
			defer relay.wg.Done()
			_ = tcp.RunWithListener(listener, password,
				tcp.WithBanner(banner), tcp.WithLogLevel("error"), tcp.WithCtx(ctx))
		}()
	}
	return relay
}

// Port is the control port that both transfer sides connect to.
func (r *Relay) Port() int { return r.port }

// Close stops the relay. Transfers that use it fail.
func (r *Relay) Close() {
	r.cancel()
	for _, listener := range r.listeners {
		_ = listener.Close()
	}
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(closeTimeout):
	}
}

// localListener drops callers from outside the local network.
type localListener struct{ net.Listener }

func (l localListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		ip := conn.RemoteAddr().(*net.TCPAddr).IP
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			return conn, nil
		}
		_ = conn.Close()
	}
}
