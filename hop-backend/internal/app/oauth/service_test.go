package oauth

import "testing"

// security-2: a host is compared as plain ASCII. Go lowercases the Turkish
// dotted I (U+0130) to "i", so "mİstral.ai" once passed as "mistral.ai", while
// a browser sends the code to another domain. A host with any other letter is
// refused, written out or percent-encoded. ASCII case still does not matter.
func TestARedirectHostMustBePlainASCII(t *testing.T) {
	s := &Service{redirectHosts: []string{"mistral.ai", "claude.ai"}}
	for uri, want := range map[string]bool{
		"https://mistral.ai/cb":          true,
		"https://MISTRAL.AI/cb":          true,
		"https://mİstral.ai/cb":          false,
		"https://m%C4%B0stral.ai/cb":     false,
		"https://claude.aİ/cb":           false,
		"http://localhost:6274/callback": true,
	} {
		if got := s.allowedRedirect(uri); got != want {
			t.Errorf("allowedRedirect(%q) = %v, want %v", uri, got, want)
		}
	}
}
