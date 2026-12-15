package dispatch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

// The check a hosted server (ALLOW_PRIVATE_ENDPOINTS=false) makes when it
// connects to a receiver. No test here uses the network: a receiver is a
// listener on this machine, and a public receiver is played by the test.

// receiver answers every dispatch with "hi" and counts the calls that reach it.
func receiver(t *testing.T) (srv *httptest.Server, port string, calls *atomic.Int32) {
	t.Helper()
	calls = new(atomic.Int32)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"status":"ok","response_text":"hi"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, srv.URL[strings.LastIndex(srv.URL, ":"):], calls
}

// cidr is an address as a network interface reports it: the whole address
// with its mask.
func cidr(s string) net.Addr {
	ip, n, _ := net.ParseCIDR(s)
	n.IP = ip
	return n
}

// The check decides by the address alone. A tailnet address is in
// 100.64.0.0/10 and must connect: the connector guides tell people to reach
// their agent through a tailnet.
func TestRefusePrivateDecidesByTheAddress(t *testing.T) {
	// This machine, for the test: a public IPv4, a public IPv6 and a tailnet address.
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{cidr("203.0.113.7/24"), cidr("2001:db8::7/64"), cidr("100.64.0.9/10")}, nil
	}
	t.Cleanup(func() { interfaceAddrs = net.InterfaceAddrs })
	for address, refused := range map[string]bool{
		// Azure's platform address, and each address of this machine.
		"168.63.129.16:80": true, "203.0.113.7:8080": true, "[::ffff:203.0.113.7]:8080": true,
		"[2001:db8::7]:8080": true, "100.64.0.9:8642": true,
		// The addresses next to them are other machines.
		"168.63.129.17:80": false, "203.0.113.8:8080": false, "[2001:db8::8]:8080": false,
		// Loopback, private, link-local and unspecified.
		"127.0.0.1:80": true, "127.9.9.9:80": true, "10.0.0.5:3306": true, "172.16.0.2:6006": true,
		"172.31.255.255:80": true, "192.168.1.20:8001": true, "169.254.169.254:80": true, "0.0.0.0:80": true,
		"[::1]:80": true, "[::]:80": true, "[fc00::1]:80": true, "[fdff::1]:80": true, "[fe80::1%en0]:80": true,
		// An IPv4 address written as IPv6.
		"[::ffff:127.0.0.1]:80": true, "[::ffff:10.0.0.5]:80": true, "[::ffff:0.0.0.0]:80": true,
		// Not an IP and a port. With no host the dial goes to this machine.
		":80": true, "phoenix:6006": true, "": true,
		// Public, the tailnet range, and the public addresses on both sides
		// of it and of 172.16.0.0/12.
		"8.8.8.8:443": false, "[2606:4700:4700::1111]:443": false, "[::ffff:8.8.8.8]:443": false,
		"100.64.0.1:8642": false, "100.127.255.254:18789": false, "100.63.255.255:80": false, "100.128.0.1:80": false,
		"172.15.255.255:80": false, "172.32.0.1:80": false,
	} {
		if err := refusePrivate("tcp", address, nil); (err != nil) != refused {
			t.Errorf("%q: refused is %v, want %v", address, err != nil, refused)
		}
	}
}

// The same with the real list of this machine's addresses: each one is
// refused, and an address no machine has is not. When the list cannot be
// read, nothing connects.
func TestRefusePrivateRefusesThisMachine(t *testing.T) {
	own, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range own {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			t.Fatalf("this machine's address %q is not an IP with a mask: %v", a, err)
		}
		if refusePrivate("tcp", netip.AddrPortFrom(p.Addr(), 80).String(), nil) == nil {
			t.Errorf("%s is an address of this machine and was not refused", p.Addr())
		}
	}
	const elsewhere = "192.0.2.1:80" // TEST-NET-1, kept for documentation
	if err := refusePrivate("tcp", elsewhere, nil); err != nil {
		t.Errorf("%s: %v, want no refusal", elsewhere, err)
	}
	interfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("no list") }
	t.Cleanup(func() { interfaceAddrs = net.InterfaceAddrs })
	if refusePrivate("tcp", elsewhere, nil) == nil {
		t.Errorf("%s with no list of this machine's addresses: want a refusal", elsewhere)
	}
}

