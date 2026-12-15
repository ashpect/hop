package server

import (
	"log/slog"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Async-dispatch babysitter tuning: a dispatched hop whose agent never posts
// its callback moves to failed after staleAfter, so rows can't hang in
// `dispatched` forever (docs/daemon.md §5). Sync dispatches are untouched
// — they go terminal inside the request.
const (
	janitorEvery = time.Minute
	staleAfter   = 10 * time.Minute
)

// startHopJanitor runs the babysitter sweep for the process lifetime. It is
// deliberately a plain detached goroutine: it holds no resources beyond a DB
// connection from the pool, and the process's graceful shutdown doesn't need
// to wait on a sweep. Three sweeps, one per way a hop can hang: async
// dispatches whose callback never came, queued pull hops nothing claimed,
// and claimed pull hops whose daemon died mid-execution.
func startHopJanitor(hops repository.HopRepository) {
	sweeps := []struct {
		label string
		run   func() (int64, error)
	}{
		{"stale async hops", func() (int64, error) {
			return hops.FailStaleDispatched(staleAfter, "receiver's agent never responded (async callback timed out)")
		}},
		{"stale queued hops", func() (int64, error) {
			return hops.FailStaleQueued(staleAfter, "receiver's daemon never picked this up (it did not poll in time)")
		}},
		{"stale claimed hops", func() (int64, error) {
			return hops.FailStaleClaimed(staleAfter, "receiver's daemon claimed this but never posted a result")
		}},
	}
	go func() {
		t := time.NewTicker(janitorEvery)
		defer t.Stop()
		for range t.C {
			for _, s := range sweeps {
				n, err := s.run()
				if err != nil {
					slog.Error("hop janitor sweep", "sweep", s.label, "err", err)
					continue
				}
				if n > 0 {
					slog.Info("hop janitor failed "+s.label, "count", n)
				}
			}
		}
	}()
}
