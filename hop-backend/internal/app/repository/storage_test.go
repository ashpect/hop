package repository

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/crypto"
	"github.com/conscience-ai/netlayer/internal/app/db"
)

// MySQL-backed storage tests: the raw SQL that go build cannot check (column
// lists, placeholder counts, the pull queue and its sweeps) run against the
// schema db.InitDB builds.
//
// They are GATED on TEST_DSN and skip otherwise. CI supplies an isolated
// MySQL service and treats any skip as a failure. Drop the database first —
// InitDB never drops a table or a column, so an old database keeps the old
// schema:
//
//	mysql -uroot -e "DROP DATABASE IF EXISTS hoptest; CREATE DATABASE hoptest"
//	TEST_DSN='root@tcp(127.0.0.1:3306)/hoptest?parseTime=false' go test ./internal/app/repository -count=1
//
// Everything each test writes is namespaced by fresh UUIDs and deleted on the
// way out, so a shared scratch database survives repeated runs.

func testDB(t *testing.T) *db.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed storage tests")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

// fixture seeds the FK chain a hop + access request needs and returns the ids.
type fixture struct {
	conn       *sql.DB
	userID     string
	resourceID string
	permID     int
}

// addUser inserts a user and deletes it (and its hops and daemon) on cleanup.
func addUser(t *testing.T, conn *sql.DB) string {
	t.Helper()
	ctx := context.Background()
	id := uuid.New().String()
	suffix := id[:8]
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?);`,
		id, "storetest-"+suffix, "Store Test", "storetest-"+suffix+"@example.test", "x"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() {
		conn.ExecContext(ctx, `DELETE FROM daemons WHERE user_id = ?;`, id)
		conn.ExecContext(ctx, `DELETE FROM users WHERE id = ?;`, id)
	})
	return id
}

func seed(t *testing.T, database *db.DB) fixture {
	t.Helper()
	conn := database.Conn()
	ctx := context.Background()
	f := fixture{conn: conn, userID: addUser(t, conn), resourceID: uuid.New().String()}
	suffix := f.userID[:8]

	var typeID int
	if err := conn.QueryRowContext(ctx,
		`SELECT id FROM resource_types WHERE owner_id IS NULL ORDER BY id LIMIT 1;`).Scan(&typeID); err != nil {
		// A never-seeded scratch DB: make our own type.
		res, ierr := conn.ExecContext(ctx, `INSERT INTO resource_types (owner_id, name) VALUES (NULL, ?);`, "storetest-"+suffix)
		if ierr != nil {
			t.Fatalf("seed resource type: %v", ierr)
		}
		id, _ := res.LastInsertId()
		typeID = int(id)
	}
	if err := conn.QueryRowContext(ctx,
		`SELECT id FROM resource_permissions WHERE resource_type_id = ? ORDER BY id LIMIT 1;`, typeID).Scan(&f.permID); err != nil {
		res, ierr := conn.ExecContext(ctx,
			`INSERT INTO resource_permissions (resource_type_id, name) VALUES (?, ?);`, typeID, "read")
		if ierr != nil {
			t.Fatalf("seed permission: %v", ierr)
		}
		id, _ := res.LastInsertId()
		f.permID = int(id)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO resources (id, resource_type_id, owner_id) VALUES (?,?,?);`,
		f.resourceID, typeID, f.userID); err != nil {
		t.Fatalf("seed resource: %v", err)
	}

	// Registered after addUser's, so it runs first: children before the user.
	t.Cleanup(func() {
		conn.ExecContext(ctx, `DELETE FROM access_grants WHERE resource_id = ?;`, f.resourceID)
		conn.ExecContext(ctx, `DELETE FROM access_requests WHERE resource_id = ?;`, f.resourceID)
		conn.ExecContext(ctx, `DELETE FROM hops WHERE from_user_id = ?;`, f.userID)
		conn.ExecContext(ctx, `DELETE FROM resources WHERE id = ?;`, f.resourceID)
	})
	return f
}

func (f fixture) newHop(t *testing.T, repo HopRepository, status db.HopStatus) *db.Hop {
	t.Helper()
	instruction := "send the launch deck"
	h := &db.Hop{
		ID: uuid.New().String(), FromUserID: f.userID, ToUserID: &f.userID,
		ToHandle: "storetest", ResourceID: &f.resourceID,
		Message: "raw message", Instruction: &instruction, Status: status,
	}
	created, err := repo.Create(h)
	if err != nil {
		t.Fatalf("create hop: %v", err)
	}
	return created
}

