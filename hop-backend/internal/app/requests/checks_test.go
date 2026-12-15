package requests

import (
	"testing"
	"time"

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
