package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

const secret = "6b1f0e8d2c4a59371e0f6d8c2b4a6e8f0d2c4b6a8e0f2d4c6b8a0e2f4d6c8b0a"

type doorTest struct {
	f       *fakeServer
	d       *Door
	srv     *httptest.Server
	opened  []string
	execs   [][]string
	origin  string
	noRedir *http.Client
}

func newDoorTest(t *testing.T) *doorTest {
	t.Helper()
	f := newFakeServer(t)
	app := t.TempDir()
	os.MkdirAll(filepath.Join(app, "assets"), 0o755)
	os.WriteFile(filepath.Join(app, "index.html"), []byte("<!doctype html><title>hop</title>"), 0o644)
	os.WriteFile(filepath.Join(app, "assets", "app.js"), []byte("console.log('hop')"), 0o644)
	claude := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(claude, []byte("#!/bin/sh\n"), 0o755)
	dt := &doorTest{f: f}
	api := &API{Base: f.URL, Token: deviceToken}
	dt.d = &Door{Secret: secret, API: api,
		Settings: Settings{Home: t.TempDir(), Folder: "/Users/maya/Desktop/hop", App: app, ClaudeBin: claude},
		Config:   Config{Server: f.URL, DeviceID: "c4e8a2f6", Ident: "hop@maya-macbook", Name: "MacBook", Username: "maya"},
		Open:     func(target string) error { dt.opened = append(dt.opened, target); return nil },
		Exec:     func(_ context.Context, args ...string) error { dt.execs = append(dt.execs, args); return nil },
		Agents: func(ctx context.Context, list []wire.Agent) error {
			_, err := api.Call(ctx, "PUT", "/api/v1/client/agents", wire.AgentsRequest{Agents: list}, nil)
			return err
		}}
	dt.srv = httptest.NewServer(dt.d.Handler())
	t.Cleanup(dt.srv.Close)
	u, _ := url.Parse(dt.srv.URL)
	dt.d.Port = u.Port()
	dt.origin = "http://127.0.0.1:" + u.Port()
	dt.noRedir = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return dt
}

// call makes one call to the door; with a cookie and the app's origin unless told otherwise.
func (dt *doorTest) call(t *testing.T, method, path, body string, edit func(*http.Request)) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, dt.srv.URL+path, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "hop_door", Value: secret})
	if method != "GET" && method != "HEAD" {
		req.Header.Set("Origin", dt.origin)
	}
	if edit != nil {
		edit(req)
	}
	resp, err := dt.noRedir.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data), resp.Header
}

func TestDoorRefusesAWrongHost(t *testing.T) {
	dt := newDoorTest(t)
	for _, host := range []string{"localhost:" + dt.d.Port, "evil.example", "127.0.0.1", "127.0.0.1:1"} {
		code, body, _ := dt.call(t, "GET", "/local/v1/status", "", func(r *http.Request) { r.Host = host })
		if code != http.StatusForbidden || body != "wrong host\n" {
			t.Fatalf("Host %s: %d %q", host, code, body)
		}
		if code, _, _ := dt.call(t, "GET", "/", "", func(r *http.Request) { r.Host = host }); code != http.StatusForbidden {
			t.Fatalf("Host %s on the app: %d", host, code)
		}
	}
}

func TestDoorRefusesAnotherOrigin(t *testing.T) {
	dt := newDoorTest(t)
	cases := []struct{ method, path, origin string }{
		{"POST", "/local/v1/open-folder", "http://evil.example"},
		{"POST", "/local/v1/open-folder", ""},
		{"POST", "/local/v1/open-folder", "http://127.0.0.1:1"},
		{"POST", "/api/v1/requests/decide", "http://localhost:" + dt.d.Port},
		{"GET", "/api/v1/requests", "http://evil.example"},
		{"GET", "/local/v1/status", "null"},
	}
	for _, c := range cases {
		code, body, _ := dt.call(t, c.method, c.path, "{}", func(r *http.Request) {
			r.Header.Del("Origin")
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
		})
		if code != http.StatusForbidden || body != "wrong origin\n" {
			t.Fatalf("%s %s from %q: %d %q", c.method, c.path, c.origin, code, body)
		}
	}
	if len(dt.opened) != 0 || len(dt.f.ownerCalls) != 0 {
		t.Fatal("a refused call went through")
	}
}

