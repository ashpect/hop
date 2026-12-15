package access

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/crypto"
	"github.com/conscience-ai/netlayer/internal/app/daemon"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Every answer of the notification's route, with fakes: an approve or a
// reject answers {"status":"ok"} and runs nothing, a known error is a 400
// with its text, and a database error is a 500 without its text.
func TestDecideOnDeviceAnswers(t *testing.T) {
	const ok = `{"status":"ok"}`
	for _, tc := range []struct {
		name, as, body string
		decided        bool  // the ask was answered before
		readErr        error // the database fails
		code           int
		reply          string
		grants, reject int
	}{
		{"approve", "owner", `{"decision":"approve"}`, false, nil, 200, ok, 1, 0},
		{"approve for a day", "owner", `{"decision":"approve","ttl_hours":24}`, false, nil, 200, ok, 1, 0},
		{"approve from an old daemon, naming its request", "owner", `{"decision":"approve","hop_id":"hop-1"}`, false, nil, 200, ok, 1, 0},
		{"reject", "owner", `{"decision":"reject"}`, false, nil, 200, ok, 0, 1},
		{"already decided", "owner", `{"decision":"approve"}`, true, nil, 400, "request already decided", 0, 0},
		{"not the owner", "stranger", `{"decision":"approve"}`, false, nil, 400, "only the resource owner can decide this request", 0, 0},
		{"a bad ttl", "owner", `{"decision":"approve","ttl_hours":0}`, false, nil, 400, "ttl_hours must be positive or -1 for forever", 0, 0},
		{"a bad decision", "owner", `{"decision":"maybe"}`, false, nil, 400, "decision must be approve or reject", 0, 0},
		{"a bad body", "owner", `{"decision":`, false, nil, 400, "bad request body", 0, 0},
		{"the database fails", "owner", `{"decision":"approve"}`, false, errors.New("dial tcp 10.0.0.7:3306: secret detail"), 500, "internal error", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := grantRequest()
			if tc.decided {
				req.Status = db.AccessRequestStatusApproved
			}
			svc, grants, requests := serviceWith(req)
			requests.readErr = tc.readErr

			r := httptest.NewRequest(http.MethodPost, "/api/v1/daemon/requests/req-1/decide", strings.NewReader(tc.body))
			r.SetPathValue("id", "req-1")
			r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: "u-1", Username: tc.as}))
			w := httptest.NewRecorder()
			NewAccessHandler(svc).DecideOnDevice(w, r)

			if got := strings.TrimSuffix(w.Body.String(), "\n"); w.Code != tc.code || got != tc.reply {
				t.Errorf("got %d %q, want %d %q", w.Code, got, tc.code, tc.reply)
			}
			if grants.upserts != tc.grants || requests.rejects != tc.reject {
				t.Errorf("grants %d, rejects %d; want %d, %d", grants.upserts, requests.rejects, tc.grants, tc.reject)
			}
			if tc.code == 400 && !tc.decided && requests.req.Status != db.AccessRequestStatusPending {
				t.Errorf("a refused answer recorded %s", requests.req.Status)
			}
		})
	}
}

