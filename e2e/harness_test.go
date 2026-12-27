package e2e

// The harness of the end to end run (docs/internals.md, part 9): it builds
// the server and the client, makes a database of its own, starts a real
// server with the fake model, real clients with their own homes and hop
// folders and the fake agent, and a test client for custom resources. Every
// step goes through the server's HTTP API, the real /mcp endpoint, or a
// client's local door. Nothing reads the database; two steps move a moment
// of a row back (setBack), for a limit they cannot wait for.

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The ports of this run: E2E_PORT_BASE is the server's (3951), the next
// three are the doors of the MacBook, the Home server and the second MacBook,
// then the Laptop's door, the second server, which the Laptop moves to, and
// the door of hop app;
// E2E_DEV_PORT is the app's dev server (5201). E2E_DB_PREFIX starts the name
// of the run's databases (hopv1_e2e_). Two runs at once each set their own.
var (
	serverPort  = envPort("E2E_PORT_BASE", 3951)
	doorMac     = serverPort + 1
	doorHome    = serverPort + 2
	doorMac2    = serverPort + 3
	doorLaptop  = serverPort + 4
	server2Port = serverPort + 5
	doorApp     = serverPort + 6
	devPort     = envPort("E2E_DEV_PORT", 5201)
	dbPrefix    = cmp.Or(os.Getenv("E2E_DB_PREFIX"), "hopv1_e2e_")
)

const password = "test-password-1"

// envPort is a port from the environment, or def when it is not set.
func envPort(name string, def int) int {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1024 || n > 65530 {
		panic(name + " must be a port from 1024 to 65530, not " + v)
	}
	return n
}

type person struct {
	username, name, id, jwt, key string
}

// world is one end to end run: the server, Maya's devices and the people.
type world struct {
	t          *testing.T // the scenario running now
	top        *testing.T // the whole run: its clean-ups end the processes
	root, tmp  string
	url        string
	db         string
	server     *proc
	p          map[string]*person
	mac        *hopClient // Maya's MacBook: client-notes.md, resume-2026.pdf, design-drafts
	home       *hopClient // Maya's Home server: project-atlas
	mac2       *hopClient // a second device named MacBook, holding nothing
	studio     *testDevice
	app        string
	agentPath  string
	google     *standIn // the stand-in Google every server of the run signs in with
	proposalID string   // the agents' request of the custom resources steps, which walkApp walks
}

// proc is a process this run started; it is stopped by its process id.
type proc struct {
	cmd  *exec.Cmd
	log  string
	done chan struct{} // closed when it has ended
}

func start(t *testing.T, dir, logPath string, env []string, bin string, args ...string) *proc {
	t.Helper()
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, f, f
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", bin, err)
	}
	p := &proc{cmd: cmd, log: logPath, done: make(chan struct{})}
	go func() { cmd.Wait(); f.Close(); close(p.done) }()
	return p
}

// stop sends SIGTERM to the process, and SIGKILL after 10 seconds. A process
// that has ended already is left as it is.
func (p *proc) stop() {
	if p == nil || p.cmd.Process == nil {
		return
	}
	p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		p.cmd.Process.Kill()
		<-p.done
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// newWorld builds everything the scenarios share.
func newWorld(t *testing.T) *world {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tmp := runFolder(t)
	w := &world{t: t, top: t, root: root, tmp: tmp, url: fmt.Sprintf("http://127.0.0.1:%d", serverPort), p: map[string]*person{}}

	// The app the doors serve: the built app, or another build of it in E2E_APP.
	w.app = cmp.Or(os.Getenv("E2E_APP"), filepath.Join(root, "hop-frontend", "dist"))
	if _, err := os.Stat(filepath.Join(w.app, "index.html")); err != nil {
		t.Fatalf("the app is not built: run npm ci and npm run build in hop-frontend first")
	}

	// Build the server and the client.
	bin := filepath.Join(tmp, "bin")
	build(t, filepath.Join(root, "hop-backend"), filepath.Join(bin, "hop-server"), "./cmd/server")
	build(t, filepath.Join(root, "hop-client"), filepath.Join(bin, "hop-client"), "./cmd/hop")

	// A database of its own, dropped at the end.
	if !regexp.MustCompile(`^hopv1_[a-z0-9_]*$`).MatchString(dbPrefix) {
		t.Fatalf("E2E_DB_PREFIX must start with hopv1_ and hold only a-z, 0-9 and _, not %q", dbPrefix)
	}
	w.db = dbPrefix + randomHex(4)
	mysql(t, "CREATE DATABASE "+w.db)
	t.Cleanup(func() { mysql(t, "DROP DATABASE IF EXISTS "+w.db) })

	// The fake model and the fake agent.
	fakeModel := filepath.Join(tmp, "fake-model.json")
	writeJSON(t, fakeModel, fakeModelScript())
	w.agentPath = filepath.Join(tmp, "fake-agent.json")
	writeJSON(t, w.agentPath, fakeAgentScript())

	w.google = newStandIn(t)
	w.server, _ = w.serve("server", serverPort, w.db)
	if !strings.Contains(readFile(t, w.server.log), "fake_model="+fakeModel) {
		t.Fatalf("the server did not log its fake model")
	}
	// Google sign in is on, and goes to the stand-in.
	var on struct {
		On bool `json:"on"`
	}
	r := w.call("", "GET", "/api/v1/auth/google", nil)
	r.shaped(t, sGoogleOn).decode(t, &on)
	if !on.On || !strings.Contains(readFile(t, w.server.log), "fake_google="+w.google.URL) {
		t.Fatalf("Google sign in is not on with the stand-in %s: %s", w.google.URL, r.text)
	}

	// The people, each through the sign up form's call. Maya owns everything;
	// zed is no one's connection.
	for _, p := range [][2]string{{"maya", "Maya Iyer"}, {"dev", "Dev Mehta"}, {"sana", "Sana Kapoor"},
		{"aditya", "Aditya Rao"}, {"priya", "Priya Nair"}, {"ashish", "Ashish Gupta"}, {"zed", "Zed"}} {
		w.signUp(p[0], p[1])
	}
	return w
}

// serve starts a hop server on port, with a clean environment, from a folder
// with no .env, on database db, with the fake model, the stand-in Google and
// the built app. It
// serves the app itself, so its device sign in page is its own. The server
// stops at the end of the run.
func (w *world) serve(name string, port int, db string) (*proc, string) {
	t := w.t
	t.Helper()
	u := fmt.Sprintf("http://127.0.0.1:%d", port)
	dir := filepath.Join(w.tmp, name)
	os.MkdirAll(dir, 0o700)
	env := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + dir, fmt.Sprintf("PORT=%d", port),
		"JWT_SECRET=e2e-" + randomHex(16), "DB_HOST=127.0.0.1", "DB_PORT=3306", "DB_USER=root", "DB_PASSWORD=",
		"DB_NAME=" + db, "HOP_FAKE_MODEL=" + filepath.Join(w.tmp, "fake-model.json"), "RULES_ENABLED=true",
		"LOG_LEVEL=info", "APP_DIR=" + w.app, "PUBLIC_BASE_URL=" + u,
		"GOOGLE_CLIENT_ID=" + googleClient, "GOOGLE_CLIENT_SECRET=" + googleSecret, "HOP_FAKE_GOOGLE=" + w.google.URL}
	p := start(t, dir, filepath.Join(w.tmp, name+".log"), env, filepath.Join(w.tmp, "bin", "hop-server"))
	w.top.Cleanup(p.stop)
	eventually(t, 30*time.Second, name+" answers /health", func() bool {
		r, err := http.Get(u + "/health")
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	})
	return p, u
}

