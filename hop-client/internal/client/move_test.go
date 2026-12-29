package client

// Change server: two fake servers play the one the device is on (A) and the
// one it changes to (B).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

const tokenB = "hopd_b7e3c1d9a5f2048e6b1c3d5f7a9e0b2c4d6f8a1b3c5e7d9f0a2b4c6d8e0f1a3b"

// serverB is the other server. verdict is its answer to the sign in: 0
// approves it on the second poll, 202 waits for ever, else that status.
func serverB(t *testing.T, verdict int) *fakeServer {
	b := newFakeServer(t)
	b.mu.Lock()
	b.token, b.id, b.verdict = tokenB, "7d1e9b3a-5c2f-4e8d-9a6b-1f3c5e7a9d20", verdict
	b.mu.Unlock()
	return b
}

func change(t *testing.T, body string) serverChange {
	t.Helper()
	var c serverChange
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatalf("%q: %v", body, err)
	}
	return c
}

// changeEnds waits until the change no longer waits, and gives how it ended.
func (dt *doorTest) changeEnds(t *testing.T) serverChange {
	t.Helper()
	var c serverChange
	waitFor(t, "the change to end", func() bool {
		_, body, _ := dt.call(t, "GET", "/local/v1/server/change", "", nil)
		c = change(t, body)
		return c.State != "waiting"
	})
	return c
}

func TestChangeServerMovesTheDevice(t *testing.T) {
	dt := newDoorTest(t)
	a, b := dt.f, serverB(t, 0)
	moved := make(chan struct{}, 1)
	dt.d.Moved = func() { moved <- struct{}{} }
	dt.d.Config.Folder = "/Users/maya/Desktop/hop"
	linked := []Link{{Folder: "/Users/maya/code/project-atlas-site", Key: ".link-0123456789abcdef"}} // kept, key and all: the same resource at the new server
	others := []Config{{Server: a.URL, DeviceID: "sana-device", Username: "sana"}}                   // signed in here before: finds its device again
	dt.d.Config.Links, dt.d.Config.Others = linked, others
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}

	code, body, _ := dt.call(t, "POST", "/local/v1/server/change", `{"server":" `+b.URL+`/ "}`, nil)
	verify := b.URL + "/device?code=HOP-7F3KQZ"
	if c := change(t, body); code != 200 || c != (serverChange{State: "waiting", Server: b.URL, VerifyURL: verify}) {
		t.Fatalf("start: %d %s", code, body)
	}
	if !slices.Equal(dt.opened, []string{verify}) {
		t.Fatalf("opened %v, want the approval page of the new server", dt.opened)
	}
	if c := dt.changeEnds(t); c != (serverChange{State: "done", Server: b.URL, OldServer: a.URL, DeviceID: b.id}) {
		t.Fatalf("ended %+v", c)
	}
	select {
	case <-moved:
	default:
		t.Fatal("hop run was not told to go on at the new server")
	}

	cfg, err := LoadConfig(dt.d.Settings.Home)
	if want := (Config{Server: b.URL, DeviceID: b.id, Ident: "hop@maya-macbook", Name: "MacBook", Token: tokenB,
		Username: "maya", Folder: "/Users/maya/Desktop/hop", Links: linked, Others: others}); err != nil || !reflect.DeepEqual(cfg, want) {
		t.Fatalf("config.json holds %+v, %v", cfg, err)
	}
	// The door now passes the app's calls on to the new server, as the new device.
	a.mu.Lock()
	aCalls := len(a.ownerCalls)
	a.mu.Unlock()
	if code, _, _ := dt.call(t, "GET", "/api/v1/requests", "", nil); code != 200 {
		t.Fatalf("a call through the door: %d", code)
	}
	b.mu.Lock()
	bCalls := slices.Clone(b.ownerCalls)
	b.mu.Unlock()
	if len(bCalls) != 1 || bCalls[0].Header.Get("Authorization") != "Bearer "+tokenB || len(a.ownerCalls) != aCalls {
		t.Fatalf("the call went to the new server %d times", len(bCalls))
	}
	if _, body, _ := dt.call(t, "GET", "/local/v1/status", "", nil); !strings.Contains(body, `"server":"`+b.URL+`"`) || !strings.Contains(body, b.id) {
		t.Fatalf("status: %s", body)
	}

	// Claude Code: the old key is revoked at the old server, the entry this
	// client added is removed, and one for the new server is added.
	if !slices.Equal(a.revoked, []string{"key-1"}) || !slices.Equal(b.keys, []string{"Claude Code on MacBook"}) {
		t.Fatalf("revoked at A %v, keys made at B %v", a.revoked, b.keys)
	}
	// The old server no longer shows Claude Code as connected on the device that left.
	if last := a.agents[len(a.agents)-1]; last[0].State != "not connected" {
		t.Fatalf("the old server was told %v", a.agents)
	}
	if execs := httpOnly(dt.execs); len(execs) != 3 || !slices.Equal(execs[1][2:], []string{"remove", "--scope", "user", "hop"}) ||
		execs[2][5] != "hop" || !strings.Contains(dt.entry, `"url":"`+b.URL+`/mcp"`) {
		t.Fatalf("ran %q, the last entry %s", dt.execs, dt.entry)
	}
	if id, name := readEntry(dt.d.Settings.Home); id == "" || name != "hop" {
		t.Fatalf("agents.json: %q %q", id, name)
	}
	if last := b.agents[len(b.agents)-1]; last[0].State != "connected" {
		t.Fatalf("the new server was told %v", b.agents)
	}

	// The app says once that the old server still lists the device: then it forgets.
	if _, body, _ := dt.call(t, "POST", "/local/v1/server/stop", "", nil); body != "{\"state\":\"none\"}\n" {
		t.Fatalf("stop: %s", body)
	}
}

