package server

import (
	"encoding/json"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// What one Allow of a custom action is worth. From the moment its device
// takes the run, its call may have gone out: the once grant is used, and
// nobody is told that nothing happened, unless the device says that no call
// went out. A run that comes back serves only the request it was given for.

const mayHaveGone = " It may have gone through, so check before you send it again."

// slot is the inputs of find a free slot on the world's Calendar.
func slot(day, length string) map[string]any {
	return map[string]any{"params": map[string]string{"day": day, "length": length}}
}

func slotWorld(t *testing.T) *world {
	w := newWorld(t, nil)
	w.on("Calendar", "find a free slot")
	return w
}

// onceSlot is a request of Dev's for one slot that Maya allowed once.
func (w *world) onceSlot(day, length string) string {
	w.t.Helper()
	id := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot(day, length))
	w.decide(w.as("maya"), id, "allow")
	return id
}

// again is how Dev's next request for a slot is answered.
func (w *world) again(day, length string) any {
	w.t.Helper()
	return w.taskAsk("dev", "maya", "Calendar", "find a free slot", slot(day, length))["statusMessage"]
}

// ended is a request as Maya's Activity shows its ending: the state, the
// reason, what the asker was told, may_have_run and the device's reason.
func (w *world) ended(id string) []any {
	w.t.Helper()
	i := w.activity("side=in&id=" + id)[0]
	return []any{i["state"], i["reason"], i["told"], i["may_have_run"], i["detail"]}
}

// outOf is a request of who's as their own Activity shows it.
func (w *world) outOf(who, id string) map[string]any {
	w.t.Helper()
	return w.as(who).get("/api/v1/activity?side=out&id=" + id).body["items"].([]any)[0].(map[string]any)
}

// A1, W1, W4, W6: the answer was there and the asker took it back unread.
func TestOnce_TakenBackAfterItRanIsUsed(t *testing.T) {
	w := slotWorld(t)
	id := w.onceSlot("2026-12-28", "30 minutes")
	w.post(w.mac, id, answer(w.claim(w.mac)))
	w.takeBack("dev", id)
	check(t, "the once grant", w.onceRun(id), "used")
	check(t, "the owner has the result", w.ended(id), []any{"ran", "taken_back", takenBack, true, nil})
	out := w.outOf("dev", id)
	check(t, "the asker's Activity", []any{out["state"], out["told"], out["may_have_run"]}, []any{"failed", takenBack + mayHaveGone, true})
	check(t, "another value", w.again("2026-12-29", "60 minutes"), notApproved)
}

// W7: taken back while it runs.
func TestOnce_TakenBackDuringTheRunIsUsed(t *testing.T) {
	w := slotWorld(t)
	id := w.onceSlot("2026-12-28", "30 minutes")
	w.claim(w.mac)
	w.takeBack("dev", id)
	check(t, "the once grant", w.onceRun(id), "used")
	check(t, "the ending", w.ended(id), []any{"failed", "taken_back", takenBack + mayHaveGone, true, nil})
	check(t, "the task", w.taskGet("dev", id)["statusMessage"], takenBack+mayHaveGone)
	check(t, "the same again", w.again("2026-12-28", "30 minutes"), notApproved)
}

