// internal/server/start.go
package server

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// lanIP returns this host's primary LAN IPv4 — the source address used to reach
// the network — or "" if it can't be determined. No packets are sent: a UDP
// "connect" just fixes the local route. Used only to print a shareable address
// so a guest on the same wifi knows where to point their client.
func lanIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return addr.IP.String()
	}
	return ""
}

// Start runs the HTTP server in a goroutine and returns immediately.
// Errors from ListenAndServe are logged; graceful shutdown is handled via Shutdown.
func (s *Server) Start() {
	go func() {
		slog.Info("listening", "addr", s.httpServer.Addr)
		// Print the LAN-reachable URLs so the broker can be shared over wifi:
		// guests point their browser/Claude at these, not at localhost.
		if ip := lanIP(); ip != "" {
			base := "http://" + ip + ":" + strings.TrimPrefix(s.httpServer.Addr, ":")
			slog.Info("reachable on LAN (same wifi)", "broker", base, "mcp", base+"/mcp")
		}
		if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http server ListenAndServe", "err", err)
			os.Exit(1)
			// TODO : Fix this later, handle errors gracefully using errchannel
		}
	}()
}

// Shutdown attempts a graceful shutdown within the provided timeout
func (s *Server) Shutdown(timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return s.httpServer.Shutdown(ctx)
}