// TestChangeServerKeepsAMoveOfTheHopFolder: the hop folder moved while the
// other server added the device; config.json keeps its new place.
func TestChangeServerKeepsAMoveOfTheHopFolder(t *testing.T) {
	dt := newDoorTest(t)
	b := serverB(t, 0)
	hold := make(chan struct{})
	b.mu.Lock()
	b.holdRoute, b.hold = "POST /api/v1/devices", hold
	b.mu.Unlock()
	folder := filepath.Join(t.TempDir(), "hop-shared")
	os.MkdirAll(folder, 0o755)
	dt.d.Settings.Folder, dt.d.Config.Folder, dt.d.Config.Token = folder, folder, deviceToken
	dt.call(t, "POST", "/local/v1/server/change", `{"server":"`+b.URL+`"}`, nil)
	<-hold // the other server adds the device
	to := t.TempDir()
	if code, body, _ := dt.call(t, "POST", "/local/v1/folder/move", `{"to":"`+to+`"}`, nil); code != 200 {
		t.Fatalf("move: %d %s", code, body)
	}
	hold <- struct{}{}
	if c := dt.changeEnds(t); c.State != "done" {
		t.Fatalf("ended %+v", c)
	}
	if cfg, _ := LoadConfig(dt.d.Settings.Home); cfg.Server != b.URL || cfg.Folder != filepath.Join(to, "hop-shared") {
		t.Fatalf("config.json: %+v", cfg)
	}
}

