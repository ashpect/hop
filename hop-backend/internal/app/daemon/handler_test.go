package daemon

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// The three secret routes over HTTP, wired as routes.go wires them, with
// fakes for the database. No MySQL.

// authUsers knows one owner, or fails every lookup with err.
type authUsers struct {
	repository.UserRepository
	err     error
	lookups int
}

func (u *authUsers) GetUserIDByUsername(string) (string, error) {
	u.lookups++
	if u.err != nil {
		return "", u.err
	}
	return "owner-1", nil
}

func (u *authUsers) GetUserByID(id string) (*db.User, error) {
	return &db.User{ID: id, Username: "dana"}, nil
}

// authDaemons is the owner's receiver, or err for every read.
type authDaemons struct {
	repository.DaemonRepository
	d   db.Daemon
	err error
}

func (f authDaemons) GetDaemonByUserID(string) (*db.Daemon, error) {
	if f.err != nil {
		return nil, f.err
	}
	d := f.d
	return &d, nil
}

func (f authDaemons) TouchLastSeen(string) error { return nil }

// emptyQueue has no job and no hop.
type emptyQueue struct{ repository.HopRepository }

func (emptyQueue) ClaimNextQueued(string) (*db.Hop, error) { return nil, repository.ErrNotFound }
func (emptyQueue) GetByID(string) (*db.Hop, error)         { return nil, repository.ErrNotFound }
func (emptyQueue) CompleteQueued(string, string, db.HopStatus, *string, *string, int) (bool, error) {
	return false, nil
}

var pullDaemon = db.Daemon{UserID: "owner-1", Kind: "daemon", Transport: "pull", Secret: "right"}

// secretRoutes wires the poll, the result and the decide routes. decided
// counts the answers that reached the access handler behind decide.
func secretRoutes(users *authUsers, daemons authDaemons, decided *int) *http.ServeMux {
	h := NewDaemonHandler(NewDaemonService(daemons, users, emptyQueue{}, nil, false))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/daemon/jobs", h.Jobs)
	mux.HandleFunc("POST /api/v1/daemon/jobs/{id}/result", h.Result)
	mux.HandleFunc("POST /api/v1/daemon/requests/{id}/decide", h.AsOwner(func(w http.ResponseWriter, _ *http.Request) {
		*decided++
		w.WriteHeader(http.StatusOK)
	}))
	return mux
}

// call sends one request as the owner's daemon with secret.
func call(mux *http.ServeMux, method, path, secret string) (int, string) {
	r := httptest.NewRequest(method, path, strings.NewReader(`{"status":"ok","response_text":"done"}`))
	r.Header.Set("X-Hop-User", "dana")
	r.Header.Set("X-Hop-Secret", secret)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// Only a user or a receiver that does not exist, or a wrong secret, is a 401,
// which stops the daemon for good. A lookup that fails on the server's side,
// such as with the database down or a secret sealed with another key, is a
// logged 500, after which the daemon polls again.
func TestThePollAnswers401OnlyForBadCredentials(t *testing.T) {
	const bad = "unknown daemon or bad secret\n"
	for _, tc := range []struct {
		name    string
		userErr error
		daemons authDaemons
		secret  string
		code    int
		body    string
	}{
		{"the database is down", errors.New("dial tcp 10.0.0.5:3306: connect: connection refused"),
			authDaemons{d: pullDaemon}, "right", http.StatusInternalServerError, "internal error\n"},
		{"the receiver cannot be read", nil,
			authDaemons{err: errors.New("open secret: crypto.Open: cipher: message authentication failed")},
			"right", http.StatusInternalServerError, "internal error\n"},
		{"no such user", sql.ErrNoRows, authDaemons{d: pullDaemon}, "right", http.StatusUnauthorized, bad},
		{"no receiver", nil, authDaemons{err: repository.ErrNotFound}, "right", http.StatusUnauthorized, bad},
		{"a wrong secret", nil, authDaemons{d: pullDaemon}, "wrong", http.StatusUnauthorized, bad},
		{"the right secret", nil, authDaemons{d: pullDaemon}, "right", http.StatusNoContent, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := secretRoutes(&authUsers{err: tc.userErr}, tc.daemons, new(int))
			if code, body := call(mux, http.MethodGet, "/api/v1/daemon/jobs?wait=0", tc.secret); code != tc.code || body != tc.body {
				t.Errorf("poll: %d %q, want %d %q", code, body, tc.code, tc.body)
			}
		})
	}
}

// The poll, the result and the decide routes are a pull daemon's. A push
// registration's secret, which goes out on every push, gets 400 on each, as
// the poll already gave it, and nothing behind them runs.
func TestAPushRegistrationsSecretOpensNoPullRoute(t *testing.T) {
	push := pullDaemon
	push.Transport = "push"
	decided := 0
	mux := secretRoutes(&authUsers{}, authDaemons{d: push}, &decided)
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/daemon/jobs?wait=0"},
		{http.MethodPost, "/api/v1/daemon/jobs/hop-1/result"},
		{http.MethodPost, "/api/v1/daemon/requests/req-1/decide"},
	} {
		if code, body := call(mux, route.method, route.path, "right"); code != http.StatusBadRequest || body != ErrNotPull.Error()+"\n" {
			t.Errorf("%s %s: %d %q, want 400 %q", route.method, route.path, code, body, ErrNotPull.Error())
		}
	}
	if decided != 0 {
		t.Errorf("a push registration's answer to an ask was taken %d times", decided)
	}
}

// The mux sends HEAD to the poll's GET route, and a poll takes work: HEAD is
// refused with 405 before the secret is even looked at.
func TestHeadOnThePollIsRefused(t *testing.T) {
	users := &authUsers{}
	mux := secretRoutes(users, authDaemons{d: pullDaemon}, new(int))
	r := httptest.NewRequest(http.MethodHead, "/api/v1/daemon/jobs?wait=0", nil)
	r.Header.Set("X-Hop-User", "dana")
	r.Header.Set("X-Hop-Secret", "right")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodGet || users.lookups != 0 {
		t.Errorf("HEAD on the poll: %d, Allow %q, %d lookups; want 405, GET, none", w.Code, w.Header().Get("Allow"), users.lookups)
	}
}
