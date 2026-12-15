package repository

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// clearPairs deletes the rows these tests write between their users. It is
// registered after every seed and addUser, so it runs first: the users'
// own cleanups then find nothing that still points at them.
func clearPairs(t *testing.T, conn *sql.DB, ids ...string) {
	t.Cleanup(func() {
		ctx := context.Background()
		for _, id := range ids {
			conn.ExecContext(ctx, `DELETE FROM connections WHERE user_low = ? OR user_high = ?;`, id, id)
			conn.ExecContext(ctx, `DELETE FROM access_grants WHERE user_id = ?;`, id)
			conn.ExecContext(ctx, `DELETE FROM access_requests WHERE requester_id = ? OR approver_id = ?;`, id, id)
		}
		// After every id's asks, which point at their hops.
		for _, id := range ids {
			conn.ExecContext(ctx, `DELETE FROM hops WHERE from_user_id = ? OR to_user_id = ?;`, id, id)
		}
	})
}

func mysqlErrNumber(err error) uint16 {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number
	}
	return 0
}

func mustRow(t *testing.T, repo ConnectionRepository, a, b string) *db.Connection {
	t.Helper()
	c, err := repo.Get(a, b)
	if err != nil {
		t.Fatalf("Get(%s, %s): %v", a, b, err)
	}
	return c
}

func TestConnectionRequestAcceptAndDecline(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewConnectionRepository(database)
	a, b, c, d := addUser(t, conn), addUser(t, conn), addUser(t, conn), addUser(t, conn)
	clearPairs(t, conn, a, b, c, d)

	// A asks B: pending. A asking again changes nothing.
	for range 2 {
		if err := repo.Request(a, b); err != nil {
			t.Fatal(err)
		}
		row := mustRow(t, repo, b, a) // either order
		if row.Status != db.ConnectionStatusPending || row.RequestedBy != a || row.AcceptedAt != nil {
			t.Fatalf("after A asks: %+v", row)
		}
	}
	if ok, _ := repo.AreConnected(a, b); ok {
		t.Error("a pending pair is not connected")
	}

	// Nobody but B can accept: not A (her own ask), not C (not in the pair).
	if err := repo.Accept(a, b); !errors.Is(err, ErrNotFound) {
		t.Errorf("A accepting her own ask: %v", err)
	}
	for _, err := range []error{repo.Accept(c, a), repo.Decline(c, a), repo.Remove(c, a), repo.Remove(a, b)} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("an action on a pair that is not yours, or remove of a pending row: %v", err)
		}
	}
	if row := mustRow(t, repo, a, b); row.Status != db.ConnectionStatusPending {
		t.Fatalf("the pending row was touched: %+v", row)
	}

	// B accepts.
	if err := repo.Accept(b, a); err != nil {
		t.Fatal(err)
	}
	if row := mustRow(t, repo, a, b); row.Status != db.ConnectionStatusAccepted || row.AcceptedAt == nil || row.RequestedBy != a {
		t.Fatalf("after B accepts: %+v", row)
	}
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		if ok, err := repo.AreConnected(pair[0], pair[1]); !ok || err != nil {
			t.Errorf("AreConnected%v = %v, %v", pair, ok, err)
		}
	}
	if ok, _ := repo.AreConnected(a, c); ok {
		t.Error("A and C are not connected")
	}
	// Decline never touches an accepted row, and a second accept finds nothing.
	if err := repo.Decline(a, b); !errors.Is(err, ErrNotFound) {
		t.Errorf("decline on an accepted row: %v", err)
	}
	if err := repo.Accept(b, a); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second accept: %v", err)
	}
	// Asking an existing connection changes nothing.
	if err := repo.Request(b, a); err != nil {
		t.Fatal(err)
	}
	if row := mustRow(t, repo, a, b); row.Status != db.ConnectionStatusAccepted || row.RequestedBy != a {
		t.Fatalf("asking a connection changed the row: %+v", row)
	}

	// Crossed asks: A asks C, then C asks A, and the pair is connected.
	if err := repo.Request(a, c); err != nil {
		t.Fatal(err)
	}
	if err := repo.Request(c, a); err != nil {
		t.Fatal(err)
	}
	if row := mustRow(t, repo, c, a); row.Status != db.ConnectionStatusAccepted || row.AcceptedAt == nil || row.RequestedBy != a {
		t.Fatalf("crossed asks: %+v", row)
	}

	// Decline (by the one asked) and cancel (by the asker) delete the row,
	// and the two can ask again.
	if err := repo.Request(d, a); err != nil {
		t.Fatal(err)
	}
	if err := repo.Decline(a, d); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(a, d); !errors.Is(err, ErrNotFound) {
		t.Fatalf("declined row still there: %v", err)
	}
	if err := repo.Request(a, d); err != nil {
		t.Fatal(err)
	}
	if row := mustRow(t, repo, a, d); row.Status != db.ConnectionStatusPending || row.RequestedBy != a {
		t.Fatalf("a fresh ask after a decline: %+v", row)
	}
	if err := repo.Decline(a, d); err != nil {
		t.Fatal(err)
	}
	if err := repo.Decline(a, d); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second cancel: %v", err)
	}

	// List: B and C, the other person's side, by username.
	list, err := repo.List(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("List(A) = %d rows", len(list))
	}
	for _, r := range list {
		if (r.UserID != b && r.UserID != c) || r.Username == "" || r.Name != "Store Test" ||
			r.Status != db.ConnectionStatusAccepted || r.AcceptedAt == nil {
			t.Errorf("List row: %+v", r)
		}
	}
	if list[0].Username > list[1].Username {
		t.Errorf("List is not ordered by username: %s, %s", list[0].Username, list[1].Username)
	}

	// The table itself holds the pair: low before high, never yourself,
	// one row per pair.
	lo, hi := a, b
	if lo > hi {
		lo, hi = hi, lo
	}
	ctx := context.Background()
	insert := `INSERT INTO connections (user_low, user_high, requested_by, status) VALUES (?, ?, ?, 'pending');`
	if _, err := conn.ExecContext(ctx, insert, hi, lo, a); mysqlErrNumber(err) != 3819 {
		t.Errorf("reversed pair: want CHECK error 3819, got %v", err)
	}
	if _, err := conn.ExecContext(ctx, insert, a, a, a); mysqlErrNumber(err) != 3819 {
		t.Errorf("a person paired with themselves: want CHECK error 3819, got %v", err)
	}
	if _, err := conn.ExecContext(ctx, insert, lo, hi, a); mysqlErrNumber(err) != 1062 {
		t.Errorf("a second row for the pair: want duplicate key 1062, got %v", err)
	}
}

