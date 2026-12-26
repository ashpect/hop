package client

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	openOnMac = func(string) error { return nil } // hop run's door opens Change server's page: never in a test
	olderDoor = "127.0.0.1:9"                     // never the door of a real hop run on this Mac
	waitEvery, turnEvery = 50*time.Millisecond, 50*time.Millisecond
	// the newest Hop is asked for at once and often
	releaseFirst, releaseEvery = 10*time.Millisecond, 50*time.Millisecond
	postWait = 10 * time.Millisecond // a result handed in again: no need to wait a second in a test
	os.Exit(m.Run())
}

const deviceToken = "hopd_9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

// fakeServer plays the hop server to the contract (docs/internals.md,
// part 4): sign in, register the device, sync resources, report agents, the
// work poll, results, keys, and one owner route for the door.
type fakeServer struct {
	*httptest.Server
	mu             sync.Mutex
	token, id      string                  // the credential and the id it gives a device it adds
	verdict        int                     // the sign in's answer after the first poll: 0 approves, else this status
	pollUser       string                  // who approved the sign in in the browser: maya unless set
	polls          int                     // device sign in polls
	removed        bool                    // the device was removed: its credential stops working
	answerRequests bool                    // the device's switch
	queue          []wire.Run              // runs waiting for a work poll
	workQueries    []string                // the query of every work poll
	workAnswers    []wire.Work             // the answer to each of them
	old            bool                    // answers the work poll as a server from before stop, taken and now
	stopIDs        map[string]bool         // ids the work poll answers in stop when the device names them
	takenIDs       map[string]bool         // ids the work poll answers in taken when the device names them
	resultStatus   map[string]int          // the status a result of this id gets, when not 0; nothing is recorded
	resultPosts    map[string]int          // how many times a result of this id was posted
	syncs          [][]wire.ClientResource // every resource sync
	agents         [][]wire.Agent
	results        map[string]wire.Result
	keys           []string // labels of the keys made
	revoked        []string
	ownerCalls     []*http.Request // owner routes reached through the door
	ownerBodies    []string
	accounts       map[string]string // username to password, for register and login
	logins         []string          // the bodies of register and login
	waitingN       int               // requests that wait on the owner
	asksN          int               // people who ask to connect
	deviceIDs      []string          // the device_id of each POST /api/v1/devices
	signouts       int               // POST /api/v1/client/signout that ended the credential
	signoutStatus  int               // its answer, when not 0: as an older server, or one that fails
	holdRoute      string            // a call of this route says it came on hold, then waits there to be let go
	hold           chan struct{}
	refuseKey      string            // a resource sync that holds this key is refused with 400
	refuseAll      bool              // every resource sync is refused with 400
	oldCheck       bool              // refuses a file or folder without read, ask and write, as a server from before linked folders
	proposals      map[string]string // proposal id to its state
	proposalKeys   map[string]string // proposal id to its key
	proposalIns    []wire.ProposalIn // every proposal posted
	proposalStatus int               // when not 0, the answer of a post: a 5xx keeps the proposal, a 4xx does not
	proposalText   string
	decides        []string // the body of every POST /api/v1/proposals/decide
	decideStatus   int      // when not 0, its answer
	proposalGets   int      // GET /api/v1/client/proposals
	proposalsN     int      // the agents' requests in GET /api/v1/requests
}

