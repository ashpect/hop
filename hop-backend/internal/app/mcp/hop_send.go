package mcp

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/ai"
	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// senderHeader is the HTTP header the sender's MCP client must set on every
// request to /mcp. The value is the sender's username; we resolve to a UUID
// via the users table.
//
// We chose a header (not an MCP-level field) because the MCP spec does not
// have a built-in "who is this client" concept and we want the wiring to be
// invisible to the LLM. Claude Code's MCP config supports per-server headers.
// Per-user API keys replace this bare-username trust at v1-deployment.
const senderHeader = "X-Hop-Sender"

// maxMessageBytes caps the sender's message before any LLM call — bounds
// parser cost and DB bloat (docs/daemon.md §6: 4 KB in, 64 KB out).
const maxMessageBytes = 4096

// hopsPerDay caps one sender's hop calls in any 24 hours: each call spends
// the server's model key.
// ponytail: calls that run at the same moment can pass it by their number,
// and one person can make many accounts; a global cap would cover both.
const hopsPerDay = 300

// tooManyRequests is the reply to a call over hopsPerDay.
const tooManyRequests = "You have sent too many requests in the last 24 hours. Try again later."

// maxHandleBytes is the hops.to_handle column, VARCHAR(255).
const maxHandleBytes = 255

// unreadable is what the sender hears, and the hop records, when the model
// cannot read the request (the requests fail while the model is down). The
// error itself, with the model's address and its provider's text, goes to
// the server log only.
const unreadable = "the request could not be read right now. Try again in a moment."

// serverFault is what a caller hears, and a hop records, when hop's own side
// fails, such as a database error. The error itself, which can hold the
// database's address, goes to the server log only (logFault).
const serverFault = "something went wrong on hop's side. Try again in a moment."

// HopSendArgs is the input schema for the hop tool. Kept deliberately
// minimal: one free-form string. Everything else (recipient, resource
// type, action) is extracted by the parser from this message.
type HopSendArgs struct {
	Message string `json:"message" jsonschema:"the natural-language request to forward. Must imply the recipient (e.g. \"on aditya's calendar...\") and what should happen."`
}

