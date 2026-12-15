// Package crypto provides authenticated encryption for the few secrets hop
// must store *reversibly* — values the server has to present back on the wire
// and therefore cannot hash: the daemon shared secret (X-Hop-Secret) and an
// agent connector's inbound_token (its own trigger credential). Everything
// else that is only ever *compared* (API keys, pairing codes, OAuth codes /
// refresh tokens) stays SHA-256-hashed and never comes through here.
//
// Scheme: AES-256-GCM with a per-value random nonce, keyed by a base64 32-byte
// master key from ENCRYPTION_KEY. Sealed values carry a version prefix so the
// format can evolve. A value without the prefix is treated as legacy plaintext
// and returned as-is — so enabling a key on an existing DB is transparent:
// old rows still read, and each rewrites encrypted. With no key configured the
// cipher is a pass-through (plaintext), which is fine for local dev; the boot
// path WARNs so a hosted broker doesn't ship keyless by accident.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// prefix tags an AES-256-GCM v1 sealed value. Its absence => legacy plaintext.
const prefix = "enc:v1:"

// Cipher seals/opens at-rest secrets. The zero-key form is a pass-through.
// Safe for concurrent use (crypto/cipher AEADs are).
type Cipher struct {
	aead cipher.AEAD // nil => pass-through (no ENCRYPTION_KEY configured)
}

// New builds a Cipher from a base64-encoded 32-byte key. An empty key yields a
// pass-through Cipher (dev). A present-but-malformed key is a hard error — a
// hosted broker that sets ENCRYPTION_KEY wrong should fail to boot, not
// silently store plaintext.
func New(base64Key string) (*Cipher, error) {
	base64Key = strings.TrimSpace(base64Key)
	if base64Key == "" {
		return &Cipher{}, nil
	}
	key, err := base64.StdEncoding.DecodeString(base64Key)
	if err != nil {
		return nil, fmt.Errorf("crypto.New: ENCRYPTION_KEY is not valid base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("crypto.New: ENCRYPTION_KEY must decode to 32 bytes for AES-256 (got %d) — generate one with: openssl rand -base64 32", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto.New: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto.New: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// Active reports whether a real key is configured (vs dev pass-through).
func (c *Cipher) Active() bool { return c.aead != nil }

// Seal encrypts a value for storage. Pass-through and empty inputs are
// returned unchanged (an empty secret carries no information to protect).
func (c *Cipher) Seal(plaintext string) (string, error) {
	if c.aead == nil || plaintext == "" {
		return plaintext, nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("crypto.Seal: nonce: %w", err)
	}
	// Seal appends the ciphertext+tag to nonce, so the nonce prefixes the blob.
	blob := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefix + base64.StdEncoding.EncodeToString(blob), nil
}

// Open reverses Seal. A value without the version prefix is legacy plaintext
// (or a pass-through-written value) and returned as-is.
func (c *Cipher) Open(stored string) (string, error) {
	if !strings.HasPrefix(stored, prefix) {
		return stored, nil // legacy plaintext / pass-through
	}
	if c.aead == nil {
		return "", errors.New("crypto.Open: value is encrypted but no ENCRYPTION_KEY is configured")
	}
	raw, err := base64.StdEncoding.DecodeString(stored[len(prefix):])
	if err != nil {
		return "", fmt.Errorf("crypto.Open: base64: %w", err)
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns {
		return "", errors.New("crypto.Open: sealed value too short")
	}
	pt, err := c.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("crypto.Open: %w", err)
	}
	return string(pt), nil
}
