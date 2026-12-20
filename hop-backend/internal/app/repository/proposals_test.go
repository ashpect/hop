package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// addDevice gives the owner a device and returns its id.
func addDevice(t *testing.T, database *db.DB, owner, name string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(uuid.NewString()))
	d, err := NewDeviceRepository(database).Create(owner, usernameOf(t, database.Conn(), owner), name, hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatal(err)
	}
	return d.ID
}

func proposal(owner, device, key string) *Proposal {
	return &Proposal{ID: uuid.NewString(), OwnerID: owner, DeviceID: device, Agent: "Claude Code", Kind: "add", Key: key,
		Name: "Calendar", Body: []byte(`{"server":{"kind":"connector","name":"claude.ai Google Calendar"},"actions":[]}`)}
}

// A new draft of a key replaces the waiting one, an id that exists is
// refused and changes nothing, and a proposal is answered once.
func TestProposalRepository_AddReplaceDecide(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	owner, other := addUser(t, conn), addUser(t, conn)
	device := addDevice(t, database, owner, "MacBook")
	repo := NewProposalRepository(database)

	first, second := proposal(owner, device, ".custom-a"), proposal(owner, device, ".custom-a")
	if n, err := repo.Add(first); err != nil || n != 0 {
		t.Fatalf("first: %d %v", n, err)
	}
	if n, err := repo.Add(second); err != nil || n != 1 {
		t.Fatalf("second: %d %v", n, err)
	}
	again := *second
	again.Kind = "change"
	if _, err := repo.Add(&again); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("an id that exists: %v", err)
	}
	states, err := repo.States(device, []string{first.ID, second.ID, "nope"})
	if err != nil || len(states) != 2 || states[first.ID] != "replaced" || states[second.ID] != "waiting" {
		t.Fatalf("states: %v %v", states, err)
	}
	if states, _ := repo.States(addDevice(t, database, owner, "Home server"), []string{second.ID}); len(states) != 0 {
		t.Errorf("another device's states: %v", states)
	}

	got, err := repo.Get(owner, second.ID)
	if err != nil || got.DeviceName != "MacBook" || got.Kind != "add" || got.Key != ".custom-a" || string(got.Body) != string(second.Body) ||
		got.State != "waiting" || got.DecidedAt != nil || time.Since(got.CreatedAt) > time.Minute {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := repo.Get(other, second.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another owner's get: %v", err)
	}
	if list, err := repo.Waiting(owner); err != nil || len(list) != 1 || list[0].ID != second.ID {
		t.Errorf("waiting: %v %v", list, err)
	}

	if err := repo.Decide(other, second.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("another owner's decide: %v", err)
	}
	if err := repo.Decide(owner, second.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := repo.Decide(owner, second.ID, false); !errors.Is(err, ErrAnswered) {
		t.Errorf("a second decide: %v", err)
	}
	if err := repo.Decide(owner, first.ID, true); !errors.Is(err, ErrAnswered) {
		t.Errorf("deciding a replaced one: %v", err)
	}
	approved, err := repo.Approved(owner, []string{first.ID, second.ID})
	if err != nil || len(approved) != 1 || approved[second.ID] == nil || approved[second.ID].DecidedAt == nil {
		t.Fatalf("approved: %v %v", approved, err)
	}
	if none, err := repo.Approved(other, []string{second.ID}); err != nil || len(none) != 0 {
		t.Errorf("another owner's approved: %v %v", none, err)
	}
	if list, _ := repo.Waiting(owner); len(list) != 0 {
		t.Errorf("waiting after the answer: %v", list)
	}

	// Removing the device: what waits is gone, what was answered stays.
	third := proposal(owner, device, ".custom-b")
	if _, err := repo.Add(third); err != nil {
		t.Fatal(err)
	}
	if err := NewDeviceRepository(database).Remove(owner, device); err != nil {
		t.Fatal(err)
	}
	if states, _ := repo.States(device, []string{second.ID, third.ID}); states[second.ID] != "approved" || states[third.ID] != "gone" {
		t.Errorf("after the device is removed: %v", states)
	}
	// A draft that comes after the removal waits nowhere.
	if _, err := repo.Add(proposal(owner, device, ".custom-c")); !errors.Is(err, ErrNotFound) {
		t.Errorf("a draft of a removed device: %v", err)
	}
	if list, _ := repo.Waiting(owner); len(list) != 0 {
		t.Errorf("waiting after the removal: %v", list)
	}
	if ok, err := repo.HasApproved(device, ".custom-a"); err != nil || !ok {
		t.Errorf("has approved: %v %v", ok, err)
	}
	if ok, err := repo.HasApproved(device, ".custom-b"); err != nil || ok {
		t.Errorf("has approved, of a key never approved: %v %v", ok, err)
	}
}

// At most 5 proposals wait on a device, also when drafts come at once; a
// draft of a key that waits takes its place and is not counted.
func TestProposalRepository_FiveWaitPerDevice(t *testing.T) {
	database := testDB(t)
	owner := addUser(t, database.Conn())
	device := addDevice(t, database, owner, "MacBook")
	repo := NewProposalRepository(database)
	var mu sync.Mutex
	var wg sync.WaitGroup
	added, refused := map[string]bool{}, 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := proposal(owner, device, ".custom-"+uuid.NewString()[:12])
			_, err := repo.Add(p)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				added[p.Key] = true
			case errors.Is(err, ErrTooMany):
				refused++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(added) != 5 || refused != 3 {
		t.Fatalf("added %d, refused %d", len(added), refused)
	}
	for key := range added {
		if n, err := repo.Add(proposal(owner, device, key)); err != nil || n != 1 {
			t.Errorf("a new draft of a waiting key: %d %v", n, err)
		}
		break
	}
	if _, err := repo.Add(proposal(owner, device, ".custom-sixth")); !errors.Is(err, ErrTooMany) {
		t.Errorf("a sixth: %v", err)
	}
	// Another device of the owner has its own 5.
	if _, err := repo.Add(proposal(owner, addDevice(t, database, owner, "Home server"), ".custom-sixth")); err != nil {
		t.Errorf("another device: %v", err)
	}
}

// Sync keeps the proposal a custom resource names, changes it, clears it,
// and keeps nothing that cannot be a proposal's id.
func TestResourceSync_KeepsTheProposal(t *testing.T) {
	database := testDB(t)
	owner := addUser(t, database.Conn())
	device := addDevice(t, database, owner, "MacBook")
	resources := NewResourceRepository(database)
	custom := func(proposal string) []wire.ClientResource {
		return []wire.ClientResource{{Key: ".custom-a", Name: "Calendar", Kind: "custom", About: "Set up by Claude Code", Proposal: proposal,
			Actions: []wire.Action{{Name: "find a free slot", Needs: wire.Needs{Kind: "nothing"},
				Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list"}}}}}}}
	}
	one, two := uuid.NewString(), uuid.NewString()
	for _, c := range []struct{ sent, want string }{{one, one}, {one, one}, {two, two}, {"", ""}, {two + "-and-more", ""}} {
		if _, err := resources.Sync(owner, device, "MacBook", custom(c.sent)); err != nil {
			t.Fatal(err)
		}
		list, err := resources.List(owner)
		if err != nil || len(list) != 1 || list[0].ProposalID != c.want {
			t.Fatalf("sent %q: %+v %v", c.sent, list, err)
		}
		if got, _ := resources.Named(owner, "Calendar"); got.ProposalID != c.want {
			t.Errorf("named, sent %q: %q", c.sent, got.ProposalID)
		}
	}
}