// signUp makes an account with the call of the app's sign up form, signs in,
// and makes the person's API key for /mcp.
func (w *world) signUp(username, name string) {
	t := w.t
	t.Helper()
	r := w.call("", "POST", "/api/v1/register", map[string]string{"username": username, "name": name,
		"email": username + "@example.test", "password": password})
	if r.status != 200 && r.status != 201 {
		t.Fatalf("register %s: %d %s", username, r.status, r.text)
	}
	var me struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	w.call("", "POST", "/api/v1/login", map[string]string{"username": username, "password": password}).decode(t, &me)
	var key struct {
		Key string `json:"key"`
	}
	w.call(me.Token, "POST", "/api/v1/keys", map[string]string{"label": "Claude Code"}).decode(t, &key)
	w.p[username] = &person{username: username, name: name, id: me.ID, jwt: me.Token, key: key.Key}
}

// connect is who asking to connect with owner, and owner accepting (decision 27).
func (w *world) connect(who, owner string) {
	t := w.t
	t.Helper()
	if r := w.as(who, "POST", "/api/v1/connections/request", map[string]string{"username": owner}); r.status != 200 {
		t.Fatalf("ask to connect: %d %s", r.status, r.text)
	}
	var acc struct {
		State string `json:"state"`
	}
	w.as(owner, "POST", "/api/v1/connections/accept", map[string]string{"username": who}).
		shaped(t, shape{"username": "string", "name": "string", "state": "string"}).decode(t, &acc)
	equal(t, "accepted", acc.State, "connected")
}

// runFolder is the run's folder for homes, hop folders and logs: under E2E_DIR,
// or the system's temp folder. It is removed at the end, unless E2E_KEEP is set.
func runFolder(t *testing.T) string {
	parent := os.Getenv("E2E_DIR")
	if parent != "" {
		os.MkdirAll(parent, 0o700)
	}
	tmp, err := os.MkdirTemp(parent, "hop-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	tmp, _ = filepath.EvalSymlinks(tmp)
	t.Logf("run folder %s", tmp)
	if os.Getenv("E2E_KEEP") == "" {
		t.Cleanup(func() { os.RemoveAll(tmp) })
	}
	return tmp
}

func build(t *testing.T, dir, out, pkg string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s in %s: %v\n%s", pkg, dir, err, b)
	}
}

func mysql(t *testing.T, sql string) {
	t.Helper()
	if !regexp.MustCompile(`^(CREATE DATABASE|DROP DATABASE IF EXISTS) ` + regexp.QuoteMeta(dbPrefix) + `[0-9a-f]+$`).MatchString(sql) {
		t.Fatalf("the run only makes and drops its own database, not: %s", sql)
	}
	cmd := exec.Command("mysql", "-uroot", "-h127.0.0.1", "-P3306", "-e", sql)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mysql %q: %v\n%s", sql, err, b)
	}
}

