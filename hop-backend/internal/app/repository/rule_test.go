package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// MySQL-backed, like storage_test.go: the rule SQL of 11-data.md against the
// real schema. Rules have no foreign keys, so owners and senders that need no
// user row are plain fresh UUIDs.

// addRule inserts a rule the way the rule conversation will save one: its
// times as Unix seconds through FROM_UNIXTIME, a nil end for forever. Ids
// ascend in insert order. The row is deleted on cleanup.
func addRule(t *testing.T, conn *sql.DB, owner, sender, resource, permission, access string, starts int64, ends *int64) int64 {
	t.Helper()
	res, err := conn.ExecContext(context.Background(),
		`INSERT INTO rules (owner_id, sender_id, resource_type, permission, access, starts_at, ends_at,
		                    typed_sentence, card_sentence)
		 VALUES (?, ?, ?, ?, ?, FROM_UNIXTIME(?), FROM_UNIXTIME(?), ?, ?);`,
		owner, sender, resource, permission, access, starts, ends,
		"typed: "+access+" "+permission, "card: "+access+" "+permission)
	if err != nil {
		t.Fatalf("insert rule: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.ExecContext(context.Background(), `DELETE FROM rules WHERE id = ?;`, id) })
	return id
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// clock returns now in Unix seconds and a helper for "m minutes from now" as
// an end.
func clock() (int64, func(m int64) *int64) {
	now := time.Now().Unix()
	return now, func(m int64) *int64 { v := now + m*60; return &v }
}

// The answer query of 11-data.md on the twelve cases its trial ran
// (sql-checks/one-row-answer.sh of impl/trials, in git history) and on the overlap example of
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
	sender, other := addUser(t, conn), addUser(t, conn)
	var senderName string
	if err := conn.QueryRow(`SELECT username FROM users WHERE id = ?`, sender).Scan(&senderName); err != nil {
		t.Fatal(err)
	}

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
					if changed, err := rules.Revoke(ids[i], owner); err != nil || !changed {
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

// grantOf finds one grantee's row in the owner's grants list.
func grantOf(t *testing.T, grants AccessGrantRepository, ownerID, granteeID string) *GrantWithNames {
	t.Helper()
	list, err := grants.ListForOwner(ownerID)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range list {
		if g.GranteeID == granteeID {
			return g
		}
	}
	return nil
}

// sameEnd reports whether the grant ends exactly when the rule does, compared
// in SQL: a grant's expires_at read raw is in the session's zone.
func sameEnd(t *testing.T, conn *sql.DB, granteeID, resourceID string, ruleID int64) bool {
	t.Helper()
	var n int
	if err := conn.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM access_grants ag JOIN rules r ON r.id = ?
		 WHERE ag.user_id = ? AND ag.resource_id = ?
		   AND UNIX_TIMESTAMP(ag.expires_at) <=> UNIX_TIMESTAMP(r.ends_at);`,
		ruleID, granteeID, resourceID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// An allow rule's grant is made by the rule and ends when it ends; a rule no
// longer active makes nothing; the owner's approval makes the grant the
// owner's again, so revoking the old rule leaves it (11-data.md, tested).
func TestRuleGrantComesOnlyFromAnActiveRule(t *testing.T) {
	database := testDB(t)
	f := seed(t, database)
	grants := NewAccessGrantRepository(database)
	rules := NewRuleRepository(database)
	dana, omar := addUser(t, f.conn), addUser(t, f.conn)
	clearPairs(t, f.conn, dana, omar)
	now, in := clock()

	week := addRule(t, f.conn, f.userID, dana, "calendar", "read", "allow", now-60, in(7*24*60))
	if err := rules.MakeGrant(dana, f.resourceID, f.permID, week); err != nil {
		t.Fatal(err)
	}
	if g := grantOf(t, grants, f.userID, dana); g == nil || g.MadeBy != "rule" || g.RuleID == nil || *g.RuleID != week {
		t.Fatalf("a rule's grant: %+v", g)
	}
	if !sameEnd(t, f.conn, dana, f.resourceID, week) {
		t.Error("the grant must end when the rule ends")
	}
	if ok, basis, err := grants.CheckAccessBasis(dana, f.resourceID, f.permID); err != nil || !ok || basis != "grant:direct" {
		t.Errorf("a rule's grant is a grant like any other: %v %q %v", ok, basis, err)
	}

	// A newer forever rule refreshes the same row: no end.
	forever := addRule(t, f.conn, f.userID, dana, "calendar", "read", "allow", now-60, nil)
	if err := rules.MakeGrant(dana, f.resourceID, f.permID, forever); err != nil {
		t.Fatal(err)
	}
	if g := grantOf(t, grants, f.userID, dana); g == nil || g.RuleID == nil || *g.RuleID != forever || g.ExpiresAt != nil {
		t.Fatalf("a forever rule's grant: %+v", g)
	}

	// A revoked rule makes nothing: the row stays as it was, and nobody else
	// gets one.
	gone := addRule(t, f.conn, f.userID, dana, "calendar", "read", "allow", now-60, in(60))
	if changed, err := rules.Revoke(gone, f.userID); err != nil || !changed {
		t.Fatalf("revoke: %v %v", changed, err)
	}
	for _, user := range []string{dana, omar} {
		if err := rules.MakeGrant(user, f.resourceID, f.permID, gone); err != nil {
			t.Fatal(err)
		}
	}
	if g := grantOf(t, grants, f.userID, dana); g == nil || *g.RuleID != forever || g.ExpiresAt != nil {
		t.Errorf("a revoked rule changed a grant: %+v", g)
	}
	if g := grantOf(t, grants, f.userID, omar); g != nil {
		t.Errorf("a revoked rule made a grant: %+v", g)
	}

	// The owner approves over the rule's row: the grant is the owner's now,
	// and revoking the rule leaves it.
	if err := grants.Upsert(dana, f.resourceID, f.permID, 3600); err != nil {
		t.Fatal(err)
	}
	if g := grantOf(t, grants, f.userID, dana); g == nil || g.MadeBy != "owner" || g.RuleID != nil || g.ExpiresAt == nil {
		t.Fatalf("an approval over a rule's grant: %+v", g)
	}
	if changed, err := rules.Revoke(forever, f.userID); err != nil || !changed {
		t.Fatalf("revoke: %v %v", changed, err)
	}
	if ok, _ := grants.CheckAccess(dana, f.resourceID, f.permID); !ok {
		t.Error("revoking an old rule deleted a grant the owner approved")
	}
}

// The list is the owner's rules only, newest first, active and revoked, with
// the person by username and name and every time exact and in UTC. Nobody
// else can read or revoke them. A revoke keeps the rule as history and takes
// only its own grants with it; a second revoke changes nothing.
func TestRuleListDetailAndRevoke(t *testing.T) {
	database := testDB(t)
	fa, fc := seed(t, database), seed(t, database)
	conn := fa.conn
	grants := NewAccessGrantRepository(database)
	rules := NewRuleRepository(database)
	b, d, e := addUser(t, conn), addUser(t, conn), addUser(t, conn)
	clearPairs(t, conn, b, d, e)
	a, c := fa.userID, fc.userID
	now, in := clock()

	r1 := addRule(t, conn, a, b, "calendar", "read", "deny", now-60, in(60))
	r2 := addRule(t, conn, a, b, "notes", "read", "allow", now-120, nil)
	addRule(t, conn, c, b, "calendar", "read", "deny", now-60, nil) // C's rule about B
	ghost := addRule(t, conn, a, uuid.New().String(), "notes", "read", "deny", now-60, nil)

	list, err := rules.List(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].ID != ghost || list[1].ID != r2 || list[2].ID != r1 {
		t.Fatalf("want the owner's three rules newest first, got %+v", list)
	}
	var bName string
	if err := conn.QueryRow(`SELECT username FROM users WHERE id = ?`, b).Scan(&bName); err != nil {
		t.Fatal(err)
	}
	got := list[1]
	if got.Username != bName || got.Name != "Store Test" || got.ResourceType != "notes" || got.Permission != "read" ||
		got.Access != "allow" || got.Status != "active" || got.CardSentence != "card: allow read" ||
		got.TypedSentence != "typed: allow read" || got.EndsAt != nil || got.RevokedAt != nil ||
		got.StartsAt.Unix() != now-120 || got.StartsAt.Location() != time.UTC || got.CreatedAt.IsZero() {
		t.Errorf("rule row: %+v", got)
	}
	if list[2].EndsAt == nil || list[2].EndsAt.Unix() != now+3600 || list[2].EndsAt.Location() != time.UTC {
		t.Errorf("an end must come back exact and in UTC: %v", list[2].EndsAt)
	}
	if list[0].Username != "(unknown)" || list[0].Name != "" {
		t.Errorf("a rule about a user that is gone: %+v", list[0])
	}

	if _, err := rules.Get(r1, c); !errors.Is(err, ErrNotFound) {
		t.Errorf("someone else's rule must read as not found: %v", err)
	}
	if one, err := rules.Get(r1, a); err != nil || one.ID != r1 {
		t.Errorf("Get: %+v %v", one, err)
	}

	// B's grant came from r2, D's from another rule, E's from the owner.
	r4 := addRule(t, conn, a, d, "notes", "read", "allow", now-60, nil)
	for _, g := range []struct {
		user string
		rule int64
	}{{b, r2}, {d, r4}} {
		if err := rules.MakeGrant(g.user, fa.resourceID, fa.permID, g.rule); err != nil {
			t.Fatal(err)
		}
	}
	if err := grants.Upsert(e, fa.resourceID, fa.permID, 3600); err != nil {
		t.Fatal(err)
	}
	has := func(user string) bool {
		t.Helper()
		ok, err := grants.CheckAccess(user, fa.resourceID, fa.permID)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	// Someone else's revoke changes nothing (the 8.4 finding: it once deleted
	// the owner's grant).
	if changed, err := rules.Revoke(r2, c); err != nil || changed {
		t.Errorf("revoke by someone else: %v %v", changed, err)
	}
	if !has(b) {
		t.Error("someone else's revoke deleted a grant")
	}
	if one, _ := rules.Get(r2, a); one.Status != "active" {
		t.Error("someone else's revoke revoked the rule")
	}

	if changed, err := rules.Revoke(r2, a); err != nil || !changed {
		t.Fatalf("revoke: %v %v", changed, err)
	}
	one, err := rules.Get(r2, a)
	if err != nil || one.Status != "revoked" || one.RevokedAt == nil {
		t.Fatalf("a revoked rule stays as history: %+v %v", one, err)
	}
	if has(b) || !has(d) || !has(e) {
		t.Errorf("the revoke must take only its own grant: b=%v d=%v e=%v", has(b), has(d), has(e))
	}

	// A second revoke changes nothing, not even the moment it was revoked.
	if _, err := conn.Exec(`UPDATE rules SET revoked_at = FROM_UNIXTIME(?) WHERE id = ?`, now-3600, r2); err != nil {
		t.Fatal(err)
	}
	if changed, err := rules.Revoke(r2, a); err != nil || changed {
		t.Errorf("a second revoke: %v %v", changed, err)
	}
	if one, _ := rules.Get(r2, a); one.RevokedAt == nil || one.RevokedAt.Unix() != now-3600 {
		t.Errorf("a second revoke moved revoked_at: %v", one.RevokedAt)
	}
}
