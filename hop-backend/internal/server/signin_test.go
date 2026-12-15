package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// Sign-in, OAuth and the length of a caller's text, over HTTP on the whole
// server and the test database, like the gate tests. Gated on TEST_DSN.

// words is s with every run of white space made one space, to read a page.
func words(s string) string { return strings.Join(strings.Fields(s), " ") }

// After auth.PasswordTries wrong passwords for one account from one address,
// /login answers 429 with the one sentence and the OAuth consent page refuses
// the same way, the right password too. The two share one count. security-1:
// the count is per address too. Behind the front door the address is the last
// one in X-Forwarded-For, so from another the right password still gets in,
// and the shut address stays shut.
func TestTooManyWrongPasswordsAreRefusedAtLoginAndConsent(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	clientID := e.client(gateRedirect)
	verifier := uuid.NewString() + uuid.NewString()

	for i := 0; i < auth.PasswordTries; i++ {
		if i%2 == 0 {
			if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": "a wrong guess"}); r.status != http.StatusUnauthorized {
				t.Fatalf("wrong password %d at login: %d %q", i+1, r.status, r.text)
			}
		} else if r := e.consent(clientID, gateRedirect, a.username, "a wrong guess", verifier); r.status != http.StatusUnauthorized {
			t.Fatalf("wrong password %d at consent: %d", i+1, r.status)
		}
	}

	// The messages print no body or Location: a success would carry a token or a code.
	if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}); r.status != http.StatusTooManyRequests || r.text != auth.TooManyPasswords {
		t.Errorf("login with the right password: status %d, want 429 %q", r.status, auth.TooManyPasswords)
	}
	r := e.consent(clientID, gateRedirect, a.username, gatePassword, verifier)
	if r.status != http.StatusTooManyRequests || !strings.Contains(r.text, auth.TooManyPasswords) || r.header.Get("Location") != "" {
		t.Errorf("consent with the right password: status %d, redirected %v; want 429 and the sentence on the page", r.status, r.header.Get("Location") != "")
	}

	// The test's requests come from this computer, as the front door's do.
	// The first address of the header is the client's own text.
	elsewhere := []string{"X-Forwarded-For", "127.0.0.1, 203.0.113.7"}
	if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}, elsewhere...); r.status != http.StatusOK {
		t.Errorf("login with the right password from another address: status %d", r.status)
	}
	if r := e.consent(clientID, gateRedirect, a.username, gatePassword, verifier, elsewhere...); r.status != http.StatusFound || r.header.Get("Location") == "" {
		t.Errorf("consent with the right password from another address: status %d", r.status)
	}
	if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}); r.status != http.StatusTooManyRequests {
		t.Errorf("login from the shut address after the other got in: status %d, want 429", r.status)
	}
}