func newFakeServer(t *testing.T) *fakeServer {
	f := &fakeServer{token: deviceToken, id: "c4e8a2f6-1d3b-4f9a-a7c5-0e2d8b6f1a94", answerRequests: true, results: map[string]wire.Result{},
		accounts: map[string]string{"maya": "maya-password-1"}, stopIDs: map[string]bool{}, takenIDs: map[string]bool{},
		resultStatus: map[string]int{}, resultPosts: map[string]int{}, proposals: map[string]string{}, proposalKeys: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	auth := r.Header.Get("Authorization")
	asDevice := auth == "Bearer "+f.token && !f.removed
	route := r.Method + " " + r.URL.Path
	if hold := f.hold; hold != nil && route == f.holdRoute {
		f.mu.Unlock()
		hold <- struct{}{}
		<-hold
		f.mu.Lock()
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/client/") && !asDevice {
		http.Error(w, "unknown or removed device", http.StatusUnauthorized)
		return
	}
	switch {
	case route == "POST /api/v1/device/start":
		writeJSON(w, 200, map[string]any{"user_code": "HOP-7F3KQZ", "device_secret": "s3cret",
			"verify_url": f.URL + "/device?code=HOP-7F3KQZ", "expires_in": 60, "interval": 1})
	case route == "POST /api/v1/device/poll":
		switch f.polls++; {
		case f.polls == 1 || f.verdict == http.StatusAccepted:
			writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
		case f.verdict != 0:
			http.Error(w, "this sign in is over", f.verdict)
		default:
			who := cmp.Or(f.pollUser, "maya")
			writeJSON(w, 200, map[string]string{"id": "u-" + who, "username": who, "name": "Maya Iyer", "email": who + "@example.com", "token": "jwt-" + who})
		}
	case route == "POST /api/v1/register":
		var req map[string]string
		json.Unmarshal(body, &req)
		f.logins = append(f.logins, string(body))
		if _, ok := f.accounts[req["username"]]; ok {
			http.Error(w, "This username is already taken", http.StatusConflict)
			return
		}
		f.accounts[req["username"]] = req["password"]
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{"id": "u-" + req["username"], "username": req["username"]})
	case route == "POST /api/v1/login":
		var req map[string]string
		json.Unmarshal(body, &req)
		f.logins = append(f.logins, string(body))
		req["username"] = strings.ToLower(req["username"]) // MySQL compares names in any case
		switch pw, ok := f.accounts[req["username"]]; {
		case !ok:
			http.Error(w, "User not found", http.StatusNotFound)
		case pw != req["password"]:
			http.Error(w, "Invalid password", http.StatusUnauthorized)
		default:
			writeJSON(w, 200, map[string]string{"id": "u-" + req["username"], "username": req["username"], "token": "jwt-maya"})
		}
	case route == "POST /api/v1/devices":
		if auth != "Bearer jwt-maya" && auth != "Bearer jwt-"+f.pollUser {
			http.Error(w, "sign in with a web session to add a device", http.StatusForbidden)
			return
		}
		f.removed = false // the device is added again
		var req wire.RegisterDeviceRequest
		json.Unmarshal(body, &req)
		f.deviceIDs = append(f.deviceIDs, req.DeviceID)
		writeJSON(w, 200, wire.RegisterDeviceResponse{Token: f.token, Device: wire.Device{
			ID: f.id, Ident: "hop@maya-macbook", Name: req.Name, Online: true, AnswerRequests: true}})
	case route == "POST /api/v1/client/signout":
		if f.signoutStatus != 0 {
			http.Error(w, "404 page not found", f.signoutStatus)
			return
		}
		f.removed, f.signouts = true, f.signouts+1 // the credential ends
		writeJSON(w, 200, map[string]string{"status": "signed out"})
	case route == "GET /api/v1/client/me":
		me := wire.ClientMe{Owner: wire.Person{Username: "maya", Name: "Maya Iyer"}}
		me.Device.ID, me.Device.Ident, me.Device.Name, me.Device.AnswerRequests = f.id, "hop@maya-macbook", "MacBook", f.answerRequests
		writeJSON(w, 200, me)
	case route == "PUT /api/v1/client/resources":
		var req wire.SyncResourcesRequest
		json.Unmarshal(body, &req)
		f.syncs = append(f.syncs, req.Resources)
		for _, res := range req.Resources {
			if f.refuseAll || (f.refuseKey != "" && res.Key == f.refuseKey) {
				http.Error(w, fmt.Sprintf("resource %q: refused by the fake server", res.Name), http.StatusBadRequest)
				return
			}
			if f.oldCheck && res.Kind != "custom" && len(res.Actions) != 3 {
				http.Error(w, fmt.Sprintf("resource %q: a file or folder has exactly the actions read, ask and write", res.Name), http.StatusBadRequest)
				return
			}
		}
		out := wire.SyncResourcesResponse{Resources: []wire.SyncedResource{}}
		for _, res := range req.Resources {
			sr := wire.SyncedResource{Key: res.Key, ID: "id-" + res.Key, Name: res.Name}
			for _, a := range res.Actions {
				sr.Actions = append(sr.Actions, wire.SyncedAction{Name: a.Name})
			}
			out.Resources = append(out.Resources, sr)
		}
		writeJSON(w, 200, out)
	case route == "POST /api/v1/client/proposals":
		var in wire.ProposalIn
		json.Unmarshal(body, &in)
		if f.proposalStatus/100 == 4 {
			http.Error(w, f.proposalText, f.proposalStatus)
			return
		}
		if in.Kind == "change" && !f.liveKey(in.Key) { // as the server: registered, or approved
			http.Error(w, "there is no custom resource with this key on this device to change", http.StatusBadRequest)
			return
		}
		f.proposalIns = append(f.proposalIns, in)
		replaced := 0
		for id, key := range f.proposalKeys {
			if key == in.Key && f.proposals[id] == "waiting" {
				f.proposals[id], replaced = "replaced", 1
			}
		}
		f.proposals[in.ID], f.proposalKeys[in.ID] = "waiting", in.Key
		if f.proposalStatus != 0 {
			http.Error(w, "bad gateway", f.proposalStatus)
			return
		}
		writeJSON(w, 200, map[string]any{"proposal": map[string]any{"id": in.ID, "state": "waiting", "replaced": replaced}})
	case route == "GET /api/v1/client/proposals":
		f.proposalGets++
		out := wire.ProposalStates{Proposals: []wire.ProposalState{}}
		for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
			state := f.proposals[id]
			if state == "" {
				state = "gone"
			}
			out.Proposals = append(out.Proposals, wire.ProposalState{ID: id, State: state})
		}
		writeJSON(w, 200, out)
	case route == "POST /api/v1/proposals/decide":
		var req struct {
			ID     string   `json:"proposal_id"`
			Answer string   `json:"answer"`
			On     []string `json:"on"`
		}
		json.Unmarshal(body, &req)
		f.decides = append(f.decides, string(body))
		if f.decideStatus != 0 || !asDevice || f.proposals[req.ID] != "waiting" {
			http.Error(w, "this proposal is no longer waiting", cmp.Or(f.decideStatus, http.StatusConflict))
			return
		}
		f.proposals[req.ID] = map[string]string{"approve": "approved", "deny": "denied"}[req.Answer]
		writeJSON(w, 200, map[string]any{"proposal": map[string]string{"id": req.ID}})
	case route == "PUT /api/v1/client/agents":
		var req wire.AgentsRequest
		json.Unmarshal(body, &req)
		f.agents = append(f.agents, req.Agents)
		writeJSON(w, 200, map[string]string{"status": "saved"})
	case route == "GET /api/v1/client/work":
		f.workQueries = append(f.workQueries, r.URL.RawQuery)
		var work wire.Work
		work.Device.AnswerRequests = f.answerRequests
		work.Runs, work.Stop, work.Taken = []wire.Run{}, []string{}, []string{}
		work.Now = time.Now().UTC().Format(time.RFC3339)
		n := 4
		if r.URL.Query().Get("max") != "" {
			n = int(r.URL.Query().Get("max")[0] - '0')
		}
		for len(f.queue) > 0 && len(work.Runs) < n {
			work.Runs, f.queue = append(work.Runs, f.queue[0]), f.queue[1:]
		}
		if running := r.URL.Query().Get("running"); running != "" && !f.old {
			for _, id := range strings.Split(running, ",") {
				if f.stopIDs[id] {
					work.Stop = append(work.Stop, id)
				} else if f.takenIDs[id] {
					work.Taken = append(work.Taken, id)
				}
			}
		}
		if len(work.Runs)+len(work.Stop)+len(work.Taken) == 0 {
			f.mu.Unlock()
			time.Sleep(20 * time.Millisecond) // a short long poll
			f.mu.Lock()
		}
		f.workAnswers = append(f.workAnswers, work)
		if f.old {
			writeJSON(w, 200, map[string]any{"device": work.Device, "runs": work.Runs})
			return
		}
		writeJSON(w, 200, work)
	case strings.HasPrefix(route, "POST /api/v1/client/results/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/client/results/")
		f.resultPosts[id]++
		if status := f.resultStatus[id]; status != 0 {
			http.Error(w, "the fake server did not take it", status)
			return
		}
		if _, ok := f.results[id]; ok {
			http.Error(w, "this run already has its result", http.StatusConflict)
			return
		}
		var res wire.Result
		json.Unmarshal(body, &res)
		f.results[id] = res
		writeJSON(w, 200, map[string]string{"status": "recorded"})
	case route == "POST /api/v1/keys":
		var req map[string]string
		json.Unmarshal(body, &req)
		f.keys = append(f.keys, req["label"])
		writeJSON(w, 200, map[string]string{"id": fmt.Sprintf("key-%d", len(f.keys)), "key": "hop_0123456789abcdef", "prefix": "hop_01234567", "label": req["label"]})
	case route == "POST /api/v1/keys/revoke":
		var req map[string]string
		json.Unmarshal(body, &req)
		f.revoked = append(f.revoked, req["id"])
		writeJSON(w, 200, map[string]string{"status": "revoked"})
	case strings.HasPrefix(r.URL.Path, "/api/v1/"):
		if !asDevice && auth != "Bearer jwt-maya" {
			http.Error(w, "missing or malformed Authorization: Bearer <token>", http.StatusUnauthorized)
			return
		}
		f.ownerCalls = append(f.ownerCalls, r.Clone(r.Context()))
		f.ownerBodies = append(f.ownerBodies, string(body))
		w.Header().Set("Access-Control-Allow-Origin", "*")
		requests, asks := make([]any, 0, f.waitingN), make([]any, 0, f.asksN)
		for range f.waitingN {
			requests = append(requests, map[string]string{"id": "r"})
		}
		for range f.asksN {
			asks = append(asks, map[string]string{"username": "dev"})
		}
		proposals := make([]any, 0, f.proposalsN)
		for range f.proposalsN {
			proposals = append(proposals, map[string]string{"agent": "Claude Code"})
		}
		writeJSON(w, 200, map[string]any{"requests": requests, "connections": asks, "proposals": proposals, "path": r.URL.Path, "query": r.URL.RawQuery})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeServer) push(runs ...wire.Run) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = append(f.queue, runs...)
}

