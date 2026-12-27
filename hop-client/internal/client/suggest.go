package client

// What the owner's own Claude Code writes for them in Add resources: the
// actions of an app hop knows nothing about ("Suggest actions"), and the text
// they hand to it themselves ("Custom").

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// maxSuggested is how many actions a suggestion has at most.
const maxSuggested = 4

const (
	noAnswer    = "Claude Code did not answer. Try again."
	nothingFits = "Your Claude Code found nothing that fits. Say what you want under Custom."
)

// suggestion is what "Suggest actions" made of an app: it runs, or it ended
// with actions, or with why there are none. It is only in memory.
type suggestion struct {
	app     integration
	problem string
	run     context.Context // the run's own, while it runs
	stop    context.CancelFunc
}

// suggest is POST /local/v1/integrations/suggest. It answers at once; the app
// reads how it goes from GET /local/v1/integrations.
func (d *Door) suggest(ctx context.Context, id string) (int, error) {
	in, status, err := d.app(ctx, id)
	if err != nil {
		return status, err
	}
	if in.by == "hop" {
		return http.StatusBadRequest, errors.New("unknown integration")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	key := d.Config.DeviceID + " " + in.connector
	if d.work == nil || d.work.Err() != nil {
		return http.StatusConflict, errStarting
	}
	if d.suggests[key].run != nil || d.adds[key].runs { // a second click
		return http.StatusOK, nil
	}
	if d.suggests == nil {
		d.suggests = map[string]suggestion{}
	}
	ctx, cancel := context.WithCancel(d.work)
	d.suggests[key] = suggestion{run: ctx, stop: cancel}
	delete(d.adds, key) // what did not work was of the actions these replace
	go func() {
		defer cancel()
		app, problem := d.draftApp(ctx, in)
		d.mu.Lock()
		defer d.mu.Unlock()
		switch {
		case d.suggests[key].run != ctx: // stopped, and perhaps asked again since
		case ctx.Err() != nil:
			delete(d.suggests, key)
		default:
			d.suggests[key] = suggestion{app: app, problem: problem}
		}
	}()
	return http.StatusOK, nil
}

// stopSuggest is POST /local/v1/integrations/suggest/stop.
func (d *Door) stopSuggest(ctx context.Context, id string) (int, error) {
	in, status, err := d.app(ctx, id)
	if err != nil {
		return status, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	key := d.Config.DeviceID + " " + in.connector
	if s := d.suggests[key]; s.run != nil {
		s.stop()
		delete(d.suggests, key)
	}
	return http.StatusOK, nil
}

// draftApp has Claude Code draft actions for an app, in a run that has only
// that app's connector and whose every call is refused. It gives the app with
// the actions hop can take, or why there are none.
func (d *Door) draftApp(ctx context.Context, in integration) (integration, string) {
	fail := func(err error) (integration, string) {
		if ctx.Err() == nil {
			slog.Warn("Claude Code could not suggest actions", "app", in.draft.Name, "err", err)
		}
		return integration{}, noAnswer
	}
	sc, _, err := d.scoped()
	if err != nil {
		return fail(err)
	}
	seen, err := d.connectors(ctx, false) // every other one is denied by name
	if err != nil {
		return fail(err)
	}
	var deny []string
	for _, s := range seen.servers {
		if s.Name != in.connector {
			deny = append(deny, s.Name)
		}
	}
	b, err := box.New("")
	if err != nil {
		return fail(err)
	}
	defer b.Remove()
	alone := func(rec agent.Record) bool {
		return rec.Started && slices.Equal(rec.Servers, []agent.ServerState{{Name: in.connector, Status: "connected"}}) &&
			otherTool(rec.Tools, bound{part: shownPart(in.connector)}) == ""
	}
	runCtx, cancel := context.WithTimeout(ctx, dryLimit)
	defer cancel()
	rec, err := sc.Draft(runCtx, agent.CustomJob{Dir: b.Dir, Tmp: b.Tmp, Deny: deny, Init: alone,
		Server: runServer(wire.ProposalServer{Kind: "connector", Name: in.connector})})
	for _, c := range rec.Calls {
		if strings.HasPrefix(c.Tool, "mcp__") && !(c.Answered && c.IsError && c.Decision == "reject" && c.Source == "hook") {
			return fail(errors.New("the call of " + c.Tool + " was not refused; hop takes nothing from this run"))
		}
	}
	switch {
	case err != nil:
		return fail(err)
	case !alone(rec):
		return fail(errors.New("the run did not have exactly this app"))
	case rec.Done == nil || rec.Done.Subtype != "success" || rec.Done.IsError:
		return fail(errors.New("the run did not end with an answer"))
	}
	in = in.suggested(rec)
	if len(in.draft.Actions) == 0 {
		return integration{}, nothingFits
	}
	return in, ""
}

// suggested is the app with the actions of a drafting run that hop can take:
// each is cleaned, then checked as one an agent proposes. The owner gives one
// value for the card; with no words for it, an action that needs it goes.
func (in integration) suggested(rec agent.Record) integration {
	line := func(s string, n int) string { return cutRunes(strings.Join(strings.Fields(s), " "), n) }
	var answer struct {
		Value   string `json:"owner_value"`
		Actions []json.RawMessage
	}
	json.Unmarshal(rec.Done.Structured, &answer)
	label, _, _ := strings.Cut(answer.Value, ". ")
	label = strings.TrimSuffix(line(label, 80), ".")
	in.field = ownerField{Hint: "Paste it here", Missing: "Paste it first."}
	in.draft.Actions = nil
	for _, raw := range answer.Actions {
		var given struct {
			DraftAction
			Arguments string `json:"arguments"`
		}
		if len(in.draft.Actions) == maxSuggested || json.Unmarshal(raw, &given) != nil {
			continue
		}
		a := given.DraftAction
		a.Name = strings.ReplaceAll(a.Name, "_", " ")
		if !strings.Contains(a.Name, " ") { // read-shared-page, but not "send a follow-up"
			a.Name = strings.ReplaceAll(a.Name, "-", " ")
		}
		a.Name = line(strings.ToLower(a.Name), 64)
		a.Does, a.Effect = line(a.Does, 160), line(a.Effect, 100)
		a.Tool = connectorTool(in.connector, a.Tool)
		a.Changes = a.Changes || changesByName(a.Tool) // the model's word alone would have it picked at first
		if !a.Changes {
			a.Effect = ""
		}
		a.Arguments = json.RawMessage(given.Arguments)
		a.Params = usedParams(a)
		for i := range a.Fields {
			a.Fields[i].About = line(a.Fields[i].About, 100)
		}
		if asks(a) && label == "" {
			continue
		}
		filled, alone := a, in.draft
		filled.Arguments = putOwner(a.Arguments, "{}") // braces: in the name of an argument they are refused
		alone.Actions = []DraftAction{filled}
		if checkDraft(&alone) != "" || !slices.Contains(rec.Tools, a.Tool) ||
			slices.ContainsFunc(in.draft.Actions, func(b DraftAction) bool { return b.Name == a.Name }) {
			slog.Info("a suggested action is left out", "app", in.draft.Name, "action", a.Name)
			continue
		}
		if asks(a) {
			in.field.Label = label
		}
		in.draft.Actions = append(in.draft.Actions, a)
	}
	fillDefaults(&in.draft)
	return in
}

// usedParams are the params an action's arguments use, with choices only
// where they belong.
func usedParams(a DraftAction) []DraftParam {
	used := map[string]bool{}
	if v, err := decodeTemplate(a.Arguments); err == nil {
		walk(v, func(string) {}, func(s string) {
			ps, _ := pieces(s)
			for _, p := range ps {
				if p.hole != nil {
					used[p.hole.name] = true
				}
			}
		})
	}
	params := []DraftParam{}
	for _, p := range a.Params {
		if p.Type != "one_of" {
			p.Choices = nil
		}
		if used[p.Name] {
			params = append(params, p)
		}
	}
	return params
}

const (
	maxWords   = 1000 // the owner's own words
	maxCleared = 240  // what Claude Code makes of them
	maxOpened  = 500  // what Claude Code opens with
)

// clearLimit is how long the owner's words may take to be written out.
var clearLimit = 25 * time.Second

// clearWords is POST /local/v1/claude/clear: the owner's words, written out
// clearly by their Claude Code, or as they are when that does not work.
func (d *Door) clearWords(ctx context.Context, words, about string) (string, int, error) {
	words = strings.TrimSpace(words)
	if words == "" {
		return "", http.StatusBadRequest, errors.New("Say what you want first.")
	}
	if utf8.RuneCountInString(words) > maxWords {
		return "", http.StatusBadRequest, errors.New("Say it in at most 1000 characters.")
	}
	about = cutRunes(strings.Join(strings.Fields(about), " "), 500)
	ctx, cancel := context.WithTimeout(ctx, clearLimit)
	defer cancel()
	text, err := d.cleared(ctx, words, about)
	if n := utf8.RuneCountInString(text); err == nil && (n == 0 || n > maxCleared) {
		err = errors.New("an empty text, or one that is too long")
	}
	if err != nil {
		slog.Warn("the owner's words are used as they are", "err", err)
		return words, http.StatusOK, nil
	}
	return text, http.StatusOK, nil
}

func (d *Door) cleared(ctx context.Context, words, about string) (string, error) {
	d.mu.Lock()
	s := d.Settings
	d.mu.Unlock()
	a, err := agentOf(s)
	if err != nil {
		return "", err
	}
	b, err := box.New("")
	if err != nil {
		return "", err
	}
	defer b.Remove()
	text, err := a.Run(ctx, agent.Job{Dir: b.Dir, Tmp: b.Tmp, Action: "clear", Text: words, About: about})
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " "), err
}

// openClaude is POST /local/v1/claude/open: Claude Code opens in a terminal
// with the text typed in, in a folder of its own. The link is made here, never
// taken from the page.
func (d *Door) openClaude(text string) (int, error) {
	if utf8.RuneCountInString(text) > maxOpened {
		return http.StatusBadRequest, errors.New("Too long to open with it. Copy it.")
	}
	home, err := filepath.Abs(d.Settings.Home)
	dir := filepath.Join(home, "claude")
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err == nil {
		// as encodeURIComponent: a + is read as a plus, not as a space
		part := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
		err = d.Open("claude-cli://open?q=" + part(text) + "&cwd=" + part(dir))
	}
	if err != nil {
		slog.Warn("Claude Code could not be opened", "err", err)
		return http.StatusConflict, errors.New("Claude Code did not open. Copy the text and paste it there.")
	}
	return http.StatusOK, nil
}
