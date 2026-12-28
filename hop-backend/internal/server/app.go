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

// serveApp answers from the built app in dir, as the client's door does. A
// path that is no file gets index.html, so the app's own pages open on the
// server's address. path.Clean of a rooted path drops every "..", so no path
// leaves dir.
func serveApp(w http.ResponseWriter, r *http.Request, dir string) {
	// The app approves a device with a click: never inside another site's frame.
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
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
