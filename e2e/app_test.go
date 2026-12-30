package e2e

// The app in real mode (docs/internals.md, 3.12 and 6.2): every room's page
// and every read the room makes, checked against the shapes of the app's
// types (hop-frontend/src/api/types.ts). A key the type needs that is
// missing, a value of the wrong kind, or a key the type does not have fails.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// A shape is a JSON object's keys and kinds. A kind is "string", "number",
// "bool", "object" (any object), one of those or another shape with
// "|null", a shape, or list{of}. A key ending in "?" may be left out.
type shape map[string]any

type list struct{ of any }

type nullable struct{ of any }

var (
	sSentence = shape{"text": "string", "parts": list{shape{"t": "string", "m?": "string"}}}
	sPerson   = shape{"username": "string", "name": "string"}
	sIDName   = shape{"id": "string", "name": "string"}
	sMe       = shape{"id": "string", "username": "string", "name": "string", "email": "string", "timezone": "string", "max_open?": "number"}
	sConnRow  = shape{"username": "string", "name": "string", "state": "string", "created_at": "string",
		"accepted_at": "string|null", "last_asked_at": "string|null"}
	// The agents' requests: custom resources Claude Code set up (types.ts,
	// ProposalCard, Proposal, ProposalAction and Setup).
	sProposalCard = shape{"id": "string", "agent": "string", "kind": "string", "key": "string", "name": "string", "server_words": "string", "device": sIDName,
		"sentence": sSentence, "created_at": "string"}
	sProposalServer = shape{"kind": "string", "name?": "string", "url?": "string"}
	sProposalAction = shape{"name": "string", "prompt": "string", "does?": "string", "effect?": "string", "changes": "bool", "tool": "string", "arguments": "object",
		"needs": "object", "limits?": "object", "gives": "object", "param_words": list{shape{"name": "string", "words": "string"}},
		"needs_words": "string", "gives_words": "string", "tool_words": "string", "changes_words": "string",
		"changed?": list{"string"}, "anew?": "bool"}
	sProposal = shape{"id": "string", "agent": "string", "kind": "string", "key": "string", "name": "string", "device": sIDName,
		"sentence": sSentence, "created_at": "string", "state": "string", "decided_at": "string|null",
		"resource": nullable{sIDName}, "server": sProposalServer, "server_words": "string",
		"actions": list{sProposalAction}, "notes": list{"string"}, "tried_words": "string"}
	sSetup = shape{"proposal_id": "string", "agent": "string", "server": sProposalServer, "server_words": "string",
		"actions": list{sProposalAction}, "approved_at": "string", "waiting": "string|null"}
	sWaiting = shape{"requests": list{shape{"id": "string", "person": sPerson, "resource": sIDName, "device": sIDName,
		"action": "string", "act_phrase": "string", "inputs": "object", "period": "string", "period_seconds": "number|null",
		"time_words": "string", "allow_words": "string", "sentence": sSentence, "created_at": "string"}},
		"connections": list{shape{"username": "string", "name": "string", "created_at": "string"}},
		"proposals?":  list{sProposalCard}}
	sActivityItem = shape{"id": "string", "side": "string", "person": sPerson, "agent": "string",
		"resource": shape{"id": "string|null", "name": "string"}, "action": "string", "act_phrase": "string",
		"inputs": "object", "period": "string", "period_seconds": "number|null", "time_words": "string",
		"state": "string", "reason": "string|null", "basis": "string|null",
		"rule":   nullable{shape{"id": "number", "name": "string", "sentence": sSentence, "created_at": "string"}},
		"grant":  nullable{shape{"id": "number", "period": "string", "made_by": "string", "ends_at": "string|null", "live": "bool"}},
		"device": nullable{sIDName}, "question_no": "null" /* for an app of before 2026-12-30 */, "result": "object|null",
		"told": "string|null", "may_have_run": "bool", "detail?": "string", "line": sSentence, "created_at": "string", "decided_at": "string|null", "done_at": "string|null"}
	sActivity = shape{"items": list{sActivityItem}}
	sGrants   = shape{"grants": list{shape{"id": "number", "person": sPerson, "resource": shape{"id": "string|null", "name": "string"},
		"action": "string", "act_phrase": "string", "period": "string", "created_at": "string", "ends_at": "string|null",
		"made_by?": "string", "rule?": nullable{shape{"id": "number", "name": "string"}}, "line?": sSentence}}}
	sResource = shape{"id": "string", "name": "string", "kind": "string", "about": "string", "device": sIDName,
		"actions": list{shape{"name": "string", "needs": "object", "gives": "object", "on": "bool", "held": "number",
			"needs_words": "string", "gives_words": "string"}},
		"shared": "number", "last_accessed_at": "string|null", "created_at": "string", "setup?": nullable{sSetup}}
	sResources = shape{"resources": list{sResource}}
	sDevices   = shape{"devices": list{shape{"id": "string", "ident": "string", "name": "string", "online": "bool",
		"last_seen": "string|null", "answer_requests": "bool", "agents": list{shape{"name": "string", "state": "string"}},
		"resources": "number", "resources_on": "number", "last_request_at": "string|null", "created_at": "string"}},
		"joined?": list{shape{"id": "string", "name": "string", "created_at": "string", "removed": "bool"}}}
	// Web agents, and the page /allow (WebAgentsResponse, OAuthRequest, OAuthAnswer).
	sWebAgents = shape{"agents": list{shape{"id": "string", "name": "string", "host": "string", "local": "bool",
		"created_at": "string", "last_asked_at": "string|null"}}}
	sOAuthRequest = shape{"name": "string", "host": "string", "local": "bool"}
	sOAuthAnswer  = shape{"redirect": "string"}
	sRule         = shape{"id": "number", "name": "string", "person": sPerson,
		"resource": shape{"id": "string", "name": "string", "gone": "bool"}, "action": "string|null", "access": "string",
		"starts_at": "string", "ends_at": "string|null", "status": "string", "ended": "bool", "sentence": sSentence,
		"typed": "string", "answered": "number", "refused": "number", "grants_made": "number",
		"created_at": "string", "revoked_at": "string|null"}
	sRules        = shape{"rules": list{sRule}}
	sConversation = shape{"conversation": nullable{shape{"id": "string", "state": "string", "messages": list{shape{
		"id": "number", "role": "string", "kind": "string", "text?": "string",
		"card?": shape{"id": "string", "kind": "string", "sentences": list{sSentence}, "notes": list{"string"}, "showing": "bool"}}}}}}
	sConnections = shape{"connections": list{sConnRow}}
	sLocalStatus = shape{"server": "string", "username": "string", "device": shape{"id": "string", "ident": "string", "name": "string"},
		"hop_folder": "string", "agents": list{shape{"id": "string", "name": "string", "found": "bool", "connected": "bool"}},
		"links?": list{shape{"folder": "string", "name": "string", "resource_id": "string"}},
		"app?":   "bool", "welcome?": "bool", "latest?": "string"}
	sServerChange = shape{"state": "string", "server?": "string", "verify_url?": "string", "message?": "string",
		"old_server?": "string", "device_id?": "string", "user_code?": "string"}
	sSetupStatus = shape{"app": "bool", "setup": "bool", "step?": "string", "server": "string", "username": "string",
		"hop_folder?": "string", "found?": "bool", "items?": "number", "message": "string", "browser?": sServerChange, "latest?": "string"}
	// Google sign in: GoogleOn, and GoogleSwapResponse's three answers.
	sGoogleOn       = shape{"on": "bool"}
	sSession        = shape{"id": "string", "username": "string", "name": "string", "email": "string", "token": "string"}
	sGoogleUsername = shape{"step": "string", "email": "string", "suggestion": "string"}
	sGooglePassword = shape{"step": "string", "email": "string", "username": "string"}
)