// The owner's lookup by name, on both routes: a missing owner keeps its known
// answer, and a database that fails the lookup is a 500 without its text.
func TestDecideApproverLookup(t *testing.T) {
	dbErr := errors.New("dial tcp 10.0.0.7:3306: secret detail")
	for _, tc := range []struct {
		name, as  string
		dashboard bool
		err       error
		code      int
		reply     string
	}{
		{"device, no such owner", "nobody", false, nil, 400, "approver not found"},
		{"device, the database fails", "owner", false, dbErr, 500, "internal error"},
		{"dashboard, no such owner", "nobody", true, nil, 404, "approver not found"},
		{"dashboard, the database fails", "owner", true, dbErr, 500, "internal error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, grants, requests := serviceWith(grantRequest())
			svc.userRepo.(*fakeUserRepo).err = tc.err
			h, body := NewAccessHandler(svc).DecideOnDevice, `{"decision":"approve"}`
			if tc.dashboard {
				h, body = NewAccessHandler(svc).Decide, `{"request_id":"req-1","decision":"approve"}`
			}
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			r.SetPathValue("id", "req-1")
			r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: "u-1", Username: tc.as}))
			w := httptest.NewRecorder()
			h(w, r)

			if got := strings.TrimSuffix(w.Body.String(), "\n"); w.Code != tc.code || got != tc.reply {
				t.Errorf("got %d %q, want %d %q", w.Code, got, tc.code, tc.reply)
			}
			if grants.upserts != 0 || requests.req.Status != db.AccessRequestStatusPending {
				t.Errorf("recorded %d grants, ask %s", grants.upserts, requests.req.Status)
			}
		})
	}
}

// brokenCatalog is a resource repository whose database fails every lookup.
type brokenCatalog struct {
	repository.ResourceRepository
}

func (brokenCatalog) GetResourceTypeInCatalog(string, string) (*db.ResourceType, error) {
	return nil, errors.New("dial tcp 10.0.0.7:3306: secret detail")
}

// The dashboard's lists, the access check and the revoke say "not found" only
// when nothing matched. A lookup that fails is a 500 "internal error" without
// its text: never a 404, and never "no live grant".
func TestALookupThatFailsIsNotANotFound(t *testing.T) {
	type route = func(*AccessHandler, http.ResponseWriter, *http.Request)
	revoke := func(body string) route {
		return func(h *AccessHandler, w http.ResponseWriter, r *http.Request) {
			h.RevokeGrant(w, httptest.NewRequestWithContext(r.Context(), http.MethodPost, "/", strings.NewReader(body)))
		}
	}
	for _, c := range []struct {
		name    string
		route   route
		missing string // the 404 for an account that does not exist
	}{
		{"requests", (*AccessHandler).Requests, "user not found"},
		{"grants", (*AccessHandler).Grants, "user not found"},
		{"resources", (*AccessHandler).Resources, "user not found"},
		{"hops", (*AccessHandler).Hops, "user not found"},
		{"check", (*AccessHandler).Check, "requester not found"},
		{"revoke all", revoke(`{"grantee_username":"stranger"}`), "user not found"},
		{"revoke one", revoke(`{"grantee_username":"stranger","resource_type":"calendar","permission":"read"}`), "receiver not found"},
	} {
		for as, want := range map[string]string{"ghost": "404 " + c.missing, "owner": "500 internal error"} {
			svc, _, _ := serviceWith(grantRequest())
			if as == "owner" {
				svc.userRepo.(*fakeUserRepo).err = errors.New("dial tcp 10.0.0.7:3306: secret detail")
			}
			r := httptest.NewRequest(http.MethodGet, "/?receiver=owner&resource_type=calendar&permission=read", nil)
			r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: as + "-1", Username: as}))
			w := httptest.NewRecorder()
			c.route(NewAccessHandler(svc), w, r)
			if got := fmt.Sprintf("%d %s", w.Code, strings.TrimSpace(w.Body.String())); got != want {
				t.Errorf("%s as %s: %s, want %s", c.name, as, got, want)
			}
		}
	}

	// The receiver's catalog cannot be read: that is no answer about a grant.
	svc, _, _ := serviceWith(grantRequest())
	svc.resourceRepo = brokenCatalog{}
	r := httptest.NewRequest(http.MethodGet, "/?receiver=owner&resource_type=calendar&permission=read", nil)
	r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: "stranger-1", Username: "stranger"}))
	w := httptest.NewRecorder()
	NewAccessHandler(svc).Check(w, r)
	if got := fmt.Sprintf("%d %s", w.Code, strings.TrimSpace(w.Body.String())); got != "500 internal error" {
		t.Errorf("check with the catalog lookup failing: %s, want 500 internal error", got)
	}
}

