package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLatestRelease(t *testing.T) {
	var mu sync.Mutex
	var asked []*http.Request
	code, location := 0, ""
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, r)
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(code)
	}))
	ask := func(c int, loc string) string {
		mu.Lock()
		code, location = c, loc
		mu.Unlock()
		return latestRelease(context.Background(), f.URL+"/ashpect/hop/releases/latest")
	}
	tag := "/ashpect/hop/releases/tag/"
	for _, c := range []struct {
		code int
		loc  string
		want string
	}{
		{302, tag + "v1.0.210", "1.0.210"},
		// .invalid never resolves: a change that followed the redirect fails here, never reaching a real host
		{302, "https://example.invalid/ashpect/hop/releases/tag/v1.0.7", "1.0.7"},
		{301, tag + "v2.13.0", "2.13.0"},
		{307, tag + "v2.13.0", "2.13.0"},
		{302, tag + "1.0.210", ""},
		{302, tag + "v1.0", ""},
		{302, tag + "v1.0.210-beta", ""},
		{302, tag + "v1.0.210.1", ""},
		{302, tag + "v1.0.1234567890", ""},
		{302, tag + "v1.0.210/x", ""},
		{302, "/ashpect/hop/releases/v1.0.210", ""},
		{302, "", ""},
		{200, tag + "v1.0.210", ""},
		{404, tag + "v1.0.210", ""},
	} {
		if got := ask(c.code, c.loc); got != c.want {
			t.Errorf("%d %q gave %q, want %q", c.code, c.loc, got, c.want)
		}
	}
	f.Close()
	if got := ask(302, tag+"v1.0.210"); got != "" {
		t.Errorf("a closed server gave %q", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 14 {
		t.Fatalf("asked %d times", len(asked))
	}
	for _, r := range asked {
		if r.Method != "GET" || r.URL.Path != "/ashpect/hop/releases/latest" || r.URL.RawQuery != "" ||
			r.Header.Get("User-Agent") != "hop" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("asked %s %s %v", r.Method, r.URL, r.Header)
		}
		if strings.Contains(r.URL.Path, "/tag/") {
			t.Errorf("followed the redirect to %s", r.URL)
		}
	}
}

// Once after releaseFirst, then once each releaseEvery, never more often.
func TestWatchReleasesWaitsEachTurn(t *testing.T) {
	var asked atomic.Int32
	gh := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer gh.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { (&Door{}).watchReleases(ctx, gh.URL); close(done) }()
	time.Sleep(releaseFirst + 4*releaseEvery + releaseEvery/2)
	cancel()
	<-done
	if n := asked.Load(); n < 1 || n > 5 {
		t.Fatalf("asked %d times in four turns and a half", n)
	}
}

// The app in view brings the next look forward, but not before releaseAgain.
func TestWatchReleasesLooksWhileTheAppIsInView(t *testing.T) {
	every, again := releaseEvery, releaseAgain
	releaseEvery, releaseAgain = time.Hour, 100*time.Millisecond
	defer func() { releaseEvery, releaseAgain = every, again }()
	var asked atomic.Int32
	gh := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer gh.Close()
	d := &Door{inView: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.watchReleases(ctx, gh.URL); close(done) }()
	defer func() { cancel(); <-done }()

	time.Sleep(releaseFirst + 3*releaseAgain)
	if n := asked.Load(); n != 1 {
		t.Fatalf("asked %d times with nobody looking", n)
	}
	start := time.Now()
	for time.Since(start) < 4*releaseAgain+releaseAgain/2 { // the status is read all the time
		select {
		case d.inView <- struct{}{}:
		default:
		}
		time.Sleep(time.Millisecond)
	}
	if n := asked.Load(); n < 3 || n > 6 {
		t.Fatalf("asked %d times in four turns and a half of the app in view", n)
	}
}

func TestReleaseAddress(t *testing.T) {
	for v, want := range map[string]string{
		"":                                      releasesURL,
		"http://127.0.0.1:4100/releases/latest": "http://127.0.0.1:4100/releases/latest",
		"http://[::1]:4100/releases/latest":     "http://[::1]:4100/releases/latest",
		"http://localhost:4100/releases/latest": "http://localhost:4100/releases/latest",
		"https://127.0.0.1:4100/x":              "https://127.0.0.1:4100/x",
		"https://example.com/releases/latest":   "",
		"http://127.0.0.1/releases/latest":      "",
		"http://maya@127.0.0.1:4100/":           "",
		"ftp://127.0.0.1:4100/":                 "",
		"http://10.0.0.2:4100/":                 "",
		"127.0.0.1:4100":                        "",
	} {
		if got := releaseAddress(v); got != want {
			t.Errorf("releaseAddress(%q) = %q, want %q", v, got, want)
		}
	}
	if got := FromEnv(func(string) string { return "" }).Update; got != releasesURL {
		t.Errorf("FromEnv with nothing set: Update %q", got)
	}
	env := func(k string) string {
		if k == "HOP_UPDATE_URL" {
			return "https://example.com/x"
		}
		return ""
	}
	if got := FromEnv(env).Update; got != "" {
		t.Errorf("FromEnv with HOP_UPDATE_URL off this computer: Update %q", got)
	}
}
