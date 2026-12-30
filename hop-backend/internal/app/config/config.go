package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all configuration for the application
// TODO : Break into multiple configs later on (userconfig, DB config etc)
type Config struct {
	Port            string
	AnthropicAPIKey string
	AnthropicModel  string // ANTHROPIC_MODEL: the free-text screen's model, default claude-haiku-4-5
	RulesModel      string // RULES_MODEL: the rule conversation's model, default claude-haiku-5-5
	TracesEndpoint  string // OTEL_EXPORTER_OTLP_TRACES_ENDPOINT: Phoenix's full /v1/traces address; empty turns tracing off
	DBHost          string
	DBPort          string
	DBUser          string
	DBPassword      string
	DBName          string
	JWTSecret       string
	JWTExpiration   time.Duration
	LogLevel        slog.Level // LOG_LEVEL: debug|info|warn|error (slog's standard level enum); default info
	// DevTrustHeader (DEV_TRUST_HEADER=true): when set, /mcp falls back to
	// trusting the bare X-Hop-Sender username if no API key is presented. For
	// local single-machine testing ONLY — never on a shared/exposed broker.
	DevTrustHeader bool
	// TrustForwardedFor (TRUST_X_FORWARDED_FOR=true): a front door, such as
	// Caddy, is the only way to this server and writes the caller's address
	// last in X-Forwarded-For, so what goes by the caller's address takes it
	// (auth.ClientAddr). Unset, the header is the caller's own text,
	// and the server drops it.
	TrustForwardedFor bool
	// RulesEnabled (RULES_ENABLED, default true): false, 0, off or no, in any
	// case, switch rules off. Every request without a live grant then prompts
	// the owner (classic Hop), and the rule endpoints answer 503 "rules are
	// off". main.go logs at boot whether rules are on, at any LOG_LEVEL.
	RulesEnabled bool
	// PublicBaseURL (PUBLIC_BASE_URL) is how the outside world reaches THIS
	// server: the OAuth issuer and endpoints, the address in /connect.txt, and
	// the asker's download links (/api/v1/results/{token}). Defaults to http://127.0.0.1:<port>.
	PublicBaseURL string
	// AppBaseURL (APP_BASE_URL) is where the app runs, for the device
	// sign-in's verify_url (<APP_BASE_URL>/device?code=...) and an agent's
	// sign-in (<APP_BASE_URL>/allow?request=...). Defaults to PublicBaseURL.
	AppBaseURL string
	// AppDir (APP_DIR) is the built app (hop-frontend/dist), served on every
	// path that is not the server's own. Unset: the folder app next to the
	// server's binary, when it holds index.html. Empty: no app, as before.
	AppDir string
	// FakeModel (HOP_FAKE_MODEL) is the path of a fake model's script
	// (docs/internals.md, part 8). When set, the free-text screen answers
	// from it and ANTHROPIC_API_KEY may be empty. Empty: the real model.
	FakeModel string
	// MaxOpen (MAX_OPEN_REQUESTS, default 10, 1 to 300) is how many requests of
	// one person may wait on one owner at once, and how many may be let through
	// and not finished. An owner can set their own number (PUT /api/v1/me).
	MaxOpen int
	// OAuthSigningKey signs OAuth access tokens for /mcp. Kept DISTINCT from
	// JWTSecret (which signs web sessions) so an access token can never be
	// replayed as a web-session token or vice versa. Derived from JWTSecret
	// when OAUTH_SIGNING_KEY is unset.
	OAuthSigningKey string
	// OAuthRedirectHosts (OAUTH_REDIRECT_HOSTS, a comma list, default
	// claude.ai,claude.com,chatgpt.com) are the hosts of the hosted MCP
	// clients an OAuth sign-in may go back to, over https. A redirect to this
	// computer (localhost, 127.0.0.1, [::1]) is always allowed; any other is
	// refused at registration.
	OAuthRedirectHosts []string
	// Google sign in (GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, both trimmed):
	// on only when both are set (GoogleOn). The hop server talks to Google
	// itself (internal/app/google).
	GoogleClientID     string
	GoogleClientSecret string
	// FakeGoogle (HOP_FAKE_GOOGLE), for tests only: the base address of a
	// stand-in Google on this computer, with no trailing "/". Empty: Google.
	FakeGoogle string
}

