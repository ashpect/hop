package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// SignIn is hop init (docs/internals.md, part 4.1): the owner approves this
// device in the browser, the client registers it, keeps its credential in
// config.json and makes the hop folder. Nothing is typed: the code is in the
// address that opens. open is nil with --no-browser.
func SignIn(ctx context.Context, s Settings, server, name string, open func(string) error, out io.Writer) (Config, error) {
	server, ok := serverAddress(server)
	if !ok {
		return Config{}, errors.New("--server must be the hop server's address, such as http://127.0.0.1:3931")
	}
	// A hop that runs here holds the credential a new sign in would end.
	unlock, err := lockHome(s.Home)
	if err != nil {
		return Config{}, err
	}
	if unlock == nil {
		return Config{}, ErrRunning
	}
	defer unlock()
	kept, _ := LoadConfig(s.Home) // signing in again keeps the folder of last time
	if s.Folder, err = s.folder(kept.Folder); err != nil {
		return Config{}, err
	}
	if s.Folder != kept.Folder && !s.UseFolder {
		if err := emptyFolder(s.Folder); err != nil {
			return Config{}, err
		}
	}
	if name == "" {
		name = computerName()
	}
	if c := caution(server); c != "" {
		fmt.Fprintln(out, c)
	}
	start, err := startSignIn(ctx, server)
	if err != nil {
		return Config{}, fmt.Errorf("Could not start signing in at %s: %w", server, err)
	}
	fmt.Fprintf(out, "To sign in, open %s\nand approve the code %s.\n", start.VerifyURL, start.UserCode)
	if open != nil {
		if err := open(start.VerifyURL); err != nil {
			fmt.Fprintln(out, "The browser did not open. Open the address above yourself.")
		}
	}
	username, jwt, err := waitSignIn(ctx, server, start)
	if err != nil {
		return Config{}, err
	}
	last, _ := kept.of(server, username) // signed out here before: the same account gets its device back
	cfg, err := addDevice(ctx, server, username, jwt, name, last.DeviceID)
	if err != nil {
		return Config{}, fmt.Errorf("Could not add this device: %w", err)
	}
	cfg.Folder, cfg.Others = s.Folder, kept.without(cfg.Server, cfg.Username)
	if s.Folder == kept.Folder && kept.Server == cfg.Server && strings.EqualFold(kept.Username, cfg.Username) { // the same account's only
		cfg.Links = kept.Links
	}
	if err := SaveConfig(s.Home, cfg); err != nil {
		return Config{}, err
	}
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		return Config{}, err
	}
	fmt.Fprintf(out, "This device is %s. Put a file or a folder in %s to share it: your connections can request it, and nothing is given until you allow it.\n",
		cfg.Ident, s.Folder)
	return cfg, nil
}

// serverAddress checks a hop server's address: http or https, with a host,
// and no name or password, which would be kept, logged and shown. It gives
// the address without a slash at the end.
func serverAddress(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	return strings.TrimRight(raw, "/"), true
}

// caution is said, and the sign in goes on, for a plain http address that is
// not on this computer or a home network: what goes to it can be read on the way.
func caution(server string) string {
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "http" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); host == "localhost" || strings.HasSuffix(host, ".local") || (ip != nil && (ip.IsLoopback() || ip.IsPrivate())) {
		return ""
	}
	return "This address is not encrypted. Use it only on a network you trust."
}

// ErrRunning: hop init signs in only while no hop runs with this client home.
var ErrRunning = errors.New("hop is running here, signed in. Stop it first: hop signout, or Ctrl-C where hop run runs, or quit the Hop app. Then run hop init again.")

// deviceStart is the server's answer to POST /api/v1/device/start.
type deviceStart struct {
	UserCode     string `json:"user_code"`
	DeviceSecret string `json:"device_secret"`
	VerifyURL    string `json:"verify_url"`
	ExpiresIn    int    `json:"expires_in"`
	Interval     int    `json:"interval"`
}

