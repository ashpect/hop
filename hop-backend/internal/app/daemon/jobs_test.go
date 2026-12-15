package daemon

import (
	"encoding/json"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// The payload of a claimed pull job (docs/daemon.md §3.5).

type jobUsers struct {
	repository.UserRepository
}

func (jobUsers) GetUserByID(id string) (*db.User, error) {
	return &db.User{ID: id, Username: "maya"}, nil
}

// A job is a request with a grant, and its payload is the push dispatch's,
// schema_version 1, byte for byte: the cleaned instruction, and nothing that
// asks the daemon for a decision, even from a hop that carries an ask's id.
func TestAJobIsAPlainVersionOneRequest(t *testing.T) {
	rt, action, instr := "documents", "read", "send the launch deck"
	to, ask := "recv-1", "req-1"
	s := NewDaemonService(nil, jobUsers{}, nil, nil, false)
	job, err := s.buildJob(&db.Hop{
		ID: "hop-1", FromUserID: "sender-1", ToUserID: &to, ToHandle: "aditya",
		ResourceType: &rt, Action: &action, Message: "raw", Instruction: &instr,
		Status: db.HopStatusDispatched, ApprovalRequestID: &ask,
	})
	if err != nil {
		t.Fatalf("buildJob: %v", err)
	}
	b, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema_version":1,"hop_id":"hop-1","from":{"user_id":"sender-1","username":"maya"},` +
		`"to_user_id":"recv-1","scope":{"resource_type":"documents","action":"read"},"message":"send the launch deck"}`
	if string(b) != want {
		t.Errorf("job\n got %s\nwant %s", b, want)
	}
}
