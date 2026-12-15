// internal/server/server.go
package server

import (
	"net/http"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/db"
)

// maxRequestBytes caps every request body. The largest real one is a daemon's
// answer, 64 KB of text. With no cap, a few huge requests could fill the memory.
const maxRequestBytes = 1 << 20

// limited is the handler the server runs: h, with the cap on every body.
func limited(h http.Handler) http.Handler { return http.MaxBytesHandler(h, maxRequestBytes) }

// Server holds application-wide dependencies and the HTTP server
type Server struct {
	cfg        *config.Config
	DB         *db.DB
	mux        *http.ServeMux
	httpServer *http.Server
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
		Handler: limited(mux),
		// WriteTimeout must exceed the dispatch timeout (dispatch.DefaultTimeout
		// = 120s): a hop holds the /mcp response open while the receiver daemon
		// runs an agent, so a short write deadline would sever the response
		// mid-flight. ReadTimeout stays short — request bodies arrive fast.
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
