package box

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Box is one run's throwaway place: Dir is the agent's working folder and
// holds only the copy, Tmp is the run's own temp folder. Both sit in Root.
type Box struct {
	Root, Dir, Tmp string
}

// New makes a fresh box under tempRoot ("" for the system's temp folder).
// The paths are real paths with no links in them, as the sandbox sees them.
func New(tempRoot string) (*Box, error) {
	root, err := os.MkdirTemp(tempRoot, "hop-run-")
	if err != nil {
		return nil, err
	}
	b := &Box{Root: root}
	if b.Root, err = filepath.EvalSymlinks(root); err == nil {
		b.Dir, b.Tmp = filepath.Join(b.Root, "box"), filepath.Join(b.Root, "tmp")
		if err = os.Mkdir(b.Dir, 0o700); err == nil {
			err = os.Mkdir(b.Tmp, 0o700)
		}
	}
	if err != nil {
		os.RemoveAll(root)
		return nil, err
	}
	return b, nil
}

// Remove destroys the box and everything in it.
func (b *Box) Remove() error { return os.RemoveAll(b.Root) }

var versionSuffix = regexp.MustCompile(`^(.+)\.v[0-9]+$`)

// NextVersion names the new version of the item name in folder: notes.md
// gives notes.v2.md, then notes.v3.md; a folder atlas gives atlas.v2. A
// version of a version counts on from the same stem.
func NextVersion(folder, name string, isDir bool) string {
	stem, ext := name, ""
	if !isDir {
		ext = filepath.Ext(name)
		if ext == name {
			ext = ""
		}
		stem = strings.TrimSuffix(name, ext)
	}
	if m := versionSuffix.FindStringSubmatch(stem); m != nil {
		stem = m[1]
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s.v%d%s", stem, n, ext)
		if _, err := os.Lstat(filepath.Join(folder, cand)); errors.Is(err, fs.ErrNotExist) {
			return cand
		}
	}
}
