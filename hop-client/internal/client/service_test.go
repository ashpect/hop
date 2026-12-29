package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// serviceTest is a signed in device and a computer that only notes what it is asked to run.
type serviceTest struct {
	sv    service
	s     Settings
	calls []string
	fail  string // a command that starts with this fails
}

func newServiceTest(t *testing.T, system string) *serviceTest {
	f := newFakeServer(t)
	root := t.TempDir()
	st := &serviceTest{s: Settings{Home: filepath.Join(root, "home", ".hop-client"), Folder: filepath.Join(root, "hop")}}
	if _, err := SignIn(context.Background(), st.s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"PATH": "/usr/local/bin:/usr/bin", "HOP_SANDBOX": "off", "ANTHROPIC_API_KEY": "sk-secret"}
	st.sv = service{goos: system, home: filepath.Join(root, "home"), exe: "/opt/hop tools/hop", uid: "501", user: "maya",
		getenv:  func(k string) string { return env[k] },
		hopApps: []string{filepath.Join(root, "Applications", "Hop.app")},
		linger:  filepath.Join(root, "linger"),
		run: func(_ context.Context, name string, args ...string) error {
			call := name + " " + strings.Join(args, " ")
			st.calls = append(st.calls, call)
			if st.fail != "" && strings.HasPrefix(call, st.fail) {
				return errors.New("Failed to connect to bus")
			}
			return nil
		}}
	return st
}

