package client

// Integrations: the claude.ai connectors hop knows, each with a custom
// resource hop drafted itself: its actions, the prompt of each run and the
// exact arguments of its call. When Claude Code on this Mac has the
// connector, the app offers it, with all of that to read, and the owner's
// one click is their approval. From there it is a custom resource as any
// other: the same dry run, store, proposal and checks of each run.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// lookEvery is how long what Claude Code had connected is taken as so: a
// connector the owner just connected shows soon after.
var lookEvery = 10 * time.Second

// accountRule is an address that can stand in a draft's arguments as it is.
var accountRule = regexp.MustCompile(`^[^\s"\\{}<>@]{1,120}@[^\s"\\{}<>@]{1,120}$`)

// integration is one connector hop knows.
type integration struct {
	id        string
	ofAccount bool // its arguments name the owner's Google account
	draft     Draft
}

// connector is its shown name in Claude Code.
func (in integration) connector() string { return "claude.ai " + in.draft.Name }

// slotsAsked is how many free times a day is asked for at most.
const slotsAsked = 20

// integrationsOf is every integration, for the owner's Google account. The
// drafts are made anew at each call, so nobody changes another's.
//
// None changes anything, and none takes free text (02, "Parameters are typed
// and limited"). Drive is asked only for files the owner owns, without a line
// of what is in them. The prompts tell the owner, and the run, what comes
// back; what does is written by hop's code (answers.go).
func integrationsOf(account string) []integration {
	owner, _ := json.Marshal(account)
	const calendar, drive = "mcp__claude_ai_Google_Calendar__", "mcp__claude_ai_Google_Drive__"
	year, none := 365.0, 0.0
	files := []wire.Field{{Name: "files", About: "a list of file names, each with its kind and the day it last changed (UTC)"}}
	const fileLines = "one a line: its name, its kind and the day it last changed. Never give back links, ids, people, or anything else about a file."
	return []integration{
		{id: "google-calendar", ofAccount: true, draft: Draft{Name: "Google Calendar", Server: DraftServer{Kind: "connector"}, Actions: []DraftAction{
			{
				Name: "find a free slot",
				Prompt: "Give back the free times of the day asked that are at least as long as the length asked, one a line: the start and the end, and at the end the time zone. " +
					"Never give back anything else.",
				Tool:   calendar + "suggest_time",
				Params: []DraftParam{{Name: "day", Type: "date"}, {Name: "length", Type: "one_of", Choices: []string{"15", "30", "60"}}},
				Arguments: json.RawMessage(`{"attendeeEmails": [` + string(owner) + `], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", ` +
					`"durationMinutes": "{length:number}", "preferences": {"pageSize": ` + strconv.Itoa(slotsAsked) + `}}`),
				Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}},
				answer: "google free times",
			},
			{
				Name: "read event titles",
				Prompt: "Give back the events of the day asked, one a line: the start and the end, or all day, and the title. " +
					"For an event marked private, write Private in place of its title. Never give back descriptions, places, links or people.",
				Tool:   calendar + "list_events",
				Params: []DraftParam{{Name: "day", Type: "date"}},
				// 20 events with long descriptions still fit what a run can read
				Arguments: json.RawMessage(`{"startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "orderBy": "startTime", "pageSize": 20}`),
				Fields:    []wire.Field{{Name: "events", About: "a list of times and titles"}},
				answer:    "google events",
			},
		}}},
		{id: "google-drive", draft: Draft{Name: "Google Drive", Server: DraftServer{Kind: "connector"}, Actions: []DraftAction{
			{
				Name:   "list recent files",
				Prompt: "Give back the owner's 20 newest files, " + fileLines,
				Tool:   drive + "search_files",
				Params: []DraftParam{},
				Arguments: json.RawMessage(`{"query": "owner = 'me' and mimeType != 'application/vnd.google-apps.folder'", ` +
					`"orderBy": "modifiedTime desc", "pageSize": 20, "excludeContentSnippets": true}`),
				Fields: files,
				answer: "google recent files",
			},
			{
				Name:   "find files of one kind",
				Prompt: "Give back the owner's files of the kind asked that changed since the day asked, the newest 20, " + fileLines,
				Tool:   drive + "search_files",
				Params: []DraftParam{{Name: "kind", Type: "one_of", Choices: []string{"document", "spreadsheet", "presentation", "form"}},
					{Name: "changed_since", Type: "date", DaysBack: &year, DaysAhead: &none}},
				Arguments: json.RawMessage(`{"query": "owner = 'me' and mimeType = 'application/vnd.google-apps.{kind}' and modifiedTime >= '{changed_since}T00:00:00Z'", ` +
					`"orderBy": "modifiedTime desc", "pageSize": 20, "excludeContentSnippets": true}`),
				Fields: files,
				answer: "google files",
			},
		}}},
	}
}

