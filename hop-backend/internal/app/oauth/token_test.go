package oauth

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testKey  = "oauth-signing-key-under-test"
	testIss  = "https://hop.test"
	testRsrc = "https://hop.test/mcp"
)

func TestAccessTokenRoundTrip(t *testing.T) {
	tok, ttl, err := mintAccessToken(testKey, testIss, testRsrc, "user-123", "client-abc", "hop")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if ttl <= 0 {
		t.Fatalf("expires_in should be positive, got %d", ttl)
	}
	uid, client, issued, err := NewVerifier(testKey, testRsrc).Verify(tok)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if uid != "user-123" || client != "client-abc" {
		t.Fatalf("got subject %q and client %q, want user-123 and client-abc", uid, client)
	}
	if ago := time.Since(issued); ago < 0 || ago > 5*time.Second {
		t.Errorf("issued %s ago, want just now", ago)
	}
}

func TestVerifyRejectsWrongKeyAudienceAndAlg(t *testing.T) {
	tok, _, _ := mintAccessToken(testKey, testIss, testRsrc, "u", "c", "hop")

	if _, _, _, err := NewVerifier("different-key", testRsrc).Verify(tok); err == nil {
		t.Fatal("wrong signing key accepted")
	}
	if _, _, _, err := NewVerifier(testKey, "https://hop.test/other").Verify(tok); err == nil {
		t.Fatal("wrong audience accepted")
	}

	// Right in all but the algorithm: hop signs with HS256 only.
	for _, m := range []jwt.SigningMethod{jwt.SigningMethodHS256, jwt.SigningMethodHS384, jwt.SigningMethodHS512} {
		tok, err := jwt.NewWithClaims(m, accessClaims{ClientID: "c", RegisteredClaims: jwt.RegisteredClaims{
			Issuer: testIss, Subject: "u", Audience: jwt.ClaimStrings{testRsrc},
			IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		}}).SignedString([]byte(testKey))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := NewVerifier(testKey, testRsrc).Verify(tok); (err == nil) != (m == jwt.SigningMethodHS256) {
			t.Errorf("a token signed with %s: %v; only HS256 may pass", m.Alg(), err)
		}
	}

	// A hop web-session-style token (different signing key, no aud) must NOT
	// validate as an /mcp access token — the whole point of the split key.
	webToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: "u",
	}).SignedString([]byte("web-jwt-secret"))
	if err != nil {
		t.Fatalf("web token: %v", err)
	}
	if _, _, _, err := NewVerifier(testKey, testRsrc).Verify(webToken); err == nil {
		t.Fatal("a foreign JWT validated as an access token")
	}
}

// A token signed with the right key, for the right audience, but with no
// expiry would never end, and one with no issue time could be from before a
// Disconnect: both are refused. The same token with both passes.
func TestVerifyRefusesATokenWithNoEndOrNoStart(t *testing.T) {
	sign := func(iat, exp *jwt.NumericDate) string {
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{ClientID: "c", RegisteredClaims: jwt.RegisteredClaims{
			Issuer: testIss, Subject: "u", Audience: jwt.ClaimStrings{testRsrc}, IssuedAt: iat, ExpiresAt: exp,
		}}).SignedString([]byte(testKey))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	v := NewVerifier(testKey, testRsrc)
	now, end := jwt.NewNumericDate(time.Now()), jwt.NewNumericDate(time.Now().Add(time.Hour))
	if uid, _, _, err := v.Verify(sign(now, nil)); err == nil {
		t.Fatalf("a token with no expiry was accepted for %q", uid)
	}
	if uid, _, _, err := v.Verify(sign(nil, end)); err == nil {
		t.Fatalf("a token with no issue time was accepted for %q", uid)
	}
	if uid, _, _, err := v.Verify(sign(now, end)); err != nil || uid != "u" {
		t.Fatalf("the same token with both: %q, %v", uid, err)
	}
}

func TestVerifyPKCE(t *testing.T) {
	verifier := "the-random-code-verifier-string-1234567890"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	if !verifyPKCE(verifier, challenge) {
		t.Fatal("correct verifier rejected")
	}
	if verifyPKCE("wrong-verifier", challenge) {
		t.Fatal("wrong verifier accepted")
	}
	if verifyPKCE(verifier, "not-the-challenge") {
		t.Fatal("wrong challenge accepted")
	}
}

func TestHashTokenStable(t *testing.T) {
	if hashToken("abc") != hashToken("abc") {
		t.Fatal("hashToken not stable")
	}
	if hashToken("abc") == hashToken("abd") {
		t.Fatal("hashToken collided")
	}
	if len(hashToken("abc")) != 64 {
		t.Fatal("hashToken should be 64 hex chars (SHA-256)")
	}
}
