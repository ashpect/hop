package repository

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// An account with no email stores NULL, so any number of them fit under the
// unique key on users.email, and they read back with no email. A real email is
// still unique, and its clash names the email key at the end of the message,
// which the user service reads.
func TestAccountsWithNoEmailFitTheUniqueKey(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewUserRepository(database)

	var nullable string
	if err := conn.QueryRow(`SELECT IS_NULLABLE FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'users' AND COLUMN_NAME = 'email'`).Scan(&nullable); err != nil {
		t.Fatal(err)
	}
	if nullable != "YES" {
		t.Fatalf("users.email: IS_NULLABLE %s, want YES", nullable)
	}

	add := func(email string) (string, error) {
		id := uuid.NewString()
		_, err := repo.AddUser(&db.User{ID: id, Username: "mailtest-" + id[:8], Name: "Mail Test",
			Email: email, Password: "x", CreatedAt: time.Now().UTC()})
		if err == nil {
			t.Cleanup(func() { conn.Exec(`DELETE FROM users WHERE id = ?`, id) })
		}
		return id, err
	}
	for i := 0; i < 2; i++ {
		id, err := add("")
		if err != nil {
			t.Fatalf("account %d with no email: %v", i+1, err)
		}
		var isNull bool
		if err := conn.QueryRow(`SELECT email IS NULL FROM users WHERE id = ?`, id).Scan(&isNull); err != nil || !isNull {
			t.Errorf("account %d: email stored NULL %v, %v", i+1, isNull, err)
		}
		if u, err := repo.GetUserByID(id); err != nil || u.Email != "" {
			t.Errorf("account %d reads back: %+v, %v", i+1, u, err)
		}
	}

	email := "mailtest-" + uuid.NewString()[:8] + "@example.test"
	if _, err := add(email); err != nil {
		t.Fatal(err)
	}
	_, err := add(email)
	var mysqlErr *mysql.MySQLError
	if !errors.As(err, &mysqlErr) || mysqlErr.Number != 1062 || !strings.HasSuffix(mysqlErr.Message, "email'") {
		t.Errorf("a second account with the same email: %v, want a 1062 on the email key", err)
	}
}

// The two lookups of Google sign in (contract, part 6, row 15): the email
// lookup ignores case, the Google account's does not; a link sets only an
// empty google_sub; and two accounts cannot share one Google account.
func TestGoogleSubAndEmailLookups(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewUserRepository(database)
	add := func(email, sub string) *db.User {
		t.Helper()
		id := uuid.NewString()
		u, err := repo.AddUser(&db.User{ID: id, Username: "googletest-" + id[:8], Name: "Google Test",
			Email: email, Password: "x", GoogleSub: sub, CreatedAt: time.Now().UTC()})
		if err != nil {
			t.Fatalf("AddUser(%q, %q): %v", email, sub, err)
		}
		t.Cleanup(func() { conn.Exec(`DELETE FROM users WHERE id = ?`, id) })
		return u
	}

	mark := uuid.NewString()[:8]
	maya := add("maya-"+mark+"@example.test", "")
	if u, err := repo.GetUserByEmail("MAYA-" + mark + "@Example.TEST"); err != nil || u.ID != maya.ID || u.Email != maya.Email {
		t.Errorf("the email in other case: %+v, %v; want maya with her email as stored", u, err)
	}
	if _, err := repo.GetUserByEmail("nobody-" + mark + "@example.test"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an email no account has: %v, want ErrNotFound", err)
	}
	if _, err := repo.GetUserByEmail(""); !errors.Is(err, ErrNotFound) {
		t.Errorf("no email: %v, want ErrNotFound", err)
	}

	sub := "Sub-" + mark
	omar := add("omar-"+mark+"@example.test", sub)
	if u, err := repo.GetUserByGoogleSub(sub); err != nil || u.ID != omar.ID || u.GoogleSub != sub {
		t.Errorf("the sub: %+v, %v; want omar", u, err)
	}
	for _, other := range []string{strings.ToLower(sub), strings.ToUpper(sub), ""} {
		if u, err := repo.GetUserByGoogleSub(other); !errors.Is(err, ErrNotFound) {
			t.Errorf("the sub %q: %+v, %v; want ErrNotFound, case counts", other, u, err)
		}
	}
	if u, err := repo.GetUserByID(maya.ID); err != nil || u.GoogleSub != "" {
		t.Errorf("maya reads back: %+v, %v; want no Google account", u, err)
	}

	// A link sets only an empty google_sub.
	mayaSub := "maya-sub-" + mark
	if ok, err := repo.LinkGoogleSub(maya.ID, mayaSub); !ok || err != nil {
		t.Fatalf("linking maya: %v, %v", ok, err)
	}
	if u, err := repo.GetUserByGoogleSub(mayaSub); err != nil || u.ID != maya.ID {
		t.Errorf("maya's sub after the link: %+v, %v", u, err)
	}
	if ok, err := repo.LinkGoogleSub(maya.ID, "another-"+mark); ok || err != nil {
		t.Errorf("linking maya again: %v, %v; want no row changed", ok, err)
	}
	if ok, err := repo.LinkGoogleSub(uuid.NewString(), "gone-"+mark); ok || err != nil {
		t.Errorf("linking an account that does not exist: %v, %v; want no row changed", ok, err)
	}

	// Two accounts cannot share a sub: not by a link, not by a new account.
	lee := add("lee-"+mark+"@example.test", "")
	var mysqlErr *mysql.MySQLError
	if ok, err := repo.LinkGoogleSub(lee.ID, sub); ok || !errors.As(err, &mysqlErr) || mysqlErr.Number != 1062 {
		t.Errorf("linking omar's sub to lee: %v, %v; want a 1062", ok, err)
	}
	id := uuid.NewString()
	_, err := repo.AddUser(&db.User{ID: id, Username: "googletest-" + id[:8], Name: "Google Test",
		Password: "", GoogleSub: sub, CreatedAt: time.Now().UTC()})
	if err == nil {
		conn.Exec(`DELETE FROM users WHERE id = ?`, id)
	}
	if !errors.As(err, &mysqlErr) || mysqlErr.Number != 1062 || !strings.HasSuffix(mysqlErr.Message, "google_sub'") {
		t.Errorf("a second account with omar's sub: %v, want a 1062 on the google_sub key", err)
	}
	// Any number of accounts have none.
	var none int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM users WHERE id IN (?, ?) AND google_sub IS NULL`, lee.ID, maya.ID).Scan(&none); err != nil || none != 1 {
		t.Errorf("accounts with no Google account: %d, %v; want lee", none, err)
	}
}