// hopSendHandler walks the deterministic decision table (03-grants.md):
//
//	recipient resolves?  resource/action in catalog?  grant or owner?  → outcome
//	no                   —                            —                  invalid
//	yes, not a connection (and not the sender)                          denied, no receiver on the row
//	yes                  no                           —                  invalid
//	yes                  yes                          yes                allowed: the injection screen, then dispatch
//	yes                  yes                          no, rule allows    a grant until the rule ends, then as allowed
//	yes                  yes                          no, rule denies    denied, basis rule:<id>
//	yes                  yes                          no, no rule        pending_approval (+ access_requests row)
//
// Rules are looked at only with no live grant and RULES_ENABLED on.
//
// Recording invariant: every *authenticated* call (sender resolved) writes
// exactly one hops row — failures included — except a call over the daily
// cap, so refusals do not fill the window they are counted in. Pre-auth
// rejects (missing/unknown sender, empty or oversized message) can't be
// recorded: hops.from_user_id is a NOT NULL FK.
func (s *Server) hopSendHandler(ctx context.Context, req *mcpsdk.CallToolRequest, in HopSendArgs) (*mcpsdk.CallToolResult, any, error) {
	msg := strings.TrimSpace(in.Message)
	if msg == "" {
		return toolError("message is empty"), nil, nil
	}
	if len(msg) > maxMessageBytes {
		return toolError(fmt.Sprintf("message too large: %d bytes (max %d)", len(msg), maxMessageBytes)), nil, nil
	}

	slog.Debug("hop received", "message", msg)

	senderID, senderUsername, err := s.resolveSender(req)
	if err != nil {
		return authError(err), nil, nil
	}
	slog.Debug("sender resolved", "sender_id", senderID, "username", senderUsername)

	// The daily cap, before the first model call. A count that fails refuses.
	sent, err := s.deps.Hops.CountSentLastDay(senderID)
	if err != nil {
		slog.Error("counting the sender's hops", "sender_id", senderID, "err", err)
		return toolError("the request limit could not be checked. Try again later."), nil, nil
	}
	if sent >= hopsPerDay {
		slog.Info("hop refused: daily cap", "sender_id", senderID, "sent", sent)
		return refusal(tooManyRequests), nil, nil
	}

	// NOTE (v1 caveat): there is intentionally NO idempotency / duplicate
	// guard here. Reads are idempotent (safe to repeat); WRITES are not — a
	// client/transport retry of a write hop will double-apply the side effect.
	// Accepted for v1; the foolproof fix (idempotency key → daemon dedup) is
	// specified in docs/research/write-concurrency.md and scheduled for v2.
	hopID := uuid.New().String()
	slog.Debug("pipeline start", "hop_id", hopID)

	// Stage 1: who is being asked?
	handle, err := s.deps.Parser.ExtractRecipient(ctx, s.deps.Sampler, msg)
	if err != nil {
		if errors.Is(err, ai.ErrNoRecipient) {
			return s.finishInvalid(hopID, senderID, "", msg, nil,
				"the message names no recipient — say who you're hopping to (e.g. \"on aditya's calendar…\")"), nil, nil
		}
		slog.Error("parser (recipient)", "hop_id", hopID, "err", err)
		return s.finishFailed(hopID, senderID, "", msg, unreadable), nil, nil
	}

	slog.Debug("stage 1 extracted recipient", "handle", handle)

	if len(handle) > maxHandleBytes { // the row keeps the name cut to whole characters
		cut := maxHandleBytes
		for cut > 0 && !utf8.RuneStart(handle[cut]) {
			cut--
		}
		return s.finishInvalid(hopID, senderID, handle[:cut], msg, nil, "the recipient name is too long"), nil, nil
	}

	// Who the name means: a username, or one of the sender's connections
	// (13-requests-and-grants.md). Every reply from here names them by their
	// username, so the sender's agent sees who was matched.
	recipientID, recipient, several, err := s.resolveRecipient(senderID, senderUsername, handle)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return s.finishInvalid(hopID, senderID, handle, msg, nil,
				fmt.Sprintf("unknown recipient %q — not a username or one of your connections", handle)), nil, nil
		}
		return s.finishFailed(hopID, senderID, handle, msg, logFault("recipient lookup", err, "hop_id", hopID)), nil, nil
	}
	if len(several) > 0 {
		return s.finishInvalid(hopID, senderID, handle, msg, nil,
			fmt.Sprintf("recipient %q matches several of your connections: %s — say the username",
				handle, strings.Join(several, ", "))), nil, nil
	}

	slog.Debug("recipient resolved", "handle", handle, "recipient_id", recipientID)

	// Only a connection can ask, and a stranger is refused at once: before the
	// classification model call, so nothing of the owner's catalog is read and
	// nothing reaches the owner's log. Your own resources need no connection.
	if r := s.refuseStranger(hopID, senderID, recipientID, handle, msg); r != nil {
		return r, nil, nil
	}

	// Stage 2: what is being asked, in the receiver's own catalog?
	catalog, err := s.deps.Resources.GetCatalogForUser(recipientID)
	if err != nil {
		return s.finishFailed(hopID, senderID, handle, msg, logFault("loading catalog", err, "hop_id", hopID)), nil, nil
	}
	slog.Debug("catalog loaded", "types", len(catalog))
	cls, err := s.deps.Parser.Classify(ctx, s.deps.Sampler, msg, catalog)
	if err != nil {
		var nce *ai.NotInCatalogError
		if errors.As(err, &nce) {
			return s.finishInvalid(hopID, senderID, handle, msg, &recipientID, nce.Error()), nil, nil
		}
		slog.Error("parser (classify)", "hop_id", hopID, "err", err)
		return s.finishFailed(hopID, senderID, handle, msg, unreadable), nil, nil
	}

	slog.Debug("stage 2 classified", "resource_type", cls.Entry.Type, "action", cls.Verb.Name, "instruction", cls.Message)

	// Again after the model call, so a remove during it refuses the request
	// at once. A remove after this check is caught when the ask is filed: the
	// filing reads the connection row with a shared lock (repository Create).
	if r := s.refuseStranger(hopID, senderID, recipientID, handle, msg); r != nil {
		return r, nil, nil
	}

	res, err := s.deps.Resources.GetResourceByOwnerAndType(recipientID, cls.Entry.TypeID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Builtins are auto-provisioned, so this only fires for a
			// custom type the owner defined but never enabled.
			return s.finishInvalid(hopID, senderID, handle, msg, &recipientID,
				fmt.Sprintf("%s has no %q resource enabled", recipient, cls.Entry.Type)), nil, nil
		}
		return s.finishFailed(hopID, senderID, handle, msg, logFault("resource lookup", err, "hop_id", hopID)), nil, nil
	}

	// The deterministic check: owner short-circuit or a live grant. basis
	// records WHY, for the hops row.
	allowed, basis, err := s.deps.Grants.CheckAccessBasis(senderID, res.ID, cls.Verb.ID)
	if err != nil {
		return s.finishFailed(hopID, senderID, handle, msg, logFault("grant check", err, "hop_id", hopID)), nil, nil
	}
	slog.Debug("grant check", "resource_id", res.ID, "permission_id", cls.Verb.ID, "allowed", allowed, "basis", basis)

	// hops.message stores the sender's RAW message as the audit truth ("what
	// was actually asked"). The cleaned instruction (cls.Message) is kept in
	// hops.instruction and goes to dispatch. (When v2 adds idempotency, the key
	// is the hop_id, not this message — see docs/research/write-concurrency.md.)
	hop := &db.Hop{
		ID:           hopID,
		FromUserID:   senderID,
		ToUserID:     &recipientID,
		ToHandle:     handle,
		ResourceID:   &res.ID,
		ResourceType: &cls.Entry.Type,
		Action:       &cls.Verb.Name,
		Message:      msg,
	}

	// No live grant: the newest rule that covers this moment answers for the
	// owner (03-grants.md). A live grant, or the owner's own request, never
	// gets here, so no rule is looked at then.
	if !allowed && s.deps.RulesEnabled {
		rule, err := s.deps.Rules.Answer(recipientID, senderID, cls.Entry.Type, cls.Verb.Name)
		switch {
		case errors.Is(err, repository.ErrNotFound):
			// No rule covers it: the owner is prompted below.
		case err != nil:
			// The sender hears the sentence of any failure on hop's side, so
			// nothing they are told says that a rule was looked at.
			return s.finishFailed(hopID, senderID, handle, msg, logFault("rule check", err, "hop_id", hopID)), nil, nil
		case rule.Access == "deny":
			return s.finishDeniedByRule(hop, rule.ID), nil, nil
		default:
			// Allow: a grant that ends when the rule ends, made in SQL. The
			// insert cannot say whether it made one (a rule revoked a moment
			// before makes none), so the grant check runs again, and with no
			// grant the owner is prompted below, as when no rule answers. The
			// sender is told nothing about the rule either way.
			if err := s.deps.Rules.MakeGrant(senderID, res.ID, cls.Verb.ID, rule.ID); err != nil {
				slog.Error("rule grant", "hop_id", hopID, "rule_id", rule.ID, "err", err)
			}
			if allowed, _, err = s.deps.Grants.CheckAccessBasis(senderID, res.ID, cls.Verb.ID); err != nil {
				return s.finishFailed(hopID, senderID, handle, msg,
					logFault("grant check after a rule's grant", err, "hop_id", hopID, "rule_id", rule.ID)), nil, nil
			}
			if allowed {
				basis = fmt.Sprintf("rule:%d", rule.ID)
				slog.Info("hop allowed by a rule", "hop_id", hopID, "rule_id", rule.ID, "ends_at", rule.EndsAt)
			}
		}
	}

	if allowed {
		hop.DecisionBasis = &basis
		// The prompt-injection screen: the last check before a granted request
		// (one an allow rule let through too, or the owner's own) is sent. The
		// raw message and the parser's cleaned instruction are screened
		// separately, so a pattern can never match across the seam between them.
		reason := screenInjection(msg)
		if reason == "" {
			reason = screenInjection(cls.Message)
		}
		if reason != "" {
			denyBasis := "baseline-injection"
			hop.Status = db.HopStatusDenied
			hop.StatusReason = &reason
			hop.DecisionBasis = &denyBasis
			if _, err := s.deps.Hops.Create(hop); err != nil {
				slog.Error("recording denied hop", "hop_id", hopID, "err", err)
			}
			slog.Info("hop denied by the injection screen", "hop_id", hopID, "to", handle)
			return toolError("DENIED by " + recipient + " — " + reason), nil, nil
		}
		return s.dispatch(ctx, hop, senderUsername, recipient, cls), nil, nil
	}

	// No live grant → file (or reuse) the pending access request, for every
	// owner: the request is never sent, and after an approval the sender sends
	// again (03-grants.md). The hops row must exist first:
	// access_requests.hop_id is an FK.
	hop.Status = db.HopStatusPendingApproval
	reason := fmt.Sprintf("no live grant for %s/%s", cls.Entry.Type, cls.Verb.Name)
	hop.StatusReason = &reason
	if _, err := s.deps.Hops.Create(hop); err != nil {
		return toolError(logFault("recording hop", err, "hop_id", hopID)), nil, nil
	}

	requestID, reused, rerr := s.fileOrReuseRequest(senderID, res.ID, cls.Verb.ID, hopID)
	if errors.Is(rerr, repository.ErrNotFound) {
		// The connection was removed after the check above: no ask was filed.
		reason := db.NotConnected
		if uerr := s.deps.Hops.UpdateStatus(hopID, db.HopStatusDenied, &reason); uerr != nil {
			slog.Error("updating hop", "hop_id", hopID, "err", uerr)
		}
		slog.Info("hop refused: not a connection", "hop_id", hopID, "to", handle)
		return refusal(db.NotConnected), nil, nil
	}
	if rerr != nil {
		// No ask waits for this hop and none is linked to it, so it must not
		// stay waiting.
		reason := logFault("filing the ask", rerr, "hop_id", hopID)
		if uerr := s.deps.Hops.UpdateStatus(hopID, db.HopStatusFailed, &reason); uerr != nil {
			slog.Error("updating hop", "hop_id", hopID, "err", uerr)
		}
		return toolError(reason), nil, nil
	}

	// A repeat joins the waiting ask, as today. Linking it lets a later reject
	// or remove of that ask refuse it too, and an answer that came since
	// FindPending is given to it by the link. It brings no second notification.
	// ponytail: an approve that commits between the grant check above and
	// FindPending still files a fresh ask though a grant is now live, so the
	// owner is asked again; checking the grant again before the filing fixes it.
	if reused {
		if err := s.deps.Hops.LinkAsk(hopID, requestID); err != nil {
			slog.Error("linking hop to its ask", "hop_id", hopID, "err", err)
		}
		// When the link gave it an answer, the reply says what hop_status says.
		h, err := s.deps.Hops.GetByID(hopID)
		switch {
		case err != nil:
			slog.Error("reading the linked hop", "hop_id", hopID, "err", err)
		case h.Status == db.HopStatusDenied:
			return refusal(hopStatusText(h, recipient)), nil, nil
		case deref(h.DecisionBasis) == "owner-approve":
			return textResult(hopStatusText(h, recipient)), nil, nil
		}
	} else {
		// A parked poll of the owner's pull daemon hands the new ask out now.
		s.deps.DaemonSvc.Wake(recipientID)
	}
	return pendingResult(hop, recipient, requestID, reused), nil, nil
}

