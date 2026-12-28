package db

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

// TestConcurrentInitDBSerializesSchemaMigrations reproduces the startup race
// that the mandatory MySQL CI suite found: separate Go test packages (or two
// rolling-deploy server processes) can initialize one fresh schema at the same
// time. Every caller must complete, and the final schema must be usable.
func TestConcurrentInitDBSerializesSchemaMigrations(t *testing.T) {
	baseDSN := os.Getenv("TEST_DSN")
	if baseDSN == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed concurrent-init proof")
	}

	config, err := mysql.ParseDSN(baseDSN)
	if err != nil {
		t.Fatalf("parse TEST_DSN: %v", err)
	}
	adminConfig := config.Clone()
	adminConfig.DBName = ""
	admin, err := sql.Open("mysql", adminConfig.FormatDSN())
	if err != nil {
		t.Fatalf("open MySQL admin connection: %v", err)
	}

	// Generated entirely in-process and restricted to identifier-safe bytes.
	// It starts with the test database's own name, so a run stays inside the
	// names it was given.
	databaseName := fmt.Sprintf("%s_init_race_%d", config.DBName, time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE `" + databaseName + "`"); err != nil {
		t.Fatalf("create isolated test database: %v", err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec("DROP DATABASE IF EXISTS `" + databaseName + "`"); err != nil {
			t.Errorf("drop isolated test database: %v", err)
		}
	})

	testConfig := config.Clone()
	testConfig.DBName = databaseName
	testDSN := testConfig.FormatDSN()

	const callers = 8
	start := make(chan struct{})
	errors := make(chan error, callers)
	var workers sync.WaitGroup
	workers.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer workers.Done()
			<-start
			database, err := InitDB(testDSN)
			if err == nil {
				err = database.Close()
			}
			errors <- err
		}()
	}
	close(start)
	workers.Wait()
	close(errors)

	for err := range errors {
		if err != nil {
			t.Errorf("concurrent InitDB: %v", err)
		}
	}
	if t.Failed() {
		return
	}

	// A final independent initialization proves the lock was released and the
	// schema is complete rather than merely free of duplicate-column errors.
	database, err := InitDB(testDSN)
	if err != nil {
		t.Fatalf("initialize completed schema: %v", err)
	}
	defer database.Close()
	var tables int
	if err := database.Conn().QueryRow(
		`SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?`,
		databaseName,
	).Scan(&tables); err != nil {
		t.Fatalf("count initialized tables: %v", err)
	}
	if tables != 19 {
		t.Fatalf("concurrent initialization made %d tables, want the 19 of docs/internals.md, part 2", tables)
	}
}

