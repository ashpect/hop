package client

// Hop.app's step 1 in the browser (POST /local/v1/setup/browser): the fake
// server's poll plays the owner who approves this Mac on the sign in page.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// setupNow is what the door's status says in setup.
type setupNow struct {
	Step      string        `json:"step"`
	Username  string        `json:"username"`
	HopFolder string        `json:"hop_folder"`
	Found     bool          `json:"found"`
	Items     int           `json:"items"`
	Message   string        `json:"message"`
	Browser   *serverChange `json:"browser"`
}

func (a *appTest) setupNow(method, path, body string) (int, setupNow) {
	a.t.Helper()
	code, text := a.call(method, path, body)
	var st setupNow
	json.Unmarshal([]byte(text), &st)
	return code, st
}

// browserEnds waits until the sign in in the browser no longer waits.
func (a *appTest) browserEnds(t *testing.T) setupNow {
	t.Helper()
	var st setupNow
	waitFor(t, "the sign in in the browser to end", func() bool {
		_, st = a.setupNow("GET", "/local/v1/status", "")
		return st.Browser == nil || st.Browser.State != "waiting"
	})
	return st
}

func (f *fakeServer) pollsNow() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.polls
}

func TestAppSignsInWithTheBrowser(t *testing.T) {
	var mu sync.Mutex
	var opened []string
	openOnMac = func(u string) error { mu.Lock(); opened = append(opened, u); mu.Unlock(); return nil }
	defer func() { openOnMac = func(string) error { return nil } }()
	f := newFakeServer(t)
	f.mu.Lock()
	f.verdict, f.pollUser = http.StatusAccepted, "nina" // nobody has answered yet
	f.mu.Unlock()
	s := appSettings(t)
	a := startApp(t, s)
	a.next("state", "setup")

	code, st := a.setupNow("POST", "/local/v1/setup/browser", `{"server":" `+f.URL+`/ "}`)
	verify := f.URL + "/device?code=HOP-7F3KQZ&with=google"
	want := serverChange{State: "waiting", Server: f.URL, VerifyURL: verify, UserCode: "HOP-7F3KQZ"}
	if code != 200 || st.Browser == nil || *st.Browser != want || st.Step != "" {
		t.Fatalf("start: %d %+v", code, st)
	}
	mu.Lock()
	if !slices.Equal(opened, []string{verify}) {
		t.Fatalf("opened %v, want the sign in page with Google", opened)
	}
	mu.Unlock()
	if _, st := a.setupNow("GET", "/local/v1/status", ""); st.Browser == nil || *st.Browser != want {
		t.Fatalf("status while it waits: %+v", st)
	}

	// The owner approves this Mac in the browser: step 2, as the account the server names.
	f.mu.Lock()
	f.verdict = 0
	f.mu.Unlock()
	waitFor(t, "the folder step", func() bool { _, st = a.setupNow("GET", "/local/v1/status", ""); return st.Step == "folder" })
	if st.Browser != nil || st.Username != "nina" || st.HopFolder != s.Folder {
		t.Fatalf("status once approved: %+v", st)
	}
	if cfg, err := LoadConfig(s.Home); err != nil || cfg.Username != "nina" || cfg.Server != f.URL || cfg.Token != deviceToken || cfg.Folder != "" {
		t.Fatalf("config.json: %+v %v", cfg, err)
	}
	f.mu.Lock()
	ids := slices.Clone(f.deviceIDs)
	f.mu.Unlock()
	if !slices.Equal(ids, []string{""}) {
		t.Fatalf("device ids sent: %q", ids)
	}
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 200 {
		t.Fatalf("setup/folder: %d %s", code, body)
	}
	a.next("state", "running")
}

