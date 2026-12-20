package client

// Connect and Disconnect beside the owner's own entries in Claude Code, with
// a Claude Code modelled as a map of entries. From the review of 2026-12-16:
// each test failed before its fix.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClaude is the owner's Claude Code: entry name -> the bearer it holds,
// and stdio entry name -> its -e values and the command after --.
type fakeClaude struct {
	mu      sync.Mutex
	entries map[string]string
	stdio   map[string][]string
	gate    func(name string) // called before an add, outside the lock
}

func (c *fakeClaude) exec(_ context.Context, args ...string) error {
	switch args[2] {
	case "add":
		name := args[7]
		if c.gate != nil {
			c.gate(name)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		_, http := c.entries[name]
		_, stdio := c.stdio[name]
		if http || stdio {
			return fmt.Errorf("MCP server %s already exists in user config", name)
		}
		if args[4] == "stdio" {
			var rec []string
			for i := 8; i < len(args); i++ {
				if args[i] == "-e" && i+1 < len(args) {
					rec, i = append(rec, args[i+1]), i+1
				} else if args[i] == "--" {
					rec = append(rec, args[i+1:]...)
					break
				}
			}
			if c.stdio == nil {
				c.stdio = map[string][]string{}
			}
			c.stdio[name] = rec
			return nil
		}
		c.entries[name] = strings.TrimPrefix(args[10], "Authorization: Bearer ")
	case "remove":
		c.mu.Lock()
		defer c.mu.Unlock()
		name := args[5]
		_, http := c.entries[name]
		_, stdio := c.stdio[name]
		if !http && !stdio {
			return fmt.Errorf("No user-scoped MCP server found with name: %s", name)
		}
		delete(c.entries, name)
		delete(c.stdio, name)
	}
	return nil
}

// httpOnly leaves out the calls about hop-device: the tests of the http
// entry count only their own.
func httpOnly(calls [][]string) [][]string {
	var out [][]string
	for _, c := range calls {
		if !slices.Contains(c, "stdio") && !strings.HasPrefix(c[len(c)-1], "hop-device") {
			out = append(out, c)
		}
	}
	return out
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

// TestConnect_AddsHopDevice: Connect adds hop-device, the stdio entry that
// runs this hop binary's hop mcp with this client's home and hop folder, and
// keeps what it runs in agents.json beside the http entry.
func TestConnect_AddsHopDevice(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{}}
	dt, _ := rvDoor(t, c)
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	exe, _ := hopExe()
	home, _ := filepath.Abs(dt.d.Settings.Home)
	want := []string{"HOP_CLIENT_HOME=" + home, "HOP_FOLDER=" + dt.d.Settings.Folder, exe, "mcp"}
	if got := c.stdio["hop-device"]; !slices.Equal(got, want) || len(c.entries) != 1 {
		t.Fatalf("Claude Code holds %v and %v, want hop-device %v", c.entries, c.stdio, want)
	}
	e := readAgent(dt.d.Settings.Home)
	if e.KeyID == "" || e.Name != "hop" || e.DeviceName != "hop-device" || e.DeviceExe != exe || e.DeviceHome != home || e.DeviceFolder != dt.d.Settings.Folder {
		t.Fatalf("agents.json: %+v", e)
	}
	// saveEntry keeps hop-device's keys.
	data, _ := os.ReadFile(filepath.Join(dt.d.Settings.Home, "agents.json"))
	for _, key := range []string{`"key_id"`, `"name":"hop"`, `"device_name":"hop-device"`, `"device_exe"`, `"device_home"`, `"device_folder"`} {
		if !strings.Contains(string(data), key) {
			t.Errorf("agents.json lacks %s: %s", key, data)
		}
	}
}

// TestDisconnect_RemovesHopDevice: Disconnect removes hop-device before the
// http entry, which goes last, and clears its four keys.
func TestDisconnect_RemovesHopDevice(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{}}
	dt, _ := rvDoor(t, c)
	var calls [][]string
	dt.d.Exec = func(ctx context.Context, args ...string) error {
		calls = append(calls, args)
		return c.exec(ctx, args...)
	}
	dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil)
	calls = nil
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	if len(calls) != 2 || calls[0][5] != "hop-device" || calls[1][5] != "hop" {
		t.Fatalf("ran %q", calls)
	}
	if len(c.entries) != 0 || len(c.stdio) != 0 {
		t.Fatalf("Claude Code still holds %v %v", c.entries, c.stdio)
	}
	if e := readAgent(dt.d.Settings.Home); e != (agentEntry{}) {
		t.Fatalf("agents.json keeps %+v", e)
	}
}

