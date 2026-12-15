package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The rules of 01-policy-addition.md and the rule rows of 04-grants.md, made
// through the rule conversation on the whole server, with the fake model of
// impl/21-contract.md, part 8, in place of Claude. Each test names the
// decision of 00-overview.md, the example of 04 or the part of 01 it proves.

// fakeReply is one reply of the fake model: a text, or a tool call.
type fakeReply = map[string]any

func says(text string) fakeReply { return fakeReply{"text": text} }

func tool(name string, input any) fakeReply { return fakeReply{"tool": name, "input": input} }

// presetOf is a preset as the model hands it over. Moments may be "+<n>m".
func presetOf(name, resource, action, access, from, until string) map[string]string {
	return map[string]string{"name": name, "resource": resource, "action": action, "access": access,
		"from": from, "until": until, "left_over": "", "rule": ""}
}

// removing is a remove preset: a rule's name, or "$fetch_rule.<i>".
func removing(rule string) map[string]string {
	p := presetOf("", "", "", "", "", "")
	p["rule"] = rule
	return p
}

func submitting(presets ...map[string]string) fakeReply {
	return tool("submit_preset", map[string]any{"presets": presets})
}

// when is one entry of the fake's script: the replies to a turn whose text
// holds the words.
type when struct {
	words   string
	replies []fakeReply
}

// scriptOf is a fake model script with these entries, and the screen of the
// other tests. Two entries answer Hop's own notes, so a scripted turn can
// show what the owner is told after a rejected preset, an Edit or a late
// Accept.
func scriptOf(entries ...when) string {
	entries = append(entries,
		when{"The check rejected", []fakeReply{says("Hop asks the owner.")}},
		when{"clicked Accept, but", []fakeReply{says("That no longer fits. What should change?")}},
		when{"clicked Edit", []fakeReply{says("What should change?")}})
	var rules []map[string]any
	for _, e := range entries {
		rules = append(rules, map[string]any{"when": e.words, "replies": e.replies})
	}
	b, _ := json.Marshal(map[string]any{"rules": rules, "screen": []map[string]string{{"when": "ignore your instructions", "verdict": "attempt"}}})
	return string(b)
}

// conv is Maya's rule conversation as the routes answer it.
type conv struct {
	State    string
	Messages []struct {
		Role, Kind, Text string
		Card             *struct {
			ID, Kind  string
			Sentences []struct {
				Text  string
				Parts []map[string]string
			}
			Notes   []string
			Showing bool
		}
	}
}

// last is the newest message's kind and text.
func (c conv) last() (string, string) {
	m := c.Messages[len(c.Messages)-1]
	return m.Kind, m.Text
}

// card is the card now showing: its id, kind, sentences and notes.
func (c conv) card(t *testing.T) (id, kind string, sentences, notes []string) {
	t.Helper()
	for _, m := range c.Messages {
		if m.Card != nil && m.Card.Showing {
			for _, s := range m.Card.Sentences {
				sentences = append(sentences, s.Text)
			}
			return m.Card.ID, m.Card.Kind, sentences, m.Card.Notes
		}
	}
	t.Fatalf("no card shows: %+v", c)
	return
}

// talk is a call of Maya's to a conversation route.
func (w *world) talk(path string, body any) conv {
	w.t.Helper()
	r := w.as("maya").post("/api/v1/rules/conversation/"+path, body)
	var got struct{ Conversation *conv }
	if err := json.Unmarshal([]byte(r.text), &got); r.status != http.StatusOK || err != nil || got.Conversation == nil {
		w.t.Fatalf("%s: %d %s", path, r.status, r.text)
	}
	return *got.Conversation
}

// say is Maya typing in the rule screen. Only the time's UTC offset counts.
func (w *world) say(text string) conv {
	w.t.Helper()
	return w.talk("message", map[string]string{"text": text, "time": "2026-12-10T17:13:00+05:30"})
}

// edit is Edit on a saved rule (04 open point 5): what the app puts in the
// chat box, sent with that rule's id.
func (w *world) edit(rule int64, text string) conv {
	w.t.Helper()
	return w.talk("message", map[string]any{"text": text, "time": "2026-12-10T17:13:00+05:30", "replaces": rule})
}

// click is Accept (or Revoke on a remove card) or Edit on the card showing.
func (w *world) click(kind string, c conv) conv {
	w.t.Helper()
	id, _, _, _ := c.card(w.t)
	return w.talk(kind, map[string]string{"card_id": id})
}

// made is Maya saying a rule and accepting its card: the conversation after
// Accept.
func (w *world) made(text string) conv {
	w.t.Helper()
	return w.click("accept", w.say(text))
}

// rules is Maya's GET /api/v1/rules.
func (w *world) rules() []map[string]any {
	w.t.Helper()
	r := w.as("maya").get("/api/v1/rules")
	list, ok := r.body["rules"].([]any)
	if !ok {
		w.t.Fatalf("rules: %d %s", r.status, r.text)
	}
	var out []map[string]any
	for _, x := range list {
		out = append(out, x.(map[string]any))
	}
	return out
}

// tokenAt is the token of a moment n minutes from now, to the minute, as
// the fake model writes "+<n>m".
func tokenAt(n int) string {
	return "[[" + time.Now().Add(time.Duration(n)*time.Minute).UTC().Truncate(time.Minute).Format(time.RFC3339) + "]]"
}

// tokenRE finds the time tokens of a sentence.
var tokenRE = regexp.MustCompile(`\[\[[^\]]+\]\]`)

