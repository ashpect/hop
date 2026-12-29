// internal/server/app.go
package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// serverPath reports whether p is under one of the server's own routes, the
// list of the front door of deploy/prod (its Caddyfile): an unknown path there
// stays the server's 404, never the app's page. /connect/ is the removed
// guide route, which answers 404 (docs/internals.md, 3.13), and /connect.txt
// what an agent reads to connect.
func serverPath(p string) bool {
	first, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	switch first {
	case "api", "mcp", "oauth", ".well-known", "health", "connect", "connect.txt":
		return true
	}
	return false
}

// appPolicy lets the app's page run only the build's own scripts and call only
// this server. An address the app loads from must be added here and in the
// Caddyfile of deploy/prod.
const appPolicy = "default-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// serveApp answers from the built app in dir, as the client's door does. A
// path that is no file gets index.html, so the app's own pages open on the
// server's address. path.Clean of a rooted path drops every "..", so no path
// leaves dir.
func serveApp(w http.ResponseWriter, r *http.Request, dir string) {
	// The app approves a device with a click: never inside another site's frame.
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", appPolicy)
	index := filepath.Join(dir, "index.html")
	file := filepath.Join(dir, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
	if info, err := os.Stat(file); err != nil || info.IsDir() {
		file = index
	}
	if file == index {
		// The page names the build's hashed files: a browser must ask again
		// each time, or it keeps an old app after an update.
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, file)
}
