package client

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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
		{"a second name of a file, while one of its first name is gone", "b.md:a.md=B a.md:a.md=A", "B.md=B a.md=B", "new b.md"},
		{"a new file whose name is that of a gone one but for its case", "Notes.md:Notes.md=A", "notes.md=X", "new"},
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
	if items[0].key == "a.md" {
		t.Error("another file with a number used again got the key of the first")
	}
	if id := idOf(madeUp{}); id.Born != 0 {
		t.Errorf("a number FAT made up counts as the file's own: %+v", id)
	}
	// The server keeps a key without the spaces around it, and hands runs out with that.
	items = []Item{{Name: "notes.md ", id: id("A")}}
	if giveKeys(nil, items); items[0].key != "notes.md" {
		t.Errorf("the key %q is not the one the server keeps", items[0].key)
	}
}

// madeUp is an empty file on a FAT disk.
type madeUp struct{ os.FileInfo }

func (madeUp) Sys() any {
	return &syscall.Stat_t{Ino: 1<<64 - 8, Birthtimespec: syscall.Timespec{Sec: 1797993888}}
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

	// The file cannot be written: what is known by its name goes on, also over
	// a restart, and a new item waits until its random key is kept.
	items := filepath.Dir(file)
	os.Chmod(items, 0o500)
	defer os.Chmod(items, 0o700)
	known := keys(f.lastSync())[1]
	mv("other.md", "other-2.md")
	os.WriteFile(filepath.Join(dir, "waits.md"), []byte("x"), 0o644)
	look(w, "atlas as atlas-2026", known+" as other-2.md")
	w = start()
	look(w, "atlas as atlas-2026", known+" as other-2.md")
	os.Chmod(items, 0o700)
	w.Once(context.Background())
	if got := keys(f.lastSync()); len(got) != 3 || got[1] != known {
		t.Fatalf("keys %q once the file can be written again", got)
	}

	// A file of keys that cannot be read: nothing is sent, so nothing is lost.
	os.WriteFile(file, []byte("{"), 0o600)
	before := len(f.syncs)
	if err := start().Once(context.Background()); err == nil || len(f.syncs) != before {
		t.Fatalf("a broken file of keys: %v, %d lists sent", err, len(f.syncs)-before)
	}
}

// TestNamesThatDifferOnlyBySpaces: the server keeps a key without the spaces
// around it and refuses a whole list that has one twice, so of such names one
// has it: the name that is the key, else the first.
func TestNamesThatDifferOnlyBySpaces(t *testing.T) {
	f := newFakeServer(t)
	dir := hopFolder(t)
	file := filepath.Join(t.TempDir(), "items", "d1.json")
	var w *Watcher
	start := func() {
		w = watcherFor(f, dir)
		w.Keys = file
	}
	look := func() map[string]string { // the key of each name
		t.Helper()
		if err := w.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		got, names := map[string]string{}, map[string]string{}
		for _, r := range f.lastSync() {
			if other, ok := names[r.Key]; ok {
				t.Fatalf("%q and %q have the key %q", other, r.Name, r.Key)
			}
			got[r.Name], names[r.Key] = r.Key, r.Name
		}
		return got
	}
	add := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	start()
	look()
	add(" notes.md") // before notes.md in the list
	add("notes.md ")
	first := look()
	if len(first) != 4 || first["notes.md"] != "notes.md" {
		t.Fatalf("keys %q", first)
	}
	if again := look(); !maps.Equal(again, first) {
		t.Errorf("the next look: keys %q, were %q", again, first)
	}
	start()
	if again := look(); !maps.Equal(again, first) {
		t.Errorf("after a restart: keys %q, were %q", again, first)
	}

	// The file of a hop that gave all three the one key.
	twice := func() {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.NewReplacer(first[" notes.md"], "notes.md", first["notes.md "], "notes.md").Replace(string(data))
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil || strings.Count(s, `"key":"notes.md"`) != 3 {
			t.Fatalf("%v: %s", err, s)
		}
	}
	twice()
	start()
	if first = look(); len(first) != 4 || first["notes.md"] != "notes.md" {
		t.Errorf("with one key kept for three names: keys %q", first)
	}
	twice()
	data, _ := os.ReadFile(file) // and notes.md was renamed since
	os.WriteFile(file, []byte(strings.Replace(string(data), `"name":"notes.md"`, `"name":"plans.md"`, 1)), 0o600)
	os.Rename(filepath.Join(dir, "notes.md"), filepath.Join(dir, "plans.md"))
	start()
	if first = look(); len(first) != 4 || first["plans.md"] != "notes.md" {
		t.Errorf("with one key kept for three names, one renamed: keys %q", first)
	}
	os.Rename(filepath.Join(dir, "plans.md"), filepath.Join(dir, "notes.md"))
	look()
	twice()
	os.Remove(filepath.Join(dir, "notes.md"))
	start()
	if got := look(); len(got) != 3 || got[" notes.md"] == "notes.md" || got["notes.md "] == "notes.md" {
		t.Errorf("another file got the key of the one that is gone: %q", got)
	}

	// No name is the key itself.
	items := []Item{{Name: " a.md", id: fileID{1, 1}}, {Name: "a.md ", id: fileID{2, 1}}}
	giveKeys(nil, items)
	if items[0].key != "a.md" || !strings.HasPrefix(items[1].key, randomKey) {
		t.Errorf("keys %q and %q", items[0].key, items[1].key)
	}
}
