// Package daemon implements receiver-daemon registration: an authenticated user
// registers (or re-registers) their daemon's endpoint URL and receives a freshly
// generated shared secret, shown exactly once. The secret travels as the
// X-Hop-Secret header on every dispatch (docs/daemon.md §2-3); the server keeps
// it, not a hash, because it must present it on each call. Re-registering rotates
// the secret. No LLM sits anywhere in this path.
package daemon

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// secretBytes is the entropy of a generated daemon secret. 32 bytes → 64 hex
// chars, which exactly fills the daemons.secret VARCHAR(64) column.
const secretBytes = 32

// errBadEndpoint is the single user-facing validation error; the handler maps
// it to 400. Everything else is an internal error → 500.
var errBadEndpoint = errors.New("endpoint_url must be a valid http(s) URL")

// errPrivateEndpoint fires only when the SSRF guard is armed
// (ALLOW_PRIVATE_ENDPOINTS=false, i.e. a hosted broker): registering a
// loopback/private/link-local target would let a user aim the broker's
// dispatch POSTs at internal infrastructure.
var errPrivateEndpoint = errors.New("endpoint_url points at a private/internal address — a hosted broker only dispatches to publicly reachable endpoints")

// errBadKind rejects an unknown endpoint kind at registration.
var errBadKind = errors.New(`kind must be "daemon" or "agent"`)

// The daemons columns: endpoint_url is VARCHAR(2048), and inbound_token is
// VARCHAR(512), which holds a token of up to 350 bytes once it is sealed
// (enc:v1:, then base64 of nonce, token and tag). A longer value is refused,
// not cut: a cut address or credential would not work.
const (
	maxEndpointChars = 2048
	maxInboundToken  = 300 // bytes
)

var (
	errEndpointTooLong = errors.New("endpoint_url is too long (at most 2048 characters)")
	errTokenTooLong    = errors.New("inbound_token is too long (at most 300 bytes)")
)

// Transport validation (docs/daemon.md §3.5): pull is the hop CLI's
// outbound long-poll — no endpoint to validate (and nothing for the SSRF
// guard to guard); agents are push by definition (their trigger is a URL).
var (
	errBadTransport  = errors.New(`transport must be "push" or "pull"`)
	errPullAgentOnly = errors.New(`transport "pull" is for kind "daemon" — agent registrations are push (they are reached at their trigger URL)`)
)

// Adapter-model validation errors (kind='agent', docs/daemon.md §5).
var (
	errBadAdapter    = errors.New(`adapter must be "generic", "openclaw", or "hermes"`)
	errBadMode       = errors.New(`mode must be "sync" or "async" (openclaw is async-only, hermes sync-only — omit mode for those)`)
	errTokenRequired = errors.New(`inbound_token is required for the openclaw/hermes adapters (the agent's own trigger credential: OpenClaw hooks.token / Hermes API_SERVER_KEY)`)
	errTokenNotUsed  = errors.New(`inbound_token is only for the openclaw/hermes adapters — the generic adapter authenticates with the hop-generated secret`)
)

type DaemonService struct {
	daemonRepo repository.DaemonRepository
	// users + hops back the pull-transport job routes (jobs.go): secret auth
	// resolves username → daemon row, and claims run against the hops queue.
	// requests hands out the owner's waiting asks for a notification.
	users    repository.UserRepository
	hops     repository.HopRepository
	requests repository.AccessRequestRepository
	// notify wakes parked job polls when the MCP flow queues a hop or files
	// an ask.
	notify *notifier
	// allowPrivate: whether endpoint URLs may target loopback/private ranges.
	// True for local dev (the daemon advertises a LAN IP); false on a hosted
	// broker (arms the SSRF guard in validateEndpoint).
	allowPrivate bool
}

func NewDaemonService(daemonRepo repository.DaemonRepository, users repository.UserRepository, hops repository.HopRepository,
	requests repository.AccessRequestRepository, allowPrivateEndpoints bool) *DaemonService {
	return &DaemonService{
		daemonRepo:   daemonRepo,
		users:        users,
		hops:         hops,
		requests:     requests,
		notify:       newNotifier(),
		allowPrivate: allowPrivateEndpoints,
	}
}

