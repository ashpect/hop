package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/google"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// Google sign in over HTTP: the whole server on the test database, against a
// stand-in Google in the test (the contract of the build, 2.11 and part 6).
// Gated on TEST_DSN like the other server tests; CI requires every TestGoogle
// of this folder.

const (
	googleClient = "hop-test-google-client"
	googleSecret = "hop-test-google-secret"
)

// standIn is a stand-in Google: /authorize and /token answer as Google's do,
// after the checks Google makes. A test picks the person with its own values
// on the authorize address: sub, email, name, verified (false, missing or
// string), noemail, deny, and bad_aud, bad_iss, bad_nonce, bad_sub or bad_exp
// to spoil one claim of the ID token.
type standIn struct {
	*httptest.Server
	mu        sync.Mutex
	codes     map[string]url.Values // the codes not used yet, with their authorize query
	calls     int                   // calls of /token
	verifiers []string              // every code_verifier /token got
	secrets   []string              // every code and ID token it made
}

func newStandIn(t *testing.T) *standIn {
	g := &standIn{codes: map[string]url.Values{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /authorize", g.authorize)
	mux.HandleFunc("POST /token", g.token)
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Close)
	return g
}

func (g *standIn) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || q.Get("client_id") != googleClient || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		http.Error(w, "not a request Google takes", http.StatusBadRequest)
		return
	}
	answer := url.Values{"state": {q.Get("state")}}
	if q.Has("deny") {
		answer.Set("error", "access_denied")
	} else {
		code := "code-" + uuid.NewString()
		g.mu.Lock()
		g.codes[code] = q
		g.secrets = append(g.secrets, code)
		g.mu.Unlock()
		answer.Set("code", code)
	}
	back.RawQuery = answer.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (g *standIn) token(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	r.ParseForm()
	f := r.PostForm
	q, ok := g.codes[f.Get("code")]
	delete(g.codes, f.Get("code")) // a code works once
	g.verifiers = append(g.verifiers, f.Get("code_verifier"))
	sum := sha256.Sum256([]byte(f.Get("code_verifier")))
	w.Header().Set("Content-Type", "application/json")
	if !ok || f.Get("grant_type") != "authorization_code" || f.Get("client_id") != googleClient ||
		f.Get("client_secret") != googleSecret || f.Get("redirect_uri") != q.Get("redirect_uri") ||
		base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	now := time.Now()
	claims := jwt.MapClaims{"iss": g.URL, "aud": googleClient, "sub": q.Get("sub"), "email": q.Get("email"),
		"email_verified": true, "name": q.Get("name"), "nonce": q.Get("nonce"), "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	switch q.Get("verified") {
	case "false":
		claims["email_verified"] = false
	case "missing":
		delete(claims, "email_verified")
	case "string":
		claims["email_verified"] = "true"
	}
	if q.Has("noemail") {
		delete(claims, "email")
	}
	for _, k := range []string{"aud", "iss", "nonce", "sub"} {
		if q.Has("bad_" + k) {
			claims[k] = q.Get("bad_" + k)
		}
	}
	if q.Has("bad_exp") {
		claims["exp"] = now.Add(-time.Minute).Unix()
	}
	idToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("a key nobody reads"))
	g.secrets = append(g.secrets, idToken)
	json.NewEncoder(w).Encode(map[string]any{"access_token": "stand-in", "token_type": "Bearer", "expires_in": 3600, "id_token": idToken})
}

func (g *standIn) tokenCalls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

// googleEnv is the whole server with Google sign in on, going to the stand-in.
type googleEnv struct {
	*gateEnv
	google     *standIn
	base       string // PUBLIC_BASE_URL
	cookieName string
	locations  []string // every Location the server answered
	seen       []string // every state, nonce, challenge, cookie and hand-over a browser saw
	handovers  []string
}

func newGoogleEnv(t *testing.T, set func(*config.Config)) *googleEnv {
	t.Helper()
	g := newStandIn(t)
	e := newServerEnv(t, func(c *config.Config) {
		c.GoogleClientID, c.GoogleClientSecret, c.FakeGoogle = googleClient, googleSecret, g.URL
		if set != nil {
			set(c)
		}
	})
	name := "hop_google"
	if strings.HasPrefix(e.server.cfg.PublicBaseURL, "https://") {
		name = "__Host-hop_google"
	}
	return &googleEnv{gateEnv: e, google: g, base: e.server.cfg.PublicBaseURL, cookieName: name}
}

// person is someone at Google whom no account knows yet: a new sub, and an
// email whose part before "@" is the username hop suggests. Whatever accounts
// the test makes with them go when it ends.
func (e *googleEnv) person() url.Values {
	mark := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	p := url.Values{"sub": {"sub-" + mark}, "email": {"gs" + mark + "@example.test"}, "name": {"Gina Rao"}}
	e.forget(p)
	return p
}

// forget deletes, when the test ends, every account with p's sub or email.
func (e *googleEnv) forget(p url.Values) {
	e.t.Cleanup(func() {
		rows, err := e.conn.Query(`SELECT id FROM users WHERE google_sub = ? OR email = ?`, p.Get("sub"), p.Get("email"))
		if err != nil {
			return
		}
		var ids []string
		for rows.Next() {
			var id string
			rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			deleteAccount(e.conn, id)
		}
	})
}

