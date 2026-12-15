package repository

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// RuleConversation is an owner's rule conversation row (11-data.md). An
// empty string stands for NULL: PauseID is empty while a turn runs,
// WaitingFor before the first pause and after the end, CardID while no card
// shows.
type RuleConversation struct {
	ID         string
	Status     string // open | saved | given_up | closed
	PauseID    string
	WaitingFor string // reply | decision
	CardID     string // the card now showing
	State      []byte // the flow's saved state as Eino wrote it; nil before the first pause and after the end
}

// RuleMessage is one line of the chat as the owner sees it.
type RuleMessage struct {
	ID   int64
	Role string // owner | hop
	Kind string // text | card | done | give_up
	Body string // the text, or the card as JSON
}

// NewRule is one preset of the card as Accept saves it. Action "" is every
// action of the resource. CardParts is the card sentence's parts as JSON,
// "[]" when the card has none.
type NewRule struct {
	SenderID, ResourceID, Action, Access string
	StartsAt                             *int64 // Unix seconds; nil starts the rule at Accept, by the database's NOW()
	EndsAt                               *int64 // Unix seconds; nil is forever
	TypedSentence, CardSentence          string
	CardParts                            string
}

// TurnEnd is everything one finished turn writes, in one transaction
// (12-rule-flow.md, "What the server does for one owner message").
type TurnEnd struct {
	ConversationID, OwnerID string
	Status                  string // open (paused again) | saved | given_up
	State                   []byte // open: what Eino saved at the pause
	PauseID, WaitingFor     string // open
	CardID                  string // open and waiting for a decision: the card now showing
	Messages                []RuleMessage
	Rules                   []NewRule // saved, an add card: its presets, in the card's order
	Revoke                  []int64   // saved, a remove card: its rules, revoked all or none; an add card from Edit: the rule it replaces
	// Done writes Hop's reply after a save from the owner's rules after it
	// (newest first) and the rules the card touched, in the card's order: the
	// rows saved, then the rows revoked, with, for each, how many live grants
	// ended with it (0 for a row saved). It runs inside the transaction, so it
	// sees the rows' real starts_at.
	Done func(all, touched []*RuleWithNames, ended []int64) string
}

// RuleConversationRepository persists rule_conversations and rule_messages.
// Every lookup carries the owner, so nobody reaches another owner's
// conversation.
type RuleConversationRepository interface {
	// CloseStale closes the owner's open conversation when its turn has run
	// for over two minutes (its process died after the claim), when nothing
	// happened in it for 24 hours, or when it began under another prompt hash.
	CloseStale(ownerID, promptHash string) error
	// Open returns the owner's open conversation, or ErrNotFound.
	Open(ownerID string) (*RuleConversation, error)
	// Get returns one of the owner's conversations, open or ended, or ErrNotFound.
	Get(id, ownerID string) (*RuleConversation, error)
	// Start opens a conversation whose first turn is running. false when the
	// owner already has an open one.
	Start(id, ownerID, promptHash string) (bool, error)
	// Claim takes the turn paused at pauseID; with a cardID, only while that
	// card is the one showing. ErrNotFound when another request took it first,
	// or the card is not the one showing.
	Claim(id, ownerID, pauseID, cardID string) error
	// Fail gives a failed turn back: its messages are kept and the old pause
	// is written back, or, with no old pause (the first turn), it closes.
	Fail(id, oldPauseID string, msgs []RuleMessage) error
	// Finish writes a finished turn. ErrNotFound, with nothing written, when
	// the conversation was closed while the turn ran. ErrNotConnected, with
	// nothing written, when a rule's two people are no longer connected.
	Finish(end *TurnEnd) error
	// Close closes the owner's open conversation while no turn runs in it.
	// ErrNotFound when none is open, or its turn is running.
	Close(ownerID string) error
	// Messages returns a conversation's chat, oldest first.
	Messages(conversationID string) ([]RuleMessage, error)
	// OwnerMessages counts the owner's messages over the last 24 hours.
	OwnerMessages(ownerID string) (int, error)
}

// ErrNotConnected is Finish's answer when a rule's two people are no longer
// connected: a Remove connection got in after the turn read the connections.
var ErrNotConnected = errors.New("repository: no longer a connection")

// ErrRuleChanged is Finish's answer when a rule of a remove card is no longer
// active: it was revoked after the turn read the rules. Nothing is written.
var ErrRuleChanged = errors.New("repository: a rule on the card is no longer active")

type ruleConversationRepository struct {
	conn *sql.DB
}

func NewRuleConversationRepository(database *db.DB) RuleConversationRepository {
	return &ruleConversationRepository{conn: database.Conn()}
}