// fits gives every way v does not fit want, at the path where.
func fits(v any, want any, where string) []string {
	if n, ok := want.(nullable); ok {
		if v == nil {
			return nil
		}
		return fits(v, n.of, where)
	}
	switch w := want.(type) {
	case string:
		kinds := strings.Split(w, "|")
		got := "object"
		switch v.(type) {
		case nil:
			got = "null"
		case string:
			got = "string"
		case float64:
			got = "number"
		case bool:
			got = "bool"
		case []any:
			got = "list"
		}
		for _, k := range kinds {
			if k == got {
				return nil
			}
		}
		return []string{fmt.Sprintf("%s: a %s, want %s", where, got, w)}
	case list:
		xs, ok := v.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: not a list", where)}
		}
		var out []string
		for i, x := range xs {
			out = append(out, fits(x, w.of, fmt.Sprintf("%s[%d]", where, i))...)
		}
		return out
	case shape:
		m, ok := v.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: not an object", where)}
		}
		var out []string
		for k, kind := range w {
			name, optional := strings.CutSuffix(k, "?")
			x, ok := m[name]
			if !ok {
				if !optional {
					out = append(out, fmt.Sprintf("%s.%s: missing", where, name))
				}
				continue
			}
			out = append(out, fits(x, kind, where+"."+name)...)
		}
		for k := range m {
			if _, a := w[k]; !a {
				if _, b := w[k+"?"]; !b {
					out = append(out, fmt.Sprintf("%s.%s: not in the app's type", where, k))
				}
			}
		}
		return out
	}
	return []string{fmt.Sprintf("%s: unknown shape %T", where, want)}
}

