package repository

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The answer query of 11-data.md on the twelve cases its trial ran
// (sql-checks/one-row-answer.sh of the build's trials, no longer in the repo) and on the overlap example of
// 01-policy-addition.md in both orders, each asked for read and for write:
// the newest active rule that covers now answers, a deny on read also answers
// write, and an allow never covers the other permission. AnswerAt, the same
// rule in Go that the "Done" sentence uses, must give the same answer on the
// rows List returns (12-rule-flow.md, "Tests").
func TestRuleAnswerQueryPicksTheNewestCoveringRule(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	rules := NewRuleRepository(database)
	now, in := clock()
	// Real users, so List names the person by username, as AnswerAt reads it.
	// The resource is any id: rules have no foreign keys.
	sender, other := addUser(t, conn), addUser(t, conn)
	senderName := usernameOf(t, conn, sender)

	type rule struct {
		resource, permission, access string
		starts                       int64
		ends                         *int64
		revoked, otherSender         bool
	}
	live := func(permission, access string) rule {
		return rule{"calendar", permission, access, now - 3600, in(60), false, false}
	}
	none := -1
	for _, tc := range []struct {
		name        string
		rules       []rule
		read, write int // the index of the rule that answers, or none
	}{
		{"c01 deny read", []rule{live("read", "deny")}, 0, 0},
		{"c02 deny read, then allow read", []rule{live("read", "deny"), live("read", "allow")}, 1, 0},
		{"c03 deny read, then allow write", []rule{live("read", "deny"), live("write", "allow")}, 0, 1},
		{"c04 allow write, then deny read", []rule{live("write", "allow"), live("read", "deny")}, 1, 1},
		{"c05 deny write", []rule{live("write", "deny")}, none, 0},
		{"c06 allow read", []rule{live("read", "allow")}, 0, none},
		{"c07 allow write", []rule{live("write", "allow")}, none, 0},
		{"c08 a revoked deny read", []rule{{"calendar", "read", "deny", now - 3600, in(60), true, false}}, none, none},
		{"c09 ended, and not started yet", []rule{
			{"calendar", "read", "deny", now - 3*3600, in(-60), false, false},
			{"calendar", "read", "deny", now + 3600, in(180), false, false},
		}, none, none},
		{"c10 another sender, another resource", []rule{
			{"calendar", "read", "deny", now - 3600, in(60), false, true},
			{"documents", "read", "deny", now - 3600, in(60), false, false},
		}, none, none},
		{"c11 deny read forever", []rule{{"calendar", "read", "deny", now - 3600, nil, false, false}}, 0, 0},
		{"c12 deny read, then an ended allow read", []rule{
			live("read", "deny"),
			{"calendar", "read", "allow", now - 3*3600, in(-60), false, false},
		}, 0, 0},
		// 01-policy-addition.md lines 149 and 169-175, asked at 10:30.
		{"c13 the overlap example: deny read 3 hours, then allow read 1 hour", []rule{
			{"calendar", "read", "deny", now - 1800, in(150), false, false},
			{"calendar", "read", "allow", now - 1800, in(30), false, false},
		}, 1, 0},
		{"c14 the overlap example said in the other order", []rule{
			{"calendar", "read", "allow", now - 1800, in(30), false, false},
			{"calendar", "read", "deny", now - 1800, in(150), false, false},
		}, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := uuid.New().String()
			ids := make([]int64, len(tc.rules))
			for i, r := range tc.rules {
				about := sender
				if r.otherSender {
					about = other
				}
				ids[i] = addRule(t, conn, owner, about, r.resource, r.permission, r.access, r.starts, r.ends)
				if r.revoked {
					if changed, _, err := rules.Revoke(ids[i], owner); err != nil || !changed {
						t.Fatalf("revoke: %v %v", changed, err)
					}
				}
			}
			list, err := rules.List(owner)
			if err != nil {
				t.Fatal(err)
			}
			for permission, want := range map[string]int{"read": tc.read, "write": tc.write} {
				got, err := rules.Answer(owner, sender, "calendar", permission)
				// Every row is 30 minutes or more from a start or an end, so
				// NOW() and time.Now() give the same answer.
				if byGo := AnswerAt(list, senderName, "calendar", permission, time.Now()); (byGo == nil) != (got == nil) || got != nil && byGo.ID != got.ID {
					t.Errorf("%s: AnswerAt gives %+v, the query %+v %v", permission, byGo, got, err)
				}
				if want == none {
					if !errors.Is(err, ErrNotFound) {
						t.Errorf("%s: want no rule, got %+v %v", permission, got, err)
					}
					continue
				}
				r := tc.rules[want]
				if err != nil || got.ID != ids[want] || got.Access != r.access {
					t.Errorf("%s: got %+v %v, want rule %d (%s)", permission, got, err, ids[want], r.access)
					continue
				}
				if (got.EndsAt == nil) != (r.ends == nil) || r.ends != nil && got.EndsAt.Unix() != *r.ends {
					t.Errorf("%s: end %v, want %v", permission, got.EndsAt, r.ends)
				}
			}
		})
	}
}