func TestRemoveConnectionClearsBothDirections(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewConnectionRepository(database)
	grants := NewAccessGrantRepository(database)
	requests := NewAccessRequestRepository(database)
	hops := NewHopRepository(database)
	rules := NewRuleRepository(database)
	fa, fb := seed(t, database), seed(t, database)
	a, b, c := fa.userID, fb.userID, addUser(t, conn)
	clearPairs(t, conn, a, b, c)
	now, _ := clock()

	if err := repo.Request(a, b); err != nil {
		t.Fatal(err)
	}
	if err := repo.Accept(b, a); err != nil {
		t.Fatal(err)
	}
	connect(t, database, c, a) // C asks A below, and only a connection can ask

	// Grants both ways, and C's grant on A's calendar.
	for _, g := range []struct {
		user string
		f    fixture
	}{{a, fb}, {b, fa}, {c, fa}} {
		if err := grants.Upsert(g.user, g.f.resourceID, g.f.permID, 0); err != nil {
			t.Fatal(err)
		}
	}
	// Each one's rules about the other, A's rule about C, and a rule about B
	// that A revoked an hour ago. B's grant on A's resource is now the rule's.
	ruleAB := addRule(t, conn, a, b, "calendar", "read", "allow", now-60, nil)
	ruleBA := addRule(t, conn, b, a, "notes", "read", "deny", now-60, nil)
	ruleAC := addRule(t, conn, a, c, "calendar", "read", "deny", now-60, nil)
	ruleOld := addRule(t, conn, a, b, "calendar", "write", "deny", now-60, nil)
	if _, err := conn.Exec(`UPDATE rules SET status = 'revoked', revoked_at = FROM_UNIXTIME(?) WHERE id = ?`,
		now-3600, ruleOld); err != nil {
		t.Fatal(err)
	}
	if err := rules.MakeGrant(b, fa.resourceID, fa.permID, ruleAB); err != nil {
		t.Fatal(err)
	}

	// waiting records a request to f's owner; marker links it to an ask.
	waiting := func(from string, f fixture, status db.HopStatus, marker string) *db.Hop {
		t.Helper()
		h := &db.Hop{ID: uuid.New().String(), FromUserID: from, ToUserID: &f.userID, ToHandle: "x",
			ResourceID: &f.resourceID, Message: "m", Status: status}
		if marker != "" {
			h.ApprovalRequestID = &marker
		}
		created, err := hops.Create(h)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	ask := func(requester string, f fixture, hopID *string) string {
		t.Helper()
		r, err := requests.Create(&db.AccessRequest{ID: uuid.New().String(), HopID: hopID, RequesterID: requester,
			ResourceID: f.resourceID, PermissionID: f.permID, Status: db.AccessRequestStatusPending})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	// A's and B's requests wait on their asks, and so does C's; a repeat of
	// A's joined an ask that B approved since.
	hopAB, hopBA, hopCA := waiting(a, fb, db.HopStatusPendingApproval, ""),
		waiting(b, fa, db.HopStatusPendingApproval, ""), waiting(c, fa, db.HopStatusPendingApproval, "")
	askAB, askBA, askCA, approved := ask(a, fb, &hopAB.ID), ask(b, fa, &hopBA.ID), ask(c, fa, &hopCA.ID), ask(a, fb, nil)
	answered := waiting(a, fb, db.HopStatusPendingApproval, approved)
	if err := requests.Decide(approved, db.AccessRequestStatusApproved, b); err != nil {
		t.Fatal(err)
	}

	if err := repo.Remove(a, b); err != nil {
		t.Fatal(err)
	}

	// Each one's rules about the other are revoked; A's rule about C stays,
	// and a rule revoked before keeps its own moment.
	rule := func(id int64, owner string) *RuleWithNames {
		t.Helper()
		r, err := rules.Get(id, owner)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, r := range []*RuleWithNames{rule(ruleAB, a), rule(ruleBA, b)} {
		if r.Status != "revoked" || r.RevokedAt == nil {
			t.Errorf("a rule between A and B must be revoked: %+v", r)
		}
	}
	if r := rule(ruleAC, a); r.Status != "active" {
		t.Errorf("A's rule about C must stay: %+v", r)
	}
	if r := rule(ruleOld, a); r.RevokedAt == nil || r.RevokedAt.Unix() != now-3600 {
		t.Errorf("a rule revoked before keeps its revoked_at: %v", r.RevokedAt)
	}
	// The requests waiting on the rejected asks are refused; the others stay.
	hop := func(id string) *db.Hop {
		t.Helper()
		h, err := hops.GetByID(id)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	for _, h := range []*db.Hop{hop(hopAB.ID), hop(hopBA.ID)} {
		if h.Status != db.HopStatusDenied || deref(h.StatusReason) != db.NotConnected ||
			deref(h.DecisionBasis) != "connection-removed" {
			t.Errorf("a request waiting between A and B must be refused: %s %q %q",
				h.Status, deref(h.StatusReason), deref(h.DecisionBasis))
		}
	}
	if h := hop(hopCA.ID); h.Status != db.HopStatusPendingApproval {
		t.Errorf("C's request must still wait: %s", h.Status)
	}
	if h := hop(answered.ID); h.Status != db.HopStatusPendingApproval {
		t.Errorf("a request whose ask was answered before must stay as it was: %s", h.Status)
	}

	hasGrant := func(user string, f fixture) bool {
		t.Helper()
		ok, err := grants.CheckAccess(user, f.resourceID, f.permID)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if hasGrant(a, fb) || hasGrant(b, fa) {
		t.Error("the grants between A and B must be revoked, both ways")
	}
	if !hasGrant(c, fa) {
		t.Error("C's grant on A's resource must stay")
	}
	status := func(id string) *db.AccessRequest {
		t.Helper()
		r, err := requests.GetByID(id)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, id := range []string{askAB, askBA} {
		if r := status(id); r.Status != db.AccessRequestStatusRejected || r.DecidedAt == nil || r.ApproverID != nil {
			t.Errorf("a waiting ask between A and B must be rejected: %+v", r)
		}
	}
	if r := status(askCA); r.Status != db.AccessRequestStatusPending {
		t.Errorf("C's ask must still wait: %+v", r)
	}
	if r := status(approved); r.Status != db.AccessRequestStatusApproved {
		t.Errorf("a decided ask must stay as it was: %+v", r)
	}
	if ok, _ := repo.AreConnected(a, b); ok {
		t.Error("A and B are still connected")
	}
	if _, err := repo.Get(a, b); !errors.Is(err, ErrNotFound) {
		t.Errorf("the row must be gone: %v", err)
	}

	// B's approve that read A's ask as pending before the remove makes no
	// grant now: the flip comes first and finds the ask rejected.
	stale := &db.AccessRequest{ID: askAB, RequesterID: a, ResourceID: fb.resourceID, PermissionID: fb.permID}
	if err := requests.Approve(stale, b, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("approve of an ask the remove rejected: %v", err)
	}
	if hasGrant(a, fb) {
		t.Error("an approve after the remove must leave no grant")
	}
	if r := status(askAB); r.Status != db.AccessRequestStatusRejected {
		t.Errorf("the ask must stay rejected: %+v", r)
	}

	// A's approve of C's waiting ask flips it and makes the grant.
	if err := grants.Revoke(c, fa.resourceID, fa.permID); err != nil {
		t.Fatal(err)
	}
	if err := requests.Approve(status(askCA), a, 3600); err != nil {
		t.Fatal(err)
	}
	if r := status(askCA); r.Status != db.AccessRequestStatusApproved || r.ApproverID == nil || *r.ApproverID != a {
		t.Errorf("C's ask must be approved by A: %+v", r)
	}
	if !hasGrant(c, fa) {
		t.Error("approving C's ask must make C's grant")
	}

	// A remove that finds no connection changes nothing: not after the
	// connection is gone, and not on a pending row.
	if err := grants.Upsert(a, fb.resourceID, fb.permID, 0); err != nil {
		t.Fatal(err)
	}
	again := addRule(t, conn, a, b, "notes", "read", "allow", now-60, nil)
	if err := repo.Remove(b, a); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second remove: %v", err)
	}
	if err := repo.Request(a, b); err != nil {
		t.Fatal(err)
	}
	if err := repo.Remove(b, a); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove on a pending row: %v", err)
	}
	if !hasGrant(a, fb) {
		t.Error("a remove that found no connection must roll back its grant delete")
	}
	if r := rule(again, a); r.Status != "active" {
		t.Error("a remove that found no connection must roll back its rule revoke")
	}
	if row := mustRow(t, repo, a, b); row.Status != db.ConnectionStatusPending {
		t.Errorf("the pending row was touched: %+v", row)
	}
}

// A remove and a revoke of one of the pair's rules at the same moment can
// deadlock (6 in 100 rounds on MySQL 8.4, 11-data.md). Each tries up to three
// times in all, and both must succeed with nothing left behind.
func TestRemoveConnectionAndARuleRevokeAtOnceBothSucceed(t *testing.T) {
	database := testDB(t)
	repo := NewConnectionRepository(database)
	grants := NewAccessGrantRepository(database)
	rules := NewRuleRepository(database)
	now, _ := clock()

	for round := range 20 {
		fa, fb := seed(t, database), seed(t, database)
		a, b := fa.userID, fb.userID
		clearPairs(t, fa.conn, a, b)
		if err := repo.Request(a, b); err != nil {
			t.Fatal(err)
		}
		if err := repo.Accept(b, a); err != nil {
			t.Fatal(err)
		}
		ab := addRule(t, fa.conn, a, b, "calendar", "read", "allow", now-60, nil)
		ba := addRule(t, fa.conn, b, a, "calendar", "read", "allow", now-60, nil)
		if err := rules.MakeGrant(b, fa.resourceID, fa.permID, ab); err != nil {
			t.Fatal(err)
		}
		if err := rules.MakeGrant(a, fb.resourceID, fb.permID, ba); err != nil {
			t.Fatal(err)
		}

		var removeErr, revokeErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; removeErr = repo.Remove(a, b) }()
		go func() { defer wg.Done(); <-start; _, revokeErr = rules.Revoke(ab, a) }()
		close(start)
		wg.Wait()
		if removeErr != nil || revokeErr != nil {
			t.Fatalf("round %d: remove: %v, revoke: %v", round, removeErr, revokeErr)
		}

		if _, err := repo.Get(a, b); !errors.Is(err, ErrNotFound) {
			t.Errorf("round %d: the connection is still there: %v", round, err)
		}
		for _, g := range []struct {
			user string
			f    fixture
		}{{b, fa}, {a, fb}} {
			if ok, err := grants.CheckAccess(g.user, g.f.resourceID, g.f.permID); ok || err != nil {
				t.Errorf("round %d: a grant was left behind: %v %v", round, ok, err)
			}
		}
		for _, r := range []struct {
			id    int64
			owner string
		}{{ab, a}, {ba, b}} {
			if got, err := rules.Get(r.id, r.owner); err != nil || got.Status != "revoked" {
				t.Errorf("round %d: rule %d: %+v %v", round, r.id, got, err)
			}
		}
	}
}

// A reject and a remove of the same pair at the same moment can deadlock: the
// reject holds the ask and wants the owner's hops, the remove holds the hops
// and wants the ask. Each tries up to three times in all, so the owner's
// reject never fails: it rejects the ask, or finds the remove already did. The
// reject starts a little later each round, so some round lands inside the
// remove (0.2 to 0.4 ms in on a laptop, where most such rounds deadlocked
// before the retry).
func TestRemoveConnectionAndARejectAtOnceBothSucceed(t *testing.T) {
	database := testDB(t)
	repo := NewConnectionRepository(database)
	requests := NewAccessRequestRepository(database)
	hops := NewHopRepository(database)

	for round := range 60 {
		fa, fb := seed(t, database), seed(t, database)
		a, b := fa.userID, fb.userID
		clearPairs(t, fa.conn, a, b)
		if err := repo.Request(a, b); err != nil {
			t.Fatal(err)
		}
		if err := repo.Accept(b, a); err != nil {
			t.Fatal(err)
		}
		// B's request waits on its ask to A.
		h, err := hops.Create(&db.Hop{ID: uuid.New().String(), FromUserID: b, ToUserID: &a, ToHandle: "a",
			ResourceID: &fa.resourceID, Message: "m", Status: db.HopStatusPendingApproval})
		if err != nil {
			t.Fatal(err)
		}
		ask, err := requests.Create(&db.AccessRequest{ID: uuid.New().String(), HopID: &h.ID, RequesterID: b,
			ResourceID: fa.resourceID, PermissionID: fa.permID, Status: db.AccessRequestStatusPending})
		if err != nil {
			t.Fatal(err)
		}

		var removeErr, rejectErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; removeErr = repo.Remove(a, b) }()
		go func() {
			defer wg.Done()
			<-start
			time.Sleep(time.Duration(round%20) * 100 * time.Microsecond)
			rejectErr = requests.Reject(ask, a)
		}()
		close(start)
		wg.Wait()
		if removeErr != nil || (rejectErr != nil && !errors.Is(rejectErr, ErrNotFound)) {
			t.Fatalf("round %d: remove: %v, reject: %v", round, removeErr, rejectErr)
		}

		if got, err := requests.GetByID(ask.ID); err != nil || got.Status != db.AccessRequestStatusRejected {
			t.Errorf("round %d: the ask: %+v %v", round, got, err)
		}
		if got, err := hops.GetByID(h.ID); err != nil || got.Status != db.HopStatusDenied {
			t.Errorf("round %d: the waiting request: %+v %v", round, got, err)
		}
		if _, err := repo.Get(a, b); !errors.Is(err, ErrNotFound) {
			t.Errorf("round %d: the connection is still there: %v", round, err)
		}
	}
}