// age makes a row look N minutes old to every sweep.
func (f fixture) age(t *testing.T, id string, minutes int) {
	t.Helper()
	if _, err := f.conn.ExecContext(context.Background(),
		`UPDATE hops SET created_at = DATE_SUB(NOW(), INTERVAL ? MINUTE),
		                 updated_at = DATE_SUB(NOW(), INTERVAL ? MINUTE)
		 WHERE id = ?;`, minutes, minutes, id); err != nil {
		t.Fatalf("age row: %v", err)
	}
}

func (f fixture) statusOf(t *testing.T, repo HopRepository, id string) db.HopStatus {
	t.Helper()
	h, err := repo.GetByID(id)
	if err != nil {
		t.Fatalf("get hop: %v", err)
	}
	return h.Status
}

// connect makes a and b an accepted connection; clearPairs on either one
// removes it again.
func connect(t *testing.T, database *db.DB, a, b string) {
	t.Helper()
	conns := NewConnectionRepository(database)
	if err := conns.Request(a, b); err != nil {
		t.Fatal(err)
	}
	if err := conns.Accept(b, a); err != nil {
		t.Fatal(err)
	}
}

// One pending ask per (requester, resource, permission): FindPending finds it,
// the owner's queue lists it with its hop, and it can be decided once.
func TestGrantAccessRequestDedupAndQueue(t *testing.T) {
	database := testDB(t)
	f := seed(t, database)
	hops := NewHopRepository(database)
	requests := NewAccessRequestRepository(database)
	sender := addUser(t, f.conn) // only a connection can ask
	clearPairs(t, f.conn, sender)
	connect(t, database, sender, f.userID)

	hop := f.newHop(t, hops, db.HopStatusPendingApproval)
	created, err := requests.Create(&db.AccessRequest{
		ID: uuid.New().String(), HopID: &hop.ID, RequesterID: sender,
		ResourceID: f.resourceID, PermissionID: f.permID, Status: db.AccessRequestStatusPending,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Status != db.AccessRequestStatusPending || created.HopID == nil || *created.HopID != hop.ID {
		t.Fatalf("round-trip: %+v", created)
	}

	found, err := requests.FindPending(sender, f.resourceID, f.permID)
	if err != nil || found.ID != created.ID {
		t.Fatalf("FindPending = %+v, %v; want %s", found, err, created.ID)
	}

	pending, err := requests.ListPendingForOwner(f.userID)
	if err != nil {
		t.Fatalf("ListPendingForOwner: %v", err)
	}
	if len(pending) != 1 || pending[0].ID != created.ID || pending[0].HopID == nil || *pending[0].HopID != hop.ID {
		t.Fatalf("the owner's queue: %+v", pending)
	}

	if err := requests.Decide(created.ID, db.AccessRequestStatusApproved, f.userID); err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if err := requests.Decide(created.ID, db.AccessRequestStatusRejected, f.userID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second decision must find no pending row, got %v", err)
	}
	if _, err := requests.FindPending(sender, f.resourceID, f.permID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a decided ask is no longer pending, got %v", err)
	}
}

// A reject refuses every request still waiting on the ask: the hop that filed
// it, and a repeat that joined it. Nothing else moves.
func TestRejectMarksTheWaitingRequestDenied(t *testing.T) {
	database := testDB(t)
	f := seed(t, database)
	hops := NewHopRepository(database)
	requests := NewAccessRequestRepository(database)
	maya := addUser(t, f.conn)
	clearPairs(t, f.conn, maya)
	connect(t, database, maya, f.userID)
	newAsk := func(hopID *string) *db.AccessRequest {
		t.Helper()
		r, err := requests.Create(&db.AccessRequest{ID: uuid.New().String(), HopID: hopID, RequesterID: maya,
			ResourceID: f.resourceID, PermissionID: f.permID, Status: db.AccessRequestStatusPending})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	filed := f.newHop(t, hops, db.HopStatusPendingApproval)
	ask := newAsk(&filed.ID)
	repeat, job := f.newHop(t, hops, db.HopStatusPendingApproval), f.newHop(t, hops, db.HopStatusQueued)
	for _, h := range []*db.Hop{repeat, job} { // only a hop still waiting is linked
		if err := hops.LinkAsk(h.ID, ask.ID); err != nil {
			t.Fatal(err)
		}
	}

	if err := requests.Reject(ask, f.userID); err != nil {
		t.Fatal(err)
	}
	if r, err := requests.GetByID(ask.ID); err != nil || r.Status != db.AccessRequestStatusRejected ||
		r.ApproverID == nil || *r.ApproverID != f.userID || r.DecidedAt == nil {
		t.Errorf("the ask: %+v %v", r, err)
	}
	for _, h := range []*db.Hop{filed, repeat} {
		got, err := hops.GetByID(h.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != db.HopStatusDenied || deref(got.StatusReason) != db.DeniedByOwner ||
			deref(got.DecisionBasis) != "owner-reject" {
			t.Errorf("a request waiting on the ask: %s %q %q", got.Status, deref(got.StatusReason), deref(got.DecisionBasis))
		}
	}
	if got, err := hops.GetByID(job.ID); err != nil || got.Status != db.HopStatusQueued || got.ApprovalRequestID != nil {
		t.Errorf("an ordinary job must be untouched: %+v %v", got, err)
	}
	if got, err := hops.ClaimNextQueued(f.userID); err != nil || got.ID != job.ID {
		t.Fatalf("ClaimNextQueued = %+v, %v; want the ordinary job", got, err)
	}
	if _, err := hops.ClaimNextQueued(f.userID); !errors.Is(err, ErrNotFound) {
		t.Errorf("nothing else is claimable, got %v", err)
	}

	// A second reject, or a reject of an approved ask, changes nothing.
	if err := requests.Reject(ask, f.userID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second reject: %v", err)
	}
	approved := newAsk(nil)
	if err := requests.Decide(approved.ID, db.AccessRequestStatusApproved, f.userID); err != nil {
		t.Fatal(err)
	}
	if err := requests.Reject(approved, f.userID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a reject of an approved ask: %v", err)
	}
	if r, _ := requests.GetByID(approved.ID); r.Status != db.AccessRequestStatusApproved {
		t.Errorf("an approved ask must stay approved: %+v", r)
	}
}

// The grant check, the grants list and both revokes, the user column list and
// the daemon column list, against the real schema.
func TestGrantUserAndDaemonQueriesMatchTheSchema(t *testing.T) {
	database := testDB(t)
	f := seed(t, database)
	grants := NewAccessGrantRepository(database)
	users := NewUserRepository(database)
	grantee := addUser(t, f.conn)

	if ok, basis, err := grants.CheckAccessBasis(f.userID, f.resourceID, f.permID); err != nil || !ok || basis != "owner" {
		t.Fatalf("owner check = %v %q %v", ok, basis, err)
	}
	if ok, _, err := grants.CheckAccessBasis(grantee, f.resourceID, f.permID); err != nil || ok {
		t.Fatalf("no grant yet = %v %v", ok, err)
	}
	if err := grants.Upsert(grantee, f.resourceID, f.permID, 3600); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if ok, basis, err := grants.CheckAccessBasis(grantee, f.resourceID, f.permID); err != nil || !ok || basis != "grant:direct" {
		t.Fatalf("granted check = %v %q %v", ok, basis, err)
	}
	list, err := grants.ListForOwner(f.userID)
	if err != nil {
		t.Fatalf("ListForOwner: %v", err)
	}
	if len(list) != 1 || list[0].GranteeID != grantee || list[0].ExpiresAt == nil {
		t.Fatalf("grants list: %+v", list)
	}
	if err := grants.Revoke(grantee, f.resourceID, f.permID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if ok, _, _ := grants.CheckAccessBasis(grantee, f.resourceID, f.permID); ok {
		t.Fatal("a revoked grant still lets the request through")
	}
	if err := grants.Upsert(grantee, f.resourceID, f.permID, 0); err != nil {
		t.Fatalf("Upsert forever: %v", err)
	}
	if err := grants.RevokeAllForGrantee(f.userID, grantee); err != nil {
		t.Fatalf("RevokeAllForGrantee: %v", err)
	}
	if ok, _, _ := grants.CheckAccessBasis(grantee, f.resourceID, f.permID); ok {
		t.Fatal("revoke-all left a grant")
	}

	tz := "Asia/Kolkata"
	if err := users.UpdateProfile(f.userID, nil, &tz); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	u, err := users.GetUserByID(f.userID)
	if err != nil || u.Timezone != tz {
		t.Fatalf("GetUserByID = %+v, %v", u, err)
	}

	cipher, err := crypto.New("")
	if err != nil {
		t.Fatal(err)
	}
	daemons := NewDaemonRepository(database, cipher)
	if err := daemons.UpsertDaemon(f.userID, "", "s3cret", "daemon", "generic", "sync", "", "pull"); err != nil {
		t.Fatalf("UpsertDaemon: %v", err)
	}
	d, err := daemons.GetDaemonByUserID(f.userID)
	if err != nil || d.Secret != "s3cret" || d.Transport != "pull" {
		t.Fatalf("GetDaemonByUserID = %+v, %v", d, err)
	}
	// A new registration may be another receiver: the old one's last contact
	// is not its contact, so it is cleared.
	if err := daemons.TouchLastSeen(f.userID); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	if d, err = daemons.GetDaemonByUserID(f.userID); err != nil || d.LastSeen == nil {
		t.Fatalf("after a contact: %+v, %v", d, err)
	}
	if err := daemons.UpsertDaemon(f.userID, "http://127.0.0.1:6413/hooks", "n3w", "agent", "openclaw", "async", "tok", "push"); err != nil {
		t.Fatalf("UpsertDaemon again: %v", err)
	}
	if d, err = daemons.GetDaemonByUserID(f.userID); err != nil || d.Kind != "agent" || d.LastSeen != nil {
		t.Fatalf("a new registration kept the old receiver's last contact: %+v, %v", d, err)
	}

	hops := NewHopRepository(database)
	h := f.newHop(t, hops, db.HopStatusPendingApproval)
	feed, err := hops.ListFeedForUser(f.userID, 10)
	if err != nil || len(feed) != 1 || feed[0].ID != h.ID {
		t.Fatalf("ListFeedForUser = %+v, %v", feed, err)
	}
}

// Each janitor sweep moves exactly its own rows and nothing else. A request
// waiting for the owner waits forever; a queued or claimed job gets the
// ten-minute machine window.
func TestSweepsPartitionTheRestingStates(t *testing.T) {
	database := testDB(t)
	f := seed(t, database)
	hops := NewHopRepository(database)

	type state struct {
		name   string
		status db.HopStatus
		armed  bool // async callback armed — an agent is working on it
	}
	states := []state{
		{"waiting for the owner, forever", db.HopStatusPendingApproval, false},
		{"ordinary job, queued", db.HopStatusQueued, false},
		{"claimed for execution", db.HopStatusDispatched, false},
		{"async agent in flight", db.HopStatusDispatched, true},
	}
	expect := map[string]map[string]db.HopStatus{
		"async":   {"async agent in flight": db.HopStatusFailed},
		"queued":  {"ordinary job, queued": db.HopStatusFailed},
		"claimed": {"claimed for execution": db.HopStatusFailed},
	}
	sweeps := []struct {
		key string
		run func() (int64, error)
	}{
		{"async", func() (int64, error) { return hops.FailStaleDispatched(10*time.Minute, "x") }},
		{"queued", func() (int64, error) { return hops.FailStaleQueued(10*time.Minute, "x") }},
		{"claimed", func() (int64, error) { return hops.FailStaleClaimed(10*time.Minute, "x") }},
	}

	for _, sw := range sweeps {
		t.Run(sw.key, func(t *testing.T) {
			// A fresh set per sweep, so one sweep's writes cannot mask
			// another's — the question is what THIS sweep sees.
			ids := map[string]string{}
			for _, st := range states {
				h := f.newHop(t, hops, st.status)
				if st.armed {
					if err := hops.SetCallback(h.ID, uuid.New().String()[:32], time.Hour); err != nil {
						t.Fatalf("SetCallback: %v", err)
					}
				}
				f.age(t, h.ID, 60) // older than every ten-minute window
				ids[st.name] = h.ID
			}

			if _, err := sw.run(); err != nil {
				t.Fatalf("sweep: %v", err)
			}
			for _, st := range states {
				want := st.status
				if w, ok := expect[sw.key][st.name]; ok {
					want = w
				}
				if got := f.statusOf(t, hops, ids[st.name]); got != want {
					t.Errorf("%s: after the %q sweep status = %q, want %q", st.name, sw.key, got, want)
				}
			}
			for _, id := range ids {
				if _, err := f.conn.ExecContext(context.Background(), `DELETE FROM hops WHERE id = ?;`, id); err != nil {
					t.Fatalf("cleanup: %v", err)
				}
			}
		})
	}
}
