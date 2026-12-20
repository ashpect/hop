package requests

import (
	"testing"
	"time"
)

// The old path answers within 45 seconds of the call's start: under the 60
// seconds Claude Code waits for a first byte (decision 7 of the build).
func TestRunWaitIsUnderSixtySeconds(t *testing.T) {
	if RunWait != 45*time.Second || RunWait >= 60*time.Second {
		t.Errorf("RunWait is %s, want 45 seconds", RunWait)
	}
	if s := NewService(nil, nil, nil, nil, nil, Config{}); s.runWait != RunWait {
		t.Errorf("a new service waits %s, want RunWait", s.runWait)
	}
}
