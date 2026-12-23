package client

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// TestGiveKeys: which resource each file is after the hop folder changed.
// A file is a letter: "a.md=A" is the file A under the name a.md. What was
// held is key:name=file, and a wanted key of "new" is a key no resource had.
func TestGiveKeys(t *testing.T) {
	id := func(file string) fileID { return fileID{Ino: uint64(file[0]), Born: 1} }
	for _, c := range []struct {
		what, held, items, want string
	}{
		{"the first look: the names are the keys", "", "a.md=A b.md=B", "a.md b.md"},
		{"nothing changed", "a.md:a.md=A b.md:b.md=B", "a.md=A b.md=B", "a.md b.md"},
		{"renamed", "a.md:a.md=A b.md:b.md=B", "b.md=B c.md=A", "b.md a.md"},
		{"renamed again", "a.md:c.md=A", "d.md=A", "a.md"},
		{"only its case changed", "Notes.md:Notes.md=A", "notes.md=A", "Notes.md"},
		{"saved as a new file under the old name", "a.md:a.md=A", "a.md=X", "a.md"},
		{"saved with a backup beside it: the name stays the resource", "a.md:a.md=A", "a.md=X a.md~=A", "a.md new"},
		{"two traded names", "a.md:a.md=A b.md:b.md=B", "a.md=B b.md=A", "b.md a.md"},
		{"final set aside, draft made final", "draft:draft=D final:final=F", "final=D final-old=F", "draft final"},
		{"put in the place of a file that is gone", "a.md:a.md=A b.md:b.md=B", "b.md=A", "b.md"},
		{"a new file under a name a renamed one had", "a.md:b.md=A", "a.md=X b.md=A", "new a.md"},
		{"a new file while a renamed one is gone and the server may not know", "a.md:b.md=A", "a.md=X", "new"},
		{"gone and back before the server knew", "a.md:b.md=A", "c.md=A", "a.md"},
		{"a second name of the same file", "a.md:a.md=A", "a.md=A b.md=A", "a.md new"},
		{"one of two names of a file renamed", "a.md:a.md=A b.md:b.md=A", "a.md=A c.md=A", "a.md b.md"},
	} {
		var held []kept
		for _, f := range strings.Fields(c.held) {
			key, rest, _ := strings.Cut(f, ":")
			name, file, _ := strings.Cut(rest, "=")
			held = append(held, kept{Key: key, Name: name, fileID: id(file)})
		}
		var items []Item
		for _, f := range strings.Fields(c.items) {
			name, file, _ := strings.Cut(f, "=")
			items = append(items, Item{Name: name, id: id(file)})
		}
		next := giveKeys(held, items)
		var got []string
		seen := map[string]bool{}
		for i, it := range items {
			if seen[it.key] || next[i].Key != it.key || next[i].Name != it.Name {
				t.Errorf("%s: %s has key %q twice, or is held as %+v", c.what, it.Name, it.key, next[i])
			}
			seen[it.key] = true
			key := it.key
			if !slices.ContainsFunc(held, func(k kept) bool { return k.Key == key }) && len(held) > 0 {
				key = "new"
			}
			got = append(got, key)
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: keys %q, want %q", c.what, s, c.want)
		}
	}
	// A disk that does not keep when a file was made: a number alone proves nothing.
	items := []Item{{Name: "b.md", id: fileID{Ino: 7}}}
	giveKeys([]kept{{Key: "a.md", Name: "a.md", fileID: fileID{Ino: 7}}}, items)
	if items[0].key != "b.md" {
		t.Errorf("another file with a number used again got the key %q", items[0].key)
	}
}

// TestARenamedFileIsTheSameResource: through real files, also renamed while
// hop did not run, and the key finds the file under its new name.
func TestARenamedFileIsTheSameResource(t *testing.T) {
	f := newFakeServer(t)
	dir := hopFolder(t)
	file := filepath.Join(t.TempDir(), "items", "d1.json")
	start := func() *Watcher {
		w := watcherFor(f, dir)
		w.Keys = file
		return w
	}
	look := func(w *Watcher, want ...string) {
		t.Helper()
		if err := w.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range f.lastSync() {
			got = append(got, r.Key+" as "+r.Name)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("registered %q, want %q", got, want)
		}
	}
	mv := func(from, to string) {
		t.Helper()
		if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
			t.Fatal(err)
		}
	}
	w := start()
	look(w, "atlas as atlas", "notes.md as notes.md")
	mv("notes.md", "plans.md")
	look(w, "atlas as atlas", "notes.md as plans.md")
	if it, ok := w.Item("notes.md"); !ok || it.path(dir) != filepath.Join(dir, "plans.md") {
		t.Fatalf("the key does not find the file under its new name: %+v %v", it, ok)
	}

	mv("plans.md", "old plans.md") // while hop does not run
	mv("atlas", "atlas-2026")
	w = start()
	look(w, "atlas as atlas-2026", "notes.md as old plans.md")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the file of the keys: %v %v", info, err)
	}

	// A new file under the old name is a resource of its own, and stays it.
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("new"), 0o644)
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	fresh := f.lastSync()[1].Key
	if !strings.HasPrefix(fresh, ".item-") {
		t.Fatalf("a new file under a renamed one's old name has the key %q", fresh)
	}
	w = start()
	look(w, "atlas as atlas-2026", fresh+" as notes.md", "notes.md as old plans.md")

	// The server cannot be reached while the renamed file goes and another
	// comes: the new one never gets its key, and with it its grants.
	reach := w.Sync
	w.Sync = func(context.Context, []wire.ClientResource) ([]wire.SyncedResource, error) {
		return nil, os.ErrDeadlineExceeded
	}
	os.Remove(filepath.Join(dir, "old plans.md"))
	os.Remove(filepath.Join(dir, "notes.md"))
	w.Once(context.Background())
	os.WriteFile(filepath.Join(dir, "other.md"), []byte("x"), 0o644)
	w.Once(context.Background())
	w.Sync = reach
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keys(f.lastSync()); len(got) != 2 || got[0] != "atlas" || got[1] == "notes.md" || got[1] == fresh {
		t.Fatalf("keys %q", got)
	}

	// A file of keys that cannot be read never stops the hop folder.
	os.WriteFile(file, []byte("{"), 0o600)
	if err := start().Once(context.Background()); err != nil {
		t.Fatal(err)
	}
}
