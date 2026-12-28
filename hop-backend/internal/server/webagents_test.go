package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// Web agents: agents connected straight to the server over OAuth, with no
// device. Over HTTP on the whole server and the test database, like the gate
// tests. Gated on TEST_DSN.

// webAgents is GET /api/v1/web-agents with a credential.
func (e *gateEnv) webAgents(bearer string) []map[string]any {
	e.t.Helper()
	r := e.send(http.MethodGet, "/api/v1/web-agents", nil, "Authorization", "Bearer "+bearer)
	list, ok := r.body["agents"].([]any)
	if r.status != http.StatusOK || !ok {
		e.t.Fatalf("web-agents: %d %s", r.status, r.text)
	}
	out := []map[string]any{}
	for _, a := range list {
		out = append(out, a.(map[string]any))
	}
	return out
}

// namedClient registers an OAuth client with a name and one redirect.
func (e *gateEnv) namedClient(name, redirect string) string {
	e.t.Helper()
	id := e.client(redirect)
	if _, err := e.conn.Exec(`UPDATE oauth_clients SET client_name = ? WHERE client_id = ?`, name, id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

const claudeRedirect = "https://claude.ai/api/mcp/auth_callback"

// The page /allow: who asks, and one answer, by a web session only. Allow
// sends the browser back with a code and the client's state, Deny with
// access_denied. An answered or an old request is a 410, an unknown one a 404.
func TestWebAgents_TheAllowPageAnswersOnce(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	session := []string{"Authorization", "Bearer " + a.jwt}
	device := []string{"Authorization", "Bearer " + e.post("/api/v1/devices", map[string]string{"name": "Mac"}, session...).str("token")}
	key := []string{"Authorization", "Bearer " + e.post("/api/v1/keys", map[string]string{}, session...).str("key")}
	claude, local := e.namedClient("Claude", claudeRedirect), e.namedClient(" \u202e ", gateRedirect)
	const state = "a b&c=é"
	start := func(client, redirect string) string {
		return e.signIn(client, redirect, "v", "state", state, "resource", gateBase+"/mcp", "scope", "hop").requestID()
	}
	info := func(id string, as ...string) reply {
		return e.send(http.MethodGet, "/api/v1/oauth/request?id="+id, nil, as...)
	}
	const ended = "this sign in has ended: go back to your agent and connect again"

	id := start(claude, claudeRedirect)
	check(t, "who asks", info(id, session...).body, map[string]any{"name": "Claude", "host": "claude.ai", "local": false})
	check(t, "who asks, on this computer and with no name", info(start(local, gateRedirect), session...).body,
		map[string]any{"name": "An agent", "host": "", "local": true})
	if r := info(id); r.status != http.StatusUnauthorized {
		t.Errorf("who asks, signed out: %d", r.status)
	}
	for _, path := range []string{"/api/v1/oauth/allow", "/api/v1/oauth/deny"} {
		for _, c := range []struct {
			name string
			as   []string
			want int
		}{{"signed out", nil, http.StatusUnauthorized}, {"a device credential", device, http.StatusForbidden}, {"an API key", key, http.StatusUnauthorized}} {
			if r := e.post(path, map[string]string{"id": id}, c.as...); r.status != c.want || r.body["redirect"] != nil {
				t.Errorf("%s with %s: %d, want %d", path, c.name, r.status, c.want)
			}
		}
		if r := e.post(path, map[string]string{"id": strings.Repeat("0", 64)}, session...); r.status != http.StatusNotFound {
			t.Errorf("%s of an unknown request: %d, want 404", path, r.status)
		}
	}
	if r := info("nothing", session...); r.status != http.StatusNotFound {
		t.Errorf("who asks, unknown: %d, want 404", r.status)
	}

	back, _ := url.Parse(e.post("/api/v1/oauth/allow", map[string]string{"id": id}, session...).str("redirect"))
	if q := back.Query(); !strings.HasPrefix(back.String(), claudeRedirect+"?") || len(q.Get("code")) != 64 || q.Get("state") != state || len(q) != 2 {
		t.Errorf("Allow sends the browser to %q", back.Path)
	}
	denied := start(claude, claudeRedirect)
	back, _ = url.Parse(e.post("/api/v1/oauth/deny", map[string]string{"id": denied}, session...).str("redirect"))
	if q := back.Query(); !strings.HasPrefix(back.String(), claudeRedirect+"?") || q.Get("error") != "access_denied" || q.Get("state") != state || q.Has("code") {
		t.Errorf("Deny sends the browser to %q", back)
	}
	old := start(claude, claudeRedirect)
	if _, err := e.conn.Exec(`UPDATE oauth_requests SET expires_at = NOW() - INTERVAL 1 SECOND WHERE client_id = ? AND used_at IS NULL`, claude); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"allowed": id, "denied": denied, "expired": old} {
		for what, r := range map[string]reply{
			"who asks": info(id, session...),
			"Allow":    e.post("/api/v1/oauth/allow", map[string]string{"id": id}, session...),
			"Deny":     e.post("/api/v1/oauth/deny", map[string]string{"id": id}, session...),
		} {
			if r.status != http.StatusGone || r.text != ended {
				t.Errorf("%s, already %s: %d %q, want 410 %q", what, name, r.status, r.text, ended)
			}
		}
	}

	// The password page is gone.
	if r := e.post("/oauth/authorize", url.Values{"username": {a.username}, "password": {gatePassword}, "action": {"approve"}}); r.status != http.StatusMethodNotAllowed {
		t.Errorf("POST /oauth/authorize: %d, want 405", r.status)
	}
}

// The page is the app's own (APP_BASE_URL), not the server's address.
func TestWebAgents_AuthorizeGoesToTheApp(t *testing.T) {
	e := newServerEnv(t, func(c *config.Config) { c.AppBaseURL = "http://127.0.0.1:5191" })
	r := e.signIn(e.client(gateRedirect), gateRedirect, "v")
	if to := r.header.Get("Location"); r.status != http.StatusFound || !strings.HasPrefix(to, "http://127.0.0.1:5191/allow?request=") {
		t.Errorf("authorize: %d to %q", r.status, to)
	}
}

// An agent is listed once its code is swapped, from any of the person's
// credentials and to nobody else. Disconnect ends it at once: its next call is
// the 401 of the gate, and its refresh token and a code not yet swapped are no
// good. Allowed again it is back, connected from now.
func TestWebAgents_ListAndDisconnect(t *testing.T) {
	e := newGateEnv(t, false)
	a, other := e.register(), e.register()
	session := []string{"Authorization", "Bearer " + a.jwt}
	device := e.post("/api/v1/devices", map[string]string{"name": "Mac"}, session...).str("token")
	if got := e.webAgents(a.jwt); len(got) != 0 {
		t.Fatalf("before any agent: %v", got)
	}

	client := e.namedClient("Claude  Code\x07", gateRedirect)
	access, refresh := e.connect(a, client)
	_, otherAccess, _ := e.authorize(other)
	list := e.webAgents(a.jwt)
	if len(list) != 1 || len(list[0]) != 6 || list[0]["name"] != "Claude Code" || list[0]["host"] != "" || list[0]["local"] != true || list[0]["last_asked_at"] != nil {
		t.Fatalf("one agent: %v", list)
	}
	if at, err := time.Parse("2006-01-02T15:04:05Z", list[0]["created_at"].(string)); err != nil || time.Since(at) > time.Minute {
		t.Errorf("created_at: %v (%v)", list[0]["created_at"], err)
	}
	check(t, "the list through a device", e.webAgents(device), list)
	id := list[0]["id"].(string)

	// Newest first, and the host of a hosted one.
	hosted, verifier := e.namedClient("ChatGPT", "https://chatgpt.com/cb"), uuid.NewString()
	allow := func(client, redirect string) string {
		return codeIn(e.post("/api/v1/oauth/allow", map[string]string{"id": e.signIn(client, redirect, verifier).requestID()}, session...).str("redirect"))
	}
	e.swap(hosted, "https://chatgpt.com/cb", verifier, allow(hosted, "https://chatgpt.com/cb")).str("access_token")
	e.exec(`UPDATE web_agents SET created_at = NOW() - INTERVAL 3 DAY WHERE id = ?`, id)
	if list = e.webAgents(a.jwt); len(list) != 2 || list[0]["name"] != "ChatGPT" || list[0]["host"] != "chatgpt.com" || list[0]["local"] != false || list[1]["id"] != id {
		t.Errorf("two agents: %v", list)
	}

	// Signed in once more while it is connected, it is the same agent since the same day.
	since := list[1]["created_at"]
	access, refresh = e.connect(a, client)
	if list = e.webAgents(a.jwt); len(list) != 2 || list[1]["id"] != id || list[1]["created_at"] != since {
		t.Errorf("allowed twice: %v", list)
	}

	disconnect := func(id string, as ...string) reply {
		return e.post("/api/v1/web-agents/disconnect", map[string]string{"id": id}, as...)
	}
	for name, r := range map[string]reply{"another person's": disconnect(id, "Authorization", "Bearer "+other.jwt), "an unknown one": disconnect(uuid.NewString(), session...)} {
		if r.status != http.StatusNotFound || r.text != "agent not found" {
			t.Errorf("disconnect %s: %d %q, want 404", name, r.status, r.text)
		}
	}
	unused := allow(client, gateRedirect)
	bearer := []string{"Authorization", "Bearer " + access}
	if got := e.caller(bearer...); got != a.id {
		t.Fatalf("before Disconnect the caller is %q", got)
	}
	if r := disconnect(id, "Authorization", "Bearer "+device); r.status != http.StatusOK || r.text != `{"status":"disconnected"}` {
		t.Fatalf("disconnect: %d %q", r.status, r.text)
	}
	e.refused("a disconnected agent", whyDisconnected, bearer...)
	for name, r := range map[string]reply{
		"a refresh":      e.post("/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {refresh}}),
		"an unused code": e.swap(client, gateRedirect, verifier, unused),
	} {
		if r.status != http.StatusBadRequest || r.body["error"] != "invalid_grant" {
			t.Errorf("%s after Disconnect: %d, want 400 invalid_grant", name, r.status)
		}
	}
	if list = e.webAgents(a.jwt); len(list) != 1 || list[0]["name"] != "ChatGPT" {
		t.Errorf("after Disconnect: %v", list)
	}
	if r := disconnect(id, session...); r.status != http.StatusOK {
		t.Errorf("a second Disconnect: %d", r.status)
	}
	if got := e.caller("Authorization", "Bearer "+otherAccess); got != other.id {
		t.Errorf("another person's agent: the caller is %q", got)
	}

	// Allowed again: the same row, from now. The tokens of before stay dead, once
	// a second has passed: a token's time is in whole ones.
	time.Sleep(1100 * time.Millisecond)
	access, _ = e.connect(a, client)
	e.refused("the access token of before Disconnect", whyDisconnected, bearer...)
	if list = e.webAgents(a.jwt); len(list) != 2 || list[0]["id"] != id && list[1]["id"] != id || list[1]["created_at"] == since {
		t.Errorf("connected again: %v", list)
	}
	if got := e.caller("Authorization", "Bearer "+access); got != a.id {
		t.Errorf("connected again: the caller is %q", got)
	}
	if r := e.post("/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {refresh}}); r.status != http.StatusBadRequest {
		t.Errorf("the refresh token of before Disconnect: %d, want 400", r.status)
	}
}

// What the page /allow says holds: a web agent does not reach its own owner,
// whose own requests need no grant, on either path of /mcp and whatever is
// switched on. The owner's key still does.
func TestWebAgents_NotItsOwnersOwnThings(t *testing.T) {
	w := newWorld(t, nil)
	runs := w.serve(w.mac)
	w.on("client-notes.md", "read", "ask", "write")
	maya := w.p["maya"]
	access, _ := w.e.connect(account{id: maya.id, username: maya.username, jwt: maya.jwt}, w.e.namedClient("Claude", gateRedirect))
	key := maya.key
	name := strings.ToUpper(maya.username) // case ignored
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"hop_offers", map[string]any{"person": name}},
		{"hop_request", map[string]any{"person": name, "resource": "client-notes.md", "action": "read"}},
		{"hop_request", map[string]any{"person": name, "resource": "client-notes.md", "action": "write", "instruction": "Delete the second half"}},
	} {
		if r := w.modernCall(access, true, "tools/call", map[string]any{"name": c.tool, "arguments": c.args}); r.status != http.StatusOK || !strings.Contains(r.text, words.NotConnected) {
			t.Errorf("%s on the newer path: %d %s", c.tool, r.status, r.text)
		}
		maya.key = access
		if text, _, _ := w.mcp("maya", c.tool, c.args); text != words.NotConnected {
			t.Errorf("%s: %q", c.tool, text)
		}
		maya.key = key
	}
	check(t, "runs", runs.count(), 0)
	check(t, "requests", w.one(`SELECT COUNT(*) FROM requests WHERE asker_id = ?`, maya.id), "0")
	if got := w.ask("maya", maya.username, "client-notes.md", "read", nil); got.out.State != "ran" {
		t.Errorf("with her key: %+v %q", got.out, got.text)
	}
}