// accounts counts the accounts with p's sub or email.
func (e *googleEnv) accounts(p url.Values) int {
	var n int
	if err := e.conn.QueryRow(`SELECT COUNT(*) FROM users WHERE google_sub = ? OR email = ?`, p.Get("sub"), p.Get("email")).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// call GETs target, a path on the server or the stand-in's address, with the
// Cookie header given, and follows no redirect.
func (e *googleEnv) call(target, cookie string, change ...func(*http.Request)) *http.Response {
	e.t.Helper()
	if strings.HasPrefix(target, "/") {
		target = e.url + target
	}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for _, c := range change {
		c(req)
	}
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); loc != "" && strings.HasPrefix(target, e.url) {
		e.locations = append(e.locations, loc)
	}
	return resp
}

// onServer is a redirect to the server's own address (PUBLIC_BASE_URL) as a
// path on the server under test.
func (e *googleEnv) onServer(location string) string {
	e.t.Helper()
	if !strings.HasPrefix(location, e.base+"/") {
		e.t.Fatalf("a redirect to %q, not to the server %s", location, e.base)
	}
	return strings.TrimPrefix(location, e.base)
}

// browser is one browser: it keeps the cookie of Google sign in.
type browser struct {
	e      *googleEnv
	cookie string // as the Cookie header sends it, or ""
}

func (e *googleEnv) browser() *browser { return &browser{e: e} }

// keep takes the cookie of Google sign in from an answer.
func (b *browser) keep(h http.Header) {
	for _, c := range (&http.Response{Header: h}).Cookies() {
		if c.Name != b.e.cookieName {
			continue
		}
		if c.MaxAge < 0 {
			b.cookie = ""
		} else {
			b.cookie = c.Name + "=" + c.Value
			b.e.seen = append(b.e.seen, c.Value)
		}
	}
}

// get GETs target with the browser's cookie, and keeps the answer's.
func (b *browser) get(target string, change ...func(*http.Request)) *http.Response {
	resp := b.e.call(target, b.cookie, change...)
	b.keep(resp.Header)
	return resp
}

// start goes to the start and answers the address of Google it was sent to.
func (b *browser) start(change ...func(*http.Request)) *url.URL {
	b.e.t.Helper()
	r := b.get("/api/v1/auth/google/start", change...)
	to, err := url.Parse(r.Header.Get("Location"))
	if r.StatusCode != http.StatusFound || err != nil || !strings.HasPrefix(to.String(), b.e.google.URL+"/authorize?") {
		b.e.t.Fatalf("start: %d, Location %q", r.StatusCode, r.Header.Get("Location"))
	}
	b.e.seen = append(b.e.seen, to.Query().Get("state"), to.Query().Get("nonce"), to.Query().Get("code_challenge"))
	return to
}

// atGoogle is the person p at Google's page: it answers the callback address
// Google sends the browser back to, as a path on the server.
func (b *browser) atGoogle(authorize *url.URL, p url.Values) string {
	b.e.t.Helper()
	q := authorize.Query()
	for k, v := range p {
		q[k] = v
	}
	to := *authorize
	to.RawQuery = q.Encode()
	r := b.get(to.String())
	if r.StatusCode != http.StatusFound {
		b.e.t.Fatalf("the stand-in's authorize: %d", r.StatusCode)
	}
	return b.e.onServer(r.Header.Get("Location"))
}

// google walks the start, Google and the callback, and answers where the
// callback sent the browser.
func (b *browser) google(p url.Values, change ...func(*http.Request)) string {
	b.e.t.Helper()
	r := b.get(b.atGoogle(b.start(change...), p))
	if r.StatusCode != http.StatusFound || r.Header.Get("Cache-Control") != "no-store" {
		b.e.t.Fatalf("callback: %d, Cache-Control %q", r.StatusCode, r.Header.Get("Cache-Control"))
	}
	return r.Header.Get("Location")
}

// handover walks to the sign in page and answers the hand-over.
func (b *browser) handover(p url.Values) string {
	b.e.t.Helper()
	loc := b.google(p)
	h, ok := strings.CutPrefix(loc, "/signin#google=")
	if !ok || len(h) != 43 || b.cookie == "" {
		b.e.t.Fatalf("the callback sent the browser to %q, cookie %v", loc, b.cookie != "")
	}
	b.e.seen = append(b.e.seen, h)
	b.e.handovers = append(b.e.handovers, h)
	return h
}

// swap posts to the swap with the browser's cookie and the headers given.
func (b *browser) swap(body map[string]string, headers ...string) reply {
	b.e.t.Helper()
	if b.cookie != "" {
		headers = append(headers, "Cookie", b.cookie)
	}
	r := b.e.post("/api/v1/auth/google/swap", body, headers...)
	b.keep(r.header)
	return r
}

// signUp makes the account of p with the username hop suggests, and answers
// its session.
func (e *googleEnv) signUp(p url.Values) reply {
	e.t.Helper()
	b := e.browser()
	h := b.handover(p)
	suggestion, _ := b.swap(map[string]string{"handover": h}).body["suggestion"].(string)
	r := b.swap(map[string]string{"handover": h, "username": suggestion})
	if r.status != http.StatusOK || r.str("token") == "" {
		e.t.Fatalf("sign up: %d %q", r.status, r.text)
	}
	return r
}

