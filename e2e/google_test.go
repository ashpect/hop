package e2e

// Google sign in (05-onboarding.md, step 2), run by the hop server itself
// against a stand-in Google in this test process: a new person picks a
// username and has no password; Maya's password account is found by its
// email and linked only with her password; an email Google has not verified
// is refused; and hop app signs in with Google in the browser.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// The Google client the server is given (GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET).
const (
	googleClient = "e2e-google-client"
	googleSecret = "e2e-google-secret"
)

// standIn is the stand-in Google (HOP_FAKE_GOOGLE). It checks what Google
// checks: the client, its secret, the same redirect address in both calls,
// PKCE with S256, and a code that works once. The test picks the person with
// the authorize address's own email, name and verified=false, which the
// server never sends.
type standIn struct {
	*httptest.Server
	mu    sync.Mutex
	codes map[string]googleCode
}

type googleCode struct {
	redirect, challenge, nonce, email, name string
	verified                                bool
}

func newStandIn(t *testing.T) *standIn {
	g := &standIn{codes: map[string]googleCode{}}
	g.Server = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.Close)
	return g
}

func (g *standIn) serve(w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.URL.Path {
	case "GET /authorize":
		q := r.URL.Query()
		redirect := q.Get("redirect_uri")
		if q.Get("client_id") != googleClient || q.Get("response_type") != "code" || q.Get("scope") != "openid email profile" ||
			q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || q.Get("state") == "" || q.Get("nonce") == "" ||
			!strings.HasSuffix(redirect, "/api/v1/auth/google/callback") {
			http.Error(w, "the stand-in Google refuses this authorize address", http.StatusBadRequest)
			return
		}
		if q.Get("email") == "" && q.Get("deny") == "" { // a person at a real browser (E2E_HOLD) says who they are
			io.WriteString(w, standInPage(q))
			return
		}
		back := url.Values{"state": {q.Get("state")}}
		if q.Get("deny") != "" { // the person cancels at Google
			back.Set("error", "access_denied")
		} else {
			code := randomHex(16)
			g.mu.Lock()
			g.codes[code] = googleCode{redirect: redirect, challenge: q.Get("code_challenge"), nonce: q.Get("nonce"),
				email: q.Get("email"), name: q.Get("name"), verified: q.Get("verified") != "false"}
			g.mu.Unlock()
			back.Set("code", code)
		}
		http.Redirect(w, r, redirect+"?"+back.Encode(), http.StatusFound)
	case "POST /token":
		r.ParseForm()
		f := r.PostForm
		g.mu.Lock()
		c, ok := g.codes[f.Get("code")]
		delete(g.codes, f.Get("code"))
		g.mu.Unlock()
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		w.Header().Set("Content-Type", "application/json")
		if !ok || f.Get("grant_type") != "authorization_code" || f.Get("client_id") != googleClient || f.Get("client_secret") != googleSecret ||
			f.Get("redirect_uri") != c.redirect || base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		now := time.Now().Unix()
		json.NewEncoder(w).Encode(map[string]any{"access_token": "stand-in", "token_type": "Bearer", "expires_in": 3600,
			"id_token": idToken(map[string]any{"iss": g.URL, "aud": googleClient, "sub": "google-" + strings.ToLower(c.email),
				"email": c.email, "email_verified": c.verified, "name": c.name, "nonce": c.nonce, "iat": now, "exp": now + 3600})})
	default:
		http.NotFound(w, r)
	}
}