// A ttl_hours that would end the grant after 2038-01-19, the last second
// expires_at holds, is a 400 on both decide routes, and nothing is recorded.
// It is checked before the multiply: 2562048 hours would wrap round to the
// past, and 2^51 to 0, which is forever. The last hour that fits still
// approves.
func TestDecideRefusesAGrantThatEndsAfter2038(t *testing.T) {
	last := (maxGrantEnd - time.Now().Unix()) / 3600 // the most hours that fit now; one more or one less is clear of the hour turning
	for _, hours := range []int64{last + 1, 100000, 2562048, 1 << 51} {
		for _, dashboard := range []bool{false, true} {
			svc, grants, requests := serviceWith(grantRequest())
			h, body := NewAccessHandler(svc).DecideOnDevice, fmt.Sprintf(`{"decision":"approve","ttl_hours":%d}`, hours)
			if dashboard {
				h, body = NewAccessHandler(svc).Decide, fmt.Sprintf(`{"request_id":"req-1","decision":"approve","ttl_hours":%d}`, hours)
			}
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			r.SetPathValue("id", "req-1")
			r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: testOwnerID, Username: "owner"}))
			w := httptest.NewRecorder()
			h(w, r)
			if got := strings.TrimSuffix(w.Body.String(), "\n"); w.Code != http.StatusBadRequest || got != ttlTooLong ||
				grants.upserts != 0 || requests.req.Status != db.AccessRequestStatusPending {
				t.Errorf("ttl_hours %d (dashboard %v): %d %q, %d grants, ask %s; want 400 %q and nothing recorded",
					hours, dashboard, w.Code, got, grants.upserts, requests.req.Status, ttlTooLong)
			}
		}
	}

	svc, grants, _ := serviceWith(grantRequest())
	fits := int(last - 1)
	resp, err := svc.Decide("req-1", "owner", "approve", &fits)
	if err != nil || grants.upserts != 1 || resp.ExpiresAt == nil || resp.ExpiresAt.Unix() > maxGrantEnd {
		t.Errorf("ttl_hours %d: %+v, %v, %d grants; want a grant that ends by 2038-01-19", fits, resp, err, grants.upserts)
	}
}

// routeEnv is the notification's route over HTTP against the test database,
// wired as routes.go wires it: the daemon's secret first, then the access
// handler. The owner has a pull daemon; the sender asks for the owner's
// calendar.
type routeEnv struct {
	conn       *sql.DB
	route      *http.ServeMux
	requests   repository.AccessRequestRepository
	hops       repository.HopRepository
	grants     repository.AccessGrantRepository
	owner      string
	ownerName  string
	sender     string
	resourceID string
	permID     int
	secret     string
}

func newRouteEnv(t *testing.T) *routeEnv {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set, so the MySQL-backed decide route test is skipped")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	if err := database.PopulateDefaultResources(); err != nil {
		t.Fatal(err)
	}
	if err := database.PopulateDefaultPermissions(); err != nil {
		t.Fatal(err)
	}
	cipher, err := crypto.New("")
	if err != nil {
		t.Fatal(err)
	}
	users, resources := repository.NewUserRepository(database), repository.NewResourceRepository(database)
	daemons := repository.NewDaemonRepository(database, cipher)
	e := &routeEnv{conn: database.Conn(), requests: repository.NewAccessRequestRepository(database),
		hops: repository.NewHopRepository(database), grants: repository.NewAccessGrantRepository(database),
		secret: uuid.New().String()}
	e.owner, e.ownerName = e.addUser(t)
	e.sender, _ = e.addUser(t)
	conns := repository.NewConnectionRepository(database) // only a connection can ask
	if err := conns.Request(e.sender, e.owner); err != nil {
		t.Fatal(err)
	}
	if err := conns.Accept(e.owner, e.sender); err != nil {
		t.Fatal(err)
	}

	if err := resources.EnsureDefaultResources(e.owner); err != nil {
		t.Fatal(err)
	}
	rt, err := resources.GetResourceTypeInCatalog(e.owner, "calendar")
	if err != nil {
		t.Fatal(err)
	}
	res, err := resources.GetResourceByOwnerAndType(e.owner, rt.ID)
	if err != nil {
		t.Fatal(err)
	}
	perm, err := resources.GetPermissionByTypeAndName(rt.ID, "read")
	if err != nil {
		t.Fatal(err)
	}
	e.resourceID, e.permID = res.ID, perm.ID
	if err := daemons.UpsertDaemon(e.owner, "", e.secret, "daemon", "generic", "sync", "", "pull"); err != nil {
		t.Fatal(err)
	}

	daemonHandler := daemon.NewDaemonHandler(daemon.NewDaemonService(daemons, users, e.hops, e.requests, false))
	accessHandler := NewAccessHandler(NewAccessService(users, resources, e.grants, e.requests, e.hops))
	e.route = http.NewServeMux()
	e.route.HandleFunc("POST /api/v1/daemon/requests/{id}/decide", daemonHandler.AsOwner(accessHandler.DecideOnDevice))
	return e
}

