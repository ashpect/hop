package pairing

import (
	"strings"
	"testing"
)

// A pairing code is claimed on a public route and copied into an agent, never
// typed, so it is "HOP-" and 16 characters of the alphabet: far past guessing.
func TestAPairingCodeIsSixteenCharacters(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		code, err := generateCode()
		if err != nil {
			t.Fatal(err)
		}
		body, ok := strings.CutPrefix(code, "HOP-")
		if !ok || len(body) != 16 || strings.Trim(body, codeAlphabet) != "" {
			t.Fatalf("code %q: want HOP- and 16 characters of %q", code, codeAlphabet)
		}
		if seen[code] {
			t.Fatalf("code %q came twice", code)
		}
		seen[code] = true
	}
}