// askMu makes the look for a waiting ask and the filing of a new one a single
// step, so two first requests at once file one ask and bring one notification.
// ponytail: it holds within one server process; with more than one, make the
// waiting ask unique in the database instead.
var askMu sync.Mutex

// fileOrReuseRequest returns the id of the pending access request for this
// (sender, resource, permission), reusing an open one or creating a fresh row
// linked to hopID. reused reports whether an earlier request was still pending.
// repository.ErrNotFound when the two are no longer connected, so nothing was
// filed: the caller refuses the hop. On any other error the caller moves the
// hop to failed.
func (s *Server) fileOrReuseRequest(senderID, resID string, permID int, hopID string) (id string, reused bool, err error) {
	askMu.Lock()
	defer askMu.Unlock()
	if existing, e := s.deps.Requests.FindPending(senderID, resID, permID); e == nil {
		return existing.ID, true, nil
	} else if !errors.Is(e, repository.ErrNotFound) {
		return "", false, fmt.Errorf("pending-request lookup: %v", e)
	}
	created, e := s.deps.Requests.Create(&db.AccessRequest{
		ID:           uuid.New().String(),
		HopID:        &hopID,
		RequesterID:  senderID,
		ResourceID:   resID,
		PermissionID: permID,
		Status:       db.AccessRequestStatusPending,
	})
	if errors.Is(e, repository.ErrNotFound) {
		return "", false, e
	}
	if e != nil {
		return "", false, fmt.Errorf("filing access request: %v", e)
	}
	return created.ID, false, nil
}

