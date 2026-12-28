package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Lifetimes. Access tokens are short (a browser re-auth or a refresh renews
// them); auth codes are very short and single-use; refresh tokens are long but
// rotate on every use. A request waits on the Allow page while its person signs
// in there.
const (
	accessTTL  = time.Hour
	codeTTL    = 2 * time.Minute
	requestTTL = 10 * time.Minute
	refreshTTL = 30 * 24 * time.Hour
)

// accessClaims is the /mcp access-token payload. Audience is the MCP resource
// (RFC 8707) so a token minted for hop can't be replayed at another resource,
// and hop's own web-session tokens (different signing key + no aud) can't be
// replayed here.
type accessClaims struct {
	ClientID string `json:"client_id"`
	Scope    string `json:"scope,omitempty"`
	jwt.RegisteredClaims
}

// mintAccessToken signs an access token for (userID, clientID) bound to the
// resource audience.
func mintAccessToken(signingKey, issuer, resource, userID, clientID, scope string) (string, int, error) {
	now := time.Now().UTC()
	claims := accessClaims{
		ClientID: clientID,
		Scope:    scope,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   userID,
			Audience:  jwt.ClaimStrings{resource},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(accessTTL)),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(signingKey))
	if err != nil {
		return "", 0, fmt.Errorf("oauth.mintAccessToken: %w", err)
	}
	return signed, int(accessTTL.Seconds()), nil
}

// Verifier is the RESOURCE-SERVER side used by the /mcp auth path: it
// validates an access token's signature (HS256 pinned), audience, and expiry
// (a token with none is refused), and returns the subject (hop user id), the
// client it was issued to and when.
// Constructed in the composition root.
type Verifier struct {
	signingKey string
	resource   string
}

// NewVerifier builds the RS-side token validator.
func NewVerifier(signingKey, resource string) *Verifier {
	return &Verifier{signingKey: signingKey, resource: resource}
}

// Verify returns the hop user id, the client id and the issue time of a valid
// access token, else an error.
func (v *Verifier) Verify(token string) (userID, clientID string, issued time.Time, err error) {
	var claims accessClaims
	_, err = jwt.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return []byte(v.signingKey), nil
	}, jwt.WithAudience(v.resource), jwt.WithExpirationRequired())
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("oauth.Verify: %w", err)
	}
	if claims.Subject == "" || claims.IssuedAt == nil {
		return "", "", time.Time{}, errors.New("oauth.Verify: token missing subject or issue time")
	}
	return claims.Subject, claims.ClientID, claims.IssuedAt.Time, nil
}

// --- opaque tokens (auth codes, refresh tokens) -----------------------------

// newOpaque returns a 32-byte random token as hex.
func newOpaque() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// hashToken is the SHA-256 hex stored for opaque codes/refresh tokens (never
// the plaintext), matching how API keys are stored.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// verifyPKCE checks a PKCE S256 challenge: base64url-nopad(SHA-256(verifier))
// must equal the stored challenge (constant-time).
func verifyPKCE(verifier, challenge string) bool {
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}
