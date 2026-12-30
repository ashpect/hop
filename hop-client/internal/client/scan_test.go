package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// hopFolder is a hop folder with a file, a folder, and what is never a resource.
func hopFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "hop")
	files := map[string]string{
		"notes.md":                strings.Repeat("n", 14*1024),
		"atlas/plan.md":           "Client A's launch is planned for 14 March.\n",
		"atlas/sub/deep.md":       "deep",
		"atlas/.git/HEAD":         "ref: refs/heads/main",
		"atlas/.env":              "KEY=secret",
		".DS_Store":               "x",
		".hidden-folder/file.txt": "x",
	}
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "notes.md"), filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// watcherFor registers folder with the fake server.
func watcherFor(f *fakeServer, folder string) *Watcher {
	api := &API{Base: f.URL, Token: deviceToken}
	return &Watcher{Folder: folder, Every: time.Hour, Sync: func(ctx context.Context, list []wire.ClientResource) ([]wire.SyncedResource, error) {
		var held wire.SyncResourcesResponse
		_, err := api.Call(ctx, "PUT", "/api/v1/client/resources", wire.SyncResourcesRequest{Resources: list}, &held)
		return held.Resources, err
	}}
}

func keys(list []wire.ClientResource) []string {
	var out []string
	for _, r := range list {
		out = append(out, r.Key)
	}
	return out
}

func TestD37_RegistersTopItems(t *testing.T) {
	f := newFakeServer(t)
	w := watcherFor(f, hopFolder(t))
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []wire.ClientResource{
		{Key: "atlas", Name: "atlas", Kind: "folder", About: "Folder · 2 files", Actions: fileActions},
		{Key: "notes.md", Name: "notes.md", Kind: "file", About: "File · 14 KB", Actions: fileActions},
	}
	if got := f.lastSync(); !reflect.DeepEqual(got, want) {
		t.Fatalf("registered %+v\nwant %+v", got, want)
	}
	// The three actions, as the contract writes them; the server starts each one on.
	data, _ := json.Marshal(fileActions)
	const contract = `[{"name":"read","needs":{"kind":"nothing"},"gives":{"kind":"file"}},` +
		`{"name":"ask","needs":{"kind":"question"},"gives":{"kind":"text"}},` +
		`{"name":"write","needs":{"kind":"instruction"},"gives":{"kind":"version"}}]`
	if string(data) != contract {
		t.Fatalf("actions are %s", data)
	}
	if _, ok := w.Item("link.md"); ok {
		t.Fatal("a link is never a resource")
	}
}

