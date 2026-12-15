// Package callback implements the async-reply endpoint for agent receivers
// (docs/contract.md): POST /api/v1/hops/{id}/response, authenticated by
// the per-hop capability token minted at dispatch. The receiving agent (or
// anything acting for it) posts the answer here; the hop moves
// dispatched → responded/declined/failed and the sender's bounded long-poll
// (or a later hop_status call) picks it up.
//
// NOT JWT-gated: the caller is a third-party agent, not a hop user. The
// Bearer token is the whole credential — single-use, hop-scoped, TTL'd, and
// stored only as a SHA-256 hash on the hops row.
package callback

import (
	"errors"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Sentinel errors; the handler maps them onto HTTP statuses.
var (
	ErrNotFound  = errors.New("no such hop")                                             // 404
	ErrBadToken  = errors.New("invalid or expired callback token")                       // 401
	ErrDone      = errors.New("this hop already has its answer (callbacks are one-use)") // 409
	ErrBadStatus = errors.New(`status must be "ok", "declined", or "error"`)             // 400
)

type Service struct {
	hops repository.HopRepository
}

func NewService(hops repository.HopRepository) *Service {
	return &Service{hops: hops}
}

// Complete records an async receiver's answer. The claim is a single atomic
// UPDATE (token hash + expiry + status='dispatched' all checked in SQL), so a
// replay or a race with the babysitter can't double-apply; when the claim
// misses we diagnose which precondition failed for an honest error code.
func (s *Service) Complete(hopID, token, status, responseText string) (db.HopStatus, error) {
	var final db.HopStatus
	switch status {
	case "ok":
		final = db.HopStatusResponded
	case "declined":
		final = db.HopStatusDeclined
	case "error":
		final = db.HopStatusFailed
	default:
		return "", ErrBadStatus
	}

	if final == db.HopStatusFailed && strings.TrimSpace(responseText) == "" {
		responseText = db.NoErrorDetail
	}
	responseText = db.FitText(responseText)
	// ok/declined carry the text as the response; error carries it as the
	// failure reason (mirrors how synchronous dispatch records the same three
	// outcomes).
	var respText, reason *string
	if final == db.HopStatusFailed {
		reason = &responseText
	} else {
		respText = &responseText
	}

	claimed, err := s.hops.CompleteCallback(hopID, apikey.HashKey(token), final, respText, reason)
	if err != nil {
		return "", err
	}
	if claimed {
		return final, nil
	}

	// Claim missed — say why without leaking whether a token was "close".
	hop, err := s.hops.GetByID(hopID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	if hop.Status != db.HopStatusDispatched {
		return "", ErrDone
	}
	return "", ErrBadToken
}
