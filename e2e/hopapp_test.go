package e2e

// hop app, the client inside Hop.app (docs/client.md), started as the shell
// starts it: no HOP_FOLDER, so it chooses its hop folder on the Desktop of its
// own HOME, which is in the run folder, and a stand-in for the Claude Code
// CLI that keeps each call. A new owner signs up through its door, then makes
// the hop folder, then ends the last steps (05-onboarding.md); each step stays
// over a quit. Then the hop folder moves, the owner signs out and in again,
// and another account signs in after a sign out. What waits on the owner
// comes as an event on stdout.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type appEvent struct {
	Event string `json:"event"`
	URL   string `json:"url"`
	State string `json:"state"`
	Count *int   `json:"count"`
}

// hopApp is one start of hop app: stdin open, events read from stdout.
type hopApp struct {
	c      *hopClient
	stdin  io.WriteCloser
	mu     sync.Mutex
	events []appEvent
	seen   int
	ended  chan struct{} // closed when hop app has ended; err is how
	err    error
}

// hopAppClient is the Mac hop app runs on: its client home, the HOME its hop
// folder is chosen in, and Claude Code's stand-in. Nothing runs yet.
func (w *world) hopAppClient(key string, port int) *hopClient {
	c := &hopClient{w: w, name: "hop app", dir: filepath.Join(w.tmp, key), port: port}
	c.home, c.log = filepath.Join(c.dir, "home"), filepath.Join(w.tmp, key+".log")
	c.hop = filepath.Join(c.dir, "user", "Desktop", "hop-shared") // the first place hop app offers
	for _, d := range []string{"user", "tmp"} {
		os.MkdirAll(filepath.Join(c.dir, d), 0o700)
	}
	// Claude Code's stand-in keeps the arguments of each call, one call a line,
	// and after those of add-json the JSON from its stdin.
	if err := os.WriteFile(filepath.Join(c.dir, "claude"), []byte("#!/bin/sh\nif [ \"$2\" = add-json ]; then echo \"$* $(cat)\"; else echo \"$*\"; fi >> \"$0.calls\"\n"), 0o700); err != nil {
		w.t.Fatal(err)
	}
	return c
}

// startApp starts hop app, and opens its door as the shell's window does.
// Its environment has no HOP_FOLDER, as the shell gives it; HOME is in the
// run folder, so the hop folder is too.
func (c *hopClient) startApp() *hopApp {
	t := c.w.t
	t.Helper()
	logFile, err := os.OpenFile(c.log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	env := slices.DeleteFunc(c.env(), func(e string) bool {
		return strings.HasPrefix(e, "HOP_FOLDER=") || strings.HasPrefix(e, "HOP_CLAUDE_BIN=")
	})
	// --no-browser: a sign in in the browser opens no page on this Mac
	cmd := exec.Command(filepath.Join(c.w.tmp, "bin", "hop-client"), "app", "--door", fmt.Sprintf("127.0.0.1:%d", c.port), "--no-browser")
	cmd.Dir, cmd.Env, cmd.Stderr = c.dir, append(env, "HOP_CLAUDE_BIN="+filepath.Join(c.dir, "claude")), logFile
	a := &hopApp{c: c, ended: make(chan struct{})}
	a.stdin, _ = cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			var e appEvent
			if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
				e.Event = "not an event: " + sc.Text()
			}
			a.mu.Lock()
			a.events = append(a.events, e)
			a.mu.Unlock()
		}
		a.err = cmd.Wait()
		logFile.Close()
		close(a.ended)
	}()
	c.w.top.Cleanup(func() {
		a.stdin.Close()
		select {
		case <-a.ended:
		case <-time.After(10 * time.Second):
			cmd.Process.Kill()
		}
	})
	// The door's address hands over the key, as the shell's window does.
	door := a.next("door", "")
	r := send(t, newRequest(t, "GET", door.URL, nil))
	m := keyIn.FindStringSubmatch(r.text)
	if !strings.HasPrefix(door.URL, c.base()+"/open?k=") || r.status != http.StatusOK || m == nil {
		t.Fatalf("hop app's door %s: %d %s", door.URL, r.status, r.text)
	}
	c.key = m[1]
	return a
}

