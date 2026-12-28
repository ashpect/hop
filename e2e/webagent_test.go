package e2e

// A web agent (docs/internals.md, 3.15): an agent connected straight to the
// server over OAuth, with no device. It goes the whole way as a real one
// does: it reads /connect.txt, finds the sign in from the 401 of /mcp,
// registers, sends the browser to /oauth/authorize, and swaps the code. The
// calls of the page /allow are made here as the page makes them.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

type webAgent struct {
	w                        *world
	mcp, challenge           string // hop's address, and its 401's WWW-Authenticate
	authorize, token, client string
	redirect, verifier       string
	access, refresh          string
}

type webAgentRow struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Host        string  `json:"host"`
	Local       bool    `json:"local"`
	CreatedAt   *string `json:"created_at"`
	LastAskedAt *string `json:"last_asked_at"`
}

func (w *world) webAgents(who string) []webAgentRow {
	w.t.Helper()
	var out struct {
		Agents []webAgentRow `json:"agents"`
	}
	w.as(who, "GET", "/api/v1/web-agents", nil).shaped(w.t, sWebAgents).decode(w.t, &out)
	return out.Agents
}

// offers is hop_offers of Maya with no session: the bearer alone.
func (a *webAgent) offers(bearer string) reply {
	a.w.t.Helper()
	req := newRequest(a.w.t, "POST", a.mcp, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "hop_offers", "arguments": map[string]any{"person": "maya"}}})
	req.Header.Set("Accept", "application/json, text/event-stream")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return send(a.w.t, req)
}

// newWebAgent is an app that knows only this server's /connect.txt: discovery
// from the 401, then its registration with one redirect.
func (w *world) newWebAgent(name, redirect string) *webAgent {
	t := w.t
	t.Helper()
	a := &webAgent{w: w, redirect: redirect, verifier: randomHex(32)}
	m := regexp.MustCompile(`(?m)^  Address:  (\S+)$`).FindStringSubmatch(send(t, newRequest(t, "GET", w.url+"/connect.txt", nil)).text)
	if m == nil {
		t.Fatal("no address in /connect.txt")
	}
	a.mcp = m[1]
	r := a.offers("")
	a.challenge = r.header.Get("WWW-Authenticate")
	m = regexp.MustCompile(`resource_metadata="([^"]+)"`).FindStringSubmatch(a.challenge)
	if r.status != http.StatusUnauthorized || m == nil {
		t.Fatalf("/mcp with no credential: %d, WWW-Authenticate %q", r.status, a.challenge)
	}
	var resource struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
	}
	send(t, newRequest(t, "GET", m[1], nil)).decode(t, &resource)
	if resource.Resource != a.mcp || len(resource.Servers) != 1 {
		t.Fatalf("the resource's metadata: %+v", resource)
	}
	var server struct {
		Authorize string `json:"authorization_endpoint"`
		Token     string `json:"token_endpoint"`
		Register  string `json:"registration_endpoint"`
	}
	send(t, newRequest(t, "GET", resource.Servers[0]+"/.well-known/oauth-authorization-server", nil)).decode(t, &server)
	a.authorize, a.token = server.Authorize, server.Token
	var client struct {
		ID string `json:"client_id"`
	}
	r = send(t, newRequest(t, "POST", server.Register, map[string]any{"client_name": name, "redirect_uris": []string{redirect},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}, "token_endpoint_auth_method": "none"}))
	if err := json.Unmarshal([]byte(r.text), &client); err != nil || r.status != http.StatusCreated || client.ID == "" {
		t.Fatalf("register: %d %s", r.status, r.text)
	}
	a.client = client.ID
	return a
}

// signIn opens the browser at the server, which goes on to the app's page
// /allow. It gives the request's id in that address.
func (a *webAgent) signIn(state string) string {
	t := a.w.t
	t.Helper()
	sum := sha256.Sum256([]byte(a.verifier))
	r := send(t, newRequest(t, "GET", a.authorize+"?"+url.Values{"response_type": {"code"}, "client_id": {a.client}, "redirect_uri": {a.redirect},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "state": {state}, "resource": {a.mcp}}.Encode(), nil))
	page := r.header.Get("Location")
	id, ok := strings.CutPrefix(page, a.w.url+"/allow?request=")
	if r.status != http.StatusFound || !ok || id == "" {
		t.Fatalf("authorize: %d to %q: %s", r.status, page, r.text)
	}
	if p := send(t, newRequest(t, "GET", page, nil)); p.status != http.StatusOK || !strings.Contains(p.text, `<div id="root"></div>`) {
		t.Fatalf("the page /allow: %d %.80s", p.status, p.text)
	}
	return id
}