func TestAppBrowserSignInGivesTheSameAccountItsDeviceBack(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	calls := filepath.Join(t.TempDir(), "calls")
	s.ClaudeBin = filepath.Join(t.TempDir(), "claude")
	os.WriteFile(s.ClaudeBin, []byte("#!/bin/sh\necho \"$@\" >> "+calls+"\n"), 0o755)
	a := startApp(t, s)
	a.next("state", "setup")
	a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`)
	a.call("POST", "/local/v1/setup/folder", "")
	a.next("state", "running")
	if code, body := a.call("POST", "/local/v1/agents/connect", `{"id":"claude-code"}`); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	if code, body := a.call("POST", "/local/v1/signout", ""); code != 200 {
		t.Fatalf("sign out: %d %s", code, body)
	}
	a.next("state", "setup")

	// Maya again, in the browser: her device, her hop folder and Claude Code, with no folder step.
	if code, st := a.setupNow("POST", "/local/v1/setup/browser", `{"server":"`+f.URL+`"}`); code != 200 || st.Browser == nil || st.Browser.State != "waiting" {
		t.Fatalf("start: %d %+v", code, st)
	}
	a.next("state", "running")
	f.mu.Lock()
	ids, made := slices.Clone(f.deviceIDs), len(f.keys)
	f.mu.Unlock()
	if !slices.Equal(ids, []string{"", f.id}) || made != 2 {
		t.Fatalf("device ids sent %q, keys made %d", ids, made)
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Token != deviceToken || cfg.Agent || cfg.Folder != s.Folder || cfg.Username != "maya" {
		t.Fatalf("config.json: %+v", cfg)
	}
	if id, name := readEntry(s.Home); id != "key-2" || name != "hop" {
		t.Fatalf("agents.json: %q %q", id, name)
	}
	if code, body := a.call("GET", "/local/v1/status", ""); code != 200 || strings.Contains(body, "setup") || strings.Contains(body, "browser") ||
		!strings.Contains(body, `"connected":true`) {
		t.Fatalf("status: %d %s", code, body)
	}
}

func TestAppBrowserSignInAsAnotherAccountGetsNothingOfTheOneBefore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	mayas := filepath.Join(home, "Desktop", "hop-shared")
	f := newFakeServer(t)
	s := appSettings(t)
	calls := filepath.Join(t.TempDir(), "calls")
	s.ClaudeBin = filepath.Join(t.TempDir(), "claude")
	os.WriteFile(s.ClaudeBin, []byte("#!/bin/sh\necho \"$@\" >> "+calls+"\n"), 0o755)
	s.Folder = mayas
	if _, err := SignIn(t.Context(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(mayas, "mayas-diary.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-old","name":"hop-2"}}`), 0o600)
	f.mu.Lock()
	f.removed, f.pollUser = true, "omar"
	f.mu.Unlock()
	s.Folder = "" // as Hop.app starts it
	a := startApp(t, s)
	a.next("state", "setup")

	if code, st := a.setupNow("POST", "/local/v1/setup/browser", `{"server":"`+f.URL+`"}`); code != 200 || st.Browser == nil {
		t.Fatalf("start: %d %+v", code, st)
	}
	var st setupNow
	waitFor(t, "the folder step", func() bool { _, st = a.setupNow("GET", "/local/v1/status", ""); return st.Step == "folder" })
	if st.Username != "omar" || st.HopFolder != mayas || !st.Found || st.Items != 1 || st.Browser != nil { // offered as it is: Maya's diary is in it
		t.Fatalf("status: %+v", st)
	}
	f.mu.Lock()
	ids := slices.Clone(f.deviceIDs)
	f.mu.Unlock()
	if !slices.Equal(ids, []string{"", ""}) {
		t.Fatalf("device ids sent: %q, want a new device for omar", ids)
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Username != "omar" || cfg.Folder != "" || cfg.Agent {
		t.Fatalf("config.json: %+v", cfg)
	}
	// The status is at step 2 as soon as the device is added; the entry goes just after.
	waitFor(t, "the Claude Code entry of before to be taken out", func() bool { id, name := readEntry(s.Home); return id == "" && name == "" })
	if said, _ := os.ReadFile(calls); string(said) != "mcp remove --scope user hop-2\n" {
		t.Fatalf("the Claude Code CLI was asked: %q", said)
	}
}

