package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientAddr is the address a request comes from, to count tries by and to
// tell one network from another. When the server's direct peer is a loopback or private address, the peer
// is the front door of the container setup (Caddy), which writes the client's
// address last in X-Forwarded-For, so that last address is the client's. From
// any other peer the header is the client's own text and is ignored. The
// server passes the header on only with TRUST_X_FORWARDED_FOR=true: a home
// server has no front door, and its callers are private addresses too. A
// public IPv6 client is its /64 (counted).
func ClientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	if !peer.IsLoopback() && !peer.IsPrivate() {
		return counted(peer)
	}
	if fwd := r.Header.Values("X-Forwarded-For"); len(fwd) > 0 {
		last := fwd[len(fwd)-1]
		if client, err := netip.ParseAddr(strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])); err == nil {
			return counted(client.Unmap())
		}
	}
	return peer.String()
}

// counted is a as text, a public IPv6 address as its /64: one computer has the
// whole block and changes its address in it as it likes.
func counted(a netip.Addr) string {
	if a.Is6() && a.IsGlobalUnicast() && !a.IsPrivate() {
		return netip.PrefixFrom(a, 64).Masked().String()
	}
	return a.String()
}
