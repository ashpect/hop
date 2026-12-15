package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// HopStatusArgs is the input schema for the hop_status tool.
type HopStatusArgs struct {
	HopID string `json:"hop_id" jsonschema:"the hop id returned by a previous hop call (a UUID)"`
}

// hopStatusHandler lets a sender fetch the outcome of one of their own hops —
// the polling half of the async arc (a hop that outran the bounded wait), and
// a general "what happened to that hop" lookup. Authorization: the hop must
// have been sent by the authenticated caller; anything else reads as
// not-found so hop ids can't be probed.
func (s *Server) hopStatusHandler(ctx context.Context, req *mcpsdk.CallToolRequest, in HopStatusArgs) (*mcpsdk.CallToolResult, any, error) {
	senderID, _, err := s.resolveSender(req)
	if err != nil {
		return authError(err), nil, nil
	}

	hopID := strings.TrimSpace(in.HopID)
	if hopID == "" {
		return toolError("hop_id is empty"), nil, nil
	}
	h, err := s.deps.Hops.GetByID(hopID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return toolError("no such hop (or it isn't yours)"), nil, nil
		}
		return toolError(logFault("hop_status: hop lookup", err, "hop_id", hopID)), nil, nil
	}
	if h.FromUserID != senderID {
		return toolError("no such hop (or it isn't yours)"), nil, nil
	}

	// The person the request went to, by username, as the hop's reply named
	// them. A request whose name matched nobody keeps the name the parser read.
	name := h.ToHandle
	if h.ToUserID != nil {
		u, err := s.deps.Users.GetUserByID(*h.ToUserID)
		if err != nil {
			return toolError(logFault("hop_status: user lookup", err, "hop_id", hopID)), nil, nil
		}
		name = u.Username
	}
	return textResult(hopStatusText(h, name)), nil, nil
}

// hopStatusText is what the SENDER is told about their own hop, naming the
// person it went to as name. It is a pure function of the row so every state
// it can be asked about is testable. A waiting or refused hop starts with the
// notes' sentences (03-grants.md "What the person asking sees"), and a rule's
// deny reads exactly like the owner's reject: the basis is never shown. A
// waiting hop whose ask the owner approved says so instead, and asks for the
// request again.
func hopStatusText(h *db.Hop, name string) string {
	scope := ""
	if h.ResourceType != nil && h.Action != nil {
		scope = " " + *h.ResourceType + "/" + *h.Action
	}

	switch h.Status {
	case db.HopStatusResponded:
		return fmt.Sprintf("DONE — %s's agent handled your%s request.\n\n%s",
			name, scope, deref(h.ResponseText))
	case db.HopStatusDeclined:
		return fmt.Sprintf("DECLINED — %s's agent declined the request.\n\n%s",
			name, deref(h.ResponseText))
	case db.HopStatusDispatched:
		return fmt.Sprintf("IN FLIGHT — hop %s was delivered to %s's agent and has no answer yet. "+
			"Ask again in a bit; it fails automatically if no answer arrives.", h.ID, name)
	case db.HopStatusQueued:
		return fmt.Sprintf("QUEUED — hop %s is waiting for %s's daemon to poll in (pull transport). "+
			"It runs the moment the daemon connects; it fails automatically if nothing picks it up.", h.ID, name)
	case db.HopStatusPendingApproval:
		if deref(h.DecisionBasis) == "owner-approve" {
			return fmt.Sprintf("Access request approved. %s approved the%s access request. "+
				"Resend the hop: this one was not sent.", name, scope)
		}
		return fmt.Sprintf("Access request not approved yet. %s hasn't approved the%s access request. "+
			"Resend the hop once they approve it.", name, scope)
	case db.HopStatusDenied:
		// A rule's deny, the owner's reject, a remove, a stranger: the stored
		// sentence alone. Only the injection screen keeps its DENIED prefix.
		if deref(h.DecisionBasis) != "baseline-injection" {
			return deref(h.StatusReason)
		}
		return "DENIED — " + deref(h.StatusReason)
	case db.HopStatusFailed, db.HopStatusInvalid:
		return fmt.Sprintf("%s — %s", strings.ToUpper(string(h.Status)), deref(h.StatusReason))
	default: // received (shouldn't persist), future states
		return fmt.Sprintf("hop %s is in state %q.", h.ID, h.Status)
	}
}
