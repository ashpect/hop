package clerkauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Network-free by construction: the test generates its own RSA keypair and
// serves the matching JWKS from an httptest server, so CI never reaches out to
// a Clerk instance.

const (
	testKid   = "test-key-1"
	testEmail = "signer@example.com"
)

type fakeIssuer struct {
	key    *rsa.PrivateKey
	kid    string
	srv    *httptest.Server
	hits   atomic.Int64 // how many times the JWKS endpoint was fetched
	broken atomic.Bool  // serve a 500 instead of the keys
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating key: %v", err)
	}
	fi := &fakeIssuer{key: key, kid: testKid}
	fi.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/jwks.json" {
			http.NotFound(w, r)
			return
		}
		fi.hits.Add(1)
		if fi.broken.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{fi.jwk()}})
	}))
	t.Cleanup(fi.srv.Close)
	return fi
}

func (f *fakeIssuer) jwk() map[string]string {
	pub := f.key.Public().(*rsa.PublicKey)
	return map[string]string{
		"kty": "RSA",
		"use": "sig",
		"alg": "RS256",
		"kid": f.kid,
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func (f *fakeIssuer) issuer() string { return f.srv.URL }

// mint signs a token with the issuer's key. The mutators let each test bend
// exactly one thing.
func (f *fakeIssuer) mint(t *testing.T, mutate ...func(claims jwt.MapClaims, header map[string]any)) string {
	t.Helper()
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"iss":   f.issuer(),
		"sub":   "user_clerk_123",
		"azp":   "http://localhost:5174",
		"email": testEmail,
		"iat":   now.Unix(),
		"nbf":   now.Add(-time.Minute).Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}
	header := map[string]any{"kid": f.kid}
	for _, m := range mutate {
		m(claims, header)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	for k, v := range header {
		tok.Header[k] = v
	}
	signed, err := tok.SignedString(f.key)
	if err != nil {
		t.Fatalf("signing: %v", err)
	}
	return signed
}

func newTestVerifier(fi *fakeIssuer, parties ...string) *Verifier {
	v := NewVerifier(Config{Issuer: fi.issuer(), AuthorizedParties: parties})
	v.refreshInterval = 0 // no throttle: tests want deterministic refetches
	return v
}

func TestVerifyHappyPath(t *testing.T) {
	fi := newFakeIssuer(t)
	v := newTestVerifier(fi, "http://localhost:5174")

	id, err := v.Verify(context.Background(), fi.mint(t))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if id.Subject != "user_clerk_123" {
		t.Errorf("subject: got %q", id.Subject)
	}
	if id.Email != testEmail {
		t.Errorf("email: got %q", id.Email)
	}
}

func TestVerifyCachesKeys(t *testing.T) {
	fi := newFakeIssuer(t)
	v := newTestVerifier(fi)

	for i := 0; i < 3; i++ {
		if _, err := v.Verify(context.Background(), fi.mint(t)); err != nil {
			t.Fatalf("verify %d: %v", i, err)
		}
	}
	if got := fi.hits.Load(); got != 1 {
		t.Errorf("JWKS fetched %d times, want 1 (keys must be cached)", got)
	}
}

func TestVerifyRejects(t *testing.T) {
	fi := newFakeIssuer(t)

	// A second, unrelated keypair: signatures from it must never verify.
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	foreignSigned := func() string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": fi.issuer(), "sub": "user_clerk_123",
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		tok.Header["kid"] = testKid // claims the REAL kid, wrong key
		s, err := tok.SignedString(otherKey)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}()

	hs256 := func() string {
		// Algorithm confusion: an HS256 token whose "key" is the public
		// modulus. Pinning RS256 is what refuses it.
		s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"iss": fi.issuer(), "sub": "user_clerk_123",
			"exp": time.Now().Add(time.Hour).Unix(),
		}).SignedString(fi.key.PublicKey.N.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}()

	cases := []struct {
		name    string
		token   string
		parties []string
	}{
		{"expired", fi.mint(t, func(c jwt.MapClaims, _ map[string]any) {
			c["exp"] = time.Now().Add(-time.Hour).Unix()
			c["iat"] = time.Now().Add(-2 * time.Hour).Unix()
		}), nil},
		{"no expiry at all", fi.mint(t, func(c jwt.MapClaims, _ map[string]any) {
			delete(c, "exp")
		}), nil},
		{"not yet valid", fi.mint(t, func(c jwt.MapClaims, _ map[string]any) {
			c["nbf"] = time.Now().Add(time.Hour).Unix()
		}), nil},
		{"wrong issuer", fi.mint(t, func(c jwt.MapClaims, _ map[string]any) {
			c["iss"] = "https://evil.clerk.accounts.dev"
		}), nil},
		{"unauthorized party", fi.mint(t, func(c jwt.MapClaims, _ map[string]any) {
			c["azp"] = "https://evil.example.com"
		}), []string{"http://localhost:5174"}},
		{"unknown kid", fi.mint(t, func(_ jwt.MapClaims, h map[string]any) {
			h["kid"] = "rotated-away"
		}), nil},
		{"no kid", fi.mint(t, func(_ jwt.MapClaims, h map[string]any) {
			delete(h, "kid")
		}), nil},
		{"no subject", fi.mint(t, func(c jwt.MapClaims, _ map[string]any) {
			delete(c, "sub")
		}), nil},
		{"foreign signing key", foreignSigned, nil},
		{"hs256 algorithm confusion", hs256, nil},
		{"empty", "", nil},
		{"garbage", "not.a.jwt", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := newTestVerifier(fi, tc.parties...)
			id, err := v.Verify(context.Background(), tc.token)
			if err == nil {
				t.Fatalf("accepted a %s token: %+v", tc.name, id)
			}
			if !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("want ErrInvalidToken, got %v", err)
			}
		})
	}
}

