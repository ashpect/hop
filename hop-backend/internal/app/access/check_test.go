package access

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// The fakes follow the real lookups in repository/resource.go: a type resolves
// in the receiver's catalog (the builtins and the receiver's own custom types),
// every user has a resource of every type in their catalog, and a verb
// resolves by type id and name.

type catalogType struct {
	id    int
	owner string // "" = builtin
	name  string
	verbs []string
}

type catalogRepo struct {
	repository.ResourceRepository
	types []catalogType
}

func (f *catalogRepo) GetResourceTypeInCatalog(ownerID, name string) (*db.ResourceType, error) {
	for _, t := range f.types {
		if (t.owner == "" || t.owner == ownerID) && strings.EqualFold(t.name, name) {
			return &db.ResourceType{ID: t.id, Name: t.name}, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (f *catalogRepo) GetResourceByOwnerAndType(ownerID string, typeID int) (*db.Resource, error) {
	return &db.Resource{ID: fmt.Sprintf("%s-%d", ownerID, typeID), OwnerID: ownerID, ResourceTypeID: typeID}, nil
}

func (f *catalogRepo) GetPermissionByTypeAndName(typeID int, name string) (*db.ResourcePermission, error) {
	for _, t := range f.types {
		for i, v := range t.verbs {
			if t.id == typeID && v == name {
				return &db.ResourcePermission{ID: typeID*10 + i, ResourceTypeID: typeID, Name: v}, nil
			}
		}
	}
	return nil, repository.ErrNotFound
}

type noGrants struct {
	repository.AccessGrantRepository
}

func (noGrants) CheckAccess(userID, resourceID string, permissionID int) (bool, error) {
	return false, nil
}

// GET /api/v1/access/check tells a stranger nothing about the receiver's
// catalog: a custom type and verb the receiver has, one they do not have, and
// a builtin all answer "no live grant". The owner still hears what is missing
// from their own catalog, and an unknown receiver is still a 404.
func TestAStrangerCannotProbeTheOwnersCatalog(t *testing.T) {
	users := &fakeUserRepo{users: map[string]*db.User{
		"bob": {ID: "bob-1", Username: "bob"},
		"eve": {ID: "eve-1", Username: "eve"}, // not connected to bob; the route never asks
	}}
	h := NewAccessHandler(NewAccessService(users, &catalogRepo{types: []catalogType{
		{id: 1, name: "calendar", verbs: []string{"read", "write"}},
		{id: 9, owner: "bob-1", name: "medical_records", verbs: []string{"read"}},
	}}, noGrants{}, nil, nil))

	ask := func(as, receiver, typ, verb string) string {
		r := httptest.NewRequest(http.MethodGet,
			"/api/v1/access/check?receiver="+receiver+"&resource_type="+typ+"&permission="+verb, nil)
		r = r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: as + "-1", Username: as}))
		w := httptest.NewRecorder()
		h.Check(w, r)
		return fmt.Sprintf("%d %s", w.Code, strings.TrimSpace(w.Body.String()))
	}

	const noGrant = `200 {"allowed":false,"reason":"no live grant"}`
	for _, c := range []struct{ as, receiver, typ, verb, want string }{
		{"eve", "bob", "medical_records", "read", noGrant},
		{"eve", "bob", "medical_records", "write", noGrant}, // no such verb
		{"eve", "bob", "divorce_papers", "read", noGrant},   // no such type
		{"eve", "bob", "calendar", "read", noGrant},
		{"eve", "nobody", "calendar", "read", "404 receiver not found"},
		{"bob", "bob", "divorce_papers", "read", "404 unknown resource type"},
		{"bob", "bob", "medical_records", "write", "404 unknown permission for this resource type"},
		{"bob", "bob", "medical_records", "read", `200 {"allowed":true,"reason":"owner"}`},
	} {
		if got := ask(c.as, c.receiver, c.typ, c.verb); got != c.want {
			t.Errorf("%s asks about %s's %s/%s: %s, want %s", c.as, c.receiver, c.typ, c.verb, got, c.want)
		}
	}
}
