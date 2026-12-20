package box

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Box is one run's throwaway place: Dir is the agent's working folder and
// holds only the copy, Tmp is the run's own temp folder. Both sit in Root.
type Box struct {
	Root, Dir, Tmp string
}

// New makes a fresh box under tempRoot ("" for the system's temp folder).
// A tempRoot is made when it is missing, and must pass CheckRoot. The paths
// are real paths with no links in them, as the sandbox sees them.
func New(tempRoot string) (*Box, error) {
	if tempRoot != "" {
		if err := os.MkdirAll(tempRoot, 0o700); err != nil {
			return nil, err
		}
		if err := CheckRoot(tempRoot); err != nil {
			return nil, err
		}
	}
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

// CheckRoot says whether root is fit to hold boxes: a folder, not a link,
// owned by this user, closed to everyone else.
func CheckRoot(root string) error {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(st.Uid) != os.Getuid() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("box.CheckRoot: %s is not a private folder of this user", root)
	}
	return nil
}

var versionSuffix = regexp.MustCompile(`^(.+)\.v[0-9]+$`)

// NextVersion names the new version of the item name in folder: notes.md
// gives notes.v2.md, then notes.v3.md; a folder atlas gives atlas.v2. A
// version of a version counts on from the same stem. A name is taken when it
// is in folder, or held hidden there as .hop-new-<request id>.<name>.
func NextVersion(folder, name string, isDir bool) string {
	hidden := map[string]bool{}
	entries, _ := os.ReadDir(folder)
	for _, e := range entries {
		if rest, ok := strings.CutPrefix(e.Name(), ".hop-new-"); ok {
			if _, held, ok := strings.Cut(rest, "."); ok { // a request id has no dot
				hidden[held] = true
			}
		}
	}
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
		if _, err := os.Lstat(filepath.Join(folder, cand)); errors.Is(err, fs.ErrNotExist) && !hidden[cand] {
			return cand
		}
	}
}
