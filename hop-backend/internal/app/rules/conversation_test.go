package rules

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// MySQL-backed, like repository/storage_test.go: the rule conversation
// driven through the service and the handler, with a scripted fake in place
// of Claude and every turn saved in the test database. GATED on TEST_DSN; CI
// treats a skip as a failure and names these tests as required.

func testDB(t *testing.T) *db.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed rule conversation tests")
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

// step is one scripted model call.
type step func(ctx context.Context, req ModelRequest) (ModelReply, error)

// fake stands in for Claude: each call takes the next scripted reply, and
// every request is recorded, so a test sees what Claude would have been sent.
type fake struct {
	mu    sync.Mutex
	steps []step
	reqs  []ModelRequest
}

func (f *fake) push(steps ...step) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steps = append(f.steps, steps...)
}

func (f *fake) Call(ctx context.Context, req ModelRequest) (ModelReply, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	if len(f.steps) == 0 {
		f.mu.Unlock()
		return ModelReply{}, errors.New("fake: no reply scripted")
	}
	next := f.steps[0]
	f.steps = f.steps[1:]
	f.mu.Unlock()
	return next(ctx, req)
}

// UserMessage writes the blocks as one user message in the SDK's shape. The
// flow treats history entries as opaque strings.
func (f *fake) UserMessage(blocks []UserBlock) (string, error) {
	var content []map[string]any
	for _, b := range blocks {
		if b.ToolUseID != "" {
			content = append(content, map[string]any{"type": "tool_result", "tool_use_id": b.ToolUseID, "content": b.Text, "is_error": b.IsError})
		} else {
			content = append(content, map[string]any{"type": "text", "text": b.Text})
		}
	}
	return mustJSON(map[string]any{"role": "user", "content": content}), nil
}

func (f *fake) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func (f *fake) requests() []ModelRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reqs)
}

// lastTexts are the text blocks of the newest message Claude was sent.
func (f *fake) lastTexts() []string {
	reqs := f.requests()
	h := reqs[len(reqs)-1].History
	var m struct{ Content []struct{ Type, Text string } }
	if err := json.Unmarshal([]byte(h[len(h)-1]), &m); err != nil {
		panic(err)
	}
	var out []string
	for _, b := range m.Content {
		if b.Type == "text" {
			out = append(out, b.Text)
		}
	}
	return out
}

var toolUseIDs atomic.Int64

// reply is Claude's message as the SDK hands it back: a thinking block with
// empty text, as Haiku 5.5 sends them, then the text and the tool uses.
func reply(stop, text string, calls ...ToolCall) ModelReply {
	content := []any{map[string]any{"type": "thinking", "thinking": "", "signature": "sig"}}
	if text != "" {
		content = append(content, map[string]any{"type": "text", "text": text})
	}
	var uses []ToolCall
	for _, c := range calls {
		c.ID = fmt.Sprintf("toolu_%d", toolUseIDs.Add(1))
		uses = append(uses, c)
		content = append(content, map[string]any{"type": "tool_use", "id": c.ID, "name": c.Name, "input": json.RawMessage(c.Input)})
	}
	return ModelReply{Message: mustJSON(map[string]any{"role": "assistant", "content": content}), StopReason: stop, Text: text, ToolCalls: uses}
}

func ask(text string) step {
	return func(context.Context, ModelRequest) (ModelReply, error) { return reply("end_turn", text), nil }
}

func tools(calls ...ToolCall) step {
	return func(context.Context, ModelRequest) (ModelReply, error) { return reply("tool_use", "", calls...), nil }
}

func submit(presets ...preset.Preset) step {
	return tools(ToolCall{Name: "submit_preset", Input: mustJSON(map[string]any{"presets": presets})})
}

// stop is a reply with no text and no tool use that ends with reason.
func stop(reason string) step {
	return func(context.Context, ModelRequest) (ModelReply, error) { return reply(reason, ""), nil }
}

func fail() step {
	return func(context.Context, ModelRequest) (ModelReply, error) {
		return ModelReply{}, errors.New("fake: the API failed")
	}
}

// hang waits for the call's own deadline, as a call that never answers.
func hang() step {
	return func(ctx context.Context, _ ModelRequest) (ModelReply, error) {
		<-ctx.Done()
		return ModelReply{}, ctx.Err()
	}
}

// held answers like then once release is closed: a turn the test holds open.
func held(release chan struct{}, then step) step {
	return func(ctx context.Context, req ModelRequest) (ModelReply, error) {
		<-release
		return then(ctx, req)
	}
}

func deny(name, resource, until string) preset.Preset {
	return preset.Preset{Name: name, Resource: resource, Action: "read", Access: "deny", Until: until}
}

// ahead is a moment h hours from now, kept to the minute as the card keeps it.
func ahead(h float64) string {
	return time.Now().Add(time.Duration(h * float64(time.Hour))).UTC().Truncate(time.Minute).Format(time.RFC3339)
}

func tok(moment string) string { return "[[" + moment + "]]" }

// appOffset is the UTC offset of the owner's browser: India.
const appOffset = 5*3600 + 30*60

// world is one owner with made-up connections, a service on the test
// database and the fake. Two connections share the first name Ravi, Dana
// Reed has only asked to connect, and Kim's display name breaks the name
// rule. Mallory is a second owner. Usernames carry a fresh suffix, so tests
// that run at once never meet.
type world struct {
	t      *testing.T
	db     *db.DB
	c      *Conversations
	fake   *fake
	owner  string            // the owner's user id
	user   map[string]string // short name -> username
	id     map[string]string // short name -> user id
	suffix string
}

func newWorld(t *testing.T) *world {
	database := testDB(t)
	conn := database.Conn()
	w := &world{t: t, db: database, fake: &fake{}, user: map[string]string{}, id: map[string]string{}, suffix: uuid.NewString()[:8]}
	t.Cleanup(func() {
		for _, id := range w.id {
			conn.Exec(`DELETE m FROM rule_messages m JOIN rule_conversations c ON c.id = m.conversation_id WHERE c.owner_id = ?;`, id)
			conn.Exec(`DELETE FROM rule_conversations WHERE owner_id = ?;`, id)
			conn.Exec(`DELETE FROM rules WHERE owner_id = ?;`, id)
			conn.Exec(`DELETE FROM connections WHERE user_low = ? OR user_high = ?;`, id, id)
			conn.Exec(`DELETE FROM users WHERE id = ?;`, id)
		}
	})
	w.add("owner", "Olivia Owner")
	w.add("mallory", "Mallory")
	w.owner = w.id["owner"]
	for _, p := range []struct {
		short, name string
		accepted    bool
	}{
		{"sara", "Sara Khan", true}, {"dana", "Dana Mehta", true}, {"maya", "Maya Rao", true},
		{"ravi_p", "Ravi Patel", true}, {"ravi_s", "Ravi Shah", true}, {"kim", "Kim (kim_t)", true},
		{"dana_r", "Dana Reed", false},
	} {
		w.connect(p.short, p.name, p.accepted)
	}
	w.register()
	w.c = NewConversations(repository.NewRuleConversationRepository(database), repository.NewConnectionRepository(database),
		repository.NewResourceRepository(database), repository.NewRuleRepository(database), repository.NewGrantRepository(database), nil, w.fake)
	now := time.Now() // the server's clock, held still so a test never crosses a minute
	w.c.now = func() time.Time { return now }
	w.c.callLimit, w.c.turnLimit = 100*time.Millisecond, 5*time.Second
	t.Cleanup(func() {
		if left := len(w.fake.steps); left != 0 {
			t.Errorf("%d scripted replies were never used", left)
		}
	})
	return w
}

// register gives the owner a device that registered the test resources
// (Resources) as custom resources, each action needing nothing, and switches
// every action on.
func (w *world) register() {
	w.t.Helper()
	conn := w.db.Conn()
	sum := sha256.Sum256([]byte(w.suffix))
	d, err := repository.NewDeviceRepository(w.db).Create(w.owner, w.user["owner"], "Test Mac", hex.EncodeToString(sum[:]))
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() {
		conn.Exec(`DELETE a FROM actions a JOIN resources x ON x.id = a.resource_id WHERE x.device_id = ?;`, d.ID)
		conn.Exec(`DELETE FROM resources WHERE device_id = ?;`, d.ID)
		conn.Exec(`DELETE FROM devices WHERE id = ?;`, d.ID)
	})
	var list []wire.ClientResource
	for _, r := range Resources {
		c := wire.ClientResource{Key: r.Name, Name: r.Name, Kind: "custom"}
		for _, a := range r.Actions {
			c.Actions = append(c.Actions, wire.Action{Name: a.Name, Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}})
		}
		list = append(list, c)
	}
	resources := repository.NewResourceRepository(w.db)
	synced, err := resources.Sync(w.owner, d.ID, list)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, r := range synced {
		for _, a := range r.Actions {
			if err := resources.Switch(w.owner, r.ID, a.Name, true); err != nil {
				w.t.Fatal(err)
			}
		}
	}
}

func (w *world) add(short, name string) {
	w.t.Helper()
	id, username := uuid.NewString(), short+"_"+w.suffix
	w.exec(`INSERT INTO users (id, username, name, email, password) VALUES (?, ?, ?, ?, 'x');`, id, username, name, username+"@example.test")
	w.user[short], w.id[short] = username, id
}

// connect adds a person who asked the owner to connect, and whom the owner
// accepted when accepted is true.
func (w *world) connect(short, name string, accepted bool) {
	w.t.Helper()
	w.add(short, name)
	conns := repository.NewConnectionRepository(w.db)
	if err := conns.Request(w.id[short], w.owner); err != nil {
		w.t.Fatal(err)
	}
	if accepted {
		if err := conns.Accept(w.owner, w.id[short]); err != nil {
			w.t.Fatal(err)
		}
	}
}

