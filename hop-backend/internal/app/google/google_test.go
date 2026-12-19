package google

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testClient = "the-client"
	testNonce  = "the-nonce-of-the-cookie"
)

// idToken signs claims with a key hop never reads, as the stand-in does.
func idToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("any key"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// good is the claims of a good ID token, with the changes given; a nil value
// takes the claim out.
func good(change jwt.MapClaims) jwt.MapClaims {
	c := jwt.MapClaims{
		"iss": "https://accounts.google.com", "aud": testClient, "sub": "1234567890",
		"email": "maya@example.test", "email_verified": true, "name": "Maya Iyer", "nonce": testNonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
	for k, v := range change {
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
	}
	return c
}

// The ID token's claims, with no database (contract, part 6, row 4): the
// issuer, the client, the end with 5 seconds of leeway, the nonce and the sub,
// then the email Google must have verified.
func TestIDTokenClaims(t *testing.T) {
	h := NewHandler(Config{ClientID: testClient, ClientSecret: "s", PublicBaseURL: "https://hop.test", JWTSecret: "j"}, nil)
	past := time.Now().Add(-time.Minute).Unix()
	for _, c := range []struct {
		what   string
		change jwt.MapClaims
		want   error // nil: good; errUnverified; errAgain: any other error
	}{
		{"a good token", nil, nil},
		{"the issuer with no https", jwt.MapClaims{"iss": "accounts.google.com"}, nil},
		{"aud a list with the client", jwt.MapClaims{"aud": []string{"another", testClient}}, nil},
		{"an exp 2 seconds past, within the leeway", jwt.MapClaims{"exp": time.Now().Add(-2 * time.Second).Unix()}, nil},
		{"no name", jwt.MapClaims{"name": nil}, nil},
		{"another issuer", jwt.MapClaims{"iss": "https://accounts.google.com.evil.example"}, errAgain},
		{"no issuer", jwt.MapClaims{"iss": nil}, errAgain},
		{"another client's aud", jwt.MapClaims{"aud": "another-client"}, errAgain},
		{"a list without the client", jwt.MapClaims{"aud": []string{"a", "b"}}, errAgain},
		{"no aud", jwt.MapClaims{"aud": nil}, errAgain},
		{"a past exp", jwt.MapClaims{"exp": past}, errAgain},
		{"no exp", jwt.MapClaims{"exp": nil}, errAgain},
		{"another nonce", jwt.MapClaims{"nonce": "another"}, errAgain},
		{"no nonce", jwt.MapClaims{"nonce": nil}, errAgain},
		{"an empty sub", jwt.MapClaims{"sub": ""}, errAgain},
		{"no sub", jwt.MapClaims{"sub": nil}, errAgain},
		{"a sub of 256 characters", jwt.MapClaims{"sub": strings.Repeat("1", 256)}, errAgain},
		{"a sub with a space", jwt.MapClaims{"sub": "12 34"}, errAgain},
		{"email_verified false", jwt.MapClaims{"email_verified": false}, errUnverified},
		{"no email_verified", jwt.MapClaims{"email_verified": nil}, errUnverified},
		{`email_verified the string "true"`, jwt.MapClaims{"email_verified": "true"}, errUnverified},
		{"email_verified 1", jwt.MapClaims{"email_verified": 1}, errUnverified},
		{"no email", jwt.MapClaims{"email": nil}, errUnverified},
		{"an empty email", jwt.MapClaims{"email": ""}, errUnverified},
		{"an email of 256 characters", jwt.MapClaims{"email": strings.Repeat("m", 244) + "@example.test"}, errUnverified},
	} {
		id, err := h.readIDToken(idToken(t, good(c.change)), testNonce)
		switch {
		case c.want == nil && (err != nil || id.sub == "" || id.email == "" || id.sub != good(c.change)["sub"]):
			t.Errorf("%s: %+v, %v; want the identity", c.what, id, err)
		case c.want == errUnverified && !errors.Is(err, errUnverified):
			t.Errorf("%s: %+v, %v; want unverified", c.what, id, err)
		case c.want == errAgain && (err == nil || errors.Is(err, errUnverified)):
			t.Errorf("%s: %+v, %v; want refused", c.what, id, err)
		}
	}
	if id, _ := h.readIDToken(idToken(t, good(nil)), testNonce); id.name != "Maya Iyer" || id.email != "maya@example.test" {
		t.Errorf("the identity: %+v", id)
	}

	// An algorithm golang-jwt does not know, and what is not a JWT at all.
	head := `eyJhbGciOiJYWDk5OSIsInR5cCI6IkpXVCJ9` // {"alg":"XX999","typ":"JWT"}
	parts := strings.Split(idToken(t, good(nil)), ".")
	for what, raw := range map[string]string{"an unknown alg": head + "." + parts[1] + "." + parts[2], "not a JWT": "x", "empty": ""} {
		if _, err := h.readIDToken(raw, testNonce); err == nil || errors.Is(err, errUnverified) {
			t.Errorf("%s: %v, want refused", what, err)
		}
	}

	// With the stand-in, the issuer is exactly its address, and Google's is not.
	fake := NewHandler(Config{ClientID: testClient, ClientSecret: "s", FakeGoogle: "http://127.0.0.1:4100", JWTSecret: "j"}, nil)
	if _, err := fake.readIDToken(idToken(t, good(jwt.MapClaims{"iss": "http://127.0.0.1:4100"})), testNonce); err != nil {
		t.Errorf("the stand-in's issuer: %v", err)
	}
	for _, iss := range []string{"https://accounts.google.com", "http://127.0.0.1:4100/", "http://127.0.0.1:4101"} {
		if _, err := fake.readIDToken(idToken(t, good(jwt.MapClaims{"iss": iss})), testNonce); err == nil {
			t.Errorf("with the stand-in, the issuer %q was taken", iss)
		}
	}
}

// errAgain stands for any refusal but errUnverified in the table above.
var errAgain = errors.New("again")

// A hand-over is spent once, even by swaps at the same moment, and is
// forgotten once its time has passed.
func TestAHandOverIsSpentOnce(t *testing.T) {
	s := &spent{until: map[string]time.Time{}}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.take("h", time.Now().Add(time.Minute)) {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 || !s.has("h") {
		t.Fatalf("%d swaps got the session, spent %v; want exactly one", wins.Load(), s.has("h"))
	}
	s.take("old", time.Now().Add(-time.Second))
	s.take("new", time.Now().Add(time.Minute))
	if s.has("old") || !s.has("new") || !s.has("h") {
		t.Errorf("after a sweep: old %v, new %v, h %v; want only old forgotten", s.has("old"), s.has("new"), s.has("h"))
	}
}
