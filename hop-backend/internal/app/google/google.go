// Package google is Google sign in, run by the hop server itself: the OpenID
// Connect code flow with PKCE, with the standard library and golang-jwt, and
// no outside sign-in service.
//
// The browser goes to Start, which keeps a state, a nonce and a PKCE verifier
// in a cookie and sends it on to Google. Google sends it back to Callback,
// which checks the state, swaps the code for an ID token at Google's token
// address, checks the token, writes who Google says the person is into the
// cookie, and sends the browser to /signin#google=<hand-over>. The page posts
// the hand-over to Swap, which answers a session, or asks for a username (a
// new account) or for the password of the account that has the email (a link).
package google

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// The sentences of the routes.
const (
	Off        = "Google sign in is off on this server."
	Ended      = "That Google sign in has ended. Start again with Google."
	CannotLink = "The hop account with this email cannot be linked to this Google account."
)

// The two purposes of the cookie. auth.ParseToken refuses a token with any
// purpose, so the cookie is never a session.
const (
	PurposeStart = "google-start"
	PurposeDone  = "google-done"
)

const (
	cookieLife     = 600 * time.Second
	maxSwapBody    = 16 << 10
	maxTokenAnswer = 1 << 20
	callbackPath   = "/api/v1/auth/google/callback"
)

// Accounts is the part of the user service Google sign in uses.
type Accounts interface {
	SessionForGoogleSub(sub string) (*user.Session, bool, error)
	AccountForEmail(email string) (*db.User, error)
	LinkGoogle(username, password, addr, sub string) (*user.Session, error)
	CreateGoogleUser(sub, email, username, name string) (*user.Session, error)
	SuggestUsername(email string) (string, error)
}

// Config is what Google sign in takes from the server's settings.
type Config struct {
	ClientID      string
	ClientSecret  string
	PublicBaseURL string // the server's own address: the redirect address, and the cookie's kind
	FakeGoogle    string // HOP_FAKE_GOOGLE: a stand-in Google on this computer, for tests only
	JWTSecret     string // signs the cookie
}

// Handler serves the four routes of Google sign in.
type Handler struct {
	cfg          Config
	accounts     Accounts
	authorizeURL string
	tokenURL     string
	issuers      []string
	redirectURI  string
	cookieName   string
	secure       bool
	client       *http.Client
	tokenTries   *auth.Attempts // token calls per client address
	spent        *spent
}

// NewHandler makes the handler. Only cfg.FakeGoogle changes where it goes for
// Google.
func NewHandler(cfg Config, accounts Accounts) *Handler {
	h := &Handler{
		cfg:          cfg,
		accounts:     accounts,
		authorizeURL: "https://accounts.google.com/o/oauth2/v2/auth",
		tokenURL:     "https://oauth2.googleapis.com/token",
		issuers:      []string{"https://accounts.google.com", "accounts.google.com"},
		redirectURI:  cfg.PublicBaseURL + callbackPath,
		cookieName:   "hop_google",
		client:       &http.Client{Timeout: 10 * time.Second},
		tokenTries:   auth.NewAttempts(30, 15*time.Minute),
		spent:        &spent{until: map[string]time.Time{}},
	}
	if cfg.FakeGoogle != "" {
		h.authorizeURL, h.tokenURL, h.issuers = cfg.FakeGoogle+"/authorize", cfg.FakeGoogle+"/token", []string{cfg.FakeGoogle}
	}
	// __Host-: a browser takes this name only from hop's own host over https,
	// so no other host of the site can plant one.
	if strings.HasPrefix(strings.ToLower(cfg.PublicBaseURL), "https://") {
		h.cookieName, h.secure = "__Host-hop_google", true
	}
	return h
}

func (h *Handler) on() bool { return h.cfg.ClientID != "" && h.cfg.ClientSecret != "" }

// Status answers GET /api/v1/auth/google: {"on":true} or {"on":false}.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"on": h.on()})
}