// Registration takes a redirect to this computer, over http or https, or one
// over https to a host of OAUTH_REDIRECT_HOSTS. Anything else is refused, so a
// stranger's client named "Claude" cannot receive someone's code. The consent
// page says where Approve sends the person, and how long the access lasts.
func TestOAuthSendsSignInsOnlyToKnownPlaces(t *testing.T) {
	e := newGateEnv(t, false)
	register := func(name string, uris ...string) reply {
		return e.post("/oauth/register", map[string]any{"redirect_uris": uris, "client_name": name})
	}

	for _, uri := range []string{
		"https://claude.ai/api/mcp/auth_callback",
		"https://chatgpt.com/connector_platform_oauth_redirect",
		"http://localhost:6274/oauth/callback",
		"http://127.0.0.1:33418/callback",
		"https://[::1]:8443/callback",
	} {
		if r := register("Claude", uri); r.status != http.StatusCreated {
			t.Errorf("%s: %d %q, want 201", uri, r.status, r.text)
		} else {
			e.conn.Exec(`DELETE FROM oauth_clients WHERE client_id = ?`, r.str("client_id"))
		}
	}
	for _, uris := range [][]string{
		{"https://evil.example/callback"},
		{"http://claude.ai/api/mcp/auth_callback"}, // not https
		{"https://claude.ai.evil.example/callback"},
		{"https://claude.ai@evil.example/callback"},
		{"https://evil.example@claude.ai/callback"},
		{"http://192.168.1.20/callback"},
		{"cursor://anysphere.cursor-mcp/oauth/callback"},
		{"/callback"},
		{"https://claude.ai/api/mcp/auth_callback", "https://evil.example/callback"},
		{},
	} {
		if r := register("Claude", uris...); r.status != http.StatusBadRequest || r.body["error"] != "invalid_redirect_uri" {
			t.Errorf("%v: %d %q, want 400 invalid_redirect_uri", uris, r.status, r.text)
		}
	}

	authorizePage := func(clientID, redirect string) reply {
		return e.send(http.MethodGet, "/oauth/authorize?"+url.Values{
			"response_type": {"code"}, "code_challenge_method": {"S256"}, "code_challenge": {"abc"},
			"client_id": {clientID}, "redirect_uri": {redirect},
		}.Encode(), nil)
	}

	// The page says where the sign-in goes, and how long the access lasts.
	for redirect, where := range map[string]string{
		"https://claude.ai/api/mcp/auth_callback": "claude.ai",
		gateRedirect: "an app on this computer",
	} {
		page := authorizePage(e.client(redirect), redirect)
		for _, want := range []string{
			"After you approve, hop sends you back to " + where + ".",
			"If you approve, this app can act as you on hop for as long as it renews its access at least once every 30 days. " +
				"Hop has no way to take the access back, so approve only an app you trust.",
		} {
			if page.status != http.StatusOK || !strings.Contains(words(page.text), want) {
				t.Errorf("consent page for %s: %d, no %q", redirect, page.status, want)
			}
		}
	}

	// A client stored before the check is refused at the consent page too.
	old := uuid.NewString()
	if _, err := e.conn.Exec(`INSERT INTO oauth_clients (client_id, redirect_uris, client_name) VALUES (?, '["https://evil.example/cb"]', 'Claude')`, old); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.conn.Exec(`DELETE FROM oauth_clients WHERE client_id = ?`, old) })
	page := authorizePage(old, "https://evil.example/cb")
	if page.status != http.StatusBadRequest || page.header.Get("Location") != "" {
		t.Errorf("an old client with a stranger's redirect: %d, Location %q; want the 400 page", page.status, page.header.Get("Location"))
	}
}

