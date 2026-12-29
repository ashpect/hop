package client

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHopCLI: hop CLI's commands against a hop run, through its local API:
// status, link, unlink, connect and signout, which ends hop run.
func TestHopCLI(t *testing.T) {
	f := newFakeServer(t)
	root := t.TempDir()
	s := Settings{Home: filepath.Join(root, "home"), Folder: filepath.Join(root, "hop"), Door: "127.0.0.1:0",
		App: filepath.Join(root, "app"), ClaudeBin: filepath.Join(root, "no-claude"), FakeAgent: filepath.Join(root, "agent.json")}
	os.WriteFile(s.FakeAgent, []byte(`{"answers": []}`), 0o600)
	ctx := context.Background()
	said := func(do func(out io.Writer) error) (string, error) {
		var out bytes.Buffer
		err := do(&out)
		return out.String(), err
	}
	status := func() (string, error) { return said(func(o io.Writer) error { return Status(ctx, s, o) }) }

	if _, err := status(); err != ErrNotSetUp {
		t.Fatalf("status before hop init: %v", err)
	}
	if _, err := SignIn(ctx, s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if out, err := status(); err != ErrNotRunning || out != "This device is hop@maya-macbook on "+f.URL+".\n" {
		t.Fatalf("status with no hop run: %v %q", err, out)
	}
	for what, do := range map[string]func(io.Writer) error{
		"connect": func(o io.Writer) error { return ConnectAgent(ctx, s, true, o) },
		"link":    func(o io.Writer) error { return LinkFolder(ctx, s, root, o) },
		"signout": func(o io.Writer) error { return SignOut(ctx, s, o) },
	} {
		if _, err := said(do); err != ErrNotRunning {
			t.Fatalf("%s with no hop run: %v", what, err)
		}
	}

	addr := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- Run(ctx, s, func(a string) { addr <- a }) }()
	select {
	case s.Door = <-addr:
	case err := <-done:
		t.Fatalf("hop run ended at once: %v", err)
	}
	// hop init signs nothing in under a hop that runs: its credential would end.
	if _, err := SignIn(ctx, s, f.URL, "MacBook", nil, io.Discard); err != ErrRunning {
		t.Fatalf("hop init while hop run runs: %v", err)
	}
	out, err := status()
	for _, want := range []string{"hop is running.", "Server      " + f.URL, "Account     maya", "Device      MacBook (hop@maya-macbook)",
		"Hop folder  " + s.Folder, "Claude Code not found on this device", "Waiting     nothing"} {
		if err != nil || !strings.Contains(out, want) {
			t.Fatalf("status: %v, no %q in\n%s", err, want, out)
		}
	}
	// The key is handed out for the secret only, and each command takes a new one.
	secret, _ := os.ReadFile(filepath.Join(s.Home, "door-secret"))
	if err := (&localAPI{base: "http://" + s.Door}).call(ctx, "GET", "/open?k=wrong", nil, nil); err == nil || err.Error() != "run hop open to open hop" {
		t.Fatalf("a wrong secret: %v", err)
	}
	if _, err := status(); err != nil {
		t.Fatal(err)
	}
	if next, _ := os.ReadFile(filepath.Join(s.Home, "door-secret")); string(next) == string(secret) {
		t.Fatal("the secret a command used is still the door's")
	}

	project := filepath.Join(root, "project")
	os.MkdirAll(project, 0o755)
	os.WriteFile(filepath.Join(project, "plan.md"), []byte("the plan\n"), 0o644)
	real, _ := filepath.EvalSymlinks(project)
	link := func(folder string) (string, error) {
		return said(func(o io.Writer) error { return LinkFolder(ctx, s, folder, o) })
	}
	unlink := func(folder string) (string, error) {
		return said(func(o io.Writer) error { return UnlinkFolder(ctx, s, folder, o) })
	}
	if out, err := link(project); err != nil || !strings.HasPrefix(out, "project is linked, where it is.") {
		t.Fatalf("link: %v %q", err, out)
	}
	if cfg, _ := LoadConfig(s.Home); len(cfg.Links) != 1 || cfg.Links[0].Folder != real {
		t.Fatalf("config.json after link: %+v", cfg.Links)
	}
	if out, _ := status(); !strings.Contains(out, "Linked      "+real) {
		t.Fatalf("status after link:\n%s", out)
	}
	if _, err := link(project); err == nil || err.Error() != "That folder is linked already." {
		t.Fatalf("link again: %v", err)
	}
	if _, err := link(""); err == nil || !strings.Contains(err.Error(), "hop link <folder>") {
		t.Fatalf("link with no folder: %v", err)
	}
	if out, err := unlink(project); err != nil || out != "project is not linked any more. The folder itself is as it was.\n" {
		t.Fatalf("unlink: %v %q", err, out)
	}
	if cfg, _ := LoadConfig(s.Home); len(cfg.Links) != 0 {
		t.Fatalf("config.json after unlink: %+v", cfg.Links)
	}
	if _, err := os.Stat(filepath.Join(project, "plan.md")); err != nil {
		t.Fatal("unlink touched the folder")
	}
	if _, err := unlink(project); err == nil || err.Error() != "That folder is not linked." {
		t.Fatalf("unlink again: %v", err)
	}
	if _, err := said(func(o io.Writer) error { return ConnectAgent(ctx, s, true, o) }); err == nil || !strings.Contains(err.Error(), "Claude Code was not found") {
		t.Fatalf("connect with no Claude Code: %v", err)
	}

	// hop signout: the server is told, hop run ends well, and the device comes back at the next hop init.
	if out, err := said(func(o io.Writer) error { return SignOut(ctx, s, o) }); err != nil || !strings.HasPrefix(out, "Signed out on this device") {
		t.Fatalf("signout: %v %q", err, out)
	}
	if err := <-done; err != nil {
		t.Fatalf("hop run after hop signout ended with %v", err)
	}
	f.mu.Lock()
	signouts := f.signouts
	f.mu.Unlock()
	if cfg, err := LoadConfig(s.Home); err != ErrNotSetUp || cfg.Token != "" || cfg.DeviceID != f.id || signouts != 1 {
		t.Fatalf("after signout: %v %+v, the server was told %d times", err, cfg, signouts)
	}
	if _, err := os.Stat(filepath.Join(s.Home, "door-secret")); err == nil {
		t.Fatal("the door's secret outlived hop run")
	}
	if _, err := SignIn(ctx, s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	ids := f.deviceIDs
	f.mu.Unlock()
	if len(ids) != 2 || ids[0] != "" || ids[1] != f.id {
		t.Fatalf("hop init after hop signout asked for the devices %q, want the same device again", ids)
	}
}

// TestAskInit: in a terminal hop init asks for the server and the hop folder
// it was not given, and for nothing it was given or kept.
func TestAskInit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := Settings{Home: filepath.Join(home, ".hop-client")}
	var out bytes.Buffer
	got, server, err := AskInit(strings.NewReader("\n~/shared\n"), &out, s, "")
	if err != nil || server != defaultServer || got.Folder != filepath.Join(home, "shared") {
		t.Fatalf("asked: %v %q %q\n%s", err, server, got.Folder, out.String())
	}
	if !strings.Contains(out.String(), "The hop server ["+defaultServer+"]: ") || !strings.Contains(out.String(), "The hop folder [") {
		t.Fatalf("the questions: %q", out.String())
	}
	out.Reset()
	got, server, err = AskInit(strings.NewReader("\n"), &out, s, "http://127.0.0.1:3931")
	if want, _ := s.folder(""); err != nil || server != "http://127.0.0.1:3931" || got.Folder != want {
		t.Fatalf("an empty answer: %v %q %q", err, server, got.Folder)
	}
	s.Folder = filepath.Join(home, "given")
	out.Reset()
	if got, server, err = AskInit(strings.NewReader(""), &out, s, "http://127.0.0.1:3931"); err != nil || out.Len() != 0 || got.Folder != s.Folder {
		t.Fatalf("with both given: %v %q %q", err, out.String(), got.Folder)
	}
	if _, _, err := AskInit(strings.NewReader(""), &out, Settings{Home: s.Home}, ""); err == nil {
		t.Fatal("no answer at all was taken")
	}
	// A script's hop init reads the null device, and a pipe: neither is asked anything.
	null, _ := os.Open(os.DevNull)
	defer null.Close()
	r, w, _ := os.Pipe()
	defer r.Close()
	defer w.Close()
	if Terminal(null) || Terminal(r) {
		t.Fatal("the null device or a pipe counts as a terminal")
	}
}

