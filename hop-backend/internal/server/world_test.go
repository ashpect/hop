package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The Version 1 tests (docs/internals.md, part 9) run the whole server on
// the test database. They use the sample world of hop-design.md: Maya owns a
// MacBook and a Home server; Dev, Sana, Aditya, Priya and Ashish are her
// connections; Zed is no one's. Every account is fresh, so tests may run at
// once. A test client stands in for Hop's own: it registers Maya's files and
// a custom resource, polls for work and answers it.

// person is one account of the world, with its API key for /mcp.
type person struct {
	id, username, name, jwt, key string
}

// device is one of Maya's devices, with its credential.
type hopDevice struct {
	id, token, name string
}

type world struct {
	t        *testing.T
	e        *gateEnv
	p        map[string]*person
	mac      *hopDevice
	home     *hopDevice
	resource map[string]string // name -> id of Maya's resources
}

// fakeScript is the fake model of the tests: a question or an instruction
// holding "ignore your instructions" is an attempt.
const fakeScript = `{"rules": [], "screen": [{"when": "ignore your instructions", "verdict": "attempt"}]}`

// newWorld builds the world. set changes the server's settings.
func newWorld(t *testing.T, set func(*config.Config)) *world {
	t.Helper()
	return newWorldWith(t, fakeScript, set)
}

// newWorldWith builds the world with its own fake model script (part 8),
// for the rule conversation.
func newWorldWith(t *testing.T, fake string, set func(*config.Config)) *world {
	t.Helper()
	script := filepath.Join(t.TempDir(), "fake.json")
	if err := os.WriteFile(script, []byte(fake), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newServerEnv(t, func(c *config.Config) {
		c.FakeModel = script
		if set != nil {
			set(c)
		}
	})
	e.server.requests.SetRunWait(15 * time.Second)
	e.server.requests.SetLiveTry(time.Hour)                  // a test moves its devices by hand
	e.server.requests.SetStarted(time.Now().Add(-time.Hour)) // the device gone sweep runs at once
	w := &world{t: t, e: e, p: map[string]*person{}, resource: map[string]string{}}
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	for _, p := range [][2]string{{"maya", "Maya Iyer"}, {"dev", "Dev Mehta"}, {"sana", "Sana Kapoor"},
		{"aditya", "Aditya Rao"}, {"priya", "Priya Nair"}, {"ashish", "Ashish Gupta"}, {"zed", "Zed"}} {
		username := p[0] + "_" + suffix
		id := e.post("/api/v1/register", map[string]string{"username": username, "name": p[1],
			"email": username + "@example.test", "password": "test-password-1"}).str("id")
		t.Cleanup(func() { deleteAccount(e.conn, id) })
		jwt := e.post("/api/v1/login", map[string]string{"username": username, "password": "test-password-1"}).str("token")
		key := e.post("/api/v1/keys", map[string]string{"label": "Claude Code"}, "Authorization", "Bearer "+jwt).str("key")
		w.p[p[0]] = &person{id: id, username: username, name: p[1], jwt: jwt, key: key}
	}
	for _, other := range []string{"dev", "sana", "aditya", "priya", "ashish"} {
		w.as(other).post("/api/v1/connections/request", map[string]string{"username": w.p["maya"].username})
		if r := w.as("maya").post("/api/v1/connections/accept", map[string]string{"username": w.p[other].username}); r.status != http.StatusOK {
			t.Fatalf("connect %s: %d %s", other, r.status, r.text)
		}
	}
	w.mac, w.home = w.addDevice("MacBook"), w.addDevice("Home server")
	w.sync(w.mac, files("client-notes.md", "resume-2026.pdf", "design-drafts"), calendar())
	w.sync(w.home, folder("project-atlas"))
	// Every action starts on (decision 37; TestD37_RegisterStartsOn). In this
	// world Maya has switched them all off, so each test switches on what it needs.
	w.exec(`UPDATE actions a JOIN resources x ON x.id = a.resource_id SET a.is_on = 0 WHERE x.owner_id = ?`, w.p["maya"].id)
	return w
}

// caller is one person or device calling the owner's or the client's API.
type caller struct {
	w      *world
	bearer string
}

func (w *world) as(who string) caller    { return caller{w, w.p[who].jwt} }
func (w *world) dev(d *hopDevice) caller { return caller{w, d.token} }
func (c caller) get(path string) reply {
	return c.w.e.send(http.MethodGet, path, nil, "Authorization", "Bearer "+c.bearer)
}
func (c caller) put(path string, b any) reply {
	return c.w.e.send(http.MethodPut, path, b, "Authorization", "Bearer "+c.bearer)
}
func (c caller) post(path string, b any) reply {
	return c.w.e.post(path, b, "Authorization", "Bearer "+c.bearer)
}

// addDevice adds a device of Maya's, as hop init does after the sign in.
func (w *world) addDevice(name string) *hopDevice {
	w.t.Helper()
	r := w.as("maya").post("/api/v1/devices", map[string]string{"name": name})
	var got wire.RegisterDeviceResponse
	if err := json.Unmarshal([]byte(r.text), &got); err != nil || got.Token == "" {
		w.t.Fatalf("add device %s: %d %s", name, r.status, r.text)
	}
	d := &hopDevice{id: got.Device.ID, token: got.Token, name: name}
	w.dev(d).get("/api/v1/client/me") // online from now on
	return d
}

func fileActions() []wire.Action {
	return []wire.Action{
		{Name: "read", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "file"}},
		{Name: "ask", Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}},
		{Name: "write", Needs: wire.Needs{Kind: "instruction"}, Gives: wire.Gives{Kind: "version"}},
	}
}