// result waits for the result of a run.
func (f *fakeServer) result(t *testing.T, id string) wire.Result {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		res, ok := f.results[id]
		f.mu.Unlock()
		if ok {
			return res
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no result for %s", id)
	return wire.Result{}
}

// named is the ids every work poll named in running, one list a poll.
func (f *fakeServer) named() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, q := range f.workQueries {
		v, _ := url.ParseQuery(q)
		var ids []string
		if running := v.Get("running"); running != "" {
			ids = strings.Split(running, ",")
		}
		out = append(out, ids)
	}
	return out
}

// set changes the fake under its lock.
func (f *fakeServer) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeServer) lastSync() []wire.ClientResource {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.syncs) == 0 {
		return nil
	}
	return f.syncs[len(f.syncs)-1]
}

// runOf builds a run as the server hands it out for a file or folder action.
func runOf(id, key, kind, action string, on bool, in wire.Inputs) wire.Run {
	a := map[string]wire.RunAction{
		"read":  {Name: "read", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "file"}},
		"ask":   {Name: "ask", Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}},
		"write": {Name: "write", Needs: wire.Needs{Kind: "instruction"}, Gives: wire.Gives{Kind: "version"}},
	}[action]
	if a.Name == "" {
		a = wire.RunAction{Name: action, Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}}
	}
	a.On = on
	return wire.Run{RequestID: id, Resource: wire.RunResource{Key: key, Name: key, Kind: kind}, Action: a, Inputs: in,
		Deadline: time.Now().Add(150 * time.Second).UTC().Format(time.RFC3339)}
}

// liveKey is whether a change of key is taken: the last list registered holds
// a custom resource of it, or a proposal of it was approved. f.mu is held.
func (f *fakeServer) liveKey(key string) bool {
	for id, k := range f.proposalKeys {
		if k == key && f.proposals[id] == "approved" {
			return true
		}
	}
	if len(f.syncs) == 0 {
		return false
	}
	return slices.ContainsFunc(f.syncs[len(f.syncs)-1], func(r wire.ClientResource) bool { return r.Key == key && r.Kind == "custom" })
}
