package client

// hop CLI's commands for the hop that runs on this device (07-segregation.md,
// "The wrappers"): status, connect, disconnect, link, unlink and signout.
// Each calls the local API of the hop run of this home, as the app's pages
// do, and prints what it answers. The work is hop run's; none is done here.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNotRunning: no hop run answers for this home. The door of hop app is
// not found from here: the Hop app is its own way in.
var ErrNotRunning = errors.New("hop is not running here. Start it with hop run, or keep it running with hop service install.\n" +
	"Where the Hop app runs hop, do this in the app.")

// localAPI is the local API of the hop that runs, as hop CLI calls it.
type localAPI struct {
	base string // http://127.0.0.1:<port>
	key  string // the door's key, once dial has it
}

// dial finds the door of this home's hop run and takes its key the way hop
// open hands it to the browser: with the secret that only this account reads.
func dial(ctx context.Context, s Settings) (*localAPI, error) {
	_, port, err := net.SplitHostPort(s.Door)
	if err != nil {
		return nil, fmt.Errorf("--door: %w", err)
	}
	l := &localAPI{base: "http://127.0.0.1:" + port}
	// A secret works once. A second try reads the next one, for when another
	// command or hop open took this one first.
	for range 2 {
		secret, err := os.ReadFile(filepath.Join(s.Home, "door-secret"))
		if err != nil {
			break
		}
		var got struct {
			Key string `json:"key"`
		}
		if err := l.call(ctx, "GET", "/open?as=json&k="+url.QueryEscape(strings.TrimSpace(string(secret))), nil, &got); err == nil && got.Key != "" {
			l.key = got.Key
			return l, nil
		}
	}
	return nil, ErrNotRunning // no door there, or a secret that a killed run left
}

