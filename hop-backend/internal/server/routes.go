// internal/server/routes.go
package server

import (
	"net/http"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/client"
	"github.com/conscience-ai/netlayer/internal/app/connection"
	"github.com/conscience-ai/netlayer/internal/app/device"
	"github.com/conscience-ai/netlayer/internal/app/devices"
	"github.com/conscience-ai/netlayer/internal/app/fakemodel"
	"github.com/conscience-ai/netlayer/internal/app/google"
	"github.com/conscience-ai/netlayer/internal/app/grants"
	"github.com/conscience-ai/netlayer/internal/app/llm"
	"github.com/conscience-ai/netlayer/internal/app/mcp"
	"github.com/conscience-ai/netlayer/internal/app/oauth"
	"github.com/conscience-ai/netlayer/internal/app/proposals"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/resources"
	"github.com/conscience-ai/netlayer/internal/app/rules"
	"github.com/conscience-ai/netlayer/internal/app/screen"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// registerRoutes builds every repository, service and handler and registers
// every route (docs/internals.md, parts 3 to 5).
func (s *Server) registerRoutes() {
	// Repositories
	userRepo := repository.NewUserRepository(s.DB)
	connectionRepo := repository.NewConnectionRepository(s.DB)
	apiKeyRepo := repository.NewApiKeyRepository(s.DB)
	ruleRepo := repository.NewRuleRepository(s.DB)
	deviceRepo := repository.NewDeviceRepository(s.DB)
	resourceRepo := repository.NewResourceRepository(s.DB)
	grantRepo := repository.NewGrantRepository(s.DB)
	requestRepo := repository.NewRequestRepository(s.DB)
	proposalRepo := repository.NewProposalRepository(s.DB)

	// Accounts and sign in.
	userService := user.NewUserService(userRepo, s.cfg.JWTSecret, s.cfg.JWTExpiration, s.cfg.MaxOpen)
	userHandler := user.NewUserHandler(userService)

	// Google sign in, run by this server (internal/app/google): on only with
	// GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET; HOP_FAKE_GOOGLE points it at
	// a stand-in in tests.
	googleHandler := google.NewHandler(google.Config{
		ClientID: s.cfg.GoogleClientID, ClientSecret: s.cfg.GoogleClientSecret,
		PublicBaseURL: s.cfg.PublicBaseURL, FakeGoogle: s.cfg.FakeGoogle, JWTSecret: s.cfg.JWTSecret,
	}, userService)

	// The free-text screen (decisions 1 and 23) and the rule conversation's
	// model (RULES_MODEL): Claude, or both from the fake model's script with
	// HOP_FAKE_MODEL (main.go checked that it loads).
	var scr screen.Screener = llm.NewAnthropicScreener(s.cfg.AnthropicAPIKey, s.cfg.AnthropicModel)
	var ruleModel rules.Model = llm.NewAnthropicRuleModel(s.cfg.AnthropicAPIKey, s.cfg.RulesModel)
	if s.cfg.FakeModel != "" {
		fake, err := fakemodel.Load(s.cfg.FakeModel)
		if err != nil {
			panic(err)
		}
		scr, ruleModel = fake, fake
	}

	// Requests: every decision, Allow and Deny, the log, the run hand-off.
	requestService := requests.NewService(userRepo, connectionRepo, resourceRepo, requestRepo, scr, requests.Config{
		RulesEnabled: s.cfg.RulesEnabled, MaxOpen: s.cfg.MaxOpen, PublicBaseURL: s.cfg.PublicBaseURL,
		LinkKey: []byte(s.cfg.JWTSecret)})
	requestHandler := requests.NewHandler(requestService, proposalRepo)
	s.requests = requestService
	startJanitor(requestService)

	connectionHandler := connection.NewHandler(connection.NewService(userRepo, connectionRepo, grantRepo))
	grantHandler := grants.NewHandler(grantRepo, userRepo)
	resourceHandler := resources.NewHandler(resourceRepo, proposalRepo)
	deviceHandler := devices.NewHandler(deviceRepo)
	clientHandler := client.NewHandler(userRepo, deviceRepo, resourceRepo, requestRepo, requestService.Hub)
	// Custom resources an agent on a device drafts: the device sends them and
	// asks how they were answered; the owner answers on any device or the web.
	proposalHandler := proposals.NewHandler(proposalRepo, resourceRepo)

	// Rules: the owner's answers given in advance, and the conversation that
	// creates them. Accept answers the requests that wait at once (04 open
	// point 3). RULES_ENABLED=false turns these off and skips the rule step
	// of every request.
	ruleConversations := rules.NewConversations(repository.NewRuleConversationRepository(s.DB), connectionRepo, resourceRepo,
		ruleRepo, grantRepo, requestService, ruleModel)
	rulesHandler := rules.NewHandler(rules.NewService(ruleRepo), ruleConversations, s.cfg.RulesEnabled)

	// Per-user API keys for /mcp. The client makes Claude Code's with its
	// device credential.
	apiKeyHandler := apikey.NewApiKeyHandler(apikey.NewApiKeyService(apiKeyRepo))

	// The device sign-in (internal/app/device): how a client signs in. Its
	// verify_url points at the app (APP_BASE_URL).
	deviceCodeHandler := device.NewHandler(device.NewService(repository.NewDeviceCodeRepository(s.DB), userService, s.cfg.AppBaseURL))

	// OAuth 2.1 for /mcp: hop is both the authorization server and the
	// resource server. An agent that signs in with it is a web agent.
	webAgentRepo := repository.NewWebAgentRepository(s.DB)
	oauthService := oauth.NewService(repository.NewOAuthRepository(s.DB), webAgentRepo, s.cfg.PublicBaseURL, s.cfg.AppBaseURL, s.cfg.OAuthSigningKey, s.cfg.OAuthRedirectHosts)
	oauthHandler := oauth.NewHandler(oauthService)
	oauthVerifier := oauth.NewVerifier(s.cfg.OAuthSigningKey, oauthService.Resource())

	// The asker's MCP tools.
	mcpServer := mcp.New(mcp.Deps{
		Users:          userRepo,
		Connections:    connectionRepo,
		Resources:      resourceRepo,
		APIKeys:        apiKeyRepo,
		Requests:       requestService,
		DevTrustHeader: s.cfg.DevTrustHeader,
		OAuth:          oauthVerifier,
		WebAgents:      webAgentRepo,
	})

	mux := s.mux

	// Every path no route below takes. With the app (APP_DIR), a GET outside
	// the server's own paths gets the app; the rest answers as before.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.AppDir != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) && !serverPath(r.URL.Path) {
			serveApp(w, r, s.cfg.AppDir)
			return
		}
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

	// Public: these make the credential, so they take none.
	mux.HandleFunc("/api/v1/register", CORSHandler(MethodHandler([]string{http.MethodPost}, limitAddress(userHandler.CreateUser))))
	mux.HandleFunc("/api/v1/login", CORSHandler(MethodHandler([]string{http.MethodPost}, userHandler.LoginUser)))
	// Google sign in. Only "is it on" is CORS, so Hop.app's page can ask from
	// the door's address; the other three are the browser's own, on this
	// server's address, with its cookie.
	mux.HandleFunc("/api/v1/auth/google", CORSHandler(MethodHandler([]string{http.MethodGet}, googleHandler.Status)))
	mux.HandleFunc("/api/v1/auth/google/start", MethodHandler([]string{http.MethodGet}, googleHandler.Start))
	mux.HandleFunc("/api/v1/auth/google/callback", MethodHandler([]string{http.MethodGet}, googleHandler.Callback))
	mux.HandleFunc("/api/v1/auth/google/swap", MethodHandler([]string{http.MethodPost}, googleHandler.Swap))

	// The owner's API (part 3): a web session or a device credential, which
	// acts as its owner. The caller always comes from the credential.
	// Order: CORS outermost so preflight OPTIONS needs no token; then Auth;
	// then Method.
	secret := s.cfg.JWTSecret
	protected := func(methods []string, h http.HandlerFunc) http.HandlerFunc {
		return CORSHandler(AuthHandler(secret, deviceRepo, MethodHandler(methods, h)))
	}
	get, post := []string{http.MethodGet}, []string{http.MethodPost}
	mux.HandleFunc("/api/v1/me", protected([]string{http.MethodGet, http.MethodPut}, userHandler.Me))
	mux.HandleFunc("/api/v1/getUserByUsername", protected(post, connectionHandler.Lookup))
	mux.HandleFunc("/api/v1/connections", protected(get, connectionHandler.List))
	mux.HandleFunc("/api/v1/connections/request", protected(post, connectionHandler.Request))
	mux.HandleFunc("/api/v1/connections/accept", protected(post, connectionHandler.Accept))
	mux.HandleFunc("/api/v1/connections/decline", protected(post, connectionHandler.Decline))
	mux.HandleFunc("/api/v1/connections/remove", protected(post, connectionHandler.Remove))
	mux.HandleFunc("/api/v1/connections/revoke-everything", protected(post, connectionHandler.RevokeEverything))
	mux.HandleFunc("/api/v1/requests", protected(get, requestHandler.Waiting))
	mux.HandleFunc("/api/v1/requests/decide", protected(post, requestHandler.Decide))
	mux.HandleFunc("/api/v1/activity", protected(get, requestHandler.Activity))
	mux.HandleFunc("/api/v1/grants", protected(get, grantHandler.List))
	mux.HandleFunc("/api/v1/grants/revoke", protected(post, grantHandler.Revoke))
	mux.HandleFunc("/api/v1/resources", protected(get, resourceHandler.List))
	mux.HandleFunc("/api/v1/resources/switch", protected(post, resourceHandler.Switch))
	mux.HandleFunc("/api/v1/devices", protected(get, deviceHandler.Devices))
	mux.HandleFunc("POST /api/v1/devices", CORSHandler(AddDeviceHandler(secret, deviceRepo, deviceHandler.Devices)))
	mux.HandleFunc("/api/v1/devices/rename", protected(post, deviceHandler.Rename))
	mux.HandleFunc("/api/v1/devices/switch", protected(post, deviceHandler.Switch))
	mux.HandleFunc("/api/v1/devices/remove", protected(post, deviceHandler.Remove))
	mux.HandleFunc("/api/v1/rules", protected(get, rulesHandler.List))
	mux.HandleFunc("/api/v1/rules/detail", protected(get, rulesHandler.Detail))
	mux.HandleFunc("/api/v1/rules/revoke", protected(post, rulesHandler.Revoke))
	mux.HandleFunc("/api/v1/rules/conversation", protected(get, rulesHandler.Conversation))
	mux.HandleFunc("/api/v1/rules/conversation/message", protected(post, rulesHandler.Message))
	mux.HandleFunc("/api/v1/rules/conversation/accept", protected(post, rulesHandler.Accept))
	mux.HandleFunc("/api/v1/rules/conversation/edit", protected(post, rulesHandler.Edit))
	mux.HandleFunc("/api/v1/rules/conversation/close", protected(post, rulesHandler.Close))
	mux.HandleFunc("/api/v1/keys", protected([]string{http.MethodGet, http.MethodPost}, apiKeyHandler.Keys))
	mux.HandleFunc("/api/v1/keys/revoke", protected(post, apiKeyHandler.Revoke))
	mux.HandleFunc("/api/v1/web-agents", protected(get, oauthHandler.WebAgents))
	mux.HandleFunc("/api/v1/web-agents/disconnect", protected(post, oauthHandler.Disconnect))
	mux.HandleFunc("/api/v1/proposals/detail", protected(get, proposalHandler.Detail))
	mux.HandleFunc("/api/v1/proposals/decide", protected(post, proposalHandler.Decide))

	// The device sign-in: start and poll are public, the terminal has no
	// credential yet; info, approve and deny need the signed-in browser.
	// No CORS: a page could start one from the owner's own browser, and read its secret.
	mux.HandleFunc("/api/v1/device/start", MethodHandler(post, limitAddress(deviceCodeHandler.Start)))
	mux.HandleFunc("/api/v1/device/poll", CORSHandler(MethodHandler(post, deviceCodeHandler.Poll)))
	mux.HandleFunc("/api/v1/device/info", protected(get, deviceCodeHandler.Info))
	mux.HandleFunc("/api/v1/device/approve", protected(post, deviceCodeHandler.Approve))
	mux.HandleFunc("/api/v1/device/deny", protected(post, deviceCodeHandler.Deny))

	// The app's page /allow, where /oauth/authorize sends the browser. Allow
	// and Deny take a web session only (the handler refuses a device).
	mux.HandleFunc("/api/v1/oauth/request", protected(get, oauthHandler.RequestInfo))
	mux.HandleFunc("/api/v1/oauth/allow", protected(post, oauthHandler.Allow))
	mux.HandleFunc("/api/v1/oauth/deny", protected(post, oauthHandler.Deny))

	// The asker's download (3.11): the token is the credential. No CORS.
	mux.HandleFunc("GET /api/v1/results/{token}", requestHandler.Download)

	// The client's API (part 4): a device credential only. No CORS: a
	// device calls from its own process, never from a page.
	device := func(methods []string, h http.HandlerFunc) http.HandlerFunc {
		return DeviceHandler(secret, deviceRepo, MethodHandler(methods, h))
	}
	mux.HandleFunc("/api/v1/client/me", device(get, clientHandler.Me))
	mux.HandleFunc("/api/v1/client/resources", device([]string{http.MethodPut}, clientHandler.Resources))
	mux.HandleFunc("/api/v1/client/agents", device([]string{http.MethodPut}, clientHandler.Agents))
	mux.HandleFunc("/api/v1/client/work", device(get, clientHandler.Work))
	mux.HandleFunc("POST /api/v1/client/results/{request_id}", device(post, clientHandler.Result))
	mux.HandleFunc("/api/v1/client/signout", device(post, clientHandler.SignOut))
	mux.HandleFunc("GET /api/v1/client/proposals", device(get, proposalHandler.States))
	mux.HandleFunc("POST /api/v1/client/proposals", device(post, proposalHandler.Propose))

	// OAuth 2.1 for /mcp. Metadata, register and token are CORS-wrapped
	// (browser MCP clients fetch them cross-origin); authorize is where a
	// client sends the browser itself, so no CORS.
	mux.HandleFunc("/.well-known/oauth-protected-resource", CORSHandler(MethodHandler(get, oauthHandler.ProtectedResourceMetadata)))
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", CORSHandler(MethodHandler(get, oauthHandler.ProtectedResourceMetadata)))
	mux.HandleFunc("/.well-known/oauth-authorization-server", CORSHandler(MethodHandler(get, oauthHandler.AuthServerMetadata)))
	mux.HandleFunc("/.well-known/oauth-authorization-server/mcp", CORSHandler(MethodHandler(get, oauthHandler.AuthServerMetadata)))
	mux.HandleFunc("/oauth/register", CORSHandler(MethodHandler(post, limitAddress(oauthHandler.Register))))
	mux.HandleFunc("/oauth/token", CORSHandler(MethodHandler(post, oauthHandler.Token)))
	mux.HandleFunc("/oauth/authorize", MethodHandler(get, limitAddress(oauthHandler.Authorize)))

	// What a person's agent reads to connect itself.
	mux.HandleFunc("/connect.txt", CORSHandler(MethodHandler([]string{http.MethodGet, http.MethodHead}, oauthHandler.ConnectText)))

	// MCP: the asker's agent connects here over Streamable HTTP. No CORS. The
	// gate answers a request with no good credential 401 with a
	// WWW-Authenticate header, so OAuth clients find the authorization server.
	mux.Handle("/mcp", mcpAuthChallenge(s.cfg.PublicBaseURL, mcpServer.Authenticate, mcpServer.HTTPHandler()))
}