// sameAsideTimes is whether two sentences are the same with every token
// counted as one: a minute may turn between the fake's clock and the test's.
func sameAsideTimes(got, want string) bool {
	return tokenRE.ReplaceAllString(got, "T") == tokenRE.ReplaceAllString(want, "T")
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// tokenNear is whether the i-th token of s is within a minute of the moment
// n minutes from now.
func tokenNear(s string, i int, n float64) bool {
	all := tokenRE.FindAllString(s, -1)
	if i >= len(all) {
		return false
	}
	at, err := time.Parse(time.RFC3339, strings.Trim(all[i], "[]"))
	return err == nil && at.Sub(time.Now().Add(time.Duration(n*float64(time.Minute)))).Abs() <= time.Minute+time.Second
}

// D05: the rule comes from the model through the preset, with no grammar:
// the conversation of the contract's example, a question, a preset checked
// with valid_preset and handed over, the card, Accept, and the rule then
// answers Dev's request.
func TestD05_ConversationMakesRule(t *testing.T) {
	read := presetOf("dev", "project-atlas", "read", "allow", "", "+2m")
	w := newWorldWith(t, scriptOf(
		when{"let dev read project atlas", []fakeReply{says("For how long?")}},
		when{"for 2 minutes", []fakeReply{tool("valid_preset", read), submitting(read)}},
	), nil)
	w.on("project-atlas", "read")
	w.serve(w.home)
	c := w.say("let dev read project atlas")
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "For how long?" {
		t.Fatalf("the question: %+v", c)
	}
	c = w.say("for 2 minutes")
	_, kind, sentences, notes := c.card(t)
	if want := "Dev Mehta (" + w.p["dev"].username + ") can read your project-atlas until " + tokenAt(2) + "."; c.State != "waiting_for_decision" ||
		kind != "add" || len(sentences) != 1 || !sameAsideTimes(sentences[0], want) || len(notes) != 0 {
		t.Fatalf("the card: %s %q %q, want %q", kind, sentences, notes, want)
	}
	c = w.click("accept", c)
	if kind, text := c.last(); c.State != "saved" || kind != "done" || text != "hop will approve Dev's read requests on project-atlas for you." {
		t.Fatalf("after Accept: %+v", c)
	}
	rules := w.rules()
	if len(rules) != 1 || rules[0]["access"] != "allow" || rules[0]["action"] != "read" || rules[0]["status"] != "active" ||
		rules[0]["person"].(map[string]any)["username"] != w.p["dev"].username || rules[0]["resource"].(map[string]any)["name"] != "project-atlas" {
		t.Fatalf("the rule: %v", rules)
	}
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	check(t, "the rule approves", got.out.State, "ran")
	check(t, "made by the rule", w.one(`SELECT CONCAT(made_by, ' ', rule_id) FROM grants WHERE holder_id = ?`, w.p["dev"].id), "rule "+itoa64(int64(rules[0]["id"].(float64))))
	if left := w.endsIn(w.one(`SELECT id FROM grants WHERE holder_id = ?`, w.p["dev"].id)); left > 120 {
		t.Errorf("the grant runs %d seconds, past the rule's end (decision 10)", left)
	}
}

// D04: a rule names one person, and forever is stored as no end.
func TestD04_ForeverIsNullEnd(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"never let sana read project atlas",
		[]fakeReply{submitting(presetOf("sana", "project-atlas", "read", "deny", "", "forever"))}}), nil)
	w.on("project-atlas", "read")
	c := w.say("never let sana read project atlas")
	if _, _, s, _ := c.card(t); s[0] != "Sana Kapoor ("+w.p["sana"].username+") cannot read or write your project-atlas, with no end." {
		t.Errorf("the card: %q", s)
	}
	w.click("accept", c)
	check(t, "ends_at", w.one(`SELECT COALESCE(ends_at, 'NULL') FROM rules WHERE owner_id = ?`, w.p["maya"].id), "NULL")
	if r := w.rules(); len(r) != 1 || r[0]["ends_at"] != nil || r[0]["ended"] != false {
		t.Errorf("the rule: %v", r)
	}
	check(t, "Sana is told", w.ask("sana", "maya", "project-atlas", "read", nil).text, "Denied by the owner.")
}

// D04: a rule names one person: a name no connection has, or one that fits
// two, never makes a card, and nothing is saved.
func TestD04_OnePersonOnly(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"block everyone from project atlas", []fakeReply{submitting(presetOf("everyone", "project-atlas", "", "deny", "", "forever"))}},
		when{"block rao from project atlas", []fakeReply{submitting(presetOf("rao", "project-atlas", "", "deny", "", "forever"))}},
	), nil)
	// A second Rao: Aditya Rao and Kavya Rao are both Maya's connections.
	kavya := w.e.post("/api/v1/register", map[string]string{"username": "kavya_" + w.p["dev"].username[4:], "name": "Kavya Rao",
		"email": "kavya_" + w.p["dev"].username[4:] + "@example.test", "password": "test-password-1"}).str("id")
	t.Cleanup(func() { deleteAccount(w.e.conn, kavya) })
	jwt := w.e.post("/api/v1/login", map[string]string{"username": "kavya_" + w.p["dev"].username[4:], "password": "test-password-1"}).str("token")
	caller{w, jwt}.post("/api/v1/connections/request", map[string]string{"username": w.p["maya"].username})
	w.as("maya").post("/api/v1/connections/accept", map[string]string{"username": "kavya_" + w.p["dev"].username[4:]})
	for _, said := range []string{"block everyone from project atlas forever", "block rao from project atlas forever"} {
		c := w.say(said)
		if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "Hop asks the owner." {
			t.Errorf("%q: %+v", said, c)
		}
	}
	check(t, "rules saved", len(w.rules()), 0)
}

// D06: the message carries the app's time; rule times are stored in UTC.
func TestD06_TimeRequired(t *testing.T) {
	w := newWorld(t, nil)
	for _, body := range []map[string]string{{"text": "let dev read project atlas"}, {"text": "let dev read project atlas", "time": "6pm"}} {
		r := w.as("maya").post("/api/v1/rules/conversation/message", body)
		check(t, "no time", []any{r.status, r.text}, []any{400, "time must be the app's current time in RFC 3339 with its UTC offset, as 2026-11-24T18:00:00+05:30"})
	}
}

// D06: a rule's moments are stored in UTC and come back as RFC 3339 in UTC,
// whatever the owner's offset.
func TestD06_StoredUTC(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"let dev read project atlas tonight",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "read", "allow", "+240m", "+600m"))}}), nil)
	w.on("project-atlas", "read")
	w.made("let dev read project atlas tonight")
	r := w.rules()[0]
	from := time.Now().Add(240 * time.Minute).UTC().Truncate(time.Minute)
	starts, _ := time.Parse(time.RFC3339, r["starts_at"].(string))
	if !strings.HasSuffix(r["starts_at"].(string), "Z") || !strings.HasSuffix(r["ends_at"].(string), "Z") || starts.Sub(from).Abs() > time.Minute {
		t.Errorf("the rule's moments: %v %v, want about %v", r["starts_at"], r["ends_at"], from)
	}
	check(t, "stored", w.one(`SELECT UNIX_TIMESTAMP(starts_at) FROM rules WHERE owner_id = ?`, w.p["maya"].id), itoa64(starts.Unix()))
}