func TestChangeServerThatFailsChangesNothing(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	cases := []struct {
		name    string
		verdict int
		server  func(b *fakeServer) string
		said    string
	}{
		{"denied", http.StatusForbidden, nil, "The sign in was denied on %s. Nothing has changed."},
		{"expired", http.StatusGone, nil, "Nobody approved this device on %s in time. Nothing has changed."},
		{"unreachable", 0, func(*fakeServer) string { return gone.URL }, "hop cannot reach %s. Nothing has changed."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dt := newDoorTest(t)
			b := serverB(t, c.verdict)
			server := b.URL
			if c.server != nil {
				server = c.server(b)
			}
			dt.d.Moved = func() { t.Error("hop run was told to move") }
			code, body, _ := dt.call(t, "POST", "/local/v1/server/change", `{"server":"`+server+`"}`, nil)
			if code != 200 {
				t.Fatalf("start: %d %s", code, body)
			}
			want := serverChange{State: "failed", Server: server, Message: fmt.Sprintf(c.said, server)}
			if got := dt.changeEnds(t); got != want {
				t.Fatalf("ended %+v", got)
			}
			if _, err := os.Stat(filepath.Join(dt.d.Settings.Home, "config.json")); err == nil {
				t.Fatal("config.json was written")
			}
			if _, body, _ := dt.call(t, "GET", "/local/v1/status", "", nil); !strings.Contains(body, `"server":"`+dt.f.URL+`"`) {
				t.Fatalf("the device left its server: %s", body)
			}
			if code, _, _ := dt.call(t, "GET", "/api/v1/requests", "", nil); code != 200 || len(dt.f.ownerCalls) != 1 {
				t.Fatal("the door no longer passes calls on to the old server")
			}
			if len(dt.execs) != 0 {
				t.Fatalf("Claude Code was changed: %q", dt.execs)
			}
		})
	}
	// A server that answers, but not as a hop server does.
	dt := newDoorTest(t)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<!doctype html>") }))
	defer page.Close()
	if _, body, _ := dt.call(t, "POST", "/local/v1/server/change", `{"server":"`+page.URL+`"}`, nil); change(t, body).Message != page.URL+" did not answer as a hop server. Nothing has changed." {
		t.Fatalf("an html page: %s", body)
	}
	if len(dt.opened) != 0 {
		t.Fatalf("opened %v", dt.opened)
	}

	// An error answer is shown only when it is one short line of plain words:
	// never a web page, such as a router's, however long.
	for answer, said := range map[string]string{
		strings.Repeat("<p>router admin</p>", 50_000):                            " did not answer as a hop server. Nothing has changed.",
		"<!DOCTYPE HTML>\n<title>Error response</title>\n<p>Error code: 501</p>": " did not answer as a hop server. Nothing has changed.",
		"Too many sign ins from this address.":                                   " answered: Too many sign ins from this address. Nothing has changed.",
	} {
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, answer, http.StatusNotFound) }))
		dt := newDoorTest(t)
		dt.call(t, "POST", "/local/v1/server/change", `{"server":"`+other.URL+`"}`, nil)
		if got := dt.changeEnds(t); got.State != "failed" || got.Message != other.URL+said {
			t.Fatalf("an answer of %d bytes: %.200q", len(answer), got.Message)
		}
		other.Close()
	}
}

func TestChangeServerOneAtATime(t *testing.T) {
	dt := newDoorTest(t)
	b := serverB(t, http.StatusAccepted) // nobody answers
	start := func(server string) (int, string) {
		code, body, _ := dt.call(t, "POST", "/local/v1/server/change", `{"server":"`+server+`"}`, nil)
		return code, body
	}
	if code, body := start(b.URL); code != 200 || change(t, body).State != "waiting" {
		t.Fatalf("start: %d %s", code, body)
	}
	for _, again := range []string{b.URL, "http://192.168.1.20:3931"} {
		if code, body := start(again); code != http.StatusConflict || body != "A change of server is waiting already. Stop it first.\n" {
			t.Fatalf("a second change to %s: %d %q", again, code, body)
		}
	}
	if _, body, _ := dt.call(t, "POST", "/local/v1/server/stop", "", nil); body != "{\"state\":\"none\"}\n" {
		t.Fatalf("stop: %s", body)
	}
	b.mu.Lock()
	polls := b.polls
	b.mu.Unlock()
	time.Sleep(1500 * time.Millisecond)
	b.mu.Lock()
	after := b.polls
	b.mu.Unlock()
	if after != polls {
		t.Fatalf("it went on asking the new server after Stop waiting: %d polls, then %d", polls, after)
	}
	// Stopped, a new change can start.
	if code, body := start(b.URL); code != 200 || change(t, body).State != "waiting" {
		t.Fatalf("start again: %d %s", code, body)
	}
	dt.call(t, "POST", "/local/v1/server/stop", "", nil)

	// What is refused before anything starts.
	for body, want := range map[string]string{
		`{"server":"ftp://192.168.1.20"}`: "The address must start with http:// or https://, such as http://192.168.1.20:3931.\n",
		`{"server":"192.168.1.20:3931"}`:  "The address must start with http:// or https://, such as http://192.168.1.20:3931.\n",
		`{"server":"file:///etc/passwd"}`: "The address must start with http:// or https://, such as http://192.168.1.20:3931.\n",
		// A name and a password in it would be kept, logged and shown.
		`{"server":"http://maya:hunter2@192.168.1.20:3931"}`: "The address must start with http:// or https://, such as http://192.168.1.20:3931.\n",
		`{"server":"` + dt.f.URL + `/"}`:                     "This device is on " + dt.f.URL + " already.\n",
		`{"server":`:                                         "Invalid JSON payload\n",
	} {
		if code, got, _ := dt.call(t, "POST", "/local/v1/server/change", body, nil); code != http.StatusBadRequest || got != want {
			t.Fatalf("%s: %d %q", body, code, got)
		}
	}
	if len(dt.opened) != 2 {
		t.Fatalf("opened %v", dt.opened)
	}
}

