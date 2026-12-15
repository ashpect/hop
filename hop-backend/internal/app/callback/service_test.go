package callback

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// An agent's callback longer than the TEXT column is cut to fit and recorded:
// the answer with ok or declined, the reason with error. A blank error of any
// length is recorded as the no-detail sentence. Gated on TEST_DSN like the
// repository tests; CI requires it to run.
func TestACallbackLongerThanTheColumnIsStoredCut(t *testing.T) {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed callback test")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	conn := database.Conn()
	owner := uuid.New().String()
	if _, err := conn.Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?)`,
		owner, "cb-"+owner[:8], "Callback Test", "cb-"+owner[:8]+"@example.test", "x"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Exec(`DELETE FROM hops WHERE to_user_id = ?`, owner)
		conn.Exec(`DELETE FROM users WHERE id = ?`, owner)
	})
	hops := repository.NewHopRepository(database)
	s := NewService(hops)

	long := strings.Repeat("€", 23333) + "a"            // 70,000 bytes: the cut at byte 65,521 splits a €
	want := strings.Repeat("€", 21840) + "…[truncated]" // 65,534 bytes
	for _, tc := range []struct {
		status     string
		final      db.HopStatus
		text, want string
	}{
		{"ok", db.HopStatusResponded, long, want},
		{"declined", db.HopStatusDeclined, long, want},
		{"error", db.HopStatusFailed, long, want},
		{"error", db.HopStatusFailed, strings.Repeat(" ", 70000), "receiver reported an error (no detail)"},
	} {
		h, err := hops.Create(&db.Hop{ID: uuid.New().String(), FromUserID: owner, ToUserID: &owner,
			ToHandle: "cb", Message: "raw", Status: db.HopStatusDispatched})
		if err != nil {
			t.Fatal(err)
		}
		token := uuid.New().String()
		if err := hops.SetCallback(h.ID, apikey.HashKey(token), 15*time.Minute); err != nil {
			t.Fatal(err)
		}
		if final, err := s.Complete(h.ID, token, tc.status, tc.text); err != nil || final != tc.final {
			t.Errorf("%s: Complete = %q, %v", tc.status, final, err)
			continue
		}
		got, err := hops.GetByID(h.ID)
		if err != nil {
			t.Fatal(err)
		}
		stored, other := got.ResponseText, got.StatusReason
		if tc.final == db.HopStatusFailed {
			stored, other = other, stored
		}
		if got.Status != tc.final || stored == nil || *stored != tc.want || other != nil {
			t.Errorf("%s of %d bytes: status %s, want %s with the expected text in its column and nothing in the other",
				tc.status, len(tc.text), got.Status, tc.final)
		}
	}
}
