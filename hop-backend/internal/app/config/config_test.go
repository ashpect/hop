package config

import (
	"slices"
	"strings"
	"testing"
)

// loadWith runs LoadConfig in an empty folder, so no .env is read, with only
// the settings given (besides the model key it always needs).
func loadWith(t *testing.T, env map[string]string) (*Config, error) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, k := range []string{"JWT_SECRET", "JWT_EXPIRATION", "LOG_LEVEL", "ENCRYPTION_KEY", "OAUTH_SIGNING_KEY", "OAUTH_REDIRECT_HOSTS", "RULES_ENABLED", "ALLOW_PRIVATE_ENDPOINTS"} {
		t.Setenv(k, "")
	}
	t.Setenv("ANTHROPIC_API_KEY", "a-key-for-the-test")
	for k, v := range env {
		t.Setenv(k, v)
	}
	return LoadConfig()
}

// With no JWT_SECRET the server does not start: a known default would let
// anyone sign web sessions, and the OAuth key derived from it.
func TestTheServerRefusesToStartWithoutAJWTSecret(t *testing.T) {
	for _, secret := range []string{"", "   "} {
		cfg, err := loadWith(t, map[string]string{"JWT_SECRET": secret})
		if err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
			t.Errorf("JWT_SECRET %q: config %+v, error %v; want an error naming JWT_SECRET", secret, cfg, err)
		}
	}
	cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "a long random value"})
	if err != nil || cfg.JWTSecret != "a long random value" {
		t.Fatalf("with a secret: %v, %+v", err, cfg)
	}
}

// offWords maps a value of a setting that is on by default to whether it stays
// on: false, 0, off and no, in any case and with spaces around, switch it off.
// Unset, or anything else, leaves it on.
var offWords = map[string]bool{
	"false": false, "FALSE": false, " 0 ": false, "off": false, "Off": false, "no": false, "NO": false,
	"": true, "true": true, "1": true, "on": true, "yes": true,
}

// RULES_ENABLED takes the off words.
func TestRulesOffTakesTheUsualWords(t *testing.T) {
	for env, want := range offWords {
		cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "RULES_ENABLED": env})
		if err != nil {
			t.Fatalf("RULES_ENABLED %q: %v", env, err)
		}
		if cfg.RulesEnabled != want {
			t.Errorf("RULES_ENABLED %q: rules on %v, want %v", env, cfg.RulesEnabled, want)
		}
	}
}

// ALLOW_PRIVATE_ENDPOINTS takes the same words. Here off arms the SSRF guard,
// so a word it did not take would leave private addresses open. Rules stay on,
// so neither setting reads the other's name.
func TestPrivateEndpointsOffTakesTheUsualWords(t *testing.T) {
	for env, want := range offWords {
		cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "ALLOW_PRIVATE_ENDPOINTS": env})
		if err != nil {
			t.Fatalf("ALLOW_PRIVATE_ENDPOINTS %q: %v", env, err)
		}
		if cfg.AllowPrivateEndpoints != want || !cfg.RulesEnabled {
			t.Errorf("ALLOW_PRIVATE_ENDPOINTS %q: private endpoints allowed %v, want %v; rules on %v, want true", env, cfg.AllowPrivateEndpoints, want, cfg.RulesEnabled)
		}
	}
}

// OAUTH_REDIRECT_HOSTS: unset gives the hosted clients hop is made for; a list
// is trimmed and lowercased.
func TestOAuthRedirectHosts(t *testing.T) {
	for env, want := range map[string][]string{
		"":                           {"claude.ai", "claude.com", "chatgpt.com"},
		" Claude.AI , ,example.org ": {"claude.ai", "example.org"},
		"chatgpt.com":                {"chatgpt.com"},
	} {
		cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "OAUTH_REDIRECT_HOSTS": env})
		if err != nil {
			t.Fatalf("OAUTH_REDIRECT_HOSTS %q: %v", env, err)
		}
		if !slices.Equal(cfg.OAuthRedirectHosts, want) {
			t.Errorf("OAUTH_REDIRECT_HOSTS %q: %v, want %v", env, cfg.OAuthRedirectHosts, want)
		}
	}
}
