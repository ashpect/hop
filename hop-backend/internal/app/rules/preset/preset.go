// Package preset is the small fixed form a rule is made from
// (01-policy-addition.md, "The rule (the preset)"). The model fills it, the
// checks and the combiner in package rules read it, and Accept saves it. It
// imports nothing from this module, so the repository can use it too.
package preset

// Forever is the Until of a rule with no end: "never" is deny with Forever,
// "always" is allow with Forever. It is stored as an empty ends_at.
const Forever = "forever"

// Preset is one rule to add, or, with Rule set, one rule to revoke
// (remove_rule). The tools' schema holds every field but Username, all
// required: the model sends "" for a field it does not use. Username is
// filled by code when exactly one connection matches Name, never by the
// model. From and Until are RFC 3339 moments; an empty From starts the rule
// at Accept; Until is a moment or Forever, and an empty Until fails the
// checks. JSON null decodes to "", so the note's "From": null works.
type Preset struct {
	Name     string `json:"name"`      // the name as the owner typed it
	Username string `json:"username"`  // filled by code
	Resource string `json:"resource"`  // one of the owner's resource names
	Action   string `json:"action"`    // one of its actions; "" in a deny is every action, "" in an allow becomes read
	Access   string `json:"access"`    // allow | deny | unclear
	From     string `json:"from"`      // RFC 3339, or "" for "starts at Accept"
	Until    string `json:"until"`     // RFC 3339, or Forever, or "" (never passes: "For how long?")
	LeftOver string `json:"left_over"` // the exact words that fit no field
	Rule     string `json:"rule"`      // remove_rule: a name from fetch_rule; every other field ""
}