// A run its device took from the server of before this rule has no mark: the
// next start gives it one, so its once grant is not given back either.
func TestOnce_ARunTakenBeforeTheUpgradeIsUsed(t *testing.T) {
	w := slotWorld(t)
	running := w.onceSlot("2026-12-28", "30 minutes")
	w.claim(w.mac)
	ran := w.onceSlot("2026-12-29", "30 minutes")
	w.post(w.mac, ran, answer(w.claim(w.mac)))
	w.exec(`UPDATE requests SET may_have_run = 0, gives = NULL WHERE id IN (?, ?)`, running, ran)
	database, err := db.InitDB(testDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	w.takeBack("dev", running)
	w.takeBack("dev", ran)
	check(t, "the once grants", []any{w.onceRun(running), w.onceRun(ran)}, []any{"used", "used"})
	check(t, "what is told", []any{w.ended(running)[2], w.outOf("dev", ran)["told"]}, []any{takenBack + mayHaveGone, takenBack + mayHaveGone})
}

// Taken back before the device took it: nothing ran, and it comes back.
func TestOnce_TakenBackBeforeTheDeviceTookItComesBack(t *testing.T) {
	w := slotWorld(t)
	id := w.onceSlot("2026-12-28", "30 minutes")
	w.takeBack("dev", id)
	check(t, "the once grant", w.onceRun(id), "back")
	check(t, "the ending", w.ended(id), []any{"failed", "taken_back", takenBack, false, nil})
	check(t, "another value", w.again("2026-12-29", "60 minutes"), notApproved)
	check(t, "the same again", w.again("2026-12-28", "30 minutes"), waitingForTurn)
}

// Ax1, W8: nobody fetched the answer within 24 hours.
func TestOnce_AResultNotFetchedIsUsed(t *testing.T) {
	w := slotWorld(t)
	id := w.onceSlot("2026-12-28", "30 minutes")
	w.post(w.mac, id, answer(w.claim(w.mac)))
	w.exec(`UPDATE requests SET done_at = NOW() - INTERVAL 25 HOUR WHERE id = ?`, id)
	w.e.server.requests.Sweep()
	check(t, "the request", []any{w.row(id), w.onceRun(id)}, []any{"ran not_delivered told -", "used"})
}

// A2, A3: a failure that does not say that no call went out, also from a
// client that does not know the word. The owner reads the device's reason
// (D2), the asker does not.
func TestOnce_AFailureAfterTheCallIsUsed(t *testing.T) {
	w := slotWorld(t)
	for reason, want := range map[string][]any{
		"run_failed": {"run", "The request could not be completed." + mayHaveGone},
		"timeout":    {"timeout", "The request ran out of time on the owner's device." + mayHaveGone},
	} {
		id := w.onceSlot("2026-12-28", "30 minutes")
		w.claim(w.mac)
		w.post(w.mac, id, wire.Result{Outcome: "failed", Reason: reason, Detail: "suggest_time gave back an error."})
		check(t, reason, w.onceRun(id), "used")
		check(t, reason+": the ending", w.ended(id), []any{"failed", want[0], want[1], true, "suggest_time gave back an error."})
		text, _ := ending(t, w.taskGet("dev", id))
		check(t, reason+": told", text, want[1])
		out := w.outOf("dev", id)
		check(t, reason+": the asker's Activity", []any{out["told"], out["may_have_run"], out["detail"]}, []any{want[1], true, nil})
	}
}

// A4, W28: a device not heard from for a minute may still hand its result
// in, until the run's own end.
func TestOnce_ADeviceGoneInARunMayStillAnswer(t *testing.T) {
	w := slotWorld(t)
	id := w.onceSlot("2026-12-28", "30 minutes")
	run := w.claim(w.mac)
	w.exec(`UPDATE devices SET last_seen = NOW() - INTERVAL 61 SECOND WHERE id = ?`, w.mac.id)
	w.e.server.requests.Sweep()
	check(t, "after 61 seconds", []any{w.row(id), w.onceRun(id)}, []any{"allowed - untold -", "used"})
	check(t, "its result", w.post(w.mac, id, answer(run)).status, 200)
	check(t, "the request", w.row(id), "ran - untold -")
}

// A4, W40: no word at all until the run's own end.
func TestOnce_ARunPastItsEndIsUsed(t *testing.T) {
	w := slotWorld(t)
	id := w.onceSlot("2026-12-28", "30 minutes")
	w.claim(w.mac)
	w.exec(`UPDATE requests SET sent_at = NOW() - INTERVAL 151 SECOND WHERE id = ?`, id)
	w.e.server.requests.Sweep()
	check(t, "the once grant", w.onceRun(id), "used")
	check(t, "the ending", w.ended(id), []any{"failed", "timeout", "The request ran out of time on the owner's device." + mayHaveGone, true, nil})
}

// The device's own word that no call went out gives the run back, for the
// same request sent again and no other (A5, A6). refused and halted are what
// a client of before the change says; the wire is written by hand here.
func TestOnce_NoCallComesBackForTheSameRequestOnly(t *testing.T) {
	w := slotWorld(t)
	for i, c := range []struct{ body, reason, told string }{
		{`{"outcome": "failed", "reason": "refused", "detail": "d"}`, "run", "The request could not be completed."},
		{`{"outcome": "failed", "reason": "halted", "detail": "d"}`, "unreachable", unreachable},
		{`{"outcome": "failed", "reason": "run_failed", "detail": "d", "no_call": true}`, "run", "The request could not be completed."},
		{`{"outcome": "failed", "reason": "timeout", "detail": "d", "no_call": true}`, "timeout", ranOutOfTime},
	} {
		day := "2026-12-1" + string(rune('0'+i))
		id := w.onceSlot(day, "30 minutes")
		w.claim(w.mac)
		w.dev(w.mac).post("/api/v1/client/results/"+id, json.RawMessage(c.body))
		check(t, c.body, []any{w.onceRun(id), w.ended(id)}, []any{"back", []any{"failed", c.reason, c.told, false, "d"}})
		other := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot(day, "60 minutes"))
		check(t, c.body+": another value", w.row(other), "waiting - untold -")
		w.takeBack("dev", other)
		w.taskGet("dev", id)
		same := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot(day, "30 minutes"))
		check(t, c.body+": the same again", w.row(same), "allowed - untold -")
		w.post(w.mac, same, answer(w.claim(w.mac)))
		w.taskGet("dev", same)
		check(t, c.body+": it ran", w.onceRun(same), "used")
	}
}

