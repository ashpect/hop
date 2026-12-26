package words

import (
	"net/url"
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

// ServerWords is the server in words: a connector's name without
// "claude.ai " ("Google Calendar"), or "the server at printer.example.com".
func ServerWords(s wire.ProposalServer) string {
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

// The notes of a change, in this order: KeepsWorking, Renamed, PeopleKeep,
// KeptNowChanges, TakesAway.
func KeepsWorking(name string) string { return name + " keeps working as it is until you approve." }
func Renamed(name string) string      { return "It will be called " + name + "." }

const PeopleKeep = "People who already hold an action keep it."

func KeptNowChanges(action, server string) string {
	return action + " now changes something in " + server + ", and people who already hold it keep it."
}

// TakesAway names the actions a change removes, with their grants.
func TakesAway(actions []string) string {
	if len(actions) == 1 {
		return "This change takes away " + actions[0] + ", and every grant on it."
	}
	return "This change takes away " + listWith(actions, " and ") + ", and every grant on them."
}
