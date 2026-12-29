// internal/server/middleware.go
package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	hopdevices "github.com/conscience-ai/netlayer/internal/app/devices"
	"github.com/conscience-ai/netlayer/internal/app/mcp"
	"github.com/conscience-ai/netlayer/internal/app/repository"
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

// publicWrites is how many calls one address has within auth.PasswordWindow on
// a public route that keeps a row for anyone: the number of Google sign in.
// ponytail: claude.ai and ChatGPT register everybody's agent from a few
// addresses of their own; raise it when that many people connect at once.
const publicWrites = 30

// limitAddress refuses an address its calls beyond publicWrites. Each route
// it wraps has a count of its own.
func limitAddress(handler http.HandlerFunc) http.HandlerFunc {
	calls := auth.NewAttempts(publicWrites, auth.PasswordWindow)
	return func(w http.ResponseWriter, r *http.Request) {
		key := auth.ClientAddr(r)
		// What another site's page makes a browser send counts apart, so it cannot
		// use up its visitor's calls. A web agent's sign in opens as a page of its own.
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" && (r.Method != http.MethodGet || r.Header.Get("Sec-Fetch-Dest") != "document") {
			key += " page"
		}
		if !calls.Take(key) {
			http.Error(w, auth.TooManyTries, http.StatusTooManyRequests)
			return
		}
		handler(w, r)
	}
}

// identify reads the caller of an owner route: a web session JWT, or a
// device credential (hopd_...) that acts as its owner with DeviceID set
// (docs/internals.md, 4.2). On failure it answers and returns nil.
func identify(w http.ResponseWriter, r *http.Request, secret string, devices repository.DeviceRepository) *auth.Identity {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token = strings.TrimSpace(token); !ok || token == "" {
		http.Error(w, "missing or malformed Authorization: Bearer <token>", http.StatusUnauthorized)
		return nil
	}
	if strings.HasPrefix(token, hopdevices.TokenPrefix) {
		if devices == nil {
			http.Error(w, "unknown or removed device", http.StatusUnauthorized)
			return nil
		}
		c, err := devices.Authenticate(hopdevices.HashToken(token))
		if errors.Is(err, repository.ErrNotFound) {
			http.Error(w, "unknown or removed device", http.StatusUnauthorized)
			return nil
		}
		if err != nil {
			slog.Error("device credential check", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return nil
		}
		return &auth.Identity{UserID: c.OwnerID, Username: c.Username, DeviceID: c.DeviceID}
	}
	identity, err := auth.ParseToken(token, secret)
	if err != nil {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return nil
	}
	return identity
}

// AuthHandler requires a web session or a device credential and puts the
// caller in the request's context. The acting identity always comes from
// the credential, never from the body or the query.
//
// Layer it inside CORS so preflight OPTIONS (handled by CORSHandler) never
// needs a token: CORSHandler(AuthHandler(MethodHandler(...))).
func AuthHandler(secret string, devices repository.DeviceRepository, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if id := identify(w, r, secret, devices); id != nil {
			handler(w, r.WithContext(auth.ContextWithIdentity(r.Context(), id)))
		}
	}
}

// AddDeviceHandler is AuthHandler for POST /api/v1/devices, the one route that
// takes the token of an approved device sign in too.
func AddDeviceHandler(secret string, devices repository.DeviceRepository, handler http.HandlerFunc) http.HandlerFunc {
	owner := AuthHandler(secret, devices, handler)
	return func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if id, err := auth.ParseAddDeviceToken(strings.TrimSpace(token), secret); err == nil {
			handler(w, r.WithContext(auth.ContextWithIdentity(r.Context(), id)))
			return
		}
		owner(w, r)
	}
}

// DeviceHandler is AuthHandler for /api/v1/client/*: only a device
// credential is taken (docs/internals.md, part 4).
func DeviceHandler(secret string, devices repository.DeviceRepository, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := identify(w, r, secret, devices)
		switch {
		case id == nil:
		case id.DeviceID == "":
			http.Error(w, "this route is for a device", http.StatusForbidden)
		default:
			handler(w, r.WithContext(auth.ContextWithIdentity(r.Context(), id)))
		}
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
