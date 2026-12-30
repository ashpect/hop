// Package wire is the JSON shared by the hop server, its clients and the
// MCP tools (docs/internals.md, parts 4 and 5). Both sides paste it.
package wire

import "encoding/json"

// Needs is what an action needs from the asker.
type Needs struct {
	Kind   string  `json:"kind"`             // nothing | question | instruction | params
	Params []Param `json:"params,omitempty"` // kind params only, 1 to 8
}

// Param is one typed parameter of a custom action.
type Param struct {
	Name    string   `json:"name"`              // a-z, 0-9, _; 1 to 40
	Type    string   `json:"type"`              // date | number | one_of
	Choices []string `json:"choices,omitempty"` // one_of only, 1 to 20
}

// Gives is what an action gives back.
type Gives struct {
	Kind   string  `json:"kind"`             // text | file | version | fields
	Fields []Field `json:"fields,omitempty"` // kind fields only, 1 to 12
}

// Field is one named field of an answer.
type Field struct {
	Name  string `json:"name"`
	About string `json:"about"` // "a list of start and end times"
}

// Action is one action of a resource as a client registers it.
type Action struct {
	Name  string `json:"name"`
	Needs Needs  `json:"needs"`
	Gives Gives  `json:"gives"`
}

// Inputs is what one request sends for its action: none for needs nothing,
// or exactly one field.
type Inputs struct {
	Question    string            `json:"question,omitempty"`
	Instruction string            `json:"instruction,omitempty"`
	Params      map[string]string `json:"params,omitempty"`
}

// Device is a device as the owner's API shows it.
type Device struct {
	ID             string  `json:"id"`
	Ident          string  `json:"ident"` // hop@username-devicename
	Name           string  `json:"name"`
	Online         bool    `json:"online"`
	LastSeen       *string `json:"last_seen"`
	AnswerRequests bool    `json:"answer_requests"`
	Agents         []Agent `json:"agents"`
	Resources      int     `json:"resources"`
	ResourcesOn    int     `json:"resources_on"`
	LastRequestAt  *string `json:"last_request_at"`
	CreatedAt      string  `json:"created_at"`
}

// Agent is one agent on a device.
type Agent struct {
	Name  string `json:"name"`  // Claude Code
	State string `json:"state"` // connected | not connected
}

// RegisterDeviceRequest is POST /api/v1/devices, made with a web session or
// the token of an approved device sign in, which adds one device.
// DeviceID names a device of the caller to sign in again: it gets a new
// credential and is answered as it is. Any other id adds a new device.
type RegisterDeviceRequest struct {
	Name     string `json:"name"`
	DeviceID string `json:"device_id,omitempty"`
}

// RegisterDeviceResponse carries the device credential, shown once.
type RegisterDeviceResponse struct {
	Device Device `json:"device"`
	Token  string `json:"token"` // hopd_ and 64 hex
}

// ClientMe is GET /api/v1/client/me.
type ClientMe struct {
	Device struct {
		ID             string `json:"id"`
		Ident          string `json:"ident"`
		Name           string `json:"name"`
		AnswerRequests bool   `json:"answer_requests"`
	} `json:"device"`
	Owner Person `json:"owner"`
}

// Person is someone on hop: the username, and the display name or "".
type Person struct {
	Username string `json:"username"`
	Name     string `json:"name"`
}

