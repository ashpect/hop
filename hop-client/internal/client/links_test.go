package client

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// linkTest is a door that runs, with a real hop folder its watcher registers
// with the fake server, and a project folder beside it to link or copy.
type linkTest struct {
	*doorTest
	w            *Watcher
	root, hop    string // root holds the hop folder and code/; real paths
	project      string // code/project-atlas-site
	home, shared string // the HOME of the test, and its folders
}

func newLinkTest(t *testing.T) *linkTest {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	home, _ := os.UserHomeDir()
	for _, d := range []string{"Desktop", "Documents", "Downloads"} {
		os.Mkdir(filepath.Join(home, d), 0o755)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	lt := &linkTest{doorTest: newDoorTest(t), root: root, hop: filepath.Join(root, "hop-shared"),
		project: filepath.Join(root, "code", "project-atlas-site"), home: home}
	for name, body := range map[string]string{
		"hop-shared/notes.md":                      "notes",
		"code/project-atlas-site/index.html":       "<h1>Atlas</h1>",
		"code/project-atlas-site/src/app.js":       "Client A's launch is planned for 14 March.",
		"code/project-atlas-site/.env":             "KEY=secret",
		"code/project-atlas-site/.git/HEAD":        "ref: refs/heads/main",
		"code/project-atlas-site/.gitignore":       "build/\n",
		"code/project-atlas-site/build/out.js":     "built",
		"code/project-atlas-site/.config/site.yml": "hidden",
		"code/other/readme.md":                     "other",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Symlink(filepath.Join(root, "code", "other", "readme.md"), filepath.Join(lt.project, "readme-link.md"))
	lt.d.Settings.Folder, lt.d.Config.Folder, lt.d.Config.Token = lt.hop, lt.hop, deviceToken
	lt.w = watcherFor(lt.f, lt.hop)
	lt.w.Links, lt.w.Unlink = lt.d.links, lt.d.dropLink
	lt.d.watcher = lt.w
	if err := lt.w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	return lt
}

func (lt *linkTest) post(t *testing.T, path, folder string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"folder": folder})
	code, text, _ := lt.call(t, "POST", path, string(body), nil)
	return code, strings.TrimSpace(text)
}

// kept is the linked folders config.json keeps.
func (lt *linkTest) kept(t *testing.T) []string {
	t.Helper()
	cfg, _ := LoadConfig(lt.d.Settings.Home)
	return cfg.Links
}

var linkKeyRule = regexp.MustCompile(`^\.link-[0-9a-f]{16}$`)

// A linked folder is registered at once, read and ask only, under a key that
// never holds its path; the status names its place and the server's id. A
// link whose folder is gone, or is no longer a folder, leaves the list and
// config.json. A missing hop folder still stops the whole list.
func TestLinkedFolderIsRegistered(t *testing.T) {
	lt := newLinkTest(t)
	if code, body := lt.post(t, "/local/v1/links", lt.project+"/"); code != 200 || body != `{"name":"project-atlas-site","status":"linked"}` {
		t.Fatalf("link: %d %s", code, body)
	}
	key := linkKey(lt.project)
	if !linkKeyRule.MatchString(key) || strings.Contains(key, "atlas") {
		t.Fatalf("the key %q", key)
	}
	want := []wire.ClientResource{
		{Key: "notes.md", Name: "notes.md", Kind: "file", About: "File · 5 bytes", Actions: fileActions},
		// index.html, src/app.js, .gitignore and .config/site.yml: .env, .git, build/ and the link are left out, as in the hop folder
		{Key: key, Name: "project-atlas-site", Kind: "folder", About: "Folder · 4 files", Actions: fileActions[:2]},
	}
	if got := lt.f.lastSync(); !reflect.DeepEqual(got, want) {
		t.Fatalf("registered %+v", got)
	}
	data, _ := json.Marshal(lt.f.lastSync()[1])
	if strings.Contains(string(data), lt.root) || strings.Contains(string(data), "code") {
		t.Fatalf("a path reached the server: %s", data)
	}
	if got := lt.kept(t); !slices.Equal(got, []string{lt.project}) {
		t.Fatalf("config.json keeps %q", got)
	}
	_, body, _ := lt.call(t, "GET", "/local/v1/status", "", nil)
	if want := `"links":[{"folder":"` + lt.project + `","name":"project-atlas-site","resource_id":"id-` + key + `"}]`; !strings.Contains(body, want) {
		t.Fatalf("status %s", body)
	}

	// A missing hop folder stops the whole list, links too: nothing is sent.
	syncs := len(lt.f.syncs)
	os.Rename(lt.hop, lt.hop+"-away")
	if err := lt.w.Once(context.Background()); err != errNoFolder || len(lt.f.syncs) != syncs {
		t.Fatalf("a missing hop folder: %v, %d syncs", err, len(lt.f.syncs)-syncs)
	}
	os.Rename(lt.hop+"-away", lt.hop)

	// Gone: the folder is taken away. It leaves the list and config.json.
	os.Rename(lt.project, lt.project+"-away")
	lt.w.Once(context.Background())
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md"}) || len(lt.kept(t)) != 0 {
		t.Fatalf("a link that is gone: registered %v, kept %q", got, lt.kept(t))
	}
	// No longer a folder: a file in its place is gone too.
	os.Rename(lt.project+"-away", lt.project)
	lt.post(t, "/local/v1/links", lt.project)
	os.RemoveAll(lt.project)
	os.WriteFile(lt.project, []byte("a file now"), 0o644)
	lt.w.Once(context.Background())
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md"}) || len(lt.kept(t)) != 0 {
		t.Fatalf("a link that is a file now: registered %v, kept %q", got, lt.kept(t))
	}
}

