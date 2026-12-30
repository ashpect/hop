package rules

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
)

// The graph of 12-rule-flow.md: six nodes, one routing table, two budgets
// and two pauses. A saved state is tied to the graph's name, the wait nodes'
// names and the state types' registered names: changing one breaks every
// open conversation, so change the system prompt with it (prompt_hash) and
// they are closed instead.

const (
	budgetBadPreset = 2  // loop 1, combiner back to the LLM: the third bad preset in a row gives up
	budgetEdit      = 4  // loop 2, Edit back to the LLM: the fifth Edit gives up
	callsPerMessage = 8  // model calls for one owner message or click
	maxRunSteps     = 40 // Eino's own last guard, per turn, well above the budgets
	giveUpText      = "I could not understand the policy, sorry"
	hopNote         = "Hop note (from Hop's code, not from the owner): "
)

var (
	errRefusal = errors.New("rules: claude declined")
	errCutOff  = errors.New("rules: reply cut off at max_tokens")
	errBudget  = errors.New("rules: model-call budget for one owner message used up")
)

// FlowState is what Eino saves at every pause (12-rule-flow.md, "State kept
// for one conversation"). Adding a field is safe; never remove one or change
// its type under the same registered name.
type FlowState struct {
	History        []string // Claude's history: one SDK-JSON document per message, append-only
	OwnerWords     []string // every message the owner typed, for the name check, as answered reads it
	Asked          string   // Hop's question, until the owner's next message
	Card           *Card    // the card showing, or shown last
	BadPresetLoops int      // loop 1
	EditLoops      int      // loop 2
	Typed          int64    // Unix seconds: when the owner's latest message reached the server
	Replaces       int64    // the saved rule an Edit on it started this conversation from (04 open point 5), or 0
}

// Step is what travels from one node to the next.
type Step struct {
	Outcome string
	Text    string          // the owner's words, when there are any
	Note    string          // what Hop itself tells Claude: a failed check, an Edit
	Presets []preset.Preset // handed over by submit_preset, for the combiner
}

// OwnerInput is what one owner action carries into a pause.
type OwnerInput struct {
	Kind     string // message | accept | edit
	Text     string
	CardID   string
	Replaces int64 // a message from Edit on a saved rule: that rule's id
}

func init() {
	schema.RegisterName[FlowState]("hop_rule_flow_state")
	schema.RegisterName[Step]("hop_rule_step")
	schema.RegisterName[OwnerInput]("hop_rule_owner_input")
}

// routes is the routing table: the next node is a lookup on (node, outcome).
var routes = map[[2]string]string{
	{"llm", "ask"}:               "wait_reply",
	{"llm", "ready"}:             "combiner",
	{"llm", "give_up"}:           "give_up", // the call cap hit inside loop 1
	{"wait_reply", "message"}:    "llm",
	{"combiner", "bad_preset"}:   "llm", // loop 1
	{"combiner", "card"}:         "wait_decision",
	{"combiner", "give_up"}:      "give_up",
	{"wait_decision", "accept"}:  "save",
	{"wait_decision", "edit"}:    "llm", // loop 2
	{"wait_decision", "give_up"}: "give_up",
}

func branchFor(node string) *compose.GraphBranch {
	ends := map[string]bool{}
	for key, to := range routes {
		if key[0] == node {
			ends[to] = true
		}
	}
	return compose.NewGraphBranch(func(_ context.Context, in Step) (string, error) {
		to, ok := routes[[2]string{node, in.Outcome}]
		if !ok {
			return "", fmt.Errorf("rules: node %q ended with outcome %q, which no edge leaves", node, in.Outcome)
		}
		return to, nil
	}, ends)
}

// graph builds the flow for one turn: the nodes are closures over it.
func (t *turn) graph(ctx context.Context) (compose.Runnable[Step, Step], error) {
	g := compose.NewGraph[Step, Step](compose.WithGenLocalState(func(context.Context) *FlowState { return &FlowState{} }))
	for name, fn := range map[string]func(context.Context, Step) (Step, error){
		"llm": t.llmNode, "wait_reply": t.waitNode("wait_reply"), "combiner": t.combinerNode,
		"wait_decision": t.waitNode("wait_decision"), "save": t.saveNode, "give_up": t.giveUpNode,
	} {
		if err := g.AddLambdaNode(name, compose.InvokableLambda(fn), compose.WithNodeName(name)); err != nil {
			return nil, err
		}
	}
	if err := g.AddEdge(compose.START, "llm"); err != nil {
		return nil, err
	}
	for _, node := range []string{"llm", "wait_reply", "combiner", "wait_decision"} {
		if err := g.AddBranch(node, branchFor(node)); err != nil {
			return nil, err
		}
	}
	for _, node := range []string{"save", "give_up"} {
		if err := g.AddEdge(node, compose.END); err != nil {
			return nil, err
		}
	}
	return g.Compile(ctx,
		compose.WithCheckPointStore(&t.store),
		compose.WithNodeTriggerMode(compose.AnyPredecessor), // the graph has cycles
		compose.WithMaxRunSteps(maxRunSteps),
		compose.WithGraphName("rule_flow"),
	)
}