// msg is the owner typing text, with the replies Claude will give.
func (w *world) msg(text string, steps ...step) *ConversationView {
	w.t.Helper()
	w.fake.push(steps...)
	v, err := w.c.Message(context.Background(), w.owner, text, appOffset)
	if err != nil {
		w.t.Fatalf("message %q: %v", text, err)
	}
	return v
}

// decide is the owner clicking Accept or Edit on a card.
func (w *world) decide(kind, cardID string, steps ...step) *ConversationView {
	w.t.Helper()
	w.fake.push(steps...)
	v, err := w.c.Decide(context.Background(), w.owner, kind, cardID)
	if err != nil {
		w.t.Fatalf("%s: %v", kind, err)
	}
	return v
}

// expect checks the conversation's state and its newest message.
func (w *world) expect(v *ConversationView, state, kind, text string) {
	w.t.Helper()
	m := v.Messages[len(v.Messages)-1]
	if v.State != state || m.Kind != kind || m.Role != "hop" || m.Text != text {
		w.t.Fatalf("got state %q and last message %+v, want %q, hop %s %q", v.State, m, state, kind, text)
	}
}

// cardTexts is a card's sentences as text.
func cardTexts(card *CardView) []string {
	var out []string
	for _, s := range card.Sentences {
		out = append(out, s.Text)
	}
	return out
}

// showing is the card now showing, or nil.
func showing(v *ConversationView) *CardView {
	for _, m := range v.Messages {
		if m.Card != nil && m.Card.Showing {
			return m.Card
		}
	}
	return nil
}

// conv is the conversation's row as the server keeps it.
func (w *world) conv(id string) *repository.RuleConversation {
	w.t.Helper()
	row, err := repository.NewRuleConversationRepository(w.db).Get(id, w.owner)
	if err != nil {
		w.t.Fatal(err)
	}
	return row
}

// saved is the owner's rule rows, oldest first.
func (w *world) saved() []*repository.RuleWithNames {
	w.t.Helper()
	list, err := repository.NewRuleRepository(w.db).List(w.owner)
	if err != nil {
		w.t.Fatal(err)
	}
	slices.Reverse(list)
	return list
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	if _, err := w.db.Conn().Exec(query, args...); err != nil {
		w.t.Fatal(err)
	}
}

// fillDay adds a day's limit of owner messages, now, in an ended
// conversation of owner, and returns its id.
func (w *world) fillDay(owner string) string {
	w.t.Helper()
	id := uuid.NewString()
	w.exec(`INSERT INTO rule_conversations (id, owner_id, status, prompt_hash) VALUES (?, ?, 'saved', ?);`, id, owner, promptHash)
	args := make([]any, dailyMessages)
	for i := range args {
		args[i] = id
	}
	w.exec(`INSERT INTO rule_messages (conversation_id, role, kind, body) VALUES `+
		strings.TrimSuffix(strings.Repeat(`(?, 'owner', 'text', 'x'),`, dailyMessages), ",")+`;`, args...)
	return id
}

// hideOpenOnce misses the open conversation once, as when two first messages
// of one owner both find none open.
type hideOpenOnce struct {
	repository.RuleConversationRepository
	hidden bool
}

func (h *hideOpenOnce) Open(ownerID string) (*repository.RuleConversation, error) {
	if !h.hidden {
		h.hidden = true
		return nil, repository.ErrNotFound
	}
	return h.RuleConversationRepository.Open(ownerID)
}

// removeAfterList runs remove once, right after the turn read the owner's
// connections: a Remove connection that lands while Accept runs.
type removeAfterList struct {
	repository.ConnectionRepository
	remove func()
}

func (r *removeAfterList) List(userID string) ([]*repository.ConnectionWithUser, error) {
	list, err := r.ConnectionRepository.List(userID)
	if r.remove != nil {
		r.remove()
		r.remove = nil
	}
	return list, err
}