// session checks that r is the session of /api/v1/login, of username.
func session(t *testing.T, what string, r reply, username string) {
	t.Helper()
	var keys []string
	for k := range r.body {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if r.status != http.StatusOK || !slices.Equal(keys, []string{"email", "id", "name", "token", "username"}) || r.body["username"] != username {
		t.Fatalf("%s: %d %q, want the session of %s", what, r.status, r.text, username)
	}
}

// refused checks a plain text answer.
func refused(t *testing.T, what string, r reply, status int, text string) {
	t.Helper()
	if r.status != status || r.text != text {
		t.Errorf("%s: %d %q, want %d %q", what, r.status, r.text, status, text)
	}
}

// Row 14: with one of the two settings alone, or none, Google sign in is off,
// the stand-in alone does not turn it on, and the three routes of the browser
// answer 404 with the sentence.
func TestGoogleIsOffWithoutBothSettings(t *testing.T) {
	g := newStandIn(t)
	for what, set := range map[string]func(*config.Config){
		"the id alone":     func(c *config.Config) { c.GoogleClientID = googleClient },
		"the secret alone": func(c *config.Config) { c.GoogleClientSecret = googleSecret },
		"the stand-in alone": func(c *config.Config) {
			c.FakeGoogle = g.URL
		},
	} {
		e := newServerEnv(t, set)
		if r := e.send(http.MethodGet, "/api/v1/auth/google", nil); r.status != http.StatusOK || r.text != `{"on":false}` {
			t.Errorf("%s: is it on: %d %q", what, r.status, r.text)
		}
		for _, path := range []string{"/api/v1/auth/google/start", "/api/v1/auth/google/callback?state=s&code=c"} {
			refused(t, what+": GET "+path, e.send(http.MethodGet, path, nil), http.StatusNotFound, google.Off)
		}
		refused(t, what+": the swap", e.post("/api/v1/auth/google/swap", map[string]string{"handover": "h"}), http.StatusNotFound, google.Off)
	}
	e := newServerEnv(t, func(c *config.Config) { c.GoogleClientID, c.GoogleClientSecret = googleClient, googleSecret })
	r := e.send(http.MethodGet, "/api/v1/auth/google", nil, "Origin", "http://127.0.0.1:3932")
	if r.status != http.StatusOK || r.text != `{"on":true}` || r.header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("both set: %d %q, CORS %q", r.status, r.text, r.header.Get("Access-Control-Allow-Origin"))
	}
	if r := e.send(http.MethodGet, "/api/v1/auth/google/start", nil); r.header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("the start answers CORS: %q", r.header.Get("Access-Control-Allow-Origin"))
	}
}

// Row 9: with no HOP_FAKE_GOOGLE, the start goes to Google, whatever the
// query and the headers say.
func TestGoogleStandInIsOnlyASetting(t *testing.T) {
	e := &googleEnv{gateEnv: newServerEnv(t, func(c *config.Config) { c.GoogleClientID, c.GoogleClientSecret = googleClient, googleSecret })}
	r := e.call("/api/v1/auth/google/start?HOP_FAKE_GOOGLE=http://127.0.0.1:4100&fake_google=http://127.0.0.1:4100&next=http://127.0.0.1:4100",
		"", func(r *http.Request) {
			r.Host = "127.0.0.1:4100"
			r.Header.Set("X-Forwarded-Host", "127.0.0.1:4100")
			r.Header.Set("HOP_FAKE_GOOGLE", "http://127.0.0.1:4100")
			r.Header.Set("Referer", "http://127.0.0.1:4100/")
		})
	if loc := r.Header.Get("Location"); r.StatusCode != http.StatusFound || !strings.HasPrefix(loc, "https://accounts.google.com/o/oauth2/v2/auth?") {
		t.Errorf("start: %d, Location %q; want Google's", r.StatusCode, loc)
	}
}

// Row 3: the start sends every value of 2.5, PKCE among them, and the cookie
// has the name and the attributes of 2.7, with an https and with an http
// PUBLIC_BASE_URL. The stand-in's /token sees the verifier of the challenge.
func TestGoogleStartSendsStateNonceAndPKCE(t *testing.T) {
	b64 := regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	for _, base := range []string{gateBase, "http://127.0.0.1:3931"} {
		e := newGoogleEnv(t, func(c *config.Config) { c.PublicBaseURL, c.AppBaseURL = base, base })
		b := e.browser()
		r := b.get("/api/v1/auth/google/start")
		if r.StatusCode != http.StatusFound || r.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: start %d, Cache-Control %q", base, r.StatusCode, r.Header.Get("Cache-Control"))
		}
		to, _ := url.Parse(r.Header.Get("Location"))
		q := to.Query()
		var keys []string
		for k, v := range q {
			keys = append(keys, k)
			if len(v) != 1 {
				t.Errorf("%s: %s given %d times", base, k, len(v))
			}
		}
		slices.Sort(keys)
		want := []string{"client_id", "code_challenge", "code_challenge_method", "nonce", "redirect_uri", "response_type", "scope", "state"}
		if to.Scheme+"://"+to.Host+to.Path != e.google.URL+"/authorize" || !slices.Equal(keys, want) {
			t.Errorf("%s: Location %s, keys %v; want the stand-in's /authorize with %v", base, to, keys, want)
		}
		for k, v := range map[string]string{"client_id": googleClient, "redirect_uri": base + "/api/v1/auth/google/callback",
			"response_type": "code", "scope": "openid email profile", "code_challenge_method": "S256"} {
			if q.Get(k) != v {
				t.Errorf("%s: %s %q, want %q", base, k, q.Get(k), v)
			}
		}
		state, nonce, challenge := q.Get("state"), q.Get("nonce"), q.Get("code_challenge")
		if !b64.MatchString(state) || !b64.MatchString(nonce) || !b64.MatchString(challenge) ||
			challenge == state || challenge == nonce || state == nonce {
			t.Errorf("%s: state %q, nonce %q, challenge %q; want three different values of 43 characters", base, state, nonce, challenge)
		}

		cookies := r.Cookies()
		secure := strings.HasPrefix(base, "https://")
		name := map[bool]string{true: "__Host-hop_google", false: "hop_google"}[secure]
		if len(cookies) != 1 {
			t.Fatalf("%s: %d cookies", base, len(cookies))
		}
		c := cookies[0]
		if c.Name != name || c.Path != "/" || c.Domain != "" || c.Secure != secure || !c.HttpOnly ||
			c.SameSite != http.SameSiteLaxMode || c.MaxAge != 600 || c.Value == "" {
			t.Errorf("%s: cookie %+v, want %s, Path=/, no Domain, Secure %v, HttpOnly, Lax, Max-Age=600", base, c, name, secure)
		}

		loc := b.get(b.atGoogle(to, e.person())).Header.Get("Location")
		e.google.mu.Lock()
		verifiers := slices.Clone(e.google.verifiers)
		e.google.mu.Unlock()
		if len(verifiers) != 1 || !strings.HasPrefix(loc, "/signin#google=") {
			t.Fatalf("%s: callback to %q, %d calls of /token; want one, and the sign in page", base, loc, len(verifiers))
		}
		if sum := sha256.Sum256([]byte(verifiers[0])); base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			t.Errorf("%s: the stand-in got a verifier whose S256 is not the challenge", base)
		}
	}
}