// Start answers GET /api/v1/auth/google/start. It ignores its headers, and its
// query but for pick=1, "sign in as someone else": Google then asks which
// account, where it would else answer at once with the one it knows.
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	if !h.on() {
		http.Error(w, Off, http.StatusNotFound)
		return
	}
	state, nonce, verifier := random(), random(), random()
	if !h.setCookie(w, cookie{Purpose: PurposeStart, State: state, Nonce: nonce, Verifier: verifier}) {
		return
	}
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {h.cfg.ClientID},
		"redirect_uri":          {h.redirectURI},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	if r.URL.Query().Get("pick") == "1" {
		q.Set("prompt", "select_account")
	}
	found(w, h.authorizeURL+"?"+q.Encode())
}

// Callback answers GET /api/v1/auth/google/callback, where Google sends the
// browser back. It lands only on /signin, with the hand-over or an error code
// after the "#".
func (h *Handler) Callback(w http.ResponseWriter, r *http.Request) {
	if !h.on() {
		http.Error(w, Off, http.StatusNotFound)
		return
	}
	c, ok := h.readCookie(r, PurposeStart)
	if !ok {
		h.fail(w, "again", "no cookie of a start")
		return
	}
	q := r.URL.Query()
	if !same(q.Get("state"), c.State) {
		h.fail(w, "again", "the state is not the cookie's")
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		h.fail(w, "again", "Google sent no code")
		return
	}
	addr := auth.ClientAddr(r)
	if !h.tokenTries.Take(addr) {
		h.fail(w, "again", "too many callbacks from one address")
		return
	}
	raw, why := h.exchange(r.Context(), q.Get("code"), c.Verifier)
	if why != nil {
		h.fail(w, "again", why...)
		return
	}
	id, err := h.readIDToken(raw, c.Nonce)
	if errors.Is(err, errUnverified) {
		h.fail(w, "unverified", err.Error())
		return
	}
	if err != nil {
		h.fail(w, "again", err.Error())
		return
	}
	handover := random()
	done := cookie{Purpose: PurposeDone, Email: id.email, Name: id.name, Handover: digest(handover)}
	done.Subject = id.sub
	if !h.setCookie(w, done) {
		return
	}
	h.tokenTries.Give(addr)
	found(w, "/signin#google="+handover)
}