// call makes one call. A refusal comes back as the door's own sentence.
func (l *localAPI) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, l.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", l.base) // the door takes a change from its own origin only
	}
	if l.key != "" {
		req.Header.Set(keyHeader, l.key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if text := strings.TrimSpace(string(data)); text != "" && len(text) <= 500 {
			return errors.New(text)
		}
		return fmt.Errorf("hop answered %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// Status is hop status: what the hop that runs here is, and what waits on
// the owner. When none runs it says so, and whether this device is set up.
func Status(ctx context.Context, s Settings, out io.Writer) error {
	l, err := dial(ctx, s)
	if errors.Is(err, ErrNotRunning) {
		cfg, cerr := LoadConfig(s.Home)
		if cerr != nil {
			return cerr
		}
		fmt.Fprintf(out, "This device is %s on %s.\n", cfg.Ident, cfg.Server)
		return err
	}
	if err != nil {
		return err
	}
	var st localStatus
	if err := l.call(ctx, "GET", "/local/v1/status", nil, &st); err != nil {
		return err
	}
	fmt.Fprintln(out, "hop is running.")
	fmt.Fprintf(out, "  Server      %s\n", st.Server)
	fmt.Fprintf(out, "  Account     %s\n", st.Username)
	fmt.Fprintf(out, "  Device      %s (%s)\n", st.Device.Name, st.Device.Ident)
	fmt.Fprintf(out, "  Hop folder  %s\n", st.HopFolder)
	for _, k := range st.Links {
		fmt.Fprintf(out, "  Linked      %s\n", k.Folder)
	}
	for _, a := range st.Agents {
		state := "not connected"
		switch {
		case a.Connected:
			state = "connected"
		case !a.Found:
			state = "not found on this device"
		}
		fmt.Fprintf(out, "  %-11s %s\n", a.Name, state)
	}
	var waits struct {
		Requests    []json.RawMessage `json:"requests"`
		Connections []json.RawMessage `json:"connections"`
		Proposals   []json.RawMessage `json:"proposals"`
	}
	if err := l.call(ctx, "GET", "/api/v1/requests", nil, &waits); err != nil {
		fmt.Fprintf(out, "  Waiting     %s cannot be reached now\n", st.Server)
		return nil
	}
	if n := len(waits.Requests) + len(waits.Connections) + len(waits.Proposals); n > 0 {
		fmt.Fprintf(out, "  Waiting     %d on you. Answer on the website, %s\n", n, st.Server)
	} else {
		fmt.Fprintln(out, "  Waiting     nothing")
	}
	return nil
}

// ConnectAgent is hop connect and hop disconnect: Claude Code on this device.
func ConnectAgent(ctx context.Context, s Settings, connect bool, out io.Writer) error {
	l, err := dial(ctx, s)
	if err != nil {
		return err
	}
	path, said := "/local/v1/agents/connect", "Claude Code is connected to hop. Start a new session in it to use hop."
	if !connect {
		path, said = "/local/v1/agents/disconnect", "Claude Code is disconnected from hop."
	}
	if err := l.call(ctx, "POST", path, map[string]string{"id": "claude-code"}, nil); err != nil {
		return err
	}
	fmt.Fprintln(out, said)
	return nil
}

// LinkFolder is hop link: the folder is shared from where it is.
func LinkFolder(ctx context.Context, s Settings, folder string, out io.Writer) error {
	abs, err := filepath.Abs(folder)
	if err != nil || folder == "" {
		return errors.New("Name the folder to link: hop link <folder>")
	}
	l, err := dial(ctx, s)
	if err != nil {
		return err
	}
	var got struct {
		Name string `json:"name"`
	}
	if err := l.call(ctx, "POST", "/local/v1/links", map[string]string{"folder": abs}, &got); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is linked, where it is. Your connections can request to read it or ask about it, and nothing is given until you allow it.\n", got.Name)
	return nil
}

// UnlinkFolder is hop unlink: the link ends, with its grants. The folder
// itself is not touched.
func UnlinkFolder(ctx context.Context, s Settings, folder string, out io.Writer) error {
	abs, err := filepath.Abs(folder)
	if err != nil || folder == "" {
		return errors.New("Name the folder to unlink: hop unlink <folder>")
	}
	real := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		real = r
	}
	l, err := dial(ctx, s)
	if err != nil {
		return err
	}
	var st localStatus
	if err := l.call(ctx, "GET", "/local/v1/status", nil, &st); err != nil {
		return err
	}
	i := slices.IndexFunc(st.Links, func(k localLink) bool { return k.Folder == real || k.Folder == abs })
	switch {
	case i < 0:
		return errors.New("That folder is not linked.")
	case st.Links[i].ResourceID == "":
		return errors.New("hop has not registered that folder yet. Try again in a moment.")
	}
	if err := l.call(ctx, "POST", "/local/v1/links/remove", map[string]string{"resource_id": st.Links[i].ResourceID}, nil); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is not linked any more. The folder itself is as it was.\n", st.Links[i].Name)
	return nil
}

// SignOut is hop signout: the server signs this device out, and hop run
// ends. The device stays, with what is on it, for the next hop init.
func SignOut(ctx context.Context, s Settings, out io.Writer) error {
	l, err := dial(ctx, s)
	if err != nil {
		return err
	}
	if err := l.call(ctx, "POST", "/local/v1/signout", nil, nil); err != nil {
		return err
	}
	fmt.Fprintln(out, "Signed out on this device, and hop run has ended. Nothing in your hop folder was touched. Sign in again with hop init.")
	return nil
}

// Terminal says whether f is a terminal a person sits at: hop init asks its
// questions only there. The null device, which a script's hop init reads, is
// the one other thing of its kind a command meets.
func Terminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// AskInit asks in the terminal for what hop init was not given: the hop
// server, then the hop folder of a device that has none yet. An empty answer
// takes the one shown.
func AskInit(in io.Reader, out io.Writer, s Settings, server string) (Settings, string, error) {
	lines := bufio.NewReader(in)
	ask := func(what, offered string) (string, error) {
		fmt.Fprintf(out, "%s [%s]: ", what, offered)
		line, err := lines.ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("hop init was not answered.")
		}
		if line = strings.TrimSpace(line); line == "" {
			return offered, nil
		}
		return line, nil
	}
	var err error
	if server == "" {
		if server, err = ask("The hop server", defaultServer); err != nil {
			return s, "", err
		}
	}
	kept, _ := LoadConfig(s.Home)
	if s.Folder == "" && kept.Folder == "" {
		offered, err := s.folder("")
		if err != nil {
			return s, "", err
		}
		fmt.Fprintln(out, "The hop folder holds what you share: everything you put in it can be requested, and nothing is given until you allow it.")
		f, err := ask("The hop folder", offered)
		if err != nil {
			return s, "", err
		}
		if home, herr := os.UserHomeDir(); herr == nil && (f == "~" || strings.HasPrefix(f, "~/")) {
			f = filepath.Join(home, f[1:])
		}
		s.Folder = f
	}
	return s, server, nil
}

// Words is a sentence of hop's as hop CLI says it off a Mac.
//
// ponytail: the sentences of hop run were written for the Mac app. Off a Mac
// "this Mac" is only swapped here, in what the CLI prints; hop run's own log
// and the app's pages still say it.
func Words(text string) string {
	if goos == "darwin" {
		return text
	}
	return strings.NewReplacer("this Mac", "this computer", "This Mac", "This computer", "on the Mac", "on the computer").Replace(text)
}