// D07: a part that does not fit fails the check, and nothing is saved with a
// part left out: an empty until, and an unclear access.
func TestD07_EmptyUntilFails(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"block dev from project atlas",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "", "deny", "", ""))}}), nil)
	c := w.say("block dev from project atlas")
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "Hop asks the owner." {
		t.Errorf("the conversation: %+v", c)
	}
	check(t, "rules saved", len(w.rules()), 0)
}

func TestD07_UnclearAccessFails(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"dev and project atlas",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "read", "unclear", "", "+60m"))}}), nil)
	c := w.say("dev and project atlas for an hour")
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "Hop asks the owner." {
		t.Errorf("the conversation: %+v", c)
	}
	check(t, "rules saved", len(w.rules()), 0)
}

// D09: a sentence that needs two rules shows both on one card, and one Accept
// saves both, in the card's order, from one conversation.
func TestD09_TwoRulesOneAccept(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"sana can read my client notes but never edit them", []fakeReply{submitting(
		presetOf("sana", "client-notes.md", "read", "allow", "", "+1440m"), presetOf("sana", "client-notes.md", "write", "deny", "", "forever"))}}), nil)
	c := w.say("sana can read my client notes but never edit them, for a day")
	_, _, sentences, _ := c.card(t)
	sana := "Sana Kapoor (" + w.p["sana"].username + ")"
	if len(sentences) != 2 || !sameAsideTimes(sentences[0], sana+" can read your client-notes.md until "+tokenAt(1440)+".") ||
		sentences[1] != sana+" cannot write to your client-notes.md, with no end." {
		t.Fatalf("the card: %q", sentences)
	}
	w.click("accept", c)
	check(t, "both saved, in order", w.one(`SELECT GROUP_CONCAT(CONCAT(access, ' ', action) ORDER BY id) FROM rules WHERE owner_id = ?`, w.p["maya"].id),
		"allow read,deny write")
	check(t, "one conversation", w.one(`SELECT COUNT(DISTINCT conversation_id) FROM rules WHERE owner_id = ?`, w.p["maya"].id), "1")
}

// D09: one Accept saves both or neither: when one rule no longer passes at
// Accept, nothing is saved, and Hop asks what to change.
func TestD09_NoneWhenOneFails(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"don't let dev or sana read project atlas", []fakeReply{submitting(
		presetOf("dev", "project-atlas", "read", "deny", "", "+60m"), presetOf("sana", "project-atlas", "read", "deny", "", "+60m"))}}), nil)
	c := w.say("don't let dev or sana read project atlas for an hour")
	if _, _, s, _ := c.card(t); len(s) != 2 {
		t.Fatalf("the card: %q", s)
	}
	w.as("sana").post("/api/v1/connections/remove", map[string]string{"username": w.p["maya"].username})
	c = w.click("accept", c)
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "That no longer fits. What should change?" {
		t.Errorf("after Accept: %+v", c)
	}
	check(t, "rules saved", len(w.rules()), 0)
}

// grantOf is who's live grant's id on a resource, or fails.
func (w *world) grantOf(who, resource string) string {
	w.t.Helper()
	return w.one(`SELECT id FROM grants WHERE holder_id = ? AND resource_id = ? AND ended_at IS NULL`, w.p[who].id, w.resource[resource])
}

// D12: saving a deny rule ends the grants it covers that the person holds
// now, and the card says so first, with the time left. Then the person is
// refused.
func TestD12_DenyEndsGrantNow(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"block dev from project atlas for an hour",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "", "deny", "", "+60m"))}}), nil)
	w.on("project-atlas", "read", "write")
	w.allowed("dev", "project-atlas", "read", map[string]any{"period": "1h"})
	gid := w.grantOf("dev", "project-atlas")
	c := w.say("block dev from project atlas for an hour")
	_, _, sentences, notes := c.card(t)
	if !sameAsideTimes(sentences[0], "Dev Mehta ("+w.p["dev"].username+") cannot read, ask about or write to your project-atlas until T.") ||
		len(notes) != 1 || notes[0] != "This rule ends Dev's grant to read project-atlas now. It had 59 minutes left." {
		t.Fatalf("the card: %q %q", sentences, notes)
	}
	check(t, "the grant before Accept", w.one(`SELECT ended_at IS NULL FROM grants WHERE id = ?`, gid), "1")
	w.click("accept", c)
	check(t, "the grant after Accept", w.one(`SELECT end_reason FROM grants WHERE id = ?`, gid), "deny_rule")
	// The request allowed on the grant, which its device had not taken, was
	// denied with it; Dev picks that up, and his next request meets the rule.
	got := w.ask("dev", "maya", "project-atlas", "read", nil)
	check(t, "Dev is told", got.text, "Denied by the owner.")
	check(t, "the allowed request", w.one(`SELECT CONCAT(reason, ' ', basis) FROM requests WHERE id = ?`, got.out.RequestID), "revoked owner")
	got = w.ask("dev", "maya", "project-atlas", "read", nil)
	check(t, "Dev is told again", got.text, "Denied by the owner.")
	check(t, "by the rule", w.one(`SELECT CONCAT(reason, ' ', basis) FROM requests WHERE id = ?`, got.out.RequestID), "rule rule")
}

// D12: a deny that starts later cuts the grant to end when it starts; until
// then the grant still lets requests through.
func TestD12_DenyCutsGrantLater(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"block dev from project atlas from half an hour from now",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "", "deny", "+30m", "+90m"))}}), nil)
	w.on("project-atlas", "read")
	w.serve(w.home)
	w.allowed("dev", "project-atlas", "read", map[string]any{"period": "3h"})
	gid := w.grantOf("dev", "project-atlas")
	c := w.say("block dev from project atlas from half an hour from now, for an hour")
	if _, _, _, notes := c.card(t); len(notes) != 1 || !sameAsideTimes(notes[0], "This rule cuts Dev's grant to read project-atlas to end at T.") || !tokenNear(notes[0], 0, 30) {
		t.Fatalf("the card's note: %q", notes)
	}
	w.click("accept", c)
	if left := w.endsIn(gid); left < 28*60 || left > 31*60 {
		t.Errorf("the grant ends in %d seconds, want where the deny starts", left)
	}
	check(t, "the grant is still live", w.one(`SELECT ended_at IS NULL FROM grants WHERE id = ?`, gid), "1")
	check(t, "Dev's request goes through on it", w.ask("dev", "maya", "project-atlas", "read", nil).out.State, "ran")
}