// A database with the resources table from before Version 1 is refused: the
// server does not start on it (docs/internals.md, part 2).
func TestInitDBRefusesTheOldSchema(t *testing.T) {
	baseDSN := os.Getenv("TEST_DSN")
	if baseDSN == "" {
		t.Skip("TEST_DSN not set")
	}
	config, err := mysql.ParseDSN(baseDSN)
	if err != nil {
		t.Fatal(err)
	}
	adminConfig := config.Clone()
	adminConfig.DBName = ""
	admin, err := sql.Open("mysql", adminConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("%s_old_%d", config.DBName, time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE `" + name + "`"); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE IF EXISTS `" + name + "`")
	if _, err := admin.Exec("CREATE TABLE `" + name + "`.resources (id CHAR(36) PRIMARY KEY, resource_type_id INT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	testConfig := config.Clone()
	testConfig.DBName = name
	if _, err := InitDB(testConfig.FormatDSN()); err != ErrOldSchema {
		t.Fatalf("InitDB on the old schema: %v, want ErrOldSchema", err)
	}
}

// A database made when resources had the default collation for its keys takes
// two keys that differ only by accents from the next start on, and what it
// holds stays as it is. Names are still compared with accents ignored.
func TestInitDBComparesKeysExactly(t *testing.T) {
	baseDSN := os.Getenv("TEST_DSN")
	if baseDSN == "" {
		t.Skip("TEST_DSN not set")
	}
	config, err := mysql.ParseDSN(baseDSN)
	if err != nil {
		t.Fatal(err)
	}
	adminConfig := config.Clone()
	adminConfig.DBName = ""
	admin, err := sql.Open("mysql", adminConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("%s_keys_%d", config.DBName, time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE `" + name + "`"); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE IF EXISTS `" + name + "`")
	testConfig := config.Clone()
	testConfig.DBName = name
	start := func() *sql.DB {
		t.Helper()
		database, err := InitDB(testConfig.FormatDSN())
		if err != nil {
			t.Fatalf("InitDB: %v", err)
		}
		t.Cleanup(func() { database.Close() })
		return database.Conn()
	}
	conn := start()
	add := func(id, key, name string) error {
		_, err := conn.Exec(`INSERT INTO resources (id, owner_id, device_id, client_key, name, kind) VALUES (?, 'o', 'd', ?, ?, 'file')`, id, key, name)
		return err
	}
	rows := func() (out string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT GROUP_CONCAT(CONCAT_WS('|', id, client_key, name, created_at, IFNULL(gone_at, '-'), IFNULL(live_name, '-'), IFNULL(live_key, '-')) ORDER BY id)
			FROM resources`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, q := range []string{
		// The two columns as they were made before.
		`ALTER TABLE resources MODIFY COLUMN client_key VARCHAR(255) NOT NULL,
			MODIFY COLUMN live_key VARCHAR(300) AS (IF(gone_at IS NULL, CONCAT(device_id, '/', client_key), NULL)) STORED`,
		`INSERT INTO users (id, username, name, password) VALUES ('o', 'maya', 'Maya', '')`,
		`INSERT INTO devices (id, owner_id, ident, name, token_hash) VALUES ('d', 'o', 'hop@maya-macbook', 'MacBook', '')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := add("1", "résumé.md", "résumé.md"); err != nil {
		t.Fatal(err)
	}
	if err := add("2", "old.md", "old.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`UPDATE resources SET gone_at = NOW() WHERE id = '2'`); err != nil {
		t.Fatal(err)
	}
	if err := add("3", "resume.md", "other.md"); err == nil {
		t.Fatal("the table from before takes both keys, so this test proves nothing")
	}

	before := rows()
	conn = start()
	if after := rows(); after != before {
		t.Errorf("the resources changed:\n%s\nwere\n%s", after, before)
	}
	if err := add("3", "resume.md", "other.md"); err != nil {
		t.Errorf("a key that differs only by accents: %v", err)
	}
	if err := add("4", "resume.md", "third.md"); err == nil {
		t.Error("the same key was taken twice")
	}
	if err := add("5", "five.md", "resume.md"); err == nil {
		t.Error("a name that differs only by accents was taken twice")
	}
	start() // and again, with both there
}

// A database made when a grant's open_key held once grants too: from the next
// start on two of them may stand for one person and action, one for a time
// still may not, and no grant changes.
func TestInitDBLetsOnceGrantsStandSideBySide(t *testing.T) {
	baseDSN := os.Getenv("TEST_DSN")
	if baseDSN == "" {
		t.Skip("TEST_DSN not set")
	}
	config, err := mysql.ParseDSN(baseDSN)
	if err != nil {
		t.Fatal(err)
	}
	adminConfig := config.Clone()
	adminConfig.DBName = ""
	admin, err := sql.Open("mysql", adminConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("%s_grants_%d", config.DBName, time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE `" + name + "`"); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE IF EXISTS `" + name + "`")
	testConfig := config.Clone()
	testConfig.DBName = name
	start := func() *sql.DB {
		t.Helper()
		database, err := InitDB(testConfig.FormatDSN())
		if err != nil {
			t.Fatalf("InitDB: %v", err)
		}
		t.Cleanup(func() { database.Close() })
		return database.Conn()
	}
	conn := start()
	for _, q := range []string{
		// The column as it was made before.
		`ALTER TABLE grants MODIFY COLUMN open_key VARCHAR(140) AS (IF(ended_at IS NULL, CONCAT(holder_id, '/', resource_id, '/', action), NULL)) STORED`,
		`INSERT INTO users (id, username, name, password) VALUES ('o', 'maya', 'Maya', ''), ('h', 'dev', 'Dev', '')`,
		`INSERT INTO devices (id, owner_id, ident, name, token_hash) VALUES ('d', 'o', 'hop@maya-macbook', 'MacBook', '')`,
		`INSERT INTO resources (id, owner_id, device_id, client_key, name, kind) VALUES ('r', 'o', 'd', 'a.md', 'a.md', 'file')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	grant := func(action, period string) error {
		_, err := conn.Exec(`INSERT INTO grants (owner_id, holder_id, resource_id, action, period, made_by) VALUES ('o', 'h', 'r', ?, ?, 'owner')`, action, period)
		return err
	}
	if err := grant("ask", "once"); err != nil {
		t.Fatal(err)
	}
	if err := grant("read", "forever"); err != nil {
		t.Fatal(err)
	}
	if grant("ask", "once") == nil {
		t.Fatal("the table from before takes both once grants, so this test proves nothing")
	}
	conn = start()
	for what, err := range map[string]error{"a second once grant": grant("ask", "once"), "one for a time beside them": grant("ask", "forever")} {
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	if grant("read", "span") == nil {
		t.Error("two grants for a time stand on one action")
	}
	start() // and again
	var got string
	if err := conn.QueryRow(`SELECT GROUP_CONCAT(CONCAT_WS(' ', action, period, IFNULL(ended_at, 'open')) ORDER BY action, period + 0, id) FROM grants`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "ask once open,ask once open,ask forever open,read forever open"; got != want {
		t.Errorf("the grants: %s, want %s", got, want)
	}
}

// A database from before web_agents was there keeps its connected agents: the
// next start gives each person and client with a live refresh token one open
// row, connected since the first token. One with only revoked or old tokens
// gets none, and a later start changes nothing, not one the person ended.
func TestInitDBKeepsConnectedAgents(t *testing.T) {
	baseDSN := os.Getenv("TEST_DSN")
	if baseDSN == "" {
		t.Skip("TEST_DSN not set")
	}
	config, err := mysql.ParseDSN(baseDSN)
	if err != nil {
		t.Fatal(err)
	}
	adminConfig := config.Clone()
	adminConfig.DBName = ""
	admin, err := sql.Open("mysql", adminConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("%s_agents_%d", config.DBName, time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE `" + name + "`"); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE IF EXISTS `" + name + "`")
	testConfig := config.Clone()
	testConfig.DBName = name
	start := func() *sql.DB {
		t.Helper()
		database, err := InitDB(testConfig.FormatDSN())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { database.Close() })
		return database.Conn()
	}
	conn := start()
	for _, q := range []string{
		`DROP TABLE web_agents`, `DROP TABLE oauth_requests`, // as before this build
		`INSERT INTO users (id, username, name, password) VALUES ('maya', 'maya', 'Maya', ''), ('dev', 'dev', 'Dev', '')`,
		`INSERT INTO oauth_clients (client_id, redirect_uris) VALUES ('claude', '[]'), ('chatgpt', '[]'), ('codex', '[]')`,
		`INSERT INTO oauth_refresh_tokens (token_hash, client_id, user_id, revoked, expires_at, created_at) VALUES
			('1', 'claude', 'maya', 1, NOW() + INTERVAL 1 DAY, '2026-12-01 09:00:00'),
			('2', 'claude', 'maya', 0, NOW() + INTERVAL 30 DAY, '2026-12-20 09:00:00'),
			('3', 'claude', 'dev', 0, NOW() + INTERVAL 30 DAY, '2026-12-21 09:00:00'),
			('4', 'chatgpt', 'maya', 0, NOW() + INTERVAL 30 DAY, '2026-12-22 09:00:00'),
			('5', 'chatgpt', 'maya', 0, NOW() + INTERVAL 30 DAY, '2026-12-23 09:00:00'),
			('6', 'codex', 'maya', 1, NOW() + INTERVAL 30 DAY, '2026-12-22 09:00:00'),
			('7', 'codex', 'dev', 0, NOW() - INTERVAL 1 DAY, '2026-11-22 09:00:00')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	agents := func(conn *sql.DB) (got string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT GROUP_CONCAT(user_id, ' ', client_id, ' ', created_at, ' ', ended_at IS NULL ORDER BY user_id, client_id SEPARATOR ', ')
			FROM web_agents WHERE LENGTH(id) = 36`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := "dev claude 2026-12-21 09:00:00 1, maya chatgpt 2026-12-22 09:00:00 1, maya claude 2026-12-01 09:00:00 1"
	if got := agents(start()); got != want {
		t.Errorf("after the first start: %s, want %s", got, want)
	}
	if _, err := conn.Exec(`UPDATE web_agents SET ended_at = NOW() WHERE user_id = 'dev'`); err != nil {
		t.Fatal(err)
	}
	if got, want := agents(start()), strings.Replace(want, "00 1", "00 0", 1); got != want {
		t.Errorf("after the next start: %s, want %s", got, want)
	}
}