func TestAppBrowserSignInCanBeStopped(t *testing.T) {
	f := newFakeServer(t)
	f.mu.Lock()
	f.verdict = http.StatusAccepted // nobody answers
	f.mu.Unlock()
	a := startApp(t, appSettings(t))
	a.next("state", "setup")
	start := `{"server":"` + f.URL + `"}`
	if code, st := a.setupNow("POST", "/local/v1/setup/browser", start); code != 200 || st.Browser == nil || st.Browser.State != "waiting" {
		t.Fatalf("start: %d %+v", code, st)
	}
	for _, again := range []string{start, `{"server":"http://192.168.1.20:3931"}`} {
		if code, body := a.call("POST", "/local/v1/setup/browser", again); code != 409 || body != "A sign in is waiting in the browser already. Stop it first." {
			t.Fatalf("a second start %s: %d %q", again, code, body)
		}
	}
	if code, st := a.setupNow("POST", "/local/v1/setup/browser/stop", ""); code != 200 || st.Browser != nil {
		t.Fatalf("stop: %d %+v", code, st)
	}
	polls := f.pollsNow()
	time.Sleep(1500 * time.Millisecond)
	if after := f.pollsNow(); after != polls {
		t.Fatalf("it went on asking after Stop waiting: %d polls, then %d", polls, after)
	}
	if _, st := a.setupNow("GET", "/local/v1/status", ""); st.Browser != nil {
		t.Fatalf("status once stopped: %+v", st)
	}
	// Stopped, it starts again.
	if code, st := a.setupNow("POST", "/local/v1/setup/browser", start); code != 200 || st.Browser == nil || st.Browser.State != "waiting" {
		t.Fatalf("start again: %d %+v", code, st)
	}
	a.call("POST", "/local/v1/setup/browser/stop", "")
}

func TestAppBrowserSignInSaysWhyItFailed(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Too many sign ins from this address.", http.StatusTooManyRequests)
	}))
	defer refusing.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<!doctype html>") }))
	defer page.Close()
	denied, expired, approves := serverB(t, http.StatusForbidden), serverB(t, http.StatusGone), serverB(t, 0)
	s := appSettings(t)
	a := startApp(t, s)
	a.next("state", "setup")
	for _, c := range []struct {
		server, says string
		home         os.FileMode // the client home's mode while it waits; 0 leaves it
	}{
		{denied.URL, "The sign in was denied in the browser.", 0},
		{expired.URL, "Nobody approved this Mac in time. Try again.", 0},
		{gone.URL, "hop cannot reach " + gone.URL + ".", 0},
		{refusing.URL, refusing.URL + " answered: Too many sign ins from this address.", 0},
		{page.URL, page.URL + " did not answer as a hop server.", 0},
		{approves.URL, "This Mac could not keep its sign in.", 0o500},
	} {
		if c.home != 0 {
			os.Chmod(s.Home, c.home)
		}
		if code, body := a.call("POST", "/local/v1/setup/browser", `{"server":"`+c.server+`"}`); code != 200 {
			t.Fatalf("start at %s: %d %s", c.server, code, body)
		}
		st := a.browserEnds(t)
		os.Chmod(s.Home, 0o700)
		if want := (serverChange{State: "failed", Server: c.server, Message: c.says}); st.Browser == nil || *st.Browser != want || st.Step != "" {
			t.Fatalf("ended at %s: %+v", c.server, st.Browser)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Home, "config.json")); err == nil {
		t.Fatal("a failed sign in kept a config.json")
	}
	// A new start forgets the failure; Stop waiting forgets it too.
	if _, st := a.setupNow("POST", "/local/v1/setup/browser/stop", ""); st.Browser != nil {
		t.Fatalf("stop after a failure: %+v", st)
	}
}

