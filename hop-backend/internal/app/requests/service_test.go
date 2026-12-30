package requests

import (
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// The old path answers within 45 seconds of the call's start: under the 60
// seconds Claude Code waits for a first byte (decision 7 of the build).
func TestRunWaitIsUnderSixtySeconds(t *testing.T) {
	if RunWait != 45*time.Second || RunWait >= 60*time.Second {
		t.Errorf("RunWait is %s, want 45 seconds", RunWait)
	}
	if s := NewService(nil, nil, nil, nil, nil, Config{}); s.runWait != RunWait || s.liveTry != LiveTry {
		t.Errorf("a new service waits %s for a run and %s for a poll, want RunWait and LiveTry", s.runWait, s.liveTry)
	}
}

// overtaken is a table in which something ended the row since it was read.
type overtaken struct {
	repository.RequestRepository
	now *repository.Request
}

func (o overtaken) Tell(string, string) (repository.Handed, error) {
	return repository.Handed{}, repository.ErrWithheld
}
func (o overtaken) Get(string) (*repository.Request, error) { return o.now, nil }

// PEN14: a result that is withheld in the moment it is fetched is answered as one
// that was withheld before: denied, and not failed as one taken back.
func TestTellAResultWithheldSinceItWasRead(t *testing.T) {
	for reason, want := range map[string]string{"changed": "denied", "revoked": "denied", "taken_back": "failed", "not_delivered": "failed"} {
		s := NewService(nil, nil, nil, overtaken{now: &repository.Request{ID: "r", State: "ran", Reason: reason}}, nil, Config{})
		if got := s.tell(&repository.Request{ID: "r", State: "ran", ResultKind: "text"}); got.Outcome.State != want {
			t.Errorf("%s: %+v, want %s", reason, got, want)
		}
	}
}