func TestDoorNeedsTheCookie(t *testing.T) {
	dt := newDoorTest(t)
	for _, path := range []string{"/api/v1/requests", "/local/v1/status", "/api/v1/client/work"} {
		for _, cookie := range []string{"", "wrong", secret[:len(secret)-1]} {
			code, body, _ := dt.call(t, "GET", path, "", func(r *http.Request) {
				r.Header.Del("Cookie")
				if cookie != "" {
					r.AddCookie(&http.Cookie{Name: "hop_door", Value: cookie})
				}
			})
			if code != http.StatusUnauthorized || body != "run hop open to open hop\n" {
				t.Fatalf("%s with cookie %q: %d %q", path, cookie, code, body)
			}
		}
	}
	if len(dt.f.ownerCalls) != 0 {
		t.Fatal("a call without the cookie reached the server")
	}
	// The app's own files need no cookie: they hold nothing of the owner's.
	if code, body, _ := dt.call(t, "GET", "/", "", func(r *http.Request) { r.Header.Del("Cookie") }); code != 200 || !strings.Contains(body, "<title>hop</title>") {
		t.Fatalf("the app: %d %q", code, body)
	}
}

func TestDoorOpenSetsTheCookie(t *testing.T) {
	dt := newDoorTest(t)
	code, body, h := dt.call(t, "GET", "/open?k=wrong", "", func(r *http.Request) { r.Header.Del("Cookie") })
	if code != http.StatusForbidden || body != "run hop open to open hop\n" || h.Get("Set-Cookie") != "" {
		t.Fatalf("a wrong secret: %d %q %q", code, body, h.Get("Set-Cookie"))
	}
	code, _, h = dt.call(t, "GET", "/open?k="+secret, "", func(r *http.Request) { r.Header.Del("Cookie") })
	if code != http.StatusSeeOther || h.Get("Location") != "/" {
		t.Fatalf("the right secret: %d, Location %q", code, h.Get("Location"))
	}
	if c := h.Get("Set-Cookie"); c != "hop_door="+secret+"; Path=/; HttpOnly; SameSite=Strict" {
		t.Fatalf("Set-Cookie %q", c)
	}
	if h.Get("X-Frame-Options") != "DENY" {
		t.Fatal("the door may not be framed by another page")
	}
}

func TestDoorPassesCallsOnAsTheDevice(t *testing.T) {
	dt := newDoorTest(t)
	code, body, h := dt.call(t, "GET", "/api/v1/requests?side=in&limit=5", "", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer someone-elses-token")
	})
	if code != 200 || !strings.Contains(body, "side=in") || !strings.Contains(body, "limit=5") {
		t.Fatalf("%d %s", code, body)
	}
	if h.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("the server's CORS header came through the door")
	}
	code, _, _ = dt.call(t, "POST", "/api/v1/requests/decide", `{"request_id":"6f1c","answer":"allow"}`, nil)
	if code != 200 {
		t.Fatalf("POST: %d", code)
	}
	dt.f.mu.Lock()
	calls, bodies := dt.f.ownerCalls, dt.f.ownerBodies
	dt.f.mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("%d calls reached the server", len(calls))
	}
	for _, r := range calls {
		if r.Header.Get("Authorization") != "Bearer "+deviceToken || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Fatalf("passed on with Authorization %q, Cookie %q, Origin %q", r.Header.Get("Authorization"), r.Header.Get("Cookie"), r.Header.Get("Origin"))
		}
	}
	if calls[1].Method != "POST" || calls[1].URL.Path != "/api/v1/requests/decide" || bodies[1] != `{"request_id":"6f1c","answer":"allow"}` {
		t.Fatalf("passed on %s %s %q", calls[1].Method, calls[1].URL.Path, bodies[1])
	}
	// The client's own routes are not the app's.
	for _, p := range []string{"/api/v1/client/work", "/api/v1/client/results/x", "/api/v2/x", "/api/v1/x/../client/work"} {
		if code, _, _ := dt.call(t, "GET", p, "", func(r *http.Request) { r.URL.Opaque = p }); code != http.StatusNotFound {
			t.Fatalf("%s: %d", p, code)
		}
	}
}