func (t *turn) llmNode(ctx context.Context, in Step) (out Step, err error) {
	err = compose.ProcessState[*FlowState](ctx, func(_ context.Context, s *FlowState) error {
		out, err = t.llm(ctx, s, in)
		return err
	})
	return out, err
}

// llm runs Claude for one entry: an owner message, an Edit, or a preset the
// combiner sent back. It ends with "ask" when Claude writes to the owner,
// "ready" when submit_preset hands presets over, and "give_up" when the
// turn's model calls run out while the combiner sends presets back.
func (t *turn) llm(ctx context.Context, s *FlowState, in Step) (Step, error) {
	if in.Outcome != "bad_preset" {
		s.BadPresetLoops = 0 // loop 1 counts again from zero each time the owner speaks or clicks
	}
	var blocks []UserBlock
	if in.Text != "" {
		in.Text, s.Asked = answered(s.Asked, in.Text), ""
		s.OwnerWords = append(s.OwnerWords, in.Text)
		s.Typed = t.typed.Unix()
		// The owner's current time, the server's clock in the owner's UTC
		// offset, goes in the owner's message, never in the system prompt.
		blocks = append(blocks, UserBlock{Text: "Owner's current time: " + t.typed.In(t.loc).Format(time.RFC3339) + "\n\n" + in.Text})
		// Edit on a saved rule (04 open point 5): an add card replaces it.
		if r := ruleOf(t.ownerRules, t.replaces, t.c.now()); r != nil {
			s.Replaces = r.ID
			blocks = append(blocks, UserBlock{Text: hopNote + fmt.Sprintf("The owner clicked Edit on their saved rule %s: %q. "+
				"Their message says what the rule should be now; the words \"Change this rule:\" come from the app and name no action. "+
				"Hand over the whole new rule to add, and ask what is missing as always. When the owner accepts its card, "+
				"code revokes the saved rule in the same step, so never hand that rule over to remove.", ruleName(r), sentenceOf(r).Text)})
		}
	}
	if in.Note != "" { // Hop's own words: their own block, apart from the owner's
		blocks = append(blocks, UserBlock{Text: hopNote + in.Note})
	}
	if blocks != nil {
		if err := t.add(s, blocks); err != nil {
			return Step{}, err
		}
	}
	for {
		if t.calls >= callsPerMessage {
			if in.Outcome == "bad_preset" { // loop 1 ran out with the turn's calls: give up, as with its own budget (01 line 75)
				return Step{Outcome: "give_up"}, nil
			}
			return Step{}, errBudget
		}
		t.calls++
		callCtx, cancel := context.WithTimeout(ctx, t.c.callLimit) // the SDK does not retry a timeout
		req := ModelRequest{System: systemPrompt, Tools: toolDefs, History: s.History}
		hookCtx := callbacks.OnStart(callbacks.ReuseHandlers(ctx, modelRun), req) // a span per call (tracing.go)
		reply, err := t.c.model.Call(callCtx, req)
		cancel()
		if err != nil {
			callbacks.OnError(hookCtx, err)
			return Step{}, err
		}
		callbacks.OnEnd(hookCtx, reply)
		switch reply.StopReason {
		case "refusal":
			return Step{}, errRefusal
		case "max_tokens":
			return Step{}, errCutOff
		}
		s.History = append(s.History, reply.Message) // unchanged, thinking blocks included
		if len(reply.ToolCalls) == 0 {
			if strings.TrimSpace(reply.Text) == "" {
				return Step{}, errors.New("rules: claude sent an empty reply")
			}
			t.say("text", reply.Text)
			s.Asked = reply.Text
			return Step{Outcome: "ask"}, nil
		}
		// Text that comes with a tool call is not for the owner: the card is.
		var results []UserBlock
		var handed []preset.Preset
		for _, call := range reply.ToolCalls {
			hookCtx := callbacks.OnStart(callbacks.ReuseHandlers(ctx, &callbacks.RunInfo{Name: call.Name, Component: components.ComponentOfTool}), call.Input)
			result, isErr, presets := t.runTool(call, s)
			callbacks.OnEnd(hookCtx, result) // an error result is Claude's to read, not a failed step
			results = append(results, UserBlock{ToolUseID: call.ID, Text: result, IsError: isErr})
			handed = append(handed, presets...)
		}
		// Every tool use gets its result at once, also when the node ends
		// here, or a later Edit could not continue this history.
		if err := t.add(s, results); err != nil {
			return Step{}, err
		}
		if handed != nil {
			return Step{Outcome: "ready", Presets: handed}, nil
		}
	}
}

