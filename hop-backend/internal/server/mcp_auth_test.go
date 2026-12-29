package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/db"
)

// The gate in front of /mcp, over HTTP: the whole server on the test database.
// Accounts, API keys and OAuth tokens are made through the server's own
// routes. Gated on TEST_DSN like the other MySQL-backed tests; CI requires
// these to run. No model is called.

const (
	gateBase      = "https://hop.test" // the PUBLIC_BASE_URL of the server under test
	gateOAuthKey  = "oauth-signing-key-under-test"
	gateChallenge = `Bearer resource_metadata="https://hop.test/.well-known/oauth-protected-resource"`
	gatePassword  = "the password of the gate test"

	// The 401 bodies, as docs/contract.md lists them.
	whyNoCredential = "authentication required: connect with a hop API key or authorize via OAuth"
	whyBadKey       = "invalid or revoked API key"
	whyBadToken     = "invalid credential: present a hop API key (hop_...) or a valid OAuth access token"
	whyDisconnected = "this agent is not connected: authorize via OAuth again"
)

// mcpInitialize is the first request of every MCP client.
var mcpInitialize = json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":` +
	`{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"gate-test","version":"0"}}}`)

type gateEnv struct {
	t      *testing.T
	db     *db.DB
	conn   *sql.DB
	url    string
	server *Server
}

func newGateEnv(t *testing.T, devTrustHeader bool) *gateEnv {
	t.Helper()
	return newServerEnv(t, func(c *config.Config) { c.DevTrustHeader = devTrustHeader })
}

// testDSN is TEST_DSN with the session pinned to UTC, as config.GetDSN pins
// the server's.
func testDSN() string {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" || strings.Contains(dsn, "time_zone") {
		return dsn
	}
	if strings.Contains(dsn, "?") {
		return dsn + "&time_zone=%27%2B00%3A00%27"
	}
	return dsn + "?time_zone=%27%2B00%3A00%27"
}

// newServerEnv is the whole server on the test database, as the real one
// runs, with the settings set changes.
func newServerEnv(t *testing.T, set func(*config.Config)) *gateEnv {
	t.Helper()
	dsn := testDSN()
	if dsn == "" {
		t.Skip("TEST_DSN not set: skipping the MySQL-backed server tests")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	cfg := &config.Config{
		JWTSecret: "jwt-secret-under-test", JWTExpiration: time.Hour,
		OAuthSigningKey: gateOAuthKey, PublicBaseURL: gateBase, AppBaseURL: gateBase,
		OAuthRedirectHosts: []string{"claude.ai", "claude.com", "chatgpt.com"}, // the default
		RulesEnabled:       true, AskBudget: 10,
	}
	if set != nil {
		set(cfg)
	}
	s := New(cfg, database)
	srv := httptest.NewServer(s.httpServer.Handler) // the handler the real server runs, with its cap on bodies
	t.Cleanup(srv.Close)
	return &gateEnv{t: t, db: database, conn: database.Conn(), url: srv.URL, server: s}
}

// reply is one answer of the server: its body as text, and as JSON when it is
// JSON. An event stream is not read.
type reply struct {
	t      *testing.T
	path   string
	status int
	header http.Header
	text   string
	body   map[string]any
}

// str returns a string field of the JSON body, and fails the test without one.
func (r reply) str(key string) string {
	r.t.Helper()
	s, _ := r.body[key].(string)
	if s == "" {
		r.t.Fatalf("%s: status %d, no %q in %v", r.path, r.status, key, r.body)
	}
	return s
}

// withHeaders adds name, value pairs to every request it carries.
type withHeaders []string

func (h withHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for i := 0; i+1 < len(h); i += 2 {
		r.Header.Set(h[i], h[i+1])
	}
	return http.DefaultTransport.RoundTrip(r)
}

// post is send with the method POST.
func (e *gateEnv) post(path string, body any, headers ...string) reply {
	e.t.Helper()
	return e.send(http.MethodPost, path, body, headers...)
}

// send sends body to path with the headers, given as name, value pairs.
// url.Values go as a form, anything else as JSON. A redirect is not followed.
func (e *gateEnv) send(method, path string, body any, headers ...string) reply {
	e.t.Helper()
	contentType, raw := "application/json", []byte(nil)
	if form, ok := body.(url.Values); ok {
		contentType, raw = "application/x-www-form-urlencoded", []byte(form.Encode())
	} else if b, err := json.Marshal(body); err != nil {
		e.t.Fatal(err)
	} else {
		raw = b
	}
	req, err := http.NewRequest(method, e.url+path, bytes.NewReader(raw))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json, text/event-stream") // what /mcp asks for
	client := &http.Client{
		Transport:     withHeaders(headers),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	r := reply{t: e.t, path: path, status: resp.StatusCode, header: resp.Header}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			e.t.Fatal(err)
		}
		r.text = strings.TrimSpace(string(raw))
		_ = json.Unmarshal(raw, &r.body) // pages, redirects and plain errors are not JSON
	}
	return r
}