// "Sign in as someone else" (pick=1): Google is asked to ask which account.
// Everyday sign in is not, and anything else in the query changes nothing.
func TestGoogleStartAsksWhichAccountForSomeoneElse(t *testing.T) {
	e := newGoogleEnv(t, nil)
	for query, want := range map[string]string{"": "", "?pick=1": "select_account", "?pick=0&prompt=none": ""} {
		to, _ := url.Parse(e.browser().get("/api/v1/auth/google/start" + query).Header.Get("Location"))
		if got := to.Query().Get("prompt"); to.Query().Get("state") == "" || got != want {
			t.Errorf("start%s: prompt %q, want %q", query, got, want)
		}
	}
}

// Row 1: a wrong state, no cookie, the cookie of another start, an expired
// cookie, two cookies of the name, a cookie signed with another key, and the
// cookie after a callback: each lands on google_error=again, the cookie is
// cleared, and the token address is never called. Then the right ones work.
func TestGoogleCallbackChecksTheState(t *testing.T) {
	e := newGoogleEnv(t, nil)
	b := e.browser()
	callback := b.atGoogle(b.start(), e.person())
	cb, _ := url.Parse(callback)
	state := cb.Query().Get("state")
	mine := b.cookie

	other := e.browser()
	other.start()
	sign := func(secret string, claims jwt.MapClaims) string {
		v, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return e.cookieName + "=" + v
	}
	startClaims := func(exp time.Time, purpose string) jwt.MapClaims {
		return jwt.MapClaims{"purpose": purpose, "state": state, "nonce": "n", "verifier": "v", "iat": exp.Add(-10 * time.Minute).Unix(), "exp": exp.Unix()}
	}
	withState := func(s string) string {
		q := cb.Query()
		q.Set("state", s)
		return cb.Path + "?" + q.Encode()
	}
	for what, c := range map[string]struct{ path, cookie string }{
		"a wrong state":                         {withState("another-state"), mine},
		"no state":                              {withState(""), mine},
		"no cookie":                             {callback, ""},
		"the cookie of another start":           {callback, other.cookie},
		"an expired cookie":                     {callback, sign("jwt-secret-under-test", startClaims(time.Now().Add(-time.Second), google.PurposeStart))},
		"two cookies of the name":               {callback, mine + "; " + mine},
		"a cookie signed with a stranger's key": {callback, sign("another secret", startClaims(time.Now().Add(time.Minute), google.PurposeStart))},
		"the cookie after a callback":           {callback, sign("jwt-secret-under-test", startClaims(time.Now().Add(time.Minute), google.PurposeDone))},
		"a cookie of another name only":         {callback, "hop_google_x=" + strings.TrimPrefix(mine, e.cookieName+"=")},
	} {
		r := e.call(c.path, c.cookie)
		cleared := false
		for _, k := range r.Cookies() {
			cleared = cleared || (k.Name == e.cookieName && k.MaxAge < 0)
		}
		if r.StatusCode != http.StatusFound || r.Header.Get("Location") != "/signin#google_error=again" || !cleared {
			t.Errorf("%s: %d, Location %q, cleared %v; want again", what, r.StatusCode, r.Header.Get("Location"), cleared)
		}
	}
	if n := e.google.tokenCalls(); n != 0 {
		t.Errorf("the token address was called %d times", n)
	}
	if loc := e.call(callback, mine).Header.Get("Location"); !strings.HasPrefix(loc, "/signin#google=") || e.google.tokenCalls() != 1 {
		t.Errorf("the right state and cookie: %q, token calls %d", loc, e.google.tokenCalls())
	}
	// Google's own error, such as a person who cancels: again too.
	if loc := e.browser().google(url.Values{"deny": {"1"}}); loc != "/signin#google_error=again" {
		t.Errorf("Google refused: %q", loc)
	}
}

