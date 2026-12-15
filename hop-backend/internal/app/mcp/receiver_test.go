package mcp

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/ai"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/types"
)

// The send to a registered receiver, with fakes for the database and a local
// HTTP server for the receiver. No MySQL, no model.

// recvHops keeps the status and reason a hop was last given, arms callbacks,
// and answers the wait's look at the row.
type recvHops struct {
	injHops
	status db.HopStatus
	reason string
}

func (f *recvHops) Create(h *db.Hop) (*db.Hop, error) {
	f.status = h.Status
	return f.injHops.Create(h)
}

func (f *recvHops) UpdateStatus(_ string, st db.HopStatus, r *string) error {
	f.status, f.reason = st, deref(r)
	return nil
}

func (f *recvHops) UpdateResponse(_ string, st db.HopStatus, r *string, _ int) error {
	f.status, f.reason = st, deref(r)
	return nil
}

// FailDispatched fails the hop only while it is dispatched, as the
// repository's does.
func (f *recvHops) FailDispatched(_ string, r *string) (bool, error) {
	if f.status != db.HopStatusDispatched {
		return false, nil
	}
	f.status, f.reason = db.HopStatusFailed, deref(r)
	return true, nil
}

func (f *recvHops) SetCallback(string, string, time.Duration) error { return nil }

func (f *recvHops) GetByID(id string) (*db.Hop, error) {
	return &db.Hop{ID: id, Status: f.status, StatusReason: &f.reason}, nil
}

// recvDaemons is the owner's registered receiver.
type recvDaemons struct {
	repository.DaemonRepository
	d db.Daemon
}

func (f recvDaemons) GetDaemonByUserID(string) (*db.Daemon, error) { d := f.d; return &d, nil }
func (f recvDaemons) TouchLastSeen(string) error                   { return nil }

// toReceiver sends dana's granted request for aditya's calendar to the
// receiver d, and returns the reply and the hop's fake row.
func toReceiver(t *testing.T, d db.Daemon) (string, *recvHops) {
	t.Helper()
	hops := &recvHops{}
	text, _, _, _ := runHop(t, "dana", "aditya", "ask aditya for the calendar", "show the calendar",
		injGrants{allowed: true, basis: "grant:direct"}, &injConns{connected: true}, func(deps *Deps) {
			deps.Hops, deps.Daemons, deps.Dispatcher = hops, recvDaemons{d: d}, dispatch.New(true)
			deps.PublicBaseURL = "https://hop.example"
		})
	return text, hops
}

// closedPort is a local address where nothing listens.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// A receiver that cannot be reached or does not answer gives the sender one
// fixed sentence, in the reply and in the stored reason that hop_status and
// the log page show: nothing of the owner's receiver address, its password,
// path or token, or the receiver's own error text. The real error goes to the
// server log, with the URL's password and query masked, and so does the
// address in the Debug line before the send.
func TestAFailedSendTellsTheSenderOnlyThatTheReceiverDidNotAnswer(t *testing.T) {
	const want = "aditya's receiver could not be reached or did not answer."
	answers500 := func(t *testing.T) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "panic at /home/aditya/agent/server.py line 42", http.StatusInternalServerError)
		}))
		t.Cleanup(srv.Close)
		return strings.Replace(srv.URL, "http://", "http://hookuser:URLPASSWORD@", 1) + "/SECRETPATH?token=QUERYSECRET"
	}
	down := func(t *testing.T) string {
		return "http://hookuser:URLPASSWORD@" + closedPort(t) + "/hook/SECRETPATH?token=QUERYSECRET"
	}
	for _, tc := range []struct {
		name, kind, mode string
		url              func(*testing.T) string
		logged           string // a part of the real error, in the log
	}{
		{"a sync agent that is down", "agent", "sync", down, "connection refused"},
		{"an async agent that is down", "agent", "async", down, "connection refused"},
		{"a push daemon that answers 500", "daemon", "sync", answers500, "HTTP 500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
			// Back to stderr: setting the old default back would leave the log
			// package writing to this buffer (slog.SetDefault).
			t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil))) })

			reply, hops := toReceiver(t, db.Daemon{Kind: tc.kind, Adapter: "generic", Mode: tc.mode,
				Transport: "push", EndpointURL: tc.url(t), Secret: "s"})
			if reply != want || hops.status != db.HopStatusFailed || hops.reason != want {
				t.Errorf("reply %q, stored %s %q; want %q in both", reply, hops.status, hops.reason, want)
			}
			if status := hopStatusText(&db.Hop{Status: hops.status, StatusReason: &hops.reason}, "aditya"); status != "FAILED — "+want {
				t.Errorf("hop_status: %q", status)
			}
			log := logs.String()
			if !strings.Contains(log, "dispatch failed") || !strings.Contains(log, tc.logged) || !strings.Contains(log, "msg=dispatching") {
				t.Errorf("the real error, or the line before the send, is not in the log: %s", log)
			}
			for _, secret := range []string{"URLPASSWORD", "QUERYSECRET"} {
				if strings.Contains(log, secret) {
					t.Errorf("the log shows %s: %s", secret, log)
				}
			}
		})
	}
}

