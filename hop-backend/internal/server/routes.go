// internal/server/routes.go
package server

import (
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/connectors"
	"github.com/conscience-ai/netlayer/internal/app/access"
	"github.com/conscience-ai/netlayer/internal/app/ai"
	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/callback"
	"github.com/conscience-ai/netlayer/internal/app/clerkauth"
	"github.com/conscience-ai/netlayer/internal/app/connection"
	"github.com/conscience-ai/netlayer/internal/app/daemon"
	"github.com/conscience-ai/netlayer/internal/app/device"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
	"github.com/conscience-ai/netlayer/internal/app/llm"
	"github.com/conscience-ai/netlayer/internal/app/mcp"
	"github.com/conscience-ai/netlayer/internal/app/oauth"
	"github.com/conscience-ai/netlayer/internal/app/pairing"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/resource"
	"github.com/conscience-ai/netlayer/internal/app/rules"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

func (s *Server) registerRoutes() {
	// Repositories
	userRepo := repository.NewUserRepository(s.DB)
	resourceRepo := repository.NewResourceRepository(s.DB)
	grantRepo := repository.NewAccessGrantRepository(s.DB)
	requestRepo := repository.NewAccessRequestRepository(s.DB)
	connectionRepo := repository.NewConnectionRepository(s.DB)
	hopRepo := repository.NewHopRepository(s.DB)
	daemonRepo := repository.NewDaemonRepository(s.DB, s.cfg.Cipher)
	apiKeyRepo := repository.NewApiKeyRepository(s.DB)
	capabilityRepo := repository.NewCapabilityRepository(s.DB)
	ruleRepo := repository.NewRuleRepository(s.DB)

	// User services / handlers
	userService := user.NewUserService(userRepo, resourceRepo, s.cfg.JWTSecret, s.cfg.JWTExpiration)
	userHandler := user.NewUserHandler(userService)

	// "Sign in with Google via Clerk": verify Clerk's RS256 session JWT
	// against the issuer's JWKS, then mint hop's OWN session token. Unset
	// CLERK_ISSUER leaves the endpoints answering 501 (main.go warns once) —
	// password login is unaffected either way.
	clerkHandler := clerkauth.NewHandler(clerkauth.NewService(
		clerkauth.NewVerifier(clerkauth.Config{
			Issuer:            s.cfg.ClerkIssuer,
			JWKSURL:           s.cfg.ClerkJWKSURL,
			AuthorizedParties: s.cfg.ClerkAuthorizedParties,
		}),
		userService,
		s.cfg.JWTSecret,
	))

	// Deterministic access flow (request → approve/reject → grant → check)
	accessService := access.NewAccessService(userRepo, resourceRepo, grantRepo, requestRepo, hopRepo)
	accessHandler := access.NewAccessHandler(accessService)

	// Connections: ask, accept, decline, remove. Only a connection can ask
	// for access. The user search lives here too, for the connection state.
	connectionHandler := connection.NewHandler(connection.NewService(userRepo, connectionRepo))

	// Rules: the owner's answers given in advance. List, one rule, revoke, and
	// the rule conversation that creates them, on Claude (RULES_MODEL);
	// RULES_ENABLED=false turns these off and skips the rule check in /mcp.
	ruleModel := llm.NewAnthropicRuleModel(s.cfg.AnthropicAPIKey, s.cfg.RulesModel)
	ruleConversations := rules.NewConversations(repository.NewRuleConversationRepository(s.DB), connectionRepo, ruleModel)
	rulesHandler := rules.NewHandler(rules.NewService(ruleRepo), ruleConversations, s.cfg.RulesEnabled)

	// Daemon registration (endpoint URL + rotating shared secret, shown once).
	// AllowPrivateEndpoints=false (hosted broker) arms the SSRF guard. The
	// user, hop and request repos back the pull-transport job routes
	// (secret-authed long-poll claiming, docs/daemon.md §3.5).
	daemonService := daemon.NewDaemonService(daemonRepo, userRepo, hopRepo, requestRepo, s.cfg.AllowPrivateEndpoints)
	daemonHandler := daemon.NewDaemonHandler(daemonService)

	// Per-user API keys for the /mcp connection (shown once, hashed at rest)
	apiKeyService := apikey.NewApiKeyService(apiKeyRepo)
	apiKeyHandler := apikey.NewApiKeyHandler(apiKeyService)

	// Pairing codes (device-flow-style connect): mint a short code on the
	// dashboard, the agent claims it for a fresh key — the raw key never
	// rides the paste-prompt. Claim stores the key with the claim, in one
	// transaction.
	pairingRepo := repository.NewPairingRepository(s.DB)
	pairingService := pairing.NewService(pairingRepo, s.cfg.PublicBaseURL)
	pairingHandler := pairing.NewHandler(pairingService)

	// Device flow (internal/app/device): how a CLI signs in when it holds no
	// credential — `hop init` starts a login, the human approves the short code
	// in an already-signed-in browser, and the CLI's poll claims a normal
	// session. The reason it exists: Google/Clerk accounts have NO password, so
	// the old username+password prompt could never onboard them.
	deviceRepo := repository.NewDeviceCodeRepository(s.DB)
	deviceService := device.NewService(deviceRepo, userService, s.cfg.PublicBaseURL)
	deviceHandler := device.NewHandler(deviceService)

	// OAuth 2.1 for /mcp — the only path the no-custom-header UIs (claude.ai
	// connectors, ChatGPT) can take. hop is both AS (issues tokens against its
	// own accounts; userService verifies the consent-step password) and RS
	// (the verifier validates tokens at /mcp).
	oauthRepo := repository.NewOAuthRepository(s.DB)
	oauthService := oauth.NewService(oauthRepo, userService, s.cfg.PublicBaseURL, s.cfg.OAuthSigningKey, s.cfg.OAuthRedirectHosts)
	oauthHandler := oauth.NewHandler(oauthService)
	oauthVerifier := oauth.NewVerifier(s.cfg.OAuthSigningKey, oauthService.Resource())

	// Async-reply callback for agent receivers (per-hop capability token —
	// not JWT-gated) + the babysitter that fails hops whose callback never
	// comes.
	callbackHandler := callback.NewHandler(callback.NewService(hopRepo))
	startHopJanitor(hopRepo)

	// The request parser's model.
	sampler := llm.NewAnthropicSampler(s.cfg.AnthropicAPIKey, s.cfg.AnthropicModel)

	// Custom resource types (real, DB-backed — tier1_implementation §2.3):
	// type + verbs + the owner's instance; GetCatalogForUser then serves the
	// enriched catalog to the parser.
	resourceService := resource.NewService(resourceRepo)
	resourceHandler := resource.NewHandler(resourceService)

	// MCP endpoint — the full deterministic hop flow needs the parser, the
	// sampler, and every repo the decision table touches.
	parser := ai.New()
	mcpServer := mcp.New(mcp.Deps{
		Parser:         parser,
		Sampler:        sampler,
		Users:          userRepo,
		Resources:      resourceRepo,
		Connections:    connectionRepo,
		Grants:         grantRepo,
		Requests:       requestRepo,
		Hops:           hopRepo,
		Daemons:        daemonRepo,
		APIKeys:        apiKeyRepo,
		Rules:          ruleRepo,
		RulesEnabled:   s.cfg.RulesEnabled,
		Dispatcher:     dispatch.New(s.cfg.AllowPrivateEndpoints),
		DevTrustHeader: s.cfg.DevTrustHeader,
		PublicBaseURL:  s.cfg.PublicBaseURL,
		DaemonSvc:      daemonService,
		Capabilities:   capabilityRepo,
		OAuth:          oauthVerifier,
	})

	mux := s.mux

	// Root + health
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Write([]byte("Hello, World!"))
	})

	mux.HandleFunc("/health", CORSHandler(MethodHandler([]string{http.MethodGet}, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})))

	// Public user API — these bootstrap auth, so they take NO token: you
	// can't have a token before you have an account / before you log in.
	mux.HandleFunc("/api/v1/register", CORSHandler(MethodHandler([]string{http.MethodPost}, userHandler.CreateUser)))
	mux.HandleFunc("/api/v1/login", CORSHandler(MethodHandler([]string{http.MethodPost}, userHandler.LoginUser)))
	// Clerk sign-in — public for the same reason: the Clerk token (and then
	// the 5-minute signup ticket) IS the credential. /auth/clerk either
	// returns a hop session or asks for a username; /auth/clerk/complete
	// spends the ticket and returns the session.
	mux.HandleFunc("/api/v1/auth/clerk", CORSHandler(MethodHandler([]string{http.MethodPost}, clerkHandler.Exchange)))
	mux.HandleFunc("/api/v1/auth/clerk/complete", CORSHandler(MethodHandler([]string{http.MethodPost}, clerkHandler.Complete)))

	// Protected web API — every call requires a valid Bearer JWT (issued by
	// /login). The acting identity is taken from the token, never the body.
	// Order: CORS outermost so preflight OPTIONS needs no token; then Auth;
	// then Method.
	secret := s.cfg.JWTSecret
	protected := func(methods []string, h http.HandlerFunc) http.HandlerFunc {
		return CORSHandler(AuthHandler(secret, MethodHandler(methods, h)))
	}
	mux.HandleFunc("/api/v1/getUserByUsername", protected([]string{http.MethodPost}, connectionHandler.Lookup))
	mux.HandleFunc("/api/v1/connections", protected([]string{http.MethodGet}, connectionHandler.List))
	mux.HandleFunc("/api/v1/connections/request", protected([]string{http.MethodPost}, connectionHandler.Request))
	mux.HandleFunc("/api/v1/connections/accept", protected([]string{http.MethodPost}, connectionHandler.Accept))
	mux.HandleFunc("/api/v1/connections/decline", protected([]string{http.MethodPost}, connectionHandler.Decline))
	mux.HandleFunc("/api/v1/connections/remove", protected([]string{http.MethodPost}, connectionHandler.Remove))
	mux.HandleFunc("/api/v1/requests", protected([]string{http.MethodGet}, accessHandler.Requests))
	mux.HandleFunc("/api/v1/requests/decide", protected([]string{http.MethodPost}, accessHandler.Decide))
	mux.HandleFunc("/api/v1/grants", protected([]string{http.MethodGet}, accessHandler.Grants))
	mux.HandleFunc("/api/v1/grants/revoke", protected([]string{http.MethodPost}, accessHandler.RevokeGrant))
	mux.HandleFunc("/api/v1/access/check", protected([]string{http.MethodGet}, accessHandler.Check))
	mux.HandleFunc("/api/v1/resources", protected([]string{http.MethodGet}, accessHandler.Resources))
	mux.HandleFunc("/api/v1/hops", protected([]string{http.MethodGet}, accessHandler.Hops))
	mux.HandleFunc("/api/v1/rules", protected([]string{http.MethodGet}, rulesHandler.List))
	mux.HandleFunc("/api/v1/rules/detail", protected([]string{http.MethodGet}, rulesHandler.Detail))
	mux.HandleFunc("/api/v1/rules/revoke", protected([]string{http.MethodPost}, rulesHandler.Revoke))
	mux.HandleFunc("/api/v1/rules/conversation", protected([]string{http.MethodGet}, rulesHandler.Conversation))
	mux.HandleFunc("/api/v1/rules/conversation/message", protected([]string{http.MethodPost}, rulesHandler.Message))
	mux.HandleFunc("/api/v1/rules/conversation/accept", protected([]string{http.MethodPost}, rulesHandler.Accept))
	mux.HandleFunc("/api/v1/rules/conversation/edit", protected([]string{http.MethodPost}, rulesHandler.Edit))
	mux.HandleFunc("/api/v1/rules/conversation/close", protected([]string{http.MethodPost}, rulesHandler.Close))
	// Async-reply callback (docs/contract.md): the receiving agent POSTs
	// its answer here, authenticated by the per-hop callback token minted at
	// dispatch — deliberately NOT JWT-gated (the caller is a third-party
	// agent) and no CORS (server-to-server). Method-qualified pattern, so the
	// mux enforces POST.
	mux.HandleFunc("POST /api/v1/hops/{id}/response", callbackHandler.Respond)
	mux.HandleFunc("/api/v1/daemon", protected([]string{http.MethodGet, http.MethodPost}, daemonHandler.Daemon))
	// Pull-transport job routes (docs/daemon.md §3.5): the daemon dials
	// OUT. It parks on /jobs until a queued hop is claimed (or, with asks=1,
	// a waiting ask is handed out for a notification), and posts the answer
	// to /result. Secret-authed (X-Hop-User + X-Hop-Secret), deliberately NOT
	// JWT-gated (the daemon is a long-lived process; JWTs expire) and no CORS
	// (server-to-server).
	mux.HandleFunc("GET /api/v1/daemon/jobs", daemonHandler.Jobs)
	mux.HandleFunc("POST /api/v1/daemon/jobs/{id}/result", daemonHandler.Result)
	// Secret-authed answer on the notification: the pull daemon POSTs the
	// owner's approve or reject here, decided by the same AccessService the
	// dashboard uses. Nothing runs: after an approve the sender sends again.
	// Owner = the authenticated daemon; no JWT (long-lived daemon), no CORS
	// (server-to-server).
	mux.HandleFunc("POST /api/v1/daemon/requests/{id}/decide", daemonHandler.AsOwner(accessHandler.DecideOnDevice))

	mux.HandleFunc("/api/v1/keys", protected([]string{http.MethodGet, http.MethodPost}, apiKeyHandler.Keys))
	mux.HandleFunc("/api/v1/keys/revoke", protected([]string{http.MethodPost}, apiKeyHandler.Revoke))

	// Pairing: start + status are JWT-gated (the dashboard owner); claim is
	// PUBLIC — the pairing code IS the credential (CORS so the agent, and the
	// dashboard SPA, can call it cross-origin).
	mux.HandleFunc("/api/v1/pair/start", protected([]string{http.MethodPost}, pairingHandler.Start))
	mux.HandleFunc("/api/v1/pair/status", protected([]string{http.MethodGet}, pairingHandler.Status))
	mux.HandleFunc("/api/v1/pair/claim", CORSHandler(MethodHandler([]string{http.MethodPost}, pairingHandler.Claim)))

	// Device flow (CLI login through the browser): start/poll are PUBLIC — the
	// caller is a terminal with no credential, and the code+secret pair is what
	// authenticates the poll. info/approve/deny are JWT-gated: the browser
	// session is the only thing that can bind an account to a pending code, and
	// the short code is guessed against a per-account count of wrong codes.
	mux.HandleFunc("/api/v1/device/start", CORSHandler(MethodHandler([]string{http.MethodPost}, deviceHandler.Start)))
	mux.HandleFunc("/api/v1/device/poll", CORSHandler(MethodHandler([]string{http.MethodPost}, deviceHandler.Poll)))
	mux.HandleFunc("/api/v1/device/info", protected([]string{http.MethodGet}, deviceHandler.Info))
	mux.HandleFunc("/api/v1/device/approve", protected([]string{http.MethodPost}, deviceHandler.Approve))
	mux.HandleFunc("/api/v1/device/deny", protected([]string{http.MethodPost}, deviceHandler.Deny))

	// Profile + settings (real, DB-backed): the name and users.timezone, which
	// only this route stores and shows (docs/contract.md).
	mux.HandleFunc("/api/v1/me", protected([]string{http.MethodGet, http.MethodPut}, userHandler.Me))

	// Custom resource types (real, DB-backed).
	mux.HandleFunc("/api/v1/resources/types", protected([]string{http.MethodPost}, resourceHandler.CreateType))

	// Connector packs (docs/contract.md) — public per-agent connect
	// guides, fetched and executed by the agent itself from the dashboard's
	// paste-prompt. No auth (they contain no secrets); {{BROKER_URL}} is
	// substituted at serve time.
	mux.HandleFunc("GET /connect/{agent}", CORSHandler(func(w http.ResponseWriter, r *http.Request) {
		slug := strings.TrimSuffix(r.PathValue("agent"), ".md")
		doc, ok := connectors.Get(slug, s.cfg.PublicBaseURL)
		if !ok {
			http.Error(w, "unknown agent — known guides: "+strings.Join(connectors.List(), ", "), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(doc))
	}))

	// OAuth 2.1 for /mcp (docs/contract.md). Metadata + register + token are
	// CORS-wrapped (browser MCP clients fetch them cross-origin); authorize is
	// a top-level browser navigation that renders the login/consent HTML, so
	// no CORS. All are public — OAuth manages its own auth.
	corsGet := func(h http.HandlerFunc) http.HandlerFunc {
		return CORSHandler(MethodHandler([]string{http.MethodGet}, h))
	}
	corsPost := func(h http.HandlerFunc) http.HandlerFunc {
		return CORSHandler(MethodHandler([]string{http.MethodPost}, h))
	}
	// RFC 9728 protected-resource metadata (root + the /mcp-suffixed path some
	// clients derive from the resource path).
	mux.HandleFunc("/.well-known/oauth-protected-resource", corsGet(oauthHandler.ProtectedResourceMetadata))
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", corsGet(oauthHandler.ProtectedResourceMetadata))
	// RFC 8414 authorization-server metadata.
	mux.HandleFunc("/.well-known/oauth-authorization-server", corsGet(oauthHandler.AuthServerMetadata))
	mux.HandleFunc("/.well-known/oauth-authorization-server/mcp", corsGet(oauthHandler.AuthServerMetadata))
	mux.HandleFunc("/oauth/register", corsPost(oauthHandler.Register))
	mux.HandleFunc("/oauth/token", corsPost(oauthHandler.Token))
	mux.HandleFunc("/oauth/authorize", MethodHandler([]string{http.MethodGet, http.MethodPost}, oauthHandler.Authorize))

	// MCP endpoint — sender's Claude (or any MCP-capable client) connects here
	// via Streamable HTTP. CORS is intentionally NOT applied: this endpoint is
	// MCP-only, not browser-facing, and the SDK manages its own session/transport.
	// The challenge wrapper checks the credential of every request. With none,
	// or a bad one, it answers 401 with a WWW-Authenticate header, so OAuth
	// clients can discover the AS and know when to refresh a token.
	mux.Handle("/mcp", mcpAuthChallenge(s.cfg.PublicBaseURL, mcpServer.Authenticate, mcpServer.HTTPHandler()))
}
