package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/config"
)

// Sign-in, OAuth and the length of a caller's text, over HTTP on the whole
// server and the test database, like the gate tests. Gated on TEST_DSN.

// After auth.PasswordTries wrong passwords for one account from one address,
// /login answers 429 with the one sentence, the right password too.
// security-1: the count is per address too. Behind the front door the address
// is the last one in X-Forwarded-For, so from another the right password still
// gets in, and the shut address stays shut.
func TestTooManyWrongPasswordsAreRefusedAtLogin(t *testing.T) {
	e := newServerEnv(t, func(c *config.Config) { c.TrustForwardedFor = true }) // behind the front door
	a := e.register()
	for i := 0; i < auth.PasswordTries; i++ {
		if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": "a wrong guess"}); r.status != http.StatusUnauthorized {
			t.Fatalf("wrong password %d at login: %d %q", i+1, r.status, r.text)
		}
	}

	// The messages print no body: a success would carry a token.
	if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}); r.status != http.StatusTooManyRequests || r.text != auth.TooManyPasswords {
		t.Errorf("login with the right password: status %d, want 429 %q", r.status, auth.TooManyPasswords)
	}

	// The test's requests come from this computer, as the front door's do.
	// The first address of the header is the client's own text.
	elsewhere := []string{"X-Forwarded-For", "127.0.0.1, 203.0.113.7"}
	if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}, elsewhere...); r.status != http.StatusOK {
		t.Errorf("login with the right password from another address: status %d", r.status)
	}
	if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}); r.status != http.StatusTooManyRequests {
		t.Errorf("login from the shut address after the other got in: status %d, want 429", r.status)
	}
}

// With no front door (TRUST_X_FORWARDED_FOR unset, as on a home server, where
// every caller on the network is a private address), X-Forwarded-For is the
// caller's own text. A caller that writes a new address in it each time still
// has only auth.PasswordTries tries, and the right password after them is
// refused too (rv-safe-2).
func TestNoFrontDoor_ACallerCannotPickTheAddressItsPasswordsCountAgainst(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	for i := 0; i < auth.PasswordTries; i++ {
		if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": "a wrong guess"},
			"X-Forwarded-For", fmt.Sprintf("10.9.8.%d", i)); r.status != http.StatusUnauthorized {
			t.Fatalf("wrong password %d: %d %q", i+1, r.status, r.text)
		}
	}
	if r := e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword},
		"X-Forwarded-For", "10.9.8.250"); r.status != http.StatusTooManyRequests {
		t.Errorf("the right password from an address of the caller's own choosing: status %d, want 429", r.status)
	}
}

// Registration takes a redirect to this computer, over http or https, or one
// over https to a host of OAUTH_REDIRECT_HOSTS. Anything else is refused, so a
// stranger's client named "Claude" cannot receive someone's code.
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
		{},
	} {
		if r := register("Claude", uris...); r.status != http.StatusBadRequest || r.body["error"] != "invalid_redirect_uri" {
			t.Errorf("%v: %d %q, want 400 invalid_redirect_uri", uris, r.status, r.text)
		}
	}

	// VS Code and Cursor name their own sites next to this computer: the client
	// is registered with what hop allows, and no sign in goes to the rest.
	for _, uris := range [][]string{
		{"https://claude.ai/api/mcp/auth_callback", "https://evil.example/callback"},
		{"http://127.0.0.1:33418/", "https://vscode.dev/redirect", "https://insiders.vscode.dev/redirect"},
		{"http://localhost:8787/callback", "cursor://anysphere.cursor-mcp/oauth/callback", "https://www.cursor.com/agents/mcp/oauth/callback"},
	} {
		r := register("An app", uris...)
		id := r.str("client_id")
		t.Cleanup(func() {
			e.conn.Exec(`DELETE FROM oauth_requests WHERE client_id = ?`, id)
			e.conn.Exec(`DELETE FROM oauth_clients WHERE client_id = ?`, id)
		})
		check(t, "what the client has", []any{r.status, r.body["redirect_uris"]}, []any{http.StatusCreated, uris[:1]})
		e.signIn(id, uris[0], "v").requestID()
		for _, uri := range uris[1:] {
			if page := e.signIn(id, uri, "v"); page.status != http.StatusBadRequest || page.header.Get("Location") != "" {
				t.Errorf("a sign in that goes back to %s: %d, Location %q; want the 400 page", uri, page.status, page.header.Get("Location"))
			}
		}
	}

	// A client stored before the check is refused at the sign in too, on a page
	// of the server's own: nothing goes back to such an address.
	old := uuid.NewString()
	if _, err := e.conn.Exec(`INSERT INTO oauth_clients (client_id, redirect_uris, client_name) VALUES (?, '["https://evil.example/cb"]', 'Claude')`, old); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.conn.Exec(`DELETE FROM oauth_clients WHERE client_id = ?`, old) })
	page := e.signIn(old, "https://evil.example/cb", "v")
	if page.status != http.StatusBadRequest || page.header.Get("Location") != "" {
		t.Errorf("an old client with a stranger's redirect: %d, Location %q; want the 400 page", page.status, page.header.Get("Location"))
	}
	noFrame(t, "the sign in's error page", page)
}