// swapRequest is the body of POST /api/v1/auth/google/swap.
type swapRequest struct {
	Handover string `json:"handover"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// Swap answers POST /api/v1/auth/google/swap. It decides each call from the
// start: the hand-over and its cookie, the account of the Google account,
// the account of the email, or none.
func (h *Handler) Swap(w http.ResponseWriter, r *http.Request) {
	if !h.on() {
		http.Error(w, Off, http.StatusNotFound)
		return
	}
	var req swapRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxSwapBody)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	c, ok := h.readCookie(r, PurposeDone)
	key := digest(req.Handover)
	if !ok || !same(key, c.Handover) || h.spent.has(key) {
		http.Error(w, Ended, http.StatusGone)
		return
	}
	done := func(s *user.Session) { h.signIn(w, s, key, c.ExpiresAt.Time) }

	s, linked, err := h.accounts.SessionForGoogleSub(c.Subject)
	if err != nil {
		internal(w, err)
		return
	}
	if linked {
		done(s)
		return
	}

	u, err := h.accounts.AccountForEmail(c.Email)
	switch {
	case err == nil:
		if u.GoogleSub != "" || !user.HasPassword(u) {
			http.Error(w, CannotLink, http.StatusConflict)
			return
		}
		if req.Password == "" {
			writeJSON(w, http.StatusOK, struct {
				Step     string `json:"step"`
				Email    string `json:"email"`
				Username string `json:"username"`
			}{"password", c.Email, u.Username})
			return
		}
		s, err := h.accounts.LinkGoogle(u.Username, req.Password, auth.ClientAddr(r), c.Subject)
		switch {
		case errors.Is(err, auth.ErrWrongPassword):
			http.Error(w, "Invalid password", http.StatusUnauthorized)
		case errors.Is(err, auth.ErrTooManyPasswords):
			http.Error(w, auth.TooManyPasswords, http.StatusTooManyRequests)
		case errors.Is(err, user.ErrCannotLink):
			http.Error(w, CannotLink, http.StatusConflict)
		case err != nil:
			internal(w, err)
		default:
			done(s)
		}
	case errors.Is(err, repository.ErrNotFound):
		if strings.TrimSpace(req.Username) == "" {
			suggestion, err := h.accounts.SuggestUsername(c.Email)
			if err != nil {
				internal(w, err)
				return
			}
			writeJSON(w, http.StatusOK, struct {
				Step       string `json:"step"`
				Email      string `json:"email"`
				Suggestion string `json:"suggestion"`
			}{"username", c.Email, suggestion})
			return
		}
		s, err := h.accounts.CreateGoogleUser(c.Subject, c.Email, req.Username, c.Name)
		switch {
		case errors.Is(err, user.ErrUsernameShape), errors.Is(err, user.ErrUsernameReserved):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, user.ErrUsernameTaken):
			http.Error(w, "This username is already taken", http.StatusConflict)
		case errors.Is(err, user.ErrEmailTaken):
			http.Error(w, "This email is already registered", http.StatusConflict)
		case errors.Is(err, user.ErrGoogleAccountExists):
			http.Error(w, Ended, http.StatusGone)
		case err != nil:
			internal(w, err)
		default:
			slog.Info("account made with Google", "username", s.Username, "user_id", s.ID)
			done(s)
		}
	default:
		internal(w, err)
	}
}

// signIn spends the hand-over, clears the cookie and answers the session.
// Two swaps of one hand-over at once: only the first gets it.
func (h *Handler) signIn(w http.ResponseWriter, s *user.Session, key string, until time.Time) {
	if !h.spent.take(key, until) {
		http.Error(w, Ended, http.StatusGone)
		return
	}
	h.clearCookie(w)
	slog.Info("google sign in", "username", s.Username, "user_id", s.ID)
	writeJSON(w, http.StatusOK, s)
}

// exchange swaps the code for the ID token at the token address. A failure
// answers fixed words for the log, with at most the address's status and its
// error word.
func (h *Handler) exchange(ctx context.Context, code, verifier string) (string, []any) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {h.redirectURI},
		"client_id":     {h.cfg.ClientID},
		"client_secret": {h.cfg.ClientSecret},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", []any{"the token request could not be made"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		return "", []any{"the token address did not answer"} // err names the address only, but is left out all the same
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenAnswer))
	if err != nil {
		return "", []any{"the token address's answer could not be read"}
	}
	var answer struct {
		IDToken any    `json:"id_token"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	if resp.StatusCode != http.StatusOK {
		why := []any{"the token address refused the code", "status", resp.StatusCode}
		if errorWord.MatchString(answer.Error) {
			why = append(why, "error", answer.Error)
		}
		return "", why
	}
	raw, _ := answer.IDToken.(string)
	if raw == "" {
		return "", []any{"the token address sent no ID token"}
	}
	return raw, nil
}

// errorWord is an OAuth error word, such as invalid_grant: only such a word
// from the token address goes into the log.
var errorWord = regexp.MustCompile(`^[a-z_]{1,64}$`)

// fail clears the cookie and lands on the sign in page with the error code,
// and logs why in fixed words.
func (h *Handler) fail(w http.ResponseWriter, code string, why ...any) {
	slog.Warn("google sign in did not finish", append([]any{"why"}, why...)...)
	h.clearCookie(w)
	found(w, "/signin#google_error="+code)
}

// found answers 302 to location, never kept by a cache.
func found(w http.ResponseWriter, location string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("google: writing an answer", "err", err)
	}
}

func internal(w http.ResponseWriter, err error) {
	slog.Error("google sign in failed", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// random is 32 bytes of crypto/rand in base64url with no padding: 43
// characters.
func random() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails since Go 1.24
	return base64.RawURLEncoding.EncodeToString(b)
}

// digest is the SHA-256 of s in hex: what the cookie keeps of the hand-over.
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// same compares two secrets in constant time.
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// spent are the hand-overs that gave a session, each kept until its cookie
// ends; after that its cookie is refused anyway.
// ponytail: one process, in memory, so a restart forgets them and a second
// server container would keep its own; the cookie's 10 minutes bound both.
type spent struct {
	mu    sync.Mutex
	until map[string]time.Time
}

func (s *spent) has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.until[key]
	return ok
}

// take marks key spent until the time given, and reports false when it was
// spent already. It forgets the keys whose time has passed.
func (s *spent) take(key string, until time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, t := range s.until {
		if now.After(t) {
			delete(s.until, k)
		}
	}
	if _, ok := s.until[key]; ok {
		return false
	}
	s.until[key] = until
	return true
}
