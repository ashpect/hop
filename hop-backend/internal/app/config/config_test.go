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
	for _, k := range []string{"JWT_SECRET", "JWT_EXPIRATION", "LOG_LEVEL", "OAUTH_SIGNING_KEY", "OAUTH_REDIRECT_HOSTS", "RULES_ENABLED",
		"HOP_FAKE_MODEL", "ANTHROPIC_MODEL", "ASK_BUDGET_PER_WEEK", "APP_BASE_URL", "PUBLIC_BASE_URL", "PORT"} {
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

// The settings of impl/21-contract.md, part 10: with HOP_FAKE_MODEL the
// model key may be empty, the screen's model and the question budget have
// their defaults, and APP_BASE_URL falls back to PUBLIC_BASE_URL.
func TestVersionOneSettings(t *testing.T) {
	cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "ANTHROPIC_API_KEY": ""})
	if err == nil {
		t.Fatalf("no key and no fake model: %+v, want an error", cfg)
	}
	cfg, err = loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "ANTHROPIC_API_KEY": "", "HOP_FAKE_MODEL": "/tmp/fake.json", "PORT": "3931"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FakeModel != "/tmp/fake.json" || cfg.AnthropicModel != "claude-haiku-4-5" || cfg.AskBudget != 10 ||
		cfg.PublicBaseURL != "http://127.0.0.1:3931" || cfg.AppBaseURL != cfg.PublicBaseURL {
		t.Errorf("defaults: %+v", cfg)
	}
	cfg, err = loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "ASK_BUDGET_PER_WEEK": "2", "APP_BASE_URL": "http://127.0.0.1:5191/"})
	if err != nil || cfg.AskBudget != 2 || cfg.AppBaseURL != "http://127.0.0.1:5191" {
		t.Errorf("set: %v %+v", err, cfg)
	}
	if _, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "ASK_BUDGET_PER_WEEK": "ten"}); err == nil {
		t.Error("ASK_BUDGET_PER_WEEK=ten was taken")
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
