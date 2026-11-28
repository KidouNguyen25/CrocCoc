package transfer

import "testing"

func TestValidRelayEndpoint(t *testing.T) {
	for _, s := range []string{"croc.schollz.com:9009", "localhost:1", "192.168.0.1:65535", "[::1]:9009", "[2001:db8::1]:9009", "relay.local.:9009"} {
		if !ValidRelayEndpoint(s) {
			t.Errorf("rejected %q", s)
		}
	}
	for _, s := range []string{"https://relay:9009", "relay", "relay:0", "relay:65536", "relay:+1", "relay:1/path", "user@relay:1", "relay:9009\n", " relay:9009", "a..b:1", "-relay:1", "[relay]:1", "::1:9009", "[::1%eth0]:9009", "relay:1,relay:2"} {
		if ValidRelayEndpoint(s) {
			t.Errorf("accepted %q", s)
		}
	}
}
