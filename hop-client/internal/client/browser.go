package client

// Hop.app's step 1 in the browser. Google does not sign in inside an app's own
// window, so the door starts the sign in of hop init at the server, opens its
// page in the browser with with=google (the sign in page goes straight on to
// Google), and waits. Once the owner approves this Mac there, it ends as a
// sign in through the door does: only then is the username known.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// startBrowser is POST /local/v1/setup/browser. A sign in that cannot start
// is the browser state, failed; only a set up Mac, a wrong address or a
// second sign in is refused.
func (d *Door) startBrowser(raw string) (int, error) {
	server, ok := serverAddress(raw)
	d.mu.Lock()
	switch {
	case d.state != "setup":
		d.mu.Unlock()
		return http.StatusConflict, errors.New("hop is set up on this Mac already.")
	case !ok:
		d.mu.Unlock()
		return http.StatusBadRequest, errAddress
	case d.browser.State == "waiting":
		d.mu.Unlock()
		return http.StatusConflict, errors.New("A sign in is waiting in the browser already. Stop it first.")
	}
	// Stop waiting, or a sign in with a password, stops it while it starts too.
	wait, stop := context.WithCancel(context.Background())
	d.browser, d.stopBrowser = serverChange{State: "waiting", Server: server}, stop
	d.mu.Unlock()

	ctx, cancel := context.WithTimeout(wait, 15*time.Second)
	start, err := startSignIn(ctx, server)
	cancel()
	verify := start.VerifyURL + "&with=google"
	d.mu.Lock()
	if wait.Err() != nil { // stopped: stopBrowserSignIn has forgotten it
		d.mu.Unlock()
		return 0, nil
	}
	if err != nil {
		d.browser, d.stopBrowser = serverChange{State: "failed", Server: server, Message: browserWords(server, err)}, nil
		d.mu.Unlock()
		stop()
		return 0, nil
	}
	d.browser.VerifyURL, d.browser.UserCode = verify, start.UserCode
	d.mu.Unlock()
	d.Open(verify) // the app links it too, with the code to approve
	go d.followBrowser(wait, stop, server, start)
	return 0, nil
}

// followBrowser waits for the owner's answer in the browser. Once there is an
// answer it can no longer be stopped: it ends one way or the other.
func (d *Door) followBrowser(wait context.Context, stop context.CancelFunc, server string, start deviceStart) {
	defer stop()
	username, jwt, err := waitSignIn(wait, server, start)
	d.mu.Lock()
	if wait.Err() != nil { // stopped: stopBrowserSignIn has forgotten it
		d.mu.Unlock()
		return
	}
	d.stopBrowser = nil
	d.mu.Unlock()
	if err != nil {
		d.endBrowser(serverChange{State: "failed", Server: server, Message: browserWords(server, err)})
		return
	}
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	if d.stateNow() != "setup" { // a sign in with a password came first
		d.endBrowser(serverChange{})
		return
	}
	kept, _ := LoadConfig(d.Settings.Home)
	same := kept.Server == server && strings.EqualFold(kept.Username, username)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := d.keep(ctx, server, username, jwt, kept, same); err != nil {
		d.endBrowser(serverChange{State: "failed", Server: server, Message: browserWords(server, err)})
		return
	}
	d.endBrowser(serverChange{})
}

func (d *Door) endBrowser(c serverChange) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.browser, d.stopBrowser = c, nil
}

// stopBrowserSignIn is POST /local/v1/setup/browser/stop: it stops a sign in
// that waits in the browser, and forgets one that failed. One the owner has
// answered already goes on.
func (d *Door) stopBrowserSignIn() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.browser.State == "waiting" && d.stopBrowser == nil {
		return
	}
	if d.stopBrowser != nil {
		d.stopBrowser()
	}
	d.browser, d.stopBrowser = serverChange{}, nil
}

// browserWords says why a sign in in the browser ended with no sign in.
func browserWords(server string, err error) string {
	switch {
	case errors.Is(err, errDenied), errors.Is(err, errKeep):
		return err.Error()
	case errors.Is(err, errExpired), errors.Is(err, errLate):
		return "Nobody approved this Mac in time. Try again."
	}
	return serverWords(server, err)
}
