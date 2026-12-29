package client

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// appTest is one hop app, its events, and calls to its door as the app's pages make them.
type appTest struct {
	t      *testing.T
	stdin  *io.PipeWriter
	ended  chan struct{}
	err    error
	mu     sync.Mutex
	events []map[string]any
	seen   int // events before it are matched already
	base   string
	key    string
}

func startApp(t *testing.T, s Settings) *appTest {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	a := &appTest{t: t, stdin: inW, ended: make(chan struct{})}
	go func() {
		a.err = App(context.Background(), s, inR, outW)
		outW.Close()
		close(a.ended)
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				t.Errorf("stdout holds a line that is not an event: %q", sc.Text())
			}
			a.mu.Lock()
			a.events = append(a.events, m)
			a.mu.Unlock()
		}
	}()
	t.Cleanup(func() { a.quit() })
	open := a.next("door", "")["url"].(string)
	u, _ := url.Parse(open)
	a.base = "http://" + u.Host
	resp, err := http.Get(open)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m := keyIn.FindStringSubmatch(string(page))
	if m == nil {
		t.Fatalf("the door's address: %d %s", resp.StatusCode, page)
	}
	a.key = m[1]
	return a
}

// next waits for the next event of a kind; for "state", of that state.
func (a *appTest) next(kind, state string) map[string]any {
	a.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		for i := a.seen; i < len(a.events); i++ {
			e := a.events[i]
			if e["event"] == kind && (state == "" || e["state"] == state) {
				a.seen = i + 1
				a.mu.Unlock()
				return e
			}
		}
		a.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.t.Fatalf("no %s %s event after %d: %v", kind, state, a.seen, a.events)
	return nil
}

// quit closes stdin, as when the shell quits, and waits for hop app to end.
func (a *appTest) quit() error {
	a.stdin.Close()
	select {
	case <-a.ended:
	case <-time.After(15 * time.Second):
		a.t.Error("hop app did not end when its stdin did")
	}
	return a.err
}

func (a *appTest) call(method, path, body string) (int, string) {
	a.t.Helper()
	req, _ := http.NewRequest(method, a.base+path, strings.NewReader(body))
	req.Header.Set(keyHeader, a.key)
	if method != "GET" {
		req.Header.Set("Origin", a.base)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(data))
}

func appSettings(t *testing.T) Settings {
	root := t.TempDir()
	return Settings{Home: filepath.Join(root, "home"), Folder: filepath.Join(root, "hop"), Door: "127.0.0.1:0",
		App: filepath.Join(root, "app"), ClaudeBin: filepath.Join(root, "no-claude")}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestAppSignsInThroughTheDoor(t *testing.T) {
	logs := &lockedBuffer{}
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f := newFakeServer(t)
	s := appSettings(t)
	a := startApp(t, s)
	a.next("state", "setup")

	code, body := a.call("GET", "/local/v1/status", "")
	var st map[string]any
	json.Unmarshal([]byte(body), &st)
	if code != 200 || st["app"] != true || st["setup"] != true || st["server"] != "https://hop.ashpect.me" || st["message"] != "" ||
		st["hop_folder"] != nil || st["step"] != nil {
		t.Fatalf("status in setup: %d %s", code, body)
	}
	for _, c := range [][2]string{{"GET", "/api/v1/requests"}, {"POST", "/local/v1/open-folder"}, {"GET", "/local/v1/server/change"},
		{"POST", "/local/v1/setup/folder"}, {"POST", "/local/v1/setup/folder/choose"}, {"POST", "/local/v1/signout"}, {"POST", "/local/v1/welcome/done"}} {
		if code, body := a.call(c[0], c[1], ""); code != 409 || body != "hop is not set up on this Mac yet" {
			t.Fatalf("%s in setup: %d %s", c[1], code, body)
		}
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<!doctype html><title>a blog</title>")
	}))
	defer page.Close()
	for _, c := range []struct {
		body string
		code int
		says string
	}{
		{`{"server":"ftp://example.com","username":"maya","password":"maya-password-1"}`, 400, errAddress.Error()},
		{`{"server":"` + f.URL + `","username":"maya","password":"wrong-password-9"}`, 401, "Invalid password"},
		{`{"server":"` + f.URL + `","username":"nobody","password":"maya-password-1"}`, 404, "User not found"},
		{`{"server":"` + gone.URL + `","username":"maya","password":"maya-password-1"}`, 502, "hop cannot reach " + gone.URL + "."},
		{`{"server":"` + page.URL + `","username":"maya","password":"maya-password-1"}`, 502, page.URL + " did not answer as a hop server."},
	} {
		if code, body := a.call("POST", "/local/v1/setup", c.body); code != c.code || body != c.says {
			t.Fatalf("setup %s: %d %q", c.body, code, body)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Home, "config.json")); err == nil {
		t.Fatal("a refused sign in kept a config.json")
	}

	// Signing in adds the device and makes no folder: the next step does.
	code, body = a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`/","username":"maya","password":"maya-password-1"}`)
	st = nil
	json.Unmarshal([]byte(body), &st)
	if code != 200 || st["step"] != "folder" || st["setup"] != true || st["username"] != "maya" || st["server"] != f.URL ||
		st["hop_folder"] != s.Folder || st["found"] != false || st["items"] != 0.0 || st["message"] != "" {
		t.Fatalf("setup: %d %s", code, body)
	}
	if _, err := os.Stat(s.Folder); err == nil {
		t.Fatal("the sign in made the hop folder")
	}
	if cfg, err := LoadConfig(s.Home); err != nil || cfg.Token != deviceToken || cfg.Folder != "" || cfg.Welcome {
		t.Fatalf("config.json once signed in: %+v %v", cfg, err)
	}
	if code, body := a.call("GET", "/api/v1/requests", ""); code != 409 || body != "hop is not set up on this Mac yet" {
		t.Fatalf("a call before the folder: %d %s", code, body)
	}
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 409 || body != "hop is set up on this Mac already." {
		t.Fatalf("a second sign in: %d %s", code, body)
	}
	code, body = a.call("POST", "/local/v1/setup/folder", "")
	if code != 200 || !strings.Contains(body, `"hop_folder":"`+s.Folder+`"`) || !strings.Contains(body, `"welcome":true`) || !strings.Contains(body, `"app":true`) {
		t.Fatalf("setup/folder: %d %s", code, body)
	}
	a.next("state", "running")
	cfg, err := LoadConfig(s.Home)
	if err != nil || cfg.Server != f.URL || cfg.Token != deviceToken || cfg.Folder != s.Folder || !cfg.Welcome {
		t.Fatalf("config.json: %+v %v", cfg, err)
	}
	for _, p := range []string{"/local/v1/setup/folder", "/local/v1/setup/folder/choose"} {
		if code, body := a.call("POST", p, `{"folder":"`+t.TempDir()+`"}`); code != 409 || body != "hop has its folder already." {
			t.Fatalf("%s once running: %d %s", p, code, body)
		}
	}
	if code, body := a.call("POST", "/local/v1/welcome/done", ""); code != 200 || strings.Contains(body, "welcome") {
		t.Fatalf("welcome/done: %d %s", code, body)
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Welcome || cfg.Token != deviceToken {
		t.Fatalf("config.json after welcome/done: %+v", cfg)
	}
	os.WriteFile(filepath.Join(s.Folder, "client-notes.md"), []byte("Client A\n"), 0o644)
	waitFor(t, "the file to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"client-notes.md"}) })
	if code, _ := a.call("GET", "/api/v1/requests", ""); code != 200 {
		t.Fatalf("the app's calls once running: %d", code)
	}

	// What waits on the owner: requests and people who ask to connect.
	f.mu.Lock()
	f.waitingN, f.asksN = 2, 1
	f.mu.Unlock()
	if n := a.next("waiting", "")["count"]; n != 3.0 {
		t.Fatalf("waiting %v", n)
	}
	f.mu.Lock()
	f.waitingN, f.asksN = 0, 0
	f.mu.Unlock()
	if n := a.next("waiting", "")["count"]; n != 0.0 {
		t.Fatalf("waiting %v", n)
	}

	if err := a.quit(); err != nil {
		t.Fatalf("hop app ended with %v", err)
	}
	if _, err := http.Get(a.base + "/"); err == nil {
		t.Fatal("the door outlived hop app")
	}
	// The password is in no log, no event and no file of the client.
	a.mu.Lock()
	events, _ := json.Marshal(a.events)
	a.mu.Unlock()
	where := map[string]string{"the log": logs.String(), "the events": string(events)}
	filepath.Walk(s.Home, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			b, _ := os.ReadFile(p)
			where[p] = string(b)
		}
		return nil
	})
	for at, text := range where {
		if strings.Contains(text, "password-1") || strings.Contains(text, "password-9") {
			t.Fatalf("a password is in %s", at)
		}
	}
	if !strings.Contains(logs.String(), "this Mac is set up") {
		t.Fatal("the log is not the one of this run")
	}
}

