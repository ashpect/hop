package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/config"
)

// The server serves the built app (APP_DIR) on every GET that is not one of
// its own paths, over HTTP on the whole server and the test database like the
// gate tests. Gated on TEST_DSN.

const appPage = "<!doctype html><title>hop</title>"

// appFolder is a built app: its page, and a file with a hash in its name. A
// secret lies next to the folder, where no path may reach.
func appFolder(t *testing.T) string {
	t.Helper()
	top := t.TempDir()
	app := filepath.Join(top, "app")
	for name, text := range map[string]string{
		filepath.Join(app, "index.html"):                appPage,
		filepath.Join(app, "assets", "index-B2x9Qk.js"): "console.log('hop')",
		filepath.Join(top, "secret.txt"):                "not for the web",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

func TestTheServerServesTheApp(t *testing.T) {
	e := newServerEnv(t, func(c *config.Config) { c.AppDir = appFolder(t) })

	// The page and the app's own pages: index.html, asked for again each time,
	// and never inside another site's frame.
	for _, p := range []string{"/", "/device?code=HOP-ABCDEF", "/people/dev", "/signin", "/activity/42", "/assets"} {
		r := e.send(http.MethodGet, p, nil)
		if r.status != http.StatusOK || r.text != appPage || r.header.Get("Cache-Control") != "no-cache" ||
			r.header.Get("X-Frame-Options") != "DENY" || r.header.Get("Content-Security-Policy") != appPolicy {
			t.Errorf("GET %s: %d %q, headers %v; want the app's page", p, r.status, r.text, r.header)
		}
	}
	// A file of the build, as it is. Its name changes with each build, so it
	// may be kept.
	if r := e.send(http.MethodGet, "/assets/index-B2x9Qk.js", nil); r.status != http.StatusOK || r.text != "console.log('hop')" ||
		r.header.Get("Cache-Control") != "" || !strings.HasPrefix(r.header.Get("Content-Type"), "text/javascript") {
		t.Errorf("a file: %d %q, headers %v", r.status, r.text, r.header)
	}

	// An unknown path of the server's own stays the server's 404, never the page.
	for _, p := range []string{"/api/v1/unknown", "/api", "/api/v1/results/", "/mcp/x", "/oauth/x", "/.well-known/x", "/health/x", "/connect/claude"} {
		if r := e.send(http.MethodGet, p, nil); r.status != http.StatusNotFound || r.text != "404 page not found" {
			t.Errorf("GET %s: %d %q, want the server's 404", p, r.status, r.text)
		}
	}
	// Only a GET gets the app: other methods answer as before.
	if r := e.post("/people/dev", nil); r.status != http.StatusNotFound {
		t.Errorf("POST /people/dev: %d %q, want 404", r.status, r.text)
	}
	if r := e.post("/", nil); r.status != http.StatusMethodNotAllowed {
		t.Errorf("POST /: %d %q, want 405", r.status, r.text)
	}

	// The server's own routes answer as before.
	if r := e.send(http.MethodGet, "/health", nil); r.status != http.StatusOK || r.text != "OK" {
		t.Errorf("/health: %d %q", r.status, r.text)
	}
	if r := e.post("/mcp", mcpInitialize); r.status != http.StatusUnauthorized || r.header.Get("WWW-Authenticate") != gateChallenge {
		t.Errorf("/mcp with no credential: %d %q, challenge %q", r.status, r.text, r.header.Get("WWW-Authenticate"))
	}
	if r := e.send(http.MethodGet, "/.well-known/oauth-authorization-server", nil); r.status != http.StatusOK || r.body["issuer"] != gateBase {
		t.Errorf("the OAuth metadata: %d %q", r.status, r.text)
	}
	if r := e.send(http.MethodGet, "/api/v1/me", nil); r.status != http.StatusUnauthorized {
		t.Errorf("/api/v1/me with no credential: %d %q", r.status, r.text)
	}
	if r := e.send(http.MethodPut, "/api/v1/requests", nil, "Authorization", "Bearer "+e.register().jwt); r.status != http.StatusMethodNotAllowed {
		t.Errorf("PUT /api/v1/requests: %d %q, want 405", r.status, r.text)
	}

	// No path leaves the app's folder. Each is sent as written, with no
	// cleaning on the way.
	for _, p := range []string{"/../secret.txt", "/assets/../../secret.txt", "/secret.txt", "/%2e%2e/secret.txt",
		"/assets/..%2f..%2fsecret.txt", "/..%2fsecret.txt", "/..%5csecret.txt"} {
		req, err := http.NewRequest(http.MethodGet, e.url+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.URL.Opaque = p
		resp, err := http.DefaultTransport.RoundTrip(req) // a redirect is not followed
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(string(body), "not for the web") {
			t.Errorf("GET %s left the app's folder: %d", p, resp.StatusCode)
		}
	}
}

// With no app the server answers as it did before it could serve one.
func TestWithNoAppTheServerAnswersAsBefore(t *testing.T) {
	e := newGateEnv(t, false)
	if r := e.send(http.MethodGet, "/", nil); r.status != http.StatusOK || r.text != "Hello, World!" {
		t.Errorf("GET /: %d %q", r.status, r.text)
	}
	for _, p := range []string{"/device?code=HOP-ABCDEF", "/people/dev", "/api/v1/unknown"} {
		if r := e.send(http.MethodGet, p, nil); r.status != http.StatusNotFound || r.text != "404 page not found" {
			t.Errorf("GET %s: %d %q, want 404", p, r.status, r.text)
		}
	}
}

// With no APP_BASE_URL, the address hop init opens is the device page on the
// server itself: APP_BASE_URL is PUBLIC_BASE_URL, and the server answers
// /device?code=... with the app. Here PUBLIC_BASE_URL is a home server's
// address on the Wi-Fi.
func TestHopInitOpensTheDevicePageOnTheServer(t *testing.T) {
	t.Chdir(t.TempDir()) // no .env
	for k, v := range map[string]string{"JWT_SECRET": "x-secret", "ANTHROPIC_API_KEY": "a-key-for-the-test", "PORT": "",
		"PUBLIC_BASE_URL": "http://192.168.1.10:3931", "APP_BASE_URL": "", "APP_DIR": ""} {
		t.Setenv(k, v)
	}
	loaded, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	e := newServerEnv(t, func(c *config.Config) {
		c.PublicBaseURL, c.AppBaseURL, c.AppDir = loaded.PublicBaseURL, loaded.AppBaseURL, appFolder(t)
	})

	host := "home-" + uuid.NewString()[:8]
	t.Cleanup(func() { e.conn.Exec(`DELETE FROM device_codes WHERE hostname = ?`, host) })
	verify, err := url.Parse(e.post("/api/v1/device/start", map[string]string{"hostname": host}).str("verify_url"))
	if err != nil || verify.Scheme+"://"+verify.Host != "http://192.168.1.10:3931" || verify.Path != "/device" || !strings.HasPrefix(verify.RawQuery, "code=HOP-") {
		t.Fatalf("verify_url %v (%v), want http://192.168.1.10:3931/device?code=HOP-...", verify, err)
	}
	if r := e.send(http.MethodGet, verify.RequestURI(), nil); r.status != http.StatusOK || r.text != appPage {
		t.Errorf("GET %s: %d %q, want the app's page", verify.RequestURI(), r.status, r.text)
	}
}

// serverPath knows every path routes.go registers, so an unknown path under
// one stays a 404 and never becomes the app's page, and so does the front door
// of deploy/prod, which serves the app itself. No database.
func TestServerPathKnowsEveryRoute(t *testing.T) {
	src, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`mux\.Handle(?:Func)?\("(?:[A-Z]+ )?(/[^"]*)"`).FindAllStringSubmatch(string(src), -1)
	if len(routes) < 40 {
		t.Fatalf("found %d routes in routes.go: the pattern no longer reads it", len(routes))
	}
	caddy, err := os.ReadFile("../../../deploy/prod/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	front := regexp.MustCompile(`@server path (.*)`).FindStringSubmatch(string(caddy))
	if front == nil {
		t.Fatal("no @server path in the Caddyfile")
	}
	for _, m := range routes {
		p := m[1]
		if p == "/" {
			continue
		}
		if !serverPath(p) {
			t.Errorf("routes.go registers %s, which serverPath does not know", p)
		}
		if !slices.ContainsFunc(strings.Fields(front[1]), func(own string) bool {
			under, all := strings.CutSuffix(own, "*")
			return p == own || all && strings.HasPrefix(p, under)
		}) {
			t.Errorf("routes.go registers %s, which the Caddyfile gives to the app", p)
		}
	}
	for _, p := range []string{"/", "/device", "/people/dev", "/assets/index-B2x9Qk.js", "/favicon.svg", "/healthz", "/mcpx", "/apis"} {
		if serverPath(p) {
			t.Errorf("serverPath(%q) is true: the app's page would be a 404", p)
		}
	}
}

// The front door of deploy/prod serves the app itself, so it sends what
// serveApp sends, and the policy lets in every address the page loads from.
// No database.
func TestTheFrontDoorSendsTheAppsHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	serveApp(w, httptest.NewRequest(http.MethodGet, "/", nil), appFolder(t))
	caddy, err := os.ReadFile("../../../deploy/prod/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy", "Content-Security-Policy"} {
		if line := h + ` "` + w.Header().Get(h) + `"`; w.Header().Get(h) == "" || !strings.Contains(string(caddy), line) {
			t.Errorf("the server or the Caddyfile does not send %s", line)
		}
	}
	page, err := os.ReadFile("../../../hop-frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range regexp.MustCompile(`https://[^/"]+`).FindAllString(string(page), -1) {
		if !strings.Contains(appPolicy, host) {
			t.Errorf("index.html loads from %s, which the policy refuses", host)
		}
	}
}