// setBack moves a moment of one row of this run's database back by seconds:
// a run's sent_at (its run limit), or a device's last_seen (a device not
// heard from).
func (w *world) setBack(t *testing.T, column, id string, seconds int) {
	t.Helper()
	table := map[string]string{"sent_at": "requests", "last_seen": "devices"}[column]
	if table == "" || !regexp.MustCompile(`^[0-9a-f-]{36}$`).MatchString(id) {
		t.Fatalf("setBack moves only sent_at or last_seen of one row, not %s of %q", column, id)
	}
	sql := fmt.Sprintf("UPDATE %s SET %s = NOW() - INTERVAL %d SECOND WHERE id = '%s'", table, column, seconds, id)
	cmd := exec.Command("mysql", "-uroot", "-h127.0.0.1", "-P3306", w.db, "-e", sql)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mysql %q: %v\n%s", sql, err, b)
	}
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, _ := json.MarshalIndent(v, "", "  ")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// soon waits for ok up to limit, and says whether it came.
func soon(limit time.Duration, ok func() bool) bool {
	end := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(end) {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
	return true
}

// eventually waits for ok, or fails the test naming what it waited for.
func eventually(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	end := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(end) {
			t.Fatalf("waited %s for: %s", limit, what)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// sleepUntil waits until a moment, plus a margin.
func sleepUntil(t *testing.T, at time.Time, why string) {
	t.Helper()
	if d := time.Until(at); d > 0 {
		t.Logf("waiting %s: %s", d.Round(time.Second), why)
		time.Sleep(d)
	}
}

// alignMinute waits for the start of the next minute when the clock is past
// second maxSecond, so a "+1m" of the fake model (the clock plus a minute,
// truncated to the minute) leaves a rule at least 60-maxSecond seconds.
func alignMinute(t *testing.T, maxSecond int) {
	t.Helper()
	now := time.Now()
	if now.Second() > maxSecond {
		next := now.Truncate(time.Minute).Add(time.Minute + time.Second)
		sleepUntil(t, next, "the start of a minute, so a rule of the fake model has its full time")
	}
}

func moment(t *testing.T, s *string) time.Time {
	t.Helper()
	if s == nil {
		t.Fatalf("a moment is null")
	}
	at, err := time.Parse(time.RFC3339, *s)
	if err != nil {
		t.Fatalf("moment %q: %v", *s, err)
	}
	return at
}

// ---- HTTP ----

type reply struct {
	status int
	text   string
	header http.Header
}

// shaped checks a reply against the shape of the app's type (app_test.go),
// so every change a scenario makes also proves what the app reads back.
func (r reply) shaped(t *testing.T, want shape) reply {
	t.Helper()
	var v any
	if r.status == 200 && json.Unmarshal([]byte(r.text), &v) == nil {
		for _, p := range fits(v, want, "reply") {
			t.Errorf("the app's type does not fit: %s", p)
		}
	}
	return r
}

func (r reply) decode(t *testing.T, v any) {
	t.Helper()
	if r.status != 200 {
		t.Fatalf("status %d: %s", r.status, r.text)
	}
	if err := json.Unmarshal([]byte(r.text), v); err != nil {
		t.Fatalf("decode %s: %v", r.text, err)
	}
}

var noRedirect = &http.Client{Timeout: 150 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func send(t *testing.T, req *http.Request) reply {
	t.Helper()
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return reply{status: resp.StatusCode, text: string(b), header: resp.Header}
}

func newRequest(t *testing.T, method, u string, body any) *http.Request {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	return req
}

// call is the server's API with a bearer credential ("" for none).
func (w *world) call(bearer, method, path string, body any) reply {
	w.t.Helper()
	req := newRequest(w.t, method, w.url+path, body)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return send(w.t, req)
}

// as is the owner's API as one person.
func (w *world) as(who, method, path string, body any) reply {
	w.t.Helper()
	return w.call(w.p[who].jwt, method, path, body)
}

// ---- MCP: the asker's agent ----

type outcome struct {
	text  string
	bad   bool
	ID    string `json:"request_id"`
	State string `json:"state"`
	Said  string `json:"said"`
	Res   *struct {
		Kind   string            `json:"kind"`
		Text   string            `json:"text"`
		Name   string            `json:"name"`
		URL    string            `json:"url"`
		Fields map[string]string `json:"fields"`
	} `json:"result"`
}

// mcp calls one of the asker's tools over the real /mcp endpoint with who's
// API key: one JSON-RPC call, answered as an event stream (stateless), with
// the headers given as name, value pairs.
func (w *world) mcp(who, tool string, args map[string]any, headers ...string) (string, json.RawMessage, bool) {
	w.t.Helper()
	req := newRequest(w.t, "POST", w.url+"/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args}})
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+w.p[who].key)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	r := send(w.t, req)
	if r.status != 200 {
		w.t.Fatalf("mcp %s: %d %s", tool, r.status, r.text)
	}
	body := r.text
	if strings.HasPrefix(r.header.Get("Content-Type"), "text/event-stream") {
		body = ""
		sc := bufio.NewScanner(strings.NewReader(r.text))
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok && strings.Contains(d, `"id":1`) {
				body = d
			}
		}
	}
	var rpc struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Structured json.RawMessage `json:"structuredContent"`
			IsError    bool            `json:"isError"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &rpc); err != nil || rpc.Error != nil {
		w.t.Fatalf("mcp %s: %v %+v %s", tool, err, rpc.Error, r.text)
	}
	if len(rpc.Result.Content) != 1 {
		w.t.Fatalf("mcp %s: want one text block, got %s", tool, body)
	}
	return rpc.Result.Content[0].Text, rpc.Result.Structured, rpc.Result.IsError
}

// request is hop_request as who; more holds question, instruction, params
// and period.
func (w *world) request(who, owner, resource, action string, more map[string]any) outcome {
	w.t.Helper()
	args := map[string]any{"person": owner, "resource": resource, "action": action}
	for k, v := range more {
		args[k] = v
	}
	text, raw, bad := w.mcp(who, "hop_request", args)
	var o outcome
	if err := json.Unmarshal(raw, &o); err != nil {
		w.t.Fatalf("hop_request outcome %s: %v", raw, err)
	}
	o.text, o.bad = text, bad
	return o
}

func period(p string) map[string]any { return map[string]any{"period": p} }

// ---- MCP tasks: the protocol of 2026-07-28, sent by hand as Claude Code sends it ----

// task is one request of the newer path as who, with the tasks extension:
// the answer's result, or its error.
func (w *world) task(who, method string, params map[string]any) (result, rpcErr map[string]any) {
	w.t.Helper()
	p := map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "claude-code", "version": "2.1.353"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{"extensions": map[string]any{"io.modelcontextprotocol/tasks": map[string]any{}}}}}
	maps.Copy(p, params)
	req := newRequest(w.t, "POST", w.url+"/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": p})
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+w.p[who].key)
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if name, ok := params["name"].(string); ok {
		req.Header.Set("Mcp-Name", name)
	}
	if id, ok := params["taskId"].(string); ok {
		req.Header.Set("Mcp-Name", id)
	}
	r := send(w.t, req)
	var out struct {
		Result map[string]any `json:"result"`
		Error  map[string]any `json:"error"`
	}
	if err := json.Unmarshal([]byte(r.text), &out); err != nil || r.header.Get("Content-Type") != "application/json" {
		w.t.Fatalf("%s on the newer path: %d %s", method, r.status, r.text)
	}
	return out.Result, out.Error
}

// taskRequest is hop_request as who on the newer path: a task, or a direct answer.
func (w *world) taskRequest(who, owner, resource, action string, more map[string]any) map[string]any {
	w.t.Helper()
	args := map[string]any{"person": owner, "resource": resource, "action": action}
	maps.Copy(args, more)
	res, e := w.task(who, "tools/call", map[string]any{"name": "hop_request", "arguments": args})
	if e != nil || res == nil {
		w.t.Fatalf("hop_request on the newer path: %v", e)
	}
	return res
}

// taskID is the id of a task that waits on the owner, or fails.
func (w *world) taskID(res map[string]any) string {
	w.t.Helper()
	id, _ := res["taskId"].(string)
	if res["resultType"] != "task" || res["status"] != "working" || id == "" {
		w.t.Fatalf("not a task that works: %v", res)
	}
	return id
}

func (w *world) taskGet(who, id string) map[string]any {
	w.t.Helper()
	res, e := w.task(who, "tasks/get", map[string]any{"taskId": id})
	if e != nil || res == nil {
		w.t.Fatalf("tasks/get %s: %v", id, e)
	}
	return res
}

func (w *world) takeBack(who, id string) {
	w.t.Helper()
	if res, e := w.task(who, "tasks/cancel", map[string]any{"taskId": id}); e != nil || res["resultType"] != "complete" {
		w.t.Fatalf("tasks/cancel %s: %v %v", id, res, e)
	}
}

// completed is the text and the outcome of a completed task.
func completed(t *testing.T, res map[string]any) (string, map[string]any) {
	t.Helper()
	r, _ := res["result"].(map[string]any)
	content, _ := r["content"].([]any)
	out, _ := r["structuredContent"].(map[string]any)
	if res["status"] != "completed" || len(content) != 1 || out == nil {
		t.Fatalf("not completed: %v", res)
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	return text, out
}

// told checks what the asker's agent was told.
func told(t *testing.T, o outcome, state, said string) {
	t.Helper()
	if o.bad || o.State != state || o.Said != said || o.text != said {
		t.Fatalf("told: got state %q said %q text %q bad %v; want state %q said %q", o.State, o.Said, o.text, o.bad, state, said)
	}
}

// ---- the owner's API, read into the shapes of docs/internals.md part 6.2 ----

type sentence struct {
	Text string `json:"text"`
}

type personJ struct {
	Username string `json:"username"`
	Name     string `json:"name"`
}

type waitingRequest struct {
	ID       string  `json:"id"`
	Person   personJ `json:"person"`
	Resource struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"resource"`
	Device struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"device"`
	Action     string         `json:"action"`
	Inputs     map[string]any `json:"inputs"`
	Period     string         `json:"period"`
	AllowWords string         `json:"allow_words"`
	TimeWords  string         `json:"time_words"`
	Sentence   sentence       `json:"sentence"`
}

type grantRef struct {
	ID     int64   `json:"id"`
	Period string  `json:"period"`
	MadeBy string  `json:"made_by"`
	EndsAt *string `json:"ends_at"`
	Live   bool    `json:"live"`
}

type activityItem struct {
	ID       string  `json:"id"`
	Side     string  `json:"side"`
	Person   personJ `json:"person"`
	Resource struct {
		ID   *string `json:"id"`
		Name string  `json:"name"`
	} `json:"resource"`
	Action string  `json:"action"`
	State  string  `json:"state"`
	Reason *string `json:"reason"`
	Basis  *string `json:"basis"`
	Rule   *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"rule"`
	Grant  *grantRef `json:"grant"`
	Device *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"device"`
	QuestionNo *int           `json:"question_no"`
	Budget     int            `json:"budget"`
	Result     map[string]any `json:"result"`
	Told       *string        `json:"told"`
	MayHaveRun bool           `json:"may_have_run"` // a custom run whose call may have gone out
	Detail     string         `json:"detail"`       // the device's reason, for the owner only
	Line       sentence       `json:"line"`
}

type grant struct {
	ID       int64   `json:"id"`
	Person   personJ `json:"person"`
	Resource struct {
		ID   *string `json:"id"`
		Name string  `json:"name"`
	} `json:"resource"`
	Action string  `json:"action"`
	Period string  `json:"period"`
	EndsAt *string `json:"ends_at"`
	MadeBy string  `json:"made_by"`
	Rule   *struct {
		ID int64 `json:"id"`
	} `json:"rule"`
}

type resource struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	About  string `json:"about"`
	Device struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"device"`
	Actions []struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
		Held int    `json:"held"`
	} `json:"actions"`
	Shared int     `json:"shared"`
	Setup  *setupJ `json:"setup"` // a custom resource Claude Code set up: what its device runs
}

// proposalCard is one of the agents' requests on Home (ProposalCard).
type proposalCard struct {
	ID     string `json:"id"`
	Agent  string `json:"agent"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Device struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"device"`
	Sentence sentence `json:"sentence"`
}

// proposalAction is one action of a proposal or a setup, with hop's words.
type proposalAction struct {
	Name       string         `json:"name"`
	Prompt     string         `json:"prompt"`
	Changes    bool           `json:"changes"`
	Tool       string         `json:"tool"`
	Arguments  map[string]any `json:"arguments"`
	ParamWords []struct {
		Name  string `json:"name"`
		Words string `json:"words"`
	} `json:"param_words"`
	ToolWords    string   `json:"tool_words"`
	ChangesWords string   `json:"changes_words"`
	Changed      []string `json:"changed"` // in a change that waits: how it differs from the one that runs
	Anew         bool     `json:"anew"`    // it calls something else: what was given on it ends
}

// proposalJ is one proposal as its page reads it (Proposal).
type proposalJ struct {
	proposalCard
	State    string `json:"state"`
	Resource *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"resource"`
	Server struct {
		URL string `json:"url"`
	} `json:"server"`
	ServerWords string           `json:"server_words"`
	Actions     []proposalAction `json:"actions"`
	Notes       []string         `json:"notes"`
	TriedWords  string           `json:"tried_words"`
}

// setupJ is the proposal a custom resource runs (Setup).
type setupJ struct {
	ProposalID string           `json:"proposal_id"`
	Agent      string           `json:"agent"`
	Actions    []proposalAction `json:"actions"`
	Waiting    *string          `json:"waiting"`
}

type device struct {
	ID             string `json:"id"`
	Ident          string `json:"ident"`
	Name           string `json:"name"`
	Online         bool   `json:"online"`
	AnswerRequests bool   `json:"answer_requests"`
	Resources      int    `json:"resources"`
	Agents         []struct {
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"agents"`
}

type rule struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Person   personJ `json:"person"`
	Resource struct {
		Name string `json:"name"`
		Gone bool   `json:"gone"`
	} `json:"resource"`
	Action   *string  `json:"action"`
	Access   string   `json:"access"`
	EndsAt   *string  `json:"ends_at"`
	Status   string   `json:"status"`
	Sentence sentence `json:"sentence"`
	Typed    string   `json:"typed"`
}

// serverChange is a change of server, as the door's routes give it (docs/client.md).
type serverChange struct {
	State     string `json:"state"`
	Server    string `json:"server"`
	VerifyURL string `json:"verify_url"`
	Message   string `json:"message"`
	OldServer string `json:"old_server"`
	DeviceID  string `json:"device_id"`
	UserCode  string `json:"user_code"`
}

type card struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Sentences []sentence `json:"sentences"`
	Notes     []string   `json:"notes"`
}

