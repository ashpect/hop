package clerkauth

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// The signup ticket bridges the two halves of a first-time Clerk sign-in: the
// exchange proves WHO the caller is, the completion says what they want to be
// called. Rather than trust the client to hand back a Clerk `sub` (which
// would let anyone claim any identity), the exchange re-signs the verified
// facts into a short-lived ticket only this server can mint.
//
// It is signed with JWT_SECRET — the same key as a web session — so it must
// be impossible to confuse with one. Two things keep them apart: the ticket
// stamps a purpose claim, and auth.ParseToken (the AuthHandler middleware's
// only entry point) refuses any token that carries one.
const (
	// SignupPurpose is the ticket's purpose claim.
	SignupPurpose = "clerk-signup"
	// signupTokenTTL: long enough to type a username, short enough that a
	// leaked ticket is worthless by the time it is found.
	signupTokenTTL = 5 * time.Minute
)

var (
	// ErrInvalidSignupToken covers expired, forged, malformed and
	// wrong-purpose tickets alike.
	ErrInvalidSignupToken = errors.New("invalid or expired signup token")
)

// signupClaims is the ticket payload: purpose + the verified Clerk subject and
// email. No hop user id exists yet — that is the whole point of the step.
type signupClaims struct {
	Purpose string `json:"purpose"`
	Email   string `json:"email,omitempty"`
	jwt.RegisteredClaims
}

// mintSignupToken re-signs a verified Clerk identity as a 5-minute ticket.
func mintSignupToken(secret string, id *Identity) (string, error) {
	now := time.Now().UTC()
	claims := signupClaims{
		Purpose: SignupPurpose,
		Email:   id.Email,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   id.Subject, // the Clerk user id, NOT a hop user id
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(signupTokenTTL)),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		return "", fmt.Errorf("clerkauth.mintSignupToken: %w", err)
	}
	return signed, nil
}

// parseSignupToken validates a ticket and returns the identity it carries.
// Signing method is pinned to HMAC and the purpose claim must match exactly —
// a web-session token (purpose absent) can never be spent here, just as a
// ticket can never open a session.
func parseSignupToken(secret, tokenStr string) (*Identity, error) {
	if strings.TrimSpace(tokenStr) == "" {
		return nil, ErrInvalidSignupToken
	}
	var claims signupClaims
	_, err := jwt.ParseWithClaims(tokenStr, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return []byte(secret), nil
	}, jwt.WithExpirationRequired(), jwt.WithLeeway(5*time.Second))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSignupToken, err)
	}
	if claims.Purpose != SignupPurpose || claims.Purpose == auth.PurposeSession {
		return nil, fmt.Errorf("%w: wrong purpose %q", ErrInvalidSignupToken, claims.Purpose)
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidSignupToken)
	}
	return &Identity{Subject: claims.Subject, Email: claims.Email}, nil
}
