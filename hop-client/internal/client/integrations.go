package client

// Import: the apps Claude Code on this Mac has connected at claude.ai, each a
// card with actions the owner may add. hop knows two and drafted their actions
// itself; for any other the owner's own Claude Code suggests some
// (suggest.go). The owner's click with their picks is their approval. From
// there it is a custom resource as any other: the same dry run, store,
// proposal and checks of each run.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// lookEvery is how long what Claude Code had connected is taken as so: a
// connector the owner just connected shows soon after.
var lookEvery = 10 * time.Second

// maxWaiting is how many proposals of one device the server lets wait.
const maxWaiting = 5

var (
	// accountRule is an address of a Google account.
	accountRule = regexp.MustCompile(`^[^\s"\\{}<>@]{1,120}@[^\s"\\{}<>@]{1,120}$`)
	driveIDRule = regexp.MustCompile(`^[A-Za-z0-9_-]{10,}$`)
	slackIDRule = regexp.MustCompile(`^[CDFGU][A-Z0-9]{6,}$`)
	// ownerRule finds {owner} in a template, past {{ and }}, which write a brace.
	ownerRule = regexp.MustCompile(`\{\{|\}\}|\{owner\}`)
)

// integration is one app as a card offers it.
type integration struct {
	id        string
	connector string     // its shown name in Claude Code: claude.ai Google Calendar
	by        string     // who wrote its actions: hop, or claude for the owner's Claude Code
	field     ownerField // what {owner} in its arguments stands for
	draft     Draft      // named as the app; no actions when nothing is ready
	// hop's own only: small calls. The last one with what it needs is made for
	// real at the click (works).
	tries []DraftAction
	wrong string // said when that does not work with the owner's value
}

// ownerField is how a card asks for the one value only the owner knows.
type ownerField struct {
	Label   string `json:"label"`
	Hint    string `json:"hint"`
	Missing string `json:"missing"` // said when it is empty and a picked action needs it
	Value   string `json:"value"`
}

// putOwner writes the owner's value in a template in place of {owner}. Its
// braces are doubled, so it is always text and never a placeholder.
func putOwner(args json.RawMessage, value string) json.RawMessage {
	quoted, _ := json.Marshal(strings.NewReplacer("{", "{{", "}", "}}").Replace(value))
	return ownerRule.ReplaceAllFunc(args, func(m []byte) []byte {
		if string(m) == "{owner}" {
			return quoted[1 : len(quoted)-1]
		}
		return m
	})
}

// asks says whether an action's call needs the owner's value.
func asks(a DraftAction) bool { return !bytes.Equal(putOwner(a.Arguments, ""), a.Arguments) }

// slotsAsked is how many free times a day is asked for at most.
const slotsAsked = 20