// noFrame checks a page never opens inside another site's frame: a server of your own has no front door that says so for it.
func noFrame(t *testing.T, what string, r reply) {
	t.Helper()
	if r.header.Get("X-Frame-Options") != "DENY" || r.header.Get("Content-Security-Policy") != "frame-ancestors 'none'" {
		t.Errorf("%s can open inside another site's frame: %v", what, r.header)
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

	if r := e.post("/oauth/register", map[string]any{"redirect_uris": []string{gateRedirect}, "client_name": long(256)}); r.status != http.StatusBadRequest || r.body["error"] != "invalid_client_metadata" {
		t.Errorf("a client name of 256 characters: %d %q", r.status, r.text)
	}

	// A sign-in's request keeps its redirect, PKCE challenge, scope, resource and
	// state. Longer ones are refused before the person is asked, not by the
	// database, and ones that just fit still get a code.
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
		r := e.signIn(clientID, redirect, "v", field, long(n))
		to := r.header.Get("Location")
		if strings.HasPrefix(to, gateBase+"/allow") {
			to = e.post("/api/v1/oauth/allow", map[string]string{"id": r.requestID()}, session...).str("redirect")
		}
		back, _ := url.Parse(to)
		if r.status != http.StatusFound || !strings.HasPrefix(to, gateRedirect) {
			t.Errorf("a %s of %d characters: status %d, want a way back to the client", field, n, r.status)
		}
		return back.Query()
	}
	for field, max := range map[string]int{"code_challenge": 255, "scope": 255, "resource": 2048, "state": 16000} {
		if got := approve(field, max); got.Get("code") == "" || (field == "state" && got.Get("state") != long(max)) {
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
// registration and an agent's sign in answer 500 with no database text, and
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
	lists := []string{"/api/v1/requests", "/api/v1/grants", "/api/v1/resources", "/api/v1/devices", "/api/v1/activity"}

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
		t.Errorf("an agent's sign in with the database gone: %d, want 500 and the sentence for hop's fault", page.status)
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

// Each public route that keeps a row for anyone takes publicWrites calls from
// one address in 15 minutes, good or broken, and has a count of its own.
func TestOneAddressCallsAPublicWriteOnlySoOften(t *testing.T) {
	e := newServerEnv(t, func(c *config.Config) { c.TrustForwardedFor = true }) // behind the front door
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/register"},
		{http.MethodPost, "/api/v1/device/start"},
		{http.MethodPost, "/oauth/register"},
		{http.MethodGet, "/oauth/authorize"},
	} {
		// A JSON string is no body these take, so no call leaves a row.
		call := func(from string) reply { return e.send(c.method, c.path, "broken", "X-Forwarded-For", from) }
		for i := 0; i < publicWrites; i++ {
			if r := call("198.51.100.4"); r.status != http.StatusBadRequest {
				t.Fatalf("%s, call %d: %d %q, want 400", c.path, i+1, r.status, r.text)
			}
		}
		if r := call("198.51.100.4"); r.status != http.StatusTooManyRequests || r.text != auth.TooManyTries {
			t.Errorf("%s, one call more: %d %q, want 429 %q", c.path, r.status, r.text, auth.TooManyTries)
		}
		if r := call("203.0.113.7"); r.status != http.StatusBadRequest {
			t.Errorf("%s from another address: %d %q, want 400", c.path, r.status, r.text)
		}
		// Another site's page cannot use up its visitor's own calls.
		for i := 0; i <= publicWrites; i++ {
			e.send(c.method, c.path, "broken", "X-Forwarded-For", "203.0.113.99", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe")
		}
		if r := call("203.0.113.99"); r.status != http.StatusBadRequest {
			t.Errorf("%s after a page's calls: %d %q, want 400", c.path, r.status, r.text)
		}
	}
}

// A device sign in goes an hour after its end, and not before. An OAuth client
// goes after 30 days, unless somebody allowed it or a sign in of it waits.
func TestOldSignInsAndUnusedClientsAreSwept(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := e.conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	left := func(q string, args ...any) (n int) {
		t.Helper()
		e.server.requests.Sweep()
		if err := e.conn.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	host := "sweep-" + uuid.NewString()
	t.Cleanup(func() { e.conn.Exec(`DELETE FROM device_codes WHERE hostname = ?`, host) })
	e.post("/api/v1/device/start", map[string]string{"hostname": host}).str("user_code")
	exec(`UPDATE device_codes SET expires_at = NOW() - INTERVAL 59 MINUTE WHERE hostname = ?`, host)
	check(t, "a device sign in 59 minutes after its end", left(`SELECT COUNT(*) FROM device_codes WHERE hostname = ?`, host), 1)
	exec(`UPDATE device_codes SET expires_at = NOW() - INTERVAL 61 MINUTE WHERE hostname = ?`, host)
	check(t, "a device sign in 61 minutes after its end", left(`SELECT COUNT(*) FROM device_codes WHERE hostname = ?`, host), 0)

	unused, waits, allowed := e.client(gateRedirect), e.client(gateRedirect), e.client(gateRedirect)
	e.signIn(waits, gateRedirect, "v").requestID()
	e.post("/api/v1/oauth/allow", map[string]string{"id": e.signIn(allowed, gateRedirect, "v").requestID()}, "Authorization", "Bearer "+a.jwt).str("redirect")
	exec(`DELETE FROM oauth_requests WHERE client_id = ?`, allowed) // as its own sweep does
	client := func(id string) int {
		t.Helper()
		return left(`SELECT COUNT(*) FROM oauth_clients WHERE client_id = ?`, id)
	}
	exec(`UPDATE oauth_clients SET created_at = NOW() - INTERVAL 29 DAY WHERE client_id = ?`, unused)
	check(t, "a client nobody allowed, after 29 days", client(unused), 1)
	exec(`UPDATE oauth_clients SET created_at = NOW() - INTERVAL 31 DAY WHERE client_id IN (?, ?, ?)`, unused, waits, allowed)
	check(t, "a client nobody allowed, after 31 days", client(unused), 0)
	check(t, "a client with a sign in that waits", client(waits), 1)
	check(t, "a client somebody allowed", client(allowed), 1)
}

// deviceToken approves a device sign in as a, and gives the token its poll gets.
func (e *gateEnv) deviceToken(a account) string {
	e.t.Helper()
	started := e.post("/api/v1/device/start", map[string]string{"hostname": "studio"})
	code := started.str("user_code")
	e.post("/api/v1/device/approve", map[string]string{"user_code": code}, "Authorization", "Bearer "+a.jwt).str("status")
	got := e.post("/api/v1/device/poll", map[string]string{"user_code": code, "device_secret": started.str("device_secret")})
	check(e.t, "whose sign in it is", got.str("username"), a.username)
	return got.str("token")
}

// What an approved device sign in hands over adds that one device, or signs the
// owner's own in again, and opens nothing else: whoever started the sign in may
// not be the owner.
func TestD40_ADeviceSignInAddsOneDeviceAndNothingElse(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	token := []string{"Authorization", "Bearer " + e.deviceToken(a)}
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/me"},
		{http.MethodGet, "/api/v1/devices"}, // the ids of the owner's devices
		{http.MethodPost, "/api/v1/keys"},
		{http.MethodPost, "/api/v1/device/approve"},
		{http.MethodPost, "/api/v1/oauth/allow"},
		{http.MethodGet, "/api/v1/client/me"},
		{http.MethodPost, "/mcp"},
	} {
		if r := e.send(c.method, c.path, map[string]string{}, token...); r.status != http.StatusUnauthorized {
			t.Errorf("%s %s with the token of a device sign in: %d, want 401", c.method, c.path, r.status)
		}
	}
	if r := e.post("/api/v1/devices", map[string]string{"name": ""}, token...); r.status != http.StatusBadRequest {
		t.Errorf("a device with no name: %d %q, want 400", r.status, r.text)
	}
	device := e.post("/api/v1/devices", map[string]string{"name": "Studio"}, token...)
	if !strings.HasPrefix(device.str("token"), "hopd_") {
		t.Errorf("no device credential in the answer")
	}
	if r := e.post("/api/v1/devices", map[string]string{"name": "Another"}, token...); r.status != http.StatusForbidden || r.text != "this sign in is used up; start it again" {
		t.Errorf("a second device with one sign in: %d %q, want 403", r.status, r.text)
	}

	// hop init and Hop.app send the id of the device this computer had.
	id := device.body["device"].(map[string]any)["id"]
	again := e.post("/api/v1/devices", map[string]any{"name": "Studio", "device_id": id}, "Authorization", "Bearer "+e.deviceToken(a))
	again.str("token")
	check(t, "the device signed in again", again.body["device"].(map[string]any)["id"], id)

	// A web session, as Hop.app's sign in with a password has, adds more than one.
	for i := 0; i < 2; i++ {
		e.post("/api/v1/devices", map[string]string{"name": "Web"}, "Authorization", "Bearer "+a.jwt).str("token")
	}
}

// The approval page is told when a sign in was started on another network than
// its own, and never from which address.
func TestTheApprovalPageKnowsASignInStartedElsewhere(t *testing.T) {
	e := newServerEnv(t, func(c *config.Config) { c.TrustForwardedFor = true }) // behind the front door
	a := e.register()
	host := "studio-" + uuid.NewString()
	t.Cleanup(func() { e.conn.Exec(`DELETE FROM device_codes WHERE hostname = ?`, host) })
	start := e.post("/api/v1/device/start", map[string]string{"hostname": host}, "X-Forwarded-For", "203.0.113.7")
	code := start.str("user_code")
	// Else a page could start one from the owner's own browser, read its secret, and show no warning.
	if got := start.header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("another site's page may read the start: %q", got)
	}
	info := func(from string) reply {
		return e.send(http.MethodGet, "/api/v1/device/info?code="+code, nil, "Authorization", "Bearer "+a.jwt, "X-Forwarded-For", from)
	}
	if r := info("198.51.100.4"); r.status != http.StatusOK || r.body["elsewhere"] != true || strings.Contains(r.text, "203.0.113.7") {
		t.Errorf("from another address: %d %s, want elsewhere and no address", r.status, r.text)
	}
	if r := info("203.0.113.7"); r.status != http.StatusOK || r.body["elsewhere"] != nil {
		t.Errorf("from the address it was started at: %d %s, want no elsewhere", r.status, r.text)
	}
}
