// Package preset is the small fixed form a rule is made from
// (01-policy-addition.md, "The rule (the preset)"). The model fills it, the
// checks and the combiner in package rules read it, and Accept saves it. It
// imports nothing from this module, so the repository can use it too.
package preset

// Forever is the Until of a rule with no end: "never" is deny with Forever,
// "always" is allow with Forever. It is stored as an empty ends_at.
const Forever = "forever"

// Preset is one rule as the model hands it over. Username is filled by code
// when exactly one connection matches Name, never by the model. From and
// Until are RFC 3339 moments; an empty From starts the rule at Accept; Until
// is a moment or Forever, and an empty Until fails the checks. JSON null
// decodes to "", so the note's "From": null works.
type Preset struct {
	Name       string `json:"name"`       // the name as the owner typed it
	Username   string `json:"username"`   // filled by code
	Resource   string `json:"resource"`   // an identifier from 02-onboarding.md
	Permission string `json:"permission"` // read | write
	Access     string `json:"access"`     // allow | deny | unclear
	From       string `json:"from"`
	Until      string `json:"until"`
	LeftOver   string `json:"left_over"` // the exact words that fit no field
}