// The list is the owner's rules only, newest first, active and revoked, with
// the person by username and name, the resource by name, and every time
// exact and in UTC. Nobody else can read or revoke them. A revoke keeps the
// rule as history and ends only the grants it made (decision 14); a second
// revoke changes nothing.
func TestRuleListDetailAndRevoke(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	rules := NewRuleRepository(database)
	a, b, c, d, e := addUser(t, conn), addUser(t, conn), addUser(t, conn), addUser(t, conn), addUser(t, conn)
	file := addFile(t, database, a, "notes.md")
	now, in := clock()

	r1 := addRule(t, conn, a, b, file, "read", "deny", now-60, in(60))
	r2 := addRule(t, conn, a, b, file, "read", "allow", now-120, nil)
	addRule(t, conn, c, b, file, "read", "deny", now-60, nil) // C's rule about B
	ghost := addRule(t, conn, a, uuid.New().String(), file, "", "deny", now-60, nil)

	list, err := rules.List(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].ID != ghost || list[1].ID != r2 || list[2].ID != r1 {
		t.Fatalf("want the owner's three rules newest first, got %+v", list)
	}
	got := list[1]
	if got.Username != usernameOf(t, conn, b) || got.Name != "Store Test" || got.Resource != "notes.md" || got.ResourceID != file ||
		strings.Join(got.Actions, ",") != "read,ask,write" || got.Action != "read" ||
		got.Access != "allow" || got.Status != "active" || got.CardSentence != "card: allow read" ||
		got.TypedSentence != "typed: allow read" || got.EndsAt != nil || got.RevokedAt != nil ||
		got.StartsAt.Unix() != now-120 || got.StartsAt.Location() != time.UTC || got.CreatedAt.IsZero() {
		t.Errorf("rule row: %+v", got)
	}
	if list[2].EndsAt == nil || list[2].EndsAt.Unix() != now+3600 || list[2].EndsAt.Location() != time.UTC {
		t.Errorf("an end must come back exact and in UTC: %v", list[2].EndsAt)
	}
	if list[0].Username != "(unknown)" || list[0].Name != "" || list[0].Action != "" {
		t.Errorf("a rule about every action of a user that is gone: %+v", list[0])
	}
	if _, err := rules.Get(r1, c); !errors.Is(err, ErrNotFound) {
		t.Errorf("someone else's rule must read as not found: %v", err)
	}
	if one, err := rules.Get(r1, a); err != nil || one.ID != r1 {
		t.Errorf("Get: %+v %v", one, err)
	}

	// B's grant came from r2, D's from another rule, E's from the owner.
	r4 := addRule(t, conn, a, d, file, "read", "allow", now-60, nil)
	gb, gd, ge := addGrant(t, database, a, b, file, "read", r2), addGrant(t, database, a, d, file, "read", r4),
		addGrant(t, database, a, e, file, "read", 0)

	// Someone else's revoke changes nothing.
	if changed, ended, err := rules.Revoke(r2, c); err != nil || changed || ended != 0 {
		t.Errorf("revoke by someone else: %v %d %v", changed, ended, err)
	}
	if !isLive(t, conn, gb) {
		t.Error("someone else's revoke ended a grant")
	}
	if changed, ended, err := rules.Revoke(r2, a); err != nil || !changed || ended != 1 {
		t.Fatalf("revoke: %v %d %v", changed, ended, err)
	}
	one, err := rules.Get(r2, a)
	if err != nil || one.Status != "revoked" || one.RevokedAt == nil {
		t.Fatalf("a revoked rule stays as history: %+v %v", one, err)
	}
	if isLive(t, conn, gb) || !isLive(t, conn, gd) || !isLive(t, conn, ge) {
		t.Errorf("the revoke must end only its own grant: b=%v d=%v e=%v", isLive(t, conn, gb), isLive(t, conn, gd), isLive(t, conn, ge))
	}
	var reason string
	if err := conn.QueryRow(`SELECT end_reason FROM grants WHERE id = ?`, gb).Scan(&reason); err != nil || reason != "rule_revoked" {
		t.Errorf("the grant's end: %q %v", reason, err)
	}

	// A second revoke changes nothing, not even the moment it was revoked.
	if _, err := conn.Exec(`UPDATE rules SET revoked_at = FROM_UNIXTIME(?) WHERE id = ?`, now-3600, r2); err != nil {
		t.Fatal(err)
	}
	if changed, ended, err := rules.Revoke(r2, a); err != nil || changed || ended != 0 {
		t.Errorf("a second revoke: %v %d %v", changed, ended, err)
	}
	if one, _ := rules.Get(r2, a); one.RevokedAt == nil || one.RevokedAt.Unix() != now-3600 {
		t.Errorf("a second revoke moved revoked_at: %v", one.RevokedAt)
	}
}