// A hosted server does not connect to its own machine: not by its IP, not by
// a name that leads there (the check at registration reads only the text of
// the URL), and not by a URL with no host.
func TestAHostedServerRefusesAPrivateAddressWhenItConnects(t *testing.T) {
	srv, port, calls := receiver(t)
	d := New(false)
	if d.client.Transport.(*http.Transport).Proxy != nil {
		t.Error("the client must not use a proxy: the check would see the proxy's address")
	}
	for _, endpoint := range []string{srv.URL, "http://localhost" + port, "http://" + port} {
		if _, err := d.Forward(context.Background(), endpoint, "s3cret", Request{}); !errors.Is(err, errPrivateAddress) {
			t.Errorf("Forward to %s: %v, want the refusal", endpoint, err)
		}
		if _, err := d.ForwardAgent(context.Background(), endpoint, "s3cret", Request{}); !errors.Is(err, errPrivateAddress) {
			t.Errorf("ForwardAgent to %s: %v, want the refusal", endpoint, err)
		}
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("%d calls reached the receiver, want none", n)
	}
}

// roundTrip lets a test answer in place of a receiver.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A receiver on a public address cannot send the server on to a private one:
// the connection a redirect leads to goes through the same check.
func TestARedirectToAPrivateAddressIsRefused(t *testing.T) {
	srv, _, calls := receiver(t)
	d := New(false)
	checked := d.client.Transport
	// The public receiver is played here. It answers with a redirect, and the
	// client follows the redirect on its real transport.
	d.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "public.example" {
			return checked.RoundTrip(r)
		}
		return &http.Response{StatusCode: http.StatusTemporaryRedirect,
			Header: http.Header{"Location": {srv.URL + "/hop"}}, Body: http.NoBody, Request: r}, nil
	})
	_, err := d.Forward(context.Background(), "http://public.example", "s3cret", Request{})
	if n := calls.Load(); !errors.Is(err, errPrivateAddress) || n != 0 {
		t.Errorf("Forward: %v, and %d calls reached the private receiver; want the refusal and none", err, n)
	}
}

// With ALLOW_PRIVATE_ENDPOINTS=true (local use) nothing is checked: an IP on
// this machine, a name for it and a redirect to it all reach the receiver.
func TestWithPrivateEndpointsAllowedEverythingConnects(t *testing.T) {
	srv, port, calls := receiver(t)
	redirect := httptest.NewServer(http.RedirectHandler(srv.URL+"/hop", http.StatusTemporaryRedirect))
	t.Cleanup(redirect.Close)
	d := New(true)
	endpoints := []string{srv.URL, "http://localhost" + port, redirect.URL}
	for _, endpoint := range endpoints {
		resp, err := d.Forward(context.Background(), endpoint, "s3cret", Request{})
		if err != nil || resp.ResponseText != "hi" {
			t.Errorf("Forward to %s: %+v, %v, want the receiver's answer", endpoint, resp, err)
		}
	}
	if n := int(calls.Load()); n != len(endpoints) {
		t.Errorf("%d calls reached the receiver, want %d", n, len(endpoints))
	}
}