// idToken is an ID token as Google's token address gives it. Its signature
// is made with a key of the stand-in's own: the server does not check it.
// standInPage is the stand-in's "choose an account" page: the authorize
// address again, with the person the form names.
func standInPage(q url.Values) string {
	var hidden strings.Builder
	for k, vs := range q {
		for _, v := range vs {
			hidden.WriteString(`<input type="hidden" name="` + html.EscapeString(k) + `" value="` + html.EscapeString(v) + `">`)
		}
	}
	return `<!doctype html><meta charset="utf-8"><title>Stand-in Google</title>
<body style="font: 16px system-ui; max-width: 26em; margin: 4em auto">
<h1 style="font-size: 20px">Stand-in Google (tests only)</h1>
<form method="get" action="/authorize">` + hidden.String() + `
<p><label>Email <input name="email" value="zoe@example.test" size="28"></label></p>
<p><label>Name <input name="name" value="Zoe Hart" size="28"></label></p>
<p><label>Email verified <select name="verified"><option>true</option><option>false</option></select></label></p>
<p><button>Continue</button> <button name="deny" value="1">Cancel</button></p>
</form></body>`
}

func idToken(claims map[string]any) string {
	part := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	signed := part(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + part(claims)
	mac := hmac.New(sha256.New, []byte("the stand-in's own key"))
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// browser is one person's browser: it keeps the server's cookie, and follows
// no redirect, so each step of the sign in is seen.
type browser struct {
	w *world
	c *http.Client
}

func (w *world) browser() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{w: w, c: &http.Client{Jar: jar, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (b *browser) do(req *http.Request) reply {
	t := b.w.t
	t.Helper()
	resp, err := b.c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	return reply{status: resp.StatusCode, text: string(text), header: resp.Header}
}

// google is "Continue with Google" on the sign in page, then the person who
// picks their account at the stand-in. It gives where the server sends the
// browser back: /signin#google=<hand-over>, or /signin#google_error=<why>.
func (b *browser) google(who url.Values) string {
	t := b.w.t
	t.Helper()
	r := b.do(newRequest(t, "GET", b.w.url+"/api/v1/auth/google/start", nil))
	at := r.header.Get("Location")
	if r.status != http.StatusFound || !strings.HasPrefix(at, b.w.google.URL+"/authorize?") {
		t.Fatalf("the start: %d to %q", r.status, at)
	}
	r = b.do(newRequest(t, "GET", at+"&"+who.Encode(), nil))
	back := r.header.Get("Location")
	if r.status != http.StatusFound || !strings.HasPrefix(back, b.w.url+"/api/v1/auth/google/callback?") {
		t.Fatalf("the stand-in: %d to %q: %s", r.status, back, r.text)
	}
	r = b.do(newRequest(t, "GET", back, nil))
	if r.status != http.StatusFound || !strings.HasPrefix(r.header.Get("Location"), "/signin#") {
		t.Fatalf("the callback: %d to %q: %s", r.status, r.header.Get("Location"), r.text)
	}
	return r.header.Get("Location")
}

// handover is the hand-over in where the callback sent the browser.
func handover(t *testing.T, at string) string {
	t.Helper()
	h, ok := strings.CutPrefix(at, "/signin#google=")
	if !ok || h == "" {
		t.Fatalf("the callback sent the browser to %q, with no hand-over", at)
	}
	return h
}

// swap is the sign in page's POST of the hand-over, with the browser's cookie.
func (b *browser) swap(body map[string]string) reply {
	b.w.t.Helper()
	return b.do(newRequest(b.w.t, "POST", b.w.url+"/api/v1/auth/google/swap", body))
}

// googleStep is a swap's answer that asks for one more step.
type googleStep struct {
	Step       string `json:"step"`
	Email      string `json:"email"`
	Suggestion string `json:"suggestion"`
	Username   string `json:"username"`
}

type session struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Token    string `json:"token"`
}

func (b *browser) step(t *testing.T, body map[string]string, want shape) googleStep {
	t.Helper()
	var s googleStep
	b.swap(body).shaped(t, want).decode(t, &s)
	return s
}

func (b *browser) session(t *testing.T, body map[string]string) session {
	t.Helper()
	var s session
	b.swap(body).shaped(t, sSession).decode(t, &s)
	if s.Token == "" {
		t.Fatalf("a swap answered no session: %+v", s)
	}
	return s
}

// The people at the stand-in Google.
var (
	ginaAtGoogle = url.Values{"email": {"gina@example.test"}, "name": {"Gina Rao"}}
	mayaAtGoogle = url.Values{"email": {"MAYA@example.test"}, "name": {"Maya Iyer"}} // her email, in another case
	veraAtGoogle = url.Values{"email": {"vera@example.test"}, "name": {"Vera Das"}, "verified": {"false"}}
)

const ended = "That Google sign in has ended. Start again with Google."

// googleNewPerson: Gina has no hop account. She picks her username, has no
// password, and comes back with Google at once.
func (w *world) googleNewPerson(t *testing.T) {
	b := w.browser()
	h := handover(t, b.google(ginaAtGoogle))
	equal(t, "the first answer", b.step(t, map[string]string{"handover": h}, sGoogleUsername),
		googleStep{Step: "username", Email: "gina@example.test", Suggestion: "gina"})
	s := b.session(t, map[string]string{"handover": h, "username": "gina"})
	equal(t, "Gina's session", s.Username+" / "+s.Name+" / "+s.Email, "gina / Gina Rao / gina@example.test")
	var me session
	w.call(s.Token, "GET", "/api/v1/me", nil).shaped(t, sMe).decode(t, &me)
	equal(t, "/api/v1/me", me.ID+" "+me.Username+" / "+me.Name+" / "+me.Email, s.ID+" gina / Gina Rao / gina@example.test")
	refused(t, "the same hand-over again", b.swap(map[string]string{"handover": h}), http.StatusGone, ended)
	refused(t, "a password for Gina", w.call("", "POST", "/api/v1/login", map[string]string{"username": "gina", "password": password}),
		http.StatusForbidden, "This account signs in with Google.")

	again := w.browser()
	s2 := again.session(t, map[string]string{"handover": handover(t, again.google(ginaAtGoogle))})
	equal(t, "Google again", s2.ID+" "+s2.Username, s.ID+" gina")
	w.p["gina"] = &person{username: "gina", name: "Gina Rao", id: s.ID, jwt: s2.Token}
}

// googleFindsMaya: Google with the email of Maya's password account asks for
// her password once, then signs her in at once. Her password still works.
func (w *world) googleFindsMaya(t *testing.T) {
	b := w.browser()
	h := handover(t, b.google(mayaAtGoogle))
	want := googleStep{Step: "password", Email: "MAYA@example.test", Username: "maya"}
	equal(t, "the first answer", b.step(t, map[string]string{"handover": h}, sGooglePassword), want)
	// A username makes no account for an email that has one.
	equal(t, "with a username", b.step(t, map[string]string{"handover": h, "username": "maya-google"}, sGooglePassword), want)
	refused(t, "an account named in the swap", w.as("dev", "POST", "/api/v1/getUserByUsername", map[string]string{"username": "maya-google"}),
		http.StatusNotFound, "User not found")
	refused(t, "a wrong password", b.swap(map[string]string{"handover": h, "password": "wrong-password-9"}), http.StatusUnauthorized, "Invalid password")
	s := b.session(t, map[string]string{"handover": h, "password": password})
	equal(t, "Maya's session", s.ID+" "+s.Username, w.p["maya"].id+" maya")

	again := w.browser()
	equal(t, "Google again", again.session(t, map[string]string{"handover": handover(t, again.google(mayaAtGoogle))}).ID, w.p["maya"].id)
	var me session
	w.call("", "POST", "/api/v1/login", map[string]string{"username": "maya", "password": password}).decode(t, &me)
	equal(t, "her password still signs in", me.ID, w.p["maya"].id)
}

// googleUnverified: an email Google has not verified makes nothing.
func (w *world) googleUnverified(t *testing.T) {
	b := w.browser()
	equal(t, "where the browser is sent back", b.google(veraAtGoogle), "/signin#google_error=unverified")
	refused(t, "a swap after it", b.swap(map[string]string{"handover": "anything"}), http.StatusGone, ended)
	refused(t, "an account for Vera", w.as("dev", "POST", "/api/v1/getUserByUsername", map[string]string{"username": "vera"}),
		http.StatusNotFound, "User not found")
}

// googleInTheBrowser: hop app's step 1 with "Continue with Google". The door
// starts the sign in of hop init and waits; the browser signs Gina in with
// Google and approves the code hop app shows. Signed out and in again the
// same way, Gina gets her device and hop folder back.
func (s *appScenario) googleInTheBrowser(t *testing.T) {
	s.started(t)
	w, c := s.w, s.c
	s.a = c.startApp() // the step before quit it
	s.a.next("state", "running")
	omar := c.config()
	if r := c.door("POST", "/local/v1/signout", nil); r.status != http.StatusOK {
		t.Fatalf("Omar signs out: %d %s", r.status, r.text)
	}
	s.a.next("state", "setup")

	start := func() *serverChange {
		t.Helper()
		st := c.setupStatus("POST", "/local/v1/setup/browser", map[string]string{"server": w.url})
		b := st.Browser
		if st.Step != "" || b == nil || b.State != "waiting" || b.Server != w.url || !regexp.MustCompile(`^HOP-[A-Z0-9]+$`).MatchString(b.UserCode) ||
			b.VerifyURL != w.url+"/device?code="+b.UserCode+"&with=google" {
			t.Fatalf("the sign in in the browser: %+v", st)
		}
		return b
	}
	// The browser signs Gina in with Google (a session at once) and approves the code hop app shows.
	approve := func(b *serverChange) {
		t.Helper()
		if r := send(t, newRequest(t, "GET", b.VerifyURL, nil)); r.status != http.StatusOK || !strings.Contains(r.text, `<div id="root"></div>`) {
			t.Fatalf("the sign in page %s: %d", b.VerifyURL, r.status)
		}
		br := w.browser()
		gina := br.session(t, map[string]string{"handover": handover(t, br.google(ginaAtGoogle))})
		equal(t, "who Google signs in", gina.Username, "gina")
		w.p["gina"] = &person{username: "gina", name: "Gina Rao", id: gina.ID, jwt: gina.Token}
		if r := w.call(gina.Token, "POST", "/api/v1/device/approve", map[string]string{"user_code": b.UserCode}); r.status != http.StatusOK {
			t.Fatalf("approve %s: %d %s", b.UserCode, r.status, r.text)
		}
	}

	// Started and stopped: nothing waits.
	stopped := start()
	if st := c.setupStatus("POST", "/local/v1/setup/browser/stop", nil); st.Browser != nil || st.Step != "" {
		t.Fatalf("stop: %+v", st)
	}

	// Started again: Gina, through Google, at step 2, on a new device.
	b := start()
	if b.UserCode == stopped.UserCode {
		t.Fatal("the second sign in has the code of the first")
	}
	approve(b)
	var su setupStatus
	eventually(t, 30*time.Second, "hop app at step 2", func() bool { su = c.setupStatus("GET", "/local/v1/status", nil); return su.Step == "folder" })
	if su.Username != "gina" || su.Server != w.url || su.HopFolder != c.hop || !su.Found || su.Items != 2 || su.Browser != nil || su.Message != "" {
		t.Fatalf("status at step 2: %+v", su) // Nina's hop-shared, as it is
	}
	folder := filepath.Join(filepath.Dir(c.hop), "gina-shared") // a folder of her own, made in the Mac's folder panel
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	c.setupStatus("POST", "/local/v1/setup/folder/choose", map[string]string{"folder": folder})
	run := c.appStatus("POST", "/local/v1/setup/folder", nil)
	s.a.next("state", "running")
	devices := w.devices("gina")
	if len(devices) != 1 || !strings.HasPrefix(devices[0].Ident, "hop@gina-") || devices[0].ID == omar.DeviceID ||
		run.Device.ID != devices[0].ID || run.HopFolder != folder || run.Username != "gina" {
		t.Fatalf("Gina's device %+v, status %+v", devices, run)
	}

	// Signed out and in again the same way: the same device and hop folder, and it runs at once.
	if r := c.door("POST", "/local/v1/signout", nil); r.status != http.StatusOK {
		t.Fatalf("Gina signs out: %d %s", r.status, r.text)
	}
	s.a.next("state", "setup")
	approve(start())
	s.a.next("state", "running")
	again := c.appStatus("GET", "/local/v1/status", nil)
	if again.Device.ID != devices[0].ID || again.HopFolder != folder || again.Username != "gina" {
		t.Fatalf("status after the sign in again: %+v", again)
	}
	if cfg := c.config(); cfg.Username != "gina" || cfg.DeviceID != devices[0].ID || cfg.Folder != folder || cfg.Token == "" {
		t.Fatalf("config.json: user %q device %q folder %q", cfg.Username, cfg.DeviceID, cfg.Folder)
	}
	if d := w.devices("gina"); len(d) != 1 || d[0].ID != devices[0].ID {
		t.Fatalf("Gina's devices: %+v", d)
	}
	s.a.quit()
}

// TestStandInGoogle checks the stand-in itself, with no hop server: what it
// refuses, the code that works once, PKCE, and the claims of its ID token.
func TestStandInGoogle(t *testing.T) {
	if os.Getenv("E2E") != "1" {
		t.Skip("the end to end run needs E2E=1 (see README.md)")
	}
	g := newStandIn(t)
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	callback := "http://127.0.0.1:3951/api/v1/auth/google/callback"
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	authorize := func(more url.Values) (int, url.Values) {
		q := url.Values{"client_id": {googleClient}, "redirect_uri": {callback}, "response_type": {"code"}, "scope": {"openid email profile"},
			"state": {"s1"}, "nonce": {"n1"}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
		for k, v := range more {
			q[k] = v
		}
		resp, err := noRedir.Get(g.URL + "/authorize?" + q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		back, _ := url.Parse(resp.Header.Get("Location"))
		return resp.StatusCode, back.Query()
	}
	token := func(code, verifier string) (int, map[string]any) {
		resp, err := http.PostForm(g.URL+"/token", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {callback},
			"client_id": {googleClient}, "client_secret": {googleSecret}, "code_verifier": {verifier}})
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	claims := func(idToken any) map[string]any {
		parts := strings.Split(idToken.(string), ".")
		b, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var c map[string]any
		json.Unmarshal(b, &c)
		return c
	}

	if code, _ := authorize(url.Values{"code_challenge_method": {"plain"}}); code != http.StatusBadRequest {
		t.Fatalf("a plain challenge: %d", code)
	}
	if code, back := authorize(url.Values{"deny": {"1"}}); code != http.StatusFound || back.Get("error") != "access_denied" || back.Get("state") != "s1" {
		t.Fatalf("a person who cancels: %d %v", code, back)
	}
	code, back := authorize(url.Values{"email": {"gina@example.test"}, "name": {"Gina Rao"}})
	if code != http.StatusFound || back.Get("code") == "" || back.Get("state") != "s1" {
		t.Fatalf("authorize: %d %v", code, back)
	}
	status, out := token(back.Get("code"), verifier)
	c := claims(out["id_token"])
	if status != 200 || out["token_type"] != "Bearer" || c["iss"] != g.URL || c["aud"] != googleClient || c["nonce"] != "n1" ||
		c["sub"] != "google-gina@example.test" || c["email"] != "gina@example.test" || c["email_verified"] != true || c["name"] != "Gina Rao" {
		t.Fatalf("token: %d %v %v", status, out, c)
	}
	if status, out := token(back.Get("code"), verifier); status != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Fatalf("the same code again: %d %v", status, out)
	}
	_, back = authorize(url.Values{"email": {"gina@example.test"}})
	if status, _ := token(back.Get("code"), strings.Repeat("w", 43)); status != http.StatusBadRequest {
		t.Fatalf("another verifier: %d", status)
	}
	_, back = authorize(url.Values{"email": {"vera@example.test"}, "verified": {"false"}})
	if _, out := token(back.Get("code"), verifier); claims(out["id_token"])["email_verified"] != false {
		t.Fatalf("an email it has not verified: %v", out)
	}
}
