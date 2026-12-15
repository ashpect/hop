package server

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The examples of 04-grants.md, row by row (impl/21-contract.md, 9.3). Maya
// is the owner. project-atlas is a folder on her Home server; the other
// files are on her MacBook. A rule is saved straight into its row, as Accept
// saves it, with times in the past where a row needs them. Ex12 and Ex13 go
// through the rule conversation, in rules_test.go.

// endsIn reads how many seconds from now a grant ends, or -1 for no end.
func (w *world) endsIn(grantID any) int64 {
	w.t.Helper()
	v := w.one(`SELECT UNIX_TIMESTAMP(ends_at) - UNIX_TIMESTAMP(NOW()) FROM grants WHERE id = ?`, grantID)
	if v == "NULL" {
		return -1
	}
	n, _ := strconv.ParseFloat(v, 64)
	return int64(n)
}

// near reports whether got is within two seconds of want.
func near(got, want int64) bool { return got >= want-2 && got <= want+2 }

// Ex01: no rule about Dev and no grant; Dev's agent requests read on
// project-atlas for 1 hour. A grant is requested and Maya is asked.
func TestEx01_WaitsForOwner(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	check(t, "the asker is told", []any{got.text, got.out.State, got.bad}, []any{"Access request not approved yet.", "waiting", false})
	cards := w.waiting()
	if len(cards) != 1 {
		t.Fatalf("Maya's requests: %v", cards)
	}
	c := cards[0]
	check(t, "the card", []any{c["sentence"].(map[string]any)["text"], c["allow_words"], c["time_words"], c["device"].(map[string]any)["name"], c["act_phrase"]},
		[]any{"Dev Mehta's agent is requesting to read project-atlas for 1 hour", "1 hour", "for 1 hour", "Home server", "read"})
}

// Ex02: Maya clicks Allow 1 hour. Dev gets a grant for one hour, the request
// runs on the Home server, and the folder goes back.
func TestEx02_AllowRunsAtOnce(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	home := w.serve(w.home)
	asked := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	r := w.decide(w.as("maya"), asked.out.RequestID, "allow")
	item, _ := r.body["request"].(map[string]any)
	grant, _ := item["grant"].(map[string]any)
	if r.status != http.StatusOK || grant["made_by"] != "owner" || grant["live"] != true || grant["period"] != "span" ||
		item["basis"] != "owner" || (item["state"] != "allowed" && item["state"] != "ran") {
		t.Fatalf("Allow: %d %s", r.status, r.text)
	}
	if left := w.endsIn(grant["id"]); !near(left, 3600) {
		t.Errorf("the grant ends in %d seconds, want an hour", left)
	}
	// The request runs by itself; the asker sends it again to get the result.
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	if got.out.State != "ran" || got.out.Result == nil || got.out.Result.Name != "project-atlas.zip" ||
		!strings.HasPrefix(got.text, "Here is project-atlas.zip. Download it within 1 hour: "+gateBase+"/api/v1/results/") {
		t.Fatalf("the result: %+v %q", got.out, got.text)
	}
	if home.count() != 1 {
		t.Errorf("runs on the Home server: %d", home.count())
	}
	link := strings.TrimPrefix(got.out.Result.URL, gateBase)
	resp, err := http.Get(w.e.url + link)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "PK the bytes of project-atlas.zip" ||
		resp.Header.Get("Content-Disposition") != `attachment; filename="project-atlas.zip"` || resp.Header.Get("Content-Type") != "application/zip" {
		t.Errorf("the download: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if resp, _ := http.Get(w.e.url + "/api/v1/results/" + strings.Repeat("0", 64)); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a wrong link: %d", resp.StatusCode)
	}
}

