package client

// Change server, in the app's Settings: the door starts the same
// sign in as hop init, against another server. The device stays on its server
// until the owner approves it there. Then the client adds it there, keeps the
// new server in config.json, and hop goes on there. The old server keeps
// listing the old device.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// serverChange is a change of server, as the door's routes give it.
type serverChange struct {
	State     string `json:"state"`                // none, waiting, done or failed
	Server    string `json:"server,omitempty"`     // the server it changes to
	VerifyURL string `json:"verify_url,omitempty"` // waiting: the page that approves this device there
	Message   string `json:"message,omitempty"`    // failed: what went wrong, in plain words
	OldServer string `json:"old_server,omitempty"` // done: the server it left, which still lists the device
	DeviceID  string `json:"device_id,omitempty"`  // done: this device's id on the new server
	UserCode  string `json:"user_code,omitempty"`  // waiting, in hop app's sign in in the browser only: the code to approve
}

// changeNow is GET /local/v1/server/change.
func (d *Door) changeNow() serverChange {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.change.State == "" {
		return serverChange{State: "none"}
	}
	return d.change
}

var errAddress = errors.New("The address must start with http:// or https://, such as http://192.168.1.20:3931.")

// changeServer is POST /local/v1/server/change: it starts the sign in at the
// other server and opens the page that approves it. A sign in that cannot
// start is the change's state, failed; only a wrong address or a second
// change is refused.
func (d *Door) changeServer(raw string) (int, error) {
	server, ok := serverAddress(raw)
	if !ok {
		return http.StatusBadRequest, errAddress
	}
	d.mu.Lock()
	switch {
	case d.change.State == "waiting":
		d.mu.Unlock()
		return http.StatusConflict, errors.New("A change of server is waiting already. Stop it first.")
	case server == d.Config.Server:
		d.mu.Unlock()
		return http.StatusBadRequest, errors.New("This device is on " + server + " already.")
	}
	d.change, d.stopWait = serverChange{State: "waiting", Server: server}, nil // it cannot be stopped while it starts
	d.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	start, err := startSignIn(ctx, server)
	cancel()
	if err != nil {
		d.end(serverChange{State: "failed", Server: server, Message: changeWords(server, err)})
		return 0, nil
	}
	wait, stop := context.WithCancel(context.Background())
	d.mu.Lock()
	d.change.VerifyURL, d.stopWait = start.VerifyURL, stop
	d.mu.Unlock()
	d.Open(start.VerifyURL) // a new tab in the browser; the app shows the address too
	go d.follow(wait, stop, server, start)
	return 0, nil
}

// follow waits for the owner's answer at the other server. Once there is an
// answer, the change can no longer be stopped: it ends one way or the other.
func (d *Door) follow(wait context.Context, stop context.CancelFunc, server string, start deviceStart) {
	defer stop()
	username, jwt, err := waitSignIn(wait, server, start)
	d.mu.Lock()
	if wait.Err() != nil { // stopped: stopChange has said so
		d.mu.Unlock()
		return
	}
	d.stopWait = nil
	d.mu.Unlock()
	if err != nil {
		d.end(serverChange{State: "failed", Server: server, Message: changeWords(server, err)})
		return
	}
	d.end(d.move(server, username, jwt))
}

// end keeps how a change ended.
func (d *Door) end(c serverChange) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.change, d.stopWait = c, nil
}

// move adds this device at the new server and keeps the new server in
// config.json. From then on the door, the watcher and the runner work there.
// Until config.json is written, nothing has changed.
func (d *Door) move(server, username, jwt string) serverChange {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	old, oldAPI := d.server()
	cfg, err := addDevice(ctx, server, username, jwt, old.Name, "")
	if err != nil {
		return serverChange{State: "failed", Server: server, Message: changeWords(server, err)}
	}
	d.mu.Lock() // the hop folder and the links stay the same, as they are now: the folder may have moved during the sign in
	cfg.Folder, cfg.Welcome, cfg.Links, cfg.Others = d.Config.Folder, d.Config.Welcome, d.Config.Links, d.Config.Others
	err = SaveConfig(d.Settings.Home, cfg)
	if err == nil {
		d.Config, d.API = cfg, &API{Base: cfg.Server, Token: cfg.Token}
	}
	d.mu.Unlock()
	if err != nil {
		slog.Warn("the new server could not be kept in config.json", "err", err)
		return serverChange{State: "failed", Server: server, Message: "This Mac could not keep the new server. Nothing has changed."}
	}
	slog.Info("this device is on a new server", "server", server, "device", cfg.Ident, "left", old.Server)
	if d.Moved != nil {
		d.Moved()
	}
	d.moveAgent(ctx, oldAPI)
	return serverChange{State: "done", Server: server, OldServer: old.Server, DeviceID: cfg.DeviceID}
}

// moveAgent re-makes Claude Code's entry for the new server, when Claude Code
// was connected. Its old key is revoked at the old server when that server
// can be reached; then Connect removes only the entry this client added, and
// adds one with a key of the new server.
func (d *Door) moveAgent(ctx context.Context, old *API) {
	d.agentMu.Lock()
	defer d.agentMu.Unlock()
	id, name := d.entry()
	if id == "" { // not connected: the new server learns only that
		if _, err := agent.FindClaude(d.Settings.ClaudeBin); err == nil {
			d.report(ctx, "not connected")
		}
		return
	}
	revoke, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err := old.Call(revoke, "POST", "/api/v1/keys/revoke", map[string]string{"id": id}, nil)
	// so the old server no longer shows it as connected on the device that left
	old.Call(revoke, "PUT", "/api/v1/client/agents", wire.AgentsRequest{Agents: []wire.Agent{{Name: "Claude Code", State: "not connected"}}}, nil)
	cancel()
	if err != nil {
		slog.Warn("Claude Code's key could not be revoked at the old server", "err", err)
	}
	err = d.saveEntry("", name) // that key is done with; the entry is still to remove
	if err == nil {
		err = d.connect(ctx)
	}
	if err != nil {
		slog.Warn("Claude Code could not be connected at the new server; connect it again in the app", "err", err)
	}
}

// stopChange is POST /local/v1/server/stop: it stops a change that waits for
// the owner, and forgets one that ended. A change the owner has answered
// already cannot be stopped: it is given as it is, and goes on.
func (d *Door) stopChange() serverChange {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.change.State == "waiting" && d.stopWait == nil {
		return d.change
	}
	if d.stopWait != nil {
		d.stopWait()
	}
	d.change, d.stopWait = serverChange{State: "none"}, nil
	return d.change
}

// changeWords says why a change of server ended with nothing changed.
func changeWords(server string, err error) string {
	switch {
	case errors.Is(err, errDenied):
		return "The sign in was denied on " + server + ". Nothing has changed."
	case errors.Is(err, errExpired), errors.Is(err, errLate):
		return "Nobody approved this device on " + server + " in time. Nothing has changed."
	}
	return serverWords(server, err) + " Nothing has changed."
}

// serverWords says how a server failed a sign in: its own line when it
// refused, else that it cannot be reached or is not a hop server.
func serverWords(server string, err error) string {
	var he *HTTPError
	var ue *url.Error
	switch {
	case errors.As(err, &he) && he.Text != "" && len(he.Text) <= 200 && !strings.ContainsAny(he.Text, "<\n"): // one short line, never a web page
		return fmt.Sprintf("%s answered: %s.", server, strings.TrimSuffix(he.Text, "."))
	case errors.As(err, &ue):
		return "hop cannot reach " + server + "."
	}
	return server + " did not answer as a hop server."
}
