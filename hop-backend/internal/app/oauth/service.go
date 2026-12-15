// Package oauth is hop's first-party OAuth 2.1 authorization server + resource
// server for /mcp. It exists for one reason: the hosted-UI MCP clients
// (claude.ai connectors, ChatGPT) accept NO custom headers, so they can't send
// a static `hop_` key — OAuth is their only path in. hop is both the AS
// (issues tokens against its own user accounts) and the RS (validates them at
// /mcp), so tokens are symmetric HS256 JWTs and no JWKS is needed.
//
// Flow (authorization-code + PKCE, public clients, RFC 6749/7591/8414/9728):
// client discovers metadata -> dynamically registers -> browser authorize
// (login + consent) -> code -> token endpoint (PKCE) -> access + refresh.
// docs/contract.md has the full contract.
package oauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Authenticator verifies a hop user's password at the consent step, from the
// client address addr. Satisfied by user.UserService — injected so the oauth
// package doesn't depend on the user service's concrete type.
type Authenticator interface {
	VerifyPassword(username, password, addr string) (userID, username2 string, err error)
}

// Errors surfaced to the token endpoint (mapped to OAuth error codes).
var (
	errInvalidGrant  = errors.New("invalid_grant")
	errInvalidClient = errors.New("invalid_client")
)

// Registration errors: the handler answers them 400 with their text. Any other
// error of RegisterClient is a server fault.
var (
	errNoRedirect   = errors.New("redirect_uris is required")
	errBadRedirect  = errors.New("each redirect_uri must be http or https on localhost, 127.0.0.1 or [::1], or https on a host this hop server allows")
	errLongRedirect = errors.New("each redirect_uri must be at most 2048 characters")
	errAllTooLong   = errors.New("redirect_uris are too long to store")
	errLongName     = errors.New("client_name must be at most 255 characters")
)

// Service is the authorization server.
type Service struct {
	repo     repository.OAuthRepository
	auth     Authenticator
	issuer   string // = PUBLIC_BASE_URL
	resource string // = PUBLIC_BASE_URL + "/mcp" (the token audience)
	signKey  string
	// redirectHosts are the hosted clients' hosts (OAUTH_REDIRECT_HOSTS) a
	// sign-in may go back to over https.
	redirectHosts []string
}

func NewService(repo repository.OAuthRepository, auth Authenticator, publicBaseURL, signingKey string, redirectHosts []string) *Service {
	base := strings.TrimRight(publicBaseURL, "/")
	return &Service{
		repo:          repo,
		auth:          auth,
		issuer:        base,
		resource:      base + "/mcp",
		signKey:       signingKey,
		redirectHosts: redirectHosts,
	}
}

func (s *Service) Issuer() string   { return s.issuer }
func (s *Service) Resource() string { return s.resource }

