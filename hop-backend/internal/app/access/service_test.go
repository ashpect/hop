package access

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// ---------------------------------------------------------------------
// Fakes. Every repo embeds its interface so only the methods under test are
// implemented; anything else the code touches would panic loudly rather than
// pass silently. No DB, no network.
// ---------------------------------------------------------------------

type fakeUserRepo struct {
	repository.UserRepository
	users map[string]*db.User
	err   error // the database fails the lookup
}

// GetUserByUsername answers a missing user with sql.ErrNoRows, as the real
// one does (scanUserRow passes the Scan error through).
func (f *fakeUserRepo) GetUserByUsername(username string) (*db.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	if u, ok := f.users[username]; ok {
		return u, nil
	}
	return nil, sql.ErrNoRows
}

type fakeResourceRepo struct {
	repository.ResourceRepository
	res *db.Resource
}

func (f *fakeResourceRepo) GetResourceByID(id string) (*db.Resource, error) { return f.res, nil }

// fakeGrantRepo counts the grants an approval makes; the request repo's
// Approve makes them, in the same transaction as the flip.
type fakeGrantRepo struct {
	repository.AccessGrantRepository
	upserts int
}

// fakeRequestRepo models the real row: Decide is guarded on status='pending',
// and GetByID hands back a copy, like the SQL repo does.
// readAsPending makes GetByID hand back a stale pending copy, as when a
// connection remove rejects the ask between the read and the approve.
// readErr stands in for a database that fails the read.
type fakeRequestRepo struct {
	repository.AccessRequestRepository
	req           *db.AccessRequest
	decided       db.AccessRequestStatus
	grants        *fakeGrantRepo
	readAsPending bool
	readErr       error
	rejects       int
}

func (f *fakeRequestRepo) GetByID(id string) (*db.AccessRequest, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	if f.req == nil || f.req.ID != id {
		return nil, repository.ErrNotFound
	}
	cp := *f.req
	if f.readAsPending {
		cp.Status = db.AccessRequestStatusPending
	}
	return &cp, nil
}

// Approve flips the ask first and makes the grant only when the flip lands.
func (f *fakeRequestRepo) Approve(req *db.AccessRequest, approverID string, ttlSeconds int64) error {
	if err := f.Decide(req.ID, db.AccessRequestStatusApproved, approverID); err != nil {
		return err
	}
	f.grants.upserts++
	return nil
}

// Reject flips the ask; the real one also refuses the hops waiting on it, in
// the same transaction, so the service needs no hop call for it.
func (f *fakeRequestRepo) Reject(req *db.AccessRequest, approverID string) error {
	if err := f.Decide(req.ID, db.AccessRequestStatusRejected, approverID); err != nil {
		return err
	}
	f.rejects++
	return nil
}

func (f *fakeRequestRepo) Decide(id string, status db.AccessRequestStatus, approverID string) error {
	if f.req == nil || f.req.ID != id || f.req.Status != db.AccessRequestStatusPending {
		return repository.ErrNotFound
	}
	f.req.Status = status
	f.decided = status
	return nil
}

// fakeHopRepo implements nothing: a decision makes no hop call (a reject's
// refusals happen inside the request repository's transaction, and an
// approve runs nothing), so any call panics and fails the test.
type fakeHopRepo struct {
	repository.HopRepository
}

const testOwnerID = "owner-1"

func serviceWith(req *db.AccessRequest) (*AccessService, *fakeGrantRepo, *fakeRequestRepo) {
	users := &fakeUserRepo{users: map[string]*db.User{
		"owner":    {ID: testOwnerID, Username: "owner"},
		"stranger": {ID: "stranger-1", Username: "stranger"},
	}}
	resources := &fakeResourceRepo{res: &db.Resource{ID: "res-1", OwnerID: testOwnerID}}
	grants := &fakeGrantRepo{}
	requests := &fakeRequestRepo{req: req, grants: grants}
	return NewAccessService(users, resources, grants, requests, &fakeHopRepo{}), grants, requests
}