// The new routes are behind the door's checks: the host, the key, and the origin of a change.
func TestChangeServerIsBehindTheDoorsChecks(t *testing.T) {
	dt := newDoorTest(t)
	b := serverB(t, 0)
	body := `{"server":"` + b.URL + `"}`
	for _, route := range []struct{ method, path string }{
		{"GET", "/local/v1/server/change"}, {"POST", "/local/v1/server/change"}, {"POST", "/local/v1/server/stop"},
	} {
		refused := map[string]func(*http.Request){
			"wrong host": func(r *http.Request) { r.Host = "localhost:" + dt.d.Port },
			"no key":     func(r *http.Request) { r.Header.Del("X-Hop-Door") },
		}
		if route.method == "POST" {
			refused["no origin"] = func(r *http.Request) { r.Header.Del("Origin") }
			refused["another origin"] = func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:5191") }
		}
		for what, edit := range refused {
			if code, _, _ := dt.call(t, route.method, route.path, body, edit); code != http.StatusForbidden && code != http.StatusUnauthorized {
				t.Fatalf("%s %s with %s: %d", route.method, route.path, what, code)
			}
		}
	}
	b.mu.Lock()
	polls := b.polls
	b.mu.Unlock()
	if _, got, _ := dt.call(t, "GET", "/local/v1/server/change", "", nil); got != "{\"state\":\"none\"}\n" || len(dt.opened) != 0 || polls != 0 {
		t.Fatalf("a refused call started a change: %s, opened %v", got, dt.opened)
	}
}

func TestPlainHTTPCaution(t *testing.T) {
	const said = "This address is not encrypted. Use it only on a network you trust."
	for server, want := range map[string]string{
		"http://hop.example.com":     said,
		"http://203.0.113.7:3931":    said,
		"http://172.32.0.1:3931":     said,
		"http://192.169.0.1":         said,
		"https://hop.example.com":    "",
		"https://203.0.113.7:3931":   "",
		"http://127.0.0.1:3931":      "",
		"http://localhost:3931":      "",
		"http://maya-mac.local:3931": "",
		"http://10.0.0.5:3931":       "",
		"http://172.16.0.1:3931":     "",
		"http://172.31.255.254":      "",
		"http://192.168.1.20:3931":   "",
		"http://[::1]:3931":          "",
		"http://MAYA-MAC.LOCAL:3931": "",
	} {
		if got := caution(server); got != want {
			t.Errorf("caution(%q) = %q", server, got)
		}
	}
	for raw, want := range map[string]string{
		"http://192.168.1.20:3931/": "http://192.168.1.20:3931", " https://hop.example.com ": "https://hop.example.com",
		"ftp://hop.example.com": "", "hop.example.com": "", "192.168.1.20:3931": "", "http://": "", "": "", "javascript:alert(1)": "",
		"http://maya:hunter2@192.168.1.20:3931": "", "https://maya@hop.example.com": "",
	} {
		if got, ok := serverAddress(raw); got != want || ok != (want != "") {
			t.Errorf("serverAddress(%q) = %q, %v", raw, got, ok)
		}
	}
	// hop init says it before the sign in starts, and goes on.
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // so nothing is sent
	for server, warned := range map[string]bool{"http://hop.example.com": true, "http://192.168.1.20:3931": false, "https://hop.example.com": false} {
		var out strings.Builder
		if _, err := SignIn(ctx, Settings{Home: t.TempDir(), Folder: t.TempDir()}, server, "Mac", nil, &out); err == nil || !strings.Contains(err.Error(), "Could not start signing in") {
			t.Fatalf("%s: %v", server, err)
		}
		if strings.Contains(out.String(), said+"\n") != warned {
			t.Fatalf("hop init --server %s printed %q", server, out.String())
		}
	}
}

