package words

import "github.com/conscience-ai/netlayer/internal/app/wire"

// Line picks an activity item's line (impl/21-contract.md, 3.9). person is
// the asker for side in, and the owner who was asked for side out; agent is
// the label of the owner's agent that asked, for side out.
func Line(side, state, basis string, person wire.Person, agent, action, resource, period string, seconds int64) Sentence {
	allowed := state == "allowed" || state == "ran" || state == "failed"
	switch {
	case side == "out":
		return AskedOut(agent, person, action, resource)
	case state == "waiting":
		return Request(person, action, resource, period, seconds)
	case basis == "owner" && allowed:
		return Allowed(false, person, action, resource)
	case basis == "owner" && state == "denied":
		return Denied(false, person, action, resource)
	case basis == "rule" && allowed:
		return Allowed(true, person, action, resource)
	case basis == "rule" && state == "denied":
		return Denied(true, person, action, resource)
	}
	return AskedIn(person, action, resource)
}