// integrationsOf is what hop drafted itself, for an owner whose Claude Code
// is signed in as account. The drafts are made anew at each call, so nobody
// changes another's.
//
// None takes free text as a param (02, "Parameters are typed and limited"):
// a question goes only to the model that reads the file. Drive's list has
// only files the owner owns, without a line of what is in them. The prompts
// tell the owner, and the run, what comes back; but for a question, what does
// is written by hop's code (answers.go).
func integrationsOf(account string) []integration {
	const calendar, drive = "mcp__claude_ai_Google_Calendar__", "mcp__claude_ai_Google_Drive__"
	day := DraftParam{Name: "day", Type: "date"}
	hours := []string{"07", "08", "09", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "20", "21", "22"}
	return []integration{
		{id: "google-calendar", connector: "claude.ai Google Calendar", by: "hop",
			field: ownerField{Label: "Your calendar", Hint: "you@gmail.com", Missing: "Type the Google address of your calendar first.", Value: account},
			wrong: "Google Calendar could not read the calendar with that address. Check the address, then try again.",
			tries: []DraftAction{
				{Tool: calendar + "list_events", Arguments: json.RawMessage(`{"startTime": "2000-01-01T00:00:00", "endTime": "2000-01-02T00:00:00", "pageSize": 1}`)},
				{Tool: calendar + "suggest_time", Params: []DraftParam{day},
					Arguments: json.RawMessage(`{"attendeeEmails": ["{owner}"], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "durationMinutes": 60, "preferences": {"pageSize": 1}}`)},
			},
			draft: Draft{Name: "Google Calendar", Server: DraftServer{Kind: "connector"}, Actions: []DraftAction{
				{
					Name: "find a free slot",
					Does: "Returns available time slots for a given date and duration.",
					Prompt: "Give back the free times of the day asked that are at least as long as the length asked, one a line: the start and the end, and at the end the time zone. " +
						"Never give back anything else.",
					Tool:   calendar + "suggest_time",
					Params: []DraftParam{day, {Name: "length", Type: "one_of", Choices: []string{"15", "30", "60"}}},
					Arguments: json.RawMessage(`{"attendeeEmails": ["{owner}"], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", ` +
						`"durationMinutes": "{length:number}", "preferences": {"pageSize": ` + strconv.Itoa(slotsAsked) + `}}`),
					Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}},
					answer: "google free times",
				},
				{
					Name: "read event titles",
					Does: "Returns event titles and times for a given date.",
					Prompt: "Give back the events of the day asked, one a line: the start and the end, or all day, and the title. " +
						"For an event marked private, write Private in place of its title. Never give back descriptions, places, links or people.",
					Tool:   calendar + "list_events",
					Params: []DraftParam{day},
					// 20 events with long descriptions still fit what a run can read
					Arguments: json.RawMessage(`{"startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "orderBy": "startTime", "pageSize": 20}`),
					Fields:    []wire.Field{{Name: "events", About: "a list of times and titles"}},
					answer:    "google events",
				},
				{
					Name:    "add an event",
					Does:    "Creates a 30-minute event at a given date and hour.",
					Changes: true,
					Effect:  "put events in your calendar",
					Prompt: "Add an event of 30 minutes, named Added through hop, on the day and at the hour asked. Give back its day, its start and its end, and at the end the time zone. " +
						"Never give back its link, its id or anything else.",
					Tool:   calendar + "create_event",
					Params: []DraftParam{day, {Name: "hour", Type: "one_of", Choices: hours}},
					Arguments: json.RawMessage(`{"calendarId": "{owner}", "summary": "Added through hop", ` +
						`"startTime": "{day}T{hour}:00:00", "endTime": "{day}T{hour}:30:00"}`),
					Fields: []wire.Field{{Name: "event", About: "the day, the start and the end of the event"}},
					answer: "google added event",
				},
			}}},
		{id: "google-drive", connector: "claude.ai Google Drive", by: "hop",
			field: ownerField{Label: "Link of the file", Hint: "Paste it here", Missing: "Paste the link of the file first."},
			wrong: "Google Drive could not open the file under that link. Check the link, then try again.",
			tries: []DraftAction{
				{Tool: drive + "search_files", Arguments: json.RawMessage(`{"query": "title = 'a name no file has: hop'", "pageSize": 1, "excludeContentSnippets": true}`)},
				{Tool: drive + "get_file_metadata", Arguments: json.RawMessage(`{"fileId": "{owner}", "excludeContentSnippets": true}`)},
			},
			draft: Draft{Name: "Google Drive", Server: DraftServer{Kind: "connector"}, Actions: []DraftAction{
				{
					Name: "list recent files",
					Does: "Returns the 20 most recently modified files: name, type and date.",
					Prompt: "Give back the owner's 20 newest files, one a line: its name, its kind and the day it last changed. " +
						"Never give back links, ids, people, or anything else about a file.",
					Tool:   drive + "search_files",
					Params: []DraftParam{},
					Arguments: json.RawMessage(`{"query": "owner = 'me' and mimeType != 'application/vnd.google-apps.folder'", ` +
						`"orderBy": "modifiedTime desc", "pageSize": 20, "excludeContentSnippets": true}`),
					Fields: []wire.Field{{Name: "files", About: "a list of file names, each with its kind and the day it last changed (UTC)"}},
					answer: "google recent files",
				},
				{
					Name:      "ask about a file",
					Does:      "Answers questions about one selected file.",
					Question:  true,
					Prompt:    "Answer the question only from what is in the file, in plain text. When the file does not answer it, say so. Never give back the link of the file itself, or its id.",
					Tool:      drive + "read_file_content",
					Params:    []DraftParam{},
					Arguments: json.RawMessage(`{"fileId": "{owner}"}`),
				},
			}}},
	}
}