// add appends one user message to Claude's history. The history only grows.
func (t *turn) add(s *FlowState, blocks []UserBlock) error {
	m, err := t.c.model.UserMessage(blocks)
	if err != nil {
		return err
	}
	s.History = append(s.History, m)
	return nil
}

// combinerNode checks the handed presets again with Check and writes the
// card in fixed wording (01-policy-addition.md, "The flow" step 2). The model
// never writes the card.
func (t *turn) combinerNode(ctx context.Context, in Step) (out Step, err error) {
	err = compose.ProcessState[*FlowState](ctx, func(_ context.Context, s *FlowState) error {
		card, fails := Combine(in.Presets, t.env(s, false))
		if fails != nil {
			if s.BadPresetLoops++; s.BadPresetLoops > budgetBadPreset {
				out = Step{Outcome: "give_up"}
				return nil
			}
			out = Step{Outcome: "bad_preset", Note: "The check rejected the preset you handed over. Fix it and hand it over again, or ask the owner. Reasons: " + mustJSON(fails)}
			return nil
		}
		card.ID = uuid.NewString()
		s.Card = card
		for _, w := range card.Warnings { // an action that is off, said before the card (01, "The checks")
			t.say("text", w)
		}
		t.say("card", mustJSON(card))
		out = Step{Outcome: "card"}
		return nil
	})
	return out, err
}

// waitNode pauses for the owner and, in a later request, resumes with what
// they sent. On resume the node gets an empty input, so it reads only the
// owner's input and the state.
func (t *turn) waitNode(name string) func(context.Context, Step) (Step, error) {
	return func(ctx context.Context, _ Step) (Step, error) {
		pause := func() (Step, error) {
			t.waiting = strings.TrimPrefix(name, "wait_")
			if name == "wait_decision" { // the card showing is the state's
				if err := compose.ProcessState[*FlowState](ctx, func(_ context.Context, s *FlowState) error {
					if s.Card != nil {
						t.cardID = s.Card.ID
					}
					return nil
				}); err != nil {
					return Step{}, err
				}
			}
			return Step{}, compose.StatefulInterrupt(ctx, name, name)
		}
		if was, _, _ := compose.GetInterruptState[string](ctx); !was {
			return pause()
		}
		isResume, hasData, in := compose.GetResumeContext[*OwnerInput](ctx)
		if !isResume || !hasData { // resumed with a pause id that is not this node's
			return pause()
		}
		if name == "wait_reply" {
			if in.Kind != "message" {
				return Step{}, fmt.Errorf("rules: wait_reply resumed with %q", in.Kind)
			}
			return Step{Outcome: "message", Text: in.Text}, nil
		}
		var out Step
		err := compose.ProcessState[*FlowState](ctx, func(_ context.Context, s *FlowState) error {
			if s.Card == nil {
				return errors.New("rules: wait_decision resumed with no card")
			}
			switch in.Kind {
			case "accept":
				if in.CardID != s.Card.ID {
					return fmt.Errorf("rules: accept for card %s, but the card showing is %s", in.CardID, s.Card.ID)
				}
				fails := t.recheck(s)
				if fails == nil {
					out = Step{Outcome: "accept"}
					return nil
				}
				// Nothing is saved, Hop says so and asks what to change, from the
				// reasons (a time that passed, or a person): one Edit (12-rule-flow.md).
				out = Step{Outcome: "edit", Note: "The owner clicked Accept, but the rule no longer passes the check, so nothing was saved. Say so and ask the owner what to change, using the reasons. Reasons: " + mustJSON(fails)}
			case "edit":
				out = Step{Outcome: "edit", Note: "The owner clicked Edit on the card. Nothing was saved. Ask what to change."}
			case "message": // typed while the card shows: Edit, with that text as what to change
				out = Step{Outcome: "edit", Text: in.Text, Note: "The owner typed this while the card was showing, so the card is withdrawn and nothing was saved. Treat it as a change to that rule."}
			default:
				return fmt.Errorf("rules: wait_decision resumed with %q", in.Kind)
			}
			if s.EditLoops++; s.EditLoops > budgetEdit {
				out = Step{Outcome: "give_up"}
			}
			return nil
		})
		return out, err
	}
}

