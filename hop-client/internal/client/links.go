package client

// Linked folders: a folder that stays where it is on this Mac, such as a
// project folder, shared from there with read and ask only, never write. And
// copy: a folder copied whole into the hop folder, where it is an ordinary
// resource with read, ask and write. The server never holds a linked
// folder's path: its key is made from it, and its name is the folder's own.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/conscience-ai/netlayer/hop-client/internal/box"
)

// maxLinks is how many folders one device links at most.
const maxLinks = 20

// linkKey is a linked folder's key: .link- and 16 hex characters of the
// SHA-256 of its path. It never holds the path, and never meets a key of the
// hop folder (no dot) or of a custom resource (.custom-).
func linkKey(folder string) string {
	sum := sha256.Sum256([]byte(folder))
	return ".link-" + hex.EncodeToString(sum[:])[:16]
}

// scanLinks lists the linked folders as items, read and ask only. One that is
// gone, or is no longer a folder, is in gone: it is gone, as a file taken out
// of the hop folder is gone.
func scanLinks(links []string) (items []Item, gone []string) {
	for _, l := range links {
		info, err := os.Lstat(l)
		switch {
		case errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()):
			gone = append(gone, l)
		case err == nil && usableName(filepath.Base(l)):
			items = append(items, Item{Name: filepath.Base(l), Folder: true, About: folderAbout(l), Link: l})
		}
		// ponytail: a link hop cannot look at now (macOS keeps it out) is left out of the list and kept in config.json until it can.
	}
	return items, gone
}

// links is the linked folders kept in config.json.
func (d *Door) links() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.Config.Links)
}

// dropLink takes a linked folder that is gone out of config.json.
func (d *Door) dropLink(folder string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg := d.Config
	cfg.Links = slices.DeleteFunc(slices.Clone(cfg.Links), func(l string) bool { return l == folder })
	if err := SaveConfig(d.Settings.Home, cfg); err != nil {
		slog.Warn("a linked folder that is gone could not be taken out of config.json", "err", err)
		return
	}
	d.Config = cfg
	slog.Info("a linked folder is gone, so it is not shared any more", "folder", folder)
}

func (d *Door) watcherNow() *Watcher {
	d.mu.Lock()
	defer d.mu.Unlock()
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
			id = w.ID(linkKey(l))
		}
		out = append(out, localLink{Folder: l, Name: filepath.Base(l), ResourceID: id})
	}
	return out
}

// chosen checks a folder the owner picked in the Mac's folder panel to link
// or copy, as step 2 checks a hop folder, and gives its real path.
func (d *Door) chosen(f string) (string, error) {
	choose := errors.New("Choose a folder on this Mac.")
	if !filepath.IsAbs(f) {
		return "", choose
	}
	f = filepath.Clean(f)
	info, err := os.Stat(f)
	if errors.Is(err, fs.ErrPermission) {
		return "", keptOut(f)
	} else if err != nil || !info.IsDir() {
		return "", choose
	}
	real, err := filepath.EvalSymlinks(f)
	if err != nil {
		return "", choose
	}
	if err := d.apart(real, info); err != nil {
		return "", err
	}
	if _, _, err := look(f); err != nil { // named as the owner chose it
		return "", err
	}
	return real, nil
}

var errInHop = errors.New("That folder is in your hop folder already.")

// link is POST /local/v1/links: the folder is shared from where it is, with
// read and ask, and registered at once.
func (d *Door) link(ctx context.Context, f string) (string, int, error) {
	real, err := d.chosen(f)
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
	case slices.Contains(cfg.Links, real):
		err = errors.New("That folder is linked already.")
	case len(cfg.Links) >= maxLinks:
		err = fmt.Errorf("You can link %d folders at most.", maxLinks)
	}
	status := http.StatusBadRequest
	if err == nil {
		cfg.Links = append(slices.Clone(cfg.Links), real)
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
	d.lookNow(ctx)
	return filepath.Base(real), http.StatusOK, nil
}

// unlink is POST /local/v1/links/remove: the linked folder the server knows
// by id leaves config.json, and the list is registered at once, so the
// server ends the resource and its grants. The folder itself is not touched.
func (d *Door) unlink(ctx context.Context, id string) (int, error) {
	w := d.watcherNow()
	d.mu.Lock()
	cfg := d.Config
	i := slices.IndexFunc(cfg.Links, func(l string) bool { return id != "" && w != nil && w.ID(linkKey(l)) == id })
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

// copyIn is POST /local/v1/copy: the folder is copied, whole, into the hop
// folder under its own name, where it has read, ask and write. The copy is
// made under a hidden name and put in place when whole, so a half copy is
// never registered; one left by a hop that ended mid-copy goes at the next
// start (Runner.clean). A failed copy leaves nothing behind.
func (d *Door) copyIn(ctx context.Context, f string) (string, int, error) {
	real, err := d.chosen(f)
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
