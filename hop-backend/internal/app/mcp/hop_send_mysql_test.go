package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
)

// A push daemon's answer longer than the TEXT column is cut to fit and
// recorded, for each status, and the sender gets the same text. A dispatch
// error of any length, from a push or from an async agent's trigger, is
// recorded as one fixed sentence, and the sender gets that sentence alone.
// Runs on pathEnv, so it needs TEST_DSN.
func TestAPushAnswerLongerThanTheColumnIsStoredCut(t *testing.T) {
	const mark = "…[truncated]"
	long := strings.Repeat("😀", 17500)        // 70,000 bytes: the cut at byte 65,521 splits a 😀
	want := strings.Repeat("😀", 16380) + mark // 65,534 bytes
	// The client cannot parse this redirect, and its error quotes it twice.
	badLocation := "http://bad host/" + strings.Repeat("a", 40000)
	for _, tc := range []struct {
		status string // the daemon's status, or how the receiver fails: "redirect", "500", "async redirect"
		final  db.HopStatus
	}{
		{"ok", db.HopStatusResponded}, {"declined", db.HopStatusDeclined},
		{"error", db.HopStatusFailed}, {"redirect", db.HopStatusFailed},
		{"500", db.HopStatusFailed}, {"async redirect", db.HopStatusFailed},
	} {
		t.Run(tc.status, func(t *testing.T) {
			e := newPathEnv(t, false, true)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch tc.status {
				case "redirect", "async redirect":
					w.Header().Set("Location", badLocation)
					w.WriteHeader(http.StatusTemporaryRedirect)
				case "500": // the error quotes the first 200 bytes, and byte 200 is inside a 😀
					http.Error(w, "a"+long, http.StatusInternalServerError)
				default:
					json.NewEncoder(w).Encode(map[string]string{"status": tc.status, "response_text": long})
				}
			}))
			t.Cleanup(srv.Close)
			kind, mode := "daemon", "sync"
			if tc.status == "async redirect" {
				kind, mode = "agent", "async"
			}
			if err := e.deps.Daemons.UpsertDaemon(e.owner.id, srv.URL, "s3cret", kind, "generic", mode, "", "push"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { e.conn.Exec(`DELETE FROM daemons WHERE user_id = ?`, e.owner.id) })
			resID, permID := e.resource("calendar", "read")
			if err := e.deps.Grants.Upsert(e.sender.id, resID, permID, 3600); err != nil {
				t.Fatal(err)
			}
			e.deps.Dispatcher = dispatch.New(true) // the receiver is a local listener

			reply, _ := e.send("calendar", "read", "show the calendar")
			h := e.theHop()
			stored := deref(h.ResponseText)
			if tc.final == db.HopStatusFailed {
				stored = deref(h.StatusReason)
			}
			ok := stored == want
			switch tc.status {
			case "redirect", "500", "async redirect":
				ok = stored == e.owner.username+"'s receiver could not be reached or did not answer."
			}
			if h.Status != tc.final || !ok || !strings.HasSuffix(reply, stored) {
				t.Errorf("status %s, stored %d bytes; want %s with the cut text, also at the end of the reply",
					h.Status, len(stored), tc.final)
			}
		})
	}
}

// The sender writes "ask Sara for her free slots" and is connected to Sara
// Khan. A stranger whose username is "sara" does not take the request: it
// reaches Sara Khan, the only connection named Sara, with or without that
// stranger. The username lookup ignores case, as the column does.
func TestAConnectionBeatsAStrangersUsername(t *testing.T) {
	for _, withStranger := range []bool{false, true} {
		t.Run(map[bool]string{false: "no stranger of that name", true: "a stranger has the name as username"}[withStranger],
			func(t *testing.T) {
				e := newPathEnv(t, false, true)
				first := "sara" + uuid.New().String()[:6] // unique, so the stranger's username is free
				if _, err := e.conn.Exec(`UPDATE users SET name = ? WHERE id = ?`, "S"+first[1:]+" Khan", e.owner.id); err != nil {
					t.Fatal(err)
				}
				if withStranger {
					id := uuid.New().String()
					if _, err := e.conn.Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?)`,
						id, first, "A Stranger", first+"@example.test", "x"); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { e.conn.Exec(`DELETE FROM users WHERE id = ?`, id) })
				}
				deps := e.deps
				deps.Sampler = &injSampler{responses: []string{
					`{"to_user":"S` + first[1:] + `"}`,
					`{"resource_type":"calendar","action":"read","message":"list free slots"}`,
				}}
				res, _, err := (&Server{deps: deps}).hopSendHandler(context.Background(), e.request(),
					HopSendArgs{Message: "ask S" + first[1:] + " for her free slots"})
				if err != nil {
					t.Fatal(err)
				}
				if h := e.theHop(); deref(h.ToUserID) != e.owner.id || h.Status != db.HopStatusPendingApproval {
					t.Errorf("the request must reach the connection: %s to %q, reply %q", h.Status, deref(h.ToUserID), text(res))
				}
			})
	}
}
