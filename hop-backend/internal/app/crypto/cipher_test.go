package crypto

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func freshKey(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func TestRoundTrip(t *testing.T) {
	c, err := New(freshKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !c.Active() {
		t.Fatal("expected an active cipher")
	}
	for _, pt := range []string{"", "s3cr3t", "hop-inbound-token-with-emoji-🔒", strings.Repeat("x", 500)} {
		sealed, err := c.Seal(pt)
		if err != nil {
			t.Fatalf("Seal(%q): %v", pt, err)
		}
		if pt != "" && sealed == pt {
			t.Fatalf("Seal(%q) returned plaintext", pt)
		}
		got, err := c.Open(sealed)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		if got != pt {
			t.Fatalf("round trip: got %q want %q", got, pt)
		}
	}
}

func TestPassthroughNoKey(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatalf("New(\"\"): %v", err)
	}
	if c.Active() {
		t.Fatal("no key should be a pass-through")
	}
	sealed, _ := c.Seal("plain")
	if sealed != "plain" {
		t.Fatalf("pass-through Seal changed the value: %q", sealed)
	}
	got, _ := c.Open("plain")
	if got != "plain" {
		t.Fatalf("pass-through Open changed the value: %q", got)
	}
}

func TestLegacyPlaintextReadsUnderKey(t *testing.T) {
	// A row written before ENCRYPTION_KEY was set has no prefix and must still
	// read once a key is configured (transparent migration).
	c, _ := New(freshKey(t))
	got, err := c.Open("legacy-plaintext-secret")
	if err != nil {
		t.Fatalf("Open(legacy): %v", err)
	}
	if got != "legacy-plaintext-secret" {
		t.Fatalf("legacy read: got %q", got)
	}
}

func TestTamperAndWrongKeyFail(t *testing.T) {
	c1, _ := New(freshKey(t))
	sealed, _ := c1.Seal("secret")

	// Wrong key can't open it.
	c2, _ := New(freshKey(t))
	if _, err := c2.Open(sealed); err == nil {
		t.Fatal("wrong key opened the ciphertext")
	}

	// A flipped byte in the body fails the GCM tag.
	tampered := sealed[:len(sealed)-1] + string([]byte{sealed[len(sealed)-1] ^ 1})
	if _, err := c1.Open(tampered); err == nil {
		t.Fatal("tampered ciphertext opened")
	}

	// Encrypted value but no key configured => explicit error, never plaintext.
	if _, err := (&Cipher{}).Open(sealed); err == nil {
		t.Fatal("pass-through opened an encrypted value")
	}
}

func TestBadKeyRejected(t *testing.T) {
	if _, err := New("not-base64!!!"); err == nil {
		t.Fatal("malformed base64 key accepted")
	}
	if _, err := New(base64.StdEncoding.EncodeToString([]byte("too-short"))); err == nil {
		t.Fatal("short key accepted")
	}
}
