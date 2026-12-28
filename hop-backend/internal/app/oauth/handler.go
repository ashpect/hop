package oauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Handler serves the OAuth AS endpoints. Metadata/register/token are meant to
// be CORS-wrapped (browser clients fetch them cross-origin); authorize is a
// top-level browser navigation that goes on to the app's page /allow, or
// renders an error as HTML. The page's own calls and the web agents of Devices
// are in agents.go.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// ProtectedResourceMetadata serves RFC 9728 — points MCP clients at the AS.
func (h *Handler) ProtectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 h.service.Resource(),
		"authorization_servers":    []string{h.service.Issuer()},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{"hop"},
	})
}

// AuthServerMetadata serves RFC 8414 authorization-server metadata.
func (h *Handler) AuthServerMetadata(w http.ResponseWriter, r *http.Request) {
	iss := h.service.Issuer()
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                iss,
		"authorization_endpoint":                iss + "/oauth/authorize",
		"token_endpoint":                        iss + "/oauth/token",
		"registration_endpoint":                 iss + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{"hop"},
	})
}

// registerRequest is the RFC 7591 DCR body (public-client subset).
type registerRequest struct {
	RedirectURIs []string `json:"redirect_uris"`
	ClientName   string   `json:"client_name"`
}

// Register implements Dynamic Client Registration for public clients.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_client_metadata", "invalid JSON body")
		return
	}
	clientID, err := h.service.RegisterClient(req.RedirectURIs, req.ClientName)
	switch {
	case errors.Is(err, errNoRedirect), errors.Is(err, errBadRedirect), errors.Is(err, errLongRedirect), errors.Is(err, errAllTooLong):
		writeError(w, http.StatusBadRequest, "invalid_redirect_uri", err.Error())
		return
	case errors.Is(err, errLongName):
		writeError(w, http.StatusBadRequest, "invalid_client_metadata", err.Error())
		return
	case err != nil:
		slog.Error("oauth register", "err", err)
		writeError(w, http.StatusInternalServerError, "server_error", "internal error")
		return
	}
	slog.Info("oauth client registered", "client_id", clientID, "name", req.ClientName)
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  clientID,
		"redirect_uris":              req.RedirectURIs,
		"client_name":                req.ClientName,
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	})
}

// Authorize is the authorization endpoint: it validates the request, keeps
// it, and sends the browser on to the app's page /allow, where the person signs
// in and answers.
func (h *Handler) Authorize(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		renderError(w, http.StatusBadRequest, "malformed request.")
		return
	}
	get := func(k string) string { return strings.TrimSpace(r.Form.Get(k)) }

	clientID := get("client_id")
	redirectURI := get("redirect_uri")

	// Validate the client + redirect FIRST: if either is bad we must NOT
	// redirect (open-redirect risk) — render an error page instead.
	// A lookup that fails is hop's fault, not an unknown client.
	client, err := h.service.LookupClient(clientID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		slog.Error("oauth authorize: client lookup", "err", err)
		renderError(w, http.StatusInternalServerError, "Something went wrong on hop's side. Try again.")
		return
	}
	if err != nil || client == nil {
		renderError(w, http.StatusBadRequest, "unknown client_id — the app must register first.")
		return
	}
	if !ValidRedirect(client, redirectURI) {
		renderError(w, http.StatusBadRequest, "redirect_uri does not match a registered URI for this client.")
		return
	}
	// Checked again here: a client registered before the check, or for a host
	// since taken off OAUTH_REDIRECT_HOSTS, gets no sign-in either.
	if !h.service.allowedRedirect(redirectURI) {
		renderError(w, http.StatusBadRequest, "redirect_uri is not an address hop sends sign-ins to.")
		return
	}

	// From here, parameter errors can be safely redirected back to the client.
	redirectErr := func(code, desc string) {
		http.Redirect(w, r, back(redirectURI, get("state"), "error", code, "error_description", desc), http.StatusFound)
	}

	if get("response_type") != "code" {
		redirectErr("unsupported_response_type", "only response_type=code is supported")
		return
	}
	if get("code_challenge") == "" || get("code_challenge_method") != "S256" {
		redirectErr("invalid_request", "PKCE with code_challenge_method=S256 is required")
		return
	}
	// The request's row keeps these, so text longer than its column is refused
	// here, not by the database.
	for _, f := range []struct {
		name string
		max  int
	}{{"code_challenge", 255}, {"scope", 255}, {"resource", 2048}, {"state", 16000}} {
		if utf8.RuneCountInString(get(f.name)) > f.max {
			redirectErr("invalid_request", fmt.Sprintf("%s must be at most %d characters", f.name, f.max))
			return
		}
	}

	page, err := h.service.StartRequest(&repository.OAuthRequest{ClientID: clientID, RedirectURI: redirectURI,
		CodeChallenge: get("code_challenge"), Scope: get("scope"), Resource: get("resource"), State: get("state")})
	if err != nil {
		slog.Error("oauth authorize", "err", err)
		redirectErr("server_error", "could not start the sign in")
		return
	}
	http.Redirect(w, r, page, http.StatusFound)
}

// Token is the token endpoint (application/x-www-form-urlencoded).
func (h *Handler) Token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "malformed form body")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }

	var res *tokenResult
	var err error
	switch f("grant_type") {
	case "authorization_code":
		res, err = h.service.ExchangeCode(f("client_id"), f("code"), f("redirect_uri"), f("code_verifier"))
	case "refresh_token":
		res, err = h.service.ExchangeRefresh(f("client_id"), f("refresh_token"))
	default:
		writeError(w, http.StatusBadRequest, "unsupported_grant_type", "only authorization_code and refresh_token are supported")
		return
	}
	if err != nil {
		switch {
		case errors.Is(err, errInvalidClient):
			writeError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		case errors.Is(err, errInvalidGrant):
			writeError(w, http.StatusBadRequest, "invalid_grant", "the grant is invalid, expired, or already used")
		default:
			slog.Error("oauth token", "err", err)
			writeError(w, http.StatusInternalServerError, "server_error", "internal error")
		}
		return
	}
	// OAuth requires token responses be non-cacheable.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  res.AccessToken,
		"token_type":    "Bearer",
		"expires_in":    res.ExpiresIn,
		"refresh_token": res.RefreshToken,
		"scope":         res.Scope,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError emits an OAuth-style error object (RFC 6749 §5.2).
func writeError(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}
