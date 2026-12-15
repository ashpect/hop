package rules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/cloudwego/eino/compose"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// The rule conversation's errors carry their HTTP text.
var (
	ErrTurnRunning = errors.New("a turn is already running")
	ErrNotShowing  = errors.New("not the card now showing")
	ErrDailyLimit  = errors.New("you can send 200 rule messages in 24 hours, try again later")
)

const (
	dailyMessages = 200 // owner messages over the last 24 hours, so nobody can run up the API bill
	failedText    = "Something went wrong on my side. Please try again."
	refusalText   = "I can only help with access rules."
)

// Conversations runs the owner's rule conversation (12-rule-flow.md, "What
// the server does for one owner message"). Nothing lives in memory between
// two requests: a turn loads the saved state, claims the turn in SQL, runs
// the graph and writes back in one transaction, so a restart between two
// messages loses nothing.
type Conversations struct {
	convs     repository.RuleConversationRepository
	conns     repository.ConnectionRepository
	resources ResourceLister
	rules     RuleLister
	grants    GrantLister
	settle    Settler // nil: nothing waits (tests)
	model     Model
	// Set by NewConversations; tests change them.
	hash      string           // prompt_hash of this server
	now       func() time.Time // the server's clock: "now" and the moment the owner typed
	callLimit time.Duration    // one model call
	turnLimit time.Duration    // one owner message, under the two-minute dead-turn close
}

// ResourceLister lists an owner's live resources (repository.ResourceRepository).
type ResourceLister interface {
	List(ownerID string) ([]*repository.Resource, error)
}

// RuleLister lists an owner's rules, newest first (repository.RuleRepository).
type RuleLister interface {
	List(ownerID string) ([]*repository.RuleWithNames, error)
}

// GrantLister lists live grants (repository.GrantRepository).
type GrantLister interface {
	List(userID string, f repository.GrantFilter) ([]*repository.Grant, error)
}

// Settler answers the requests that wait on the owner again (steps 9 to 11
// of impl/21-contract.md, 5.4), after a rule is accepted: a rule accepted
// while a request waits answers it at once (04 open point 3).
// requests.Service is the one.
type Settler interface {
	SettleWaiting(ownerID, askerID, resourceID, action string)
}

func NewConversations(convs repository.RuleConversationRepository, conns repository.ConnectionRepository, resources ResourceLister,
	rules RuleLister, grants GrantLister, settle Settler, model Model) *Conversations {
	return &Conversations{convs: convs, conns: conns, resources: resources, rules: rules, grants: grants, settle: settle, model: model,
		hash: promptHash, now: time.Now, callLimit: 30 * time.Second, turnLimit: 100 * time.Second}
}

// Get returns the owner's open conversation, or nil.
func (c *Conversations) Get(ownerID string) (*ConversationView, error) {
	row, err := c.find(ownerID)
	if row == nil || err != nil {
		return nil, err
	}
	return c.view(row)
}

// Message sends what the owner typed. It starts a conversation when none is
// open, answers the question Hop asked, or, while a card shows, counts as
// Edit with that text as what to change. offset is the app's UTC offset in
// seconds: Claude needs the owner's "now" to turn "6pm" into a moment.
func (c *Conversations) Message(ctx context.Context, ownerID, text string, offset int) (*ConversationView, error) {
	return c.MessageEditing(ctx, ownerID, text, offset, 0)
}

// MessageEditing is Message from Edit on a saved rule (04 open point 5):
// replaces is that rule's id, and the add card that follows replaces it, so
// its Accept saves the new rule and revokes that one in one step. 0, or an
// id that is no rule of the owner's that still answers, replaces nothing.
func (c *Conversations) MessageEditing(ctx context.Context, ownerID, text string, offset int, replaces int64) (*ConversationView, error) {
	typed := c.now()
	if err := c.limit(ownerID); err != nil {
		return nil, err
	}
	row, err := c.find(ownerID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		row = &repository.RuleConversation{ID: uuid.NewString()} // a new id, never used again
		started, err := c.convs.Start(row.ID, ownerID, c.hash)
		if err != nil {
			return nil, fmt.Errorf("rules.Conversations.Message: %w", err)
		}
		if !started { // another first message of this owner got in first
			return nil, ErrTurnRunning
		}
	} else if err := c.claim(row, ownerID, ""); err != nil {
		return nil, err
	}
	return c.run(ctx, ownerID, row, OwnerInput{Kind: "message", Text: text, Replaces: replaces}, typed, time.FixedZone("", offset))
}

