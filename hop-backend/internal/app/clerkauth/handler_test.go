package clerkauth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// The account side is driven through the REAL user.UserService over in-memory
// repositories (same pattern as internal/app/resource's fakeRepo: embed the
// interface, override only what the path touches, panic on anything else).
// That is deliberate — it is what proves the Clerk signup reuses classic
// registration's provisioning instead of a parallel copy of it.

const testJWTSecret = "test-jwt-secret"

type fakeUserRepo struct {
	repository.UserRepository
	byUsername map[string]*db.User
	byClerkID  map[string]*db.User
	nextID     int
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{byUsername: map[string]*db.User{}, byClerkID: map[string]*db.User{}}
}

func (f *fakeUserRepo) AddUser(u *db.User) (*db.User, error) {
	f.nextID++
	stored := *u
	if stored.ID == "" {
		stored.ID = "user-id"
	}
	f.byUsername[strings.ToLower(stored.Username)] = &stored
	if stored.ClerkUserID != "" {
		f.byClerkID[stored.ClerkUserID] = &stored
	}
	out := stored
	out.Password = ""
	return &out, nil
}

func (f *fakeUserRepo) GetUserByUsername(username string) (*db.User, error) {
	if u, ok := f.byUsername[strings.ToLower(username)]; ok {
		return u, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeUserRepo) GetUserByClerkID(clerkUserID string) (*db.User, error) {
	if u, ok := f.byClerkID[clerkUserID]; ok {
		return u, nil
	}
	return nil, repository.ErrNotFound
}

// fakeResourceRepo records that provisioning happened.
type fakeResourceRepo struct {
	repository.ResourceRepository
	provisioned []string
}

func (f *fakeResourceRepo) EnsureDefaultResources(ownerID string) error {
	f.provisioned = append(f.provisioned, ownerID)
	return nil
}

type harness struct {
	issuer    *fakeIssuer
	users     *fakeUserRepo
	resources *fakeResourceRepo
	handler   *Handler
}

func newHarness(t *testing.T, configured bool) *harness {
	t.Helper()
	h := &harness{
		issuer:    newFakeIssuer(t),
		users:     newFakeUserRepo(),
		resources: &fakeResourceRepo{},
	}
	userSvc := user.NewUserService(h.users, h.resources, testJWTSecret, time.Hour)

	cfg := Config{}
	if configured {
		cfg = Config{Issuer: h.issuer.issuer(), AuthorizedParties: []string{"http://localhost:5174"}}
	}
	verifier := NewVerifier(cfg)
	verifier.refreshInterval = 0
	h.handler = NewHandler(NewService(verifier, userSvc, testJWTSecret))
	return h
}

func (h *harness) post(t *testing.T, handler http.HandlerFunc, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/clerk", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	handler(rec, req)

	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("response is not JSON: %q", rec.Body.String())
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type: %q", ct)
	}
	return rec.Code, out
}

func (h *harness) exchange(t *testing.T, token string) (int, map[string]any) {
	return h.post(t, h.handler.Exchange, map[string]string{"clerk_token": token})
}

func (h *harness) complete(t *testing.T, signupToken, username string) (int, map[string]any) {
	return h.post(t, h.handler.Complete, map[string]string{"signup_token": signupToken, "username": username})
}

// assertSession checks the /login response shape and that the hop token it
// carries is a real session token for the named user.
func assertSession(t *testing.T, body map[string]any, wantUsername string) {
	t.Helper()
	for _, k := range []string{"id", "username", "name", "email", "token"} {
		if _, ok := body[k]; !ok {
			t.Fatalf("session response missing %q: %v", k, body)
		}
	}
	if body["username"] != wantUsername {
		t.Errorf("username: got %v want %q", body["username"], wantUsername)
	}
	if body["needs_username"] != nil || body["signup_token"] != nil {
		t.Errorf("a signed-in response must not carry signup fields: %v", body)
	}
	id, err := auth.ParseToken(body["token"].(string), testJWTSecret)
	if err != nil {
		t.Fatalf("the hop token must be a usable session token: %v", err)
	}
	if id.Username != wantUsername || id.UserID != body["id"] {
		t.Errorf("token identity %+v does not match body %v", id, body)
	}
}

func TestExchangeSignsInLinkedAccount(t *testing.T) {
	h := newHarness(t, true)
	h.users.byClerkID["user_clerk_123"] = &db.User{
		ID: "u-1", Username: "dana", Name: "Dana", Email: "dana@example.com",
		ClerkUserID: "user_clerk_123",
	}

	code, body := h.exchange(t, h.issuer.mint(t))
	if code != http.StatusOK {
		t.Fatalf("status %d: %v", code, body)
	}
	assertSession(t, body, "dana")
	if len(h.resources.provisioned) != 0 {
		t.Error("signing an existing account in must not re-provision it")
	}
}