// DenyFrom is where a new grant must end (decision 11): the first moment from
// now on where the newest rule covering the action answers deny. A deny on
// read covers write, not ask; a rule with no action covers every action.
func TestDenyFrom(t *testing.T) {
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	at := func(h float64) *time.Time { t := now.Add(time.Duration(h * float64(time.Hour))); return &t }
	rule := func(id int64, action, access string, from float64, until *time.Time) *RuleWithNames {
		return &RuleWithNames{ID: id, Action: action, Access: access, StartsAt: *at(from), EndsAt: until, Status: "active"}
	}
	for _, tc := range []struct {
		name   string
		rules  []*RuleWithNames
		action string
		want   *time.Time
	}{
		{"no rule", nil, "read", nil},
		{"an allow only", []*RuleWithNames{rule(1, "read", "allow", -1, at(2))}, "read", nil},
		{"a deny that starts later", []*RuleWithNames{rule(1, "read", "deny", 3, nil)}, "read", at(3)},
		{"a deny on read covers write", []*RuleWithNames{rule(1, "read", "deny", 3, at(5))}, "write", at(3)},
		{"a deny on read does not cover ask", []*RuleWithNames{rule(1, "read", "deny", 3, at(5))}, "ask", nil},
		{"a deny on every action", []*RuleWithNames{rule(1, "", "deny", 2, nil)}, "ask", at(2)},
		{"an older deny, a newer allow until 11", []*RuleWithNames{rule(1, "read", "deny", -1, at(3)), rule(2, "read", "allow", -1, at(1))}, "read", at(1)},
		{"a newer allow covers all of an older deny", []*RuleWithNames{rule(1, "read", "deny", 1, at(2)), rule(2, "read", "allow", -1, nil)}, "read", nil},
	} {
		got := DenyFrom(tc.rules, tc.action, now)
		if (got == nil) != (tc.want == nil) || got != nil && !got.Equal(*tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
