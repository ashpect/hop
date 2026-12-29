package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// What the asker's agent is told: the limits of a custom action before it
// asks, when an old result ran, and the truth after a device that was away.

const tooMany = "You have sent too many requests in the last 24 hours. Try again later."

// limited is Maya's Work calendar, approved with limits: find a free slot from
// today to 60 days ahead, and book a table for 1 to 3 people.
func (w *world) limited() wire.ProposalIn {
	w.t.Helper()
	one, three := 1.0, 3.0
	table := wire.ProposalAction{Name: "book a table", Prompt: "Book it.", Changes: true, Tool: "book", Arguments: json.RawMessage(`{"n": "{people:number}"}`),
		Needs:  wire.Needs{Kind: "params", Params: []wire.Param{{Name: "people", Type: "number"}}},
		Limits: map[string]wire.Limit{"people": {Least: &one, Most: &three}},
		Gives:  wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "booked", About: "yes or no"}}}}
	in := draft("add", ".custom-5f2c9a1b7e30", "Work calendar", freeSlot(), table)
	w.approved(in)
	w.register(registered(in))
	return in
}

// D1, D6, W13: the offer says the limits and whose day it is, and a value
// outside them is a bad call: nothing is stored, and Maya is not asked.
func TestAsker_LimitsAreSaidAndCheckedBeforeTheOwnerIsAsked(t *testing.T) {
	w := newWorld(t, nil)
	w.limited()
	_, got := w.offers("dev", w.p["maya"].username)
	acts := got.People[0].Resources[0].Actions
	check(t, "the offer", []string{acts[0].NeedsWords, acts[1].NeedsWords, acts[1].GivesWords}, []string{
		"day: a date, from today to 60 days ahead. length: one of 15, 30 or 60. Dates are in the owner's time zone",
		"people: a number from 1 to 3", "booked: yes or no"})
	check(t, "never inside what the device compares", acts[1].Needs, wire.Needs{Kind: "params", Params: []wire.Param{{Name: "people", Type: "number"}}})
	free := func(day string) told {
		return w.ask("dev", "maya", "Work calendar", "find a free slot", map[string]any{"params": map[string]string{"day": day, "length": "30"}})
	}
	table := func(n string) told {
		return w.ask("dev", "maya", "Work calendar", "book a table", map[string]any{"params": map[string]string{"people": n}})
	}
	const day, people = "hop error: day must be a date, from today to 60 days ahead, in the owner's time zone", "hop error: people must be a number from 1 to 3"
	for what, c := range map[string]struct {
		got  told
		want string
	}{
		"far": {free(inDays(63)), day}, "past": {free(inDays(-3)), day}, "4": {table("4"), people}, "0": {table("0"), people},
		"a message in the decimals": {table("2.0014155551234567"), "hop error: people must be a number such as 12 or 2.5, with at most 15 digits and at most 4 after the point"},
	} {
		check(t, what, []any{c.got.bad, c.got.text, c.got.out.RequestID}, []any{true, c.want, ""})
	}
	check(t, "nothing stored", w.one(`SELECT COUNT(*) FROM requests WHERE asker_id = ?`, w.p["dev"].id), "0")
	for what, g := range map[string]told{"today": free(inDays(0)), "the last day": free(inDays(60)), "2.5": table("2.5")} {
		check(t, what, g.out.State, "waiting")
	}
}

// W10, W29: a result that waited for the asker says when it ran, on both
// paths, and that nothing ran now; one that just ran does not.
func TestAsker_AnOldResultSaysWhenItRan(t *testing.T) {
	w := newWorld(t, nil)
	w.on("Calendar", "find a free slot")
	more := slot("2026-12-28", "30 minutes")
	more["period"] = "forever"
	id := w.ranUnfetched("dev", "Calendar", "find a free slot", more, w.mac)
	got := w.ask("dev", "maya", "Calendar", "find a free slot", more)
	check(t, "just ran", []any{got.out.RequestID, got.out.State, got.out.Said}, []any{id, "ran", ""})
	for _, path := range []string{"old", "new"} {
		id := w.ranUnfetched("dev", "Calendar", "find a free slot", more, w.mac)
		w.exec(`UPDATE requests SET done_at = FROM_UNIXTIME(?), created_at = created_at - INTERVAL 20 HOUR WHERE id = ?`,
			time.Date(2026, 12, 24, 18, 2, 0, 0, time.UTC).Unix(), id)
		const said = "This ran on 24 Dec 2026, 18:02 UTC, for the request you sent before. Nothing ran now. To run it again, send the request again."
		if path == "old" {
			got := w.ask("dev", "maya", "Calendar", "find a free slot", more)
			check(t, path, []any{got.out.RequestID, got.out.State, got.out.Said, strings.HasPrefix(got.text, said+"\n{")}, []any{id, "ran", said, true})
			continue
		}
		text, out := ending(t, w.taskAsk("dev", "maya", "Calendar", "find a free slot", more))
		check(t, path, []any{out["request_id"], out["state"], out["said"], strings.HasPrefix(text, said+"\n{")}, []any{id, "ran", said, true})
	}
}