// ClientResource is one resource in PUT /api/v1/client/resources.
type ClientResource struct {
	Key      string   `json:"key"` // the client's own key, never a path
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`  // file | folder | custom
	About    string   `json:"about"` // "File · 14 KB"
	Actions  []Action `json:"actions"`
	Proposal string   `json:"proposal,omitempty"` // custom: the id of the proposal whose definition this device runs
}

// ProposalIn is POST /api/v1/client/proposals: a draft the device's agent
// made, as the device sends it (custom resources, contract 5.4).
type ProposalIn struct {
	ID      string           `json:"id"`    // made by the device: a UUID in lower case
	Agent   string           `json:"agent"` // "Claude Code"
	Kind    string           `json:"kind"`  // add | change
	Key     string           `json:"key"`   // the device's own key of the resource
	Name    string           `json:"name"`
	Server  ProposalServer   `json:"server"`
	Actions []ProposalAction `json:"actions"`
}

// ProposalServer is the one MCP server a custom resource uses.
type ProposalServer struct {
	Kind string `json:"kind"`           // connector | url
	Name string `json:"name,omitempty"` // connector: the name Claude Code shows, "claude.ai Google Calendar", and behind it "#" and a mark of its claude.ai account, when that is known
	URL  string `json:"url,omitempty"`  // url: scheme and host, and "#" and a mark of the whole address
}

// ProposalAction is one action of a proposal: one call of one tool.
type ProposalAction struct {
	Name      string           `json:"name"`
	Prompt    string           `json:"prompt"`
	Does      string           `json:"does,omitempty"`   // what it does in one plain line, at most 160 characters; "" from an older client
	Effect    string           `json:"effect,omitempty"` // with changes only: what people the owner allows can do, "put events in your calendar"
	Changes   bool             `json:"changes"`
	Tool      string           `json:"tool"`      // the tool's own name, as its server lists it: "suggest_time"
	Arguments json.RawMessage  `json:"arguments"` // the template (contract 2.4)
	Needs     Needs            `json:"needs"`
	Limits    map[string]Limit `json:"limits,omitempty"` // by param name: every date and number param has one
	Gives     Gives            `json:"gives"`
}

// Limit is what the device allows for one param (decision D-7).
type Limit struct {
	DaysBack  *int     `json:"days_back,omitempty"`  // date
	DaysAhead *int     `json:"days_ahead,omitempty"` // date
	Least     *float64 `json:"least,omitempty"`      // number
	Most      *float64 `json:"most,omitempty"`       // number
}

// ProposalStates is GET /api/v1/client/proposals?ids=...
type ProposalStates struct {
	Proposals []ProposalState `json:"proposals"`
}

// ProposalState is one proposal's state as its device asks.
type ProposalState struct {
	ID    string `json:"id"`
	State string `json:"state"` // waiting | approved | denied | replaced | gone
}

// SyncResourcesRequest is the device's whole list.
type SyncResourcesRequest struct {
	Resources []ClientResource `json:"resources"`
}

// SyncResourcesResponse is what the server holds for the device after the sync.
type SyncResourcesResponse struct {
	Resources []SyncedResource `json:"resources"`
}

// SyncedResource is one resource as the server holds it.
type SyncedResource struct {
	Key     string         `json:"key"`
	ID      string         `json:"id"`
	Name    string         `json:"name"` // may carry a number: "drafts (2)"
	Actions []SyncedAction `json:"actions"`
}

// SyncedAction is an action's switch.
type SyncedAction struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// AgentsRequest is PUT /api/v1/client/agents.
type AgentsRequest struct {
	Agents []Agent `json:"agents"`
}

// Work is the reply of GET /api/v1/client/work.
type Work struct {
	Device struct {
		AnswerRequests bool `json:"answer_requests"`
	} `json:"device"`
	Runs  []Run    `json:"runs"`
	Stop  []string `json:"stop"`  // ids the device named in running that the server no longer wants run: kill, delete, post nothing
	Taken []string `json:"taken"` // ids the device named whose result the server holds: put the hidden version in place
	Now   string   `json:"now"`   // the server's clock when it answered, RFC 3339; with Run.Deadline it gives a run's time left
}

// Run is one allowed request for this device.
type Run struct {
	RequestID string      `json:"request_id"`
	Resource  RunResource `json:"resource"`
	Action    RunAction   `json:"action"`
	Inputs    Inputs      `json:"inputs"`
	Deadline  string      `json:"deadline"` // the server stops waiting then
}

// RunResource names the resource as this device registered it.
type RunResource struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Proposal string `json:"proposal,omitempty"` // custom: the definition the request was let through for
}

// RunAction is the action as the server holds it, with its switch.
type RunAction struct {
	Name  string `json:"name"`
	Needs Needs  `json:"needs"`
	Gives Gives  `json:"gives"`
	On    bool   `json:"on"`
}

// Result is POST /api/v1/client/results/{request_id}.
type Result struct {
	Outcome    string            `json:"outcome"`               // ran | failed
	Kind       string            `json:"kind,omitempty"`        // ran: text | file | version | fields
	Text       string            `json:"text,omitempty"`        // text
	Name       string            `json:"name,omitempty"`        // file, version
	DataBase64 string            `json:"data_base64,omitempty"` // file: at most 50 MB once decoded
	Fields     map[string]string `json:"fields,omitempty"`      // fields
	Reason     string            `json:"reason,omitempty"`      // failed: halted | refused | timeout | run_failed
	Detail     string            `json:"detail,omitempty"`      // failed: why, for the owner, at most 500 characters
	NoCall     bool              `json:"no_call,omitempty"`     // failed, custom: no call went out; left out, it may have
}

// OffersArgs is the input of the MCP tool hop_offers.
type OffersArgs struct {
	Person string `json:"person" jsonschema:"the person's name, or @ and their username, or me for your own person"`
}

// Offers is the structured result of hop_offers.
type Offers struct {
	People []Offer `json:"people"`
}

// Offer is what one person offers the caller.
type Offer struct {
	Username  string          `json:"username"`
	Name      string          `json:"name"`
	Resources []OfferResource `json:"resources"`
}

// OfferResource is one resource with its actions that are on.
type OfferResource struct {
	Name    string        `json:"name"`
	Actions []OfferAction `json:"actions"`
}

// OfferAction is one action that is on.
type OfferAction struct {
	Action     string `json:"action"`
	Needs      Needs  `json:"needs"`
	Gives      Gives  `json:"gives"`
	NeedsWords string `json:"needs_words"`
	GivesWords string `json:"gives_words"`
}

// RequestArgs is the input of the MCP tool hop_request.
type RequestArgs struct {
	Person      string            `json:"person" jsonschema:"the person's name, or @ and their username, or me for your own person"`
	Resource    string            `json:"resource" jsonschema:"a resource name from hop_offers"`
	Action      string            `json:"action" jsonschema:"an action of that resource from hop_offers"`
	Question    string            `json:"question,omitempty" jsonschema:"for an action that needs a question"`
	Instruction string            `json:"instruction,omitempty" jsonschema:"for an action that needs an instruction"`
	Params      map[string]string `json:"params,omitempty" jsonschema:"for an action that needs params"`
	Period      string            `json:"period,omitempty" jsonschema:"once (the default), forever, or a span such as 30m, 1h or 7d"`
}

// RequestOutcome is the structured result of hop_request.
type RequestOutcome struct {
	RequestID string       `json:"request_id"`       // "" when nothing was stored
	State     string       `json:"state"`            // ran | waiting | running | denied | failed | lapsed
	Said      string       `json:"said"`             // the sentence told; for ran, "", or when it ran, if that was before this call, and that it gave back no words
	Result    *AskerResult `json:"result,omitempty"` // ran only
}

// AskerResult is a result as the asker gets it.
type AskerResult struct {
	Kind      string            `json:"kind"` // text | file | version | fields
	Text      string            `json:"text,omitempty"`
	Name      string            `json:"name,omitempty"`
	URL       string            `json:"url,omitempty"`        // file: the download link
	ExpiresAt string            `json:"expires_at,omitempty"` // file: the link works until then
	Fields    map[string]string `json:"fields,omitempty"`
}
