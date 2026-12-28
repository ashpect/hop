package mcp

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/oauth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
)

// senderHeader is the bare username a local test may send in place of a
// credential, only with DEV_TRUST_HEADER=true.
const senderHeader = "X-Hop-Sender"

// Unauthenticated is the error for a caller with no usable credential: none
// sent, or one that is wrong, revoked or expired. /mcp answers it with HTTP
// 401. Any other error from Authenticate is a lookup that failed on our side.
type Unauthenticated string

func (e Unauthenticated) Error() string { return string(e) }

// notFoundOr sorts a failed lookup: a missing row means the credential is no
// good, anything else is the server's own failure.
func notFoundOr(err error, msg string) error {
	if errors.Is(err, repository.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return Unauthenticated(msg)
	}
	return fmt.Errorf("mcp.Server.Authenticate: %w", err)
}

// Authenticate reads who is calling /mcp from the request's HTTP headers and
// returns their id and username. The gate in front of /mcp runs it on every
// request, and every tool runs it again (Caller).
func (s *Server) Authenticate(hdr http.Header) (id, username string, err error) {
	c, err := s.caller(hdr)
	if err != nil {
		return "", "", err
	}
	return c.ID, c.Username, nil
}

// caller is Authenticate with the asker's agent: the label of the API key it
// used, or the name and id of the web agent whose OAuth token it is. A device
// credential (hopd_) is not taken here (docs/internals.md, 4.2): it is neither
// a key nor an OAuth token.
func (s *Server) caller(hdr http.Header) (requests.Caller, error) {
	// Primary: Authorization: Bearer <credential>. Two credential families:
	// a static hop_ API key, or an OAuth access token. The hop_ prefix tells
	// them apart without a lookup.
	if raw := strings.TrimSpace(hdr.Get("Authorization")); raw != "" {
		token := strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
		if token == "" || token == raw {
			return requests.Caller{}, Unauthenticated("Authorization header must be 'Bearer <credential>'")
		}
		if strings.HasPrefix(token, "hop_") {
			key, err := s.deps.APIKeys.GetActiveByKeyHash(apikey.HashKey(token))
			if err != nil {
				return requests.Caller{}, notFoundOr(err, "invalid or revoked API key")
			}
			user, err := s.deps.Users.GetUserByID(key.UserID)
			if err != nil {
				return requests.Caller{}, notFoundOr(err, "api key owner not found")
			}
			_ = s.deps.APIKeys.TouchLastUsed(key.ID) // best-effort liveness
			return requests.Caller{ID: user.ID, Username: user.Username, Agent: key.Label}, nil
		}
		if s.deps.OAuth != nil {
			if uid, clientID, issued, err := s.deps.OAuth.Verify(token); err == nil {
				user, uerr := s.deps.Users.GetUserByID(uid)
				if uerr != nil {
					return requests.Caller{}, notFoundOr(uerr, "token subject not found")
				}
				// The token alone is not enough: Disconnect works at once, and for good.
				id, name, aerr := s.deps.WebAgents.Open(uid, clientID, issued)
				if aerr != nil {
					return requests.Caller{}, notFoundOr(aerr, "this agent is not connected: authorize via OAuth again")
				}
				_ = s.deps.WebAgents.TouchLastUsed(id) // best-effort liveness
				return requests.Caller{ID: user.ID, Username: user.Username, Agent: oauth.AgentName(name), WebAgent: id}, nil
			}
		}
		return requests.Caller{}, Unauthenticated("invalid credential: present a hop API key (hop_...) or a valid OAuth access token")
	}

	// Dev fallback: bare X-Hop-Sender username (local testing only).
	if un := strings.TrimSpace(hdr.Get(senderHeader)); un != "" && s.deps.DevTrustHeader {
		uid, err := s.deps.Users.GetUserIDByUsername(un)
		if err != nil {
			return requests.Caller{}, notFoundOr(err, fmt.Sprintf("unknown sender %q", un))
		}
		return requests.Caller{ID: uid, Username: un}, nil
	}

	return requests.Caller{}, Unauthenticated("authentication required: connect with a hop API key or authorize via OAuth")
}
