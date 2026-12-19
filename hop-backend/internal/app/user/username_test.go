package user

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

func TestValidateUsernameShape(t *testing.T) {
	accept := map[string]string{
		"alice":                            "alice",
		"bob_the_builder":                  "bob_the_builder",
		"a-b-c":                            "a-b-c",
		"x9":                               "",     // too short — see reject below
		"  Dana  ":                         "dana", // trimmed + case-folded
		"MixedCase99":                      "mixedcase99",
		"abcdefghijklmnopqrstuvwxyz012345": "abcdefghijklmnopqrstuvwxyz012345", // 32 = max
	}
	for in, want := range accept {
		if want == "" {
			continue
		}
		got, err := ValidateUsername(in)
		if err != nil {
			t.Errorf("ValidateUsername(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ValidateUsername(%q) = %q, want %q", in, got, want)
		}
	}

	reject := []string{
		"", " ", "ab", "x9", // shorter than 3
		"abcdefghijklmnopqrstuvwxyz0123456", // 33 = one over
		"9alice", "_alice", "-alice",        // must start with a letter
		"al ice", "al.ice", "al@ice", "ali/ce", "ali\ncе",
		"café", "日本語",
	}
	for _, in := range reject {
		if got, err := ValidateUsername(in); !errors.Is(err, ErrUsernameShape) {
			t.Errorf("ValidateUsername(%q) = %q, %v — want ErrUsernameShape", in, got, err)
		}
	}
}

func TestValidateUsernameReserved(t *testing.T) {
	reserved := []string{
		"no_one", "no-one", "user", "users",
		"only", "group", "groups",
		"admin", "hop",
		"everyone", "nobody", "anyone", "all", "someone", "friends",
	}
	for _, name := range reserved {
		if _, err := ValidateUsername(name); !errors.Is(err, ErrUsernameReserved) {
			t.Errorf("ValidateUsername(%q): want ErrUsernameReserved, got %v", name, err)
		}
		if !UsernameReserved(strings.ToUpper(name)) {
			t.Errorf("UsernameReserved(%q) must be case-insensitive", name)
		}
	}

	// Ordinary names that merely resemble grammar words must still pass —
	// over-reserving would make the broker unusable.
	for _, ok := range []string{"alice", "dana", "babysitter", "kiddo", "guestbook", "adminstrator", "onlyfan", "allison", "friendship"} {
		if _, err := ValidateUsername(ok); err != nil {
			t.Errorf("ValidateUsername(%q) rejected: %v", ok, err)
		}
	}
}

// ---- registration path ----------------------------------------------------

type stubUserRepo struct {
	repository.UserRepository
	existing map[string]bool
	added    []*db.User
	err      error // the database fails every lookup by username
}

// GetUserByUsername finds an added account, or a name in existing, and
// answers a missing one with sql.ErrNoRows, as the real one does.
func (s *stubUserRepo) GetUserByUsername(username string) (*db.User, error) {
	if s.err != nil {
		return nil, s.err
	}
	for _, u := range s.added {
		if strings.EqualFold(u.Username, username) {
			return u, nil
		}
	}
	if s.existing[strings.ToLower(username)] {
		return &db.User{Username: username}, nil
	}
	return nil, sql.ErrNoRows
}