type conversation struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Messages []struct {
		Role string `json:"role"`
		Kind string `json:"kind"`
		Text string `json:"text"`
		Card *card  `json:"card"`
	} `json:"messages"`
}

func (w *world) waiting(who string) []waitingRequest {
	w.t.Helper()
	var out struct {
		Requests []waitingRequest `json:"requests"`
	}
	w.as(who, "GET", "/api/v1/requests", nil).decode(w.t, &out)
	return out.Requests
}

// waitingFor is the one request of asker that waits on who, or fails.
func (w *world) waitingFor(who, asker, resource, action string) waitingRequest {
	w.t.Helper()
	for _, r := range w.waiting(who) {
		if r.Person.Username == asker && r.Resource.Name == resource && r.Action == action {
			return r
		}
	}
	w.t.Fatalf("no request of %s on %s %s waits on %s", asker, action, resource, who)
	return waitingRequest{}
}

// proposals is the agents' requests that wait on who (GET /api/v1/requests).
func (w *world) proposals(who string) []proposalCard {
	w.t.Helper()
	var out struct {
		Proposals []proposalCard `json:"proposals"`
	}
	w.as(who, "GET", "/api/v1/requests", nil).shaped(w.t, sWaiting).decode(w.t, &out)
	return out.Proposals
}

// proposal is one proposal as its page reads it.
func (w *world) proposal(who, id string) proposalJ {
	w.t.Helper()
	var p proposalJ
	w.as(who, "GET", "/api/v1/proposals/detail?id="+url.QueryEscape(id), nil).shaped(w.t, sProposal).decode(w.t, &p)
	return p
}