// Decide is a click on the card now showing: kind accept or edit.
func (c *Conversations) Decide(ctx context.Context, ownerID, kind, cardID string) (*ConversationView, error) {
	if err := c.limit(ownerID); err != nil {
		return nil, err
	}
	row, err := c.find(ownerID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotShowing
	}
	if err := c.claim(row, ownerID, cardID); err != nil {
		return nil, err
	}
	return c.run(ctx, ownerID, row, OwnerInput{Kind: kind, CardID: cardID}, time.Time{}, nil)
}

// Close drops the owner's open conversation, for "New rule". Not while a turn
// runs in it: that turn's message would go uncounted, and the next message
// could start a second turn at once. A dead turn is closed by find first.
func (c *Conversations) Close(ownerID string) error {
	row, err := c.find(ownerID)
	if row == nil || err != nil {
		return err
	}
	err = c.convs.Close(ownerID)
	switch {
	case errors.Is(err, repository.ErrNotFound): // a turn took it, or it ended, since find
		return ErrTurnRunning
	case err != nil:
		return fmt.Errorf("rules.Conversations.Close: %w", err)
	}
	return nil
}

// limit answers ErrDailyLimit once the owner sent the day's messages. A click
// can call the model too (an Edit, or an Accept that fails the re-check), so
// it is refused as well, and a click whose turn failed counts (run).
func (c *Conversations) limit(ownerID string) error {
	n, err := c.convs.OwnerMessages(ownerID)
	if err != nil {
		return fmt.Errorf("rules.Conversations.limit: %w", err)
	}
	if n >= dailyMessages {
		return ErrDailyLimit
	}
	return nil
}

// find first closes the owner's conversation when its turn died, it sat idle
// for 24 hours or it began under another prompt, then returns the open one,
// or nil.
func (c *Conversations) find(ownerID string) (*repository.RuleConversation, error) {
	if err := c.convs.CloseStale(ownerID, c.hash); err != nil {
		return nil, fmt.Errorf("rules.Conversations.find: %w", err)
	}
	row, err := c.convs.Open(ownerID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("rules.Conversations.find: %w", err)
	}
	return row, nil
}

// claim takes the conversation's turn in SQL before Eino is called: a pause
// id that does not match would make Eino pause again with a new id and kill
// the live card. The pause id comes from the row, never from the app.
func (c *Conversations) claim(row *repository.RuleConversation, ownerID, cardID string) error {
	if row.PauseID == "" {
		return ErrTurnRunning
	}
	err := c.convs.Claim(row.ID, ownerID, row.PauseID, cardID)
	switch {
	case errors.Is(err, repository.ErrNotFound) && cardID != "":
		return ErrNotShowing // a double click, a stale card, or a card that is not this owner's
	case errors.Is(err, repository.ErrNotFound):
		return ErrTurnRunning
	case err != nil:
		return fmt.Errorf("rules.Conversations.claim: %w", err)
	}
	return nil
}

