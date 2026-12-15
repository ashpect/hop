package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// askEnv is an owner (the fixture's user, with a resource) and a sender who
// are connected, and the sender's asks on the owner's resource.
type askEnv struct {
	f        fixture
	sender   string
	requests AccessRequestRepository
	conns    ConnectionRepository
}

func newAskEnv(t *testing.T, database *db.DB) *askEnv {
	t.Helper()
	f := seed(t, database)
	e := &askEnv{f: f, sender: addUser(t, f.conn), requests: NewAccessRequestRepository(database),
		conns: NewConnectionRepository(database)}
	clearPairs(t, f.conn, f.userID, e.sender)
	if err := e.conns.Request(e.sender, f.userID); err != nil {
		t.Fatal(err)
	}
	if err := e.conns.Accept(f.userID, e.sender); err != nil {
		t.Fatal(err)
	}
	return e
}

// ask files the sender's pending ask on the owner's resource.
func (e *askEnv) ask(t *testing.T) *db.AccessRequest {
	t.Helper()
	r, err := e.requests.Create(&db.AccessRequest{ID: uuid.New().String(), RequesterID: e.sender,
		ResourceID: e.f.resourceID, PermissionID: e.f.permID, Status: db.AccessRequestStatusPending})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *askEnv) askStatus(t *testing.T, id string) db.AccessRequestStatus {
	t.Helper()
	r, err := e.requests.GetByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return r.Status
}

// grants counts the sender's live grants on the owner's resource.
func (e *askEnv) grants(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.f.conn.QueryRow(`SELECT COUNT(*) FROM access_grants
		WHERE user_id = ? AND resource_id = ? AND permission_id = ?
		  AND (expires_at IS NULL OR expires_at > NOW())`, e.sender, e.f.resourceID, e.f.permID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// An approve and a remove of the connection at the same moment. Both succeed
// (each tries again on a deadlock), and no grant is left without the
// connection: the ask is approved when the approve came first, so the remove
// then deleted its grant, and rejected when the remove came first.
func TestApproveAndARemoveAtOnce(t *testing.T) {
	database := testDB(t)
	for round := range 60 {
		e := newAskEnv(t, database)
		ask := e.ask(t)

		var removeErr, approveErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; removeErr = e.conns.Remove(e.f.userID, e.sender) }()
		go func() {
			defer wg.Done()
			<-start
			time.Sleep(time.Duration(round%20) * 100 * time.Microsecond)
			approveErr = e.requests.Approve(ask, e.f.userID, 3600)
		}()
		close(start)
		wg.Wait()
		if removeErr != nil || (approveErr != nil && !errors.Is(approveErr, ErrNotFound)) {
			t.Fatalf("round %d: remove: %v, approve: %v", round, removeErr, approveErr)
		}
		if n := e.grants(t); n != 0 {
			t.Errorf("round %d: %d grants without the connection", round, n)
		}
		want := db.AccessRequestStatusApproved
		if approveErr != nil {
			want = db.AccessRequestStatusRejected
		}
		if s := e.askStatus(t, ask.ID); s != want {
			t.Errorf("round %d: approve %v, but the ask is %s", round, approveErr, s)
		}
	}
}

// Each waiting ask is handed out once, to one of the polls that claim at the
// same moment, and only while it waits: an ask that is approved or rejected
// is never handed out, and another owner's ask is not this owner's.
func TestEachWaitingAskIsHandedOutOnce(t *testing.T) {
	database := testDB(t)
	e := newAskEnv(t, database)
	for round := range 20 {
		ask := e.ask(t)
		var got [4]*WaitingAsk
		var errs [4]error
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range got {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; got[i], errs[i] = e.requests.ClaimNextAsk(e.f.userID) }()
		}
		close(start)
		wg.Wait()
		won := 0
		for i := range got {
			switch {
			case errs[i] == nil && got[i].RequestID == ask.ID && got[i].Sender != "" && got[i].Scope != "":
				won++
			case !errors.Is(errs[i], ErrNotFound):
				t.Errorf("round %d: claim %d = %+v, %v", round, i, got[i], errs[i])
			}
		}
		if won != 1 {
			t.Errorf("round %d: the ask was handed out %d times, want once", round, won)
		}
	}

	approved, rejected := e.ask(t), e.ask(t)
	if err := e.requests.Approve(approved, e.f.userID, 3600); err != nil {
		t.Fatal(err)
	}
	if err := e.requests.Reject(rejected, e.f.userID); err != nil {
		t.Fatal(err)
	}
	other := newAskEnv(t, database) // another owner, whose sender asks
	other.ask(t)
	if got, err := e.requests.ClaimNextAsk(e.f.userID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a decided ask or another owner's was handed out: %+v, %v", got, err)
	}
	if got, err := other.requests.ClaimNextAsk(other.f.userID); err != nil || got.Sender == "" {
		t.Errorf("the other owner's ask: %+v, %v", got, err)
	}
}

