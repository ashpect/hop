package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// A change of a custom resource. What was given on an action holds while its
// call is the same; one that calls something else starts anew, and the
// owner's page says so before the approval, by the same comparison.

const (
	dinnerKey     = ".custom-5f2c9a1b7e30"
	actionChanged = "This action has changed since you asked. Look at hop_offers again, then send a new request."
	// Said while hop_offers still lists the old action: the device has not the change yet.
	actionChanging = "The owner has changed this action, and their device does not have the change yet. Try again later."
)

// dinner is an action that needs nothing.
func dinner(tool, args string) wire.ProposalAction {
	return wire.ProposalAction{Name: "book dinner", Prompt: "Do it. Never give back private notes.", Changes: true, Tool: tool,
		Arguments: json.RawMessage(args), Needs: wire.Needs{Kind: "nothing"},
		Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "yes or no"}}}}
}

// approved proposes a draft on the MacBook, gives what its page says while it
// waits (the notes, and the actions by name), and approves it.
func (w *world) approved(in wire.ProposalIn) (notes any, actions map[string]map[string]any) {
	w.t.Helper()
	w.propose(w.mac, in)
	r := w.as("maya").get("/api/v1/proposals/detail?id=" + in.ID)
	actions = map[string]map[string]any{}
	for _, a := range r.body["actions"].([]any) {
		actions[a.(map[string]any)["name"].(string)] = a.(map[string]any)
	}
	w.decideProposal(w.as("maya"), in.ID, "approve")
	return r.body["notes"], actions
}

// ruleState is a rule's status and sentence.
func (w *world) ruleState(id int64) []any {
	w.t.Helper()
	for _, r := range w.rules() {
		if int64(r["id"].(float64)) == id {
			return []any{r["status"], r["sentence"].(map[string]any)["text"]}
		}
	}
	w.t.Fatalf("no rule %d", id)
	return nil
}

// worded gives a saved rule the sentence and parts of its card.
func (w *world) worded(id int64, before, resource string) int64 {
	w.t.Helper()
	parts := mustJSON([]map[string]string{{"t": before + " your "}, {"t": resource, "m": "res"}, {"t": ", with no end."}})
	w.exec(`UPDATE rules SET card_sentence = ?, card_parts = ? WHERE id = ?`, before+" your "+resource+", with no end.", parts, id)
	return id
}

