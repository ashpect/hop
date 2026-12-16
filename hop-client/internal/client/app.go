package client

// hop app is the client inside Hop.app (03-client-execution.md, "Hop's macOS
// client"). The app's shell starts it, shows its door in a window, and reads
// its events on stdout. Unlike hop run it starts before this Mac is set up:
// the owner signs in through the door itself (POST /local/v1/setup).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// defaultServer is the server the sign in offers when this Mac kept none.
const defaultServer = "https://hop.ashpect.me"

// removedWords is why hop app asks to sign in again.
const removedWords = "This device was removed, or its sign in ended. Sign in again."

var (
	waitEvery  = 5 * time.Second  // how often hop app counts what waits on the owner
	olderDoor  = "127.0.0.1:3941" // the door of a hop run from before the lock; tests move it
	turnEvery  = time.Second      // how often a busy hop app tries again
	folderTops = []string{"hop", "hop-shared", "hop-shared-2", "hop-shared-3", "hop-shared-4", "hop-shared-5",
		"hop-shared-6", "hop-shared-7", "hop-shared-8", "hop-shared-9"}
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
	door := &Door{Port: port, Secret: randomHex(32), Key: randomHex(32), Settings: s, API: &API{}, Open: openOnMac, Exec: runCLI,
		Moved: kick(moved), App: true, SignedIn: kick(signedIn), state: "busy"}
	srv := &http.Server{Handler: door.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	defer door.stopChange()
	ev.send(map[string]any{"event": "door", "url": fmt.Sprintf("http://127.0.0.1:%s/open?k=%s", port, door.Secret)})

	// One hop at a time on this Mac: this one waits for the other to end.
	var unlock func()
	for said := false; ; said = true {
		u, err := lockHome(s.Home)
		if err != nil {
			return err
		}
		if u != nil && !olderRun(s.Home) {
			unlock = u
			break
		}
		if u != nil {
			u()
		}
		if !said {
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
	message := ""
	cfg, err := LoadConfig(s.Home)
	setUp := err == nil && (cfg.Folder != "" || given != "")
	if setUp {
		api := &API{Base: cfg.Server, Token: cfg.Token}
		var me wire.ClientMe
		meCtx, cancelMe := context.WithTimeout(ctx, 15*time.Second)
		_, err := api.Call(meCtx, "GET", "/api/v1/client/me", nil, &me)
		cancelMe()
		if signedOut(err) {
			setUp, message = false, removedWords
		} else if err != nil {
			slog.Warn("the hop server cannot be reached yet; hop keeps trying", "server", cfg.Server, "err", err)
		}
		folder, err := s.folder(cfg.Folder)
		if err != nil {
			return err
		}
		door.mu.Lock()
		door.Config, door.API, door.Settings.Folder = cfg, api, folder
		door.mu.Unlock()
	}
	for {
		if setUp {
			door.setState("", "")
		} else {
			door.mu.Lock()
			door.Settings.Folder = given
			door.mu.Unlock()
			door.setState("setup", message)
			ev.state("setup")
			select {
			case <-ctx.Done():
				return nil
			case <-signedIn:
			}
		}
		ev.state("running")
		s.Folder = door.folder()

		poll, stopPoll := context.WithCancel(ctx)
		polled := make(chan struct{})
		go func() {
			defer close(polled)
			for {
				if n, err := door.waiting(poll); err == nil {
					ev.waiting(n)
				}
				select {
				case <-poll.Done():
					return
				case <-time.After(waitEvery):
				}
			}
		}()
		err := work(ctx, s, door, moved, runAgent, func(first bool) {
			if first {
				cfg, _ := door.server()
				slog.Info("hop is running", "device", cfg.Ident, "hop_folder", s.Folder, "door", "http://"+ln.Addr().String(),
					"sandbox", s.Sandbox, "model", s.Model)
			} else {
				ev.state("running")
			}
		})
		stopPoll()
		<-polled
		ev.waiting(0)
		if ctx.Err() != nil {
			return nil
		}
		if !errors.Is(err, ErrSignedOut) {
			return err
		}
		slog.Warn("the server no longer knows this device; hop asks to sign in again")
		setUp, message = false, removedWords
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

// waiting is how many things wait on the owner: requests, and people who ask to connect.
func (d *Door) waiting(ctx context.Context) (int, error) {
	_, api := d.server()
	var list struct {
		Requests    []json.RawMessage `json:"requests"`
		Connections []json.RawMessage `json:"connections"`
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := api.Call(ctx, "GET", "/api/v1/requests", nil, &list)
	return len(list.Requests) + len(list.Connections), err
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

// olderRun says whether a hop run from before the lock runs with this home:
// it keeps door-secret there, and its door refuses a call with no key so.
func olderRun(home string) bool {
	if _, err := os.Stat(filepath.Join(home, "door-secret")); err != nil {
		return false
	}
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + olderDoor + "/local/v1/status")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return resp.StatusCode == http.StatusUnauthorized && strings.TrimSpace(string(body)) == "run hop open to open hop"
}

// chooseFolder is the hop folder a sign in of hop app takes: the one given,
// when it is the one kept or holds nothing shareable; else the one kept; else
// the first of ~/Desktop/hop, hop-shared, hop-shared-2 to -9 that holds nothing.
func chooseFolder(given, kept string) (string, error) {
	if given != "" {
		f, err := filepath.Abs(given)
		if err != nil {
			return "", err
		}
		if f != kept {
			if err := emptyFolder(f); err != nil {
				return f, err
			}
		}
		return f, nil
	}
	if kept != "" {
		return kept, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	for _, top := range folderTops {
		if f := filepath.Join(home, "Desktop", top); emptyFolder(f) == nil {
			return f, nil
		}
	}
	return "", errors.New("Every place hop looks for its folder holds things already: hop, hop-shared and hop-shared-2 to hop-shared-9 on the Desktop. Empty one of them.")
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
// asked), adds this Mac as a device as hop init does, makes the hop folder,
// and hop app goes on running.
func (d *Door) setup(ctx context.Context, in setupRequest) (int, error) {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	d.mu.Lock()
	state := d.state
	d.mu.Unlock()
	if state != "setup" {
		return http.StatusConflict, errors.New("hop is set up on this Mac already.")
	}
	server, ok := serverAddress(in.Server)
	if !ok {
		return http.StatusBadRequest, errAddress
	}
	kept, _ := LoadConfig(d.Settings.Home)
	folder, err := chooseFolder(d.folder(), kept.Folder)
	if err != nil {
		return http.StatusConflict, err
	}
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
	cfg, err := addDevice(ctx, server, session.Username, session.Token, computerName())
	if err != nil {
		return setupWords(server, err)
	}
	cfg.Folder = folder
	if err := SaveConfig(d.Settings.Home, cfg); err != nil {
		slog.Warn("the sign in could not be kept in config.json", "err", err)
		return http.StatusInternalServerError, errors.New("This Mac could not keep its sign in.")
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return http.StatusInternalServerError, fmt.Errorf("The hop folder could not be made at %s.", folder)
	}
	d.mu.Lock()
	d.Config, d.API, d.Settings.Folder = cfg, &API{Base: cfg.Server, Token: cfg.Token}, folder
	d.state, d.message = "", ""
	d.mu.Unlock()
	slog.Info("this Mac is set up", "server", server, "device", cfg.Ident, "hop_folder", folder)
	if id, _ := d.entry(); id != "" { // Claude Code was connected for the device of before
		d.moveAgent(ctx, &API{Base: kept.Server, Token: kept.Token})
	}
	if d.SignedIn != nil {
		d.SignedIn()
	}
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
