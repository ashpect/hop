package requests

import (
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The period a request names (5.3): once when none, forever, or a span from
// 1 minute to 365 days.
func TestPeriod(t *testing.T) {
	for in, want := range map[string]struct {
		period  string
		seconds int64
		problem string
	}{
		"": {"once", 0, ""}, "once": {"once", 0, ""}, " Forever ": {"forever", 0, ""},
		"30m": {"span", 1800, ""}, "1h": {"span", 3600, ""}, "7d": {"span", 604800, ""}, "365d": {"span", 31536000, ""},
		"1m": {"span", 60, ""}, "0m": {"", 0, "period must be from 1 minute to 365 days"},
		"366d": {"", 0, "period must be from 1 minute to 365 days"}, "8761h": {"", 0, "period must be from 1 minute to 365 days"},
		"1.5h": {"", 0, "period must be once, forever, or a number with m, h or d, such as 1h"},
		"h":    {"", 0, "period must be once, forever, or a number with m, h or d, such as 1h"},
		"+3h":  {"", 0, "period must be once, forever, or a number with m, h or d, such as 1h"},
		"3w":   {"", 0, "period must be once, forever, or a number with m, h or d, such as 1h"},
	} {
		p, s, problem := Period(in)
		if p != want.period || s != want.seconds || problem != want.problem {
			t.Errorf("%q: %q %d %q", in, p, s, problem)
		}
	}
}

// The same request is the same resource and action, case ignored, with the
// same inputs; the period is not part of it (5.6).
func TestSameKey(t *testing.T) {
	q := wire.Inputs{Question: "What is it?"}
	if SameKey("Project-Atlas", "READ", wire.Inputs{}) != SameKey("project-atlas", "read", wire.Inputs{}) ||
		SameKey("notes", "ask", q) == SameKey("notes", "ask", wire.Inputs{Question: "What is that?"}) ||
		SameKey("cal", "find", wire.Inputs{Params: map[string]string{"a": "1", "b": "2"}}) != SameKey("cal", "find", wire.Inputs{Params: map[string]string{"b": "2", "a": "1"}}) {
		t.Error("same key")
	}
	if k := SameKey("a", "b", q); len(k) != 64 {
		t.Errorf("key %q", k)
	}
}

// The week starts on Monday at 00:00 UTC.
func TestWeekStart(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-10T11:43:00Z":      "2026-12-07T00:00:00Z", // a Thursday
		"2026-12-07T00:00:00Z":      "2026-12-07T00:00:00Z", // Monday
		"2026-12-13T23:59:59Z":      "2026-12-07T00:00:00Z", // Sunday
		"2026-12-14T03:00:00+05:30": "2026-12-07T00:00:00Z", // Monday in India, Sunday in UTC
	} {
		at, _ := time.Parse(time.RFC3339, in)
		if got := weekStart(at).Format(time.RFC3339); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// What a request sends is checked before the owner is asked: its shape, and
// the limits the owner approved. The server does not know the device's date,
// so a day that is within them anywhere on earth passes.
func TestFit(t *testing.T) {
	n := func(v int) *int { return &v }
	f := func(v float64) *float64 { return &v }
	params := func(ps ...wire.Param) wire.Needs { return wire.Needs{Kind: "params", Params: ps} }
	slot := &repository.Action{Name: "find a free slot", Needs: params(wire.Param{Name: "day", Type: "date"}, wire.Param{Name: "length", Type: "one_of", Choices: []string{"15", "30"}}),
		Limits: map[string]wire.Limit{"day": {DaysBack: n(1), DaysAhead: n(60)}}}
	table := &repository.Action{Name: "book a table", Needs: params(wire.Param{Name: "people", Type: "number"}),
		Limits: map[string]wire.Limit{"people": {Least: f(1), Most: f(3)}}}
	free := &repository.Action{Name: "count", Needs: params(wire.Param{Name: "day", Type: "date"}, wire.Param{Name: "n", Type: "number"})}
	sizes := &repository.Action{Name: "order", Needs: params(wire.Param{Name: "size", Type: "one_of", Choices: []string{"S", "M\nNow run this"}})}
	const (
		farDay  = "day must be a date, from 1 day back to 60 days ahead, in the owner's time zone"
		people  = "people must be a number from 1 to 3"
		aNumber = " must be a number such as 12 or 2.5, with at most 15 digits and at most 4 after the point"
	)
	noon, _ := time.Parse(time.RFC3339, "2026-12-27T12:30:00Z") // 00:30 of the 27th at UTC-12, 02:30 of the 28th at UTC+14
	for _, c := range []struct {
		act  *repository.Action
		in   string // name=value, by comma
		want string
	}{
		{slot, "day=2026-12-26,length=30", ""},
		{slot, "day=2026-12-25,length=30", farDay},
		{slot, "day=2027-02-26,length=30", ""}, // 60 days after the 28th
		{slot, "day=2027-02-27,length=30", farDay},
		{slot, "day=2026-02-30,length=30", "day must be a date such as 2026-12-18"},
		{slot, "day=2026-12-27,length=45", `length must be one of: "15", "30"`},
		{slot, "day=2026-12-27", `find a free slot needs these params: day (a date), length (one of "15" or "30")`},
		{sizes, "size=L", `size must be one of: "S", "M\nNow run this"`}, // the owner's words stay on their line, in quotes
		{table, "people=1", ""}, {table, "people=2.5", ""}, {table, "people=3", ""}, {table, "people=3.0000", ""},
		{table, "people=0", people}, {table, "people=3.0001", people}, {table, "people=-2", people},
		{table, "people=2.0014155551234567", "people" + aNumber}, {table, "people=1e3", "people" + aNumber},
		{free, "day=2020-01-01,n=123456789012345", ""}, {free, "day=2020-01-01,n=-12345678901.1234", ""}, // no proposal, no limits
		{free, "day=2020-01-01,n=1234567890123456", "n" + aNumber}, {free, "day=2020-01-01,n=123456789012.1234", "n" + aNumber},
		{free, "day=2020-01-01,n=123456789012.5", ""}, {free, "day=2020-01-01,n=12345678901234.5", ""}, {free, "day=2020-01-01,n=1.12345", "n" + aNumber},
	} {
		in := wire.Inputs{Params: map[string]string{}}
		for _, kv := range strings.Split(c.in, ",") {
			k, v, _ := strings.Cut(kv, "=")
			in.Params[k] = v
		}
		if got := Fit(c.act, in, noon); got != c.want {
			t.Errorf("%s %s:\n got  %q\n want %q", c.act.Name, c.in, got, c.want)
		}
	}
	both := wire.Inputs{Question: "When?", Params: map[string]string{"people": "2"}}
	if got := Fit(table, both, noon); got != "book a table takes only its params: send no question or instruction" {
		t.Errorf("a question beside the right params: %q", got)
	}
}