// Rows 2 and 4: another nonce, another client's aud, another iss, a past exp,
// an empty sub: each lands on again, and no account is made.
func TestGoogleCallbackChecksTheIDToken(t *testing.T) {
	e := newGoogleEnv(t, nil)
	for what, spoil := range map[string]url.Values{
		"another nonce":    {"bad_nonce": {"another"}},
		"another aud":      {"bad_aud": {"another-client"}},
		"another iss":      {"bad_iss": {"https://accounts.google.com.evil.example"}},
		"Google's own iss": {"bad_iss": {"https://accounts.google.com"}},
		"a past exp":       {"bad_exp": {"1"}},
		"an empty sub":     {"bad_sub": {""}},
	} {
		p := e.person()
		for k, v := range spoil {
			p[k] = v
		}
		b := e.browser()
		if loc := b.google(p); loc != "/signin#google_error=again" || b.cookie != "" {
			t.Errorf("%s: %q, cookie %v; want again", what, loc, b.cookie != "")
		}
		if n := e.accounts(p); n != 0 {
			t.Errorf("%s: %d accounts made", what, n)
		}
	}
}

// Row 5: email_verified false, missing, or the string "true", or no email:
// each lands on unverified, and no account is made.
func TestGoogleRefusesAnEmailGoogleHasNotVerified(t *testing.T) {
	e := newGoogleEnv(t, nil)
	for what, spoil := range map[string]url.Values{
		"false":             {"verified": {"false"}},
		"missing":           {"verified": {"missing"}},
		`the string "true"`: {"verified": {"string"}},
		"no email":          {"noemail": {"1"}},
	} {
		p := e.person()
		for k, v := range spoil {
			p[k] = v
		}
		b := e.browser()
		if loc := b.google(p); loc != "/signin#google_error=unverified" || b.cookie != "" {
			t.Errorf("%s: %q, cookie %v; want unverified", what, loc, b.cookie != "")
		}
		refused(t, what+": a swap after", b.swap(map[string]string{"handover": "x", "username": "anyone"}), http.StatusGone, google.Ended)
		if n := e.accounts(p); n != 0 {
			t.Errorf("%s: %d accounts made", what, n)
		}
	}
}

// Row 6: whatever the start is given, a next of another site, a Host or an
// X-Forwarded-Host of another site, Google's redirect is the server's own,
// and the callback lands on /signin#... of the server's own address.
func TestGoogleAlwaysComesBackToTheSignInPage(t *testing.T) {
	e := newGoogleEnv(t, func(c *config.Config) { c.TrustForwardedFor = true })
	for what, change := range map[string]func(*http.Request){
		"next=https://evil.example": func(r *http.Request) { r.URL.RawQuery = "next=https://evil.example" },
		"next=//evil.example":       func(r *http.Request) { r.URL.RawQuery = "next=//evil.example" },
		"a redirect_uri":            func(r *http.Request) { r.URL.RawQuery = "redirect_uri=https://evil.example/cb" },
		"Host":                      func(r *http.Request) { r.Host = "evil.example" },
		"X-Forwarded-Host":          func(r *http.Request) { r.Header.Set("X-Forwarded-Host", "evil.example") },
	} {
		b := e.browser()
		to := b.start(change)
		if got := to.Query().Get("redirect_uri"); got != gateBase+"/api/v1/auth/google/callback" {
			t.Errorf("%s: Google is told to come back to %q", what, got)
		}
		loc := b.get(b.atGoogle(to, e.person())).Header.Get("Location")
		if !strings.HasPrefix(loc, "/signin#google=") {
			t.Errorf("%s: the callback sent the browser to %q", what, loc)
		}
		b = e.browser()
		if loc := b.get(b.atGoogle(b.start(change), url.Values{"deny": {"1"}})).Header.Get("Location"); loc != "/signin#google_error=again" {
			t.Errorf("%s, Google refused: %q", what, loc)
		}
	}
}

// Row 7: the hand-over gives a session once, and only with its own cookie.
func TestGoogleHandOverWorksOnceAndOnlyWithItsCookie(t *testing.T) {
	e := newGoogleEnv(t, nil)
	p := e.person()
	username := e.signUp(p).str("username")

	a, other := e.browser(), e.browser()
	h := a.handover(p)
	otherH := other.handover(p)
	mine := a.cookie
	for what, cookie := range map[string]string{
		"no cookie":                "",
		"another browser's cookie": other.cookie,
		"two cookies of the name":  mine + "; " + mine,
	} {
		headers := []string{}
		if cookie != "" {
			headers = []string{"Cookie", cookie}
		}
		refused(t, what, e.post("/api/v1/auth/google/swap", map[string]string{"handover": h}, headers...), http.StatusGone, google.Ended)
	}
	refused(t, "another hand-over with the cookie", a.swap(map[string]string{"handover": otherH}), http.StatusGone, google.Ended)
	refused(t, "no hand-over", a.swap(map[string]string{}), http.StatusGone, google.Ended)

	r := a.swap(map[string]string{"handover": h})
	session(t, "the right one", r, username)
	if a.cookie != "" {
		t.Error("the session did not clear the cookie")
	}
	refused(t, "the same again", e.post("/api/v1/auth/google/swap", map[string]string{"handover": h}, "Cookie", mine), http.StatusGone, google.Ended)
	session(t, "the other browser's own", other.swap(map[string]string{"handover": otherH}), username)
	refused(t, "not JSON", e.post("/api/v1/auth/google/swap", "handover", "Cookie", mine), http.StatusBadRequest, "Invalid JSON payload")
}