func TestNeedsUsernameFlowEndToEnd(t *testing.T) {
	h := newHarness(t, true)
	clerkToken := h.issuer.mint(t)

	// 1. Exchange: no account linked yet → the ticket, and nothing else.
	code, body := h.exchange(t, clerkToken)
	if code != http.StatusOK {
		t.Fatalf("exchange status %d: %v", code, body)
	}
	if body["needs_username"] != true {
		t.Fatalf("want needs_username, got %v", body)
	}
	ticket, _ := body["signup_token"].(string)
	if ticket == "" {
		t.Fatal("no signup_token")
	}
	if body["token"] != nil || body["id"] != nil {
		t.Errorf("the signup response must not carry a session: %v", body)
	}

	// 2. Complete: the account appears, signed in.
	code, body = h.complete(t, ticket, "alice")
	if code != http.StatusOK {
		t.Fatalf("complete status %d: %v", code, body)
	}
	assertSession(t, body, "alice")
	if body["email"] != testEmail {
		t.Errorf("email must come from the ticket, got %v", body["email"])
	}

	// 3. The account is passwordless, linked, and fully provisioned — the
	//    same provisioning classic registration performs.
	created := h.users.byUsername["alice"]
	if created == nil {
		t.Fatal("no user stored")
	}
	if created.Password != "" {
		t.Error("a Clerk account must be stored without a password")
	}
	if created.ClerkUserID != "user_clerk_123" {
		t.Errorf("clerk_user_id: %q", created.ClerkUserID)
	}
	if len(h.resources.provisioned) != 1 || h.resources.provisioned[0] != created.ID {
		t.Errorf("default resources not provisioned: %v", h.resources.provisioned)
	}

	// 4. A later exchange with the same Clerk identity now signs straight in.
	code, body = h.exchange(t, h.issuer.mint(t))
	if code != http.StatusOK {
		t.Fatalf("second exchange status %d: %v", code, body)
	}
	assertSession(t, body, "alice")
}

func TestCompleteReplayIsRejected(t *testing.T) {
	h := newHarness(t, true)
	_, body := h.exchange(t, h.issuer.mint(t))
	ticket := body["signup_token"].(string)

	if code, b := h.complete(t, ticket, "alice"); code != http.StatusOK {
		t.Fatalf("first complete: %d %v", code, b)
	}
	// Same ticket again: the Clerk identity is already linked. A second
	// account for one Google login is the thing that must not happen.
	code, b := h.complete(t, ticket, "alice2")
	if code != http.StatusConflict {
		t.Fatalf("replay status %d: %v", code, b)
	}
	if _, exists := h.users.byUsername["alice2"]; exists {
		t.Error("replay created a second account")
	}
}

