// Package device implements the CLI-to-browser login handshake ("device
// flow") that `hop init` uses to authenticate.
//
// The hole it closes: accounts made with Google have NO password by design
// (user.CreateGoogleUser stores an empty one, which no password opens), so a
// CLI that authenticates by asking for a password can never set them up. Here the CLI asks for nothing. It starts a login it cannot
// finish, prints a short code, and waits; the human approves that code in a
// browser that is already signed in — by whatever means they normally sign in
// — and the CLI's next poll claims a token that adds one device to the account
// (POST /api/v1/devices) and opens nothing else.
//
// Shape (deliberately close to internal/app/pairing, which mints an API key
// the same way): a short HOP-XXXXXX code the human reads, a 32-byte secret
// only the waiting process holds, both SHA-256 at rest, a 10-minute TTL
// enforced in SQL at touch time, and a single-use atomic claim. The pairing
// code and this one are separate tables and separate flows: pairing mints an
// agent's API key from an already-signed-in browser, device flow mints the
// token that ADDS A DEVICE for a CLI that has no credential at all.
package device

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

const (
	// codeTTL bounds the whole handshake: long enough to walk to a browser and
	// sign in, short enough that an overheard code is quickly worthless.
	codeTTL = 10 * time.Minute
	// pollInterval is the cadence the CLI is told to poll at (seconds).
	pollInterval = 5
	// codeLen is the number of random chars after the "HOP-" prefix.
	codeLen = 6
	// codeAlphabet excludes confusables (no I, L, O, 0, 1) — the same alphabet
	// pairing uses, for the same reason: a human reads this one out loud.
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	// secretBytes is the entropy of the device secret. The short code is
	// guessable by design (a human types it); the secret is what actually
	// protects the token, so a claim needs BOTH.
	secretBytes = 32
	// maxHostname matches the column width in characters; a display-only
	// string is truncated rather than refused.
	maxHostname = 120
	// wrongCodeTries and wrongCodeWindow bound the unknown codes one signed-in
	// account may send to info, approve and deny: the short code would
	// otherwise be guessed against a stranger's waiting `hop init`.
	wrongCodeTries  = 10
	wrongCodeWindow = 15 * time.Minute
)

// Sentinel errors, mapped to HTTP status by the handler.
var (
	ErrCodeInvalid = errors.New("unknown device code")                                    // 404
	ErrCodeExpired = errors.New("that device code has expired — start again")             // 410
	ErrCodeDenied  = errors.New("that sign-in was denied")                                // 403
	ErrCodeClaimed = errors.New("that device code was already used (single-use)")         // 410 on poll
	ErrNotPending  = errors.New("that device code was already approved or denied")        // 409
	ErrPending     = errors.New("waiting for approval")                                   // 202
	ErrEmptyCode   = errors.New("user_code is required")                                  // 400
	ErrEmptySecret = errors.New("device_secret is required")                              // 400
	ErrNoSession   = errors.New("device code approved, but its account no longer exists") // 500
)

// ErrTooManyCodes refuses an account that sent wrongCodeTries unknown codes
// within wrongCodeWindow (429).
var ErrTooManyCodes = errors.New("Too many wrong codes. Try again in 15 minutes.")

// SessionMinter mints the payload for an approved device. It is the
// user service — narrowed to the one method this package needs so the two stay
// decoupled (and so the tests can drive the real thing over fake repos).
type SessionMinter interface {
	AddDeviceSession(userID string) (*user.Session, error)
}

type Service struct {
	repo     repository.DeviceCodeRepository
	sessions SessionMinter
	// appBaseURL is where the human goes to approve — PUBLIC_BASE_URL, which
	// in a real deployment is the origin serving BOTH the SPA and the broker
	// (see deploy/prod/Caddyfile). Empty falls back to the request's own origin.
	appBaseURL string
	// wrongCodes counts unknown codes per signed-in account (keepWrongCode).
	wrongCodes *auth.Attempts
}

func NewService(repo repository.DeviceCodeRepository, sessions SessionMinter, publicBaseURL string) *Service {
	return &Service{
		repo:       repo,
		sessions:   sessions,
		appBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		wrongCodes: auth.NewAttempts(wrongCodeTries, wrongCodeWindow),
	}
}