// allow is the page /allow with who signed in: it asks who wants in, and
// Allow gives where the browser goes back to.
func (a *webAgent) allow(who, id string, want webAgentRow) *url.URL {
	t := a.w.t
	t.Helper()
	var q webAgentRow
	a.w.as(who, "GET", "/api/v1/oauth/request?id="+id, nil).shaped(t, sOAuthRequest).decode(t, &q)
	equal(t, "who asks", q, want)
	var out struct {
		Redirect string `json:"redirect"`
	}
	a.w.as(who, "POST", "/api/v1/oauth/allow", map[string]string{"id": id}).shaped(t, sOAuthAnswer).decode(t, &out)
	refused(t, "Allow a second time", a.w.as(who, "POST", "/api/v1/oauth/allow", map[string]string{"id": id}),
		http.StatusGone, "this sign in has ended: go back to your agent and connect again")
	back, err := url.Parse(out.Redirect)
	if err != nil || !strings.HasPrefix(out.Redirect, a.redirect+"?") {
		t.Fatalf("Allow goes back to %q, not %s", out.Redirect, a.redirect)
	}
	return back
}

// ask is a call of the token address: its answer, with the tokens kept from a 200.
func (a *webAgent) ask(form url.Values) reply {
	t := a.w.t
	t.Helper()
	form.Set("client_id", a.client)
	req, err := http.NewRequest("POST", a.token, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r := send(t, req)
	if r.status == http.StatusOK {
		var pair struct {
			Access  string `json:"access_token"`
			Refresh string `json:"refresh_token"`
		}
		r.decode(t, &pair)
		a.access, a.refresh = pair.Access, pair.Refresh
	}
	return r
}

func (a *webAgent) swap(code string) {
	a.w.t.Helper()
	r := a.ask(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {a.redirect}, "code_verifier": {a.verifier}})
	if r.status != http.StatusOK || a.access == "" || a.refresh == "" {
		a.w.t.Fatalf("the code's swap: %d", r.status)
	}
}

func (a *webAgent) renew() reply {
	a.w.t.Helper()
	return a.ask(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {a.refresh}})
}

// connectText: what an agent reads to connect, for anyone, with this server's
// own address. The run's server is not on the internet, so it says so.
func (w *world) connectText(t *testing.T) {
	r := send(t, newRequest(t, "GET", w.url+"/connect.txt", nil))
	equal(t, "connect.txt", r.status, http.StatusOK)
	equal(t, "its type", r.header.Get("Content-Type"), "text/plain; charset=utf-8")
	equal(t, "its cache", r.header.Get("Cache-Control"), "no-store")
	contains(t, "connect.txt", r.text, "claude mcp add --transport http --scope user hop "+w.url+"/mcp\n")
	contains(t, "connect.txt", r.text, "ChatGPT cannot reach this server.")
	if strings.Contains(r.text, "ashpect.me") || strings.Contains(r.text, "chatgpt.com") {
		t.Fatalf("connect.txt names another server, or an app that cannot reach this one:\n%s", r.text)
	}
}

