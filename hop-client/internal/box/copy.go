// Package box makes the throwaway copies a run works on, and the package a
// read hands back (03-client-execution.md, "Boxed").
package box

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// ErrTooBig is returned when a copy or a package passes its size limit.
var ErrTooBig = errors.New("too big")

// Walk calls fn for every file and folder under the folder root that a copy
// keeps, outer before inner. It leaves out .git, .env files, what the
// .gitignore files exclude, and anything that is not a plain file or folder,
// such as a link: a link could point outside the resource. A folder inside
// that cannot be read is skipped.
func Walk(root string, fn func(rel string, d fs.DirEntry) error) error {
	return walk(root, "", nil, fn)
}

func walk(root, rel string, rules ignorer, fn func(string, fs.DirEntry) error) error {
	dir := filepath.Join(root, filepath.FromSlash(rel))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == ".gitignore" && e.Type().IsRegular() {
			if data, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err == nil {
				rules = append(rules[:len(rules):len(rules)], parseGitignore(rel, data)...)
			}
		}
	}
	for _, e := range entries {
		r := path.Join(rel, e.Name())
		if leftOut(e.Name()) || !(e.Type().IsRegular() || e.IsDir()) || rules.ignored(r, e.IsDir()) {
			continue
		}
		if err := fn(r, e); err != nil {
			return err
		}
		if e.IsDir() {
			if err := walk(root, r, rules, fn); err != nil && !errors.Is(err, fs.ErrPermission) {
				return err
			}
		}
	}
	return nil
}

// Copy copies the resource at src, a file or a folder, to dst, which must not
// exist, leaving out what Walk leaves out. It stops with ErrTooBig past limit
// bytes, and when ctx ends.
func Copy(ctx context.Context, src, dst string, limit int64) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return errors.New("only a plain file or folder is copied")
	}
	if !info.IsDir() {
		if info.Size() > limit {
			return ErrTooBig
		}
		return copyFile(src, dst, info.Mode())
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return err
	}
	var total int64
	return Walk(src, func(rel string, d fs.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		from, to := filepath.Join(src, filepath.FromSlash(rel)), filepath.Join(dst, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.Mkdir(to, 0o700)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if total += info.Size(); total > limit {
			return ErrTooBig
		}
		return copyFile(from, to, info.Mode())
	})
}

// CopyAll copies the file or folder src to dst, which must not exist: everything in
// it, hidden files, .git and .env too, but never a link or anything else that
// is not a plain file or folder, so nothing from outside src comes with it.
// It stops with ErrTooBig past limit bytes, before it writes anything when
// it can tell, and when ctx ends.
func CopyAll(ctx context.Context, src, dst string, limit int64) error {
	var total int64
	each := func(write bool) fs.WalkDirFunc {
		total = 0
		return func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if !d.IsDir() && !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !d.IsDir() {
				if total += info.Size(); total > limit {
					return ErrTooBig
				}
			}
			if !write {
				return nil
			}
			rel, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}
			if d.IsDir() {
				return os.Mkdir(filepath.Join(dst, rel), info.Mode().Perm()|0o700)
			}
			return copyFile(p, filepath.Join(dst, rel), info.Mode())
		}
	}
	if err := filepath.WalkDir(src, each(false)); err != nil {
		return err
	}
	return filepath.WalkDir(src, each(true))
}

func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm()|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Count gives the number of files a copy of the folder would hold, and
// whether something in that copy is named like a key or a password.
func Count(folder string) (n int, secrets bool) {
	Walk(folder, func(_ string, d fs.DirEntry) error {
		if !d.IsDir() {
			n++
		}
		secrets = secrets || Secret(d)
		return nil
	})
	return n, secrets
}

// Zip packs the folder as one zip, its entries under name/, leaving out what
// Walk leaves out. It stops with ErrTooBig when the package passes limit bytes.
func Zip(folder, name string, limit int64) ([]byte, error) {
	buf := &capped{limit: limit}
	zw := zip.NewWriter(buf)
	err := Walk(folder, func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			_, err := zw.Create(name + "/" + rel + "/")
			return err
		}
		w, err := zw.Create(name + "/" + rel)
		if err != nil {
			return err
		}
		f, err := os.Open(filepath.Join(folder, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		return nil, err
	}
	return buf.data, nil
}

// capped is a buffer that refuses to grow past its limit.
type capped struct {
	data  []byte
	limit int64
}

func (c *capped) Write(p []byte) (int, error) {
	if int64(len(c.data)+len(p)) > c.limit {
		return 0, ErrTooBig
	}
	c.data = append(c.data, p...)
	return len(p), nil
}

// Hash sums what a copy of the file or folder at p holds, to tell whether a
// run changed it.
func Hash(p string) (string, error) {
	h := sha256.New()
	add := func(rel string, file string) error {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		fmt.Fprintf(h, "%s\x00", rel)
		_, err = io.Copy(h, f)
		return err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		err = add("", p)
	} else {
		err = Walk(p, func(rel string, d fs.DirEntry) error {
			if d.IsDir() {
				fmt.Fprintf(h, "%s/\x00", rel)
				return nil
			}
			return add(rel, filepath.Join(p, filepath.FromSlash(rel)))
		})
	}
	return hex.EncodeToString(h.Sum(nil)), err
}