// Load reads configuration from environment variables and .env file
func LoadConfig() (*Config, error) {
	// Load .env file (ignore error if file doesn't exist)
	if err := godotenv.Load(); err != nil {
		slog.Warn(".env file not found, using environment variables only")
	}

	// Parse port from environment variable
	portStr := os.Getenv("PORT")
	if portStr == "" {
		portStr = "8080"
	}

	// HOP_FAKE_MODEL: the fake model of the tests. With it the key may be empty.
	fakeModel := strings.TrimSpace(os.Getenv("HOP_FAKE_MODEL"))

	// Anthropic: the free-text screen and the rule conversation.
	anthropicAPIKey := os.Getenv("ANTHROPIC_API_KEY")
	if anthropicAPIKey == "" && fakeModel == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is not set (used by the free-text screen and the rule conversation)")
	}
	anthropicModel := strings.TrimSpace(os.Getenv("ANTHROPIC_MODEL"))
	if anthropicModel == "" {
		anthropicModel = "claude-haiku-4-5"
	}

	// MAX_OPEN_REQUESTS: the requests of one person that wait, or run, at once, default 10.
	maxOpen := 10
	if v := strings.TrimSpace(os.Getenv("MAX_OPEN_REQUESTS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 300 {
			return nil, errors.New("MAX_OPEN_REQUESTS must be a whole number from 1 to 300")
		}
		maxOpen = n
	}

	// RULES_MODEL: the rule conversation's Claude model, with the same key.
	rulesModel := strings.TrimSpace(os.Getenv("RULES_MODEL"))
	if rulesModel == "" {
		rulesModel = "claude-haiku-5-5"
	}

	// MySQL database configuration
	dbHost := os.Getenv("DB_HOST")
	if dbHost == "" {
		dbHost = "localhost"
	}

	dbPort := os.Getenv("DB_PORT")
	if dbPort == "" {
		dbPort = "3306"
	}

	dbUser := os.Getenv("DB_USER")
	if dbUser == "" {
		dbUser = "root"
	}

	dbPassword := os.Getenv("DB_PASSWORD")
	if dbPassword == "" {
		dbPassword = ""
	}

	dbName := os.Getenv("DB_NAME")
	if dbName == "" {
		dbName = "netlayer"
	}

	// JWT_SECRET signs web sessions (and, with no OAUTH_SIGNING_KEY, keys the
	// OAuth one). There is no default: a known one would let anyone sign in as
	// anyone.
	jwtSecret := os.Getenv("JWT_SECRET")
	if strings.TrimSpace(jwtSecret) == "" {
		return nil, errors.New("JWT_SECRET is not set (it signs web sessions; set a long random value)")
	}

	jwtExpirationStr := os.Getenv("JWT_EXPIRATION")
	if jwtExpirationStr == "" {
		jwtExpirationStr = "2"
	}

	jwtExpirationHours, err := strconv.Atoi(jwtExpirationStr)
	if err != nil {
		return nil, errors.New("JWT_EXPIRATION must be a valid integer: " + err.Error())
	}

	jwtExpiration := time.Duration(jwtExpirationHours) * time.Hour

	// LOG_LEVEL maps onto slog's standard level enum (slog.LevelDebug …
	// slog.LevelError); slog.Level.UnmarshalText accepts the names
	// case-insensitively, so there is nothing custom to maintain.
	logLevelStr := os.Getenv("LOG_LEVEL")
	if logLevelStr == "" {
		logLevelStr = "info"
	}
	var logLevel slog.Level
	if err := logLevel.UnmarshalText([]byte(logLevelStr)); err != nil {
		return nil, errors.New("LOG_LEVEL must be one of debug|info|warn|error: " + err.Error())
	}

	// DEV_TRUST_HEADER: local-testing escape hatch for /mcp (see Config field).
	devTrustHeader := strings.EqualFold(strings.TrimSpace(os.Getenv("DEV_TRUST_HEADER")), "true")

	// TRUST_X_FORWARDED_FOR: only behind a front door (see Config field).
	trustForwardedFor := strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_X_FORWARDED_FOR")), "true")

	// The words that switch off a setting whose default is true, in any case.
	off := []string{"false", "0", "off", "no"}

	// RULES_ENABLED: default true; an off word switches rules off (see Config
	// field).
	rulesEnabled := !slices.Contains(off, strings.ToLower(strings.TrimSpace(os.Getenv("RULES_ENABLED"))))

	// PUBLIC_BASE_URL: the broker's externally reachable base URL (see Config
	// field). Local-dev default points at the loopback listener.
	publicBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/")
	if publicBaseURL == "" {
		publicBaseURL = "http://127.0.0.1:" + portStr
	}

	// APP_BASE_URL: where the app runs (see Config field).
	appBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_BASE_URL")), "/")
	if appBaseURL == "" {
		appBaseURL = publicBaseURL
	}

	// APP_DIR: the built app (see Config field). One that is set but holds no
	// app stops the start, as a fake model that cannot be read does.
	appDir := strings.TrimSpace(os.Getenv("APP_DIR"))
	if appDir != "" {
		if _, err := os.Stat(filepath.Join(appDir, "index.html")); err != nil {
			return nil, errors.New("APP_DIR has no index.html: " + appDir + " (set it to the built app, hop-frontend/dist)")
		}
	} else if exe, err := os.Executable(); err == nil {
		next := filepath.Join(filepath.Dir(exe), "app")
		if _, err := os.Stat(filepath.Join(next, "index.html")); err == nil {
			appDir = next
		}
	}

	// OAUTH_SIGNING_KEY: signs /mcp OAuth access tokens. Kept distinct from
	// JWT_SECRET; derived from it when unset so the two token families can
	// never validate against each other's key.
	oauthSigningKey := strings.TrimSpace(os.Getenv("OAUTH_SIGNING_KEY"))
	if oauthSigningKey == "" {
		sum := sha256.Sum256([]byte(jwtSecret + "|hop-oauth-access-token"))
		oauthSigningKey = hex.EncodeToString(sum[:])
	}

	// OAUTH_REDIRECT_HOSTS: where an OAuth sign-in may go back to (see Config
	// field). Unset or empty takes the hosted clients hop is made for.
	oauthRedirectHosts := []string{"claude.ai", "claude.com", "chatgpt.com"}
	if v := strings.TrimSpace(os.Getenv("OAUTH_REDIRECT_HOSTS")); v != "" {
		oauthRedirectHosts = nil
		for _, h := range strings.Split(v, ",") {
			if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
				oauthRedirectHosts = append(oauthRedirectHosts, h)
			}
		}
	}

	// GOOGLE_*: Google sign in, on only with both. HOP_FAKE_GOOGLE points it
	// at a stand-in, and only at one on this computer.
	googleClientID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	googleClientSecret := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET"))
	fakeGoogle, err := fakeGoogleAddress(os.Getenv("HOP_FAKE_GOOGLE"))
	if err != nil {
		return nil, err
	}

	return &Config{
		Port:            portStr,
		AnthropicAPIKey: anthropicAPIKey,
		AnthropicModel:  anthropicModel,
		RulesModel:      rulesModel,
		TracesEndpoint:  strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")), // trimmed, as the exporter's own read trims it
		DBHost:          dbHost,
		DBPort:          dbPort,
		DBUser:          dbUser,
		DBPassword:      dbPassword,
		DBName:          dbName,
		JWTSecret:       jwtSecret,
		JWTExpiration:   jwtExpiration,
		LogLevel:        logLevel,
		DevTrustHeader:  devTrustHeader,

		TrustForwardedFor:  trustForwardedFor,
		RulesEnabled:       rulesEnabled,
		PublicBaseURL:      publicBaseURL,
		AppBaseURL:         appBaseURL,
		AppDir:             appDir,
		FakeModel:          fakeModel,
		MaxOpen:            maxOpen,
		OAuthSigningKey:    oauthSigningKey,
		OAuthRedirectHosts: oauthRedirectHosts,
		GoogleClientID:     googleClientID,
		GoogleClientSecret: googleClientSecret,
		FakeGoogle:         fakeGoogle,
	}, nil
}

