// Package resource is the real custom-resource-types API: a
// receiver defines their own types ("door", verbs open/close), the rows
// land in resource_types/resource_permissions, the owner's resources
// instance is provisioned, and repository.GetCatalogForUser then serves the
// enriched catalog — the parser picks the new type up with zero further
// work.
package resource

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/types"
	"github.com/google/uuid"
)

// Sentinel errors map to plain-text 400s; the FE surfaces the text raw, so
// they read as user-facing sentences.
var (
	ErrBadName   = errors.New("name must start with a letter and use only letters, digits, and underscores (max 64 chars)")
	ErrNoVerbs   = errors.New("at least one verb is required")
	ErrBadVerb   = errors.New("verbs must match [a-z][a-z0-9_]{0,30}")
	ErrNameTaken = errors.New("a resource type with that name already exists")
	// Every type and verb goes into the prompt of every request to the owner,
	// a paid model call, so both are capped.
	ErrTooManyVerbs = errors.New("a resource type can have at most 10 verbs")
	ErrTooManyTypes = errors.New("you can make at most 20 resource types of your own")
)

const (
	maxVerbs       = 10
	maxCustomTypes = 20
)

// typesMu makes the name check, the cap count and the insert one step, so
// creates sent at the same moment cannot pass the cap.
// ponytail: it holds within one server process; with more than one, count and
// insert under a database lock instead.
var typesMu sync.Mutex

type Service struct {
	resources repository.ResourceRepository
}

func NewService(resources repository.ResourceRepository) *Service {
	return &Service{resources: resources}
}

// CreateType validates and creates one custom resource type with its verbs
// and the owner's resource instance. Collisions are rejected
// case-insensitively against both the builtin taxonomy and the owner's own
// types (catalog names must resolve uniquely — the parser uses
// them as enums). Verbs are case-folded to lowercase canonical.
func (s *Service) CreateType(ownerID, name string, verbs []string) (*types.CatalogEntry, error) {
	name = strings.TrimSpace(name)
	if !validTypeName(name) {
		return nil, ErrBadName
	}
	folded := make([]string, 0, len(verbs))
	seen := map[string]bool{}
	for _, v := range verbs {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" || seen[v] {
			continue // silently drop empties and duplicates
		}
		if !validVerb(v) {
			return nil, fmt.Errorf("%w (got %q)", ErrBadVerb, v)
		}
		seen[v] = true
		folded = append(folded, v)
	}
	if len(folded) == 0 {
		return nil, ErrNoVerbs
	}
	if len(folded) > maxVerbs {
		return nil, ErrTooManyVerbs
	}

	typesMu.Lock()
	defer typesMu.Unlock()

	// Shadow check: GetResourceTypeInCatalog sees the builtin namespace and
	// the owner's own namespace (name match is case-insensitive via the DB
	// collation). UNIQUE(owner_id, name) cannot do this — MySQL treats the
	// builtins' NULL owner as distinct.
	existing, err := s.resources.GetResourceTypeInCatalog(ownerID, name)
	switch {
	case err == nil:
		if existing.OwnerID == nil {
			return nil, fmt.Errorf("%w: %q is a builtin type", ErrNameTaken, existing.Name)
		}
		return nil, fmt.Errorf("%w: you already defined %q", ErrNameTaken, existing.Name)
	case errors.Is(err, repository.ErrNotFound):
		// free — proceed
	default:
		return nil, fmt.Errorf("resource.Service.CreateType: collision check: %w", err)
	}

	catalog, err := s.resources.GetCatalogForUser(ownerID)
	if err != nil {
		return nil, fmt.Errorf("resource.Service.CreateType: count types: %w", err)
	}
	own := 0
	for _, e := range catalog {
		if e.Custom {
			own++
		}
	}
	if own >= maxCustomTypes {
		return nil, ErrTooManyTypes
	}

	// No transactions in the repo layer (repo convention). Order matters: a
	// failure after AddResourceType leaves a verbless type, which
	// GetCatalogForUser's INNER JOIN keeps invisible — the name is burned
	// but nothing misbehaves.
	rt, err := s.resources.AddResourceType(name, &ownerID)
	if err != nil {
		// Check-then-insert race: a concurrent create of the same name loses
		// on UNIQUE(owner_id, name) — surface it as the same clean 400 the
		// collision check gives, not a 500 (driver-agnostic re-check).
		if _, cerr := s.resources.GetResourceTypeInCatalog(ownerID, name); cerr == nil {
			return nil, fmt.Errorf("%w: you already defined %q", ErrNameTaken, name)
		}
		return nil, fmt.Errorf("resource.Service.CreateType: insert type: %w", err)
	}
	entry := &types.CatalogEntry{TypeID: rt.ID, Type: rt.Name, Custom: true}
	for _, v := range folded {
		perm, err := s.resources.AddResourcePermission(rt.ID, v)
		if err != nil {
			return nil, fmt.Errorf("resource.Service.CreateType: insert verb %q: %w", v, err)
		}
		entry.Verbs = append(entry.Verbs, types.CatalogVerb{ID: perm.ID, Name: perm.Name})
	}
	// Provision the owner's instance now — EnsureDefaultResources only
	// covers builtins, and without a resources row the type can never be
	// granted (the grant check resolves owner+type → resources.id).
	if _, err := s.resources.AddResource(uuid.NewString(), rt.ID, ownerID); err != nil {
		return nil, fmt.Errorf("resource.Service.CreateType: provision instance: %w", err)
	}
	return entry, nil
}

func validTypeName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	c := name[0]
	if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// validVerb mirrors the §2.3 pin: [a-z][a-z0-9_]{0,30}.
func validVerb(v string) bool {
	if len(v) == 0 || len(v) > 31 {
		return false
	}
	if v[0] < 'a' || v[0] > 'z' {
		return false
	}
	for i := 1; i < len(v); i++ {
		c := v[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}