// quit is the shell quitting: stdin ends, and so does hop app.
func (a *hopApp) quit() {
	t := a.c.w.t
	t.Helper()
	a.stdin.Close()
	select {
	case <-a.ended:
		if a.err != nil {
			t.Fatalf("hop app ended with %v", a.err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("hop app did not end with its stdin")
	}
}

// next waits for the next event of a kind; for "state", of that state.
func (a *hopApp) next(kind, state string) appEvent {
	t := a.c.w.t
	t.Helper()
	var got appEvent
	eventually(t, 30*time.Second, "hop app's event "+kind+" "+state, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for i := a.seen; i < len(a.events); i++ {
			if e := a.events[i]; e.Event == kind && (state == "" || e.State == state) {
				got, a.seen = e, i+1
				return true
			}
		}
		return false
	})
	return got
}

// count waits for a waiting event of n.
func (a *hopApp) count(n int) {
	a.c.w.t.Helper()
	for {
		if e := a.next("waiting", ""); e.Count != nil && *e.Count == n {
			return
		}
	}
}

// setupStatus is the door's status before hop app runs (types.ts, SetupStatus).
type setupStatus struct {
	App       bool          `json:"app"`
	Setup     bool          `json:"setup"`
	Step      string        `json:"step"`
	Server    string        `json:"server"`
	Username  string        `json:"username"`
	HopFolder string        `json:"hop_folder"`
	Found     bool          `json:"found"` // step 2: the hop folder is there already
	Items     int           `json:"items"` // step 2: how many things in it would become resources
	Message   string        `json:"message"`
	Browser   *serverChange `json:"browser"` // a sign in in the browser that waits or failed
}

// appStatus is the door's status while hop app runs (types.ts, LocalStatus).
type appStatus struct {
	App       bool   `json:"app"`
	Welcome   bool   `json:"welcome"`
	Server    string `json:"server"`
	Username  string `json:"username"`
	HopFolder string `json:"hop_folder"`
	Device    struct {
		ID string `json:"id"`
	} `json:"device"`
	Agents []struct {
		Found     bool `json:"found"`
		Connected bool `json:"connected"`
	} `json:"agents"`
	Links []struct {
		Folder     string `json:"folder"`
		Name       string `json:"name"`
		ResourceID string `json:"resource_id"`
	} `json:"links"`
}

// appConfig is what hop app keeps in config.json.
type appConfig struct {
	Server   string `json:"server"`
	DeviceID string `json:"device_id"`
	Token    string `json:"token"`
	Username string `json:"username"`
	Folder   string `json:"folder"`
	Welcome  bool   `json:"welcome"`
	Agent    bool   `json:"agent"`
}

func (c *hopClient) setupStatus(method, path string, body any) setupStatus {
	c.w.t.Helper()
	var st setupStatus
	c.door(method, path, body).shaped(c.w.t, sSetupStatus).decode(c.w.t, &st)
	return st
}

func (c *hopClient) appStatus(method, path string, body any) appStatus {
	c.w.t.Helper()
	var st appStatus
	c.door(method, path, body).shaped(c.w.t, sLocalStatus).decode(c.w.t, &st)
	return st
}

func (c *hopClient) config() appConfig {
	c.w.t.Helper()
	var cfg appConfig
	if err := json.Unmarshal([]byte(readFile(c.w.t, filepath.Join(c.home, "config.json"))), &cfg); err != nil {
		c.w.t.Fatal(err)
	}
	return cfg
}

// claudeCalls are the calls of Claude Code's stand-in, oldest first.
func (c *hopClient) claudeCalls() []string {
	b, _ := os.ReadFile(filepath.Join(c.dir, "claude.calls"))
	if s := strings.TrimSpace(string(b)); s != "" {
		return strings.Split(s, "\n")
	}
	return nil
}

// movedNotes is nina-notes.md once written at the hop folder's new place.
const movedNotes = "Nina's notes, written after the move\n"

var bearerIn = regexp.MustCompile(`^mcp add-json --scope user hop - \{"headers":\{"Authorization":"Bearer (hop_[^"]+)"\},"type":"http","url":"([^"]+)/mcp"\}$`)

// claudeKey is the API key of the last entry hop added to Claude Code.
func (c *hopClient) claudeKey() string {
	t := c.w.t
	t.Helper()
	calls := c.claudeCalls()
	for i := len(calls) - 1; i >= 0; i-- {
		if m := bearerIn.FindStringSubmatch(calls[i]); m != nil {
			equal(t, "Claude Code's entry", m[2], c.w.url)
			return m[1]
		}
	}
	t.Fatalf("hop added nothing to Claude Code: %q", calls)
	return ""
}

// mcpWith is one call to /mcp with an API key, as Claude Code makes it.
func (w *world) mcpWith(key string) reply {
	w.t.Helper()
	req := newRequest(w.t, "POST", w.url+"/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "hop_offers", "arguments": map[string]any{"person": "dev"}}})
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+key)
	return send(w.t, req)
}

// listOf is who's resources as the server keeps them: id, name, device and
// the actions that are on.
func (w *world) listOf(who string) string {
	w.t.Helper()
	var lines []string
	for _, r := range w.resources(who) {
		var on []string
		for _, a := range r.Actions {
			if a.On {
				on = append(on, a.Name)
			}
		}
		lines = append(lines, fmt.Sprintf("%s %s %s on:%s", r.ID, r.Name, r.Device.ID, strings.Join(on, ",")))
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func (w *world) login(username, name string) {
	w.t.Helper()
	var me struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	w.call("", "POST", "/api/v1/login", map[string]string{"username": username, "password": password}).decode(w.t, &me)
	w.p[username] = &person{username: username, name: name, id: me.ID, jwt: me.Token}
}

// appScenario is hop app on one Mac, through the subtests that follow each other.
type appScenario struct {
	w     *world
	c     *hopClient
	a     *hopApp // the hop app that runs now
	grant int64   // Dev's grant to read nina-notes.md for an hour
}

func (s *appScenario) started(t *testing.T) {
	if s.a == nil {
		t.Fatal("hop app did not get this far")
	}
}

// restart quits hop app and starts it again, as the owner does with Hop.app.
func (s *appScenario) restart() {
	s.a.quit()
	s.a = s.c.startApp()
}

// signUp: a new account through the door, then the hop folder, then the last
// steps. hop app quits between them, and goes on where it was.
func (s *appScenario) signUp(t *testing.T) {
	w := s.w
	c := w.hopAppClient("app", doorApp)
	s.c, s.a = c, c.startApp()
	s.a.next("state", "setup")
	st := c.setupStatus("GET", "/local/v1/status", nil)
	if !st.App || !st.Setup || st.Step != "" || st.HopFolder != "" || st.Server != "https://hop.ashpect.me" || st.Username != "" || st.Message != "" {
		t.Fatalf("status before the sign in: %+v", st)
	}
	refused(t, "a call before the sign in", c.door("GET", "/api/v1/requests", nil), http.StatusConflict, "hop is not set up on this Mac yet")
	refused(t, "the hop folder before the sign in", c.door("POST", "/local/v1/setup/folder", nil), http.StatusConflict, "hop is not set up on this Mac yet")

	// Step 1: a new account, made through the door, which calls the server itself.
	// It adds this Mac as a device, and makes no folder: macOS asks for the Desktop only at step 2.
	st = c.setupStatus("POST", "/local/v1/setup", map[string]any{"server": w.url, "new": true, "username": "nina",
		"name": "Nina Shah", "email": "nina@example.test", "password": password})
	if !st.Setup || st.Step != "folder" || st.Server != w.url || st.Username != "nina" || st.HopFolder != c.hop || st.Found || st.Items != 0 || st.Message != "" {
		t.Fatalf("status after the sign in: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(c.dir, "user", "Desktop")); !os.IsNotExist(err) {
		t.Fatalf("hop made something on the Desktop before the folder step: %v", err)
	}
	w.login("nina", "Nina Shah")
	devices := w.devices("nina")
	if len(devices) != 1 || devices[0].ID != c.config().DeviceID || devices[0].Resources != 0 {
		t.Fatalf("Nina's devices after the sign in: %+v", devices)
	}
	refused(t, "a call before the hop folder", c.door("GET", "/api/v1/requests", nil), http.StatusConflict, "hop is not set up on this Mac yet")

	// A quit at step 2: hop app starts at step 2 again, signed in.
	s.restart()
	s.a.next("state", "setup")
	st = c.setupStatus("GET", "/local/v1/status", nil)
	equal(t, "after a quit at the folder step", st.Step+" "+st.Username+" "+st.HopFolder+" "+st.Message, "folder nina "+c.hop+" ")

	// Step 2: Use this folder. hop app runs, with steps 3 and 4 still to show.
	run := c.appStatus("POST", "/local/v1/setup/folder", nil)
	if !run.App || !run.Welcome || run.HopFolder != c.hop || run.Username != "nina" || run.Device.ID != devices[0].ID ||
		len(run.Agents) != 1 || !run.Agents[0].Found || run.Agents[0].Connected {
		t.Fatalf("status after the folder step: %+v", run)
	}
	s.a.next("state", "running")
	if info, err := os.Stat(c.hop); err != nil || !info.IsDir() {
		t.Fatalf("the hop folder is not made: %v", err)
	}
	if cfg := c.config(); cfg.Folder != c.hop || !cfg.Welcome || cfg.Token == "" {
		t.Fatalf("config.json after the folder step: folder %q welcome %v", cfg.Folder, cfg.Welcome)
	}
	refused(t, "the folder step twice", c.door("POST", "/local/v1/setup/folder", nil), http.StatusConflict, "hop has its folder already.")

	// A quit before steps 3 and 4 are done: they are still to show.
	s.restart()
	s.a.next("state", "running")
	equal(t, "welcome after a quit", c.appStatus("GET", "/local/v1/status", nil).Welcome, true)
	equal(t, "welcome once it is done", c.appStatus("POST", "/local/v1/welcome/done", nil).Welcome, false)
	equal(t, "welcome in config.json", c.config().Welcome, false)
	if strings.Contains(readFile(t, filepath.Join(c.home, "config.json")), "welcome") {
		t.Fatal("welcome is still in config.json")
	}

	// The device is online, and a file put in the hop folder is registered, all on (decision 37).
	writeFile(t, filepath.Join(c.hop, "nina-notes.md"), "Nina's notes\n")
	eventually(t, 30*time.Second, "nina-notes.md is registered", func() bool { return w.resource("nina", "nina-notes.md") != nil })
	devices = w.devices("nina")
	if len(devices) != 1 || !devices[0].Online {
		t.Fatalf("Nina's devices: %+v", devices)
	}
	for _, act := range w.resource("nina", "nina-notes.md").Actions {
		if !act.On {
			t.Fatalf("%s starts off", act.Name)
		}
	}

	// What waits on Nina comes as an event: a person who asks to connect, then a request.
	if r := w.as("dev", "POST", "/api/v1/connections/request", map[string]string{"username": "nina"}); r.status != 200 {
		t.Fatalf("ask to connect: %d %s", r.status, r.text)
	}
	s.a.count(1)
	if r := c.door("POST", "/api/v1/connections/accept", map[string]string{"username": "dev"}); r.status != 200 {
		t.Fatalf("accept through the door: %d %s", r.status, r.text)
	}
	s.a.count(0)
	w.switchAction("nina", "nina-notes.md", "read", true)
	told(t, w.request("dev", "nina", "nina-notes.md", "read", period("1h")), "waiting", "Access request not approved yet.")
	s.a.count(1)
	w.waitingFor("nina", "dev", "nina-notes.md", "read")
}

// moveFolder: the hop folder moves to another place and back. The server's
// list, the switches and Dev's live grant stay; a read gives the file from
// the new place. Every move that cannot be done is refused with its words.
func (s *appScenario) moveFolder(t *testing.T) {
	s.started(t)
	w, c := s.w, s.c
	// Dev's read of signUp, allowed for an hour: it runs from the hop folder.
	o := w.waitingFor("nina", "dev", "nina-notes.md", "read")
	w.decide("nina", o.ID, "allow")
	eventually(t, 30*time.Second, "the read runs", func() bool { return w.itemOf("nina", o.ID).State == "ran" })
	ranFile(t, w.request("dev", "nina", "nina-notes.md", "read", period("1h")), "nina-notes.md")
	gs := w.grants("nina", "person=dev")
	if len(gs) != 1 || gs[0].Action != "read" {
		t.Fatalf("Dev's grants: %+v", gs)
	}
	s.grant = gs[0].ID
	writeFile(t, filepath.Join(c.hop, "nina-drafts", "plan.txt"), "A plan\n")
	eventually(t, 30*time.Second, "nina-drafts is registered", func() bool { return w.resource("nina", "nina-drafts") != nil })
	w.switchAction("nina", "nina-notes.md", "ask", true)
	w.switchAction("nina", "nina-drafts", "read", true)
	before := w.listOf("nina")

	user, desktop := filepath.Join(c.dir, "user"), filepath.Dir(c.hop)
	docs, taken, locked := filepath.Join(user, "Documents"), filepath.Join(user, "Taken"), filepath.Join(user, "Locked")
	for _, d := range []string{docs, filepath.Join(taken, "hop-shared"), locked} {
		os.MkdirAll(d, 0o700)
	}
	move := func(to string) reply { return c.door("POST", "/local/v1/folder/move", map[string]string{"to": to}) }
	for _, x := range []struct {
		what, to string
		status   int
		text     string
	}{
		{"a path that is not absolute", "Documents", 400, "Choose a folder on this Mac."},
		{"a place that is not there", filepath.Join(user, "Nowhere"), 400, "Choose a folder on this Mac."},
		{"a file", filepath.Join(c.hop, "nina-notes.md"), 400, "Choose a folder on this Mac."},
		{"the hop folder itself", c.hop, 400, "The hop folder cannot go inside itself."},
		{"a folder in the hop folder", filepath.Join(c.hop, "nina-drafts"), 400, "The hop folder cannot go inside itself."},
		{"where it is", desktop, 400, "The hop folder is there already."},
		{"a place with a hop-shared", taken, 409, "There is a hop-shared in " + taken + " already. Choose another place."},
		// /dev is another file system on every Mac: the rename there fails, and nothing is written.
		{"another disk", "/dev", 409, "hop can move its folder only on the same disk."},
	} {
		refused(t, x.what, move(x.to), x.status, x.text)
	}
	// A place hop may not write to, as when macOS keeps it out.
	os.Chmod(locked, 0o500)
	refused(t, "a place hop may not write to", move(locked), 409,
		"macOS does not let hop move its folder to "+locked+". Allow it in System Settings, Privacy & Security, Files and Folders, then try again.")
	os.Chmod(locked, 0o700)
	// The hop folder missing: it is said as Open hop folder says it.
	if err := os.Rename(c.hop, c.hop+"-away"); err != nil {
		t.Fatal(err)
	}
	refused(t, "the hop folder missing", move(docs), 409,
		"The hop folder is missing: "+c.hop+". Put it back, or make an empty folder there to take its resources away.")
	if err := os.Rename(c.hop+"-away", c.hop); err != nil {
		t.Fatal(err)
	}
	// While a request runs, the folder stays. The probe moves it into itself,
	// which is refused in any case: a probe that comes too early moves nothing.
	ask := w.request("dev", "nina", "nina-notes.md", "ask", map[string]any{"question": "Take your time: what is in the notes?"})
	told(t, ask, "waiting", "Access request not approved yet.")
	w.decide("nina", ask.ID, "allow")
	eventually(t, 30*time.Second, "a move is refused while the ask runs", func() bool {
		r := move(c.hop)
		return r.status == http.StatusConflict && strings.TrimSpace(r.text) == "A request is running right now. Try again in a moment."
	})
	eventually(t, 30*time.Second, "the ask runs", func() bool { return w.itemOf("nina", ask.ID).State == "ran" })
	refused(t, "the hop folder itself, once the run is done", move(c.hop), 400, "The hop folder cannot go inside itself.")
	equal(t, "the server's list after the refusals", w.listOf("nina"), before)

	// The move: the hop folder goes into Documents with its name.
	from := c.hop
	st := c.appStatus("POST", "/local/v1/folder/move", map[string]string{"to": docs})
	c.hop = filepath.Join(docs, "hop-shared")
	equal(t, "the status after the move", st.HopFolder, c.hop)
	s.a.next("state", "running") // the watcher and the runner go on at the new place
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatalf("the old place: %v", err)
	}
	equal(t, "the file at the new place", readFile(t, filepath.Join(c.hop, "nina-notes.md")), "Nina's notes\n")
	equal(t, "config.json", c.config().Folder, c.hop)
	equal(t, "the server's list after the move", w.listOf("nina"), before)
	s.grantStays(t)
	// A read gives the file from the new place, on the same grant.
	writeFile(t, filepath.Join(c.hop, "nina-notes.md"), movedNotes)
	got := w.request("dev", "nina", "nina-notes.md", "read", period("1h"))
	ranFile(t, got, "nina-notes.md")
	equal(t, "the file Dev gets", string(downloadBytes(t, got.Res.URL)), movedNotes)
	equal(t, "on the same grant", w.itemOf("nina", got.ID).Grant.ID, s.grant)

	// After a quit hop app runs at the new place.
	s.restart()
	s.a.next("state", "running")
	equal(t, "the hop folder after a quit", c.appStatus("GET", "/local/v1/status", nil).HopFolder, c.hop)

	// And back to the Desktop.
	equal(t, "the status after the move back", c.appStatus("POST", "/local/v1/folder/move", map[string]string{"to": desktop}).HopFolder, from)
	c.hop = from
	s.a.next("state", "running")
	equal(t, "the server's list after the move back", w.listOf("nina"), before)
	s.grantStays(t)
	ranFile(t, w.request("dev", "nina", "nina-notes.md", "read", period("1h")), "nina-notes.md")
}

func (s *appScenario) grantStays(t *testing.T) {
	t.Helper()
	for _, g := range s.w.grants("nina", "person=dev") {
		if g.ID == s.grant && g.Action == "read" {
			return
		}
	}
	t.Fatalf("Dev's grant %d is not live: %+v", s.grant, s.w.grants("nina", "person=dev"))
}

// signOutIn: Nina signs out in the app and in again. In between the device
// cannot be reached, and its credential and Claude Code's key are refused;
// after, the same device runs Dev's read again on the same grant.
func (s *appScenario) signOutIn(t *testing.T) {
	s.started(t)
	w, c := s.w, s.c
	// Step 3 of the first run, later: Claude Code connects through the stand-in.
	st := c.appStatus("POST", "/local/v1/agents/connect", map[string]string{"id": "claude-code"})
	if len(st.Agents) != 1 || !st.Agents[0].Connected {
		t.Fatalf("Claude Code after connect: %+v", st.Agents)
	}
	key := c.claudeKey()
	w.p["nina"].key = key
	// Connect also adds hop-device, hop mcp of this client, for custom resources.
	calls := c.claudeCalls()
	addDevice := "mcp add --transport stdio --scope user hop-device -e HOP_CLIENT_HOME=" + c.home + " -e HOP_FOLDER=" + c.hop +
		" -e HOP_CLAUDE_BIN=" + filepath.Join(c.dir, "claude") + " -- "
	if last := calls[len(calls)-1]; !strings.HasPrefix(last, addDevice) || !strings.HasSuffix(last, " mcp") {
		t.Fatalf("Claude Code's last call at Connect: %q", last)
	}
	if _, raw, bad := w.mcp("nina", "hop_offers", map[string]any{"person": "dev"}); bad || !strings.Contains(string(raw), `"username":"dev"`) {
		t.Fatalf("hop_offers with Claude Code's key: %s", raw)
	}
	device := w.devices("nina")[0]
	if len(device.Agents) != 1 || device.Agents[0].State != "connected" {
		t.Fatalf("the device's agents: %+v", device.Agents)
	}
	before, old := w.listOf("nina"), c.config()

	// Sign out, in the icon menu.
	var out struct {
		Status string `json:"status"`
	}
	c.door("POST", "/local/v1/signout", nil).shaped(t, shape{"status": "string"}).decode(t, &out)
	equal(t, "sign out", out.Status, "signed out")
	s.a.next("state", "setup")
	su := c.setupStatus("GET", "/local/v1/status", nil)
	if !su.Setup || su.Step != "" || su.Server != w.url || su.Username != "nina" || su.Message != "" || su.HopFolder != "" {
		t.Fatalf("status after the sign out: %+v", su)
	}
	if cfg := c.config(); cfg.Token != "" || !cfg.Agent || cfg.Folder != c.hop || cfg.DeviceID != old.DeviceID || cfg.Server != w.url {
		t.Fatalf("config.json after the sign out: token kept %v, agent %v, folder %q, device %q", cfg.Token != "", cfg.Agent, cfg.Folder, cfg.DeviceID)
	}
	calls = c.claudeCalls()
	equal(t, "Claude Code's last two calls", strings.Join(calls[len(calls)-2:], " | "), "mcp remove --scope user hop-device | mcp remove --scope user hop")
	refused(t, "a call through the door", c.door("GET", "/api/v1/requests", nil), http.StatusConflict, "hop is not set up on this Mac yet")
	equal(t, "the hop folder is not touched", readFile(t, filepath.Join(c.hop, "nina-notes.md")), movedNotes)

	// In between: the device cannot be reached, its credential and the key it made are refused.
	told(t, w.request("dev", "nina", "nina-notes.md", "read", period("1h")), "failed", "The owner's device cannot be reached right now.")
	refused(t, "the device's old credential", w.call(old.Token, "GET", "/api/v1/client/me", nil), http.StatusUnauthorized, "unknown or removed device")
	refused(t, "Claude Code's key", w.mcpWith(key), http.StatusUnauthorized, "invalid or revoked API key")
	devices := w.devices("nina")
	if len(devices) != 1 || devices[0].ID != old.DeviceID || devices[0].Online || len(devices[0].Agents) != 1 || devices[0].Agents[0].State != "not connected" {
		t.Fatalf("Nina's devices after the sign out: %+v", devices)
	}
	equal(t, "the server's list after the sign out", w.listOf("nina"), before)
	s.grantStays(t)

	// Sign in again as Nina: the same device, its hop folder, and Claude Code again.
	st = c.appStatus("POST", "/local/v1/setup", map[string]any{"server": w.url, "username": "Nina", "password": password})
	if st.Device.ID != old.DeviceID || st.HopFolder != c.hop || st.Welcome || st.Username != "nina" || len(st.Agents) != 1 || !st.Agents[0].Connected {
		t.Fatalf("status after the sign in: %+v", st)
	}
	s.a.next("state", "running")
	cfg := c.config()
	if cfg.Token == "" || cfg.Token == old.Token || cfg.DeviceID != old.DeviceID || cfg.Folder != c.hop || cfg.Agent || cfg.Welcome {
		t.Fatalf("config.json after the sign in: new token %v, device %q, folder %q, agent %v, welcome %v",
			cfg.Token != old.Token, cfg.DeviceID, cfg.Folder, cfg.Agent, cfg.Welcome)
	}
	again := c.claudeKey()
	if again == key {
		t.Fatal("Claude Code got its old key back")
	}
	w.p["nina"].key = again
	if _, _, bad := w.mcp("nina", "hop_offers", map[string]any{"person": "dev"}); bad {
		t.Fatal("hop_offers with Claude Code's new key failed")
	}
	refused(t, "Claude Code's old key, after the sign in", w.mcpWith(key), http.StatusUnauthorized, "invalid or revoked API key")
	refused(t, "the device's old credential, after the sign in", w.call(old.Token, "GET", "/api/v1/client/me", nil), http.StatusUnauthorized, "unknown or removed device")
	eventually(t, 30*time.Second, "the device is online again", func() bool {
		d := w.devices("nina")
		return len(d) == 1 && d[0].ID == old.DeviceID && d[0].Online && len(d[0].Agents) == 1 && d[0].Agents[0].State == "connected"
	})
	equal(t, "the server's list after the sign in", w.listOf("nina"), before)
	s.grantStays(t)
	got := w.request("dev", "nina", "nina-notes.md", "read", period("1h"))
	ranFile(t, got, "nina-notes.md")
	equal(t, "on the same grant", w.itemOf("nina", got.ID).Grant.ID, s.grant)
}

// linkAndCopy: Nina links a folder that stays where it is, outside her hop
// folder. It is shared with read and ask only, both on: Dev is offered two
// actions, reads it (the package leaves out what a folder's package leaves
// out) and asks about it, and a write on it is denied. Its place never
// reaches the server. Copy puts another folder into the hop folder, with
// read, ask and write. Unlink ends the linked folder and Dev's grant on it.
func (s *appScenario) linkAndCopy(t *testing.T) {
	s.started(t)
	w, c := s.w, s.c
	code := filepath.Join(c.dir, "user", "code")
	site, design := filepath.Join(code, "nina-site"), filepath.Join(code, "nina-design")
	writeFile(t, filepath.Join(site, "plan.md"), "Client A's launch is planned for 14 March.\n")
	writeFile(t, filepath.Join(site, ".env"), "KEY=secret\n")
	writeFile(t, filepath.Join(site, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(design, "logo.svg"), "<svg/>\n")
	writeFile(t, filepath.Join(design, ".brand"), "ink\n")
	done := shape{"status": "string", "name": "string"}
	var out struct{ Status, Name string }

	// Linked through the door, and registered before it answers: read and ask, both on.
	c.door("POST", "/local/v1/links", map[string]string{"folder": site}).shaped(t, done).decode(t, &out)
	equal(t, "link", out.Status+" "+out.Name, "linked nina-site")
	r := w.resource("nina", "nina-site")
	if r == nil {
		t.Fatal("nina-site is not registered once the door answered")
	}
	var acts []string
	for _, a := range r.Actions {
		acts = append(acts, fmt.Sprintf("%s %v", a.Name, a.On))
	}
	equal(t, "its actions", strings.Join(acts, ", "), "read true, ask true")
	equal(t, "its kind and about", r.Kind+" "+r.About, "folder Folder · 1 file")
	st := c.appStatus("GET", "/local/v1/status", nil)
	if len(st.Links) != 1 || st.Links[0].Folder != site || st.Links[0].Name != "nina-site" || st.Links[0].ResourceID != r.ID {
		t.Fatalf("the status's links: %+v", st.Links)
	}
	_, raw, _ := w.mcp("dev", "hop_offers", map[string]any{"person": "nina"})
	var offers struct {
		People []struct {
			Resources []struct {
				Name    string `json:"name"`
				Actions []struct {
					Action string `json:"action"`
				} `json:"actions"`
			} `json:"resources"`
		} `json:"people"`
	}
	json.Unmarshal(raw, &offers)
	offered := ""
	for _, x := range offers.People[0].Resources {
		if x.Name == "nina-site" {
			for _, a := range x.Actions {
				offered += a.Action + " "
			}
		}
	}
	equal(t, "Dev is offered", offered, "read ask ")

	// Dev reads it, Nina allows: the package leaves out .env and .git.
	o := w.request("dev", "nina", "nina-site", "read", period("1h"))
	told(t, o, "waiting", "Access request not approved yet.")
	w.decide("nina", o.ID, "allow")
	eventually(t, 30*time.Second, "the read runs", func() bool { return w.itemOf("nina", o.ID).State == "ran" })
	got := w.request("dev", "nina", "nina-site", "read", period("1h"))
	ranFile(t, got, "nina-site.zip")
	equal(t, "the package", strings.Join(download(t, got.Res.URL), ","), "nina-site/plan.md")
	// An ask runs in a box, with the fake agent.
	question := map[string]any{"question": "What is the timeline of the site?", "period": "1h"}
	ask := w.request("dev", "nina", "nina-site", "ask", question)
	told(t, ask, "waiting", "Access request not approved yet.")
	w.decide("nina", ask.ID, "allow")
	eventually(t, 30*time.Second, "the ask runs", func() bool { return w.itemOf("nina", ask.ID).State == "ran" })
	ranText(t, w.request("dev", "nina", "nina-site", "ask", question), "Client A's launch is planned for 14 March.")
	// Write is not an action of a linked folder: denied, as any action it does not have.
	told(t, w.request("dev", "nina", "nina-site", "write", map[string]any{"instruction": "Add a line."}), "denied", "Denied by the owner.")
	equal(t, "the folder is as it was", readFile(t, filepath.Join(site, "plan.md")), "Client A's launch is planned for 14 March.\n")
	// Its place reaches neither the server nor Dev.
	for what, text := range map[string]string{"hop_offers": string(raw), "Nina's resources": w.as("nina", "GET", "/api/v1/resources", nil).text,
		"the server's log": readFile(t, w.server.log)} {
		if strings.Contains(text, site) {
			t.Fatalf("%s holds the linked folder's place", what)
		}
	}

	// Copy: a second folder, whole, into the hop folder, with read, ask and write.
	c.door("POST", "/local/v1/copy", map[string]string{"folder": design}).shaped(t, done).decode(t, &out)
	equal(t, "copy", out.Status+" "+out.Name, "copied nina-design")
	equal(t, "a hidden file comes too", readFile(t, filepath.Join(c.hop, "nina-design", ".brand")), "ink\n")
	r = w.resource("nina", "nina-design")
	if r == nil {
		t.Fatal("nina-design is not registered once the door answered")
	}
	acts = nil
	for _, a := range r.Actions {
		acts = append(acts, fmt.Sprintf("%s %v", a.Name, a.On))
	}
	equal(t, "the copy's actions", strings.Join(acts, ", "), "read true, ask true, write true")
	refused(t, "a second copy", c.door("POST", "/local/v1/copy", map[string]string{"folder": design}), http.StatusBadRequest,
		"Your hop folder already has something named nina-design.")
	refused(t, "a second link", c.door("POST", "/local/v1/links", map[string]string{"folder": site}), http.StatusBadRequest,
		"That folder is linked already.")

	// Unlink: the resource ends, and Dev's grant on it with it. The folder stays.
	var unlinked struct{ Status string }
	c.door("POST", "/local/v1/links/remove", map[string]string{"resource_id": st.Links[0].ResourceID}).shaped(t, shape{"status": "string"}).decode(t, &unlinked)
	equal(t, "unlink", unlinked.Status, "unlinked")
	if w.resource("nina", "nina-site") != nil {
		t.Fatal("nina-site is still registered once the door answered")
	}
	for _, g := range w.grants("nina", "person=dev") {
		if g.Resource.Name == "nina-site" {
			t.Fatalf("Dev's grant on nina-site is live: %+v", g)
		}
	}
	equal(t, "the status after unlink", len(c.appStatus("GET", "/local/v1/status", nil).Links), 0)
	refused(t, "unlink again", c.door("POST", "/local/v1/links/remove", map[string]string{"resource_id": st.Links[0].ResourceID}), http.StatusNotFound,
		"not a linked folder of this device")
	equal(t, "the folder stays", readFile(t, filepath.Join(site, "plan.md")), "Client A's launch is planned for 14 March.\n")
	s.grantStays(t)

	// The copy goes again, so the steps that follow find the hop folder as it was.
	os.RemoveAll(filepath.Join(c.hop, "nina-design"))
	eventually(t, 30*time.Second, "nina-design leaves the list", func() bool { return w.resource("nina", "nina-design") == nil })
}

// anotherAccount: after Nina signs out, Omar signs up on the same Mac. He
// gets a new device, and is offered Nina's hop-shared as it is, with her
// things counted; he picks a folder of his own, and gets nothing of Nina's.
func (s *appScenario) anotherAccount(t *testing.T) {
	s.started(t)
	w, c := s.w, s.c
	nina, ninaList, calls := c.config(), w.listOf("nina"), len(c.claudeCalls())
	if r := c.door("POST", "/local/v1/signout", nil); r.status != 200 {
		t.Fatalf("sign out: %d %s", r.status, r.text)
	}
	s.a.next("state", "setup")
	// Two calls: hop-device goes, then the http entry.
	if got := c.claudeCalls(); len(got) != calls+2 || got[calls] != "mcp remove --scope user hop-device" {
		t.Fatalf("Claude Code's calls at the sign out: %q", got[calls:])
	}

	st := c.setupStatus("POST", "/local/v1/setup", map[string]any{"server": w.url, "new": true, "username": "omar",
		"name": "Omar Haddad", "email": "omar@example.test", "password": password})
	if st.Step != "folder" || st.Username != "omar" || st.HopFolder != nina.Folder || !st.Found || st.Items != 2 || st.Message != "" {
		t.Fatalf("status after Omar's sign in: %+v", st) // nina-notes.md and nina-drafts
	}
	w.login("omar", "Omar Haddad")
	devices := w.devices("omar")
	if len(devices) != 1 || devices[0].ID == nina.DeviceID || devices[0].Resources != 0 {
		t.Fatalf("Omar's devices: %+v", devices)
	}
	if cfg := c.config(); cfg.Username != "omar" || cfg.DeviceID != devices[0].ID || cfg.Folder != "" || cfg.Agent || cfg.Welcome {
		t.Fatalf("config.json after Omar's sign in: %+v", cfg)
	}
	// He picks a folder of his own, made in the Mac's folder panel.
	folder := filepath.Join(filepath.Dir(nina.Folder), "omar-shared")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if st := c.setupStatus("POST", "/local/v1/setup/folder/choose", map[string]string{"folder": folder}); st.Step != "folder" ||
		st.HopFolder != folder || !st.Found || st.Items != 0 {
		t.Fatalf("status after Omar's pick: %+v", st)
	}
	run := c.appStatus("POST", "/local/v1/setup/folder", nil)
	if run.HopFolder != folder || run.Device.ID != devices[0].ID || run.Username != "omar" || !run.Welcome || len(run.Agents) != 1 || run.Agents[0].Connected {
		t.Fatalf("status after Omar's folder step: %+v", run)
	}
	s.a.next("state", "running")
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
		t.Fatalf("Omar's new hop folder: %v %v", entries, err)
	}
	equal(t, "Claude Code is not called for Omar", len(c.claudeCalls()), calls+2)

	// Through the door, the app sees Omar's things only.
	writeFile(t, filepath.Join(folder, "omar-plan.md"), "Omar's plan\n")
	eventually(t, 30*time.Second, "omar-plan.md is registered", func() bool { return w.resource("omar", "omar-plan.md") != nil })
	var res struct {
		Resources []resource `json:"resources"`
	}
	c.door("GET", "/api/v1/resources", nil).decode(t, &res)
	if len(res.Resources) != 1 || res.Resources[0].Name != "omar-plan.md" || res.Resources[0].Device.ID != devices[0].ID {
		t.Fatalf("Omar's resources through the door: %+v", res.Resources)
	}
	var devs struct {
		Devices []device `json:"devices"`
	}
	c.door("GET", "/api/v1/devices", nil).decode(t, &devs)
	if len(devs.Devices) != 1 || devs.Devices[0].ID != devices[0].ID {
		t.Fatalf("Omar's devices through the door: %+v", devs.Devices)
	}
	var grants struct {
		Grants []grant `json:"grants"`
	}
	c.door("GET", "/api/v1/grants", nil).decode(t, &grants)
	equal(t, "Omar's grants through the door", len(grants.Grants), 0)

	// Nina's device, list and hop folder stay as they were.
	d := w.devices("nina")
	if len(d) != 1 || d[0].ID != nina.DeviceID || d[0].Online {
		t.Fatalf("Nina's devices: %+v", d)
	}
	equal(t, "Nina's list", w.listOf("nina"), ninaList)
	s.grantStays(t)
	equal(t, "Nina's hop folder", readFile(t, filepath.Join(nina.Folder, "nina-notes.md")), movedNotes)

	s.a.quit()
	if strings.Contains(readFile(t, c.log), password) {
		t.Fatal("the password is in hop app's log")
	}
	if left := c.boxes(); len(left) != 0 {
		t.Fatalf("boxes left by hop app: %v", left)
	}
}