// B1, Bx1: another tool of another server under the same name.
func TestChange_AnotherCallStartsAnew(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`), freeSlot())
	w.approved(add)
	w.register(registered(add))
	dev := w.allowed("dev", "Dinner", "book dinner", map[string]any{"period": "7d"})
	run := w.claim(w.mac)
	check(t, "the run names the definition it was let through for", run.Resource.Proposal, add.ID)
	w.post(w.mac, dev, answer(run))
	w.taskGet("dev", dev)
	w.allowed("ashish", "Dinner", "find a free slot", map[string]any{"period": "7d", "params": map[string]string{"day": inDays(1), "length": "30"}})
	notTaken := w.allowed("ashish", "Dinner", "book dinner", map[string]any{"period": "7d"})
	allow, block := w.rule("sana", "Dinner", "book dinner", "allow", -60, nil), w.rule("aditya", "Dinner", "book dinner", "deny", -60, nil)
	other := w.rule("sana", "Dinner", "find a free slot", "allow", -60, nil)
	waits := w.taskOf("priya", "maya", "Dinner", "book dinner", nil)

	change := draft("change", dinnerKey, "Dinner", dinner("send_message", `{"to": "boss"}`), freeSlot())
	change.Server.Name = "claude.ai WhatsApp"
	notes, actions := w.approved(change)
	check(t, "the notes", notes, []any{"Dinner keeps working as it is until you approve.",
		"book dinner does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays.",
		"find a free slot does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays."})
	check(t, "what changed", []any{actions["book dinner"]["changed"], actions["book dinner"]["anew"], actions["find a free slot"]["changed"]}, []any{
		[]any{"Calls send_message in WhatsApp. Before: create_event in Google Calendar.", `In the call, to is "boss". Before: "mom".`}, true,
		[]any{"Calls suggest_time in WhatsApp. Before: suggest_time in Google Calendar."}})
	check(t, "nothing ends before the device has it", len(w.grants("maya", "")), 3)
	w.register(registered(change))

	check(t, "the grants", len(w.grants("maya", "")), 0)
	for id, want := range map[int64]string{allow: "revoked", other: "revoked", block: "active"} {
		check(t, "a rule", w.ruleState(id)[0], want)
	}
	check(t, "the request that waited, and the one its device had not taken", []any{w.row(waits), w.row(notTaken)},
		[]any{"denied changed untold -", "denied changed untold -"})
	text, out := ending(t, w.taskGet("priya", waits))
	check(t, "told", []any{text, out["state"]}, []any{actionChanged, "denied"})
	check(t, "Home", len(w.waiting()), 0)
	for who, want := range map[string]string{"dev": "waiting", "sana": "waiting", "aditya": "denied"} {
		check(t, who+" asks", w.ask(who, "maya", "Dinner", "book dinner", nil).out.State, want)
	}
	check(t, "answered: no line of a change any more", w.as("maya").get("/api/v1/proposals/detail?id=" + change.ID).body["actions"].([]any)[0].(map[string]any)["anew"], nil)
}

// B2: the same call with another prompt and other fields keeps what was given,
// and the page says what changed.
func TestChange_TheSameCallKeepsWhatWasGiven(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(add)
	w.register(registered(add))
	id := w.allowed("dev", "Dinner", "book dinner", map[string]any{"period": "7d"})
	rule := w.rule("sana", "Dinner", "book dinner", "allow", -60, nil)
	waits := w.taskOf("priya", "maya", "Dinner", "book dinner", nil)
	change := draft("change", dinnerKey, "Dinner", dinner("create_event", `{ "to":"mom" }`))
	change.Actions[0].Prompt, change.Actions[0].Changes = "Do it.", false
	change.Actions[0].Gives.Fields[0].Name = "booked"
	notes, actions := w.approved(change)
	check(t, "the notes", notes, []any{"Dinner keeps working as it is until you approve.", "Every grant and rule on book dinner stays."})
	check(t, "what changed", []any{actions["book dinner"]["changed"], actions["book dinner"]["anew"]}, []any{[]any{
		"Comes back: booked: yes or no. Before: slots: yes or no.", "It no longer says that it changes something.",
		"Gone from the prompt: “Never give back private notes.”"}, nil})
	w.register(registered(change))
	check(t, "what was given", []any{len(w.grants("maya", "")), w.ruleState(rule)[0], w.row(waits), w.row(id)},
		[]any{1, "active", "waiting - untold -", "allowed - untold -"})
	check(t, "the run is of the new definition", w.claim(w.mac).Resource.Proposal, change.ID)
}

// F-D: from the approval on, a call the change no longer makes does not go
// out, though the device registers the change only later: not one let through
// before and not taken yet, and not a new one, the owner's own neither.
// Nothing is used up. An action whose call is the same goes on.
func TestChange_FromTheApprovalOnTheOldCallDoesNotGoOut(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`), freeSlot(), bookSlot(true))
	w.approved(add)
	w.register(registered(add))
	day := func(n int) map[string]any {
		return map[string]any{"period": "7d", "params": map[string]string{"day": inDays(n), "length": "30"}}
	}
	taken := w.allowed("dev", "Dinner", "book dinner", map[string]any{"period": "7d"})
	run := w.claim(w.mac)
	once := w.allowed("ashish", "Dinner", "book dinner", nil)
	dropped := w.allowed("sana", "Dinner", "book a slot", map[string]any{"period": "7d"})
	same := w.allowed("ashish", "Dinner", "find a free slot", day(1))
	waits := w.taskOf("priya", "maya", "Dinner", "book dinner", nil)

	change := draft("change", dinnerKey, "Dinner", dinner("send_message", `{"to": "boss"}`), freeSlot())
	w.approved(change)
	check(t, "at the approval", []any{w.row(taken), w.row(once), w.row(dropped), w.row(same), w.row(waits)},
		[]any{"allowed changed told -", "denied changed untold -", "denied changed untold -", "allowed - untold -", "denied changed untold -"})
	check(t, "nothing is used up", []any{w.onceRun(once), len(w.grants("maya", ""))}, []any{"back", 4})
	check(t, "the owner reads why", w.ended(once), []any{"denied", "changed", actionChanged, false, "MacBook had not taken the change you approved yet."})
	check(t, "and not that she denied it", w.activity("side=in&id=" + once)[0]["line"].(map[string]any)["text"], "Ashish Gupta's agent asked to book dinner on your Dinner")
	text, _ := ending(t, w.taskGet("priya", waits))
	check(t, "the one that waited is told", text, actionChanged)
	w.taskGet("ashish", once)
	w.taskGet("sana", dropped)
	for who, action := range map[string]string{"ashish": "book dinner", "maya": "book dinner", "sana": "book a slot"} {
		got := w.ask(who, "maya", "Dinner", action, nil)
		check(t, who+" asks now", []any{got.text, got.out.State, w.row(got.out.RequestID)}, []any{actionChanging, "denied", "denied changing told -"})
	}
	for _, id := range []string{same, ""} {
		if id == "" {
			id = w.taskOf("ashish", "maya", "Dinner", "find a free slot", day(2))
		}
		got := w.claim(w.mac)
		check(t, "the same call goes on", []any{got.RequestID, got.Resource.Proposal}, []any{id, add.ID})
		w.post(w.mac, id, answer(got))
	}
	check(t, "and nothing else goes out", w.dev(w.mac).get("/api/v1/client/work?wait=0&max=4").body["runs"], []any{})
	check(t, "the run it had taken", []any{w.post(w.mac, taken, answer(run)).status, w.row(taken)}, []any{200, "ran changed told -"})

	w.register(registered(change))
	check(t, "registered: the grants left", len(w.grants("maya", "")), 1)
	check(t, "registered: Dev asks", w.ask("dev", "maya", "Dinner", "book dinner", nil).out.State, "waiting")
}

