package server

import (
	"time"

	"github.com/conscience-ai/netlayer/internal/app/requests"
)

// janitorEvery is how often the janitor sweeps (docs/internals.md, part
// 2): waiting requests lapse after 24 hours, allowed ones whose device
// cannot be reached fail, runs whose device was not seen for 60 seconds or
// past their deadline fail, results not fetched in 24 hours are not handed
// over, and the files of results never handed over, expired files, old sign
// ins of devices and web agents, and OAuth clients nobody ever allowed go.
const janitorEvery = 10 * time.Second

// startJanitor runs the sweeps for the life of the process. A plain detached
// goroutine: it holds nothing but a database connection from the pool, and
// shutdown need not wait for a sweep.
func startJanitor(s *requests.Service) {
	go func() {
		t := time.NewTicker(janitorEvery)
		defer t.Stop()
		for range t.C {
			s.Sweep()
		}
	}()
}