// A run whose fields all came back empty: the asker is told that it ran and
// that sending it again runs it again, on both paths, now and later.
func TestAsker_ARunWithNoWordsBack(t *testing.T) {
	const blank = "It ran on the owner's device, and gave back no words. Sending it again would run it again."
	w := newWorld(t, nil)
	add := draft("add", dinnerKey, "Dinner", bookSlot(true))
	w.approved(add)
	w.register(registered(add))
	run := func(id, booked string) {
		w.claim(w.mac)
		if r := w.post(w.mac, id, wire.Result{Outcome: "ran", Kind: "fields", Fields: map[string]string{"booked": booked}}); r.status != 200 {
			t.Fatalf("the result: %d %s", r.status, r.text)
		}
	}
	id := w.allowed("dev", "Dinner", "book a slot", map[string]any{"period": "7d"})
	run(id, " ")
	text, out := ending(t, w.taskGet("dev", id))
	check(t, "a task", []any{text, out["state"], out["said"], out["result"]},
		[]any{blank, "ran", blank, map[string]any{"kind": "fields", "fields": map[string]any{"booked": " "}}})

	id = w.taskOf("dev", "maya", "Dinner", "book a slot", nil)
	run(id, "")
	w.exec(`UPDATE requests SET done_at = FROM_UNIXTIME(?) WHERE id = ?`, time.Date(2026, 12, 24, 18, 2, 0, 0, time.UTC).Unix(), id)
	got := w.ask("dev", "maya", "Dinner", "book a slot", nil)
	const before = "This ran on 24 Dec 2026, 18:02 UTC, for the request you sent before. Nothing ran now. To run it again, send the request again."
	check(t, "a direct answer, later", []any{got.text, got.out.State, got.out.Said}, []any{before + "\n" + blank, "ran", before + " " + blank})

	id = w.taskOf("dev", "maya", "Dinner", "book a slot", nil)
	run(id, "yes")
	text, out = ending(t, w.taskGet("dev", id))
	check(t, "with words", []any{text, out["said"]}, []any{`{"booked":"yes"}`, ""})
}

// W11: an agent on the older protocol closes the call while the run goes: the
// result is not counted as told, and the same request sent again gets it.
func TestAsker_AClosedCallIsToldNothing(t *testing.T) {
	w := newWorld(t, nil)
	w.on("Calendar", "find a free slot")
	more := slot("2026-12-28", "30 minutes")
	more["period"] = "forever"
	first := w.allowed("dev", "Calendar", "find a free slot", more)
	w.post(w.mac, first, answer(w.claim(w.mac)))
	next := slot("2026-12-29", "30 minutes")
	body := mustJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "hop_request",
		"arguments": w.requestArgs("maya", "Calendar", "find a free slot", next)}})
	ctx, hangUp := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, w.e.url+"/mcp", strings.NewReader(body))
	for k, v := range map[string]string{"Authorization": "Bearer " + w.p["dev"].key, "Content-Type": "application/json",
		"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18"} {
		req.Header.Set(k, v)
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	run := w.claim(w.mac)
	time.Sleep(300 * time.Millisecond) // the call waits for the run by now
	hangUp()
	<-closed
	time.Sleep(300 * time.Millisecond) // the server learns of it
	w.post(w.mac, run.RequestID, answer(run))
	time.Sleep(1500 * time.Millisecond) // longer than a waiting call's tick
	check(t, "the closed call", w.row(run.RequestID), "ran - untold -")
	got := w.ask("dev", "maya", "Calendar", "find a free slot", next)
	check(t, "sent again", []any{got.out.RequestID, got.out.State}, []any{run.RequestID, "ran"})
}

// W30: a device that was away is not told of later as away "right now": the
// same request is tried again. So is one the device halted.
func TestAsker_AfterADeviceWasAwayTheNextSendTriesAgain(t *testing.T) {
	w := newWorld(t, nil)
	w.on("client-notes.md", "read")
	read := func() told { return w.ask("dev", "maya", "client-notes.md", "read", nil) }
	away := func() { w.exec(`UPDATE devices SET last_seen = NOW() - INTERVAL 1 HOUR WHERE id = ?`, w.mac.id) }
	first := read().out.RequestID
	away()
	w.decide(w.as("maya"), first, "allow")
	check(t, "allowed while it is away", w.row(first), "failed unreachable untold -")
	for range 2 {
		got := read()
		check(t, "still away", []any{got.text, got.out.State, got.out.RequestID == first}, []any{unreachable, "failed", false})
	}
	w.dev(w.mac).get("/api/v1/client/me") // awake
	halted := w.taskOf("dev", "maya", "client-notes.md", "read", nil)
	w.claim(w.mac)
	w.post(w.mac, halted, wire.Result{Outcome: "failed", Reason: "halted", Detail: "Answer requests is off."})
	check(t, "halted", w.row(halted), "failed unreachable untold -")
	w.serve(w.mac)
	got := read()
	check(t, "sent again", []any{got.out.State, got.out.RequestID == halted}, []any{"ran", false})
	check(t, "one Allow for all of it", len(w.waiting()), 0)
}

