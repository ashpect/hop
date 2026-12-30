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
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
	lt.d.watcher, lt.d.watcherAPI = lt.w, lt.d.API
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
	var out []string
	for _, l := range cfg.Links {
		out = append(out, l.Folder)
	}
	return out
}

// keyOf is the key config.json keeps for a linked folder, or "".
func (lt *linkTest) keyOf(t *testing.T, folder string) string {
	t.Helper()
	cfg, _ := LoadConfig(lt.d.Settings.Home)
	for _, l := range cfg.Links {
		if l.Folder == folder {
			return l.Key
		}
	}
	return ""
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
	key := lt.keyOf(t, lt.project)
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
		if runtime.GOOS != "darwin" && strings.Contains(c.folder, "/Volumes") {
			continue // the Mac's own disks
		}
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
	id := lt.w.ID(lt.keyOf(t, lt.project))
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
	key := ".link-0123456789abcdef"
	s.w.Links, s.w.Unlink = func() []Link { return []Link{{Folder: project, Key: key}} }, func(string) {}
	if err := s.w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}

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

// A server older than linked folders refuses a list with one (a folder with
// two actions). The hop folder is still registered without it; a folder
// linked there is taken out again, in plain words. A server that cannot be
// reached gets the link at the next look.
func TestLinkOnAServerThatRefusesIt(t *testing.T) {
	lt := newLinkTest(t)
	lt.f.mu.Lock()
	lt.f.oldCheck = true
	lt.f.mu.Unlock()
	if code, body := lt.post(t, "/local/v1/links", lt.project); code != 400 || body != "This hop server does not take linked folders yet." {
		t.Fatalf("link: %d %q", code, body)
	}
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md"}) || len(lt.kept(t)) != 0 {
		t.Fatalf("after the refusal: registered %v, kept %q", got, lt.kept(t))
	}
	// A device that holds a link already, now on such a server (Change
	// server to an older one): the link waits, and the hop folder goes on.
	lt.d.mu.Lock()
	lt.d.Config.Links = []Link{{Folder: lt.project, Key: ".link-0123456789abcdef"}}
	SaveConfig(lt.d.Settings.Home, lt.d.Config)
	lt.d.mu.Unlock()
	os.WriteFile(filepath.Join(lt.hop, "new.txt"), []byte("new"), 0o644)
	syncs := len(lt.f.syncs)
	if err := lt.w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"new.txt", "notes.md"}) || len(lt.f.syncs) != syncs+2 {
		t.Fatalf("an older server: registered %v in %d syncs", got, len(lt.f.syncs)-syncs)
	}
	lt.w.Once(context.Background())
	if len(lt.f.syncs) != syncs+2 || !slices.Equal(lt.kept(t), []string{lt.project}) {
		t.Fatalf("the refused list is sent again (%d syncs), or the link is gone: %q", len(lt.f.syncs)-syncs, lt.kept(t))
	}

	// No server at all: linked, and registered at the next look.
	lt.d.mu.Lock()
	lt.d.Config.Links = nil
	lt.d.mu.Unlock()
	lt.f.Close()
	if code, body := lt.post(t, "/local/v1/links", lt.project); code != 200 || body != `{"name":"project-atlas-site","status":"linked"}` {
		t.Fatalf("link with no server: %d %q", code, body)
	}
	if !slices.Equal(lt.kept(t), []string{lt.project}) {
		t.Fatalf("config.json keeps %q", lt.kept(t))
	}
}

