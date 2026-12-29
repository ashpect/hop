package client

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// Door is the local door (docs/internals.md, part 4.9): it serves the app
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
	Config     Config                                                        // this device on its server; Change server replaces it
	API        *API                                                          // the server, and this device's credential; Change server replaces it
	Open       func(target string) error                                     // opens a folder or an address on this Mac
	Exec       func(ctx context.Context, stdin string, args ...string) error // runs the Claude Code CLI
	Moved      func()                                                        // the device is on a new server: hop run goes on there
	App        bool                                                          // the door of hop app, which also signs this Mac in
	SignedIn   func()                                                        // hop app: POST /local/v1/setup set this Mac up
	Given      bool                                                          // HOP_FOLDER or --folder named the hop folder, so a move would not last

	mu       sync.Mutex         // agents.json, Secret, Config, API, Settings.Folder, the state, picked, endWork, work, adds, suggests, looked, the change of server and the newest release
	state    string             // hop app: "busy", "setup", "folder" (signed in, no hop folder yet), or "" once it runs
	message  string             // hop app in setup: why it signs in again
	picked   string             // hop app in folder: the folder the owner picked for step 2; a restart forgets it
	ended    bool               // hop app: a sign out ended the work; the loop reads it
	latest   string             // hop app: the newest release of Hop for Mac GitHub named, such as "1.0.210"; "" until known
	inView   chan struct{}      // hop app: the app read the status, which it does each minute while its window is in view
	setupMu  sync.Mutex         // one sign in, choice of folder or sign out at a time
	agentMu  sync.Mutex         // one Connect or Disconnect at a time
	runs     sync.RWMutex       // each run holds it for reading; a move of the hop folder takes it whole
	endWork  context.CancelFunc // hop app: stops the work that runs now
	change   serverChange
	stopWait context.CancelFunc // stops a change that waits for the owner; nil once it cannot be stopped
	// hop app in setup: a sign in in the browser, waiting or failed. Never the
	// change of server, which Settings shows.
	browser     serverChange
	stopBrowser context.CancelFunc    // stops it while it starts or waits for the owner; nil once it cannot be stopped
	watcher     *Watcher              // the watcher of the work, for a look at once and the server's ids; nil before the first
	watcherAPI  *API                  // the server that watcher registers with
	copies      map[string]bool       // the hidden names in the hop folder of the copies that run now
	work        context.Context       // the work that runs now; it ends with a sign out, a Change server or a quit
	adds        map[string]adding     // integrations.go: the last click on an app, by device id and connector
	suggests    map[string]suggestion // suggest.go: what Claude Code suggested for an app, by the same
	lookMu      sync.Mutex            // one look at Claude Code's connectors at a time
	looked      connectorLook         // the last one
}

// folder is the hop folder; hop app's sign in may set it.
func (d *Door) folder() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Settings.Folder
}

// setState is hop app's state: "busy", "setup" with why, "folder", or "" once it runs.
func (d *Door) setState(state, message string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.state, d.message = state, message
}

