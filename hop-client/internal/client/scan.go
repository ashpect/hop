package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// Item is one item at the top of the hop folder, or a linked folder: one
// resource. A folder is one thing, whatever is inside comes with it
// (02-resources.md).
type Item struct {
	Name   string // its name in the hop folder, or a linked folder's own name
	Folder bool
	About  string // "File · 14 KB", "Folder · 128 files"
	Link   string // a linked folder's real path, outside the hop folder; "" for an item of the hop folder

	key string // the resource's key, never a path: kept in items/ (keys.go), or a linked folder's in config.json
	id  fileID // an item of the hop folder: the file, under any name
}

// path is where the item is on this Mac.
func (it Item) path(folder string) string {
	if it.Link != "" {
		return it.Link
	}
	return filepath.Join(folder, it.Name)
}

// actions are the item's own actions: a linked folder has read and ask,
// never write.
func (it Item) actions() []wire.Action {
	if it.Link != "" {
		return fileActions[:2:2]
	}
	return fileActions
}

// Kind is the resource's kind as the server holds it.
func (it Item) Kind() string {
	if it.Folder {
		return "folder"
	}
	return "file"
}

// fileActions are the three actions of a file or a folder, all on at the
// start (decision 37; docs/internals.md, part 2).
var fileActions = []wire.Action{
	{Name: "read", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "file"}},
	{Name: "ask", Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}},
	{Name: "write", Needs: wire.Needs{Kind: "instruction"}, Gives: wire.Gives{Kind: "version"}},
}

// errNoFolder: the hop folder itself is not there (renamed, moved, or on a
// disk that is not connected).
var errNoFolder = errors.New("the hop folder is missing; its resources stay as they are until it is back")

// Scan lists the items at the top of the hop folder. Hidden items, links,
// and names the server cannot take are left out. A missing folder is
// errNoFolder, never an empty list: that would take every resource away.
func Scan(folder string) ([]Item, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoFolder
	}
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, e := range entries {
		name := e.Name()
		if !shareable(e) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		it := Item{Name: name, Folder: e.IsDir(), About: "File · " + sizeWords(info.Size()), id: idOf(filepath.Join(folder, name), info)}
		if it.Folder {
			it.About = folderAbout(filepath.Join(folder, name))
		} else if box.Secret(e) {
			it.About += mayHoldSecrets
		}
		items = append(items, it)
	}
	if _, err := os.Stat(folder); err != nil { // moved while it was looked at: the list may be cut short
		return nil, errNoFolder
	}
	return items, nil
}

// mayHoldSecrets ends the owner's line of what is named like a secret.
const mayHoldSecrets = " · may hold secrets"

// folderAbout is what a folder is, "Folder · 128 files": the files a copy
// of it would hold. It warns the owner when one is named like a secret.
func folderAbout(dir string) string {
	n, secrets := box.Count(dir)
	files := "files"
	if n == 1 {
		files = "file"
	}
	about := fmt.Sprintf("Folder · %d %s", n, files)
	if secrets {
		about += mayHoldSecrets
	}
	return about
}

// shareable says whether an item at the top of the hop folder is a resource.
func shareable(e fs.DirEntry) bool {
	return !strings.HasPrefix(e.Name(), ".") && usableName(e.Name()) && (e.Type().IsRegular() || e.IsDir())
}

// usableName holds to the server's rule for a name: 1 to 180 characters
// after trimming, no control characters.
func usableName(name string) bool {
	if !utf8.ValidString(name) || strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 180 {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsControl)
}

