package auth

import (
	"net/http/httptest"
	"testing"
)

// X-Forwarded-For counts only from a loopback or private peer, the front
// door, and then only its last address, the one the front door wrote. From
// any other peer the header is ignored, so a client cannot pick its own
// address. A public IPv6 client is its /64.
func TestClientAddr(t *testing.T) {
	for _, c := range []struct {
		name, peer string
		forwarded  []string // one header line each
		want       string
	}{
		{"a public peer", "203.0.113.9:5000", nil, "203.0.113.9"},
		{"a public peer's own header", "203.0.113.9:5000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"a public IPv6 peer's own header", "[2001:db8::1]:443", []string{"198.51.100.1"}, "2001:db8::/64"},
		{"a link-local peer is not the front door", "169.254.1.1:80", []string{"198.51.100.1"}, "169.254.1.1"},
		{"the front door on this computer", "127.0.0.1:41234", []string{"198.51.100.1"}, "198.51.100.1"},
		{"the front door in a container network", "172.18.0.3:41234", []string{"198.51.100.1"}, "198.51.100.1"},
		{"the front door over IPv6 loopback", "[::1]:41234", []string{"2001:db8::7"}, "2001:db8::/64"},
		{"the front door on a private IPv6 network", "[fd00::3]:41234", []string{"2001:db8::7"}, "2001:db8::/64"},
		{"another address of the same block", "[::1]:41234", []string{"2001:db8::1:2:3:4"}, "2001:db8::/64"},
		{"an address of the next block", "[::1]:41234", []string{"2001:db8:0:1::7"}, "2001:db8:0:1::/64"},
		{"a caller on a private IPv6 network", "[fd00::3]:41234", nil, "fd00::3"},
		{"a private IPv6 client behind the front door", "[::1]:41234", []string{"fd00::3"}, "fd00::3"},
		{"the front door as an IPv4-mapped address", "[::ffff:10.0.0.2]:41234", []string{"198.51.100.1"}, "198.51.100.1"},
		{"the last of a list", "172.18.0.3:41234", []string{"1.2.3.4, 9.9.9.9,198.51.100.1 "}, "198.51.100.1"},
		{"the last of several lines", "172.18.0.3:41234", []string{"1.2.3.4", "198.51.100.1"}, "198.51.100.1"},
		{"an IPv4-mapped client", "172.18.0.3:41234", []string{"::ffff:198.51.100.1"}, "198.51.100.1"},
		{"no header from the front door", "127.0.0.1:41234", nil, "127.0.0.1"},
		{"an empty header", "127.0.0.1:41234", []string{""}, "127.0.0.1"},
		{"a last entry that is no address", "127.0.0.1:41234", []string{"198.51.100.1, unknown"}, "127.0.0.1"},
		{"a peer with no port", "198.51.100.2", nil, "198.51.100.2"},
		{"a peer that is no address", "pipe", []string{"198.51.100.1"}, "pipe"},
	} {
		r := httptest.NewRequest("POST", "/api/v1/login", nil)
		r.RemoteAddr = c.peer
		for _, line := range c.forwarded {
			r.Header.Add("X-Forwarded-For", line)
		}
		if got := ClientAddr(r); got != c.want {
			t.Errorf("%s: ClientAddr = %q, want %q", c.name, got, c.want)
		}
	}
}