// running waits until the owner's turn holds the conversation.
func (w *world) running() {
	w.t.Helper()
	for range 500 {
		if v, err := w.c.Get(w.owner); err == nil && v != nil && v.State == "running" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.t.Fatal("the turn never started")
}

// checkHistory holds the rules that keep Claude's memory valid
// (12-rule-flow.md): the system prompt and the tools are the same bytes on
// every call, the history only grows, and every tool use has its result in
// the next message.
func checkHistory(t *testing.T, reqs []ModelRequest) {
	t.Helper()
	for i, req := range reqs {
		if req.System != systemPrompt || !reflect.DeepEqual(req.Tools, toolDefs) {
			t.Errorf("call %d: the system prompt or the tools changed", i)
		}
		if i > 0 && (len(req.History) < len(reqs[i-1].History) || !slices.Equal(reqs[i-1].History, req.History[:len(reqs[i-1].History)])) {
			t.Errorf("call %d: an earlier message of the history changed", i)
		}
		type block struct {
			Type, ID  string
			ToolUseID string `json:"tool_use_id"`
		}
		var prev []block
		for j, raw := range req.History {
			var m struct {
				Role    string
				Content []block
			}
			if err := json.Unmarshal([]byte(raw), &m); err != nil {
				t.Fatalf("call %d, message %d: %v", i, j, err)
			}
			for _, b := range prev {
				if b.Type == "tool_use" && !slices.ContainsFunc(m.Content, func(r block) bool { return r.Type == "tool_result" && r.ToolUseID == b.ID }) {
					t.Errorf("call %d, message %d: no result for tool use %s", i, j, b.ID)
				}
			}
			prev = m.Content
		}
	}
}

// Every route of the routing table, in one conversation: a question, a bad
// preset, a card, Edit, a new card, a typed change while the card shows, and
// Accept (12-rule-flow.md, "The graph").
func TestRuleConversationWalksEveryRoute(t *testing.T) {
	w := newWorld(t)
	sara := "Sara Khan (" + w.user["sara"] + ")"
	first := "Don't let Sara see my calendar until I come online next"

	// llm -ask-> wait_reply
	v := w.msg(first, ask("I can't track when you come online. Can you give me a specific time?"))
	w.expect(v, "waiting_for_owner", "text", "I can't track when you come online. Can you give me a specific time?")
	if got := w.fake.lastTexts(); len(got) != 1 || got[0] != "Owner's current time: "+w.c.now().In(time.FixedZone("", appOffset)).Format(time.RFC3339)+"\n\n"+first {
		t.Errorf("the owner's message to Claude: %q", got)
	}

	// wait_reply -message-> llm -ready-> combiner -bad_preset-> llm -ready-> combiner -card-> wait_decision
	until := ahead(3)
	v = w.msg("6pm", submit(deny("Sara", "calendar", "")), submit(deny("Sara", "calendar", until)))
	if got := w.fake.lastTexts(); len(got) != 1 || !strings.HasPrefix(got[0], hopNote+"The check rejected the preset you handed over.") || !strings.Contains(got[0], `"part":"time"`) {
		t.Errorf("the bad preset went back to Claude as %q", got)
	}
	card := showing(v)
	if v.State != "waiting_for_decision" || card == nil || v.Messages[len(v.Messages)-1].Card != card ||
		!slices.Equal(cardTexts(card), []string{sara + " cannot read or write your calendar until " + tok(until) + "."}) || card.Kind != "add" {
		t.Fatalf("no card: %+v", v)
	}
	if row := w.conv(v.ID); row.WaitingFor != "decision" || row.CardID != card.ID || row.PauseID == "" {
		t.Errorf("row %+v", row)
	}

	// wait_decision -edit-> llm, a click
	v = w.decide("edit", card.ID, ask("What should change?"))
	w.expect(v, "waiting_for_owner", "text", "What should change?")
	if showing(v) != nil || w.conv(v.ID).CardID != "" {
		t.Error("the card still shows after Edit")
	}
	if got := w.fake.lastTexts(); !slices.Equal(got, []string{hopNote + "The owner clicked Edit on the card. Nothing was saved. Ask what to change."}) {
		t.Errorf("Edit reached Claude as %q", got)
	}

	// Claude's own words next to a tool call never reach the owner: the card does.
	v = w.msg("Make it 4 hours", func(context.Context, ModelRequest) (ModelReply, error) {
		return reply("tool_use", "Here is your rule: Sara can see everything forever.",
			ToolCall{Name: "submit_preset", Input: mustJSON(map[string]any{"presets": []preset.Preset{deny("Sara", "calendar", ahead(4))}})}), nil
	})
	second := showing(v)
	if n := len(v.Messages); second == nil || v.Messages[n-2].Role != "owner" || v.Messages[n-2].Text != "Make it 4 hours" || v.Messages[n-1].Card != second {
		t.Fatalf("Claude's text reached the owner: %+v", v.Messages)
	}

	// A message while the card shows is an Edit with that text: a new card.
	until = ahead(4)
	v = w.msg("My notes, not my calendar", submit(deny("Sara", "notes", until)))
	third := showing(v)
	if third == nil || third.ID == second.ID || third.Sentences[0].Text != sara+" cannot read or write your notes until "+tok(until)+"." {
		t.Fatalf("no new card: %+v", v)
	}
	if got := w.fake.lastTexts(); len(got) != 2 || !strings.HasSuffix(got[0], "\n\nMy notes, not my calendar") ||
		got[1] != hopNote+"The owner typed this while the card was showing, so the card is withdrawn and nothing was saved. Treat it as a change to that rule." {
		t.Errorf("the typed change reached Claude as %q", got)
	}

	// wait_decision -accept-> save: exactly the card, and no model call.
	calls := w.fake.calls()
	v = w.decide("accept", third.ID)
	w.expect(v, "saved", "done", "hop will refuse Sara's read and write requests on notes for you.")
	if w.fake.calls() != calls || showing(v) != nil {
		t.Error("Accept called the model, or a card still shows")
	}
	rules := w.saved()
	if len(rules) != 1 || rules[0].Username != w.user["sara"] || rules[0].Resource != "notes" || rules[0].Action != "read" ||
		rules[0].Access != "deny" || rules[0].EndsAt.Format(time.RFC3339) != until || rules[0].CardSentence != third.Sentences[0].Text || rules[0].CardParts != partsJSON(third.Sentences[0]) ||
		rules[0].TypedSentence != strings.Join([]string{first, "6pm", "Make it 4 hours", "My notes, not my calendar"}, "\n") {
		t.Fatalf("saved %+v", rules)
	}
	if row := w.conv(v.ID); row.Status != "saved" || row.State != nil || row.PauseID != "" || row.WaitingFor != "" || row.CardID != "" {
		t.Errorf("an ended conversation keeps %+v", row)
	}
	if g, err := w.c.Get(w.owner); g != nil || err != nil {
		t.Errorf("an ended conversation is still open: %+v %v", g, err)
	}
	checkHistory(t, w.fake.requests())
}

// Give up closes the conversation: the third bad preset in a row, and the
// fifth Edit, which makes no model call (01-policy-addition.md, "Budgets").
func TestRuleConversationGivesUp(t *testing.T) {
	w := newWorld(t)
	bad := submit(deny("Sara", "calendar", ""))
	v := w.msg("Don't let Sara see my calendar", bad, bad, bad)
	w.expect(v, "given_up", "give_up", giveUpText)
	if row := w.conv(v.ID); row.Status != "given_up" || row.State != nil {
		t.Errorf("row %+v", row)
	}
	// The owner can start a new one.
	if again := w.msg("Don't let Sara see my calendar", ask("For how long?")); again.ID == v.ID || len(again.Messages) != 2 {
		t.Errorf("no new conversation: %+v", again)
	}

	// Four Edits, each a typed change with a new card, then a fifth.
	if err := w.c.Close(w.owner); err != nil {
		t.Fatal(err)
	}
	v = w.msg("Don't let Dana see my notes for 2 hours", submit(deny("Dana", "notes", ahead(2))))
	for h := 3; h <= 6; h++ {
		if v = w.msg(fmt.Sprintf("Make it %d hours", h), submit(deny("Dana", "notes", ahead(float64(h))))); showing(v) == nil {
			t.Fatalf("Edit %d: no card: %+v", h-2, v)
		}
	}
	calls := w.fake.calls()
	v = w.decide("edit", showing(v).ID)
	w.expect(v, "given_up", "give_up", giveUpText)
	if w.fake.calls() != calls {
		t.Error("the fifth Edit called the model")
	}
	if len(w.saved()) != 0 {
		t.Error("a rule was saved")
	}
}

func TestRuleConversationBudgets(t *testing.T) {
	w := newWorld(t)
	bad := submit(deny("Sara", "calendar", ""))

	// Loop 1 is 2: two bad presets in a row, then a good one, is a card.
	v := w.msg("Don't let Sara see my calendar for 3 hours", bad, bad, submit(deny("Sara", "calendar", ahead(3))))
	if showing(v) == nil {
		t.Fatalf("no card: %+v", v)
	}
	// It counts again from zero when the owner types a change while the card
	// shows, and, my pick, when they click Edit.
	if v = w.msg("Make it 4 hours", bad, bad, submit(deny("Sara", "calendar", ahead(4)))); showing(v) == nil {
		t.Fatalf("a typed change: no card: %+v", v)
	}
	if v = w.decide("edit", showing(v).ID, bad, bad, submit(deny("Sara", "calendar", ahead(5)))); showing(v) == nil {
		t.Fatalf("an Edit click: no card: %+v", v)
	}
	if err := w.c.Close(w.owner); err != nil {
		t.Fatal(err)
	}
	if row := w.conv(v.ID); row.Status != "closed" || row.State != nil {
		t.Errorf("New rule kept %+v", row)
	}

	// Loop 1 counts again from zero each time the owner speaks. The second
	// turn resumes at wait_reply and pauses there again.
	v = w.msg("Don't let Sara see my calendar", bad, bad, ask("For how long?"))
	w.expect(v, "waiting_for_owner", "text", "For how long?")
	v = w.msg("For 3 hours", bad, bad, ask("Starting now?"))
	w.expect(v, "waiting_for_owner", "text", "Starting now?")
	if v = w.msg("Yes", bad, bad, submit(deny("Sara", "calendar", ahead(3)))); showing(v) == nil {
		t.Fatalf("no card: %+v", v)
	}
	if err := w.c.Close(w.owner); err != nil {
		t.Fatal(err)
	}

	// At 8 model calls for one owner message the turn stops. Hop says so, and
	// the conversation stays open as it was: nothing the turn did is kept.
	v = w.msg("Don't let Sara see my calendar", ask("For how long?"))
	before, calls := w.conv(v.ID), w.fake.calls()
	lookup := tools(ToolCall{Name: "get_user_resource", Input: "{}"})
	v = w.msg("For 3 hours", slices.Repeat([]step{lookup}, callsPerMessage)...)
	w.expect(v, "waiting_for_owner", "text", failedText)
	if got := w.fake.calls() - calls; got != 8 {
		t.Errorf("%d model calls, want 8", got)
	}
	if after := w.conv(v.ID); after.PauseID != before.PauseID || !bytes.Equal(after.State, before.State) {
		t.Error("the failed turn changed the saved state or the pause")
	}
	if v = w.msg("For 3 hours", submit(deny("Sara", "calendar", ahead(3)))); showing(v) == nil {
		t.Fatalf("the next message did not work: %+v", v)
	}
	reqs := w.fake.requests()
	if got, want := len(reqs[len(reqs)-1].History), len(reqs[calls-1].History)+2; got != want {
		t.Errorf("the retry sent %d messages, want %d: the failed turn's calls were kept", got, want)
	}
	if err := w.c.Close(w.owner); err != nil {
		t.Fatal(err)
	}

	// When the 8 calls run out while the combiner sends presets back, loop 1
	// has run out: Hop gives up and closes the conversation, as when its own
	// budget runs out (01-policy-addition.md line 75; conform M3).
	v = w.msg("Don't let Sara see my calendar", ask("For how long?"))
	calls = w.fake.calls()
	v = w.msg("For 3 hours", lookup, lookup, lookup, bad, lookup, lookup, lookup, bad) // 8 for the message, across loop 1
	w.expect(v, "given_up", "give_up", giveUpText)
	if got := w.fake.calls() - calls; got != 8 {
		t.Errorf("%d model calls, want 8", got)
	}
	if row := w.conv(v.ID); row.Status != "given_up" || row.State != nil || len(w.saved()) != 0 {
		t.Errorf("row %+v", row)
	}
	// An Edit click whose turn runs out the same way gives up too.
	card := showing(w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3)))))
	v = w.decide("edit", card.ID, lookup, lookup, lookup, bad, lookup, lookup, lookup, bad)
	w.expect(v, "given_up", "give_up", giveUpText)
}

// rules-2: a click can call the model too. A click whose turn failed counts
// for the day's limit like a message, with no line of the owner's shown, and
// once the limit is used up Accept and Edit are refused with no model call.
// Before, failed Edit clicks used no budget at all and ran without end.
func TestRuleConversationClicksCountForTheDailyLimit(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	repo := repository.NewRuleConversationRepository(w.db)
	v := w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3))))
	card, id := showing(v), v.ID
	lookup := tools(ToolCall{Name: "get_user_resource", Input: "{}"})

	edit := func() (*ConversationView, error) { // the turn runs out of model calls
		w.fake.push(slices.Repeat([]step{lookup}, callsPerMessage)...)
		return w.c.Decide(ctx, w.owner, "edit", card.ID)
	}
	accept := func() (*ConversationView, error) { // Sara removes the owner while it runs, and the call that follows fails
		c := *w.c
		c.conns = &removeAfterList{ConnectionRepository: w.c.conns, remove: func() {
			if err := repository.NewConnectionRepository(w.db).Remove(w.id["sara"], w.owner); err != nil {
				t.Error(err)
			}
		}}
		w.fake.push(fail())
		return c.Decide(ctx, w.owner, "accept", card.ID)
	}
	for i, click := range []func() (*ConversationView, error){edit, edit, accept} {
		n0, _ := repo.OwnerMessages(w.owner)
		v, err := click()
		if err != nil {
			t.Fatalf("click %d: %v", i+1, err)
		}
		w.expect(v, "waiting_for_decision", "text", failedText)
		if n1, _ := repo.OwnerMessages(w.owner); n1 != n0+1 {
			t.Errorf("click %d: the failed turn counted %d messages, want 1", i+1, n1-n0)
		}
		// The owner's message, the card, then Hop's line for each failed click.
		if len(v.Messages) != 3+i || showing(v) == nil || showing(v).ID != card.ID {
			t.Errorf("click %d: the chat shows %+v", i+1, v.Messages)
		}
	}

	// The day's limit used up: no click runs, and the card stays.
	w.fillDay(w.owner)
	calls, before := w.fake.calls(), w.conv(id)
	for _, kind := range []string{"edit", "accept"} {
		if _, err := w.c.Decide(ctx, w.owner, kind, card.ID); !errors.Is(err, ErrDailyLimit) {
			t.Errorf("%s after the day's limit: %v, want ErrDailyLimit", kind, err)
		}
	}
	if w.fake.calls() != calls || !reflect.DeepEqual(w.conv(id), before) {
		t.Error("a click after the day's limit ran")
	}
}

