package user

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
)

// withPassword adds an account whose password is pw, hashed at bcrypt's
// lowest cost so the tests stay fast.
func (s *stubUserRepo) withPassword(t *testing.T, username, pw string) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	s.added = append(s.added, &db.User{ID: username + "-id", Username: username, Password: string(hash)})
}

func post(handler http.HandlerFunc, path string, body map[string]string) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)))
	return rec
}

func login(h *UserHandler, username, pw string) *httptest.ResponseRecorder {
	return post(h.LoginUser, "/api/v1/login", map[string]string{"username": username, "password": pw})
}

// The client addresses of the password tests. httptest gives every request
// the stranger's, so login sends from there.
const stranger, owner = "192.0.2.1", "198.51.100.7"

// loginFrom is login from the client address addr.
func loginFrom(h *UserHandler, addr, username, pw string) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(map[string]string{"username": username, "password": pw})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/login", bytes.NewReader(raw))
	req.RemoteAddr = addr + ":4711"
	rec := httptest.NewRecorder()
	h.LoginUser(rec, req)
	return rec
}

// Sign-up takes a password of 8 characters up to 72 bytes, bcrypt's limit,
// that is not the username or a common one, and an email that is an address
// and fits its column, or none. Anything else is a 400 that says the rule, and
// nothing is stored.
func TestSignUpRefusesAPasswordOrEmailOutsideTheRule(t *testing.T) {
	signUp := func(pw, email string) (*httptest.ResponseRecorder, *stubUserRepo) {
		svc, users := newTestService()
		return post(NewUserHandler(svc).CreateUser, "/api/v1/register", map[string]string{
			"username": "alice-2026", "name": "Alice", "email": email, "password": pw,
		}), users
	}
	for _, c := range []struct{ pw, email, want string }{
		{"", "a@example.com", ErrPasswordTooShort.Error()},
		{"seven77", "a@example.com", ErrPasswordTooShort.Error()},
		{"ééééééé", "a@example.com", ErrPasswordTooShort.Error()}, // 7 letters, 14 bytes
		{strings.Repeat("a", 73), "a@example.com", ErrPasswordTooLong.Error()},
		{strings.Repeat("é", 37), "a@example.com", ErrPasswordTooLong.Error()}, // 37 letters, 74 bytes
		{"password", "a@example.com", ErrPasswordEasy.Error()},
		{"QWERTY123", "a@example.com", ErrPasswordEasy.Error()},
		{"Alice-2026", "a@example.com", ErrPasswordEasy.Error()}, // the username
		{"eight888", strings.Repeat("e", 244) + "@example.com", ErrEmailTooLong.Error()},
		{"eight888", "not-an-email", ErrEmailShape.Error()},
		{"eight888", "a@b.c\r\nBcc: x@y.z", ErrEmailShape.Error()},
		{"eight888", "Maya <m@x.org>", ErrEmailShape.Error()},
		{"eight888", "<m@x.org>", ErrEmailShape.Error()},
	} {
		rec, users := signUp(c.pw, c.email)
		if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != c.want || len(users.added) != 0 {
			t.Errorf("password %q, email %q: %d %q, %d stored; want 400 %q",
				c.pw, c.email, rec.Code, rec.Body, len(users.added), c.want)
		}
	}
	for _, c := range []struct{ pw, email string }{
		{"eight888", "a@example.com"},
		{"éééééééé", "a@example.com"},
		{strings.Repeat("a", 72), strings.Repeat("e", 243) + "@example.com"}, // 255 characters
		{"eight888", ""},
		{"eight888", " o'brien@example.com "}, // stored trimmed
	} {
		if rec, users := signUp(c.pw, c.email); rec.Code != http.StatusCreated || len(users.added) != 1 || users.added[0].Email != strings.TrimSpace(c.email) {
			t.Errorf("password %q, email %q: %d %q", c.pw, c.email, rec.Code, rec.Body)
		}
	}
}

