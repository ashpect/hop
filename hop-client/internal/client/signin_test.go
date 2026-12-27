package client

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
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
		Name: "MacBook", Token: deviceToken, Username: "maya", Folder: s.Folder}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got %+v", cfg)
	}
	info, err := os.Stat(filepath.Join(s.Home, "config.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config.json: %v %v", info, err)
	}
	if loaded, err := LoadConfig(s.Home); err != nil || !reflect.DeepEqual(loaded, want) {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
	if info, err := os.Stat(s.Folder); err != nil || !info.IsDir() {
		t.Fatalf("the hop folder was not made: %v", err)
	}
}

// A hop folder that already holds things is taken only when the owner says so.
func TestInitAsksBeforeItTakesAFullFolder(t *testing.T) {
	f := newFakeServer(t)
	s := Settings{Home: filepath.Join(t.TempDir(), "home"), Folder: hopFolder(t)}
	ctx := context.Background()
	var out strings.Builder
	opened := false
	_, err := SignIn(ctx, s, f.URL, "MacBook", func(string) error { opened = true; return nil }, &out)
	if err == nil || !strings.Contains(err.Error(), "already holds 2 things, such as atlas") || !strings.Contains(err.Error(), "--use-folder") {
		t.Fatalf("a full folder: %v", err)
	}
	if f.polls != 0 || opened || out.Len() != 0 {
		t.Fatalf("it was refused only after the sign in began: polls %d, browser %v, printed %q", f.polls, opened, out.String())
	}
	s.UseFolder = true
	if _, err := SignIn(ctx, s, f.URL, "MacBook", nil, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	// Signing in again, with no folder named, keeps the folder of last time.
	again, err := SignIn(ctx, Settings{Home: s.Home}, f.URL, "MacBook", nil, &strings.Builder{})
	if err != nil || again.Folder != s.Folder {
		t.Fatalf("signing in again: %q, %v", again.Folder, err)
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

// hop init again keeps the linked folders only for the same account on the
// same server, as hop app's sign in does: another account on this Mac gets
// none of them.
func TestInitKeepsTheLinksOfTheSameAccountOnly(t *testing.T) {
	f := newFakeServer(t)
	s := Settings{Home: filepath.Join(t.TempDir(), "home"), Folder: filepath.Join(t.TempDir(), "hop")}
	ctx := context.Background()
	cfg, err := SignIn(ctx, s, f.URL, "MacBook", nil, &strings.Builder{})
	if err != nil {
		t.Fatal(err)
	}
	linked := []Link{{Folder: "/Users/maya/code/project-atlas-site", Key: ".link-0123456789abcdef"}}
	cfg.Links, cfg.Others = linked, []Config{{Server: f.URL, DeviceID: "dev-device", Username: "dev"}}
	SaveConfig(s.Home, cfg)
	if again, err := SignIn(ctx, Settings{Home: s.Home}, f.URL, "MacBook", nil, &strings.Builder{}); err != nil || !reflect.DeepEqual(again.Links, linked) || !reflect.DeepEqual(again.Others, cfg.Others) {
		t.Fatalf("Maya again: %+v %+v, %v", again.Links, again.Others, err)
	}
	f.mu.Lock()
	f.pollUser = "sana"
	f.mu.Unlock()
	other, err := SignIn(ctx, Settings{Home: s.Home}, f.URL, "MacBook", nil, &strings.Builder{})
	if err != nil || other.Username != "sana" || other.Links != nil {
		t.Fatalf("another account: %q %+v, %v", other.Username, other.Links, err)
	}
	if kept, _ := LoadConfig(s.Home); kept.Links != nil {
		t.Fatalf("config.json keeps %+v", kept.Links)
	} else if o := kept.Others; len(o) != 2 || o[0].Username != "maya" || !reflect.DeepEqual(o[0].Links, linked) || o[0].Token != "" || o[1].Username != "dev" {
		t.Fatalf("config.json keeps of the accounts before: %+v", o)
	}
}