// valueOf reads what the owner typed or pasted as the value the calls take.
func (in integration) valueOf(typed string) (string, error) {
	value := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unseen(r) { // a link copied from a chat can carry one
			return -1
		}
		return r
	}, typed))
	link := linkOf(value)
	// In a name it can belong there (a joined emoji, Persian): without it that is another name.
	if value != strings.TrimSpace(typed) && !(strings.Contains(link.Hostname(), ".") && strings.ContainsAny(value, "/@")) {
		return "", errors.New("That has a character nobody can see, which hop cannot take. Type it without that character, or paste a link.")
	}
	parts := strings.Split(link.Path, "/")
	switch host := link.Hostname(); in.connector {
	case "claude.ai Google Calendar":
		if !accountRule.MatchString(value) {
			return "", errors.New(in.field.Missing)
		}
	case "claude.ai Google Drive":
		if host == "docs.google.com" || host == "drive.google.com" {
			value = link.Query().Get("id")
			if i := slices.IndexFunc(parts, func(p string) bool { return p == "d" || p == "folders" }); i >= 0 && i+1 < len(parts) {
				value = parts[i+1]
			}
		}
		if !driveIDRule.MatchString(value) {
			return "", errors.New("That is not the link of a file in Google Drive.")
		}
	case "claude.ai Slack":
		if host == "slack.com" || strings.HasSuffix(host, ".slack.com") {
			ids := slices.DeleteFunc(parts, func(p string) bool { return !slackIDRule.MatchString(p) })
			if len(ids) == 0 {
				return "", errors.New("hop found no channel or canvas in that link.")
			}
			value = ids[len(ids)-1]
		}
	}
	if utf8.RuneCountInString(value) > 500 || strings.ContainsFunc(value, unicode.IsControl) {
		return "", errors.New("Paste one line of at most 500 characters.")
	}
	return value, nil
}

// linkOf is a pasted link, with or without its https://. What is no link has
// a host that no app has.
func linkOf(s string) *url.URL {
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return &url.URL{}
	}
	return u
}

// drafted is the draft a click makes, with the owner's value in it, and the
// picks in its order. An action nobody picked is in it too, to be added
// switched off, but not one that needs a value nobody gave. The error is for
// the owner.
func (in integration) drafted(on []string, typed string) (Draft, []string, error) {
	if len(on) == 0 {
		return Draft{}, nil, errors.New("Pick an action first.")
	}
	if len(in.draft.Actions) == 0 { // hop started again since they were suggested
		return Draft{}, nil, errors.New("The suggested actions are gone. Suggest them again.")
	}
	needed := false
	for _, name := range on {
		i := slices.IndexFunc(in.draft.Actions, func(a DraftAction) bool { return a.Name == name })
		if i < 0 {
			return Draft{}, nil, errors.New("on names an action this app does not have")
		}
		needed = needed || asks(in.draft.Actions[i])
	}
	value := ""
	if typed != "" {
		v, err := in.valueOf(typed)
		if err != nil && needed {
			return Draft{}, nil, err
		}
		value = v
	} else if needed {
		return Draft{}, nil, errors.New(in.field.Missing)
	}
	d, picks := in.draft, []string{}
	d.Actions = nil
	for _, a := range in.draft.Actions {
		if asks(a) {
			if value == "" {
				continue
			}
			a.Arguments = putOwner(a.Arguments, value)
		}
		d.Actions = append(d.Actions, a)
		if slices.Contains(on, a.Name) {
			picks = append(picks, a.Name)
		}
	}
	fillDefaults(&d)
	return d, picks, nil
}

// localIntegration is one app as the door gives it.
type localIntegration struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// unknown: nothing is ready for it. looking: Claude Code suggests actions
	// now. offer: a click adds it. adding: that runs now. failed: it did not
	// work; a click tries again. waiting: it waits for the owner on Home. added:
	// it is one of this Mac's resources.
	State   string `json:"state"`
	By      string `json:"by,omitempty"` // hop | claude: in offer, adding and failed
	Problem string `json:"problem,omitempty"`
	// What the click approves, and what it asks for. Only while there is one to
	// make; then the resource shows its own.
	Field      *ownerField   `json:"field,omitempty"`
	Actions    []localAction `json:"actions,omitempty"`
	ResourceID string        `json:"resource_id,omitempty"` // added, once the server gave one
}

// localAction is an action of a card, as a proposal shows it.
type localAction struct {
	wire.ProposalAction
	Asks   bool `json:"asks,omitempty"` // its call needs the field's value
	Picked bool `json:"picked"`         // at first
}

// adding is a click on an app: what it adds, and whether it still runs, or
// why it did not work.
type adding struct {
	draft   Draft
	on      []string // the owner's picks
	value   string   // as they typed it
	runs    bool
	problem string
	sent    string // the proposal of this app's clicks that the server did not confirm
}

// connectorLook is what Claude Code had when hop last looked.
type connectorLook struct {
	at      time.Time
	servers []agent.ServerState
	account string // its own sign in's address, most often the one Google Calendar has too
}

func (l connectorLook) connected(name string) bool {
	return slices.Contains(l.servers, agent.ServerState{Name: name, Status: "connected"})
}

