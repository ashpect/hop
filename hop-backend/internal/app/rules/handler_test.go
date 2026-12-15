package rules

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// fakeRules holds rules by id, each with its owner, and records the owner id
// every call was made with. Like the SQL, it answers only the owner's rules.
type fakeRules struct {
	repository.RuleRepository
	rules  map[int64]*repository.RuleWithNames
	owners map[int64]string
	asked  []string
}

func (f *fakeRules) List(ownerID string) ([]*repository.RuleWithNames, error) {
	f.asked = append(f.asked, ownerID)
	var out []*repository.RuleWithNames
	for _, id := range []int64{3, 2, 1} { // newest first, as the SQL orders
		if r, ok := f.rules[id]; ok && f.owners[id] == ownerID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeRules) Get(id int64, ownerID string) (*repository.RuleWithNames, error) {
	f.asked = append(f.asked, ownerID)
	if r, ok := f.rules[id]; ok && f.owners[id] == ownerID {
		return r, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeRules) Revoke(id int64, ownerID string) (bool, error) {
	f.asked = append(f.asked, ownerID)
	r, ok := f.rules[id]
	if !ok || f.owners[id] != ownerID || r.Status != "active" {
		return false, nil
	}
	r.Status = "revoked"
	return true, nil
}

var at = time.Date(2026, 11, 20, 4, 30, 0, 0, time.UTC)

// Alice owns rules 1 (active) and 2 (revoked); rule 3 is Mallory's.
func aliceAndMallory() *fakeRules {
	ends := at.Add(8 * time.Hour)
	rule := func(id int64, status string) *repository.RuleWithNames {
		r := &repository.RuleWithNames{ID: id, Username: "sara_k", Name: "Sara Khan", ResourceID: "calendar", Resource: "calendar", Actions: permissions(Resources, "calendar"),
			Action: "read", Access: "deny", StartsAt: at, EndsAt: &ends, Status: status,
			CardSentence:  "Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-20T12:30:00Z]]",
			TypedSentence: "Don't let Sara see my calendar until 6pm", CreatedAt: at}
		if status == "revoked" {
			r.RevokedAt = &ends
		}
		return r
	}
	return &fakeRules{
		rules:  map[int64]*repository.RuleWithNames{1: rule(1, "active"), 2: rule(2, "revoked"), 3: rule(3, "active")},
		owners: map[int64]string{1: "alice-id", 2: "alice-id", 3: "mallory-id"},
	}
}

// call runs a handler as alice, or with no identity when asAlice is false.
func call(h http.HandlerFunc, method, target, body string, asAlice bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if asAlice {
		req = req.WithContext(auth.ContextWithIdentity(req.Context(),
			&auth.Identity{UserID: "alice-id", Username: "alice"}))
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestRuleEndpointsAnswerAndRefuse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fn     func(*Handler) http.HandlerFunc
		method string
		target string
		body   string
		status int
		text   string // the whole body, trimmed
	}{
		{"list", list, "GET", "/api/v1/rules", "", 200, ""},
		{"detail", detail, "GET", "/api/v1/rules/detail?id=1", "", 200, ""},
		{"detail of a revoked rule", detail, "GET", "/api/v1/rules/detail?id=2", "", 200, ""},
		{"detail, no id", detail, "GET", "/api/v1/rules/detail", "", 400, "id is required"},
		{"detail, blank id", detail, "GET", "/api/v1/rules/detail?id=%20", "", 400, "id is required"},
		{"detail, id 0", detail, "GET", "/api/v1/rules/detail?id=0", "", 400, "id must be a positive integer"},
		{"detail, id -1", detail, "GET", "/api/v1/rules/detail?id=-1", "", 400, "id must be a positive integer"},
		{"detail, id abc", detail, "GET", "/api/v1/rules/detail?id=abc", "", 400, "id must be a positive integer"},
		{"detail, unknown id", detail, "GET", "/api/v1/rules/detail?id=99", "", 404, "rule not found"},
		{"detail, someone else's rule", detail, "GET", "/api/v1/rules/detail?id=3", "", 404, "rule not found"},
		// Alice's two rules ended on 2026-11-20, so no rule answers any more.
		{"revoke", revoke, "POST", "/api/v1/rules/revoke", `{"id":1}`, 200, `{"sentence":"Done. From now on I will ask you about Sara Khan's calendar requests.","status":"revoked"}`},
		{"revoke, already revoked", revoke, "POST", "/api/v1/rules/revoke", `{"id":2}`, 200, `{"sentence":"Done. From now on I will ask you about Sara Khan's calendar requests.","status":"revoked"}`},
		{"revoke, unknown id", revoke, "POST", "/api/v1/rules/revoke", `{"id":99}`, 404, "rule not found"},
		{"revoke, someone else's rule", revoke, "POST", "/api/v1/rules/revoke", `{"id":3}`, 404, "rule not found"},
		{"revoke, no id", revoke, "POST", "/api/v1/rules/revoke", `{}`, 400, "id is required"},
		{"revoke, id 0", revoke, "POST", "/api/v1/rules/revoke", `{"id":0}`, 400, "id is required"},
		{"revoke, id -1", revoke, "POST", "/api/v1/rules/revoke", `{"id":-1}`, 400, "id is required"},
		{"revoke, id as a string", revoke, "POST", "/api/v1/rules/revoke", `{"id":"1"}`, 400, "Invalid JSON payload"},
		{"revoke, empty body", revoke, "POST", "/api/v1/rules/revoke", ``, 400, "Invalid JSON payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules := aliceAndMallory()
			rec := call(tc.fn(NewHandler(NewService(rules), nil, true)), tc.method, tc.target, tc.body, true)
			if rec.Code != tc.status || tc.text != "" && strings.TrimSpace(rec.Body.String()) != tc.text {
				t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, tc.status, tc.text)
			}
			for _, who := range rules.asked {
				if who != "alice-id" {
					t.Errorf("a call was made as %q, not as the token's user", who)
				}
			}
			if tc.name == "revoke, someone else's rule" && rules.rules[3].Status != "active" {
				t.Error("someone else's rule was revoked")
			}
		})
	}
}

