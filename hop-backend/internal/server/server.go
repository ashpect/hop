// internal/server/server.go
package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/requests"
)

// maxRequestBytes caps every request body but two: a device's resource list
// (4 MB) and a run's result, which may carry a file of 50 MB as base64
// (70 MB). With no cap, a few huge requests could fill the memory.
const (
	maxRequestBytes = 1 << 20
	maxSyncBytes    = 4 << 20
	maxResultBytes  = 70 << 20
)

// limited is the handler the server runs: h, with the cap of each route. With
// no front door (TRUST_X_FORWARDED_FOR), X-Forwarded-For is the caller's own
// text, and is dropped before auth.ClientAddr can read it.
func limited(h http.Handler, frontDoor bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !frontDoor {
			r.Header.Del("X-Forwarded-For")
		}
		n := int64(maxRequestBytes)
		switch {
		case r.URL.Path == "/api/v1/client/resources":
			n = maxSyncBytes
		case strings.HasPrefix(r.URL.Path, "/api/v1/client/results/"):
			n = maxResultBytes
		}
		http.MaxBytesHandler(h, n).ServeHTTP(w, r)
	})
}

// Server holds application-wide dependencies and the HTTP server
type Server struct {
	cfg        *config.Config
	DB         *db.DB
	mux        *http.ServeMux
	httpServer *http.Server
	requests   *requests.Service // the decisions; tests run its janitor by hand
}

// New creates a new Server and wires routes
func New(cfg *config.Config, database *db.DB) *Server {
	mux := http.NewServeMux()

	s := &Server{
		cfg: cfg,
		DB:  database,
		mux: mux,
	}

	// create the http.Server now so it can be referenced for graceful shutdown
	s.httpServer = &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: limited(mux, cfg.TrustForwardedFor),
		// WriteTimeout must exceed the longest call: a hop_request waits up
		// to 110 seconds for a run after the screen's 20 seconds. ReadTimeout
		// stays short; the results route sets its own read deadline.
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 150 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	s.registerRoutes()

	return s
}

// Mux returns the underlying ServeMux so tests can inspect/replace handlers if needed
func (s *Server) Mux() *http.ServeMux {
	return s.mux
}