func TestServiceOnLinux(t *testing.T) {
	st := newServiceTest(t, "linux")
	ctx := context.Background()
	file := filepath.Join(st.sv.home, ".config", "systemd", "user", "hop.service")
	var out bytes.Buffer
	if err := st.sv.install(ctx, st.s, &out); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(file)
	home, _ := filepath.Abs(st.s.Home)
	for _, want := range []string{`ExecStart="/opt/hop tools/hop" run --no-browser`, `Environment="PATH=/usr/local/bin:/usr/bin"`,
		`Environment="HOP_CLIENT_HOME=` + home + `"`, `Environment="HOP_SANDBOX=off"`, "Restart=on-failure", "WantedBy=default.target"} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("no %q in the unit:\n%s", want, text)
		}
	}
	if strings.Contains(string(text), "sk-secret") {
		t.Fatal("a credential is in the service file")
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
		t.Fatalf("the unit's mode: %v", info.Mode())
	}
	want := []string{"systemctl --user daemon-reload", "systemctl --user enable hop.service", "systemctl --user restart hop.service", "loginctl enable-linger maya"}
	if !slices.Equal(st.calls, want) || !strings.Contains(out.String(), "It keeps running after you log out") {
		t.Fatalf("install ran %q and said %q", st.calls, out.String())
	}

	// A system that does not let the account linger says what to run.
	st.calls, st.fail = nil, "loginctl"
	out.Reset()
	if err := st.sv.install(ctx, st.s, &out); err != nil || !strings.Contains(out.String(), "sudo loginctl enable-linger maya") {
		t.Fatalf("no linger: %v %q", err, out.String())
	}

	// An account that lingers already is not asked for again.
	os.MkdirAll(st.sv.linger, 0o755)
	os.WriteFile(filepath.Join(st.sv.linger, "maya"), nil, 0o644)
	st.calls = nil
	out.Reset()
	if err := st.sv.install(ctx, st.s, &out); err != nil || slices.Contains(st.calls, "loginctl enable-linger maya") || !strings.Contains(out.String(), "It keeps running after you log out") {
		t.Fatalf("an account that lingers: %v, ran %q, said %q", err, st.calls, out.String())
	}

	// An install over one that works, refused: the one that works stays as it was.
	was, _ := os.ReadFile(file)
	st.fail = "systemctl --user restart"
	if err := st.sv.install(ctx, st.s, io.Discard); err == nil {
		t.Fatal("a refused install was taken")
	}
	if now, _ := os.ReadFile(file); len(was) == 0 || string(now) != string(was) {
		t.Fatalf("after a refused install over a service that works:\n%s", now)
	}
	// A stop that systemd refuses while the service runs removes nothing.
	st.fail = "systemctl --user disable"
	if err := st.sv.remove(ctx, io.Discard); err == nil || !strings.Contains(err.Error(), "Nothing was removed") {
		t.Fatalf("a stop that failed: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("the unit of a service that still runs was removed")
	}

	st.calls, st.fail = nil, ""
	out.Reset()
	if err := st.sv.remove(ctx, &out); err != nil || !strings.Contains(out.String(), "no longer runs in the background") {
		t.Fatalf("remove: %v %q", err, out.String())
	}
	if _, err := os.Stat(file); err == nil || !slices.Equal(st.calls, []string{"systemctl --user disable --now hop.service", "systemctl --user daemon-reload"}) {
		t.Fatalf("after remove: the unit is there (%v), ran %q", err == nil, st.calls)
	}
	out.Reset()
	if err := st.sv.remove(ctx, &out); err != nil || out.String() != "hop has no service on this device.\n" {
		t.Fatalf("remove again: %v %q", err, out.String())
	}

	// No systemd for the account: nothing is left behind, and the owner is told what to do.
	st.fail = "systemctl --user enable"
	if err := st.sv.install(ctx, st.s, io.Discard); err == nil || !strings.Contains(err.Error(), "start hop yourself: hop run") {
		t.Fatalf("no systemd: %v", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("a unit that systemd refused was left")
	}
}

func TestServiceOnAMac(t *testing.T) {
	st := newServiceTest(t, "darwin")
	ctx := context.Background()
	file := filepath.Join(st.sv.home, "Library", "LaunchAgents", "me.ashpect.hop.run.plist")
	var out bytes.Buffer
	if err := st.sv.install(ctx, st.s, &out); err != nil {
		t.Fatal(err)
	}
	if want := []string{"launchctl bootout gui/501/me.ashpect.hop.run", "launchctl bootstrap gui/501 " + file}; !slices.Equal(st.calls, want) {
		t.Fatalf("install ran %q", st.calls)
	}
	text, _ := os.ReadFile(file)
	home, _ := filepath.Abs(st.s.Home)
	for _, want := range []string{"<string>/opt/hop tools/hop</string>", "<string>run</string>", "<key>HOP_CLIENT_HOME</key>",
		"<string>" + filepath.Join(home, "run.log") + "</string>", "<key>SuccessfulExit</key>"} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("no %q in the LaunchAgent:\n%s", want, text)
		}
	}
	if runtime.GOOS == "darwin" { // macOS's own check of the file
		if lint, err := exec.Command("/usr/bin/plutil", "-lint", file).CombinedOutput(); err != nil {
			t.Fatalf("plutil: %s", lint)
		}
	}
	st.calls = nil
	if err := st.sv.remove(ctx, io.Discard); err != nil || !slices.Equal(st.calls, []string{"launchctl bootout gui/501/me.ashpect.hop.run"}) {
		t.Fatalf("remove: %v, ran %q", err, st.calls)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("the LaunchAgent is still there")
	}

	// macOS that does not take it: tried again, then nothing is left behind.
	st.calls, st.fail = nil, "launchctl bootstrap"
	if err := st.sv.install(ctx, st.s, io.Discard); err == nil || !strings.Contains(err.Error(), "macOS did not take the service") || len(st.calls) != 5 {
		t.Fatalf("a refused LaunchAgent: %v, ran %q", err, st.calls)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("a LaunchAgent that macOS refused was left")
	}
	st.fail = ""

	// Where the Hop app is, the app starts hop: no second one beside it.
	os.MkdirAll(st.sv.hopApps[0], 0o755)
	st.calls = nil
	if err := st.sv.install(ctx, st.s, io.Discard); err == nil || !strings.Contains(err.Error(), "The Hop app is on this Mac") || len(st.calls) != 0 {
		t.Fatalf("with the Hop app: %v, ran %q", err, st.calls)
	}
}

func TestServiceRefuses(t *testing.T) {
	st := newServiceTest(t, "linux")
	ctx := context.Background()
	if err := st.sv.install(ctx, Settings{Home: t.TempDir()}, io.Discard); err != ErrNotSetUp {
		t.Fatalf("before hop init: %v", err)
	}
	st.sv.goos = "freebsd"
	if err := st.sv.install(ctx, st.s, io.Discard); err == nil || !strings.Contains(err.Error(), "no service for this system") {
		t.Fatalf("another system: %v", err)
	}
	if len(st.calls) != 0 {
		t.Fatalf("ran %q", st.calls)
	}
	// What a unit file reads as its own is written so that it is only text.
	unit := systemdText(`/home/m "y"/100%/h$p`, [][2]string{{"PATH", `/a b:\c`}})
	for _, want := range []string{`ExecStart="/home/m \"y\"/100%%/h$p" run --no-browser`, `Environment="PATH=/a b:\\c"`} {
		if !strings.Contains(unit, want) {
			t.Fatalf("no %q in\n%s", want, unit)
		}
	}
	if agent := launchdText("/a<b>&c", nil, "/log"); !strings.Contains(agent, "<string>/a&lt;b&gt;&amp;c</string>") {
		t.Fatalf("the LaunchAgent's text:\n%s", agent)
	}
}
