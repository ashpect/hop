package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/google"
)

const middlewareSecret = "middleware-test-secret"

// call runs a request through AuthHandler and reports the status plus the
// identity the protected handler saw.
func call(t *testing.T, authz string) (int, *auth.Identity) {
	t.Helper()
	var seen *auth.Identity
	h := AuthHandler(middlewareSecret, nil, func(w http.ResponseWriter, r *http.Request) {
		if id, ok := auth.IdentityFromContext(r.Context()); ok {
			seen = id
		}
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec.Code, seen
}

func TestAuthHandlerAcceptsSessionTokens(t *testing.T) {
	token, err := auth.GenerateToken("u-1", "dana", middlewareSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	code, id := call(t, "Bearer "+token)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if id == nil || id.UserID != "u-1" || id.Username != "dana" {
		t.Fatalf("identity: %+v", id)
	}
}

// Google sign in's cookie and the token that adds a device are signed with the
// SAME secret as a web session, so the only thing keeping them out of the
// protected API is the purpose claim. This is the guard, tested against the
// worst case: a token of each purpose that also carries a valid-looking hop user id (contract, part 6,
// row 13).
func TestAuthHandlerRejectsPurposeStampedTokens(t *testing.T) {
	for _, purpose := range []string{google.PurposeStart, google.PurposeDone, auth.PurposeAddDevice} {
		loaded, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"purpose":  purpose,
			"uid":      "u-1",
			"username": "dana",
			"sub":      "1234567890",
			"exp":      time.Now().Add(time.Hour).Unix(),
		}).SignedString([]byte(middlewareSecret))
		if err != nil {
			t.Fatal(err)
		}

		code, id := call(t, "Bearer "+loaded)
		if code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d; the token opened a session as %+v", purpose, code, id)
		}
		if id != nil {
			t.Fatalf("%s: the protected handler ran with identity %+v", purpose, id)
		}
	}
}

func TestAuthHandlerRejectsMissingAndForeignTokens(t *testing.T) {
	foreign, err := auth.GenerateToken("u-1", "dana", "a-different-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := auth.GenerateToken("u-1", "dana", middlewareSecret, -time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// Signed with the right secret, but with no expiry: it would never end.
	endless, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"uid": "u-1", "username": "dana", "sub": "u-1", "iat": time.Now().Unix(),
	}).SignedString([]byte(middlewareSecret))
	if err != nil {
		t.Fatal(err)
	}

	// Right in all but the algorithm: hop signs with HS256 only.
	signed := func(m jwt.SigningMethod) string {
		tok, err := jwt.NewWithClaims(m, jwt.MapClaims{
			"uid": "u-1", "username": "dana", "sub": "u-1", "exp": time.Now().Add(time.Hour).Unix(),
		}).SignedString([]byte(middlewareSecret))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	if code, _ := call(t, "Bearer "+signed(jwt.SigningMethodHS256)); code != http.StatusOK {
		t.Fatalf("the same token with HS256: status %d", code)
	}

	for _, tc := range []struct{ name, authz string }{
		{"missing", ""},
		{"not bearer", "Basic abc"},
		{"empty bearer", "Bearer "},
		{"garbage", "Bearer not.a.jwt"},
		{"foreign secret", "Bearer " + foreign},
		{"expired", "Bearer " + expired},
		{"no expiry", "Bearer " + endless},
		{"HS384", "Bearer " + signed(jwt.SigningMethodHS384)},
		{"HS512", "Bearer " + signed(jwt.SigningMethodHS512)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code, id := call(t, tc.authz); code != http.StatusUnauthorized {
				t.Fatalf("status %d, identity %+v", code, id)
			}
		})
	}
}