// webAgentAsks: Wren has an account, no device, and Codex on her computer.
func (w *world) webAgentAsks(t *testing.T) {
	w.signUp("wren", "Wren Cole")
	w.connect("wren", "maya")
	w.switchAction("maya", "client-notes.md", "read", true)

	// Registered with no port, as an app that listens on the port it gets (RFC 8252, 7.3).
	a := w.newWebAgent("Codex", "http://127.0.0.1/callback")
	came := make(chan url.Values, 1)
	app := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { came <- r.URL.Query() }))
	defer app.Close()
	a.redirect = app.URL + "/callback"
	id := a.signIn("st&te=1")
	refused(t, "who asks, signed out", w.call("", "GET", "/api/v1/oauth/request?id="+id, nil), http.StatusUnauthorized, "missing or malformed Authorization: Bearer <token>")
	refused(t, "Allow through a device", w.mac.door("POST", "/api/v1/oauth/allow", map[string]string{"id": id}), http.StatusForbidden, "sign in with a web session to answer an agent")
	equal(t, "her agents before Allow", len(w.webAgents("wren")), 0)
	send(t, newRequest(t, "GET", a.allow("wren", id, webAgentRow{Name: "Codex", Local: true}).String(), nil))
	back := <-came
	equal(t, "the state", back.Get("state"), "st&te=1")
	a.swap(back.Get("code"))

	list := w.webAgents("wren")
	if len(list) != 1 || list[0].Name != "Codex" || list[0].Host != "" || !list[0].Local || list[0].LastAskedAt != nil || time.Since(moment(t, list[0].CreatedAt)) > time.Minute {
		t.Fatalf("her agents after the swap: %+v", list)
	}

	// From here it asks as any agent does: Maya is asked, and the file comes from her MacBook.
	w.p["wren"].key = a.access
	_, raw, _ := w.mcp("wren", "hop_offers", map[string]any{"person": "maya"})
	contains(t, "what Maya offers", string(raw), `"client-notes.md"`)
	o := w.request("wren", "maya", "client-notes.md", "read", period("1h"))
	told(t, o, "waiting", "Access request not approved yet.")
	equal(t, "Maya's card", w.waitingFor("maya", "wren", "client-notes.md", "read").Sentence.Text, "Wren Cole's agent is requesting to read client-notes.md for 1 hour")
	w.decide("maya", o.ID, "allow")
	eventually(t, 30*time.Second, "the read runs on the MacBook", func() bool { return w.item(o.ID).State == "ran" })
	got := w.request("wren", "maya", "client-notes.md", "read", period("1h"))
	ranFile(t, got, "client-notes.md")
	equal(t, "the file", string(downloadBytes(t, got.Res.URL)), notesText)
	contains(t, "her Activity", w.itemOf("wren", o.ID).Line.Text, "Your Codex asked to ")
	if list = w.webAgents("wren"); len(list) != 1 || time.Since(moment(t, list[0].LastAskedAt)) > time.Minute {
		t.Fatalf("her agents after it asked: %+v", list)
	}
	equal(t, "her devices", len(w.devices("wren")), 0)

	// A refresh works while it is connected. After Disconnect the very next call is a 401, and so ends the refresh.
	equal(t, "a refresh", a.renew().status, http.StatusOK)
	equal(t, "a call with the new token", a.offers(a.access).status, http.StatusOK)
	var out struct {
		Status string `json:"status"`
	}
	w.as("wren", "POST", "/api/v1/web-agents/disconnect", map[string]string{"id": list[0].ID}).shaped(t, shape{"status": "string"}).decode(t, &out)
	equal(t, "Disconnect", out.Status, "disconnected")
	r := a.offers(a.access)
	refused(t, "the next call", r, http.StatusUnauthorized, "this agent is not connected: authorize via OAuth again")
	equal(t, "its WWW-Authenticate", r.header.Get("WWW-Authenticate"), a.challenge)
	r = a.renew()
	equal(t, "a refresh after Disconnect", r.status, http.StatusBadRequest)
	contains(t, "a refresh after Disconnect", r.text, `"invalid_grant"`)
	equal(t, "her agents after Disconnect", len(w.webAgents("wren")), 0)
}

// webAgentOfAGoogleAccount: Gina, who has no password, allows Claude on the
// web. The browser is never sent on to claude.ai here: only the address is read.
func (w *world) webAgentOfAGoogleAccount(t *testing.T) {
	a := w.newWebAgent("Claude", "https://claude.ai/api/mcp/auth_callback")
	id := a.signIn("s2")
	b := w.browser() // signed out, so the page sends her to sign in first
	gina := b.session(t, map[string]string{"handover": handover(t, b.google(ginaAtGoogle))})
	w.p["gina"].jwt = gina.Token
	back := a.allow("gina", id, webAgentRow{Name: "Claude", Host: "claude.ai"}).Query()
	equal(t, "the state", back.Get("state"), "s2")
	a.swap(back.Get("code"))

	w.connect("gina", "maya")
	r := a.offers(a.access)
	equal(t, "hop_offers", r.status, http.StatusOK)
	contains(t, "what Maya offers", r.text, "client-notes.md")
	if list := w.webAgents("gina"); len(list) != 1 || list[0].Name != "Claude" || list[0].Host != "claude.ai" || list[0].Local || list[0].LastAskedAt != nil {
		t.Fatalf("her agents: %+v", list)
	}
}