// PEN14: from the approval on, what the old call gave stays with the owner too:
// a result nobody fetched, and that of a run that goes on, which is still checked
// by what the old call gives. The owner's own comes back to them, and so does
// what a call gave that stays the same, until the device takes the owner's picks.
func TestChange_FromTheApprovalOnWhatTheOldCallGaveIsHeldBack(t *testing.T) {
	w := newWorld(t, nil)
	drops := bookSlot(true)
	drops.Gives.Fields[0].Name = "slots" // what answer hands in
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`), freeSlot(), drops)
	w.approved(add)
	w.register(registered(add))
	week := map[string]any{"period": "7d"}
	day := func(n int) map[string]any {
		return map[string]any{"period": "7d", "params": map[string]string{"day": inDays(n), "length": "30"}}
	}
	ran := w.ranUnfetched("dev", "Dinner", "book dinner", week, w.mac)
	once := w.ranUnfetched("ashish", "Dinner", "book dinner", nil, w.mac)
	own := w.ranUnfetched("maya", "Dinner", "book dinner", nil, w.mac)
	dropped := w.ranUnfetched("sana", "Dinner", "book a slot", week, w.mac)
	same, unpicked := w.ranUnfetched("dev", "Dinner", "find a free slot", day(1), w.mac), w.ranUnfetched("dev", "Dinner", "find a free slot", day(2), w.mac)
	goesOn := w.taken("priya", "Dinner", "book dinner", week, w.mac)
	rows := func() (out []string) {
		for _, id := range []string{ran, once, own, dropped, same, unpicked, goesOn.RequestID} {
			out = append(out, w.row(id))
		}
		return out
	}
	before := []string{"ran - untold -", "ran - untold -", "ran - untold -", "ran - untold -", "ran - untold -", "ran - untold -", "allowed - untold -"}

	book := dinner("send_message", `{"to": "boss"}`)
	book.Gives.Fields[0].Name = "sent"
	declined, change := draft("change", dinnerKey, "Dinner", book), draft("change", dinnerKey, "Dinner", book, freeSlot())
	w.propose(w.mac, declined)
	w.decideProposal(w.as("maya"), declined.ID, "deny")
	w.propose(w.mac, change)
	check(t, "one declined, and one that waits", rows(), before)
	w.decideProposal(w.as("maya"), change.ID, "approve", "book dinner")
	check(t, "at the approval", rows(), []string{"ran changed told -", "ran changed told -", "ran - untold -", "ran changed told -", "ran - untold -", "ran - untold -", "allowed changed told -"})
	check(t, "the once grant", w.onceRun(once), "used")

	check(t, "the new call's fields", w.post(w.mac, goesOn.RequestID, wire.Result{Outcome: "ran", Kind: "fields", Fields: map[string]string{"sent": "yes"}}).status, 400)
	check(t, "the run finishes", []any{w.post(w.mac, goesOn.RequestID, answer(goesOn)).status, w.row(goesOn.RequestID)}, []any{200, "ran changed told -"})
	for id, who := range map[string]string{ran: "dev", once: "ashish", dropped: "sana", goesOn.RequestID: "priya"} {
		text, out := ending(t, w.taskGet(who, id))
		check(t, who+" is told", []any{text, out["state"]}, []any{actionChanged, "denied"})
	}
	for id, who := range map[string]string{own: "maya", same: "dev"} {
		_, out := ending(t, w.taskGet(who, id))
		check(t, "handed over", out["state"], "ran")
	}
	check(t, "Maya's Activity", []any{w.ended(goesOn.RequestID), w.activity("side=in&id=" + goesOn.RequestID)[0]["result"]}, []any{
		[]any{"ran", "changed", actionChanged, true, nil}, map[string]any{"kind": "fields", "fields": map[string]any{"slots": "11:00 to 12:30, 16:00 to 17:00"}}})
	out := w.outOf("priya", goesOn.RequestID)
	check(t, "Priya's Activity", []any{out["state"], out["result"], out["told"]}, []any{"failed", nil, actionChanged})
	check(t, "the same request again is a new one", w.ask("dev", "maya", "Dinner", "book dinner", week).text, actionChanging)

	w.register(registered(change))
	check(t, "registered: what was not picked is off", rows(), []string{"ran changed told -", "ran changed told -", "ran - told -", "ran changed told -", "ran - told -", "ran action_off told -", "ran changed told -"})
}

// PEN14: a change that another one replaces before the device took it. What was
// held back stays so, and what runs after an approval that makes the old call
// again goes out, unless the device takes the one between after all.
func TestChange_HeldBackStaysSoWhenTheChangeIsReplaced(t *testing.T) {
	w := newWorld(t, nil)
	change := func(kind, to string) wire.ProposalIn {
		in := draft(kind, dinnerKey, "Dinner", dinner("create_event", `{"to": "`+to+`"}`))
		w.approved(in)
		return in
	}
	ran := func() string {
		return w.ranUnfetched("dev", "Dinner", "book dinner", map[string]any{"period": "7d"}, w.mac)
	}
	w.register(registered(change("add", "mom")))
	first := ran()
	change("change", "boss")
	back := change("change", "mom")
	second := ran()
	w.register(registered(back))
	check(t, "the newest is there", []string{w.row(first), w.row(second)}, []string{"ran changed told -", "ran - untold -"})
	w.taskGet("dev", second)

	boss := change("change", "boss")
	back = change("change", "mom")
	third := ran()
	w.register(registered(boss))
	check(t, "the one between is there", []string{w.row(second), w.row(third)}, []string{"ran - told -", "ran changed told -"})
	w.register(registered(back))
	check(t, "and then the newest", w.row(third), "ran changed told -")
}

// F-D: a new prompt, name and description stop nothing on their way.
func TestChange_AHarmlessChangeStopsNothingOnItsWay(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(add)
	w.register(registered(add))
	id := w.allowed("dev", "Dinner", "book dinner", map[string]any{"period": "7d"})
	waits := w.taskOf("priya", "maya", "Dinner", "book dinner", nil)
	change := draft("change", dinnerKey, "Family dinner", dinner("create_event", `{"to": "mom"}`))
	change.Actions[0].Prompt, change.Actions[0].Does = "Do it.", "Books dinner."
	w.approved(change)
	check(t, "let through before, and waiting", []any{w.row(id), w.row(waits)}, []any{"allowed - untold -", "waiting - untold -"})
	w.post(w.mac, id, answer(w.claim(w.mac)))
	w.taskGet("dev", id)
	check(t, "a new one", w.taskAsk("dev", "maya", "Dinner", "book dinner", nil)["statusMessage"], waitingForTurn)
	check(t, "it goes out", w.claim(w.mac).Resource.Proposal, add.ID)
}

// F-D: a change its device never registers. The old call stays off, the owner
// reads why at each request, and the next change they approve decides: one
// that makes the old call again lets it through, on what was given.
func TestChange_ThatNeverRegisters(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(add)
	w.register(registered(add))
	w.post(w.mac, w.allowed("dev", "Dinner", "book dinner", map[string]any{"period": "7d"}), answer(w.claim(w.mac)))
	asks := func(what string) {
		t.Helper()
		id := w.ask("dev", "maya", "Dinner", "book dinner", nil).out.RequestID
		check(t, what, w.ended(id), []any{"denied", "changing", actionChanging, false, "MacBook had not taken the change you approved yet."})
	}
	w.ask("dev", "maya", "Dinner", "book dinner", nil) // picks the result up
	boss := draft("change", dinnerKey, "Dinner", dinner("create_event", `{"to": "boss"}`))
	w.approved(boss)
	asks("approved")
	w.register(registered(add))
	asks("the device names the old one again")

	dad := draft("change", dinnerKey, "Dinner", dinner("create_event", `{"to": "dad"}`))
	w.propose(w.mac, dad)
	w.decideProposal(w.as("maya"), dad.ID, "deny")
	asks("a newer one that was denied")
	back := draft("change", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(back)
	id := w.taskOf("dev", "maya", "Dinner", "book dinner", nil)
	check(t, "undone by a newer one", w.claim(w.mac).RequestID, id)
	w.post(w.mac, id, wire.Result{Outcome: "failed", Reason: "refused"})
	w.taskGet("dev", id)

	boss.ID, dad.ID = draft("", "", "").ID, draft("", "", "").ID
	w.approved(boss)
	w.approved(dad)
	w.register(registered(boss))
	asks("the device took one that is not the newest")
	w.register(registered(dad))
	check(t, "the newest is there", w.ask("dev", "maya", "Dinner", "book dinner", nil).out.State, "waiting")

	boss.ID = draft("", "", "").ID
	w.approved(boss)
	w.as("maya").post("/api/v1/devices/remove", map[string]any{"id": w.mac.id})
	w.ask("dev", "maya", "Dinner", "book dinner", nil) // tells the one that waited
	check(t, "its device was removed", w.ask("dev", "maya", "Dinner", "book dinner", nil).text, w.ask("dev", "maya", "No such thing", "book dinner", nil).text)
}

// While an approved change is on its way, the page of the next one does not say
// that the resource keeps working: what the first one changes is off.
func TestChange_ThePageWhileTheOneBeforeIsOnItsWay(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(add)
	w.register(registered(add))
	boss := draft("change", dinnerKey, "Dinner", dinner("create_event", `{"to": "boss"}`))
	w.approved(boss)
	back := draft("change", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.propose(w.mac, back)
	first := func() any { return w.as("maya").get("/api/v1/proposals/detail?id=" + back.ID).body["notes"].([]any)[0] }
	check(t, "on its way", first(), "MacBook has not taken the change you approved before this one yet. What that one changes does not run until it does.")
	w.register(registered(boss))
	check(t, "taken", first(), "Dinner keeps working as it is until you approve.")
}

// From the approval of a change the old call is over, so an allow rule made
// after it is for the new call and stays when the device registers the change.
// One made before ends, and so does each when the device goes back.
func TestChange_ARuleMadeAfterTheApprovalStays(t *testing.T) {
	w := newWorld(t, nil)
	change := func(kind, to string, hoursAgo int) wire.ProposalIn {
		in := draft(kind, dinnerKey, "Dinner", dinner("create_event", `{"to": "`+to+`"}`))
		w.approved(in)
		w.exec(`UPDATE proposals SET decided_at = NOW() - INTERVAL ? HOUR WHERE id = ?`, hoursAgo, in.ID)
		return in
	}
	rule := func(who string, hoursAgo int) int64 {
		id := w.rule(who, "Dinner", "book dinner", "allow", -60, nil)
		w.exec(`UPDATE rules SET created_at = NOW() - INTERVAL ? HOUR WHERE id = ?`, hoursAgo, id)
		return id
	}
	mom := change("add", "mom", 9)
	w.register(registered(mom))
	before := rule("dev", 8)
	boss := change("change", "boss", 7)
	between := rule("sana", 6)
	dad := change("change", "dad", 5)
	after := rule("priya", 4)
	states := func() []any { return []any{w.ruleState(before)[0], w.ruleState(between)[0], w.ruleState(after)[0]} }

	w.register(registered(boss))
	check(t, "the first change is there", states(), []any{"revoked", "active", "active"})
	w.register(registered(dad))
	check(t, "the second too", states(), []any{"revoked", "revoked", "active"})
	check(t, "the rule answers", w.taskAsk("priya", "maya", "Dinner", "book dinner", nil)["statusMessage"], waitingForTurn)
	w.register(registered(boss))
	check(t, "the device goes back to the first", states(), []any{"revoked", "revoked", "revoked"})
}

// A request in the moment a change registers waits for it and is not let
// through on what was given for the old call.
func TestChange_ARequestInTheMomentOfAChange(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(add)
	w.register(registered(add))
	w.allowed("dev", "Dinner", "book dinner", map[string]any{"period": "7d"})
	w.rule("sana", "Dinner", "book dinner", "allow", -60, nil)
	id := w.resource["Dinner"]
	// The registration, held open where Sync has done its work.
	tx, err := w.e.conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, q := range []string{`UPDATE resources SET proposal_id = UUID() WHERE id = ?`, `UPDATE rules SET status = 'revoked' WHERE resource_id = ?`,
		`UPDATE requests SET state = 'denied', reason = 'changed', told_at = NOW() WHERE resource_id = ?`, `UPDATE grants SET ended_at = NOW() WHERE resource_id = ?`} {
		if _, err := tx.Exec(q, id); err != nil {
			t.Fatal(err)
		}
	}
	answers := make(chan told, 2)
	for _, who := range []string{"dev", "sana"} {
		go func() { answers <- w.ask(who, "maya", "Dinner", "book dinner", map[string]any{"period": "7d"}) }()
	}
	time.Sleep(700 * time.Millisecond) // both wait for it by now
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got := <-answers
		check(t, "told", []any{got.text, got.out.State}, []any{actionChanged, "denied"})
	}
	check(t, "the grants", len(w.grants("maya", "")), 0)
}

// Bx2, Bx3, E3, W16, W22, W23, W34: a renamed action is one that goes and a
// new one, and a rule names its resource as it is called now.
func TestChange_ADroppedActionLosesItsRulesAndARenamedResourceKeepsThem(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Work calendar", freeSlot(), bookSlot(true))
	w.approved(add)
	w.register(registered(add))
	block := w.worded(w.rule("dev", "Work calendar", "book a slot", "deny", -60, nil), "Dev Mehta (dev) cannot book a slot on", "Work calendar")
	allow := w.worded(w.rule("sana", "Work calendar", "book a slot", "allow", -60, nil), "Sana can book a slot on", "Work calendar")
	kept := w.worded(w.rule("priya", "Work calendar", "find a free slot", "allow", -60, nil), "Priya can find a free slot on", "Work calendar")
	every := w.rule("aditya", "Work calendar", "", "deny", -60, nil)
	waits := w.taskOf("ashish", "maya", "Work calendar", "book a slot", nil)

	renamed := bookSlot(true)
	renamed.Name = "book a meeting"
	change := draft("change", dinnerKey, "Family calendar", freeSlot(), renamed)
	notes, actions := w.approved(change)
	check(t, "the notes", notes, []any{"Work calendar keeps working as it is until you approve.", "It will be called Family calendar.",
		"Every grant and rule on find a free slot stays.", "This change takes away book a slot, and every grant and rule on it."})
	check(t, "a new action is not one that starts anew", actions["book a meeting"]["anew"], nil)
	w.register(registered(change))
	check(t, "the rules", []any{w.ruleState(block)[0], w.ruleState(allow)[0], w.ruleState(kept), w.ruleState(every)[0]},
		[]any{"revoked", "revoked", []any{"active", "Priya can find a free slot on your Family calendar, with no end."}, "active"})
	check(t, "its request, refused at the approval", w.row(waits), "denied changed untold -")
	check(t, "the new name asks the owner", w.ask("dev", "maya", "Family calendar", "book a meeting", nil).out.State, "waiting")
	slot := map[string]any{"params": map[string]string{"day": inDays(1), "length": "30"}}
	id := w.taskOf("priya", "maya", "Family calendar", "find a free slot", slot)
	check(t, "Activity names it as it is called now", w.activity("side=in&id=" + id)[0]["rule"].(map[string]any)["sentence"].(map[string]any)["text"],
		"Priya can find a free slot on your Family calendar, with no end.")

	back := draft("change", dinnerKey, "Family calendar", freeSlot(), bookSlot(true))
	w.approved(back)
	w.register(registered(back))
	check(t, "given back, the old rule does not answer", w.ask("sana", "maya", "Family calendar", "book a slot", nil).out.State, "waiting")
}

// A rule of before the change on an action that had gone: it does not answer
// once the action comes back.
func TestChange_ALeftOverAllowIsRevokedWhenItsActionComesBack(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Work calendar", freeSlot())
	w.approved(add)
	w.register(registered(add))
	allow, block := w.rule("sana", "Work calendar", "book a slot", "allow", -60, nil), w.rule("dev", "Work calendar", "book a slot", "deny", -60, nil)
	back := draft("change", dinnerKey, "Work calendar", freeSlot(), bookSlot(true))
	w.approved(back)
	w.register(registered(back))
	check(t, "the rules", []any{w.ruleState(allow)[0], w.ruleState(block)[0]}, []any{"revoked", "active"})
}

// E8: a second add sent while the first was being approved is a change once
// the first is there, on Home and on its page, with its notes.
func TestChange_AnAddOverALiveResourceReadsAsAChange(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Work calendar", freeSlot(), bookSlot(true))
	w.approved(add)
	again := draft("add", dinnerKey, "Work calendar", freeSlot())
	w.propose(w.mac, again)
	reads := func() []any {
		r := w.as("maya").get("/api/v1/proposals/detail?id=" + again.ID)
		return []any{r.body["kind"], len(r.body["notes"].([]any)), waitingProposals(t, w.as("maya"))[0]["sentence"].(map[string]any)["text"]}
	}
	check(t, "before", reads(), []any{"add", 0, "Claude Code is requesting to add Work calendar"})
	w.register(registered(add))
	check(t, "after", reads(), []any{"change", 3, "Claude Code is requesting to change Work calendar"})
	w.decideProposal(w.as("maya"), again.ID, "approve")
	check(t, "answered", w.as("maya").get("/api/v1/proposals/detail?id=" + again.ID).body["kind"], "add")
}

// The device sends scheme and host of a url server, and a mark of the whole
// address: another address on the same host starts anew, and the mark never
// shows. One approved before holds the whole address, and counts as another.
func TestChange_AnotherAddressOnTheSameHost(t *testing.T) {
	w := newWorld(t, nil)
	at := func(kind, url string) wire.ProposalIn {
		in := draft(kind, dinnerKey, "Printer", dinner("print", `{"to": "tray"}`))
		in.Server = wire.ProposalServer{Kind: "url", URL: url}
		return in
	}
	add := at("add", "https://mcp.example.com/s/SECRET")
	w.approved(add)
	w.register(registered(add))
	for _, url := range []string{"https://mcp.example.com#3f9a1c2b", "https://mcp.example.com#00000000"} {
		w.decide(w.as("maya"), w.taskOf("dev", "maya", "Printer", "book dinner", map[string]any{"period": "7d"}), "allow")
		w.post(w.mac, w.claim(w.mac).RequestID, wire.Result{Outcome: "failed", Reason: "refused"})
		w.taskGet("dev", w.one(`SELECT id FROM requests WHERE asker_id = ? AND told_at IS NULL`, w.p["dev"].id))
		next := at("change", url)
		_, actions := w.approved(next)
		check(t, url, []any{actions["book dinner"]["changed"], actions["book dinner"]["anew"]},
			[]any{[]any{"The server is now another address at mcp.example.com."}, true})
		w.register(registered(next))
		check(t, url+": the grants", len(w.grants("maya", "")), 0)
		page, setup := w.as("maya").get("/api/v1/proposals/detail?id="+next.ID), w.resourceNamed("Printer")["setup"].(map[string]any)
		for what, got := range map[string]any{"the page": page.body["server"], "the resource": setup["server"]} {
			check(t, what, got, map[string]any{"kind": "url", "url": "https://mcp.example.com"})
		}
		check(t, "in words", setup["server_words"], "the server at mcp.example.com")
	}
	same := at("change", "https://mcp.example.com#00000000")
	same.Actions[0].Prompt = "Print it."
	notes, _ := w.approved(same)
	check(t, "the same address", notes, []any{"Printer keeps working as it is until you approve.", "Every grant and rule on book dinner stays."})
}

// W3: the same app of another claude.ai account opens somebody else's data, so
// what was given ends. Nobody sees the mark that tells the accounts apart.
func TestChange_AnotherAccountOfTheSameApp(t *testing.T) {
	w := newWorld(t, nil)
	in := func(kind, mark string) wire.ProposalIn {
		d := draft(kind, dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
		d.Server.Name += mark
		return d
	}
	add := in("add", "") // drafted before there were marks
	w.approved(add)
	w.register(registered(add))
	w.allowed("dev", "Dinner", "book dinner", map[string]any{"period": "7d"})
	for _, c := range []struct {
		mark    string
		changed any
		grants  int
	}{
		{"#3f9a1c2b", nil, 1},
		{"#3f9a1c2b", nil, 1},
		{"#00000000", []any{"Claude Code is signed in to another account now."}, 0},
	} {
		next := in("change", c.mark)
		w.propose(w.mac, next)
		page, card := w.as("maya").get("/api/v1/proposals/detail?id="+next.ID), w.as("maya").get("/api/v1/requests")
		check(t, c.mark+": what changed", page.body["actions"].([]any)[0].(map[string]any)["changed"], c.changed)
		w.decideProposal(w.as("maya"), next.ID, "approve")
		w.register(registered(next))
		check(t, c.mark+": the grants", len(w.grants("maya", "")), c.grants)
		check(t, "the server", page.body["server"], map[string]any{"kind": "connector", "name": "claude.ai Google Calendar"})
		for what, text := range map[string]string{"the page": page.text, "Home": card.text, "the resource": w.as("maya").get("/api/v1/resources").text} {
			if strings.Contains(text, c.mark) || !strings.Contains(text, "Google Calendar") {
				t.Errorf("%s: %s", what, text)
			}
		}
	}
}

// E2: other choices for people, of a resource no proposal defines: the
// request that waits was for the old ones.
func TestChange_OtherNeedsStartAnewWithoutAProposal(t *testing.T) {
	w := newWorld(t, nil)
	w.on("Calendar", "find a free slot")
	id := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot(inDays(1), "30 minutes"))
	next := calendar()
	next[0].Actions[0].Gives.Fields[0].About = "a list of times"
	rest := files("client-notes.md", "resume-2026.pdf", "design-drafts")
	w.sync(w.mac, rest, next)
	check(t, "other words for what comes back", w.row(id), "waiting - untold -")
	next[0].Actions[0].Needs.Params[1].Choices = []string{"15 minutes", "45 minutes"}
	w.sync(w.mac, rest, next)
	check(t, "other choices", w.row(id), "denied changed untold -")
	check(t, "told once, by the same request", w.ask("dev", "maya", "Calendar", "find a free slot", slot(inDays(1), "30 minutes")).text, actionChanged)
}