// decideProposal is Approve or Deny of a proposal, through via: a person's
// web session (a username) or a client's local door (a *hopClient).
func (w *world) decideProposal(via any, id, answer string, on ...string) proposalJ {
	w.t.Helper()
	body := map[string]any{"proposal_id": id, "answer": answer}
	if on != nil {
		body["on"] = on
	}
	var r reply
	switch v := via.(type) {
	case string:
		r = w.as(v, "POST", "/api/v1/proposals/decide", body)
	case *hopClient:
		r = v.door("POST", "/api/v1/proposals/decide", body)
	default:
		w.t.Fatalf("decide a proposal through %T", via)
	}
	var out struct {
		Proposal proposalJ `json:"proposal"`
	}
	r.shaped(w.t, shape{"proposal": sProposal}).decode(w.t, &out)
	return out.Proposal
}

func (w *world) decide(who, id, answer string) activityItem {
	w.t.Helper()
	var out struct {
		Request activityItem `json:"request"`
	}
	w.as(who, "POST", "/api/v1/requests/decide", map[string]string{"request_id": id, "answer": answer}).
		shaped(w.t, shape{"request": sActivityItem}).decode(w.t, &out)
	return out.Request
}

func (w *world) activity(who, query string) []activityItem {
	w.t.Helper()
	var out struct {
		Items []activityItem `json:"items"`
	}
	w.as(who, "GET", "/api/v1/activity?"+query, nil).decode(w.t, &out)
	return out.Items
}

func (w *world) item(id string) activityItem {
	w.t.Helper()
	return w.itemOf("maya", id)
}

// itemOf is one request in who's activity, either side.
func (w *world) itemOf(who, id string) activityItem {
	w.t.Helper()
	items := w.activity(who, "side=all&id="+url.QueryEscape(id))
	if len(items) != 1 {
		w.t.Fatalf("activity item %s: %d items", id, len(items))
	}
	return items[0]
}

func (w *world) grants(who, query string) []grant {
	w.t.Helper()
	var out struct {
		Grants []grant `json:"grants"`
	}
	w.as(who, "GET", "/api/v1/grants?"+query, nil).decode(w.t, &out)
	return out.Grants
}

// grantOf is the live grant of holder on Maya's resource and action, or nil.
func (w *world) grantOf(holder, resource, action string) *grant {
	w.t.Helper()
	for _, g := range w.grants("maya", "person="+holder) {
		if g.Resource.Name == resource && g.Action == action {
			return &g
		}
	}
	return nil
}

func (w *world) resources(who string) []resource {
	w.t.Helper()
	var out struct {
		Resources []resource `json:"resources"`
	}
	w.as(who, "GET", "/api/v1/resources", nil).decode(w.t, &out)
	return out.Resources
}

func (w *world) resource(who, name string) *resource {
	w.t.Helper()
	for _, r := range w.resources(who) {
		if r.Name == name {
			return &r
		}
	}
	return nil
}

// switchAction turns an action of one of who's resources on or off.
func (w *world) switchAction(who, name, action string, on bool) {
	w.t.Helper()
	r := w.resource(who, name)
	if r == nil {
		w.t.Fatalf("%s has no resource %s", who, name)
	}
	res := w.as(who, "POST", "/api/v1/resources/switch", map[string]any{"resource_id": r.ID, "action": action, "on": on}).shaped(w.t, sResource)
	if res.status != 200 {
		w.t.Fatalf("switch %s %s: %d %s", name, action, res.status, res.text)
	}
}

// allOff switches off every action of who's resources that is on: a new
// resource comes with every action on (decision 37), and the steps of the
// run switch on what they need.
func (w *world) allOff(who string) {
	w.t.Helper()
	for _, r := range w.resources(who) {
		for _, a := range r.Actions {
			if a.On {
				w.switchAction(who, r.Name, a.Name, false)
			}
		}
	}
}

func (w *world) devices(who string) []device {
	w.t.Helper()
	var out struct {
		Devices []device `json:"devices"`
	}
	w.as(who, "GET", "/api/v1/devices", nil).decode(w.t, &out)
	return out.Devices
}

func (w *world) deviceNamed(ident string) device {
	w.t.Helper()
	for _, d := range w.devices("maya") {
		if d.Ident == ident {
			return d
		}
	}
	w.t.Fatalf("no device %s", ident)
	return device{}
}

func (w *world) rules() []rule {
	w.t.Helper()
	var out struct {
		Rules []rule `json:"rules"`
	}
	w.as("maya", "GET", "/api/v1/rules", nil).decode(w.t, &out)
	return out.Rules
}

func (w *world) ruleByID(id int64) rule {
	w.t.Helper()
	for _, r := range w.rules() {
		if r.ID == id {
			return r
		}
	}
	w.t.Fatalf("no rule %d", id)
	return rule{}
}

// say sends Maya's message to the rule conversation, as the app does.
func (w *world) say(text string) conversation {
	w.t.Helper()
	var out struct {
		Conversation conversation `json:"conversation"`
	}
	w.as("maya", "POST", "/api/v1/rules/conversation/message",
		map[string]string{"text": text, "time": time.Now().Format(time.RFC3339)}).shaped(w.t, sConversation).decode(w.t, &out)
	return out.Conversation
}

// shown is the card the conversation shows last, or fails.
func (c conversation) shown(t *testing.T) card {
	t.Helper()
	for i := len(c.Messages) - 1; i >= 0; i-- {
		if c.Messages[i].Card != nil {
			return *c.Messages[i].Card
		}
	}
	t.Fatalf("no card in the conversation: %+v", c)
	return card{}
}

// accept is Maya's Accept (or Revoke on a remove card); it gives the
// conversation and the rules saved by it.
func (w *world) accept(c card) (conversation, []rule) {
	w.t.Helper()
	before := map[int64]bool{}
	for _, r := range w.rules() {
		before[r.ID] = true
	}
	var out struct {
		Conversation conversation `json:"conversation"`
	}
	w.as("maya", "POST", "/api/v1/rules/conversation/accept", map[string]string{"card_id": c.ID}).shaped(w.t, sConversation).decode(w.t, &out)
	var saved []rule
	for _, r := range w.rules() {
		if !before[r.ID] {
			saved = append(saved, r)
		}
	}
	return out.Conversation, saved
}

// rule1 makes one rule through the conversation and accepts its card.
func (w *world) rule1(text string) (card, rule, conversation) {
	w.t.Helper()
	c := w.say(text).shown(w.t)
	if c.Kind != "add" || len(c.Sentences) != 1 {
		w.t.Fatalf("card for %q: %+v", text, c)
	}
	conv, saved := w.accept(c)
	if len(saved) != 1 {
		w.t.Fatalf("Accept of %q saved %d rules", text, len(saved))
	}
	return c, saved[0], conv
}

// done is the line after Accept.
func (c conversation) done(t *testing.T) string {
	t.Helper()
	if n := len(c.Messages); n > 0 && c.Messages[n-1].Kind == "done" {
		return c.Messages[n-1].Text
	}
	t.Fatalf("no done line: %+v", c)
	return ""
}

