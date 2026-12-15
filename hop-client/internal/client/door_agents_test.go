package client

// Connect and Disconnect beside the owner's own entries in Claude Code, with
// a Claude Code modelled as a map of entries. From the review of 2026-12-16:
// each test failed before its fix.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClaude is the owner's Claude Code: entry name -> the bearer it holds.
type fakeClaude struct {
	mu      sync.Mutex
	entries map[string]string
	gate    func(name string) // called before an add, outside the lock
}

func (c *fakeClaude) exec(_ context.Context, args ...string) error {
	switch args[2] {
	case "add":
		name, header := args[7], args[10]
		if c.gate != nil {
			c.gate(name)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if _, ok := c.entries[name]; ok {
			return fmt.Errorf("MCP server %s already exists in user config", name)
		}
		c.entries[name] = strings.TrimPrefix(header, "Authorization: Bearer ")
	case "remove":
		c.mu.Lock()
		defer c.mu.Unlock()
		name := args[5]
		if _, ok := c.entries[name]; !ok {
			return fmt.Errorf("No user-scoped MCP server found with name: %s", name)
		}
		delete(c.entries, name)
	}
	return nil
}

// keyServer makes keys with ids of their own and records the revokes.
type keyServer struct {
	mu      sync.Mutex
	n       int
	live    map[string]bool // key -> live
	byID    map[string]string
	revoked []string
}

func newKeyServer(t *testing.T) (*keyServer, *httptest.Server) {
	k := &keyServer{live: map[string]bool{}, byID: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k.mu.Lock()
		defer k.mu.Unlock()
		switch r.URL.Path {
		case "/api/v1/keys":
			k.n++
			id, key := fmt.Sprintf("key-%d", k.n), fmt.Sprintf("hop_secret_%d", k.n)
			k.live[key], k.byID[id] = true, key
			writeJSON(w, 200, map[string]string{"id": id, "key": key})
		case "/api/v1/keys/revoke":
			var req map[string]string
			json.NewDecoder(r.Body).Decode(&req)
			k.revoked = append(k.revoked, req["id"])
			k.live[k.byID[req["id"]]] = false
			writeJSON(w, 200, map[string]string{"status": "revoked"})
		default:
			writeJSON(w, 200, map[string]string{})
		}
	}))
	t.Cleanup(srv.Close)
	return k, srv
}

func rvDoor(t *testing.T, c *fakeClaude) (*doorTest, *keyServer) {
	dt := newDoorTest(t)
	k, srv := newKeyServer(t)
	dt.d.API.Base = srv.URL
	dt.d.Exec = c.exec
	return dt, k
}

// An agents.json written before c8799d6, or by hand as the build report's real
// ask did ({"claude-code":{"key_id":...}}), on a Mac whose Claude Code has the
// owner's own "hop" (Ashish's Mac). Disconnect must not remove the owner's hop.
func TestDisconnectWithNoNameKeptRemovesNothing(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{"hop": "owners-old-hop-key"}}
	dt, _ := rvDoor(t, c)
	writePrivate(filepath.Join(dt.d.Settings.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-0"}}`))
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	if c.entries["hop"] != "owners-old-hop-key" {
		t.Fatalf("Disconnect removed the owner's own hop entry: %v", c.entries)
	}
}

// The same file, and the owner presses Connect: Connect disconnects first.
func TestConnectWithNoNameKeptLeavesTheOwnersHop(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{"hop": "owners-old-hop-key"}}
	dt, _ := rvDoor(t, c)
	writePrivate(filepath.Join(dt.d.Settings.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-0"}}`))
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	if c.entries["hop"] != "owners-old-hop-key" {
		t.Fatalf("Connect replaced the owner's own hop entry: %v", c.entries)
	}
}

// Two Connects at once (two app tabs): the client keeps one entry and one key,
// and forgets the other. Disconnect then leaves a live key in Claude Code.
func TestTwoConnectsAtOnceLeaveOneEntryAndOneKey(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{}}
	both := make(chan struct{})
	var mu sync.Mutex
	n := 0
	c.gate = func(name string) {
		if name != "hop" {
			return
		}
		mu.Lock()
		n++
		if n == 2 {
			close(both)
		}
		mu.Unlock()
		select { // the first add waits until the second Connect reaches its add
		case <-both:
		case <-time.After(3 * time.Second):
		}
	}
	dt, k := rvDoor(t, c)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil)
		}()
	}
	wg.Wait()
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	for name, key := range c.entries {
		if k.live[key] {
			t.Fatalf("after Disconnect, Claude Code still holds %q with a live key; the client says not connected (keys made %d, revoked %v)", name, k.n, k.revoked)
		}
	}
	if id, _ := readEntry(dt.d.Settings.Home); id != "" {
		t.Fatal("still connected")
	}
}

// Disconnect while the CLI cannot be found (moved, other PATH, HOP_CLAUDE_BIN
// changed): the key is revoked and agents.json emptied, but the entry stays.
// From then on the client takes its own dead entry for the owner's, and the
// next Connect adds hop-2 beside it: "always one of each" (docs) does not hold.
func TestDisconnectWithoutTheCLIKeepsItsEntryToRemove(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{}}
	dt, _ := rvDoor(t, c)
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	bin := dt.d.Settings.ClaudeBin
	dt.d.Settings.ClaudeBin = filepath.Join(t.TempDir(), "gone")
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	dt.d.Settings.ClaudeBin = bin
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect again: %d %s", code, body)
	}
	if len(c.entries) != 1 {
		t.Fatalf("Claude Code holds %d entries made by this client: %v", len(c.entries), c.entries)
	}
}

// The revoke fails after the entry was removed: the app is told "connected",
// and the client keeps running asks and writes, with no entry in Claude Code.
func TestAFailedRevokeChangesNothing(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{}}
	dt, _ := rvDoor(t, c)
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", 500)
	}))
	defer bad.Close()
	dt.d.API.Base = bad.URL
	code, body, _ := dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil)
	t.Logf("disconnect: %d %q, Claude Code holds %v, agents.json key id %q", code, strings.TrimSpace(body), c.entries, readKeyID(dt.d.Settings.Home))
	if len(c.entries) == 0 && readKeyID(dt.d.Settings.Home) != "" {
		t.Fatal("the entry is gone from Claude Code, yet the client still counts Claude Code as connected and runs asks")
	}
}
