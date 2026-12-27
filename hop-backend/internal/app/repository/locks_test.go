package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
)

// begin is a transaction rolled back at the end of the test.
func begin(t *testing.T, conn *sql.DB) *sql.Tx {
	t.Helper()
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback() })
	return tx
}

// Two once grants made at the same moment do not wait for each other: with
// more than two, waiting ended in deadlocks and in requests that failed.
func TestGrants_OnceGrantsDoNotWaitForEachOther(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	owner := addUser(t, conn)
	file := addFile(t, database, owner, "notes.md")
	holders := []string{addUser(t, conn), addUser(t, conn)} // before the transactions, which end first
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, holder := range holders {
		g := NewGrant{OwnerID: owner, HolderID: holder, ResourceID: file, Action: "read", Period: "once", MadeBy: "owner"}
		if _, _, err := makeGrant(ctx, begin(t, conn), g); err != nil { // the first stays open
			t.Fatal(err)
		}
	}
}

// A device's call is answered though MySQL ends its UPDATE of last_seen to
// break a circle of waits, as an approval, a hand-off and that call make one.
func TestDevices_AuthenticateTriesAgainAfterADeadlock(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	owner := addUser(t, conn)
	devices := NewDeviceRepository(database)
	hash := uuid.NewString()
	d, err := devices.Create(owner, usernameOf(t, conn, owner), "Test Mac", hash)
	if err != nil {
		t.Fatal(err)
	}
	do := func(tx *sql.Tx, q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	lock := func(tx *sql.Tx) error {
		var id string
		return tx.QueryRow(`SELECT id FROM devices WHERE id = ? FOR SHARE;`, d.ID).Scan(&id)
	}
	other, request := addUser(t, conn), addUser(t, conn) // any row stands for the request's
	approval, handOff := begin(t, conn), begin(t, conn)
	do(approval, `UPDATE users SET name = 'a' WHERE id = ?;`, other) // changed rows: MySQL ends the one with none
	if err := lock(approval); err != nil {
		t.Fatal(err)
	}
	do(handOff, `UPDATE users SET name = 'b' WHERE id = ?;`, request)

	called := make(chan error, 1)
	go func() {
		_, err := devices.Authenticate(hash)
		called <- err
	}()
	time.Sleep(300 * time.Millisecond) // it waits for the approval by now
	approved := make(chan error, 1)
	go func() {
		_, err := approval.Exec(`UPDATE users SET name = 'c' WHERE id = ?;`, request)
		approved <- err
	}()
	time.Sleep(300 * time.Millisecond)    // and the approval for the hand-off
	if err := lock(handOff); err != nil { // behind the call: the circle
		t.Fatal(err)
	}
	if err := handOff.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-approved; err != nil {
		t.Fatal(err)
	}
	if err := approval.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-called; err != nil {
		t.Fatalf("the device's call: %v", err)
	}
}
