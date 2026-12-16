package client

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// TestHopRun runs the client as hop init and hop run do, against the fake
// server: sign in, register, poll, execute, result, and the door.
func TestHopRun(t *testing.T) {
	f := newFakeServer(t)
	root := t.TempDir()
	s := Settings{Home: filepath.Join(root, "home"), Folder: filepath.Join(root, "hop"), Door: "127.0.0.1:0",
		App: filepath.Join(root, "app"), ClaudeBin: filepath.Join(root, "no-claude"), FakeAgent: filepath.Join(root, "agent.json")}
	os.WriteFile(s.FakeAgent, []byte(`{"answers": [{"when": "timeline", "text": "Client A's launch is planned for 14 March."}]}`), 0o600)
	os.MkdirAll(s.App, 0o755)
	os.WriteFile(filepath.Join(s.App, "index.html"), []byte("<title>hop</title>"), 0o644)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(s.Folder, "client-notes.md"), []byte("Client A: launch on 14 March.\n"), 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	addr := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- Run(ctx, s, func(a string) { addr <- a }) }()
	door := "http://" + <-addr

	if got := keys(f.lastSync()); !slices.Equal(got, []string{"client-notes.md"}) {
		t.Fatalf("registered %v", got)
	}
	f.push(runOf("ask-1", "client-notes.md", "file", "ask", true, wire.Inputs{Question: "What is client A's timeline?"}),
		runOf("write-1", "client-notes.md", "file", "write", true, wire.Inputs{Instruction: "Add a line: reviewed."}),
		runOf("read-1", "client-notes.md", "file", "read", true, wire.Inputs{}))
	if res := f.result(t, "ask-1"); res.Outcome != "ran" || res.Text != "Client A's launch is planned for 14 March." {
		t.Fatalf("ask: %+v", res)
	}
	if res := f.result(t, "write-1"); res.Outcome != "ran" || res.Kind != "version" || res.Name != "client-notes.v2.md" {
		t.Fatalf("write: %+v", res)
	}
	if res := f.result(t, "read-1"); res.Outcome != "ran" || res.Name != "client-notes.md" {
		t.Fatalf("read: %+v", res)
	}
	waitFor(t, "the new version to be registered", func() bool {
		return slices.Equal(keys(f.lastSync()), []string{"client-notes.md", "client-notes.v2.md"})
	})

	// The door: hop open's address hands the app the door's key, and with it
	// the app talks to the server.
	get := func(path, key string) (int, string) {
		req, _ := http.NewRequest("GET", door+path, nil)
		req.Header.Set("X-Hop-Door", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	secret, err := os.ReadFile(filepath.Join(s.Home, "door-secret"))
	if err != nil {
		t.Fatal(err)
	}
	code, page := get("/open?k="+strings.TrimSpace(string(secret)), "")
	m := keyIn.FindStringSubmatch(page)
	if code != 200 || m == nil {
		t.Fatalf("hop open: %d %q", code, page)
	}
	if code, status := get("/local/v1/status", m[1]); code != 200 || !strings.Contains(status, `"username":"maya"`) {
		t.Fatalf("status: %d %s", code, status)
	}
	// Its folder was given: a move would not outlast the next start.
	req, _ := http.NewRequest("POST", door+"/local/v1/folder/move", strings.NewReader(`{"to":"`+root+`"}`))
	req.Header.Set("X-Hop-Door", m[1])
	req.Header.Set("Origin", door)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 409 {
		t.Fatalf("move a given folder: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	// hop open's next address is a new one, kept for it in door-secret.
	if next, _ := os.ReadFile(filepath.Join(s.Home, "door-secret")); string(next) == string(secret) {
		t.Fatal("door-secret still holds the secret the browser used")
	} else if code, _ := get("/open?k="+strings.TrimSpace(string(next)), ""); code != 200 {
		t.Fatalf("the next hop open: %d", code)
	}

	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("hop run ended with %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Home, "door-secret")); err == nil {
		t.Fatal("the door's secret outlived hop run")
	}
}

func TestHopRunRefuses(t *testing.T) {
	f := newFakeServer(t)
	root := t.TempDir()
	s := Settings{Home: filepath.Join(root, "home"), Folder: filepath.Join(root, "hop"), Door: "127.0.0.1:0"}
	if err := Run(context.Background(), s, nil); err != ErrNotSetUp {
		t.Fatalf("before hop init: %v", err)
	}
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, door := range []string{"0.0.0.0:0", "localhost:0", ":0", "[::1]:0"} {
		s.Door = door
		if err := Run(context.Background(), s, nil); err == nil || !strings.Contains(err.Error(), "127.0.0.1 only") {
			t.Fatalf("door %s: %v", door, err)
		}
	}
	s.Door = "127.0.0.1:0"
	f.mu.Lock()
	f.removed = true
	f.mu.Unlock()
	if err := Run(context.Background(), s, nil); err != ErrSignedOut {
		t.Fatalf("a removed device: %v", err)
	}
}