func TestShapesFit(t *testing.T) {
	if os.Getenv("E2E") != "1" {
		t.Skip("the end to end run needs E2E=1 (see README.md)")
	}
	// The checker itself, so a walk that passes means something.
	if p := fits(map[string]any{"text": "a", "parts": []any{map[string]any{"t": "x"}}}, sSentence, "s"); len(p) != 0 {
		t.Fatal(p)
	}
	for _, bad := range []any{
		map[string]any{"text": "a"},
		map[string]any{"text": 1.0, "parts": []any{}},
		map[string]any{"text": "a", "parts": []any{}, "extra": true},
		map[string]any{"text": "a", "parts": []any{map[string]any{"t": "x", "m": nil}}},
	} {
		if len(fits(bad, sSentence, "s")) == 0 {
			t.Fatalf("%v fits a sentence", bad)
		}
	}
}

// walkApp fetches every room's page and every read of the rooms through base,
// and checks each answer against the app's types. auth adds the credential:
// the door's key, or a web session through the dev server.
func walkApp(t *testing.T, w *world, base string, auth func(*http.Request)) {
	t.Helper()
	doorMode := base != fmt.Sprintf("http://127.0.0.1:%d", devPort)
	get := func(path string) (int, string) {
		req := newRequest(t, "GET", base+path, nil)
		auth(req)
		if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/local/") {
			req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8") // a page, as a browser asks for it
		}
		r := send(t, req)
		return r.status, r.text
	}
	check := func(path string, want shape) map[string]any {
		t.Helper()
		status, text := get(path)
		if status != 200 {
			t.Errorf("%s: %d %s", path, status, text)
			return nil
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			t.Errorf("%s: not JSON: %.80s", path, text)
			return nil
		}
		for _, p := range fits(v, want, path) {
			t.Errorf("%s", p)
		}
		return v
	}

	// What the rooms are about: something that waits on Maya, the resource
	// shared with the most people, the newest exchange, a rule, a device.
	// Its own words each walk: the same request again would pick up the outcome of the last one.
	waits := w.request("dev", "maya", "design-drafts", "write", map[string]any{"instruction": "add a line about the walk through " + base})
	if waits.State != "waiting" {
		t.Fatalf("a request to wait during the walk: %+v", waits)
	}
	defer w.decide("maya", waits.ID, "deny")
	res := w.resources("maya")
	sort.SliceStable(res, func(i, j int) bool { return res[i].Shared > res[j].Shared })
	resID := res[0].ID
	items := w.activity("maya", "side=all&limit=1")
	itemID := items[0].ID
	rid := w.rules()[0].ID
	dev := w.devices("maya")[0].ID
	state := "state=" + url.QueryEscape("allowed,denied,lapsed,ran,failed")

	// Every room's page is the app. Home's address that opens the agents' tab is one;
	// the old /requests is still served the app, whose router sends it to Home.
	for _, p := range []string{"/", "/?waiting=agents", "/welcome", "/requests", "/resources", "/resources/" + resID, "/people", "/people/dev",
		"/rules", "/rules?rule=1", "/activity", "/activity/" + itemID, "/devices", "/devices/" + dev, "/devices/add",
		"/settings", "/learn/sharing", "/learn/hop", "/learn/custom", "/download", "/allow?request=x", "/proposals/" + w.proposalID} {
		status, text := get(p)
		if status != 200 || !strings.Contains(text, `<div id="root"></div>`) {
			t.Errorf("the page %s: %d %.80s", p, status, text)
		}
	}

	reads := []struct {
		room, path string
		want       shape
	}{
		{"Home", "/api/v1/me", sMe},
		{"Home", "/api/v1/requests", sWaiting},
		{"Home", "/api/v1/grants", sGrants},
		{"Home", "/api/v1/activity?side=all&" + state + "&limit=4", sActivity},
		{"Home", "/api/v1/devices", sDevices},
		{"Home", "/api/v1/resources", sResources},
		{"Devices", "/api/v1/web-agents", sWebAgents},
		{"Home", "/api/v1/connections", sConnections},
		{"A resource", "/api/v1/grants?resource=" + resID, sGrants},
		{"A resource", "/api/v1/activity?resource=" + resID + "&" + state + "&limit=5", sActivity},
		{"A person", "/api/v1/grants?person=dev", sGrants},
		{"A person", "/api/v1/grants?side=held&person=dev", sGrants},
		{"A person", "/api/v1/activity?side=all&person=dev&limit=5", sActivity},
		{"A person", "/api/v1/activity?side=out&person=dev&state=waiting", sActivity},
		{"Rules", "/api/v1/rules", sRules},
		{"Rules", fmt.Sprintf("/api/v1/rules/detail?id=%d", rid), sRule},
		{"Rules", "/api/v1/rules/conversation", sConversation},
		{"Rules", "/api/v1/activity?basis=rule&limit=5", sActivity},
		{"Activity", "/api/v1/activity?side=in&limit=200", sActivity},
		{"Activity", "/api/v1/activity?side=out&limit=200", sActivity},
		{"An exchange", "/api/v1/activity?side=all&id=" + itemID, sActivity},
		{"An exchange", "/api/v1/activity?resource=" + resID + "&person=dev&limit=50", sActivity},
		{"An exchange", "/api/v1/grants?person=dev&resource=" + resID, sGrants},
	}
	if w.proposalID != "" { // the custom resources steps ran: their proposal's page reads it
		reads = append(reads, struct {
			room, path string
			want       shape
		}{"A proposal", "/api/v1/proposals/detail?id=" + url.QueryEscape(w.proposalID), sProposal})
	}
	seen := map[string]int{}
	for _, r := range reads {
		v := check(r.path, r.want)
		for _, k := range []string{"items", "grants", "resources", "devices", "rules", "requests", "connections"} {
			if xs, ok := v[k].([]any); ok {
				seen[r.room+" "+k] += len(xs)
			}
		}
	}
	// The walk saw real items, not only empty lists.
	for _, k := range []string{"Activity items", "Home resources", "Home devices", "Rules rules", "Home connections", "Home grants"} {
		if seen[k] == 0 {
			t.Errorf("the walk saw no %s", k)
		}
	}

	// A change answers in the shape the room reads back.
	req := newRequest(t, "POST", base+"/api/v1/resources/switch", map[string]any{"resource_id": resID, "action": res[0].Actions[0].Name, "on": res[0].Actions[0].On})
	auth(req)
	if doorMode {
		req.Header.Set("Origin", base)
	}
	r := send(t, req)
	var v map[string]any
	if err := json.Unmarshal([]byte(r.text), &v); err != nil || r.status != 200 {
		t.Errorf("switch: %d %s", r.status, r.text)
	}
	for _, p := range fits(v, sResource, "switch") {
		t.Errorf("%s", p)
	}

	// The door's own status, which tells the app it runs through the client.
	if doorMode {
		check("/local/v1/status", sLocalStatus)
	} else if status, text := get("/local/v1/status"); status == 200 && strings.HasPrefix(strings.TrimSpace(text), "{") {
		t.Errorf("the dev server answers the door's status: the app would think it runs through the client")
	}
	keys := make([]string, 0, len(seen))
	for k, n := range seen {
		keys = append(keys, fmt.Sprintf("%s=%d", k, n))
	}
	sort.Strings(keys)
	t.Logf("walked %d reads through %s; items seen: %s", len(reads), base, strings.Join(keys, " "))
}

// startDevServer runs the app's dev server on devPort with its proxy to this
// run's server, for E2E_DEV_SERVER=1.
func startDevServer(t *testing.T, w *world) *proc {
	t.Helper()
	dir := filepath.Join(w.root, "hop-frontend")
	vite := filepath.Join(dir, "node_modules", ".bin", "vite")
	if _, err := os.Stat(vite); err != nil {
		t.Fatalf("the app's dev server is not installed: run npm ci in hop-frontend")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("node is not on the PATH")
	}
	env := []string{"PATH=" + filepath.Dir(node) + ":/usr/bin:/bin", "HOME=" + filepath.Join(w.tmp, "server"),
		"VITE_API_BASE=" + w.url, fmt.Sprintf("VITE_PORT=%d", devPort)}
	p := start(t, dir, filepath.Join(w.tmp, "vite.log"), env, vite, "--port", fmt.Sprint(devPort), "--strictPort")
	eventually(t, 30*time.Second, "the dev server answers", func() bool {
		r, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", devPort))
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	})
	return p
}
