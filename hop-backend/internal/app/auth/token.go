package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Identity is the authenticated caller, carried in the request context after
// the auth middleware validates a token. Handlers read the *actor* from here
// — never from a request body/query field — so a caller can only ever act as
// whoever holds the token.
type Identity struct {
	UserID   string
	Username string
	// DeviceID is set when the caller used a device credential (hopd_...):
	// the device acts as its owner (impl/21-contract.md, 4.2).
	DeviceID string
}

// Claims is the JWT payload. UserID is also mirrored into the standard
// Subject claim. Web sessions are short-lived (config JWT_EXPIRATION); there
// is no refresh token in v1 — the user logs in again when it expires.
type Claims struct {
	UserID   string `json:"uid"`
	Username string `json:"username"`
	// Purpose is EMPTY on a web session. Other short-lived tokens signed with
	// the same secret (today: the Clerk "clerk-signup" ticket) stamp it, and
	// ParseToken refuses anything carrying one — a single-purpose credential
	// must never be usable as a session (see PurposeSession).
	Purpose string `json:"purpose,omitempty"`
	jwt.RegisteredClaims
}

// GenerateToken mints a signed HS256 JWT for a logged-in user.
func GenerateToken(userID, username, secret string, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	claims := Claims{
		UserID:   userID,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		return "", fmt.Errorf("auth.GenerateToken: %w", err)
	}
	return signed, nil
}

// ParseToken validates a token's signature and expiry and returns its
// Identity. The signing method is pinned to HMAC so a token can't claim a
// different (e.g. "none") algorithm. A token with no expiry is refused: it
// would never end.
//
// A token with ANY purpose claim is rejected: JWT_SECRET also signs
// short-lived single-purpose tickets (the Clerk signup token), and those must
// not open a session. Such a ticket would already fail the uid check below —
// it carries a Clerk `sub`, not a hop user id — but that is an accident of
// claim naming, so the refusal is made explicit instead.
func ParseToken(tokenStr, secret string) (*Identity, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(tokenStr, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return []byte(secret), nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return nil, fmt.Errorf("auth.ParseToken: %w", err)
	}
	if claims.Purpose != PurposeSession {
		return nil, errors.New("auth.ParseToken: not a session token")
	}
	if claims.UserID == "" {
		return nil, errors.New("auth.ParseToken: token missing user id")
	}
	return &Identity{UserID: claims.UserID, Username: claims.Username}, nil
}

// PurposeSession is the purpose value of a web-session token: none. Tokens
// signed with JWT_SECRET for anything else stamp their own purpose and are
// refused by ParseToken.
const PurposeSession = ""

// identityKey is the unexported context key for the authenticated Identity.
type identityKey struct{}

// ContextWithIdentity stores the authenticated caller in the context.
func ContextWithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFromContext returns the authenticated caller, or false if the
// request was not authenticated (which, behind the auth middleware, should
// never happen — treat a false here as a programming error).
func IdentityFromContext(ctx context.Context) (*Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(*Identity)
	return id, ok
}
