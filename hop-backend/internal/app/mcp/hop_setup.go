package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// setupWaitFor bounds the async half of the setup round trip: how long
// hop_setup waits for the READY callback before declaring "registered,
// trigger accepted, callback still pending".
const setupWaitFor = 60 * time.Second

// HopSetupArgs is the input schema for the hop_setup onboarding tool
// (docs/contract.md). The caller is the agent being connected — it runs
// this over the /mcp connection it just configured, so identity (whose
// receiver this is) comes from the API key for free.
type HopSetupArgs struct {
	WebhookURL   string `json:"webhook_url" jsonschema:"the URL hop should deliver incoming hops to. openclaw: your gateway base URL (hop appends /hooks/agent); hermes: your API server base URL like http://host:8642 (hop appends /v1/chat/completions); generic: the exact URL to POST"`
	Adapter      string `json:"adapter" jsonschema:"which trigger flavor your agent speaks: openclaw | hermes | generic"`
	InboundToken string `json:"inbound_token,omitempty" jsonschema:"YOUR agent's trigger credential — OpenClaw hooks.token / Hermes API_SERVER_KEY. Required for openclaw and hermes; omit for generic"`
	Mode         string `json:"mode,omitempty" jsonschema:"generic adapter only: sync (reply in the HTTP response, default) or async (reply via the callback URL in the payload). openclaw is always async, hermes always sync — omit"`
}