// Each folder the link route refuses, in its words, all 400.
func TestLinkRefusals(t *testing.T) {
	lt := newLinkTest(t)
	file, shut, big := filepath.Join(lt.root, "a.txt"), filepath.Join(lt.root, "shut"), filepath.Join(lt.root, "big")
	os.WriteFile(file, []byte("a"), 0o644)
	os.Mkdir(shut, 0) // as when macOS keeps hop out
	defer os.Chmod(shut, 0o700)
	os.Mkdir(big, 0o755)
	for i := range mostItems + 1 {
		os.WriteFile(filepath.Join(big, fmt.Sprint(i)), nil, 0o644)
	}
	inHop := filepath.Join(lt.hop, "inside")
	os.Mkdir(inHop, 0o755)
	projectLink := filepath.Join(lt.root, "project-link")
	os.Symlink(lt.project, projectLink)
	whole := func(place string) string {
		return "hop needs a folder of its own, not " + place + ". Choose or make a folder inside it."
	}
	if code, body := lt.post(t, "/local/v1/links", lt.project); code != 200 {
		t.Fatalf("link: %d %s", code, body)
	}
	for _, c := range []struct{ folder, says string }{
		{"code/project-atlas-site", "Choose a folder on this Mac."},
		{filepath.Join(lt.root, "nowhere"), "Choose a folder on this Mac."},
		{file, "Choose a folder on this Mac."},
		{lt.home, whole("your home folder")},
		{filepath.Join(lt.home, "Desktop"), whole("your Desktop")},
		{filepath.Join(lt.home, "Documents"), whole("your Documents folder")},
		{filepath.Join(lt.home, "Downloads"), whole("your Downloads folder")},
		{"/", whole("a whole disk")},
		{"/Volumes", whole("a whole disk")},
		{"/System/Volumes/Data", whole("a whole disk")},
		{lt.d.Settings.Home, "hop keeps its own files in " + lt.d.Settings.Home + ". Choose a folder apart from them."},
		{shut, "macOS does not let hop use " + shut + ". Allow it in System Settings, Privacy & Security, Files and Folders, then try again."},
		{big, "This folder holds 5001 items, and hop can share at most 5000. Choose a folder with fewer."},
		{lt.hop, "That folder is in your hop folder already."},
		{inHop, "That folder is in your hop folder already."},
		{lt.root, "That folder holds your hop folder. Link a folder beside it."},
		{lt.project, "That folder is linked already."},
		{projectLink, "That folder is linked already."},
	} {
		if code, body := lt.post(t, "/local/v1/links", c.folder); code != 400 || body != c.says {
			t.Errorf("link %s: %d %q", c.folder, code, body)
		}
	}
	for i := range maxLinks - 1 {
		dir := filepath.Join(lt.root, "many", fmt.Sprint(i))
		os.MkdirAll(dir, 0o755)
		if code, body := lt.post(t, "/local/v1/links", dir); code != 200 {
			t.Fatalf("link %d: %d %s", i, code, body)
		}
	}
	if code, body := lt.post(t, "/local/v1/links", filepath.Join(lt.root, "code", "other")); code != 400 || body != "You can link 20 folders at most." {
		t.Fatalf("the 21st: %d %q", code, body)
	}
	if code, body, _ := lt.call(t, "POST", "/local/v1/links", `{"folder":`, nil); code != 400 || strings.TrimSpace(body) != "Invalid JSON payload" {
		t.Fatalf("not JSON: %d %s", code, body)
	}
	if n := len(lt.kept(t)); n != maxLinks {
		t.Fatalf("config.json keeps %d links", n)
	}
}

