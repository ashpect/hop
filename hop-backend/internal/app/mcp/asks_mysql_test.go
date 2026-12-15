package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/access"
	"github.com/conscience-ai/netlayer/internal/app/daemon"
	"github.com/conscience-ai/netlayer/internal/app/db"
)

// A request with no grant to an owner whose hop daemon pulls, against the test
// database (03-grants.md, 00-overview.md decision 24). The daemon's routes are
// wired as routes.go wires them, and the test plays the daemon: it polls and
// answers over HTTP. Only the parser's model is a fake, as in pathEnv.

// askEnv is a pathEnv whose owner runs a pull daemon.
type askEnv struct {
	*pathEnv
	route  *http.ServeMux
	secret string
}

func newAskEnv(t *testing.T) *askEnv {
	t.Helper()
	e := &askEnv{pathEnv: newPathEnv(t, true, true), secret: uuid.New().String()}
	if err := e.deps.Daemons.UpsertDaemon(e.owner.id, "", e.secret, "daemon", "generic", "sync", "", "pull"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.conn.Exec(`DELETE FROM daemons WHERE user_id = ?`, e.owner.id) })
	daemonHandler := daemon.NewDaemonHandler(e.deps.DaemonSvc)
	accessHandler := access.NewAccessHandler(
		access.NewAccessService(e.deps.Users, e.deps.Resources, e.deps.Grants, e.deps.Requests, e.deps.Hops))
	e.route = http.NewServeMux()
	e.route.HandleFunc("GET /api/v1/daemon/jobs", daemonHandler.Jobs)
	e.route.HandleFunc("POST /api/v1/daemon/jobs/{id}/result", daemonHandler.Result)
	e.route.HandleFunc("POST /api/v1/daemon/requests/{id}/decide", daemonHandler.AsOwner(accessHandler.DecideOnDevice))
	return e
}

// daemonCall sends one request to the daemon's routes as the owner's daemon.
func (e *askEnv) daemonCall(method, path, body string) (int, string) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Hop-User", e.owner.username)
	r.Header.Set("X-Hop-Secret", e.secret)
	w := httptest.NewRecorder()
	e.route.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// poll is one poll that does not wait, with or without asks=1.
func (e *askEnv) poll(asks bool) (int, string) {
	path := "/api/v1/daemon/jobs?wait=0"
	if asks {
		path += "&asks=1"
	}
	return e.daemonCall(http.MethodGet, path, "")
}

// decide is the owner's answer on the notification.
func (e *askEnv) decide(askID, body string) (int, string) {
	return e.daemonCall(http.MethodPost, "/api/v1/daemon/requests/"+askID+"/decide", body)
}

// pendingAsk returns the sender's pending ask on the owner's resource.
func (e *askEnv) pendingAsk(resourceType, permission string) *db.AccessRequest {
	e.t.Helper()
	resID, permID := e.resource(resourceType, permission)
	ask, err := e.deps.Requests.FindPending(e.sender.id, resID, permID)
	if err != nil {
		e.t.Fatalf("the pending ask for %s/%s: %v", resourceType, permission, err)
	}
	return ask
}

// askReply is the poll's whole reply with an ask: who asks and for what, and
// nothing of the request.
func (e *askEnv) askReply(askID, scope string) string {
	return `{"ask":{"request_id":"` + askID + `","sender":"` + e.sender.username +
		`","sender_name":"Rule Test","scope":"` + scope + `"}}` + "\n"
}

// jobReply is the poll's whole reply with a job: a plain request of version 1.
func (e *askEnv) jobReply(hopID, resourceType, action, msg string) string {
	return `{"schema_version":1,"hop_id":"` + hopID + `","from":{"user_id":"` + e.sender.id + `","username":"` +
		e.sender.username + `"},"to_user_id":"` + e.owner.id + `","scope":{"resource_type":"` + resourceType +
		`","action":"` + action + `"},"message":"` + msg + `"}` + "\n"
}