// Text longer than its column is a 400 that says the limit, not a 500, and a
// hostname is cut at a character.
func TestTextLongerThanItsColumnIsRefusedPlainly(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	session := []string{"Authorization", "Bearer " + a.jwt}
	long := func(n int) string { return strings.Repeat("x", n) }

	// The messages print no body: a success would carry a key.
	const tooLong = "label must be at most 100 characters"
	if r := e.post("/api/v1/keys", map[string]string{"label": long(101)}, session...); r.status != http.StatusBadRequest || r.text != tooLong {
		t.Errorf("a key label of 101 characters: status %d, want 400 %q", r.status, tooLong)
	}
	if r := e.post("/api/v1/keys", map[string]string{"label": strings.Repeat("é", 100)}, session...); r.status != http.StatusOK {
		t.Errorf("a key label of 100 characters: status %d", r.status)
	}

	t.Cleanup(func() { e.conn.Exec(`DELETE FROM pairing_codes WHERE user_id = ?`, a.id) }) // before the account's
	code := e.post("/api/v1/pair/start", nil, session...).str("code")
	if r := e.post("/api/v1/pair/claim", map[string]string{"code": code, "label": long(101)}); r.status != http.StatusBadRequest || r.text != tooLong {
		t.Errorf("a pairing claim with a label of 101 characters: status %d, want 400 %q", r.status, tooLong)
	}
	if r := e.post("/api/v1/pair/claim", map[string]string{"code": code, "label": "openclaw"}); r.status != http.StatusOK {
		t.Errorf("the same code with a short label: status %d", r.status)
	}

	if r := e.post("/oauth/register", map[string]any{"redirect_uris": []string{gateRedirect}, "client_name": long(256)}); r.status != http.StatusBadRequest || r.body["error"] != "invalid_client_metadata" {
		t.Errorf("a client name of 256 characters: %d %q", r.status, r.text)
	}

	// A sign-in's code keeps its redirect, PKCE challenge, scope and resource.
	// Longer ones are refused before the password is asked, not by the database
	// after it, and ones that just fit still get a code.
	redirect := gateRedirect + "/" + long(2048-len(gateRedirect)-1) // 2048 characters
	if r := e.post("/oauth/register", map[string]any{"redirect_uris": []string{redirect + "x"}}); r.status != http.StatusBadRequest ||
		r.body["error"] != "invalid_redirect_uri" || r.body["error_description"] != "each redirect_uri must be at most 2048 characters" {
		t.Errorf("a redirect of 2049 characters: %d %q", r.status, r.text)
	}
	// "&" is one byte in a client's body but six once stored as JSON. The body
	// is sent as written: e.post would escape the "&" itself.
	amps := `"` + gateRedirect + "?" + strings.Repeat("&", 2000) + `"`
	resp, err := http.Post(e.url+"/oauth/register", "application/json",
		strings.NewReader(`{"redirect_uris":[`+amps+strings.Repeat(","+amps, 6)+`]}`))
	if err != nil {
		t.Fatal(err)
	}
	var refused map[string]string
	json.NewDecoder(resp.Body).Decode(&refused)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || refused["error_description"] != "redirect_uris are too long to store" {
		t.Errorf("seven redirects of 2000 \"&\": %d %v", resp.StatusCode, refused)
	}
	clientID := e.client(redirect)
	approve := func(field string, n int) url.Values {
		form := url.Values{
			"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect},
			"code_challenge": {"abc"}, "code_challenge_method": {"S256"},
			"action": {"approve"}, "username": {a.username}, "password": {gatePassword},
		}
		form.Set(field, long(n))
		r := e.post("/oauth/authorize", form)
		to, _ := url.Parse(r.header.Get("Location"))
		if r.status != http.StatusFound {
			t.Errorf("approve with a %s of %d characters: status %d, want a redirect", field, n, r.status)
		}
		return to.Query()
	}
	for field, max := range map[string]int{"code_challenge": 255, "scope": 255, "resource": 2048} {
		if got := approve(field, max); got.Get("code") == "" {
			t.Errorf("a %s of %d characters: no code, error %q", field, max, got.Get("error_description"))
		}
		want := fmt.Sprintf("%s must be at most %d characters", field, max)
		if got := approve(field, max+1); got.Get("error") != "invalid_request" || got.Get("error_description") != want || got.Get("code") != "" {
			t.Errorf("a %s of %d characters: error %q %q, want invalid_request %q", field, max+1, got.Get("error"), got.Get("error_description"), want)
		}
	}

	name := "gate" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	if r := e.post("/api/v1/register", map[string]string{"username": name, "name": "Gate Test", "email": long(244) + "@example.test", "password": gatePassword}); r.status != http.StatusBadRequest || r.text != "email must be at most 255 characters" {
		t.Errorf("an email of 257 characters: %d %q", r.status, r.text)
	}

	started := e.post("/api/v1/device/start", map[string]string{"hostname": long(119) + "é and more"})
	if started.status != http.StatusOK {
		t.Errorf("a hostname cut inside a character: %d %q", started.status, started.text)
	} else {
		e.conn.Exec(`DELETE FROM device_codes WHERE hostname LIKE ?`, long(119)+"%")
	}
}

// With the database gone, sign-up, login, /me, the dashboard's lists, client
// registration and the consent page answer 500 with no database text, and
// none of them says the account or the client is missing. /me and the lists
// say so only for an account that does not exist.
func TestNoDatabaseTextLeavesTheServer(t *testing.T) {
	e := newGateEnv(t, false)
	session, err := auth.GenerateToken(uuid.NewString(), "gatedown", "jwt-secret-under-test", time.Hour) // newGateEnv's JWT secret
	if err != nil {
		t.Fatal(err)
	}
	bearer := []string{"Authorization", "Bearer " + session}
	if r := e.send(http.MethodGet, "/api/v1/me", nil, bearer...); r.status != http.StatusNotFound || r.text != "User not found" {
		t.Errorf("/api/v1/me of an account that does not exist: %d %q, want 404 %q", r.status, r.text, "User not found")
	}
	lists := []string{"/api/v1/requests", "/api/v1/grants", "/api/v1/resources", "/api/v1/hops"}
	for _, path := range lists {
		if r := e.send(http.MethodGet, path, nil, bearer...); r.status != http.StatusNotFound || r.text != "user not found" {
			t.Errorf("%s of an account that does not exist: %d %q, want 404 %q", path, r.status, r.text, "user not found")
		}
	}

	e.db.Close()
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		if r := e.send(method, "/api/v1/me", nil, bearer...); r.status != http.StatusInternalServerError || r.text != "internal error" {
			t.Errorf("%s /api/v1/me with the database gone: %d %q, want 500 %q", method, r.status, r.text, "internal error")
		}
	}
	for _, path := range lists {
		if r := e.send(http.MethodGet, path, nil, bearer...); r.status != http.StatusInternalServerError || r.text != "internal error" {
			t.Errorf("%s with the database gone: %d %q, want 500 %q", path, r.status, r.text, "internal error")
		}
	}
	page := e.send(http.MethodGet, "/oauth/authorize?"+url.Values{"client_id": {uuid.NewString()}, "redirect_uri": {gateRedirect}}.Encode(), nil)
	if text := html.UnescapeString(page.text); page.status != http.StatusInternalServerError ||
		!strings.Contains(text, "Something went wrong on hop's side. Try again.") || strings.Contains(text, "unknown client_id") {
		t.Errorf("the consent page with the database gone: %d, want 500 and the sentence for hop's fault", page.status)
	}
	for _, c := range []struct {
		path string
		body any
		want string
	}{
		{"/api/v1/register", map[string]string{"username": "gatedown", "name": "Gate", "email": "d@example.test", "password": gatePassword}, "internal error"},
		{"/api/v1/login", map[string]string{"username": "gatedown", "password": gatePassword}, "internal error"},
		{"/oauth/register", map[string]any{"redirect_uris": []string{gateRedirect}, "client_name": "Gate"},
			`{"error":"server_error","error_description":"internal error"}`},
	} {
		if r := e.post(c.path, c.body); r.status != http.StatusInternalServerError || r.text != c.want {
			t.Errorf("%s with the database gone: %d %q, want 500 %q", c.path, r.status, r.text, c.want)
		}
	}
}