type account struct{ id, username, jwt string }

// register makes an account with a password and signs it in.
func (e *gateEnv) register() account {
	e.t.Helper()
	name := "gate" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	id := e.post("/api/v1/register", map[string]string{
		"username": name, "name": "Gate Test", "email": name + "@example.test", "password": gatePassword,
	}).str("id")
	e.t.Cleanup(func() { deleteAccount(e.conn, id) })
	jwt := e.post("/api/v1/login", map[string]string{"username": name, "password": gatePassword}).str("token")
	return account{id: id, username: name, jwt: jwt}
}

// gateRedirect is where the test's OAuth client listens: this computer, as a
// CLI client such as Claude Code does.
const gateRedirect = "http://127.0.0.1:33418/callback"

// client registers an OAuth client with one redirect and returns its id. Its
// rows go when the test ends, before the account's.
func (e *gateEnv) client(redirect string) string {
	e.t.Helper()
	clientID := e.post("/oauth/register", map[string]any{
		"redirect_uris": []string{redirect}, "client_name": "Gate Test",
	}).str("client_id")
	e.t.Cleanup(func() {
		for _, table := range []string{"web_agents", "oauth_refresh_tokens", "oauth_codes", "oauth_requests", "oauth_clients"} {
			e.conn.Exec(`DELETE FROM `+table+` WHERE client_id = ?`, clientID)
		}
	})
	return clientID
}

// signIn sends the browser to /oauth/authorize, as an MCP client does, with
// verifier the PKCE secret and more parameters given as name, value pairs.
func (e *gateEnv) signIn(clientID, redirect, verifier string, more ...string) reply {
	e.t.Helper()
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	for i := 0; i < len(more); i += 2 {
		q.Set(more[i], more[i+1])
	}
	return e.send(http.MethodGet, "/oauth/authorize?"+q.Encode(), nil)
}

// requestID is the id in the address of the app's page /allow, where signIn's
// answer sends the browser.
func (r reply) requestID() string {
	r.t.Helper()
	id, ok := strings.CutPrefix(r.header.Get("Location"), gateBase+"/allow?request=")
	if r.status != http.StatusFound || !ok || len(id) != 64 {
		r.t.Fatalf("authorize: status %d, Location %q, %s", r.status, r.header.Get("Location"), r.text)
	}
	return id
}

// swap posts an authorization code to the token endpoint.
func (e *gateEnv) swap(clientID, redirect, verifier, code string) reply {
	e.t.Helper()
	return e.post("/oauth/token", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {verifier},
	})
}

// codeIn is the code in the address that an answer sends the browser back to.
func codeIn(redirect string) string {
	u, _ := url.Parse(redirect)
	return u.Query().Get("code")
}

// authorize walks the OAuth flow as an MCP client does: it registers a client,
// the account allows it on the app's page, and it swaps the code for the tokens.
func (e *gateEnv) authorize(a account) (clientID, access, refresh string) {
	e.t.Helper()
	clientID = e.client(gateRedirect)
	access, refresh = e.connect(a, clientID)
	return clientID, access, refresh
}

