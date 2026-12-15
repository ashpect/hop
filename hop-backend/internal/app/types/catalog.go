package types

import "strings"

// CatalogVerb is one allowed action on a resource type, carrying its DB id
// so downstream layers (grant check, request filing) don't need a second
// lookup after classification.
type CatalogVerb struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// CatalogEntry is one resource type in a receiver's catalog.
type CatalogEntry struct {
	TypeID int           `json:"type_id"`
	Type   string        `json:"type"`
	Custom bool          `json:"custom"` // false = builtin taxonomy
	Verbs  []CatalogVerb `json:"verbs"`
}

// Catalog is everything one receiver can be asked for: the builtin taxonomy
// plus their own custom types. Produced by the repository, injected into the
// parser's classification prompt, consumed by hop_send and (later) the
// dashboard resources API.
type Catalog []CatalogEntry

// FindType matches a type name case-insensitively and returns the canonical
// entry — the catalog's casing wins (matters for a mixed-case custom type,
// which the LLM or the DB collation may surface lowercased).
func (c Catalog) FindType(name string) *CatalogEntry {
	for i := range c {
		if strings.EqualFold(c[i].Type, name) {
			return &c[i]
		}
	}
	return nil
}

// FindVerb matches a verb name case-insensitively within the entry.
func (e *CatalogEntry) FindVerb(name string) *CatalogVerb {
	for i := range e.Verbs {
		if strings.EqualFold(e.Verbs[i].Name, name) {
			return &e.Verbs[i]
		}
	}
	return nil
}
