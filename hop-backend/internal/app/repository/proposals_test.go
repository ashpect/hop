package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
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

	if err := repo.Decide(other, second.ID, true, []byte(`{"on":["stolen"]}`)); !errors.Is(err, ErrNotFound) {
		t.Errorf("another owner's decide: %v", err)
	}
	if got, _ := repo.Get(owner, second.ID); string(got.Body) != string(second.Body) {
		t.Errorf("another owner changed the body: %s", got.Body)
	}
	const picked = `{"server":{"kind":"connector","name":"claude.ai Google Calendar"},"actions":[],"on":["find a free slot"]}`
	if err := repo.Decide(owner, second.ID, true, []byte(picked)); err != nil {
		t.Fatal(err)
	}
	if err := repo.Decide(owner, second.ID, false, []byte(`{"on":["later"]}`)); !errors.Is(err, ErrAnswered) {
		t.Errorf("a second decide: %v", err)
	}
	if err := repo.Decide(owner, first.ID, true, nil); !errors.Is(err, ErrAnswered) {
		t.Errorf("deciding a replaced one: %v", err)
	}
	approved, err := repo.Approved(owner, []string{first.ID, second.ID})
	if err != nil || len(approved) != 1 || approved[second.ID] == nil || approved[second.ID].DecidedAt == nil ||
		string(approved[second.ID].Body) != picked {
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

// The owner's picks set every switch of a resource when it takes the
// approved proposal they came with: when it is new, and when it changes to
// it. An action that goes off keeps its grants, and its requests that wait
// are denied, as with the switch. It happens once.
func TestResourceSync_ThePicksSetTheSwitches(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	owner, asker := addUser(t, conn), addUser(t, conn)
	device, other := addDevice(t, database, owner, "MacBook"), addDevice(t, database, owner, "Home server")
	resources, proposals := NewResourceRepository(database), NewProposalRepository(database)

	// approved is an approved proposal of the key, with the picks given, an
	// hour after the last one.
	approved := func(device, key, on string) string {
		t.Helper()
		if _, err := conn.Exec(`UPDATE proposals SET decided_at = decided_at - INTERVAL 1 HOUR WHERE owner_id = ?;`, owner); err != nil {
			t.Fatal(err)
		}
		p := proposal(owner, device, key)
		if _, err := proposals.Add(p); err != nil {
			t.Fatal(err)
		}
		var picked []byte
		if on != "" {
			picked = []byte(`{"actions":[],"on":` + on + `}`)
		}
		if err := proposals.Decide(owner, p.ID, true, picked); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	const key = ".custom-a"
	// sync registers the resource and gives its switches as "a+ b-".
	sync := func(proposal string, actions ...string) (id, switches string) {
		t.Helper()
		c := wire.ClientResource{Key: key, Name: "Calendar", Kind: "custom", Proposal: proposal}
		for _, a := range actions {
			c.Actions = append(c.Actions, wire.Action{Name: a, Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}})
		}
		got, err := resources.Sync(owner, device, "MacBook", []wire.ClientResource{c})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range got[0].Actions {
			out = append(out, a.Name+map[bool]string{true: "+", false: "-"}[a.On])
		}
		return got[0].ID, strings.Join(out, " ")
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}

	first := approved(device, key, `["a"]`)
	id, got := sync(first, "a", "b")
	want("new", got, "a+ b-")
	if err := resources.Switch(owner, id, "b", true); err != nil {
		t.Fatal(err)
	}
	_, got = sync(first, "a", "b", "c")
	want("the same proposal again keeps the switches, and a new action starts on", got, "a+ b+ c+")

	grant := addGrant(t, database, owner, asker, id, "a", 0)
	waits := &Request{ID: uuid.NewString(), AskerID: asker, OwnerID: owner, ResourceID: id, ResourceName: "Calendar", Action: "a",
		SameKey: strings.Repeat("0", 64), Period: "once", State: "waiting"}
	if err := NewRequestRepository(database).Tx(func(tx *RequestTx) error { return tx.Save(waits) }); err != nil {
		t.Fatal(err)
	}
	if err := resources.Switch(owner, id, "b", false); err != nil {
		t.Fatal(err)
	}
	change := approved(device, key, `["b", "d"]`)
	_, got = sync(change, "a", "b", "d", "e")
	want("a change", got, "a- b+ d+ e-")
	if !isLive(t, conn, grant) {
		t.Error("the grant on an action the owner unpicked is gone")
	}
	q, err := NewRequestRepository(database).Get(waits.ID)
	if err != nil {
		t.Fatal(err)
	}
	want("the request that waited", q.State+" "+q.Reason, "denied action_off")

	// A switch turned after the approval, while the device is away, is the
	// owner's last word. Only the picks of a change on its way take it.
	turn := func(action string, on bool) {
		t.Helper()
		if err := resources.Switch(owner, id, action, on); err != nil {
			t.Fatal(err)
		}
	}
	onOf := func(proposal string) string {
		t.Helper()
		var body string
		if err := conn.QueryRow(`SELECT body FROM proposals WHERE id = ?`, proposal).Scan(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	others := approved(other, key, `["a"]`)
	next := approved(device, key, `["a", "b"]`)
	turn("b", false)
	turn("d", true)
	turn("d", true)
	want("the picks", onOf(next), `{"actions":[],"on":["a","d"]}`)
	want("another device's", onOf(others), `{"actions":[],"on":["a"]}`)
	_, got = sync(next, "a", "b", "d", "e")
	want("switched after the approval", got, "a+ b- d+ e-")
	turn("a", false)
	want("a change that is registered", onOf(next), `{"actions":[],"on":["a","d"]}`)
	want("an older one", onOf(change), `{"actions":[],"on":["b", "d"]}`)
	next = approved(device, key, `["b"]`)
	turn("b", false)
	want("all switched off", onOf(next), `{"actions":[],"on":[]}`)
	_, got = sync(next, "a", "b", "d", "e")
	want("all switched off", got, "a- b- d- e-")
	turn("b", true)

	// Anything else is as before: new on, kept keeps.
	_, got = sync(approved(device, key, ""), "a", "b", "f")
	want("approved with no picks", got, "a- b+ f+")
	waiting := proposal(owner, device, key)
	waiting.Body = []byte(`{"actions":[],"on":["a"]}`)
	if _, err := proposals.Add(waiting); err != nil {
		t.Fatal(err)
	}
	for what, id := range map[string]string{"one that waits": waiting.ID, "another key's": approved(device, ".custom-b", `["a"]`),
		"another device's": approved(other, key, `["a"]`), "none": "", "one that is not there": uuid.NewString()} {
		_, got = sync(id, "a", "b", "f")
		want(what, got, "a- b+ f+")
	}
}