// Async-dispatch tuning (docs/daemon.md §5). The callback credential
// outlives the janitor window slightly so a late-but-honest reply still lands
// while the row is dispatched; the sender's bounded wait stays under polite
// MCP tool-call timeouts.
const (
	callbackTTL    = 15 * time.Minute
	asyncPollEvery = 2 * time.Second
)

// asyncWaitFor is a variable only so a test can shorten it.
var asyncWaitFor = 75 * time.Second

// dispatch records the allowed hop, forwards it to the receiver's daemon, and
// maps the daemon's reply onto a terminal hop status. The hop row is written
// as `dispatched` before the POST so a concurrent retry sees the duplicate
// (and we don't double-fire), then moved to responded/declined/failed. to is
// the recipient's username, the name every reply gives them.
func (s *Server) dispatch(ctx context.Context, hop *db.Hop, senderUsername, to string, cls *ai.Classification) *mcpsdk.CallToolResult {
	recipientID := *hop.ToUserID

	daemon, err := s.deps.Daemons.GetDaemonByUserID(recipientID)
	if err != nil {
		// Allowed but undeliverable — the receiver hasn't registered a daemon.
		reason := fmt.Sprintf("%s has no daemon registered to receive hops", to)
		if errors.Is(err, repository.ErrNotFound) {
			hop.Status = db.HopStatusFailed
			hop.StatusReason = &reason
			if _, cerr := s.deps.Hops.Create(hop); cerr != nil {
				slog.Error("recording hop", "hop_id", hop.ID, "err", cerr)
			}
			return textResult("ALLOWED but UNDELIVERABLE — " + reason + ". hop " + hop.ID + " recorded as failed.")
		}
		return s.finishFailed(hop.ID, hop.FromUserID, hop.ToHandle, hop.Message, logFault("daemon lookup", err, "hop_id", hop.ID))
	}

	// Pull transport (docs/daemon.md §3.5): no endpoint to POST — the
	// hop waits in `queued` for the daemon's long-poll to claim it. The wait
	// below is the same bounded ~75s as async agents, so an online daemon
	// still reads as synchronous to the sender.
	if daemon.Kind != "agent" && daemon.Transport == "pull" {
		return s.dispatchPull(ctx, hop, to, cls)
	}

	// Record as dispatched up front (idempotency + honest state if we crash
	// mid-flight).
	hop.Status = db.HopStatusDispatched
	if _, err := s.deps.Hops.Create(hop); err != nil {
		return toolError(logFault("recording hop", err, "hop_id", hop.ID))
	}
	slog.Debug("dispatching", "hop_id", hop.ID, "endpoint", dispatch.Mask(daemon.EndpointURL), "kind", daemon.Kind)

	req := dispatch.Request{
		HopID:    hop.ID,
		From:     dispatch.From{UserID: hop.FromUserID, Username: senderUsername},
		ToUserID: recipientID,
		Scope:    dispatch.Scope{ResourceType: cls.Entry.Type, Action: cls.Verb.Name},
		Message:  cls.Message,
	}
	// kind selects the wire contract: the hop-daemon protocol (POST {url}/hop,
	// schema_version) or an agent trigger (Case A), where the adapter picks
	// the flavor (docs/daemon.md §5) — hermes answers synchronously via
	// its API server; openclaw (and generic-async) only ack, so the answer
	// arrives later at the callback endpoint and we long-poll for it.
	var resp *dispatch.Response
	// A sender who stops the call does not stop the receiver, so the hop
	// keeps the receiver's answer. The dispatcher's 120 s timeout bounds it.
	runCtx := context.WithoutCancel(ctx)
	switch {
	case daemon.Kind != "agent":
		resp, err = s.deps.Dispatcher.Forward(runCtx, daemon.EndpointURL, daemon.Secret, req)
	case daemon.Adapter == "hermes":
		resp, err = s.deps.Dispatcher.ForwardHermes(runCtx, daemon.EndpointURL, daemon.InboundToken, req)
	case daemon.Adapter == "openclaw" || daemon.Mode == "async":
		return s.dispatchAsync(ctx, hop, to, daemon, req, cls)
	default: // generic, sync
		resp, err = s.deps.Dispatcher.ForwardAgent(runCtx, daemon.EndpointURL, daemon.Secret, req)
	}
	if err != nil {
		return s.receiverUnreachable(hop, to, cls, err)
	}

	// The daemon answered — record liveness.
	if err := s.deps.Daemons.TouchLastSeen(recipientID); err != nil {
		slog.Error("touching daemon last_seen", "user_id", recipientID, "err", err)
	}

	responseText := db.FitText(resp.ResponseText)
	switch resp.Status {
	case "ok":
		if err := s.deps.Hops.UpdateResponse(hop.ID, db.HopStatusResponded, &responseText, resp.ArtifactCount); err != nil {
			slog.Error("updating hop response", "hop_id", hop.ID, "err", err)
		}
		slog.Info("hop responded", "hop_id", hop.ID, "to", hop.ToHandle, "scope", cls.Entry.Type+"/"+cls.Verb.Name)
		return textResult(fmt.Sprintf("DONE — %s's agent handled your %s/%s request.\n\n%s",
			to, cls.Entry.Type, cls.Verb.Name, responseText))
	case "declined":
		if err := s.deps.Hops.UpdateResponse(hop.ID, db.HopStatusDeclined, &responseText, resp.ArtifactCount); err != nil {
			slog.Error("updating hop response", "hop_id", hop.ID, "err", err)
		}
		return textResult(fmt.Sprintf("DECLINED — %s's agent declined the request.\n\n%s", to, responseText))
	default: // "error" or anything unexpected
		if strings.TrimSpace(responseText) == "" {
			responseText = db.NoErrorDetail
		}
		if err := s.deps.Hops.UpdateStatus(hop.ID, db.HopStatusFailed, &responseText); err != nil {
			slog.Error("updating hop", "hop_id", hop.ID, "err", err)
		}
		return toolError(fmt.Sprintf("%s's daemon could not handle the request: %s", to, responseText))
	}
}

