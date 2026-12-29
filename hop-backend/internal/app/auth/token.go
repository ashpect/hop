package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Identity is the authenticated caller, carried in the request context after
// the auth middleware validates a token. Handlers read the *actor* from here
// — never from a request body/query field — so a caller can only ever act as
// whoever holds the token.
type Identity struct {
	UserID   string
	Username string
	// DeviceID is set when the caller used a device credential (hopd_...):
	// the device acts as its owner (docs/internals.md, 4.2).
	DeviceID string
	// AddToken is set when the caller used the token of an approved device sign
	// in: that token's own id. It adds one device (ParseAddDeviceToken).
	AddToken string
}

// Claims is the JWT payload. UserID is also mirrored into the standard
// Subject claim. Web sessions are short-lived (config JWT_EXPIRATION); there
// is no refresh token in v1 — the user logs in again when it expires.
type Claims struct {
	UserID   string `json:"uid"`
	Username string `json:"username"`
	// Purpose is EMPTY on a web session. Other short-lived tokens signed with
	// the same secret (Google sign in's cookie, the token that adds a device)
	// stamp it, and ParseToken refuses anything carrying one — a single-purpose credential
	// must never be usable as a session (see PurposeSession).
	Purpose string `json:"purpose,omitempty"`
	jwt.RegisteredClaims
}

// GenerateToken mints a signed HS256 JWT for a logged-in user.
func GenerateToken(userID, username, secret string, ttl time.Duration) (string, error) {
	signed, err := generate(userID, username, PurposeSession, "", secret, ttl)
	if err != nil {
		return "", fmt.Errorf("auth.GenerateToken: %w", err)
	}
	return signed, nil
}

// GenerateAddDeviceToken mints what an approved device sign in is given: a
// token for one POST /api/v1/devices, and nothing else. Its id is how the
// server knows it was used.
func GenerateAddDeviceToken(userID, username, secret string) (string, error) {
	signed, err := generate(userID, username, PurposeAddDevice, uuid.NewString(), secret, AddDeviceTTL)
	if err != nil {
		return "", fmt.Errorf("auth.GenerateAddDeviceToken: %w", err)
	}
	return signed, nil
}

func generate(userID, username, purpose, id, secret string, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	claims := Claims{
		UserID:   userID,
		Username: username,
		Purpose:  purpose,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        id,
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

// ParseToken validates a token's signature and expiry and returns its
// Identity. The signing method is pinned to HS256, so a token can't claim a
// different (e.g. "none") algorithm. A token with no expiry is refused: it
// would never end.
//
// A token with ANY purpose claim is rejected: JWT_SECRET also signs
// short-lived single-purpose tokens (Google sign in's cookie, the token that
// adds a device), and those must not open a session.
func ParseToken(tokenStr, secret string) (*Identity, error) {
	claims, err := parse(tokenStr, secret, PurposeSession)
	if err != nil {
		return nil, fmt.Errorf("auth.ParseToken: %w", err)
	}
	return &Identity{UserID: claims.UserID, Username: claims.Username}, nil
}

// ParseAddDeviceToken is ParseToken for a token of GenerateAddDeviceToken, and
// refuses any other.
func ParseAddDeviceToken(tokenStr, secret string) (*Identity, error) {
	claims, err := parse(tokenStr, secret, PurposeAddDevice)
	if err != nil {
		return nil, fmt.Errorf("auth.ParseAddDeviceToken: %w", err)
	}
	return &Identity{UserID: claims.UserID, Username: claims.Username, AddToken: claims.ID}, nil
}

// parse checks a token and that it was made for purpose.
func parse(tokenStr, secret, purpose string) (*Claims, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(tokenStr, &claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if claims.Purpose != purpose {
		return nil, errors.New("the token is for something else")
	}
	if claims.UserID == "" {
		return nil, errors.New("token missing user id")
	}
	return &claims, nil
}

// PurposeSession is the purpose value of a web-session token: none. Tokens
// signed with JWT_SECRET for anything else stamp their own purpose and are
// refused by ParseToken.
const PurposeSession = ""

// PurposeAddDevice is the purpose of the token an approved device sign in is
// given, and AddDeviceTTL its life: a client uses it at once.
const (
	PurposeAddDevice = "add device"
	AddDeviceTTL     = 5 * time.Minute
)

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
