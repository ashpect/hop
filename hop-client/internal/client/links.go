package client

// Linked folders: a folder that stays where it is on this Mac, such as a
// project folder, shared from there with read and ask only, never write. And
// copy: a folder copied whole into the hop folder, where it is an ordinary
// resource with read, ask and write. The server never holds a linked
// folder's path: its key is made at random when it is linked, and its name
// is the folder's own.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/box"
)

// maxLinks is how many folders one device links at most.
const maxLinks = 20

// linkCountEvery is how often a linked folder's files are counted for its
// about line: project folders are the big ones. A link just made is counted
// at once.
var linkCountEvery = time.Minute

// newLinkKey is a linked folder's key: .link- and 16 random hex characters,
// kept with it in config.json. It tells nothing of the path, and never meets
// a key of the hop folder (no dot) or of a custom resource (.custom-).
func newLinkKey() string { return ".link-" + randomHex(8) }

// counted is a linked folder's about line, and when its files were counted.
type counted struct {
	about string
	at    time.Time
}

// scanLinks lists the linked folders as items, read and ask only, each
// counted at most once every linkCountEvery. gone is the keys of those that
// are gone from a folder that is there, or are no longer a folder: they are
// gone, as a file taken out of the hop folder is gone. One whose parent is
// not there (a disk that is not connected), or that macOS keeps hop out of,
// is left out and kept, so it comes back by itself. Only Once calls it.
func (w *Watcher) scanLinks(links []Link) (items []Item, gone []string) {
	counts := map[string]counted{}
	for _, l := range links {
		name := filepath.Base(l.Folder)
		info, err := os.Lstat(l.Folder)
		switch {
		case err == nil && info.IsDir() && shareableName(name):
			c, ok := w.counts[l.Key]
			if !ok || time.Since(c.at) >= linkCountEvery {
				c = counted{folderAbout(l.Folder), time.Now()}
			}
			counts[l.Key] = c
			items = append(items, Item{Name: name, Folder: true, About: c.about, Link: l.Folder, linkKey: l.Key})
		case err == nil, errors.Is(err, syscall.ENOTDIR), errors.Is(err, fs.ErrNotExist) && isDir(filepath.Dir(l.Folder)):
			gone = append(gone, l.Key)
		}
	}
	w.counts = counts
	return items, gone
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// shareableName says whether hop can share a folder of this name: not
// hidden, and a name the server takes.
func shareableName(name string) bool {
	return !strings.HasPrefix(name, ".") && usableName(name)
}

// links is the linked folders kept in config.json.
func (d *Door) links() []Link {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.Config.Links)
}

// dropLink takes the linked folder of a key out of config.json.
func (d *Door) dropLink(key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg := d.Config
	i := slices.IndexFunc(cfg.Links, func(l Link) bool { return l.Key == key })
	if i < 0 {
		return
	}
	folder := cfg.Links[i].Folder
	cfg.Links = slices.Delete(slices.Clone(cfg.Links), i, i+1)
	if err := SaveConfig(d.Settings.Home, cfg); err != nil {
		slog.Warn("a linked folder could not be taken out of config.json", "err", err)
		return
	}
	d.Config = cfg
	slog.Info("a linked folder is not shared any more", "folder", folder)
}

// watcherNow is the watcher of the work that runs now, or nil. The watcher
// of a round that ended (before a sign in, a Change server or a move of the
// hop folder) has another server or hop folder than the door: it is never
// used, so nothing goes to the server the device left.
func (d *Door) watcherNow() *Watcher {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.watcher == nil || d.watcherAPI != d.API || d.watcher.Folder != d.Settings.Folder {
		return nil
	}
	return d.watcher
}

// lookNow registers the list at once, so the server has what the owner just
// changed when the door answers. When it cannot, the watcher tries again.
func (d *Door) lookNow(ctx context.Context) {
	if w := d.watcherNow(); w != nil {
		if err := w.Once(ctx); err != nil {
			slog.Warn("the list could not be registered at once; hop tries again", "err", err)
		}
	}
}

