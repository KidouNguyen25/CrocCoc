package transfer

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// ValidRelayEndpoint permits a single explicit host:port, including bracketed
// IPv6. It does not resolve DNS, alter the destination, or silently fall back.
func ValidRelayEndpoint(address string) bool {
	if len(address) > 255 || strings.TrimSpace(address) != address {
		return false
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" || len(port) > 5 {
		return false
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && !ip.IsUnspecified() && !ip.IsMulticast()
	}
	if strings.ContainsAny(address, "[]") {
		return false
	}
	if strings.HasSuffix(host, ".") {
		return false
	}
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// ValidRelayPassword matches the worker wire limit, measured in UTF-8 bytes.
func ValidRelayPassword(password string) bool {
	return len(password) > 0 && len(password) <= 128 && strings.TrimSpace(password) != "" && !strings.ContainsAny(password, "\x00\r\n")
}
