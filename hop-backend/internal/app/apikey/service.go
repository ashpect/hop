// Package apikey issues and manages per-user API keys for the /mcp connection
// (hop "personal access tokens"). A key is shown once at creation; the server
// stores only its SHA-256 hash plus a short display prefix. The sender's MCP
// client presents it as `Authorization: Bearer <key>`, and the MCP layer
// authenticates it via HashKey + ApiKeyRepository.GetActiveByKeyHash. No LLM
// sits anywhere in this path.
package apikey

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

const (
	// keyPrefix tags every hop key so a leaked secret is greppable.
	keyPrefix = "hop_"
	// randomBytes is the entropy after the prefix (32 bytes -> 64 hex chars).
	randomBytes = 32
	// prefixShown is how much of the full key we keep for display, e.g.
	// "hop_3f9a2b1c" — enough to recognize a key, useless as a secret.
	prefixShown = 12
)

// The user-facing validation errors (→ 400); everything else is internal
// (→ 500). ErrLabelTooLong is exported for the pairing claim, which makes a
// key with the agent's label.
var (
	errBadRequest   = errors.New("id is required")
	ErrLabelTooLong = errors.New("label must be at most 100 characters")
)

type ApiKeyService struct {
	keyRepo repository.ApiKeyRepository
}

func NewApiKeyService(keyRepo repository.ApiKeyRepository) *ApiKeyService {
	return &ApiKeyService{keyRepo: keyRepo}
}

// HashKey returns the SHA-256 hex of a full key — the only form persisted or
// compared. Exported so the /mcp auth path hashes presented keys identically.
func HashKey(fullKey string) string {
	sum := sha256.Sum256([]byte(fullKey))
	return hex.EncodeToString(sum[:])
}

// NewKey makes a key for the user without storing it: the row to store and
// the full key, to show once. Create stores it at once; a pairing claim
// stores it with the claim, so a claim that loses makes no key.
func NewKey(userID, label string) (*db.APIKey, string, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 100 { // the column's width
		return nil, "", ErrLabelTooLong
	}
	fullKey, err := generateKey()
	if err != nil {
		return nil, "", err
	}
	return &db.APIKey{
		ID:      uuid.New().String(),
		UserID:  userID,
		KeyHash: HashKey(fullKey),
		Prefix:  fullKey[:prefixShown],
		Label:   label,
	}, fullKey, nil
}

// Create mints a new key for the user and returns the full key ONCE. deviceID
// is the device whose credential asked for it, "" for a web session: removing
// that device revokes the key.
func (s *ApiKeyService) Create(userID, deviceID, label string) (*createKeyResponse, error) {
	rec, fullKey, err := NewKey(userID, label)
	if err != nil {
		return nil, err
	}
	rec.DeviceID = deviceID
	if err := s.keyRepo.Create(rec); err != nil {
		return nil, err
	}
	return &createKeyResponse{ID: rec.ID, Key: fullKey, Prefix: rec.Prefix, Label: rec.Label}, nil
}

// List returns the caller's keys — prefix/label/timestamps only, never the key.
func (s *ApiKeyService) List(userID string) ([]keyView, error) {
	keys, err := s.keyRepo.ListByUser(userID)
	if err != nil {
		return nil, err
	}
	views := make([]keyView, 0, len(keys))
	for _, k := range keys {
		views = append(views, keyView{
			ID:         k.ID,
			Prefix:     k.Prefix,
			Label:      k.Label,
			CreatedAt:  k.CreatedAt,
			LastUsedAt: k.LastUsedAt,
			Revoked:    k.RevokedAt != nil,
		})
	}
	return views, nil
}

// Revoke kills one of the caller's keys, also one revoked already.
// repository.ErrNotFound when the caller has no such key.
func (s *ApiKeyService) Revoke(userID, id string) error {
	if strings.TrimSpace(id) == "" {
		return errBadRequest
	}
	return s.keyRepo.Revoke(id, userID)
}

func generateKey() (string, error) {
	b := make([]byte, randomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return keyPrefix + hex.EncodeToString(b), nil
}
