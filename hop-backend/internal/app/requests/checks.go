package requests

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// maxText is the longest question or instruction, in characters.
const maxText = 4000

// Period reads the period of a request (docs/internals.md, 5.3): once when
// none is named, forever, or a whole number and m, h or d, from 1 minute to
// 365 days. seconds is set for a span only.
func Period(s string) (period string, seconds int64, problem string) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "once":
		return "once", 0, ""
	case "forever":
		return "forever", 0, ""
	}
	unit := map[byte]int64{'m': 60, 'h': 3600, 'd': 86400}[s[len(s)-1]]
	n, err := strconv.ParseInt(s[:len(s)-1], 10, 64)
	if unit == 0 || err != nil || strings.HasPrefix(s, "+") {
		return "", 0, "period must be once, forever, or a number with m, h or d, such as 1h"
	}
	if n < 1 || n > 365*86400/unit {
		return "", 0, "period must be from 1 minute to 365 days"
	}
	return "span", n * unit, ""
}

// Clean trims what a request sends for its action.
func Clean(a wire.RequestArgs) wire.Inputs {
	in := wire.Inputs{Question: strings.TrimSpace(a.Question), Instruction: strings.TrimSpace(a.Instruction)}
	if len(a.Params) > 0 {
		in.Params = map[string]string{}
		for k, v := range a.Params {
			in.Params[k] = strings.TrimSpace(v)
		}
	}
	return in
}

// SameKey says which requests are "the same request" (5.6): the resource and
// the action as sent, case ignored, and the inputs. The period is not part
// of it. encoding/json writes map keys in order.
func SameKey(resource, action string, in wire.Inputs) string {
	b, _ := json.Marshal(in) // strings only: it always encodes
	sum := sha256.Sum256([]byte(strings.ToLower(resource) + "\n" + strings.ToLower(action) + "\n" + string(b)))
	return hex.EncodeToString(sum[:])
}

// number is a number of at most 15 digits, which a float64 holds exactly, and
// at most 4 after the point: no room there for a message past the owner's limits.
var number = regexp.MustCompile(`^-?([0-9]{1,15}|[0-9]{1,14}\.[0-9]|[0-9]{1,13}\.[0-9]{2}|[0-9]{1,12}\.[0-9]{3}|[0-9]{1,11}\.[0-9]{4})$`)

// Fit checks what a request sends against what its action needs (part 2,
// "What an action needs and gives") and the limits the owner approved, before
// the owner is asked. It returns the bad call's text, or "".
func Fit(act *repository.Action, in wire.Inputs, now time.Time) string {
	action, needs := act.Name, act.Needs
	tooLong := func(what, s string) string {
		if utf8.RuneCountInString(s) > maxText {
			return "the " + what + " is too long (at most 4000 characters)"
		}
		return ""
	}
	switch needs.Kind {
	case "question":
		if in.Question == "" || in.Instruction != "" || in.Params != nil {
			return action + " needs a question"
		}
		return tooLong("question", in.Question)
	case "instruction":
		if in.Instruction == "" || in.Question != "" || in.Params != nil {
			return action + " needs an instruction"
		}
		return tooLong("instruction", in.Instruction)
	case "params":
		var names, takes []string
		for _, p := range needs.Params {
			names = append(names, p.Name)
			w := "a date"
			switch p.Type {
			case "number":
				w = "a number"
			case "one_of":
				w = "one of " + orList(quoted(p.Choices))
			}
			takes = append(takes, p.Name+" ("+w+")")
		}
		sent := make([]string, 0, len(in.Params))
		for k := range in.Params {
			sent = append(sent, k)
		}
		slices.Sort(sent)
		want := slices.Sorted(slices.Values(names))
		if !slices.Equal(sent, want) {
			return action + " needs these params: " + strings.Join(takes, ", ")
		}
		if in.Question != "" || in.Instruction != "" {
			return action + " takes only its params: send no question or instruction"
		}
		for _, p := range needs.Params {
			v, l := in.Params[p.Name], act.Limits[p.Name]
			switch p.Type {
			case "date":
				if _, err := time.Parse(time.DateOnly, v); err != nil {
					return p.Name + " must be a date such as 2026-12-18"
				}
				if l.DaysBack == nil || l.DaysAhead == nil {
					continue
				}
				// ponytail: the device counts from its own date, which hop does not
				// know, so a day that is within the limits anywhere on earth (UTC-12
				// to UTC+14) passes, and the device has the last word on the day at
				// the edge. The device could send its offset, if that ever matters.
				first := now.UTC().Add(-12*time.Hour).AddDate(0, 0, -*l.DaysBack).Format(time.DateOnly)
				last := now.UTC().Add(14*time.Hour).AddDate(0, 0, *l.DaysAhead).Format(time.DateOnly)
				if v < first || v > last {
					return p.Name + " must be " + words.ParamWords(p, l) + ", in the owner's time zone"
				}
			case "number":
				if !number.MatchString(v) {
					return p.Name + " must be a number such as 12 or 2.5, with at most 15 digits and at most 4 after the point"
				}
				if f, _ := strconv.ParseFloat(v, 64); l.Least != nil && l.Most != nil && (f < *l.Least || f > *l.Most) {
					return p.Name + " must be " + words.ParamWords(p, l)
				}
			case "one_of":
				if !slices.Contains(p.Choices, v) {
					return p.Name + " must be one of: " + strings.Join(quoted(p.Choices), ", ")
				}
			}
		}
		return ""
	}
	if in.Question != "" || in.Instruction != "" || in.Params != nil {
		return action + " needs nothing: send no question, instruction or params"
	}
	return ""
}

// quoted puts each choice in quotes it cannot close: a choice is the owner's
// text, inside hop's own sentence to the asker's agent.
func quoted(choices []string) []string {
	out := make([]string, len(choices))
	for i, c := range choices {
		out[i] = strconv.Quote(c)
	}
	return out
}

// orList joins "a", "a or b", "a, b or c".
func orList(xs []string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " or " + xs[len(xs)-1]
}

// weekStart is Monday 00:00 UTC of the week of now (part 2, "The question
// budget").
func weekStart(now time.Time) time.Time {
	d := now.UTC().Truncate(24 * time.Hour)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}