// Row 12: a first Google sign in picks a username, with the suggestion; the
// account has no password, and a password typed for it is refused with the
// sentence at sign in and on the consent page. Its session approves a device
// code, and Google signs it in again at once.
func TestGoogleSignUpPicksAUsernameAndHasNoPassword(t *testing.T) {
	e := newGoogleEnv(t, nil)
	p := e.person()
	suggestion := strings.TrimSuffix(p.Get("email"), "@example.test")
	b := e.browser()
	h := b.handover(p)
	r := b.swap(map[string]string{"handover": h})
	if r.status != http.StatusOK || r.text != `{"step":"username","email":"`+p.Get("email")+`","suggestion":"`+suggestion+`"}` {
		t.Fatalf("the first swap: %d %q", r.status, r.text)
	}
	taken := e.register()
	refused(t, "a taken username", b.swap(map[string]string{"handover": h, "username": taken.username}), http.StatusConflict, "This username is already taken")
	refused(t, "a short username", b.swap(map[string]string{"handover": h, "username": "ab"}), http.StatusBadRequest, user.UsernameShapeRule)
	refused(t, "a reserved username", b.swap(map[string]string{"handover": h, "username": "admin"}), http.StatusBadRequest, user.ErrUsernameReserved.Error())
	if r := b.swap(map[string]string{"handover": h, "username": "  "}); r.status != http.StatusOK || r.body["step"] != "username" {
		t.Errorf("a blank username: %d %q, want the username step", r.status, r.text)
	}

	r = b.swap(map[string]string{"handover": h, "username": " " + strings.ToUpper(suggestion) + " ", "password": "ignored"})
	session(t, "the suggestion", r, suggestion)
	if r.body["name"] != "Gina Rao" || r.body["email"] != p.Get("email") {
		t.Errorf("the session: %q", r.text)
	}
	var password, sub, email, name string
	if err := e.conn.QueryRow(`SELECT password, google_sub, email, name FROM users WHERE id = ?`, r.str("id")).Scan(&password, &sub, &email, &name); err != nil ||
		password != "" || sub != p.Get("sub") || email != p.Get("email") || name != "Gina Rao" {
		t.Errorf("the account: password %q, google_sub %q, email %q, name %q, %v", password, sub, email, name, err)
	}
	token := r.str("token")
	if me := e.send(http.MethodGet, "/api/v1/me", nil, "Authorization", "Bearer "+token); me.status != http.StatusOK || me.body["username"] != suggestion {
		t.Errorf("/api/v1/me: %d %q", me.status, me.text)
	}

	for _, pw := range []string{"", "a guess", gatePassword} {
		refused(t, "login with "+pw, e.post("/api/v1/login", map[string]string{"username": suggestion, "password": pw}), http.StatusForbidden, auth.GoogleOnly)
	}
	// It has no password, and lets an agent ask as it all the same.
	if _, access, _ := e.authorize(account{jwt: token}); e.caller("Authorization", "Bearer "+access) != r.body["id"] {
		t.Errorf("an agent the Google account allowed does not ask as it")
	}

	code := e.post("/api/v1/device/start", map[string]string{"hostname": "gs-mac"}).str("user_code")
	if r := e.post("/api/v1/device/approve", map[string]string{"user_code": code}, "Authorization", "Bearer "+token); r.status != http.StatusOK {
		t.Errorf("approving a device code: %d %q", r.status, r.text)
	}

	again := e.browser()
	r2 := again.swap(map[string]string{"handover": again.handover(p)})
	session(t, "Google again", r2, suggestion)
	if r2.body["id"] != r.body["id"] {
		t.Errorf("Google again gave account %v, want %v", r2.body["id"], r.body["id"])
	}
}

// Row 10: Google finds a password account by its email in any case, and
// links to it only with its password, counted as at sign in; then Google
// signs in to it at once, and the password still works.
func TestGoogleLinksAPasswordAccountOnlyWithItsPassword(t *testing.T) {
	e := newGoogleEnv(t, func(c *config.Config) { c.TrustForwardedFor = true })
	a := e.register()
	p := e.person()
	p.Set("email", strings.ToUpper(a.username[:1])+a.username[1:]+"@Example.TEST") // the account's is <username>@example.test
	b := e.browser()
	h := b.handover(p)
	r := b.swap(map[string]string{"handover": h})
	if r.status != http.StatusOK || r.text != `{"step":"password","email":"`+p.Get("email")+`","username":"`+a.username+`"}` {
		t.Fatalf("the first swap: %d %q", r.status, r.text)
	}
	for i := 0; i < auth.PasswordTries; i++ {
		refused(t, "a wrong password", b.swap(map[string]string{"handover": h, "password": "a wrong guess"}), http.StatusUnauthorized, "Invalid password")
	}
	refused(t, "the right password after ten wrong", b.swap(map[string]string{"handover": h, "password": gatePassword}), http.StatusTooManyRequests, auth.TooManyPasswords)
	refused(t, "login from that address", e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}), http.StatusTooManyRequests, auth.TooManyPasswords)

	elsewhere := []string{"X-Forwarded-For", "127.0.0.1, 203.0.113.9"}
	r = b.swap(map[string]string{"handover": h, "password": gatePassword, "username": "ignored-" + a.username[4:]}, elsewhere...)
	session(t, "the right password from another address", r, a.username)
	if r.body["id"] != a.id {
		t.Errorf("signed in to %v, want %s", r.body["id"], a.id)
	}
	var sub string
	if err := e.conn.QueryRow(`SELECT google_sub FROM users WHERE id = ?`, a.id).Scan(&sub); err != nil || sub != p.Get("sub") {
		t.Errorf("google_sub %q, %v; want %q", sub, err, p.Get("sub"))
	}

	again := e.browser()
	session(t, "Google again", again.swap(map[string]string{"handover": again.handover(p)}), a.username)
	session(t, "the password still", e.post("/api/v1/login", map[string]string{"username": a.username, "password": gatePassword}, elsewhere...), a.username)
	if n := e.accounts(p); n != 1 {
		t.Errorf("%d accounts with the email or the sub, want 1", n)
	}

	// The same email but for an accent: the database's collation takes it as
	// the same, hop does not. So it is not the account's, no password is
	// asked, and the unique key on the email refuses a second account.
	accent := e.person()
	accent.Set("email", "g\u00e1"+a.username[2:]+"@example.test")
	b4 := e.browser()
	h4 := b4.handover(accent)
	if r := b4.swap(map[string]string{"handover": h4}); r.status != http.StatusOK || r.body["step"] != "username" {
		t.Errorf("an email with an accent: %d %q, want the username step", r.status, r.text)
	}
	refused(t, "an account for it", b4.swap(map[string]string{"handover": h4, "username": "accent-" + a.username[4:]}), http.StatusConflict, "This email is already registered")
}

