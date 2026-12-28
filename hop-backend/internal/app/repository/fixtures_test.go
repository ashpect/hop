package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// MySQL-backed tests: the SQL that go build cannot check, run against the
// schema db.InitDB builds. They are GATED on TEST_DSN and skip otherwise; CI
// treats a skip as a failure. Drop the database first, since InitDB never
// drops a table or a column:
//
//	mysql -uroot -e "DROP DATABASE IF EXISTS hopv1_server; CREATE DATABASE hopv1_server"
//	TEST_DSN='root@tcp(127.0.0.1:3306)/hopv1_server?parseTime=false' go test ./internal/app/repository -count=1
//
// Everything a test writes hangs off fresh users, deleted on the way out.

// testDSN is TEST_DSN with the session pinned to UTC, as config.GetDSN pins
// the server's, so a DSN without it still runs in UTC.
func testDSN() string {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" || strings.Contains(dsn, "time_zone") {
		return dsn
	}
	if strings.Contains(dsn, "?") {
		return dsn + "&time_zone=%27%2B00%3A00%27"
	}
	return dsn + "?time_zone=%27%2B00%3A00%27"
}

func testDB(t *testing.T) *db.DB {
	t.Helper()
	dsn := testDSN()
	if dsn == "" {
		t.Skip("TEST_DSN not set: skipping the MySQL-backed storage tests")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

// addUser inserts a user, and deletes on cleanup everything that hangs off
// it: its requests, grants, rules, connections, resources and devices.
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
	t.Cleanup(func() { deleteUser(conn, id) })
	return id
}

// deleteUser deletes a user and every row that points at it.
func deleteUser(conn *sql.DB, id string) {
	ctx := context.Background()
	for _, q := range []string{
		`DELETE f FROM result_files f JOIN requests r ON r.id = f.request_id WHERE r.asker_id = ? OR r.owner_id = ?;`,
		`DELETE FROM requests WHERE asker_id = ? OR owner_id = ?;`,
		`DELETE FROM grants WHERE holder_id = ? OR owner_id = ?;`,
		`DELETE FROM rules WHERE owner_id = ? OR sender_id = ?;`,
		`DELETE FROM connections WHERE user_low = ? OR user_high = ?;`,
		`DELETE a FROM actions a JOIN resources x ON x.id = a.resource_id WHERE x.owner_id = ? OR x.owner_id = ?;`,
		`DELETE FROM resources WHERE owner_id = ? OR owner_id = ?;`,
		`DELETE FROM proposals WHERE owner_id = ? OR owner_id = ?;`,
		`DELETE FROM devices WHERE owner_id = ? OR owner_id = ?;`,
		`DELETE FROM web_agents WHERE user_id = ? OR user_id = ?;`,
		`DELETE FROM oauth_refresh_tokens WHERE user_id = ? OR user_id = ?;`,
		`DELETE FROM oauth_codes WHERE user_id = ? OR user_id = ?;`,
	} {
		conn.ExecContext(ctx, q, id, id)
	}
	conn.ExecContext(ctx, `DELETE FROM users WHERE id = ?;`, id)
}

// usernameOf reads a user's username.
func usernameOf(t *testing.T, conn *sql.DB, id string) string {
	t.Helper()
	var name string
	if err := conn.QueryRow(`SELECT username FROM users WHERE id = ?`, id).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}

// connect makes a and b an accepted connection.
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

// addFile gives the owner a device holding one file with read, ask and
// write, and returns the file's resource id.
func addFile(t *testing.T, database *db.DB, owner, name string) string {
	t.Helper()
	conn := database.Conn()
	sum := sha256.Sum256([]byte(uuid.NewString()))
	d, err := NewDeviceRepository(database).Create(owner, usernameOf(t, conn, owner), "Test Mac", hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatal(err)
	}
	held, err := NewResourceRepository(database).Sync(owner, d.ID, d.Name, []wire.ClientResource{{Key: name, Name: name, Kind: "file",
		Actions: []wire.Action{
			{Name: "read", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "file"}},
			{Name: "ask", Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}},
			{Name: "write", Needs: wire.Needs{Kind: "instruction"}, Gives: wire.Gives{Kind: "version"}},
		}}})
	if err != nil {
		t.Fatal(err)
	}
	return held[0].ID
}

// addRule inserts a rule the way the rule conversation saves one: its times
// as Unix seconds through FROM_UNIXTIME, a nil end for forever, an action ""
// for every action. Ids ascend in insert order. Rules have no foreign keys,
// so the resource may be any id.
func addRule(t *testing.T, conn *sql.DB, owner, sender, resource, action, access string, starts int64, ends *int64) int64 {
	t.Helper()
	res, err := conn.ExecContext(context.Background(),
		`INSERT INTO rules (owner_id, sender_id, resource_id, action, access, starts_at, ends_at,
		                    typed_sentence, card_sentence, card_parts)
		 VALUES (?, ?, ?, NULLIF(?, ''), ?, FROM_UNIXTIME(?), FROM_UNIXTIME(?), ?, ?, '[]');`,
		owner, sender, resource, action, access, starts, ends,
		"typed: "+access+" "+action, "card: "+access+" "+action)
	if err != nil {
		t.Fatalf("insert rule: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.ExecContext(context.Background(), `DELETE FROM rules WHERE id = ?;`, id) })
	return id
}

// addGrant makes a grant with no end of holder on resource's action, made by
// the owner or, with rule set, by that rule.
func addGrant(t *testing.T, database *db.DB, owner, holder, resource, action string, rule int64) int64 {
	t.Helper()
	g := NewGrant{OwnerID: owner, HolderID: holder, ResourceID: resource, Action: action, Period: "forever", MadeBy: "owner"}
	if rule != 0 {
		g.MadeBy, g.RuleID = "rule", &rule
	}
	id, _, err := makeGrant(context.Background(), database.Conn(), g)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// isLive reads whether a grant is live.
func isLive(t *testing.T, conn *sql.DB, id int64) bool {
	t.Helper()
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM grants g WHERE g.id = ? AND `+live, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// clock returns now in Unix seconds and a helper for "m minutes from now" as
// an end.
func clock() (int64, func(m int64) *int64) {
	now := time.Now().Unix()
	return now, func(m int64) *int64 { v := now + m*60; return &v }
}
