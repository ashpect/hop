package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A poll that the computer slept through hangs on a dead connection. The loop
// drops it at the first tick after the sleep and opens another at once, so the
// server does not take the device for gone.
func TestLoopPollsAgainAtOnceAfterSleep(t *testing.T) {
	var asleep atomic.Int64
	old := wallClock
	wallClock = func() time.Time { return old().Add(time.Duration(asleep.Load())) }
	polls := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		polls <- r.RemoteAddr
		<-r.Context().Done() // it never answers
	}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	r := &Runner{API: &API{Base: srv.URL}, Folder: t.TempDir(), Slots: Slots}
	go func() { done <- r.Loop(ctx) }()
	t.Cleanup(func() { cancel(); <-done; srv.Close(); wallClock = old })

	first := <-polls
	select {
	case <-polls:
		t.Fatal("another poll with no sleep")
	case <-time.After(2500 * time.Millisecond):
	}
	asleep.Store(int64(time.Hour))
	select {
	case second := <-polls:
		if second == first {
			t.Error("the new poll went out on the old connection")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no new poll after the sleep")
	}
}