// Claims of one pairing code sent at the same moment: one wins a key, and the
// others get 409. The owner's key list holds the winners' keys and nothing
// else: a claim that loses makes no key, not even a revoked one.
func TestClaimsOfOnePairingCodeAtOnceMakeOneKey(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	session := []string{"Authorization", "Bearer " + a.jwt}
	t.Cleanup(func() { e.conn.Exec(`DELETE FROM pairing_codes WHERE user_id = ?`, a.id) }) // before the account's

	var won []string // the prefix of each round's key
	for round := 0; round < 3; round++ {
		code := e.post("/api/v1/pair/start", nil, session...).str("code")
		status, prefix := make([]int, 10), make([]string, 10)
		var wg sync.WaitGroup
		for i := range status {
			wg.Add(1)
			go func() {
				defer wg.Done()
				resp, err := http.Post(e.url+"/api/v1/pair/claim", "application/json", strings.NewReader(`{"code":"`+code+`"}`))
				if err != nil {
					return // status 0 fails the count below
				}
				defer resp.Body.Close()
				var key struct {
					Prefix string `json:"prefix"`
				}
				json.NewDecoder(resp.Body).Decode(&key) // a 409 is plain text
				status[i], prefix[i] = resp.StatusCode, key.Prefix
			}()
		}
		wg.Wait()
		counts := map[int]int{}
		for i, s := range status {
			if counts[s]++; s == http.StatusOK {
				won = append(won, prefix[i])
			}
		}
		if counts[http.StatusOK] != 1 || counts[http.StatusConflict] != 9 {
			t.Fatalf("round %d, 10 claims at once: %v, want one 200 and nine 409", round+1, counts)
		}
	}

	var listed []string
	keys, _ := e.send(http.MethodGet, "/api/v1/keys", nil, session...).body["keys"].([]any)
	for _, k := range keys {
		if k, _ := k.(map[string]any); k["revoked"] == false {
			listed = append(listed, fmt.Sprint(k["prefix"]))
		} else {
			listed = append(listed, fmt.Sprint(k["prefix"], " (revoked)"))
		}
	}
	slices.Sort(won)
	slices.Sort(listed)
	if !slices.Equal(listed, won) {
		t.Errorf("the owner's keys: %v, want only the winners' %v", listed, won)
	}
}

// The device approval page's lookup needs a signed-in account now: the count
// of wrong codes is kept per account.
func TestDeviceInfoNeedsASignedInAccount(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	if r := e.send(http.MethodGet, "/api/v1/device/info?code=HOP-ABCDEF", nil); r.status != http.StatusUnauthorized {
		t.Errorf("device info with no account: %d %q, want 401", r.status, r.text)
	}
	if r := e.send(http.MethodGet, "/api/v1/device/info?code=HOP-ABCDEF", nil, "Authorization", "Bearer "+a.jwt); r.status != http.StatusNotFound {
		t.Errorf("device info signed in, unknown code: %d %q, want 404", r.status, r.text)
	}
}