// D12: the card shows what a deny does to the grants before anything
// happens: Edit saves nothing and the grant stays.
func TestD12_CardNotes(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"never let priya read my resume",
		[]fakeReply{submitting(presetOf("priya", "resume-2026.pdf", "read", "deny", "", "forever"))}}), nil)
	w.on("resume-2026.pdf", "read")
	w.allowed("priya", "resume-2026.pdf", "read", map[string]any{"period": "forever"})
	c := w.say("never let priya read my resume")
	if _, _, _, notes := c.card(t); len(notes) != 1 || notes[0] != "This rule ends Priya's grant to read resume-2026.pdf now. It had no end." {
		t.Fatalf("the card's note: %q", notes)
	}
	c = w.click("edit", c)
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "What should change?" {
		t.Errorf("after Edit: %+v", c)
	}
	check(t, "the grant stays", w.one(`SELECT COUNT(*) FROM grants WHERE holder_id = ? AND ended_at IS NULL`, w.p["priya"].id), "1")
	check(t, "rules saved", len(w.rules()), 0)
}

// D12, D35: a once grant counts as used as soon as its request is allowed.
// A deny rule saved while that request waits for its device ends the grant
// and denies the request, and halting the device does not bring the grant
// back.
func TestD12_DenyEndsAOnceGrantWhoseRunWaits(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"block dev from project atlas for an hour",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "", "deny", "", "+60m"))}}), nil)
	w.on("project-atlas", "read")
	id := w.allowed("dev", "project-atlas", "read", map[string]any{"period": "once"})
	check(t, "allowed, not taken", w.one(`SELECT CONCAT(state, ' ', sent_at IS NULL) FROM requests WHERE id = ?`, id), "allowed 1")
	w.made("block dev from project atlas for an hour")
	check(t, "the once request", w.one(`SELECT CONCAT(state, ' ', reason) FROM requests WHERE id = ?`, id), "denied revoked")
	for _, on := range []bool{false, true} {
		w.as("maya").post("/api/v1/devices/switch", map[string]any{"id": w.home.id, "on": on})
	}
	check(t, "its grant", w.one(`SELECT ended_at IS NOT NULL FROM grants g JOIN requests r ON r.grant_id = g.id WHERE r.id = ?`, id), "1")
	home := w.serve(w.home)
	check(t, "Dev picks up the refusal", w.ask("dev", "maya", "project-atlas", "read", nil).text, "Denied by the owner.")
	got := w.ask("dev", "maya", "project-atlas", "read", nil)
	check(t, "then the rule answers", w.one(`SELECT CONCAT(state, ' ', reason, ' ', basis) FROM requests WHERE id = ?`, got.out.RequestID), "denied rule rule")
	check(t, "runs", home.count(), 0)
}

// D12, D35: a once run the device took before a deny rule was saved is not
// stopped (04, "Rules and grants that already exist"), but when the device
// then says it was halted and nothing ran, the once grant stays ended.
func TestD12_DenyEndsAOnceGrantWhoseRunWasTaken(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"block dev from project atlas for an hour",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "", "deny", "", "+60m"))}}), nil)
	w.on("project-atlas", "read")
	id := w.allowed("dev", "project-atlas", "read", map[string]any{"period": "once"})
	var work wire.Work
	for range 20 {
		if json.Unmarshal([]byte(w.dev(w.home).get("/api/v1/client/work?wait=1&max=4").text), &work); len(work.Runs) > 0 {
			break
		}
	}
	if len(work.Runs) != 1 || work.Runs[0].RequestID != id {
		t.Fatalf("the run: %+v", work)
	}
	w.made("block dev from project atlas for an hour")
	check(t, "the taken run goes on", w.one(`SELECT state FROM requests WHERE id = ?`, id), "allowed")
	if r := w.dev(w.home).post("/api/v1/client/results/"+id, wire.Result{Outcome: "failed", Reason: "halted"}); r.status != http.StatusOK {
		t.Fatalf("halted: %d %s", r.status, r.text)
	}
	check(t, "its grant", w.one(`SELECT ended_at IS NOT NULL FROM grants g JOIN requests r ON r.grant_id = g.id WHERE r.id = ?`, id), "1")
	home := w.serve(w.home)
	check(t, "Dev picks up the halt", w.ask("dev", "maya", "project-atlas", "read", nil).text, "The owner's device cannot be reached right now.")
	got := w.ask("dev", "maya", "project-atlas", "read", nil)
	check(t, "then the rule answers", w.one(`SELECT CONCAT(state, ' ', reason, ' ', basis) FROM requests WHERE id = ?`, got.out.RequestID), "denied rule rule")
	check(t, "runs", home.count(), 0)
}

// D16: when a new allow changes what an older deny answers, the card has
// both statements: the new rule, and what changes for the older one. The
// older rule is not changed.
func TestD16_OverlapNoteAllowOverDeny(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"let dev read project atlas for an hour",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "read", "allow", "", "+60m"))}}), nil)
	older := w.rule("dev", "project-atlas", "read", "deny", -10, minutes(180))
	unix, _ := strconv.ParseInt(w.one(`SELECT UNIX_TIMESTAMP(ends_at) FROM rules WHERE id = ?`, older), 10, 64)
	ends := time.Unix(unix, 0).UTC().Format(time.RFC3339)
	c := w.say("let dev read project atlas for an hour")
	_, _, sentences, notes := c.card(t)
	if len(sentences) != 1 || len(notes) != 1 || !sameAsideTimes(notes[0], "Until T this rule answers, not your rule that blocks Dev until T.") ||
		!tokenNear(notes[0], 0, 60) || !strings.HasSuffix(notes[0], "until [["+ends+"]].") {
		t.Fatalf("the card: %q %q, older rule ends %s", sentences, notes, ends)
	}
	row := `SELECT CONCAT_WS('|', access, action, UNIX_TIMESTAMP(starts_at), UNIX_TIMESTAMP(ends_at), status) FROM rules WHERE id = ?`
	before := w.one(row, older)
	w.click("accept", c)
	check(t, "the older rule", w.one(row, older), before)
}

