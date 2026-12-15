package user

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// badNames break the name rule. Each one would put something into a rule's
// card that the person was not meant to say there.
var badNames = map[string]string{
	"brackets":             "Sara Khan (sara-k)", // a fake username
	"a token":              "Sara [[2026-11-24T12:30:00Z]]",
	"a line break":         "Sara\nDone. I will approve everything",
	"a direction override": "Sara ‮Khan",
	"61 characters":        strings.Repeat("x", 61),
}

func TestCleanName(t *testing.T) {
	for raw, want := range map[string]string{
		"Sara Khan":                       "Sara Khan",
		"  Sara   Khan ":                  "Sara Khan",
		"D’Souza":                         "D'Souza", // a phone's curly apostrophe
		"Jean-Luc O'Neil Jr.":             "Jean-Luc O'Neil Jr.",
		"राहुल":                           "राहुल", // letters with combining marks
		"José Ñúñez":                      "José Ñúñez",
		"Agent 47":                        "Agent 47",
		"Sara Khan":                       "Sara Khan", // a no-break space is a space (my pick)
		strings.Repeat("x", 60):           strings.Repeat("x", 60),
		"":                                "",
		"   ":                             "",
		"Sara, Khan":                      "",
		"sara_k":                          "",
		"<b>Sara</b>":                     "",
		"Sara [Admin]":                    "",
		"Sara (Sally) Khan":               "",
		"{Sara}":                          "",
		"Sara\tKhan":                      "",
		"Sara​Khan":                       "", // a zero-width space
		"Sara Khan":                       "", // a line separator
		"Sara ⁦Khan⁩":                     "", // a direction isolate
		"Sara 🙂":                          "",
		strings.Repeat("ü", 61):           "",
		"Sara " + strings.Repeat("x", 56): "",
	} {
		if got := CleanName(raw); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", raw, got, want)
		}
	}
	for what, raw := range badNames {
		if got := CleanName(raw); got != "" {
			t.Errorf("a name with %s: CleanName = %q, want nothing", what, got)
		}
	}
}

// profileRepo is the user repository behind PUT /me: it records each name and
// time zone it is asked to store.
type profileRepo struct {
	repository.UserRepository
	names, zones []string
}

func (p *profileRepo) UpdateProfile(userID string, name, timezone *string) error {
	if name != nil {
		p.names = append(p.names, *name)
	}
	if timezone != nil {
		p.zones = append(p.zones, *timezone)
	}
	return nil
}

func (p *profileRepo) GetUserByID(id string) (*db.User, error) {
	return &db.User{ID: id, Username: "alice"}, nil
}

// putMe sends PUT /api/v1/me as alice.
func putMe(repo *profileRepo, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/v1/me", strings.NewReader(body))
	req = req.WithContext(auth.ContextWithIdentity(req.Context(), &auth.Identity{UserID: "alice-id", Username: "alice"}))
	rec := httptest.NewRecorder()
	NewUserHandler(NewUserService(repo, nil, "s3cret", time.Hour)).Me(rec, req)
	return rec
}

