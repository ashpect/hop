package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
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
	if code != 200 || st["app"] != true || st["setup"] != true || st["server"] != "https://hop.ashpect.me" || st["hop_folder"] != s.Folder || st["message"] != "" {
		t.Fatalf("status in setup: %d %s", code, body)
	}
	for _, c := range [][2]string{{"GET", "/api/v1/requests"}, {"POST", "/local/v1/open-folder"}, {"GET", "/local/v1/server/change"}} {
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

	code, body = a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`/","username":"maya","password":"maya-password-1"}`)
	if code != 200 || !strings.Contains(body, `"username":"maya"`) || !strings.Contains(body, `"app":true`) {
		t.Fatalf("setup: %d %s", code, body)
	}
	a.next("state", "running")
	cfg, err := LoadConfig(s.Home)
	if err != nil || cfg.Server != f.URL || cfg.Token != deviceToken || cfg.Folder != s.Folder {
		t.Fatalf("config.json: %+v %v", cfg, err)
	}
	os.WriteFile(filepath.Join(s.Folder, "client-notes.md"), []byte("Client A\n"), 0o644)
	waitFor(t, "the file to be registered", func() bool { return slices.Equal(keys(f.lastSync()), []string{"client-notes.md"}) })
	if code, _ := a.call("GET", "/api/v1/requests", ""); code != 200 {
		t.Fatalf("the app's calls once running: %d", code)
	}
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 409 {
		t.Fatalf("a second sign in: %d %s", code, body)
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
	if _, body := a.call("GET", "/local/v1/status", ""); !strings.Contains(body, `"hop_folder":"`+want+`"`) {
		t.Fatalf("status: %s", body)
	}
	account := `{"server":"` + f.URL + `","new":true,"username":"%s","name":"Nina Shah","email":"nina@example.com","password":"nina-password-1"}`
	if code, body := a.call("POST", "/local/v1/setup", strings.Replace(account, "%s", "maya", 1)); code != 409 || body != "This username is already taken" {
		t.Fatalf("a taken name: %d %q", code, body)
	}
	if code, body := a.call("POST", "/local/v1/setup", strings.Replace(account, "%s", "nina", 1)); code != 200 {
		t.Fatalf("a new account: %d %s", code, body)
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

func TestChooseFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	desk := filepath.Join(home, "Desktop")
	given := filepath.Join(t.TempDir(), "given")
	if f, err := chooseFolder(given, ""); err != nil || f != given {
		t.Fatalf("given: %q %v", f, err)
	}
	os.MkdirAll(given, 0o755)
	os.WriteFile(filepath.Join(given, "a.txt"), nil, 0o644)
	if _, err := chooseFolder(given, ""); err == nil || !strings.Contains(err.Error(), "already holds 1 things") {
		t.Fatalf("a given folder that holds things: %v", err)
	}
	if f, err := chooseFolder(given, given); err != nil || f != given {
		t.Fatalf("given and kept: %q %v", f, err)
	}
	if f, err := chooseFolder("", given); err != nil || f != given {
		t.Fatalf("kept: %q %v", f, err)
	}
	if f, _ := chooseFolder("", ""); f != filepath.Join(desk, "hop") {
		t.Fatalf("first: %q", f)
	}
	for _, top := range folderTops {
		os.MkdirAll(filepath.Join(desk, top, "x"), 0o755)
	}
	os.RemoveAll(filepath.Join(desk, "hop-shared-4", "x"))
	if f, _ := chooseFolder("", ""); f != filepath.Join(desk, "hop-shared-4") {
		t.Fatalf("the first free one: %q", f)
	}
	os.MkdirAll(filepath.Join(desk, "hop-shared-4", "x"), 0o755)
	if f, err := chooseFolder("", ""); err == nil || f != "" {
		t.Fatalf("all taken: %q %v", f, err)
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

// TestAppGivesAnotherAccountNothingOfTheOneBefore: the folder of before holds
// that account's files, and its Claude Code entry was that owner's click.
func TestAppGivesAnotherAccountNothingOfTheOneBefore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	mayas := filepath.Join(home, "Desktop", "hop")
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
	ninas := filepath.Join(home, "Desktop", "hop-shared")
	_, body := a.call("GET", "/local/v1/status", "")
	if !strings.Contains(body, `"username":"maya"`) || !strings.Contains(body, `"hop_folder":"`+mayas+`"`) || !strings.Contains(body, `"new_folder":"`+ninas+`"`) {
		t.Fatalf("status: %s", body)
	}
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"nina","password":"nina-password-1"}`); code != 200 ||
		!strings.Contains(body, `"hop_folder":"`+ninas+`"`) || !strings.Contains(body, `"connected":false`) {
		t.Fatalf("nina signs in: %d %s", code, body)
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
}

// TestAppSaysWhenMacOSKeepsItOut: a refused Desktop is not a folder that
// holds things, and it adds no device.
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
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"maya","password":"maya-password-1"}`); code != 409 || body != errKeptOut.Error() {
		t.Fatalf("a Desktop where nothing can be made: %d %s", code, body)
	}
	if _, err := LoadConfig(s.Home); err != ErrNotSetUp {
		t.Fatalf("a device was added: %v", err)
	}
	os.Chmod(desk, 0)
	if _, body := a.call("GET", "/local/v1/status", ""); !strings.Contains(body, "macOS does not let hop use your Desktop") {
		t.Fatalf("status with the Desktop shut: %s", body)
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
	if code != 200 || !strings.Contains(body, `"server":"`+f.URL+`"`) || !strings.Contains(body, `"hop_folder":"`+s.Folder+`"`) ||
		!strings.Contains(body, `"message":"`+removedWords+`"`) {
		t.Fatalf("status once removed: %d %s", code, body)
	}
	// The kept folder holds a.txt: signing in again takes it all the same,
	// also when the name is typed in another case.
	if code, body := a.call("POST", "/local/v1/setup", `{"server":"`+f.URL+`","username":"Maya","password":"maya-password-1"}`); code != 200 {
		t.Fatalf("signing in again: %d %s", code, body)
	}
	a.next("state", "running")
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
