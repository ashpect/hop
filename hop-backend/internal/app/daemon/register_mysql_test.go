package daemon

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/crypto"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Registration against the test database, with the secrets sealed as on a
// server with ENCRYPTION_KEY set. Gated on TEST_DSN like the other MySQL
// tests; CI requires them to run.

// registeringUser returns the database and a new user with no receiver yet.
func registeringUser(t *testing.T) (*db.DB, string, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed registration test")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	id := uuid.New().String()
	username := "rg-" + id[:8]
	if _, err := database.Conn().Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?,?,?,?,?)`,
		id, username, "Register Test", username+"@example.test", "x"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		database.Conn().Exec(`DELETE FROM daemons WHERE user_id = ?`, id)
		database.Conn().Exec(`DELETE FROM users WHERE id = ?`, id)
	})
	return database, id, username
}

// sealing is a cipher whose test key is 32 bytes of b.
func sealing(t *testing.T, b byte) *crypto.Cipher {
	t.Helper()
	c, err := crypto.New(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// After ENCRYPTION_KEY changes, the stored secret cannot be opened. The
// poll's check then fails on the server's side (a 500, not a 401), and a new
// registration replaces the row, so the receiver works again with the new
// key (hop init and hop_setup both register this way).
func TestARegistrationReplacesASecretSealedWithAnotherKey(t *testing.T) {
	database, owner, username := registeringUser(t)
	users := repository.NewUserRepository(database)
	service := func(key byte) *DaemonService {
		return NewDaemonService(repository.NewDaemonRepository(database, sealing(t, key)), users, nil, nil, false)
	}
	old, err := service(1).Register(owner, "", "", "", "", "", "pull")
	if err != nil {
		t.Fatal(err)
	}

	svc := service(2) // the server started again with another key
	if _, err := svc.Authenticate(username, old.Secret); err == nil || errors.Is(err, ErrBadDaemonAuth) {
		t.Errorf("a secret the server cannot open: %v; want a server error, not a 401", err)
	}
	reg, err := svc.Register(owner, "", "", "", "", "", "pull")
	if err != nil || reg.Status != "rotated" {
		t.Fatalf("a new registration over the unreadable one: %+v, %v; want it saved, rotated", reg, err)
	}
	if st, err := svc.Status(owner); err != nil || !st.Registered {
		t.Errorf("the registration after it: %+v, %v", st, err)
	}
	if _, err := svc.Authenticate(username, reg.Secret); err != nil {
		t.Errorf("the new secret: %v", err)
	}
}

// A value longer than its column is refused with a plain 400 before anything
// is stored: an endpoint over 2048 characters, or an inbound token over 300
// bytes. The longest values allowed are stored, the token sealed.
func TestARegistrationRefusesTooLongValuesWithA400(t *testing.T) {
	database, owner, username := registeringUser(t)
	h := NewDaemonHandler(NewDaemonService(repository.NewDaemonRepository(database, sealing(t, 1)),
		repository.NewUserRepository(database), nil, nil, false))
	const base = "https://example.com/"
	url := func(n int) string { return base + strings.Repeat("a", n-len(base)) }
	agent := func(token string) map[string]string {
		return map[string]string{"kind": "agent", "adapter": "openclaw", "endpoint_url": base, "inbound_token": token}
	}
	const longURL, longToken = "endpoint_url is too long (at most 2048 characters)\n", "inbound_token is too long (at most 300 bytes)\n"
	for _, tc := range []struct {
		name string
		body map[string]string
		code int
		text string // the 400's whole body
	}{
		{"the longest endpoint", map[string]string{"endpoint_url": url(2048)}, http.StatusOK, ""},
		{"an endpoint of 2049 characters", map[string]string{"endpoint_url": url(2049)}, http.StatusBadRequest, longURL},
		{"an endpoint of 2048 characters, 2148 bytes", map[string]string{"endpoint_url": url(1948) + strings.Repeat("é", 100)},
			http.StatusOK, ""},
		{"the longest token", agent(strings.Repeat("t", 300)), http.StatusOK, ""},
		{"a token of 301 bytes", agent(strings.Repeat("t", 301)), http.StatusBadRequest, longToken},
		{"a token too long for its column once sealed", agent(strings.Repeat("t", 400)), http.StatusBadRequest, longToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.body)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, "/api/v1/daemon", bytes.NewReader(b))
			r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: owner, Username: username}))
			w := httptest.NewRecorder()
			h.Daemon(w, r)
			if w.Code != tc.code || (tc.text != "" && w.Body.String() != tc.text) {
				t.Errorf("%d %q, want %d %q", w.Code, w.Body.String(), tc.code, tc.text)
			}
		})
	}
}