// connect is authorize for a client that is registered with gateRedirect.
func (e *gateEnv) connect(a account, clientID string) (access, refresh string) {
	e.t.Helper()
	verifier := uuid.NewString() + uuid.NewString()
	id := e.signIn(clientID, gateRedirect, verifier).requestID()
	to := e.post("/api/v1/oauth/allow", map[string]string{"id": id}, "Authorization", "Bearer "+a.jwt).str("redirect")
	tokens := e.swap(clientID, gateRedirect, verifier, codeIn(to))
	return tokens.str("access_token"), tokens.str("refresh_token")
}

// accessToken signs an access token the way the server does, with the expiry
// given. One that ended a minute ago is what a client holds an hour after the
// server issued it.
func accessToken(t *testing.T, userID, clientID string, expires time.Time) string {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": gateBase, "sub": userID, "aud": []string{gateBase + "/mcp"},
		"client_id": clientID, "scope": "hop",
		"iat": expires.Add(-time.Hour).Unix(), "exp": expires.Unix(),
	}).SignedString([]byte(gateOAuthKey))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// refused fails the test unless /mcp answers the headers with the 401 that
// points an OAuth client at the protected-resource metadata, and says why. It
// asks with each method of the MCP transport: the gate is in front of them all.
func (e *gateEnv) refused(name, why string, headers ...string) {
	e.t.Helper()
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		r := e.send(method, "/mcp", mcpInitialize, headers...)
		if got := r.header.Get("WWW-Authenticate"); r.status != http.StatusUnauthorized || got != gateChallenge || r.text != why {
			e.t.Errorf("%s, %s: status %d, WWW-Authenticate %q, body %q; want 401, %q and %q",
				name, method, r.status, got, r.text, gateChallenge, why)
		}
	}
}