// Ex03: the same grant, 30 minutes later; Dev requests read again, naming no
// end. It goes through on the grant: no new grant is made, Maya is not asked.
func TestEx03_ThroughOnGrant(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	w.serve(w.home)
	asked := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	w.decide(w.as("maya"), asked.out.RequestID, "allow")
	w.ask("dev", "maya", "project-atlas", "read", nil) // picks the result up
	w.exec(`UPDATE grants SET created_at = NOW() - INTERVAL 30 MINUTE, ends_at = NOW() + INTERVAL 30 MINUTE WHERE holder_id = ?`, w.p["dev"].id)
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "forever"})
	if got.out.State != "ran" || got.out.Result.Name != "project-atlas.zip" {
		t.Fatalf("through on the grant: %+v", got.out)
	}
	check(t, "grants of Dev", w.one(`SELECT COUNT(*) FROM grants WHERE holder_id = ?`, w.p["dev"].id), "1")
	check(t, "Maya's requests", len(w.waiting()), 0)
	items := w.activity("side=in&basis=grant")
	if len(items) != 1 || items[0]["grant"].(map[string]any)["period"] != "span" {
		t.Errorf("the request on the grant: %v", items)
	}
}

// Ex04: two hours after the grant was made, Dev requests read again. The
// grant has ended, a grant is requested, and Maya is asked again.
func TestEx04_EndedGrantAsksAgain(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	w.serve(w.home)
	asked := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	w.decide(w.as("maya"), asked.out.RequestID, "allow")
	w.ask("dev", "maya", "project-atlas", "read", nil)
	w.exec(`UPDATE grants SET created_at = NOW() - INTERVAL 2 HOUR, ends_at = NOW() - INTERVAL 1 HOUR WHERE holder_id = ?`, w.p["dev"].id)
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	check(t, "Dev is told", got.text, "Access request not approved yet.")
	check(t, "Maya's requests", len(w.waiting()), 1)
}

// Ex05: no rule about Priya and no grant. Priya's agent requests read on
// resume-2026.pdf, once. Maya clicks Allow once: a grant for one run is made
// and used up, and the next request finds no grant and asks Maya again.
func TestEx05_OnceUsedUp(t *testing.T) {
	w := newWorld(t, nil)
	w.on("resume-2026.pdf", "read")
	mac := w.serve(w.mac)
	asked := w.ask("priya", "maya", "resume-2026.pdf", "read", map[string]any{"period": "once"})
	if c := w.waiting(); len(c) != 1 || c[0]["allow_words"] != "once" || c[0]["sentence"].(map[string]any)["text"] != "Priya Nair's agent is requesting to read resume-2026.pdf once" {
		t.Fatalf("the card: %v", c)
	}
	w.decide(w.as("maya"), asked.out.RequestID, "allow")
	if got := w.ask("priya", "maya", "resume-2026.pdf", "read", nil); got.out.State != "ran" || got.out.Result.Name != "resume-2026.pdf" {
		t.Fatalf("the one run: %+v", got.out)
	}
	check(t, "the once grant is used up", w.one(`SELECT used_at IS NOT NULL FROM grants WHERE holder_id = ?`, w.p["priya"].id), "1")
	got := w.ask("priya", "maya", "resume-2026.pdf", "read", map[string]any{"period": "once"})
	check(t, "the next request", got.text, "Access request not approved yet.")
	check(t, "runs", mac.count(), 1)
}

// Ex06: rule: Aditya can read design-drafts until 6 PM. He requests read at
// 5 PM and names 2 hours: the rule approves, and his grant ends at 6 PM.
func TestEx06_GrantUntilRuleEnd(t *testing.T) {
	w := newWorld(t, nil)
	w.on("design-drafts", "read")
	w.serve(w.mac)
	rule := w.rule("aditya", "design-drafts", "read", "allow", -60, minutes(60))
	got := w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "2h"})
	if got.out.State != "ran" {
		t.Fatalf("the rule approves: %+v %q", got.out, got.text)
	}
	gid := w.one(`SELECT id FROM grants WHERE holder_id = ?`, w.p["aditya"].id)
	if left := w.endsIn(gid); !near(left, 3600) {
		t.Errorf("the grant ends in %d seconds, want at the rule's end", left)
	}
	check(t, "made by the rule", w.one(`SELECT CONCAT(made_by, ' ', rule_id) FROM grants WHERE id = ?`, gid), "rule "+strconv.FormatInt(rule, 10))
}