func (e *gateEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.conn.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

// A web agent's request has its name in the owner's own Activity, as a key's
// label does, on both paths of /mcp, and an agent with no name is "Your agent".
// hop_request moves last_asked_at, hop_offers only last_used_at, at most once
// a minute.
func TestWebAgents_AskAsTheirOwner(t *testing.T) {
	w := newWorld(t, nil)
	e, dev := w.e, w.p["dev"]
	a := account{id: dev.id, username: dev.username, jwt: dev.jwt}
	client := e.namedClient("Claude", gateRedirect)
	access, _ := e.connect(a, client)
	times := func() (used, asked string) {
		t.Helper()
		if err := e.conn.QueryRow(`SELECT COALESCE(last_used_at, ''), COALESCE(last_asked_at, '') FROM web_agents WHERE client_id = ?`, client).Scan(&used, &asked); err != nil {
			t.Fatal(err)
		}
		return used, asked
	}
	line := func() string {
		t.Helper()
		items, _ := w.as("dev").get("/api/v1/activity?side=out").body["items"].([]any)
		if len(items) == 0 {
			t.Fatal("no activity")
		}
		return items[0].(map[string]any)["line"].(map[string]any)["text"].(string)
	}
	call := func(tool string, args map[string]any) {
		t.Helper()
		if r := w.modernCall(access, false, "tools/call", map[string]any{"name": tool, "arguments": args}); r.status != http.StatusOK || r.body["result"] == nil {
			t.Fatalf("%s: %d %s", tool, r.status, r.text)
		}
	}

	call("hop_offers", map[string]any{"person": w.p["maya"].username})
	if used, asked := times(); used == "" || asked != "" || e.webAgents(a.jwt)[0]["last_asked_at"] != nil {
		t.Errorf("after hop_offers: last used %q, last asked %q", used, asked)
	}
	e.exec(`UPDATE web_agents SET last_used_at = NOW() - INTERVAL 30 SECOND WHERE client_id = ?`, client)
	before, _ := times()
	call("hop_request", map[string]any{"person": w.p["maya"].username, "resource": "no such thing", "action": "read"})
	if used, asked := times(); used != before || asked == "" || e.webAgents(a.jwt)[0]["last_asked_at"] == nil {
		t.Errorf("after hop_request: last used %q, was %q; last asked %q", used, before, asked)
	}
	if got := line(); !strings.HasPrefix(got, "Your Claude asked to ") {
		t.Errorf("activity on the newer path: %q", got)
	}

	// The go-sdk path, a minute later.
	e.exec(`UPDATE web_agents SET last_used_at = NOW() - INTERVAL 61 SECOND, last_asked_at = NULL WHERE client_id = ?`, client)
	before, _ = times()
	e.caller("Authorization", "Bearer "+access)
	if used, asked := times(); used == before || asked == "" {
		t.Errorf("on the go-sdk path: last used %q, was %q; last asked %q", used, before, asked)
	}

	e.exec(`UPDATE oauth_clients SET client_name = '' WHERE client_id = ?`, client)
	e.exec(`DELETE FROM requests WHERE asker_id = ?`, dev.id)
	call("hop_request", map[string]any{"person": w.p["maya"].username, "resource": "no such thing", "action": "read"})
	if got := line(); !strings.HasPrefix(got, "Your agent asked to ") {
		t.Errorf("activity of an agent with no name: %q", got)
	}
}

// An app on this computer signs in again on another port than it registered
// (RFC 8252, 7.3): the whole way, the code with the port of that sign in.
func TestWebAgents_AnyPortOnThisComputer(t *testing.T) {
	e := newGateEnv(t, false)
	a := e.register()
	client, verifier := e.client("http://127.0.0.1/callback"), uuid.NewString()
	const redirect = "http://127.0.0.1:50123/callback"
	to := e.post("/api/v1/oauth/allow", map[string]string{"id": e.signIn(client, redirect, verifier).requestID()}, "Authorization", "Bearer "+a.jwt).str("redirect")
	if !strings.HasPrefix(to, redirect+"?") {
		t.Errorf("Allow goes back to another address than %s", redirect)
	}
	if r := e.swap(client, "http://127.0.0.1:50124/callback", verifier, codeIn(to)); r.status != http.StatusBadRequest {
		t.Errorf("the code with another port than its sign in: %d, want 400", r.status)
	}
	to = e.post("/api/v1/oauth/allow", map[string]string{"id": e.signIn(client, redirect, verifier).requestID()}, "Authorization", "Bearer "+a.jwt).str("redirect")
	e.swap(client, redirect, verifier, codeIn(to)).str("access_token")
	for _, other := range []string{"http://127.0.0.1:50123/other", "http://localhost:50123/callback", "https://127.0.0.1:50123/callback"} {
		if r := e.signIn(client, other, verifier); r.status != http.StatusBadRequest {
			t.Errorf("a sign in that goes back to %s: %d, want 400", other, r.status)
		}
	}
}

// A sign in that nobody answered goes an hour after its end, and not before:
// until then its page says that it has ended.
func TestWebAgents_OldSignInsAreSwept(t *testing.T) {
	w := newWorld(t, nil)
	client := w.e.client(gateRedirect)
	left := func(ago string) string {
		t.Helper()
		w.exec(`UPDATE oauth_requests SET expires_at = NOW() - INTERVAL `+ago+` WHERE client_id = ?`, client)
		w.e.server.requests.Sweep()
		return w.one(`SELECT COUNT(*) FROM oauth_requests WHERE client_id = ?`, client)
	}
	w.e.signIn(client, gateRedirect, "v").requestID()
	check(t, "59 minutes after its end", left("59 MINUTE"), "1")
	check(t, "61 minutes after its end", left("61 MINUTE"), "0")
}

// /connect.txt is open to anyone, with this server's own address in it, and
// is the server's when it serves the app too.
func TestWebAgents_ConnectText(t *testing.T) {
	e := newServerEnv(t, func(c *config.Config) { c.PublicBaseURL, c.AppDir = "https://hop.example.org", appFolder(t) })
	r := e.send(http.MethodGet, "/connect.txt", nil)
	if r.status != http.StatusOK || r.header.Get("Content-Type") != "text/plain; charset=utf-8" || r.header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(r.text, "hop https://hop.example.org/mcp\n") {
		t.Errorf("connect.txt: %d %v\n%s", r.status, r.header, r.text)
	}
	if r := e.send(http.MethodGet, "/connect.txt/x", nil); r.status != http.StatusNotFound {
		t.Errorf("a path under it: %d", r.status)
	}
	if r := e.post("/connect.txt", nil); r.status != http.StatusMethodNotAllowed {
		t.Errorf("POST /connect.txt: %d, want 405", r.status)
	}
}