// Keys are made at random, one for each link, and kept: a link's key says
// nothing of its path, and stays over a look, a restart and a move.
func TestLinkKeysAreRandomAndKept(t *testing.T) {
	lt := newLinkTest(t)
	other := filepath.Join(lt.root, "code", "other")
	lt.post(t, "/local/v1/links", lt.project)
	lt.post(t, "/local/v1/links", other)
	a, b := lt.keyOf(t, lt.project), lt.keyOf(t, other)
	if !linkKeyRule.MatchString(a) || !linkKeyRule.MatchString(b) || a == b {
		t.Fatalf("keys %q %q", a, b)
	}
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md", a, b}) {
		t.Fatalf("registered %v", got)
	}
	cfg, _ := LoadConfig(lt.d.Settings.Home)
	data, _ := json.Marshal(cfg.Links)
	if want := `[{"folder":"` + lt.project + `","key":"` + a + `"},{"folder":"` + other + `","key":"` + b + `"}]`; string(data) != want {
		t.Fatalf("config.json keeps %s", data)
	}
}

// A link whose parent is not there (a disk that is not connected) is left
// out and kept, and comes back by itself with its key; one whose parent is
// a file now is gone. Its files are counted once a minute, a new link at once.
func TestLinkThatComesBack(t *testing.T) {
	lt := newLinkTest(t)
	disk := filepath.Join(lt.root, "disk")
	folder, flat := filepath.Join(disk, "photos"), filepath.Join(lt.root, "flat", "notes")
	os.MkdirAll(folder, 0o755)
	os.MkdirAll(flat, 0o755)
	os.WriteFile(filepath.Join(folder, "a.jpg"), []byte("a"), 0o644)
	lt.post(t, "/local/v1/links", folder)
	lt.post(t, "/local/v1/links", flat)
	key := lt.keyOf(t, folder)
	if got := lt.f.lastSync(); len(got) != 3 || got[1].Key != key || got[1].About != "Folder · 1 file" {
		t.Fatalf("registered %+v", got)
	}

	os.Rename(disk, disk+"-away")
	lt.w.Once(context.Background())
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md", lt.keyOf(t, flat)}) || len(lt.kept(t)) != 2 {
		t.Fatalf("its disk away: registered %v, kept %q", got, lt.kept(t))
	}
	os.Rename(disk+"-away", disk)
	lt.w.Once(context.Background())
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md", key, lt.keyOf(t, flat)}) {
		t.Fatalf("its disk back: registered %v", got)
	}

	// Counted once a minute: a new file, and the warning of a secret, show in
	// the about line later.
	os.WriteFile(filepath.Join(folder, "id_rsa"), []byte("b"), 0o644)
	lt.w.Once(context.Background())
	if about := lt.f.lastSync()[1].About; about != "Folder · 1 file" {
		t.Fatalf("counted again within the minute: %q", about)
	}
	defer func(every time.Duration) { linkCountEvery = every }(linkCountEvery)
	linkCountEvery = 0
	lt.w.Once(context.Background())
	if about := lt.f.lastSync()[1].About; about != "Folder · 2 files · may hold secrets" {
		t.Fatalf("counted after the minute: %q", about)
	}

	// Its parent is a file now: gone.
	os.RemoveAll(filepath.Dir(flat))
	os.WriteFile(filepath.Dir(flat), []byte("a file"), 0o644)
	lt.w.Once(context.Background())
	if got := lt.kept(t); !slices.Equal(got, []string{folder}) {
		t.Fatalf("its parent a file: kept %q", got)
	}
}

// A hidden folder, or one whose name the server cannot take, is never linked
// or copied: nothing is written. Another spelling of a linked folder (case,
// on a disk that ignores it) is linked already.
func TestLinkAndCopyRefuseWhatCannotShow(t *testing.T) {
	lt := newLinkTest(t)
	hidden, long := filepath.Join(lt.root, ".secret"), filepath.Join(lt.root, strings.Repeat("n", 181))
	os.Mkdir(hidden, 0o755)
	os.Mkdir(long, 0o755)
	const says = "hop cannot share a folder with that name. Rename it, then try again."
	for _, route := range []string{"/local/v1/links", "/local/v1/copy"} {
		for _, f := range []string{hidden, long} {
			if code, body := lt.post(t, route, f); code != 400 || body != says {
				t.Errorf("%s %s: %d %q", route, filepath.Base(f)[:7], code, body)
			}
		}
	}
	if entries, _ := os.ReadDir(lt.hop); len(entries) != 1 || len(lt.kept(t)) != 0 {
		t.Fatalf("the hop folder holds %d things, %d links", len(entries), len(lt.kept(t)))
	}

	lt.post(t, "/local/v1/links", lt.project)
	upper := filepath.Join(filepath.Dir(lt.project), strings.ToUpper(filepath.Base(lt.project)))
	if _, err := os.Stat(upper); err != nil {
		t.Skip("this disk tells case apart")
	}
	if code, body := lt.post(t, "/local/v1/links", upper); code != 400 || body != "That folder is linked already." {
		t.Fatalf("another spelling: %d %q", code, body)
	}
}

