package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// Run is hop run: it keeps this device's resources registered, runs the
// requests the server hands it, and serves the app on the local door, until
// ctx ends, the server no longer knows this device, or hop signout signs it
// out (nil). ready, when not nil,
// gets the door's address once it listens.
func Run(ctx context.Context, s Settings, ready func(addr string)) error {
	cfg, err := LoadConfig(s.Home)
	if err != nil {
		return err
	}
	if cfg.Folder == "" && s.Folder == "" {
		// a config.json from before hop init kept the folder: never guess one
		return errors.New("This device was set up before hop kept its hop folder. Run hop init again.")
	}
	given := s.Folder != ""
	if s.Folder, err = s.folder(cfg.Folder); err != nil {
		return err
	}
	unlock, err := lockHome(s.Home)
	if err != nil {
		return err
	}
	if unlock == nil {
		return errors.New("hop is already running on this Mac. Quit it there first.")
	}
	defer unlock()
	api := &API{Base: cfg.Server, Token: cfg.Token}
	var me wire.ClientMe
	if _, err := api.Call(ctx, "GET", "/api/v1/client/me", nil, &me); err != nil {
		if signedOut(err) {
			return ErrSignedOut
		}
		slog.Warn("the hop server cannot be reached yet; hop keeps trying", "server", cfg.Server, "err", err)
	}
	runAgent, err := agentOf(s)
	if err != nil {
		return err
	}

	ln, err := listenLoopback(s.Door)
	if err != nil {
		return err
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	secretFile := filepath.Join(s.Home, "door-secret")
	moved := make(chan struct{}, 1)
	door := &Door{Port: port, Secret: randomHex(32), SecretFile: secretFile, Key: randomHex(32),
		Settings: s, Config: cfg, API: api, Open: opener(s), Exec: runCLI, Moved: kick(moved), Given: given}
	if err := writePrivate(secretFile, []byte(door.Secret+"\n")); err != nil {
		ln.Close()
		return err
	}
	defer os.Remove(secretFile)
	srv := &http.Server{Handler: door.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	defer door.settle()
	defer door.stopChange() // a change of server that waits ends with hop run

	round, endRound := context.WithCancel(ctx)
	defer endRound()
	door.mu.Lock()
	door.endWork = endRound // hop signout stops the work at once
	door.mu.Unlock()
	err = work(round, s, door, moved, runAgent, func(first bool) {
		if !first {
			_, api := door.server()
			slog.Info("hop goes on", "server", api.Base, "hop_folder", door.folder())
			return
		}
		slog.Info("hop is running", "device", cfg.Ident, "hop_folder", s.Folder, "door", "http://"+ln.Addr().String(),
			"sandbox", s.Sandbox, "model", s.Model)
		if ready != nil {
			ready(ln.Addr().String())
		}
	})
	door.setupMu.Lock() // a sign out at the door ends first, as in hop app
	door.mu.Lock()
	out := door.ended
	door.mu.Unlock()
	door.setupMu.Unlock()
	if out { // hop signout: its answer leaves before the door closes, and hop run ends well
		wait, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(wait)
		return nil
	}
	return err
}

// agentOf is what answers ask and write: Claude Code, or a script in tests.
func agentOf(s Settings) (agent.Agent, error) {
	if s.FakeAgent == "" {
		return &claudeAgent{s: s}, nil
	}
	fake, err := agent.LoadFake(s.FakeAgent)
	if err != nil {
		return nil, fmt.Errorf("HOP_FAKE_AGENT: %w", err)
	}
	slog.Warn("runs answer from a script, not from an agent", "script", s.FakeAgent)
	return fake, nil
}

// opener opens a folder or an address on this Mac. With --no-browser it opens
// nothing: a sign in page is then only linked in the app.
func opener(s Settings) func(string) error {
	if s.NoBrowser {
		return func(string) error { return errors.New("--no-browser: hop opens nothing on this Mac") }
	}
	return openOnMac
}

// kick is a callback that wakes ch once, however often it is called.
func kick(ch chan struct{}) func() {
	return func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// work keeps the hop folder registered and runs the requests at the door's
// server, until ctx ends or the server no longer knows this device. started
// is called once the folder is registered, first at the start and then after
// each Change server or move of the hop folder.
func work(ctx context.Context, s Settings, door *Door, moved chan struct{}, runAgent agent.Agent, started func(first bool)) error {
	// The watcher and the runner work with one server and one hop folder.
	// After Change server or a move they start again; the door stays, with its key.
	for first := true; ; first = false {
		cfg, api := door.server()
		folder := door.folder()
		work, stop := context.WithCancel(ctx)
		// The custom resources live in this device's own store; they go in the same whole list.
		custom := &Customs{Home: s.Home, DeviceID: cfg.DeviceID, API: api}
		keys, _ := deviceFile(s.Home, "items", cfg.DeviceID, ".json") // a config.json with no id keeps none
		watcher := &Watcher{Folder: folder, Keys: keys, Every: 3 * time.Second, Sync: func(ctx context.Context, list []wire.ClientResource) ([]wire.SyncedResource, error) {
			ctx, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			var held wire.SyncResourcesResponse
			_, err := api.Call(ctx, "PUT", "/api/v1/client/resources", wire.SyncResourcesRequest{Resources: list}, &held)
			return held.Resources, err
		}, Extra: custom.Sync, Links: door.links, Unlink: door.dropLink}
		door.mu.Lock()
		door.watcher, door.watcherAPI, door.work = watcher, api, work
		door.mu.Unlock()
		if err := watcher.Once(work); signedOut(err) {
			stop()
			return ErrSignedOut
		} // any other failure: the watcher says it, once, and tries again
		go watcher.Run(work)
		if first {
			if _, err := agent.FindClaude(s.ClaudeBin); err == nil {
				state := "not connected"
				if readKeyID(s.Home) != "" {
					state = "connected"
				}
				if err := door.report(ctx, state); err != nil {
					slog.Warn("could not report the agents", "err", err)
				}
				if state == "connected" { // hop-device follows this hop binary, home and folder
					door.agentMu.Lock()
					door.ensureDevice(ctx)
					door.agentMu.Unlock()
				}
			}
		}
		started(first)
		scoped, _ := runAgent.(agent.Scoped)
		runner := &Runner{API: api, Folder: folder, Own: watcher.Item, Agent: runAgent, Saved: watcher.Kick, Runs: &door.runs,
			Limit: RunLimit, Slots: Slots, TempRoot: boxRoot(s.Home), MaxFile: MaxFile, MaxCopy: MaxCopy,
			Custom: custom.Live, Scoped: scoped, Copying: door.copying}
		ended := make(chan error, 1)
		go func() { ended <- runner.Loop(work) }()
		select {
		case err := <-ended:
			stop()
			return err
		case <-moved:
			// A run in the middle stops here, and its result goes nowhere:
			// never to the new server, which did not hand it out.
			stop()
			<-ended
		}
	}
}

// boxRoot is where the boxes of this home are made: a folder of its own in
// the system's temp folder, named by the home's real path, so the cleaner at
// start never meets the boxes of another hop. Only the path is made here.
func boxRoot(home string) string {
	if abs, err := filepath.Abs(home); err == nil {
		home = abs
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	sum := sha256.Sum256([]byte(home))
	return filepath.Join(os.TempDir(), "hop-boxes-"+hex.EncodeToString(sum[:])[:16])
}

// listenLoopback opens the door on 127.0.0.1 and nowhere else.
func listenLoopback(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		return nil, fmt.Errorf("the door listens on 127.0.0.1 only, not on %q", addr)
	}
	return net.Listen("tcp", addr)
}

// claudeAgent finds Claude Code at each run, so a CLI installed after hop
// run started is used.
type claudeAgent struct {
	s   Settings
	env []string // the runs' environment in place of os.Environ(); only hop mcp sets it
}

// claude is Claude Code, once it is connected and found.
func (c *claudeAgent) claude() (*agent.Claude, error) {
	// Only a Claude Code the owner connected through the door may be invoked
	// (05, step 4 and "Leaving"); connect keeps its key's id in agents.json.
	if readKeyID(c.s.Home) == "" {
		return nil, noClaude
	}
	if c.s.Sandbox && goos != "darwin" {
		return nil, noSandbox
	}
	bin, err := agent.FindClaude(c.s.ClaudeBin)
	if err != nil {
		return nil, err
	}
	env := c.env
	if env == nil {
		env = os.Environ()
	}
	return &agent.Claude{Bin: bin, Model: c.s.Model, Sandbox: c.s.Sandbox, Environ: env}, nil
}

func (c *claudeAgent) Run(ctx context.Context, j agent.Job) (string, error) {
	cl, err := c.claude()
	if err != nil {
		return "", err
	}
	return cl.Run(ctx, j)
}

// Custom runs a custom action, its hook being this hop binary (check-call).
func (c *claudeAgent) Custom(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
	cl, err := c.claude()
	if err != nil {
		return agent.Record{}, err
	}
	if j.Hook, err = hopExe(); err != nil {
		return agent.Record{}, err
	}
	return cl.Custom(ctx, j)
}

// Draft is a run that suggests actions, with the same hook.
func (c *claudeAgent) Draft(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
	j.Mode = "draft"
	return c.Custom(ctx, j)
}

func (c *claudeAgent) Servers(ctx context.Context, dir, tmp string) ([]agent.ServerState, error) {
	cl, err := c.claude()
	if err != nil {
		return nil, err
	}
	return cl.Servers(ctx, dir, tmp)
}

func (c *claudeAgent) Account(ctx context.Context, tmp string) (string, error) {
	cl, err := c.claude()
	if err != nil {
		return "", err
	}
	return cl.Account(ctx, tmp)
}

// hopExe is the real path of this hop binary: the hook's program, and what
// hop-device runs.
func hopExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// Open is hop open: it opens the app through the door of the running hop run.
func Open(s Settings, open func(string) error) error {
	secret, err := os.ReadFile(filepath.Join(s.Home, "door-secret"))
	if err != nil {
		return errors.New("hop is not running. Start it with hop run.")
	}
	_, port, err := net.SplitHostPort(s.Door)
	if err != nil {
		return fmt.Errorf("--door: %w", err)
	}
	return open(fmt.Sprintf("http://127.0.0.1:%s/open?k=%s", port, strings.TrimSpace(string(secret))))
}
