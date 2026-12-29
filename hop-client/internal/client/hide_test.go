package client

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A box on another disk than the hop folder is copied in, not renamed: what the
// run made is all saved, also what its own .gitignore names and a file named
// like a key.
func TestHideAcrossDisksKeepsEveryFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root renames out of any folder")
	}
	parent, r := t.TempDir(), &Runner{Folder: t.TempDir(), MaxCopy: 1 << 20}
	copied := filepath.Join(parent, "site")
	files := map[string]string{".gitignore": "*.csv\n", "a.csv": "1", "ca.pem": "public", "README.md": "site"}
	if err := os.Mkdir(copied, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(copied, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// No rename out of this folder, as across disks.
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o700) })
	name, err := r.hide(context.Background(), "r1", copied, Item{Name: "site", Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	for file, text := range files {
		if got, err := os.ReadFile(filepath.Join(r.Folder, hidden("r1")+name, file)); err != nil || string(got) != text {
			t.Errorf("%s: %q %v", file, got, err)
		}
	}
}