func sizeWords(n int64) string {
	switch {
	case n == 1:
		return "1 byte"
	case n < 1<<10:
		return fmt.Sprintf("%d bytes", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", (n+1<<9)>>10)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// resources is the device's whole list as the server takes it.
func resources(items []Item) []wire.ClientResource {
	list := make([]wire.ClientResource, 0, len(items))
	for _, it := range items {
		list = append(list, wire.ClientResource{Key: it.key, Name: it.Name, Kind: it.Kind(), About: it.About, Actions: it.actions()})
	}
	return list
}

// Watcher keeps the server's list of this device's resources the same as
// the hop folder and the linked folders: an item that comes is registered
// with every action on, one that gets another name stays what it was, and one
// that leaves is taken off.
//
// ponytail: it looks every few seconds rather than asking macOS for file
// events, and counts a folder's files each time; fine for a hop folder of
// a few items, revisit for folders of many thousands of files.
type Watcher struct {
	Folder string
	Every  time.Duration
	// Sync sends the whole list, and gives what the server holds for it.
	Sync func(ctx context.Context, list []wire.ClientResource) ([]wire.SyncedResource, error)
	// Extra is the custom resources, sent in the same whole list. An error
	// sends nothing that round.
	Extra func(ctx context.Context) ([]wire.ClientResource, error)
	// Links is the linked folders kept in config.json; nil for none. Unlink
	// takes the one of a key, gone, out of config.json.
	Links  func() []Link
	Unlink func(key string)
	// Keys is the file that keeps the items' keys across renames; "" keeps
	// them only while the watcher lives.
	Keys string

	look      sync.Mutex // one look at a time: the watcher's own, or the door's at once
	kick      chan struct{}
	mu        sync.Mutex
	items     map[string]Item
	ids       map[string]string     // the server's id of each key it took, from its last answer
	counts    map[string]counted    // each linked folder's about line, by key; only Once uses it
	seen      []Item                // the hop folder's items at the last look that could read it, or nil; only Once uses it
	held      []kept                // the hop folder's items, and those gone that the server may still have; only Once uses it
	wrote     []byte                // held, as the file Keys has it
	unwritten bool                  // the file could not be written, and that was said
	sent      []byte                // the list the server last took
	took      []wire.ClientResource // the custom resources of that list
	refused   []byte                // the last list the server refused for a custom resource: not sent again
	said      string                // that refusal, said once
}

// Run looks at the hop folder until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	t := time.NewTicker(w.Every)
	defer t.Stop()
	said := ""
	for {
		err := w.Once(ctx)
		if err == nil {
			said = ""
		} else if ctx.Err() == nil && err.Error() != said { // said once, not on every look
			said = err.Error()
			slog.Warn("the hop folder could not be registered; trying again", "hop_folder", w.Folder, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-w.kicks():
		}
	}
}

// Once looks at the hop folder and the linked folders now, and sends the
// list when it changed.
//
// While the hop folder cannot be read, its resources stay as they were at the
// last look that could, the rest of the list goes on, and the error says that
// it is away. When hop does not know the folder's list, nothing is sent: only
// what the owner answered of custom resources is taken up.
func (w *Watcher) Once(ctx context.Context) error {
	w.look.Lock()
	defer w.look.Unlock()
	answers := func() {
		if w.Extra != nil {
			w.Extra(ctx)
		}
	}
	items, away := Scan(w.Folder)
	switch {
	case away == nil:
		w.seen = append([]Item{}, items...)
	case w.seen != nil:
		items = slices.Clone(w.seen)
	default: // hop started without it
		answers()
		return away
	}
	there := len(items)
	items, err := w.keep(items)
	if err != nil {
		answers()
		return err
	}
	var linked []Item
	if w.Links != nil {
		var gone []string
		linked, gone = w.scanLinks(w.Links())
		for _, key := range gone {
			w.Unlink(key)
		}
	}
	byKey := make(map[string]Item, len(items)+len(linked))
	for _, it := range append(slices.Clip(items), linked...) {
		byKey[it.key] = it
	}
	w.mu.Lock()
	w.items = byKey // before the store of custom resources is read: one that is damaged stops no run of a file
	w.mu.Unlock()
	files := append(resources(items), resources(linked)...)
	list := slices.Clip(files)
	var extra []wire.ClientResource
	if w.Extra != nil {
		if extra, err = w.Extra(ctx); err != nil {
			return err
		}
		list = append(list, extra...)
	}
	data, _ := json.Marshal(list)
	full := data
	w.mu.Lock()
	same := bytes.Equal(data, w.sent) || bytes.Equal(data, w.refused)
	taken, took := w.sent != nil, w.took
	w.mu.Unlock()
	if same {
		return away
	}
	held, err := w.Sync(ctx, list)
	// A server that refuses linked folders (one older than them) never stops
	// the hop folder: the list goes again without them, and they wait in
	// config.json. They are tried first, so a custom resource the server
	// takes is not blamed for them.
	withoutLinks := func(customs []wire.ClientResource) {
		if len(linked) == 0 || !refusedList(err) {
			return
		}
		cut := append(resources(items), customs...)
		if held, err = w.Sync(ctx, cut); err == nil {
			w.mu.Lock()
			w.refused = full
			w.mu.Unlock()
			slog.Warn("the server refused the linked folders; the hop folder is registered without them")
			list = cut
		}
	}
	withoutLinks(extra)
	var he *HTTPError
	if err != nil && errors.As(err, &he) && he.Status == http.StatusBadRequest && len(extra) > 0 {
		// A custom resource the server refuses never stops the files, and
		// never takes away the custom resources the server took before: a
		// resource left out goes, with every grant on it.
		w.mu.Lock()
		w.refused = full
		said := w.said == err.Error()
		w.said = err.Error()
		w.mu.Unlock()
		if !taken {
			return err
		}
		if !said {
			slog.Warn("the server refused a custom resource; the last custom resources it took are kept", "err", err)
		}
		extra, list = took, append(slices.Clip(files), took...)
		held, err = w.Sync(ctx, list)
		withoutLinks(took)
	}
	if err != nil {
		return err
	}
	data, _ = json.Marshal(list)
	ids := make(map[string]string, len(held))
	for _, h := range held {
		ids[h.Key] = h.ID
	}
	w.mu.Lock()
	w.sent, w.took, w.ids = data, extra, ids
	w.mu.Unlock()
	w.hold(w.held[:there]) // the server let go of what is gone
	slog.Info("registered the hop folder", "resources", len(list))
	return away
}

// refusedList says the server answered a list and refused it: a 4xx, but
// never a credential it no longer knows.
func refusedList(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status/100 == 4 && he.Status != http.StatusUnauthorized
}

// Kick asks for a look at the hop folder now, as after a new version is saved.
func (w *Watcher) Kick() {
	select {
	case w.kicks() <- struct{}{}:
	default:
	}
}

func (w *Watcher) kicks() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.kick == nil {
		w.kick = make(chan struct{}, 1)
	}
	return w.kick
}

// ID is the server's id of the resource of a key, or "" until the server
// gave one.
func (w *Watcher) ID(key string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ids[key]
}

// Item is this device's own list: the item of a key, as last seen in the
// hop folder or the linked folders.
func (w *Watcher) Item(key string) (Item, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	it, ok := w.items[key]
	return it, ok
}
