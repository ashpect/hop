package resource

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/types"
)

// fakeRepo implements the slice of ResourceRepository CreateType touches;
// everything else panics (same pattern as the parser's fakeSampler — no DB).
type fakeRepo struct {
	repository.ResourceRepository // panic on anything not overridden

	catalogTypes map[string]*db.ResourceType // lower(name) → existing row
	nextTypeID   int
	nextPermID   int
	insertedType *db.ResourceType
	perms        []string
	instanceFor  string
	failPerms    bool
}

func (f *fakeRepo) GetResourceTypeInCatalog(ownerID, name string) (*db.ResourceType, error) {
	if rt, ok := f.catalogTypes[strings.ToLower(name)]; ok {
		return rt, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeRepo) AddResourceType(name string, ownerID *string) (*db.ResourceType, error) {
	f.nextTypeID++
	f.insertedType = &db.ResourceType{ID: f.nextTypeID, OwnerID: ownerID, Name: name}
	return f.insertedType, nil
}

func (f *fakeRepo) AddResourcePermission(resourceTypeID int, name string) (*db.ResourcePermission, error) {
	if f.failPerms {
		return nil, errors.New("boom")
	}
	f.nextPermID++
	f.perms = append(f.perms, name)
	return &db.ResourcePermission{ID: f.nextPermID, ResourceTypeID: resourceTypeID, Name: name}, nil
}

func (f *fakeRepo) AddResource(id string, resourceTypeID int, ownerID string) (*db.Resource, error) {
	f.instanceFor = ownerID
	return &db.Resource{ID: id, ResourceTypeID: resourceTypeID, OwnerID: ownerID}, nil
}

// GetCatalogForUser lists the builtins and the user's own types, as the real
// one does, each with one verb.
func (f *fakeRepo) GetCatalogForUser(userID string) (types.Catalog, error) {
	var c types.Catalog
	for _, rt := range f.catalogTypes {
		if rt.OwnerID == nil || *rt.OwnerID == userID {
			c = append(c, types.CatalogEntry{TypeID: rt.ID, Type: rt.Name, Custom: rt.OwnerID != nil,
				Verbs: []types.CatalogVerb{{ID: 1, Name: "read"}}})
		}
	}
	return c, nil
}

func builtin(name string) *db.ResourceType { return &db.ResourceType{ID: 1, OwnerID: nil, Name: name} }
func custom(name, owner string) *db.ResourceType {
	return &db.ResourceType{ID: 2, OwnerID: &owner, Name: name}
}

func TestCreateTypeHappyPath(t *testing.T) {
	repo := &fakeRepo{catalogTypes: map[string]*db.ResourceType{}}
	entry, err := NewService(repo).CreateType("owner-1", " door ", []string{"Open", "close", "OPEN", " ", "close"})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Type != "door" || !entry.Custom || entry.TypeID == 0 {
		t.Errorf("entry: %+v", entry)
	}
	wantVerbs := []string{"open", "close"} // folded, deduped, order kept
	if len(entry.Verbs) != 2 || entry.Verbs[0].Name != wantVerbs[0] || entry.Verbs[1].Name != wantVerbs[1] {
		t.Errorf("verbs: %+v", entry.Verbs)
	}
	if repo.instanceFor != "owner-1" {
		t.Error("owner's resource instance must be provisioned")
	}
}

func TestCreateTypeCollisions(t *testing.T) {
	repo := &fakeRepo{catalogTypes: map[string]*db.ResourceType{
		"calendar": builtin("calendar"),
		"door":     custom("door", "owner-1"),
	}}
	svc := NewService(repo)
	if _, err := svc.CreateType("owner-1", "Calendar", []string{"read"}); !errors.Is(err, ErrNameTaken) || !strings.Contains(err.Error(), "builtin") {
		t.Errorf("builtin shadow: %v", err)
	}
	if _, err := svc.CreateType("owner-1", "DOOR", []string{"open"}); !errors.Is(err, ErrNameTaken) || !strings.Contains(err.Error(), "already defined") {
		t.Errorf("own-type collision: %v", err)
	}
}

func TestCreateTypeValidation(t *testing.T) {
	svc := NewService(&fakeRepo{catalogTypes: map[string]*db.ResourceType{}})
	cases := []struct {
		name  string
		verbs []string
		want  error
	}{
		{"", []string{"open"}, ErrBadName},
		{"9lives", []string{"open"}, ErrBadName},
		{"door!", []string{"open"}, ErrBadName},
		{strings.Repeat("d", 65), []string{"open"}, ErrBadName},
		{"door", nil, ErrNoVerbs},
		{"door", []string{" ", ""}, ErrNoVerbs},
		{"door", []string{"Open!"}, ErrBadVerb},
		{"door", []string{"9open"}, ErrBadVerb},
		{"door", []string{strings.Repeat("v", 32)}, ErrBadVerb},
	}
	for _, c := range cases {
		if _, err := svc.CreateType("owner-1", c.name, c.verbs); !errors.Is(err, c.want) {
			t.Errorf("(%q, %v): got %v, want %v", c.name, c.verbs, err, c.want)
		}
	}
}

// Each type and verb goes into the prompt of every paid parser call for its
// owner, so an owner has at most 20 types of their own and a type at most 10
// verbs (counted after folding). Past either cap the answer is a 400 with a
// plain sentence and nothing is written. Builtins and another owner's types do
// not count.
func TestCreateTypeCapsTypesAndVerbs(t *testing.T) {
	verbs := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("v%d", i)
		}
		return out
	}
	create := func(repo *fakeRepo, owner, name string, verbs []string) (int, string) {
		body := fmt.Sprintf(`{"name":%q,"verbs":["%s"]}`, name, strings.Join(verbs, `","`))
		r := httptest.NewRequest(http.MethodPost, "/api/v1/resources/types", strings.NewReader(body))
		r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: owner, Username: owner}))
		w := httptest.NewRecorder()
		NewHandler(NewService(repo)).CreateType(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}

	repo := &fakeRepo{catalogTypes: map[string]*db.ResourceType{}}
	if code, body := create(repo, "owner-1", "door", append(verbs(10), "V9", "v0")); code != http.StatusOK || len(repo.perms) != 10 {
		t.Fatalf("10 verbs, repeats folded: %d %s, %d stored", code, body, len(repo.perms))
	}
	repo = &fakeRepo{catalogTypes: map[string]*db.ResourceType{}}
	if code, body := create(repo, "owner-1", "door", verbs(11)); code != http.StatusBadRequest || body != ErrTooManyVerbs.Error() || repo.insertedType != nil {
		t.Errorf("11 verbs: %d %q, type written: %v", code, body, repo.insertedType != nil)
	}

	repo = &fakeRepo{catalogTypes: map[string]*db.ResourceType{
		"calendar": builtin("calendar"),
		"theirs":   custom("theirs", "owner-2"),
	}}
	for i := 0; i < 20; i++ {
		name := fmt.Sprintf("t%d", i)
		if code, body := create(repo, "owner-1", name, []string{"read"}); code != http.StatusOK {
			t.Fatalf("type %d: %d %s", i+1, code, body)
		}
		repo.catalogTypes[name] = custom(name, "owner-1")
	}
	repo.insertedType = nil
	if code, body := create(repo, "owner-1", "t20", []string{"read"}); code != http.StatusBadRequest || body != ErrTooManyTypes.Error() || repo.insertedType != nil {
		t.Errorf("type 21: %d %q, type written: %v", code, body, repo.insertedType != nil)
	}
	if code, body := create(repo, "owner-2", "t20", []string{"read"}); code != http.StatusOK {
		t.Errorf("another owner's second type: %d %s", code, body)
	}
}

func TestCreateTypeVerbCaseFolded(t *testing.T) {
	repo := &fakeRepo{catalogTypes: map[string]*db.ResourceType{}}
	entry, err := NewService(repo).CreateType("owner-1", "garage", []string{"OPEN_SLOWLY"})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Verbs[0].Name != "open_slowly" {
		t.Errorf("verb must fold to lowercase canonical: %+v", entry.Verbs)
	}
}