// localIntegration is one integration as the app shows it.
type localIntegration struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// not_connected: Claude Code has no such connector connected. offer: it
	// has, and one click sets it up. adding: that runs now. failed: it did not
	// work; one click tries again. waiting: drafted, and it waits for the
	// owner on Home. added: it is one of this Mac's resources.
	State   string  `json:"state"`
	Problem string  `json:"problem,omitempty"` // why the last click did not work
	Account *string `json:"account,omitempty"` // the Google account its calls name; "" when hop does not know it
	// What the click approves: prompts and calls, as a proposal shows them.
	// Only while there is one to approve; then the resource shows its own.
	Actions []wire.ProposalAction `json:"actions,omitempty"`
}

// adding is a click on an integration: the account it named, and whether it
// still runs, or why it did not work.
type adding struct {
	account string
	runs    bool
	problem string
}

// connectorLook is what Claude Code had connected when hop last looked.
type connectorLook struct {
	at        time.Time
	connected []string // shown names
	account   string   // its own sign in's address, most often the one Google Calendar has too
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
	ctx, cancel := context.WithTimeout(ctx, dryLimit)
	defer cancel()
	if work != nil { // a quit ends the look too
		defer context.AfterFunc(work, cancel)()
	}
	states, err := sc.Servers(ctx, b.Dir, b.Tmp)
	if err != nil {
		return connectorLook{}, err
	}
	l = connectorLook{at: time.Now()}
	for _, s := range states {
		if s.Status == "connected" {
			l.connected = append(l.connected, s.Name)
		}
	}
	if l.account, err = sc.Account(ctx, b.Tmp); err != nil || !accountRule.MatchString(l.account) {
		l.account = "" // the owner types it
	}
	if errors.Is(ctx.Err(), context.Canceled) { // the page went away: a look cut short is not kept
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
		return nil, s, refusedError("Claude Code is not connected on this device.")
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

// standing is how each integration stands on this device: its state from the
// store and the last click, "" when only a look at Claude Code can say. look
// says whether that is needed, runs whether one is being added.
func standing(clicks map[string]adding, st customStore) (list []localIntegration, look, runs bool) {
	for _, in := range integrationsOf("") {
		l := localIntegration{ID: in.id, Name: in.draft.Name}
		click := clicks[in.id]
		if e := in.entry(st); e != nil {
			if l.State = "waiting"; e.Live != nil {
				l.State = "added"
				if account := accountOf(*e.Live); account != "" {
					l.Account = &account
				}
			}
			if e.settled(click.account) { // since the click: on Home, or by Claude Code
				click.problem = ""
			}
		}
		if l.Problem = click.problem; l.Problem != "" && l.State != "added" {
			l.State = "failed"
		}
		if click.runs {
			l.State, runs = "adding", true
		}
		look = look || l.State == "" || l.State == "failed"
		list = append(list, l)
	}
	return list, look, runs
}

// integrations is GET /local/v1/integrations.
func (d *Door) integrations(ctx context.Context) ([]localIntegration, int, error) {
	read := func() (map[string]adding, customStore, error) {
		cfg, _ := d.server()
		clicks := map[string]adding{}
		d.mu.Lock()
		for _, in := range integrationsOf("") {
			clicks[in.id] = d.adds[cfg.DeviceID+" "+in.id]
		}
		d.mu.Unlock()
		// the clicks first: one that ends now is in the store by then
		st, err := (&Customs{Home: d.Settings.Home, DeviceID: cfg.DeviceID}).read()
		if err != nil {
			slog.Warn("the store of custom resources cannot be read", "err", err)
			err = errors.New("This Mac's custom resources cannot be read.")
		}
		return clicks, st, err
	}
	clicks, st, err := read()
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	list, look, runs := standing(clicks, st)
	var seen connectorLook
	if look {
		if seen, err = d.connectors(ctx, runs); err != nil {
			var no refusedError
			if errors.As(err, &no) {
				return nil, http.StatusConflict, err
			}
			slog.Warn("Claude Code's connectors could not be listed", "err", err)
			return nil, http.StatusBadGateway, errors.New("Claude Code could not list its connectors.")
		}
		if clicks, st, err = read(); err != nil { // the look takes seconds: the owner may have clicked since
			return nil, http.StatusInternalServerError, err
		}
		list, _, _ = standing(clicks, st)
	}
	for i := range list {
		l := &list[i]
		if l.State != "" && l.State != "failed" {
			continue
		}
		account := seen.account
		if l.State == "failed" {
			account = clicks[l.ID].account // as the owner typed it
		}
		in := integrationsOf(account)[i]
		if l.State == "" {
			l.State = "not_connected"
			if slices.Contains(seen.connected, in.connector()) {
				l.State = "offer"
			}
		}
		if in.ofAccount && l.State != "not_connected" {
			l.Account = &account
		}
		fillDefaults(&in.draft)
		l.Actions = proposalActions(in.draft)
	}
	return list, http.StatusOK, nil
}

// entry is this device's custom resource that uses the integration's
// connector, one Claude Code set up too: a live one, else one that waits.
func (in integration) entry(st customStore) *customEntry {
	uses := func(s wire.ProposalServer) bool { return s.Kind == "connector" && s.Name == in.connector() }
	var waiting *customEntry
	for i := range st.Resources {
		e := &st.Resources[i]
		if e.Live != nil && uses(e.Live.Server) {
			return e
		}
		if e.Waiting != nil && uses(e.Waiting.Def.Server) {
			waiting = e
		}
	}
	return waiting
}

// mark gives an action with hop's own tool and prompt hop's answer again: a
// hop mcp from before answers, still running in a Claude Code session, writes
// the store without them, and the model's words would be sent.
func (l Live) mark() {
	for i := range l.Actions {
		da, la, ok := l.action(l.Actions[i].Name)
		if !ok || la.Answer != "" {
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

// settled says whether a click for the account has nothing left to do: it is
// set up for it, or Claude Code set it up, or drafted it and that waits.
func (e *customEntry) settled(account string) bool {
	if e.Live != nil {
		return !e.Live.own() || accountOf(*e.Live) == account
	}
	return !e.Waiting.Def.own()
}

// own says whether a definition is one hop drafted itself.
func (l Live) own() bool {
	return slices.ContainsFunc(l.Actions, func(a LiveAction) bool { return a.Answer != "" })
}

// accountOf is the Google account a definition of hop's own names, or "".
func accountOf(l Live) string {
	for _, a := range l.Draft.Actions {
		var args struct {
			Attendees []string `json:"attendeeEmails"`
		}
		if json.Unmarshal(a.Arguments, &args) == nil && len(args.Attendees) == 1 && l.own() {
			return args.Attendees[0]
		}
	}
	return ""
}

// addIntegration is POST /local/v1/integrations/add: the owner's one click,
// for the account the app showed them. It starts the set up and answers at
// once: that takes about half a minute, and goes on when the page is closed.
// The app reads how it goes from GET /local/v1/integrations.
func (d *Door) addIntegration(id, account string) (int, error) {
	all := integrationsOf(account)
	i := slices.IndexFunc(all, func(in integration) bool { return in.id == id })
	if i < 0 {
		return http.StatusBadRequest, errors.New("unknown integration")
	}
	in := all[i]
	if !in.ofAccount {
		account = ""
	}
	if in.ofAccount && !accountRule.MatchString(account) {
		return http.StatusBadRequest, errors.New("Type the address of the Google account this calendar is in.")
	}
	sc, s, err := d.scoped()
	if err != nil {
		return http.StatusConflict, err
	}
	cfg, api := d.server()
	key := cfg.DeviceID + " " + id
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.work == nil || d.work.Err() != nil {
		return http.StatusConflict, errors.New("hop is starting again on this Mac. Try again in a moment.")
	}
	if d.adds[key].runs { // a second click
		return http.StatusOK, nil
	}
	if d.adds == nil {
		d.adds = map[string]adding{}
	}
	d.adds[key] = adding{account: account, runs: true}
	go func(ctx context.Context) {
		err := d.setUp(ctx, s, sc, cfg.DeviceID, api, in, account)
		d.mu.Lock()
		defer d.mu.Unlock()
		if delete(d.adds, key); err != nil && ctx.Err() == nil {
			d.adds[key] = adding{account: account, problem: err.Error()}
		}
	}(d.work)
	return http.StatusOK, nil
}

// setUp drafts, tries and sends an integration as hop mcp would, then gives
// the owner's yes to that one proposal. When the server does not take the
// yes, the proposal waits on Home as any other. One that hop set up before is
// changed when the account is another; one Claude Code set up is left as it
// is. Its error is for the owner.
func (d *Door) setUp(ctx context.Context, s Settings, sc agent.Scoped, deviceID string, api *API, in integration, account string) error {
	name := in.draft.Name
	c := &Customs{Home: s.Home, DeviceID: deviceID, API: api}
	c.Answers(ctx) // what was answered since, so nothing that is gone is replaced
	st, err := c.read()
	if err != nil {
		return errors.New("This Mac's custom resources cannot be read.")
	}
	switch e := in.entry(st); {
	case e != nil && e.settled(account):
		return nil
	case e != nil && e.Waiting != nil && !e.Waiting.Def.own():
		return errors.New("Claude Code is requesting to change " + e.Name + ". Answer that on Home first.")
	case e != nil:
		in.draft.Replaces = e.Name
	case slices.ContainsFunc(st.Resources, func(e customEntry) bool { return slices.Contains(e.names(), name) }):
		return errors.New("This Mac already has another custom resource named " + name + ".")
	}
	t, err := takeDraft(ctx, s, sc, in.draft)
	if err != nil {
		// The reason is written for an agent, and what follows its first
		// sentence can hold the call's arguments: never in the log.
		why, _, _ := strings.Cut(err.Error(), ". ")
		slog.Warn("an integration could not be set up", "name", name, "why", why)
		return errors.New("hop could not set up " + name + ". Check that it is connected in Claude Code, then try again.")
	}
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := api.Call(call, "POST", "/api/v1/proposals/decide", map[string]string{"proposal_id": t.id, "answer": "approve"}, nil); err != nil {
		slog.Warn("an integration could not be approved at once", "name", name, "err", err)
		if !t.confirmed { // it may not have the proposal either
			return errors.New("The hop server did not answer. Try again in a moment.")
		}
		return nil
	}
	c.Answers(ctx) // live, even while the hop folder is missing
	d.lookNow(ctx) // and registered when the app hears that it is added
	return nil
}