// A sender who stops the call while the receiver works does not fail the
// request: the receiver goes on, and the row keeps its answer. For an async
// agent the trigger is not cut, so the request stays in flight.
func TestAStoppedSenderDoesNotFailARunningRequest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		d     db.Daemon
		reply string
		want  db.HopStatus
	}{
		{"push daemon", db.Daemon{Kind: "daemon", Transport: "push", Secret: "s"},
			`{"hop_id":"h1","status":"ok","response_text":"added the event","artifact_count":0}`, db.HopStatusResponded},
		{"hermes", db.Daemon{Kind: "agent", Adapter: "hermes", Mode: "sync", Transport: "push", InboundToken: "t"},
			`{"choices":[{"message":{"content":"added the event"}}]}`, db.HopStatusResponded},
		{"generic sync agent", db.Daemon{Kind: "agent", Adapter: "generic", Mode: "sync", Transport: "push", Secret: "s"},
			`{"response_text":"added the event"}`, db.HopStatusResponded},
		{"generic async agent", db.Daemon{Kind: "agent", Adapter: "generic", Mode: "async", Transport: "push", Secret: "s"},
			``, db.HopStatusDispatched},
	} {
		t.Run(tc.name, func(t *testing.T) {
			finished := make(chan struct{})
			recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(500 * time.Millisecond) // like the hop daemon: run the work, never look at the socket
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(tc.reply))
				close(finished)
			}))
			defer recv.Close()
			d := tc.d
			d.EndpointURL = recv.URL
			hops := &recvHops{}
			s := &Server{deps: Deps{Hops: hops, Daemons: recvDaemons{d: d}, Dispatcher: dispatch.New(true),
				PublicBaseURL: "https://hop.example"}}
			to := "dana-id"
			hop := &db.Hop{ID: "h1", FromUserID: "sara-id", ToUserID: &to, ToHandle: "dana", Message: "add an event"}
			cls := &ai.Classification{Entry: types.CatalogEntry{Type: "calendar"}, Verb: types.CatalogVerb{Name: "write"},
				Message: "add an event on Friday"}

			ctx, stop := context.WithCancel(context.Background())
			time.AfterFunc(100*time.Millisecond, stop) // the sender stops mid-call
			s.dispatch(ctx, hop, "sara", "dana", cls)
			<-finished
			if hops.status != tc.want {
				t.Errorf("the receiver did the work, but the hop is %s %q; want %s", hops.status, hops.reason, tc.want)
			}
		})
	}
}

// An async agent that is slow to accept its trigger uses up the wait, so the
// sender still gets the hop id well inside the server's write limit.
func TestASlowAckEatsIntoTheWait(t *testing.T) {
	old := asyncWaitFor
	asyncWaitFor = 3 * time.Second
	t.Cleanup(func() { asyncWaitFor = old })
	agent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(2500 * time.Millisecond) // slow to accept, then no callback ever
	}))
	t.Cleanup(agent.Close)

	start := time.Now()
	reply, hops := toReceiver(t, db.Daemon{Kind: "agent", Adapter: "generic", Mode: "async", Transport: "push",
		EndpointURL: agent.URL, Secret: "s"})
	// The ack takes 2.5 s of the 3 s wait; without the fix the wait starts again after it.
	if elapsed := time.Since(start); !strings.HasPrefix(reply, "DELIVERED — ") || elapsed > 4500*time.Millisecond ||
		hops.status != db.HopStatusDispatched {
		t.Errorf("after %v: %s, reply %q; want DELIVERED within the wait", elapsed.Round(time.Millisecond), hops.status, reply)
	}
}

