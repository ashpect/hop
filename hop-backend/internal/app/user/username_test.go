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

func (s *stubUserRepo) GetUserByClerkID(clerkUserID string) (*db.User, error) {
	for _, u := range s.added {
		if u.ClerkUserID != "" && u.ClerkUserID == clerkUserID {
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

type stubResourceRepo struct {
	repository.ResourceRepository
	provisioned []string
}

func (s *stubResourceRepo) EnsureDefaultResources(ownerID string) error {
	s.provisioned = append(s.provisioned, ownerID)
	return nil
}

func newTestService() (*UserService, *stubUserRepo, *stubResourceRepo) {
	users := &stubUserRepo{existing: map[string]bool{}}
	resources := &stubResourceRepo{}
	return NewUserService(users, resources, "s3cret", time.Hour), users, resources
}

func TestRegisterAppliesUsernameValidation(t *testing.T) {
	svc, users, resources := newTestService()

	if _, err := svc.CreateUser(createUserRequest{Username: "admin", Password: "pw"}); !errors.Is(err, ErrUsernameReserved) {
		t.Fatalf("reserved username registered: %v", err)
	}
	if _, err := svc.CreateUser(createUserRequest{Username: "no", Password: "pw"}); !errors.Is(err, ErrUsernameShape) {
		t.Fatalf("malformed username registered: %v", err)
	}
	if len(users.added) != 0 {
		t.Fatal("a rejected registration still wrote a user")
	}

	// The happy path stores the folded name and provisions the account
	// through the shared path.
	created, err := svc.CreateUser(createUserRequest{Username: "  Alice ", Name: "Alice", Email: "a@example.com", Password: "alice's password"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if created.Username != "alice" {
		t.Errorf("stored username %q, want the folded form", created.Username)
	}
	if users.added[0].ClerkUserID != "" {
		t.Error("a password registration must not claim a Clerk identity")
	}
	if users.added[0].Password == "" {
		t.Error("a password registration must store a hash")
	}
	if len(resources.provisioned) != 1 {
		t.Errorf("provisioning: resources=%v", resources.provisioned)
	}
}

// Existing accounts are grandfathered: validation guards creation only, so a
// legacy name that would now be refused still logs in and still resolves.
func TestGrandfatheredUsernamesStillResolve(t *testing.T) {
	svc, users, _ := newTestService()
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
	svc, _, _ := newTestService()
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

// Passwordless (Clerk-created) accounts must be unreachable through the
// password paths, whatever password is presented.
func TestLoginRejectsPasswordlessAccounts(t *testing.T) {
	svc, users, _ := newTestService()
	sess, err := svc.CreateClerkUser("user_clerk_1", "a@example.com", "alice", "Alice")
	if err != nil {
		t.Fatalf("CreateClerkUser: %v", err)
	}
	if sess.Token == "" {
		t.Fatal("no session token")
	}
	if got := users.added[0].Password; got != "" {
		t.Fatalf("a Clerk account stored a password hash %q", got)
	}

	for _, pw := range []string{"", " ", "hunter2"} {
		if _, err := svc.Login(loginUserRequest{Username: "alice", Password: pw}, "192.0.2.1"); err == nil {
			t.Errorf("Login succeeded with password %q on a passwordless account", pw)
		}
		if _, _, err := svc.VerifyPassword("alice", pw, "192.0.2.1"); err == nil {
			t.Errorf("VerifyPassword succeeded with %q on a passwordless account", pw)
		}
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