func TestWatcherFollowsTheHopFolder(t *testing.T) {
	f := newFakeServer(t)
	dir := hopFolder(t)
	w := watcherFor(f, dir)
	ctx := context.Background()
	step := func(what string, want ...string) {
		t.Helper()
		if err := w.Once(ctx); err != nil {
			t.Fatal(err)
		}
		if got := keys(f.lastSync()); !slices.Equal(got, want) {
			t.Fatalf("%s: registered %v, want %v", what, got, want)
		}
	}
	step("start", "atlas", "notes.md")
	w.Once(ctx)
	if n := len(f.syncs); n != 1 {
		t.Fatalf("a folder that did not change is not sent again, but %d syncs were made", n)
	}

	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0o644)
	step("add", "atlas", "new.txt", "notes.md")

	os.Remove(filepath.Join(dir, "notes.md"))
	step("remove", "atlas", "new.txt")

	// The owner's line of a file named like a key warns.
	key := filepath.Join(dir, "server.pem")
	os.WriteFile(key, []byte("key"), 0o600)
	step("a key by itself", "atlas", "new.txt", "server.pem")
	if about := f.lastSync()[2].About; about != "File · 3 bytes · may hold secrets" {
		t.Fatalf("a key by itself: %q", about)
	}
	os.Remove(key)
	step("the key gone", "atlas", "new.txt")

	os.Rename(filepath.Join(dir, "new.txt"), filepath.Join(dir, "renamed.txt"))
	step("rename", "atlas", "new.txt")
	if name := f.lastSync()[1].Name; name != "renamed.txt" {
		t.Fatalf("a renamed file is registered as %q", name)
	}

	os.MkdirAll(filepath.Join(dir, "atlas", "more", "deeper"), 0o755)
	os.WriteFile(filepath.Join(dir, "atlas", "more", "deeper", "x.md"), []byte("x"), 0o644)
	step("a folder inside a folder", "atlas", "new.txt")
	if about := f.lastSync()[0].About; about != "Folder · 3 files" {
		t.Fatalf("a nested folder is part of its folder: %q", about)
	}

	// The owner's line warns while something in the folder is named like a secret.
	deeper := filepath.Join(dir, "atlas", "more", "deeper")
	os.Rename(filepath.Join(deeper, "x.md"), filepath.Join(deeper, "secrets.yaml"))
	step("a secret in a folder", "atlas", "new.txt")
	if about := f.lastSync()[0].About; about != "Folder · 3 files · may hold secrets" {
		t.Fatalf("a folder that holds a secret: %q", about)
	}
	os.Rename(filepath.Join(deeper, "secrets.yaml"), filepath.Join(deeper, "x.md"))
	step("the secret gone", "atlas", "new.txt")
	if about := f.lastSync()[0].About; about != "Folder · 3 files" {
		t.Fatalf("a folder whose secret is gone: %q", about)
	}

	// The hop folder itself is gone, as when it was moved: nothing is sent, so
	// no resource, switch or grant is lost, and it goes on when it is back.
	away := dir + "-moved"
	os.Rename(dir, away)
	before := len(f.syncs)
	if err := w.Once(ctx); !errors.Is(err, errNoFolder) {
		t.Fatalf("a missing hop folder: %v", err)
	}
	os.Rename(away, dir)
	if err := w.Once(ctx); err != nil || len(f.syncs) != before {
		t.Fatalf("a missing hop folder made %d syncs, %v", len(f.syncs)-before, err)
	}

	// An empty hop folder is the owner's doing, and takes its resources away.
	os.RemoveAll(filepath.Join(dir, "atlas"))
	os.Remove(filepath.Join(dir, "renamed.txt"))
	os.Remove(filepath.Join(dir, "link.md"))
	step("the hop folder was emptied")
}

// TestScanOfAHopFolderMovedOnTheWay: a list cut short by a move of the hop
// folder is never sent, so the items it did not reach are not taken away.
func TestScanOfAHopFolderMovedOnTheWay(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "0", "hop")
	for i := range 2000 { // a folder that takes a moment to count, then z.txt
		p := filepath.Join(dir, "a-big", fmt.Sprint(i%20), fmt.Sprint(i))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o644)
	}
	os.WriteFile(filepath.Join(dir, "z.txt"), []byte("z"), 0o644)
	start := time.Now()
	Scan(dir)
	half := time.Since(start) / 2
	for i := 1; i <= 20; i++ {
		to := filepath.Join(root, fmt.Sprint(i), "hop")
		os.MkdirAll(filepath.Dir(to), 0o755)
		moved := make(chan struct{})
		go func() { time.Sleep(half); os.Rename(dir, to); close(moved) }()
		items, err := Scan(dir)
		<-moved
		if (err == nil && len(items) != 2) || (err != nil && !errors.Is(err, errNoFolder)) {
			t.Fatalf("a scan during move %d: %v %v", i, items, err)
		}
		dir = to
	}
}

func TestSizeWords(t *testing.T) {
	cases := map[int64]string{0: "0 bytes", 1: "1 byte", 900: "900 bytes", 14 * 1024: "14 KB", 3 << 20: "3.0 MB", 5 << 30: "5.0 GB"}
	for n, want := range cases {
		if got := sizeWords(n); got != want {
			t.Errorf("sizeWords(%d) = %q, want %q", n, got, want)
		}
	}
}