// RegisterClient implements Dynamic Client Registration (RFC 7591) for public
// clients: no secret, and every redirect URI one hop may send a sign-in to
// (allowedRedirect). Anyone can register, so the redirect is what keeps a
// stranger's client from receiving someone else's code.
func (s *Service) RegisterClient(redirectURIs []string, clientName string) (clientID string, err error) {
	if len(redirectURIs) == 0 {
		return "", errNoRedirect
	}
	for _, u := range redirectURIs {
		if !s.allowedRedirect(strings.TrimSpace(u)) {
			return "", errBadRedirect
		}
		if utf8.RuneCountInString(u) > 2048 { // the width of oauth_codes.redirect_uri
			return "", errLongRedirect
		}
	}
	clientName = strings.TrimSpace(clientName)
	if utf8.RuneCountInString(clientName) > 255 { // the column's width
		return "", errLongName
	}
	clientID = uuid.New().String()
	blob, err := json.Marshal(redirectURIs)
	if err != nil {
		return "", fmt.Errorf("oauth.Service.RegisterClient: %w", err)
	}
	if len(blob) > 65535 { // TEXT's bytes; JSON stores each "&", "<" or ">" in six
		return "", errAllTooLong
	}
	if err := s.repo.CreateClient(clientID, string(blob), clientName); err != nil {
		return "", fmt.Errorf("oauth.Service.RegisterClient: %w", err)
	}
	return clientID, nil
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

// destination says in words where Approve sends the person, for the consent
// page: the redirect's host, or "an app on this computer". redirectURI has
// passed allowedRedirect, so it parses.
func destination(redirectURI string) string {
	u, _ := url.Parse(redirectURI)
	if host := strings.ToLower(u.Hostname()); !isLoopback(host) {
		return host
	}
	return "an app on this computer"
}

// LookupClient returns a registered client or repository.ErrNotFound.
func (s *Service) LookupClient(clientID string) (*repository.OAuthClient, error) {
	return s.repo.GetClient(clientID)
}

// ValidRedirect reports whether redirectURI exactly matches one the client
// registered (exact string match — the anti-open-redirect guard).
func ValidRedirect(client *repository.OAuthClient, redirectURI string) bool {
	for _, u := range client.RedirectURIs {
		if u == redirectURI {
			return true
		}
	}
	return false
}

// VerifyUser checks the consent-form credentials, sent from the client
// address addr.
func (s *Service) VerifyUser(username, password, addr string) (userID string, err error) {
	uid, _, err := s.auth.VerifyPassword(username, password, addr)
	return uid, err
}

// IssueCode mints and stores (hashed) an authorization code bound to the
// request, returning the plaintext code for the redirect.
func (s *Service) IssueCode(clientID, userID, redirectURI, codeChallenge, scope, resource string) (string, error) {
	code, err := newOpaque()
	if err != nil {
		return "", err
	}
	if err := s.repo.CreateCode(hashToken(code), clientID, userID, redirectURI, codeChallenge, scope, resource, codeTTL); err != nil {
		return "", err
	}
	return code, nil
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
// access token (+ rotating refresh token).
func (s *Service) ExchangeCode(clientID, code, redirectURI, codeVerifier string) (*tokenResult, error) {
	if clientID == "" || code == "" || codeVerifier == "" {
		return nil, errInvalidGrant
	}
	row, claimed, err := s.repo.ConsumeCode(hashToken(code))
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, errInvalidGrant // unknown, replayed, or expired
	}
	if row.ClientID != clientID || row.RedirectURI != redirectURI {
		return nil, errInvalidGrant
	}
	if !verifyPKCE(codeVerifier, row.CodeChallenge) {
		return nil, errInvalidGrant
	}
	return s.mintPair(row.UserID, clientID, row.Scope, row.Resource)
}

// ExchangeRefresh implements the refresh_token grant with rotation.
func (s *Service) ExchangeRefresh(clientID, refreshToken string) (*tokenResult, error) {
	if clientID == "" || refreshToken == "" {
		return nil, errInvalidGrant
	}
	row, ok, err := s.repo.UseRefresh(hashToken(refreshToken))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errInvalidGrant
	}
	if row.ClientID != clientID {
		return nil, errInvalidClient
	}
	return s.mintPair(row.UserID, clientID, row.Scope, row.Resource)
}

// mintPair issues an access token (audience = the MCP resource, regardless of
// the client's requested resource so it always validates at /mcp) plus a fresh
// rotating refresh token.
func (s *Service) mintPair(userID, clientID, scope, resource string) (*tokenResult, error) {
	access, expiresIn, err := mintAccessToken(s.signKey, s.issuer, s.resource, userID, clientID, scope)
	if err != nil {
		return nil, err
	}
	refresh, err := newOpaque()
	if err != nil {
		return nil, err
	}
	if err := s.repo.CreateRefresh(hashToken(refresh), clientID, userID, scope, resource, refreshTTL); err != nil {
		return nil, err
	}
	return &tokenResult{AccessToken: access, ExpiresIn: expiresIn, RefreshToken: refresh, Scope: scope}, nil
}