// Unlink takes the link out of config.json and registers the list at once.
// Only a linked folder of this device can be unlinked; its folder stays.
func TestUnlink(t *testing.T) {
	lt := newLinkTest(t)
	lt.post(t, "/local/v1/links", lt.project)
	id := lt.w.ID(linkKey(lt.project))
	for _, other := range []string{"", "id-notes.md", "nope"} {
		if code, body, _ := lt.call(t, "POST", "/local/v1/links/remove", `{"resource_id":"`+other+`"}`, nil); code != 404 ||
			strings.TrimSpace(body) != "not a linked folder of this device" {
			t.Fatalf("unlink %q: %d %s", other, code, body)
		}
	}
	code, body, _ := lt.call(t, "POST", "/local/v1/links/remove", `{"resource_id":"`+id+`"}`, nil)
	if code != 200 || strings.TrimSpace(body) != `{"status":"unlinked"}` {
		t.Fatalf("unlink: %d %s", code, body)
	}
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md"}) || len(lt.kept(t)) != 0 {
		t.Fatalf("after unlink: registered %v, kept %q", got, lt.kept(t))
	}
	if _, err := os.Stat(filepath.Join(lt.project, "index.html")); err != nil {
		t.Fatal("the folder was touched")
	}
	if _, body, _ := lt.call(t, "GET", "/local/v1/status", "", nil); !strings.Contains(body, `"links":[]`) {
		t.Fatalf("status %s", body)
	}
	if code, _, _ := lt.call(t, "POST", "/local/v1/links/remove", `{"resource_id":"`+id+`"}`, nil); code != 404 {
		t.Fatalf("unlink again: %d", code)
	}
}

// Copy puts the whole folder into the hop folder, hidden files too and no
// link, where it is registered with read, ask and write. A half copy is
// never there; a refused copy leaves nothing behind.
func TestCopyIntoTheHopFolder(t *testing.T) {
	lt := newLinkTest(t)
	if code, body := lt.post(t, "/local/v1/copy", lt.project); code != 200 || body != `{"name":"project-atlas-site","status":"copied"}` {
		t.Fatalf("copy: %d %s", code, body)
	}
	copied := filepath.Join(lt.hop, "project-atlas-site")
	var got []string
	filepath.WalkDir(copied, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(copied, p)
			got = append(got, rel)
		}
		return nil
	})
	slices.Sort(got)
	if want := []string{".config/site.yml", ".env", ".git/HEAD", ".gitignore", "build/out.js", "index.html", "src/app.js"}; !slices.Equal(got, want) {
		t.Fatalf("copied %q", got)
	}
	last := lt.f.lastSync()
	if len(last) != 2 || last[0].Key != "notes.md" || last[1].Key != "project-atlas-site" || !reflect.DeepEqual(last[1].Actions, fileActions) {
		t.Fatalf("registered %+v", last)
	}
	if code, body := lt.post(t, "/local/v1/copy", lt.project); code != 400 || body != "Your hop folder already has something named project-atlas-site." {
		t.Fatalf("copy again: %d %q", code, body)
	}

	sparse := filepath.Join(lt.root, "huge", "disk.img")
	os.MkdirAll(filepath.Dir(sparse), 0o755)
	f, _ := os.Create(sparse)
	f.Truncate(MaxCopy + 1) // 500 MB and a byte, sparse: nothing is written
	f.Close()
	for _, c := range []struct{ folder, says string }{
		{"huge", "Choose a folder on this Mac."},
		{lt.home, "hop needs a folder of its own, not your home folder. Choose or make a folder inside it."},
		{lt.hop, "That folder is in your hop folder already."},
		{copied, "That folder is in your hop folder already."},
		{lt.root, "That folder holds your hop folder. Copy a folder beside it."},
		{filepath.Dir(sparse), "That folder is too big to copy: more than 500 MB."},
	} {
		if code, body := lt.post(t, "/local/v1/copy", c.folder); code != 400 || body != c.says {
			t.Errorf("copy %s: %d %q", c.folder, code, body)
		}
	}
	entries, _ := os.ReadDir(lt.hop)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"notes.md", "project-atlas-site"}) {
		t.Fatalf("the hop folder holds %q", names)
	}
	// The hop folder missing: said as Open hop folder says it.
	os.Rename(lt.hop, lt.hop+"-away")
	if code, body := lt.post(t, "/local/v1/copy", filepath.Join(lt.root, "code", "other")); code != 400 || body != missingWords(lt.hop) {
		t.Fatalf("copy with no hop folder: %d %q", code, body)
	}
}