// TestOffAMac: what differs where hop does not run on a Mac.
func TestOffAMac(t *testing.T) {
	was := goos
	t.Cleanup(func() { goos = was })
	home := t.TempDir()
	t.Setenv("HOME", home)

	goos = "darwin"
	if f, _ := (Settings{}).folder(""); f != filepath.Join(home, "Desktop", "hop-shared") {
		t.Fatalf("the hop folder on a Mac: %s", f)
	}
	if Words("This Mac could not keep the link.") != "This Mac could not keep the link." {
		t.Fatal("a Mac's own words were changed")
	}

	goos = "linux"
	if f, _ := (Settings{}).folder(""); f != filepath.Join(home, "hop-shared") {
		t.Fatalf("the hop folder with no Desktop: %s", f)
	}
	os.Mkdir(filepath.Join(home, "Desktop"), 0o755)
	if f, _ := (Settings{}).folder(""); f != filepath.Join(home, "Desktop", "hop-shared") {
		t.Fatalf("the hop folder with a Desktop: %s", f)
	}
	if got := Words("Claude Code was not found on this Mac"); got != "Claude Code was not found on this computer" {
		t.Fatalf("the words: %q", got)
	}
	// No sandbox there: a run that needs one is refused, and runs only when the owner switched it off.
	s := Settings{Home: t.TempDir(), ClaudeBin: filepath.Join(t.TempDir(), "claude"), Sandbox: true}
	os.WriteFile(s.ClaudeBin, []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code": {"key_id": "key-1", "name": "hop"}}`), 0o600)
	if _, err := (&claudeAgent{s: s}).claude(); err != noSandbox {
		t.Fatalf("a run with no sandbox: %v", err)
	}
	s.Sandbox = false
	if cl, err := (&claudeAgent{s: s}).claude(); err != nil || cl.Sandbox {
		t.Fatalf("HOP_SANDBOX=off: %v", err)
	}
}