// connectors looks at what Claude Code has connected (a listing run: no
// model call), or gives the last look: any, or one not older than lookEvery.
func (d *Door) connectors(ctx context.Context, any bool) (connectorLook, error) {
	sc, _, err := d.scoped() // first: a Claude Code disconnected since the last look has nothing to offer
	if err != nil {
		return connectorLook{}, err
	}
	last := func() (connectorLook, context.Context, bool) {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.looked, d.work, !d.looked.at.IsZero() && (any || time.Since(d.looked.at) < lookEvery)
	}
	if l, _, ok := last(); ok { // not held up by a look that runs now
		return l, nil
	}
	d.lookMu.Lock()
	defer d.lookMu.Unlock()
	l, work, ok := last() // the look this one waited for
	if ok {
		return l, nil
	}
	b, err := box.New("")
	if err != nil {
		return connectorLook{}, err
	}
	defer b.Remove()
	// A page that goes away does not cut it short: it may be renewing Claude Code's sign in.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dryLimit)
	defer cancel()
	if work != nil { // a quit does
		defer context.AfterFunc(work, cancel)()
	}
	states, err := sc.Servers(ctx, b.Dir, b.Tmp)
	if err != nil {
		return connectorLook{}, err
	}
	l = connectorLook{at: time.Now(), servers: states}
	if l.account, err = sc.Account(ctx, b.Tmp); err != nil || !accountRule.MatchString(l.account) {
		l.account = "" // the owner types it
	}
	if errors.Is(ctx.Err(), context.Canceled) { // a look cut short is not kept
		return connectorLook{}, ctx.Err()
	}
	d.mu.Lock()
	d.looked = l
	d.mu.Unlock()
	return l, nil
}

// scoped is the agent that sets up custom resources, and the settings it runs with.
func (d *Door) scoped() (agent.Scoped, Settings, error) {
	d.mu.Lock()
	s := d.Settings
	d.mu.Unlock()
	if s.FakeAgent == "" && readKeyID(s.Home) == "" {
		return nil, s, noClaude
	}
	a, err := agentOf(s)
	if err != nil {
		return nil, s, err
	}
	sc, ok := a.(agent.Scoped)
	if !ok {
		return nil, s, refusedError("This device has no agent that runs custom resources.")
	}
	return sc, s, nil
}

// apps are the apps to import from: the two hop knows, then every other
// connector Claude Code has connected, with the actions it suggested. d.mu
// is held.
func (d *Door) apps(seen connectorLook) []integration {
	list := integrationsOf(seen.account)
	for _, s := range seen.servers {
		name, ok := strings.CutPrefix(s.Name, "claude.ai ")
		key := d.Config.DeviceID + " " + s.Name
		click, sg := d.adds[key], d.suggests[key]
		// one that is no longer connected stays while there is something to say of it
		said := click.runs || click.problem != "" || sg.run != nil || sg.problem != ""
		if !ok || s.Status != "connected" && !said || slices.ContainsFunc(list, func(in integration) bool { return in.connector == s.Name }) {
			continue
		}
		in := integration{id: slug(name), connector: s.Name, by: "claude",
			draft: Draft{Name: strings.TrimSpace(cutRunes(strings.ReplaceAll(name, "/", "-"), 60)), Server: DraftServer{Kind: "connector"}}}
		if len(sg.app.draft.Actions) > 0 {
			in = sg.app
		}
		for slices.ContainsFunc(list, func(o integration) bool { return o.id == in.id }) { // two names, one slug
			in.id += "-2"
		}
		list = append(list, in)
	}
	return list
}

// slug is an app's id, from its shown name: google-drive.
func slug(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), "-")
}

// app is the app of an id the app showed the owner, and the status of a refusal.
func (d *Door) app(ctx context.Context, id string) (integration, int, error) {
	named := func(in integration) bool { return in.id == id }
	list := integrationsOf("")
	if !slices.ContainsFunc(list, named) { // the last look, which named it
		seen, status, err := d.look(ctx, true)
		if err != nil {
			return integration{}, status, err
		}
		d.mu.Lock()
		list = d.apps(seen)
		d.mu.Unlock()
	}
	i := slices.IndexFunc(list, named)
	if i < 0 {
		return integration{}, http.StatusBadRequest, errors.New("unknown integration")
	}
	return list[i], http.StatusOK, nil
}

// look is connectors, with the status and the sentence of a failure.
func (d *Door) look(ctx context.Context, any bool) (connectorLook, int, error) {
	seen, err := d.connectors(ctx, any)
	var no refusedError
	switch {
	case errors.As(err, &no):
		return seen, http.StatusConflict, err
	case errors.Is(err, agent.ErrNotNative): // not a 409: the app reads that as not connected
		return seen, http.StatusInternalServerError, err
	case err != nil:
		slog.Warn("Claude Code's connectors could not be listed", "err", err)
		return seen, http.StatusBadGateway, errors.New("Claude Code could not list its connectors.")
	}
	return seen, http.StatusOK, nil
}

