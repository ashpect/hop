package client

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// Door is the local door (impl/21-contract.md, part 4.9): it serves the app
// on 127.0.0.1 and passes the app's calls on to the server as this device's
// owner, so the app needs no second sign in. Every call must come to
// 127.0.0.1:<port> by name, from the app's own origin, and every /api/ and
// /local/ call must carry the door's key in the X-Hop-Door header. The key is
// never a cookie: a browser sends a cookie of 127.0.0.1 to every port of it,
// so every other server there would get it.
type Door struct {
	Port       string // the port it listens on
	Secret     string // what hop open hands the browser; it works once, then the door makes a new one
	SecretFile string // where hop open reads Secret; "" keeps it in memory only
	Key        string // the app's key: made at hop run's start, held only in memory, handed out by /open
	Settings   Settings
	Config     Config                                          // this device on its server; Change server replaces it
	API        *API                                            // the server, and this device's credential; Change server replaces it
	Open       func(target string) error                       // opens a folder or an address on this Mac
	Exec       func(ctx context.Context, args ...string) error // runs the Claude Code CLI
	Moved      func()                                          // the device is on a new server: hop run goes on there
	App        bool                                            // the door of hop app, which also signs this Mac in
	SignedIn   func()                                          // hop app: POST /local/v1/setup set this Mac up

	mu       sync.Mutex // agents.json, Secret, Config, API, Settings.Folder, the state and the change of server
	state    string     // hop app: "busy", "setup", or "" once it runs
	message  string     // hop app in setup: why it signs in again
	setupMu  sync.Mutex // one sign in at a time
	agentMu  sync.Mutex // one Connect or Disconnect at a time
	change   serverChange
	stopWait context.CancelFunc // stops a change that waits for the owner; nil once it cannot be stopped
}

// folder is the hop folder; hop app's sign in may set it.
func (d *Door) folder() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Settings.Folder
}

// setState is hop app's state: "busy", "setup" with why, or "" once it runs.
func (d *Door) setState(state, message string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.state, d.message = state, message
}

// server is the server this device is on now, and its credential there.
func (d *Door) server() (Config, *API) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Config, d.API
}

const keyHeader = "X-Hop-Door"

// openPage hands the app the door's key and goes on to the app. The app keeps
// the key in its own origin's storage, which no page on another port can read.
const openPage = `<!doctype html><meta charset="utf-8"><title>hop</title>` +
	`<script>localStorage.setItem("hop_door", %q); location.replace("/");</script>` + "\n"

// Handler answers every call to the door.
func (d *Door) Handler() http.Handler {
	proxy := d.proxy()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		self := "127.0.0.1:" + d.Port
		if r.Host != self {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		// A call that changes something must name the app's origin; a read that
		// names another origin is refused too.
		origin := r.Header.Get("Origin")
		if (origin != "" || (r.Method != http.MethodGet && r.Method != http.MethodHead)) && origin != "http://"+self {
			http.Error(w, "wrong origin", http.StatusForbidden)
			return
		}
		p := r.URL.Path
		switch {
		case p == "/open":
			if r.Method != http.MethodGet || !d.useSecret(r.URL.Query().Get("k")) {
				http.Error(w, "run hop open to open hop", http.StatusForbidden)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, openPage, d.Key)
		case strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, "/local/"):
			if !same(r.Header.Get(keyHeader), d.Key) {
				http.Error(w, "run hop open to open hop", http.StatusUnauthorized)
				return
			}
			d.mu.Lock()
			state := d.state
			d.mu.Unlock()
			own := r.Method+" "+p == "GET /local/v1/status" || r.Method+" "+p == "POST /local/v1/setup"
			switch {
			case state == "busy" && !own:
				http.Error(w, "hop is already running on this Mac", http.StatusConflict)
			case state == "setup" && !own:
				http.Error(w, "hop is not set up on this Mac yet", http.StatusConflict)
			case path.Clean(p) != p:
				http.NotFound(w, r)
			case strings.HasPrefix(p, "/local/"):
				d.local(w, r)
			case !strings.HasPrefix(p, "/api/v1/") || strings.HasPrefix(p, "/api/v1/client/"):
				http.NotFound(w, r)
			default:
				proxy.ServeHTTP(w, r)
			}
		default:
			d.static(w, r)
		}
	})
}

