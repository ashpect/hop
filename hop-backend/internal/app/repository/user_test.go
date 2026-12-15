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
