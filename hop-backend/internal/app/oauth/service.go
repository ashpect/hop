// Package oauth is hop's first-party OAuth 2.1 authorization server + resource
// server for /mcp. It exists for one reason: the hosted-UI MCP clients
// (claude.ai connectors, ChatGPT) accept NO custom headers, so they can't send
// a static `hop_` key — OAuth is their only path in. hop is both the AS
// (issues tokens against its own user accounts) and the RS (validates them at
// /mcp), so tokens are symmetric HS256 JWTs and no JWKS is needed.
//
// Flow (authorization-code + PKCE, public clients, RFC 6749/7591/8414/9728):
// client discovers metadata -> dynamically registers -> browser authorize
// -> the app's page /allow (sign in + Allow) -> code -> token endpoint (PKCE)
// -> access + refresh. The client is then a web agent of the person: it only
// asks, and Disconnect in Devices ends it at once (agents.go).
// docs/contract.md has the full contract.
package oauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Errors surfaced to the token endpoint (mapped to OAuth error codes).
var (
	errInvalidGrant  = errors.New("invalid_grant")
	errInvalidClient = errors.New("invalid_client")
)

// errEnded is a sign in that was answered already, or not within requestTTL.
var errEnded = errors.New("this sign in has ended: go back to your agent and connect again")

// Registration errors: the handler answers them 400 with their text. Any other
// error of RegisterClient is a server fault.
var (
	errNoRedirect   = errors.New("redirect_uris is required")
	errBadRedirect  = errors.New("one redirect_uri at least must be http or https on localhost, 127.0.0.1 or [::1], or https on a host this hop server allows")
	errLongRedirect = errors.New("each redirect_uri must be at most 2048 characters")
	errAllTooLong   = errors.New("redirect_uris are too long to store")
	errLongName     = errors.New("client_name must be at most 255 characters")
)

// Service is the authorization server.
type Service struct {
	repo     repository.OAuthRepository
	agents   repository.WebAgentRepository
	issuer   string // = PUBLIC_BASE_URL
	resource string // = PUBLIC_BASE_URL + "/mcp" (the token audience)
	signKey  string
	appBase  string // = APP_BASE_URL, where the page /allow is
	// redirectHosts are the hosted clients' hosts (OAUTH_REDIRECT_HOSTS) a
	// sign-in may go back to over https.
	redirectHosts []string
}

func NewService(repo repository.OAuthRepository, agents repository.WebAgentRepository, publicBaseURL, appBaseURL, signingKey string, redirectHosts []string) *Service {
	base := strings.TrimRight(publicBaseURL, "/")
	return &Service{
		repo:          repo,
		agents:        agents,
		issuer:        base,
		resource:      base + "/mcp",
		signKey:       signingKey,
		appBase:       strings.TrimRight(appBaseURL, "/"),
		redirectHosts: redirectHosts,
	}
}

func (s *Service) Issuer() string   { return s.issuer }
func (s *Service) Resource() string { return s.resource }

// RegisterClient implements Dynamic Client Registration (RFC 7591) for public
// clients: no secret, and only the redirect URIs hop may send a sign-in to
// (allowedRedirect). Anyone can register, so the redirect is what keeps a
// stranger's client from receiving someone else's code. An app such as VS Code
// or Cursor names its own site next to this computer: kept is what the client
// has now, and the rest is left out.
func (s *Service) RegisterClient(redirectURIs []string, clientName string) (clientID string, kept []string, err error) {
	if len(redirectURIs) == 0 {
		return "", nil, errNoRedirect
	}
	for _, u := range redirectURIs {
		if !s.allowedRedirect(strings.TrimSpace(u)) {
			continue
		}
		if utf8.RuneCountInString(u) > 2048 { // the width of oauth_codes.redirect_uri
			return "", nil, errLongRedirect
		}
		kept = append(kept, u)
	}
	if kept == nil {
		return "", nil, errBadRedirect
	}
	clientName = strings.TrimSpace(clientName)
	if utf8.RuneCountInString(clientName) > 255 { // the column's width
		return "", nil, errLongName
	}
	clientID = uuid.New().String()
	blob, err := json.Marshal(kept)
	if err != nil {
		return "", nil, fmt.Errorf("oauth.Service.RegisterClient: %w", err)
	}
	if len(blob) > 65535 { // TEXT's bytes; JSON stores each "&", "<" or ">" in six
		return "", nil, errAllTooLong
	}
	if err := s.repo.CreateClient(clientID, string(blob), clientName); err != nil {
		return "", nil, fmt.Errorf("oauth.Service.RegisterClient: %w", err)
	}
	return clientID, kept, nil
}

// allowedRedirect reports whether hop may send a sign-in to raw: http or https
// on this computer (a CLI client such as Claude Code listens there), or https
// on one of redirectHosts. The host must be plain ASCII: Go lowercases "İ" to
// "i", but a browser sends "mİstral.ai" to another domain than "mistral.ai".
func (s *Service) allowedRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return false
	}
	if strings.ContainsFunc(u.Hostname(), func(r rune) bool { return r >= utf8.RuneSelf }) {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "http":
		return isLoopback(host)
	case "https":
		return isLoopback(host) || slices.Contains(s.redirectHosts, host)
	}
	return false
}

// isLoopback reports whether host names this computer.
func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// place is where a redirect goes back to, for the Allow page and Devices: its
// host, or local for an app on this computer. redirectURI has passed
// allowedRedirect, so it parses.
func place(redirectURI string) (host string, local bool) {
	u, _ := url.Parse(redirectURI)
	if host = strings.ToLower(u.Hostname()); isLoopback(host) {
		return "", true
	}
	return host, false
}