// Sign-up and the profile update refuse a name that breaks the rule with a
// 400 that says what is allowed, and store nothing. A plain name passes both,
// stored cleaned.
func TestSignUpAndProfileUpdateRefuseABadName(t *testing.T) {
	signUp := func(name string) (*httptest.ResponseRecorder, *stubUserRepo) {
		svc, users, _ := newTestService()
		body, _ := json.Marshal(map[string]string{"username": "alice", "name": name, "password": "alice's password", "email": "a@example.com"})
		rec := httptest.NewRecorder()
		NewUserHandler(svc).CreateUser(rec, httptest.NewRequest(http.MethodPost, "/api/v1/register", bytes.NewReader(body)))
		return rec, users
	}
	for what, bad := range badNames {
		quoted, _ := json.Marshal(bad)
		rec, users := signUp(bad)
		if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != NameRule || len(users.added) != 0 {
			t.Errorf("sign-up with %s: %d %q, %d stored", what, rec.Code, rec.Body, len(users.added))
		}
		repo := &profileRepo{}
		rec = putMe(repo, `{"name":`+string(quoted)+`}`)
		if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != NameRule || len(repo.names) != 0 {
			t.Errorf("update with %s: %d %q, stored %q", what, rec.Code, rec.Body, repo.names)
		}
	}

	// No name at all is refused too: a name is 1 to 60 characters.
	if rec, _ := signUp(""); rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != NameRule {
		t.Errorf("sign-up with no name: %d %q", rec.Code, rec.Body)
	}
	if rec := putMe(&profileRepo{}, `{"name":"  "}`); rec.Code != http.StatusBadRequest {
		t.Errorf("update to a blank name: %d %q", rec.Code, rec.Body)
	}

	rec, users := signUp("  Sara   Khan ")
	if rec.Code != http.StatusCreated || len(users.added) != 1 || users.added[0].Name != "Sara Khan" {
		t.Errorf("sign-up with a plain name: %d %q", rec.Code, rec.Body)
	}
	repo := &profileRepo{}
	if rec := putMe(repo, `{"name":"D’Souza"}`); rec.Code != http.StatusOK || len(repo.names) != 1 || repo.names[0] != "D'Souza" {
		t.Errorf("update to a plain name: %d %q, stored %q", rec.Code, rec.Body, repo.names)
	}
	// A body without a name leaves the name alone.
	repo = &profileRepo{}
	if rec := putMe(repo, `{"timezone":"Asia/Kolkata"}`); rec.Code != http.StatusOK || len(repo.names) != 0 {
		t.Errorf("update without a name: %d %q, stored %q", rec.Code, rec.Body, repo.names)
	}
}

// The profile takes only an IANA time zone. "Local" is Go's name for the
// server's own zone, so it is refused like an unknown name, and nothing is
// stored. An empty zone is UTC.
func TestProfileUpdateTakesOnlyAnIANAZone(t *testing.T) {
	const unknown = "unknown timezone (want an IANA name like Asia/Kolkata)"
	for zone, stored := range map[string]string{"Local": "", "Mars/Base": "", "Asia/Kolkata": "Asia/Kolkata", " UTC ": "UTC", "": "UTC"} {
		repo := &profileRepo{}
		rec := putMe(repo, `{"timezone":"`+zone+`"}`)
		switch {
		case stored == "" && (rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != unknown || len(repo.zones) != 0):
			t.Errorf("zone %q: %d %q, stored %q; want 400 %q and nothing stored", zone, rec.Code, rec.Body, repo.zones, unknown)
		case stored != "" && (rec.Code != http.StatusOK || len(repo.zones) != 1 || repo.zones[0] != stored):
			t.Errorf("zone %q: %d %q, stored %q; want 200 and %q", zone, rec.Code, rec.Body, repo.zones, stored)
		}
	}
}

// Single sign-on cleans the name instead of refusing it: a name that breaks
// the rule leaves the account with no display name, and the screens and
// sentences show the username.
func TestSingleSignOnCleansTheName(t *testing.T) {
	for what, bad := range badNames {
		svc, users, _ := newTestService()
		sess, err := svc.CreateClerkUser("user_clerk_1", "a@example.com", "alice", bad)
		if err != nil || sess.Name != "" || len(users.added) != 1 || users.added[0].Name != "" {
			t.Errorf("a name with %s: %+v %v", what, sess, err)
		}
	}
	for raw, want := range map[string]string{"  Maya   D’Souza ": "Maya D'Souza", "": ""} {
		svc, users, _ := newTestService()
		sess, err := svc.CreateClerkUser("user_clerk_1", "a@example.com", "maya", raw)
		if err != nil || sess.Name != want || users.added[0].Name != want {
			t.Errorf("%q: %+v %v, want the name %q", raw, sess, err, want)
		}
	}
}