func (d *Door) stateNow() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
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
			if r.URL.Query().Get("as") == "json" { // hop CLI: the key itself, for the one command that asked
				writeJSON(w, http.StatusOK, map[string]string{"key": d.Key})
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, openPage, d.Key)
		case strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, "/local/"):
			if !same(r.Header.Get(keyHeader), d.Key) {
				http.Error(w, "run hop open to open hop", http.StatusUnauthorized)
				return
			}
			state, route := d.stateNow(), r.Method+" "+p
			own := route == "GET /local/v1/status" || route == "POST /local/v1/setup" ||
				(state == "folder" && (route == "POST /local/v1/setup/folder" || route == "POST /local/v1/setup/folder/choose")) ||
				(state == "setup" && route == "POST /local/v1/setup/browser") ||
				// Stop waiting a moment after the browser approved: the status moves the app on
				((state == "setup" || state == "folder") && route == "POST /local/v1/setup/browser/stop")
			switch {
			case state == "busy" && !own:
				http.Error(w, "hop is already running on this Mac", http.StatusConflict)
			case (state == "setup" || state == "folder") && !own:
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
		select {
		case d.inView <- struct{}{}:
		default: // nobody waits for it: watchReleases looked a moment ago
		}
		writeJSON(w, http.StatusOK, d.statusNow(r.Context()))
	case "POST /local/v1/setup":
		var body setupRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		ctx, cancel := toTheEnd(r)
		defer cancel()
		if status, err := d.setup(ctx, body); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, d.statusNow(r.Context()))
	case "POST /local/v1/setup/browser":
		var body struct {
			Server string `json:"server"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.startBrowser(body.Server); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, d.statusNow(r.Context()))
	case "POST /local/v1/setup/browser/stop":
		d.stopBrowserSignIn()
		writeJSON(w, http.StatusOK, d.statusNow(r.Context()))
	case "POST /local/v1/setup/folder":
		if status, err := d.useFolder(); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, d.status(r.Context()))
	case "POST /local/v1/setup/folder/choose":
		var body struct {
			Folder string `json:"folder"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.pickFolder(body.Folder); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, d.statusNow(r.Context()))
	case "POST /local/v1/welcome/done":
		d.mu.Lock()
		cfg := d.Config
		cfg.Welcome = false
		err := SaveConfig(d.Settings.Home, cfg)
		if err == nil {
			d.Config = cfg
		}
		d.mu.Unlock()
		if err != nil {
			slog.Warn("config.json could not be written", "err", err)
			http.Error(w, "This Mac could not keep it.", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, d.status(r.Context()))
	case "POST /local/v1/signout":
		ctx, cancel := toTheEnd(r)
		defer cancel()
		if status, err := d.signOut(ctx); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "signed out"})
	case "POST /local/v1/folder/move":
		var body struct {
			To string `json:"to"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.moveFolder(body.To); err != nil {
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
		ctx, cancel := toTheEnd(r)
		defer cancel()
		var err error
		d.agentMu.Lock()
		if strings.HasSuffix(r.URL.Path, "/connect") {
			err = d.connect(ctx)
		} else {
			err = d.disconnect(ctx)
		}
		d.agentMu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, d.status(r.Context()))
	case "POST /local/v1/links", "POST /local/v1/copy":
		var body struct {
			Folder string `json:"folder"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		do, done := d.link, "linked"
		if r.URL.Path == "/local/v1/copy" {
			do, done = d.copyIn, "copied"
		}
		name, status, err := do(r.Context(), body.Folder)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": done, "name": name})
	case "GET /local/v1/integrations":
		list, status, err := d.integrations(r.Context())
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"integrations": list})
	case "POST /local/v1/integrations/add":
		var body struct {
			ID    string   `json:"id"`
			On    []string `json:"on"`
			Value string   `json:"value"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.addIntegration(r.Context(), body.ID, body.On, body.Value); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "adding"})
	case "POST /local/v1/integrations/suggest", "POST /local/v1/integrations/suggest/stop":
		var body struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		do, done := d.suggest, "looking"
		if strings.HasSuffix(r.URL.Path, "/stop") {
			do, done = d.stopSuggest, "stopped"
		}
		if status, err := do(r.Context(), body.ID); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": done})
	case "POST /local/v1/claude/clear":
		var body struct {
			Words string `json:"words"`
			About string `json:"about"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		words, status, err := d.clearWords(r.Context(), body.Words, body.About)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"words": words})
	case "POST /local/v1/claude/open":
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.openClaude(body.Text); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "opened"})
	case "POST /local/v1/links/remove":
		var body struct {
			ResourceID string `json:"resource_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if status, err := d.unlink(r.Context(), body.ResourceID); err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "unlinked"})
	case "POST /local/v1/open-folder":
		folder := d.folder()
		if _, err := os.Stat(folder); err != nil {
			http.Error(w, missingWords(folder), http.StatusConflict)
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

// toTheEnd is the context of a call that changes Claude Code: neither a page
// that goes away nor a quit (settle) stops the CLI in the middle, since an entry
// that is there and nobody names is never removed.
func toTheEnd(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
}

// settle ends a hop that quits: what changes Claude Code now (Connect,
// Disconnect, a sign out, a Change server) goes to its end, and nothing new
// starts.
//
// ponytail: Hop.app kills hop 5 seconds after a quit, so calls of the CLI that
// take longer than 4 seconds together are still cut off.
func (d *Door) settle() {
	for end := time.Now().Add(4 * time.Second); !d.agentMu.TryLock() && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
}

// statusNow is GET /local/v1/status in hop app's state now. Each state's
// status has "latest" once hop app knows the newest Hop.
func (d *Door) statusNow(ctx context.Context) any {
	d.mu.Lock()
	state, message, latest := d.state, d.message, d.latest
	d.mu.Unlock()
	var st map[string]any
	switch state {
	case "busy":
		st = map[string]any{"app": true, "busy": true}
	case "setup":
		st = d.setupStatus(message)
	case "folder":
		st = d.folderStatus(message)
	default:
		return d.status(ctx)
	}
	if latest != "" {
		st["latest"] = latest
	}
	return st
}

// missingWords is said when the hop folder itself is not there.
func missingWords(folder string) string {
	return "The hop folder is missing: " + folder + ". Put it back, or make an empty folder there to take its resources away."
}

// moveFolder is POST /local/v1/folder/move: the hop folder itself moves into
// to, with its name. Its items keep their names, so the server's list, its
// switches and grants stay as they are.
func (d *Door) moveFolder(to string) (int, error) {
	if d.Given {
		return http.StatusConflict, errors.New("hop was started with its folder given (HOP_FOLDER or --folder). Change it there.")
	}
	if info, err := os.Stat(to); !filepath.IsAbs(to) || err != nil || !info.IsDir() {
		return http.StatusBadRequest, errors.New("Choose a folder on this Mac.")
	}
	to = filepath.Clean(to)
	if !d.runs.TryLock() { // and no run starts until the folder is in its new place
		return http.StatusConflict, errors.New("A request is running right now. Try again in a moment.")
	}
	defer d.runs.Unlock()
	folder := d.folder()
	name := filepath.Base(folder)
	dest := filepath.Join(to, name)
	keptOut := errors.New("macOS does not let hop move its folder to " + to + ". Allow it in System Settings, Privacy & Security, Files and Folders, then try again.")
	if _, err := os.Stat(folder); err != nil {
		return http.StatusConflict, errors.New(missingWords(folder))
	}
	switch _, err := os.Lstat(dest); {
	case to == folder || strings.HasPrefix(to, folder+string(filepath.Separator)):
		return http.StatusBadRequest, errors.New("The hop folder cannot go inside itself.")
	case to == filepath.Dir(folder):
		return http.StatusBadRequest, errors.New("The hop folder is there already.")
	case slices.ContainsFunc(d.links(), func(l Link) bool { return under(to, l.Folder) }): // a linked folder would share it whole
		return http.StatusBadRequest, errors.New("That place is in a linked folder. Choose a place outside it.")
	case err == nil:
		return http.StatusConflict, fmt.Errorf("There is a %s in %s already. Choose another place.", name, to)
	case errors.Is(err, fs.ErrPermission):
		return http.StatusConflict, keptOut
	}
	if err := os.Rename(folder, dest); errors.Is(err, syscall.EXDEV) {
		return http.StatusConflict, errors.New("hop can move its folder only on the same disk.")
	} else if errors.Is(err, fs.ErrPermission) {
		return http.StatusConflict, keptOut
	} else if err != nil {
		slog.Warn("the hop folder could not be moved", "err", err)
		return http.StatusInternalServerError, errors.New("The hop folder could not be moved.")
	}
	d.mu.Lock() // the config as it is now: a sign out may have changed it since
	cfg := d.Config
	cfg.Folder = dest
	err := SaveConfig(d.Settings.Home, cfg)
	if err == nil {
		d.Config, d.Settings.Folder = cfg, dest
	}
	d.mu.Unlock()
	if err != nil {
		slog.Warn("the new place of the hop folder could not be kept in config.json", "err", err)
		if err := os.Rename(dest, folder); err != nil {
			slog.Error("the hop folder could not be moved back", "hop_folder", dest, "err", err)
		}
		return http.StatusInternalServerError, errors.New("This Mac could not keep the new place of the hop folder. Nothing has changed.")
	}
	slog.Info("the hop folder moved", "from", folder, "to", dest)
	if d.Moved != nil {
		d.Moved() // the watcher and the runner go on there
	}
	return http.StatusOK, nil
}

type localStatus struct {
	Server    string       `json:"server"`
	Username  string       `json:"username"`
	Device    localDevice  `json:"device"`
	HopFolder string       `json:"hop_folder"`
	Agents    []localAgent `json:"agents"`
	Links     []localLink  `json:"links"`             // the linked folders, with their places: only for the owner's own app
	App       bool         `json:"app,omitempty"`     // the door of hop app
	Welcome   bool         `json:"welcome,omitempty"` // hop app: the first run's last steps are still to show
	Latest    string       `json:"latest,omitempty"`  // hop app: the newest release of Hop for Mac, such as "1.0.210"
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
	st := localStatus{Server: cfg.Server, Username: cfg.Username, HopFolder: d.folder(), App: d.App, Welcome: cfg.Welcome, Latest: d.latestNow(),
		Device: localDevice{ID: cfg.DeviceID, Ident: cfg.Ident, Name: cfg.Name}, Links: d.linkList()}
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
		if err := d.disconnect(ctx); err != nil && d.keyID() != "" { // its key could not be stopped
			return err
		}
	}
	names := entryNames
	if _, left := d.entry(); left != "" { // this client's own could not be taken out: never a second beside it
		names = []string{left}
	}
	cfg, api := d.server()
	var key struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if _, err := api.Call(ctx, "POST", "/api/v1/keys", map[string]string{"label": "Claude Code on " + cfg.Name}, &key); err != nil {
		return fmt.Errorf("could not make a key for Claude Code: %w", err)
	}
	// The key goes in on stdin: anyone on this computer can read a command line.
	entry, _ := json.Marshal(map[string]any{"type": "http", "url": strings.TrimRight(cfg.Server, "/") + "/mcp",
		"headers": map[string]string{"Authorization": "Bearer " + key.Key}})
	name := ""
	for _, n := range names {
		err = d.Exec(ctx, string(entry), bin, "mcp", "add-json", "--scope", "user", n, "-")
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
	d.ensureDevice(ctx)
	return d.report(ctx, "connected")
}

// deviceNames are the names hop-device may take in Claude Code, in order.
var deviceNames = []string{"hop-device", "hop-device-2", "hop-device-3", "hop-device-4", "hop-device-5"}

// ensureDevice makes sure Claude Code has hop-device: the MCP server hop mcp
// of this hop binary, with this client's own home and hop folder, through
// which Claude Code proposes custom resources (contract 6.10). An entry this
// client did not add is never touched. The caller holds agentMu.
func (d *Door) ensureDevice(ctx context.Context) {
	bin, err := agent.FindClaude(d.Settings.ClaudeBin)
	if err != nil {
		return
	}
	if d.folder() == "" { // hop app before its hop folder: the start check adds it later
		return
	}
	exe, err := hopExe()
	home, herr := filepath.Abs(d.Settings.Home)
	folder, ferr := filepath.Abs(d.folder())
	if err = errors.Join(err, herr, ferr); err != nil {
		slog.Warn("Claude Code could not add hop-device; custom resources cannot be set up from Claude Code", "err", err)
		return
	}
	env := []string{"-e", "HOP_CLIENT_HOME=" + home, "-e", "HOP_FOLDER=" + folder}
	own := d.ownSettings()
	for _, kv := range own {
		env = append(env, "-e", kv)
	}
	want := agentEntry{DeviceExe: exe, DeviceHome: home, DeviceFolder: folder, DeviceEnv: strings.Join(own, " ")}
	e := d.agentEntry()
	if want.DeviceName = e.DeviceName; e.DeviceName != "" && want.device() == e.device() {
		return
	}
	// A quit must not stop Claude Code between writing its entry and agents.json
	// naming it: an entry nobody names is never removed. runCLI caps each call.
	ctx = context.WithoutCancel(ctx)
	d.removeDevice(ctx) // it moved: the entry this client added goes first
	names := deviceNames
	if left := d.agentEntry().DeviceName; left != "" { // as in connect
		names = []string{left}
	}
	for _, n := range names {
		args := append([]string{bin, "mcp", "add", "--transport", "stdio", "--scope", "user", n}, env...)
		err = d.Exec(ctx, "", append(args, "--", exe, "mcp")...)
		if err == nil {
			want.DeviceName = n
			if err = d.saveDevice(want); err == nil {
				slog.Info("Claude Code has hop-device", "as", n)
				return
			}
			break
		}
		if !strings.Contains(err.Error(), "already exists") {
			break
		}
	}
	slog.Warn("Claude Code could not add hop-device; custom resources cannot be set up from Claude Code", "err", err)
}

// configDirKey hands this client's CLAUDE_CONFIG_DIR to hop mcp. It has a name
// of hop's, since hop mcp must never take the one of the Claude Code session
// that started it.
const configDirKey = "HOP_CLAUDE_CONFIG_DIR"

// ownSettings are the settings of a run that this client was started with
// and that are not the defaults: hop mcp tries a draft as this client runs it.
func (d *Door) ownSettings() []string {
	s, usual := d.Settings, FromEnv(func(string) string { return "" })
	var own []string
	if s.ClaudeBin != usual.ClaudeBin {
		bin, err := agent.FindClaude(s.ClaudeBin)
		if abs, aerr := filepath.Abs(bin); err == nil && aerr == nil {
			own = append(own, "HOP_CLAUDE_BIN="+abs)
		}
	}
	if s.Model != "" && s.Model != usual.Model {
		own = append(own, "HOP_CLAUDE_MODEL="+s.Model)
	}
	if !s.Sandbox {
		own = append(own, "HOP_SANDBOX=off")
	}
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" { // another sign in than ~/.claude's
		own = append(own, configDirKey+"="+dir)
	}
	return own
}

// removeDevice takes hop-device out of Claude Code, when this client added it.
// One that may still be there keeps its name, and no more: the next Connect or
// start of hop makes it again.
func (d *Door) removeDevice(ctx context.Context) error {
	name := d.agentEntry().DeviceName
	if name == "" {
		return nil
	}
	err := d.takeOut(ctx, name)
	if err != nil {
		slog.Warn("hop-device could not be taken out of Claude Code", "err", err)
		return errors.Join(err, d.saveDevice(agentEntry{DeviceName: name}))
	}
	return d.saveDevice(agentEntry{})
}

// takeOut removes an entry this client added from Claude Code. An error
// means that it may be there still: its name is kept, to remove it later.
func (d *Door) takeOut(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	bin, err := agent.FindClaude(d.Settings.ClaudeBin)
	if err != nil {
		return err
	}
	err = d.Exec(ctx, "", bin, "mcp", "remove", "--scope", "user", name)
	if err == nil || strings.HasPrefix(err.Error(), "No ") && strings.Contains(err.Error(), "MCP server") { // the owner removed it
		return nil
	}
	return fmt.Errorf("Claude Code could not remove %s: %w", name, err)
}

// disconnect takes hop's own entry out of Claude Code and stops its key. An
// entry this client did not add is never touched.
func (d *Door) disconnect(ctx context.Context) error {
	id, name := d.entry()
	if id != "" { // the key first: if it cannot be stopped, nothing has changed
		_, api := d.server()
		_, err := api.Call(ctx, "POST", "/api/v1/keys/revoke", map[string]string{"id": id}, nil)
		var he *HTTPError
		if err != nil && !(errors.As(err, &he) && he.Status == http.StatusNotFound) { // a 404: this account has no such key
			return fmt.Errorf("could not stop Claude Code's key: %w", err)
		}
	}
	left := d.removeDevice(ctx) // before the http entry, which goes last
	if err := d.takeOut(ctx, name); err == nil {
		name = ""
	} else {
		left = err
	}
	if err := d.saveEntry("", name); err != nil { // a name left: its entry is still to remove
		return err
	}
	if err := d.report(ctx, "not connected"); err != nil {
		return err
	}
	if _, err := agent.FindClaude(d.Settings.ClaudeBin); err != nil {
		return nil // no Claude Code that could hold them
	}
	return left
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
	e := readAgent(home)
	return e.KeyID, e.Name
}

// agentEntry is Claude Code's entry in agents.json: the http entry of
// Connect, and hop-device with what it runs.
type agentEntry struct {
	KeyID        string `json:"key_id"`
	Name         string `json:"name"`
	DeviceName   string `json:"device_name,omitempty"`
	DeviceExe    string `json:"device_exe,omitempty"`
	DeviceHome   string `json:"device_home,omitempty"`
	DeviceFolder string `json:"device_folder,omitempty"`
	DeviceEnv    string `json:"device_env,omitempty"` // ownSettings, joined with a space
}

// device is the hop-device part of an entry.
func (e agentEntry) device() agentEntry {
	e.KeyID, e.Name = "", ""
	return e
}

var saidAgents sync.Once

func readAgent(home string) agentEntry {
	var m map[string]agentEntry
	data, err := os.ReadFile(filepath.Join(home, "agents.json"))
	if err == nil {
		err = json.Unmarshal(data, &m)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		saidAgents.Do(func() { // it is read at each look of the app
			slog.Warn("agents.json cannot be read: hop does not know its entries in Claude Code any more", "err", err)
		})
	}
	return m["claude-code"]
}

func (d *Door) agentEntry() agentEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	return readAgent(d.Settings.Home)
}

// saveEntry keeps the http entry's key id and name; hop-device's keys stay.
func (d *Door) saveEntry(id, name string) error {
	return d.saveAgent(func(e *agentEntry) { e.KeyID, e.Name = id, name })
}

// saveDevice keeps hop-device's name and what it runs; an empty entry for none.
func (d *Door) saveDevice(dev agentEntry) error {
	return d.saveAgent(func(e *agentEntry) { dev.KeyID, dev.Name = e.KeyID, e.Name; *e = dev })
}

func (d *Door) saveAgent(change func(*agentEntry)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := readAgent(d.Settings.Home)
	change(&e)
	m := map[string]agentEntry{}
	if e != (agentEntry{}) {
		m["claude-code"] = e
	}
	data, _ := json.Marshal(m)
	return writePrivate(filepath.Join(d.Settings.Home, "agents.json"), data)
}

// runCLI runs the Claude Code CLI for connect and disconnect.
func runCLI(ctx context.Context, stdin string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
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

// openOnMac opens a folder in Finder, or an address in the browser. Off a Mac
// it asks the desktop, and opens nothing where there is none: on a server the
// address is only printed. Tests replace it: they never open anything on this Mac.
var openOnMac = func(target string) error {
	if goos == "darwin" {
		return exec.Command("/usr/bin/open", target).Run()
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("this computer has no desktop to open it on")
	}
	cmd := exec.Command("xdg-open", target)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // not waited for: some openers stay until the browser closes
	return nil
}

// OpenHere opens an address on this device, for hop init and hop open.
func OpenHere(target string) error { return openOnMac(target) }