// The ways a sign in ends with no device, in hop init's words.
var (
	errDenied  = errors.New("The sign in was denied in the browser.")
	errExpired = errors.New("The code has expired. Run hop init again.")
	errLate    = errors.New("Nobody approved the sign in in time. Run hop init again.")
)

// startSignIn starts a device sign in at the server (contract 4.1, step 1).
func startSignIn(ctx context.Context, server string) (deviceStart, error) {
	host, _ := os.Hostname()
	var start deviceStart
	if _, err := (&API{Base: server}).Call(ctx, "POST", "/api/v1/device/start", map[string]string{"hostname": host}, &start); err != nil {
		return start, err
	}
	// it is opened on this Mac: an address only, never a file or an app
	if _, ok := serverAddress(start.VerifyURL); !ok || start.UserCode == "" {
		return start, errors.New("its answer holds no sign in address")
	}
	return start, nil
}

// waitSignIn polls until the owner answers in the browser (step 3), and gives
// what an approval gives: the owner's username and a token for one addDevice.
func waitSignIn(ctx context.Context, server string, start deviceStart) (username, jwt string, err error) {
	api := &API{Base: server}
	var sess struct {
		Username string `json:"username"`
		Token    string `json:"token"`
	}
	interval := time.Duration(max(start.Interval, 1)) * time.Second
	deadline := time.Now().Add(time.Duration(max(start.ExpiresIn, 60)) * time.Second)
	for {
		status, err := api.Call(ctx, "POST", "/api/v1/device/poll",
			map[string]string{"user_code": start.UserCode, "device_secret": start.DeviceSecret}, &sess)
		var he *HTTPError
		switch {
		case err == nil && status == http.StatusOK && sess.Token != "":
			return sess.Username, sess.Token, nil
		case errors.As(err, &he) && he.Status == http.StatusForbidden:
			return "", "", errDenied
		case errors.As(err, &he) && (he.Status == http.StatusGone || he.Status == http.StatusNotFound):
			return "", "", errExpired
		case time.Now().After(deadline):
			return "", "", errLate
		}
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-time.After(interval):
		}
	}
}

// addDevice adds this device at the server (step 4) with the token of its sign
// in, or with a web session, and gives the config that keeps its credential. A
// deviceID of this account's signs that device in again, as it is.
func addDevice(ctx context.Context, server, username, jwt, name, deviceID string) (Config, error) {
	var reg wire.RegisterDeviceResponse
	if _, err := (&API{Base: server, Token: jwt}).Call(ctx, "POST", "/api/v1/devices", wire.RegisterDeviceRequest{Name: name, DeviceID: deviceID}, &reg); err != nil {
		return Config{}, err
	}
	if reg.Token == "" {
		return Config{}, errors.New("its answer holds no device credential")
	}
	return Config{Server: server, DeviceID: reg.Device.ID, Ident: reg.Device.Ident, Name: reg.Device.Name,
		Token: reg.Token, Username: username}, nil
}

// emptyFolder refuses a hop folder that already holds things: everything at
// its top would become a resource, its name and size known to the server.
func emptyFolder(folder string) error {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	items := slices.DeleteFunc(entries, func(e os.DirEntry) bool { return !shareable(e) })
	if len(items) == 0 {
		return nil
	}
	return fmt.Errorf("%s already holds %d things, such as %s. Everything in the hop folder becomes a resource.\n"+
		"Choose another place with --folder, or take this one as it is with --use-folder.", folder, len(items), items[0].Name())
}

// computerName is the name the owner gave this Mac, such as "Maya's MacBook".
func computerName() string {
	name := ""
	if out, err := exec.Command("/usr/sbin/scutil", "--get", "ComputerName").Output(); err == nil {
		name = strings.TrimSpace(string(out))
	}
	if name == "" {
		name, _ = os.Hostname()
		name = strings.TrimSuffix(name, ".local")
	}
	for utf8.RuneCountInString(name) > 60 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if strings.TrimSpace(name) == "" {
		return "Mac"
	}
	return name
}