// LookupClient returns a registered client or repository.ErrNotFound.
func (s *Service) LookupClient(clientID string) (*repository.OAuthClient, error) {
	return s.repo.GetClient(clientID)
}

// loopback splits an http redirect to this computer into what is before its
// port and what is after it.
var loopback = regexp.MustCompile(`^(http://(?:127\.0\.0\.1|\[::1\]|localhost))(?::[0-9]+)?((?:[/?].*)?)$`)

// ValidRedirect reports whether redirectURI is one the client registered:
// the exact string (the anti-open-redirect guard), but for the port of an
// http address on this computer. An app there listens on the port it gets, a
// new one each time (RFC 8252, 7.3).
func ValidRedirect(client *repository.OAuthClient, redirectURI string) bool {
	asked := loopback.FindStringSubmatch(redirectURI)
	for _, u := range client.RedirectURIs {
		if u == redirectURI {
			return true
		}
		if own := loopback.FindStringSubmatch(u); asked != nil && own != nil && own[1] == asked[1] && own[2] == asked[2] {
			return true
		}
	}
	return false
}

// StartRequest keeps a checked sign in for its person, and returns the
// address of the page where they answer it.
func (s *Service) StartRequest(q *repository.OAuthRequest) (page string, err error) {
	id, err := newOpaque()
	if err != nil {
		return "", err
	}
	if err := s.repo.CreateRequest(hashToken(id), q, requestTTL); err != nil {
		return "", fmt.Errorf("oauth.Service.StartRequest: %w", err)
	}
	return s.appBase + "/allow?request=" + id, nil
}

// Request is a sign in that waits: errEnded once it no longer does,
// repository.ErrNotFound for an unknown id.
func (s *Service) Request(id string) (*repository.OAuthRequest, error) {
	q, err := s.repo.GetRequest(hashToken(id))
	if err == nil && !q.Live {
		err = errEnded
	}
	return q, err
}

// Answer is the person's Allow or Deny, once: it returns where their browser
// goes back to, with a code or with access_denied. Its errors are Request's.
func (s *Service) Answer(id, userID string, allow bool) (redirect string, err error) {
	code, codeHash := "", ""
	if allow {
		if code, err = newOpaque(); err != nil {
			return "", err
		}
		codeHash = hashToken(code)
	}
	q, err := s.repo.AnswerRequest(hashToken(id), codeHash, userID, codeTTL)
	if err != nil {
		return "", err
	}
	if !q.Live {
		return "", errEnded
	}
	if !allow {
		return back(q.RedirectURI, q.State, "error", "access_denied", "error_description", "the user denied the request"), nil
	}
	return back(q.RedirectURI, q.State, "code", code), nil
}

// back is a redirect with the names and values given in its query, and state
// when the client sent one.
func back(redirectURI, state string, pairs ...string) string {
	u, _ := url.Parse(redirectURI)
	q := u.Query()
	for i := 0; i < len(pairs); i += 2 {
		q.Set(pairs[i], pairs[i+1])
	}
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// tokenResult is the successful token-endpoint response.
type tokenResult struct {
	AccessToken  string
	ExpiresIn    int
	RefreshToken string
	Scope        string
}

// ExchangeCode implements the authorization_code grant with PKCE. It consumes
// the code single-use, verifies the client, redirect, and PKCE, then mints an
// access token (+ rotating refresh token). The client is a web agent of the
// person from then on.
func (s *Service) ExchangeCode(clientID, code, redirectURI, codeVerifier string) (*tokenResult, error) {
	if clientID == "" || code == "" || codeVerifier == "" {
		return nil, errInvalidGrant
	}
	refresh, err := newOpaque()
	if err != nil {
		return nil, err
	}
	row, ok, err := s.repo.ExchangeCode(hashToken(code), hashToken(refresh), refreshTTL, func(c *repository.OAuthCode) bool {
		return c.ClientID == clientID && c.RedirectURI == redirectURI && verifyPKCE(codeVerifier, c.CodeChallenge)
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errInvalidGrant // unknown, replayed, expired, or not this client's
	}
	return s.mint(row.UserID, clientID, row.Scope, refresh)
}

// ExchangeRefresh implements the refresh_token grant with rotation. The
// tokens of a disconnected agent are refused.
func (s *Service) ExchangeRefresh(clientID, refreshToken string) (*tokenResult, error) {
	if clientID == "" || refreshToken == "" {
		return nil, errInvalidGrant
	}
	next, err := newOpaque()
	if err != nil {
		return nil, err
	}
	row, ok, err := s.repo.RotateRefresh(hashToken(refreshToken), clientID, hashToken(next), refreshTTL)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errInvalidGrant
	}
	if row.ClientID != clientID {
		return nil, errInvalidClient
	}
	return s.mint(row.UserID, clientID, row.Scope, next)
}

// mint issues an access token (audience = the MCP resource, regardless of the
// client's requested resource so it always validates at /mcp) next to the
// stored refresh token.
func (s *Service) mint(userID, clientID, scope, refresh string) (*tokenResult, error) {
	access, expiresIn, err := mintAccessToken(s.signKey, s.issuer, s.resource, userID, clientID, scope)
	if err != nil {
		return nil, err
	}
	return &tokenResult{AccessToken: access, ExpiresIn: expiresIn, RefreshToken: refresh, Scope: scope}, nil
}
