// Package clerkauth is the broker's side of "sign in with Google via Clerk".
//
// Clerk owns the Google handshake and hands the browser a short-lived RS256
// session JWT. hop never sees a Google credential and never talks to Clerk's
// API: it verifies that JWT against the issuer's published JWKS and, on
// success, mints its OWN session token (auth.GenerateToken) — the same
// credential POST /login returns. Clerk is an identity proof, not a session.
//
// Deliberately no Clerk SDK: verification is a JWKS fetch plus a signature
// check the repo's existing golang-jwt already does, and a vendor SDK would
// pull a transitive tree for a single HTTP GET.
package clerkauth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Config is the CLERK_* environment surface. Issuer empty = feature off.
type Config struct {
	// Issuer is CLERK_ISSUER, e.g. https://xxx.clerk.accounts.dev — the exact
	// value a token's `iss` must equal.
	Issuer string
	// JWKSURL overrides the derived {Issuer}/.well-known/jwks.json.
	JWKSURL string
	// AuthorizedParties is CLERK_AUTHORIZED_PARTIES: the frontend origins
	// allowed to mint tokens for this broker. Checked against `azp` when the
	// token carries one. Empty list = no azp check (single-origin dev).
	AuthorizedParties []string
}

// Enabled reports whether Clerk sign-in is configured.
func (c Config) Enabled() bool { return strings.TrimSpace(c.Issuer) != "" }

// jwksURL is the key endpoint: the explicit override, else the standard
// well-known path under the issuer.
func (c Config) jwksURL() string {
	if u := strings.TrimSpace(c.JWKSURL); u != "" {
		return u
	}
	return strings.TrimRight(c.Issuer, "/") + "/.well-known/jwks.json"
}

// Identity is what a verified Clerk token asserts. Email is best-effort: it
// is present only when the Clerk session-token template includes an email
// claim, so nothing may depend on it being non-empty.
type Identity struct {
	Subject string // Clerk user id ("user_2ab…") — the stable join key
	Email   string
}

var (
	// ErrNotConfigured: CLERK_ISSUER is unset — the endpoints answer 501.
	ErrNotConfigured = errors.New("clerk auth not configured")
	// ErrInvalidToken wraps every verification failure. The reason is logged,
	// never returned: a caller learning WHY verification failed learns about
	// the broker's configuration.
	ErrInvalidToken = errors.New("invalid clerk token")
)

// jwksRefreshInterval throttles key refetches so an attacker can't turn a
// stream of unknown-kid tokens into a request amplifier against the issuer.
const jwksRefreshInterval = 30 * time.Second

// Verifier validates Clerk session JWTs against the issuer's JWKS, caching
// the keys in memory. Safe for concurrent use.
type Verifier struct {
	cfg    Config
	client *http.Client

	// refreshInterval is jwksRefreshInterval; a field so tests can drop it.
	refreshInterval time.Duration

	mu          sync.RWMutex
	keys        map[string]*rsa.PublicKey
	lastRefresh time.Time
}

// NewVerifier builds a verifier for cfg. Keys are fetched lazily on the first
// verification, so an unreachable issuer at boot is not a boot failure.
func NewVerifier(cfg Config) *Verifier {
	return &Verifier{
		cfg:             cfg,
		client:          &http.Client{Timeout: 10 * time.Second},
		refreshInterval: jwksRefreshInterval,
		keys:            map[string]*rsa.PublicKey{},
	}
}

// Enabled reports whether Clerk sign-in is configured.
func (v *Verifier) Enabled() bool { return v.cfg.Enabled() }