// Moving the hop folder keeps the links, and never into a linked folder,
// which would share it whole.
func TestMoveKeepsTheLinks(t *testing.T) {
	lt := newLinkTest(t)
	lt.post(t, "/local/v1/links", lt.project)
	code, body, _ := lt.call(t, "POST", "/local/v1/folder/move", `{"to":"`+lt.project+`"}`, nil)
	if code != 400 || strings.TrimSpace(body) != "That place is in a linked folder. Choose a place outside it." {
		t.Fatalf("a move into a linked folder: %d %s", code, body)
	}
	to := filepath.Join(lt.root, "elsewhere")
	os.Mkdir(to, 0o755)
	if code, body, _ := lt.call(t, "POST", "/local/v1/folder/move", `{"to":"`+to+`"}`, nil); code != 200 {
		t.Fatalf("move: %d %s", code, body)
	}
	if got := lt.kept(t); !slices.Equal(got, []string{lt.project}) {
		t.Fatalf("config.json after the move keeps %q", got)
	}
}

// A read and an ask of a linked folder run as on a folder of the hop folder,
// from where it is; a write is refused before anything runs, and so is any
// action that is not one of the item's own.
func TestRunsOnALinkedFolder(t *testing.T) {
	s := newSetup(t)
	project := filepath.Join(t.TempDir(), "project-atlas-site")
	for name, body := range map[string]string{"plan.md": "Client A's launch is planned for 14 March.\n", ".env": "KEY=secret", ".git/HEAD": "x"} {
		os.MkdirAll(filepath.Dir(filepath.Join(project, name)), 0o755)
		os.WriteFile(filepath.Join(project, name), []byte(body), 0o644)
	}
	project, _ = filepath.EvalSymlinks(project)
	s.w.Links, s.w.Unlink = func() []string { return []string{project} }, func(string) {}
	if err := s.w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	key := linkKey(project)

	res := s.r.Handle(context.Background(), true, runOf("r1", key, "folder", "read", true, wire.Inputs{}))
	data, _ := base64.StdEncoding.DecodeString(res.DataBase64)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if res.Outcome != "ran" || res.Name != "project-atlas-site.zip" || err != nil {
		t.Fatalf("read: %+v %v", res.Outcome+" "+res.Name, err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"project-atlas-site/plan.md"}) {
		t.Fatalf("the package holds %q", names)
	}

	if res := s.r.Handle(context.Background(), true, runOf("r2", key, "folder", "ask", true, question)); res.Outcome != "ran" ||
		res.Text != "Client A's launch is planned for 14 March." {
		t.Fatalf("ask: %+v", res)
	}
	if res := s.r.Handle(context.Background(), true, runOf("r3", key, "folder", "write", true, wire.Inputs{Instruction: "add a line"})); res.Outcome != "failed" ||
		res.Reason != "refused" || res.Detail != "Write is not offered for a linked folder." {
		t.Fatalf("write: %+v", res)
	}
	if res := s.r.Handle(context.Background(), true, runOf("r4", key, "folder", "delete", true, wire.Inputs{})); res.Outcome != "failed" ||
		res.Detail != `A folder has no action "delete".` {
		t.Fatalf("delete: %+v", res)
	}
	if n := s.agent.count(); n != 1 {
		t.Fatalf("the agent ran %d times, want the ask only", n)
	}
	if entries, _ := os.ReadDir(project); len(entries) != 3 {
		t.Fatalf("the linked folder was changed: %d entries", len(entries))
	}
}