// A token whose azp is absent still verifies with an allowlist configured:
// Clerk omits azp for non-browser tokens, and refusing those would break
// server-side use without adding safety (iss + signature already bind them).
func TestVerifyMissingAZPAllowed(t *testing.T) {
	fi := newFakeIssuer(t)
	v := newTestVerifier(fi, "http://localhost:5174")

	tok := fi.mint(t, func(c jwt.MapClaims, _ map[string]any) { delete(c, "azp") })
	if _, err := v.Verify(context.Background(), tok); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

// Rotation: a token signed with a key the cache has never seen triggers ONE
// refetch, and verifies once the issuer publishes it.
func TestVerifyRefetchesOnUnknownKid(t *testing.T) {
	fi := newFakeIssuer(t)
	v := newTestVerifier(fi)

	if _, err := v.Verify(context.Background(), fi.mint(t)); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	before := fi.hits.Load()

	fi.kid = "test-key-2" // issuer rotates; new tokens carry the new kid
	if _, err := v.Verify(context.Background(), fi.mint(t)); err != nil {
		t.Fatalf("after rotation: %v", err)
	}
	if got := fi.hits.Load(); got != before+1 {
		t.Errorf("JWKS fetched %d times after rotation, want %d", got, before+1)
	}
}

func TestVerifyUnreachableJWKS(t *testing.T) {
	fi := newFakeIssuer(t)
	fi.broken.Store(true)
	v := newTestVerifier(fi)

	if _, err := v.Verify(context.Background(), fi.mint(t)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken when the JWKS is unreachable, got %v", err)
	}
}

func TestVerifyDisabledWithoutIssuer(t *testing.T) {
	v := NewVerifier(Config{})
	if v.Enabled() {
		t.Fatal("an empty issuer must leave Clerk auth disabled")
	}
	if _, err := v.Verify(context.Background(), "anything"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}

func TestJWKSURLDerivation(t *testing.T) {
	if got := (Config{Issuer: "https://x.clerk.accounts.dev/"}).jwksURL(); got != "https://x.clerk.accounts.dev/.well-known/jwks.json" {
		t.Errorf("derived: %q", got)
	}
	if got := (Config{Issuer: "https://x.clerk.accounts.dev", JWKSURL: "https://keys.example/jwks"}).jwksURL(); got != "https://keys.example/jwks" {
		t.Errorf("override: %q", got)
	}
}

func TestParseJWKSSkipsUnusableKeys(t *testing.T) {
	if _, err := parseJWKS([]byte(`{"keys":[{"kty":"EC","kid":"a"},{"kty":"RSA","kid":"b","use":"enc"}]}`)); err == nil {
		t.Fatal("a JWKS with no usable RSA signing key must be an error")
	}
	if _, err := parseJWKS([]byte(`not json`)); err == nil {
		t.Fatal("malformed JWKS accepted")
	}
}
