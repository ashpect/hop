package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientAddr is the address a request comes from, to count password tries
// by. When the server's direct peer is a loopback or private address, the peer
// is the front door of the container setup (Caddy), which writes the client's
// address last in X-Forwarded-For, so that last address is the client's. From
// any other peer the header is the client's own text and is ignored. The
// server passes the header on only with TRUST_X_FORWARDED_FOR=true: a home
// server has no front door, and its callers are private addresses too.
// ponytail: an IPv6 client can change its address within its own block; the
// per-account count still bounds it. Key IPv6 by its /64 if that is abused.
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
		return peer.String()
	}
	if fwd := r.Header.Values("X-Forwarded-For"); len(fwd) > 0 {
		last := fwd[len(fwd)-1]
		if client, err := netip.ParseAddr(strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])); err == nil {
			return client.Unmap().String()
		}
	}
	return peer.String()
}
