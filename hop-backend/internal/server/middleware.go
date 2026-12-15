// internal/server/middleware.go
package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/mcp"
)

// For only allowing specific HTTP methods
func MethodHandler(allowedMethods []string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for _, method := range allowedMethods {
			if r.Method == method {
				handler(w, r)
				return
			}
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// AuthHandler requires a valid Bearer JWT and injects the authenticated
// Identity into the request context for downstream handlers. Wrap protected
// web endpoints with it; do NOT wrap /mcp (that surface authenticates via a
// per-user API key) or the public bootstrap routes (health, register, login).
//
// Layer it inside CORS so preflight OPTIONS (handled by CORSHandler) never
// needs a token: CORSHandler(AuthHandler(MethodHandler(...))).
func AuthHandler(secret string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(authz, "Bearer ")
		if !ok || strings.TrimSpace(token) == "" {
			http.Error(w, "missing or malformed Authorization: Bearer <token>", http.StatusUnauthorized)
			return
		}
		identity, err := auth.ParseToken(strings.TrimSpace(token), secret)
		if err != nil {
			http.Error(w, "invalid or expired token", http.StatusUnauthorized)
			return
		}
		r = r.WithContext(auth.ContextWithIdentity(r.Context(), identity))
		handler(w, r)
	}
}

// mcpAuthChallenge is the gate in front of /mcp. It checks the caller's
// credential on every request, with the check the tools use
// (mcp.Server.Authenticate). No credential, or one that is wrong, revoked or
// expired, gets a 401 with a WWW-Authenticate header pointing at the OAuth
// protected-resource metadata (RFC 9728). That challenge is how a
// no-custom-header MCP client (claude.ai connectors, ChatGPT) finds the
// authorization server, and how it learns that its access token is no good and
// must be refreshed. A lookup that fails on our side is a 500, so a database
// error never tells a client to give up a good token.
func mcpAuthChallenge(publicBaseURL string, authenticate func(http.Header) (id, username string, err error), next http.Handler) http.Handler {
	metadataURL := strings.TrimRight(publicBaseURL, "/") + "/.well-known/oauth-protected-resource"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, err := authenticate(r.Header)
		var bad mcp.Unauthenticated
		switch {
		case errors.As(err, &bad):
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+metadataURL+`"`)
			http.Error(w, bad.Error(), http.StatusUnauthorized)
		case err != nil:
			slog.Error("mcp credential check", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// CORSHandler adds CORS headers to allow cross-origin requests
func CORSHandler(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Set CORS headers
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		// Handle preflight requests
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		handler(w, r)
	}
}
