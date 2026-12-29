package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	secret  = "6b1f0e8d2c4a59371e0f6d8c2b4a6e8f0d2c4b6a8e0f2d4c6b8a0e2f4d6c8b0a" // what hop open hands the browser
	doorKey = "0a8b6c4d2e0f8a6b4c2d0e8f6a4b2c0d8e6f4a2b0c8d6e4f2a0b8c6d4e2f0a8b" // what the app sends
)

type doorTest struct {
	f       *fakeServer
	d       *Door
	srv     *httptest.Server
	opened  []string
	execs   [][]string
	entry   string // the stdin of the last exec that had one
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
	t.Setenv("CLAUDE_CONFIG_DIR", "") // hop-device gets the one this client was started with
	dt := &doorTest{f: f}
	dt.d = &Door{Secret: secret, Key: doorKey, API: &API{Base: f.URL, Token: deviceToken},
		Settings: Settings{Home: t.TempDir(), Folder: "/Users/maya/Desktop/hop", App: app, ClaudeBin: claude, Sandbox: true},
		Config:   Config{Server: f.URL, DeviceID: "c4e8a2f6", Ident: "hop@maya-macbook", Name: "MacBook", Username: "maya"},
		Open:     func(target string) error { dt.opened = append(dt.opened, target); return nil },
		Exec: func(_ context.Context, stdin string, args ...string) error {
			dt.execs = append(dt.execs, args)
			if stdin != "" {
				dt.entry = stdin
			}
			return nil
		}}
	dt.srv = httptest.NewServer(dt.d.Handler())
	t.Cleanup(dt.srv.Close)
	u, _ := url.Parse(dt.srv.URL)
	dt.d.Port = u.Port()
	dt.origin = "http://127.0.0.1:" + u.Port()
	dt.noRedir = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return dt
}

// call makes one call to the door; with the key and the app's origin unless told otherwise.
func (dt *doorTest) call(t *testing.T, method, path, body string, edit func(*http.Request)) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, dt.srv.URL+path, strings.NewReader(body))
	req.Header.Set("X-Hop-Door", doorKey)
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

func TestDoorNeedsTheKey(t *testing.T) {
	dt := newDoorTest(t)
	for _, path := range []string{"/api/v1/requests", "/local/v1/status", "/api/v1/client/work"} {
		for _, key := range []string{"", "wrong", doorKey[:len(doorKey)-1], secret} {
			code, body, _ := dt.call(t, "GET", path, "", func(r *http.Request) { r.Header.Set("X-Hop-Door", key) })
			if code != http.StatusUnauthorized || body != "run hop open to open hop\n" {
				t.Fatalf("%s with key %q: %d %q", path, key, code, body)
			}
		}
	}
	if len(dt.f.ownerCalls) != 0 {
		t.Fatal("a call without the key reached the server")
	}
	// The app's own files need no key: they hold nothing of the owner's.
	if code, body, _ := dt.call(t, "GET", "/", "", func(r *http.Request) { r.Header.Del("X-Hop-Door") }); code != 200 || !strings.Contains(body, "<title>hop</title>") {
		t.Fatalf("the app: %d %q", code, body)
	}
}

// keyIn finds the door's key in the page that hop open's address answers.
var keyIn = regexp.MustCompile(`localStorage\.setItem\("hop_door", "([0-9a-f]{64})"\)`)

