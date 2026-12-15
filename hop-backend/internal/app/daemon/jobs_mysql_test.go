package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/crypto"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// A pull daemon's result longer than the TEXT column is cut to fit and
// recorded: the answer with ok or declined, the reason with error. A blank
// error of any length is recorded as the no-detail sentence. Gated on
// TEST_DSN like the repository tests; CI requires it to run.
func TestAPullResultLongerThanTheColumnIsStoredCut(t *testing.T) {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed result test")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	conn := database.Conn()
	owner := uuid.New().String()
	if _, err := conn.Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?)`,
		owner, "jt-"+owner[:8], "Job Test", "jt-"+owner[:8]+"@example.test", "x"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Exec(`DELETE FROM hops WHERE to_user_id = ?`, owner)
		conn.Exec(`DELETE FROM users WHERE id = ?`, owner)
	})
	cipher, err := crypto.New("")
	if err != nil {
		t.Fatal(err)
	}
	hops := repository.NewHopRepository(database)
	s := NewDaemonService(repository.NewDaemonRepository(database, cipher), repository.NewUserRepository(database), hops,
		repository.NewAccessRequestRepository(database), false)

	long := strings.Repeat("é", 35000)                  // 70,000 bytes: the cut at byte 65,521 splits an é
	want := strings.Repeat("é", 32760) + "…[truncated]" // 65,534 bytes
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
			ToHandle: "jt", Message: "raw", Status: db.HopStatusDispatched})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.CompleteJob(&db.Daemon{UserID: owner}, h.ID, tc.status, tc.text, 0); err != nil {
			t.Errorf("%s: CompleteJob: %v", tc.status, err)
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

// A queued request goes out to the owner's pull daemon only while its sender
// still has access (00-overview.md decision 24). Sara's write to Dana's
// calendar is queued while she holds a grant, as dispatchPull stores it; then
// the access goes, and Dana's laptop wakes and polls. The request fails at the
// claim with the reason below, and Dana's own request queued after it still
// goes out. Gated on TEST_DSN; CI requires it to run.
func TestAQueuedRequestDoesNotGoOutAfterItsAccessEnded(t *testing.T) {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed queue test")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	conn := database.Conn()
	if err := database.PopulateDefaultResources(); err != nil { // as the server does on boot
		t.Fatal(err)
	}
	if err := database.PopulateDefaultPermissions(); err != nil {
		t.Fatal(err)
	}
	var typeID, writeID int
	if err := conn.QueryRow(`SELECT rt.id, rp.id FROM resource_types rt
		JOIN resource_permissions rp ON rp.resource_type_id = rt.id
		WHERE rt.owner_id IS NULL AND rt.name = 'calendar' AND rp.name = 'write'`).Scan(&typeID, &writeID); err != nil {
		t.Fatalf("builtin calendar/write: %v", err)
	}
	var readID int
	if err := conn.QueryRow(`SELECT id FROM resource_permissions WHERE resource_type_id = ? AND name = 'read'`, typeID).Scan(&readID); err != nil {
		t.Fatalf("builtin calendar/read: %v", err)
	}
	addUser := func(name string) string {
		id := uuid.New().String()
		u := name + "-" + id[:8]
		if _, err := conn.Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?)`,
			id, u, name, u+"@example.test", "x"); err != nil {
			t.Fatal(err)
		}
		return id
	}
	cipher, err := crypto.New("")
	if err != nil {
		t.Fatal(err)
	}
	hops := repository.NewHopRepository(database)
	grants := repository.NewAccessGrantRepository(database)
	conns := repository.NewConnectionRepository(database)
	svc := NewDaemonService(repository.NewDaemonRepository(database, cipher), repository.NewUserRepository(database), hops,
		repository.NewAccessRequestRepository(database), false)
	const ended = "The access ended before this request was picked up. Send it again."

	for _, tc := range []struct {
		name     string
		takeAway func(dana, sara, resID string) error
		keep     bool // control: the grant is still live
	}{
		{"control: the grant is still live", func(string, string, string) error { return nil }, true},
		{"the grant is revoked", func(_, sara, resID string) error { return grants.Revoke(sara, resID, writeID) }, false},
		{"all grants are revoked", func(dana, sara, _ string) error { return grants.RevokeAllForGrantee(dana, sara) }, false},
		{"the connection is removed", func(dana, sara, _ string) error { return conns.Remove(dana, sara) }, false},
		{"the grant ends", func(_, sara, resID string) error {
			_, err := conn.Exec(`UPDATE access_grants SET expires_at = DATE_SUB(NOW(), INTERVAL 1 MINUTE)
				WHERE user_id = ? AND resource_id = ?`, sara, resID)
			return err
		}, false},
		// The claim checks the request's own action and its own sender.
		{"only a read grant stays", func(_, sara, resID string) error {
			if err := grants.Upsert(sara, resID, readID, 3600); err != nil {
				return err
			}
			return grants.Revoke(sara, resID, writeID)
		}, false},
		{"someone else holds the write grant", func(_, sara, resID string) error {
			omar := addUser("omar")
			t.Cleanup(func() {
				conn.Exec(`DELETE FROM access_grants WHERE user_id = ?`, omar)
				conn.Exec(`DELETE FROM users WHERE id = ?`, omar)
			})
			if err := grants.Upsert(omar, resID, writeID, 3600); err != nil {
				return err
			}
			return grants.Revoke(sara, resID, writeID)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dana, sara := addUser("dana"), addUser("sara")
			resID := uuid.New().String()
			t.Cleanup(func() {
				conn.Exec(`DELETE FROM hops WHERE to_user_id = ? OR from_user_id = ?`, dana, sara)
				conn.Exec(`DELETE FROM access_grants WHERE resource_id = ?`, resID)
				conn.Exec(`DELETE FROM connections WHERE user_low IN (?,?) OR user_high IN (?,?)`, dana, sara, dana, sara)
				conn.Exec(`DELETE FROM resources WHERE id = ?`, resID)
				conn.Exec(`DELETE FROM users WHERE id IN (?,?)`, dana, sara)
			})
			if _, err := conn.Exec(`INSERT INTO resources (id, resource_type_id, owner_id) VALUES (?,?,?)`, resID, typeID, dana); err != nil {
				t.Fatal(err)
			}
			if err := conns.Request(sara, dana); err != nil {
				t.Fatal(err)
			}
			if err := conns.Accept(dana, sara); err != nil {
				t.Fatal(err)
			}
			if err := grants.Upsert(sara, resID, writeID, 3600); err != nil {
				t.Fatal(err)
			}
			queue := func(from, action, msg string) *db.Hop {
				h, err := hops.Create(&db.Hop{ID: uuid.New().String(), FromUserID: from, ToUserID: &dana, ToHandle: "dana",
					ResourceID: &resID, ResourceType: strPtr("calendar"), Action: &action, Message: msg, Instruction: &msg,
					Status: db.HopStatusQueued})
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			sent := queue(sara, "write", "add a meeting on Friday")
			if _, err := conn.Exec(`UPDATE hops SET created_at = created_at - INTERVAL 1 MINUTE WHERE id = ?`, sent.ID); err != nil {
				t.Fatal(err)
			}
			own := queue(dana, "read", "what is on it tomorrow") // the owner's own needs no grant

			if err := tc.takeAway(dana, sara, resID); err != nil {
				t.Fatalf("take the access away: %v", err)
			}
			if ok, _, _ := grants.CheckAccessBasis(sara, resID, writeID); ok != tc.keep {
				t.Fatalf("setup: grant live = %v, want %v", ok, tc.keep)
			}

			poll := func() string {
				job, _, err := svc.NextJob(context.Background(), &db.Daemon{UserID: dana, Transport: "pull"}, 0, false)
				if err != nil {
					t.Fatal(err)
				}
				if job == nil {
					return ""
				}
				return job.HopID
			}
			want := []string{sent.ID, own.ID, ""}
			if !tc.keep {
				want = []string{own.ID, ""}
			}
			for i, w := range want {
				if got := poll(); got != w {
					t.Errorf("poll %d handed out %q, want %q (Sara's %s, Dana's own %s)", i+1, got, w, sent.ID, own.ID)
				}
			}
			if tc.keep {
				return
			}
			if got, err := hops.GetByID(sent.ID); err != nil || got.Status != db.HopStatusFailed ||
				got.StatusReason == nil || *got.StatusReason != ended {
				t.Errorf("Sara's request after the poll: %+v %v; want failed, %q", got, err, ended)
			}
		})
	}
}

