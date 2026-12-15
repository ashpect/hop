package client

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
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

	// The door: the app opens through hop open's address, and then talks to the server.
	secret, err := os.ReadFile(filepath.Join(s.Home, "door-secret"))
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Get(door + "/open?k=" + strings.TrimSpace(string(secret)))
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(page) != "<title>hop</title>" {
		t.Fatalf("hop open: %d %q", resp.StatusCode, page)
	}
	resp, err = client.Get(door + "/local/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	status, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(status), `"username":"maya"`) {
		t.Fatalf("status: %d %s", resp.StatusCode, status)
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