// Start opens a login nobody is signed into yet. PUBLIC on purpose: this is
// the bootstrap call, made by a process holding no credential whatsoever. What
// it hands back is worth nothing until a human approves it.
//
// addr is the caller's address (auth.ClientAddr), kept for info's elsewhere.
// originFallback is the request's own scheme://host, used to build verify_url
// when PUBLIC_BASE_URL is unset (local dev).
func (s *Service) Start(hostname, addr, originFallback string) (*startResponse, error) {
	code, err := generateCode()
	if err != nil {
		return nil, fmt.Errorf("device.Service.Start: code: %w", err)
	}
	secret, err := generateSecret()
	if err != nil {
		return nil, fmt.Errorf("device.Service.Start: secret: %w", err)
	}
	hostname = cleanHostname(hostname)
	if err := s.repo.Create(uuid.New().String(), apikey.HashKey(code), apikey.HashKey(secret), hostname, addr, codeTTL); err != nil {
		return nil, fmt.Errorf("device.Service.Start: %w", err)
	}
	base := s.appBaseURL
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(originFallback), "/")
	}
	return &startResponse{
		UserCode:     code,
		DeviceSecret: secret,
		VerifyURL:    base + "/device?code=" + code,
		ExpiresIn:    int(codeTTL.Seconds()),
		Interval:     pollInterval,
	}, nil
}

// Decide binds the signed-in caller to a pending code and approves or denies
// it. The identity comes from the caller's JWT — approving is the ONLY place an
// account is attached to a device login, which is why the whole flow rests on
// the browser already being authenticated. Each call is a try on the caller's
// count of wrong codes (keepWrongCode).
func (s *Service) Decide(userID, userCode, status string) (*decideResponse, error) {
	if !s.wrongCodes.Take(userID) {
		return nil, ErrTooManyCodes
	}
	resp, err := s.decide(userID, userCode, status)
	s.keepWrongCode(userID, err)
	return resp, err
}

// keepWrongCode keeps the try Decide or Info took only when the code was not
// one hop knows (a 404); any other answer hands it back. A right code clears
// nothing: anyone can start a login and so hold one.
func (s *Service) keepWrongCode(userID string, err error) {
	if !errors.Is(err, ErrCodeInvalid) {
		s.wrongCodes.Give(userID)
	}
}

func (s *Service) decide(userID, userCode, status string) (*decideResponse, error) {
	userCode = normalizeCode(userCode)
	if userCode == "" {
		return nil, ErrEmptyCode
	}
	if status != "approved" && status != "denied" {
		return nil, fmt.Errorf("device.Service.Decide: bad status %q", status)
	}
	codeHash := apikey.HashKey(userCode)

	ok, err := s.repo.Decide(codeHash, userID, status)
	if err != nil {
		return nil, fmt.Errorf("device.Service.Decide: %w", err)
	}
	if ok {
		return &decideResponse{Status: status}, nil
	}
	// The conditional UPDATE is authoritative; re-read only to say WHY it
	// didn't fire. Note the ordering: a code someone else already approved is
	// a conflict (409), not a 404 — the second approver deserves to know the
	// login is spoken for rather than silently taking it over.
	dc, err := s.repo.GetByUserCodeHash(codeHash)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrCodeInvalid
		}
		return nil, fmt.Errorf("device.Service.Decide: %w", err)
	}
	if dc.Status != "pending" {
		return nil, ErrNotPending
	}
	// Pending but the UPDATE missed ⇒ the TTL is what stopped it. An expired
	// code is indistinguishable from an unknown one to the approver (404), per
	// the pinned contract.
	return nil, ErrCodeInvalid
}