func same(a, b string) bool {
	return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// useSecret checks what hop open handed the browser. A right secret works
// once: the door makes a new one at once for the next hop open, so an address
// left in the browser's history opens nothing.
func (d *Door) useSecret(k string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !same(k, d.Secret) {
		return false
	}
	d.Secret = randomHex(32)
	if d.SecretFile != "" {
		if err := writePrivate(d.SecretFile, []byte(d.Secret+"\n")); err != nil {
			slog.Warn("the door's new secret could not be kept, so hop open works again after a new hop run", "err", err)
		}
	}
	return true
}

// proxy passes a call on to the server with the same method, path, query and
// body, as this device's owner. The browser's own credentials and cookies, and
// the door's key, never leave this Mac, and the server's reply comes back as
// it is, without the server's CORS headers.
func (d *Door) proxy() *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			_, api := d.server()
			target, _ := url.Parse(api.Base)
			pr.SetURL(target)
			for _, h := range []string{"Authorization", "Cookie", "Origin", "Referer", keyHeader} {
				pr.Out.Header.Del(h)
			}
			pr.Out.Header.Set("Authorization", "Bearer "+api.Token)
		},
		ModifyResponse: func(resp *http.Response) error {
			for k := range resp.Header {
				if strings.HasPrefix(k, "Access-Control-") {
					resp.Header.Del(k)
				}
			}
			resp.Header.Del("Set-Cookie")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "the hop server cannot be reached", http.StatusBadGateway)
		},
	}
}

// static serves the built app. A path that is not a file gets index.html,
// so the app's own addresses work.
func (d *Door) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	index := filepath.Join(d.Settings.App, "index.html")
	if _, err := os.Stat(index); err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "The app is not installed.")
		return
	}
	file := filepath.Join(d.Settings.App, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
	if info, err := os.Stat(file); err != nil || info.IsDir() {
		file = index
	}
	if file == index {
		// The page names the build's hashed files: a browser must ask again
		// each time, or it keeps an old app after the app is updated.
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, file)
}

