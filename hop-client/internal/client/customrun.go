package client

// A custom run (contract 6.3 and 6.5): the client's own checks, one scoped
// run of Claude Code whose hook lets exactly one call through, and the
// checks of its record. Any miss: failed, and nothing of the run is sent.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// now is this Mac's clock: a date param's limits count from its date. Tests set it.
var now = func() time.Time { return time.Now().In(zone()) }

var zoneFile = "/etc/localtime" // tests move it

// zone is the time zone this Mac is in now. Go reads it once, at the start,
// and hop runs for weeks: a Mac that travels would keep the day of home.
func zone() *time.Location {
	if _, set := os.LookupEnv("TZ"); !set {
		if data, err := os.ReadFile(zoneFile); err == nil {
			if here, err := time.LoadLocationFromTZData("Local", data); err == nil {
				return here
			}
		}
	}
	return time.Local
}

// bound is the one tool of a run, and its server, as the checks need them.
type bound struct {
	label  string // the server in words: Google Calendar, the server at printer.example.com
	server string // the server's name in the run: its shown name, or custom
	part   string // the server's part of the tool's full name
	tool   string // the tool's full name in the run
	short  string // the tool's own name
}

func boundOf(s wire.ProposalServer, tool string) bound {
	part, short, _ := splitTool(tool)
	b := bound{label: labelOf(s), server: s.Name, part: part, tool: tool, short: short}
	if s.Kind == "url" {
		b.server = "custom"
	}
	return b
}

func needsConnecting(app string) string { return app + " needs to be connected at claude.ai." }

// unconnected says whether the owner is not signed in to a connector at claude.ai,
// as far as Claude Code's list knows: it can lag, and then a call says it.
func unconnected(states []agent.ServerState, connector string) bool {
	others := false // with no connector at all, the list may not have been read
	for _, s := range states {
		if s.Name == connector {
			return s.Status == "needs-auth"
		}
		others = others || strings.HasPrefix(s.Name, "claude.ai ")
	}
	return others
}

const (
	gaveError   = " gave back an error."
	gaveTooMuch = " gave back more than the run can read."
	leftOne     = " could not read every calendar it was asked about."
)

// runServer is the run's server as the agent takes it.
func runServer(s wire.ProposalServer) agent.Server {
	if s.Kind == "url" {
		return agent.Server{Kind: "url", Name: "custom", URL: s.URL}
	}
	return agent.Server{Kind: "connector", Name: s.Name}
}

// checkCustom is the client's own check of a custom run, checks 3 to 9 of
// the contract (1 and 2 are check's). It gives the live definition, the
// action and the values.
func (r *Runner) checkCustom(run wire.Run) (Live, DraftAction, LiveAction, *wire.Result) {
	refuse := func(detail string) (Live, DraftAction, LiveAction, *wire.Result) {
		res := failed("refused", detail)
		return Live{}, DraftAction{}, LiveAction{}, &res
	}
	var live Live
	ok := false
	if r.Custom != nil {
		live, ok = r.Custom(run.Resource.Key)
	}
	if !ok {
		return refuse("This custom resource is not set up on this device.")
	}
	name := run.Action.Name
	da, la, ok := live.action(name)
	if !ok {
		return refuse(fmt.Sprintf("%s has no action %q on this device.", live.Draft.Name, name))
	}
	if !run.Action.On {
		return refuse(fmt.Sprintf("The action %s is switched off.", name))
	}
	if !sameShape(run.Action.Needs, needsOf(da)) || !sameShape(run.Action.Gives, givesOf(da)) ||
		run.Resource.Proposal != "" && run.Resource.Proposal != live.ProposalID && !slices.Contains(la.Was, run.Resource.Proposal) { // an older server names none
		return refuse(fmt.Sprintf("The action %s on this device is not the one the server holds yet. It runs once this device has registered it.", name))
	}
	in := run.Inputs
	if da.Question {
		if problem := fits(name, "question", in); problem != "" {
			return refuse(problem)
		}
		return live, da, la, nil
	}
	var names []string
	for _, p := range da.Params {
		names = append(names, p.Name)
	}
	fits := in.Question == "" && in.Instruction == "" && len(in.Params) == len(names)
	for _, n := range names {
		_, has := in.Params[n]
		fits = fits && has
	}
	if !fits {
		if len(names) == 0 {
			return refuse(name + " needs nothing.")
		}
		return refuse(fmt.Sprintf("%s needs these params: %s.", name, strings.Join(names, ", ")))
	}
	if problem := valueProblems(da.Params, in.Params, now()); problem != "" {
		return refuse(problem)
	}
	return live, da, la, nil
}

