package repository

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// CountSentLastDay counts the sender's hops of the last 24 hours, whatever
// their status, and none older and none from anyone else. The daily cap on
// the hop tool reads it.
func TestCountSentLastDayCountsOnlyTheLastDay(t *testing.T) {
	database := testDB(t)
	f := seed(t, database)
	hops := NewHopRepository(database)
	for _, st := range []db.HopStatus{db.HopStatusInvalid, db.HopStatusFailed, db.HopStatusPendingApproval} {
		f.newHop(t, hops, st)
	}
	f.age(t, f.newHop(t, hops, db.HopStatusResponded).ID, 24*60-1) // still inside the day
	f.age(t, f.newHop(t, hops, db.HopStatusResponded).ID, 24*60+1) // a minute too old

	other := addUser(t, f.conn)
	if _, err := hops.Create(&db.Hop{ID: uuid.New().String(), FromUserID: other, ToHandle: "x", Message: "m",
		Status: db.HopStatusInvalid}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.conn.Exec(`DELETE FROM hops WHERE from_user_id = ?`, other) })

	if n, err := hops.CountSentLastDay(f.userID); err != nil || n != 4 {
		t.Errorf("CountSentLastDay = %d, %v; want 4", n, err)
	}
}

// FailDispatched fails a hop only while it is dispatched. An async agent's
// answer that the callback recorded first stays, with its text.
func TestFailDispatchedLeavesAnAnswerThatLandedFirst(t *testing.T) {
	database := testDB(t)
	f := seed(t, database)
	hops := NewHopRepository(database)
	reason := "aditya's receiver could not be reached or did not answer."

	sent := f.newHop(t, hops, db.HopStatusDispatched)
	if failed, err := hops.FailDispatched(sent.ID, &reason); err != nil || !failed {
		t.Fatalf("a dispatched hop: FailDispatched = %v, %v; want it failed", failed, err)
	}
	if got, err := hops.GetByID(sent.ID); err != nil || got.Status != db.HopStatusFailed || got.StatusReason == nil || *got.StatusReason != reason {
		t.Errorf("the dispatched hop after it: %+v, %v", got, err)
	}

	answered, answer := f.newHop(t, hops, db.HopStatusDispatched), "added the event"
	if err := hops.SetCallback(answered.ID, "hash", time.Minute); err != nil {
		t.Fatal(err)
	}
	if ok, err := hops.CompleteCallback(answered.ID, "hash", db.HopStatusResponded, &answer, nil); err != nil || !ok {
		t.Fatalf("CompleteCallback = %v, %v", ok, err)
	}
	if failed, err := hops.FailDispatched(answered.ID, &reason); err != nil || failed {
		t.Fatalf("an answered hop: FailDispatched = %v, %v; want it left as it is", failed, err)
	}
	if got, err := hops.GetByID(answered.ID); err != nil || got.Status != db.HopStatusResponded ||
		got.ResponseText == nil || *got.ResponseText != answer || got.StatusReason != nil {
		t.Errorf("the answered hop after it: %+v, %v", got, err)
	}
}
