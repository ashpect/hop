// Package mcp is the asker's side of hop (03-client-execution.md, "The
// asker's side"): an agent reads what a connection offers with hop_offers,
// and sends a request with hop_request, whose reply is the answer. The same
// request sent again picks up an answer stored later.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/conscience-ai/netlayer/internal/app/oauth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/resources"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// Server is hop's MCP endpoint: Streamable HTTP, stateless, server name hop.
type Server struct {
	deps Deps
	mcp  *mcpsdk.Server
}

// Deps is what the tools need, injected by routes.go.
type Deps struct {
	Users       repository.UserRepository
	Connections repository.ConnectionRepository
	Resources   repository.ResourceRepository
	APIKeys     repository.ApiKeyRepository
	Requests    *requests.Service
	// DevTrustHeader mirrors config.DevTrustHeader: the bare X-Hop-Sender
	// username is taken with no credential (local testing only).
	DevTrustHeader bool
	// OAuth validates OAuth access tokens; nil leaves only hop_ keys.
	OAuth *oauth.Verifier
}

// New builds the server with its two tools.
func New(deps Deps) *Server {
	s := &Server{deps: deps}
	m := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "hop", Version: "1.0.0"}, nil)
	mcpsdk.AddTool(m, &mcpsdk.Tool{
		Name: "hop_offers",
		Description: "See what a connection offers you: the resources they share and the actions you may request on each, " +
			"with what each action needs. Name the person by username or by name.",
	}, s.offers)
	mcpsdk.AddTool(m, &mcpsdk.Tool{
		Name: "hop_request",
		Description: "Send a request to a connection: name the person, one of the resources and actions hop_offers lists, " +
			"what the action needs, and for how long you want access in case it has to be asked for (once, a time span " +
			"such as 1h, or forever). If the reply says to wait, send the same request again later to get the answer.",
	}, s.request)
	s.mcp = m
	return s
}

// HTTPHandler is mounted at /mcp. Stateless: every tool reads the caller
// from its own request's headers, so no session is kept.
func (s *Server) HTTPHandler() http.Handler {
	return mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return s.mcp },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)
}

// toolError is a call that could not be read, or a fault on hop's side.
func toolError(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{IsError: true, Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "hop error: " + text}}}
}

func textResult(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}}}
}

// whoCalls is the caller of one tool call, from the HTTP request that
// carried it; a failed check is answered as a tool error.
func (s *Server) whoCalls(req *mcpsdk.CallToolRequest) (requests.Caller, *mcpsdk.CallToolResult) {
	if req == nil || req.Extra == nil || req.Extra.Header == nil {
		return requests.Caller{}, toolError("missing transport-level HTTP headers")
	}
	c, err := s.caller(req.Extra.Header)
	var bad Unauthenticated
	switch {
	case errors.As(err, &bad):
		return c, toolError(bad.Error())
	case err != nil:
		slog.Error("mcp credential check", "err", err)
		return c, toolError("something went wrong on hop's side. Try again in a moment.")
	}
	return c, nil
}

// offers is hop_offers (impl/21-contract.md, 5.2): what each person the text
// names offers the caller (decision 30).
func (s *Server) offers(_ context.Context, req *mcpsdk.CallToolRequest, in wire.OffersArgs) (*mcpsdk.CallToolResult, wire.Offers, error) {
	out := wire.Offers{People: []wire.Offer{}}
	c, fail := s.whoCalls(req)
	if fail != nil {
		return fail, out, nil
	}
	text := strings.TrimSpace(in.Person)
	if text == "" {
		return toolError("person is required"), out, nil
	}
	found, err := s.deps.Requests.Match(c.ID, text)
	if err != nil {
		slog.Error("hop_offers", "err", err)
		return toolError("something went wrong on hop's side. Try again in a moment."), out, nil
	}
	for _, u := range found {
		if u.ID != c.ID {
			ok, err := s.deps.Connections.AreConnected(c.ID, u.ID)
			if err != nil {
				slog.Error("hop_offers", "err", err)
				return toolError("something went wrong on hop's side. Try again in a moment."), out, nil
			}
			if !ok {
				continue
			}
		}
		list, err := s.deps.Resources.List(u.ID)
		if err != nil {
			slog.Error("hop_offers", "err", err)
			return toolError("something went wrong on hop's side. Try again in a moment."), out, nil
		}
		p := requests.Person(u.Username, u.Name)
		out.People = append(out.People, wire.Offer{Username: p.Username, Name: p.Name, Resources: resources.Offered(list)})
	}
	if len(out.People) == 0 {
		return textResult(words.NotConnected), out, nil
	}
	b, _ := json.Marshal(out) // the tool's own shapes: they always encode
	return textResult(string(b)), out, nil
}

// request is hop_request (5.3): the order of checks of 5.4 runs in the
// requests service, and its reply is told as it is.
func (s *Server) request(ctx context.Context, req *mcpsdk.CallToolRequest, in wire.RequestArgs) (*mcpsdk.CallToolResult, wire.RequestOutcome, error) {
	c, fail := s.whoCalls(req)
	if fail != nil {
		return fail, wire.RequestOutcome{Said: "authentication failed"}, nil
	}
	r := s.deps.Requests.Ask(ctx, c, in)
	res := textResult(r.Text)
	res.IsError = r.Bad
	return res, r.Outcome, nil
}
