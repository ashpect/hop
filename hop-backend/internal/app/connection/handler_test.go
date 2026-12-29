package connection

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

type fakeUsers struct{ repository.UserRepository }

var people = map[string]*db.User{
	"alice":   {ID: "alice-id", Username: "alice", Name: "Alice A", Email: "alice@example.test"},
	"bob":     {ID: "bob-id", Username: "bob", Name: "Bob B", Email: "bob@example.test"},
	"mallory": {ID: "mallory-id", Username: "mallory", Name: "Mallory M", Email: "mallory@example.test"},
}

func (fakeUsers) GetUserByUsername(name string) (*db.User, error) {
	if u, ok := people[name]; ok {
		return u, nil
	}
	return nil, sql.ErrNoRows
}

// fakeConns holds at most one row and records each action as
// "Action first second", with the ids it was given.
type fakeConns struct {
	repository.ConnectionRepository
	row   *db.Connection
	list  []*repository.ConnectionWithUser
	err   error // returned by Accept, Decline and Remove
	calls []string
}

func (f *fakeConns) record(action, a, b string) error {
	f.calls = append(f.calls, action+" "+a+" "+b)
	return f.err
}
func (f *fakeConns) Request(a, b string) error { return f.record("Request", a, b) }
func (f *fakeConns) Accept(a, b string) error  { return f.record("Accept", a, b) }
func (f *fakeConns) Decline(a, b string) error { return f.record("Decline", a, b) }
func (f *fakeConns) Remove(a, b string) error  { return f.record("Remove", a, b) }
func (f *fakeConns) Get(string, string) (*db.Connection, error) {
	if f.row == nil {
		return nil, repository.ErrNotFound
	}
	return f.row, nil
}
func (f *fakeConns) List(string) ([]*repository.ConnectionWithUser, error) { return f.list, nil }

// call runs a handler as alice (or with no identity when asAlice is false).
func call(h http.HandlerFunc, body string, asAlice bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if asAlice {
		req = req.WithContext(auth.ContextWithIdentity(req.Context(),
			&auth.Identity{UserID: "alice-id", Username: "alice"}))
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func newHandler(conns *fakeConns) *Handler {
	return NewHandler(NewService(fakeUsers{}, conns, nil))
}

// The caller is the token's user, whatever ids the body carries, so nobody
// can act on a pair that is not theirs.
func TestActionsActOnlyAsTheTokenCaller(t *testing.T) {
	conns := &fakeConns{}
	h := newHandler(conns)
	body := `{"username":"bob","user_id":"mallory-id","requested_by":"mallory-id","caller":"mallory"}`
	for _, fn := range []http.HandlerFunc{h.Request, h.Accept, h.Decline, h.Remove} {
		if rec := call(fn, body, true); rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	}
	want := []string{"Request alice-id bob-id", "Accept alice-id bob-id", "Decline alice-id bob-id", "Remove alice-id bob-id"}
	if strings.Join(conns.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls %v, want %v", conns.calls, want)
	}
	if rec := call(h.Request, body, false); rec.Code != http.StatusInternalServerError {
		t.Errorf("no identity: status %d", rec.Code)
	}
}

func TestActionAnswersAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fn     func(*Handler, http.ResponseWriter, *http.Request)
		body   string
		err    error
		status int
		text   string
	}{
		{"accept", (*Handler).Accept, `{"username":"bob"}`, nil, 200, `"state":"connected"`},
		{"decline", (*Handler).Decline, `{"username":"bob"}`, nil, 200, `"state":"none"`},
		{"remove", (*Handler).Remove, `{"username":"bob"}`, nil, 200, `"state":"none"`},
		{"accept with no ask", (*Handler).Accept, `{"username":"bob"}`, repository.ErrNotFound, 404, "connection request not found"},
		{"decline with no ask", (*Handler).Decline, `{"username":"bob"}`, repository.ErrNotFound, 404, "connection request not found"},
		{"remove when not connected", (*Handler).Remove, `{"username":"bob"}`, repository.ErrNotFound, 404, "connection not found"},
		{"unknown username", (*Handler).Request, `{"username":"zed"}`, nil, 404, "user not found"},
		{"empty username", (*Handler).Remove, `{"username":"  "}`, nil, 400, "username is required"},
		{"bad json", (*Handler).Accept, `{`, nil, 400, "Invalid JSON payload"},
		{"yourself", (*Handler).Request, `{"username":"alice"}`, nil, 400, "you cannot connect with yourself"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHandler(&fakeConns{err: tc.err})
			rec := call(func(w http.ResponseWriter, r *http.Request) { tc.fn(h, w, r) }, tc.body, true)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.text) {
				t.Errorf("got %d %q, want %d containing %q", rec.Code, rec.Body, tc.status, tc.text)
			}
		})
	}
}