// integrations is GET /local/v1/integrations.
func (d *Door) integrations(ctx context.Context) ([]localIntegration, int, error) {
	d.mu.Lock()
	runs := false
	for _, a := range d.adds {
		runs = runs || a.runs
	}
	for _, s := range d.suggests {
		runs = runs || s.run != nil
	}
	d.mu.Unlock()
	seen, status, err := d.look(ctx, runs) // it takes seconds: the clicks are read after it
	if err != nil {
		return nil, status, err
	}
	clicks, suggests := map[string]adding{}, map[string]suggestion{}
	d.mu.Lock()
	deviceID, apps := d.Config.DeviceID, d.apps(seen)
	for _, in := range apps {
		key := deviceID + " " + in.connector
		clicks[in.id], suggests[in.id] = d.adds[key], d.suggests[key]
	}
	d.mu.Unlock()
	// the clicks first: one that ends now is in the store by then
	st, err := (&Customs{Home: d.Settings.Home, DeviceID: deviceID}).read()
	if err != nil {
		slog.Warn("the store of custom resources cannot be read", "err", err)
		return nil, http.StatusInternalServerError, errors.New("This Mac's custom resources cannot be read.")
	}
	w := d.watcherNow()
	list := []localIntegration{}
	for _, in := range apps {
		l := in.stands(clicks[in.id], suggests[in.id], st)
		if l.State == "offer" && !seen.connected(in.connector) { // only what Claude Code has is suggested
			continue
		}
		if e := in.entry(st); l.State == "added" && w != nil {
			l.ResourceID = w.ID(e.Key)
		}
		if l.State == "added" && l.Problem == "" && unconnected(seen.servers, in.connector) {
			l.Problem = needsConnecting(l.Name) // each request fails until then
		}
		if l.State == "added" && l.Problem == "" && in.entry(st).Live.another(seen.account) {
			l.Problem = otherAccount + " Sign in to that one again, or ask Claude Code to set this up again." // the same
		}
		list = append(list, l)
	}
	return list, http.StatusOK, nil
}

// stands is the app as it stands on this device.
func (in integration) stands(click adding, sg suggestion, st customStore) localIntegration {
	l := localIntegration{ID: in.id, Name: strings.TrimPrefix(in.connector, "claude.ai ")}
	if e := in.entry(st); e != nil {
		if l.State = "waiting"; e.Live != nil {
			l.State = "added"
		}
		// since the click: on Home, or by Claude Code
		if e.settled(click) || e.Live != nil && e.Live.ProposalID == click.sent {
			click.problem = ""
		}
	}
	if l.Problem = click.problem; l.Problem != "" && l.State != "added" {
		l.State = "failed"
	}
	switch {
	case click.runs:
		l.State = "adding"
	case l.State != "":
	case sg.run != nil:
		l.State = "looking"
	case len(in.draft.Actions) == 0:
		l.State, l.Problem = "unknown", sg.problem
	default:
		l.State = "offer"
	}
	if slices.Contains([]string{"offer", "adding", "failed"}, l.State) {
		l.By = in.by
	}
	if slices.Contains([]string{"offer", "failed"}, l.State) {
		if l.State == "failed" {
			in.field.Value = click.value // as the owner typed it
		}
		l.Actions = in.actions()
		if l.State == "failed" {
			for i := range l.Actions {
				l.Actions[i].Picked = slices.Contains(click.on, l.Actions[i].Name)
			}
		}
		if slices.ContainsFunc(l.Actions, func(a localAction) bool { return a.Asks }) {
			l.Field = &in.field
		}
	}
	return l
}

// actions are the app's actions with what is picked at first: what is ready
// as it is and changes nothing, or else the first that changes nothing.
func (in integration) actions() []localAction {
	fillDefaults(&in.draft)
	var out []localAction
	picked := false
	for i, a := range proposalActions(in.draft) {
		l := localAction{ProposalAction: a, Asks: asks(in.draft.Actions[i])}
		l.Picked = !a.Changes && (!l.Asks || in.field.Value != "")
		picked = picked || l.Picked
		out = append(out, l)
	}
	if i := slices.IndexFunc(out, func(l localAction) bool { return !l.Changes }); !picked && i >= 0 {
		out[i].Picked = true
	}
	return out
}

// entry is this device's custom resource that is the app's: a live one, else
// one that waits. For an app hop knows any on its connector, one Claude Code
// set up too; for another only the one with the app's name, since an owner
// may share several things of one app.
func (in integration) entry(st customStore) *customEntry {
	is := func(l Live) bool {
		return l.Server.Kind == "connector" && l.Server.Name == in.connector && (in.by == "hop" || strings.EqualFold(l.Draft.Name, in.draft.Name))
	}
	var waiting *customEntry
	for i := range st.Resources {
		e := &st.Resources[i]
		if e.Live != nil && is(*e.Live) {
			return e
		}
		if e.Waiting != nil && is(e.Waiting.Def) {
			waiting = e
		}
	}
	return waiting
}

