package mcp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The /mcp handler keeps no session: a client that sends initialize after
// initialize and never ends a session leaves nothing behind on the server.
func TestMCPSessionsAreNotKept(t *testing.T) {
	srv := httptest.NewServer(New(Deps{}).HTTPHandler())
	t.Cleanup(srv.Close)
	client := &http.Client{}
	goroutines := func() int {
		client.CloseIdleConnections()
		time.Sleep(300 * time.Millisecond)
		runtime.GC()
		return runtime.NumGoroutine()
	}
	const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",` +
		`"capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`

	const n = 200
	before := goroutines()
	for i := 0; i < n; i++ {
		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(initialize))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("initialize %d: status %d", i, resp.StatusCode)
		}
	}
	if kept := goroutines() - before; kept > n/10 {
		t.Errorf("%d goroutines stayed after %d initialize requests: the server keeps the sessions", kept, n)
	}
}