// Verify checks signature, issuer, validity window and authorized party, and
// returns the asserted identity. Every failure comes back as ErrInvalidToken
// with the reason wrapped for the server log.
func (v *Verifier) Verify(ctx context.Context, tokenStr string) (*Identity, error) {
	if !v.cfg.Enabled() {
		return nil, ErrNotConfigured
	}
	if strings.TrimSpace(tokenStr) == "" {
		return nil, fmt.Errorf("%w: empty token", ErrInvalidToken)
	}

	var claims clerkClaims
	_, err := jwt.ParseWithClaims(tokenStr, &claims, v.keyFunc(ctx),
		// RS256 only: an HS256 token would otherwise let anyone who knows a
		// public key sign their own. Issuer and expiry are checked by the
		// parser itself so no code path can forget them.
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(strings.TrimRight(v.cfg.Issuer, "/")),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(5*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return nil, fmt.Errorf("%w: token has no subject", ErrInvalidToken)
	}
	// azp names the frontend origin that requested the token. Clerk includes
	// it for browser sessions; when it is present and an allowlist is
	// configured, it must match — that is what stops a token minted for some
	// OTHER app in the same Clerk instance from opening a hop session.
	if len(v.cfg.AuthorizedParties) > 0 && claims.AZP != "" {
		if !contains(v.cfg.AuthorizedParties, claims.AZP) {
			return nil, fmt.Errorf("%w: unauthorized party %q", ErrInvalidToken, claims.AZP)
		}
	}
	return &Identity{Subject: claims.Subject, Email: claims.email()}, nil
}

// clerkClaims is the subset hop reads. Clerk's default session token carries
// sub/iss/exp/nbf/iat/azp/sid; email arrives only via a session-token
// template, under one of several names depending on how it was configured.
type clerkClaims struct {
	AZP                 string `json:"azp"`
	Email               string `json:"email"`
	EmailAddress        string `json:"email_address"`
	PrimaryEmailAddress string `json:"primary_email_address"`
	Name                string `json:"name"`
	jwt.RegisteredClaims
}

func (c clerkClaims) email() string {
	for _, e := range []string{c.Email, c.EmailAddress, c.PrimaryEmailAddress} {
		if e = strings.TrimSpace(e); e != "" {
			return e
		}
	}
	return ""
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// keyFunc resolves the token header's kid against the cached JWKS, refetching
// once (subject to refreshInterval) when the kid is unknown — that is how a
// Clerk key rotation heals without a restart.
func (v *Verifier) keyFunc(ctx context.Context) jwt.Keyfunc {
	return func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("token header has no kid")
		}
		if key := v.cachedKey(kid); key != nil {
			return key, nil
		}
		if err := v.refresh(ctx); err != nil {
			return nil, err
		}
		if key := v.cachedKey(kid); key != nil {
			return key, nil
		}
		return nil, fmt.Errorf("no JWKS key for kid %q", kid)
	}
}

func (v *Verifier) cachedKey(kid string) *rsa.PublicKey {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.keys[kid]
}

// refresh refetches the JWKS. Throttled: an empty cache always fetches, a
// populated one at most once per refreshInterval.
func (v *Verifier) refresh(ctx context.Context) error {
	v.mu.RLock()
	stale := len(v.keys) == 0 || time.Since(v.lastRefresh) >= v.refreshInterval
	v.mu.RUnlock()
	if !stale {
		return errors.New("JWKS refresh throttled")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.jwksURL(), nil)
	if err != nil {
		return fmt.Errorf("clerkauth.Verifier.refresh: %w", err)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("clerkauth.Verifier.refresh: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("clerkauth.Verifier.refresh: jwks endpoint returned %s", resp.Status)
	}
	// 1 MiB is orders of magnitude more than a JWKS; the cap just stops a
	// misconfigured URL from streaming into memory.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("clerkauth.Verifier.refresh: %w", err)
	}
	keys, err := parseJWKS(body)
	if err != nil {
		return fmt.Errorf("clerkauth.Verifier.refresh: %w", err)
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	v.lastRefresh = time.Now().UTC()
	// Replace wholesale: a key withdrawn upstream must stop verifying here.
	v.keys = keys
	return nil
}

// jwksDocument / jwkKey are the RFC 7517 subset hop needs (RSA only, which is
// all Clerk issues).
type jwksDocument struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

func parseJWKS(body []byte) (map[string]*rsa.PublicKey, error) {
	var doc jwksDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("parsing jwks: %w", err)
	}
	out := make(map[string]*rsa.PublicKey, len(doc.Keys))
	for _, k := range doc.Keys {
		// Skip anything not an RSA signing key rather than failing the whole
		// document: a JWKS may legitimately carry keys for other uses.
		if k.Kty != "RSA" || k.Kid == "" || (k.Use != "" && k.Use != "sig") {
			continue
		}
		if k.Alg != "" && k.Alg != "RS256" {
			continue
		}
		pub, err := rsaPublicKey(k.N, k.E)
		if err != nil {
			continue
		}
		out[k.Kid] = pub
	}
	if len(out) == 0 {
		return nil, errors.New("jwks contained no usable RSA signing keys")
	}
	return out, nil
}

// rsaPublicKey rebuilds an RSA public key from the base64url modulus and
// exponent of a JWK.
func rsaPublicKey(nB64, eB64 string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(nB64, "="))
	if err != nil {
		return nil, fmt.Errorf("decoding modulus: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(eB64, "="))
	if err != nil {
		return nil, fmt.Errorf("decoding exponent: %w", err)
	}
	if len(nBytes) == 0 || len(eBytes) == 0 {
		return nil, errors.New("empty modulus or exponent")
	}
	e := new(big.Int).SetBytes(eBytes)
	if !e.IsInt64() || e.Int64() <= 0 || e.Int64() > 1<<31-1 {
		return nil, errors.New("exponent out of range")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: int(e.Int64())}, nil
}