// Register upserts the caller's daemon endpoint and rotates in a fresh secret,
// returned to the caller once. status is "rotated" when a registration already
// existed (the old secret is now dead), "registered" on first registration.
// kind defaults to "daemon" (the hop-daemon wire contract); "agent" registers a
// bare agent webhook instead (Case A — see docs/daemon.md §5).
// For kind=agent, adapter/mode/inboundToken select the trigger flavor
// (docs/daemon.md §5); for kind=daemon they are forced to their zero
// values — a plain daemon has no adapter.
func (s *DaemonService) Register(userID, endpointURL, kind, adapter, mode, inboundToken, transport string) (*registerResponse, error) {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		kind = "daemon"
	}
	if kind != "daemon" && kind != "agent" {
		return nil, errBadKind
	}

	transport = strings.ToLower(strings.TrimSpace(transport))
	if transport == "" {
		transport = "push"
	}
	switch transport {
	case "push":
		endpointURL = strings.TrimSpace(endpointURL)
		if err := validateEndpoint(endpointURL, s.allowPrivate); err != nil {
			return nil, err
		}
	case "pull":
		// Outbound long-poll: nothing to dial, so no endpoint and no SSRF
		// surface. The daemon reaches us at GET /api/v1/daemon/jobs.
		if kind == "agent" {
			return nil, errPullAgentOnly
		}
		endpointURL = ""
	default:
		return nil, errBadTransport
	}

	adapter, mode, inboundToken, err := normalizeAdapter(kind, adapter, mode, inboundToken)
	if err != nil {
		return nil, err
	}

	// Decide registered-vs-rotated by whether a row already exists. A row that
	// cannot be read, such as a secret sealed with another ENCRYPTION_KEY, is
	// still a row, and the upsert below replaces it; a real database error
	// fails that upsert.
	status := "rotated"
	if _, err := s.daemonRepo.GetDaemonByUserID(userID); errors.Is(err, repository.ErrNotFound) {
		status = "registered"
	}

	secret, err := generateSecret()
	if err != nil {
		return nil, err
	}
	if err := s.daemonRepo.UpsertDaemon(userID, endpointURL, secret, kind, adapter, mode, inboundToken, transport); err != nil {
		return nil, err
	}
	// A poll parked with the old secret gets its 401 now, not at its next look.
	s.notify.wake(userID)
	resp := &registerResponse{EndpointURL: endpointURL, Secret: secret, Kind: kind, Transport: transport, Status: status}
	if kind == "agent" {
		resp.Adapter = adapter
		resp.Mode = mode
	}
	return resp, nil
}

// normalizeAdapter validates and defaults the adapter triple. The adapter
// dictates the mode (openclaw's /hooks/agent is fire-and-forget → async-only;
// hermes' API server answers in the response → sync-only); only generic
// honors an explicit mode. inbound_token is the agent's own credential and is
// exactly as required as the adapter's auth scheme says.
func normalizeAdapter(kind, adapter, mode, inboundToken string) (string, string, string, error) {
	adapter = strings.ToLower(strings.TrimSpace(adapter))
	mode = strings.ToLower(strings.TrimSpace(mode))
	inboundToken = strings.TrimSpace(inboundToken)

	if kind != "agent" {
		// A plain daemon has no adapter; normalize silently so re-registering
		// a daemon after an agent doesn't drag stale adapter state along.
		return "generic", "sync", "", nil
	}
	if len(inboundToken) > maxInboundToken {
		return "", "", "", errTokenTooLong
	}

	switch adapter {
	case "", "generic":
		if inboundToken != "" {
			return "", "", "", errTokenNotUsed
		}
		if mode == "" {
			mode = "sync"
		}
		if mode != "sync" && mode != "async" {
			return "", "", "", errBadMode
		}
		return "generic", mode, "", nil
	case "openclaw":
		if mode != "" && mode != "async" {
			return "", "", "", errBadMode
		}
		if inboundToken == "" {
			return "", "", "", errTokenRequired
		}
		return "openclaw", "async", inboundToken, nil
	case "hermes":
		if mode != "" && mode != "sync" {
			return "", "", "", errBadMode
		}
		if inboundToken == "" {
			return "", "", "", errTokenRequired
		}
		return "hermes", "sync", inboundToken, nil
	default:
		return "", "", "", errBadAdapter
	}
}

// Status returns the caller's current registration without the secret (the
// secret is write-once at registration; the server never reveals it again).
func (s *DaemonService) Status(userID string) (*statusResponse, error) {
	d, err := s.daemonRepo.GetDaemonByUserID(userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return &statusResponse{Registered: false}, nil
		}
		return nil, err
	}
	resp := &statusResponse{
		Registered:  true,
		EndpointURL: d.EndpointURL,
		Kind:        d.Kind,
		Transport:   d.Transport,
		LastSeen:    d.LastSeen,
		UpdatedAt:   &d.UpdatedAt,
	}
	if d.Kind == "agent" {
		resp.Adapter = d.Adapter
		resp.Mode = d.Mode
	}
	return resp, nil
}

// validateEndpoint requires an absolute http(s) URL with a host — the dispatch
// layer POSTs to "{endpoint_url}/hop", so a scheme and host are mandatory.
// With allowPrivate=false it additionally rejects targets that are obviously
// internal (SSRF guard for a hosted broker). Parse-level only: this is the
// first, friendly refusal. A hostname that *resolves* to a private IP passes
// here, and is refused when the server connects (dispatch.New).
func validateEndpoint(raw string, allowPrivate bool) error {
	if raw == "" {
		return errBadEndpoint
	}
	if utf8.RuneCountInString(raw) > maxEndpointChars {
		return errEndpointTooLong
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errBadEndpoint
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errBadEndpoint
	}
	if allowPrivate {
		return nil
	}

	// "localhost." is "localhost": a trailing dot is the DNS root.
	host := strings.TrimRight(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return errPrivateEndpoint
	}
	if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
			addr.IsLinkLocalMulticast() || addr.IsUnspecified() {
			return errPrivateEndpoint
		}
	}
	return nil
}

// generateSecret returns a cryptographically random 64-char hex secret.
func generateSecret() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