// TestAppBrowserSignInIsOnlyForSetup: its routes keep the door's checks, and
// a sign in with a password stops one that waits in the browser.
func TestAppBrowserSignInIsOnlyForSetup(t *testing.T) {
	f := newFakeServer(t)
	b := serverB(t, http.StatusAccepted) // nobody answers there
	a := startApp(t, appSettings(t))
	a.next("state", "setup")
	start := `{"server":"` + b.URL + `"}`
	for _, path := range []string{"/local/v1/setup/browser", "/local/v1/setup/browser/stop"} {
		for what, c := range map[string]struct {
			edit func(*http.Request)
			code int
			says string
		}{
			"no key":         {func(r *http.Request) { r.Header.Del(keyHeader) }, 401, "run hop open to open hop"},
			"another origin": {func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:5191") }, 403, "wrong origin"},
			"no origin":      {func(r *http.Request) { r.Header.Del("Origin") }, 403, "wrong origin"},
		} {
			req, _ := http.NewRequest("POST", a.base+path, strings.NewReader(start))
			req.Header.Set(keyHeader, a.key)
			req.Header.Set("Origin", a.base)
			c.edit(req)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != c.code || strings.TrimSpace(string(body)) != c.says {
				t.Fatalf("%s with %s: %d %s", path, what, resp.StatusCode, body)
			}
		}
	}
	if polls := b.pollsNow(); polls != 0 {
		t.Fatalf("a refused call started a sign in: %d polls", polls)
	}

	// A sign in with a password, while one waits in the browser, stops that one.
	if code, st := a.setupNow("POST", "/local/v1/setup/browser", start); code != 200 || st.Browser == nil || st.Browser.State != "waiting" {
		t.Fatalf("start: %d %+v", code, st)
	}
	if code, st := a.setupNow("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 200 || st.Step != "folder" {
		t.Fatalf("a sign in with a password: %d %+v", code, st)
	}
	polls := b.pollsNow()
	time.Sleep(1500 * time.Millisecond)
	if after := b.pollsNow(); after != polls {
		t.Fatalf("the sign in in the browser went on: %d polls, then %d", polls, after)
	}
	if code, body := a.call("POST", "/local/v1/setup/browser", start); code != 409 || body != "hop is not set up on this Mac yet" {
		t.Fatalf("at the folder step: %d %q", code, body)
	}
	// Stop waiting, clicked just after the browser approved: the status of step 2, which moves the app on.
	if code, st := a.setupNow("POST", "/local/v1/setup/browser/stop", ""); code != 200 || st.Step != "folder" || st.Browser != nil {
		t.Fatalf("stop at the folder step: %d %+v", code, st)
	}
	a.call("POST", "/local/v1/setup/folder", "")
	a.next("state", "running")
	if code, body := a.call("POST", "/local/v1/setup/browser", start); code != 409 || body != "hop is set up on this Mac already." {
		t.Fatalf("once it runs: %d %q", code, body)
	}
	if code, body := a.call("POST", "/local/v1/setup/browser/stop", ""); code != 200 || strings.Contains(body, "browser") {
		t.Fatalf("stop once it runs: %d %s", code, body)
	}
	if after := b.pollsNow(); after != polls {
		t.Fatalf("a start once it runs reached the server: %d polls, then %d", polls, after)
	}
}

// TestHopAppWithNoBrowserOpensNothing: the sign in page is only in the
// status, for the app to link, as with hop run --no-browser.
func TestHopAppWithNoBrowserOpensNothing(t *testing.T) {
	var opened atomic.Int32
	openOnMac = func(string) error { opened.Add(1); return nil }
	defer func() { openOnMac = func(string) error { return nil } }()
	f := newFakeServer(t)
	f.mu.Lock()
	f.verdict = http.StatusAccepted
	f.mu.Unlock()
	s := appSettings(t)
	s.NoBrowser = true
	a := startApp(t, s)
	a.next("state", "setup")
	code, st := a.setupNow("POST", "/local/v1/setup/browser", `{"server":"`+f.URL+`"}`)
	if code != 200 || st.Browser == nil || st.Browser.VerifyURL != f.URL+"/device?code=HOP-7F3KQZ&with=google" {
		t.Fatalf("start: %d %+v", code, st)
	}
	if n := opened.Load(); n != 0 {
		t.Fatalf("hop app --no-browser opened %d things on this Mac", n)
	}
	a.call("POST", "/local/v1/setup/browser/stop", "")
}

// TestAppBrowserSignInThatStillStartsCanBeStopped: Stop waiting, or a sign in
// with a password, while the server has not answered the start of a sign in
// in the browser yet: that sign in opens no page and asks nothing more.
func TestAppBrowserSignInThatStillStartsCanBeStopped(t *testing.T) {
	var mu sync.Mutex
	var opened []string
	openOnMac = func(u string) error { mu.Lock(); opened = append(opened, u); mu.Unlock(); return nil }
	defer func() { openOnMac = func(string) error { return nil } }()
	f := newFakeServer(t)
	s := appSettings(t)
	a := startApp(t, s)
	a.next("state", "setup")
	for _, how := range []string{"Stop waiting", "a sign in with a password"} {
		b := serverB(t, 0) // it would approve at once, as omar
		hold := make(chan struct{})
		b.mu.Lock()
		b.holdRoute, b.hold, b.pollUser = "POST /api/v1/device/start", hold, "omar"
		b.mu.Unlock()
		t.Cleanup(func() { // a test that failed lets the held call go, so the server can close
			select {
			case hold <- struct{}{}:
			default:
			}
		})
		started := make(chan int, 1)
		go func() {
			req, _ := http.NewRequest("POST", a.base+"/local/v1/setup/browser", strings.NewReader(`{"server":"`+b.URL+`"}`))
			req.Header.Set(keyHeader, a.key)
			req.Header.Set("Origin", a.base)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				started <- 0
				return
			}
			resp.Body.Close()
			started <- resp.StatusCode
		}()
		<-hold // the server has the start, and has not answered it
		if how == "Stop waiting" {
			if code, st := a.setupNow("POST", "/local/v1/setup/browser/stop", ""); code != 200 || st.Browser != nil {
				t.Fatalf("%s while it starts: %d %+v", how, code, st)
			}
		} else if code, st := a.setupNow("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 200 || st.Step != "folder" {
			t.Fatalf("%s while it starts: %d %+v", how, code, st)
		}
		hold <- struct{}{}
		if code := <-started; code != 200 {
			t.Fatalf("%s: the start answered %d", how, code)
		}
		time.Sleep(1500 * time.Millisecond)
		mu.Lock()
		seen := slices.Clone(opened)
		mu.Unlock()
		if polls := b.pollsNow(); polls != 0 || len(seen) != 0 {
			t.Fatalf("after %s the sign in went on: %d polls, opened %v", how, polls, seen)
		}
		if _, st := a.setupNow("GET", "/local/v1/status", ""); st.Browser != nil {
			t.Fatalf("status after %s: %+v", how, st)
		}
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Username != "maya" || cfg.Server != f.URL {
		t.Fatalf("config.json: %+v", cfg)
	}
}

// TestABrowserSignInAnsweredAfterAPasswordSignInChangesNothing: the owner
// approved this Mac in the browser just as a sign in with a password ended.
// The one that came first stays: no device is added for the other account,
// and config.json is not written.
func TestABrowserSignInAnsweredAfterAPasswordSignInChangesNothing(t *testing.T) {
	dt := newDoorTest(t)
	b := serverB(t, 0)
	b.mu.Lock()
	b.pollUser = "omar"
	b.mu.Unlock()
	start, err := startSignIn(t.Context(), b.URL)
	if err != nil {
		t.Fatal(err)
	}
	wait, stop := context.WithCancel(context.Background())
	dt.d.mu.Lock()
	dt.d.state = "folder" // maya signed in with her password, while omar's answer was on its way
	dt.d.browser, dt.d.stopBrowser = serverChange{State: "waiting", Server: b.URL}, stop
	dt.d.mu.Unlock()
	dt.d.followBrowser(wait, stop, b.URL, start)
	b.mu.Lock()
	ids := slices.Clone(b.deviceIDs)
	b.mu.Unlock()
	if len(ids) != 0 || b.pollsNow() != 2 {
		t.Fatalf("device ids sent %q after %d polls, want none after the answer", ids, b.pollsNow())
	}
	if _, err := os.Stat(filepath.Join(dt.d.Settings.Home, "config.json")); err == nil {
		t.Fatal("config.json was written for the other account")
	}
	if dt.d.stateNow() != "folder" || dt.d.browser != (serverChange{}) {
		t.Fatalf("state %q, browser %+v", dt.d.stateNow(), dt.d.browser)
	}
}
