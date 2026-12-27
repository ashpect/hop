package client

// The newest release of Hop for Mac, for the app's Update Hop button
// (docs/client.md, "Updates"). Only hop app asks; hop run never does.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// releasesURL answers with a redirect to the newest release's page,
// .../releases/tag/v1.0.<n>. The redirect is read, never followed.
const releasesURL = "https://github.com/ashpect/hop/releases/latest"

var (
	releaseFirst = 5 * time.Second // after hop app starts: a child the shell starts again and again asks nothing
	releaseEvery = 6 * time.Hour
	releaseAgain = 5 * time.Minute // while the window is in view
	// A release's tag: v and three numbers. The version is the three numbers.
	releaseTag    = regexp.MustCompile(`^v([0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9})$`)
	releaseClient = &http.Client{Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

// releaseAddress is where hop app asks: GitHub when HOP_UPDATE_URL is not
// set; HOP_UPDATE_URL when it is an address on this computer (http or https
// on 127.0.0.1, [::1] or localhost, with a port), for tests; "" for any
// other value, and then hop app asks nobody.
func releaseAddress(v string) string {
	if v == "" {
		return releasesURL
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Port() == "" {
		return ""
	}
	switch u.Hostname() {
	case "127.0.0.1", "::1", "localhost":
		return v
	}
	return ""
}

// latestRelease asks address once and gives the version its redirect names,
// such as "1.0.210", or "" for anything else. It sends nothing about the
// owner or this Mac: no account, no device, no cookie, and the User-Agent "hop".
func latestRelease(ctx context.Context, address string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "hop")
	resp, err := releaseClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return ""
	}
	loc, err := resp.Location() // a Location without a host is read against address
	if err != nil || !strings.HasSuffix(path.Dir(loc.Path), "/releases/tag") {
		return ""
	}
	m := releaseTag.FindStringSubmatch(path.Base(loc.Path))
	if m == nil {
		return ""
	}
	return m[1]
}

// watchReleases keeps the newest release in d.latest: releaseFirst after the
// start, then every releaseEvery, and sooner while the app is in view: when it
// reads the status and the last look is releaseAgain old. Until ctx ends. A
// failure says nothing, keeps what it had, and is tried again at the next turn.
func (d *Door) watchReleases(ctx context.Context, address string) {
	turn := time.After(releaseFirst)
	var rested <-chan time.Time
	var inView <-chan struct{} // nil, so never ready, until the last look is releaseAgain old
	for {
		select {
		case <-ctx.Done():
			return
		case <-rested:
			inView = d.inView
			continue
		case <-turn:
		case <-inView:
		}
		turn, rested, inView = time.After(releaseEvery), time.After(releaseAgain), nil
		if v := latestRelease(ctx, address); v != "" {
			d.mu.Lock()
			changed := v != d.latest
			d.latest = v
			d.mu.Unlock()
			if changed {
				slog.Info("the newest Hop", "version", v)
			}
		}
	}
}

// latestNow is the newest release hop app has seen, or "".
func (d *Door) latestNow() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.latest
}
