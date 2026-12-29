package client

// hop service install and hop service remove: hop run as a background
// service of this account, which starts with the computer and starts again
// when it fails (07-segregation.md, "The daemon"). A LaunchAgent on macOS, a
// systemd user unit on Linux. Where the Hop app is, the app starts hop.

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	launchLabel = "me.ashpect.hop.run" // the LaunchAgent; the Hop app is me.ashpect.hop
	systemdUnit = "hop.service"
)

// serviceEnv are the settings of this hop that the service's hop run gets
// too. Never a credential: the service file is not a place for one.
var serviceEnv = []string{"HOP_DOOR_ADDR", "HOP_CLAUDE_BIN", "HOP_CLAUDE_MODEL", "HOP_SANDBOX"}

// service is what Service needs from the computer; tests replace all of it.
type service struct {
	goos    string
	home    string                                                       // the account's home folder
	exe     string                                                       // this hop binary
	uid     string                                                       // launchd's domain is gui/<uid>
	user    string                                                       // for loginctl
	getenv  func(string) string                                          //
	run     func(ctx context.Context, name string, args ...string) error // a command's failure is its first line
	hopApps []string                                                     // where the Hop app may be
	linger  string                                                       // where systemd keeps the accounts whose services outlive their sessions
	pause   time.Duration                                                // between two tries to start the LaunchAgent
}

func thisService() (service, error) {
	exe, err := hopExe()
	if err != nil {
		return service{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return service{}, err
	}
	// The account by its number when the system does not tell its name:
	// launchd and loginctl take either.
	uid := strconv.Itoa(os.Getuid())
	name := uid
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
	}
	return service{goos: goos, home: home, exe: exe, uid: uid, user: name, getenv: os.Getenv,
		run: func(ctx context.Context, name string, args ...string) error {
			out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
			if line := firstLine(string(out)); err != nil && line != "" {
				return errors.New(line)
			}
			return err
		},
		hopApps: []string{"/Applications/Hop.app", filepath.Join(home, "Applications", "Hop.app")},
		linger:  "/var/lib/systemd/linger", pause: time.Second}, nil
}

// Service is hop service <verb>.
func Service(ctx context.Context, s Settings, verb string, out io.Writer) error {
	sv, err := thisService()
	if err != nil {
		return err
	}
	switch verb {
	case "install":
		return sv.install(ctx, s, out)
	case "remove":
		return sv.remove(ctx, out)
	}
	return errors.New("hop service install, or hop service remove")
}

// file is where the service's file is, and whether this system has services hop knows.
func (sv service) file() (string, error) {
	switch sv.goos {
	case "darwin":
		return filepath.Join(sv.home, "Library", "LaunchAgents", launchLabel+".plist"), nil
	case "linux":
		dir := sv.getenv("XDG_CONFIG_HOME")
		if dir == "" {
			dir = filepath.Join(sv.home, ".config")
		}
		return filepath.Join(dir, "systemd", "user", systemdUnit), nil
	}
	return "", errors.New("hop has no service for this system. Start hop yourself: hop run")
}