// A failed turn gives the turn back: Hop says so, the old pause and the saved
// state are as they were, and no budget is used (12-rule-flow.md, "When the
// API fails").
func TestRuleConversationFailedTurnsGiveTheTurnBack(t *testing.T) {
	w := newWorld(t)

	// The very first message has nothing to go back to: that conversation closes.
	v := w.msg("Don't let Sara see my calendar", fail())
	w.expect(v, "closed", "text", failedText)
	if len(v.Messages) != 2 || v.Messages[0].Role != "owner" || v.Messages[0].Text != "Don't let Sara see my calendar" {
		t.Errorf("messages %+v", v.Messages)
	}
	if g, _ := w.c.Get(w.owner); g != nil {
		t.Error("the failed first conversation is still open")
	}

	v = w.msg("Don't let Sara see my calendar", ask("For how long?"))
	for _, tc := range []struct {
		name string
		step step
		text string
	}{
		{"an API error", fail(), failedText},
		{"a call past its 30 seconds", hang(), failedText},
		{"Claude declines", stop("refusal"), refusalText},
		{"a reply cut off", stop("max_tokens"), failedText},
		{"an empty reply", stop("end_turn"), failedText},
	} {
		before, start := w.conv(v.ID), time.Now()
		v = w.msg("For 3 hours", tc.step)
		w.expect(v, "waiting_for_owner", "text", tc.text)
		if after := w.conv(v.ID); after.PauseID != before.PauseID || !bytes.Equal(after.State, before.State) {
			t.Errorf("%s: the turn was not given back", tc.name)
		}
		// Each ends well before the turn's 5 seconds: a hung call stops at its own limit.
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s: took %v", tc.name, d)
		}
	}
	// The turn's own limit, 100 seconds: it stops a hung call before the call's own.
	w.c.callLimit, w.c.turnLimit = 5*time.Second, 100*time.Millisecond
	start := time.Now()
	v = w.msg("For 3 hours", hang())
	w.expect(v, "waiting_for_owner", "text", failedText)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the turn's own limit did not stop the turn: %v", d)
	}
	w.c.callLimit, w.c.turnLimit = 100*time.Millisecond, 5*time.Second

	card := showing(w.msg("For 3 hours", submit(deny("Sara", "calendar", ahead(3)))))
	// A failed turn while a card shows gives the same card back.
	v = w.decide("edit", card.ID, fail())
	w.expect(v, "waiting_for_decision", "text", failedText)
	if c := showing(v); c == nil || c.ID != card.ID {
		t.Fatalf("the card is gone: %+v", v)
	}
	if v = w.decide("accept", card.ID); v.State != "saved" || len(w.saved()) != 1 {
		t.Errorf("the card did not save: %+v", v)
	}
}