// W9: a request the owner denied does not go through on the run another one
// gave back.
func TestOnce_ADeniedRequestStaysDenied(t *testing.T) {
	w := slotWorld(t)
	a := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot("2026-12-28", "30 minutes"))
	b := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot("2026-12-29", "60 minutes"))
	w.decide(w.as("maya"), a, "allow")
	w.decide(w.as("maya"), b, "deny")
	w.taskGet("dev", b)
	w.takeBack("dev", a) // before the device took it
	check(t, "the allowed one", w.onceRun(a), "back")
	check(t, "the denied one again", w.again("2026-12-29", "60 minutes"), notApproved)
}

// A7: a change registered while a run goes: its result is checked against
// what the action gave when the device took it.
func TestOnce_AChangeDuringTheRunKeepsTheResult(t *testing.T) {
	w := slotWorld(t)
	rest := files("client-notes.md", "resume-2026.pdf", "design-drafts")
	id := w.onceSlot("2026-12-28", "30 minutes")
	run := w.claim(w.mac)
	next := calendar()
	next[0].Actions[0].Gives.Fields[0].Name = "times"
	w.sync(w.mac, rest, next)
	check(t, "another field", w.post(w.mac, id, wire.Result{Outcome: "ran", Kind: "fields", Fields: map[string]string{"times": "11"}}).status, 400)
	check(t, "a changed field", w.post(w.mac, id, answer(run)).text, `{"status":"recorded"}`)
	check(t, "the request", w.row(id), "ran - untold -")

	id = w.onceSlot("2026-12-29", "30 minutes")
	w.claim(w.mac)
	next[0].Actions[0].Name = "another name"
	w.sync(w.mac, rest, next)
	check(t, "an action that went", w.post(w.mac, id, wire.Result{Outcome: "ran", Kind: "fields", Fields: map[string]string{"times": "11"}}).status, 200)
}

// Allow gives what its button says, also where a once grant is still open
// for another request: for a custom action, and for an ask on a file.
func TestOnce_AllowForATimeOverARunThatCameBack(t *testing.T) {
	w := slotWorld(t)
	w.on("client-notes.md", "ask")
	period := func(id string) string {
		return w.one(`SELECT g.period FROM grants g JOIN requests r ON r.grant_id = g.id WHERE r.id = ?`, id)
	}
	a := w.onceSlot("2026-12-28", "30 minutes")
	w.takeBack("dev", a)
	more := slot("2026-12-29", "60 minutes")
	more["period"] = "1h"
	b := w.taskOf("dev", "maya", "Calendar", "find a free slot", more)
	check(t, "asked", w.row(b), "waiting - untold -")
	w.decide(w.as("maya"), b, "allow")
	check(t, "a slot for an hour", period(b), "span")

	a = w.taskOf("dev", "maya", "client-notes.md", "ask", map[string]any{"question": "One?"})
	w.decide(w.as("maya"), a, "allow")
	b = w.taskOf("dev", "maya", "client-notes.md", "ask", map[string]any{"question": "Two?", "period": "1h"})
	w.takeBack("dev", a)
	w.decide(w.as("maya"), b, "allow")
	check(t, "an ask for an hour", period(b), "span")
}