// Ex07: the same rule at 7 PM: it has ended, and Maya is asked.
func TestEx07_EndedRuleAsks(t *testing.T) {
	w := newWorld(t, nil)
	w.on("design-drafts", "read")
	w.rule("aditya", "design-drafts", "read", "allow", -180, minutes(-60))
	got := w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "2h"})
	check(t, "Aditya is told", got.text, "Access request not approved yet.")
}

// Ex08: rule: Sana cannot read or write project-atlas, with no end. Sana
// requests read: refused with "Denied by the owner.", and logged.
func TestEx08_DenyRuleRefuses(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read", "write")
	rule := w.rule("sana", "project-atlas", "read", "deny", -60, nil)
	got := w.ask("sana", "maya", "project-atlas", "read", nil)
	check(t, "Sana is told", []any{got.text, got.out.State}, []any{"Denied by the owner.", "denied"})
	got = w.ask("sana", "maya", "project-atlas", "write", map[string]any{"instruction": "add a line"})
	check(t, "a write: a deny on read blocks write", got.text, "Denied by the owner.")
	items := w.activity("side=in&basis=rule&state=denied")
	read := items[0]
	if len(items) == 2 && read["action"] != "read" {
		read = items[1]
	}
	if len(items) != 2 || read["line"].(map[string]any)["text"] != "Your rule denied Sana Kapoor read on project-atlas" ||
		read["rule"].(map[string]any)["id"] != float64(rule) || read["told"] != "Denied by the owner." {
		t.Errorf("the log: %v", items)
	}
	check(t, "Maya is not asked", len(w.waiting()), 0)
}

// Ex09: Maya said "deny Dev read on project-atlas until 1 PM", then "allow
// Dev read on project-atlas until 11 AM". Dev requests read at 10:30 AM and
// names 2 hours: the newer rule approves, and the grant ends at 11 AM.
func TestEx09_NewerAllowWins(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	w.serve(w.home)
	w.rule("dev", "project-atlas", "read", "deny", -30, minutes(150))
	allow := w.rule("dev", "project-atlas", "read", "allow", -30, minutes(30))
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "2h"})
	if got.out.State != "ran" {
		t.Fatalf("the newer rule approves: %+v %q", got.out, got.text)
	}
	gid := w.one(`SELECT id FROM grants WHERE holder_id = ?`, w.p["dev"].id)
	if left := w.endsIn(gid); !near(left, 1800) {
		t.Errorf("the grant ends in %d seconds, want at 11 AM, 30 minutes on", left)
	}
	check(t, "the rule", w.one(`SELECT rule_id FROM grants WHERE id = ?`, gid), strconv.FormatInt(allow, 10))
}

// Ex10: the same two rules, at 11:30 AM: the older rule answers. Refused,
// and logged.
func TestEx10_OlderDenyAnswersAfter(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	deny := w.rule("dev", "project-atlas", "read", "deny", -60, minutes(90))
	w.rule("dev", "project-atlas", "read", "allow", -60, minutes(-30))
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "2h"})
	check(t, "Dev is told", got.text, "Denied by the owner.")
	items := w.activity("side=in")
	if len(items) != 1 || items[0]["rule"].(map[string]any)["id"] != float64(deny) {
		t.Errorf("the log: %v", items)
	}
}

// Ex11: Ashish holds ask on client-notes.md with 6 days left. His agent sends
// "What is client A's timeline?": it runs on the MacBook, only the answer
// goes back, and it is logged as the 4th of 10 questions this week.
func TestEx11_QuestionNumbered(t *testing.T) {
	w := newWorld(t, nil)
	w.on("client-notes.md", "ask")
	w.serve(w.mac)
	asked := w.ask("ashish", "maya", "client-notes.md", "ask", map[string]any{"question": "What is in the notes?", "period": "7d"})
	w.decide(w.as("maya"), asked.out.RequestID, "allow")
	w.ask("ashish", "maya", "client-notes.md", "ask", map[string]any{"question": "What is in the notes?"})
	for _, q := range []string{"Who is client A?", "When was the last call?"} {
		w.ask("ashish", "maya", "client-notes.md", "ask", map[string]any{"question": q})
	}
	w.exec(`UPDATE grants SET ends_at = NOW() + INTERVAL 6 DAY WHERE holder_id = ?`, w.p["ashish"].id)
	got := w.ask("ashish", "maya", "client-notes.md", "ask", map[string]any{"question": "What is client A's timeline?"})
	if got.out.State != "ran" || got.text != "Client A's launch is planned for 14 March." || got.out.Result.Kind != "text" || got.out.Result.Name != "" {
		t.Fatalf("only the answer goes back: %+v %q", got.out, got.text)
	}
	items := w.activity("side=in&id=" + got.out.RequestID)
	if len(items) != 1 || items[0]["question_no"] != float64(4) || items[0]["budget"] != float64(10) ||
		items[0]["inputs"].(map[string]any)["question"] != "What is client A's timeline?" ||
		items[0]["result"].(map[string]any)["text"] != "Client A's launch is planned for 14 March." {
		t.Errorf("the log: %v", items)
	}
}