// caller opens a real MCP session with the headers and sends a request to
// someone who is not the caller's connection, which stores a refused row for
// the caller (decision 27). It returns the account the row was stored for:
// who the server took the caller to be.
func (e *gateEnv) caller(headers ...string) string {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	session, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "gate-test", Version: "0"}, nil).Connect(ctx,
		&mcpsdk.StreamableClientTransport{
			Endpoint:             e.url + "/mcp",
			HTTPClient:           &http.Client{Transport: withHeaders(headers)},
			DisableStandaloneSSE: true,
		}, nil)
	if err != nil {
		e.t.Fatalf("MCP connect: %v", err)
	}
	defer session.Close()
	target, name := uuid.NewString(), "gatet"+strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	if _, err := e.conn.Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?, ?, 'Gate Target', ?, 'x')`,
		target, name, name+"@example.test"); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { deleteAccount(e.conn, target) })
	res, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "hop_request",
		Arguments: map[string]any{"person": name, "resource": "notes.md", "action": "read"},
	})
	if err != nil || res.IsError {
		e.t.Fatalf("hop_request: %v, %+v", err, res)
	}
	var id string
	if err := e.conn.QueryRow(`SELECT asker_id FROM requests WHERE owner_id = ?`, target).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// A credential that is missing, wrong, revoked or expired gets the 401 an
// OAuth client needs to know it must refresh. A valid one works as before, and
// so does the token a refresh gives after that 401.
func TestMCPGateAnswers401ForACredentialThatIsNoGood(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	session := []string{"Authorization", "Bearer " + a.jwt}

	// Two API keys from the dashboard's route. One is revoked after it worked.
	key := e.post("/api/v1/keys", map[string]string{"label": "kept"}, session...).str("key")
	gone := e.post("/api/v1/keys", map[string]string{"label": "revoked"}, session...)
	if got := e.caller("Authorization", "Bearer "+gone.str("key")); got != a.id {
		t.Fatalf("an API key before it is revoked: the caller is %q, want %q", got, a.id)
	}
	if r := e.post("/api/v1/keys/revoke", map[string]string{"id": gone.str("id")}, session...); r.status != http.StatusOK {
		t.Fatalf("revoke: status %d", r.status)
	}

	// OAuth tokens from the real flow, and two signed the way the server signs:
	// one that has expired, and one that differs from it only in its expiry.
	clientID, access, refresh := e.authorize(a)
	expired := accessToken(t, a.id, clientID, time.Now().Add(-time.Minute))
	notExpired := accessToken(t, a.id, clientID, time.Now().Add(time.Hour))

	for _, tc := range []struct {
		name, why string
		headers   []string
	}{
		{"no credential", whyNoCredential, nil},
		{"a credential that is not Bearer", "Authorization header must be 'Bearer <credential>'",
			[]string{"Authorization", "Basic abc"}},
		{"a wrong API key", whyBadKey, []string{"Authorization", "Bearer hop_" + strings.Repeat("0", 64)}},
		{"a revoked API key", whyBadKey, []string{"Authorization", "Bearer " + gone.str("key")}},
		{"an expired OAuth access token", whyBadToken, []string{"Authorization", "Bearer " + expired}},
		{"a token that is not a JWT", whyBadToken, []string{"Authorization", "Bearer not.a.jwt"}},
		{"a web session token", whyBadToken, session},
		{"a token of an account that does not exist", "token subject not found", []string{"Authorization",
			"Bearer " + accessToken(t, uuid.NewString(), clientID, time.Now().Add(time.Hour))}},
		{"a token of an agent nobody allowed", whyDisconnected, []string{"Authorization",
			"Bearer " + accessToken(t, a.id, e.client(gateRedirect), time.Now().Add(time.Hour))}},
		{"the dev header with DEV_TRUST_HEADER off", whyNoCredential, []string{"X-Hop-Sender", a.username}},
	} {
		e.refused(tc.name, tc.why, tc.headers...)
	}

	for name, credential := range map[string]string{
		"a valid API key":                       key,
		"a valid OAuth access token":            access,
		"a token like the expired one, in time": notExpired,
	} {
		if got := e.caller("Authorization", "Bearer "+credential); got != a.id {
			t.Errorf("%s: the caller is %q, want %q", name, got, a.id)
		}
	}

	// What an OAuth client does after the 401 for its expired token.
	fresh := e.post("/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {refresh},
	}).str("access_token")
	if got := e.caller("Authorization", "Bearer "+fresh); got != a.id {
		t.Errorf("the token from a refresh: the caller is %q, want %q", got, a.id)
	}

	// A session lives through the 401: the refused requests do not end it, a
	// DELETE too, and the new token goes on in it.
	good := []string{"Authorization", "Bearer " + fresh}
	sid := e.post("/mcp", mcpInitialize, good...).header.Get("Mcp-Session-Id")
	good = append(good, "Mcp-Session-Id", sid)
	e.post("/mcp", json.RawMessage(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), good...)
	e.refused("an expired token inside a session", whyBadToken, "Authorization", "Bearer "+expired, "Mcp-Session-Id", sid)
	listed := e.post("/mcp", json.RawMessage(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`), good...)
	ended := e.send(http.MethodDelete, "/mcp", nil, good...)
	if sid == "" || listed.status != http.StatusOK || ended.status != http.StatusNoContent {
		t.Errorf("a session after its 401: session id %q, tools/list %d, DELETE %d; want 200 and 204",
			sid, listed.status, ended.status)
	}
}

// A key that is not the caller's, or that nobody has, is a 404, and the other
// person's key goes on working. The owner's own revoke is a 200, a second time
// too (F-019).
func TestRevokingAKeyThatIsNotYoursIs404(t *testing.T) {
	e := newGateEnv(t, false)
	a, b := e.register(), e.register()
	key := e.post("/api/v1/keys", nil, "Authorization", "Bearer "+a.jwt)
	revoke := func(who account, id string) reply {
		return e.post("/api/v1/keys/revoke", map[string]string{"id": id}, "Authorization", "Bearer "+who.jwt)
	}
	for name, id := range map[string]string{"someone else's key": key.str("id"), "a key nobody has": uuid.NewString()} {
		if r := revoke(b, id); r.status != http.StatusNotFound || r.text != "key not found" {
			t.Errorf("%s: %d %q, want 404 %q", name, r.status, r.text, "key not found")
		}
	}
	if got := e.caller("Authorization", "Bearer "+key.str("key")); got != a.id {
		t.Errorf("the key after another account's revoke: the caller is %q, want %q", got, a.id)
	}
	for i := 1; i <= 2; i++ {
		if r := revoke(a, key.str("id")); r.status != http.StatusOK {
			t.Errorf("the owner's own revoke, time %d: %d %q", i, r.status, r.text)
		}
	}
	e.refused("the revoked key", whyBadKey, "Authorization", "Bearer "+key.str("key"))
}