// Login says "User not found" only when no account has the name. The name is
// trimmed, as sign-up trims it. A lookup that fails is a 500 "internal error"
// that carries no database text.
func TestLoginSaysUserNotFoundOnlyForAMissingUser(t *testing.T) {
	svc, users := newTestService()
	users.withPassword(t, "dana", "dana's password")
	h := NewUserHandler(svc)

	// The messages print no body: a success would carry a session token.
	for _, c := range []struct {
		username, pw string
		status       int
		body         string
	}{
		{"nobody-here", "whatever1", http.StatusNotFound, "User not found"},
		{"dana", "not her password", http.StatusUnauthorized, "Invalid password"},
		{"dana", "dana's password", http.StatusOK, ""},
		{"  dana ", "dana's password", http.StatusOK, ""},
	} {
		rec := login(h, c.username, c.pw)
		if rec.Code != c.status || (c.body != "" && strings.TrimSpace(rec.Body.String()) != c.body) {
			t.Errorf("%s: status %d, want %d %q", c.username, rec.Code, c.status, c.body)
		}
	}

	users.err = errors.New("dial tcp 10.0.0.5:3306: connect: connection refused")
	rec := login(h, "dana", "dana's password")
	if rec.Code != http.StatusInternalServerError || strings.TrimSpace(rec.Body.String()) != "internal error" {
		t.Errorf("database down: %d %q, want 500 %q", rec.Code, rec.Body, "internal error")
	}
}

// After auth.PasswordTries wrong passwords from one address, the account's
// password sign-in from that address is refused, the right password too,
// before bcrypt runs: /login answers 429 with the one sentence. security-1: the count is per account and address, so a stranger
// who knows the username, and keeps trying, shuts out only their own address.
// The owner gets in from another, and that does not open the stranger's.
func TestTooManyWrongPasswordsAreRefused(t *testing.T) {
	svc, users := newTestService()
	users.withPassword(t, "dana", "dana's password")
	users.withPassword(t, "sam", "sam's password")
	h := NewUserHandler(svc)

	for i := 0; i < auth.PasswordTries; i++ {
		name := []string{"dana", "DANA"}[i%2] // one account, in any case
		if _, err := svc.Login(loginUserRequest{Username: name, Password: "wrong guess"}, stranger); !errors.Is(err, auth.ErrWrongPassword) {
			t.Fatalf("wrong password %d: %v", i+1, err)
		}
	}
	for i := 0; i < 2*auth.AccountPasswordTries; i++ {
		if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "wrong guess"}, stranger); !errors.Is(err, auth.ErrTooManyPasswords) {
			t.Fatalf("a try from the shut address: %v", err)
		}
	}

	// The messages print no body: a success would carry a session token.
	rec := login(h, "dana", "dana's password")
	if rec.Code != http.StatusTooManyRequests || strings.TrimSpace(rec.Body.String()) != auth.TooManyPasswords {
		t.Errorf("the right password after %d wrong ones: status %d, want 429 %q", auth.PasswordTries, rec.Code, auth.TooManyPasswords)
	}
	if rec := loginFrom(h, owner, "dana", "dana's password"); rec.Code != http.StatusOK {
		t.Errorf("the right password from another address: status %d", rec.Code)
	}
	if rec := login(h, "dana", "dana's password"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("the stranger's address after the owner got in: status %d, want 429", rec.Code)
	}
	if rec := login(h, "sam", "sam's password"); rec.Code != http.StatusOK {
		t.Errorf("another account from the shut address: status %d", rec.Code)
	}
}

// Wrong passwords spread over many addresses stay bounded: after
// auth.AccountPasswordTries of them for one account, the account's password
// sign-in is refused from every address that never signed in to it, the right
// password too. Another account is not touched.
func TestWrongPasswordsFromManyAddressesShutTheAccount(t *testing.T) {
	svc, users := newTestService()
	users.withPassword(t, "dana", "dana's password")
	users.withPassword(t, "sam", "sam's password")
	for i := 0; i < auth.AccountPasswordTries; i++ {
		addr := fmt.Sprint("203.0.113.", i/auth.PasswordTries) // as many as each address may send
		if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "a guess"}, addr); !errors.Is(err, auth.ErrWrongPassword) {
			t.Fatalf("wrong password %d, from %s: %v", i+1, addr, err)
		}
	}
	if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "dana's password"}, owner); !errors.Is(err, auth.ErrTooManyPasswords) {
		t.Errorf("the right password from a new address: %v, want ErrTooManyPasswords", err)
	}
	if _, err := svc.Login(loginUserRequest{Username: "sam", Password: "sam's password"}, "203.0.113.0"); err != nil {
		t.Errorf("another account: %v", err)
	}
}