func TestAppMakesAnAccount(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	s.Folder = ""
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	os.MkdirAll(filepath.Join(home, "Desktop", "hop"), 0o755)
	os.WriteFile(filepath.Join(home, "Desktop", "hop", "taxes.pdf"), []byte("mine"), 0o644)
	os.MkdirAll(filepath.Join(home, "Desktop", "hop-shared"), 0o755)
	os.WriteFile(filepath.Join(home, "Desktop", "hop-shared", ".DS_Store"), nil, 0o644)
	want := filepath.Join(home, "Desktop", "hop-shared")
	a := startApp(t, s)
	a.next("state", "setup")
	account := `{"server":"` + f.URL + `","new":true,"username":"%s","name":"Nina Shah","email":"nina@example.com","password":"nina-password-1"}`
	if code, body := a.call("POST", "/local/v1/setup", strings.Replace(account, "%s", "maya", 1)); code != 409 || body != "This username is already taken" {
		t.Fatalf("a taken name: %d %q", code, body)
	}
	if code, body := a.call("POST", "/local/v1/setup", strings.Replace(account, "%s", "nina", 1)); code != 200 || !strings.Contains(body, `"hop_folder":"`+want+`"`) ||
		!strings.Contains(body, `"found":true`) || !strings.Contains(body, `"items":0`) {
		t.Fatalf("a new account: %d %s", code, body)
	}
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 200 || !strings.Contains(body, `"hop_folder":"`+want+`"`) {
		t.Fatalf("its hop folder: %d %s", code, body)
	}
	a.next("state", "running")
	f.mu.Lock()
	logins := slices.Clone(f.logins)
	f.mu.Unlock()
	if len(logins) != 3 || !strings.Contains(logins[1], `"email":"nina@example.com"`) || !strings.Contains(logins[2], `"username":"nina"`) {
		t.Fatalf("register and login: %v", logins)
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Folder != want {
		t.Fatalf("hop folder %q", cfg.Folder)
	}
	if entries, _ := os.ReadDir(filepath.Join(home, "Desktop", "hop")); len(entries) != 1 {
		t.Fatal("the folder that held things was touched")
	}
}

func TestAppWaitsForTheHopThatRuns(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ran := make(chan error, 1)
	ready := make(chan string, 1)
	go func() { ran <- Run(ctx, s, func(a string) { ready <- a }) }()
	<-ready
	a := startApp(t, s)
	a.next("state", "busy")
	if code, body := a.call("GET", "/local/v1/status", ""); code != 200 || body != `{"app":true,"busy":true}` {
		t.Fatalf("status while busy: %d %s", code, body)
	}
	if code, body := a.call("GET", "/api/v1/requests", ""); code != 409 || body != "hop is already running on this Mac" {
		t.Fatalf("a call while busy: %d %s", code, body)
	}
	if err := Run(context.Background(), s, nil); err == nil || err.Error() != "hop is already running on this Mac. Quit it there first." {
		t.Fatalf("a second hop run: %v", err)
	}
	cancel()
	<-ran
	a.next("state", "running")
	if code, body := a.call("GET", "/local/v1/status", ""); code != 200 || !strings.Contains(body, `"app":true`) || !strings.Contains(body, `"username":"maya"`) {
		t.Fatalf("status once running: %d %s", code, body)
	}
	if err := Run(context.Background(), s, nil); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("hop run while hop app runs: %v", err)
	}
}