// Ex14: Maya revokes the "deny Sana" rule. Sana requests read on
// project-atlas: Maya is asked.
func TestEx14_RevokedDenyAsks(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	rule := w.rule("sana", "project-atlas", "read", "deny", -60, nil)
	if r := w.as("maya").post("/api/v1/rules/revoke", map[string]any{"id": rule}); r.status != http.StatusOK || r.body["status"] != "revoked" {
		t.Fatalf("revoke: %d %s", r.status, r.text)
	}
	got := w.ask("sana", "maya", "project-atlas", "read", nil)
	check(t, "Sana is told", got.text, "Access request not approved yet.")
}

// Ex15: Maya revokes the "allow Aditya" rule at 5:30 PM. Aditya requests
// read at 5:45 PM: his grant ended with the rule, and Maya is asked.
func TestEx15_RevokedAllowEndsGrant(t *testing.T) {
	w := newWorld(t, nil)
	w.on("design-drafts", "read")
	w.serve(w.mac)
	rule := w.rule("aditya", "design-drafts", "read", "allow", -60, minutes(30))
	if got := w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "1h"}); got.out.State != "ran" {
		t.Fatalf("the rule approves: %+v", got.out)
	}
	w.as("maya").post("/api/v1/rules/revoke", map[string]any{"id": rule})
	check(t, "the grant's end", w.one(`SELECT end_reason FROM grants WHERE holder_id = ?`, w.p["aditya"].id), "rule_revoked")
	got := w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "1h"})
	check(t, "Aditya is told", got.text, "Access request not approved yet.")
}

// Ex16: the Home server is switched off. Dev holds no grant; he requests
// read on project-atlas, and Maya clicks Allow on her MacBook. The grant is
// made, nothing runs, and Dev's agent is told the device cannot be reached.
func TestEx16_AllowOnOtherDeviceUnreachable(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	home := w.serve(w.home)
	w.as("maya").post("/api/v1/devices/switch", map[string]any{"id": w.home.id, "on": false})
	asked := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	r := w.decide(w.dev(w.mac), asked.out.RequestID, "allow")
	item, _ := r.body["request"].(map[string]any)
	if r.status != http.StatusOK || item["state"] != "failed" || item["reason"] != "unreachable" ||
		item["grant"].(map[string]any)["live"] != true || item["told"] != "The owner's device cannot be reached right now." {
		t.Fatalf("Allow on the MacBook: %d %s", r.status, r.text)
	}
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	check(t, "Dev is told", []any{got.text, got.out.State}, []any{"The owner's device cannot be reached right now.", "failed"})
	time.Sleep(1500 * time.Millisecond) // a poll or two of the Home server
	check(t, "nothing ran", home.count(), 0)
	check(t, "the grant stays", len(w.grants("maya", "side=given")), 1)
}

// Ex17: someone who is not Maya's connection sends a request: "You are not
// connected to this person." Maya is not asked.
func TestEx17_NotConnected(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	got := w.ask("zed", "maya", "project-atlas", "read", nil)
	check(t, "Zed is told", []any{got.text, got.out.State, got.bad}, []any{"You are not connected to this person.", "denied", false})
	check(t, "Maya's requests", len(w.waiting()), 0)
	check(t, "Maya's log", len(w.activity("side=in")), 0)
}
