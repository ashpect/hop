package client

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestD40_InitSignsIn(t *testing.T) {
	f := newFakeServer(t)
	s := Settings{Home: filepath.Join(t.TempDir(), "home"), Folder: filepath.Join(t.TempDir(), "Desktop", "hop")}
	var opened string
	var out strings.Builder
	cfg, err := SignIn(context.Background(), s, f.URL+"/", "MacBook", func(u string) error { opened = u; return nil }, &out)
	if err != nil {
		t.Fatal(err)
	}
	if opened != f.URL+"/device?code=HOP-7F3KQZ" || !strings.Contains(out.String(), "HOP-7F3KQZ") {
		t.Fatalf("opened %q, printed %q", opened, out.String())
	}
	if f.polls != 2 {
		t.Fatalf("polled %d times, want a wait and an answer", f.polls)
	}
	want := Config{Server: f.URL, DeviceID: "c4e8a2f6-1d3b-4f9a-a7c5-0e2d8b6f1a94", Ident: "hop@maya-macbook",
		Name: "MacBook", Token: deviceToken, Username: "maya"}
	if cfg != want {
		t.Fatalf("got %+v", cfg)
	}
	info, err := os.Stat(filepath.Join(s.Home, "config.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config.json: %v %v", info, err)
	}
	if loaded, err := LoadConfig(s.Home); err != nil || loaded != want {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
	if info, err := os.Stat(s.Folder); err != nil || !info.IsDir() {
		t.Fatalf("the hop folder was not made: %v", err)
	}
}

func TestInitNeedsAServerAddress(t *testing.T) {
	s := Settings{Home: t.TempDir(), Folder: t.TempDir()}
	for _, bad := range []string{"", "127.0.0.1:3931", "ftp://x"} {
		if _, err := SignIn(context.Background(), s, bad, "Mac", nil, &strings.Builder{}); err == nil {
			t.Fatalf("%q was taken", bad)
		}
	}
	if _, err := LoadConfig(t.TempDir()); err != ErrNotSetUp {
		t.Fatalf("no config.json: %v", err)
	}
}