func (sv service) install(ctx context.Context, s Settings, out io.Writer) error {
	file, err := sv.file()
	if err != nil {
		return err
	}
	if _, err := LoadConfig(s.Home); err != nil {
		return err // not set up: hop init first
	}
	for _, app := range sv.hopApps {
		if _, err := os.Stat(app); err == nil && sv.goos == "darwin" {
			return fmt.Errorf("The Hop app is on this Mac (%s) and starts hop itself. Open it, and switch on \"Open Hop when you log in\" in its Settings.", app)
		}
	}
	home, err := filepath.Abs(s.Home)
	if err != nil {
		return err
	}
	env := [][2]string{{"PATH", sv.getenv("PATH")}, {"HOP_CLIENT_HOME", home}}
	for _, k := range serviceEnv {
		if v := sv.getenv(k); v != "" {
			env = append(env, [2]string{k, v})
		}
	}
	for _, kv := range append(env, [2]string{"", sv.exe}) {
		if strings.ContainsAny(kv[1], "\n\r\x00") {
			return errors.New("A setting or a path of this hop holds a line break, which a service file cannot keep.")
		}
	}
	text := systemdText(sv.exe, env)
	if sv.goos == "darwin" {
		text = launchdText(sv.exe, env, filepath.Join(home, "run.log"))
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	before, _ := os.ReadFile(file) // the service of an earlier install: put back when this one fails
	if err := writePrivate(file, []byte(text)); err != nil {
		return err
	}
	back := func() {
		if before == nil {
			os.Remove(file)
		} else {
			writePrivate(file, before)
		}
	}
	if sv.goos == "darwin" {
		domain := "gui/" + sv.uid
		sv.run(ctx, "launchctl", "bootout", domain+"/"+launchLabel) // the one from before, when there is one
		err := sv.run(ctx, "launchctl", "bootstrap", domain, file)
		for try := 0; err != nil && try < 3 && ctx.Err() == nil; try++ { // the one from before may still be on its way out
			time.Sleep(sv.pause)
			err = sv.run(ctx, "launchctl", "bootstrap", domain, file)
		}
		if err != nil {
			back()
			if before != nil {
				sv.run(ctx, "launchctl", "bootstrap", domain, file) // the one from before, started again
			}
			return fmt.Errorf("macOS did not take the service: %w", err)
		}
		fmt.Fprintf(out, "hop now runs in the background, and starts when you log in. Its log is %s.\n", filepath.Join(home, "run.log"))
		return nil
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", systemdUnit}, {"restart", systemdUnit}} {
		if err := sv.run(ctx, "systemctl", append([]string{"--user"}, args...)...); err != nil {
			if before == nil {
				sv.run(ctx, "systemctl", "--user", "disable", systemdUnit) // an enable that went through leaves nothing behind
			}
			back()
			sv.run(ctx, "systemctl", "--user", "daemon-reload")
			return fmt.Errorf("systemd did not take the service (%w). Where your account has no systemd, start hop yourself: hop run", err)
		}
	}
	fmt.Fprintln(out, "hop now runs in the background. Its log: journalctl --user -u hop")
	// Without this, systemd stops an account's services when its last session ends.
	if _, err := os.Stat(filepath.Join(sv.linger, sv.user)); err == nil || sv.run(ctx, "loginctl", "enable-linger", sv.user) == nil {
		fmt.Fprintln(out, "It keeps running after you log out, and starts with the computer.")
	} else {
		fmt.Fprintf(out, "It stops when you log out, until you run this once: sudo loginctl enable-linger %s\n", sv.user)
	}
	return nil
}

func (sv service) remove(ctx context.Context, out io.Writer) error {
	file, err := sv.file()
	if err != nil {
		return err
	}
	if _, err := os.Stat(file); err != nil {
		fmt.Fprintln(out, "hop has no service on this device.")
		return nil
	}
	// A stop that fails while the service is still there removes nothing. One
	// that fails with no service loaded had nothing to stop.
	said := "hop no longer runs in the background."
	if sv.goos == "darwin" {
		target := "gui/" + sv.uid + "/" + launchLabel
		if err := sv.run(ctx, "launchctl", "bootout", target); err != nil && sv.run(ctx, "launchctl", "print", target) == nil {
			return fmt.Errorf("macOS did not stop hop's service (%w). Nothing was removed.", err)
		}
	} else if err := sv.run(ctx, "systemctl", "--user", "disable", "--now", systemdUnit); err != nil {
		if sv.run(ctx, "systemctl", "--user", "is-active", "--quiet", systemdUnit) == nil {
			return fmt.Errorf("systemd did not stop hop's service (%w). Nothing was removed.", err)
		}
		said = fmt.Sprintf("hop's service is removed. systemd did not answer (%v), so a hop it started may run until you log out.", err)
	}
	if err := os.Remove(file); err != nil {
		return err
	}
	if sv.goos == "linux" {
		sv.run(ctx, "systemctl", "--user", "daemon-reload")
	}
	fmt.Fprintln(out, said+" This device is still signed in: hop run starts it.")
	return nil
}

// launchdText is the LaunchAgent: started at login, and again after a
// failure. A hop run that ends well (signed out, or not set up) stays ended.
func launchdText(exe string, env [][2]string, log string) string {
	esc := func(s string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	var vars strings.Builder
	for _, kv := range env {
		fmt.Fprintf(&vars, "\t\t<key>%s</key>\n\t\t<string>%s</string>\n", esc(kv[0]), esc(kv[1]))
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + esc(exe) + `</string>
		<string>run</string>
		<string>--no-browser</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
` + vars.String() + `	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>StandardOutPath</key>
	<string>` + esc(log) + `</string>
	<key>StandardErrorPath</key>
	<string>` + esc(log) + `</string>
</dict>
</plist>
`
}

// systemdText is the user unit, with the same rule: again after a failure,
// not after a hop run that ended well.
func systemdText(exe string, env [][2]string) string {
	// In a unit file a % starts a specifier. A $ is a variable only in the
	// arguments of ExecStart, never in the program's path or in Environment.
	quote := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
	}
	var vars strings.Builder
	for _, kv := range env {
		fmt.Fprintf(&vars, "Environment=%s\n", quote(kv[0]+"="+kv[1]))
	}
	return `[Unit]
Description=hop: runs what you allowed, on what this device shares

[Service]
ExecStart=` + quote(exe) + ` run --no-browser
` + vars.String() + `Restart=on-failure
RestartSec=10

[Install]
WantedBy=default.target
`
}