// Case 1 of 03-grants.md for an owner whose daemon pulls. The request with no
// grant is never queued: it waits, and the sender hears at once that it is not
// approved yet. The owner's daemon gets the ask only with asks=1, once, with
// nothing of the request in it, and a parked poll gets a new ask at once. A
// repeat joins the ask: no second ask, no second notification. Approve on the
// notification makes one grant and runs nothing, and the same request sent
// again goes through on the grant as a plain job.
func TestARequestWithNoGrantWaitsAndTheOwnerIsNotifiedOnce(t *testing.T) {
	e := newAskEnv(t)
	const msg, ok = "what is on it tomorrow", `{"status":"ok"}` + "\n"

	answer, isErr := e.send("calendar", "read", msg)
	if isErr || !strings.HasPrefix(answer, "Access request not approved yet.\nYou don't hold calendar/read on "+e.owner.username) ||
		!strings.Contains(answer, "(filed)") || !strings.Contains(answer, "resend the hop afterwards") {
		t.Fatalf("the sender's answer: %q", answer)
	}
	if h := e.theHop(); h.Status != db.HopStatusPendingApproval || h.Instruction != nil {
		t.Errorf("the request must wait, and keep no instruction to run: %s %v", h.Status, h.Instruction)
	}
	ask := e.pendingAsk("calendar", "read")

	if code, body := e.poll(false); code != http.StatusNoContent {
		t.Errorf("a poll without asks=1: %d %q", code, body)
	}
	if code, body := e.poll(true); code != http.StatusOK || body != e.askReply(ask.ID, "calendar/read") {
		t.Errorf("a poll with asks=1: %d %q, want %q", code, body, e.askReply(ask.ID, "calendar/read"))
	}
	if code, body := e.poll(true); code != http.StatusNoContent {
		t.Errorf("the ask was handed out again: %d %q", code, body)
	}

	answer, isErr = e.send("calendar", "read", msg)
	if isErr || !strings.HasPrefix(answer, "Access request not approved yet.") || !strings.Contains(answer, "(already pending)") {
		t.Errorf("the repeat's answer: %q", answer)
	}
	if n := e.count(`SELECT COUNT(*) FROM access_requests WHERE requester_id = ?`, e.sender.id); n != 1 {
		t.Errorf("a repeat made a second ask: %d asks", n)
	}
	for _, asks := range []bool{false, true} {
		if code, body := e.poll(asks); code != http.StatusNoContent {
			t.Errorf("after the repeat, a poll (asks %v): %d %q", asks, code, body)
		}
	}

	if code, body := e.decide(ask.ID, `{"decision":"approve","ttl_hours":2}`); code != http.StatusOK || body != ok {
		t.Errorf("approve on the notification: %d %q", code, body)
	}
	if n := e.count(`SELECT COUNT(*) FROM access_grants WHERE user_id = ? AND made_by = 'owner'
		AND expires_at > DATE_ADD(NOW(), INTERVAL 119 MINUTE)`, e.sender.id); n != 1 {
		t.Errorf("want one grant for two hours, got %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM hops WHERE from_user_id = ? AND status <> 'pending_approval'`, e.sender.id); n != 0 {
		t.Errorf("the approve moved %d requests: nothing may run", n)
	}
	if code, body := e.poll(true); code != http.StatusNoContent {
		t.Errorf("after the approve, a poll: %d %q", code, body)
	}

	// Sent again, it goes through on the grant: a plain job of version 1.
	done := make(chan string, 1)
	go func() { a, _ := e.send("calendar", "read", msg); done <- a }()
	code, body := e.daemonCall(http.MethodGet, "/api/v1/daemon/jobs?wait=10&asks=1", "")
	var hopID string
	if err := e.conn.QueryRow(`SELECT id FROM hops WHERE from_user_id = ? AND status = 'dispatched'`, e.sender.id).Scan(&hopID); err != nil {
		t.Fatalf("the claimed request: %v (poll %d %q)", err, code, body)
	}
	if job := e.jobReply(hopID, "calendar", "read", msg); code != http.StatusOK || body != job {
		t.Errorf("the job: %d %q, want %q", code, body, job)
	}
	if code, body := e.daemonCall(http.MethodPost, "/api/v1/daemon/jobs/"+hopID+"/result",
		`{"status":"ok","response_text":"lunch at noon"}`); code != http.StatusOK {
		t.Errorf("the result: %d %q", code, body)
	}
	if a := <-done; a != "DONE — "+e.owner.username+"'s agent handled your calendar/read request.\n\nlunch at noon" {
		t.Errorf("the sender's answer on the grant: %q", a)
	}

	// A new ask reaches a poll that is already parked at once, not at its
	// next look two seconds later.
	type polled struct {
		code int
		body string
		at   time.Time
	}
	parked := make(chan polled, 1)
	go func() {
		code, body := e.daemonCall(http.MethodGet, "/api/v1/daemon/jobs?wait=10&asks=1", "")
		parked <- polled{code, body, time.Now()}
	}()
	time.Sleep(500 * time.Millisecond)
	e.send("calendar", "write", "add lunch on friday")
	sent := time.Now()
	got := <-parked
	if want := e.askReply(e.pendingAsk("calendar", "write").ID, "calendar/write"); got.code != http.StatusOK ||
		got.body != want || got.at.Sub(sent) > time.Second {
		t.Errorf("the parked poll: %d %q after %v, want %q at once", got.code, got.body, got.at.Sub(sent), want)
	}
}

// Only an ask that still waits is handed out. A reject on the notification
// refuses the waiting request, and the sender hears "Denied by the owner.";
// an approve on the dashboard and a removed connection take the ask away too.
func TestOnlyAWaitingAskIsHandedOut(t *testing.T) {
	e := newAskEnv(t)
	e.send("calendar", "read", "what is on it tomorrow")
	e.send("calendar", "write", "add lunch on friday")
	e.send("notes", "read", "show the shopping list")
	rejected, approved, removed := e.pendingAsk("calendar", "read"), e.pendingAsk("calendar", "write"), e.pendingAsk("notes", "read")
	refused := func(hopID, reason, basis string) {
		t.Helper()
		h, err := e.deps.Hops.GetByID(hopID)
		if err != nil || h.Status != db.HopStatusDenied || deref(h.StatusReason) != reason || deref(h.DecisionBasis) != basis {
			t.Errorf("the waiting request: %+v %v; want denied, %q, %q", h, err, reason, basis)
		}
		e.status(hopID, reason, true)
	}

	if code, body := e.decide(rejected.ID, `{"decision":"reject"}`); code != http.StatusOK || body != `{"status":"ok"}`+"\n" {
		t.Errorf("reject on the notification: %d %q", code, body)
	}
	refused(*rejected.HopID, db.DeniedByOwner, "owner-reject")
	if code, body := e.decide(rejected.ID, `{"decision":"approve"}`); code != http.StatusBadRequest || body != "request already decided\n" {
		t.Errorf("approve after the reject: %d %q", code, body)
	}

	svc := access.NewAccessService(e.deps.Users, e.deps.Resources, e.deps.Grants, e.deps.Requests, e.deps.Hops)
	if _, err := svc.Decide(approved.ID, e.owner.username, "approve", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.deps.Connections.Remove(e.owner.id, e.sender.id); err != nil {
		t.Fatal(err)
	}
	refused(*removed.HopID, db.NotConnected, "connection-removed")

	if code, body := e.poll(true); code != http.StatusNoContent {
		t.Errorf("an ask that no longer waits was handed out: %d %q", code, body)
	}
}

// A job that waits goes out before an ask, even an older ask. A request that
// waits for the owner is never a job, even one queued with its ask's id as an
// older server queued it for the approval card: it has no grant.
func TestAJobGoesOutBeforeAnAskAndAWaitingRequestNever(t *testing.T) {
	e := newAskEnv(t)
	e.send("calendar", "read", "what is on it tomorrow")
	ask, waiting := e.pendingAsk("calendar", "read"), e.theHop()
	if _, err := e.conn.Exec(`UPDATE hops SET status = 'queued', approval_request_id = ?, instruction = ?,
		created_at = created_at - INTERVAL 1 MINUTE WHERE id = ?`, ask.ID, "what is on it tomorrow", waiting.ID); err != nil {
		t.Fatal(err)
	}
	resID, permID := e.resource("calendar", "write")
	if err := e.deps.Grants.Upsert(e.sender.id, resID, permID, 3600); err != nil { // a job is only a request with a grant
		t.Fatal(err)
	}
	rt, action, basis, msg := "calendar", "write", "grant:direct", "add lunch on friday"
	job, err := e.deps.Hops.Create(&db.Hop{ID: uuid.New().String(), FromUserID: e.sender.id, ToUserID: &e.owner.id,
		ToHandle: e.owner.username, ResourceID: &resID, ResourceType: &rt, Action: &action, Message: msg,
		Instruction: &msg, DecisionBasis: &basis, Status: db.HopStatusQueued})
	if err != nil {
		t.Fatal(err)
	}

	if code, body := e.poll(true); code != http.StatusOK || body != e.jobReply(job.ID, rt, action, msg) {
		t.Errorf("the first poll: %d %q, want the job", code, body)
	}
	if code, body := e.poll(true); code != http.StatusOK || body != e.askReply(ask.ID, "calendar/read") {
		t.Errorf("the second poll: %d %q, want the ask", code, body)
	}
	for _, asks := range []bool{false, true} {
		if code, body := e.poll(asks); code != http.StatusNoContent {
			t.Errorf("a request that waits for the owner was handed out (asks %v): %d %q", asks, code, body)
		}
	}
}

// Two first requests for the same thing at the same moment file one ask: the
// later one joins it, and the owner is notified once.
func TestTwoFirstRequestsAtOnceFileOneAsk(t *testing.T) {
	e := newAskEnv(t)
	scopes := [][2]string{{"calendar", "read"}, {"calendar", "write"}, {"documents", "read"}, {"documents", "write"},
		{"reminder", "read"}, {"reminder", "write"}, {"notes", "read"}, {"notes", "write"}, {"contacts", "read"}}
	for _, sc := range scopes {
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 2 {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; e.send(sc[0], sc[1], "what is there") }()
		}
		close(start)
		wg.Wait()
	}
	if n := e.count(`SELECT COUNT(*) FROM access_requests WHERE requester_id = ? AND status = 'pending'`, e.sender.id); n != len(scopes) {
		t.Errorf("%d waiting asks for %d things each asked twice at once, want one each", n, len(scopes))
	}
	if n := e.count(`SELECT COUNT(*) FROM hops WHERE from_user_id = ? AND status = 'pending_approval'
		AND approval_request_id IS NOT NULL`, e.sender.id); n != len(scopes) {
		t.Errorf("%d requests joined a waiting ask, want %d", n, len(scopes))
	}
	notified := 0
	for code, _ := e.poll(true); code == http.StatusOK; code, _ = e.poll(true) {
		notified++
	}
	if notified != len(scopes) {
		t.Errorf("%d notifications, want %d", notified, len(scopes))
	}
}