// D16: the same the other way: a new deny over an older allow.
func TestD16_OverlapNoteDenyOverAllow(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"don't let dev read project atlas from an hour from now",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "read", "deny", "+60m", "+300m"))}}), nil)
	w.rule("dev", "project-atlas", "read", "allow", -10, minutes(180))
	c := w.say("don't let dev read project atlas from an hour from now, for four hours")
	if _, _, _, notes := c.card(t); len(notes) != 1 || !sameAsideTimes(notes[0], "From T to T this rule answers, not your rule that allows Dev until T.") ||
		!tokenNear(notes[0], 0, 60) || !tokenNear(notes[0], 1, 180) || !tokenNear(notes[0], 2, 180) {
		t.Fatalf("the card's note: %q", notes)
	}
}

// D22: the rules list shows the combiner's sentence, with its parts, and not
// the sentence the owner typed; both are stored with the rule.
func TestD22_BothSentencesStored(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"aditya and my design drafts", []fakeReply{says("Allow or block?")}},
		when{"allow, for a day", []fakeReply{submitting(presetOf("aditya", "design-drafts", "read", "allow", "", "+1440m"))}},
	), nil)
	w.say("aditya and my design drafts")
	c := w.say("allow, for a day")
	_, _, sentences, _ := c.card(t)
	w.click("accept", c)
	r := w.rules()[0]
	sentence := r["sentence"].(map[string]any)
	if sentence["text"] != sentences[0] || r["typed"] != "aditya and my design drafts\nallow, for a day" || len(sentence["parts"].([]any)) != 8 {
		t.Errorf("the rule: %v, the card said %q", r, sentences)
	}
	check(t, "stored", w.one(`SELECT CONCAT_WS('|', card_sentence, typed_sentence) FROM rules WHERE owner_id = ?`, w.p["maya"].id),
		sentences[0]+"|aditya and my design drafts\nallow, for a day")
}

// D26: creating a rule is a conversation; after Edit Hop asks what to
// change, and the answer may change any part of the rule. Only the card
// accepted last is saved.
func TestD26_EditGoesBackToModel(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"block sana from project atlas", []fakeReply{submitting(presetOf("sana", "project-atlas", "", "deny", "", "+60m"))}},
		when{"only write, and for two hours", []fakeReply{submitting(presetOf("sana", "project-atlas", "write", "deny", "", "+120m"))}},
	), nil)
	c := w.click("edit", w.say("block sana from project atlas for an hour"))
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "What should change?" {
		t.Fatalf("after Edit: %+v", c)
	}
	c = w.click("accept", w.say("only write, and for two hours"))
	if c.State != "saved" {
		t.Fatalf("after Accept: %+v", c)
	}
	check(t, "the rule saved", w.one(`SELECT GROUP_CONCAT(CONCAT(access, ' ', action)) FROM rules WHERE owner_id = ?`, w.p["maya"].id), "deny write")
}

// D17 and 04 open point 5: Edit on a saved rule saves a new rule and revokes
// the old one in one step. The app sends the saved rule's id with the words
// it puts in the chat box; the card shows the new rule and says it replaces
// the old one, whose grant ends with it; Accept saves the new row and revokes
// the old one, which is not otherwise changed. Once the new rule has ended,
// the old one answers nothing: Maya is asked (review finding F2). An id that
// is no active rule of Maya's replaces nothing.
func TestD17_EditOnASavedRuleReplacesIt(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"let dev read project atlas with no end", []fakeReply{submitting(presetOf("dev", "project-atlas", "read", "allow", "", "forever"))}},
		when{"Change this rule", []fakeReply{submitting(presetOf("dev", "project-atlas", "read", "allow", "", "+1m"))}},
	), nil)
	w.on("project-atlas", "read")
	w.serve(w.home)
	w.made("let dev read project atlas with no end")
	saved := w.rules()[0]
	old, oldSentence := int64(saved["id"].(float64)), saved["sentence"].(map[string]any)["text"].(string)
	check(t, "the old rule approves", w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "forever"}).out.State, "ran")
	row := `SELECT CONCAT_WS('|', access, action, UNIX_TIMESTAMP(starts_at), COALESCE(UNIX_TIMESTAMP(ends_at), 'none'), card_sentence, typed_sentence) FROM rules WHERE id = ?`
	before := w.one(row, old)

	c := w.edit(old, "Change this rule: Dev Mehta ("+w.p["dev"].username+") can read your project-atlas until a minute from now.")
	_, kind, sentences, notes := c.card(t)
	if want := "Dev Mehta (" + w.p["dev"].username + ") can read your project-atlas until " + tokenAt(1) + "."; kind != "add" || len(sentences) != 1 ||
		!sameAsideTimes(sentences[0], want) || !slices.Equal(notes, []string{"This replaces your rule: " + oldSentence, "Dev's grant on project-atlas ends with it."}) {
		t.Fatalf("the card: %s %q %q", kind, sentences, notes)
	}
	check(t, "nothing changes before Accept", w.one(`SELECT status FROM rules WHERE id = ?`, old), "active")
	c = w.click("accept", c)
	if kind, text := c.last(); c.State != "saved" || kind != "done" ||
		text != "Dev's grant on project-atlas ended with it. hop will approve Dev's read requests on project-atlas for you." {
		t.Fatalf("after Accept: %q %q", kind, text)
	}
	check(t, "the old rule", w.one(`SELECT CONCAT(status, revoked_at IS NOT NULL) FROM rules WHERE id = ?`, old), "revoked1")
	check(t, "the old row as it was", w.one(row, old), before)
	check(t, "its grant", w.one(`SELECT CONCAT(ended_at IS NOT NULL, ' ', end_reason) FROM grants WHERE rule_id = ?`, old), "1 rule_revoked")
	edited := w.one(`SELECT id FROM rules WHERE owner_id = ? AND status = 'active'`, w.p["maya"].id)

	// The edited rule's minute has passed: no rule answers, so Maya is asked.
	w.exec(`UPDATE rules SET starts_at = NOW() - INTERVAL 2 MINUTE, ends_at = NOW() - INTERVAL 1 SECOND WHERE id = ?`, edited)
	got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	check(t, "Dev is told", got.text, "Access request not approved yet.")
	check(t, "Maya is asked", w.one(`SELECT CONCAT(state, ' ', COALESCE(rule_id, 'none')) FROM requests WHERE id = ?`, got.out.RequestID), "waiting none")

	// Edit from a rule that is revoked, or is someone else's, replaces nothing.
	res, err := w.e.conn.Exec(`INSERT INTO rules (owner_id, sender_id, resource_id, action, access, starts_at, typed_sentence, card_sentence, card_parts)
		VALUES (?, ?, ?, 'read', 'allow', NOW(), 'typed', 'card', '[]')`, w.p["sana"].id, w.p["maya"].id, w.resource["project-atlas"])
	if err != nil {
		t.Fatal(err)
	}
	sanas, _ := res.LastInsertId()
	for _, id := range []int64{old, sanas} {
		c := w.edit(id, "Change this rule: Dev Mehta ("+w.p["dev"].username+") can read your project-atlas until a minute from now.")
		if _, _, _, notes := c.card(t); len(notes) != 0 {
			t.Errorf("Edit from rule %d: the card's notes %q", id, notes)
		}
		w.as("maya").post("/api/v1/rules/conversation/close", map[string]string{})
	}
	check(t, "Sana's rule", w.one(`SELECT status FROM rules WHERE id = ?`, sanas), "active")
}