// dispatchAsync fires an async agent trigger (openclaw, or generic in async
// mode): mint the per-hop callback credential, POST the trigger, then wait a
// bounded ~75s for the callback to land. If the answer arrives in time the
// sender sees it inline (indistinguishable from sync); otherwise the hop
// stays `dispatched` and the sender gets the hop_id + the hop_status tool.
// The hop row is already recorded as dispatched by the caller.
func (s *Server) dispatchAsync(ctx context.Context, hop *db.Hop, to string, daemon *db.Daemon, req dispatch.Request, cls *ai.Classification) *mcpsdk.CallToolResult {
	token, err := mintCallbackToken()
	if err != nil {
		return s.failDispatched(hop, "minting callback token", err)
	}
	if err := s.deps.Hops.SetCallback(hop.ID, apikey.HashKey(token), callbackTTL); err != nil {
		return s.failDispatched(hop, "arming callback", err)
	}
	cb := dispatch.Callback{
		URL:   s.deps.PublicBaseURL + "/api/v1/hops/" + hop.ID + "/response",
		Token: token,
	}

	triggered := time.Now()
	runCtx := context.WithoutCancel(ctx) // as in dispatch: a stop does not fail a trigger the agent may have
	if daemon.Adapter == "openclaw" {
		err = s.deps.Dispatcher.ForwardOpenClaw(runCtx, daemon.EndpointURL, daemon.InboundToken, req, cb)
	} else {
		err = s.deps.Dispatcher.ForwardAgentAsync(runCtx, daemon.EndpointURL, daemon.Secret, req, cb)
	}
	if err != nil {
		return s.receiverUnreachable(hop, to, cls, err)
	}
	// The trigger was accepted — the agent gateway is alive.
	if err := s.deps.Daemons.TouchLastSeen(*hop.ToUserID); err != nil {
		slog.Error("touching daemon last_seen", "user_id", *hop.ToUserID, "err", err)
	}
	slog.Info("async hop accepted", "hop_id", hop.ID, "to", hop.ToHandle, "adapter", daemon.Adapter)

	// A slow ack eats into the wait, so the reply goes out within the server's
	// write limit (server.go) and the sender always gets the hop id.
	return s.awaitHopOutcome(ctx, hop, to, cls, asyncWaitFor-time.Since(triggered),
		fmt.Sprintf(
			"DELIVERED — %s's agent accepted your %s/%s request and is still working on it.\n"+
				"hop %s stays in flight (it fails automatically if no answer arrives within ~10 minutes). "+
				"Call the hop_status tool with hop_id %q to fetch the result.",
			to, cls.Entry.Type, cls.Verb.Name, hop.ID, hop.ID),
		fmt.Sprintf(
			"DELIVERED — %s's agent accepted the request; the connection closed before the answer arrived. "+
				"Call the hop_status tool with hop_id %q to fetch the result.", to, hop.ID))
}

