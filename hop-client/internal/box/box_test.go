package box

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// write makes the files of a tree: a path ending in "/" is a folder.
func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if name[len(name)-1] == '/' {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// files lists every file under root as slash paths.
func files(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

// project is a folder with something of every kind a copy must leave out.
func project(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "atlas")
	write(t, dir, map[string]string{
		"notes.md":         "the plan",
		"sub/deep.txt":     "deep",
		".git/config":      "[core]",
		".git/HEAD":        "ref",
		".env":             "KEY=1",
		".env.local":       "KEY=2",
		"sub/prod.env":     "KEY=3",
		".gitignore":       "# build output\n*.log\nbuild/\n/rootonly.txt\n!keep.log\n**/cache/\n",
		"app.log":          "log",
		"keep.log":         "kept",
		"build/out.bin":    "bin",
		"rootonly.txt":     "x",
		"sub/rootonly.txt": "kept, the rule is anchored at the top",
		"sub/.gitignore":   "secret.txt\n",
		"sub/secret.txt":   "s",
		"secret.txt":       "kept, the rule is in sub only",
		"sub/cache/c.bin":  "c",
		"empty/":           "",
	})
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("private"), 0o644)
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	return dir
}

var kept = []string{".gitignore", "keep.log", "notes.md", "secret.txt", "sub/.gitignore", "sub/deep.txt", "sub/rootonly.txt"}

func TestCopyLeavesOut(t *testing.T) {
	src := project(t)
	dst := filepath.Join(t.TempDir(), "copy")
	if err := Copy(context.Background(), src, dst, 1<<20); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dst); !slices.Equal(got, kept) {
		t.Fatalf("copy holds %v, want %v", got, kept)
	}
	if _, err := os.Stat(filepath.Join(dst, "empty")); err != nil {
		t.Fatalf("an empty folder is kept: %v", err)
	}
	if n, secrets := Count(src); n != len(kept) || secrets {
		t.Fatalf("Count = %d %v, want %d and no secrets", n, secrets, len(kept))
	}
}

// A file or folder named like a key or a password goes out, and Count says so.
// What is left out, a public key and a Keynote deck are no secret.
func TestSecretsGoOutWithAWarning(t *testing.T) {
	small, deck := strings.Repeat("k", 16<<10-1), strings.Repeat("k", 16<<10)
	cases := []struct {
		name, body string
		goes, warn bool
	}{
		{".ssh/config", "x", true, true},
		{"sub/.aws/credentials", "x", true, true},
		{".gnupg/", "", false, true}, // an empty folder is in the copy, with no file
		{".netrc", "x", true, true},
		{".npmrc", "x", true, true},
		{".pypirc", "x", true, true},
		{".git-credentials", "x", true, true},
		{"sub/deep/id_rsa", "x", true, true},
		{"id_dsa.old", "x", true, true},
		{"id_ecdsa", "x", true, true},
		{"id_ed25519_work", "x", true, true},
		{"ID_RSA", "x", true, true},
		{"server.pem", "x", true, true},
		{"Server.PEM", "x", true, true},
		{"cert.p12", "x", true, true},
		{"cert.pfx", "x", true, true},
		{"credentials.json", "x", true, true},
		{"service-account.json", "x", true, true},
		{"service-account-prod.json", "x", true, true},
		{"secrets.yaml", "x", true, true},
		{"secrets.yml", "x", true, true},
		{"secrets.json", "x", true, true},
		{"server.key", small, true, true},
		{"deck.key", deck, true, false},
		{"old-deck.key/index.apxl", "x", true, false}, // a deck can be a folder
		{"id_rsa.pub", "x", true, false},
		{"my-credentials.json", "x", true, false},
		{"secrets.md", "x", true, false},
		{"service-accounts.md", "x", true, false},
		{"ignored/id_rsa", "x", false, false},
		{".git/id_rsa", "x", false, false},
		{".env", "x", false, false},
		{".envrc", "x", true, true},
	}
	for _, c := range cases {
		src, dst := t.TempDir(), filepath.Join(t.TempDir(), "copy")
		write(t, src, map[string]string{".gitignore": "ignored/\n", c.name: c.body})
		if err := Copy(context.Background(), src, dst, 1<<20); err != nil {
			t.Fatal(err)
		}
		if got := files(t, dst); slices.Contains(got, c.name) != c.goes {
			t.Errorf("%s: the copy holds %v, want it there: %v", c.name, got, c.goes)
		}
		if _, secrets := Count(src); secrets != c.warn {
			t.Errorf("%s: warned %v, want %v", c.name, secrets, c.warn)
		}
	}
}

func TestCopyOneFileAndLimit(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"notes.md": "0123456789"})
	if err := Copy(context.Background(), filepath.Join(dir, "notes.md"), filepath.Join(dir, "c.md"), 10); err != nil {
		t.Fatal(err)
	}
	if err := Copy(context.Background(), filepath.Join(dir, "notes.md"), filepath.Join(dir, "d.md"), 9); !errors.Is(err, ErrTooBig) {
		t.Fatalf("a file past the limit: %v, want ErrTooBig", err)
	}
	if err := Copy(context.Background(), project(t), filepath.Join(dir, "p"), 5); !errors.Is(err, ErrTooBig) {
		t.Fatalf("a folder past the limit: %v, want ErrTooBig", err)
	}
}

func TestCopyStopsWhenTimeIsUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Copy(ctx, project(t), filepath.Join(t.TempDir(), "c"), 1<<20); !errors.Is(err, context.Canceled) {
		t.Fatalf("Copy after the end: %v", err)
	}
}