func TestCompleteRejectsBadTickets(t *testing.T) {
	h := newHarness(t, true)

	expired := signedTicket(t, testJWTSecret, jwt.MapClaims{
		"purpose": SignupPurpose,
		"sub":     "user_clerk_123",
		"exp":     time.Now().Add(-time.Minute).Unix(),
	})
	forged := signedTicket(t, "some-other-secret", jwt.MapClaims{
		"purpose": SignupPurpose,
		"sub":     "user_clerk_123",
		"exp":     time.Now().Add(time.Hour).Unix(),
	})
	noPurpose := signedTicket(t, testJWTSecret, jwt.MapClaims{
		"sub": "user_clerk_123",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	wrongPurpose := signedTicket(t, testJWTSecret, jwt.MapClaims{
		"purpose": "password-reset",
		"sub":     "user_clerk_123",
		"exp":     time.Now().Add(time.Hour).Unix(),
	})
	// A genuine hop web session presented as a signup ticket: the other half
	// of the purpose separation.
	session, err := auth.GenerateToken("u-1", "dana", testJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ name, ticket string }{
		{"expired", expired},
		{"forged with another secret", forged},
		{"no purpose claim", noPurpose},
		{"wrong purpose", wrongPurpose},
		{"a web session token", session},
		{"empty", ""},
		{"garbage", "not.a.jwt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := h.complete(t, tc.ticket, "alice")
			if code != http.StatusUnauthorized {
				t.Fatalf("status %d: %v", code, body)
			}
			if len(h.users.byUsername) != 0 {
				t.Fatal("an account was created from a bad ticket")
			}
		})
	}
}

// The signup ticket must be worthless as a session credential: auth.ParseToken
// is exactly what the AuthHandler middleware calls, so this is the guard that
// keeps a ticket out of every protected endpoint.
func TestSignupTicketIsNotASession(t *testing.T) {
	h := newHarness(t, true)
	_, body := h.exchange(t, h.issuer.mint(t))
	ticket := body["signup_token"].(string)

	if id, err := auth.ParseToken(ticket, testJWTSecret); err == nil {
		t.Fatalf("a signup ticket authenticated as %+v", id)
	}

	// Even a ticket that ALSO carries a hop user id must be refused — the
	// purpose claim alone has to be disqualifying.
	loaded := signedTicket(t, testJWTSecret, jwt.MapClaims{
		"purpose":  SignupPurpose,
		"uid":      "u-1",
		"username": "dana",
		"sub":      "user_clerk_123",
		"exp":      time.Now().Add(time.Hour).Unix(),
	})
	if id, err := auth.ParseToken(loaded, testJWTSecret); err == nil {
		t.Fatalf("a purpose-stamped token with a uid authenticated as %+v", id)
	}
}

func TestCompleteValidatesUsername(t *testing.T) {
	h := newHarness(t, true)
	h.users.byUsername["taken"] = &db.User{ID: "u-9", Username: "taken"}

	for _, tc := range []struct {
		username string
		want     int
	}{
		{"ab", http.StatusBadRequest},     // too short
		{"9alice", http.StatusBadRequest}, // must start with a letter
		{"al ice", http.StatusBadRequest}, // no spaces
		{"al.ice", http.StatusBadRequest}, // no dots
		{"", http.StatusBadRequest},       // empty
		{"admin", http.StatusBadRequest},  // platform word
		{"taken", http.StatusConflict},    // already registered
		{"legit-name", http.StatusOK},     // fine
	} {
		t.Run(tc.username, func(t *testing.T) {
			_, body := h.exchange(t, h.issuer.mint(t, func(c jwt.MapClaims, _ map[string]any) {
				c["sub"] = "user_clerk_" + tc.username // a fresh identity per case
			}))
			ticket, _ := body["signup_token"].(string)
			if ticket == "" {
				t.Fatalf("no ticket: %v", body)
			}
			code, out := h.complete(t, ticket, tc.username)
			if code != tc.want {
				t.Fatalf("status %d (want %d): %v", code, tc.want, out)
			}
			if code == http.StatusBadRequest {
				if msg, _ := out["error"].(string); msg == "" {
					t.Error("a 400 must explain the rule")
				}
			}
		})
	}
}

// A display name from single sign-on is cleaned with the name rule, not
// refused: one that breaks it leaves the account with no display name, and
// the session still carries "name", as /login does.
func TestCompleteCleansTheName(t *testing.T) {
	for name, want := range map[string]string{"  Maya   D’Souza ": "Maya D'Souza", "Maya [[2026-11-24T12:30:00Z]]": ""} {
		h := newHarness(t, true)
		_, body := h.exchange(t, h.issuer.mint(t))
		code, out := h.post(t, h.handler.Complete, map[string]string{"signup_token": body["signup_token"].(string), "username": "maya", "name": name})
		if code != http.StatusOK || out["name"] != want || h.users.byUsername["maya"].Name != want {
			t.Errorf("%q: %d %v, want the name %q", name, code, out, want)
		}
		assertSession(t, out, "maya")
	}
}

// Uppercase input is normalized rather than refused: uniqueness is
// case-insensitive anyway, so "Alice" simply becomes "alice".
func TestCompleteFoldsUsernameCase(t *testing.T) {
	h := newHarness(t, true)
	_, body := h.exchange(t, h.issuer.mint(t))
	code, out := h.complete(t, body["signup_token"].(string), "  Alice  ")
	if code != http.StatusOK {
		t.Fatalf("status %d: %v", code, out)
	}
	assertSession(t, out, "alice")
}

func TestEndpointsAre501WhenUnconfigured(t *testing.T) {
	h := newHarness(t, false)

	code, body := h.exchange(t, h.issuer.mint(t))
	if code != http.StatusNotImplemented {
		t.Fatalf("exchange status %d: %v", code, body)
	}
	if body["error"] != ErrNotConfigured.Error() {
		t.Errorf("error body: %v", body)
	}
	if code, body := h.complete(t, "anything", "alice"); code != http.StatusNotImplemented {
		t.Fatalf("complete status %d: %v", code, body)
	}
}

func TestInvalidClerkTokenIs401(t *testing.T) {
	h := newHarness(t, true)
	code, body := h.exchange(t, h.issuer.mint(t, func(c jwt.MapClaims, _ map[string]any) {
		c["iss"] = "https://evil.example.com"
	}))
	if code != http.StatusUnauthorized {
		t.Fatalf("status %d: %v", code, body)
	}
	// The reason stays in the log; the caller learns only that it failed.
	if body["error"] != ErrInvalidToken.Error() {
		t.Errorf("error body leaks detail or is wrong: %v", body)
	}
}

func TestMalformedBodies(t *testing.T) {
	h := newHarness(t, true)
	for _, hf := range []http.HandlerFunc{h.handler.Exchange, h.handler.Complete} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/clerk", strings.NewReader("{oops"))
		rec := httptest.NewRecorder()
		hf(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status %d for a malformed body", rec.Code)
		}
	}
}

// A Clerk account has no password, so the password login path must never let
// anyone in — with an empty password or any other.
func TestPasswordLoginCannotEnterAClerkAccount(t *testing.T) {
	h := newHarness(t, true)
	_, body := h.exchange(t, h.issuer.mint(t))
	if code, out := h.complete(t, body["signup_token"].(string), "alice"); code != http.StatusOK {
		t.Fatalf("complete: %d %v", code, out)
	}

	svc := user.NewUserService(h.users, h.resources, testJWTSecret, time.Hour)
	for _, pw := range []string{"", " ", "password", "$2a$10$"} {
		if _, _, err := svc.VerifyPassword("alice", pw, "192.0.2.1"); err == nil {
			t.Fatalf("password %q authenticated a passwordless account", pw)
		}
	}
}

func signedTicket(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}
