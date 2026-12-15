package mcp

import (
	"net/http"

	"github.com/conscience-ai/netlayer/internal/app/ai"
	"github.com/conscience-ai/netlayer/internal/app/daemon"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
	"github.com/conscience-ai/netlayer/internal/app/oauth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is hop's MCP endpoint. It owns one *mcpsdk.Server with the hop_send
// tool registered and exposes it as an http.Handler via the Streamable HTTP
// transport. A single Server can be safely shared across HTTP requests; the
// SDK makes a session for each request and closes it when the request ends.
//
// Dependencies are injected at construction; nothing in this package reaches
// into globals. Add new repos / modules here as later phases (4d policy,
// 4e dispatch, 4f audit) come online.
//
// `sampler` is the parser's LLM port. It used to be constructed per-call from
// the MCP session (sampling/createMessage back to the client), but mainstream
// MCP clients don't implement sampling and the spec deprecated it. We now
// inject a server-side sampler (see internal/app/llm).
type Server struct {
	deps Deps
	mcp  *mcpsdk.Server
}

// Deps is everything the hop_send flow needs, injected by the composition
// root (routes.go). A struct rather than positional args — the flow touches
// six repos and two parser ports.
type Deps struct {
	Parser      *ai.Parser
	Sampler     ai.Sampler
	Users       repository.UserRepository
	Resources   repository.ResourceRepository
	Connections repository.ConnectionRepository
	Grants      repository.AccessGrantRepository
	Requests    repository.AccessRequestRepository
	Hops        repository.HopRepository
	Daemons     repository.DaemonRepository
	APIKeys     repository.ApiKeyRepository
	Rules       repository.RuleRepository
	Dispatcher  *dispatch.Dispatcher
	// RulesEnabled mirrors config.RulesEnabled. False skips the rule check, so
	// every request without a live grant prompts the owner (classic Hop).
	RulesEnabled bool
	// DevTrustHeader mirrors config.DevTrustHeader: when true, resolveSender
	// falls back to the bare X-Hop-Sender username if no API key is presented
	// (local testing only).
	DevTrustHeader bool
	// PublicBaseURL mirrors config.PublicBaseURL — the base for the async
	// callback URLs handed to agent receivers.
	PublicBaseURL string
	// DaemonSvc backs the hop_setup onboarding tool (registration +
	// validation live in one place; the HTTP route uses the same service).
	DaemonSvc *daemon.DaemonService
	// Capabilities backs hop_sync_capabilities (the agent's advisory tool
	// manifest).
	Capabilities repository.CapabilityRepository
	// OAuth validates OAuth access tokens presented at /mcp (the path the
	// no-custom-header UIs take). Nil disables the OAuth credential path,
	// leaving only hop_ keys.
	OAuth *oauth.Verifier
}

// New constructs a Server with the hop_send tool registered.
func New(deps Deps) *Server {
	s := &Server{deps: deps}

	mcpServer := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "hop",
		Version: "0.1.0",
	}, nil)

	// The tool is named just "hop" so invocation feels natural — users say
	// "hey hop, ask ashish…", not "hop_send". Internally the flow keeps the
	// hop_send name (handler, docs, hops table).
	mcpsdk.AddTool(mcpServer, &mcpsdk.Tool{
		Name: "hop",
		Description: "Send a request to another person's agent through hop. Use this whenever " +
			"the user says things like \"hey hop…\", \"hop to ashish and…\", \"hop over to dana " +
			"for…\", or asks for something that lives with another person (their calendar, " +
			"documents, notes, reminders, contacts). " +
			"Pass the user's request as one natural-language message; it must imply the " +
			"recipient and what should happen. " +
			"The recipient must be one of the user's hop connections, named by username or by name. " +
			"hop resolves the recipient, classifies the " +
			"request against their resource catalog, enforces the receiver's access grants, " +
			"and dispatches to their agent. Sender identity is taken from the hop API key " +
			"or OAuth access token the MCP client presents as an Authorization: Bearer header.",
	}, s.hopSendHandler)

	// The async companion: a hop that outran the bounded wait returns its
	// hop_id; this fetches the eventual outcome (and doubles as a general
	// "what happened to that hop" lookup for the sender).
	mcpsdk.AddTool(mcpServer, &mcpsdk.Tool{
		Name: "hop_status",
		Description: "Check the outcome of a hop you sent earlier. Use this when a hop reply gave you " +
			"a hop_id and told you to call hop_status: call it with that hop_id to fetch the answer " +
			"once it lands. Only works for hops your own account sent.",
	}, s.hopStatusHandler)

	// Onboarding tools (docs/contract.md): the connecting agent runs
	// these itself over the /mcp transport it just configured — identity is
	// the API key's owner, so "whose receiver is this" comes for free.
	mcpsdk.AddTool(mcpServer, &mcpsdk.Tool{
		Name: "hop_setup",
		Description: "Register YOUR agent as this hop account's receiver and verify the connection " +
			"with a live test dispatch. Call this while following a hop connect guide " +
			"(/connect/<agent>.md): pass your trigger webhook URL, the adapter (openclaw | hermes " +
			"| generic), and your agent's own inbound token (OpenClaw hooks.token / Hermes " +
			"API_SERVER_KEY). The registration is saved first and stays saved when the test fails; " +
			"fix the problem and run hop_setup again.",
	}, s.hopSetupHandler)
	mcpsdk.AddTool(mcpServer, &mcpsdk.Tool{
		Name: "hop_sync_capabilities",
		Description: "Report the tools/connectors your agent can use (calendar, documents, notes, …). " +
			"hop stores the list. Advisory only: grants are " +
			"never changed by this. Re-run after your agent's configuration changes; each call " +
			"replaces the previous manifest.",
	}, s.hopSyncHandler)

	s.mcp = mcpServer
	return s
}

// HTTPHandler returns the http.Handler that should be mounted at /mcp on the
// outer mux. Uses MCP's Streamable HTTP transport, stateless: every tool reads
// the caller from its own request's headers and none uses a session, so the
// server keeps no session between requests and a client that never ends one
// costs nothing. POST carries JSON-RPC; GET answers 405 and DELETE 204.
func (s *Server) HTTPHandler() http.Handler {
	return mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return s.mcp },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)
}