// TestDoorKeyIsNeverACookie: a browser sends a cookie of 127.0.0.1 to every
// port of 127.0.0.1, so a cookie would hand the door's key to any other server
// there (review finding rev-client-box-1). The app sends the key in a header,
// from its own origin's storage, and hop open's address works once.
func TestDoorKeyIsNeverACookie(t *testing.T) {
	dt := newDoorTest(t)
	dt.d.SecretFile = filepath.Join(dt.d.Settings.Home, "door-secret")
	bare := func(r *http.Request) { r.Header.Del("Cookie"); r.Header.Del("X-Hop-Door") }
	for _, try := range []struct{ method, k string }{{"GET", "wrong"}, {"GET", ""}, {"HEAD", secret}} {
		if code, _, h := dt.call(t, try.method, "/open?k="+try.k, "", bare); code != http.StatusForbidden || h.Get("Set-Cookie") != "" {
			t.Fatalf("%s /open?k=%s: %d", try.method, try.k, code)
		}
	}
	code, page, h := dt.call(t, "GET", "/open?k="+secret, "", bare)
	if c := h.Get("Set-Cookie"); c != "" {
		t.Fatalf("hop open's address set a cookie: %q", c)
	}
	m := keyIn.FindStringSubmatch(page)
	if code != 200 || m == nil || m[1] != doorKey || h.Get("Cache-Control") != "no-store" || h.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("hop open's address: %d %q, Cache-Control %q", code, page, h.Get("Cache-Control"))
	}
	key := m[1]
	// A cookie is what the browser would also send to every other server on
	// 127.0.0.1: it opens nothing.
	for _, v := range []string{key, secret} {
		code, _, _ := dt.call(t, "GET", "/local/v1/status", "", func(r *http.Request) {
			bare(r)
			r.AddCookie(&http.Cookie{Name: "hop_door", Value: v})
		})
		if code != http.StatusUnauthorized {
			t.Fatalf("a cookie opened the door: %d", code)
		}
	}
	code, body, _ := dt.call(t, "GET", "/local/v1/status", "", func(r *http.Request) { bare(r); r.Header.Set("X-Hop-Door", key) })
	if code != 200 || !strings.Contains(body, `"username":"maya"`) {
		t.Fatalf("the key in the header: %d %q", code, body)
	}
	// The address works once, so one left in the browser's history opens nothing.
	if code, body, _ := dt.call(t, "GET", "/open?k="+secret, "", bare); code != http.StatusForbidden || body != "run hop open to open hop\n" {
		t.Fatalf("hop open's address a second time: %d %q", code, body)
	}
	// The next hop open reads the new secret, and it works.
	next, _ := os.ReadFile(dt.d.SecretFile)
	if s := strings.TrimSpace(string(next)); s == secret || len(s) != 64 {
		t.Fatalf("door-secret holds %q after a use", next)
	}
	if code, page, _ := dt.call(t, "GET", "/open?k="+strings.TrimSpace(string(next)), "", bare); code != 200 || !strings.Contains(page, doorKey) {
		t.Fatalf("the next hop open: %d %q", code, page)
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
		if r.Header.Get("Authorization") != "Bearer "+deviceToken || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("X-Hop-Door") != "" {
			t.Fatalf("passed on with Authorization %q, Cookie %q, Origin %q, the door's key %q", r.Header.Get("Authorization"),
				r.Header.Get("Cookie"), r.Header.Get("Origin"), r.Header.Get("X-Hop-Door"))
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

// The owner's Claude Code may already have a server named hop, as from an
// older hop. Connect leaves it alone and takes the next name, and Disconnect
// removes only the entry Connect added (GR8).
func TestConnectLeavesAnEntryItDidNotAdd(t *testing.T) {
	dt := newDoorTest(t)
	dt.d.Exec = func(_ context.Context, _ string, args ...string) error {
		dt.execs = append(dt.execs, args)
		if args[2] == "add-json" && args[5] == "hop" {
			return errors.New("MCP server hop already exists in user config")
		}
		return nil
	}
	// Never connected: Disconnect removes nothing from Claude Code.
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil); code != 200 || len(dt.execs) != 0 {
		t.Fatalf("disconnect before any connect: %d %s, ran %q", code, body, dt.execs)
	}
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 || !strings.Contains(body, `"connected":true`) {
		t.Fatalf("connect: %d %s", code, body)
	}
	if execs := httpOnly(dt.execs); len(execs) != 2 || execs[0][5] != "hop" || execs[1][5] != "hop-2" {
		t.Fatalf("ran %q", dt.execs)
	}
	if id, name := readEntry(dt.d.Settings.Home); id != "key-1" || name != "hop-2" {
		t.Fatalf("kept %q %q", id, name)
	}
	if len(dt.f.keys) != 1 || len(dt.f.revoked) != 0 {
		t.Fatalf("one key for one entry: made %v, revoked %v", dt.f.keys, dt.f.revoked)
	}
	// Connect again: the old entry and its key go first, so there is still one of each.
	dt.execs = nil
	if code, _, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect again: %d", code)
	}
	if execs := httpOnly(dt.execs); len(execs) != 3 || !slices.Equal(execs[0][2:], []string{"remove", "--scope", "user", "hop-2"}) || execs[2][5] != "hop-2" {
		t.Fatalf("ran %q", dt.execs)
	}
	if !slices.Equal(dt.f.revoked, []string{"key-1"}) {
		t.Fatalf("revoked %v", dt.f.revoked)
	}
	dt.execs = nil
	if code, _, _ := dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("disconnect: %d", code)
	}
	if execs := httpOnly(dt.execs); len(execs) != 1 || !slices.Equal(execs[0][2:], []string{"remove", "--scope", "user", "hop-2"}) {
		t.Fatalf("disconnect ran %q: the owner's own hop must stay", dt.execs)
	}
	if !slices.Equal(dt.f.revoked, []string{"key-1", "key-2"}) {
		t.Fatalf("disconnect stops the key of its own entry: revoked %v", dt.f.revoked)
	}
	// Any other failure of the CLI is not a reason to try more names.
	dt.execs = nil
	dt.d.Exec = func(_ context.Context, _ string, args ...string) error {
		dt.execs = append(dt.execs, args)
		return errors.New("claude: not signed in")
	}
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code == 200 || len(dt.execs) != 1 {
		t.Fatalf("a failing CLI: %d %s, ran %q", code, body, dt.execs)
	}
	if id, _ := readEntry(dt.d.Settings.Home); id != "" {
		t.Fatal("a failed connect left Claude Code marked as connected")
	}
	if !slices.Equal(dt.f.revoked, []string{"key-1", "key-2", "key-3"}) {
		t.Fatalf("the key of a failed connect is stopped at once: revoked %v", dt.f.revoked)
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
	if strings.Contains(body, `"latest"`) { // equalStatus marshals both again, so omitempty would hide a "latest":""
		t.Fatalf("latest before it is known: %s", body)
	}
	var st localStatus
	json.Unmarshal([]byte(body), &st)
	want := localStatus{Server: dt.f.URL, Username: "maya", HopFolder: "/Users/maya/Desktop/hop",
		Device: localDevice{ID: "c4e8a2f6-1d3b-4f9a-a7c5-0e2d8b6f1a94", Ident: "hop@maya-macbook", Name: "MacBook"},
		Agents: []localAgent{{ID: "claude-code", Name: "Claude Code", Found: true}}, Links: []localLink{}}
	if code != 200 || !equalStatus(st, want) || !strings.Contains(body, `"links":[]`) {
		t.Fatalf("%d %s", code, body)
	}
	dt.d.mu.Lock()
	dt.d.latest = "1.0.210"
	dt.d.mu.Unlock()
	if code, body, _ := dt.call(t, "GET", "/local/v1/status", "", nil); code != 200 || !strings.Contains(body, `"latest":"1.0.210"`) {
		t.Fatalf("status with the newest Hop: %d %s", code, body)
	}
	dt.d.mu.Lock()
	dt.d.latest = ""
	dt.d.mu.Unlock()

	code, body, _ = dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil)
	if code != 200 || !strings.Contains(body, `"connected":true`) {
		t.Fatalf("connect: %d %s", code, body)
	}
	// The key is only on stdin: anyone on this computer can read a command line.
	add := []string{dt.d.Settings.ClaudeBin, "mcp", "add-json", "--scope", "user", "hop", "-"}
	if execs := httpOnly(dt.execs); len(execs) != 1 || !slices.Equal(execs[0], add) || strings.Contains(fmt.Sprint(dt.execs), "hop_0123456789abcdef") {
		t.Fatalf("ran %q", dt.execs)
	}
	if want := `{"headers":{"Authorization":"Bearer hop_0123456789abcdef"},"type":"http","url":"` + dt.f.URL + `/mcp"}`; dt.entry != want {
		t.Fatalf("stdin %s, want %s", dt.entry, want)
	}
	if !slices.Equal(dt.f.keys, []string{"Claude Code on MacBook"}) {
		t.Fatalf("keys %v", dt.f.keys)
	}

	code, body, _ = dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil)
	if code != 200 || !strings.Contains(body, `"connected":false`) {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	if remove, execs := []string{dt.d.Settings.ClaudeBin, "mcp", "remove", "--scope", "user", "hop"}, httpOnly(dt.execs); len(execs) != 2 || !slices.Equal(execs[1], remove) {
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

	// A hop folder that is missing is said plainly, and never made again here:
	// an empty new folder would take every resource away.
	code, body, _ = dt.call(t, "POST", "/local/v1/open-folder", "", nil)
	if code != http.StatusConflict || !strings.Contains(body, "The hop folder is missing: /Users/maya/Desktop/hop.") || len(dt.opened) != 0 {
		t.Fatalf("open-folder with no hop folder: %d %q %v", code, body, dt.opened)
	}
	dt.d.Settings.Folder = t.TempDir()
	code, body, _ = dt.call(t, "POST", "/local/v1/open-folder", "", nil)
	if code != 200 || body != "{\"status\":\"opened\"}\n" || !slices.Equal(dt.opened, []string{dt.d.Settings.Folder}) {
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

func TestDoorMovesTheHopFolder(t *testing.T) {
	dt := newDoorTest(t)
	root := t.TempDir()
	desk, docs, taken := filepath.Join(root, "Desktop"), filepath.Join(root, "Documents"), filepath.Join(root, "Taken")
	folder := filepath.Join(desk, "hop-shared")
	os.MkdirAll(filepath.Join(folder, "design-drafts"), 0o755)
	os.MkdirAll(docs, 0o755)
	os.MkdirAll(filepath.Join(taken, "hop-shared"), 0o755)
	os.WriteFile(filepath.Join(folder, "a.txt"), []byte("a"), 0o644)
	dt.d.Settings.Folder, dt.d.Config.Token = folder, deviceToken
	moved := 0
	dt.d.Moved = func() { moved++ }
	move := func(to string) (int, string) {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"to": to})
		code, body, _ := dt.call(t, "POST", "/local/v1/folder/move", string(b), nil)
		return code, strings.TrimSpace(body)
	}
	dt.d.Given = true // HOP_FOLDER or --folder wins at the next start
	if code, body := move(docs); code != 409 || body != "hop was started with its folder given (HOP_FOLDER or --folder). Change it there." {
		t.Fatalf("a given folder: %d %q", code, body)
	}
	dt.d.Given = false
	locked := filepath.Join(root, "Locked")
	os.MkdirAll(locked, 0o500)
	for _, c := range []struct {
		to   string
		code int
		says string
	}{
		{"Documents", 400, "Choose a folder on this Mac."},
		{filepath.Join(root, "nowhere"), 400, "Choose a folder on this Mac."},
		{filepath.Join(folder, "a.txt"), 400, "Choose a folder on this Mac."},
		{folder, 400, "The hop folder cannot go inside itself."},
		{filepath.Join(folder, "design-drafts"), 400, "The hop folder cannot go inside itself."},
		{desk, 400, "The hop folder is there already."},
		{taken, 409, "There is a hop-shared in " + taken + " already. Choose another place."},
		{locked, 409, "macOS does not let hop move its folder to " + locked + ". Allow it in System Settings, Privacy & Security, Files and Folders, then try again."},
	} {
		if code, body := move(c.to); code != c.code || body != c.says {
			t.Fatalf("to %s: %d %q", c.to, code, body)
		}
	}
	dt.d.runs.RLock() // a run goes on
	if code, body := move(docs); code != 409 || body != "A request is running right now. Try again in a moment." {
		t.Fatalf("while a run goes on: %d %q", code, body)
	}
	dt.d.runs.RUnlock()
	os.Chmod(dt.d.Settings.Home, 0o500) // config.json cannot be written: the folder goes back
	code, body := move(docs)
	os.Chmod(dt.d.Settings.Home, 0o700)
	if _, err := os.Stat(filepath.Join(folder, "a.txt")); code != 500 || body != "This Mac could not keep the new place of the hop folder. Nothing has changed." || err != nil {
		t.Fatalf("with config.json shut: %d %q, the folder: %v", code, body, err)
	}
	if moved != 0 {
		t.Fatal("a refused move restarted the work")
	}

	dest := filepath.Join(docs, "hop-shared")
	if code, body := move(docs + "/"); code != 200 || !strings.Contains(body, `"hop_folder":"`+dest+`"`) {
		t.Fatalf("move: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(dest, "a.txt")); err != nil || moved != 1 || dt.d.folder() != dest {
		t.Fatalf("after the move: %v, restarted %d times, door's folder %q", err, moved, dt.d.folder())
	}
	if _, err := os.Stat(folder); err == nil {
		t.Fatal("the old place still holds the hop folder")
	}
	if cfg, _ := LoadConfig(dt.d.Settings.Home); cfg.Folder != dest || cfg.Token != deviceToken {
		t.Fatalf("config.json: %+v", cfg)
	}
	os.RemoveAll(dest)
	if code, body := move(root); code != 409 || body != missingWords(dest) {
		t.Fatalf("the hop folder missing: %d %q", code, body)
	}
}
