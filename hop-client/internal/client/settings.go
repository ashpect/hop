// Package client is hop's own client on a device: it signs the owner in,
// registers the hop folder's items as resources, runs the requests the server
// hands it, and serves the app on 127.0.0.1 (03-client-execution.md).
package client

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Settings are the client's settings (docs/internals.md, part 4.10).
type Settings struct {
	Home      string // HOP_CLIENT_HOME, --home: everything the client owns
	Folder    string // HOP_FOLDER, --folder: the hop folder; empty: the one hop init kept, or ~/Desktop/hop-shared
	UseFolder bool   // --use-folder: hop init may take a folder that already holds things
	NoBrowser bool   // --no-browser: the door of hop run or hop app opens nothing on this Mac; the app shows the address
	Door      string // HOP_DOOR_ADDR, --door: the local door, on 127.0.0.1 only
	App       string // HOP_APP_DIR, --app: the built app
	ClaudeBin string // HOP_CLAUDE_BIN: the Claude Code CLI
	FakeAgent string // HOP_FAKE_AGENT: a script that answers in place of Claude Code; tests only
	Model     string // HOP_CLAUDE_MODEL: the model of a run
	Sandbox   bool   // HOP_SANDBOX=off runs Claude Code without the sandbox-exec wrap
	Update    string // HOP_UPDATE_URL: where hop app asks for the newest Hop (GitHub; for tests an address on this computer); "" asks nobody
}

// FromEnv reads the settings from the environment, with their defaults.
func FromEnv(getenv func(string) string) Settings {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	or := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	return Settings{
		Home:      or("HOP_CLIENT_HOME", filepath.Join(home, ".hop-client")),
		Folder:    getenv("HOP_FOLDER"),
		Door:      or("HOP_DOOR_ADDR", "127.0.0.1:3941"),
		App:       or("HOP_APP_DIR", filepath.Join(filepath.Dir(exe), "app")),
		ClaudeBin: or("HOP_CLAUDE_BIN", "claude"),
		FakeAgent: getenv("HOP_FAKE_AGENT"),
		Model:     or("HOP_CLAUDE_MODEL", "haiku"),
		Sandbox:   getenv("HOP_SANDBOX") != "off",
		Update:    releaseAddress(getenv("HOP_UPDATE_URL")),
	}
}

// Config is what hop init keeps in <home>/config.json (part 4.1, step 5).
type Config struct {
	Server   string `json:"server"`
	DeviceID string `json:"device_id"`
	Ident    string `json:"ident"` // hop@username-devicename
	Name     string `json:"name"`
	Token    string `json:"token"` // the device credential, hopd_...
	Username string `json:"username"`
	Folder   string `json:"folder"`            // the hop folder hop init set up
	Welcome  bool   `json:"welcome,omitempty"` // hop app: steps 3 and 4 of the first run are not done
	Agent    bool   `json:"agent,omitempty"`   // Claude Code was connected when the owner signed out
	Links    []Link `json:"links,omitempty"`   // the linked folders, outside the hop folder

	Others []Config `json:"others,omitempty"` // the accounts signed in here before, as they were left and with no credential
}

// of is what this Mac kept of an account: the one config.json is of, or one
// signed in here before it. The server takes a name in any case.
func (c Config) of(server, username string) (Config, bool) {
	for _, k := range append([]Config{c}, c.Others...) {
		if k.Server == server && strings.EqualFold(k.Username, strings.TrimSpace(username)) {
			return k, true
		}
	}
	return Config{}, false
}

// without is every account this Mac kept but one, for the config.json of that one.
func (c Config) without(server, username string) []Config {
	var out []Config
	for _, k := range append([]Config{c}, c.Others...) {
		if k.DeviceID != "" && !(k.Server == server && strings.EqualFold(k.Username, username)) {
			k.Token, k.Others = "", nil
			out = append(out, k)
		}
	}
	return out
}

// Link is a linked folder: its real path, and the key it is registered
// under, made at random when it was linked, so the key tells nothing of the
// path. It stays the same as long as the link does.
type Link struct {
	Folder string `json:"folder"`
	Key    string `json:"key"`
}

// folder is the hop folder as an absolute path: the one given, else the one
// hop init kept, else ~/Desktop/hop-shared (~/hop-shared off a Mac, where
// there is no Desktop).
func (s Settings) folder(kept string) (string, error) {
	f := s.Folder
	if f == "" {
		f = kept
	}
	if f == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		f = filepath.Join(home, "Desktop", "hop-shared")
		if _, err := os.Stat(filepath.Join(home, "Desktop")); err != nil && goos != "darwin" {
			f = filepath.Join(home, "hop-shared") // a computer with no Desktop, such as a server
		}
	}
	return filepath.Abs(f)
}

// ErrNotSetUp is the answer of every command but init before hop init ran.
var ErrNotSetUp = errors.New("This device is not set up yet. Run hop init first.")

// LoadConfig reads config.json.
func LoadConfig(home string) (Config, error) {
	var c Config
	data, err := os.ReadFile(filepath.Join(home, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, ErrNotSetUp
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil || c.Token == "" || c.Server == "" {
		return c, ErrNotSetUp
	}
	return c, nil
}

// SaveConfig writes config.json, readable by the owner only.
func SaveConfig(home string, c Config) error {
	data, _ := json.MarshalIndent(c, "", "  ")
	return writePrivate(filepath.Join(home, "config.json"), append(data, '\n'))
}

// writePrivate writes a file of the client home with mode 0600, whole or not at all.
func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil { // whole on the disk before it takes the old one's place, also at a power cut
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
