// Package pairing implements the device-flow-style connect handshake
// (docs/contract.md). Instead of embedding a raw hop_ API key in the
// paste-prompt (where it transits the agent's context/logs), the dashboard
// mints a short-lived, single-use pairing code; the connecting agent exchanges
// it at POST /api/v1/pair/claim for a freshly minted key of its own. The code
// grants exactly one thing — "mint one API key for this user" — and expires
// fast, so a leaked code's blast radius is one revocable key the owner can see.
package pairing

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

const (
	// codeTTL bounds a pairing code's life — long enough to paste and follow
	// a connect guide, short enough that a leaked code is quickly dead.
	codeTTL = 15 * time.Minute
	// codeLen is the number of random chars after the "HOP-" prefix. The
	// claim route is public and the code is copied into an agent, never typed,
	// so it is long: 31^16 ≈ 7e23 codes, past any guessing.
	codeLen = 16
	// codeAlphabet excludes confusables (no I, L, O, 0, 1) so a human can
	// still read it.
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

// Sentinel errors mapped to HTTP status by the handler.
var (
	ErrCodeInvalid = errors.New("unknown pairing code")                       // 404
	ErrCodeExpired = errors.New("pairing code has expired — mint a new one")  // 410
	ErrCodeClaimed = errors.New("pairing code was already used (single-use)") // 409
	ErrEmptyCode   = errors.New("code is required")                           // 400
)

type Service struct {
	repo   repository.PairingRepository
	mcpURL string // PUBLIC_BASE_URL + "/mcp", returned to the claiming agent
}

func NewService(repo repository.PairingRepository, publicBaseURL string) *Service {
	return &Service{repo: repo, mcpURL: strings.TrimRight(publicBaseURL, "/") + "/mcp"}
}

// Start mints a pairing code for the logged-in user and stores only its hash.
func (s *Service) Start(userID string) (*startResponse, error) {
	code, err := generateCode()
	if err != nil {
		return nil, err
	}
	id := uuid.New().String()
	if err := s.repo.Create(id, userID, apikey.HashKey(code), codeTTL); err != nil {
		return nil, err
	}
	return &startResponse{
		ID:        id,
		Code:      code,
		ExpiresIn: int(codeTTL.Seconds()),
	}, nil
}

// Claim exchanges a code for a fresh API key. The single-use guarantee is the
// repository's conditional UPDATE, and the key is stored in the same
// transaction, so a claim that loses the race makes no key at all.
func (s *Service) Claim(code, label string) (*claimResponse, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil, ErrEmptyCode
	}
	codeHash := apikey.HashKey(code)

	// Classify up front for a clear error; the UPDATE below is authoritative.
	pc, err := s.repo.GetByHash(codeHash)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrCodeInvalid
		}
		return nil, err
	}
	if pc.Status == "claimed" {
		return nil, ErrCodeClaimed
	}
	if pc.Status != "pending" || time.Now().UTC().After(pc.ExpiresAt) {
		return nil, ErrCodeExpired
	}

	if strings.TrimSpace(label) == "" {
		label = "agent (paired)"
	}
	key, fullKey, err := apikey.NewKey(pc.UserID, label)
	if err != nil {
		return nil, err
	}

	claimed, err := s.repo.Claim(codeHash, key)
	if err != nil {
		return nil, err
	}
	if !claimed {
		// Lost the race (claimed or expired between the check and the UPDATE):
		// report the real reason.
		if fresh, ferr := s.repo.GetByHash(codeHash); ferr == nil && fresh.Status == "claimed" {
			return nil, ErrCodeClaimed
		}
		return nil, ErrCodeExpired
	}

	return &claimResponse{Key: fullKey, Prefix: key.Prefix, MCPURL: s.mcpURL}, nil
}

// Status lets the dashboard poll a code it started (→ "connected ✓" UX).
func (s *Service) Status(userID, id string) (*statusResponse, error) {
	pc, err := s.repo.GetByID(id, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrCodeInvalid
		}
		return nil, err
	}
	status := pc.Status
	if status == "pending" && time.Now().UTC().After(pc.ExpiresAt) {
		status = "expired"
	}
	return &statusResponse{Status: status, Claimed: pc.Status == "claimed"}, nil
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