func (s *stubUserRepo) GetUserByGoogleSub(sub string) (*db.User, error) {
	for _, u := range s.added {
		if u.GoogleSub != "" && u.GoogleSub == sub {
			return u, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (s *stubUserRepo) AddUser(u *db.User) (*db.User, error) {
	stored := *u
	s.added = append(s.added, &stored)
	out := stored
	out.Password = ""
	return &out, nil
}

func newTestService() (*UserService, *stubUserRepo) {
	users := &stubUserRepo{existing: map[string]bool{}}
	return NewUserService(users, "s3cret", time.Hour), users
}

func TestRegisterAppliesUsernameValidation(t *testing.T) {
	svc, users := newTestService()

	if _, err := svc.CreateUser(createUserRequest{Username: "admin", Password: "pw"}); !errors.Is(err, ErrUsernameReserved) {
		t.Fatalf("reserved username registered: %v", err)
	}
	if _, err := svc.CreateUser(createUserRequest{Username: "no", Password: "pw"}); !errors.Is(err, ErrUsernameShape) {
		t.Fatalf("malformed username registered: %v", err)
	}
	if len(users.added) != 0 {
		t.Fatal("a rejected registration still wrote a user")
	}

	// The happy path stores the folded name.
	created, err := svc.CreateUser(createUserRequest{Username: "  Alice ", Name: "Alice", Email: "a@example.com", Password: "alice's password"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if created.Username != "alice" {
		t.Errorf("stored username %q, want the folded form", created.Username)
	}
	if users.added[0].GoogleSub != "" {
		t.Error("a password registration must not claim a Google account")
	}
	if users.added[0].Password == "" {
		t.Error("a password registration must store a hash")
	}
}

// Existing accounts are grandfathered: validation guards creation only, so a
// legacy name that would now be refused still logs in and still resolves.
func TestGrandfatheredUsernamesStillResolve(t *testing.T) {
	svc, users := newTestService()
	users.existing["admin"] = true

	if _, err := svc.GetUserByUsername("admin"); err != nil {
		t.Fatalf("a pre-existing reserved-name account must still resolve: %v", err)
	}
	// …but it can't be registered a second time.
	if _, err := svc.CreateUser(createUserRequest{Username: "admin", Password: "pw"}); !errors.Is(err, ErrUsernameReserved) {
		t.Fatalf("want ErrUsernameReserved, got %v", err)
	}
}

func TestRegisterHandlerReturns400WithTheRule(t *testing.T) {
	svc, _ := newTestService()
	h := NewUserHandler(svc)

	for _, username := range []string{"admin", "ab", "9x"} {
		body, _ := json.Marshal(map[string]string{"username": username, "password": "pw", "email": "e@x.com"})
		rec := httptest.NewRecorder()
		h.CreateUser(rec, httptest.NewRequest(http.MethodPost, "/api/v1/register", bytes.NewReader(body)))

		if rec.Code != http.StatusBadRequest {
			t.Errorf("username %q: status %d, want 400 (%s)", username, rec.Code, rec.Body.String())
		}
		if strings.TrimSpace(rec.Body.String()) == "" {
			t.Errorf("username %q: empty 400 body — the caller can't fix what it can't read", username)
		}
	}
}

// An account made with Google has no password. Any password typed for it,
// at /login and on the consent page, gets auth.ErrGoogleOnly, and no try is
// counted: twice auth.PasswordTries tries never turn into "too many".
func TestLoginSaysAGoogleAccountSignsInWithGoogle(t *testing.T) {
	svc, users := newTestService()
	sess, err := svc.CreateGoogleUser("google-sub-1", "a@example.com", "alice", "Alice")
	if err != nil {
		t.Fatalf("CreateGoogleUser: %v", err)
	}
	if sess.Token == "" {
		t.Fatal("no session token")
	}
	if got := users.added[0].Password; got != "" {
		t.Fatalf("an account made with Google stored a password hash %q", got)
	}

	for i := 0; i < 2*auth.PasswordTries; i++ {
		for _, pw := range []string{"", " ", "hunter2"} {
			if _, err := svc.Login(loginUserRequest{Username: "alice", Password: pw}, "192.0.2.1"); !errors.Is(err, auth.ErrGoogleOnly) {
				t.Fatalf("try %d, Login with %q: %v, want ErrGoogleOnly", i+1, pw, err)
			}
			if _, _, err := svc.VerifyPassword("alice", pw, "192.0.2.1"); !errors.Is(err, auth.ErrGoogleOnly) {
				t.Fatalf("try %d, VerifyPassword with %q: %v, want ErrGoogleOnly", i+1, pw, err)
			}
		}
	}
}

// The examples of the contract, and the numbers after a taken name.
func TestSuggestUsername(t *testing.T) {
	for email, want := range map[string]string{
		"Maya.Iyer+hop@gmail.com":          "maya-iyer",
		"1990john@x.org":                   "john",
		"ab@x.org":                         "ab2",
		"admin@x.org":                      "admin2",
		"1234@x.org":                       "",
		"o'brien_x@x.org":                  "obrien_x",
		"Zoë@x.org":                        "zo2", // the ë is dropped, and "zo" is too short
		strings.Repeat("a", 40) + "@x.org": strings.Repeat("a", 32),
	} {
		svc, _ := newTestService()
		if got, err := svc.SuggestUsername(email); err != nil || got != want {
			t.Errorf("SuggestUsername(%q) = %q, %v; want %q", email, got, err, want)
		}
	}

	svc, users := newTestService()
	users.existing["maya"] = true
	users.existing["maya2"] = true
	if got, _ := svc.SuggestUsername("maya@x.org"); got != "maya3" {
		t.Errorf("maya and maya2 taken: %q, want maya3", got)
	}
	long := strings.Repeat("b", 32)
	users.existing[long] = true
	if got, _ := svc.SuggestUsername(long + "@x.org"); got != strings.Repeat("b", 31)+"2" {
		t.Errorf("a long name taken: %q, want it cut to 31 and 2", got)
	}
	for _, n := range []string{"", "2", "3", "4", "5", "6", "7", "8", "9"} {
		users.existing["kim"+n] = true
	}
	if got, _ := svc.SuggestUsername("kim@x.org"); got != "" {
		t.Errorf("kim to kim9 taken: %q, want none", got)
	}
	users.err = errors.New("the database is gone")
	if got, err := svc.SuggestUsername("lee@x.org"); err == nil || got != "" {
		t.Errorf("with the database gone: %q, %v; want an error", got, err)
	}
}

// Belt and braces on the library itself: bcrypt must never treat an empty
// stored hash as a match, which is the property the explicit guard backs up.
func TestBcryptNeverMatchesAnEmptyHash(t *testing.T) {
	for _, pw := range []string{"", " ", "hunter2", "$2a$10$"} {
		if err := auth.CheckPassword("", pw); err == nil {
			t.Errorf("bcrypt matched password %q against an empty hash", pw)
		}
	}
}

// raceRepo is the database in a race of two sign ups: another account with
// the same email lands just before this one, and MySQL's 1062 names the email
// key, the first unique key it checks. otherSub is that account's Google
// account: the same one when the race is two swaps of one Google sign in.
type raceRepo struct {
	*stubUserRepo
	otherSub string
}

func (r raceRepo) AddUser(u *db.User) (*db.User, error) {
	other := *u
	other.Username, other.GoogleSub = "the-other", r.otherSub
	r.added = append(r.added, &other)
	return nil, &mysql.MySQLError{Number: 1062, Message: "Duplicate entry '" + u.Email + "' for key 'users.email'"}
}

// The swap that loses a race with the same Google account has ended (410),
// whatever key MySQL names; another account that took the email meanwhile is
// still "This email is already registered".
func TestAGoogleSignUpThatLosesARaceHasEnded(t *testing.T) {
	for otherSub, want := range map[string]error{"sub-1": ErrGoogleAccountExists, "sub-2": ErrEmailTaken, "": ErrEmailTaken} {
		svc := NewUserService(raceRepo{&stubUserRepo{existing: map[string]bool{}}, otherSub}, "s3cret", time.Hour)
		if _, err := svc.CreateGoogleUser("sub-1", "gina@example.test", "gina", "Gina Rao"); !errors.Is(err, want) {
			t.Errorf("the other account's Google account %q: %v, want %v", otherSub, err, want)
		}
	}
}