// hopRun signs in at A and runs hop run there, with a stand-in for Claude
// Code that writes down how it was called. It gives the door's address and key.
type hopRunTest struct {
	a      *fakeServer
	s      Settings
	door   string
	key    string
	claude string // the stand-in's log
	cancel func()
	done   chan error
}

func startHopRun(t *testing.T, noBrowser ...bool) *hopRunTest {
	t.Helper()
	h := &hopRunTest{a: newFakeServer(t), done: make(chan error, 1)}
	root := t.TempDir()
	h.claude = filepath.Join(root, "claude.log")
	h.s = Settings{Home: filepath.Join(root, "home"), Folder: filepath.Join(root, "hop"), Door: "127.0.0.1:0",
		App: filepath.Join(root, "app"), ClaudeBin: filepath.Join(root, "claude"), FakeAgent: filepath.Join(root, "agent.json"),
		NoBrowser: len(noBrowser) > 0 && noBrowser[0]}
	os.WriteFile(h.s.ClaudeBin, []byte("#!/bin/sh\nif [ \"$2\" = add-json ]; then echo \"$* $(cat)\"; else echo \"$*\"; fi >> '"+h.claude+"'\n"), 0o755)
	os.WriteFile(h.s.FakeAgent, []byte(`{"answers": [{"when": "timeline", "text": "Client A launches on 14 March."},
		{"when": "take your time", "sleep_seconds": 130}]}`), 0o600)
	if _, err := SignIn(context.Background(), h.s, h.a.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(h.s.Folder, "client-notes.md"), []byte("Client A: launch on 14 March.\n"), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	addr := make(chan string, 1)
	go func() { h.done <- Run(ctx, h.s, func(a string) { addr <- a }) }()
	h.door = "http://" + <-addr
	h.cancel = func() {
		cancel()
		if err := <-h.done; err != context.Canceled {
			t.Errorf("hop run ended with %v", err)
		}
	}
	secret, _ := os.ReadFile(filepath.Join(h.s.Home, "door-secret"))
	_, page := h.call(t, "GET", "/open?k="+strings.TrimSpace(string(secret)), "")
	m := keyIn.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("hop open: %q", page)
	}
	h.key = m[1]
	return h
}

