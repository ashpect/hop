package config

import (
	"os"
	"path/filepath"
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
		"HOP_FAKE_MODEL", "ANTHROPIC_MODEL", "MAX_OPEN_REQUESTS", "APP_BASE_URL", "PUBLIC_BASE_URL", "PORT", "APP_DIR",
		"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "HOP_FAKE_GOOGLE"} {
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

// The settings of docs/internals.md, part 10: with HOP_FAKE_MODEL the
// model key may be empty, the screen's model and the open requests have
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
	if cfg.FakeModel != "/tmp/fake.json" || cfg.AnthropicModel != "claude-haiku-4-5" || cfg.MaxOpen != 10 ||
		cfg.PublicBaseURL != "http://127.0.0.1:3931" || cfg.AppBaseURL != cfg.PublicBaseURL {
		t.Errorf("defaults: %+v", cfg)
	}
	cfg, err = loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "MAX_OPEN_REQUESTS": "2", "APP_BASE_URL": "http://127.0.0.1:5191/"})
	if err != nil || cfg.MaxOpen != 2 || cfg.AppBaseURL != "http://127.0.0.1:5191" {
		t.Errorf("set: %v %+v", err, cfg)
	}
	for _, v := range []string{"ten", "0", "301", "2.5"} {
		if _, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "MAX_OPEN_REQUESTS": v}); err == nil || !strings.Contains(err.Error(), "MAX_OPEN_REQUESTS") {
			t.Errorf("MAX_OPEN_REQUESTS=%s: %v, want an error naming it", v, err)
		}
	}
}

// APP_DIR: a folder that holds the app is served. One with no index.html
// stops the start. Unset, with no folder app next to the binary, as in a test,
// there is no app and the server answers as before.
func TestAppDir(t *testing.T) {
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "index.html"), []byte("<title>hop</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "APP_DIR": " " + app + " "}); err != nil || cfg.AppDir != app {
		t.Errorf("APP_DIR with the app: %v, %+v", err, cfg)
	}
	if _, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "APP_DIR": t.TempDir()}); err == nil || !strings.Contains(err.Error(), "APP_DIR") {
		t.Errorf("APP_DIR with no index.html: %v, want an error naming APP_DIR", err)
	}
	if cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret"}); err != nil || cfg.AppDir != "" {
		t.Errorf("no APP_DIR and no app next to the binary: %v, %+v", err, cfg)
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

// HOP_FAKE_GOOGLE takes only an address on this computer, with a port and
// nothing after it but one "/", which is cut. Anything else stops the start
// (contract, part 6, row 9).
func TestFakeGoogleMustBeOnThisComputer(t *testing.T) {
	const why = "HOP_FAKE_GOOGLE must be an address on this computer, such as http://127.0.0.1:4100 (it points Google sign in at a stand-in, for tests only)"
	for _, bad := range []string{
		"http://example.com:80", "http://10.0.0.5:4000", "http://127.0.0.1.evil.example:80",
		"http://127.0.0.1:4100/token", "http://127.0.0.1:4100/a/", "http://127.0.0.1", "http://localhost",
		"ftp://127.0.0.1:4100", "127.0.0.1:4100", "http://user@127.0.0.1:4100", "http://127.0.0.1:4100?x=1",
		"http://127.0.0.1:4100?", "http://127.0.0.1:4100#x", "http://127.0.0.1:4100#", "HTTP://127.0.0.1:4100",
		"http://LOCALHOST:4100", "http://[::2]:4100", "http://127.0.0.2:4100", "http://0.0.0.0:4100",
	} {
		cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "HOP_FAKE_GOOGLE": bad})
		if err == nil || err.Error() != why {
			t.Errorf("HOP_FAKE_GOOGLE %q: %+v, %v; want the start stopped", bad, cfg, err)
		}
	}
	for raw, want := range map[string]string{
		"": "", "http://127.0.0.1:4100": "http://127.0.0.1:4100", "http://127.0.0.1:4100/": "http://127.0.0.1:4100",
		" https://localhost:4433 ": "https://localhost:4433", "http://[::1]:4100": "http://[::1]:4100",
	} {
		cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret", "HOP_FAKE_GOOGLE": raw})
		if err != nil || cfg.FakeGoogle != want {
			t.Errorf("HOP_FAKE_GOOGLE %q: %v, %+v; want %q", raw, err, cfg, want)
		}
	}
}

// Google sign in is on only with both settings, each trimmed; the stand-in
// alone does not turn it on.
func TestGoogleSettings(t *testing.T) {
	for _, c := range []struct {
		id, secret, fake string
		on               bool
	}{
		{" client ", " secret ", "", true},
		{"client", "", "", false},
		{"", "secret", "", false},
		{"  ", "secret", "", false},
		{"", "", "http://127.0.0.1:4100", false},
		{"client", "secret", "http://127.0.0.1:4100", true},
	} {
		cfg, err := loadWith(t, map[string]string{"JWT_SECRET": "x-secret",
			"GOOGLE_CLIENT_ID": c.id, "GOOGLE_CLIENT_SECRET": c.secret, "HOP_FAKE_GOOGLE": c.fake})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.GoogleOn() != c.on || cfg.GoogleClientID != strings.TrimSpace(c.id) || cfg.GoogleClientSecret != strings.TrimSpace(c.secret) {
			t.Errorf("%+v: on %v, id %q, secret %q", c, cfg.GoogleOn(), cfg.GoogleClientID, cfg.GoogleClientSecret)
		}
	}
}
