package user

import (
	"errors"
	"regexp"
	"strings"
)

// Username validation — applied at ACCOUNT CREATION only (classic
// POST /api/v1/register and the Clerk signup completion). Existing usernames
// are grandfathered: they are already in other people's grants, and renaming
// them is a migration, not a validation.

// UsernameShapeRule is the human-readable form of usernameShape — handlers
// put it in the 400 body so the caller can fix the input without guessing.
const UsernameShapeRule = "username must be 3-32 characters, start with a letter, and use only lowercase letters, digits, '-' or '_'"

// usernameShape is the storage form: lowercase, letter-initial, 3-32 chars.
// Input is case-folded BEFORE matching, so "Alice" registers as "alice"
// rather than being rejected (uniqueness is case-insensitive anyway — the
// users.username index uses a _ci collation).
var usernameShape = regexp.MustCompile(`^[a-z][a-z0-9_-]{2,31}$`)

var (
	// ErrUsernameShape carries UsernameShapeRule as its message.
	ErrUsernameShape = errors.New(UsernameShapeRule)
	// ErrUsernameReserved: the name is grammar or platform vocabulary.
	ErrUsernameReserved = errors.New("that username is reserved — it collides with the words policy sentences are written in")
)

// extraReservedUsernames are names a username must not squat: universal
// quantifiers and generic senders ("no_one", "everyone", "user"), structural
// words ("only", "group", "friends"), and "admin"/"hop", which would let an
// account impersonate the broker in any prompt or connector doc.
var extraReservedUsernames = map[string]bool{
	"no_one": true, "no-one": true, "user": true, "users": true,
	"only": true, "group": true, "groups": true, "admin": true, "hop": true,
	"everyone": true, "nobody": true, "anyone": true, "all": true, "someone": true, "friends": true,
}

// UsernameReserved reports whether a (case-folded) username is reserved.
// Exported so tests, tooling and the FE-facing docs can enumerate the rule.
func UsernameReserved(name string) bool {
	w := strings.ToLower(strings.TrimSpace(name))
	return extraReservedUsernames[w]
}

// ValidateUsername normalizes and checks a username at creation time.
// Returns the STORAGE form (trimmed, lowercased) or ErrUsernameShape /
// ErrUsernameReserved. Callers must persist the returned value, not the raw
// input.
func ValidateUsername(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if !usernameShape.MatchString(name) {
		return "", ErrUsernameShape
	}
	if UsernameReserved(name) {
		return "", ErrUsernameReserved
	}
	return name, nil
}
