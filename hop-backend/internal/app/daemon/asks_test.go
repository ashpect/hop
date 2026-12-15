package daemon

import (
	"context"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// oneAsk hands out one waiting ask, from mallory with the display name name.
type oneAsk struct {
	repository.AccessRequestRepository
	name string
}

func (f oneAsk) ClaimNextAsk(string) (*repository.WaitingAsk, error) {
	return &repository.WaitingAsk{RequestID: "req-1", Sender: "mallory", SenderName: f.name, Scope: "calendar/read"}, nil
}

// wire-1: the notification names the asker by display name only when the
// name follows the rule of every sentence Hop writes (user.DisplayName). A
// name that poses as someone else, with bracket-like letters of another
// script or a run of blank Hangul fillers, goes out empty, and the card shows
// the username alone. The fillers are Hangul letters, so a name all in Hangul
// with a run of them goes out empty too.
func TestAnAskCarriesOnlyAOneScriptName(t *testing.T) {
	for raw, want := range map[string]string{
		"Priya ᑕpriyaᑐ": "", // Canadian Syllabics that look like brackets
		"Mom ᐸmomᐳ":     "",
		"Priya" + strings.Repeat(string(rune(0x3164)), 50): "", // U+3164, a Hangul filler, looks blank
		"김민수" + strings.Repeat(string(rune(0x3164)), 50):   "",
		"김민수" + strings.Repeat(string(rune(0xFFA0)), 50):   "",
		"김민수":        "김민수",
		"Priya Shah": "Priya Shah",
		"":           "",
	} {
		s := NewDaemonService(authDaemons{d: pullDaemon}, nil, emptyQueue{}, oneAsk{name: raw}, false)
		_, ask, err := s.NextJob(context.Background(), &pullDaemon, 0, true)
		if err != nil || ask == nil {
			t.Fatalf("%q: ask %+v, err %v", raw, ask, err)
		}
		if ask.Sender != "mallory" || ask.SenderName != want {
			t.Errorf("%q: sender %q, sender_name %q; want mallory and %q", raw, ask.Sender, ask.SenderName, want)
		}
	}
}
