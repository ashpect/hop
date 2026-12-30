// Package client serves a device's own routes, /api/v1/client/*
// (docs/internals.md, part 4): who am I, the resource list, the agents,
// the poll for work, and results. A device calls the server; the server
// never calls a device (03-client-execution.md, "The idea").
package client

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// MaxFile is the largest file a read hands in: 50 MB (03 open point 4).
const MaxFile = 50 << 20

// Handler serves the client routes. The caller is a device credential.
type Handler struct {
	users     repository.UserRepository
	devices   repository.DeviceRepository
	resources repository.ResourceRepository
	reqs      repository.RequestRepository
	hub       *requests.Hub
	maxWait   time.Duration
}

func NewHandler(users repository.UserRepository, devices repository.DeviceRepository, resources repository.ResourceRepository,
	reqs repository.RequestRepository, hub *requests.Hub) *Handler {
	return &Handler{users: users, devices: devices, resources: resources, reqs: reqs, hub: hub, maxWait: 25 * time.Second}
}

func caller(r *http.Request) *auth.Identity {
	id, _ := auth.IdentityFromContext(r.Context())
	return id
}

// Me handles GET /api/v1/client/me (4.3).
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	id := caller(r)
	d, err := h.devices.Get(id.UserID, id.DeviceID)
	if err != nil {
		requests.Internal(w, "client handler", err)
		return
	}
	u, err := h.users.GetUserByID(id.UserID)
	if err != nil {
		requests.Internal(w, "client handler", err)
		return
	}
	var me wire.ClientMe
	me.Device.ID, me.Device.Ident, me.Device.Name, me.Device.AnswerRequests = d.ID, d.Ident, d.Name, d.AnswerRequests
	me.Owner = requests.Person(u.Username, u.Name)
	requests.WriteJSON(w, me)
}

// tooLarge reports a body cut by the server's cap for its route.
func tooLarge(err error) bool {
	var big *http.MaxBytesError
	return errors.As(err, &big)
}

