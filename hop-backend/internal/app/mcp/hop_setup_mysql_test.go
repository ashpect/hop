package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/daemon"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
)

// hop_setup with the generic adapter gives the agent the secret hop made for
// it, once, in its reply: the same secret hop sends in X-Hop-Secret, so the
// agent can refuse a call without it. OpenClaw and Hermes use their own token
// and get none. Runs on pathEnv, so it needs TEST_DSN.
func TestHopSetupGivesAGenericAgentItsSecret(t *testing.T) {
	for _, tc := range []struct {
		adapter, token string
		shown          bool
	}{
		{"generic", "", true},
		{"hermes", "hermes-token", false},
	} {
		t.Run(tc.adapter, func(t *testing.T) {
			e := newPathEnv(t, false, false)
			var got string // the X-Hop-Secret of the setup test
			agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Get("X-Hop-Secret")
				w.Write([]byte(`{"response_text":"READY"}`))
			}))
			t.Cleanup(agent.Close)
			e.deps.DaemonSvc = daemon.NewDaemonService(e.deps.Daemons, e.deps.Users, e.deps.Hops, e.deps.Requests, true)
			e.deps.Dispatcher = dispatch.New(true) // the agent is a local listener
			t.Cleanup(func() { e.conn.Exec(`DELETE FROM daemons WHERE user_id = ?`, e.sender.id) })

			res, _, err := (&Server{deps: e.deps}).hopSetupHandler(context.Background(), e.request(),
				HopSetupArgs{WebhookURL: agent.URL, Adapter: tc.adapter, InboundToken: tc.token})
			if err != nil {
				t.Fatal(err)
			}
			reply := text(res)
			if !strings.HasPrefix(reply, "CONNECTED ✓ ") {
				t.Fatalf("reply %q", reply)
			}
			if tc.shown && (len(got) != 64 || !strings.Contains(reply, " Your hop secret, shown once: "+got+". ")) {
				t.Errorf("the reply must carry the secret the agent got (%d chars): %q", len(got), reply)
			}
			if !tc.shown && strings.Contains(reply, "secret") {
				t.Errorf("an agent with its own token gets no hop secret: %q", reply)
			}
		})
	}
}