func TestGitignorePatterns(t *testing.T) {
	cases := []struct {
		lines string
		path  string
		dir   bool
		want  bool
	}{
		{"*.log", "a/b/c.log", false, true},
		{"*.log\n!c.log", "a/b/c.log", false, false},
		{"/top.txt", "top.txt", false, true},
		{"/top.txt", "a/top.txt", false, false},
		{"docs/*.md", "docs/a.md", false, true},
		{"docs/*.md", "x/docs/a.md", false, false},
		{"**/docs/*.md", "x/docs/a.md", false, true},
		{"build/", "build", true, true},
		{"build/", "build", false, false},
		{"a/**/z", "a/z", false, true},
		{"a/**/z", "a/b/c/z", false, true},
		{"a/**", "a/b/c", false, true},
		{`\#hash`, "#hash", false, true},
		{"# a comment", "# a comment", false, false},
	}
	for _, c := range cases {
		ig := ignorer(parseGitignore("", []byte(c.lines)))
		if got := ig.ignored(c.path, c.dir); got != c.want {
			t.Errorf("%q on %q (dir %v) = %v, want %v", c.lines, c.path, c.dir, got, c.want)
		}
	}
	nested := ignorer(parseGitignore("sub", []byte("/only.txt")))
	if !nested.ignored("sub/only.txt", false) || nested.ignored("only.txt", false) || nested.ignored("sub/x/only.txt", false) {
		t.Error("an anchored rule in sub/.gitignore matches only sub/only.txt")
	}
}

func TestZipIsOnePackage(t *testing.T) {
	src := project(t)
	data, err := Zip(src, "atlas", 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() {
			names = append(names, f.Name)
		}
	}
	slices.Sort(names)
	var want []string
	for _, k := range kept {
		want = append(want, "atlas/"+k)
	}
	if !slices.Equal(names, want) {
		t.Fatalf("package holds %v, want %v", names, want)
	}
	if _, err := Zip(src, "atlas", 200); !errors.Is(err, ErrTooBig) {
		t.Fatalf("a package past the limit: %v, want ErrTooBig", err)
	}
}

func TestNextVersion(t *testing.T) {
	dir := t.TempDir()
	if got := NextVersion(dir, "notes.md", false); got != "notes.v2.md" {
		t.Fatalf("got %q", got)
	}
	write(t, dir, map[string]string{"notes.v2.md": "", "atlas.v2/": ""})
	cases := map[string]string{"notes.md": "notes.v3.md", "notes.v2.md": "notes.v3.md", "Makefile": "Makefile.v2"}
	for in, want := range cases {
		if got := NextVersion(dir, in, false); got != want {
			t.Errorf("NextVersion(%q) = %q, want %q", in, got, want)
		}
	}
	if got := NextVersion(dir, "atlas", true); got != "atlas.v3" {
		t.Errorf("folder: got %q", got)
	}
	if got := NextVersion(dir, "my.folder", true); got != "my.folder.v2" {
		t.Errorf("folder with a dot: got %q", got)
	}
}

func TestBoxIsMadeAndRemoved(t *testing.T) {
	root := filepath.Join(t.TempDir(), "boxes")
	b, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{b.Dir, b.Tmp} {
		if info, err := os.Stat(p); err != nil || !info.IsDir() {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if err := b.Remove(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(root); len(left) != 0 {
		t.Fatalf("left after Remove: %v", left)
	}
	if info, err := os.Lstat(root); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("the root New made: %v %v", info, err)
	}
}

func TestNextVersionCountsHiddenVersions(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{".hop-new-x.notes.v2.md": "", ".hop-new-9a3e5c7b-1f2d.atlas.v2/": ""})
	if got := NextVersion(dir, "notes.md", false); got != "notes.v3.md" {
		t.Fatalf("got %q, want notes.v3.md", got)
	}
	if got := NextVersion(dir, "atlas", true); got != "atlas.v3" {
		t.Fatalf("folder: got %q, want atlas.v3", got)
	}
}

func TestHashSeesAChange(t *testing.T) {
	src := project(t)
	a, err := Hash(src)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := Hash(src); a != b {
		t.Fatal("the same folder hashes the same")
	}
	os.WriteFile(filepath.Join(src, "app.log"), []byte("an ignored file changed"), 0o644)
	if b, _ := Hash(src); a != b {
		t.Fatal("a left-out file does not count")
	}
	os.WriteFile(filepath.Join(src, "notes.md"), []byte("changed"), 0o644)
	if b, _ := Hash(src); a == b {
		t.Fatal("a change is seen")
	}
}

// CopyAll copies everything in a folder, hidden files, .git and .env too,
// and never a link; past its limit it writes nothing.
func TestCopyAll(t *testing.T) {
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	write(t, src, map[string]string{"a.md": "a", ".env": "KEY=1", ".git/HEAD": "ref", "build/out.js": "x", ".gitignore": "build/\n", "empty/": ""})
	os.Symlink(filepath.Join(src, "a.md"), filepath.Join(src, "link.md"))
	if err := CopyAll(context.Background(), src, out, 1<<20); err != nil {
		t.Fatal(err)
	}
	if got := files(t, out); !slices.Equal(got, []string{".env", ".git/HEAD", ".gitignore", "a.md", "build/out.js"}) {
		t.Fatalf("copied %q", got)
	}
	if info, err := os.Stat(filepath.Join(out, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("an empty folder: %v", err)
	}
	tooBig := filepath.Join(t.TempDir(), "copy")
	if err := CopyAll(context.Background(), src, tooBig, 5); !errors.Is(err, ErrTooBig) {
		t.Fatalf("past the limit: %v", err)
	}
	if _, err := os.Lstat(tooBig); !os.IsNotExist(err) {
		t.Fatalf("a copy past its limit wrote something: %v", err)
	}
}