// The request answers with the state read back after the write.
func TestRequestAnswersTheStateReadBack(t *testing.T) {
	for _, tc := range []struct {
		row  *db.Connection
		want string
	}{
		{&db.Connection{Status: db.ConnectionStatusPending, RequestedBy: "alice-id"}, StateSent},
		{&db.Connection{Status: db.ConnectionStatusAccepted, RequestedBy: "bob-id"}, StateConnected},
	} {
		rec := call(newHandler(&fakeConns{row: tc.row}).Request, `{"username":"bob"}`, true)
		var p Person
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.State != tc.want || p.Username != "bob" {
			t.Errorf("got %s, want state %q", rec.Body, tc.want)
		}
	}
}

// A person who was declined can ask again, but not without end (F-013).
func TestAsksToOnePersonAreLimited(t *testing.T) {
	conns := &fakeConns{} // no row, as after each decline
	h := newHandler(conns)
	ask := func(username string, status int) {
		t.Helper()
		rec := call(h.Request, `{"username":"`+username+`"}`, true)
		if rec.Code != status || status == http.StatusTooManyRequests && strings.TrimSpace(rec.Body.String()) != ErrTooManyAsks.Error() {
			t.Errorf("asking %s: %d %q, want %d", username, rec.Code, rec.Body, status)
		}
	}
	// A repeat of an ask that still waits does not count.
	conns.row = &db.Connection{Status: db.ConnectionStatusPending, RequestedBy: "alice-id"}
	for range 5 {
		ask("bob", http.StatusOK)
	}
	conns.row, conns.calls = nil, nil
	for range 3 {
		ask("bob", http.StatusOK)
	}
	ask("bob", http.StatusTooManyRequests)
	if len(conns.calls) != 3 {
		t.Errorf("asks written: %v, want 3", conns.calls)
	}
	ask("mallory", http.StatusOK)
	// Answering their ask is never shut out.
	conns.row = &db.Connection{Status: db.ConnectionStatusPending, RequestedBy: "bob-id"}
	ask("bob", http.StatusOK)
}

// The search answers username, name and state, and never an email or an id.
func TestLookupGivesTheStateAndNoEmail(t *testing.T) {
	for _, tc := range []struct {
		username string
		row      *db.Connection
		want     string
	}{
		{"bob", nil, StateNone},
		{"bob", &db.Connection{Status: db.ConnectionStatusPending, RequestedBy: "alice-id"}, StateSent},
		{"bob", &db.Connection{Status: db.ConnectionStatusPending, RequestedBy: "bob-id"}, StateReceived},
		{"bob", &db.Connection{Status: db.ConnectionStatusAccepted, RequestedBy: "alice-id"}, StateConnected},
		{"alice", nil, StateSelf},
	} {
		rec := call(newHandler(&fakeConns{row: tc.row}).Lookup, `{"username":"`+tc.username+`"}`, true)
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: %v", rec.Body, err)
		}
		if len(got) != 3 || got["username"] != tc.username || got["state"] != tc.want || got["name"] == nil {
			t.Errorf("got %v, want state %q", got, tc.want)
		}
		if strings.Contains(rec.Body.String(), "@example.test") {
			t.Errorf("an email leaked: %s", rec.Body)
		}
	}
	rec := call(newHandler(&fakeConns{}).Lookup, `{"username":"zed"}`, true)
	if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != "User not found" {
		t.Errorf("unknown user: %d %q", rec.Code, rec.Body)
	}
}

func TestListGivesOneRowPerPersonWithItsState(t *testing.T) {
	at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	rec := call(newHandler(&fakeConns{}).List, "", true)
	if strings.TrimSpace(rec.Body.String()) != `{"connections":[]}` {
		t.Errorf("empty list: %s", rec.Body)
	}
	conns := &fakeConns{list: []*repository.ConnectionWithUser{
		{UserID: "bob-id", Username: "bob", Name: "Bob B", Status: db.ConnectionStatusAccepted, RequestedBy: "bob-id", CreatedAt: at, AcceptedAt: &at},
		{UserID: "dana-id", Username: "dana", Name: "Dana", Status: db.ConnectionStatusPending, RequestedBy: "dana-id", CreatedAt: at},
		{UserID: "omar-id", Username: "omar", Name: "Omar", Status: db.ConnectionStatusPending, RequestedBy: "alice-id", CreatedAt: at},
	}}
	rec = call(newHandler(conns).List, "", true)
	want := `{"connections":[` +
		`{"username":"bob","name":"Bob B","state":"connected","created_at":"2026-11-24T10:00:00Z","accepted_at":"2026-11-24T10:00:00Z","last_asked_at":null},` +
		`{"username":"dana","name":"Dana","state":"received","created_at":"2026-11-24T10:00:00Z","accepted_at":null,"last_asked_at":null},` +
		`{"username":"omar","name":"Omar","state":"sent","created_at":"2026-11-24T10:00:00Z","accepted_at":null,"last_asked_at":null}]}`
	if strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("got  %s\nwant %s", rec.Body, want)
	}
}