// An agent that does the work and posts its answer before it accepts the
// trigger gives the sender that answer, even when the slow ack leaves less
// of the wait than one poll, or none: the wait's end reads the row once more.
func TestAnAnswerThatLandedDuringASlowAckIsTheReply(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wait, ack time.Duration
	}{
		{"less of the wait than one poll", time.Second, 200 * time.Millisecond},
		{"the ack took longer than the wait", 300 * time.Millisecond, 500 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := asyncWaitFor
			asyncWaitFor = tc.wait
			t.Cleanup(func() { asyncWaitFor = old })
			hops := &recvHops{}
			agent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				hops.status = db.HopStatusResponded // the agent's callback landed
				time.Sleep(tc.ack)                  // and only then it accepts the trigger
			}))
			t.Cleanup(agent.Close)
			d := db.Daemon{Kind: "agent", Adapter: "generic", Mode: "async", Transport: "push", EndpointURL: agent.URL, Secret: "s"}
			reply, _, _, _ := runHop(t, "dana", "aditya", "ask aditya for the calendar", "show the calendar",
				injGrants{allowed: true, basis: "grant:direct"}, &injConns{connected: true}, func(deps *Deps) {
					deps.Hops, deps.Daemons, deps.Dispatcher = hops, recvDaemons{d: d}, dispatch.New(true)
					deps.PublicBaseURL = "https://hop.example"
				})
			if !strings.HasPrefix(reply, "DONE — aditya's agent handled") {
				t.Errorf("reply %q; want the answer that landed during the ack", reply)
			}
		})
	}
}

// An async agent whose callback landed before its trigger call failed keeps
// its answer: the request stays responded, and the sender gets the answer,
// not "could not be reached", which would invite a second run of a write.
func TestAnAnswerThatLandedBeforeTheTriggerFailedStands(t *testing.T) {
	hops := &recvHops{}
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hops.status = db.HopStatusResponded // the agent's callback landed
		http.Error(w, "gateway error after the run", http.StatusInternalServerError)
	}))
	t.Cleanup(agent.Close)
	d := db.Daemon{Kind: "agent", Adapter: "generic", Mode: "async", Transport: "push", EndpointURL: agent.URL, Secret: "s"}
	reply, _, _, _ := runHop(t, "dana", "aditya", "ask aditya for the calendar", "show the calendar",
		injGrants{allowed: true, basis: "grant:direct"}, &injConns{connected: true}, func(deps *Deps) {
			deps.Hops, deps.Daemons, deps.Dispatcher = hops, recvDaemons{d: d}, dispatch.New(true)
			deps.PublicBaseURL = "https://hop.example"
		})
	if !strings.HasPrefix(reply, "DONE — aditya's agent handled") || hops.status != db.HopStatusResponded {
		t.Errorf("reply %q, the request %s %q; want the answer, and the request still responded", reply, hops.status, hops.reason)
	}
}

// endedHops is a request that waited for the owner's pull daemon, and that
// the daemon's poll then failed because the sender's access had ended.
type endedHops struct{ recvHops }

func (f *endedHops) GetByID(id string) (*db.Hop, error) {
	reason := db.AccessEnded
	return &db.Hop{ID: id, Status: db.HopStatusFailed, StatusReason: &reason}, nil
}

// A sender still waiting when their access ends in the queue gets the bare
// sentence as a refusal, as hop_status gives it: nothing ran, so no agent
// failed.
func TestARequestWhoseAccessEndedInTheQueueIsRefused(t *testing.T) {
	old := asyncWaitFor
	asyncWaitFor = 10 * time.Millisecond // the wait's last look reads the row
	t.Cleanup(func() { asyncWaitFor = old })
	reply, _, _, _ := runHop(t, "dana", "aditya", "ask aditya for the calendar", "show the calendar",
		injGrants{allowed: true, basis: "grant:direct"}, &injConns{connected: true}, func(deps *Deps) {
			deps.Hops, deps.Daemons = &endedHops{}, recvDaemons{d: db.Daemon{Kind: "daemon", Transport: "pull"}}
		})
	if reply != "The access ended before this request was picked up. Send it again." {
		t.Errorf("reply %q", reply)
	}
}

// A push daemon that answers "error" with no text: the request fails with
// the words a pull result and a callback use for it, in the reply and in the
// stored reason.
func TestAPushErrorWithNoTextSaysThereIsNoDetail(t *testing.T) {
	for _, text := range []string{"", "  "} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(`{"status":"error","response_text":"` + text + `"}`))
		}))
		reply, hops := toReceiver(t, db.Daemon{Kind: "daemon", Transport: "push", EndpointURL: srv.URL, Secret: "s"})
		srv.Close()
		if reply != "hop error: aditya's daemon could not handle the request: "+db.NoErrorDetail ||
			hops.status != db.HopStatusFailed || hops.reason != db.NoErrorDetail {
			t.Errorf("text %q: reply %q, stored %s %q; want %q in both", text, reply, hops.status, hops.reason, db.NoErrorDetail)
		}
	}
}