// With DEV_TRUST_HEADER on, X-Hop-Sender names the caller. It is no way around
// the gate: an unknown name is refused, and so is a bad credential next to it.
func TestMCPGateTakesTheDevHeaderWhenSwitchedOn(t *testing.T) {
	e := newGateEnv(t, true)
	a := e.register()
	if got := e.caller("X-Hop-Sender", a.username); got != a.id {
		t.Errorf("the dev header: the caller is %q, want %q", got, a.id)
	}
	e.refused("no credential", whyNoCredential)
	nobody := "nobody-" + uuid.NewString()
	e.refused("an unknown sender", `unknown sender "`+nobody+`"`, "X-Hop-Sender", nobody)
	e.refused("a wrong API key next to the dev header", whyBadKey,
		"Authorization", "Bearer hop_"+strings.Repeat("0", 64), "X-Hop-Sender", a.username)
}

// A lookup that fails is the server's fault, so it is a 500 with no challenge:
// a 401 would tell an OAuth client to give up a token that is still good.
func TestMCPGateAnswers500WhenItCannotCheck(t *testing.T) {
	e := newGateEnv(t, true)
	e.db.Close() // every lookup fails from here on
	for name, headers := range map[string][]string{
		"an API key": {"Authorization", "Bearer hop_" + strings.Repeat("0", 64)},
		"an OAuth access token": {"Authorization",
			"Bearer " + accessToken(t, uuid.NewString(), "a-client", time.Now().Add(time.Hour))},
		"the dev header": {"X-Hop-Sender", "anyone"},
	} {
		r := e.post("/mcp", mcpInitialize, headers...)
		if got := r.header.Get("WWW-Authenticate"); r.status != http.StatusInternalServerError || got != "" || r.text != "internal error" {
			t.Errorf("%s: status %d, WWW-Authenticate %q, body %q; want 500, no challenge and %q",
				name, r.status, got, r.text, "internal error")
		}
	}
}

// deleteAccount deletes an account and every row that points at it.
func deleteAccount(conn *sql.DB, id string) {
	for _, q := range []string{
		`DELETE f FROM result_files f JOIN requests r ON r.id = f.request_id WHERE r.asker_id = ? OR r.owner_id = ?`,
		`DELETE FROM requests WHERE asker_id = ? OR owner_id = ?`,
		`DELETE FROM grants WHERE holder_id = ? OR owner_id = ?`,
		`DELETE FROM rules WHERE owner_id = ? OR sender_id = ?`,
		`DELETE FROM connections WHERE user_low = ? OR user_high = ?`,
		`DELETE a FROM actions a JOIN resources x ON x.id = a.resource_id WHERE x.owner_id = ? OR x.owner_id = ?`,
		`DELETE FROM resources WHERE owner_id = ? OR owner_id = ?`,
		`DELETE FROM proposals WHERE owner_id = ? OR owner_id = ?`,
		`DELETE FROM devices WHERE owner_id = ? OR owner_id = ?`,
		`DELETE FROM api_keys WHERE user_id = ? OR user_id = ?`,
		`DELETE m FROM rule_messages m JOIN rule_conversations c ON c.id = m.conversation_id WHERE c.owner_id = ? OR c.owner_id = ?`,
		`DELETE FROM rule_conversations WHERE owner_id = ? OR owner_id = ?`,
		`DELETE FROM device_codes WHERE user_id = ? OR user_id = ?`,
	} {
		conn.Exec(q, id, id)
	}
	conn.Exec(`DELETE FROM users WHERE id = ?`, id)
}