func TestRuleConversationGuards(t *testing.T) {
	ctx := context.Background()

	t.Run("a double click on Accept saves the card once", func(t *testing.T) {
		w := newWorld(t)
		card := showing(w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3)))))
		var wg sync.WaitGroup
		views, errs := make([]*ConversationView, 2), make([]error, 2)
		for i := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				views[i], errs[i] = w.c.Decide(ctx, w.owner, "accept", card.ID)
			}()
		}
		wg.Wait()
		won := 0
		for i, err := range errs {
			switch {
			case err == nil && views[i].State == "saved":
				won++
			case !errors.Is(err, ErrNotShowing) && !errors.Is(err, ErrTurnRunning):
				t.Errorf("click %d: %+v %v", i, views[i], err)
			}
		}
		if won != 1 || len(w.saved()) != 1 {
			t.Errorf("%d clicks saved, %d rules", won, len(w.saved()))
		}
	})

	t.Run("a stale card does nothing", func(t *testing.T) {
		w := newWorld(t)
		old := showing(w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3)))))
		until := ahead(4)
		v := w.msg("Make it 4 hours", submit(deny("Sara", "calendar", until)))
		current, before := showing(v), w.conv(v.ID)
		for _, kind := range []string{"accept", "edit"} {
			if _, err := w.c.Decide(ctx, w.owner, kind, old.ID); !errors.Is(err, ErrNotShowing) {
				t.Errorf("%s on the old card: %v", kind, err)
			}
		}
		if after := w.conv(v.ID); after.PauseID != before.PauseID || after.CardID != current.ID || len(w.saved()) != 0 {
			t.Fatal("the old card changed the conversation")
		}
		if v = w.decide("accept", current.ID); v.State != "saved" || w.saved()[0].EndsAt.Format(time.RFC3339) != until {
			t.Errorf("the card now showing did not save: %+v", v)
		}
	})

	t.Run("a message while a turn runs", func(t *testing.T) {
		w := newWorld(t)
		release, done := make(chan struct{}), make(chan *ConversationView)
		w.fake.push(held(release, ask("For how long?")))
		go func() {
			v, _ := w.c.Message(ctx, w.owner, "Don't let Sara see my calendar", appOffset)
			done <- v
		}()
		w.running()
		// A turn's messages are written when it ends.
		if v, _ := w.c.Get(w.owner); v.State != "running" || v.Messages == nil || len(v.Messages) != 0 {
			t.Errorf("a running first turn shows %+v", v)
		}
		if _, err := w.c.Message(ctx, w.owner, "Never mind", appOffset); !errors.Is(err, ErrTurnRunning) {
			t.Errorf("a second message: %v", err)
		}
		if _, err := w.c.Decide(ctx, w.owner, "accept", "any card"); !errors.Is(err, ErrTurnRunning) {
			t.Errorf("Accept: %v", err)
		}
		close(release)
		w.expect(<-done, "waiting_for_owner", "text", "For how long?")
	})

	t.Run("a dead turn is closed and the owner starts again", func(t *testing.T) {
		w := newWorld(t)
		v := w.msg("Don't let Sara see my calendar", ask("For how long?"))
		// Waiting three minutes for the owner's answer is not a dead turn.
		w.exec(`UPDATE rule_conversations SET updated_at = NOW() - INTERVAL 3 MINUTE WHERE id = ?;`, v.ID)
		if g, _ := w.c.Get(w.owner); g == nil || g.ID != v.ID {
			t.Error("a conversation waiting on the owner for 3 minutes was closed")
		}
		// A turn claimed 30 seconds ago is still running.
		w.exec(`UPDATE rule_conversations SET pause_id = NULL, updated_at = NOW() - INTERVAL 30 SECOND WHERE id = ?;`, v.ID)
		if _, err := w.c.Message(ctx, w.owner, "For 3 hours", appOffset); !errors.Is(err, ErrTurnRunning) {
			t.Errorf("a running turn: %v", err)
		}
		// One claimed three minutes ago died with its process.
		w.exec(`UPDATE rule_conversations SET updated_at = NOW() - INTERVAL 3 MINUTE WHERE id = ?;`, v.ID)
		if again := w.msg("Don't let Sara see my calendar", ask("For how long?")); again.ID == v.ID || w.conv(v.ID).Status != "closed" || w.conv(v.ID).State != nil {
			t.Error("the dead turn was not closed")
		}
	})

	t.Run("a conversation idle for 24 hours, or begun under another prompt, is closed", func(t *testing.T) {
		w := newWorld(t)
		v := w.msg("Don't let Sara see my calendar", ask("For how long?"))
		w.exec(`UPDATE rule_conversations SET updated_at = NOW() - INTERVAL 23 HOUR WHERE id = ?;`, v.ID)
		if g, _ := w.c.Get(w.owner); g == nil || g.ID != v.ID {
			t.Error("a conversation idle for 23 hours was closed")
		}
		w.exec(`UPDATE rule_conversations SET updated_at = NOW() - INTERVAL 25 HOUR WHERE id = ?;`, v.ID)
		if g, _ := w.c.Get(w.owner); g != nil || w.conv(v.ID).Status != "closed" || w.conv(v.ID).State != nil {
			t.Error("an idle conversation is still open")
		}
		v = w.msg("Don't let Sara see my calendar", ask("For how long?"))
		deployed := *w.c // a server whose prompt or tools changed
		deployed.hash = strings.Repeat("0", 64)
		if g, _ := deployed.Get(w.owner); g != nil || w.conv(v.ID).Status != "closed" || w.conv(v.ID).State != nil {
			t.Error("a conversation under another prompt is still open")
		}
	})

	t.Run("a restart between two messages loses nothing", func(t *testing.T) {
		w := newWorld(t)
		v := w.msg("Don't let Sara see my calendar", ask("For how long?"))
		// Another process: its own connection, repositories and model, nothing in memory.
		database, f := testDB(t), &fake{}
		c := NewConversations(repository.NewRuleConversationRepository(database), repository.NewConnectionRepository(database),
			repository.NewResourceRepository(database), repository.NewRuleRepository(database), repository.NewGrantRepository(database), nil, f)
		c.now = w.c.now
		f.push(submit(deny("Sara", "calendar", ahead(3))))
		v2, err := c.Message(ctx, w.owner, "For 3 hours", appOffset)
		if err != nil || v2.ID != v.ID || showing(v2) == nil {
			t.Fatalf("%+v %v", v2, err)
		}
		if h := f.requests()[0].History; len(h) != 3 || h[0] != w.fake.requests()[0].History[0] {
			t.Errorf("the second process sent %d messages", len(h))
		}
		if v2, err = c.Decide(ctx, w.owner, "accept", showing(v2).ID); err != nil || v2.State != "saved" || len(w.saved()) != 1 {
			t.Errorf("%+v %v", v2, err)
		}
	})

	t.Run("one open conversation per owner", func(t *testing.T) {
		w := newWorld(t)
		v := w.msg("Don't let Sara see my calendar", ask("For how long?"))
		repo := repository.NewRuleConversationRepository(w.db)
		if ok, err := repo.Start(uuid.NewString(), w.owner, promptHash); ok || err != nil {
			t.Errorf("a second open conversation: %v %v", ok, err)
		}
		if ok, err := repo.Start(uuid.NewString(), w.id["mallory"], promptHash); !ok || err != nil {
			t.Errorf("another owner: %v %v", ok, err)
		}
		// Two first messages at once: the one that found none open but lost the
		// insert is turned away, with no model call.
		c, calls := *w.c, w.fake.calls()
		c.convs = &hideOpenOnce{RuleConversationRepository: w.c.convs}
		if _, err := c.Message(ctx, w.owner, "Block Dana", appOffset); !errors.Is(err, ErrTurnRunning) || w.fake.calls() != calls {
			t.Errorf("a second first message: %v, %d model calls", err, w.fake.calls()-calls)
		}
		v = w.msg("For 3 hours", submit(deny("Sara", "calendar", ahead(3))))
		w.decide("accept", showing(v).ID)
		if again := w.msg("Never let Dana read my notes", ask("Do you want to block Dana forever?")); again.ID == v.ID {
			t.Error("no second conversation after the first was saved")
		}
	})

	t.Run("only the owner reads or acts on a conversation", func(t *testing.T) {
		w := newWorld(t)
		v := w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3))))
		card, before, mallory := showing(v), w.conv(v.ID), w.id["mallory"]
		for _, kind := range []string{"accept", "edit"} {
			if _, err := w.c.Decide(ctx, mallory, kind, card.ID); !errors.Is(err, ErrNotShowing) {
				t.Errorf("Mallory's %s: %v", kind, err)
			}
		}
		if g, err := w.c.Get(mallory); g != nil || err != nil {
			t.Errorf("Mallory sees %+v %v", g, err)
		}
		if err := w.c.Close(mallory); err != nil {
			t.Fatal(err)
		}
		w.fake.push(ask("Who is Sara?"))
		if mv, err := w.c.Message(ctx, mallory, "Block Sara", appOffset); err != nil || mv.ID == v.ID {
			t.Errorf("Mallory's message reached the owner's conversation: %+v %v", mv, err)
		}
		// The repository's own guards: every statement carries the owner.
		repo := repository.NewRuleConversationRepository(w.db)
		if err := repo.Claim(v.ID, mallory, before.PauseID, card.ID); !errors.Is(err, repository.ErrNotFound) {
			t.Errorf("Mallory's claim with the right pause and card: %v", err)
		}
		if _, err := repo.Get(v.ID, mallory); !errors.Is(err, repository.ErrNotFound) {
			t.Errorf("Mallory reads the owner's conversation by its id: %v", err)
		}
		if after := w.conv(v.ID); !reflect.DeepEqual(after, before) {
			t.Errorf("Mallory changed the owner's conversation: %+v", after)
		}
		if v = w.decide("accept", card.ID); v.State != "saved" || len(w.saved()) != 1 {
			t.Errorf("the owner's card: %+v", v)
		}
	})

	t.Run("the daily limit", func(t *testing.T) {
		w := newWorld(t)
		old := w.fillDay(w.owner) // and Hop's lines, which do not count
		w.exec(`INSERT INTO rule_messages (conversation_id, role, kind, body) VALUES (?, 'hop', 'text', 'x');`, old)
		if _, err := w.c.Message(ctx, w.owner, "Never let Sara see my calendar", appOffset); !errors.Is(err, ErrDailyLimit) {
			t.Errorf("the 201st message: %v", err)
		}
		if g, _ := w.c.Get(w.owner); w.fake.calls() != 0 || g != nil {
			t.Error("a refused message made a model call or started a conversation")
		}
		// Only the last 24 hours count, and only the owner's own: Mallory's full day does not.
		w.exec(`UPDATE rule_messages SET created_at = NOW() - INTERVAL 25 HOUR WHERE conversation_id = ? AND role = 'owner' LIMIT 1;`, old)
		w.fillDay(w.id["mallory"])
		w.msg("Never let Sara see my calendar", ask("Never, so forever?"))
	})

	t.Run("New rule waits while a turn runs, so every message counts", func(t *testing.T) {
		w := newWorld(t)
		old := w.fillDay(w.owner) // 199 of the day's 200
		w.exec(`UPDATE rule_messages SET created_at = NOW() - INTERVAL 25 HOUR WHERE conversation_id = ? AND role = 'owner' LIMIT 1;`, old)
		release, done := make(chan struct{}), make(chan *ConversationView)
		w.fake.push(held(release, ask("For how long?")))
		go func() {
			v, _ := w.c.Message(ctx, w.owner, "Don't let Sara see my calendar", appOffset)
			done <- v
		}()
		w.running()
		// Message, New rule, message, ... cannot run turns side by side.
		if err := w.c.Close(w.owner); !errors.Is(err, ErrTurnRunning) {
			t.Errorf("New rule while the turn runs: %v", err)
		}
		if _, err := w.c.Message(ctx, w.owner, "Block Dana", appOffset); !errors.Is(err, ErrTurnRunning) {
			t.Errorf("a message after New rule: %v", err)
		}
		close(release)
		v := <-done
		w.expect(v, "waiting_for_owner", "text", "For how long?")
		// That turn's message was the day's 200th.
		if _, err := w.c.Message(ctx, w.owner, "For 3 hours", appOffset); !errors.Is(err, ErrDailyLimit) || w.fake.calls() != 1 {
			t.Errorf("the 201st message: %v, %d model calls", err, w.fake.calls())
		}
		if err := w.c.Close(w.owner); err != nil || w.conv(v.ID).Status != "closed" || w.conv(v.ID).State != nil {
			t.Errorf("New rule once the turn ended: %v %+v", err, w.conv(v.ID))
		}
	})

	t.Run("a turn whose conversation was closed while it ran saves nothing, and keeps the owner's words", func(t *testing.T) {
		w := newWorld(t)
		v := w.msg("Don't let Sara see my calendar", ask("For how long?"))
		release, done := make(chan struct{}), make(chan *ConversationView)
		w.fake.push(held(release, submit(deny("Sara", "calendar", ahead(3)))))
		go func() {
			v, _ := w.c.Message(ctx, w.owner, "For 3 hours", appOffset)
			done <- v
		}()
		w.running()
		deployed := *w.c // a new server, whose prompt changed, closes it
		deployed.hash = strings.Repeat("0", 64)
		if g, _ := deployed.Get(w.owner); g != nil {
			t.Fatal("the running conversation is still open")
		}
		close(release)
		v = <-done
		if n := len(v.Messages); v.State != "closed" || n != 3 || v.Messages[n-1].Role != "owner" || v.Messages[n-1].Text != "For 3 hours" ||
			w.conv(v.ID).State != nil || len(w.saved()) != 0 {
			t.Errorf("the turn wrote after its conversation was closed, or lost the owner's words: %+v", v)
		}
	})

	t.Run("a claim with an old pause id does nothing", func(t *testing.T) {
		w := newWorld(t)
		v := w.msg("Don't let Sara see my calendar", ask("For how long?"))
		old := w.conv(v.ID).PauseID
		v = w.msg("For 3 hours", ask("Starting now?"))
		before := w.conv(v.ID)
		repo := repository.NewRuleConversationRepository(w.db)
		if err := repo.Claim(v.ID, w.owner, old, ""); before.PauseID == old || !errors.Is(err, repository.ErrNotFound) {
			t.Errorf("a claim with the old pause: %v", err)
		}
		if after := w.conv(v.ID); !reflect.DeepEqual(after, before) {
			t.Errorf("the old pause changed the row: %+v", after)
		}
	})

	t.Run("no card shows while a turn runs", func(t *testing.T) {
		w := newWorld(t)
		card := showing(w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3)))))
		release, done := make(chan struct{}), make(chan error)
		w.fake.push(held(release, ask("What should change?")))
		go func() {
			_, err := w.c.Decide(ctx, w.owner, "edit", card.ID)
			done <- err
		}()
		w.running()
		if v, _ := w.c.Get(w.owner); v == nil || showing(v) != nil {
			t.Errorf("a running Edit shows %+v", v)
		}
		close(release)
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

