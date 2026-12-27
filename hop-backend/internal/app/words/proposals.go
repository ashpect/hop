package words

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The words of a custom resource an agent proposes (the custom resources
// build, contract 5.7).

// Proposal is an agent's request on Home: "Claude Code is requesting to
// add Calendar", "Claude Code is requesting to change Calendar".
func Proposal(agent, kind, name string) Sentence {
	return join(mark(MarkWho, agent), plain(" is requesting to "), mark(MarkAct, kind), plain(" "), mark(MarkRes, name))
}

// ShownServer is the server as the owner's API shows it: without its mark,
// which only tells two apart that read the same (repository.OtherCalls): two
// addresses on one host, by the url's fragment, or a connector of two claude.ai
// accounts, by CutMark.
func ShownServer(s wire.ProposalServer) wire.ProposalServer {
	s.URL, _, _ = strings.Cut(s.URL, "#")
	s.Name, _ = CutMark(s.Name)
	return s
}

var nameMark = regexp.MustCompile(`#[0-9a-f]{8}$`)

// CutMark is a connector's name, and the mark the device puts behind it of the
// claude.ai account Claude Code was signed in to at the draft: "claude.ai
// Gmail#3f9a1c2b". The mark is "" when the device could not tell the account.
func CutMark(name string) (shown, mark string) {
	mark = nameMark.FindString(name)
	return strings.TrimSuffix(name, mark), mark
}

// ServerWords is the server in words: a connector's name without
// "claude.ai " ("Google Calendar"), or "the server at printer.example.com".
func ServerWords(s wire.ProposalServer) string {
	s = ShownServer(s)
	if s.Kind == "connector" {
		return strings.TrimPrefix(s.Name, "claude.ai ")
	}
	host := s.URL
	if u, err := url.Parse(s.URL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	return "the server at " + host
}

// ParamWords is one param with its limits: "a date, from today to 60 days
// ahead", "a number from 1 to 3", "one of 15, 30 or 60". A limit left out
// reads as the device's default: a date from today to 60 days ahead, a
// number from 0 to 1000000.
func ParamWords(p wire.Param, l wire.Limit) string {
	switch p.Type {
	case "date":
		back, ahead := orInt(l.DaysBack, 0), orInt(l.DaysAhead, 60)
		switch {
		case back == 0 && ahead == 0:
			return "a date: today only"
		case back == 0:
			return "a date, from today to " + plural(int64(ahead), "day") + " ahead"
		case ahead == 0:
			return "a date, from " + plural(int64(back), "day") + " back to today"
		}
		return "a date, from " + plural(int64(back), "day") + " back to " + plural(int64(ahead), "day") + " ahead"
	case "number":
		return "a number from " + number(orFloat(l.Least, 0)) + " to " + number(orFloat(l.Most, 1000000))
	}
	return "one of " + listWith(p.Choices, " or ")
}

func orInt(v *int, def int) int {
	if v == nil {
		return def
	}
	return *v
}

func orFloat(v *float64, def float64) float64 {
	if v == nil {
		return def
	}
	return *v
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// NeedsWithLimits is NeedsWords with each param's limits: "day: a date, from
// today to 60 days ahead. length: one of 15, 30 or 60", or "Nothing".
func NeedsWithLimits(n wire.Needs, limits map[string]wire.Limit) string {
	if n.Kind != "params" {
		return NeedsWords(n)
	}
	var out []string
	for _, p := range n.Params {
		out = append(out, p.Name+": "+ParamWords(p, limits[p.Name]))
	}
	return strings.Join(out, ". ")
}

// OfferNeeds is what an asker reads of an action's needs: with its limits when
// hop knows them, and then whose day a date is.
func OfferNeeds(n wire.Needs, limits map[string]wire.Limit) string {
	if limits == nil {
		return NeedsWords(n)
	}
	out := NeedsWithLimits(n, limits)
	if slices.ContainsFunc(n.Params, func(p wire.Param) bool { return p.Type == "date" }) {
		out += ". Dates are in the owner's time zone"
	}
	return out
}

// ToolWords is what hop's code does for an action: "Calls suggest_time in
// Google Calendar once. hop fills in day and length from the request."
func ToolWords(server, tool string, n wire.Needs) string {
	calls := "Calls " + tool + " in " + server + " once"
	switch n.Kind {
	case "params":
		var names []string
		for _, p := range n.Params {
			names = append(names, p.Name)
		}
		return calls + ". hop fills in " + listWith(names, " and ") + " from the request."
	case "question":
		return calls + ", the same way each time. The question goes to the model that reads what comes back."
	}
	return calls + ", the same way each time."
}

// ChangesWords is said of an action that changes something.
func ChangesWords(server string) string { return "This action changes something in " + server + "." }

// TriedWords is the dry run in words.
func TriedWords(device string) string {
	return "Tried on " + device + " with sample values. Each call was stopped before it was sent."
}

// The notes of a change, in this order: KeepsWorking, Renamed, Stays,
// KeptNowChanges, CallsOther, TakesAway.
func KeepsWorking(name string) string { return name + " keeps working as it is until you approve." }
func Renamed(name string) string      { return "It will be called " + name + "." }

// OneBeforeNotTaken takes the place of KeepsWorking while the device has not
// registered the change the owner approved before this one.
func OneBeforeNotTaken(device string) string {
	return device + " has not taken the change you approved before this one yet. What that one changes does not run until it does."
}

// NameTaken is the note of an add when another resource has its name.
func NameTaken(name, as string) string {
	return "You already have " + name + ", so this one will be called " + as + "."
}

// Stays names the actions whose call is the same: what was given on them holds.
func Stays(actions []string) string {
	return "Every grant and rule on " + listWith(actions, " and ") + " stays."
}

func KeptNowChanges(action, server string) string {
	return action + " now changes something in " + server + ", and people who already hold it keep it."
}

// CallsOther names an action that keeps its name and makes another call.
func CallsOther(action string) string {
	return action + " does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays."
}

// TakesAway names the actions a change removes, with what was given on them.
func TakesAway(actions []string) string {
	them := "them"
	if len(actions) == 1 {
		them = "it"
	}
	return "This change takes away " + listWith(actions, " and ") + ", and every grant and rule on " + them + "."
}

// NotTakenYet tells the owner, of a request that was refused, why: the device
// would still have made the call of before the change they approved.
func NotTakenYet(device string) string {
	return device + " had not taken the change you approved yet."
}

// WhatChanged is how an action of a change differs from the one of that name
// that runs now, one line for each thing. ran and runs are their servers.
func WhatChanged(ran, runs wire.ProposalServer, was, now wire.ProposalAction) []string {
	var out []string
	say := func(what, before, after string) {
		if before != after {
			out = append(out, what+after+". Before: "+before+".")
		}
	}
	old, server := ServerWords(ran), ServerWords(runs)
	say("Calls ", was.Tool+" in "+old, now.Tool+" in "+server)
	if ran.URL != runs.URL && old == server { // on the same host: only the rest of the address, or its mark, differs
		out = append(out, "The server is now another address at "+strings.TrimPrefix(server, "the server at ")+".")
	}
	_, m := CutMark(ran.Name)
	if _, n := CutMark(runs.Name); old == server && m != "" && n != "" && m != n {
		out = append(out, "Claude Code is signed in to another account now.")
	}
	a, b := argumentsOf(was), argumentsOf(now)
	keys := slices.Collect(maps.Keys(b))
	for k := range a {
		if _, ok := b[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		say("In the call, "+k+" is ", cmp.Or(a[k], "not there"), cmp.Or(b[k], "not there"))
	}
	say("People send: ", NeedsWithLimits(quoted(was.Needs), was.Limits), NeedsWithLimits(quoted(now.Needs), now.Limits))
	say("Comes back: ", GivesWords(was.Gives), GivesWords(now.Gives))
	if was.Changes && !now.Changes {
		out = append(out, "It no longer says that it changes something.")
	}
	gone, stood := apart(was.Prompt, now.Prompt)
	added, stands := apart(now.Prompt, was.Prompt)
	if gone != "" {
		out = append(out, "Gone from the prompt: \u201c"+gone+"\u201d")
	}
	if added != "" {
		out = append(out, "New in the prompt: \u201c"+added+"\u201d")
	}
	if !slices.Equal(stood, stands) { // under another heading, a line can say the opposite
		out = append(out, "Sentences of the prompt moved. Read the prompt again.")
	}
	return out
}

// argumentsOf is the call's arguments by name, each as compact JSON with its
// keys in order, so two that hold the same value read the same.
func argumentsOf(a wire.ProposalAction) map[string]string {
	var vs map[string]any
	d := json.NewDecoder(bytes.NewReader(a.Arguments))
	d.UseNumber() // a long id stays as it is written
	_ = d.Decode(&vs)
	out := map[string]string{}
	for k, v := range vs {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(v)
		out[k] = strings.TrimSpace(b.String())
	}
	return out
}

// quoted is needs with each choice in quotes: one choice "mom or dad" does not
// read as the two choices mom and dad.
func quoted(n wire.Needs) wire.Needs {
	n.Params = slices.Clone(n.Params)
	for i, p := range n.Params {
		n.Params[i].Choices = nil
		for _, c := range p.Choices {
			n.Params[i].Choices = append(n.Params[i].Choices, "\u201c"+c+"\u201d")
		}
	}
	return n
}

// apart is the sentences and lines of a prompt that the other does not have,
// and those that both have, each in the prompt's order.
func apart(prompt, other string) (alone string, both []string) {
	split := func(s string) []string {
		return strings.Split(strings.NewReplacer(". ", ".\n", "? ", "?\n", "! ", "!\n").Replace(s), "\n")
	}
	had := map[string]bool{}
	for _, s := range split(other) {
		had[strings.TrimSpace(s)] = true
	}
	var out []string
	for _, s := range split(prompt) {
		switch s = strings.TrimSpace(s); {
		case s == "":
		case had[s]:
			both = append(both, s)
		default:
			out = append(out, s)
		}
	}
	return strings.Join(out, " "), both
}