func (h *hopRunTest) call(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, h.door+path, strings.NewReader(body))
	req.Header.Set("X-Hop-Door", h.key)
	if method == "POST" {
		req.Header.Set("Origin", h.door)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

// changeTo changes the server through the door, and waits until it is done.
func (h *hopRunTest) changeTo(t *testing.T, b *fakeServer) {
	t.Helper()
	if code, body := h.call(t, "POST", "/local/v1/server/change", `{"server":"`+b.URL+`"}`); code != 200 || change(t, body).State != "waiting" {
		t.Fatalf("start: %d %s", code, body)
	}
	waitFor(t, "the change to be done", func() bool {
		_, body := h.call(t, "GET", "/local/v1/server/change", "")
		return change(t, body).State == "done"
	})
}

func TestHopRunGoesOnAtTheNewServer(t *testing.T) {
	h := startHopRun(t)
	defer h.cancel()
	b := serverB(t, 0)
	if code, body := h.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	h.changeTo(t, b)

	// The watcher registers the hop folder there, and the runner polls there.
	waitFor(t, "the hop folder at the new server", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return len(b.syncs) > 0 && slices.Equal(keys(b.syncs[len(b.syncs)-1]), []string{"client-notes.md"})
	})
	b.push(runOf("ask-b", "client-notes.md", "file", "ask", true, wire.Inputs{Question: "What is the timeline?"}))
	if res := b.result(t, "ask-b"); res.Outcome != "ran" || res.Text != "Client A launches on 14 March." {
		t.Fatalf("a run of the new server: %+v", res)
	}
	a := h.a
	a.mu.Lock()
	aPolls := len(a.workQueries)
	a.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	a.mu.Lock()
	if len(a.workQueries) != aPolls {
		t.Error("it still polls the old server")
	}
	a.mu.Unlock()

	// The door passes calls on there, and config.json keeps it.
	if code, _ := h.call(t, "GET", "/api/v1/requests?side=in", ""); code != 200 {
		t.Fatal(code)
	}
	b.mu.Lock()
	ok := len(b.ownerCalls) == 1 && b.ownerCalls[0].Header.Get("Authorization") == "Bearer "+tokenB
	b.mu.Unlock()
	if !ok {
		t.Fatal("the door did not pass the call on to the new server")
	}
	if cfg, err := LoadConfig(h.s.Home); err != nil || cfg.Server != b.URL || cfg.Token != tokenB || cfg.Folder != h.s.Folder {
		t.Fatalf("config.json: %+v %v", cfg, err)
	}

	// Claude Code's entry was made again, for the new server, by the stand-in.
	log, _ := os.ReadFile(h.claude)
	lines := slices.DeleteFunc(strings.Split(strings.TrimSpace(string(log)), "\n"), func(l string) bool { return strings.Contains(l, " hop-device") })
	add := `mcp add-json --scope user hop - {"headers":{"Authorization":"Bearer hop_0123456789abcdef"},"type":"http","url":"`
	if len(lines) != 3 || lines[0] != add+a.URL+`/mcp"}` || lines[1] != "mcp remove --scope user hop" || lines[2] != add+b.URL+`/mcp"}` {
		t.Fatalf("Claude Code was told:\n%s", log)
	}
	a.mu.Lock()
	revoked := slices.Clone(a.revoked)
	a.mu.Unlock()
	if !slices.Equal(revoked, []string{"key-1"}) {
		t.Fatalf("revoked at the old server: %v", revoked)
	}
}

// A run that is in the middle when the change comes is dropped: its result
// goes to neither server, and above all never to the new one.
func TestChangeServerWithARunInTheMiddle(t *testing.T) {
	h := startHopRun(t)
	defer h.cancel()
	a, b := h.a, serverB(t, 0)
	a.push(runOf("slow", "client-notes.md", "file", "ask", true, wire.Inputs{Question: "Please take your time."}))
	waitFor(t, "the run to be taken", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.queue) == 0
	})
	h.changeTo(t, b)
	waitFor(t, "the runner at the new server", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return len(b.workQueries) > 0
	})
	time.Sleep(200 * time.Millisecond)
	a.mu.Lock()
	_, atA := a.results["slow"]
	a.mu.Unlock()
	b.mu.Lock()
	atB := len(b.results)
	b.mu.Unlock()
	if atA || atB != 0 {
		t.Fatalf("the run's result went to the old server %v, to the new one %d times", atA, atB)
	}
}

// hop run --no-browser opens nothing on this Mac: Change server's page is
// only in the change, for the app to link, and the hop folder is not opened.
func TestHopRunWithNoBrowserOpensNothing(t *testing.T) {
	var opened atomic.Int32
	openOnMac = func(string) error { opened.Add(1); return nil }
	defer func() { openOnMac = func(string) error { return nil } }()
	h := startHopRun(t, true)
	defer h.cancel()
	b := serverB(t, 202)
	code, body := h.call(t, "POST", "/local/v1/server/change", `{"server":"`+b.URL+`"}`)
	if c := change(t, body); code != 200 || c.State != "waiting" || c.VerifyURL != b.URL+"/device?code=HOP-7F3KQZ" {
		t.Fatalf("change: %d %s", code, body)
	}
	if code, _ := h.call(t, "POST", "/local/v1/open-folder", ""); code != http.StatusInternalServerError {
		t.Fatalf("open-folder: %d", code)
	}
	if n := opened.Load(); n != 0 {
		t.Fatalf("hop run --no-browser opened %d things on this Mac", n)
	}
}
