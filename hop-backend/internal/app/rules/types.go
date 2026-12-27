package rules

import (
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	sentences "github.com/conscience-ai/netlayer/internal/app/words"
)

// revokeRequest is the body of POST /api/v1/rules/revoke: the rule's id. The
// owner is the login token's user, never a field of the body.
type revokeRequest struct {
	ID int64 `json:"id"`
}

// messageRequest is the body of POST /api/v1/rules/conversation/message.
type messageRequest struct {
	Text     string `json:"text"`     // what the owner typed
	Time     string `json:"time"`     // the app's current time: RFC 3339 with the browser's UTC offset
	Replaces int64  `json:"replaces"` // Edit on a saved rule: that rule's id (04 open point 5); absent or 0 for none
}

// cardRequest is the body of POST /api/v1/rules/conversation/accept and
// /edit: the card's id, never a pause id.
type cardRequest struct {
	CardID string `json:"card_id"`
}

// ConversationView is the owner's rule conversation as the web app sees it.
type ConversationView struct {
	ID       string        `json:"id"`
	State    string        `json:"state"`    // waiting_for_owner | waiting_for_decision | running | saved | given_up | closed
	Messages []MessageView `json:"messages"` // oldest first
}

// MessageView is one chat line.
type MessageView struct {
	ID   int64     `json:"id"`
	Role string    `json:"role"`           // owner | hop
	Kind string    `json:"kind"`           // text | card | done | give_up
	Text string    `json:"text,omitempty"` // every kind but card
	Card *CardView `json:"card,omitempty"` // kind card only
}

// CardView is a card in the chat (docs/internals.md, 3.10). Its presets
// never leave the server.
type CardView struct {
	ID        string               `json:"id"`        // Accept and Edit send it back
	Kind      string               `json:"kind"`      // add (Accept, Edit) | remove (Revoke, Edit)
	Sentences []sentences.Sentence `json:"sentences"` // the combiner's fixed wording, moments as [[...]] tokens
	Notes     []string             `json:"notes"`     // what follows: grants a deny ends, an older rule, a revoke
	Showing   bool                 `json:"showing"`   // the card now showing: the only one with its buttons
}

// RuleView is a rule as the owner's screens show it (docs/internals.md,
// 3.10): the rules list, one rule, a person's rules.
type RuleView struct {
	ID         int64              `json:"id"`
	Name       string             `json:"name"` // in English words, for remove_rule
	Person     wire.Person        `json:"person"`
	Resource   RuleResource       `json:"resource"`
	Action     *string            `json:"action"` // null: every action of the resource
	Access     string             `json:"access"`
	StartsAt   time.Time          `json:"starts_at"`
	EndsAt     *time.Time         `json:"ends_at"` // null: no end
	Status     string             `json:"status"`  // active | revoked
	Ended      bool               `json:"ended"`   // ends_at has passed
	Sentence   sentences.Sentence `json:"sentence"`
	Typed      string             `json:"typed"`
	Answered   int                `json:"answered"`
	Refused    int                `json:"refused"`
	GrantsMade int                `json:"grants_made"`
	CreatedAt  time.Time          `json:"created_at"`
	RevokedAt  *time.Time         `json:"revoked_at"`
}

// RuleResource is a rule's resource; gone when it left the list.
type RuleResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Gone bool   `json:"gone"`
}

// sentenceOf is a rule's sentence as it was saved, its resource by today's name.
func sentenceOf(r *repository.RuleWithNames) sentences.Sentence {
	return sentences.SentenceOf(r.CardSentence, r.CardParts, r.Resource)
}

// viewOfRule is a rule as RuleView shows it.
func viewOfRule(r *repository.RuleWithNames) RuleView {
	v := RuleView{ID: r.ID, Name: ruleName(r), Person: personOf(r), Resource: RuleResource{r.ResourceID, r.Resource, r.ResourceGone},
		Access: r.Access, StartsAt: r.StartsAt, EndsAt: r.EndsAt, Status: r.Status, Ended: r.Ended,
		Sentence: sentenceOf(r), Typed: r.TypedSentence,
		Answered: r.Answered, Refused: r.Refused, GrantsMade: r.GrantsMade, CreatedAt: r.CreatedAt, RevokedAt: r.RevokedAt}
	if r.Action != "" {
		v.Action = &r.Action
	}
	return v
}