// GoogleOn reports whether Google sign in is on: both GOOGLE_* are set.
func (c *Config) GoogleOn() bool { return c.GoogleClientID != "" && c.GoogleClientSecret != "" }

// errFakeGoogle is the one answer to a HOP_FAKE_GOOGLE that is not an address
// on this computer.
var errFakeGoogle = errors.New("HOP_FAKE_GOOGLE must be an address on this computer, such as http://127.0.0.1:4100 (it points Google sign in at a stand-in, for tests only)")

// fakeGoogleAddress checks HOP_FAKE_GOOGLE: empty, or http or https on
// 127.0.0.1, [::1] or localhost, with a port and no user, path, query or
// fragment. A trailing "/" is cut. It must read back as itself, so nothing
// in it is lost or changed on the way.
func fakeGoogleAddress(raw string) (string, error) {
	raw = strings.TrimSuffix(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Opaque != "" ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Port() == "" || u.String() != raw {
		return "", errFakeGoogle
	}
	switch u.Hostname() {
	case "127.0.0.1", "::1", "localhost":
		return raw, nil
	}
	return "", errFakeGoogle
}

// GetDSN returns the MySQL Data Source Name (DSN) connection string.
//
// time_zone='+00:00' pins every connection's session timezone to UTC, so
// NOW()/CURRENT_TIMESTAMP/DATE_ADD and all TIMESTAMP column reads/writes are
// UTC regardless of the machine's timezone. This is the project invariant:
// time exists only in UTC — anything local is a display concern for clients.
// (The Go driver already converts time.Time args to UTC by default, so with
// this both clocks agree; %27/%2B/%3A url-encode ', +, : for the DSN.)
func (c *Config) GetDSN() string {
	return c.DBUser + ":" + c.DBPassword + "@tcp(" + c.DBHost + ":" + c.DBPort + ")/" + c.DBName +
		"?time_zone=%27%2B00%3A00%27"
}