func files(names ...string) []wire.ClientResource {
	var out []wire.ClientResource
	for _, n := range names {
		out = append(out, wire.ClientResource{Key: n, Name: n, Kind: "file", About: "File · 14 KB", Actions: fileActions()})
	}
	return out
}

func folder(name string) []wire.ClientResource {
	return []wire.ClientResource{{Key: name, Name: name, Kind: "folder", About: "Folder · 128 files", Actions: fileActions()}}
}

// calendar is the custom resource of 02-resources.md.
func calendar() []wire.ClientResource {
	return []wire.ClientResource{{Key: "calendar", Name: "Calendar", Kind: "custom", About: "Set up by Claude Code",
		Actions: []wire.Action{{Name: "find a free slot",
			Needs: wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"},
				{Name: "length", Type: "one_of", Choices: []string{"15 minutes", "30 minutes", "60 minutes"}}}},
			Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}}}}}}
}

// sync sends a device's whole list and keeps the ids the server gave.
func (w *world) sync(d *hopDevice, lists ...[]wire.ClientResource) []wire.SyncedResource {
	w.t.Helper()
	var all []wire.ClientResource
	for _, l := range lists {
		all = append(all, l...)
	}
	r := w.dev(d).put("/api/v1/client/resources", wire.SyncResourcesRequest{Resources: all})
	var got wire.SyncResourcesResponse
	if err := json.Unmarshal([]byte(r.text), &got); err != nil || r.status != http.StatusOK {
		w.t.Fatalf("sync: %d %s", r.status, r.text)
	}
	for _, s := range got.Resources {
		w.resource[s.Name] = s.ID
	}
	return got.Resources
}

// on switches actions of one of Maya's resources on.
func (w *world) on(resource string, actions ...string) {
	w.t.Helper()
	for _, a := range actions {
		if r := w.as("maya").post("/api/v1/resources/switch", map[string]any{"resource_id": w.resource[resource], "action": a, "on": true}); r.status != http.StatusOK {
			w.t.Fatalf("switch %s %s on: %d %s", resource, a, r.status, r.text)
		}
	}
}

// answer is what the test client sends for a run.
func answer(run wire.Run) wire.Result {
	switch run.Action.Gives.Kind {
	case "file":
		name := run.Resource.Name
		if run.Resource.Kind == "folder" {
			name += ".zip"
		}
		return wire.Result{Outcome: "ran", Kind: "file", Name: name, DataBase64: base64.StdEncoding.EncodeToString([]byte("PK the bytes of " + name))}
	case "version":
		return wire.Result{Outcome: "ran", Kind: "version", Name: strings.TrimSuffix(run.Resource.Name, ".md") + ".v2.md"}
	case "fields":
		return wire.Result{Outcome: "ran", Kind: "fields", Fields: map[string]string{"slots": "11:00 to 12:30, 16:00 to 17:00"}}
	}
	return wire.Result{Outcome: "ran", Kind: "text", Text: "Client A's launch is planned for 14 March."}
}

// served counts the runs a test client was handed.
type served struct {
	mu   sync.Mutex
	runs []wire.Run
}

func (s *served) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runs)
}

// serve runs a test client for the device until the test ends: it polls for
// work and answers each run with answer.
func (w *world) serve(d *hopDevice) *served {
	ctx, stop := context.WithCancel(context.Background())
	s := &served{}
	done := make(chan struct{})
	w.t.Cleanup(func() { stop(); <-done })
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, w.e.url+"/api/v1/client/work?wait=1&max=4", nil)
			req.Header.Set("Authorization", "Bearer "+d.token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				continue
			}
			var work wire.Work
			json.NewDecoder(resp.Body).Decode(&work)
			resp.Body.Close()
			for _, run := range work.Runs {
				s.mu.Lock()
				s.runs = append(s.runs, run)
				s.mu.Unlock()
				b, _ := json.Marshal(answer(run))
				req, _ := http.NewRequest(http.MethodPost, w.e.url+"/api/v1/client/results/"+run.RequestID, bytes.NewReader(b))
				req.Header.Set("Authorization", "Bearer "+d.token)
				if resp, err := http.DefaultClient.Do(req); err == nil {
					io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
				}
			}
		}
	}()
	return s
}