// mark gives an action with hop's own tool and prompt hop's answer again: a
// hop mcp from before answers, still running in a Claude Code session, writes
// the store without them, and the model's words would be sent.
func (l Live) mark() {
	for i, a := range l.Draft.Actions { // and one without questions leaves that out
		l.Draft.Actions[i].Question = a.Question || len(a.Fields) == 0
	}
	for i := range l.Actions {
		da, la, ok := l.action(l.Actions[i].Name)
		if !ok || la.Answer != "" || da.Question { // the model answers a question
			continue
		}
		for _, in := range integrationsOf("") {
			for _, a := range in.draft.Actions {
				if a.Tool == da.Tool && a.Prompt == da.Prompt {
					l.Actions[i].Answer = a.answer
				}
			}
		}
	}
}

// settled says whether a click has nothing left to do: it is set up so, or
// Claude Code set it up, or proposed it and that waits.
func (e *customEntry) settled(click adding) bool {
	if e.Live != nil {
		return !e.Live.own() || e.Live.is(click.draft)
	}
	return e.byClaude(click)
}

// byClaude says whether what waits is Claude Code's. One that a click sent and
// the server did not confirm is not: the server may never have got it.
func (e *customEntry) byClaude(click adding) bool {
	return e.Waiting != nil && !e.Waiting.Def.own() && e.Waiting.ProposalID != click.sent
}

// is says whether a definition is what a click for the draft makes.
func (l Live) is(d Draft) bool { return sameShape(l.Draft.Actions, d.Actions) }

// own says whether a definition is one hop drafted itself.
func (l Live) own() bool {
	return slices.ContainsFunc(l.Actions, func(a LiveAction) bool { return a.Answer != "" })
}

// addIntegration is POST /local/v1/integrations/add: the owner's one click,
// with the actions they picked and the value they saw or typed. It starts the
// set up and answers at once: that takes about half a minute, and goes on when
// the page is closed. The app reads how it goes from GET /local/v1/integrations.
func (d *Door) addIntegration(ctx context.Context, id string, on []string, value string) (int, error) {
	in, status, err := d.app(ctx, id)
	if err != nil {
		return status, err
	}
	value = strings.TrimSpace(value)
	draft, on, err := in.drafted(on, value)
	if err != nil {
		return http.StatusBadRequest, err
	}
	sc, s, err := d.scoped()
	if err != nil {
		return http.StatusConflict, err
	}
	cfg, api := d.server()
	key := cfg.DeviceID + " " + in.connector
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.work == nil || d.work.Err() != nil {
		return http.StatusConflict, errStarting
	}
	if d.adds[key].runs { // a second click
		return http.StatusOK, nil
	}
	if d.adds == nil {
		d.adds = map[string]adding{}
	}
	click := adding{draft: draft, on: on, value: value, runs: true, sent: d.adds[key].sent}
	d.adds[key] = click
	go func(ctx context.Context) {
		err := d.setUp(ctx, s, sc, cfg.DeviceID, api, in, &click)
		d.mu.Lock()
		defer d.mu.Unlock()
		switch delete(d.adds, key); {
		case ctx.Err() != nil:
		case err != nil:
			click.runs, click.problem = false, err.Error()
			d.adds[key] = click
		default:
			delete(d.suggests, key)
		}
	}(d.work)
	return http.StatusOK, nil
}

var errStarting = errors.New("hop is starting again on this Mac. Try again in a moment.")

