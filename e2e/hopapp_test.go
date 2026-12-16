package e2e

// hop app, the client inside Hop.app (docs/client.md): a new owner makes an
// account through its door, its hop folder is registered, and what waits on
// the owner comes as an event on stdout.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

// hopApp is hop app as the shell starts it: stdin open, events read from stdout.
type hopApp struct {
	c      *hopClient
	stdin  io.WriteCloser
	mu     sync.Mutex
	events []appEvent
	seen   int
	ended  chan struct{} // closed when hop app has ended; err is how
	err    error
}

func (w *world) startHopApp(key string, port int) *hopApp {
	t := w.t
	t.Helper()
	c := &hopClient{w: w, name: "hop app", dir: filepath.Join(w.tmp, key), port: port}
	c.home, c.hop, c.log = filepath.Join(c.dir, "home"), filepath.Join(c.dir, "hop"), filepath.Join(w.tmp, key+".log")
	for _, d := range []string{"user", "tmp"} {
		os.MkdirAll(filepath.Join(c.dir, d), 0o700)
	}
	logFile, err := os.OpenFile(c.log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(w.tmp, "bin", "hop-client"), "app", "--door", fmt.Sprintf("127.0.0.1:%d", port))
	cmd.Dir, cmd.Env, cmd.Stderr = c.dir, c.env(), logFile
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
	w.top.Cleanup(func() {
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

func hopAppScenario(t *testing.T, w *world) {
	a := w.startHopApp("app", doorApp)
	a.next("state", "setup")
	var st struct {
		App       bool   `json:"app"`
		Setup     bool   `json:"setup"`
		HopFolder string `json:"hop_folder"`
	}
	a.c.door("GET", "/local/v1/status", nil).decode(t, &st)
	if !st.App || !st.Setup || st.HopFolder != a.c.hop {
		t.Fatalf("status before the sign in: %+v", st)
	}
	refused(t, "a call before the sign in", a.c.door("GET", "/api/v1/requests", nil), http.StatusConflict, "hop is not set up on this Mac yet")

	// A new account, made through the door: the door calls the server itself.
	r := a.c.door("POST", "/local/v1/setup", map[string]any{"server": w.url, "new": true, "username": "nina",
		"name": "Nina Shah", "email": "nina@example.test", "password": password})
	equal(t, "setup", r.status, http.StatusOK)
	contains(t, "setup's answer", r.text, `"username":"nina"`)
	a.next("state", "running")
	var me struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	w.call("", "POST", "/api/v1/login", map[string]string{"username": "nina", "password": password}).decode(t, &me)
	w.p["nina"] = &person{username: "nina", name: "Nina Shah", id: me.ID, jwt: me.Token}

	// The device is online, and a file put in the hop folder is registered, all off.
	writeFile(t, filepath.Join(a.c.hop, "nina-notes.md"), "Nina's notes\n")
	eventually(t, 30*time.Second, "nina-notes.md is registered", func() bool { return w.resource("nina", "nina-notes.md") != nil })
	devices := w.devices("nina")
	if len(devices) != 1 || !devices[0].Online {
		t.Fatalf("Nina's devices: %+v", devices)
	}
	for _, act := range w.resource("nina", "nina-notes.md").Actions {
		if act.On {
			t.Fatalf("%s starts on", act.Name)
		}
	}

	// What waits on Nina comes as an event: a person who asks to connect, then a request.
	if r := w.as("dev", "POST", "/api/v1/connections/request", map[string]string{"username": "nina"}); r.status != 200 {
		t.Fatalf("ask to connect: %d %s", r.status, r.text)
	}
	a.count(1)
	if r := a.c.door("POST", "/api/v1/connections/accept", map[string]string{"username": "dev"}); r.status != 200 {
		t.Fatalf("accept through the door: %d %s", r.status, r.text)
	}
	a.count(0)
	w.switchAction("nina", "nina-notes.md", "read", true)
	told(t, w.request("dev", "nina", "nina-notes.md", "read", period("1m")), "waiting", "Access request not approved yet.")
	a.count(1)
	w.waitingFor("nina", "dev", "nina-notes.md", "read")

	// The shell quits: stdin ends, and so does hop app.
	a.stdin.Close()
	select {
	case <-a.ended:
		if a.err != nil {
			t.Fatalf("hop app ended with %v", a.err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("hop app did not end with its stdin")
	}
	if strings.Contains(readFile(t, a.c.log), password) {
		t.Fatal("the password is in hop app's log")
	}
}