// Strangers at many addresses shut the account for new addresses only: one
// that signed in to it before answers to its own count (F-003). Its sign in
// does not hand the strangers their tries back.
func TestStrangersCannotShutOutAnAddressThatSignedIn(t *testing.T) {
	svc, users := newTestService()
	users.withPassword(t, "dana", "dana's password")
	try := func(what, addr, pw string, want error) {
		t.Helper()
		if _, err := svc.Login(loginUserRequest{Username: "dana", Password: pw}, addr); !errors.Is(err, want) {
			t.Fatalf("%s: %v, want %v", what, err, want)
		}
	}
	try("the owner's first sign in", owner, "dana's password", nil)
	for i := 0; i < auth.AccountPasswordTries; i++ {
		try("a stranger's guess", fmt.Sprint("203.0.113.", i/auth.PasswordTries), "a guess", auth.ErrWrongPassword)
	}
	try("a new address while strangers keep trying", "198.18.0.9", "dana's password", auth.ErrTooManyPasswords)
	try("the owner's address", owner, "dana's password", nil)
	try("a new address after the owner got in", "198.18.0.9", "dana's password", auth.ErrTooManyPasswords)

	for i := 0; i < auth.PasswordTries; i++ {
		try("a wrong one from the owner's address", owner, "typo", auth.ErrWrongPassword)
	}
	try("the owner's address after its own ten", owner, "dana's password", auth.ErrTooManyPasswords)
}

// Wrong passwords sent at the same moment cannot pass the limit: each try is
// counted before bcrypt runs, so at most auth.PasswordTries of them run it.
func TestWrongPasswordsAtOnceRunBcryptTenTimesAtMost(t *testing.T) {
	svc, users := newTestService()
	users.withPassword(t, "dana", "dana's password")
	var wrong, refused atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch _, err := svc.Login(loginUserRequest{Username: "dana", Password: "a guess"}, stranger); {
			case errors.Is(err, auth.ErrWrongPassword):
				wrong.Add(1)
			case errors.Is(err, auth.ErrTooManyPasswords):
				refused.Add(1)
			}
		}()
	}
	wg.Wait()
	if wrong.Load() != auth.PasswordTries || refused.Load() != 100-auth.PasswordTries {
		t.Fatalf("100 wrong passwords at once: %d checked, %d refused; want %d and %d",
			wrong.Load(), refused.Load(), auth.PasswordTries, 100-auth.PasswordTries)
	}
}

// A right password clears the count, so a person who mistypes now and then is
// never locked out.
func TestARightPasswordClearsTheCount(t *testing.T) {
	svc, users := newTestService()
	users.withPassword(t, "dana", "dana's password")
	for round := 0; round < 3; round++ {
		for i := 0; i < auth.PasswordTries-1; i++ {
			if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "typo"}, owner); !errors.Is(err, auth.ErrWrongPassword) {
				t.Fatalf("round %d, wrong password %d: %v", round, i+1, err)
			}
		}
		if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "dana's password"}, owner); err != nil {
			t.Fatalf("round %d: the right password: %v", round, err)
		}
	}
}

// A right password from a new address clears the account's count too, so wrong tries spread over
// many addresses before it are forgiven: they and the ones after it do not
// add up to auth.AccountPasswordTries.
func TestARightPasswordClearsTheAccountsCount(t *testing.T) {
	svc, users := newTestService()
	users.withPassword(t, "dana", "dana's password")
	wrong := func(addr string) {
		t.Helper()
		if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "a guess"}, addr); !errors.Is(err, auth.ErrWrongPassword) {
			t.Fatalf("a wrong password from %s: %v", addr, err)
		}
	}
	for i := 0; i < auth.AccountPasswordTries-auth.PasswordTries; i++ { // 9 from each of 10 addresses
		wrong(fmt.Sprint("203.0.113.", i/(auth.PasswordTries-1)))
	}
	if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "dana's password"}, owner); err != nil {
		t.Fatalf("the right password: %v", err)
	}
	for i := 0; i < auth.PasswordTries; i++ { // from 2 new addresses
		wrong(fmt.Sprint("198.18.0.", i%2))
	}
	if _, err := svc.Login(loginUserRequest{Username: "dana", Password: "dana's password"}, "198.18.0.9"); err != nil {
		t.Errorf("the right password from a new address: %v", err)
	}
}