// Row 11: the email alone never gives the account of that email, nor makes a
// second one; an account linked to another Google account, or with no
// password, cannot be linked at all.
func TestGoogleCannotTakeAnAccountByEmailAlone(t *testing.T) {
	e := newGoogleEnv(t, nil)
	a := e.register()
	p := e.person()
	p.Set("email", a.username+"@example.test")
	b := e.browser()
	h := b.handover(p)
	newName := "takeover-" + a.username[4:]
	for what, body := range map[string]map[string]string{
		"only the hand-over": {"handover": h},
		"a new username":     {"handover": h, "username": newName},
		"the account's name": {"handover": h, "username": a.username},
		"an empty password":  {"handover": h, "password": "", "username": newName},
	} {
		if r := b.swap(body); r.status != http.StatusOK || r.body["step"] != "password" || r.body["token"] != nil {
			t.Errorf("%s: %d %q, want the password step", what, r.status, r.text)
		}
	}
	var linked, others int
	e.conn.QueryRow(`SELECT COUNT(*) FROM users WHERE id = ? AND google_sub IS NOT NULL`, a.id).Scan(&linked)
	e.conn.QueryRow(`SELECT COUNT(*) FROM users WHERE username = ? OR google_sub = ?`, newName, p.Get("sub")).Scan(&others)
	if linked != 0 || others != 0 {
		t.Errorf("linked %d, other accounts %d; want none", linked, others)
	}

	// An account linked to another Google account.
	l := e.register()
	if _, err := e.conn.Exec(`UPDATE users SET google_sub = ? WHERE id = ?`, "other-"+l.username, l.id); err != nil {
		t.Fatal(err)
	}
	p2 := e.person()
	p2.Set("email", l.username+"@example.test")
	b2 := e.browser()
	h2 := b2.handover(p2)
	refused(t, "linked to another, no password", b2.swap(map[string]string{"handover": h2}), http.StatusConflict, google.CannotLink)
	refused(t, "linked to another, its password", b2.swap(map[string]string{"handover": h2, "password": gatePassword}), http.StatusConflict, google.CannotLink)

	// An account with no password: one made with Google.
	g := e.person()
	e.signUp(g)
	p3 := e.person()
	p3.Set("email", strings.ToUpper(g.Get("email")))
	b3 := e.browser()
	h3 := b3.handover(p3)
	refused(t, "no password, none given", b3.swap(map[string]string{"handover": h3}), http.StatusConflict, google.CannotLink)
	refused(t, "no password, one given", b3.swap(map[string]string{"handover": h3, "password": "anything"}), http.StatusConflict, google.CannotLink)
	var n int
	if e.conn.QueryRow(`SELECT COUNT(*) FROM users WHERE google_sub = ?`, p3.Get("sub")).Scan(&n); n != 0 {
		t.Errorf("%d accounts with the second Google account", n)
	}

	// An account with no password and no Google account: one the old sign in
	// with Clerk made. Only the missing password refuses it.
	c := e.register()
	if _, err := e.conn.Exec(`UPDATE users SET password = '' WHERE id = ?`, c.id); err != nil {
		t.Fatal(err)
	}
	p4 := e.person()
	p4.Set("email", c.username+"@example.test")
	b4 := e.browser()
	h4 := b4.handover(p4)
	refused(t, "no password and no Google account, none given", b4.swap(map[string]string{"handover": h4}), http.StatusConflict, google.CannotLink)
	refused(t, "no password and no Google account, one given", b4.swap(map[string]string{"handover": h4, "password": gatePassword}), http.StatusConflict, google.CannotLink)
	if e.conn.QueryRow(`SELECT COUNT(*) FROM users WHERE id = ? AND google_sub IS NOT NULL`, c.id).Scan(&n); n != 0 {
		t.Error("the account with no password was linked")
	}
}

// Two swaps of one hand-over at once, each with its own username, as a double
// click or two tabs send them: one account is made, one swap gets its
// session, and the other is told the sign in has ended (2.8, the 410 of a
// race). MySQL names the email's key first, so the key alone cannot tell.
func TestGoogleSignUpTwiceAtOnceMakesOneAccount(t *testing.T) {
	e := newGoogleEnv(t, nil)
	for round := 1; round <= 5; round++ {
		p := e.person()
		b := e.browser()
		h := b.handover(p)
		name := strings.TrimSuffix(p.Get("email"), "@example.test")
		var wg sync.WaitGroup
		got := make([]string, 2)
		for i, username := range []string{name + "a", name + "b"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				body, _ := json.Marshal(map[string]string{"handover": h, "username": username})
				req, _ := http.NewRequest(http.MethodPost, e.url+"/api/v1/auth/google/swap", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Cookie", b.cookie)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					got[i] = err.Error()
					return
				}
				text, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				got[i] = strconv.Itoa(resp.StatusCode) + " " + strings.TrimSpace(string(text))
				if resp.StatusCode == http.StatusOK && strings.Contains(got[i], `"token"`) {
					got[i] = "200 a session" // its token stays out of the test's output
				}
			}()
		}
		wg.Wait()
		slices.Sort(got)
		if got[0] != "200 a session" || got[1] != "410 "+google.Ended {
			t.Errorf("round %d: %q, want one session and one 410 %q", round, got, google.Ended)
		}
		if n := e.accounts(p); n != 1 {
			t.Errorf("round %d: %d accounts, want 1", round, n)
		}
	}
}