// Poll is the waiting CLI's call: both halves of the handshake in, a token that
// adds one device out. PUBLIC — the code+secret pair IS the credential.
//
// Returns ErrPending (202) while nobody has decided yet; the claim itself is a
// single-use atomic flip, so two concurrent polls can never both walk away
// with a token.
func (s *Service) Poll(userCode, deviceSecret string) (*user.Session, error) {
	userCode = normalizeCode(userCode)
	deviceSecret = strings.TrimSpace(deviceSecret)
	if userCode == "" {
		return nil, ErrEmptyCode
	}
	if deviceSecret == "" {
		return nil, ErrEmptySecret
	}
	codeHash, secretHash := apikey.HashKey(userCode), apikey.HashKey(deviceSecret)

	// Both hashes must land on ONE row: a wrong secret reads exactly like a
	// wrong code, so polling can't be used to probe other people's codes.
	dc, err := s.repo.GetByHashes(codeHash, secretHash)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrCodeInvalid
		}
		return nil, fmt.Errorf("device.Service.Poll: %w", err)
	}
	switch {
	case dc.Status == "claimed":
		return nil, ErrCodeClaimed
	case dc.Status == "denied":
		return nil, ErrCodeDenied
	case expired(dc):
		return nil, ErrCodeExpired
	case dc.Status == "pending":
		return nil, ErrPending
	}

	userID, claimed, err := s.repo.Claim(codeHash, secretHash)
	if err != nil {
		return nil, fmt.Errorf("device.Service.Poll: claim: %w", err)
	}
	if !claimed {
		// Lost the race with a twin poll, or the TTL passed between the read
		// and the UPDATE. Either way this caller gets no token.
		if fresh, ferr := s.repo.GetByHashes(codeHash, secretHash); ferr == nil && fresh.Status == "claimed" {
			return nil, ErrCodeClaimed
		}
		return nil, ErrCodeExpired
	}
	if userID == "" {
		return nil, ErrNoSession
	}
	sess, err := s.sessions.AddDeviceSession(userID)
	if err != nil {
		// The code is spent either way — it must not be retryable after a
		// successful claim. Surface an internal error, not a pending.
		return nil, fmt.Errorf("device.Service.Poll: session: %w", err)
	}
	return sess, nil
}

// Info is the browser's pre-approval display lookup: what machine is asking,
// how long is left, and whether it asks from another network than addr, the
// caller's address. The caller is the signed-in account on the approval
// page, and each call is a try on its count of wrong codes, as on approve.
func (s *Service) Info(userID, userCode, addr string) (*infoResponse, error) {
	if !s.wrongCodes.Take(userID) {
		return nil, ErrTooManyCodes
	}
	resp, err := s.info(userCode, addr)
	s.keepWrongCode(userID, err)
	return resp, err
}

func (s *Service) info(userCode, addr string) (*infoResponse, error) {
	userCode = normalizeCode(userCode)
	if userCode == "" {
		return nil, ErrEmptyCode
	}
	dc, err := s.repo.GetByUserCodeHash(apikey.HashKey(userCode))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrCodeInvalid
		}
		return nil, fmt.Errorf("device.Service.Info: %w", err)
	}
	if expired(dc) {
		return nil, ErrCodeExpired
	}
	return &infoResponse{
		Hostname:  dc.Hostname,
		ExpiresAt: dc.ExpiresAt.UTC().Format(time.RFC3339),
		Elsewhere: elsewhere(dc.StartedFrom, addr),
	}, nil
}

// elsewhere reports whether a sign in started from one address was started on
// another network than addr is on. Two local addresses are one network: a
// server at home sees each computer there by an address of its own.
func elsewhere(startedFrom, addr string) bool {
	return startedFrom != "" && startedFrom != addr && !(local(startedFrom) && local(addr))
}

func local(addr string) bool {
	a, err := netip.ParseAddr(addr)
	return err == nil && (a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast())
}

// expired is the Go-side mirror of the SQL TTL check. The UPDATEs re-check it
// against NOW() anyway (they are what actually enforce it); this is only so a
// read path can report 410 instead of pretending the code is still live.
func expired(dc *repository.DeviceCode) bool {
	return dc.Status == "expired" || !time.Now().UTC().Before(dc.ExpiresAt)
}

// normalizeCode accepts what a human might type: stray spaces, lowercase, and
// a missing "HOP-" prefix.
func normalizeCode(raw string) string {
	code := strings.ToUpper(strings.TrimSpace(raw))
	code = strings.ReplaceAll(code, " ", "")
	if code != "" && !strings.HasPrefix(code, "HOP-") {
		code = "HOP-" + code
	}
	if code == "HOP-" {
		return ""
	}
	return code
}

func cleanHostname(raw string) string {
	h := strings.TrimSpace(raw)
	// One line, no control characters: it is rendered in a browser and read by
	// a human deciding whether to trust it.
	h = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, h)
	// Cut by character: the column counts characters, and a cut inside one
	// would be text the database refuses.
	if r := []rune(h); len(r) > maxHostname {
		h = string(r[:maxHostname])
	}
	return h
}

// generateCode returns "HOP-" + codeLen unbiased chars from codeAlphabet.
func generateCode() (string, error) {
	var b strings.Builder
	b.WriteString("HOP-")
	max := big.NewInt(int64(len(codeAlphabet)))
	for i := 0; i < codeLen; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(codeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// generateSecret returns a urlsafe, unpadded base64 encoding of secretBytes
// random bytes — the credential the polling CLI proves itself with.
func generateSecret() (string, error) {
	buf := make([]byte, secretBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
