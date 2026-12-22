package client

// hop app is the client inside Hop.app (03-client-execution.md, "Hop's macOS
// client"). The app's shell starts it, shows its door in a window, and reads
// its events on stdout. Unlike hop run it starts before this Mac is set up:
// the owner signs in through the door itself (POST /local/v1/setup).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
)

// defaultServer is the server the sign in offers when this Mac kept none.
const defaultServer = "https://hop.ashpect.me"

// removedWords is why hop app asks to sign in again.
const removedWords = "This device was removed, or its sign in ended. Sign in again."

var (
	waitEvery = 5 * time.Second  // how often hop app counts what waits on the owner
	olderDoor = "127.0.0.1:3941" // the door of a hop run from before the lock; tests move it
	turnEvery = time.Second      // how often a busy hop app tries again
)

// App is hop app: the door from the start, the sign in when this Mac is not
// set up, then the same work as hop run, until ctx ends or stdin reaches its
// end (the shell quit). Its events go to out, one JSON object a line.
func App(ctx context.Context, s Settings, stdin io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { io.Copy(io.Discard, stdin); cancel() }()
	ev := &events{w: out}

	ln, err := listenLoopback(s.Door)
	if err != nil {
		return err
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	moved, signedIn := make(chan struct{}, 1), make(chan struct{}, 1)
	// No SecretFile: hop open does not find this door; the shell is handed its address.
	door := &Door{Port: port, Secret: randomHex(32), Key: randomHex(32), Settings: s, API: &API{}, Open: opener(s), Exec: runCLI,
		Moved: kick(moved), App: true, SignedIn: kick(signedIn), Given: s.Folder != "", state: "busy"}
	srv := &http.Server{Handler: door.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	if s.Update != "" { // only hop app asks for the newest Hop; hop run never does
		go door.watchReleases(ctx, s.Update)
	}
	defer door.stopChange()
	defer door.stopBrowserSignIn()
	told := false
	tellDoor := func() { // once, when the state is known: the page never shows a state that is not so
		if !told {
			told = true
			ev.send(map[string]any{"event": "door", "url": fmt.Sprintf("http://127.0.0.1:%s/open?k=%s", port, door.Secret)})
		}
	}

	// One hop at a time on this Mac: this one waits for the other to end.
	var unlock func()
	for older := false; ; {
		u, err := lockHome(s.Home)
		if err != nil {
			return err
		}
		if u != nil {
			if older = olderRun(s.Home, older); !older {
				unlock = u
				break
			}
			u()
		}
		if !told {
			tellDoor()
			ev.state("busy")
			slog.Info("another hop runs on this Mac; this one waits for it to end")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(turnEvery):
		}
	}
	defer unlock()

	runAgent, err := agentOf(s)
	if err != nil {
		return err
	}
	given := s.Folder // HOP_FOLDER or --folder; each sign in chooses from it again
	// setup: nobody is signed in; folder: signed in, with no hop folder yet;
	// "": it runs. A device the server no longer knows comes back from work
	// as ErrSignedOut.
	state, message := "setup", ""
	if cfg, err := LoadConfig(s.Home); err == nil {
		door.mu.Lock()
		door.Config, door.API = cfg, &API{Base: cfg.Server, Token: cfg.Token}
		door.mu.Unlock()
		state = "folder"
		if cfg.Folder != "" || given != "" {
			folder, err := s.folder(cfg.Folder)
			if err != nil {
				return err
			}
			door.mu.Lock()
			door.Settings.Folder = folder
			door.mu.Unlock()
			state = ""
		}
	}
	for {
		if state != "" {
			door.mu.Lock()
			door.Settings.Folder = given
			door.state, door.message = state, message
			door.mu.Unlock()
			tellDoor()
			ev.state("setup")
			for door.stateNow() != "" { // the sign in, then the hop folder
				select {
				case <-ctx.Done():
					return nil
				case <-signedIn:
				case <-moved: // a Change server the owner had approved before the device was removed
					door.mu.Lock()
					if door.Config.Token != "" && door.Config.Folder != "" { // not a kick left from a move of the hop folder
						door.Settings.Folder = door.Config.Folder // emptied above, for a sign in
						door.state, door.message = "", ""
					}
					door.mu.Unlock()
				}
			}
		}
		door.setState("", "")
		tellDoor()
		ev.state("running")

		round, endRound := context.WithCancel(ctx)
		door.mu.Lock()
		door.endWork = endRound // a sign out at the door stops the work at once
		door.mu.Unlock()
		polled := make(chan struct{})
		go func() {
			defer close(polled)
			for {
				if n, err := door.waiting(round); err == nil {
					ev.waiting(n)
				}
				select {
				case <-round.Done():
					return
				case <-time.After(waitEvery):
				}
			}
		}()
		err := work(round, s, door, moved, runAgent, func(first bool) {
			if first {
				cfg, _ := door.server()
				slog.Info("hop is running", "device", cfg.Ident, "hop_folder", door.folder(), "door", "http://"+ln.Addr().String(),
					"sandbox", s.Sandbox, "model", s.Model)
			} else {
				ev.state("running")
			}
		})
		endRound()
		<-polled
		ev.waiting(0)
		if ctx.Err() != nil {
			return nil
		}
		door.setupMu.Lock() // a sign out at the door ends first
		door.mu.Lock()
		out := door.ended
		door.ended = false
		if out { // and goes on in the state a sign in since then left, if any
			state, message = door.state, door.message
		}
		door.mu.Unlock()
		door.setupMu.Unlock()
		if out {
			continue
		}
		if !errors.Is(err, ErrSignedOut) {
			return err
		}
		slog.Warn("the server no longer knows this device; hop asks to sign in again")
		door.stopChange()
		state, message = "setup", removedWords
	}
}

// events are hop app's lines on stdout, for the shell.
type events struct {
	mu      sync.Mutex
	w       io.Writer
	counted int // the last count of what waits that was sent
}

func (e *events) send(v map[string]any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	json.NewEncoder(e.w).Encode(v)
}

func (e *events) state(s string) { e.send(map[string]any{"event": "state", "state": s}) }

// waiting sends the count only when it changed.
func (e *events) waiting(n int) {
	e.mu.Lock()
	same := n == e.counted
	e.counted = n
	e.mu.Unlock()
	if !same {
		e.send(map[string]any{"event": "waiting", "count": n})
	}
}

// waiting is how many things wait on the owner: requests, people who ask to
// connect, and what their agents ask to set up.
func (d *Door) waiting(ctx context.Context) (int, error) {
	_, api := d.server()
	var list struct {
		Requests    []json.RawMessage `json:"requests"`
		Connections []json.RawMessage `json:"connections"`
		Proposals   []json.RawMessage `json:"proposals"` // the agents' requests; none from an older server
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := api.Call(ctx, "GET", "/api/v1/requests", nil, &list)
	return len(list.Requests) + len(list.Connections) + len(list.Proposals), err
}

// lockHome takes <home>/lock, which hop run and hop app both hold while they
// run. It gives nil, and no error, when another hop holds it.
func lockHome(home string) (func(), error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(home, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

// olderRun says whether a hop run from before the lock runs with this home.
// Such a run keeps door-secret there and answers on olderDoor. Its secret
// opening that door proves it is this home's; proven, it is asked no more. A
// door-secret that opens nothing was left by a run that was killed.
func olderRun(home string, proven bool) bool {
	secret, err := os.ReadFile(filepath.Join(home, "door-secret"))
	if err != nil {
		return false
	}
	get := func(path string) (int, string) {
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + olderDoor + path)
		if err != nil {
			return 0, ""
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return resp.StatusCode, strings.TrimSpace(string(body))
	}
	if status, body := get("/local/v1/status"); status == http.StatusUnauthorized && body == "run hop open to open hop" {
		if proven {
			return true
		}
		if status, _ := get("/open?k=" + url.QueryEscape(strings.TrimSpace(string(secret)))); status == http.StatusOK {
			return true
		}
	}
	return false
}

// guarded are the folders of the home folder that macOS keeps an app out of
// until the owner allows it, in the words that name them.
var guarded = [][2]string{{"Desktop", "your Desktop"}, {"Documents", "your Documents folder"}, {"Downloads", "your Downloads folder"}}

// keptOut is said when macOS keeps hop out of folder. It names the place to
// allow in System Settings: the guarded folder it is in, else itself.
func keptOut(folder string) error {
	place := folder
	if home, err := os.UserHomeDir(); err == nil {
		for _, g := range guarded {
			if inside(folder, filepath.Join(home, g[0])) {
				place = g[1]
			}
		}
	}
	return errors.New("macOS does not let hop use " + place + ". Allow it in System Settings, Privacy & Security, Files and Folders, then try again.")
}

// inside says whether f is dir or lies inside it, by their names.
func inside(f, dir string) bool {
	return f == dir || strings.HasPrefix(f, dir+string(filepath.Separator))
}

// under says whether f is dir or lies inside it on disk: links in f are
// followed, and another name of the same folder counts (/private/var for
// /var, /System/Volumes/Data/Users for /Users).
func under(f, dir string) bool {
	di, err := os.Stat(dir)
	if err != nil {
		return false
	}
	if r, err := filepath.EvalSymlinks(f); err == nil {
		f = r
	}
	for {
		if fi, err := os.Stat(f); err == nil && os.SameFile(fi, di) {
			return true
		}
		if filepath.Dir(f) == f {
			return false
		}
		f = filepath.Dir(f)
	}
}

// mostItems is how many things hop shares from one folder: the server takes
// at most 5000 resources from a device (its MaxResources) and refuses a
// longer list whole.
const mostItems = 5000

// look says whether folder is there, and how many things in it would become
// resources: what Scan lists. A folder that cannot be read for another reason
// counts as not there: making it then says so.
func look(folder string) (found bool, items int, err error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrPermission) {
		return false, 0, keptOut(folder)
	} else if err != nil {
		return false, 0, nil
	}
	for _, e := range entries {
		if shareable(e) {
			items++
		}
	}
	if items > mostItems {
		return true, items, fmt.Errorf("This folder holds %d items, and hop can share at most %d. Choose a folder with fewer.", items, mostItems)
	}
	return true, items, nil
}

// offered is the hop folder of step 2: the one the owner picked there, else
// the one given (HOP_FOLDER or --folder), else ~/Desktop/hop-shared, whether
// it is there or not and whatever it holds. The folder the same account kept
// never comes here: that sign in runs with it at once.
func (d *Door) offered() (string, error) {
	d.mu.Lock()
	picked, s := d.picked, d.Settings
	d.mu.Unlock()
	if picked != "" {
		return picked, nil
	}
	return s.folder("")
}

// wholePlace names f when it is a place hop must not take whole as its
// folder: the home folder, the Desktop, Documents or Downloads itself, or a
// disk. info is f's.
func wholePlace(f string, info fs.FileInfo) string {
	if home, err := os.UserHomeDir(); err == nil {
		for _, g := range append([][2]string{{"", "your home folder"}}, guarded...) {
			if gi, err := os.Stat(filepath.Join(home, g[0])); err == nil && os.SameFile(info, gi) {
				return g[1]
			}
		}
	}
	// the Mac's disk, every disk in /Volumes and /Volumes itself, and the root
	// of the Mac's data disk, which holds /Users
	for _, disk := range []string{"/", "/Volumes", "/System/Volumes/Data"} {
		if di, err := os.Stat(disk); err == nil && os.SameFile(info, di) {
			return "a whole disk"
		}
	}
	if filepath.Dir(f) == "/Volumes" {
		return "a whole disk"
	}
	return ""
}

// pickFolder is POST /local/v1/setup/folder/choose: the owner picked another
// folder for step 2 in the Mac's folder panel. hop keeps it in memory until
// it is used; a restart forgets it.
func (d *Door) pickFolder(f string) (int, error) {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	if d.stateNow() != "folder" {
		return http.StatusConflict, errors.New("hop has its folder already.")
	}
	if d.Given {
		return http.StatusConflict, errors.New("hop was started with its folder given (HOP_FOLDER or --folder). Change it there.")
	}
	if !filepath.IsAbs(f) {
		return http.StatusBadRequest, errors.New("Choose a folder on this Mac.")
	}
	f = filepath.Clean(f)
	info, err := os.Stat(f)
	if errors.Is(err, fs.ErrPermission) {
		return http.StatusConflict, keptOut(f)
	} else if err != nil || !info.IsDir() {
		return http.StatusBadRequest, errors.New("Choose a folder on this Mac.")
	}
	if err := d.apart(f, info); err != nil {
		return http.StatusBadRequest, err
	}
	if _, _, err := look(f); err != nil {
		return http.StatusConflict, err
	}
	d.mu.Lock()
	d.picked = f
	d.mu.Unlock()
	return http.StatusOK, nil
}

// apart says why hop may not take f, a folder: it is a whole place (the
// home folder, a guarded folder, a disk), or it is or holds hop's own files.
// info is f's.
func (d *Door) apart(f string, info fs.FileInfo) error {
	if place := wholePlace(f, info); place != "" {
		return errors.New("hop needs a folder of its own, not " + place + ". Choose or make a folder inside it.")
	}
	if home, err := filepath.Abs(d.Settings.Home); err == nil && (under(f, home) || under(home, f)) {
		return errors.New("hop keeps its own files in " + home + ". Choose a folder apart from them.")
	}
	return nil
}

// setupStatus is GET /local/v1/status in state setup. It never looks at the
// Desktop, so macOS asks for it only at the hop folder's step. browser is a
// sign in in the browser that waits or failed.
func (d *Door) setupStatus(message string) map[string]any {
	kept, _ := LoadConfig(d.Settings.Home)
	st := map[string]any{"app": true, "setup": true, "server": cmp.Or(kept.Server, defaultServer), "username": kept.Username,
		"message": message}
	d.mu.Lock()
	if d.browser.State != "" {
		st["browser"] = d.browser
	}
	d.mu.Unlock()
	return st
}

// folderStatus is GET /local/v1/status in state folder: hop_folder is the
// folder POST /local/v1/setup/folder takes, found whether it is there, items
// how many things in it would become resources, and message why it cannot be
// taken.
func (d *Door) folderStatus(message string) map[string]any {
	cfg, _ := d.server()
	folder, err := d.offered()
	found, items := false, 0
	if err == nil {
		found, items, err = look(folder)
	}
	if err != nil && message == "" {
		message = err.Error()
	}
	return map[string]any{"app": true, "setup": true, "step": "folder", "server": cfg.Server, "username": cfg.Username,
		"hop_folder": folder, "found": found, "items": items, "message": message}
}

// setupRequest is the body of POST /local/v1/setup. The password goes to the
// server only: it is never logged or kept.
type setupRequest struct {
	Server   string `json:"server"`
	Username string `json:"username"`
	Password string `json:"password"`
	New      bool   `json:"new"`
	Name     string `json:"name"`
	Email    string `json:"email"`
}

// setup is POST /local/v1/setup: it signs in (with a new account first, when
// asked) and adds this Mac as a device as hop init does. The same account on
// the same server gets its device back, and its hop folder, and hop app runs;
// otherwise hop app waits for the hop folder (state folder).
func (d *Door) setup(ctx context.Context, in setupRequest) (int, error) {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	if d.stateNow() != "setup" {
		return http.StatusConflict, errors.New("hop is set up on this Mac already.")
	}
	server, ok := serverAddress(in.Server)
	if !ok {
		return http.StatusBadRequest, errAddress
	}
	// The device, the folder and the Claude Code entry of before are this
	// account's only when the same account signs in again on the same server.
	// The server takes a name in any case.
	kept, _ := LoadConfig(d.Settings.Home)
	same := !in.New && kept.Server == server && strings.EqualFold(kept.Username, strings.TrimSpace(in.Username))
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	api := &API{Base: server}
	if in.New {
		account := map[string]string{"username": in.Username, "name": in.Name, "email": in.Email, "password": in.Password}
		if _, err := api.Call(ctx, "POST", "/api/v1/register", account, nil); err != nil {
			return setupWords(server, err)
		}
	}
	var session struct {
		Username string `json:"username"`
		Token    string `json:"token"`
	}
	if _, err := api.Call(ctx, "POST", "/api/v1/login", map[string]string{"username": in.Username, "password": in.Password}, &session); err != nil {
		return setupWords(server, err)
	}
	if session.Token == "" {
		return http.StatusBadGateway, errors.New(server + " did not answer as a hop server.")
	}
	if err := d.keep(ctx, server, session.Username, session.Token, kept, same); errors.Is(err, errKeep) {
		return http.StatusInternalServerError, err
	} else if err != nil {
		return setupWords(server, err)
	}
	d.stopBrowserSignIn() // a sign in that waits in the browser is not needed any more
	return http.StatusOK, nil
}

var errKeep = errors.New("This Mac could not keep its sign in.")

// keep adds this Mac as a device of the account that signed in, keeps it in
// config.json, and goes on to the hop folder, or runs. same says the account
// is the one config.json kept: it gets its device, hop folder and Claude Code
// back. An error is the server's, or errKeep.
func (d *Door) keep(ctx context.Context, server, username, jwt string, kept Config, same bool) error {
	deviceID := ""
	if same {
		deviceID = kept.DeviceID
	}
	cfg, err := addDevice(ctx, server, username, jwt, computerName(), deviceID)
	if err != nil {
		return err
	}
	given := d.folder()
	if same && kept.Folder != "" && (given == "" || given == kept.Folder) {
		cfg.Folder = kept.Folder // never made here: a missing one is said by the watcher
	}
	if same {
		cfg.Links = kept.Links
	}
	if err := SaveConfig(d.Settings.Home, cfg); err != nil {
		slog.Warn("the sign in could not be kept in config.json", "err", err)
		return errKeep
	}
	state, folder := "folder", given
	if cfg.Folder != "" {
		state, folder = "", cfg.Folder
	}
	d.mu.Lock()
	d.Config, d.API, d.Settings.Folder = cfg, &API{Base: cfg.Server, Token: cfg.Token}, folder
	d.state, d.message = state, ""
	d.mu.Unlock()
	slog.Info("this Mac is signed in", "server", server, "device", cfg.Ident, "hop_folder", cfg.Folder)
	switch id, name := d.entry(); {
	case same && id != "": // Claude Code was connected for the device, which was removed since
		d.moveAgent(ctx, &API{Base: kept.Server, Token: kept.Token})
	case same && kept.Agent: // it was connected when the owner signed out
		d.agentMu.Lock()
		err := d.connect(ctx)
		d.agentMu.Unlock()
		if err != nil {
			slog.Warn("Claude Code could not be connected again; connect it again in the app", "err", err)
		}
	case !same && (id != "" || name != ""): // it was another account's: this owner has connected nothing
		d.agentMu.Lock()
		err := d.saveEntry("", name) // its key ended with its device
		if err == nil {
			err = d.disconnect(ctx)
		}
		d.agentMu.Unlock()
		if err != nil {
			slog.Warn("the Claude Code entry of the account before could not be taken out", "err", err)
		}
	}
	if d.SignedIn != nil {
		d.SignedIn()
	}
	return nil
}

// useFolder is POST /local/v1/setup/folder: it takes the hop folder of
// folderStatus and keeps it, and hop app runs, with the first run's last
// steps still to show. A missing folder is made; one that is there is taken
// as it is, and what is in it becomes resources with every action on.
func (d *Door) useFolder() (int, error) {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	d.mu.Lock()
	state, cfg := d.state, d.Config
	d.mu.Unlock()
	if state != "folder" {
		return http.StatusConflict, errors.New("hop has its folder already.")
	}
	folder, err := d.offered()
	if err == nil {
		_, _, err = look(folder)
	}
	if err != nil {
		return http.StatusConflict, err
	}
	if err := os.MkdirAll(folder, 0o755); errors.Is(err, fs.ErrPermission) {
		return http.StatusConflict, keptOut(folder)
	} else if err != nil {
		return http.StatusConflict, fmt.Errorf("The hop folder could not be made at %s.", folder)
	}
	cfg.Folder, cfg.Welcome = folder, true
	if err := SaveConfig(d.Settings.Home, cfg); err != nil {
		slog.Warn("the hop folder could not be kept in config.json", "err", err)
		return http.StatusInternalServerError, errors.New("This Mac could not keep its hop folder.")
	}
	d.mu.Lock()
	d.Config, d.Settings.Folder, d.state, d.message, d.picked = cfg, folder, "", "", ""
	d.mu.Unlock()
	slog.Info("this Mac is set up", "device", cfg.Ident, "hop_folder", folder)
	if d.SignedIn != nil {
		d.SignedIn()
	}
	return http.StatusOK, nil
}

// signOut is POST /local/v1/signout of hop app. The server keeps the device
// with everything on it; config.json keeps all but the credential, so the
// same account gets it all back. The hop folder is not touched.
func (d *Door) signOut(ctx context.Context) (int, error) {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	if d.stateNow() != "" { // a second sign out that waited for the first
		return http.StatusOK, nil
	}
	cfg, api := d.server()
	call, cancel := context.WithTimeout(ctx, 15*time.Second)
	_, err := api.Call(call, "POST", "/api/v1/client/signout", nil, nil)
	cancel()
	var he *HTTPError
	switch {
	case err == nil, signedOut(err): // a 401: the server had ended it already
	case errors.As(err, &he) && he.Status == http.StatusNotFound:
		return http.StatusBadGateway, errors.New("This hop server is older than this app and cannot sign a Mac out. Update the server first.")
	case errors.As(err, &he):
		return http.StatusBadGateway, errors.New(cfg.Server + " could not sign this Mac out. You are still signed in.")
	default:
		return http.StatusBadGateway, errors.New("hop cannot reach " + cfg.Server + ". You are still signed in.")
	}
	d.mu.Lock()
	d.state, d.message, d.ended = "setup", "", true
	end := d.endWork
	d.mu.Unlock()
	d.stopChange()
	d.stopBrowserSignIn() // one left from before the sign in that came first
	d.agentMu.Lock()
	id, name := d.entry()
	d.mu.Lock() // the config as it is now: a move of the hop folder may have changed it during the call
	cfg = d.Config
	cfg.Token, cfg.Agent = "", id != ""
	if err := SaveConfig(d.Settings.Home, cfg); err != nil {
		slog.Warn("the sign out could not be kept in config.json", "err", err)
	}
	d.Config = cfg
	d.mu.Unlock()
	// Its key ended at the server: only the entries this client added go, hop-device first.
	d.removeDevice(ctx)
	if bin, err := agent.FindClaude(d.Settings.ClaudeBin); err == nil && name != "" {
		d.Exec(ctx, bin, "mcp", "remove", "--scope", "user", name)
		name = ""
	}
	if err := d.saveEntry("", name); err != nil {
		slog.Warn("agents.json could not be written", "err", err)
	}
	d.agentMu.Unlock()
	if end != nil {
		end()
	}
	slog.Info("signed out on this Mac", "server", cfg.Server, "device", cfg.Ident)
	return http.StatusOK, nil
}

// setupWords is a sign in that failed: the server's own status and line when
// it refused, else that it cannot be reached or is not a hop server.
func setupWords(server string, err error) (int, error) {
	var he *HTTPError
	var ue *url.Error
	switch {
	case errors.As(err, &he) && he.Text != "" && len(he.Text) <= 200 && !strings.ContainsAny(he.Text, "<\n"): // one short line, never a web page
		return he.Status, errors.New(he.Text)
	case errors.As(err, &ue):
		return http.StatusBadGateway, errors.New("hop cannot reach " + server + ".")
	}
	return http.StatusBadGateway, errors.New(server + " did not answer as a hop server.")
}

// LoginPath is the PATH of the owner's login shell. An app opened from the
// Finder gets a short PATH, where Claude Code is not found.
func LoginPath(shell, path string) string {
	if shell != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// The mark is split in the command, so a shell that echoes its command does not match it.
		cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '\n__HOP''PATH__%s__HOP''PATH__\n' "$PATH"`)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // never the terminal of whoever started hop app
		cmd.WaitDelay = time.Second
		out, _ := cmd.Output()
		if _, rest, ok := strings.Cut(string(out), "__HOPPATH__"); ok {
			if p, _, ok := strings.Cut(rest, "__HOPPATH__"); ok && p != "" {
				return p
			}
		}
	}
	home, _ := os.UserHomeDir()
	dirs := filepath.SplitList(path)
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local", "bin")} {
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}