// closeOpen ends the owner's open conversation and clears what only an open
// one needs. WHERE open_owner = ? reads one entry of its unique key.
const closeOpen = `UPDATE rule_conversations
	SET status = 'closed', state = NULL, pause_id = NULL, waiting_for = NULL, card_id = NULL
	WHERE open_owner = ?`

// CloseStale's first condition is the plan's dead-turn close (11-data.md):
// without it a conversation whose process died after the claim stays locked
// for good.
func (r *ruleConversationRepository) CloseStale(ownerID, promptHash string) error {
	_, err := r.conn.ExecContext(context.Background(), closeOpen+`
		AND ((pause_id IS NULL AND updated_at < NOW() - INTERVAL 2 MINUTE)
		     OR updated_at < NOW() - INTERVAL 24 HOUR
		     OR prompt_hash <> ?);`,
		ownerID, promptHash)
	if err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.CloseStale: %w", err)
	}
	return nil
}

// Close leaves a running turn alone, also when a claim lands just before it.
func (r *ruleConversationRepository) Close(ownerID string) error {
	res, err := r.conn.ExecContext(context.Background(), closeOpen+` AND pause_id IS NOT NULL;`, ownerID)
	return oneRow("repository.RuleConversationRepository.Close", res, err)
}

const conversationSelect = `SELECT id, status, COALESCE(pause_id, ''), COALESCE(waiting_for, ''), COALESCE(card_id, ''), state
	FROM rule_conversations `

func (r *ruleConversationRepository) Open(ownerID string) (*RuleConversation, error) {
	return r.one("Open", conversationSelect+`WHERE open_owner = ?;`, ownerID)
}

func (r *ruleConversationRepository) Get(id, ownerID string) (*RuleConversation, error) {
	return r.one("Get", conversationSelect+`WHERE id = ? AND owner_id = ?;`, id, ownerID)
}

func (r *ruleConversationRepository) one(method, query string, args ...any) (*RuleConversation, error) {
	var c RuleConversation
	err := r.conn.QueryRowContext(context.Background(), query, args...).
		Scan(&c.ID, &c.Status, &c.PauseID, &c.WaitingFor, &c.CardID, &c.State)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.RuleConversationRepository.%s: %w", method, err)
	}
	return &c, nil
}

// Start inserts the row with no pause id: its first turn is running. The
// open_owner key refuses a second open conversation for the owner (MySQL
// 1062), as when two first messages arrive at once.
func (r *ruleConversationRepository) Start(id, ownerID, promptHash string) (bool, error) {
	_, err := r.conn.ExecContext(context.Background(),
		`INSERT INTO rule_conversations (id, owner_id, prompt_hash) VALUES (?, ?, ?);`,
		id, ownerID, promptHash)
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("repository.RuleConversationRepository.Start: %w", err)
	}
	return true, nil
}

// Claim is the plan's one update (11-data.md): only the first of two clicks
// changes the row. Accept and Edit also name the card, so an old card's
// Accept cannot take the turn with the current pause id.
func (r *ruleConversationRepository) Claim(id, ownerID, pauseID, cardID string) error {
	query := `UPDATE rule_conversations SET pause_id = NULL
		WHERE id = ? AND owner_id = ? AND status = 'open' AND pause_id = ?`
	args := []any{id, ownerID, pauseID}
	if cardID != "" {
		query += ` AND waiting_for = 'decision' AND card_id = ?`
		args = append(args, cardID)
	}
	res, err := r.conn.ExecContext(context.Background(), query+`;`, args...)
	return oneRow("repository.RuleConversationRepository.Claim", res, err)
}

// Fail keeps the messages even when the conversation was closed meanwhile,
// so the owner's words and the daily count stay true. Eino wrote nothing on
// the failed turn, so the old pause still works and no budget was used.
func (r *ruleConversationRepository) Fail(id, oldPauseID string, msgs []RuleMessage) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.Fail: begin: %w", err)
	}
	defer tx.Rollback()

	if err := addMessages(ctx, tx, id, msgs); err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.Fail: %w", err)
	}
	if oldPauseID != "" {
		_, err = tx.ExecContext(ctx,
			`UPDATE rule_conversations SET pause_id = ? WHERE id = ? AND status = 'open' AND pause_id IS NULL;`,
			oldPauseID, id)
	} else {
		_, err = tx.ExecContext(ctx,
			`UPDATE rule_conversations SET status = 'closed', state = NULL WHERE id = ? AND status = 'open';`, id)
	}
	if err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.Fail: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.Fail: commit: %w", err)
	}
	return nil
}