// run is one turn of a conversation whose turn this request holds. A turn
// that fails gives the turn back, and Hop says so: the old pause still works
// and no loop budget is used, but the turn counts for the daily limit, a
// click too, or failed Edit clicks could call the model without end.
func (c *Conversations) run(ctx context.Context, ownerID string, row *repository.RuleConversation, in OwnerInput,
	typed time.Time, loc *time.Location) (*ConversationView, error) {
	var owner []repository.RuleMessage
	if in.Kind == "message" { // a click adds no line of the owner's
		owner = []repository.RuleMessage{{Role: "owner", Kind: "text", Body: in.Text}}
	}
	// once runs the graph from the row's pause and writes what the turn made
	// in its one transaction. A failed try writes nothing.
	var saved []repository.NewRule
	once := func() error {
		t := &turn{c: c, typed: typed, loc: loc, replaces: in.Replaces, store: rowStore{blob: row.State}}
		pause, err := t.invoke(ctx, ownerID, row, in)
		if err != nil {
			return err
		}
		end := &repository.TurnEnd{ConversationID: row.ID, OwnerID: ownerID, Messages: append(owner, t.msgs...)}
		if t.final == "" {
			end.Status, end.State, end.PauseID, end.WaitingFor = "open", t.store.blob, pause, t.waiting
			if t.waiting == "decision" {
				end.CardID = t.cardID
			}
		} else {
			end.Status, end.Rules, end.Revoke, end.Done = t.final, t.rules, t.revoke, t.done
		}
		if err := c.convs.Finish(end); err != nil {
			return err
		}
		saved = t.rules
		return nil
	}
	err := once()
	if errors.Is(err, repository.ErrNotConnected) || errors.Is(err, repository.ErrRuleChanged) {
		// A Remove connection got in after Accept read the connections, or a
		// rule of a remove card was revoked after Accept read the rules, and
		// nothing was saved. The click runs once more: it reads them again, so
		// the re-check fails as for any person who is no longer a connection,
		// or any rule that is no longer active.
		slog.Info("rule save found the card out of date, running Accept again", "user_id", ownerID, "conversation_id", row.ID, "err", err)
		err = once()
	}
	if err == nil {
		c.settleFor(ownerID, saved)
	}
	if errors.Is(err, repository.ErrNotFound) {
		// Closed while the turn ran (a dead turn, or another prompt): it
		// saves nothing, but the owner's words stay, so the daily count holds.
		if err := c.convs.Fail(row.ID, row.PauseID, owner); err != nil {
			return nil, fmt.Errorf("rules.Conversations.run: %w", err)
		}
		return c.viewOf(row.ID, ownerID)
	}
	if err != nil {
		slog.Error("rule conversation turn failed", "user_id", ownerID, "conversation_id", row.ID, "err", err)
		text := failedText
		if errors.Is(err, errRefusal) {
			text = refusalText
		}
		if owner == nil { // a click: a line with no text, which view never shows, so the daily limit counts it
			owner = []repository.RuleMessage{{Role: "owner", Kind: "text"}}
		}
		if err := c.convs.Fail(row.ID, row.PauseID, append(owner, repository.RuleMessage{Role: "hop", Kind: "text", Body: text})); err != nil {
			return nil, fmt.Errorf("rules.Conversations.run: %w", err)
		}
	}
	return c.viewOf(row.ID, ownerID)
}

// settleFor answers again the waiting requests that newly saved rules cover
// (impl/21-contract.md, part 2, "A rule is accepted"): the person's requests
// on the rule's resource for the rule's action, write too for a deny on
// read, and every action for a rule with none. It runs after the commit.
func (c *Conversations) settleFor(ownerID string, saved []repository.NewRule) {
	if c.settle == nil {
		return
	}
	for _, r := range saved {
		for _, a := range covered(r.Action, r.Access, []string{""}) { // "" is SettleWaiting's every action
			c.settle.SettleWaiting(ownerID, r.SenderID, r.ResourceID, a)
		}
	}
}

// turn is one owner action: what the nodes need, and what they make for the
// turn's one transaction. The nodes write nothing to the database.
type turn struct {
	c          *Conversations
	conns      []*repository.ConnectionWithUser // the owner's, read once per turn
	resources  []Resource                       // the owner's live resources, read once per turn
	ownerRules []*repository.RuleWithNames      // the owner's rules, newest first, read once per turn
	grants     []*repository.Grant              // the live grants on the owner's resources, read once per turn
	typed      time.Time                        // message turns: when the message reached the server
	loc        *time.Location                   // message turns: the owner's UTC offset
	replaces   int64                            // message turns from Edit on a saved rule: its id
	store      rowStore
	calls      int // model calls in this turn

	msgs    []repository.RuleMessage // what Hop says, in order
	rules   []repository.NewRule     // what Accept saves, in the card's order
	revoke  []int64                  // what Accept revokes, on a remove card
	waiting string                   // reply | decision, at a pause
	cardID  string                   // at a pause for a decision: the card showing
	final   string                   // saved | given_up, when the graph ended
}

func (t *turn) say(kind, body string) {
	t.msgs = append(t.msgs, repository.RuleMessage{Role: "hop", Kind: kind, Body: body})
}