// Resources handles PUT /api/v1/client/resources: the device's whole list,
// files and custom resources alike (decision 41, 4.4).
func (h *Handler) Resources(w http.ResponseWriter, r *http.Request) {
	id := caller(r)
	var req wire.SyncResourcesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		if tooLarge(err) {
			http.Error(w, "the list is bigger than 4 MB", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if problem := Check(req.Resources); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	if _, err := h.devices.Get(id.UserID, id.DeviceID); err != nil { // removed while the list was on its way
		requests.Internal(w, "client handler", err)
		return
	}
	held, err := h.resources.Sync(id.UserID, id.DeviceID, req.Resources)
	if err != nil {
		requests.Internal(w, "client handler", err)
		return
	}
	requests.WriteJSON(w, wire.SyncResourcesResponse{Resources: held})
}

// Agents handles PUT /api/v1/client/agents (4.5).
func (h *Handler) Agents(w http.ResponseWriter, r *http.Request) {
	id := caller(r)
	var req wire.AgentsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if len(req.Agents) > 10 {
		http.Error(w, "at most 10 agents", http.StatusBadRequest)
		return
	}
	for _, a := range req.Agents {
		if a.Name == "" || len(a.Name) > 100 || (a.State != "connected" && a.State != "not connected") {
			http.Error(w, "each agent has a name and a state, connected or not connected", http.StatusBadRequest)
			return
		}
	}
	if req.Agents == nil {
		req.Agents = []wire.Agent{}
	}
	if err := h.devices.SetAgents(id.DeviceID, req.Agents); err != nil {
		requests.Internal(w, "client handler", err)
		return
	}
	requests.WriteJSON(w, map[string]string{"status": "saved"})
}

// SignOut handles POST /api/v1/client/signout: the owner signed out on the
// device. The device stays; its credential and the keys it made end.
func (h *Handler) SignOut(w http.ResponseWriter, r *http.Request) {
	// ErrNotFound: signed out or removed since its credential was checked. Either way the credential has ended.
	if err := h.devices.SignOut(caller(r).DeviceID); err != nil && !errors.Is(err, repository.ErrNotFound) {
		requests.Internal(w, "client handler", err)
		return
	}
	requests.WriteJSON(w, map[string]string{"status": "signed out"})
}

// whole reads a whole number query value from lo to hi, or def.
func whole(v string, lo, hi, def int) int {
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

// Work handles GET /api/v1/client/work?wait=25&max=4&running=<id>,<id>: a
// long poll that answers at once when there are runs for this device, or
// runs it named to stop or whose result was taken, or when the wait ends
// (4.6). Only allowed requests on this device's resources, each handed out
// once; none while "Answer requests" is off.
func (h *Handler) Work(w http.ResponseWriter, r *http.Request) {
	id := caller(r)
	q := r.URL.Query()
	wait := time.Duration(whole(q.Get("wait"), 0, 25, 25)) * time.Second
	wait = min(wait, h.maxWait)
	most := whole(q.Get("max"), 0, 4, 4)
	held := runIDs(q.Get("running"))
	sub := h.hub.Subscribe("device:" + id.DeviceID)
	defer h.hub.Unsubscribe("device:"+id.DeviceID, sub)
	h.hub.Wake("poll:" + id.DeviceID)
	deadline := time.Now().Add(wait)
	for {
		d, err := h.devices.Get(id.UserID, id.DeviceID)
		if err != nil {
			requests.Internal(w, "client handler", err)
			return
		}
		var out wire.Work
		out.Device.AnswerRequests, out.Runs, out.Stop, out.Taken = d.AnswerRequests, []wire.Run{}, []string{}, []string{}
		if d.AnswerRequests {
			if out.Runs, err = h.reqs.Claim(id.DeviceID, most); err != nil {
				requests.Internal(w, "client handler", err)
				return
			}
		}
		states, err := h.reqs.RunStates(id.DeviceID, held)
		if err != nil {
			requests.Internal(w, "client handler", err)
			return
		}
		for _, run := range held {
			switch states[run] {
			case "allowed":
			case "ran":
				out.Taken = append(out.Taken, run)
			default: // failed, denied, or not a run of this device
				out.Stop = append(out.Stop, run)
			}
		}
		left := time.Until(deadline)
		if len(out.Runs) > 0 || len(out.Stop) > 0 || len(out.Taken) > 0 || left <= 0 {
			out.Now = requests.Stamp(time.Now())
			requests.WriteJSON(w, out)
			return
		}
		select {
		case <-sub:
		case <-time.After(min(left, 2*time.Second)):
		case <-r.Context().Done():
			return
		}
	}
}

// runIDs is the ids a device names in running: at most 50, each 1 to 64
// characters; the rest is ignored.
func runIDs(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, run := range strings.Split(v, ",") {
		if len(out) == 50 {
			break
		}
		if len(run) >= 1 && len(run) <= 64 && !seen[run] {
			seen[run] = true
			out = append(out, run)
		}
	}
	return out
}

// Result handles POST /api/v1/client/results/{request_id}: what came out of
// a run, or that nothing ran and why (4.7).
func (h *Handler) Result(w http.ResponseWriter, r *http.Request) {
	id := caller(r)
	// A file of 50 MB may come slowly: this route reads for up to 5 minutes,
	// and may answer after the server's usual write deadline.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(5 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(6 * time.Minute))
	var res wire.Result
	if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
		if tooLarge(err) {
			http.Error(w, "the file is bigger than 50 MB", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if res.Outcome != "ran" && res.Outcome != "failed" {
		http.Error(w, "outcome must be ran or failed", http.StatusBadRequest)
		return
	}
	reqID := r.PathValue("request_id")
	run, err := h.reqs.RunOn(id.DeviceID, reqID)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "no such run on this device", http.StatusNotFound)
		return
	}
	if err != nil {
		requests.Internal(w, "client handler", err)
		return
	}
	if run.State != "allowed" {
		http.Error(w, "this run already has its result", http.StatusConflict)
		return
	}
	f := repository.Finished{Kind: res.Kind, Text: res.Text, Name: res.Name}
	if res.Outcome == "failed" {
		switch res.Reason {
		case "halted":
			f.Failed = "unreachable"
		case "timeout":
			f.Failed = "timeout"
		default:
			f.Failed = "run"
		}
		// A device that refused, or whose hop saw no call, says that none went
		// out. Any other failure of a custom run, also from an older hop, may have made its call.
		f.NoCall, f.Detail = res.NoCall || res.Reason == "refused", cut(res.Detail, 500)
		slog.Info("a run did not complete", "request_id", reqID, "reason", res.Reason, "detail", cut(res.Detail, 500))
	} else {
		misfit := res.Kind != run.Gives.Kind
		switch res.Kind {
		case "fields":
			var want []string
			for _, fl := range run.Gives.Fields {
				want = append(want, fl.Name)
			}
			slices.Sort(want)
			misfit = misfit || !slices.Equal(want, slices.Sorted(maps.Keys(res.Fields)))
			b, _ := json.Marshal(res.Fields) // strings only: it always encodes
			f.Text = string(b)
		case "version", "file":
			misfit = misfit || badName(res.Name, 255) // 255: the column
		}
		if misfit {
			http.Error(w, "kind does not fit what "+run.Action+" gives", http.StatusBadRequest)
			return
		}
		if res.Kind == "file" {
			if f.Data, err = base64.StdEncoding.DecodeString(res.DataBase64); err != nil {
				http.Error(w, "data_base64 is not valid base64", http.StatusBadRequest)
				return
			}
			if len(f.Data) > MaxFile {
				http.Error(w, "the file is bigger than 50 MB", http.StatusRequestEntityTooLarge)
				return
			}
		}
	}
	err = h.reqs.Finish(reqID, f)
	if errors.Is(err, repository.ErrAnswered) {
		http.Error(w, "this run already has its result", http.StatusConflict)
		return
	}
	if err != nil {
		requests.Internal(w, "client handler", err)
		return
	}
	h.hub.Wake("request:" + reqID)
	requests.WriteJSON(w, map[string]string{"status": "recorded"})
}

// cut keeps at most n characters of s.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