// dispatchPull queues an allowed hop for a pull-transport daemon: the row is
// the durable queue entry (status=queued, the cleaned instruction persisted
// alongside — delivery happens on a later request), the parked long-poll is
// woken, and the sender waits the same bounded window as the async-agent arc.
func (s *Server) dispatchPull(ctx context.Context, hop *db.Hop, to string, cls *ai.Classification) *mcpsdk.CallToolResult {
	hop.Status = db.HopStatusQueued
	hop.Instruction = &cls.Message
	if _, err := s.deps.Hops.Create(hop); err != nil {
		return toolError(logFault("recording hop", err, "hop_id", hop.ID))
	}
	s.deps.DaemonSvc.Wake(*hop.ToUserID)
	slog.Info("hop queued for pull daemon", "hop_id", hop.ID, "to", hop.ToHandle,
		"scope", cls.Entry.Type+"/"+cls.Verb.Name)

	return s.awaitHopOutcome(ctx, hop, to, cls, asyncWaitFor,
		fmt.Sprintf(
			"QUEUED — your %s/%s request is waiting for %s's daemon (it runs the moment the daemon polls in; "+
				"the hop fails automatically if nothing picks it up within ~10 minutes). "+
				"Call the hop_status tool with hop_id %q to fetch the result.",
			cls.Entry.Type, cls.Verb.Name, to, hop.ID),
		fmt.Sprintf(
			"QUEUED — the connection closed before %s's daemon answered. "+
				"Call the hop_status tool with hop_id %q to fetch the result.", to, hop.ID))
}

// awaitHopOutcome is the sender-side bounded wait shared by the async-agent
// and pull-daemon arcs: poll our own hops row until the receiver's reply (via
// the callback endpoint or the jobs result route) moves it terminal, or the
// wait closes with the caller's still-in-flight message.
func (s *Server) awaitHopOutcome(ctx context.Context, hop *db.Hop, to string, cls *ai.Classification, wait time.Duration, deadlineMsg, closedMsg string) *mcpsdk.CallToolResult {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(asyncPollEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if res := s.hopOutcome(hop, to, cls); res != nil {
				return res
			}
		case <-deadline.C:
			// One last read: the answer can land during a slow ack, which
			// leaves less of the wait than one poll, or none.
			if res := s.hopOutcome(hop, to, cls); res != nil {
				return res
			}
			return textResult(deadlineMsg)
		case <-ctx.Done():
			return textResult(closedMsg)
		}
	}
}

// hopOutcome reads the hop's row and returns the sender's reply once the
// receiver has answered, or nil while the hop is still in flight.
func (s *Server) hopOutcome(hop *db.Hop, to string, cls *ai.Classification) *mcpsdk.CallToolResult {
	h, err := s.deps.Hops.GetByID(hop.ID)
	if err != nil {
		slog.Error("polling hop outcome", "hop_id", hop.ID, "err", err)
		return nil
	}
	switch h.Status {
	case db.HopStatusResponded:
		return textResult(fmt.Sprintf("DONE — %s's agent handled your %s/%s request.\n\n%s",
			to, cls.Entry.Type, cls.Verb.Name, deref(h.ResponseText)))
	case db.HopStatusDeclined:
		return textResult(fmt.Sprintf("DECLINED — %s's agent declined the request.\n\n%s",
			to, deref(h.ResponseText)))
	case db.HopStatusFailed:
		if deref(h.StatusReason) == db.AccessEnded { // the claim found the access gone: nothing ran
			return refusal(db.AccessEnded)
		}
		return toolError(fmt.Sprintf("%s's agent could not handle the request: %s",
			to, deref(h.StatusReason)))
	}
	return nil
}

// failDispatched moves an already-recorded dispatched hop to failed after a
// failure on hop's side before the trigger was sent: the sender hears
// serverFault, and the error goes to the server log.
func (s *Server) failDispatched(hop *db.Hop, what string, err error) *mcpsdk.CallToolResult {
	reason := logFault("dispatch failed: "+what, err, "hop_id", hop.ID)
	if uerr := s.deps.Hops.UpdateStatus(hop.ID, db.HopStatusFailed, &reason); uerr != nil {
		slog.Error("updating hop", "hop_id", hop.ID, "err", uerr)
	}
	return toolError(reason)
}

// receiverUnreachable fails an already-recorded dispatched hop whose receiver
// could not be reached or did not answer. The error can name the owner's
// receiver address, with a password or a token in it, so the sender reads one
// fixed sentence, and the error goes to the server log with them masked. An
// async agent's answer that landed before its trigger call failed stands, and
// is the reply.
func (s *Server) receiverUnreachable(hop *db.Hop, to string, cls *ai.Classification, err error) *mcpsdk.CallToolResult {
	slog.Error("dispatch failed", "hop_id", hop.ID, "to", hop.ToHandle, "err", dispatch.Mask(err.Error()))
	reason := to + "'s receiver could not be reached or did not answer."
	switch failed, uerr := s.deps.Hops.FailDispatched(hop.ID, &reason); {
	case uerr != nil:
		slog.Error("updating hop", "hop_id", hop.ID, "err", uerr)
	case !failed:
		if res := s.hopOutcome(hop, to, cls); res != nil {
			return res
		}
	}
	return refusal(reason)
}

// mintCallbackToken returns the per-hop callback capability: 32 random bytes
// as hex. Only its SHA-256 hash is stored (hops.callback_token_hash); the
// value itself rides the trigger payload to the receiving agent.
func mintCallbackToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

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