func list(h *Handler) http.HandlerFunc   { return h.List }
func detail(h *Handler) http.HandlerFunc { return h.Detail }
func revoke(h *Handler) http.HandlerFunc { return h.Revoke }

// The revoke reply carries Hop's sentence about what it will answer from now
// on, made by the same function as after Accept (14:20), with each moment as
// a token in UTC (D1). Revoking the newer allow of the overlap example lets
// the older deny answer again (01:159). The sentence is about the revoked
// rule's person and resource only, so Dana's rule is not in it (my pick).
// The body needs no time, and a time an older app still sends is ignored.
func TestRevokeSaysWhatHopAnswersFromNowOn(t *testing.T) {
	now := time.Now()
	started, oneHour, twoHours := now.Add(-time.Hour), now.Add(time.Hour), now.Add(2*time.Hour)
	want := "Done. Until [[" + twoHours.UTC().Format("2006-01-02T15:04:05Z") + "]] I will refuse Ashish's calendar read and write requests for you."
	for _, body := range []string{`{"id":2}`, `{"id":2,"time":"2026-11-24T10:00:00+05:30"}`} {
		rules := &fakeRules{
			rules: map[int64]*repository.RuleWithNames{
				1: {ID: 1, Username: "ashish", Name: "Ashish", ResourceID: "calendar", Resource: "calendar", Actions: permissions(Resources, "calendar"), Action: "read", Access: "deny",
					StartsAt: started, EndsAt: &twoHours, Status: "active"},
				2: {ID: 2, Username: "ashish", Name: "Ashish", ResourceID: "calendar", Resource: "calendar", Actions: permissions(Resources, "calendar"), Action: "read", Access: "allow",
					StartsAt: started, EndsAt: &oneHour, Status: "active"},
				3: {ID: 3, Username: "dana_m", Name: "Dana Mehta", ResourceID: "notes", Resource: "notes", Actions: permissions(Resources, "notes"), Action: "read", Access: "allow",
					StartsAt: started, Status: "active"},
			},
			owners: map[int64]string{1: "alice-id", 2: "alice-id", 3: "alice-id"},
		}
		rec := call(NewHandler(NewService(rules), nil, true).Revoke, "POST", "/api/v1/rules/revoke", body, true)
		var reply struct{ Status, Sentence string }
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %q %v", body, rec.Code, rec.Body, err)
		}
		if reply.Status != "revoked" || reply.Sentence != want || rules.rules[2].Status != "revoked" {
			t.Errorf("%s:\n got  %+v\n want %q", body, reply, want)
		}
		timesAreTokens(t, reply.Sentence)
	}
}