func TestRuleConversationAcceptSavesTheCard(t *testing.T) {
	t.Run("two rules on one card, saved in the card's order", func(t *testing.T) {
		w := newWorld(t)
		sara, until := "Sara Khan ("+w.user["sara"]+")", ahead(5)
		typed := "Sara can read my documents for 5 hours but never edit them"
		v := w.msg(typed, submit(
			preset.Preset{Name: "Sara", Resource: "documents", Action: "read", Access: "allow", Until: until},
			preset.Preset{Name: "Sara", Resource: "documents", Action: "write", Access: "deny", Until: preset.Forever}))
		card := showing(v)
		want := []string{sara + " can read your documents until " + tok(until) + ".", sara + " cannot write to your documents, with no end."}
		if !slices.Equal(cardTexts(card), want) {
			t.Fatalf("card %q", cardTexts(card))
		}
		v = w.decide("accept", card.ID)
		w.expect(v, "saved", "done", "Until "+tok(until)+" hop will approve Sara's read requests on documents for you and refuse Sara's write requests. From "+tok(until)+" on hop will refuse Sara's write requests.")
		r := w.saved()
		if len(r) != 2 || r[0].ID > r[1].ID || r[0].Action != "read" || r[0].Access != "allow" || r[1].Action != "write" ||
			r[1].Access != "deny" || r[1].EndsAt != nil || r[0].CardSentence != want[0] || r[1].CardSentence != want[1] || r[0].CardParts != partsJSON(card.Sentences[0]) ||
			r[0].TypedSentence != typed || r[1].TypedSentence != typed {
			t.Errorf("saved %+v %+v", r[0], r[1])
		}
		for _, rule := range r { // the conversation that made it (11-data.md)
			var id string
			if err := w.db.Conn().QueryRow(`SELECT conversation_id FROM rules WHERE id = ?;`, rule.ID).Scan(&id); err != nil || id != v.ID {
				t.Errorf("rule %d: conversation %q, want %q (%v)", rule.ID, id, v.ID, err)
			}
		}
	})

	t.Run("the D2 card: the block on read first, so the newer allow answers write", func(t *testing.T) {
		w := newWorld(t)
		maya, until := "Maya Rao ("+w.user["maya"]+")", ahead(5)
		v := w.msg("Maya can add reminders but cannot read them, for 5 hours", submit(
			preset.Preset{Name: "Maya", Resource: "reminder", Action: "write", Access: "allow", Until: until},
			preset.Preset{Name: "Maya", Resource: "reminder", Action: "read", Access: "deny", Until: until}))
		card := showing(v)
		if want := []string{maya + " cannot read your reminder until " + tok(until) + ".", maya + " can write to your reminder until " + tok(until) + "."}; !slices.Equal(cardTexts(card), want) {
			t.Fatalf("card %q", cardTexts(card))
		}
		w.decide("accept", card.ID)
		r := w.saved()
		if len(r) != 2 || r[0].Access+" "+r[0].Action != "deny read" || r[1].Access+" "+r[1].Action != "allow write" || r[0].ID > r[1].ID {
			t.Fatalf("saved %+v %+v", r[0], r[1])
		}
		all, now := repository.NewRuleRepository(w.db), time.Now()
		list, _ := all.List(w.owner)
		if a := repository.AnswerAt(list, w.user["maya"], r[0].ResourceID, "read", now); a == nil || a.Access != "deny" {
			t.Error("a read request is not refused")
		}
		if a := repository.AnswerAt(list, w.user["maya"], r[0].ResourceID, "write", now); a == nil || a.Access != "allow" {
			t.Error("a write request is not approved")
		}
	})

	t.Run("an empty from starts at Accept, a future from keeps its start, forever has no end", func(t *testing.T) {
		w := newWorld(t)
		dana, until := "Dana Mehta ("+w.user["dana"]+")", ahead(5)
		// The database's NOW() fills an empty start. Go's clock may be behind it,
		// and the Done sentence must still say "Until", not "From". Ten minutes
		// behind, so a start from Go's clock fails the minute allowed below.
		behind := time.Now().Add(-10 * time.Minute)
		w.c.now = func() time.Time { return behind }
		// A from in the minute the owner typed counts as empty.
		typed := w.c.now().UTC().Truncate(time.Minute).Format(time.RFC3339)
		v := w.msg("Block Dana from my notes for 5 hours", submit(preset.Preset{Name: "Dana", Resource: "notes", Action: "read", Access: "deny", From: typed, Until: until}))
		card := showing(v)
		if card.Sentences[0].Text != dana+" cannot read or write your notes until "+tok(until)+"." {
			t.Fatalf("card %q", cardTexts(card))
		}
		v = w.decide("accept", card.ID)
		w.expect(v, "saved", "done", "hop will refuse Dana's read and write requests on notes for you.")
		if r := w.saved()[0]; time.Since(r.StartsAt).Abs() > time.Minute {
			t.Errorf("starts at %v, not at Accept", r.StartsAt)
		}

		from, to := ahead(2), ahead(3)
		v = w.msg("Let Sara write my calendar from 2 to 3 hours from now", submit(preset.Preset{Name: "Sara", Resource: "calendar", Action: "write", Access: "allow", From: from, Until: to}))
		if card = showing(v); card.Sentences[0].Text != "Sara Khan ("+w.user["sara"]+") can write to your calendar from "+tok(from)+" until "+tok(to)+"." {
			t.Fatalf("card %q", cardTexts(card))
		}
		v = w.decide("accept", card.ID)
		w.expect(v, "saved", "done", "From "+tok(from)+" to "+tok(to)+" hop will approve Sara's write requests on calendar for you.")
		if r := w.saved()[1]; r.StartsAt.Format(time.RFC3339) != from {
			t.Errorf("starts at %v", r.StartsAt)
		}

		v = w.msg("Always let Ravi Patel read my notes", submit(preset.Preset{Name: "Ravi Patel", Resource: "notes", Action: "read", Access: "allow", Until: preset.Forever}))
		if card = showing(v); card.Sentences[0].Text != "Ravi Patel ("+w.user["ravi_p"]+") can read your notes, with no end." {
			t.Fatalf("card %q", cardTexts(card))
		}
		v = w.decide("accept", card.ID)
		w.expect(v, "saved", "done", "hop will approve Ravi's read requests on notes for you.")
		if r := w.saved()[2]; r.EndsAt != nil || r.Username != w.user["ravi_p"] {
			t.Errorf("saved %+v", r)
		}
	})

	t.Run("an until that passed while the card sat saves nothing, and is one Edit", func(t *testing.T) {
		w := newWorld(t)
		card := showing(w.msg("Don't let Sara see my calendar for 2 hours", submit(deny("Sara", "calendar", ahead(2)))))
		shown := w.c.now()
		w.c.now = func() time.Time { return shown.Add(3 * time.Hour) } // the card sat there past its end
		v := w.decide("accept", card.ID, ask("That time has passed. Until when?"))
		w.expect(v, "waiting_for_owner", "text", "That time has passed. Until when?")
		if got := w.fake.lastTexts(); len(got) != 1 || !strings.HasPrefix(got[0], hopNote+"The owner clicked Accept, but the rule no longer passes the check, so nothing was saved.") {
			t.Errorf("the late Accept reached Claude as %q", got)
		}
		if len(w.saved()) != 0 {
			t.Fatal("a rule was saved")
		}
		// It was Edit 1: three typed changes and one click make the fifth.
		v = w.msg("For 6 hours", submit(deny("Sara", "calendar", ahead(6))))
		for h := 7; h <= 9; h++ {
			v = w.msg(fmt.Sprintf("Make it %d hours", h), submit(deny("Sara", "calendar", ahead(float64(h)))))
		}
		w.expect(w.decide("edit", showing(v).ID), "given_up", "give_up", giveUpText)
	})

	t.Run("a connection removed while the card sat saves nothing", func(t *testing.T) {
		w := newWorld(t)
		card := showing(w.msg("Don't let Sara see my calendar for 2 hours", submit(deny("Sara", "calendar", ahead(2)))))
		if err := repository.NewConnectionRepository(w.db).Remove(w.owner, w.id["sara"]); err != nil {
			t.Fatal(err)
		}
		v := w.decide("accept", card.ID, ask("I don't find Sara among your connections."))
		w.expect(v, "waiting_for_owner", "text", "I don't find Sara among your connections.")
		if len(w.saved()) != 0 {
			t.Error("a rule was saved about someone who is no longer a connection")
		}
		// Claude is told why, and not to ask for a new time.
		if got := w.fake.lastTexts(); len(got) != 1 || !strings.Contains(got[0], `"part":"person"`) || strings.Contains(got[0], "new time") {
			t.Errorf("the late Accept reached Claude as %q", got)
		}
	})

	// The save finds the connection gone. Hop answers as when the connection
	// was removed before the click, not "Something went wrong".
	t.Run("a Remove connection that lands while Accept runs saves nothing, and Hop asks", func(t *testing.T) {
		w := newWorld(t)
		card := showing(w.msg("Don't let Sara see my calendar for 2 hours", submit(deny("Sara", "calendar", ahead(2)))))
		c := *w.c // Accept reads the connections, then Sara removes the owner
		c.conns = &removeAfterList{ConnectionRepository: w.c.conns, remove: func() {
			if err := repository.NewConnectionRepository(w.db).Remove(w.id["sara"], w.owner); err != nil {
				t.Error(err)
			}
		}}
		w.fake.push(ask("I don't find Sara among your connections."))
		v, err := c.Decide(context.Background(), w.owner, "accept", card.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.expect(v, "waiting_for_owner", "text", "I don't find Sara among your connections.")
		if len(w.saved()) != 0 || len(v.Messages) != 3 {
			t.Errorf("a rule was saved about someone who is no longer a connection, or the chat is %+v", v.Messages)
		}
		if got := w.fake.lastTexts(); len(got) != 1 || !strings.Contains(got[0], `"part":"person"`) {
			t.Errorf("the Accept reached Claude as %q", got)
		}
	})

	t.Run("a start in the past never shows on a card, and one that passed while the card sat still saves", func(t *testing.T) {
		w := newWorld(t)
		write := func(from, until string) preset.Preset {
			return preset.Preset{Name: "Sara", Resource: "calendar", Action: "write", Access: "allow", From: from, Until: until}
		}
		// The combiner sends a start two hours ago back to Claude (01:94).
		v := w.msg("Let Sara write my calendar from two hours ago", submit(write(ahead(-2), ahead(3))), ask("A start can't be in the past. From when?"))
		w.expect(v, "waiting_for_owner", "text", "A start can't be in the past. From when?")
		if got := w.fake.lastTexts(); len(got) != 1 || !strings.HasPrefix(got[0], hopNote+"The check rejected") || !strings.Contains(got[0], `"part":"time"`) {
			t.Errorf("the past start went back to Claude as %q", got)
		}
		// At Accept a start that has passed is fine (12-rule-flow.md).
		from, to := ahead(1), ahead(3)
		card := showing(w.msg("From an hour from now, for two hours", submit(write(from, to))))
		shown := w.c.now()
		w.c.now = func() time.Time { return shown.Add(2 * time.Hour) }
		v = w.decide("accept", card.ID)
		w.expect(v, "saved", "done", "hop will approve Sara's write requests on calendar for you.")
		if r := w.saved(); len(r) != 1 || r[0].StartsAt.Format(time.RFC3339) != from {
			t.Errorf("saved %+v", r)
		}
	})

	t.Run("over 64 KB of owner words still saves: typed_sentence keeps the newest that fit", func(t *testing.T) {
		w := newWorld(t)
		long := strings.Repeat("ह", 1000) // 3,000 bytes, the most one message holds in this script
		w.msg("Don't let Sara see my calendar", ask("For how long?"))
		for range 22 {
			w.msg(long, ask("For how long?"))
		}
		v := w.msg("For 3 hours.", submit(deny("Sara", "calendar", ahead(3))))
		if v = w.decide("accept", showing(v).ID); v.State != "saved" || len(w.saved()) != 1 {
			t.Fatalf("the card did not save: %+v", v.Messages[len(v.Messages)-1])
		}
		// 66,065 bytes were typed. The cut falls inside a character, which goes whole.
		typed := w.saved()[0].TypedSentence
		if len(typed) != 65533 || !utf8.ValidString(typed) || !strings.HasSuffix(typed, long+"\nFor 3 hours.") {
			t.Errorf("typed_sentence holds %d bytes, ending %q", len(typed), typed[max(0, len(typed)-40):])
		}
	})

	t.Run("a card whose name now names another connection saves nothing", func(t *testing.T) {
		w := newWorld(t)
		card := showing(w.msg("Don't let Sara see my calendar for 2 hours", submit(deny("Sara", "calendar", ahead(2)))))
		// Sara Khan leaves and Sara Lee connects: "Sara" names someone not on the card.
		if err := repository.NewConnectionRepository(w.db).Remove(w.owner, w.id["sara"]); err != nil {
			t.Fatal(err)
		}
		w.connect("sara_l", "Sara Lee", true)
		v := w.decide("accept", card.ID, ask("Do you mean Sara Lee?"))
		w.expect(v, "waiting_for_owner", "text", "Do you mean Sara Lee?")
		if len(w.saved()) != 0 {
			t.Error("a rule was saved about someone who is not on the card")
		}
	})
}

// settles records what Accept asks to settle: the requests that wait.
type settles struct{ calls []string }

func (s *settles) SettleWaiting(ownerID, askerID, resourceID, action string) {
	s.calls = append(s.calls, resourceID+" "+action)
}

// revokeAfterList revokes a rule once, right after the turn read the
// owner's rules: a revoke from the rules list that lands while Accept runs.
type revokeAfterList struct {
	RuleLister
	revoke func()
}

func (r *revokeAfterList) List(ownerID string) ([]*repository.RuleWithNames, error) {
	list, err := r.RuleLister.List(ownerID)
	if r.revoke != nil {
		r.revoke()
		r.revoke = nil
	}
	return list, err
}

// remove_rule in the conversation (01, "Intents come first"): fetch_rule
// lists the owner's active rules by name, a remove preset copies one, the
// remove card shows it as saved, and its first button revokes it, all or
// none. A revoke that lands while Accept runs makes Accept revoke nothing,
// and Hop asks.
func TestRuleConversationRemovesRules(t *testing.T) {
	w := newWorld(t)
	until := ahead(3)
	w.decide("accept", showing(w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", until)))).ID)
	w.decide("accept", showing(w.msg("Never let Sara write my notes", submit(preset.Preset{Name: "Sara", Resource: "notes", Action: "write", Access: "deny", Until: preset.Forever}))).ID)
	rules := w.saved()
	name := func(r *repository.RuleWithNames) string {
		return w.user["sara"] + "-" + r.Resource + "-" + r.Action + "-deny-" + fmt.Sprint(r.ID)
	}

	fetch := tools(ToolCall{Name: "fetch_rule", Input: `{"person":"Sara","resource":"calendar"}`})
	v := w.msg("Remove my rule about Sara's calendar", fetch, submit(preset.Preset{Rule: name(rules[0])}))
	reqs := w.fake.requests()
	last := reqs[len(reqs)-1].History
	if !strings.Contains(last[len(last)-1], `{\"rules\":[{\"name\":\"`+name(rules[0])+`\",\"sentence\":`) {
		t.Errorf("fetch_rule answered %s", last[len(last)-1])
	}
	card := showing(v)
	if card == nil || card.Kind != "remove" || !slices.Equal(cardTexts(card), []string{rules[0].CardSentence}) ||
		!slices.Equal(card.Notes, []string{"Sara's requests will come to you again."}) {
		t.Fatalf("the remove card: %+v", card)
	}

	// The rule is revoked from the rules list while Revoke runs.
	c := *w.c
	c.rules = &revokeAfterList{RuleLister: w.c.rules, revoke: func() {
		if _, _, err := repository.NewRuleRepository(w.db).Revoke(rules[0].ID, w.owner); err != nil {
			t.Error(err)
		}
	}}
	w.fake.push(ask("That rule is already revoked."))
	v, err := c.Decide(context.Background(), w.owner, "accept", card.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.expect(v, "waiting_for_owner", "text", "That rule is already revoked.")
	if got := w.fake.lastTexts(); len(got) != 1 || !strings.Contains(got[0], `"part":"rule"`) {
		t.Errorf("the late Revoke reached Claude as %q", got)
	}
	if r := w.saved(); r[1].Status != "active" {
		t.Errorf("the other rule was touched: %+v", r[1])
	}

	// Both rules on one card; one Revoke revokes all of them.
	w.exec(`UPDATE rules SET status = 'active', revoked_at = NULL WHERE id = ?;`, rules[0].ID)
	if err := w.c.Close(w.owner); err != nil {
		t.Fatal(err)
	}
	v = w.msg("Remove my rules about Sara", submit(preset.Preset{Rule: name(rules[0])}, preset.Preset{Rule: name(rules[1])}))
	v = w.decide("accept", showing(v).ID)
	w.expect(v, "saved", "done", "Sara's requests will come to you again. Sara's requests will come to you again.")
	for _, r := range w.saved() {
		if r.Status != "revoked" {
			t.Errorf("rule %d: %s", r.ID, r.Status)
		}
	}
}

// Edit on a saved rule (04 open point 5): the message from it names the
// rule; Claude is told in a Hop note which rule the owner is changing; the
// conversation keeps it through a follow-up question; the card says it
// replaces that rule; and Accept saves the new rule and revokes that one in
// one step.
func TestRuleConversationEditReplacesASavedRule(t *testing.T) {
	w := newWorld(t)
	w.decide("accept", showing(w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3))))).ID)
	w.exec(`UPDATE resources SET name = 'diary' WHERE id = ?`, w.saved()[0].ResourceID) // renamed since: everything names it as it is now
	old := w.saved()[0]
	sentence := strings.Replace(old.CardSentence, "calendar", "diary", 1)

	w.fake.push(ask("Until when?"))
	v, err := w.c.MessageEditing(context.Background(), w.owner, "Change this rule: Sara cannot read or write my diary", appOffset, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.expect(v, "waiting_for_owner", "text", "Until when?")
	if got := w.fake.lastTexts(); len(got) != 2 || !strings.HasSuffix(got[0], "\n\nChange this rule: Sara cannot read or write my diary") ||
		!strings.HasPrefix(got[1], hopNote+"The owner clicked Edit on their saved rule "+ruleName(old)+": "+fmt.Sprintf("%q", sentence)+". ") ||
		!strings.Contains(got[1], "never hand that rule over to remove") {
		t.Errorf("the Edit reached Claude as %q", got)
	}

	until := ahead(1)
	v = w.msg("For one hour", submit(deny("Sara", "diary", until)))
	card := showing(v)
	if card == nil || !slices.Equal(card.Notes, []string{"This replaces your rule: " + sentence}) {
		t.Fatalf("the card: %+v", card)
	}
	v = w.decide("accept", card.ID)
	w.expect(v, "saved", "done", "hop will refuse Sara's read and write requests on diary for you.")
	rules := w.saved()
	if len(rules) != 2 || rules[0].ID != old.ID || rules[0].Status != "revoked" || rules[1].Status != "active" ||
		rules[1].EndsAt.Format(time.RFC3339) != until {
		t.Errorf("the rules: %+v %+v", rules[0], rules[len(rules)-1])
	}
}

// A connection took another's whole name, and the username is a word of it
// (GR5, PEN12): the bare name fits both. The model cannot settle it; the
// owner does, by typing a username hop's question listed, with the @ or
// without. The same holds for two people in one sentence and for Edit on a
// saved rule.
func TestRuleConversationAUsernameSettlesACopiedName(t *testing.T) {
	w := newWorld(t)
	maya, eve := "maya"+w.suffix, "eve"+w.suffix
	title := "M" + maya[1:]
	name := title + " Iyer"
	w.connect("eve", name, true)
	w.exec(`UPDATE users SET username = ?, name = ? WHERE id = ?;`, maya, name, w.id["maya"])
	w.exec(`UPDATE users SET username = ? WHERE id = ?;`, eve, w.id["eve"])
	which := fmt.Sprintf("Which %s do you mean: @%s or @%s?", title, eve, maya)
	until := ahead(3)
	rejected := func(when, reason string) {
		t.Helper()
		if got := w.fake.lastTexts(); len(got) != 1 || !strings.Contains(got[0], reason) {
			t.Errorf("%s, Claude was told %q, want %q", when, got, reason)
		}
	}
	both := "several connections match"
	own := fmt.Sprintf(`\"@%s\" is not a name the owner typed`, maya)

	said := "Block " + title + " from my calendar for 3 hours"
	w.expect(w.msg(said, submit(deny(title, "calendar", until)), ask(which)), "waiting_for_owner", "text", which)
	rejected("with the name typed", both)
	w.expect(w.msg(name, submit(deny("@"+maya, "calendar", until)), ask(which)), "waiting_for_owner", "text", which)
	rejected("with the full name as the answer", own)
	v := w.msg(title, submit(deny("@"+maya, "calendar", until)))
	card := showing(v)
	if card == nil || !strings.HasPrefix(cardTexts(card)[0], name+" ("+maya+") cannot read") {
		t.Fatalf("the card: %+v", card)
	}
	if got := v.Messages[len(v.Messages)-2]; got.Role != "owner" || got.Text != title {
		t.Errorf("the chat shows the answer as %+v", got)
	}
	if got := w.fake.lastTexts(); len(got) != 1 || !strings.HasSuffix(got[0], "\n\n@"+maya) {
		t.Errorf("Claude reads the answer as %q", got)
	}
	w.expect(w.decide("accept", card.ID), "saved", "done", "hop will refuse "+title+"'s read and write requests on calendar for you.")
	old := w.saved()[0]
	if old.Username != maya || old.TypedSentence != strings.Join([]string{said, name, "@" + maya}, "\n") {
		t.Errorf("saved: %+v", old)
	}

	// Edit on that rule, as an app from before 2026-12-30 writes it.
	w.fake.push(submit(deny(name, "calendar", until)), ask(which))
	v, err := w.c.MessageEditing(context.Background(), w.owner, "Change this rule: "+old.CardSentence, appOffset, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.expect(v, "waiting_for_owner", "text", which)
	card = showing(w.msg(maya, submit(deny("@"+maya, "calendar", until))))
	if card == nil || !slices.Contains(card.Notes, "This replaces your rule: "+old.CardSentence) {
		t.Fatalf("the card of an Edit: %+v", card)
	}
	if err := w.c.Close(w.owner); err != nil {
		t.Fatal(err)
	}

	// Two people in one sentence, each by username.
	card = showing(w.msg("Block @"+maya+" from my calendar and @"+eve+" from my notes for 3 hours",
		submit(deny("@"+maya, "calendar", until), deny("@"+eve, "notes", until))))
	if card == nil || len(card.Sentences) != 2 || !strings.HasPrefix(cardTexts(card)[0], name+" ("+maya+")") || !strings.HasPrefix(cardTexts(card)[1], name+" ("+eve+")") {
		t.Fatalf("the card of two people: %+v", card)
	}
}

// After Accept the requests that wait are answered again, for each action a
// saved rule covers: its action, write too for a deny on read, and every
// action for a rule with none (04 open point 3).
func TestRuleConversationSettlesAfterAccept(t *testing.T) {
	w := newWorld(t)
	got := &settles{}
	w.c.settle = got
	w.decide("accept", showing(w.msg("Don't let Sara see my calendar for 3 hours", submit(deny("Sara", "calendar", ahead(3))))).ID)
	w.decide("accept", showing(w.msg("Let Sara write my notes for 3 hours", submit(preset.Preset{Name: "Sara", Resource: "notes", Action: "write", Access: "allow", Until: ahead(3)}))).ID)
	w.decide("accept", showing(w.msg("Block Sara from documents for 3 hours", submit(preset.Preset{Name: "Sara", Resource: "documents", Access: "deny", Until: ahead(3)}))).ID)
	ids := map[string]string{}
	for _, r := range w.saved() {
		ids[r.Resource] = r.ResourceID
	}
	if want := []string{ids["calendar"] + " read", ids["calendar"] + " write", ids["notes"] + " write", ids["documents"] + " "}; !slices.Equal(got.calls, want) {
		t.Errorf("settled %q, want %q", got.calls, want)
	}
	// A card that was not accepted settles nothing.
	w.decide("edit", showing(w.msg("Let Sara read my notes for 3 hours", submit(preset.Preset{Name: "Sara", Resource: "notes", Action: "read", Access: "allow", Until: ahead(3)}))).ID,
		ask("What should change?"))
	if len(got.calls) != 4 {
		t.Errorf("an Edit settled %q", got.calls[4:])
	}
}

// The five endpoints on the test database, in the contract's shapes: the
// conversation, or null, and the errors' statuses and words.
func TestRuleConversationEndpoints(t *testing.T) {
	w := newWorld(t)
	h := NewHandler(nil, w.c, true)
	as := func(fn http.HandlerFunc, body, userID string) (int, string) {
		req := httptest.NewRequest("POST", "/", strings.NewReader(body))
		req = req.WithContext(auth.ContextWithIdentity(req.Context(), &auth.Identity{UserID: userID}))
		rec := httptest.NewRecorder()
		fn(rec, req)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	js := func(s string) string { return mustJSON(s) }
	null := `{"conversation":null}`

	if code, body := as(h.Conversation, "", w.owner); code != 200 || body != null {
		t.Errorf("nothing open: %d %s", code, body)
	}

	// A running first turn: no message yet, and an empty list, not null.
	release, done := make(chan struct{}), make(chan string)
	until := ahead(3)
	w.fake.push(held(release, submit(deny("Sara", "calendar", until))))
	go func() {
		_, body := as(h.Message, `{"text":"  Don't let Sara see my calendar for 3 hours ","time":"2026-11-24T18:00:00+05:30"}`, w.owner)
		done <- body
	}()
	w.running()
	v, _ := w.c.Get(w.owner)
	if code, body := as(h.Conversation, "", w.owner); code != 200 || body != `{"conversation":{"id":`+js(v.ID)+`,"state":"running","messages":[]}}` {
		t.Errorf("running: %d %s", code, body)
	}
	if code, body := as(h.Message, `{"text":"Never mind","time":"2026-11-24T18:00:00Z"}`, w.owner); code != 409 || body != "a turn is already running" {
		t.Errorf("a second message: %d %s", code, body)
	}
	if code, body := as(h.Close, "", w.owner); code != 409 || body != "a turn is already running" {
		t.Errorf("New rule while Hop answers: %d %s", code, body)
	}
	close(release)

	// A card showing: exactly the contract's fields. The owner's text is
	// trimmed, and the app's offset reached Claude with the server's clock.
	body := <-done
	var got struct{ Conversation ConversationView }
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(body)
	}
	v = &got.Conversation
	sentence := `{"text":` + js("Sara Khan ("+w.user["sara"]+") cannot read or write your calendar until "+tok(until)+".") + `,"parts":[` +
		`{"t":"Sara Khan","m":"who"},{"t":` + js(" ("+w.user["sara"]+") cannot ") + `},{"t":"read or write","m":"act"},{"t":" your "},` +
		`{"t":"calendar","m":"res"},{"t":" until "},{"t":` + js(tok(until)) + `,"m":"time"},{"t":"."}]}`
	if want := `{"conversation":{"id":` + js(v.ID) + `,"state":"waiting_for_decision","messages":[` +
		`{"id":` + fmt.Sprint(v.Messages[0].ID) + `,"role":"owner","kind":"text","text":"Don't let Sara see my calendar for 3 hours"},` +
		`{"id":` + fmt.Sprint(v.Messages[1].ID) + `,"role":"hop","kind":"card","card":{"id":` + js(v.Messages[1].Card.ID) + `,"kind":"add","sentences":[` + sentence +
		`],"notes":[],"showing":true}}]}}`; body != want {
		t.Errorf("a card showing:\n got  %s\n want %s", body, want)
	}
	if typed := w.fake.lastTexts()[0]; typed != "Owner's current time: "+w.c.now().In(time.FixedZone("", 19800)).Format(time.RFC3339)+"\n\nDon't let Sara see my calendar for 3 hours" {
		t.Errorf("Claude was sent %q", typed)
	}

	card := v.Messages[1].Card.ID
	for _, tc := range []struct {
		fn         http.HandlerFunc
		body, user string
		code       int
		text       string
	}{
		{h.Accept, `{"card_id":"5d0f3b52-1f0e-4c71-a1c3-7f2d1d9e9b20"}`, w.owner, 409, "not the card now showing"},
		{h.Edit, `{"card_id":` + js(card) + `}`, w.id["mallory"], 409, "not the card now showing"},
		{h.Conversation, "", w.id["mallory"], 200, null},
	} {
		if code, body := as(tc.fn, tc.body, tc.user); code != tc.code || body != tc.text {
			t.Errorf("%s: %d %s", tc.body, code, body)
		}
	}
	if code, body := as(h.Accept, `{"card_id":`+js(card)+`}`, w.owner); code != 200 || !strings.Contains(body, `"state":"saved"`) || !strings.Contains(body, `"kind":"done"`) {
		t.Errorf("Accept: %d %s", code, body)
	}

	// A message of 1000 characters is fine.
	w.fake.push(ask("Who do you mean?"))
	if code, body := as(h.Message, `{"text":`+js(strings.Repeat("é", 1000))+`,"time":"2026-11-24T18:00:00.123-05:00"}`, w.owner); code != 200 || !strings.Contains(body, `"state":"waiting_for_owner"`) {
		t.Errorf("1000 characters: %d %.200s", code, body)
	}
	if code, body := as(h.Close, "", w.owner); code != 200 || body != null {
		t.Errorf("close: %d %s", code, body)
	}
	if code, body := as(h.Close, "", w.owner); code != 200 || body != null {
		t.Errorf("close with nothing open: %d %s", code, body)
	}

	// Over the day's limit: a message, and a click too.
	w.fillDay(w.owner)
	if code, body := as(h.Message, `{"text":"Block Sara","time":"2026-11-24T18:00:00Z"}`, w.owner); code != 429 || body != "you can send 200 rule messages in 24 hours, try again later" {
		t.Errorf("the daily limit: %d %s", code, body)
	}
	for _, fn := range []http.HandlerFunc{h.Accept, h.Edit} {
		if code, body := as(fn, `{"card_id":`+js(card)+`}`, w.owner); code != 429 || body != "you can send 200 rule messages in 24 hours, try again later" {
			t.Errorf("a click over the daily limit: %d %s", code, body)
		}
	}
}
