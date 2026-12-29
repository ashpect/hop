package client

// A renamed file is the same resource and keeps its switches, grants and
// rules (02-resources.md, open point 8). The server knows a resource by the
// client's key, so the key an item was first registered under is kept, in
// <home>/items/<device id>.json, with what the system does not change when a file
// gets another name. It also holds for a rename made while hop did not run.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"slices"
	"strings"
	"syscall"
)

// fileID is a file or a folder on its disk, under any name: its number, and
// the moment it was made. Never the number alone: some disks give the number
// of a deleted file to a new one, which would then have its grants.
type fileID struct {
	Ino  uint64 `json:"ino"`
	Born int64  `json:"born"` // in nanoseconds; 0 when the number says nothing, so the item is known by its name only
}

func idOf(path string, info fs.FileInfo) fileID {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Ino > math.MaxInt64 { // FAT makes up the number of an empty file, another one at each mount
		return fileID{}
	}
	return fileID{Ino: st.Ino, Born: bornOf(path, st)}
}

// randomKey is the start of a key that is not a name; no item's name starts
// with a dot.
const randomKey = ".item-"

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
// ponytail: two things between two looks (3 seconds, or while hop does not
// run) hide a rename. With a new file under the old name it reads as a save
// with a backup: the new file keeps the resource. And a file also saved as a
// new file has neither its name nor its number. The renamed one is then a new
// resource.
func giveKeys(held []kept, items []Item) []kept {
	at := map[string]fileID{}  // the file each name has now
	now := map[fileID]bool{}   // the files that are there now
	known := map[fileID]bool{} // the files that were held
	byName := map[string]int{}
	for _, it := range items {
		at[it.Name], now[it.id] = it.id, it.id.Born != 0
	}
	for i, k := range held {
		known[k.fileID] = k.Born != 0
		if _, ok := byName[k.Name]; !ok { // what is there comes before what is gone
			byName[k.Name] = i
		}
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
		if it.key != "" || !known[it.id] {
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
	var gone []kept
	for i, k := range held {
		if !taken[i] {
			gone = append(gone, k)
		}
	}
	// A new item's key is its name, without the spaces around it, as the server
	// keeps it. While some key is not the name of an item that is there, a name
	// could meet it, so a new item then gets a random key; so does one whose name
	// is another's but for those spaces, since the server takes a key once.
	own := len(gone) > 0 || slices.ContainsFunc(items, func(it Item) bool { return it.key != "" && it.key != it.Name })
	next := make([]kept, 0, len(items)+len(gone))
	for n := range items {
		it := &items[n]
		if it.key == "" {
			key := strings.TrimSpace(it.Name)
			if own || key != it.Name && slices.ContainsFunc(items, func(o Item) bool { return o.key == key || o.Name == key }) {
				key = randomKey + randomHex(8)
			}
			it.key = key
		}
		next = append(next, kept{Key: it.key, Name: it.Name, fileID: it.id})
	}
	return append(next, gone...)
}

// keep gives the items their keys and writes down what changed, before the
// server hears of it, and gives the items that can be sent. When the file
// cannot be written, one with a random key that is not in it waits: told to
// the server and forgotten, it would be a new resource at the next start.
// Like the store of the custom resources, a file that is there and cannot be
// read sends nothing: with other keys every switch and grant would go. Only
// Once calls it.
func (w *Watcher) keep(items []Item) ([]Item, error) {
	if w.held == nil && w.Keys != "" {
		data, err := os.ReadFile(w.Keys)
		if err == nil {
			err = json.Unmarshal(data, &w.held)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			w.held = nil
			return nil, fmt.Errorf("the keys of the hop folder's items: %w", err)
		}
		w.wrote = bytes.TrimSpace(data)
		// Hop 1.0.260 could keep one key for names that differ only by the spaces
		// around them. The name that is the key keeps it, else the one renamed
		// since; the server took no list with the others, so they are new.
		has := map[string]string{}
		for _, k := range w.held {
			if name, ok := has[k.Key]; !ok || k.Name == k.Key || name != k.Key && strings.TrimSpace(name) == k.Key {
				has[k.Key] = k.Name
			}
		}
		w.held = slices.DeleteFunc(w.held, func(k kept) bool { return has[k.Key] != k.Name })
	}
	if !w.hold(giveKeys(w.held, items)) {
		items = slices.DeleteFunc(slices.Clone(items), func(it Item) bool {
			return strings.HasPrefix(it.key, randomKey) && !bytes.Contains(w.wrote, []byte(it.key))
		})
	}
	return items, nil
}

// hold keeps held, and says whether the file has it too.
func (w *Watcher) hold(held []kept) bool {
	w.held = held
	data, _ := json.Marshal(held)
	if w.Keys != "" && !bytes.Equal(data, w.wrote) {
		if err := writePrivate(w.Keys, append(data, '\n')); err != nil {
			if !w.unwritten { // said once, not on every look
				slog.Warn("the keys of the hop folder's items could not be written; trying again", "err", err)
			}
			w.unwritten = true
			return false
		}
		w.wrote = data
	}
	w.unwritten = false
	return true
}