// The list is the owner's rules only, newest first, active and revoked, in
// the contract's shape: times in UTC, no ids or emails of people.
func TestRuleListIsTheOwnersRulesInTheContractsShape(t *testing.T) {
	rec := call(NewHandler(NewService(aliceAndMallory()), nil, true).List, "GET", "/api/v1/rules", "", true)
	rule := func(id, status, revokedAt string) string {
		return `{"id":` + id + `,"username":"sara_k","name":"Sara Khan","resource_id":"calendar","resource":"calendar","resource_gone":false,"action":"read",` +
			`"access":"deny","starts_at":"2026-11-20T04:30:00Z","ends_at":"2026-11-20T12:30:00Z","status":"` + status + `",` +
			`"card_sentence":"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-20T12:30:00Z]]",` +
			`"typed_sentence":"Don't let Sara see my calendar until 6pm","created_at":"2026-11-20T04:30:00Z","revoked_at":` + revokedAt + `}`
	}
	want := `{"rules":[` + rule("2", "revoked", `"2026-11-20T12:30:00Z"`) + `,` + rule("1", "active", "null") + `]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// The detail is the same object, bare.
	rec = call(NewHandler(NewService(aliceAndMallory()), nil, true).Detail, "GET", "/api/v1/rules/detail?id=1", "", true)
	if got := strings.TrimSpace(rec.Body.String()); got != rule("1", "active", "null") {
		t.Errorf("detail: %s", got)
	}

	empty := call(NewHandler(NewService(&fakeRules{}), nil, true).List, "GET", "/api/v1/rules", "", true)
	if got := strings.TrimSpace(empty.Body.String()); got != `{"rules":[]}` {
		t.Errorf("no rules: %s", got)
	}
}

// With rules off every endpoint answers 503 before reading anything, and no
// identity is a server misconfiguration, not a 401. The conversation
// endpoints have no conversations here: reaching them would panic.
func TestRuleEndpointsWhenOffOrWithNoIdentity(t *testing.T) {
	for _, fn := range []func(*Handler) http.HandlerFunc{list, detail, revoke,
		func(h *Handler) http.HandlerFunc { return h.Conversation },
		func(h *Handler) http.HandlerFunc { return h.Message },
		func(h *Handler) http.HandlerFunc { return h.Accept },
		func(h *Handler) http.HandlerFunc { return h.Edit },
		func(h *Handler) http.HandlerFunc { return h.Close },
	} {
		rules := aliceAndMallory()
		rec := call(fn(NewHandler(NewService(rules), nil, false)), "POST", "/api/v1/rules/detail?id=1", `{"id":1}`, true)
		if rec.Code != http.StatusServiceUnavailable || strings.TrimSpace(rec.Body.String()) != "rules are off" {
			t.Errorf("rules off: %d %q", rec.Code, rec.Body)
		}
		if len(rules.asked) != 0 || rules.rules[1].Status != "active" {
			t.Error("rules off must read and change nothing")
		}
		rec = call(fn(NewHandler(NewService(rules), nil, true)), "POST", "/api/v1/rules/detail?id=1", `{"id":1}`, false)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("no identity: %d", rec.Code)
		}
	}
}

// A message and a card click are checked before the conversation is touched
// (there is none here): the text, its length, the app's time with its UTC
// offset, and the card's id.
func TestRuleConversationBodiesAreChecked(t *testing.T) {
	h := NewHandler(nil, nil, true)
	timeRule := "time must be the app's current time in RFC 3339 with its UTC offset, as 2026-11-24T18:00:00+05:30"
	for _, tc := range []struct {
		fn         http.HandlerFunc
		body, text string
	}{
		{h.Message, `not json`, "Invalid JSON payload"},
		{h.Message, `{"time":"2026-11-24T18:00:00+05:30"}`, "text is required"},
		{h.Message, `{"text":" \n\t ","time":"2026-11-24T18:00:00+05:30"}`, "text is required"},
		{h.Message, `{"text":"` + strings.Repeat("é", 1001) + `","time":"2026-11-24T18:00:00+05:30"}`, "text must be at most 1000 characters"},
		{h.Message, `{"text":"Block Sara"}`, timeRule},
		{h.Message, `{"text":"Block Sara","time":"6pm"}`, timeRule},
		{h.Message, `{"text":"Block Sara","time":"2026-11-24 18:00"}`, timeRule},
		{h.Message, `{"text":"Block Sara","time":"2026-11-24T18:00:00"}`, timeRule},
		{h.Accept, `{}`, "card_id is required"},
		{h.Accept, `{"card_id":"  "}`, "card_id is required"},
		{h.Edit, `{"card_id":""}`, "card_id is required"},
		{h.Edit, `["5d0f3b52"]`, "Invalid JSON payload"},
	} {
		rec := call(tc.fn, "POST", "/", tc.body, true)
		if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != tc.text {
			t.Errorf("%.60s: %d %q", tc.body, rec.Code, rec.Body)
		}
	}
}