// setUp drafts, tries and sends an app as hop mcp would, then gives the
// owner's yes to that one proposal, with their picks. When the server does not
// take the yes, the proposal waits on Home as any other. One that hop set up
// before is changed when this draft is another; one Claude Code set up is left
// as it is. Its error is for the owner.
func (d *Door) setUp(ctx context.Context, s Settings, sc agent.Scoped, deviceID string, api *API, in integration, click *adding) error {
	draft, on := click.draft, click.on
	name := draft.Name
	c := &Customs{Home: s.Home, DeviceID: deviceID, API: api}
	c.Answers(ctx) // what was answered since, so nothing that is gone is replaced
	st, err := c.read()
	if err != nil {
		return errors.New("This Mac's custom resources cannot be read.")
	}
	switch e := in.entry(st); {
	case e != nil && e.settled(*click):
		return nil
	case e != nil && e.byClaude(*click):
		return errors.New("Claude Code is requesting to change " + e.Name + ". Answer that on Home first.")
	case e != nil:
		draft.Replaces = e.Name
		if e.Live != nil { // left out of a change, an action goes with its grants: each must pass
			on = nil
		}
	}
	if err := full(st, name, draft.Replaces); err != nil {
		return err
	}
	if err := in.works(ctx, sc, *click); err != nil {
		return err
	}
	t, err := takeDraft(ctx, s, sc, draft, on)
	if err != nil {
		// The reason is written for an agent, and what follows its first
		// sentence can hold the call's arguments: never in the log.
		why, _, _ := strings.Cut(err.Error(), ". ")
		slog.Warn("an app could not be set up", "name", name, "why", why)
		if st, err := c.read(); err == nil { // an agent may have filled it since
			if err := full(st, name, draft.Replaces); err != nil {
				return err
			}
		}
		var bad triedError
		if errors.As(err, &bad) && slices.Contains(on, bad.action) { // on a change nothing can be left out
			return errors.New(quoted(bad.action) + notWorking)
		}
		return couldNotSetUp(name)
	}
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := api.Call(call, "POST", "/api/v1/proposals/decide", map[string]any{"proposal_id": t.id, "answer": "approve", "on": click.on}, nil); err != nil {
		slog.Warn("an app could not be approved at once", "name", name, "err", err)
		if !t.confirmed { // it may not have the proposal either
			click.sent = t.id
			return errors.New("The hop server did not answer. Try again in a moment.")
		}
		return nil
	}
	c.Answers(ctx) // live, even while the hop folder is missing
	d.lookNow(ctx) // and registered when the app hears that it is added
	return nil
}

func couldNotSetUp(name string) error {
	return errors.New("hop could not set up " + name + ". Check that it is connected in Claude Code, then try again.")
}