func TestAppSaysTheNewestHop(t *testing.T) {
	var mu sync.Mutex
	tag := ""
	set := func(v string) {
		mu.Lock()
		tag = v
		mu.Unlock()
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		v := tag
		mu.Unlock()
		if v == "" {
			http.Error(w, "no", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/ashpect/hop/releases/tag/"+v, http.StatusFound)
	}))
	defer gh.Close()
	s := appSettings(t)
	s.Update = gh.URL + "/ashpect/hop/releases/latest"
	a := startApp(t, s)
	a.next("state", "setup")
	status := func() string {
		_, body := a.call("GET", "/local/v1/status", "")
		return body
	}
	time.Sleep(4 * releaseEvery)
	if body := status(); strings.Contains(body, `"latest"`) {
		t.Fatalf("latest while GitHub fails: %s", body)
	}
	set("v1.0.210")
	waitFor(t, "the newest Hop", func() bool { return strings.Contains(status(), `"latest":"1.0.210"`) })
	set("")
	time.Sleep(4 * releaseEvery)
	if body := status(); !strings.Contains(body, `"latest":"1.0.210"`) {
		t.Fatalf("a failure lost the newest Hop: %s", body)
	}
	set("v1.0.211")
	waitFor(t, "a newer Hop", func() bool { return strings.Contains(status(), `"latest":"1.0.211"`) })
}

// Between two turns, the app reading its status is what finds a newer Hop.
func TestApp_LooksForANewHopWhenItsStatusIsRead(t *testing.T) {
	every, again := releaseEvery, releaseAgain
	t.Cleanup(func() { releaseEvery, releaseAgain = every, again }) // after the app has ended
	releaseEvery, releaseAgain = time.Hour, 50*time.Millisecond
	var asked atomic.Int32
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, fmt.Sprintf("/ashpect/hop/releases/tag/v1.0.%d", asked.Add(1)), http.StatusFound)
	}))
	t.Cleanup(gh.Close)
	s := appSettings(t)
	s.Update = gh.URL + "/ashpect/hop/releases/latest"
	a := startApp(t, s)
	a.next("state", "setup")
	waitFor(t, "the first look", func() bool { return asked.Load() == 1 })
	time.Sleep(4 * releaseAgain)
	if n := asked.Load(); n != 1 {
		t.Fatalf("asked %d times with nobody looking", n)
	}
	waitFor(t, "a newer Hop", func() bool {
		_, body := a.call("GET", "/local/v1/status", "")
		return strings.Contains(body, `"latest":"1.0.2"`)
	})
}

func TestAppWaitsForAnOlderHopRun(t *testing.T) {
	var gone sync.Mutex
	older := true
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gone.Lock()
		defer gone.Unlock()
		switch {
		case !older:
			http.NotFound(w, r)
		case r.URL.String() == "/open?k=6b1f": // its secret opens it: it is this home's
			io.WriteString(w, "hop")
		default:
			http.Error(w, "run hop open to open hop", http.StatusUnauthorized)
		}
	}))
	defer old.Close()
	defer func(was string) { olderDoor = was }(olderDoor)
	olderDoor = strings.TrimPrefix(old.URL, "http://")
	s := appSettings(t)
	os.MkdirAll(s.Home, 0o700)
	os.WriteFile(filepath.Join(s.Home, "door-secret"), []byte("6b1f\n"), 0o600)
	a := startApp(t, s)
	a.next("state", "busy")
	gone.Lock()
	older = false
	gone.Unlock()
	a.next("state", "setup")
	a.quit()

	// A door-secret left by a killed hop run, and another home's hop on that port: nothing to wait for.
	gone.Lock()
	older = true
	gone.Unlock()
	os.WriteFile(filepath.Join(s.Home, "door-secret"), []byte("left-behind\n"), 0o600)
	startApp(t, s).next("state", "setup")
}

// Maya signs out, Nina uses this Mac for a while, Maya comes back: she has her
// device again, with its linked folder, and Nina saw nothing of it.
func TestAppGivesTheFirstAccountItsDeviceBack(t *testing.T) {
	f := newFakeServer(t)
	f.accounts["nina"] = "nina-password-1"
	mayas := f.id
	s := appSettings(t)
	a := startApp(t, s)
	a.next("state", "setup")
	in := func(who string) {
		t.Helper()
		if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"`+who+`","password":"`+who+`-password-1"}`); code != 200 {
			t.Fatalf("%s: %d %s", who, code, body)
		}
		if _, body := a.call("GET", "/local/v1/status", ""); strings.Contains(body, `"step":"folder"`) {
			a.call("POST", "/local/v1/setup/folder", "")
		}
		a.next("state", "running")
	}
	out := func() {
		t.Helper()
		if code, body := a.call("POST", "/local/v1/signout", ""); code != 200 {
			t.Fatalf("sign out: %d %s", code, body)
		}
		a.next("state", "setup")
	}
	in("maya")
	project, _ := filepath.EvalSymlinks(t.TempDir())
	a.call("POST", "/local/v1/links", `{"folder":"`+project+`"}`)
	out()
	f.set(func() { f.id = "nina-device" })
	in("nina")
	if _, body := a.call("GET", "/local/v1/status", ""); strings.Contains(body, project) {
		t.Errorf("nina sees something of maya's: %s", body)
	}
	out()
	f.set(func() { f.id = mayas })
	in("maya")
	f.mu.Lock()
	ids := slices.Clone(f.deviceIDs)
	f.mu.Unlock()
	cfg, _ := LoadConfig(s.Home)
	if !slices.Equal(ids, []string{"", "", mayas}) || len(cfg.Links) != 1 || cfg.Links[0].Folder != project {
		t.Errorf("the device ids sent %q, links %v", ids, cfg.Links)
	}
	if len(cfg.Others) != 1 || cfg.Others[0].Username != "nina" || cfg.Others[0].Token != "" {
		t.Errorf("kept of others: %+v", cfg.Others)
	}
}

// TestAppGivesAnotherAccountNothingOfTheOneBefore: the folder of before holds
// that account's files, and its Claude Code entry was that owner's click.
func TestAppGivesAnotherAccountNothingOfTheOneBefore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	mayas := filepath.Join(home, "Desktop", "hop-shared")
	f := newFakeServer(t)
	s := appSettings(t)
	calls := filepath.Join(t.TempDir(), "calls")
	s.ClaudeBin = filepath.Join(t.TempDir(), "claude")
	os.WriteFile(s.ClaudeBin, []byte("#!/bin/sh\necho \"$@\" >> "+calls+"\n"), 0o755)
	s.Folder = mayas
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(mayas, "mayas-diary.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-old","name":"hop-2"}}`), 0o600)
	f.mu.Lock()
	f.removed = true
	f.accounts["nina"] = "nina-password-1"
	f.mu.Unlock()
	s.Folder = "" // as Hop.app starts it
	a := startApp(t, s)
	a.next("state", "setup")
	if _, body := a.call("GET", "/local/v1/status", ""); !strings.Contains(body, `"username":"maya"`) || strings.Contains(body, "hop_folder") {
		t.Fatalf("status: %s", body)
	}
	// hop-shared is offered as it is, with Maya's diary in it; Nina picks a folder of her own.
	if code, st := a.setupNow("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"nina","password":"nina-password-1"}`); code != 200 ||
		st.HopFolder != mayas || !st.Found || st.Items != 1 || st.Step != "folder" {
		t.Fatalf("nina signs in: %d %+v", code, st)
	}
	ninas := filepath.Join(home, "ninas")
	os.Mkdir(ninas, 0o755)
	if code, st := a.setupNow("POST", "/local/v1/setup/folder/choose", `{"folder":"`+ninas+`"}`); code != 200 || st.HopFolder != ninas || !st.Found || st.Items != 0 {
		t.Fatalf("nina picks a folder: %d %+v", code, st)
	}
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 200 || !strings.Contains(body, `"hop_folder":"`+ninas+`"`) ||
		!strings.Contains(body, `"connected":false`) {
		t.Fatalf("nina's hop folder: %d %s", code, body)
	}
	a.next("state", "running")
	if got := keys(f.lastSync()); len(got) != 0 {
		t.Fatalf("nina's device registered %v", got)
	}
	f.mu.Lock()
	made := len(f.keys)
	f.mu.Unlock()
	if id, name := readEntry(s.Home); made != 0 || id != "" || name != "" {
		t.Fatalf("Claude Code is connected for nina: keys %d, entry %q %q", made, id, name)
	}
	if said, _ := os.ReadFile(calls); string(said) != "mcp remove --scope user hop-2\n" {
		t.Fatalf("the Claude Code CLI was asked: %q", said)
	}
	// maya's device is kept for her, and not the credential the server ended
	if cfg, _ := LoadConfig(s.Home); len(cfg.Others) != 1 || cfg.Others[0].Username != "maya" || cfg.Others[0].DeviceID == "" || cfg.Others[0].Token != "" {
		t.Fatalf("kept of others: %+v", cfg.Others)
	}
}