func grantRequest() *db.AccessRequest {
	hopID := "hop-1"
	return &db.AccessRequest{
		ID: "req-1", HopID: &hopID, RequesterID: "maya", ResourceID: "res-1",
		PermissionID: 1, Status: db.AccessRequestStatusPending,
	}
}

func TestDecideApproveMintsAGrantAndTouchesNoHop(t *testing.T) {
	svc, grants, requests := serviceWith(grantRequest())

	resp, err := svc.Decide("req-1", "owner", "approve", nil) // default 1h
	if err != nil {
		t.Fatal(err)
	}
	if grants.upserts != 1 {
		t.Errorf("an approval mints one grant (upserts=%d)", grants.upserts)
	}
	if requests.decided != db.AccessRequestStatusApproved {
		t.Errorf("request status: %v", requests.decided)
	}
	if resp.Status != "approved" || resp.ExpiresAt == nil {
		t.Errorf("response: %+v — a default-TTL grant reports expires_at", resp)
	}
}

func TestDecideApproveForeverHasNoExpiry(t *testing.T) {
	svc, _, _ := serviceWith(grantRequest())
	forever := TTLForever
	resp, err := svc.Decide("req-1", "owner", "approve", &forever)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ExpiresAt != nil {
		t.Errorf("a forever grant must not report expires_at: %v", resp.ExpiresAt)
	}
}

func TestDecideRejectsABadTTL(t *testing.T) {
	svc, grants, requests := serviceWith(grantRequest())
	zero := 0
	_, err := svc.Decide("req-1", "owner", "approve", &zero)
	if err == nil || err.Error() != "ttl_hours must be positive or -1 for forever" {
		t.Errorf("ttl 0: %v", err)
	}
	if grants.upserts != 0 || requests.decided != "" {
		t.Errorf("a bad TTL changes nothing: upserts=%d decided=%q", grants.upserts, requests.decided)
	}
}

