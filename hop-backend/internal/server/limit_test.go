package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The real server reads at most maxRequestBytes of a body, so a login with a
// longer one never becomes JSON. Without the cap it is read whole and answers
// 404, no such user. Gated on TEST_DSN like the gate tests.
func TestServerCutsABodyOverTheCap(t *testing.T) {
	e := newGateEnv(t, false)
	body := `{"username":"` + strings.Repeat("a", maxRequestBytes) + `","password":"x"}`
	resp, err := http.Post(e.url+"/api/v1/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a body over the cap: got status %d, want 400", resp.StatusCode)
	}
}

// On /mcp a body over the cap is the answer of the newer path, a parse error,
// also on the go-sdk path, which would answer 500.
func TestMCPAnswersABodyOverTheCapWithAParseError(t *testing.T) {
	w := newWorld(t, nil)
	for _, version := range []string{"", "2025-06-18"} {
		post := func(body string) reply {
			headers := []string{"Authorization", "Bearer " + w.p["dev"].key}
			if version != "" {
				headers = append(headers, "MCP-Protocol-Version", version)
			}
			return w.e.post("/mcp", json.RawMessage(body), headers...)
		}
		r := post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"hop_offers","arguments":{"person":"` + strings.Repeat("m", maxRequestBytes) + `"}}}`)
		check(t, "a body over the cap, version "+version, rpcErr(r.status, r.body), []any{400, -32700, "Parse error"})
		if r := post(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); r.status != http.StatusOK { // a body lost on the way is a 400
			t.Errorf("version %q, a small body: %d %q", version, r.status, r.text)
		}
	}
}