// addUser inserts a user. Its cleanup deletes every row the test wrote for
// them, children first.
func (e *routeEnv) addUser(t *testing.T) (string, string) {
	t.Helper()
	id := uuid.New().String()
	name := "dr-" + id[:8]
	if _, err := e.conn.Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?)`,
		id, name, "Decide Route", name+"@example.test", "x"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mine := `(SELECT id FROM resources WHERE owner_id = ?)`
		for _, q := range []string{
			`DELETE FROM access_requests WHERE requester_id = ? OR resource_id IN ` + mine,
			`DELETE FROM hops WHERE from_user_id = ? OR to_user_id = ?`,
			`DELETE FROM access_grants WHERE user_id = ? OR resource_id IN ` + mine,
			`DELETE FROM connections WHERE user_low = ? OR user_high = ?`,
		} {
			e.conn.Exec(q, id, id)
		}
		e.conn.Exec(`DELETE FROM daemons WHERE user_id = ?`, id)
		e.conn.Exec(`DELETE FROM resources WHERE owner_id = ?`, id)
		e.conn.Exec(`DELETE FROM users WHERE id = ?`, id)
	})
	return id, name
}

// waiting records the sender's request to the owner, waiting for the owner;
// with askID it is a repeat that joined that ask.
func (e *routeEnv) waiting(t *testing.T, askID string) *db.Hop {
	t.Helper()
	h := &db.Hop{ID: uuid.New().String(), FromUserID: e.sender, ToUserID: &e.owner, ToHandle: e.ownerName,
		ResourceID: &e.resourceID, Message: "m", Status: db.HopStatusPendingApproval}
	if askID != "" {
		h.ApprovalRequestID = &askID
	}
	created, err := e.hops.Create(h)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

// ask files the sender's pending ask on the owner's calendar, with the
// request that filed it.
func (e *routeEnv) ask(t *testing.T) (*db.AccessRequest, *db.Hop) {
	t.Helper()
	filed := e.waiting(t, "")
	r, err := e.requests.Create(&db.AccessRequest{ID: uuid.New().String(), HopID: &filed.ID, RequesterID: e.sender,
		ResourceID: e.resourceID, PermissionID: e.permID, Status: db.AccessRequestStatusPending})
	if err != nil {
		t.Fatal(err)
	}
	return r, filed
}

// post sends body to the route for the ask, as the owner's daemon with secret.
func (e *routeEnv) post(askID, secret, body string) (int, string) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/daemon/requests/"+askID+"/decide", strings.NewReader(body))
	r.Header.Set("X-Hop-User", e.ownerName)
	r.Header.Set("X-Hop-Secret", secret)
	w := httptest.NewRecorder()
	e.route.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (e *routeEnv) askStatus(t *testing.T, id string) db.AccessRequestStatus {
	t.Helper()
	r, err := e.requests.GetByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return r.Status
}

func (e *routeEnv) granted(t *testing.T) bool {
	t.Helper()
	ok, err := e.grants.CheckAccess(e.sender, e.resourceID, e.permID)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func (e *routeEnv) hopNow(t *testing.T, id string) *db.Hop {
	t.Helper()
	h, err := e.hops.GetByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// The notification's route over HTTP against the test database: the
// daemon's secret, a bad body with nothing recorded, an approve that makes one
// grant of one hour made by the owner, as the dashboard's does, runs nothing
// and marks the waiting request approved, a second tap, and a reject that
// refuses every request waiting on its ask.
func TestDaemonDecideRouteOverHTTP(t *testing.T) {
	e := newRouteEnv(t)
	const ok = `{"status":"ok"}` + "\n"

	ask, filed := e.ask(t)
	if code, body := e.post(ask.ID, "not-the-secret", `{"decision":"approve"}`); code != http.StatusUnauthorized {
		t.Errorf("a wrong secret: %d %q", code, body)
	}
	if code, body := e.post(ask.ID, e.secret, `{"decision":`); code != 400 || body != "bad request body\n" {
		t.Errorf("a bad body: %d %q", code, body)
	}
	if s := e.askStatus(t, ask.ID); s != db.AccessRequestStatusPending || e.granted(t) {
		t.Fatalf("nothing may be recorded before a good answer: ask %s, granted %v", s, e.granted(t))
	}

	if code, body := e.post(ask.ID, e.secret, `{"decision":"approve"}`); code != 200 || body != ok {
		t.Errorf("an approve: %d %q, want 200 %q", code, body, ok)
	}
	var grants int
	if err := e.conn.QueryRow(`SELECT COUNT(*) FROM access_grants
		WHERE user_id = ? AND resource_id = ? AND permission_id = ? AND made_by = 'owner'
		  AND expires_at BETWEEN DATE_ADD(NOW(), INTERVAL 59 MINUTE) AND DATE_ADD(NOW(), INTERVAL 61 MINUTE)`,
		e.sender, e.resourceID, e.permID).Scan(&grants); err != nil || grants != 1 {
		t.Errorf("want one grant of one hour made by the owner, got %d (%v)", grants, err)
	}
	if s, h := e.askStatus(t, ask.ID), e.hopNow(t, filed.ID); s != db.AccessRequestStatusApproved ||
		h.Status != db.HopStatusPendingApproval || deref(h.DecisionBasis) != "owner-approve" {
		t.Errorf("after the yes: ask %s, the waiting request %s %q; nothing may run, and it is marked approved",
			s, h.Status, deref(h.DecisionBasis))
	}
	if code, body := e.post(ask.ID, e.secret, `{"decision":"approve"}`); code != 400 || body != "request already decided\n" {
		t.Errorf("a second tap: %d %q", code, body)
	}

	// A reject refuses the request that filed the ask and the repeat that
	// joined it.
	rejected, filed2 := e.ask(t)
	waiting := []*db.Hop{filed2, e.waiting(t, rejected.ID)}
	if code, body := e.post(rejected.ID, e.secret, `{"decision":"reject"}`); code != 200 || body != ok {
		t.Errorf("a reject: %d %q, want 200 %q", code, body, ok)
	}
	if s := e.askStatus(t, rejected.ID); s != db.AccessRequestStatusRejected {
		t.Errorf("the rejected ask: %s", s)
	}
	for _, h := range waiting {
		if got := e.hopNow(t, h.ID); got.Status != db.HopStatusDenied || deref(got.StatusReason) != db.DeniedByOwner ||
			deref(got.DecisionBasis) != "owner-reject" {
			t.Errorf("a request waiting on the rejected ask: %s %q %q", got.Status, deref(got.StatusReason), deref(got.DecisionBasis))
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
