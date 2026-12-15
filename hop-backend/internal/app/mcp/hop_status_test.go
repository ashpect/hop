package mcp

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// What hop_status tells the sender, one state at a time.

func statusHop(status db.HopStatus, basis string) *db.Hop {
	rt, action, reason := "documents", "read", "no live grant for documents/read"
	h := &db.Hop{
		ID: "hop-1", ToHandle: "aditya", ResourceType: &rt, Action: &action,
		Status: status, StatusReason: &reason,
	}
	if basis != "" {
		h.DecisionBasis = &basis
	}
	return h
}

// Queued and dispatched mean what they say: only a request with a grant gets
// there.
func TestHopStatusReportsRealProgress(t *testing.T) {
	queued := hopStatusText(statusHop(db.HopStatusQueued, "grant:direct"), "aditya")
	if !strings.HasPrefix(queued, "QUEUED") {
		t.Errorf("an ordinary queued job: %q", queued)
	}
	inFlight := hopStatusText(statusHop(db.HopStatusDispatched, "grant:direct"), "aditya")
	if !strings.HasPrefix(inFlight, "IN FLIGHT") {
		t.Errorf("a claimed-for-execution job is in flight: %q", inFlight)
	}
}

// A request waiting for the owner is never sent: the sender sends it again
// once the owner approves, wherever they approve.
func TestHopStatusOfAWaitingRequestAsksForAResend(t *testing.T) {
	got := hopStatusText(statusHop(db.HopStatusPendingApproval, ""), "aditya")
	if !strings.HasPrefix(got, "Access request not approved yet.") {
		t.Errorf("a waiting hop starts with the note's sentence: %q", got)
	}
	if !strings.Contains(got, "Resend the hop once they approve it.") {
		t.Errorf("a waiting request needs a re-send: %q", got)
	}
	for _, untrue := range []string{"on their device", "runs by itself", "dashboard"} {
		if strings.Contains(got, untrue) {
			t.Errorf("must not contain %q: %q", untrue, got)
		}
	}
}

// Once the owner approves the ask, the request that waited on it still was
// not sent: the sender is told that the owner approved, and to send it again.
func TestHopStatusOfAnApprovedRequestAsksToSendItAgain(t *testing.T) {
	got := hopStatusText(statusHop(db.HopStatusPendingApproval, "owner-approve"), "aditya")
	want := "Access request approved. aditya approved the documents/read access request. " +
		"Resend the hop: this one was not sent."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A refused request reads back as the note's sentence alone. A rule's deny
// and the owner's reject read the same, so the sender cannot tell them apart,
// and nothing names the rule.
func TestHopStatusGivesTheNotesSentenceForARefusal(t *testing.T) {
	for _, tc := range []struct {
		basis, reason string
	}{
		{"rule:12", db.DeniedByOwner},
		{"owner-reject", db.DeniedByOwner},
		{"connection-removed", db.NotConnected},
		{"", db.NotConnected}, // a stranger
	} {
		h := statusHop(db.HopStatusDenied, tc.basis)
		h.StatusReason = &tc.reason
		if got := hopStatusText(h, "aditya"); got != tc.reason {
			t.Errorf("basis %q: got %q, want %q", tc.basis, got, tc.reason)
		}
	}
}

// A hop the injection screen refused reads back as denied, with its reason.
func TestHopStatusReportsAnInjectionDenial(t *testing.T) {
	h := statusHop(db.HopStatusDenied, "baseline-injection")
	reason := "message contains a prompt-injection attempt (instruction-override pattern)"
	h.StatusReason = &reason
	if got := hopStatusText(h, "aditya"); got != "DENIED — "+reason {
		t.Errorf("got %q", got)
	}
}

// statusHops answers hop_status's read with one row.
type statusHops struct {
	repository.HopRepository
	h *db.Hop
}

func (f statusHops) GetByID(string) (*db.Hop, error) { return f.h, nil }

// statusUsers knows the sender by the dev header, and maya by her id.
type statusUsers struct{ injUsers }

func (statusUsers) GetUserByID(id string) (*db.User, error) {
	return &db.User{ID: id, Username: "maya"}, nil
}

// hop_status names the person the request went to by username, as the hop's
// reply did, not by the word the parser read from the message.
func TestHopStatusNamesThePersonByUsername(t *testing.T) {
	rt, action, to := "calendar", "read", "maya-id"
	h := &db.Hop{ID: "hop-1", FromUserID: "dana-id", ToUserID: &to, ToHandle: "Ashish",
		ResourceType: &rt, Action: &action, Status: db.HopStatusPendingApproval}
	s := &Server{deps: Deps{Hops: statusHops{h: h}, Users: statusUsers{}, DevTrustHeader: true}}
	req := &mcpsdk.CallToolRequest{Extra: &mcpsdk.RequestExtra{Header: http.Header{senderHeader: {"dana"}}}}
	res, _, err := s.hopStatusHandler(context.Background(), req, HopStatusArgs{HopID: "hop-1"})
	if err != nil {
		t.Fatal(err)
	}
	want := "Access request not approved yet. maya hasn't approved the calendar/read access request. " +
		"Resend the hop once they approve it."
	if got := text(res); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
