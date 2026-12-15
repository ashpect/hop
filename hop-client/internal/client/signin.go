package client

import (
	"context"
	"errors"
	"fmt"
	"io"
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

// SignIn is hop init (impl/21-contract.md, part 4.1): the owner approves this
// device in the browser, the client registers it, keeps its credential in
// config.json and makes the hop folder. Nothing is typed: the code is in the
// address that opens. open is nil with --no-browser.
func SignIn(ctx context.Context, s Settings, server, name string, open func(string) error, out io.Writer) (Config, error) {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, errors.New("--server must be the hop server's address, such as http://127.0.0.1:3931")
	}
	server = strings.TrimRight(server, "/")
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
	api := &API{Base: server}
	host, _ := os.Hostname()
	var start struct {
		UserCode     string `json:"user_code"`
		DeviceSecret string `json:"device_secret"`
		VerifyURL    string `json:"verify_url"`
		ExpiresIn    int    `json:"expires_in"`
		Interval     int    `json:"interval"`
	}
	if _, err := api.Call(ctx, "POST", "/api/v1/device/start", map[string]string{"hostname": host}, &start); err != nil {
		return Config{}, fmt.Errorf("Could not start signing in at %s: %w", server, err)
	}
	fmt.Fprintf(out, "To sign in, open %s\nand approve the code %s.\n", start.VerifyURL, start.UserCode)
	if open != nil {
		if err := open(start.VerifyURL); err != nil {
			fmt.Fprintln(out, "The browser did not open. Open the address above yourself.")
		}
	}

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
		case errors.As(err, &he) && he.Status == http.StatusForbidden:
			return Config{}, errors.New("The sign in was denied in the browser.")
		case errors.As(err, &he) && (he.Status == http.StatusGone || he.Status == http.StatusNotFound):
			return Config{}, errors.New("The code has expired. Run hop init again.")
		default:
			if time.Now().After(deadline) {
				return Config{}, errors.New("Nobody approved the sign in in time. Run hop init again.")
			}
			select {
			case <-ctx.Done():
				return Config{}, ctx.Err()
			case <-time.After(interval):
			}
			continue
		}
		break
	}

	var reg wire.RegisterDeviceResponse
	signedIn := &API{Base: server, Token: sess.Token}
	if _, err := signedIn.Call(ctx, "POST", "/api/v1/devices", wire.RegisterDeviceRequest{Name: name}, &reg); err != nil {
		return Config{}, fmt.Errorf("Could not add this device: %w", err)
	}
	cfg := Config{Server: server, DeviceID: reg.Device.ID, Ident: reg.Device.Ident, Name: reg.Device.Name,
		Token: reg.Token, Username: sess.Username, Folder: s.Folder}
	if err := SaveConfig(s.Home, cfg); err != nil {
		return Config{}, err
	}
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		return Config{}, err
	}
	fmt.Fprintf(out, "This device is %s. Put a file or a folder in %s to share it; every action starts off.\n",
		cfg.Ident, s.Folder)
	return cfg, nil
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