// W32: the right params and a question beside them.
func TestAsker_ParamsAndAQuestionSaysWhatIsTooMuch(t *testing.T) {
	w := newWorld(t, nil)
	w.on("Calendar", "find a free slot")
	more := slot("2026-12-28", "30 minutes")
	more["question"] = "When?"
	got := w.ask("dev", "maya", "Calendar", "find a free slot", more)
	check(t, "told", []any{got.bad, got.text}, []any{true, "hop error: find a free slot takes only its params: send no question or instruction"})
}

// W33: past the day's limit a new request is refused, to a stranger too, and
// an answer that is ready can still be fetched.
func TestAsker_TheDaysLimitStillGivesWhatIsReady(t *testing.T) {
	w := newWorld(t, nil)
	w.on("client-notes.md", "read")
	w.on("Calendar", "find a free slot")
	more := slot("2026-12-28", "30 minutes")
	more["period"] = "forever"
	id := w.ranUnfetched("dev", "Calendar", "find a free slot", more, w.mac)
	w.exec(`INSERT INTO requests (id, asker_id, owner_id, agent, resource_name, action, inputs, same_key, period, state, reason, told_at)
		WITH RECURSIVE n AS (SELECT 1 AS i UNION ALL SELECT i + 1 FROM n WHERE i < 299)
		SELECT UUID(), ?, ?, '', 'x', 'read', '{}', 'k', 'once', 'denied', 'owner', NOW() FROM n`, w.p["dev"].id, w.p["maya"].id)
	check(t, "a new one", w.ask("dev", "maya", "client-notes.md", "read", nil).text, tooMany)
	got := w.ask("dev", "maya", "Calendar", "find a free slot", more)
	check(t, "the one that ran", []any{got.out.RequestID, got.out.State}, []any{id, "ran"})
	check(t, "after it", w.ask("dev", "maya", "Calendar", "find a free slot", more).text, tooMany)
	check(t, "a stranger", w.ask("dev", "zed", "x", "read", nil).text, tooMany)
	check(t, "stored", w.one(`SELECT COUNT(*) FROM requests WHERE asker_id = ?`, w.p["dev"].id), "300")
}

// At most 10 requests of one person wait on Maya at once: the next new one is
// refused, on both paths. What needs no card still runs, the open ones still
// join their cards, and an answer makes room.
func TestAsker_TenRequestsWaitAtMost(t *testing.T) {
	const full = "You have too many requests waiting for this person. Try again when some of them are answered."
	w := newWorld(t, nil)
	w.on("client-notes.md", "ask")
	w.on("project-atlas", "read")
	w.serve(w.home)
	question := func(n int) map[string]any { return map[string]any{"question": fmt.Sprintf("What is on page %d?", n)} }
	ask := func(who string, n int) told { return w.ask(who, "maya", "client-notes.md", "ask", question(n)) }
	first := ask("dev", 1)
	for n := 2; n <= 10; n++ {
		check(t, "one of the ten", ask("dev", n).out.State, "waiting")
	}

	got := ask("dev", 11)
	check(t, "the 11th", []any{got.text, got.out.State, w.row(got.out.RequestID)}, []any{full, "denied", "denied too_many told -"})
	text, out := ending(t, w.taskAsk("dev", "maya", "client-notes.md", "ask", question(12)))
	check(t, "the 12th, from an agent that takes tasks", []any{text, out["state"]}, []any{full, "denied"})
	check(t, "the cards", len(w.waiting()), 10)
	got = ask("dev", 1)
	check(t, "the first one again", []any{got.out.State, got.out.RequestID}, []any{"waiting", first.out.RequestID})
	check(t, "another person", ask("sana", 1).out.State, "waiting")

	w.rule("dev", "project-atlas", "read", "allow", -10, nil)
	check(t, "one a rule answers", w.ask("dev", "maya", "project-atlas", "read", nil).out.State, "ran")
	w.e.server.requests.SettleWaiting(w.p["maya"].id, w.p["dev"].id, w.resource["client-notes.md"], "")
	check(t, "looked at again, all still wait", len(w.waiting()), 11)

	w.decide(w.as("maya"), first.out.RequestID, "deny")
	check(t, "after one answer", ask("dev", 13).out.State, "waiting")
	check(t, "and no more", ask("dev", 14).text, full)
}

// E7: an action's name in other letters.
func TestAsker_AnActionInCapitalsIsTheSame(t *testing.T) {
	w := newWorld(t, nil)
	w.on("client-notes.md", "read")
	check(t, "Read", w.ask("dev", "maya", "Client-Notes.md", " Read ", nil).out.State, "waiting")
}