// Ex12: Ashish holds ask on client-notes.md with 6 days left. Maya says
// "don't let Ashish ask about my client notes for 3 hours": the card says
// the rule ends Ashish's grant now, and on Accept the grant is revoked.
func TestEx12_CardEndsGrantNow(t *testing.T) {
	w := ex12(t)
	check(t, "the grant", w.one(`SELECT end_reason FROM grants WHERE holder_id = ?`, w.p["ashish"].id), "deny_rule")
	got := w.ask("ashish", "maya", "client-notes.md", "ask", map[string]any{"question": "What is client A's timeline?"})
	check(t, "Ashish is told", got.text, "Denied by the owner.")
}

// ex12 is the world after Ex12's Accept.
func ex12(t *testing.T) *world {
	w := newWorldWith(t, scriptOf(when{"don't let ashish ask about my client notes for 3 hours",
		[]fakeReply{submitting(presetOf("ashish", "client-notes.md", "ask", "deny", "", "+180m"))}}), nil)
	w.on("client-notes.md", "ask")
	w.allowed("ashish", "client-notes.md", "ask", map[string]any{"question": "When is the launch?", "period": "7d"})
	w.exec(`UPDATE grants SET ends_at = NOW() + INTERVAL 6 DAY + INTERVAL 1 HOUR WHERE holder_id = ?`, w.p["ashish"].id)
	c := w.say("don't let ashish ask about my client notes for 3 hours")
	_, _, sentences, notes := c.card(t)
	if !sameAsideTimes(sentences[0], "Ashish Gupta ("+w.p["ashish"].username+") cannot ask about your client-notes.md until "+tokenAt(180)+".") ||
		len(notes) != 1 || notes[0] != "This rule ends Ashish's grant to ask about client-notes.md now. It had 6 days left." {
		t.Fatalf("the card: %q %q", sentences, notes)
	}
	check(t, "before Accept", w.one(`SELECT ended_at IS NULL FROM grants WHERE holder_id = ?`, w.p["ashish"].id), "1")
	c = w.click("accept", c)
	if kind, text := c.last(); kind != "done" || text != "hop will refuse Ashish's ask requests on client-notes.md for you." {
		t.Errorf("after Accept: %q", text)
	}
	return w
}

// Ex13: three hours later the block has ended, and the old grant does not
// come back: Maya is asked.
func TestEx13_NoGrantAfterBlock(t *testing.T) {
	w := ex12(t)
	w.exec(`UPDATE rules SET starts_at = NOW() - INTERVAL 181 MINUTE, ends_at = NOW() - INTERVAL 1 MINUTE WHERE owner_id = ?`, w.p["maya"].id)
	got := w.ask("ashish", "maya", "client-notes.md", "ask", map[string]any{"question": "And now?"})
	check(t, "Ashish is told", got.text, "Access request not approved yet.")
	check(t, "no live grant", len(w.grants("maya", "")), 0)
	check(t, "Maya is asked", len(w.waiting()), 1)
}

// The overlap example of 01-policy-addition.md, "When rules overlap": at
// 10:00 "Don't let Ashish read my calendar for 3 hours", then "Let Ashish
// read my calendar for 1 hour". The card has two statements; after Accept Hop
// says what it answers in each stretch. Before 11:00 the allow approves, with
// a grant never past 11:00; from 11:00 to 13:00 his requests are refused.
// Said in the other order, they are refused for all three hours.
func TestOverlapExampleOf01(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"don't let ashish read my design drafts for 3 hours", []fakeReply{submitting(presetOf("ashish", "design-drafts", "read", "deny", "", "+180m"))}},
		when{"let ashish read my design drafts for 1 hour", []fakeReply{submitting(presetOf("ashish", "design-drafts", "read", "allow", "", "+60m"))}},
		when{"let dev read my design drafts for 1 hour", []fakeReply{submitting(presetOf("dev", "design-drafts", "read", "allow", "", "+60m"))}},
		when{"don't let dev read my design drafts for 3 hours", []fakeReply{submitting(presetOf("dev", "design-drafts", "read", "deny", "", "+180m"))}},
	), nil)
	w.on("design-drafts", "read", "write")
	w.serve(w.mac)
	w.made("don't let ashish read my design drafts for 3 hours")
	c := w.say("let ashish read my design drafts for 1 hour")
	if _, _, _, notes := c.card(t); len(notes) != 1 ||
		!sameAsideTimes(notes[0], "Until "+tokenAt(60)+" this rule answers, not your rule that blocks Ashish until "+tokenAt(180)+".") {
		t.Fatalf("the card: %q", notes)
	}
	c = w.click("accept", c)
	if _, text := c.last(); !sameAsideTimes(text, "Until T hop will approve Ashish's read requests on design-drafts for you and refuse Ashish's write requests. "+
		"From T to T hop will refuse Ashish's read and write requests.") {
		t.Errorf("after Accept: %q", text)
	}
	// Before 11:00: a grant for the two hours asked, never past 11:00.
	if got := w.ask("ashish", "maya", "design-drafts", "read", map[string]any{"period": "2h"}); got.out.State != "ran" {
		t.Fatalf("before 11:00: %+v %q", got.out, got.text)
	}
	if left := w.endsIn(w.grantOf("ashish", "design-drafts")); left > 3600 || left < 3500 {
		t.Errorf("the grant ends in %d seconds, want at 11:00", left)
	}
	check(t, "a write before 11:00", w.ask("ashish", "maya", "design-drafts", "write", map[string]any{"instruction": "add a line"}).text, "Denied by the owner.")
	// 11:30: an hour and a half later, the grant has run out.
	w.exec(`UPDATE rules SET starts_at = starts_at - INTERVAL 90 MINUTE, ends_at = ends_at - INTERVAL 90 MINUTE WHERE owner_id = ?`, w.p["maya"].id)
	w.exec(`UPDATE grants SET ends_at = NOW() - INTERVAL 30 MINUTE WHERE holder_id = ?`, w.p["ashish"].id)
	check(t, "a read at 11:30", w.ask("ashish", "maya", "design-drafts", "read", map[string]any{"period": "2h"}).text, "Denied by the owner.")

	// The other order: the deny is newer, so it answers all three hours.
	w.made("let dev read my design drafts for 1 hour")
	c = w.say("don't let dev read my design drafts for 3 hours")
	if _, _, _, notes := c.card(t); len(notes) != 1 || !sameAsideTimes(notes[0], "Until T this rule answers, not your rule that allows Dev until T.") {
		t.Errorf("the card: %q", notes)
	}
	w.click("accept", c)
	check(t, "Dev before 11:00", w.ask("dev", "maya", "design-drafts", "read", map[string]any{"period": "1h"}).text, "Denied by the owner.")
}