// Row 20: 31 callbacks with the right state and a refused code, from one
// address: the token address is called 30 times, and the 31st lands on
// again without a call. A callback that signs in gives its try back, so 35
// of those first take none of the 30.
func TestGoogleCallbackLimitsTokenCalls(t *testing.T) {
	e := newGoogleEnv(t, nil)
	p := e.person()
	for i := 0; i < 35; i++ {
		e.browser().handover(p)
	}
	before := e.google.tokenCalls()
	b := e.browser()
	cb, _ := url.Parse(b.atGoogle(b.start(), e.person()))
	q := cb.Query()
	q.Set("code", "a code the stand-in refuses")
	refusedCode := cb.Path + "?" + q.Encode()
	for i := 1; i <= 31; i++ {
		if loc := e.call(refusedCode, b.cookie).Header.Get("Location"); loc != "/signin#google_error=again" {
			t.Fatalf("callback %d: %q", i, loc)
		}
	}
	if n := e.google.tokenCalls() - before; n != 30 {
		t.Errorf("the token address was called %d times, want 30", n)
	}
}

// logBuffer is the server's log, kept for the test.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Row 8: over a whole run (starts, callbacks good and bad, every step of the
// swap, failures), no secret of 2.12 is in a log line, the hand-over is only
// after "#" in a Location, and no Location holds a code or a token.
func TestGoogleKeepsSecretsOutOfLogsAndAddresses(t *testing.T) {
	logs := &logBuffer{}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	e := newGoogleEnv(t, func(c *config.Config) { c.TrustForwardedFor = true })
	var tokens []string
	sessionOf := func(r reply) {
		if tok, _ := r.body["token"].(string); tok != "" {
			tokens = append(tokens, tok)
		}
	}

	// A new person: the username step, a reserved name, then the account,
	// then the spent hand-over.
	p := e.person()
	b := e.browser()
	h := b.handover(p)
	b.swap(map[string]string{"handover": h})
	b.swap(map[string]string{"handover": h, "username": "admin"})
	sessionOf(b.swap(map[string]string{"handover": h, "username": strings.TrimSuffix(p.Get("email"), "@example.test")}))
	b.swap(map[string]string{"handover": h})

	// A password account: the password step, a wrong one, the right one, Google again.
	a := e.register()
	p2 := e.person()
	p2.Set("email", a.username+"@example.test")
	b2 := e.browser()
	h2 := b2.handover(p2)
	b2.swap(map[string]string{"handover": h2})
	b2.swap(map[string]string{"handover": h2, "password": "the wrong password of the log test"})
	sessionOf(b2.swap(map[string]string{"handover": h2, "password": gatePassword}))
	b3 := e.browser()
	sessionOf(b3.swap(map[string]string{"handover": b3.handover(p2)}))

	// Failures: Google refused, a wrong state, a refused code, an unverified email, another nonce.
	e.browser().google(url.Values{"deny": {"1"}})
	b4 := e.browser()
	cb, _ := url.Parse(b4.atGoogle(b4.start(), e.person()))
	q := cb.Query()
	q.Set("state", "wrong")
	e.call(cb.Path+"?"+q.Encode(), b4.cookie)
	q = cb.Query()
	q.Set("code", "refused")
	e.call(cb.Path+"?"+q.Encode(), b4.cookie)
	bad := e.person()
	bad.Set("verified", "false")
	e.browser().google(bad)
	bad = e.person()
	bad.Set("bad_nonce", "another")
	e.browser().google(bad)

	e.google.mu.Lock()
	fromGoogle := slices.Concat(e.google.secrets, e.google.verifiers)
	e.google.mu.Unlock()
	if len(tokens) != 3 || len(fromGoogle) < 10 {
		t.Fatalf("the run gave %d sessions and %d codes, verifiers and ID tokens", len(tokens), len(fromGoogle))
	}
	secrets := slices.Concat([]string{googleSecret, gatePassword, "the wrong password of the log test"}, e.seen, fromGoogle, tokens)

	log := logs.String()
	for _, want := range []string{"google sign in did not finish", `msg="google sign in" username=`, "the token address refused the code", "status=400", "error=invalid_grant"} {
		if !strings.Contains(log, want) {
			t.Fatalf("the log has no %q: it was not caught\n%s", want, log)
		}
	}
	for _, s := range secrets {
		if s != "" && strings.Contains(log, s) {
			t.Errorf("the log holds a secret: %.12s...", s)
		}
	}
	codesAndTokens := slices.Concat(fromGoogle, tokens, []string{googleSecret})
	for _, loc := range e.locations {
		for _, s := range codesAndTokens {
			if s != "" && strings.Contains(loc, s) {
				t.Errorf("a Location holds a code or a token: %.40s...", loc)
			}
		}
		for _, h := range e.handovers {
			if strings.Contains(loc, h) && loc != "/signin#google="+h {
				t.Errorf("a hand-over not after the # of the sign in page: %.40s...", loc)
			}
		}
	}
}