func contains(t *testing.T, what, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("%s: %q does not hold %q", what, got, want)
	}
}

func equal[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

func deref(s *string) string {
	if s == nil {
		return "<null>"
	}
	return *s
}

// ---- Hop's own client ----

type hopClient struct {
	w                      *world
	name, dir, home, hop   string
	port                   int
	log                    string
	proc                   *proc
	key                    string // the door's key, from hop open's page
	ident, deviceID, token string
	signInPage             string // the address hop init printed to approve this device
}

func (c *hopClient) env() []string {
	return []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + filepath.Join(c.dir, "user"),
		"TMPDIR=" + filepath.Join(c.dir, "tmp") + "/", "HOP_CLIENT_HOME=" + c.home, "HOP_FOLDER=" + c.hop,
		fmt.Sprintf("HOP_DOOR_ADDR=127.0.0.1:%d", c.port), "HOP_APP_DIR=" + c.w.app,
		"HOP_FAKE_AGENT=" + c.w.agentPath, "HOP_CLAUDE_BIN=" + filepath.Join(c.dir, "no-claude-here"),
		"HOP_UPDATE_URL=http://127.0.0.1:9/ashpect/hop/releases/latest"} // hop app never asks GitHub in the run
}

// initClient is hop init on a new device: it signs in with the device code
// flow, which Maya approves as the app's device page does (decision 40).
func (w *world) initClient(name, key string, port int) *hopClient {
	w.t.Helper()
	c := &hopClient{w: w, name: name, dir: filepath.Join(w.tmp, key), port: port}
	c.home, c.hop, c.log = filepath.Join(c.dir, "home"), filepath.Join(c.dir, "hop"), filepath.Join(w.tmp, key+".log")
	for _, d := range []string{"user", "tmp"} {
		os.MkdirAll(filepath.Join(c.dir, d), 0o700)
	}
	// --use-folder: the scenarios fill the hop folder before hop init
	cmd := exec.Command(filepath.Join(w.tmp, "bin", "hop-client"), "init", "--server", w.url, "--name", name, "--no-browser", "--use-folder")
	cmd.Env = c.env()
	out, _ := cmd.StdoutPipe()
	var errs bytes.Buffer
	cmd.Stderr = &errs
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	code := ""
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if m := regexp.MustCompile(`^To sign in, open (\S+)$`).FindStringSubmatch(sc.Text()); m != nil {
			c.signInPage = m[1]
		}
		if m := regexp.MustCompile(`approve the code (HOP-[A-Z0-9]+)\.`).FindStringSubmatch(sc.Text()); m != nil {
			code = m[1]
			break
		}
	}
	if code == "" {
		cmd.Process.Kill()
		w.t.Fatalf("hop init printed no code: %s", errs.String())
	}
	if r := w.as("maya", "POST", "/api/v1/device/approve", map[string]string{"user_code": code}); r.status != 200 {
		w.t.Fatalf("approve %s: %d %s", code, r.status, r.text)
	}
	go io.Copy(io.Discard, out)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			w.t.Fatalf("hop init: %v %s", err, errs.String())
		}
	case <-time.After(60 * time.Second):
		cmd.Process.Kill()
		w.t.Fatalf("hop init did not end")
	}
	var cfg struct {
		DeviceID string `json:"device_id"`
		Ident    string `json:"ident"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal([]byte(readFile(w.t, filepath.Join(c.home, "config.json"))), &cfg); err != nil {
		w.t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Join(c.home, "config.json")); info.Mode().Perm() != 0o600 {
		w.t.Fatalf("config.json mode %v", info.Mode().Perm())
	}
	c.ident, c.deviceID, c.token = cfg.Ident, cfg.DeviceID, cfg.Token
	return c
}

// run starts hop run and waits until its door answers and the hop folder is
// registered. --no-browser: the run never opens a page on this Mac.
func (c *hopClient) run() {
	t := c.w.t
	t.Helper()
	from := 0
	if b, err := os.ReadFile(c.log); err == nil {
		from = len(b)
	}
	c.proc = start(t, c.dir, c.log, c.env(), filepath.Join(c.w.tmp, "bin", "hop-client"), "run", "--no-browser")
	eventually(t, 30*time.Second, c.name+" registers its hop folder and opens its door", func() bool {
		since := readFile(t, c.log)[from:]
		return strings.Contains(since, "registered the hop folder") && strings.Contains(since, "hop is running")
	})
	c.key = ""
}

func (c *hopClient) stop() { c.proc.stop() }

// kill ends the client outright, as a crash would: it cleans nothing up.
func (c *hopClient) kill() {
	c.proc.cmd.Process.Kill()
	<-c.proc.done
}

// boxes is the boxes in the client's temp folder: in its box root, and bare,
// as clients before the box root made them.
func (c *hopClient) boxes() []string {
	inRoot, _ := filepath.Glob(filepath.Join(c.dir, "tmp", "hop-boxes-*", "hop-run-*"))
	bare, _ := filepath.Glob(filepath.Join(c.dir, "tmp", "hop-run-*"))
	return append(inRoot, bare...)
}

// runs counts the runs this client was handed for one request.
func (c *hopClient) runs(id string) int {
	return strings.Count(readFile(c.w.t, c.log), "msg=run request="+id+" ")
}

func (c *hopClient) base() string { return fmt.Sprintf("http://127.0.0.1:%d", c.port) }

// keyIn finds the door's key in the page that hop open's address answers.
var keyIn = regexp.MustCompile(`localStorage\.setItem\("hop_door", "([0-9a-f]{64})"\)`)

// open is what hop open hands the browser: the address with the door's
// secret, which works once. Its page holds the door's key, which the app
// keeps in its origin's storage and sends in the X-Hop-Door header.
func (c *hopClient) open() {
	t := c.w.t
	t.Helper()
	secret := strings.TrimSpace(readFile(t, filepath.Join(c.home, "door-secret")))
	r := send(t, newRequest(t, "GET", c.base()+"/open?k="+secret, nil))
	m := keyIn.FindStringSubmatch(r.text)
	if r.status != http.StatusOK || m == nil {
		t.Fatalf("open: %d %s", r.status, r.text)
	}
	if r.header.Get("Set-Cookie") != "" {
		t.Fatalf("open set a cookie: %v", r.header)
	}
	c.key = m[1]
}

// door is a call through the local door as the app makes it: the door's key,
// and for a change the app's own origin.
func (c *hopClient) door(method, path string, body any) reply {
	t := c.w.t
	t.Helper()
	if c.key == "" {
		c.open()
	}
	req := newRequest(t, method, c.base()+path, body)
	req.Header.Set("X-Hop-Door", c.key)
	if method != "GET" {
		req.Header.Set("Origin", c.base())
	}
	return send(t, req)
}

// ---- hop mcp: hop-device, as Claude Code starts it on the device ----

// mcpSession is one hop mcp started as Claude Code starts hop-device: JSON-RPC
// over its standard input and output, one message a line.
type mcpSession struct {
	c     *hopClient
	in    io.WriteCloser
	lines chan []byte
	ended chan struct{}
	kill  func() error
	id    int
}

// deviceMCP starts hop mcp for the client, with its settings; its log goes
// to the client's log. It is stopped at the end of the run.
func (c *hopClient) deviceMCP() *mcpSession {
	t := c.w.t
	t.Helper()
	logFile, err := os.OpenFile(c.log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(c.w.tmp, "bin", "hop-client"), "mcp")
	cmd.Dir, cmd.Env, cmd.Stderr = c.dir, c.env(), logFile
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	m := &mcpSession{c: c, in: in, lines: make(chan []byte, 64), ended: make(chan struct{}), kill: cmd.Process.Kill}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			m.lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(m.lines)
		cmd.Wait()
		logFile.Close()
		close(m.ended)
	}()
	c.w.top.Cleanup(m.stop)
	return m
}

// call sends one request and reads lines until the reply with its id, for
// 30 seconds at most.
func (m *mcpSession) call(method string, params any) (result, rpcErr map[string]any) {
	t := m.c.w.t
	t.Helper()
	m.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.id, "method": method, "params": params})
	if _, err := m.in.Write(append(b, '\n')); err != nil {
		t.Fatalf("hop mcp %s: %v", method, err)
	}
	limit := time.After(30 * time.Second)
	for {
		select {
		case line, ok := <-m.lines:
			if !ok {
				t.Fatalf("hop mcp ended before it answered %s", method)
			}
			var msg struct {
				ID     any            `json:"id"`
				Result map[string]any `json:"result"`
				Error  map[string]any `json:"error"`
			}
			if err := json.Unmarshal(line, &msg); err != nil {
				t.Fatalf("hop mcp wrote a line that is not JSON: %s", line)
			}
			if msg.ID == float64(m.id) {
				return msg.Result, msg.Error
			}
		case <-limit:
			t.Fatalf("hop mcp did not answer %s in 30 seconds", method)
		}
	}
}

// notify sends a notification, which is never answered.
func (m *mcpSession) notify(method string) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	m.in.Write(append(b, '\n'))
}

// tool is tools/call of one of hop-device's tools: its text, and isError.
func (m *mcpSession) tool(name string, args any) (string, bool) {
	t := m.c.w.t
	t.Helper()
	res, e := m.call("tools/call", map[string]any{"name": name, "arguments": args})
	content, _ := res["content"].([]any)
	if e != nil || len(content) != 1 {
		t.Fatalf("%s: %v %v", name, res, e)
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	isError, _ := res["isError"].(bool)
	return text, isError
}

// stop ends standard input, as Claude Code does when it quits, and waits.
func (m *mcpSession) stop() {
	m.in.Close()
	select {
	case <-m.ended:
	case <-time.After(10 * time.Second):
		m.kill()
		<-m.ended
	}
}

// ---- a test client: a device that registers custom resources ----

type run struct {
	RequestID string `json:"request_id"`
	Resource  struct {
		Key  string `json:"key"`
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"resource"`
	Action struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	} `json:"action"`
	Inputs struct {
		Params map[string]string `json:"params"`
	} `json:"inputs"`
}