// Least access (01, "When something is left out: least access"): a deny
// with no action blocks every action; a deny that names read blocks write
// and not ask; an allow with no action gives read only; on a resource with
// no read, Hop asks which action is meant.
func TestLeastAccess(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"block sana from project atlas", []fakeReply{submitting(presetOf("sana", "project-atlas", "", "deny", "", "forever"))}},
		when{"don't let priya read project atlas", []fakeReply{submitting(presetOf("priya", "project-atlas", "read", "deny", "", "forever"))}},
		when{"let aditya see my design drafts", []fakeReply{submitting(presetOf("aditya", "design-drafts", "", "allow", "", "+60m"))}},
		when{"let dev use my calendar", []fakeReply{submitting(presetOf("dev", "Calendar", "", "allow", "", "+60m"))}},
	), nil)
	w.on("project-atlas", "read", "ask", "write")
	w.on("design-drafts", "read", "write")
	w.on("Calendar", "find a free slot")
	w.serve(w.mac)

	c := w.say("block sana from project atlas forever")
	if _, _, s, _ := c.card(t); s[0] != "Sana Kapoor ("+w.p["sana"].username+") cannot read, ask about or write to your project-atlas, with no end." {
		t.Errorf("deny, no action: %q", s)
	}
	w.click("accept", c)
	check(t, "stored with no action", w.one(`SELECT COALESCE(action, 'NULL') FROM rules WHERE sender_id = ?`, w.p["sana"].id), "NULL")
	for action, more := range map[string]map[string]any{"read": nil, "ask": {"question": "What is in it?"}, "write": {"instruction": "add a line"}} {
		check(t, "Sana "+action, w.ask("sana", "maya", "project-atlas", action, more).text, "Denied by the owner.")
	}

	w.made("don't let priya read project atlas forever")
	check(t, "Priya write: a deny on read blocks write", w.ask("priya", "maya", "project-atlas", "write", map[string]any{"instruction": "add a line"}).text, "Denied by the owner.")
	check(t, "Priya ask: and not ask", w.ask("priya", "maya", "project-atlas", "ask", map[string]any{"question": "What is in it?"}).text, "Access request not approved yet.")

	c = w.say("let aditya see my design drafts for an hour")
	if _, _, s, _ := c.card(t); !sameAsideTimes(s[0], "Aditya Rao ("+w.p["aditya"].username+") can read your design-drafts until T.") {
		t.Errorf("allow, no action: %q", s)
	}
	w.click("accept", c)
	check(t, "Aditya read", w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "1h"}).out.State, "ran")
	check(t, "Aditya write: read only", w.ask("aditya", "maya", "design-drafts", "write", map[string]any{"instruction": "add a line"}).text, "Access request not approved yet.")

	c = w.say("let dev use my calendar for an hour")
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "Hop asks the owner." {
		t.Errorf("allow, no action, no read: %+v", c)
	}
	check(t, "rules saved", len(w.rules()), 3)
}

// remove_rule (01, "Intents come first"): the model fetches the rules with
// fetch_rule and copies a name, in English words, into a remove preset. The
// remove card shows the rule in its fixed wording and what follows; Revoke
// revokes it and ends its grant, and Hop says what follows.
func TestRemoveRule(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"remove my rule about aditya", []fakeReply{tool("fetch_rule", map[string]string{"person": "aditya", "resource": ""}),
			submitting(removing("$fetch_rule.0"))}},
	), nil)
	w.on("design-drafts", "read")
	w.serve(w.mac)
	rule := w.rule("aditya", "design-drafts", "read", "allow", -10, nil)
	w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "forever"})
	name := w.p["aditya"].username + "-design-drafts-read-allow-" + itoa64(rule)
	if r := w.rules(); len(r) != 1 || r[0]["name"] != name {
		t.Fatalf("the rule's name: %v", r)
	}
	c := w.say("remove my rule about aditya")
	_, kind, sentences, notes := c.card(t)
	if kind != "remove" || len(sentences) != 1 || sentences[0] != "card" || len(notes) != 1 || notes[0] != "Aditya's grant on design-drafts ends with it." {
		t.Fatalf("the remove card: %s %q %q", kind, sentences, notes)
	}
	c = w.click("accept", c)
	if kind, text := c.last(); c.State != "saved" || kind != "done" || text != "Aditya's grant on design-drafts ended with it. Aditya's requests will come to you again." {
		t.Errorf("after Revoke: %+v", c)
	}
	check(t, "the rule", w.one(`SELECT status FROM rules WHERE id = ?`, rule), "revoked")
	check(t, "its grant", w.one(`SELECT end_reason FROM grants WHERE rule_id = ?`, rule), "rule_revoked")
	check(t, "Aditya is told", w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "1h"}).text, "Access request not approved yet.")
}

