package oauth

import (
	"net/url"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// security-2: a host is compared as plain ASCII. Go lowercases the Turkish
// dotted I (U+0130) to "i", so "mİstral.ai" once passed as "mistral.ai", while
// a browser sends the code to another domain. A host with any other letter is
// refused, written out or percent-encoded. ASCII case still does not matter.
func TestARedirectHostMustBePlainASCII(t *testing.T) {
	s := &Service{redirectHosts: []string{"mistral.ai", "claude.ai"}}
	for uri, want := range map[string]bool{
		"https://mistral.ai/cb":          true,
		"https://MISTRAL.AI/cb":          true,
		"https://mİstral.ai/cb":          false,
		"https://m%C4%B0stral.ai/cb":     false,
		"https://claude.aİ/cb":           false,
		"http://localhost:6274/callback": true,
	} {
		if got := s.allowedRedirect(uri); got != want {
			t.Errorf("allowedRedirect(%q) = %v, want %v", uri, got, want)
		}
	}
}

// A registered http redirect to this computer matches with any port, the way
// an app that listens on the port it gets needs it (RFC 8252, 7.3).
// Everything else about it, and every other redirect, matches exactly.
func TestARedirectToThisComputerMatchesWithAnyPort(t *testing.T) {
	for _, c := range []struct {
		registered, asked string
		want              bool
	}{
		{"http://127.0.0.1/cb", "http://127.0.0.1:50123/cb", true},
		{"http://127.0.0.1:33418/cb?a=1", "http://127.0.0.1:50123/cb?a=1", true},
		{"http://localhost:33418/cb", "http://localhost/cb", true},
		{"http://[::1]:33418", "http://[::1]:50123", true},
		{"http://127.0.0.1:33418/cb", "http://127.0.0.1:50123/cb/", false},
		{"http://127.0.0.1:33418/cb", "http://127.0.0.1:50123/cb?a=1", false},
		{"http://127.0.0.1:33418/cb", "http://localhost:33418/cb", false},
		{"http://127.0.0.1:33418/cb", "https://127.0.0.1:33418/cb", false},
		{"http://127.0.0.1:33418/cb", "http://127.0.0.1:80@evil.example/cb", false},
		{"http://127.0.0.1:33418/cb", "http://127.0.0.1.evil.example:33418/cb", false},
		{"http://127.0.0.1:33418/cb", "http://127.0.0.1:33418\n/cb", false},
		{"https://localhost:33418/cb", "https://localhost:50123/cb", false},
		{"https://claude.ai/cb", "https://claude.ai:8443/cb", false},
		{"https://claude.ai/cb", "https://claude.ai/cb", true},
	} {
		client := &repository.OAuthClient{RedirectURIs: []string{"https://chatgpt.com/cb", c.registered}}
		if got := ValidRedirect(client, c.asked); got != c.want {
			t.Errorf("registered %s, asked %q: %v, want %v", c.registered, c.asked, got, c.want)
		}
	}
}

// Anyone can register an app with any name: hop shows it with nothing hidden
// in it, on one line, at most 60 characters.
func TestAgentName(t *testing.T) {
	for registered, want := range map[string]string{
		"Claude":                          "Claude",
		"  Claude \t Code\r\n":            "Claude Code",
		"Claude Code (hop)":               "Claude Code", // as the real one registers
		"Cla\x00u\u200bd\u202ee\ufe0f":    "Claude",
		"\u3164\u2800\u00ad\u034f \u2028": "",
		"\U0001D159":                      "", // shows as nothing, and is in no list of such characters
		"\u2764 !":                        "",
		"7":                               "7",
		"":                                "",
		"Клод ❤ 智能体":                      "Клод ❤ 智能体",
		strings.Repeat("é", 61):           strings.Repeat("é", 60),
		strings.Repeat("a", 59) + " b":    strings.Repeat("a", 59),
	} {
		if got := AgentName(registered); got != want {
			t.Errorf("AgentName(%q) = %q, want %q", registered, got, want)
		}
	}
	if v := viewOf(" ", "http://localhost:1/cb"); v != (agentView{Name: "An agent", Local: true}) {
		t.Errorf("no name, on this computer: %+v", v)
	}
}

// What an agent reads names the server it is on everywhere. A server that the
// internet cannot reach leaves out the apps that call from there, and says so.
// One at a plain http address that is not this computer takes no agent at all.
func TestConnectText(t *testing.T) {
	if got := connectText(connectBase); got != connectTxt {
		t.Error("on the live server the text is not the file's own")
	}
	const cannot = "     Claude (web, desktop or phone) and ChatGPT cannot reach this server.\n     Any other app:\n"
	for base, open := range map[string]bool{
		"https://hop.example.org":   true,
		"https://203.0.113.7":       true,
		"http://127.0.0.1:3931":     false,
		"http://localhost:3931":     false,
		"https://localhost:3931":    false,
		"https://192.168.1.10:3931": false,
		"https://[fd00::1]":         false,
		"https://macbook.local":     false,
		"https://macbook":           false,
	} {
		got := connectText(base)
		if strings.Contains(got, "ashpect") || strings.Count(got, base+"/mcp") < 4 || !strings.Contains(got, "to people at "+base+",") {
			t.Errorf("%s: the text names another server:\n%s", base, got)
		}
		hosted := strings.Contains(got, "https://claude.ai/") && strings.Contains(got, "https://chatgpt.com/") &&
			strings.Contains(got, "&connectorUrl="+url.QueryEscape(base+"/mcp")+"\n")
		if hosted != open || strings.Contains(got, cannot) == open || strings.Contains(got, "claude.ai") != open || strings.Contains(got, "chatgpt.com") != open {
			t.Errorf("%s: the apps on the internet are there: %v, want %v\n%s", base, hosted, open, got)
		}
		for _, line := range []string{"Connect to hop\n", "3. If you cannot", "     Any other app:\n       Add " + base + "/mcp", "4. Check it."} {
			if !strings.Contains(got, line) {
				t.Errorf("%s: no %q", base, line)
			}
		}
	}
	for _, base := range []string{"http://192.168.1.10:3931", "http://hop.example.org", "http://macbook.local:3931"} {
		if got := connectText(base); got != plainHTTP {
			t.Errorf("%s: an agent is told to connect:\n%s", base, got)
		}
	}
}
