package daemon

import (
	"errors"
	"testing"
)

// J-FAIL-1: with the private guard on, a name that ends in the DNS root's dot
// is the same name, so "localhost." and "127.0.0.1." are refused like
// "localhost" and "127.0.0.1". A public name with the dot still registers.
func TestATrailingDotDoesNotHideAPrivateEndpoint(t *testing.T) {
	for _, raw := range []string{
		"http://localhost./", "http://LOCALHOST.", "http://localhost..:6823/hook", "http://a.localhost./",
		"http://a.local./", "http://a.internal./", "http://127.0.0.1./", "http://10.0.0.1./",
	} {
		if err := validateEndpoint(raw, false); !errors.Is(err, errPrivateEndpoint) {
			t.Errorf("validateEndpoint(%q) = %v, want the private-address refusal", raw, err)
		}
	}
	for _, raw := range []string{"http://example.com./", "https://example.com/hook"} {
		if err := validateEndpoint(raw, false); err != nil {
			t.Errorf("validateEndpoint(%q) = %v, want nil", raw, err)
		}
	}
}
