package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

// MySQL-backed, like storage_test.go. Accept saves every rule on the card in
// one transaction (12-rule-flow.md, "Accept, Edit and give up"): when the
// second rule cannot be saved, the first is not kept either, and the
// conversation, its chat and its running turn are as they were.
func TestRuleConversationFinishSavesBothOrNeither(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewRuleConversationRepository(database)
	owner, sender, id := uuid.NewString(), uuid.NewString(), uuid.NewString() // no foreign keys: no user rows needed
	t.Cleanup(func() {
		conn.Exec(`DELETE FROM rules WHERE owner_id = ?;`, owner)
		conn.Exec(`DELETE FROM rule_messages WHERE conversation_id = ?;`, id)
		conn.Exec(`DELETE FROM rule_conversations WHERE id = ?;`, id)
		conn.Exec(`DELETE FROM connections WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?);`, owner, sender, owner, sender)
	})
	conns := NewConnectionRepository(database)
	if err := conns.Request(sender, owner); err != nil {
		t.Fatal(err)
	}
	if err := conns.Accept(owner, sender); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.Start(id, owner, strings.Repeat("0", 64)); !ok || err != nil {
		t.Fatalf("Start: %v %v", ok, err)
	}

	good := NewRule{SenderID: sender, ResourceID: "calendar", Action: "read", Access: "deny", TypedSentence: "typed", CardSentence: "card"}
	bad := good
	bad.Access = "maybe" // the ENUM refuses it
	err := repo.Finish(&TurnEnd{ConversationID: id, OwnerID: owner, Status: "saved",
		Messages: []RuleMessage{{Role: "owner", Kind: "text", Body: "typed"}}, Rules: []NewRule{good, bad},
		Done: func(_, _ []*RuleWithNames, _ []int64) string { return "Done." }})
	if err == nil {
		t.Fatal("a card whose second rule cannot be saved was saved")
	}
	var rules int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM rules WHERE owner_id = ?;`, owner).Scan(&rules); err != nil || rules != 0 {
		t.Errorf("%d rules kept (%v)", rules, err)
	}
	if msgs, err := repo.Messages(id); err != nil || len(msgs) != 0 {
		t.Errorf("chat kept %+v (%v)", msgs, err)
	}
	if row, err := repo.Get(id, owner); err != nil || row.Status != "open" || row.PauseID != "" {
		t.Errorf("the conversation changed: %+v (%v)", row, err)
	}
}

// Accept's save and a Remove connection of the same pair at the same moment.
// The save goes first, and the Remove revokes the new rule with the pair's
// older ones, or it finds the two no longer connected and writes nothing
// (ErrNotConnected), so the rule conversation can answer as for any removed
// connection. Never another error. The Remove takes the connection row first,
// so a save of a card about one person waits for it: the two do not
// deadlock, and this test does not reach the retry on a deadlock (the next
// test does). One of the two starts a little later each round, so some round
// lands inside the other.
func TestRuleConversationFinishAndARemoveAtOnce(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	repo := NewRuleConversationRepository(database)
	conns := NewConnectionRepository(database)
	now, _ := clock()

	saved := 0
	for round := range 60 {
		owner, sender, id := uuid.NewString(), uuid.NewString(), uuid.NewString() // no foreign keys: no user rows needed
		t.Cleanup(func() {
			conn.Exec(`DELETE FROM rules WHERE owner_id = ?;`, owner)
			conn.Exec(`DELETE FROM rule_messages WHERE conversation_id = ?;`, id)
			conn.Exec(`DELETE FROM rule_conversations WHERE id = ?;`, id)
			conn.Exec(`DELETE FROM connections WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?);`, owner, sender, owner, sender)
		})
		if err := conns.Request(sender, owner); err != nil {
			t.Fatal(err)
		}
		if err := conns.Accept(owner, sender); err != nil {
			t.Fatal(err)
		}
		if ok, err := repo.Start(id, owner, strings.Repeat("0", 64)); !ok || err != nil {
			t.Fatalf("Start: %v %v", ok, err)
		}
		for range 3 {
			addRule(t, conn, owner, sender, "calendar", "read", "allow", now-60, nil)
		}

		var finishErr, removeErr error
		var wg sync.WaitGroup
		start, later := make(chan struct{}), time.Duration(round%20)*100*time.Microsecond
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			if round%2 == 1 {
				time.Sleep(later)
			}
			removeErr = conns.Remove(owner, sender)
		}()
		go func() {
			defer wg.Done()
			<-start
			if round%2 == 0 {
				time.Sleep(later)
			}
			finishErr = repo.Finish(&TurnEnd{ConversationID: id, OwnerID: owner, Status: "saved",
				Rules: []NewRule{{SenderID: sender, ResourceID: "calendar", Action: "read", Access: "deny", TypedSentence: "typed", CardSentence: "card"}},
				Done:  func(_, _ []*RuleWithNames, _ []int64) string { return "Done." }})
		}()
		close(start)
		wg.Wait()
		if removeErr != nil || (finishErr != nil && !errors.Is(finishErr, ErrNotConnected)) {
			t.Fatalf("round %d: remove: %v, finish: %v", round, removeErr, finishErr)
		}

		var active int
		if err := conn.QueryRow(`SELECT COUNT(*) FROM rules WHERE owner_id = ? AND status = 'active';`, owner).Scan(&active); err != nil || active != 0 {
			t.Errorf("round %d: %d active rules about someone who is not a connection (%v)", round, active, err)
		}
		row, err := repo.Get(id, owner)
		if err != nil {
			t.Fatal(err)
		}
		msgs, err := repo.Messages(id)
		if err != nil {
			t.Fatal(err)
		}
		if finishErr == nil {
			saved++
			if row.Status != "saved" || len(msgs) != 1 {
				t.Errorf("round %d: saved, but the conversation is %+v with chat %+v", round, row, msgs)
			}
		} else if row.Status != "open" || row.PauseID != "" || len(msgs) != 0 {
			t.Errorf("round %d: no connection, but the conversation changed: %+v, chat %+v", round, row, msgs)
		}
	}
	t.Logf("saved and then revoked in %d rounds, no connection in %d", saved, 60-saved)
}

// deadlocks is a MySQL connector whose connections answer the next n
// statements that start with prefix with error 1213, as MySQL answers the
// transaction it rolls back in a deadlock.
type deadlocks struct {
	driver.Connector
	prefix string
	n      atomic.Int32
}

func (d *deadlocks) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := d.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return deadlockConn{c, d}, nil
}

type deadlockConn struct {
	driver.Conn
	d *deadlocks
}

func (c deadlockConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if strings.HasPrefix(query, c.d.prefix) && c.d.n.Add(-1) >= 0 {
		return nil, &mysql.MySQLError{Number: 1213, Message: "Deadlock found when trying to get lock; try restarting transaction"}
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

// Finish tries a save that deadlocked (error 1213) once more, and only once.
// The database answers the rule's insert with 1213 as often as each case
// asks, so no race is needed. After two the save gives up, and nothing of it
// is kept.
func TestRuleConversationFinishTriesADeadlockOnceMore(t *testing.T) {
	database := testDB(t)
	conn := database.Conn()
	cfg, err := mysql.ParseDSN(os.Getenv("TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	conns := NewConnectionRepository(database)
	for _, tc := range []struct {
		deadlocks int32
		saved     bool
	}{{1, true}, {2, false}} {
		owner, sender, id := uuid.NewString(), uuid.NewString(), uuid.NewString() // no foreign keys: no user rows needed
		t.Cleanup(func() {
			conn.Exec(`DELETE FROM rules WHERE owner_id = ?;`, owner)
			conn.Exec(`DELETE FROM rule_messages WHERE conversation_id = ?;`, id)
			conn.Exec(`DELETE FROM rule_conversations WHERE id = ?;`, id)
			conn.Exec(`DELETE FROM connections WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?);`, owner, sender, owner, sender)
		})
		if err := conns.Request(sender, owner); err != nil {
			t.Fatal(err)
		}
		if err := conns.Accept(owner, sender); err != nil {
			t.Fatal(err)
		}
		if ok, err := NewRuleConversationRepository(database).Start(id, owner, strings.Repeat("0", 64)); !ok || err != nil {
			t.Fatalf("Start: %v %v", ok, err)
		}
		d := &deadlocks{Connector: connector, prefix: "INSERT INTO rules "}
		d.n.Store(tc.deadlocks)
		deadlocking := sql.OpenDB(d)
		t.Cleanup(func() { deadlocking.Close() })
		repo := &ruleConversationRepository{conn: deadlocking}

		err := repo.Finish(&TurnEnd{ConversationID: id, OwnerID: owner, Status: "saved",
			Messages: []RuleMessage{{Role: "owner", Kind: "text", Body: "typed"}},
			Rules:    []NewRule{{SenderID: sender, ResourceID: "calendar", Action: "read", Access: "deny", TypedSentence: "typed", CardSentence: "card"}},
			Done:     func(_, _ []*RuleWithNames, _ []int64) string { return "Done." }})
		var mysqlErr *mysql.MySQLError
		if tc.saved && err != nil || !tc.saved && !(errors.As(err, &mysqlErr) && mysqlErr.Number == 1213) {
			t.Errorf("%d deadlocks: Finish = %v", tc.deadlocks, err)
		}
		var rules int
		if err := conn.QueryRow(`SELECT COUNT(*) FROM rules WHERE owner_id = ?;`, owner).Scan(&rules); err != nil || (rules == 1) != tc.saved {
			t.Errorf("%d deadlocks: %d rules saved (%v)", tc.deadlocks, rules, err)
		}
		row, err := repo.Get(id, owner)
		if err != nil {
			t.Fatal(err)
		}
		msgs, err := repo.Messages(id)
		if err != nil {
			t.Fatal(err)
		}
		if tc.saved && (row.Status != "saved" || len(msgs) != 2) || !tc.saved && (row.Status != "open" || len(msgs) != 0) {
			t.Errorf("%d deadlocks: the conversation is %+v with chat %+v", tc.deadlocks, row, msgs)
		}
	}
}