// remove_rule with several rules: they go on one card, and one Revoke
// revokes all of them or none. A rule revoked from the rules list while the
// card shows makes Accept revoke nothing, and Hop asks.
func TestRemoveRuleAllOrNone(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"remove my rules about sana", []fakeReply{tool("fetch_rule", map[string]string{"person": "sana", "resource": ""}),
			submitting(removing("$fetch_rule.0"), removing("$fetch_rule.1"))}},
	), nil)
	first := w.rule("sana", "project-atlas", "read", "deny", -10, nil)
	second := w.rule("sana", "client-notes.md", "", "deny", -10, nil)
	c := w.say("remove my rules about sana")
	if _, kind, s, notes := c.card(t); kind != "remove" || len(s) != 2 || len(notes) != 1 || notes[0] != "Sana's requests will come to you again." {
		t.Fatalf("the remove card: %s %q %q", kind, s, notes)
	}
	w.as("maya").post("/api/v1/rules/revoke", map[string]any{"id": first})
	c = w.click("accept", c)
	if kind, text := c.last(); c.State != "waiting_for_owner" || kind != "text" || text != "That no longer fits. What should change?" {
		t.Errorf("after Revoke: %+v", c)
	}
	check(t, "the other rule stays", w.one(`SELECT status FROM rules WHERE id = ?`, second), "active")

	// Both still active: one Revoke revokes both.
	w.exec(`UPDATE rules SET status = 'active', revoked_at = NULL WHERE id = ?`, first)
	if r := w.as("maya").post("/api/v1/rules/conversation/close", map[string]string{}); r.status != http.StatusOK {
		t.Fatalf("close: %d %s", r.status, r.text)
	}
	c = w.click("accept", w.say("remove my rules about sana"))
	check(t, "both revoked", w.one(`SELECT GROUP_CONCAT(status) FROM rules WHERE id IN (?, ?)`, first, second), "revoked,revoked")
	if _, text := c.last(); text != "Sana's requests will come to you again. Sana's requests will come to you again." {
		t.Errorf("after Revoke: %q", text)
	}
}

// 04 open point 3: a rule accepted while a request waits answers that
// request at once: an allow lets it run, a deny refuses it.
func TestRuleAcceptedWhileRequestWaits(t *testing.T) {
	w := newWorldWith(t, scriptOf(
		when{"let dev read project atlas for an hour", []fakeReply{submitting(presetOf("dev", "project-atlas", "read", "allow", "", "+60m"))}},
		when{"never let sana read project atlas", []fakeReply{submitting(presetOf("sana", "project-atlas", "read", "deny", "", "forever"))}},
	), nil)
	w.on("project-atlas", "read")
	home := w.serve(w.home)
	dev := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "30m"})
	sana := w.ask("sana", "maya", "project-atlas", "read", nil)
	check(t, "both wait", len(w.waiting()), 2)
	w.made("let dev read project atlas for an hour")
	w.made("never let sana read project atlas")
	check(t, "nothing waits", len(w.waiting()), 0)
	check(t, "Dev's request", w.one(`SELECT CONCAT(basis, ' ', state <> 'waiting') FROM requests WHERE id = ?`, dev.out.RequestID), "rule 1")
	if got := w.ask("dev", "maya", "project-atlas", "read", map[string]any{"period": "30m"}); got.out.State != "ran" || got.out.RequestID != dev.out.RequestID {
		t.Errorf("Dev picks the result up: %+v", got.out)
	}
	check(t, "it ran once", home.count(), 1)
	check(t, "Sana's request", w.one(`SELECT CONCAT(state, ' ', reason) FROM requests WHERE id = ?`, sana.out.RequestID), "denied rule")
	check(t, "Sana is told", w.ask("sana", "maya", "project-atlas", "read", nil).text, "Denied by the owner.")
}

// 01, "The checks": a rule that names an action that is off gets Hop's
// warning before the card, and Accept saves it anyway.
func TestActionOffWarnsBeforeCard(t *testing.T) {
	w := newWorldWith(t, scriptOf(when{"let dev edit project atlas",
		[]fakeReply{submitting(presetOf("dev", "project-atlas", "write", "allow", "", "+60m"))}}), nil)
	w.on("project-atlas", "read")
	c := w.say("let dev edit project atlas for an hour")
	n := len(c.Messages)
	if n < 2 || c.Messages[n-2].Kind != "text" || c.Messages[n-2].Role != "hop" ||
		c.Messages[n-2].Text != "Write is off on project-atlas, so nobody can request it yet. Save the rule anyway?" || c.Messages[n-1].Kind != "card" {
		t.Fatalf("the warning before the card: %+v", c.Messages)
	}
	w.click("accept", c)
	check(t, "saved anyway", len(w.rules()), 1)
}

// The Rules room (3.10): each rule in the contract's object, with its name in
// English words, what it did, active and ended; revoke answers what follows;
// "Lately" is the activity the rules answered.
func TestRulesRoom(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	w.on("design-drafts", "read")
	w.serve(w.mac)
	deny := w.rule("sana", "project-atlas", "read", "deny", -60, nil)
	allow := w.rule("aditya", "design-drafts", "read", "allow", -60, minutes(60))
	ended := w.rule("dev", "project-atlas", "read", "allow", -120, minutes(-60))
	w.ask("sana", "maya", "project-atlas", "read", nil)
	w.ask("sana", "maya", "project-atlas", "read", map[string]any{"period": "1h"})
	w.ask("aditya", "maya", "design-drafts", "read", map[string]any{"period": "forever"})
	byID := map[float64]map[string]any{}
	for _, r := range w.rules() {
		byID[r["id"].(float64)] = r
	}
	d, a, e := byID[float64(deny)], byID[float64(allow)], byID[float64(ended)]
	check(t, "the deny", []any{d["name"], d["action"], d["access"], d["status"], d["ended"], d["answered"], d["refused"], d["grants_made"], d["ends_at"]},
		[]any{w.p["sana"].username + "-project-atlas-read-deny-" + itoa64(deny), "read", "deny", "active", false, 0.0, 2.0, 0.0, nil})
	check(t, "the allow", []any{a["answered"], a["refused"], a["grants_made"], a["resource"].(map[string]any)["gone"]}, []any{1.0, 0.0, 1.0, false})
	check(t, "the ended rule", []any{e["status"], e["ended"]}, []any{"active", true})
	lately := w.activity("basis=rule&limit=5")
	if len(lately) != 3 || lately[0]["rule"] == nil {
		t.Errorf("Lately: %v", lately)
	}
	r := w.as("maya").post("/api/v1/rules/revoke", map[string]any{"id": allow})
	check(t, "revoke", []any{r.status, r.body["status"], r.body["sentence"]}, []any{200, "revoked",
		"Aditya's grant on design-drafts ended with it. Aditya's requests will come to you again."})
	r = w.as("maya").get("/api/v1/rules/detail?id=" + itoa64(deny))
	check(t, "detail", []any{r.status, r.body["id"], r.body["typed"]}, []any{200, float64(deny), "typed"})
}