// answerField is what the model of a run with a question gives back.
var answerField = []wire.Field{{Name: "answer", About: "the answer to the question, in plain text"}}

func sameShape(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// handleCustom runs a custom action that passed its checks: the template
// filled by code, the listing run for a connector, the scoped run, and the
// checks of its record. NoCall is set whatever the end: with an error too.
func (r *Runner) handleCustom(ctx context.Context, live Live, da DraftAction, la LiveAction, in wire.Inputs) (res wire.Result, err error) {
	var b *box.Box
	var rec agent.Record
	bd := boundOf(live.Server, la.Tool)
	defer func() { // Claude Code is dead by now, and its box is still there
		if b == nil {
			res.NoCall = true
			return
		}
		// Claude Code says needsConnecting by itself, in place of the call it was let make.
		res.NoCall = !agent.Called(b.Tmp) && !slices.ContainsFunc(rec.Calls, mayHaveGone) || res.Detail == needsConnecting(bd.label)
		b.Remove()
	}()
	filled, err := fill(da, in.Params)
	if err != nil {
		return failed("refused", fmt.Sprintf("The arguments of %s could not be filled.", da.Name)), nil
	}
	if r.Scoped == nil {
		return wire.Result{}, refusedError("This device has no agent that runs custom resources.")
	}
	if b, err = box.New(r.TempRoot); err != nil {
		slog.Warn("a box could not be made", "err", err)
		return wire.Result{}, errors.New("A box could not be made for the run.")
	}
	var deny []string
	if live.Server.Kind == "connector" {
		states, err := r.Scoped.Servers(ctx, b.Dir, b.Tmp)
		var no refusedError
		if errors.As(err, &no) || errors.Is(err, agent.ErrNotNative) || ctx.Err() != nil {
			return wire.Result{}, err
		}
		if err != nil {
			return failed("run_failed", "Claude Code could not list its connectors."), nil
		}
		if live.Account != "" {
			if account, _ := r.Scoped.Account(ctx, b.Tmp); live.another(account) {
				return failed("refused", otherAccount), nil
			}
		}
		connected := false
		for _, s := range states {
			if s.Name == live.Server.Name {
				connected = s.Status == "connected"
			} else {
				deny = append(deny, s.Name)
			}
		}
		if unconnected(states, live.Server.Name) {
			return failed("run_failed", needsConnecting(bd.label)), nil
		}
		if !connected {
			return failed("run_failed", "The run did not connect to "+bd.label+"."), nil
		}
	}
	asked, most := da.Fields, maxField
	if da.Question {
		asked, most = answerField, agent.MaxAnswer
	}
	stated := asked
	if la.Answer != "" { // hop writes the field below; the model's words are not used
		asked = []wire.Field{{Name: da.Fields[0].Name, About: "only the word done: hop writes the answer itself"}}
	}
	job := agent.CustomJob{Dir: b.Dir, Tmp: b.Tmp, Mode: "run", Server: runServer(live.Server), Deny: deny, Tool: la.Tool,
		OtherTools: la.OtherTools, Arguments: filled, Prompt: da.Prompt, Action: da.Name, Fields: asked, Question: in.Question, Now: now(),
		Init: func(rec agent.Record) bool { return initRun(rec, bd) == "" }}
	// Once its call was answered it is done, however the run ended: hop writes the
	// answer itself, or it changed something.
	did := la.Answer != "" || da.Changes && !da.Question
	if rec, err = r.Scoped.Custom(ctx, job); err != nil && !did {
		return wire.Result{}, err
	}
	sent, problem := checkCall(rec, bd, did)
	switch {
	case problem != "" && err != nil: // cut off before that
		return wire.Result{}, err
	case problem != "":
		return failed("run_failed", r.scrub(problem)), nil // it can hold Claude Code's own words
	}
	if la.Answer != "" {
		text, err := "", errors.New("no such answer")
		if write := answers[la.Answer]; write != nil {
			text, err = write(sent.Text)
		}
		if err != nil {
			slog.Warn("an integration's result could not be read", "action", da.Name, "tool", bd.short)
			return failed("run_failed", bd.short+" gave back something hop cannot read."), nil
		}
		return wire.Result{Outcome: "ran", Kind: "fields", Fields: map[string]string{da.Fields[0].Name: text}}, nil
	}
	fields, problem := checkAnswer(rec, bd, sent, stated, most)
	switch {
	case problem != "" && did: // the words are left out, never the news that it ran
		slog.Warn("a change was made, and its run gave no answer", "action", da.Name, "why", problem)
		fields = map[string]string{}
		for _, f := range stated {
			fields[f.Name] = ""
		}
	case problem != "":
		return failed("run_failed", r.scrub(problem)), nil
	}
	if da.Question {
		text := strings.TrimSpace(fields["answer"])
		if text == "" {
			return failed("run_failed", "The agent gave no answer."), nil
		}
		var file struct { // its id is its link, and opens a file that is open to anyone with the link
			ID string `json:"fileId"`
		}
		if json.Unmarshal(filled, &file) == nil && driveIDRule.MatchString(file.ID) && strings.Contains(text, file.ID) {
			return failed("run_failed", "The answer held the link or the id of the file, so it was not sent."), nil
		}
		return wire.Result{Outcome: "ran", Kind: "text", Text: text}, nil
	}
	blank := true
	for _, v := range fields {
		blank = blank && strings.TrimSpace(v) == ""
	}
	if blank && !did {
		return failed("run_failed", "The agent gave no answer."), nil
	}
	return wire.Result{Outcome: "ran", Kind: "fields", Fields: fields}, nil
}

// initRun is R1 to R4: the first line of a real run.
func initRun(rec agent.Record, b bound) string {
	switch {
	case !rec.Started:
		return "The run did not start."
	case len(rec.Servers) != 1 || rec.Servers[0].Name != b.server || rec.Servers[0].Status != "connected":
		return "The run did not connect to " + b.label + "."
	case !slices.Contains(rec.Tools, b.tool):
		return "The run did not have the tool " + b.short + "."
	}
	if t := otherTool(rec.Tools, b); t != "" {
		return "The run had another tool: " + t + "."
	}
	return ""
}

// otherTool is the first tool that is neither StructuredOutput nor a tool of
// the bound server.
func otherTool(tools []string, b bound) string {
	for _, t := range tools {
		if t != "StructuredOutput" && !strings.HasPrefix(t, "mcp__"+b.part+"__") {
			return t
		}
	}
	return ""
}

// notWhole is Claude Code's own text around or in place of a result it did not
// hand over whole. It starts the result, or ends it: the same words elsewhere
// are the owner's data, and anyone can write those.
var notWhole = regexp.MustCompile(`^(?:<artifact-content-authored-by-others/>\n.*\n)?(?:<persisted-output>|<truncated-output>|Error: result \(.*\) exceeds maximum allowed tokens\. )|\n\n\[OUTPUT TRUNCATED - exceeded [0-9]+ token limit\]\n\n[^\n]*$`)

// leftOut says whether Google Calendar's suggest_time left out a calendar it
// could not read. It still gives times then, as if that person were free.
func leftOut(text string) bool {
	var res struct {
		Omitted []json.RawMessage `json:"omittedAttendees"`
	}
	return json.Unmarshal([]byte(text), &res) == nil && len(res.Omitted) > 0
}

// maxField is the longest field of an answer, in characters.
const maxField = 2000

// mayHaveGone says whether a call of a run's record may have left this Mac
// although hop's hook left no trace of it, as when Claude Code did not ask the
// hook: only one that was refused, or could not be read, did not.
func mayHaveGone(c agent.Call) bool {
	return strings.HasPrefix(c.Tool, "mcp__") && (c.Decision == "accept" || !c.IsError)
}

// checkCall is R1 to R9 on a real run's whole record. It gives the one call
// that was sent, or the sentence of the first miss. A model may try the call
// again, or write one Claude Code cannot read: one that hop's check did not let
// through was never sent, so it does not fail the run. Nor does one of another
// tool that was refused, when did says that the call itself is what counts.
func checkCall(rec agent.Record, b bound, did bool) (agent.Call, string) {
	miss := func(problem string) (agent.Call, string) { return agent.Call{}, problem }
	if problem := initRun(rec, b); problem != "" {
		return miss(problem)
	}
	var sent []agent.Call
	tried, cut := false, false
	for _, c := range rec.Calls {
		switch {
		case c.Tool == "StructuredOutput":
		case c.Tool != b.tool && did && c.Answered && c.IsError && c.Decision != "accept":
		case c.Tool != b.tool:
			return miss("The run called another tool: " + c.Tool + ".")
		case c.Decision == "accept" || c.Answered && !c.IsError:
			sent = append(sent, c)
		case !c.Answered: // the run ended first, and its record does not say who let the call through
			cut = true
		default:
			tried = true
		}
	}
	switch {
	case len(sent) == 0 && cut:
		return miss("The run did not end with an answer.")
	case len(sent) == 0 && !tried && stoppedBy(rec) != "":
		return miss(claudeStopped(stoppedBy(rec)))
	case len(sent) == 0 && !tried:
		return miss("The run did not call " + b.short + ".")
	case len(sent) == 0 || sent[0].Decision != "accept" || sent[0].Source != "hook":
		return miss("The call of " + b.short + " was not let through by hop’s check.")
	}
	c := sent[0]
	switch {
	case c.IsError && strings.HasPrefix(c.Text, `MCP server "`+b.server+`" needs `) && b.server != "custom": // Claude Code's own words, not the tool's
		return miss(needsConnecting(b.label))
	case !c.Answered || c.IsError:
		return miss(b.short + gaveError)
	case utf8.RuneCountInString(c.Text) > 50000 || notWhole.MatchString(c.Text):
		return miss(b.short + gaveTooMuch)
	case leftOut(c.Text):
		return miss(b.short + leftOne)
	case len(sent) > 1:
		return miss(fmt.Sprintf("The run called %s %d times.", b.short, len(sent)))
	}
	return c, ""
}

// checkAnswer is R10 to R15, after checkCall, which gave sent; most is the
// longest field, in characters. It gives the fields to send, or the sentence of
// the first miss.
func checkAnswer(rec agent.Record, b bound, sent agent.Call, stated []wire.Field, most int) (map[string]string, string) {
	last := sent // or the last answer that was taken after it; a refused try says nothing
	for _, c := range rec.Calls {
		if c.Tool == b.tool && c.Decision == "accept" || c.Tool == "StructuredOutput" && !c.IsError {
			last = c
		}
	}
	switch {
	case rec.Done != nil && rec.Done.Problem != "": // a usage limit
		return nil, claudeStopped(rec.Done.Problem)
	case rec.Done == nil || rec.Done.Subtype != "success" || rec.Done.IsError:
		return nil, "The run did not end with an answer."
	// The order of the lines does not tell: a result can come before the rest of the message that asked for it.
	case last.Message == sent.Message:
		return nil, "The run answered before " + b.short + " did."
	}
	var answer map[string]json.RawMessage
	if json.Unmarshal(rec.Done.Structured, &answer) != nil || answer == nil {
		return nil, "The run gave back no fields."
	}
	var names []string
	for _, f := range stated {
		names = append(names, f.Name)
	}
	if len(answer) != len(stated) || slices.ContainsFunc(names, func(n string) bool { _, ok := answer[n]; return !ok }) {
		return nil, "The answer does not have exactly the fields " + strings.Join(names, ", ") + "."
	}
	fields := map[string]string{}
	for _, n := range names {
		var s *string // a null decodes to nil, never to ""
		if json.Unmarshal(answer[n], &s) != nil || s == nil {
			return nil, "The field " + n + " is not text."
		}
		fields[n] = *s
	}
	for _, n := range names {
		if utf8.RuneCountInString(fields[n]) > most {
			return nil, fmt.Sprintf("The field %s is longer than %d characters.", n, most)
		}
	}
	if data, _ := json.Marshal(fields); len(data) > 30000 {
		return nil, "The fields are longer than hop can send."
	}
	return fields, ""
}

func claudeStopped(why string) string {
	return "Claude Code stopped: " + strings.TrimSuffix(why, ".") + "."
}

// stoppedBy is why Claude Code itself ended a run (a usage limit, a sign in
// that is over), or "".
func stoppedBy(rec agent.Record) string {
	switch {
	case rec.Done == nil:
		return "it gave no last line"
	case rec.Done.IsError || rec.Done.Subtype != "success":
		return cmp.Or(rec.Done.Problem, rec.Done.Subtype)
	}
	return ""
}

// stopped says whether every call of a dry run was stopped before it was sent.
func stopped(rec agent.Record, b bound) bool {
	return !slices.ContainsFunc(rec.Calls, func(c agent.Call) bool {
		return c.Tool == b.tool && !(c.Answered && c.IsError && c.Decision == "reject" && c.Source == "hook") ||
			strings.HasPrefix(c.Tool, "mcp__") && c.Answered && !c.IsError
	})
}

// initDry is DR2, DR3 and DR10: the first line of a dry run.
func initDry(rec agent.Record, b bound, action string) string {
	switch {
	case b.server == "custom" && len(rec.Servers) == 1 && rec.Servers[0].Status == "needs-auth":
		return b.label + " needs a sign in. hop takes only a server that needs none."
	case !rec.Started || len(rec.Servers) != 1 || rec.Servers[0].Name != b.server || rec.Servers[0].Status != "connected":
		return fmt.Sprintf("the dry run of %s did not connect to %s.", action, b.label)
	case !slices.Contains(rec.Tools, b.tool):
		var own []string
		for _, t := range rec.Tools {
			if s, ok := strings.CutPrefix(t, "mcp__"+b.part+"__"); ok && len(own) < 40 {
				own = append(own, s)
			}
		}
		return fmt.Sprintf("%s has no tool %s. Its tools are: %s.", b.label, b.short, strings.Join(own, ", "))
	}
	if t := otherTool(rec.Tools, b); t != "" {
		return fmt.Sprintf("the dry run of %s had a tool that is not of %s: %s. hop cannot run it this way.", action, b.label, t)
	}
	return ""
}

// checkDry is DR2 to DR10 on a dry run's record. It gives the server's other
// tools by full name, or the reason of a refusal.
func checkDry(rec agent.Record, b bound, a DraftAction) ([]string, error) {
	if problem := initDry(rec, b, a.Name); problem != "" {
		return nil, refusedError(problem)
	}
	var calls []agent.Call
	for _, c := range rec.Calls {
		if c.Tool == b.tool {
			calls = append(calls, c)
		}
	}
	if why := stoppedBy(rec); len(rec.Calls) == 0 && why != "" {
		return nil, didNotEnd(a.Name, why)
	}
	if len(calls) == 0 {
		return nil, refusedError(fmt.Sprintf("the dry run of %s made no call of %s. Check that its prompt and arguments fit the tool.", a.Name, b.short))
	}
	for _, c := range rec.Calls {
		if c.Tool != b.tool && c.Tool != "StructuredOutput" {
			return nil, refusedError(fmt.Sprintf("the dry run of %s tried another tool: %s.", a.Name, c.Tool))
		}
	}
	if !stopped(rec, b) {
		return nil, refusedError(fmt.Sprintf("the dry run of %s was not stopped before the call. hop takes nothing from this draft.", a.Name))
	}
	for _, c := range calls {
		if !strings.Contains(c.Text, callDry) {
			return nil, notDraftError(fmt.Sprintf("the dry run of %s could not start hop's check of the call.", a.Name))
		}
	}
	others := []string{}
	for _, t := range rec.Tools {
		if t != b.tool && strings.HasPrefix(t, "mcp__"+b.part+"__") {
			others = append(others, t)
		}
	}
	return others, nil
}