// Only a connection can ask (decision 27). With the connection removed, no
// ask is filed, and an ask left waiting from before makes no grant when it is
// approved: the approve changes nothing.
func TestAnAskIsFiledAndApprovedOnlyWhileConnected(t *testing.T) {
	database := testDB(t)
	e := newAskEnv(t, database)
	if err := e.conns.Remove(e.f.userID, e.sender); err != nil {
		t.Fatal(err)
	}
	if r, err := e.requests.Create(&db.AccessRequest{ID: uuid.New().String(), RequesterID: e.sender,
		ResourceID: e.f.resourceID, PermissionID: e.f.permID, Status: db.AccessRequestStatusPending}); !errors.Is(err, ErrNotFound) {
		t.Errorf("an ask filed with no connection: %+v, %v; want ErrNotFound", r, err)
	}
	var asks int
	if err := e.f.conn.QueryRow(`SELECT COUNT(*) FROM access_requests WHERE requester_id = ?`, e.sender).Scan(&asks); err != nil || asks != 0 {
		t.Errorf("%d asks stored (%v), want none", asks, err)
	}

	// An ask that waits with no connection, as one filed before the check could.
	stale := &db.AccessRequest{ID: uuid.New().String(), RequesterID: e.sender, ResourceID: e.f.resourceID, PermissionID: e.f.permID}
	if _, err := e.f.conn.Exec(`INSERT INTO access_requests (id, requester_id, resource_id, permission_id, status)
		VALUES (?, ?, ?, ?, 'pending')`, stale.ID, stale.RequesterID, stale.ResourceID, stale.PermissionID); err != nil {
		t.Fatal(err)
	}
	if err := e.requests.Approve(stale, e.f.userID, 3600); !errors.Is(err, ErrNotFound) {
		t.Errorf("approve with no connection: %v, want ErrNotFound", err)
	}
	if n, s := e.grants(t), e.askStatus(t, stale.ID); n != 0 || s != db.AccessRequestStatusPending {
		t.Errorf("approve with no connection left %d grants and the ask %s; want none, and the ask as it was", n, s)
	}
}

// An ask filed at the moment the connection is removed never waits between
// two people who are not connected: it is filed first and the remove rejects
// it, or the remove comes first and nothing is filed. The filing starts a
// little later each round, so some rounds land inside the remove.
func TestAnAskFiledWhileTheConnectionIsRemovedNeverWaitsAlone(t *testing.T) {
	database := testDB(t)
	for round := range 40 {
		e := newAskEnv(t, database)
		var created *db.AccessRequest
		var removeErr, createErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; removeErr = e.conns.Remove(e.f.userID, e.sender) }()
		go func() {
			defer wg.Done()
			<-start
			time.Sleep(time.Duration(round%20) * 150 * time.Microsecond)
			created, createErr = e.requests.Create(&db.AccessRequest{ID: uuid.New().String(), RequesterID: e.sender,
				ResourceID: e.f.resourceID, PermissionID: e.f.permID, Status: db.AccessRequestStatusPending})
		}()
		close(start)
		wg.Wait()
		if removeErr != nil || (createErr != nil && !errors.Is(createErr, ErrNotFound)) {
			t.Fatalf("round %d: remove: %v, create: %v", round, removeErr, createErr)
		}
		var waiting int
		if err := e.f.conn.QueryRow(`SELECT COUNT(*) FROM access_requests WHERE requester_id = ? AND status = 'pending'`,
			e.sender).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting != 0 {
			t.Errorf("round %d: %d asks wait with no connection", round, waiting)
		}
		if createErr == nil && e.askStatus(t, created.ID) != db.AccessRequestStatusRejected {
			t.Errorf("round %d: an ask filed before the remove is %s, want rejected", round, e.askStatus(t, created.ID))
		}
	}
}

// A repeat that found the ask waiting, and is linked to it only after the
// owner answered, gets that answer, as the repeats linked before the answer
// do: an approve marks it, a reject or a removed connection refuses it. An ask
// that still waits only gets the link.
func TestARepeatLinkedAfterTheAnswerGetsTheAnswer(t *testing.T) {
	database := testDB(t)
	hops := NewHopRepository(database)
	for _, tc := range []struct {
		name          string
		answer        func(e *askEnv, ask *db.AccessRequest) error
		status        db.HopStatus
		reason, basis string
	}{
		{"the ask still waits", func(*askEnv, *db.AccessRequest) error { return nil },
			db.HopStatusPendingApproval, "", ""},
		{"approved", func(e *askEnv, a *db.AccessRequest) error { return e.requests.Approve(a, e.f.userID, 3600) },
			db.HopStatusPendingApproval, "", "owner-approve"},
		{"rejected", func(e *askEnv, a *db.AccessRequest) error { return e.requests.Reject(a, e.f.userID) },
			db.HopStatusDenied, db.DeniedByOwner, "owner-reject"},
		{"the connection removed", func(e *askEnv, _ *db.AccessRequest) error { return e.conns.Remove(e.f.userID, e.sender) },
			db.HopStatusDenied, db.NotConnected, "connection-removed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAskEnv(t, database)
			ask := e.ask(t)
			repeat, err := hops.Create(&db.Hop{ID: uuid.New().String(), FromUserID: e.sender, ToUserID: &e.f.userID,
				ToHandle: "owner", ResourceID: &e.f.resourceID, Message: "m", Status: db.HopStatusPendingApproval})
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.answer(e, ask); err != nil {
				t.Fatal(err)
			}
			if err := hops.LinkAsk(repeat.ID, ask.ID); err != nil {
				t.Fatal(err)
			}
			got, err := hops.GetByID(repeat.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.status || deref(got.StatusReason) != tc.reason || deref(got.DecisionBasis) != tc.basis ||
				deref(got.ApprovalRequestID) != ask.ID {
				t.Errorf("the repeat: %s %q %q, linked to %q; want %s %q %q, linked to the ask",
					got.Status, deref(got.StatusReason), deref(got.DecisionBasis), deref(got.ApprovalRequestID),
					tc.status, tc.reason, tc.basis)
			}
		})
	}
}