func TestDoorServesTheApp(t *testing.T) {
	dt := newDoorTest(t)
	if code, body, h := dt.call(t, "GET", "/assets/app.js", "", nil); code != 200 || body != "console.log('hop')" || h.Get("Cache-Control") != "" {
		t.Fatalf("a file: %d %q %q", code, body, h.Get("Cache-Control"))
	}
	for _, p := range []string{"/", "/people/dev"} {
		// The page is asked for again each time, so an updated app shows at once.
		if code, body, h := dt.call(t, "GET", p, "", nil); code != 200 || !strings.Contains(body, "<title>hop</title>") || h.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: %d %q %q", p, code, body, h.Get("Cache-Control"))
		}
	}
	for _, p := range []string{"/../../../../etc/passwd", "/assets/../../../../etc/passwd"} {
		if _, body, _ := dt.call(t, "GET", p, "", func(r *http.Request) { r.URL.Opaque = p }); strings.Contains(body, "root:") {
			t.Fatalf("%s left the app's folder", p)
		}
	}
	dt.d.Settings.App = filepath.Join(t.TempDir(), "none")
	if code, body, _ := dt.call(t, "GET", "/", "", nil); code != 200 || body != "The app is not installed.\n" {
		t.Fatalf("no app: %d %q", code, body)
	}
}

func TestDoorStatusAndAgents(t *testing.T) {
	dt := newDoorTest(t)
	code, body, _ := dt.call(t, "GET", "/local/v1/status", "", nil)
	var st localStatus
	json.Unmarshal([]byte(body), &st)
	want := localStatus{Server: dt.f.URL, Username: "maya", HopFolder: "/Users/maya/Desktop/hop",
		Device: localDevice{ID: "c4e8a2f6-1d3b-4f9a-a7c5-0e2d8b6f1a94", Ident: "hop@maya-macbook", Name: "MacBook"},
		Agents: []localAgent{{ID: "claude-code", Name: "Claude Code", Found: true}}}
	if code != 200 || !equalStatus(st, want) {
		t.Fatalf("%d %s", code, body)
	}

	code, body, _ = dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil)
	if code != 200 || !strings.Contains(body, `"connected":true`) {
		t.Fatalf("connect: %d %s", code, body)
	}
	add := []string{dt.d.Settings.ClaudeBin, "mcp", "add", "--transport", "http", "--scope", "user", "hop",
		dt.f.URL + "/mcp", "--header", "Authorization: Bearer hop_0123456789abcdef"}
	if len(dt.execs) != 1 || !slices.Equal(dt.execs[0], add) {
		t.Fatalf("ran %q", dt.execs)
	}
	if !slices.Equal(dt.f.keys, []string{"Claude Code on MacBook"}) {
		t.Fatalf("keys %v", dt.f.keys)
	}

	code, body, _ = dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil)
	if code != 200 || !strings.Contains(body, `"connected":false`) {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	if remove := []string{dt.d.Settings.ClaudeBin, "mcp", "remove", "--scope", "user", "hop"}; len(dt.execs) != 2 || !slices.Equal(dt.execs[1], remove) {
		t.Fatalf("ran %q", dt.execs)
	}
	if !slices.Equal(dt.f.revoked, []string{"key-1"}) {
		t.Fatalf("revoked %v", dt.f.revoked)
	}
	if len(dt.f.agents) != 2 || dt.f.agents[0][0].State != "connected" || dt.f.agents[1][0].State != "not connected" {
		t.Fatalf("reported %v", dt.f.agents)
	}
	if code, _, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"hermes"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown agent: %d", code)
	}

	code, body, _ = dt.call(t, "POST", "/local/v1/open-folder", "", nil)
	if code != 200 || body != "{\"status\":\"opened\"}\n" || !slices.Equal(dt.opened, []string{"/Users/maya/Desktop/hop"}) {
		t.Fatalf("open-folder: %d %q %v", code, body, dt.opened)
	}
}

func equalStatus(a, b localStatus) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestHopOpen(t *testing.T) {
	s := Settings{Home: t.TempDir(), Door: "127.0.0.1:3941"}
	if err := Open(s, func(string) error { return nil }); err == nil || !strings.Contains(err.Error(), "hop run") {
		t.Fatalf("with no hop run: %v", err)
	}
	writePrivate(filepath.Join(s.Home, "door-secret"), []byte(secret+"\n"))
	var opened string
	if err := Open(s, func(u string) error { opened = u; return nil }); err != nil {
		t.Fatal(err)
	}
	if opened != "http://127.0.0.1:3941/open?k="+secret {
		t.Fatalf("opened %q", opened)
	}
}
