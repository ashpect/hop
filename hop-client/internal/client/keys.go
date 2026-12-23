package client

// A renamed file is the same resource and keeps its switches, grants and
// rules (02-resources.md, open point 8). The server knows a resource by the
// client's key, so the key an item was first registered under is kept, in
// <home>/items/<device id>.json, with what macOS does not change when a file
// gets another name. It also holds for a rename made while hop did not run.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"syscall"
)

// fileID is a file or a folder on its disk, under any name: its number, and
// the moment it was made. Never the number alone: some disks give the number
// of a deleted file to a new one, which would then have its grants.
type fileID struct {
	Ino  uint64 `json:"ino"`
	Born int64  `json:"born"` // in nanoseconds; 0 on a disk that does not keep it
}

func idOf(info fs.FileInfo) fileID {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}
	}
	return fileID{Ino: st.Ino, Born: st.Birthtimespec.Nano()}
}

// kept is an item of the hop folder as it was last seen.
type kept struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	fileID
}

// giveKeys sets each item's key: the one of what was held when it is the same
// resource, else a new one. It gives what is held from now on: the items,
// then what is gone from the folder, which the server may still have.
//
// A name that is still there is the same resource, also as another file:
// many programs save by making a new file and giving it the old name. A
// known file under another name was renamed.
//
// ponytail: a file renamed, with a new file under its old name, all between
// two looks (3 seconds, or while hop does not run) reads as such a save: the
// new file keeps the resource, and the renamed one is a new resource.
func giveKeys(held []kept, items []Item) []kept {
	at := map[string]fileID{}  // the file each name has now
	now := map[fileID]bool{}   // the files that are there now
	known := map[fileID]bool{} // the files that were held
	byName := map[string]int{}
	for _, it := range items {
		at[it.Name], now[it.id] = it.id, true
	}
	for i, k := range held {
		known[k.fileID], byName[k.Name] = true, i
	}
	taken := make([]bool, len(held))
	take := func(it *Item, i int) { it.key, taken[i] = held[i].Key, true }
	find := func(fits func(k kept) bool) int {
		for i, k := range held {
			if !taken[i] && fits(k) {
				return i
			}
		}
		return -1
	}
	for n := range items { // the same file under the same name
		if i, ok := byName[items[n].Name]; ok && held[i].fileID == items[n].id {
			take(&items[n], i)
		}
	}
	for n := range items { // a known file under another name
		it := &items[n]
		if it.key != "" || it.id.Born == 0 || !known[it.id] {
			continue
		}
		if find(func(k kept) bool { return k.Name == it.Name && !now[k.fileID] }) >= 0 {
			continue // put in the place of a file that is gone: the name stays the resource
		}
		if i := find(func(k kept) bool {
			f, used := at[k.Name]
			return k.fileID == it.id && (!used || known[f])
		}); i >= 0 {
			take(it, i)
		}
	}
	for n := range items { // the same name, another file
		if items[n].key != "" {
			continue
		}
		if i := find(func(k kept) bool { return k.Name == items[n].Name }); i >= 0 {
			take(&items[n], i)
		}
	}
	// A new item's key is its name. Once some key is another name than its
	// item's, a name could meet it (the server ignores case and accents), so
	// from then on a new item gets a random key.
	own := slices.ContainsFunc(items, func(it Item) bool { return it.key != "" && it.key != it.Name })
	var gone []kept
	for i, k := range held {
		if !taken[i] {
			gone = append(gone, k)
			own = own || k.Key != k.Name
		}
	}
	next := make([]kept, 0, len(items)+len(gone))
	for n := range items {
		it := &items[n]
		if it.key == "" {
			it.key = it.Name
			if own {
				it.key = ".item-" + randomHex(8)
			}
		}
		next = append(next, kept{Key: it.key, Name: it.Name, fileID: it.id})
	}
	return append(next, gone...)
}

// keep gives the items their keys and writes down what changed, before the
// server hears of it: a key it was told and hop forgot would be a new
// resource at the next start. Only Once calls it.
func (w *Watcher) keep(items []Item) error {
	if w.held == nil && w.Keys != "" {
		data, err := os.ReadFile(w.Keys)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err == nil && json.Unmarshal(data, &w.held) != nil {
			slog.Warn("the keys of the hop folder's items could not be read; a renamed item is a new resource now", "file", w.Keys)
			w.held = nil
		}
	}
	return w.hold(giveKeys(w.held, items))
}

// hold keeps held, in the file when it changed.
func (w *Watcher) hold(held []kept) error {
	w.held = held
	data, _ := json.Marshal(held)
	if bytes.Equal(data, w.wrote) {
		return nil
	}
	if w.Keys != "" {
		if err := writePrivate(w.Keys, append(data, '\n')); err != nil {
			return err
		}
	}
	w.wrote = data
	return nil
}