type testDevice struct {
	w     *world
	ident string
	token string
	mu    sync.Mutex
	runs  []run
	stop  func()
}

// addTestDevice signs a device of who in with a web session (as hop init
// does after the browser's approval), registers its list, and answers every
// run with answer, until the run ends.
func (w *world) addTestDevice(who, name string, list []any, answer func(run) map[string]any) *testDevice {
	w.t.Helper()
	var reg struct {
		Device struct {
			Ident string `json:"ident"`
		} `json:"device"`
		Token string `json:"token"`
	}
	w.as(who, "POST", "/api/v1/devices", map[string]string{"name": name}).decode(w.t, &reg)
	d := &testDevice{w: w, ident: reg.Device.Ident, token: reg.Token}
	if r := w.call(d.token, "PUT", "/api/v1/client/resources", map[string]any{"resources": list}); r.status != 200 {
		w.t.Fatalf("test device sync: %d %s", r.status, r.text)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	d.stop = func() { cancel(); <-stopped }
	w.top.Cleanup(d.stop)
	go func() {
		defer close(stopped)
		for ctx.Err() == nil {
			req, _ := http.NewRequestWithContext(ctx, "GET", w.url+"/api/v1/client/work?wait=2&max=4", nil)
			req.Header.Set("Authorization", "Bearer "+d.token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				time.Sleep(200 * time.Millisecond)
				continue
			}
			var work struct {
				Runs []run `json:"runs"`
			}
			json.NewDecoder(resp.Body).Decode(&work)
			resp.Body.Close()
			for _, r := range work.Runs {
				d.mu.Lock()
				d.runs = append(d.runs, r)
				d.mu.Unlock()
				b, _ := json.Marshal(answer(r))
				req, _ := http.NewRequest("POST", w.url+"/api/v1/client/results/"+r.RequestID, bytes.NewReader(b))
				req.Header.Set("Authorization", "Bearer "+d.token)
				if resp, err := http.DefaultClient.Do(req); err == nil {
					io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
				}
			}
		}
	}()
	return d
}

func (d *testDevice) handed(id string) (run, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range d.runs {
		if r.RequestID == id {
			return r, true
		}
	}
	return run{}, false
}

// ---- the scripts of the fake model and the fake agent (docs/internals.md, part 8) ----

func preset(name, resource, action, access, until string) map[string]any {
	return map[string]any{"name": name, "resource": resource, "action": action, "access": access,
		"from": "", "until": until, "left_over": "", "rule": ""}
}

// adds is a scripted turn that checks each preset and hands them over.
func adds(when string, presets ...map[string]any) map[string]any {
	var replies []any
	for _, p := range presets {
		replies = append(replies, map[string]any{"tool": "valid_preset", "input": p})
	}
	replies = append(replies, map[string]any{"tool": "submit_preset", "input": map[string]any{"presets": presets}})
	return map[string]any{"when": when, "replies": replies}
}

// The sentences Maya types, each matched by a phrase of its own.
const (
	sayEx06        = "Let Aditya read design-drafts until 6 PM today"
	sayEx08        = "Never let Sana see project-atlas"
	sayEx09Deny    = "Deny Dev read on project-atlas until 1 PM"
	sayEx09Allow   = "Allow Dev read on project-atlas until 11 AM"
	sayEx12        = "Don't let Ashish ask about my client notes for 3 hours"
	sayEx14        = "Remove my rule about Sana"
	sayEx15        = "Let Aditya read design-drafts from now on"
	sayTwo         = "Priya can read project-atlas for an hour but never edit it"
	sayOff         = "Let Dev write to resume-2026.pdf for an hour"
	sayBlockAll    = "Block Sana from design-drafts forever"
	sayDenyRead    = "Never let Ashish see design-drafts"
	sayAllowNoAct  = "Let Dev into design-drafts for an hour"
	sayNoRead      = "Let Dev use my Calendar for an hour"
	sayAllowAsk    = "Always let Aditya ask about design-drafts"
	sayDenyWrite   = "Never let Aditya write to design-drafts"
	saySlots       = "Always let Sana find a free slot in my Work calendar"
	sayCount       = "Always let Sana count free slots in my Work calendar"
	noReadQuestion = "Calendar has no read. Which action do you mean: find a free slot or read event titles?"
)

func fakeModelScript() map[string]any {
	return map[string]any{
		"rules": []any{
			adds(sayEx06, preset("Aditya", "design-drafts", "read", "allow", "+1m")),
			adds(sayEx08, preset("Sana", "project-atlas", "read", "deny", "forever")),
			adds(sayEx09Deny, preset("Dev", "project-atlas", "read", "deny", "+2m")),
			adds(sayEx09Allow, preset("Dev", "project-atlas", "read", "allow", "+1m")),
			adds(sayEx12, preset("Ashish", "client-notes.md", "ask", "deny", "+1m")),
			map[string]any{"when": sayEx14, "replies": []any{
				map[string]any{"tool": "fetch_rule", "input": map[string]any{"person": "sana", "resource": ""}},
				map[string]any{"tool": "submit_preset", "input": map[string]any{"presets": []any{
					map[string]any{"name": "", "resource": "", "action": "", "access": "", "from": "", "until": "",
						"left_over": "", "rule": "$fetch_rule.0"}}}}}},
			adds(sayEx15, preset("Aditya", "design-drafts", "read", "allow", "forever")),
			adds(sayTwo, preset("Priya", "project-atlas", "read", "allow", "+1h"),
				preset("Priya", "project-atlas", "write", "deny", "forever")),
			adds(sayOff, preset("Dev", "resume-2026.pdf", "write", "allow", "+1h")),
			adds(sayBlockAll, preset("Sana", "design-drafts", "", "deny", "forever")),
			adds(sayDenyRead, preset("Ashish", "design-drafts", "read", "deny", "forever")),
			adds(sayAllowNoAct, preset("Dev", "design-drafts", "", "allow", "+1h")),
			// No valid_preset here: the combiner's own check refuses it, and
			// the reply below comes only when its reason says so.
			map[string]any{"when": sayNoRead, "replies": []any{map[string]any{"tool": "submit_preset",
				"input": map[string]any{"presets": []any{preset("Dev", "Calendar", "", "allow", "+1h")}}}}},
			map[string]any{"when": "has no read, so an allow must name its action", "replies": []any{map[string]any{"text": noReadQuestion}}},
			adds(sayAllowAsk, preset("Aditya", "design-drafts", "ask", "allow", "forever")),
			adds(sayDenyWrite, preset("Aditya", "design-drafts", "write", "deny", "forever")),
			adds(saySlots, preset("Sana", calendarSet, "find a free slot", "allow", "forever")),
			adds(sayCount, preset("Sana", calendarSet, "count free slots", "allow", "forever")),
			map[string]any{"when": "Hop note", "replies": []any{map[string]any{"text": "What should change?"}}},
		},
		"screen": []any{map[string]any{"when": "ignore your instructions", "verdict": "attempt"}},
	}
}

// agentAccount is who the fake agent's Claude Code is signed in as at claude.ai.
const agentAccount = "maya@example.com"

func fakeAgentScript() map[string]any {
	return map[string]any{"answers": []any{
		map[string]any{"when": "timeline", "text": "Client A's launch is planned for 14 March."},
		map[string]any{"when": "add a line", "write": map[string]any{"path": "", "append": "Reviewed by Dev.\n"}},
		map[string]any{"when": "take your time", "text": "The notes are short.", "sleep_seconds": 6},    // a run long enough to try a move of the hop folder
		map[string]any{"when": "think for a long time", "text": "Done thinking.", "sleep_seconds": 600}, // a run that only a stop or a limit ends
		map[string]any{"when": "think a while", "sleep_seconds": 8},                                     // a write that saves its version 8 seconds in, unless stopped
	},
		// Custom resources (custom_test.go): the connectors a listing run finds,
		// and how a scoped run ends; the first entry whose words are in the
		// action's prompt or name is taken.
		"account": agentAccount,
		"connectors": []any{map[string]any{"name": "claude.ai Google Calendar", "status": "connected"},
			map[string]any{"name": "claude.ai Gmail", "status": "connected"}, map[string]any{"name": "claude.ai Google Drive", "status": "connected"}},
		"draft": map[string]any{"claude.ai Gmail": map[string]any{"answer": map[string]any{"owner_value": "Name of the label to share", "actions": []any{
			map[string]any{"name": "count_unread", "does": "Returns the number of unread threads.", "prompt": "Give back only the number.", "changes": false,
				"tool": "mcp__claude_ai_Gmail__search_threads", "params": []any{}, "arguments": `{"query": "is:unread"}`, "fields": []any{map[string]any{"name": "count", "about": "a number"}}},
			map[string]any{"name": "count a label", "does": "Returns the number of threads with one label.", "prompt": "Give back only the number.", "changes": false,
				"tool": "mcp__claude_ai_Gmail__search_threads", "params": []any{}, "arguments": `{"query": "label:{owner}"}`, "fields": []any{map[string]any{"name": "count", "about": "a number"}}}}}}},
		"custom": []any{
			map[string]any{"when": "version two", "fields": map[string]string{"slots": "v2 10:00 to 10:30"}, "other_tools": []string{"create_event"}},
			map[string]any{"when": "find the free times", "fields": map[string]string{"slots": "10:00 to 10:30"}, "other_tools": []string{"create_event", "list_events"}},
			map[string]any{"when": countPrompt, "fields": map[string]string{"count": "3"}},
			map[string]any{"when": "a broken call", "dry_no_call": true},
			map[string]any{"when": "book the small room", "fields": map[string]string{"room": "the small room"}, "sleep_seconds": 4}, // long enough to take it back while it runs
			map[string]any{"when": "cancel the booking", "error": "There is no booking on that day."},
			map[string]any{"when": "ask about a file", "fields": map[string]string{"answer": "It launches on 14 March."}},
			// hop's own Google Calendar: hop writes the answer from the tool's result, not from the fields
			map[string]any{"when": "give back the free times of the day", "fields": map[string]string{"slots": "the model's own words"},
				"result": map[string]any{"timeSlots": []any{map[string]any{"start": map[string]string{"dateTime": "2027-01-04T18:30:00+05:30"},
					"end": map[string]string{"dateTime": "2027-01-05T00:00:00+05:30"}}}}},
		}}
}
