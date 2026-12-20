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
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// Item is one item at the top of the hop folder: one resource. A folder is
// one thing, whatever is inside comes with it (02-resources.md).
type Item struct {
	Name   string // its name in the hop folder: the resource's key and name
	Folder bool
	About  string // "File · 14 KB", "Folder · 128 files"
}

// Kind is the resource's kind as the server holds it.
func (it Item) Kind() string {
	if it.Folder {
		return "folder"
	}
	return "file"
}

// fileActions are the three actions of a file or a folder, all off at the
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
		switch {
		case e.Type().IsRegular():
			info, err := e.Info()
			if err != nil {
				continue
			}
			items = append(items, Item{Name: name, About: "File · " + sizeWords(info.Size())})
		case e.IsDir():
			n := box.Count(filepath.Join(folder, name))
			files := "files"
			if n == 1 {
				files = "file"
			}
			items = append(items, Item{Name: name, Folder: true, About: fmt.Sprintf("Folder · %d %s", n, files)})
		}
	}
	if _, err := os.Stat(folder); err != nil { // moved while it was looked at: the list may be cut short
		return nil, errNoFolder
	}
	return items, nil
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
		list = append(list, wire.ClientResource{Key: it.Name, Name: it.Name, Kind: it.Kind(), About: it.About, Actions: fileActions})
	}
	return list
}

// Watcher keeps the server's list of this device's resources the same as
// the hop folder: an item that comes is registered with every action off,
// an item that leaves is taken off.
//
// ponytail: it looks every few seconds rather than asking macOS for file
// events, and counts a folder's files each time; fine for a hop folder of
// a few items, revisit for folders of many thousands of files.
type Watcher struct {
	Folder string
	Every  time.Duration
	Sync   func(ctx context.Context, list []wire.ClientResource) error
	// Extra is the custom resources, sent in the same whole list. An error
	// sends nothing that round.
	Extra func(ctx context.Context) ([]wire.ClientResource, error)

	kick    chan struct{}
	mu      sync.Mutex
	items   map[string]Item
	sent    []byte                // the list the server last took
	took    []wire.ClientResource // the custom resources of that list
	refused []byte                // the last list the server refused for a custom resource: not sent again
	said    string                // that refusal, said once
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

// Once looks at the hop folder now, and sends the list when it changed.
func (w *Watcher) Once(ctx context.Context) error {
	items, err := Scan(w.Folder)
	if err != nil {
		return err
	}
	byKey := make(map[string]Item, len(items))
	for _, it := range items {
		byKey[it.Name] = it
	}
	list := resources(items)
	var extra []wire.ClientResource
	if w.Extra != nil {
		if extra, err = w.Extra(ctx); err != nil {
			return err
		}
		list = append(list, extra...)
	}
	data, _ := json.Marshal(list)
	w.mu.Lock()
	w.items = byKey
	same := bytes.Equal(data, w.sent) || bytes.Equal(data, w.refused)
	taken, took := w.sent != nil, w.took
	w.mu.Unlock()
	if same {
		return nil
	}
	err = w.Sync(ctx, list)
	var he *HTTPError
	if err != nil && errors.As(err, &he) && he.Status == http.StatusBadRequest && len(extra) > 0 {
		// A custom resource the server refuses never stops the files, and
		// never takes away the custom resources the server took before: a
		// resource left out goes, with every grant on it.
		w.mu.Lock()
		w.refused = data
		said := w.said == err.Error()
		w.said = err.Error()
		w.mu.Unlock()
		if !taken {
			return err
		}
		if !said {
			slog.Warn("the server refused a custom resource; the last custom resources it took are kept", "err", err)
		}
		extra, list = took, append(resources(items), took...)
		data, _ = json.Marshal(list)
		err = w.Sync(ctx, list)
	}
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.sent, w.took = data, extra
	w.mu.Unlock()
	slog.Info("registered the hop folder", "resources", len(list))
	return nil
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

// Item is this device's own list: the item of a key, as last seen in the
// hop folder.
func (w *Watcher) Item(key string) (Item, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	it, ok := w.items[key]
	return it, ok
}