// localLink is one linked folder in the status: its place goes only to the
// owner's own app, through the door.
type localLink struct {
	Folder     string `json:"folder"`
	Name       string `json:"name"`
	ResourceID string `json:"resource_id"` // "" until the server gave one
}

func (d *Door) linkList() []localLink {
	w := d.watcherNow()
	out := []localLink{}
	for _, l := range d.links() {
		id := ""
		if w != nil {
			id = w.ID(l.Key)
		}
		out = append(out, localLink{Folder: l.Folder, Name: filepath.Base(l.Folder), ResourceID: id})
	}
	return out
}

// chosen checks a folder the owner picked in the Mac's folder panel to link
// or copy, as step 2 checks a hop folder, and gives its real path and what
// it is.
func (d *Door) chosen(f string) (string, fs.FileInfo, error) {
	choose := errors.New("Choose a folder on this Mac.")
	if !filepath.IsAbs(f) {
		return "", nil, choose
	}
	f = filepath.Clean(f)
	info, err := os.Stat(f)
	if errors.Is(err, fs.ErrPermission) {
		return "", nil, keptOut(f)
	} else if err != nil || !info.IsDir() {
		return "", nil, choose
	}
	real, err := filepath.EvalSymlinks(f)
	if err != nil {
		return "", nil, choose
	}
	if err := d.apart(real, info); err != nil {
		return "", nil, err
	}
	if !shareableName(filepath.Base(real)) { // hidden, or a name the server cannot take: it would never show
		return "", nil, errors.New("hop cannot share a folder with that name. Rename it, then try again.")
	}
	if _, _, err := look(f); err != nil { // named as the owner chose it
		return "", nil, err
	}
	return real, info, nil
}

var errInHop = errors.New("That folder is in your hop folder already.")

// link is POST /local/v1/links: the folder is shared from where it is, with
// read and ask, and registered at once. A server that answers and refuses
// it (one older than linked folders) leaves nothing linked; one that cannot
// be reached gets it at the next look.
func (d *Door) link(ctx context.Context, f string) (string, int, error) {
	real, info, err := d.chosen(f)
	if err != nil {
		return "", http.StatusBadRequest, err
	}
	d.mu.Lock()
	cfg, hop := d.Config, d.Settings.Folder
	switch {
	case under(real, hop):
		err = errInHop
	case under(hop, real):
		err = errors.New("That folder holds your hop folder. Link a folder beside it.")
	case slices.ContainsFunc(cfg.Links, func(l Link) bool { // another spelling of the same folder counts too
		li, err := os.Stat(l.Folder)
		return l.Folder == real || (err == nil && os.SameFile(li, info))
	}):
		err = errors.New("That folder is linked already.")
	case len(cfg.Links) >= maxLinks:
		err = fmt.Errorf("You can link %d folders at most.", maxLinks)
	}
	status, key := http.StatusBadRequest, newLinkKey()
	if err == nil {
		cfg.Links = append(slices.Clone(cfg.Links), Link{Folder: real, Key: key})
		if err = SaveConfig(d.Settings.Home, cfg); err == nil {
			d.Config = cfg
		} else {
			slog.Warn("a linked folder could not be kept in config.json", "err", err)
			status, err = http.StatusInternalServerError, errors.New("This Mac could not keep the link.")
		}
	}
	d.mu.Unlock()
	if err != nil {
		return "", status, err
	}
	slog.Info("a folder is linked", "folder", real)
	name := filepath.Base(real)
	w := d.watcherNow()
	if w == nil { // the work starts again: its first look registers it
		return name, http.StatusOK, nil
	}
	if err := w.Once(ctx); err != nil { // no answer from the server: the next look registers it
		slog.Warn("the linked folder could not be registered at once; hop tries again", "err", err)
		return name, http.StatusOK, nil
	}
	// The look ended with the server's answer. A folder it listed and the
	// server holds no id for was refused: the list with it got a 4xx, and
	// the list without it went through.
	if _, listed := w.Item(key); listed && w.ID(key) == "" {
		d.dropLink(key)
		return "", http.StatusBadRequest, errors.New("This hop server does not take linked folders yet.")
	}
	return name, http.StatusOK, nil
}