// Finish first writes the conversation row, which must still be open with
// its turn running: a conversation closed meanwhile (the dead-turn close, or
// another prompt) gets no rules. Then the rules, in the card's order, so a
// later line gets a bigger id; an empty start takes the database's own
// clock. Each rule is inserted only while the two are connected, reading
// their connection row with a shared lock: a Remove connection at the same
// moment either commits first, and the rule is not saved, or waits, and then
// revokes it (decision 28). A remove card's rules are revoked, all or none,
// with the grants they made, and so is the rule an add card from Edit
// replaces, before a new deny rule ends or cuts the grants it covers
// (cutForDeny), so the replaced rule does not count there. Then the chat,
// with the "Done" reply worked out from the rows the card touched. When MySQL
// reports a deadlock (error 1213), it is tried once more: MySQL has already
// rolled the deadlocked transaction back.
// A Remove connection takes the connection row first, so a card about one
// person waits for it and does not deadlock. A card that names two people
// can, when one of them is removed at that moment.
func (r *ruleConversationRepository) Finish(end *TurnEnd) error {
	err := r.finish(end)
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1213 {
		err = r.finish(end)
	}
	return err
}

func (r *ruleConversationRepository) finish(end *TurnEnd) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.Finish: begin: %w", err)
	}
	defer tx.Rollback()

	var state, pause, waiting, card any // an ended conversation keeps none of them
	if end.Status == "open" {
		state, pause, waiting = end.State, end.PauseID, end.WaitingFor
		if end.CardID != "" {
			card = end.CardID
		}
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE rule_conversations SET state = ?, pause_id = ?, waiting_for = ?, card_id = ?, status = ?
		 WHERE id = ? AND owner_id = ? AND status = 'open' AND pause_id IS NULL;`,
		state, pause, waiting, card, end.Status, end.ConversationID, end.OwnerID)
	if err := oneRow("repository.RuleConversationRepository.Finish: conversation", res, err); err != nil {
		return err
	}

	msgs := end.Messages
	if len(end.Rules) > 0 || len(end.Revoke) > 0 {
		var ids, ended []int64
		for _, nr := range end.Rules {
			res, err := tx.ExecContext(ctx,
				`INSERT INTO rules (owner_id, sender_id, resource_id, action, access, starts_at, ends_at,
				                    typed_sentence, card_sentence, card_parts, conversation_id)
				 SELECT ?, ?, ?, NULLIF(?, ''), ?, COALESCE(FROM_UNIXTIME(?), NOW()), FROM_UNIXTIME(?), ?, ?, ?, ?
				 FROM connections
				 WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?) AND status = 'accepted'
				 FOR SHARE;`,
				end.OwnerID, nr.SenderID, nr.ResourceID, nr.Action, nr.Access, nr.StartsAt, nr.EndsAt,
				nr.TypedSentence, nr.CardSentence, cmp.Or(nr.CardParts, "[]"), end.ConversationID,
				end.OwnerID, nr.SenderID, end.OwnerID, nr.SenderID)
			if err != nil {
				return fmt.Errorf("repository.RuleConversationRepository.Finish: rule: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("repository.RuleConversationRepository.Finish: rule: %w", err)
			}
			if n == 0 {
				return fmt.Errorf("repository.RuleConversationRepository.Finish: rule: %s: %w", nr.SenderID, ErrNotConnected)
			}
			id, err := res.LastInsertId()
			if err != nil {
				return fmt.Errorf("repository.RuleConversationRepository.Finish: rule id: %w", err)
			}
			ids, ended = append(ids, id), append(ended, 0)
		}
		// Before the cut: a rule an Edit replaces no longer answers (04 open point 5).
		for _, id := range end.Revoke {
			n, err := revokeRule(ctx, tx, end.OwnerID, id)
			if errors.Is(err, ErrNotFound) {
				return fmt.Errorf("repository.RuleConversationRepository.Finish: rule %d: %w", id, ErrRuleChanged)
			}
			if err != nil {
				return fmt.Errorf("repository.RuleConversationRepository.Finish: revoke: %w", err)
			}
			ids, ended = append(ids, id), append(ended, n)
		}
		for _, nr := range end.Rules {
			if nr.Access == "deny" {
				if err := cutForDeny(ctx, tx, end.OwnerID, nr); err != nil {
					return fmt.Errorf("repository.RuleConversationRepository.Finish: grants: %w", err)
				}
			}
		}
		all, err := listRules(ctx, tx, end.OwnerID)
		if err != nil {
			return fmt.Errorf("repository.RuleConversationRepository.Finish: rules: %w", err)
		}
		touched := make([]*RuleWithNames, len(ids))
		for _, rule := range all {
			if i := slices.Index(ids, rule.ID); i >= 0 {
				touched[i] = rule
			}
		}
		msgs = append(slices.Clone(msgs), RuleMessage{Role: "hop", Kind: "done", Body: end.Done(all, touched, ended)})
	}
	if err := addMessages(ctx, tx, end.ConversationID, msgs); err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.Finish: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("repository.RuleConversationRepository.Finish: commit: %w", err)
	}
	return nil
}

// cutForDeny ends or cuts the open grants a new deny rule covers (decision
// 12; impl/21-contract.md, part 2, "Saving a deny rule"): the person's grants
// on the rule's resource for the rule's action, write too when it is read,
// and every action when it has none. Open, not only live: a once grant is
// used as soon as its request is allowed, and that run may still wait for
// its device, or come back as unreachable and make the grant live again.
// Each ends where the rules, the new one among them, first answer deny for
// its action (DenyFrom, decision 11): now ends it, with the requests allowed
// on it that their device has not taken; later cuts its end there. A grant
// that ends before that is left alone. "Now" is the database's clock, the
// clock of the new rule's start.
func cutForDeny(ctx context.Context, tx *sql.Tx, ownerID string, nr NewRule) error {
	where, args := `1 = 1`, []any{}
	switch nr.Action {
	case "":
	case "read":
		where = `g.action IN ('read', 'write')`
	default:
		where, args = `g.action = ?`, []any{nr.Action}
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT g.id, g.action, UNIX_TIMESTAMP(g.ends_at), UNIX_TIMESTAMP(NOW()) FROM grants g
		 WHERE g.owner_id = ? AND g.holder_id = ? AND g.resource_id = ? AND g.ended_at IS NULL AND `+where+`
		 ORDER BY g.id FOR UPDATE;`, append([]any{ownerID, nr.SenderID, nr.ResourceID}, args...)...)
	if err != nil {
		return err
	}
	type grant struct {
		id     int64
		action string
		ends   *time.Time
	}
	var list []grant
	var now int64
	for rows.Next() {
		var g grant
		var ends sql.NullInt64
		if err := rows.Scan(&g.id, &g.action, &ends, &now); err != nil {
			rows.Close()
			return err
		}
		g.ends = unixTime(ends)
		list = append(list, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(list) == 0 {
		return err
	}
	spans, err := ruleSpans(ctx, tx, ownerID, nr.SenderID, nr.ResourceID)
	if err != nil {
		return err
	}
	at := fromUnix(now)
	for _, g := range list {
		from := DenyFrom(spans, g.action, at)
		switch {
		case from == nil:
		case !from.After(at):
			if _, err := endGrantsDenying(ctx, tx, "deny_rule", `g.id = ?`, g.id); err != nil {
				return err
			}
		case g.ends == nil || g.ends.After(*from):
			if _, err := tx.ExecContext(ctx, `UPDATE grants SET ends_at = FROM_UNIXTIME(?) WHERE id = ?;`, from.Unix(), g.id); err != nil {
				return err
			}
		}
	}
	return nil
}

func addMessages(ctx context.Context, tx *sql.Tx, conversationID string, msgs []RuleMessage) error {
	for _, m := range msgs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO rule_messages (conversation_id, role, kind, body) VALUES (?, ?, ?, ?);`,
			conversationID, m.Role, m.Kind, m.Body); err != nil {
			return fmt.Errorf("message: %w", err)
		}
	}
	return nil
}

func (r *ruleConversationRepository) Messages(conversationID string) ([]RuleMessage, error) {
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT id, role, kind, body FROM rule_messages WHERE conversation_id = ? ORDER BY id;`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("repository.RuleConversationRepository.Messages: %w", err)
	}
	defer rows.Close()

	var out []RuleMessage
	for rows.Next() {
		var m RuleMessage
		if err := rows.Scan(&m.ID, &m.Role, &m.Kind, &m.Body); err != nil {
			return nil, fmt.Errorf("repository.RuleConversationRepository.Messages: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// OwnerMessages is the daily limit's count: a rolling 24 hours, because
// "today" by date gave different counts under different session zones
// (11-data.md, tested). rule_messages has no owner column, so it joins.
func (r *ruleConversationRepository) OwnerMessages(ownerID string) (int, error) {
	var n int
	err := r.conn.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM rule_messages m JOIN rule_conversations c ON c.id = m.conversation_id
		 WHERE c.owner_id = ? AND m.role = 'owner' AND m.created_at > NOW() - INTERVAL 24 HOUR;`,
		ownerID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("repository.RuleConversationRepository.OwnerMessages: %w", err)
	}
	return n, nil
}