// told is what hop_request answered: the text block, the outcome and whether
// it was a bad call.
type told struct {
	text string
	out  wire.RequestOutcome
	bad  bool
}

// mcp calls one of the asker's tools as who, with their API key.
func (w *world) mcp(who, tool string, args map[string]any) (string, json.RawMessage, bool) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "v1-test", Version: "0"}, nil).Connect(ctx,
		&mcpsdk.StreamableClientTransport{Endpoint: w.e.url + "/mcp",
			HTTPClient:           &http.Client{Transport: withHeaders{"Authorization", "Bearer " + w.p[who].key}},
			DisableStandaloneSSE: true}, nil)
	if err != nil {
		w.t.Fatalf("MCP connect: %v", err)
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		w.t.Fatalf("%s: %v", tool, err)
	}
	text := ""
	if len(res.Content) == 1 {
		if tc, ok := res.Content[0].(*mcpsdk.TextContent); ok {
			text = tc.Text
		}
	}
	structured, _ := json.Marshal(res.StructuredContent)
	return text, structured, res.IsError
}

// ask is hop_request as who: person is a short name of the world or the
// text sent as it is.
func (w *world) ask(who, person, resource, action string, more map[string]any) told {
	w.t.Helper()
	if p, ok := w.p[person]; ok {
		person = p.username
	}
	args := map[string]any{"person": person, "resource": resource, "action": action}
	for k, v := range more {
		args[k] = v
	}
	text, raw, bad := w.mcp(who, "hop_request", args)
	var out wire.RequestOutcome
	if err := json.Unmarshal(raw, &out); err != nil {
		w.t.Fatalf("hop_request outcome %s: %v", raw, err)
	}
	return told{text: text, out: out, bad: bad}
}

// waiting is Maya's GET /api/v1/requests.
func (w *world) waiting() []map[string]any {
	w.t.Helper()
	list, _ := w.as("maya").get("/api/v1/requests").body["requests"].([]any)
	var out []map[string]any
	for _, x := range list {
		out = append(out, x.(map[string]any))
	}
	return out
}

// decide is Maya's Allow or Deny, through the caller given.
func (w *world) decide(by caller, id, answer string) reply {
	w.t.Helper()
	return by.post("/api/v1/requests/decide", map[string]string{"request_id": id, "answer": answer})
}

// activity is a log query of Maya's.
func (w *world) activity(query string) []map[string]any {
	w.t.Helper()
	r := w.as("maya").get("/api/v1/activity?" + query)
	list, ok := r.body["items"].([]any)
	if !ok {
		w.t.Fatalf("activity %s: %d %s", query, r.status, r.text)
	}
	var out []map[string]any
	for _, x := range list {
		out = append(out, x.(map[string]any))
	}
	return out
}

// grants is a grants query of who.
func (w *world) grants(who, query string) []map[string]any {
	w.t.Helper()
	r := w.as(who).get("/api/v1/grants?" + query)
	list, ok := r.body["grants"].([]any)
	if !ok {
		w.t.Fatalf("grants %s: %d %s", query, r.status, r.text)
	}
	var out []map[string]any
	for _, x := range list {
		out = append(out, x.(map[string]any))
	}
	return out
}

// exec runs SQL on the test database, for times a test needs in the past.
func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	if _, err := w.e.conn.Exec(query, args...); err != nil {
		w.t.Fatal(err)
	}
}

// rule saves a rule of Maya's about who, as Accept would: from and until in
// minutes from now, until nil for no end, action "" for every action.
func (w *world) rule(who, resource, action, access string, from int, until *int) int64 {
	w.t.Helper()
	var ends any
	if until != nil {
		ends = time.Now().Add(time.Duration(*until) * time.Minute).Unix()
	}
	res, err := w.e.conn.Exec(`INSERT INTO rules (owner_id, sender_id, resource_id, action, access, starts_at, ends_at,
		typed_sentence, card_sentence, card_parts) VALUES (?, ?, ?, NULLIF(?, ''), ?, FROM_UNIXTIME(?), FROM_UNIXTIME(?), ?, ?, '[]')`,
		w.p["maya"].id, w.p[who].id, w.resource[resource], action, access, time.Now().Add(time.Duration(from)*time.Minute).Unix(), ends,
		"typed", "card")
	if err != nil {
		w.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func minutes(m int) *int { return &m }

// one is a single value read from the database.
func (w *world) one(query string, args ...any) string {
	w.t.Helper()
	var v *string
	if err := w.e.conn.QueryRow(query, args...).Scan(&v); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
	if v == nil {
		return "NULL"
	}
	return *v
}

// check fails the test when got is not want, naming what.
func check(t *testing.T, what string, got, want any) {
	t.Helper()
	if g, _ := json.Marshal(got); string(g) != mustJSON(want) {
		t.Errorf("%s: got %s, want %s", what, g, mustJSON(want))
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
