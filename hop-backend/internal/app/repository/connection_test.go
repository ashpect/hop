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

// clearPairs is kept for the tests' shape: addUser's cleanup now deletes
// everything that hangs off a user.
func clearPairs(*testing.T, *sql.DB, ...string) {}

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

// Removing a connection (decision 28), both ways at once: each one's rules
// about the other are revoked, the grants each holds on the other's
// resources end, the requests between the two that have not run are denied,
// and what ran is never handed over. A rule about someone else stays, and so
// do a grant, a request and a result of someone else.
func TestRemoveConnectionClearsBothDirections(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewConnectionRepository(database)
	rules := NewRuleRepository(database)
	reqs := NewRequestRepository(database)
	a, b, c := addUser(t, conn), addUser(t, conn), addUser(t, conn)
	fa, fb := addFile(t, database, a, "a.md"), addFile(t, database, b, "b.md")
	now, _ := clock()
	connect(t, database, a, b)
	connect(t, database, c, a)

	gab, gba, gca := addGrant(t, database, b, a, fb, "read", 0), addGrant(t, database, a, b, fa, "read", 0),
		addGrant(t, database, a, c, fa, "read", 0)
	ruleAB := addRule(t, conn, a, b, fa, "read", "allow", now-60, nil)
	ruleBA := addRule(t, conn, b, a, fb, "", "deny", now-60, nil)
	ruleAC := addRule(t, conn, a, c, fa, "read", "deny", now-60, nil)
	ruleOld := addRule(t, conn, a, b, fa, "write", "deny", now-60, nil)
	if _, err := conn.Exec(`UPDATE rules SET status = 'revoked', revoked_at = FROM_UNIXTIME(?) WHERE id = ?`, now-3600, ruleOld); err != nil {
		t.Fatal(err)
	}
	waiting := func(asker, owner, resource string) string {
		t.Helper()
		q := &Request{ID: uuid.NewString(), AskerID: asker, OwnerID: owner, ResourceID: resource, ResourceName: "x",
			Action: "read", SameKey: uuid.NewString()[:32] + uuid.NewString()[:32], Period: "once", State: "waiting"}
		if err := reqs.Tx(func(t *RequestTx) error { return t.Save(q) }); err != nil {
			t.Fatal(err)
		}
		return q.ID
	}
	qab, qba, qca := waiting(a, b, fb), waiting(b, a, fa), waiting(c, a, fa)
	ran := func(id string) string { // a read that ran and that nobody fetched
		t.Helper()
		for _, q := range []string{`UPDATE requests SET state = 'ran', result_kind = 'file', sent_at = NOW(), done_at = NOW() WHERE id = ?`,
			`INSERT INTO result_files (request_id, name, data, expires_at) VALUES (?, 'x', 'x', NOW() + INTERVAL 25 HOUR)`} {
			if _, err := conn.Exec(q, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	rab, rba, rca := ran(waiting(a, b, fb)), ran(waiting(b, a, fa)), ran(waiting(c, a, fa))

	if err := repo.Remove(a, b); err != nil {
		t.Fatal(err)
	}
	if err := repo.Remove(a, b); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second remove: %v", err)
	}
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
	if isLive(t, conn, gab) || isLive(t, conn, gba) || !isLive(t, conn, gca) {
		t.Errorf("grants: a on b %v, b on a %v, c on a %v", isLive(t, conn, gab), isLive(t, conn, gba), isLive(t, conn, gca))
	}
	for id, want := range map[string]string{qab: "denied connection_removed", qba: "denied connection_removed", qca: "waiting "} {
		q, err := reqs.Get(id)
		if err != nil || q.State+" "+q.Reason != want {
			t.Errorf("request: %+v %v, want %s", q, err, want)
		}
	}
	for id, want := range map[string]string{rab: "connection_removed told 0", rba: "connection_removed told 0", rca: "- untold 1"} {
		var got string
		if err := conn.QueryRow(`SELECT CONCAT_WS(' ', COALESCE(reason, '-'), IF(told_at IS NULL, 'untold', 'told'),
			(SELECT COUNT(*) FROM result_files WHERE request_id = id)) FROM requests WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Errorf("a result: %q %v, want %q", got, err, want)
		}
	}
}

// A remove and a revoke of one of the pair's rules at the same moment can
// deadlock. Each tries up to three times in all, and both must succeed with
// nothing left behind.
func TestRemoveConnectionAndARuleRevokeAtOnceBothSucceed(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewConnectionRepository(database)
	rules := NewRuleRepository(database)
	now, _ := clock()

	for round := range 20 {
		a, b := addUser(t, conn), addUser(t, conn)
		fa, fb := addFile(t, database, a, "a.md"), addFile(t, database, b, "b.md")
		connect(t, database, a, b)
		ab := addRule(t, conn, a, b, fa, "read", "allow", now-60, nil)
		ba := addRule(t, conn, b, a, fb, "read", "allow", now-60, nil)
		gb, ga := addGrant(t, database, a, b, fa, "read", ab), addGrant(t, database, b, a, fb, "read", ba)

		var removeErr, revokeErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; removeErr = repo.Remove(a, b) }()
		go func() { defer wg.Done(); <-start; _, _, revokeErr = rules.Revoke(ab, a) }()
		close(start)
		wg.Wait()
		if removeErr != nil || revokeErr != nil {
			t.Fatalf("round %d: remove: %v, revoke: %v", round, removeErr, revokeErr)
		}
		if _, err := repo.Get(a, b); !errors.Is(err, ErrNotFound) {
			t.Errorf("round %d: the connection is still there: %v", round, err)
		}
		if isLive(t, conn, gb) || isLive(t, conn, ga) {
			t.Errorf("round %d: a grant was left behind", round)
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

// The owner's Allow and a remove of the same pair at the same moment: the
// Allow locks the request and makes a grant, the remove denies the request
// and ends the grants. Both succeed, and nothing is left: the request is
// denied or ends allowed and then denied, and no grant stays live.
func TestRemoveConnectionAndAnAllowAtOnceBothSucceed(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewConnectionRepository(database)
	reqs := NewRequestRepository(database)

	for round := range 30 {
		a, b := addUser(t, conn), addUser(t, conn)
		fa := addFile(t, database, a, "a.md")
		connect(t, database, a, b)
		q := &Request{ID: uuid.NewString(), AskerID: b, OwnerID: a, ResourceID: fa, ResourceName: "a.md",
			Action: "read", SameKey: uuid.NewString()[:32] + uuid.NewString()[:32], Period: "forever", State: "waiting"}
		if err := reqs.Tx(func(t *RequestTx) error { return t.Save(q) }); err != nil {
			t.Fatal(err)
		}

		var removeErr, allowErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; removeErr = repo.Remove(a, b) }()
		go func() {
			defer wg.Done()
			<-start
			time.Sleep(time.Duration(round%10) * 100 * time.Microsecond)
			allowErr = reqs.Tx(func(t *RequestTx) error {
				w, err := t.LockWaiting(a, q.ID)
				if err != nil {
					return err
				}
				gid, _, err := t.MakeGrant(NewGrant{OwnerID: a, HolderID: b, ResourceID: fa, Action: "read", Period: "forever", MadeBy: "owner"})
				if err != nil {
					return err
				}
				w.State, w.Basis, w.GrantID = "allowed", "owner", gid
				return t.Save(w)
			})
		}()
		close(start)
		wg.Wait()
		if removeErr != nil || (allowErr != nil && !errors.Is(allowErr, ErrAnswered)) {
			t.Fatalf("round %d: remove: %v, allow: %v", round, removeErr, allowErr)
		}
		got, err := reqs.Get(q.ID)
		if err != nil || got.State != "denied" {
			t.Errorf("round %d: the request: %+v %v", round, got, err)
		}
		var open int
		if err := conn.QueryRow(`SELECT COUNT(*) FROM grants g WHERE g.holder_id = ? AND `+live, b).Scan(&open); err != nil || open != 0 {
			t.Errorf("round %d: %d live grants left: %v", round, open, err)
		}
	}
}

// A remove waits for a request of the pair that is being decided, and then
// finds it.
func TestRemoveConnectionWaitsForARequestBeingDecided(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewConnectionRepository(database)
	reqs := NewRequestRepository(database)
	a, b := addUser(t, conn), addUser(t, conn)
	fa := addFile(t, database, a, "a.md")
	connect(t, database, a, b)
	q := &Request{ID: uuid.NewString(), AskerID: b, OwnerID: a, ResourceID: fa, ResourceName: "a.md",
		Action: "read", SameKey: uuid.NewString()[:32] + uuid.NewString()[:32], Period: "once", State: "waiting"}
	removed := make(chan error, 1)
	if err := reqs.Tx(func(tx *RequestTx) error {
		if ok, err := tx.Connected(b, a); !ok || err != nil {
			t.Errorf("connected: %v %v", ok, err)
		}
		go func() { removed <- repo.Remove(a, b) }()
		time.Sleep(300 * time.Millisecond) // it waits by now
		return tx.Save(q)
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if got, err := reqs.Get(q.ID); err != nil || got.State+" "+got.Reason != "denied connection_removed" {
		t.Errorf("the request: %+v %v", got, err)
	}
	if err := reqs.Tx(func(tx *RequestTx) error {
		ok, err := tx.Connected(b, a)
		if ok {
			t.Error("connected after the remove")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
