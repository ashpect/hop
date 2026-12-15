package clerkauth

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// Google sign-up over the real user service and MySQL, with the fake Clerk
// issuer. Gated on TEST_DSN like the other MySQL-backed tests.

func mysqlHarness(t *testing.T) (*harness, *db.DB) {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed Google sign-up tests")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	if err := database.PopulateDefaultResources(); err != nil {
		t.Fatal(err)
	}
	h := &harness{issuer: newFakeIssuer(t)}
	users := user.NewUserService(repository.NewUserRepository(database), repository.NewResourceRepository(database), testJWTSecret, time.Hour)
	v := NewVerifier(Config{Issuer: h.issuer.issuer(), AuthorizedParties: []string{"http://localhost:5174"}})
	v.refreshInterval = 0
	h.handler = NewHandler(NewService(v, users, testJWTSecret))
	return h, database
}

// fresh is a name no earlier run used, and the cleanup of the account that
// takes it.
func fresh(t *testing.T, database *db.DB, prefix string) string {
	t.Helper()
	name := prefix + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	t.Cleanup(func() {
		database.Conn().Exec(`DELETE FROM resources WHERE owner_id IN (SELECT id FROM users WHERE username = ?)`, name)
		database.Conn().Exec(`DELETE FROM users WHERE username = ?`, name)
	})
	return name
}

// googleSignUp runs the web app's two calls: the Clerk token, then the
// username. email "" sends Clerk's default token, which has no email claim.
func googleSignUp(t *testing.T, h *harness, sub, username, email string) (int, map[string]any) {
	t.Helper()
	code, body := h.exchange(t, h.issuer.mint(t, func(c jwt.MapClaims, _ map[string]any) {
		c["sub"] = sub
		if email == "" {
			delete(c, "email")
		} else {
			c["email"] = email
		}
	}))
	// The messages print the error only: a success carries a ticket or a token.
	if code != http.StatusOK || body["needs_username"] != true {
		t.Fatalf("exchange for %s: status %d, error %v", sub, code, body["error"])
	}
	return h.complete(t, body["signup_token"].(string), username)
}

// Clerk's default token has no email. Each account without one stores no
// email, so the second such person gets an account too, not "username taken".
func TestASecondGoogleSignUpWithNoEmailGetsAnAccount(t *testing.T) {
	h, database := mysqlHarness(t)
	for i := 0; i < 2; i++ {
		name := fresh(t, database, "g")
		if code, body := googleSignUp(t, h, "user_"+name, name, ""); code != http.StatusOK || body["username"] != name {
			t.Fatalf("Google sign-up %d with no email: status %d, error %v", i+1, code, body["error"])
		}
	}
}

// A Google email that a password account already holds is refused with words
// about the email, not the free username.
func TestAGoogleEmailThatIsTakenSaysSo(t *testing.T) {
	h, database := mysqlHarness(t)
	owner := fresh(t, database, "p")
	email := owner + "@example.test"
	if _, err := repository.NewUserRepository(database).AddUser(&db.User{
		ID: uuid.NewString(), Username: owner, Name: "Pat", Email: email, Password: "x", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	name := fresh(t, database, "g")
	code, body := googleSignUp(t, h, "user_"+name, name, email)
	if code != http.StatusConflict || body["error"] != user.ErrEmailTaken.Error() {
		t.Fatalf("Google sign-up with a taken email: status %d, error %v; want 409 %q", code, body["error"], user.ErrEmailTaken)
	}
}