// The watcher of a round that ended (before a Change server or a sign in)
// is never used: a link made in between goes to no server, and its first
// look of the new round registers it.
func TestLinkNeverGoesToTheServerLeft(t *testing.T) {
	lt := newLinkTest(t)
	lt.d.mu.Lock()
	lt.d.API = &API{Base: "http://127.0.0.1:9", Token: tokenB} // the new server; its work has not started yet
	lt.d.mu.Unlock()
	syncs := len(lt.f.syncs)
	if code, body := lt.post(t, "/local/v1/links", lt.project); code != 200 || len(lt.f.syncs) != syncs {
		t.Fatalf("link: %d %s, %d syncs to the server left", code, body, len(lt.f.syncs)-syncs)
	}
	if _, body, _ := lt.call(t, "GET", "/local/v1/status", "", nil); !strings.Contains(body, `"resource_id":""`) {
		t.Fatalf("status %s", body)
	}
}

// Runner.clean leaves the hidden copy of a copy that runs now, through a
// Change server or a sign out and in; one left by a hop that ended goes.
func TestCleanLeavesARunningCopy(t *testing.T) {
	folder := t.TempDir()
	running, left := filepath.Join(folder, ".hop-saving-copy-aaaa"), filepath.Join(folder, ".hop-saving-copy-bbbb")
	for _, d := range []string{running, left} {
		os.MkdirAll(filepath.Join(d, "src"), 0o755)
	}
	r := &Runner{Folder: folder, waiting: map[string]string{}, Copying: func(p string) bool { return p == running }}
	r.clean()
	if _, err := os.Stat(filepath.Join(running, "src")); err != nil {
		t.Fatal("the running copy was cleaned")
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatalf("the copy left: %v", err)
	}
}

// Links and custom resources in one list: a server that refuses the links
// still takes a custom resource that is fine, and a custom resource the
// server refuses never takes the links away.
func TestWatcher_LinksAndCustomsAreBlamedApart(t *testing.T) {
	lt := newLinkTest(t)
	custom := func(key string) wire.ClientResource {
		return wire.ClientResource{Key: key, Name: key[1:], Kind: "custom", About: customAbout,
			Actions: []wire.Action{{Name: "find a free slot", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}}}}
	}
	extra := []wire.ClientResource{custom(".custom-one")}
	lt.w.Extra = func(context.Context) ([]wire.ClientResource, error) { return extra, nil }
	lt.d.mu.Lock()
	lt.d.Config.Links = []Link{{Folder: lt.project, Key: ".link-0123456789abcdef"}}
	lt.d.mu.Unlock()

	lt.f.mu.Lock()
	lt.f.oldCheck = true
	lt.f.mu.Unlock()
	if err := lt.w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md", ".custom-one"}) {
		t.Fatalf("an older server: registered %v", got)
	}

	lt.f.mu.Lock()
	lt.f.oldCheck, lt.f.refuseKey = false, ".custom-two"
	lt.f.mu.Unlock()
	extra = []wire.ClientResource{custom(".custom-two")}
	if err := lt.w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keys(lt.f.lastSync()); !slices.Equal(got, []string{"notes.md", ".link-0123456789abcdef", ".custom-one"}) {
		t.Fatalf("a custom resource refused: registered %v", got)
	}
}