func strPtr(s string) *string { return &s }

// A registration logs the receiver's address with its password and its query
// masked: either can carry the receiver's credential. Gated on TEST_DSN; CI
// requires it to run.
func TestARegistrationLogsTheAddressMasked(t *testing.T) {
	database, owner, username := registeringUser(t)
	h := NewDaemonHandler(NewDaemonService(repository.NewDaemonRepository(database, sealing(t, 1)),
		repository.NewUserRepository(database), nil, nil, false))
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil))) })

	body, err := json.Marshal(map[string]string{"endpoint_url": "http://hookuser:URLPASSWORD@203.0.113.7/h?token=QUERYSECRET"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/daemon", bytes.NewReader(body))
	r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: owner, Username: username}))
	w := httptest.NewRecorder()
	h.Daemon(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("registration: %d %q", w.Code, w.Body.String())
	}
	log := logs.String()
	if !strings.Contains(log, "daemon registered") || !strings.Contains(log, "@203.0.113.7/h?xxxxx") {
		t.Errorf("no registration line with the address masked: %s", log)
	}
	for _, secret := range []string{"URLPASSWORD", "QUERYSECRET"} {
		if strings.Contains(log, secret) {
			t.Errorf("the log shows %s: %s", secret, log)
		}
	}
}

// A poll parked before a new registration gets nothing after it: every
// registration makes a new secret and the old one stops working at once
// (docs/daemon.md). The old daemon's poll ends with 401, and the job waits
// for the daemon with the new secret. Gated on TEST_DSN; CI requires it to run.
func TestAPollParkedBeforeANewRegistrationGetsNothing(t *testing.T) {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed poll test")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	conn := database.Conn()
	if err := database.PopulateDefaultResources(); err != nil {
		t.Fatal(err)
	}
	var typeID int
	if err := conn.QueryRow(`SELECT id FROM resource_types WHERE owner_id IS NULL AND name = 'calendar'`).Scan(&typeID); err != nil {
		t.Fatalf("builtin calendar: %v", err)
	}
	owner, resID := uuid.New().String(), uuid.New().String()
	username := "jp-" + owner[:8]
	if _, err := conn.Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?)`,
		owner, username, "Poll Test", username+"@example.test", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO resources (id, resource_type_id, owner_id) VALUES (?,?,?)`, resID, typeID, owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Exec(`DELETE FROM hops WHERE to_user_id = ?`, owner)
		conn.Exec(`DELETE FROM daemons WHERE user_id = ?`, owner)
		conn.Exec(`DELETE FROM resources WHERE id = ?`, resID)
		conn.Exec(`DELETE FROM users WHERE id = ?`, owner)
	})
	cipher, err := crypto.New("")
	if err != nil {
		t.Fatal(err)
	}
	hops := repository.NewHopRepository(database)
	svc := NewDaemonService(repository.NewDaemonRepository(database, cipher), repository.NewUserRepository(database), hops,
		repository.NewAccessRequestRepository(database), false)
	old, err := svc.Register(owner, "", "", "", "", "", "pull")
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.Authenticate(username, old.Secret)
	if err != nil {
		t.Fatal(err)
	}

	type polled struct {
		job *dispatch.Request
		ask *repository.WaitingAsk
		err error
	}
	parked := make(chan polled, 1)
	go func() {
		job, ask, err := svc.NextJob(context.Background(), d, 10*time.Second, true)
		parked <- polled{job, ask, err}
	}()
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) { // until the poll waits
		svc.notify.mu.Lock()
		n := len(svc.notify.subs[owner])
		svc.notify.mu.Unlock()
		if n > 0 {
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("the poll never parked")
		}
	}
	time.Sleep(200 * time.Millisecond) // past its first look at the queue

	fresh, err := svc.Register(owner, "", "", "", "", "", "pull")
	if err != nil {
		t.Fatal(err)
	}
	msg := "what is on it tomorrow"
	h, err := hops.Create(&db.Hop{ID: uuid.New().String(), FromUserID: owner, ToUserID: &owner, ToHandle: username,
		ResourceID: &resID, ResourceType: strPtr("calendar"), Action: strPtr("read"), Message: msg, Instruction: &msg,
		Status: db.HopStatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	svc.Wake(owner)

	select {
	case got := <-parked:
		if !errors.Is(got.err, ErrBadDaemonAuth) || got.job != nil || got.ask != nil {
			t.Errorf("the old daemon's parked poll: job %+v, ask %+v, err %v; want nothing and ErrBadDaemonAuth", got.job, got.ask, got.err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the parked poll never returned")
	}
	if got, err := hops.GetByID(h.ID); err != nil || got.Status != db.HopStatusQueued {
		t.Fatalf("the job after the old poll: %+v %v; want it still queued", got, err)
	}
	d, err = svc.Authenticate(username, fresh.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if job, _, err := svc.NextJob(context.Background(), d, 0, false); err != nil || job == nil || job.HopID != h.ID {
		t.Errorf("the new daemon's poll: %+v, %v; want the job", job, err)
	}
}