func TestDecideRejectMintsNothingAndAnswersRejected(t *testing.T) {
	svc, grants, requests := serviceWith(grantRequest())

	resp, err := svc.Decide("req-1", "owner", "reject", nil)
	if err != nil {
		t.Fatal(err)
	}
	if grants.upserts != 0 {
		t.Errorf("a refusal mints nothing: upserts=%d", grants.upserts)
	}
	if requests.decided != db.AccessRequestStatusRejected || requests.rejects != 1 {
		t.Errorf("request status: %v, rejects: %d", requests.decided, requests.rejects)
	}
	// The exact wire body of POST /api/v1/requests/decide.
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"request_id":"req-1","status":"rejected"}`; string(b) != want {
		t.Errorf("body\n got %s\nwant %s", b, want)
	}
}

// A second decision on an already-answered ask is a plain 400, not a phantom
// success and not a raw repository error.
func TestDecideSecondDecisionIsRefused(t *testing.T) {
	svc, _, _ := serviceWith(grantRequest())
	if _, err := svc.Decide("req-1", "owner", "approve", nil); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Decide("req-1", "owner", "reject", nil)
	if err == nil || err.Error() != "request already decided" {
		t.Errorf("second decision: %v", err)
	}
}

func TestDecideOnlyTheOwnerDecides(t *testing.T) {
	svc, grants, _ := serviceWith(grantRequest())
	if _, err := svc.Decide("req-1", "nobody", "approve", nil); err == nil {
		t.Error("an unknown approver must be rejected")
	}
	_, err := svc.Decide("req-1", "stranger", "approve", nil)
	if err == nil || err.Error() != "only the resource owner can decide this request" {
		t.Errorf("a non-owner approver: %v", err)
	}
	if grants.upserts != 0 {
		t.Errorf("a refused decision mints nothing: upserts=%d", grants.upserts)
	}
}

// An ask a connection remove rejected after Decide read it as pending makes
// no grant: the flip and the grant are one step, the flip first.
func TestDecideApproveOfAnAskRejectedAfterTheReadMakesNoGrant(t *testing.T) {
	req := grantRequest()
	req.Status = db.AccessRequestStatusRejected
	svc, grants, requests := serviceWith(req)
	requests.readAsPending = true

	_, err := svc.Decide("req-1", "owner", "approve", nil)
	if err == nil || err.Error() != "request already decided" {
		t.Errorf("approve of a rejected ask: %v", err)
	}
	if grants.upserts != 0 || requests.req.Status != db.AccessRequestStatusRejected {
		t.Errorf("no grant and the ask stays rejected: upserts=%d status=%v", grants.upserts, requests.req.Status)
	}
}

type feedHops struct {
	repository.HopRepository
	items []*repository.HopFeedItem
}

func (f feedHops) ListFeedForUser(string, int) ([]*repository.HopFeedItem, error) {
	return f.items, nil
}

// The owner's log can tell a rule's deny (and link the rule) from their own
// reject. The sender's rows of the two are byte for byte the same, and carry
// no rule id, no basis and no hint.
func TestHopsFeedLinksTheRuleOnlyForTheOwner(t *testing.T) {
	item := func(id, from, status, basis string) *repository.HopFeedItem {
		owner, rt, action, reason := "owner", "calendar", "read", db.DeniedByOwner
		it := &repository.HopFeedItem{ID: id, FromUserID: from, FromUsername: "sara", ToUsername: &owner,
			ToHandle: "owner", ResourceType: &rt, Action: &action, Message: "m", Status: status, StatusReason: &reason}
		if basis != "" {
			it.DecisionBasis = &basis
		}
		return it
	}
	const sara = "sara-1"
	svc := NewAccessService(&fakeUserRepo{users: map[string]*db.User{"owner": {ID: testOwnerID, Username: "owner"}}},
		nil, nil, nil, feedHops{items: []*repository.HopFeedItem{
			item("r-rule", sara, "denied", "rule:7"),
			item("r-reject", sara, "denied", "owner-reject"),
			item("r-allowed", sara, "responded", "rule:7"),
			item("r-screen", sara, "denied", "baseline-injection"),
			item("r-removed", sara, "denied", "connection-removed"),
			item("r-stranger", sara, "denied", ""),
			item("r-garbled", sara, "denied", "rule:x"),
			item("s-rule", testOwnerID, "denied", "rule:7"),
			item("s-reject", testOwnerID, "denied", "owner-reject"),
		}})
	views, err := svc.ListHopsForUser("owner")
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		ruleID   string
		deniedBy string
	}
	wants := map[string]want{
		"r-rule": {"7", "rule"}, "r-reject": {"null", "owner"},
		"r-allowed": {"null", "null"}, "r-screen": {"null", "null"}, "r-removed": {"null", "null"},
		"r-stranger": {"null", "null"}, "r-garbled": {"null", "null"},
		"s-rule": {"null", "null"}, "s-reject": {"null", "null"},
	}
	bodies := map[string]string{}
	for _, v := range views {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		w := wants[v.ID]
		if g := string(got["rule_id"]); g != w.ruleID {
			t.Errorf("%s: rule_id %s, want %s", v.ID, g, w.ruleID)
		}
		if g := string(got["denied_by"]); g != w.deniedBy && g != `"`+w.deniedBy+`"` {
			t.Errorf("%s: denied_by %s, want %s", v.ID, g, w.deniedBy)
		}
		if strings.Contains(string(b), "rule:") || strings.Contains(string(b), "basis") {
			t.Errorf("%s: the basis leaked: %s", v.ID, b)
		}
		bodies[v.ID] = strings.Replace(string(b), `"id":"`+v.ID+`"`, "", 1)
	}
	if bodies["s-rule"] != bodies["s-reject"] {
		t.Errorf("a sender can tell a rule's deny from a reject:\n%s\n%s", bodies["s-rule"], bodies["s-reject"])
	}
}
