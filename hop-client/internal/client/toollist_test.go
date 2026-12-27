package client

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// standServer is a url server with two pages of tools, answering as plain JSON or as a stream.
// Each session it opens has to be ended by the end of the test.
func standServer(t *testing.T, stream bool) *httptest.Server {
	var open atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.Header.Get("Mcp-Session-Id") == "s1" && r.Header.Get("MCP-Protocol-Version") == "2025-06-18" {
			open.Add(-1)
			return
		}
		var m struct {
			ID     int
			Method string
			Params struct{ Cursor string }
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &m)
		if m.Method == "initialize" {
			open.Add(1)
		} else if r.Header.Get("Mcp-Session-Id") != "s1" || r.Header.Get("MCP-Protocol-Version") != "2025-06-18" {
			w.WriteHeader(400)
			return
		}
		if m.ID == 0 {
			w.WriteHeader(202)
			return
		}
		w.Header().Set("Mcp-Session-Id", "s1")
		res := `{"protocolVersion":"2025-06-18","capabilities":{}}`
		if m.Method == "tools/list" && m.Params.Cursor == "" {
			res = `{"tools":[{"name":"a","inputSchema":{"type":"object"}}],"nextCursor":"2"}`
		} else if m.Method == "tools/list" {
			res = `{"tools":[{"name":"paper_status","inputSchema":{"required":["tray","unit","site"]},"annotations":{"readOnlyHint":false}}]}`
		}
		line := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, m.ID, res)
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			line = "event: message\ndata: " + line + "\n\n"
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		io.WriteString(w, line)
	}))
	t.Cleanup(func() {
		s.Close()
		if n := open.Load(); n != 0 {
			t.Errorf("%d sessions were left open", n)
		}
	})
	return s
}

func TestListTools(t *testing.T) {
	for _, stream := range []bool{false, true} {
		tools, err := listTools(t.Context(), standServer(t, stream).URL)
		if err != nil || len(tools) != 2 {
			t.Fatal(stream, err, tools)
		}
		a := draftOf(t, printerDraft).Actions[0]
		if got := listed(tools, a); got != "paper_status needs site, which the arguments of count pages left leave out." {
			t.Error(got)
		}
		a.Arguments = json.RawMessage(strings.Replace(string(a.Arguments), `"unit"`, `"site": "x", "unit"`, 1))
		if got := listed(tools, a); got != "its server says that paper_status changes something. Set changes of count pages left to true." {
			t.Error(got)
		}
		a.Changes = true
		if got := listed(tools, a); got != "" {
			t.Error(got)
		}
	}
	for hints, changes := range map[string]bool{`{"readOnlyHint": true, "destructiveHint": true}`: false, `{"destructiveHint": true}`: true, `{"destructiveHint": false}`: false, `{}`: false} {
		var tool ownTool
		json.Unmarshal([]byte(`{"name": "paper_status", "annotations": `+hints+`}`), &tool)
		if got := listed([]ownTool{tool}, draftOf(t, printerDraft).Actions[0]); (got != "") != changes {
			t.Errorf("%s: %q", hints, got)
		}
	}
	if _, err := listTools(t.Context(), "http://127.0.0.1:1/mcp"); err == nil {
		t.Error("a list from nowhere")
	}
}