// resolveSender is Authenticate for one tool call: it reads the headers of the
// HTTP request that carried the call.
func (s *Server) resolveSender(req *mcpsdk.CallToolRequest) (id, username string, err error) {
	if req == nil || req.Extra == nil || req.Extra.Header == nil {
		return "", "", errors.New("missing transport-level HTTP headers")
	}
	return s.Authenticate(req.Extra.Header)
}

// Authenticate reads who is calling /mcp from the request's HTTP headers and
// returns their UUID + username. The gate in front of /mcp runs it on every
// request (internal/server, mcpAuthChallenge), and every tool runs it again.
// ponytail: so one tool call checks its credential twice. Hand the gate's
// answer to the tool if these lookups ever show up as a cost.
//
// Primary path: an `Authorization: Bearer <hop key>` header. The key both
// authenticates the caller and identifies them (its owner) — we store only the
// key's SHA-256 hash, so we hash the presented value and look it up. A valid,
// non-revoked key or a valid OAuth access token is the only credential that
// lets a hop through.
//
// Dev fallback (DevTrustHeader, local testing only): if no key is presented,
// trust the bare X-Hop-Sender username. NEVER enable on a shared/exposed broker
// — the header is trivially spoofable.
//
// The returned username travels to the receiver's daemon in the dispatch `from`
// block (display only — never authorization).
func (s *Server) Authenticate(hdr http.Header) (id, username string, err error) {
	// Primary: Authorization: Bearer <credential>. Two credential families:
	// a static hop_ API key (CLI/config clients), or an OAuth access token
	// (the no-custom-header UIs — claude.ai connectors, ChatGPT). The hop_
	// prefix disambiguates without a lookup.
	if raw := strings.TrimSpace(hdr.Get("Authorization")); raw != "" {
		token := strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
		if token == "" || token == raw {
			return "", "", Unauthenticated("Authorization header must be 'Bearer <credential>'")
		}
		if strings.HasPrefix(token, "hop_") {
			key, err := s.deps.APIKeys.GetActiveByKeyHash(apikey.HashKey(token))
			if err != nil {
				return "", "", notFoundOr(err, "invalid or revoked API key")
			}
			user, err := s.deps.Users.GetUserByID(key.UserID)
			if err != nil {
				return "", "", notFoundOr(err, "api key owner not found")
			}
			_ = s.deps.APIKeys.TouchLastUsed(key.ID) // best-effort liveness
			return user.ID, user.Username, nil
		}
		// Not a hop_ key → try an OAuth access token.
		if s.deps.OAuth != nil {
			if uid, err := s.deps.OAuth.Verify(token); err == nil {
				user, uerr := s.deps.Users.GetUserByID(uid)
				if uerr != nil {
					return "", "", notFoundOr(uerr, "token subject not found")
				}
				return user.ID, user.Username, nil
			}
		}
		return "", "", Unauthenticated("invalid credential — present a hop API key (hop_…) or a valid OAuth access token")
	}

	// Dev fallback: bare X-Hop-Sender username (local testing only).
	if un := strings.TrimSpace(hdr.Get(senderHeader)); un != "" && s.deps.DevTrustHeader {
		uid, err := s.deps.Users.GetUserIDByUsername(un)
		if err != nil {
			return "", "", notFoundOr(err, fmt.Sprintf("unknown sender %q", un))
		}
		return uid, un, nil
	}

	return "", "", Unauthenticated("authentication required — connect with a hop API key or authorize via OAuth")
}

// resolveRecipient maps a handle to a user id and username: the sender's own
// username, an accepted connection's exact username, then the accepted
// connections whose display name, or one word of it, equals the handle, case
// ignored. Only then a stranger's exact username, which refuseStranger
// refuses. So a stranger who takes a connection's first name as their
// username never wins over that connection. several lists "username (Name)"
// for each match when more than one connection matches.
// repository.ErrNotFound when nothing matches.
func (s *Server) resolveRecipient(senderID, senderUsername, handle string) (id, username string, several []string, err error) {
	// The user repo returns raw sql errors; only a missing username falls
	// through to the connections, so a failed lookup never picks another person.
	byUsername, err := s.deps.Users.GetUserIDByUsername(handle)
	if err == nil && byUsername == senderID {
		return byUsername, senderUsername, nil, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", nil, fmt.Errorf("mcp.Server.resolveRecipient: username: %w", err)
	}
	conns, err := s.deps.Connections.List(senderID)
	if err != nil {
		return "", "", nil, err
	}
	var matches []*repository.ConnectionWithUser
	for _, c := range conns {
		if c.Status != db.ConnectionStatusAccepted {
			continue
		}
		if c.UserID == byUsername { // a connection's exact username always wins
			return byUsername, c.Username, nil, nil
		}
		if strings.EqualFold(c.Name, handle) || slices.ContainsFunc(strings.Fields(c.Name),
			func(w string) bool { return strings.EqualFold(w, handle) }) {
			matches = append(matches, c)
		}
	}
	switch len(matches) {
	case 0:
		if byUsername != "" { // a stranger: refuseStranger answers, with no name
			return byUsername, handle, nil, nil
		}
		return "", "", nil, repository.ErrNotFound
	case 1:
		return matches[0].UserID, matches[0].Username, nil, nil
	}
	for _, c := range matches { // List orders by username
		several = append(several, fmt.Sprintf("%s (%s)", c.Username, c.Name))
	}
	return "", "", several, nil
}