// The door's own routes.
func (d *Door) local(w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.URL.Path {
	case "GET /local/v1/status":
		d.mu.Lock()
		state, message := d.state, d.message
		d.mu.Unlock()
		switch state {
		case "busy":
			writeJSON(w, http.StatusOK, map[string]any{"app": true, "busy": true})
		case "setup":
			kept, _ := LoadConfig(d.Settings.Home)
			folder, _ := chooseFolder(d.folder(), kept.Folder)
			writeJSON(w, http.StatusOK, map[string]any{"app": true, "setup": true, "server": cmp.Or(kept.Server, defaultServer),
				"hop_folder": folder, "message": message})
		default:
			writeJSON(w, http.StatusOK, d.status(r.Context()))
		}
	case "POST /local/v1/setup":
		var body setupRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.setup(r.Context(), body); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, d.status(r.Context()))
	case "POST /local/v1/agents/connect", "POST /local/v1/agents/disconnect":
		var body struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if body.ID != "claude-code" {
			http.Error(w, "unknown agent", http.StatusBadRequest)
			return
		}
		var err error
		d.agentMu.Lock()
		if strings.HasSuffix(r.URL.Path, "/connect") {
			err = d.connect(r.Context())
		} else {
			err = d.disconnect(r.Context())
		}
		d.agentMu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, d.status(r.Context()))
	case "POST /local/v1/open-folder":
		folder := d.folder()
		if _, err := os.Stat(folder); err != nil {
			http.Error(w, "The hop folder is missing: "+folder+". Put it back, or make an empty folder there to take its resources away.", http.StatusConflict)
			return
		}
		if err := d.Open(folder); err != nil {
			http.Error(w, "the hop folder could not be opened", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "opened"})
	case "GET /local/v1/server/change":
		writeJSON(w, http.StatusOK, d.changeNow())
	case "POST /local/v1/server/change":
		var body struct {
			Server string `json:"server"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.changeServer(body.Server); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, d.changeNow())
	case "POST /local/v1/server/stop":
		writeJSON(w, http.StatusOK, d.stopChange())
	default:
		http.NotFound(w, r)
	}
}

type localStatus struct {
	Server    string       `json:"server"`
	Username  string       `json:"username"`
	Device    localDevice  `json:"device"`
	HopFolder string       `json:"hop_folder"`
	Agents    []localAgent `json:"agents"`
	App       bool         `json:"app,omitempty"` // the door of hop app
}

type localDevice struct {
	ID    string `json:"id"`
	Ident string `json:"ident"`
	Name  string `json:"name"`
}

type localAgent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Found     bool   `json:"found"`
	Connected bool   `json:"connected"`
}

// status is GET /local/v1/status: the app runs through the client.
func (d *Door) status(ctx context.Context) localStatus {
	cfg, api := d.server()
	st := localStatus{Server: cfg.Server, Username: cfg.Username, HopFolder: d.folder(), App: d.App,
		Device: localDevice{ID: cfg.DeviceID, Ident: cfg.Ident, Name: cfg.Name}}
	var me wire.ClientMe
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := api.Call(ctx, "GET", "/api/v1/client/me", nil, &me); err == nil {
		st.Username = me.Owner.Username
		st.Device = localDevice{ID: me.Device.ID, Ident: me.Device.Ident, Name: me.Device.Name}
	}
	_, err := agent.FindClaude(d.Settings.ClaudeBin)
	st.Agents = []localAgent{{ID: "claude-code", Name: "Claude Code", Found: err == nil, Connected: d.keyID() != ""}}
	return st
}

// entryNames are the names hop's entry in Claude Code may take, in order.
var entryNames = []string{"hop", "hop-2", "hop-3", "hop-4", "hop-5"}

// connect adds hop to Claude Code with an API key of its own, so the owner's
// agent can send requests through hop. The entry is named hop. A server of
// that name that this client did not add is the owner's: it is left as it
// is, and hop's entry takes the next free name.
func (d *Door) connect(ctx context.Context) error {
	bin, err := agent.FindClaude(d.Settings.ClaudeBin)
	if err != nil {
		return err
	}
	if id, name := d.entry(); id != "" || name != "" { // connected already: one entry, one key
		if err := d.disconnect(ctx); err != nil {
			return err
		}
	}
	cfg, api := d.server()
	var key struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if _, err := api.Call(ctx, "POST", "/api/v1/keys", map[string]string{"label": "Claude Code on " + cfg.Name}, &key); err != nil {
		return fmt.Errorf("could not make a key for Claude Code: %w", err)
	}
	name := ""
	for _, n := range entryNames {
		err = d.Exec(ctx, bin, "mcp", "add", "--transport", "http", "--scope", "user", n,
			strings.TrimRight(cfg.Server, "/")+"/mcp", "--header", "Authorization: Bearer "+key.Key)
		if err == nil {
			name = n
			break
		}
		if !strings.Contains(err.Error(), "already exists") {
			break
		}
	}
	if name == "" {
		api.Call(ctx, "POST", "/api/v1/keys/revoke", map[string]string{"id": key.ID}, nil)
		return fmt.Errorf("Claude Code could not add hop: %w", err)
	}
	if err := d.saveEntry(key.ID, name); err != nil {
		return err
	}
	slog.Info("Claude Code is connected", "as", name)
	return d.report(ctx, "connected")
}

// disconnect takes hop's own entry out of Claude Code and stops its key. An
// entry this client did not add is never touched.
func (d *Door) disconnect(ctx context.Context) error {
	id, name := d.entry()
	if id != "" { // the key first: if it cannot be stopped, nothing has changed
		_, api := d.server()
		if _, err := api.Call(ctx, "POST", "/api/v1/keys/revoke", map[string]string{"id": id}, nil); err != nil {
			return fmt.Errorf("could not stop Claude Code's key: %w", err)
		}
	}
	if bin, err := agent.FindClaude(d.Settings.ClaudeBin); err == nil && name != "" {
		d.Exec(ctx, bin, "mcp", "remove", "--scope", "user", name)
		name = ""
	}
	if err := d.saveEntry("", name); err != nil { // a name left: its entry is still to remove
		return err
	}
	return d.report(ctx, "not connected")
}

// report tells the server whether Claude Code is connected on this device (contract 4.5).
func (d *Door) report(ctx context.Context, state string) error {
	_, api := d.server()
	_, err := api.Call(ctx, "PUT", "/api/v1/client/agents", wire.AgentsRequest{Agents: []wire.Agent{{Name: "Claude Code", State: state}}}, nil)
	return err
}

// agents.json keeps what connect added to Claude Code: the id of its key, to
// stop it on disconnect, and the name of its entry, to remove that one only.
func (d *Door) keyID() string {
	id, _ := d.entry()
	return id
}

// entry is the key id and the entry name of a connected Claude Code, or two
// empty strings. An agents.json from before names were kept means "hop".
func (d *Door) entry() (keyID, name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return readEntry(d.Settings.Home)
}

func readKeyID(home string) string {
	id, _ := readEntry(home)
	return id
}

func readEntry(home string) (keyID, name string) {
	var m map[string]struct {
		KeyID string `json:"key_id"`
		Name  string `json:"name"`
	}
	data, _ := os.ReadFile(filepath.Join(home, "agents.json"))
	json.Unmarshal(data, &m)
	e := m["claude-code"]
	return e.KeyID, e.Name
}

func (d *Door) saveEntry(id, name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := map[string]map[string]string{}
	if id != "" || name != "" {
		m["claude-code"] = map[string]string{"key_id": id, "name": name}
	}
	data, _ := json.Marshal(m)
	return writePrivate(filepath.Join(d.Settings.Home, "agents.json"), data)
}

// runCLI runs the Claude Code CLI for connect and disconnect.
func runCLI(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	if err != nil {
		if line := firstLine(string(out)); line != "" {
			return errors.New(line)
		}
	}
	return err
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// openOnMac opens a folder in Finder, or an address in the browser. Tests
// replace it: they never open anything on this Mac.
var openOnMac = func(target string) error {
	return exec.Command("/usr/bin/open", target).Run()
}
