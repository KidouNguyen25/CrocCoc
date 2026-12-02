package transfer

import (
	"strings"
	"testing"
)

func TestValidRelayEndpoint(t *testing.T) {
	for _, s := range []string{"croc.schollz.com:9009", "localhost:1", "192.168.0.1:65535", "[::1]:9009", "[2001:db8::1]:9009"} {
		if !ValidRelayEndpoint(s) {
			t.Errorf("rejected %q", s)
		}
	}
	for _, s := range []string{"https://relay:9009", "relay", "relay:0", "relay:65536", "relay:+1", "relay:1/path", "user@relay:1", "relay:9009\n", " relay:9009", "a..b:1", "-relay:1", "[relay]:1", "::1:9009", "[::1%eth0]:9009", "relay:1,relay:2", "relay.local.:9009", "0.0.0.0:9009", "[::]:9009", "224.0.0.1:9009", "[ff02::1]:9009", strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 60) + ":9009"} {
		if ValidRelayEndpoint(s) {
			t.Errorf("accepted %q", s)
		}
	}
}
func TestValidRelayPassword(t *testing.T) {
	for _, p := range []string{"p", strings.Repeat("x", 128), strings.Repeat("é", 64)} {
		if !ValidRelayPassword(p) {
			t.Fatal("valid password rejected")
		}
	}
	for _, p := range []string{"", " ", "x\n", "x\x00", strings.Repeat("x", 129), strings.Repeat("é", 65)} {
		if ValidRelayPassword(p) {
			t.Fatal("invalid password accepted")
		}
	}
}