// Allow on one card while the device is away: its once run comes back, and
// the person's other card still waits for its own answer.
func TestOnce_AnotherCardIsNotAnsweredByARunThatCameBack(t *testing.T) {
	w := slotWorld(t)
	a := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot("2026-12-28", "30 minutes"))
	b := w.taskOf("dev", "maya", "Calendar", "find a free slot", slot("2026-12-29", "60 minutes"))
	w.exec(`UPDATE devices SET last_seen = NOW() - INTERVAL 2 MINUTE WHERE id = ?`, w.mac.id)
	w.decide(w.as("maya"), a, "allow")
	check(t, "the allowed one", w.row(a), "failed unreachable untold -")
	check(t, "the other", w.row(b), "waiting - untold -")
}

// Two cards allowed while the device is away: each keeps its own run for its
// own request, so the owner is asked once for each, a slot or a question.
func TestOnce_TwoCardsAllowedWhileTheDeviceIsAway(t *testing.T) {
	w := slotWorld(t)
	w.on("client-notes.md", "ask")
	for resource, c := range map[string]struct {
		action   string
		one, two map[string]any
	}{
		"Calendar":        {"find a free slot", slot("2026-12-28", "30 minutes"), slot("2026-12-29", "30 minutes")},
		"client-notes.md": {"ask", map[string]any{"question": "Café?"}, map[string]any{"question": "Cafe?"}},
	} {
		ask := func(more map[string]any) string { return w.taskOf("dev", "maya", resource, c.action, more) }
		one, two := ask(c.one), ask(c.two)
		w.exec(`UPDATE devices SET last_seen = NOW() - INTERVAL 2 MINUTE WHERE id = ?`, w.mac.id)
		w.decide(w.as("maya"), one, "allow")
		w.decide(w.as("maya"), two, "allow")
		check(t, resource+": both came back", []any{w.row(one), w.row(two), w.onceRun(one), w.onceRun(two)},
			[]any{"failed unreachable untold -", "failed unreachable untold -", "back", "back"})
		w.exec(`UPDATE devices SET last_seen = NOW() WHERE id = ?`, w.mac.id)
		for _, more := range []map[string]any{c.one, c.two} {
			id := ask(more)
			check(t, resource+": sent again", w.one(`SELECT state FROM requests WHERE id = ?`, id), "allowed")
			w.post(w.mac, id, answer(w.claim(w.mac)))
			w.taskGet("dev", id)
			check(t, resource+": it ran", w.onceRun(id), "used")
			check(t, resource+": and once more", w.one(`SELECT state FROM requests WHERE id = ?`, ask(more)), "waiting")
		}
	}
}

// A resource renamed since is still the one the run was given for.
func TestOnce_ARunThatCameBackServesTheRenamedResource(t *testing.T) {
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(add)
	w.register(registered(add))
	id := w.allowed("dev", "Dinner", "book dinner", nil)
	w.claim(w.mac)
	w.post(w.mac, id, wire.Result{Outcome: "failed", Reason: "run_failed", NoCall: true})
	w.taskGet("dev", id)
	next := draft("change", dinnerKey, "Family dinner", dinner("create_event", `{"to": "mom"}`))
	w.approved(next)
	w.register(registered(next))
	check(t, "sent again under its new name", w.taskAsk("dev", "maya", "Family dinner", "book dinner", nil)["statusMessage"], waitingForTurn)
}

// A grant for a time is unharmed by a run that failed after its call.
func TestOnce_AGrantForATimeStays(t *testing.T) {
	w := slotWorld(t)
	more := slot("2026-12-28", "30 minutes")
	more["period"] = "7d"
	id := w.taskOf("dev", "maya", "Calendar", "find a free slot", more)
	w.decide(w.as("maya"), id, "allow")
	w.claim(w.mac)
	w.post(w.mac, id, wire.Result{Outcome: "failed", Reason: "run_failed", Detail: "d"})
	check(t, "another value", w.again("2026-12-29", "60 minutes"), waitingForTurn)
	check(t, "the grants", len(w.grants("maya", "")), 1)
}