// works makes a real call or two before anything is added, as a request would,
// and throws away what comes back. Claude Code can list an app as connected that
// nobody signed in to at claude.ai, and a dry run stops before the call: only
// a call tells, and also whether the owner's address or link is one the app
// has. For hop's own apps it is one of in.tries. For the others it is each
// picked action that changes nothing: a model wrote those calls.
func (in integration) works(ctx context.Context, sc agent.Scoped, click adding) error {
	picked := slices.DeleteFunc(slices.Clone(in.draft.Actions), func(a DraftAction) bool { return !slices.Contains(click.on, a.Name) })
	value := "" // one that no picked action takes is nobody's problem
	if slices.ContainsFunc(picked, asks) {
		value, _ = in.valueOf(click.value)
	}
	tries := slices.DeleteFunc(picked, func(a DraftAction) bool { return a.Changes || !reads(a) })
	if in.by == "hop" {
		tries = nil
		for _, a := range in.tries {
			if value != "" || !asks(a) {
				a.Name, a.Prompt, a.Fields = "try", "Answer with the word done.", []wire.Field{{Name: "done", About: "only the word done"}}
				tries = []DraftAction{a}
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, dryLimit)
	defer cancel()
	problems := make([]error, len(tries))
	atOnce(len(tries), func(i int) { problems[i] = in.try(ctx, sc, tries[i], value) })
	for _, err := range problems {
		if err != nil {
			return err
		}
	}
	return nil
}

// try is one of those calls, with sample values. It gives a problem only when the app
// itself said no: the dry runs judge the rest.
func (in integration) try(ctx context.Context, sc agent.Scoped, a DraftAction, value string) error {
	valued := asks(a)
	a.Arguments = putOwner(a.Arguments, value)
	live := Live{Server: wire.ProposalServer{Kind: "connector", Name: in.connector}}
	sent := wire.Inputs{Params: samples(a.Params, now())}
	if a.Question {
		sent.Question = sampleQuestion
	}
	res, err := (&Runner{Scoped: sc}).handleCustom(ctx, live, a, LiveAction{Name: a.Name, Tool: a.Tool}, sent)
	b := boundOf(live.Server, a.Tool)
	switch {
	case err == nil && res.Outcome == "ran":
		return nil
	case err == nil && res.Detail == needsConnecting(b.label):
		return errors.New(res.Detail + " Connect it there, then add it again.")
	case err != nil || !slices.Contains([]string{gaveError, leftOne, gaveTooMuch}, strings.TrimPrefix(res.Detail, b.short)):
		slog.Warn("an app could not be tried", "name", in.draft.Name, "why", res.Detail, "err", err)
		return nil
	case in.by != "hop" && valued:
		return errors.New(quoted(a.Name) + " did not work when hop tried it. Check what you pasted, or leave it out.")
	case in.by != "hop":
		return errors.New(quoted(a.Name) + notWorking)
	case valued:
		return errors.New(in.wrong)
	}
	return couldNotSetUp(in.draft.Name)
}

const notWorking = " did not work when hop tried it. Try again, or leave it out."

// quoted is an action's name in a sentence for the owner: “Find a free slot”.
func quoted(action string) string {
	first := cutRunes(action, 1)
	return "“" + strings.ToUpper(first) + action[len(first):] + "”"
}

// reads says whether an action only reads, by its tool's own name and the
// values of its call. What a draft says of an action is a model's word: that is
// not enough to make a call nobody asked for. So the name starts with a word that reads
// (after the app's own: slack_read_channel), and nothing in it or in a value
// says otherwise: get_or_create, {"action": "delete"}, {"confirm": true}.
func reads(a DraftAction) bool {
	words := toolWords(a.Tool, wordsOf)
	if len(words) == 0 || !slices.Contains(reading, words[0]) {
		return false
	}
	args, err := decodeTemplate(a.Arguments)
	if err != nil {
		return false
	}
	var values func(v any)
	values = func(v any) {
		switch v := v.(type) {
		case string:
			words = append(words, wordsOf(v)...)
		case bool:
			if v {
				words = append(words, "confirm")
			}
		case []any:
			for _, x := range v {
				values(x)
			}
		case map[string]any:
			for _, x := range v {
				values(x)
			}
		}
	}
	values(args)
	for _, p := range a.Params { // a choice becomes a value
		words = append(words, wordsOf(strings.Join(p.Choices, " "))...)
	}
	return !slices.ContainsFunc(words, func(w string) bool { return slices.Contains(changing, w) })
}

func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

// toolWords are the words of a tool's own name, past the app's own.
func toolWords(tool string, split func(string) []string) []string {
	app, short, ok := splitTool(tool)
	if !ok { // a url server's: the name alone
		short = tool
	}
	words := split(short)
	for own := wordsOf(app); len(words) > 1 && slices.Contains(own, words[0]); {
		words = words[1:]
	}
	return words
}

// humpRule finds where the next word starts in createPage.
var humpRule = regexp.MustCompile(`([a-z])([A-Z])`)

// changesByName says whether a tool's own name says that it changes something,
// by the first word of it that says anything: send_message, createPage,
// notion-calendar-create-events, issue_write, but not calendar_list_changes. A
// noun can be taken for one (user_post_count): that is a warning too many.
func changesByName(tool string) bool {
	_, _, connector := splitTool(tool)
	words := toolWords(tool, func(s string) []string { return wordsOf(humpRule.ReplaceAllString(s, "$1 $2")) })
	for i, w := range words {
		switch {
		case slices.Contains(reading, w), slices.Contains([]string{"retrieve", "check", "download"}, w): // but not find_and_replace, check_availability_and_book
			rest := words[i+1:]
			joins := slices.IndexFunc(rest, func(w string) bool { return w == "and" || w == "or" || w == "then" })
			return joins >= 0 && slices.ContainsFunc(rest[joins:], func(w string) bool { return slices.Contains(changing, w) })
		case slices.Contains([]string{"run", "execute", "order", "resolve"}, w): // run_query, order_status
		case w == "convert" && !connector: // convert_time; Notion's convert-page-to-skill makes something
		case slices.Contains(changing, w):
			return true
		}
	}
	return false
}

// reading are words of a tool's name that only reads.
var reading = strings.Fields("get list read search fetch find query view show count lookup describe")

// changing are words of a call that may change something.
var changing = strings.Fields(`accept add append apply approve archive assign book buy call cancel change clear close complete confirm convert copy create
	decline delete disable drop duplicate edit enable execute forward import insert invite join label leave mark merge move order patch pay post publish
	purchase push put react remove rename replace reply reset resolve respond restore run save schedule send set share start stop submit subscribe toggle
	transition trash trigger unlabel unmark unsubscribe untrash update upload write`)

// full is why this Mac takes no resource named name, or no change of the one
// named replaces, whatever its draft says. The error is for the owner.
func full(st customStore, name, replaces string) error {
	waiting := 0
	for _, e := range st.Resources {
		if replaces != "" && e.Name == replaces {
			continue
		}
		if e.goesBy(name) {
			return errors.New("This Mac already has another custom resource named " + name + ".")
		}
		if e.Waiting != nil {
			waiting++
		}
	}
	switch {
	case replaces == "" && len(st.Resources) >= maxCustom:
		return errors.New("This Mac has " + strconv.Itoa(maxCustom) + " custom resources already.")
	case waiting >= maxWaiting:
		return errors.New("Five requests of your agents wait already. Answer one on Home first.")
	}
	return nil
}