// Mask hides the password and the query of every URL in a text, and keeps the
// rest of the text as it is. A query runs to the next space or quote, so the
// colon after one goes with it: a token may hold a colon. Like url.Parse, the
// user part ends at the last '@', so a raw '@' in it hides nothing.
func TestMaskHidesTheURLPasswordAndQuery(t *testing.T) {
	for in, want := range map[string]string{
		`dispatch.ForwardAgent: POST http://bob:pw-77@203.0.113.7:8080/hook/x?token=tok-88: Post "http://bob:***@203.0.113.7:8080/hook/x?token=tok-88": dial tcp 203.0.113.7:8080: connect: connection refused`: `dispatch.ForwardAgent: POST http://bob:xxxxx@203.0.113.7:8080/hook/x?xxxxx Post "http://bob:xxxxx@203.0.113.7:8080/hook/x?xxxxx": dial tcp 203.0.113.7:8080: connect: connection refused`,
		`https://gw.example/hook?a=1&b=2#top`: `https://gw.example/hook?xxxxx#top`,
		`http://u:p:q@h/`:                     `http://u:xxxxx@h/`,
		`http://203.0.113.7:8080/hop`:         `http://203.0.113.7:8080/hop`,
		`agent returned HTTP 500: why? no`:    `agent returned HTTP 500: why? no`,
		`POST http://user:p@ss@host.example/x: Post "http://user:***@host.example/x": dial`:               `POST http://user:xxxxx@host.example/x: Post "http://user:xxxxx@host.example/x": dial`,
		`POST http://me@mail.example:pw@host.example/x: Post "http://me@mail.example:***@host.example/x"`: `POST http://me@mail.example:xxxxx@host.example/x: Post "http://me@mail.example:xxxxx@host.example/x"`,
		`http://user@host.example:8080/x, mail a@b.example`:                                               `http://user@host.example:8080/x, mail a@b.example`,
	} {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// The server adds a receiver's path to the path of its address, so a query,
// which can carry the receiver's credential, stays at the end: /hop for a
// push daemon, /hooks/agent for OpenClaw, /v1/chat/completions for Hermes.
func TestTheReceiversPathGoesBeforeTheQuery(t *testing.T) {
	called := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called <- r.URL.Path + "?" + r.URL.RawQuery
		w.Write([]byte(`{"status":"ok","response_text":"hi","choices":[{"message":{"content":"hi"}}]}`))
	}))
	t.Cleanup(srv.Close)
	d, ctx, base := New(true), context.Background(), srv.URL+"/base?token=abc"
	if _, err := d.Forward(ctx, base, "s", Request{}); err != nil {
		t.Fatal(err)
	}
	if err := d.ForwardOpenClaw(ctx, base, "t", Request{}, Callback{}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ForwardHermes(ctx, base, "t", Request{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/base/hop?token=abc", "/base/hooks/agent?token=abc", "/base/v1/chat/completions?token=abc"} {
		if path := <-called; path != want {
			t.Errorf("the receiver was called at %q, want %q", path, want)
		}
	}

	for in, want := range map[string]string{
		"http://h:1?token=abc":       "http://h:1/hop?token=abc",
		"http://h:1/?token=abc#top":  "http://h:1/hop?token=abc#top",
		"http://h:1/hop":             "http://h:1/hop",
		"http://h:1/a%2Fb?t=1":       "http://h:1/a%2Fb/hop?t=1",
		"http://u:p@h:1/gw/?t=a%20b": "http://u:p@h:1/gw/hop?t=a%20b",
	} {
		if got := joinPath(in, "/hop"); got != want {
			t.Errorf("joinPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// A Hermes answer is choices[0].message.content. An empty content is an
// empty reply, which fails as a generic agent's empty reply does, never a
// raw body for the sender; a body that is no chat completion is read as a
// generic agent's.
func TestAHermesReplyWithNoContentIsAnEmptyReply(t *testing.T) {
	for body, want := range map[string]string{
		`{"choices":[{"message":{"content":"two meetings"}}]}`: "two meetings",
		`{"choices":[{"message":{"content":""}}]}`:             "",
		`{"choices":[{"message":{"content":null}}]}`:           "",
		`{"response_text":"two meetings"}`:                     "two meetings",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) }))
		resp, err := New(true).ForwardHermes(context.Background(), srv.URL, "t", Request{HopID: "h1"})
		srv.Close()
		if want == "" && (err == nil || !strings.Contains(err.Error(), "agent returned an empty reply")) {
			t.Errorf("%s: %+v, %v; want the empty reply's error", body, resp, err)
		}
		if want != "" && (err != nil || resp.ResponseText != want) {
			t.Errorf("%s: %+v, %v; want %q", body, resp, err, want)
		}
	}
}