// invoke resumes the graph at the row's pause with the owner's input, or
// starts it for a new conversation, and runs it until it pauses again or
// ends, within the turn's time limit. A closed tab does not stop it halfway.
// It returns the new pause id, which changes on every pause, or "" when the
// graph ended.
func (t *turn) invoke(ctx context.Context, ownerID string, row *repository.RuleConversation, in OwnerInput) (string, error) {
	var err error
	if t.conns, err = t.c.conns.List(ownerID); err != nil {
		return "", err
	}
	list, err := t.c.resources.List(ownerID)
	if err != nil {
		return "", err
	}
	t.resources = ResourcesOf(list)
	if t.ownerRules, err = t.c.rules.List(ownerID); err != nil {
		return "", err
	}
	if t.grants, err = t.c.grants.List(ownerID, repository.GrantFilter{}); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), t.c.turnLimit)
	defer cancel()
	flow, err := t.graph(ctx)
	if err != nil {
		return "", err
	}
	// The hooks make the turn's trace (tracing.go). On a resume Eino gives the
	// input only to the hooks, so the trace shows what the owner sent.
	opts := []compose.Option{compose.WithCheckPointID(row.ID), compose.WithCallbacks(traceHandler(row.ID))}
	start := Step{Outcome: in.Kind, Text: in.Text}
	if row.PauseID == "" {
		_, err = flow.Invoke(ctx, start, opts...)
	} else {
		// Resume only with the paused node's own id (InterruptContexts[0].ID).
		_, err = flow.Invoke(compose.ResumeWithData(ctx, row.PauseID, &in), start, opts...)
	}
	// A pause comes back as an error.
	if info, paused := compose.ExtractInterruptInfo(err); paused && len(info.InterruptContexts) > 0 {
		return info.InterruptContexts[0].ID, nil
	}
	if err == nil && t.final == "" {
		err = errors.New("rules: the graph ended without save or give up")
	}
	return "", err
}

// done is Hop's reply after a save: Done about the rules the card touched,
// with a "now" not earlier than the start of a row that starts at Accept.
// That start is the database's NOW(), which can be a second ahead of Go's
// clock, and an earlier "now" would say "From [[T]] ..." for a rule that
// starts at once.
func (t *turn) done(all, touched []*repository.RuleWithNames, ended []int64) string {
	now := t.c.now()
	for i, r := range touched {
		if i < len(t.rules) && t.rules[i].StartsAt == nil && r.StartsAt.After(now) {
			now = r.StartsAt
		}
	}
	return Done(all, touched, ended, now)
}

// rowStore is Eino's checkpoint store for one turn. It starts from the row's
// state, and what Eino saves at the pause goes back to the row in the turn's
// one transaction. Eino writes nothing on a failed turn.
type rowStore struct{ blob []byte }

func (s *rowStore) Get(context.Context, string) ([]byte, bool, error) {
	return s.blob, s.blob != nil, nil
}
func (s *rowStore) Set(_ context.Context, _ string, b []byte) error { s.blob = b; return nil }

func (c *Conversations) viewOf(id, ownerID string) (*ConversationView, error) {
	row, err := c.convs.Get(id, ownerID)
	if err != nil {
		return nil, fmt.Errorf("rules.Conversations.view: %w", err)
	}
	return c.view(row)
}

// view is the conversation as the web app sees it. The presets, the pause,
// the state and Claude's history never leave the server.
func (c *Conversations) view(row *repository.RuleConversation) (*ConversationView, error) {
	msgs, err := c.convs.Messages(row.ID)
	if err != nil {
		return nil, fmt.Errorf("rules.Conversations.view: %w", err)
	}
	v := &ConversationView{ID: row.ID, State: stateOf(row), Messages: []MessageView{}}
	for _, m := range msgs {
		if m.Role == "owner" && m.Body == "" { // a failed click, kept only for the daily limit (run)
			continue
		}
		mv := MessageView{ID: m.ID, Role: m.Role, Kind: m.Kind}
		if m.Kind == "card" {
			var card CardView
			if err := json.Unmarshal([]byte(m.Body), &card); err != nil {
				return nil, fmt.Errorf("rules.Conversations.view: card %d: %w", m.ID, err)
			}
			card.Showing = v.State == "waiting_for_decision" && card.ID == row.CardID
			if card.Notes == nil {
				card.Notes = []string{}
			}
			mv.Card = &card
		} else {
			mv.Text = m.Body
		}
		v.Messages = append(v.Messages, mv)
	}
	return v, nil
}

// stateOf reads a running turn from the pause id: the claim leaves
// waiting_for and card_id as they were.
func stateOf(row *repository.RuleConversation) string {
	switch {
	case row.Status != "open":
		return row.Status // saved | given_up | closed
	case row.PauseID == "":
		return "running"
	case row.WaitingFor == "decision":
		return "waiting_for_decision"
	}
	return "waiting_for_owner"
}
