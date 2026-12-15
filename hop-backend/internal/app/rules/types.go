package rules

// revokeRequest is the body of POST /api/v1/rules/revoke: the rule's id. The
// owner is the login token's user, never a field of the body.
type revokeRequest struct {
	ID int64 `json:"id"`
}

// messageRequest is the body of POST /api/v1/rules/conversation/message.
type messageRequest struct {
	Text string `json:"text"` // what the owner typed
	Time string `json:"time"` // the app's current time: RFC 3339 with the browser's UTC offset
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

// CardView is a card in the chat. Its presets never leave the server.
type CardView struct {
	ID        string   `json:"id"`        // Accept and Edit send it back
	Sentences []string `json:"sentences"` // the combiner's fixed wording, moments as [[...]] tokens
	Showing   bool     `json:"showing"`   // the card now showing: the only one with Accept and Edit
}