// refuseStranger answers a request to someone who is not the sender's
// connection, and nil when the request may go on. Your own resources need no
// connection.
func (s *Server) refuseStranger(hopID, senderID, recipientID, handle, msg string) *mcpsdk.CallToolResult {
	if recipientID == senderID {
		return nil
	}
	connected, err := s.deps.Connections.AreConnected(senderID, recipientID)
	if err != nil {
		return s.finishFailed(hopID, senderID, handle, msg, logFault("connection check", err, "hop_id", hopID))
	}
	if !connected {
		return s.finishNotConnected(hopID, senderID, handle, msg)
	}
	return nil
}

/* ---------- recording helpers ---------- */

// finishInvalid records the hop as invalid (the request itself is the
// problem) and returns the matching tool error.
func (s *Server) finishInvalid(hopID, senderID, handle, msg string, toUserID *string, reason string) *mcpsdk.CallToolResult {
	hop := &db.Hop{
		ID:           hopID,
		FromUserID:   senderID,
		ToUserID:     toUserID,
		ToHandle:     handle,
		Message:      msg,
		Status:       db.HopStatusInvalid,
		StatusReason: &reason,
	}
	if _, err := s.deps.Hops.Create(hop); err != nil {
		slog.Error("recording invalid hop", "hop_id", hopID, "err", err)
	}
	return toolError("invalid request: " + reason)
}

// finishFailed records a server-side failure (sampler down, DB error) — not
// the sender's fault — and returns the matching tool error.
func (s *Server) finishFailed(hopID, senderID, handle, msg, reason string) *mcpsdk.CallToolResult {
	hop := &db.Hop{
		ID:           hopID,
		FromUserID:   senderID,
		ToHandle:     handle,
		Message:      msg,
		Status:       db.HopStatusFailed,
		StatusReason: &reason,
	}
	if _, err := s.deps.Hops.Create(hop); err != nil {
		slog.Error("recording failed hop", "hop_id", hopID, "err", err)
	}
	return toolError(reason)
}

// finishNotConnected records a request from someone who is not the owner's
// connection (00-overview.md decision 27). The receiver is left off the row,
// so it shows in the sender's log only, and the owner gets no prompt.
func (s *Server) finishNotConnected(hopID, senderID, handle, msg string) *mcpsdk.CallToolResult {
	reason := db.NotConnected
	hop := &db.Hop{
		ID:           hopID,
		FromUserID:   senderID,
		ToHandle:     handle,
		Message:      msg,
		Status:       db.HopStatusDenied,
		StatusReason: &reason,
	}
	if _, err := s.deps.Hops.Create(hop); err != nil {
		slog.Error("recording refused hop", "hop_id", hopID, "err", err)
	}
	slog.Info("hop refused: not a connection", "hop_id", hopID, "to", handle)
	return refusal(db.NotConnected)
}

// finishDeniedByRule records a request a deny rule refused: denied, with the
// rule as its basis and the owner on the row, so the owner's log links the
// rule. The sender hears the sentence a rejected prompt gives, and nothing
// about the rule.
func (s *Server) finishDeniedByRule(hop *db.Hop, ruleID int64) *mcpsdk.CallToolResult {
	reason, basis := db.DeniedByOwner, fmt.Sprintf("rule:%d", ruleID)
	hop.Status, hop.StatusReason, hop.DecisionBasis = db.HopStatusDenied, &reason, &basis
	if _, err := s.deps.Hops.Create(hop); err != nil {
		slog.Error("recording refused hop", "hop_id", hop.ID, "err", err)
	}
	slog.Info("hop denied by a rule", "hop_id", hop.ID, "rule_id", ruleID)
	return refusal(db.DeniedByOwner)
}

/* ---------- tool replies ---------- */

// logFault logs a failure on hop's own side with its error, and returns
// serverFault, the sentence the caller gets in its place.
func logFault(msg string, err error, args ...any) string {
	slog.Error(msg, append(args, "err", err)...)
	return serverFault
}

// authError answers a call whose caller was not resolved: a credential that
// is no good hears why, and a check that failed on hop's side hears serverFault.
func authError(err error) *mcpsdk.CallToolResult {
	var bad Unauthenticated
	if errors.As(err, &bad) {
		return toolError(bad.Error())
	}
	return toolError(logFault("mcp credential check", err))
}

// refusal is a refused request's reply: the note's bare sentence, without
// toolError's prefix, so it starts with the note's words.
func refusal(sentence string) *mcpsdk.CallToolResult {
	r := textResult(sentence)
	r.IsError = true
	return r
}

func toolError(msg string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		IsError: true,
		Content: []mcpsdk.Content{
			&mcpsdk.TextContent{Text: "hop error: " + msg},
		},
	}
}

func textResult(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}},
	}
}

func pendingResult(hop *db.Hop, to, requestID string, reused bool) *mcpsdk.CallToolResult {
	state := "filed"
	if reused {
		state = "already pending"
	}
	return textResult(fmt.Sprintf(
		"Access request not approved yet.\nYou don't hold %s/%s on %s yet. "+
			"Access request %s (%s). %s can approve it on their hop dashboard or on the notification on their computer "+
			"(grants default to a 1h TTL); resend the hop afterwards. hop %s recorded.",
		*hop.ResourceType, *hop.Action, to,
		requestID, state, to, hop.ID))
}