// hopSetupHandler registers the caller's agent as their hop receiver and then
// PROVES the connection with a test dispatch through the full adapter path —
// setup isn't "fields written", it's "a round trip worked". The test rides a
// real hops row (a self-hop), so it is auditable like everything else and the
// async callback arc gets exercised end-to-end.
func (s *Server) hopSetupHandler(ctx context.Context, req *mcpsdk.CallToolRequest, in HopSetupArgs) (*mcpsdk.CallToolResult, any, error) {
	ownerID, ownerUsername, err := s.resolveSender(req)
	if err != nil {
		return authError(err), nil, nil
	}

	// ponytail: a refused registration's reason is a mistake in the caller's
	// own fields, written for them. A database error here shows as it is too,
	// as the daemon package does not export its field errors to tell the two
	// apart. Export them, and answer serverFault for the rest.
	reg, err := s.deps.DaemonSvc.Register(ownerID, in.WebhookURL, "agent",
		strings.TrimSpace(in.Adapter), strings.TrimSpace(in.Mode), strings.TrimSpace(in.InboundToken), "push")
	if err != nil {
		return toolError("registration: " + err.Error()), nil, nil
	}
	slog.Info("hop_setup registered agent", "user", ownerUsername, "adapter", reg.Adapter, "mode", reg.Mode)

	// Reload the row the dispatch layer will actually use.
	daemon, err := s.deps.Daemons.GetDaemonByUserID(ownerID)
	if err != nil {
		return toolError("registration saved, but " + logFault("hop_setup: re-reading the registration", err, "user_id", ownerID)), nil, nil
	}

	// The verification hop: a real, auditable self-hop.
	testHop := &db.Hop{
		ID:           uuid.New().String(),
		FromUserID:   ownerID,
		ToUserID:     &ownerID,
		ToHandle:     ownerUsername,
		ResourceType: strPtr("calendar"),
		Action:       strPtr("read"),
		Message:      "[hop_setup] connectivity test",
		Status:       db.HopStatusDispatched,
	}
	if _, err := s.deps.Hops.Create(testHop); err != nil {
		return toolError("registration saved, but " + logFault("hop_setup: recording the test hop", err, "user_id", ownerID)), nil, nil
	}
	testReq := dispatch.Request{
		HopID: testHop.ID,
		From:  dispatch.From{UserID: ownerID, Username: "hop (setup test)"},
		Scope: dispatch.Scope{ResourceType: "calendar", Action: "read"},
		Message: "This is hop's setup connectivity test for " + ownerUsername +
			". Do not use any tools. Reply with exactly: READY",
	}

	saved := fmt.Sprintf("Registration saved (%s): adapter=%s mode=%s url=%s.",
		reg.Status, daemon.Adapter, daemon.Mode, daemon.EndpointURL)
	if daemon.Adapter == "generic" {
		// The generic agent checks hop's calls with this secret, and only this
		// reply carries it: every registration makes a new one.
		saved += " Your hop secret, shown once: " + reg.Secret +
			". hop sends it in the X-Hop-Secret header of every request. Refuse a request without it."
	}

	if daemon.Mode == "sync" {
		var resp *dispatch.Response
		if daemon.Adapter == "hermes" {
			resp, err = s.deps.Dispatcher.ForwardHermes(ctx, daemon.EndpointURL, daemon.InboundToken, testReq)
		} else {
			resp, err = s.deps.Dispatcher.ForwardAgent(ctx, daemon.EndpointURL, daemon.Secret, testReq)
		}
		if err != nil {
			reason := db.FitText(fmt.Sprintf("setup test dispatch failed: %v", err))
			_ = s.deps.Hops.UpdateStatus(testHop.ID, db.HopStatusFailed, &reason)
			return toolError(saved + " But the test dispatch FAILED — " + reason +
				". Check the URL, that the agent is running, and the inbound token, then run hop_setup again."), nil, nil
		}
		reply := db.FitText(resp.ResponseText)
		_ = s.deps.Hops.UpdateResponse(testHop.ID, db.HopStatusResponded, &reply, 0)
		_ = s.deps.Daemons.TouchLastSeen(ownerID)
		return textResult("CONNECTED ✓ " + saved +
			" Test round trip verified — your agent replied: " + snippet(reply, 200) +
			"\nIncoming hops will now be delivered to your agent (after the grant check)."), nil, nil
	}

	// Async (openclaw / generic-async): the round trip includes the callback.
	token, err := mintCallbackToken()
	if err != nil {
		return toolError(saved + " But " + logFault("hop_setup: minting the test callback token", err, "hop_id", testHop.ID)), nil, nil
	}
	if err := s.deps.Hops.SetCallback(testHop.ID, apikey.HashKey(token), callbackTTL); err != nil {
		return toolError(saved + " But " + logFault("hop_setup: arming the test callback", err, "hop_id", testHop.ID)), nil, nil
	}
	cb := dispatch.Callback{
		URL:   s.deps.PublicBaseURL + "/api/v1/hops/" + testHop.ID + "/response",
		Token: token,
	}
	if daemon.Adapter == "openclaw" {
		err = s.deps.Dispatcher.ForwardOpenClaw(ctx, daemon.EndpointURL, daemon.InboundToken, testReq, cb)
	} else {
		err = s.deps.Dispatcher.ForwardAgentAsync(ctx, daemon.EndpointURL, daemon.Secret, testReq, cb)
	}
	if err != nil {
		reason := db.FitText(fmt.Sprintf("setup test trigger failed: %v", err))
		_ = s.deps.Hops.UpdateStatus(testHop.ID, db.HopStatusFailed, &reason)
		return toolError(saved + " But the test trigger FAILED — " + reason +
			". Check the URL, that the gateway is running and reachable, and the inbound token, then run hop_setup again."), nil, nil
	}
	_ = s.deps.Daemons.TouchLastSeen(ownerID)

	deadline := time.NewTimer(setupWaitFor)
	defer deadline.Stop()
	tick := time.NewTicker(asyncPollEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			h, err := s.deps.Hops.GetByID(testHop.ID)
			if err != nil {
				continue
			}
			if h.Status == db.HopStatusResponded || h.Status == db.HopStatusDeclined {
				return textResult("CONNECTED ✓ " + saved +
					" Full async round trip verified — trigger accepted AND the callback landed (your agent replied: " +
					snippet(deref(h.ResponseText), 200) + ")."), nil, nil
			}
			if h.Status == db.HopStatusFailed {
				return toolError(saved + " Trigger accepted, but the test was marked failed: " + deref(h.StatusReason)), nil, nil
			}
		case <-deadline.C:
			return textResult("PARTIALLY VERIFIED — " + saved +
				" The trigger was ACCEPTED (URL + token work), but no callback arrived within 60s. " +
				"If your agent is just slow it may still land (check hop_status with hop_id \"" + testHop.ID + "\"). " +
				"Otherwise make sure the agent can reach " + s.deps.PublicBaseURL +
				" and understands the reply instructions in the message it received."), nil, nil
		case <-ctx.Done():
			return textResult(saved + " Trigger accepted; connection closed before the callback arrived. " +
				"Check hop_status with hop_id \"" + testHop.ID + "\"."), nil, nil
		}
	}
}

func strPtr(s string) *string { return &s }

func snippet(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) { // whole characters only: the text is stored
		n--
	}
	return s[:n] + "…"
}