// TestAppSaysWhenMacOSKeepsItOut: a refused Desktop is not a folder that
// holds things, and the sign in never looks at it.
func TestAppSaysWhenMacOSKeepsItOut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	desk := filepath.Join(home, "Desktop")
	os.Mkdir(desk, 0o500) // it can be looked at, and nothing can be made there
	defer os.Chmod(desk, 0o700)
	f := newFakeServer(t)
	s := appSettings(t)
	s.Folder = ""
	a := startApp(t, s)
	a.next("state", "setup")
	os.Chmod(desk, 0)
	if _, body := a.call("GET", "/local/v1/status", ""); strings.Contains(body, "macOS") {
		t.Fatalf("status in setup looked at the Desktop: %s", body)
	}
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 200 ||
		!strings.Contains(body, "macOS does not let hop use your Desktop") {
		t.Fatalf("the sign in with the Desktop shut: %d %s", code, body)
	}
	os.Chmod(desk, 0o500)
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 409 || body != keptOut(filepath.Join(desk, "hop-shared")).Error() {
		t.Fatalf("a Desktop where nothing can be made: %d %s", code, body)
	}
	if cfg, err := LoadConfig(s.Home); err != nil || cfg.Folder != "" {
		t.Fatalf("a folder was kept: %+v %v", cfg, err)
	}
}

// TestAppIsNeverBusyForASlowServer: only another hop makes it busy.
func TestAppIsNeverBusyForASlowServer(t *testing.T) {
	hang := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-hang }))
	defer slow.Close()
	defer close(hang)
	s := appSettings(t)
	os.MkdirAll(s.Folder, 0o755)
	SaveConfig(s.Home, Config{Server: slow.URL, Token: deviceToken, Folder: s.Folder, Username: "maya"})
	a := startApp(t, s)
	if _, body := a.call("GET", "/local/v1/status", ""); !strings.Contains(body, `"username":"maya"`) {
		t.Fatalf("status while the server hangs: %s", body)
	}
}

func TestAppSignsInAgainOnceTheDeviceIsRemoved(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	claude := filepath.Join(t.TempDir(), "claude") // a stand-in that does nothing
	os.WriteFile(claude, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	s.ClaudeBin = claude
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(s.Folder, "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-old","name":"hop"}}`), 0o600)
	a := startApp(t, s)
	a.next("state", "running")
	f.mu.Lock()
	f.waitingN = 1
	f.mu.Unlock()
	a.next("waiting", "")
	f.mu.Lock()
	f.removed = true
	f.mu.Unlock()
	if n := a.next("waiting", "")["count"]; n != 0.0 {
		t.Fatalf("waiting once removed: %v", n)
	}
	a.next("state", "setup")
	code, body := a.call("GET", "/local/v1/status", "")
	if code != 200 || !strings.Contains(body, `"server":"`+f.URL+`"`) || !strings.Contains(body, `"message":"`+removedWords+`"`) {
		t.Fatalf("status once removed: %d %s", code, body)
	}
	// The kept folder holds a.txt: signing in again takes it all the same,
	// also when the name is typed in another case, with no folder step.
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"Maya","password":"maya-password-1"}`); code != 200 ||
		!strings.Contains(body, `"hop_folder":"`+s.Folder+`"`) || strings.Contains(body, "step") || strings.Contains(body, "welcome") {
		t.Fatalf("signing in again: %d %s", code, body)
	}
	a.next("state", "running")
	f.mu.Lock()
	ids := slices.Clone(f.deviceIDs)
	f.mu.Unlock()
	if !slices.Equal(ids, []string{"", f.id}) {
		t.Fatalf("the device ids sent: %q", ids)
	}
	f.mu.Lock()
	revoked, made := slices.Clone(f.revoked), len(f.keys)
	f.mu.Unlock()
	if !slices.Contains(revoked, "key-old") || made != 1 {
		t.Fatalf("Claude Code is not connected again: revoked %v, keys made %d", revoked, made)
	}
	if id, name := readEntry(s.Home); id != "key-1" || name != "hop" {
		t.Fatalf("agents.json: %q %q", id, name)
	}
	// On the next start, a removed device asks to sign in again at once.
	a.quit()
	f.mu.Lock()
	f.removed = true
	f.mu.Unlock()
	b := startApp(t, s)
	b.next("state", "setup")
}