// recheck is Check once more at Accept, with AtAccept set: a From that has
// passed is fine, an Until must still be ahead. Each preset must also still
// name the same one connection, or Accept would save someone the card does
// not show.
func (t *turn) recheck(s *FlowState) []Failure {
	var fails []Failure
	for _, p := range s.Card.Presets {
		checked, fs := Check(p, t.env(s, true))
		if fs == nil && checked.Username != p.Username {
			fs = []Failure{{Part: "person", Reason: fmt.Sprintf("%q no longer names the connection @%s", p.Name, p.Username)}}
		}
		fails = append(fails, fs...)
	}
	return fails
}

// saveNode turns exactly the card's presets, in the card's order, into rule
// rows, or, on a remove card, into the rules to revoke. It writes nothing
// itself: the turn's one transaction saves them, so a card with two rules
// saves both or neither, and a remove card revokes all or none.
func (t *turn) saveNode(ctx context.Context, _ Step) (Step, error) {
	unix := func(moment string) *int64 {
		m, _ := time.Parse(time.RFC3339, moment) // Check parsed it
		u := m.Unix()
		return &u
	}
	err := compose.ProcessState[*FlowState](ctx, func(_ context.Context, s *FlowState) error {
		if s.Card.Kind == "remove" {
			for _, p := range s.Card.Presets {
				r := ruleNamed(t.ownerRules, p.Rule, t.c.now())
				if r == nil {
					return fmt.Errorf("rules: %s is no longer an active rule", p.Rule)
				}
				t.revoke = append(t.revoke, r.ID)
			}
			t.final = "saved"
			return nil
		}
		typed := lastBytes(strings.Join(s.OwnerWords, "\n"), typedMax)
		for i, p := range s.Card.Presets {
			res := findResource(t.resources, p.Resource)
			if res == nil {
				return fmt.Errorf("rules: %s is no longer one of the owner's resources", p.Resource)
			}
			r := repository.NewRule{ResourceID: res.ID, Action: p.Action, Access: p.Access,
				TypedSentence: typed, CardSentence: s.Card.Sentences[i].Text, CardParts: partsJSON(s.Card.Sentences[i])}
			for _, c := range t.conns {
				if c.Username == p.Username && c.Status == db.ConnectionStatusAccepted {
					r.SenderID = c.UserID
				}
			}
			if r.SenderID == "" {
				return fmt.Errorf("rules: %s is no longer a connection", p.Username)
			}
			if p.From != "" { // empty: the rule starts at Accept
				r.StartsAt = unix(p.From)
			}
			if p.Until != preset.Forever { // forever: no end
				r.EndsAt = unix(p.Until)
			}
			t.rules = append(t.rules, r)
		}
		if r := ruleOf(t.ownerRules, s.Card.Replaces, t.c.now()); r != nil { // gone meanwhile: nothing left to revoke
			t.revoke = append(t.revoke, r.ID)
		}
		t.final = "saved"
		return nil
	})
	return Step{}, err
}

// typedMax is what rules.typed_sentence, a TEXT column, holds: 65,535 bytes.
// The owner may talk without limit, and strict mode refuses a longer value.
const typedMax = 65535

// lastBytes keeps the end of s that fits in n bytes, cut where a character
// starts. The end, because the card follows the owner's newest words.
func lastBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

func (t *turn) giveUpNode(context.Context, Step) (Step, error) {
	t.say("give_up", giveUpText)
	t.final = "given_up"
	return Step{}, nil
}

func (t *turn) env(s *FlowState, atAccept bool) Env {
	return Env{OwnerWords: s.OwnerWords, Connections: t.conns, Now: t.c.now(), Typed: time.Unix(s.Typed, 0), AtAccept: atAccept,
		Resources: t.resources, Rules: t.ownerRules, Grants: t.grants, Replaces: s.Replaces}
}