// TestStart_FixesAMovedHopDevice: hop run, started while Claude Code is
// connected, finds hop-device pointing at another hop binary (Hop.app moved)
// and makes it again, through the real command line of the claude stand-in.
func TestStart_FixesAMovedHopDevice(t *testing.T) {
	f := newFakeServer(t)
	root := t.TempDir()
	log := filepath.Join(root, "claude.log")
	claude := filepath.Join(root, "claude")
	os.WriteFile(claude, []byte("#!/bin/sh\necho \"$@\" >> '"+log+"'\n"), 0o755)
	s := Settings{Home: filepath.Join(root, "home"), Folder: filepath.Join(root, "hop"), Door: "127.0.0.1:0",
		App: filepath.Join(root, "app"), ClaudeBin: claude, FakeAgent: filepath.Join(root, "agent.json")}
	os.WriteFile(s.FakeAgent, []byte(`{"answers": []}`), 0o600)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	writePrivate(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-1","name":"hop",`+
		`"device_name":"hop-device","device_exe":"/Applications/Old.app/Contents/MacOS/hop","device_home":"`+s.Home+`","device_folder":"`+s.Folder+`"}}`))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, s, nil) }()
	exe, _ := hopExe()
	waitFor(t, "hop-device to be made again", func() bool {
		data, _ := os.ReadFile(log)
		return strings.Contains(string(data), "mcp add --transport stdio")
	})
	cancel()
	<-done
	data, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	want := []string{"mcp remove --scope user hop-device",
		"mcp add --transport stdio --scope user hop-device -e HOP_CLIENT_HOME=" + s.Home + " -e HOP_FOLDER=" + s.Folder + " -- " + exe + " mcp"}
	if !slices.Equal(lines, want) {
		t.Fatalf("Claude Code was told:\n%s\nwant:\n%s", data, strings.Join(want, "\n"))
	}
	if e := readAgent(s.Home); e.DeviceExe != exe || e.KeyID != "key-1" {
		t.Fatalf("agents.json: %+v", e)
	}
}

// TestSignOut_RemovesHopDevice: hop app's sign out removes hop-device, then
// the http entry.
func TestSignOut_RemovesHopDevice(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{}}
	dt, _ := rvDoor(t, c)
	dt.d.App = true
	dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil)
	var calls [][]string
	dt.d.Exec = func(ctx context.Context, args ...string) error {
		calls = append(calls, args)
		return c.exec(ctx, args...)
	}
	if code, body, _ := dt.call(t, "POST", "/local/v1/signout", "", nil); code != 200 {
		t.Fatalf("sign out: %d %s", code, body)
	}
	if len(calls) != 2 || calls[0][5] != "hop-device" || calls[1][5] != "hop" || len(c.stdio) != 0 || len(c.entries) != 0 {
		t.Fatalf("ran %q; Claude Code holds %v %v", calls, c.entries, c.stdio)
	}
}

// TestConnect_HopDeviceTakenByTheOwner: the owner's own hop-device stays;
// this client's takes the next name.
func TestConnect_HopDeviceTakenByTheOwner(t *testing.T) {
	c := &fakeClaude{entries: map[string]string{}, stdio: map[string][]string{"hop-device": {"the owner's own"}}}
	dt, _ := rvDoor(t, c)
	if code, body, _ := dt.call(t, "POST", "/local/v1/agents/connect", `{"id":"claude-code"}`, nil); code != 200 {
		t.Fatalf("connect: %d %s", code, body)
	}
	if c.stdio["hop-device"][0] != "the owner's own" || c.stdio["hop-device-2"] == nil {
		t.Fatalf("Claude Code holds %v", c.stdio)
	}
	if e := readAgent(dt.d.Settings.Home); e.DeviceName != "hop-device-2" {
		t.Fatalf("agents.json: %+v", e)
	}
	dt.call(t, "POST", "/local/v1/agents/disconnect", `{"id":"claude-code"}`, nil)
	if c.stdio["hop-device"] == nil || c.stdio["hop-device-2"] != nil {
		t.Fatalf("Disconnect: Claude Code holds %v", c.stdio)
	}
}