func TestAppRunsWhenTheServerCannotBeReached(t *testing.T) {
	s := appSettings(t)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	os.MkdirAll(s.Folder, 0o755)
	SaveConfig(s.Home, Config{Server: gone.URL, Token: deviceToken, Folder: s.Folder})
	a := startApp(t, s)
	a.next("state", "running")
}

func TestLoginPath(t *testing.T) {
	shell := filepath.Join(t.TempDir(), "zsh")
	// a chatty profile, then the command hop gives it
	os.WriteFile(shell, []byte("#!/bin/sh\necho 'Welcome back __HOP'\nPATH=/opt/tools/bin:/usr/bin:/bin\neval \"$2\"\necho bye\n"), 0o755)
	if got := LoginPath(shell, "/usr/bin:/bin"); got != "/opt/tools/bin:/usr/bin:/bin" {
		t.Fatalf("from the login shell: %q", got)
	}
	t.Setenv("HOME", "/Users/maya")
	want := "/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin:/Users/maya/.local/bin"
	if got := LoginPath("", "/usr/bin:/bin"); got != want {
		t.Fatalf("with no shell: %q", got)
	}
	if got := LoginPath(filepath.Join(t.TempDir(), "no-shell"), "/usr/bin:/bin:/usr/local/bin"); got != "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin:/Users/maya/.local/bin" {
		t.Fatalf("a shell that fails: %q", got)
	}
}