// unlink is POST /local/v1/links/remove: the linked folder the server knows
// by id leaves config.json, and the list is registered at once, so the
// server ends the resource and its grants. The folder itself is not touched.
func (d *Door) unlink(ctx context.Context, id string) (int, error) {
	w := d.watcherNow()
	d.mu.Lock()
	cfg := d.Config
	i := slices.IndexFunc(cfg.Links, func(l Link) bool { return id != "" && w != nil && w.ID(l.Key) == id })
	var err error
	if i >= 0 {
		cfg.Links = slices.Delete(slices.Clone(cfg.Links), i, i+1)
		if err = SaveConfig(d.Settings.Home, cfg); err == nil {
			d.Config = cfg
		}
	}
	d.mu.Unlock()
	switch {
	case i < 0:
		return http.StatusNotFound, errors.New("not a linked folder of this device")
	case err != nil:
		slog.Warn("an unlinked folder could not be taken out of config.json", "err", err)
		return http.StatusInternalServerError, errors.New("This Mac could not keep the change.")
	}
	d.lookNow(ctx)
	return http.StatusOK, nil
}

// copying says whether a copy that runs now is being made at path: the
// runner's clean leaves it.
func (d *Door) copying(path string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.copies[path]
}

// copyIn is POST /local/v1/copy: the folder is copied, whole, into the hop
// folder under its own name, where it has read, ask and write. The copy is
// made under a hidden name and put in place when whole, so a half copy is
// never registered; one left by a hop that ended mid-copy goes at the next
// start (Runner.clean). A failed copy leaves nothing behind.
func (d *Door) copyIn(ctx context.Context, f string) (string, int, error) {
	real, _, err := d.chosen(f)
	if err != nil {
		return "", http.StatusBadRequest, err
	}
	d.runs.RLock() // the hop folder does not move during the copy
	defer d.runs.RUnlock()
	hop := d.folder()
	name := filepath.Base(real)
	dst := filepath.Join(hop, name)
	taken := fmt.Errorf("Your hop folder already has something named %s.", name)
	if _, err := os.Stat(hop); err != nil {
		return "", http.StatusBadRequest, errors.New(missingWords(hop))
	}
	switch _, err := os.Lstat(dst); {
	case under(real, hop):
		return "", http.StatusBadRequest, errInHop
	case under(hop, real):
		return "", http.StatusBadRequest, errors.New("That folder holds your hop folder. Copy a folder beside it.")
	case err == nil:
		return "", http.StatusBadRequest, taken
	}
	tmp := filepath.Join(hop, ".hop-saving-copy-"+randomHex(8))
	d.mu.Lock()
	if d.copies == nil {
		d.copies = map[string]bool{}
	}
	d.copies[tmp] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.copies, tmp)
		d.mu.Unlock()
	}()
	err = box.CopyAll(ctx, real, tmp, MaxCopy)
	if err == nil {
		if _, lerr := os.Lstat(dst); lerr == nil {
			err = taken
		} else {
			err = os.Rename(tmp, dst)
		}
	}
	if err != nil {
		os.RemoveAll(tmp)
		switch {
		case errors.Is(err, box.ErrTooBig):
			return "", http.StatusBadRequest, fmt.Errorf("That folder is too big to copy: more than %d MB.", MaxCopy>>20)
		case err == taken:
			return "", http.StatusBadRequest, taken
		}
		slog.Warn("a folder could not be copied into the hop folder", "err", err)
		return "", http.StatusInternalServerError, errors.New("The folder could not be copied.")
	}
	slog.Info("a folder was copied into the hop folder", "name", name)
	d.lookNow(ctx)
	return name, http.StatusOK, nil
}