// TestAppSignsOutAndBackIn: the device stays on the server, and this Mac
// keeps all but its credential, so the same account gets it all back.
func TestAppSignsOutAndBackIn(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	calls := filepath.Join(t.TempDir(), "calls")
	s.ClaudeBin = filepath.Join(t.TempDir(), "claude")
	os.WriteFile(s.ClaudeBin, []byte("#!/bin/sh\necho \"$@\" >> "+calls+"\n"), 0o755)
	a := startApp(t, s)
	a.next("state", "setup")
	signIn := `{"server":"` + f.URL + `","username":"maya","password":"maya-password-1"}`
	a.call("POST", "/local/v1/setup", signIn)
	a.call("POST", "/local/v1/setup/folder", "")
	a.next("state", "running")
	a.call("POST", "/local/v1/welcome/done", "")
	os.WriteFile(filepath.Join(s.Folder, "a.txt"), []byte("a"), 0o644)
	waitFor(t, "a.txt to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"a.txt"}) })
	if code, body := a.call("POST", "/local/v1/agents/connect", `{"id":"claude-code"}`); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	// A linked folder is registered at once, and kept over the sign out.
	project, _ := filepath.EvalSymlinks(t.TempDir())
	if code, body := a.call("POST", "/local/v1/links", `{"folder":"`+project+`"}`); code != 200 || body != `{"name":"`+filepath.Base(project)+`","status":"linked"}` {
		t.Fatalf("link: %d %s", code, body)
	}
	linked, _ := LoadConfig(s.Home)
	if len(linked.Links) != 1 || linked.Links[0].Folder != project {
		t.Fatalf("config.json keeps %+v", linked.Links)
	}
	key := linked.Links[0].Key
	if got := keys(f.lastSync()); !slices.Equal(got, []string{"a.txt", key}) {
		t.Fatalf("registered %v", got)
	}

	if code, body := a.call("POST", "/local/v1/signout", ""); code != 200 || body != `{"status":"signed out"}` {
		t.Fatalf("sign out: %d %s", code, body)
	}
	a.next("state", "setup")
	if code, body := a.call("GET", "/local/v1/status", ""); code != 200 || !strings.Contains(body, `"setup":true`) ||
		!strings.Contains(body, `"message":""`) || !strings.Contains(body, `"username":"maya"`) || strings.Contains(body, "step") {
		t.Fatalf("status once signed out: %d %s", code, body)
	}
	if code, body := a.call("GET", "/api/v1/requests", ""); code != 409 {
		t.Fatalf("a call once signed out: %d %s", code, body)
	}
	cfg, err := LoadConfig(s.Home)
	if err != ErrNotSetUp || cfg.Token != "" || !cfg.Agent || cfg.Folder != s.Folder || cfg.DeviceID != f.id || cfg.Server != f.URL || cfg.Username != "maya" {
		t.Fatalf("config.json once signed out: %+v %v", cfg, err)
	}
	if id, name := readEntry(s.Home); id != "" || name != "" {
		t.Fatalf("agents.json once signed out: %q %q", id, name)
	}
	if said, _ := os.ReadFile(calls); !strings.HasSuffix(string(said), "mcp remove --scope user hop\n") {
		t.Fatalf("the Claude Code CLI was asked: %q", said)
	}
	f.mu.Lock()
	signouts, revoked := f.signouts, len(f.revoked)
	f.mu.Unlock()
	if signouts != 1 || revoked != 0 {
		t.Fatalf("the server was told %d times; keys revoked by hand %d", signouts, revoked)
	}
	if _, err := os.Stat(filepath.Join(s.Folder, "a.txt")); err != nil {
		t.Fatal("the hop folder was touched")
	}

	// The same account: its device, its folder and Claude Code, with no folder step.
	code, body := a.call("POST", "/local/v1/setup", signIn)
	if code != 200 || !strings.Contains(body, `"hop_folder":"`+s.Folder+`"`) || !strings.Contains(body, `"connected":true`) ||
		strings.Contains(body, "step") || strings.Contains(body, "welcome") {
		t.Fatalf("signing in again: %d %s", code, body)
	}
	a.next("state", "running")
	f.mu.Lock()
	ids, made := slices.Clone(f.deviceIDs), len(f.keys)
	f.mu.Unlock()
	if !slices.Equal(ids, []string{"", f.id}) || made != 2 {
		t.Fatalf("device ids sent %q, keys made %d", ids, made)
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Token != deviceToken || cfg.Agent || cfg.Folder != s.Folder || !slices.Equal(cfg.Links, []Link{{Folder: project, Key: key}}) {
		t.Fatalf("config.json signed in again: %+v", cfg)
	}
	waitFor(t, "the linked folder in the status, with its id", func() bool { // "" until the first look registers it
		_, body := a.call("GET", "/local/v1/status", "")
		return strings.Contains(body, `"links":[{"folder":"`+project+`","name":"`+filepath.Base(project)+`","resource_id":"id-`+key+`"}]`) // the same key: the same resource and grants
	})
	if id, name := readEntry(s.Home); id != "key-2" || name != "hop" {
		t.Fatalf("agents.json signed in again: %q %q", id, name)
	}
}

// TestAppSignOutCanFail: nothing changes, and the owner is told why.
func TestAppSignOutCanFail(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	a := startApp(t, s)
	a.next("state", "running")
	for _, c := range []struct {
		status int
		says   string
	}{
		{404, "This hop server is older than this app and cannot sign a Mac out. Update the server first."},
		{500, f.URL + " could not sign this Mac out. You are still signed in."},
		{-1, "hop cannot reach " + f.URL + ". You are still signed in."},
	} {
		f.mu.Lock()
		f.signoutStatus = c.status
		f.mu.Unlock()
		if c.status == -1 {
			f.Close()
		}
		if code, body := a.call("POST", "/local/v1/signout", ""); code != 502 || body != c.says {
			t.Fatalf("sign out with %d: %d %q", c.status, code, body)
		}
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Token != deviceToken {
		t.Fatalf("config.json: %+v", cfg)
	}
	if _, body := a.call("GET", "/local/v1/status", ""); strings.Contains(body, "setup") {
		t.Fatalf("status: %s", body)
	}
}

// TestAppStartsAtTheFolderStep: signed in with no hop folder, hop app asks
// for it, and touches the Desktop only then.
func TestAppStartsAtTheFolderStep(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	want, _ := Settings{}.folder("") // on the Desktop of a Mac
	f := newFakeServer(t)
	s := appSettings(t)
	s.Folder = ""
	SaveConfig(s.Home, Config{Server: f.URL, Token: deviceToken, Username: "maya", DeviceID: f.id})
	a := startApp(t, s)
	a.next("state", "setup")
	if _, body := a.call("GET", "/local/v1/status", ""); !strings.Contains(body, `"step":"folder"`) || !strings.Contains(body, `"hop_folder":"`+want+`"`) ||
		!strings.Contains(body, `"username":"maya"`) {
		t.Fatalf("status: %s", body)
	}
	if _, err := os.Stat(want); err == nil {
		t.Fatal("the hop folder was made before the owner chose it")
	}
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 200 || !strings.Contains(body, `"welcome":true`) {
		t.Fatalf("setup/folder: %d %s", code, body)
	}
	a.next("state", "running")
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("the hop folder: %v", err)
	}
}

// atFolderStep starts hop app signed in as maya with no hop folder, on a Mac
// whose HOME is the test's: the folder step, as Hop.app starts it.
func atFolderStep(t *testing.T, f *fakeServer) (*appTest, Settings) {
	t.Helper()
	s := appSettings(t)
	s.Folder = ""
	SaveConfig(s.Home, Config{Server: f.URL, Token: deviceToken, Username: "maya", DeviceID: f.id})
	a := startApp(t, s)
	a.next("state", "setup")
	return a, s
}

// TestAppOffersHopSharedAsItIs: hop-shared on the Desktop is offered whatever
// it holds, with what would become resources counted, and is taken as it is.
func TestAppOffersHopSharedAsItIs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	shared := filepath.Join(home, "Desktop", "hop-shared")
	os.MkdirAll(filepath.Join(shared, "drafts"), 0o755)
	os.WriteFile(filepath.Join(shared, "drafts", "plan.txt"), []byte("a plan"), 0o644)
	os.WriteFile(filepath.Join(shared, "notes.md"), []byte("notes"), 0o644)
	os.WriteFile(filepath.Join(shared, ".DS_Store"), nil, 0o644)                  // hidden: not a resource
	os.Symlink(filepath.Join(home, "elsewhere"), filepath.Join(shared, "a-link")) // a link: not a resource
	f := newFakeServer(t)
	a, s := atFolderStep(t, f)
	if _, st := a.setupNow("GET", "/local/v1/status", ""); st.Step != "folder" || st.HopFolder != shared || !st.Found || st.Items != 2 || st.Message != "" {
		t.Fatalf("status: %+v", st)
	}
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 200 || !strings.Contains(body, `"hop_folder":"`+shared+`"`) {
		t.Fatalf("use it: %d %s", code, body)
	}
	a.next("state", "running")
	waitFor(t, "its things to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"drafts", "notes.md"}) })
	if cfg, _ := LoadConfig(s.Home); cfg.Folder != shared {
		t.Fatalf("config.json: %+v", cfg)
	}
	if plan, _ := os.ReadFile(filepath.Join(shared, "drafts", "plan.txt")); string(plan) != "a plan" {
		t.Fatal("what was in it changed")
	}
	if desk, _ := os.ReadDir(filepath.Join(home, "Desktop")); len(desk) != 1 {
		t.Fatalf("the Desktop holds %d things: no other folder is made", len(desk))
	}
}

// TestAppStepTwoRefusesAPick: each folder the choose route refuses, in its
// words; a refusal leaves the folder offered as it was.
func TestAppStepTwoRefusesAPick(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	shared := filepath.Join(home, "Desktop", "hop-shared")
	for _, d := range []string{"Desktop", "Documents", "Downloads"} {
		os.Mkdir(filepath.Join(home, d), 0o755)
	}
	file := filepath.Join(home, "a.txt")
	os.WriteFile(file, []byte("a"), 0o644)
	shut, shutDocs := filepath.Join(home, "shut"), filepath.Join(home, "Documents", "shut")
	for _, d := range []string{shut, shutDocs} {
		os.Mkdir(d, 0) // it is there, and nothing in it can be read, as when macOS keeps hop out
		defer os.Chmod(d, 0o700)
	}
	deskLink := filepath.Join(home, "desk-link")
	os.Symlink(filepath.Join(home, "Desktop"), deskLink)
	big := filepath.Join(home, "big")
	os.Mkdir(big, 0o755)
	for i := range mostItems + 1 {
		os.WriteFile(filepath.Join(big, fmt.Sprint(i)), nil, 0o644)
	}
	f := newFakeServer(t)
	a, s := atFolderStep(t, f)
	os.MkdirAll(filepath.Join(s.Home, "custom"), 0o700)
	// hop's own folder by a link, a folder in it by a link, and both by their other name on disk (/private/var for /var)
	homeLink, customLink := filepath.Join(home, "home-link"), filepath.Join(home, "custom-link")
	os.Symlink(s.Home, homeLink)
	os.Symlink(filepath.Join(s.Home, "custom"), customLink)
	realHome, _ := filepath.EvalSymlinks(s.Home)
	whole := func(place string) string {
		return "hop needs a folder of its own, not " + place + ". Choose or make a folder inside it."
	}
	own := "hop keeps its own files in " + s.Home + ". Choose a folder apart from them."
	keptOutWords := func(place string) string {
		return "macOS does not let hop use " + place + ". Allow it in System Settings, Privacy & Security, Files and Folders, then try again."
	}
	for _, c := range []struct {
		folder string
		code   int
		says   string
	}{
		{"Documents", 400, "Choose a folder on this Mac."},
		{filepath.Join(home, "nowhere"), 400, "Choose a folder on this Mac."},
		{file, 400, "Choose a folder on this Mac."},
		{home, 400, whole("your home folder")},
		{filepath.Join(home, "Desktop"), 400, whole("your Desktop")},
		{filepath.Join(home, "Documents") + "/", 400, whole("your Documents folder")},
		{filepath.Join(home, "Downloads"), 400, whole("your Downloads folder")},
		{deskLink, 400, whole("your Desktop")},
		{"/", 400, whole("a whole disk")},
		{"/Volumes", 400, whole("a whole disk")},
		{"/System/Volumes/Data", 400, whole("a whole disk")},
		{s.Home, 400, own},
		{filepath.Join(s.Home, "custom"), 400, own},
		{filepath.Dir(s.Home), 400, own},
		{homeLink, 400, own},
		{customLink, 400, own},
		{realHome, 400, own},
		{filepath.Join(realHome, "custom"), 400, own},
		{filepath.Dir(realHome), 400, own},
		{shut, 409, keptOutWords(shut)},
		{shutDocs, 409, keptOutWords("your Documents folder")},
		{big, 409, "This folder holds 5001 items, and hop can share at most 5000. Choose a folder with fewer."},
	} {
		if runtime.GOOS != "darwin" && strings.Contains(c.folder, "/Volumes") {
			continue // the Mac's own disks
		}
		if code, body := a.call("POST", "/local/v1/setup/folder/choose", `{"folder":"`+c.folder+`"}`); code != c.code || body != c.says {
			t.Fatalf("pick %s: %d %q", c.folder, code, body)
		}
	}
	if code, body := a.call("POST", "/local/v1/setup/folder/choose", `{"folder":`); code != 400 || body != "Invalid JSON payload" {
		t.Fatalf("a body that is not JSON: %d %s", code, body)
	}
	if _, st := a.setupNow("GET", "/local/v1/status", ""); st.HopFolder != shared || st.Found {
		t.Fatalf("status after the refusals: %+v", st)
	}
	if keptOut(shared).Error() != keptOutWords("your Desktop") {
		t.Fatalf("the Desktop's words: %v", keptOut(shared))
	}
}

// TestAppStepTwoPicksAnotherFolder: the folder picked in the Mac's folder
// panel is offered until it is used. Only a restart forgets it.
func TestAppStepTwoPicksAnotherFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	shared, _ := Settings{}.folder("") // on the Desktop of a Mac
	mine := filepath.Join(home, "Projects", "shared with hop")
	os.MkdirAll(mine, 0o755)
	os.WriteFile(filepath.Join(mine, "b.txt"), []byte("b"), 0o644)
	f := newFakeServer(t)
	a, s := atFolderStep(t, f)
	offered := func(a *appTest) setupNow { _, st := a.setupNow("GET", "/local/v1/status", ""); return st }
	if st := offered(a); st.HopFolder != shared || st.Found || st.Items != 0 {
		t.Fatalf("status before a pick: %+v", st)
	}
	if code, st := a.setupNow("POST", "/local/v1/setup/folder/choose", `{"folder":"`+mine+`/"}`); code != 200 || st.Step != "folder" ||
		st.HopFolder != mine || !st.Found || st.Items != 1 {
		t.Fatalf("pick: %d %+v", code, st)
	}
	a.call("POST", "/local/v1/setup/folder/choose", `{"folder":"/"}`) // refused: the pick of before stays
	if st := offered(a); st.HopFolder != mine || !st.Found || st.Items != 1 {
		t.Fatalf("status after a refused pick: %+v", st)
	}
	a.quit()
	a = startApp(t, s)
	a.next("state", "setup")
	if st := offered(a); st.HopFolder != shared {
		t.Fatalf("status after a restart: %+v", st)
	}
	a.call("POST", "/local/v1/setup/folder/choose", `{"folder":"`+mine+`"}`)
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 200 || !strings.Contains(body, `"hop_folder":"`+mine+`"`) {
		t.Fatalf("use it: %d %s", code, body)
	}
	a.next("state", "running")
	waitFor(t, "b.txt to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"b.txt"}) })
	if cfg, _ := LoadConfig(s.Home); cfg.Folder != mine || !cfg.Welcome {
		t.Fatalf("config.json: %+v", cfg)
	}
	if _, err := os.Stat(shared); err == nil {
		t.Fatal("hop-shared was made")
	}

	// Used, the pick is gone: the next account on this Mac is offered hop-shared again.
	f.mu.Lock()
	f.accounts["nina"] = "nina-password-1"
	f.mu.Unlock()
	a.call("POST", "/local/v1/signout", "")
	a.next("state", "setup")
	if code, st := a.setupNow("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"nina","password":"nina-password-1"}`); code != 200 ||
		st.Step != "folder" || st.HopFolder != shared {
		t.Fatalf("nina signs in: %d %+v", code, st)
	}
}

// TestAppStepTwoWithTheFolderGiven: HOP_FOLDER or --folder is offered as it
// is, and no other folder can be picked.
func TestAppStepTwoWithTheFolderGiven(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	os.MkdirAll(s.Folder, 0o755)
	os.WriteFile(filepath.Join(s.Folder, "a.txt"), []byte("a"), 0o644)
	a := startApp(t, s)
	a.next("state", "setup")
	if code, st := a.setupNow("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 200 ||
		st.Step != "folder" || st.HopFolder != s.Folder || !st.Found || st.Items != 1 || st.Message != "" {
		t.Fatalf("status: %d %+v", code, st)
	}
	if code, body := a.call("POST", "/local/v1/setup/folder/choose", `{"folder":"`+t.TempDir()+`"}`); code != 409 ||
		body != "hop was started with its folder given (HOP_FOLDER or --folder). Change it there." {
		t.Fatalf("pick another: %d %s", code, body)
	}
	if code, body := a.call("POST", "/local/v1/setup/folder", ""); code != 200 || !strings.Contains(body, `"hop_folder":"`+s.Folder+`"`) {
		t.Fatalf("use it: %d %s", code, body)
	}
	a.next("state", "running")
	waitFor(t, "a.txt to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"a.txt"}) })
}

// TestAppMovesTheHopFolder: the watcher goes on at the new place, and the
// server's list never empties on the way.
func TestAppMovesTheHopFolder(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(s.Folder, "a.txt"), []byte("a"), 0o644)
	to := t.TempDir()
	dest := filepath.Join(to, "hop")
	// A folder given by HOP_FOLDER or --folder wins at the next start: it stays where it is.
	given := startApp(t, s)
	given.next("state", "running")
	if code, body := given.call("POST", "/local/v1/folder/move", `{"to":"`+to+`"}`); code != 409 ||
		body != "hop was started with its folder given (HOP_FOLDER or --folder). Change it there." {
		t.Fatalf("move a given folder: %d %s", code, body)
	}
	given.quit()
	s.Folder = "" // as Hop.app starts it
	a := startApp(t, s)
	a.next("state", "running")
	waitFor(t, "a.txt to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"a.txt"}) })
	if code, body := a.call("POST", "/local/v1/folder/move", `{"to":"`+to+`"}`); code != 200 || !strings.Contains(body, `"hop_folder":"`+dest+`"`) {
		t.Fatalf("move: %d %s", code, body)
	}
	os.WriteFile(filepath.Join(dest, "b.txt"), []byte("b"), 0o644)
	waitFor(t, "b.txt to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"a.txt", "b.txt"}) })
	f.mu.Lock()
	for _, l := range f.syncs {
		if len(l) == 0 {
			t.Error("a sync took every resource away")
		}
	}
	f.mu.Unlock()
	if cfg, _ := LoadConfig(s.Home); cfg.Folder != dest {
		t.Fatalf("config.json: %+v", cfg)
	}
}

// TestAppSignOutKeepsAMoveMadeMeanwhile: the hop folder moved while the
// server signed this Mac out; config.json keeps its new place.
func TestAppSignOutKeepsAMoveMadeMeanwhile(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	s.Folder = "" // as Hop.app starts it
	a := startApp(t, s)
	a.next("state", "running")
	hold := make(chan struct{})
	f.mu.Lock()
	f.holdRoute, f.hold = "POST /api/v1/client/signout", hold
	f.mu.Unlock()
	out := make(chan int)
	go func() { code, _ := a.call("POST", "/local/v1/signout", ""); out <- code }()
	<-hold // the server has the sign out
	to := t.TempDir()
	if code, body := a.call("POST", "/local/v1/folder/move", `{"to":"`+to+`"}`); code != 200 {
		t.Fatalf("move: %d %s", code, body)
	}
	hold <- struct{}{}
	if code := <-out; code != 200 {
		t.Fatalf("sign out: %d", code)
	}
	if cfg, _ := LoadConfig(s.Home); cfg.Folder != filepath.Join(to, "hop") || cfg.Token != "" {
		t.Fatalf("config.json: %+v", cfg)
	}
}

// TestASecondSignOutChangesNothing: one that waited while the first ended
// finds this Mac signed out, and keeps what the first kept.
func TestASecondSignOutChangesNothing(t *testing.T) {
	dt := newDoorTest(t)
	kept := Config{Server: dt.f.URL, DeviceID: dt.f.id, Username: "maya", Folder: dt.d.Settings.Folder, Agent: true}
	SaveConfig(dt.d.Settings.Home, kept)
	dt.d.App, dt.d.Config, dt.d.state = true, kept, "setup"
	if code, err := dt.d.signOut(context.Background()); code != 200 || err != nil {
		t.Fatalf("a second sign out: %d %v", code, err)
	}
	dt.f.mu.Lock()
	told := dt.f.signouts
	dt.f.mu.Unlock()
	if cfg, _ := LoadConfig(dt.d.Settings.Home); !reflect.DeepEqual(cfg, kept) || told != 0 {
		t.Fatalf("config.json %+v; the server was told %d times", cfg, told)
	}
}

// TestAppSignInRightAfterASignOut: a read that takes a while keeps the work
// of before from ending at once. A sign in in that moment is kept, and hop
// app goes on with it.
func TestAppSignInRightAfterASignOut(t *testing.T) {
	f := newFakeServer(t)
	s := appSettings(t)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 8<<20)
	rand.Read(data) // packs slowly, and a read does not stop in the middle
	os.MkdirAll(filepath.Join(s.Folder, "big"), 0o755)
	os.WriteFile(filepath.Join(s.Folder, "big", "data.bin"), data, 0o644)
	a := startApp(t, s)
	a.next("state", "running")
	waitFor(t, "big to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"big"}) })
	f.push(runOf("read-1", "big", "folder", "read", true, wire.Inputs{}))
	waitFor(t, "the read to start", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.queue) == 0 })
	if code, body := a.call("POST", "/local/v1/signout", ""); code != 200 {
		t.Fatalf("sign out: %d %s", code, body)
	}
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 200 {
		t.Fatalf("sign in: %d %s", code, body)
	}
	a.next("state", "running")
	if code, body := a.call("GET", "/local/v1/status", ""); code != 200 || strings.Contains(body, "setup") {
		t.Fatalf("status: %d %s", code, body)
	}
}
