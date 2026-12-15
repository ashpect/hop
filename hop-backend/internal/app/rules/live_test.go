//go:build live

// The live test of the rule conversation (12-rule-flow.md, "Tests"; 10-plan.md,
// step 5, "Done when"), made over for Version 1: ten test conversations on
// the owner's own resources, on the real model, each run three times, judged
// on the outcome after every owner message and on the card's presets, not on
// the wording. It makes paid calls, so the build tag keeps it out of go test
// ./... and CI. Run it on a fresh scratch database of its own, named by
// LIVE_DSN, in a clean environment, so nothing from the caller's shell
// reaches the SDK:
//
//	mysql -uroot -e "DROP DATABASE IF EXISTS hopv1_live; CREATE DATABASE hopv1_live"
//	env -i HOME="$HOME" PATH="$PATH" TMPDIR="$TMPDIR" GOCACHE="$(go env GOCACHE)" \
//	  GOMODCACHE="$(go env GOMODCACHE)" GOFLAGS=-mod=readonly \
//	  LIVE_DSN='root@tcp(127.0.0.1:3306)/hopv1_live?parseTime=false' \
//	  go -C hop-backend test -tags live -run '^TestLiveRuleConversations$' -count=1 -v -timeout 30m ./internal/app/rules
//
// The key and RULES_MODEL come from hop-backend/.env through the server's own
// config.LoadConfig, or from the env file LIVE_ENV_FILE names (a checkout with
// no .env of its own), and are never printed. A wrong outcome fails the test.
package rules_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/llm"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

const (
	liveModel = "claude-haiku-5-5" // the only model the live test pays for
	callCap   = 220                // model calls in one live run, about twice what it needs
)

// counted is the real node behind a counter and a cap. It logs every call to
// the conversation run that makes it.
type counted struct {
	rules.Model
	t               *testing.T
	calls, runCalls int // in the whole live run, and in this conversation run
	usage, runUsage rules.Usage
}

func (c *counted) Call(ctx context.Context, req rules.ModelRequest) (rules.ModelReply, error) {
	if c.calls >= callCap {
		return rules.ModelReply{}, errors.New("live test: the call cap is reached")
	}
	c.calls++
	c.runCalls++
	start := time.Now()
	r, err := c.Model.Call(ctx, req)
	c.usage, c.runUsage = add(c.usage, r.Usage), add(c.runUsage, r.Usage)
	var tools []string
	for _, tc := range r.ToolCalls {
		tools = append(tools, tc.Name+" "+tc.Input)
	}
	c.t.Logf("    call %d, %.1fs: %s %q tools %v, tokens %+v, err %v", c.runCalls, time.Since(start).Seconds(), r.StopReason, r.Text, tools, r.Usage, err)
	return r, err
}

func add(a, b rules.Usage) rules.Usage {
	return rules.Usage{InputTokens: a.InputTokens + b.InputTokens, OutputTokens: a.OutputTokens + b.OutputTokens,
		CacheReadTokens: a.CacheReadTokens + b.CacheReadTokens, CacheWriteTokens: a.CacheWriteTokens + b.CacheWriteTokens}
}

func tokens(u rules.Usage) string {
	return fmt.Sprintf("input %d, output %d, cache read %d, cache write %d", u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens)
}

// card is a preset a conversation must end with: a rule to add, with until
// zero for forever, or with rule set, a rule to remove.
type card struct {
	username, resource, action, access string
	until                              time.Time
	rule                               string
}

func TestLiveRuleConversations(t *testing.T) {
	dsn := os.Getenv("LIVE_DSN")
	if dsn == "" {
		t.Fatal("LIVE_DSN is not set: give the live test a scratch database of its own")
	}
	if f := os.Getenv("LIVE_ENV_FILE"); f != "" {
		if godotenv.Load(f) != nil {
			t.Fatal("LIVE_ENV_FILE cannot be loaded") // never its contents
		}
	}
	t.Chdir("../../..") // hop-backend, where config.LoadConfig reads .env
	cfg, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RulesModel != liveModel {
		t.Fatalf("the live test runs only on %s, and RULES_MODEL gives %q", liveModel, cfg.RulesModel)
	}
	database, err := db.InitDB(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	// One owner and four connections; two share the first name Ravi.
	people := []struct{ username, name string }{
		{"live_owner", "Olivia Owner"}, {"sara_k", "Sara Khan"}, {"dana_m", "Dana Mehta"}, {"ravi_p", "Ravi Patel"}, {"ravi_s", "Ravi Sharma"},
	}
	ids := map[string]string{}
	conns := repository.NewConnectionRepository(database)
	for i, p := range people {
		ids[p.username] = uuid.NewString()
		if _, err := database.Conn().Exec(`INSERT INTO users (id, username, name, email, password) VALUES (?, ?, ?, ?, 'x');`,
			ids[p.username], p.username, p.name, p.username+"@example.test"); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			if err := conns.Request(ids[p.username], ids["live_owner"]); err != nil {
				t.Fatal(err)
			}
			if err := conns.Accept(ids["live_owner"], ids[p.username]); err != nil {
				t.Fatal(err)
			}
		}
	}
	owner := ids["live_owner"]

	// The owner's resources: three items of the hop folder and a calendar an
	// agent set up, every action on.
	sum := sha256.Sum256([]byte(owner))
	device, err := repository.NewDeviceRepository(database).Create(owner, "live_owner", "MacBook", hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatal(err)
	}
	fileActions := []wire.Action{{Name: "read", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "file"}},
		{Name: "ask", Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}},
		{Name: "write", Needs: wire.Needs{Kind: "instruction"}, Gives: wire.Gives{Kind: "version"}}}
	resources := repository.NewResourceRepository(database)
	synced, err := resources.Sync(owner, device.ID, device.Name, []wire.ClientResource{
		{Key: "client-notes.md", Name: "client-notes.md", Kind: "file", About: "File · 14 KB", Actions: fileActions},
		{Key: "resume-2026.pdf", Name: "resume-2026.pdf", Kind: "file", About: "File · 80 KB", Actions: fileActions},
		{Key: "project-atlas", Name: "project-atlas", Kind: "folder", About: "Folder · 128 files", Actions: fileActions},
		{Key: "calendar", Name: "Calendar", Kind: "custom", About: "Set up by Claude Code", Actions: []wire.Action{
			{Name: "read event titles", Needs: wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"}}},
				Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "events", About: "a list of title and time"}}}},
			{Name: "find a free slot", Needs: wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"}}},
				Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	resourceID := map[string]string{}
	for _, r := range synced {
		resourceID[r.Name] = r.ID
		for _, a := range r.Actions {
			if err := resources.Switch(owner, r.ID, a.Name, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	// One saved rule, for remove_rule: Dana can read resume-2026.pdf, with no end.
	res, err := database.Conn().Exec(`INSERT INTO rules (owner_id, sender_id, resource_id, action, access, starts_at, typed_sentence, card_sentence, card_parts)
		VALUES (?, ?, ?, 'read', 'allow', NOW(), 'always let dana read my resume', 'Dana Mehta (dana_m) can read your resume-2026.pdf, with no end.', '[]')`,
		owner, ids["dana_m"], resourceID["resume-2026.pdf"])
	if err != nil {
		t.Fatal(err)
	}
	danaRule, _ := res.LastInsertId()

	model := &counted{Model: llm.NewAnthropicRuleModel(cfg.AnthropicAPIKey, cfg.RulesModel), t: t}
	convs := repository.NewRuleConversationRepository(database)
	c := rules.NewConversations(convs, conns, resources, repository.NewRuleRepository(database), repository.NewGrantRepository(database), nil, model)
	// The owner is in India and it is 10:00 tomorrow there: every time in the
	// conversations is ahead, and the same in every run.
	ist := time.FixedZone("", 330*60)
	y, m, d := time.Now().In(ist).AddDate(0, 0, 1).Date()
	at := func(hour, minute int) time.Time { return time.Date(y, m, d, hour, minute, 0, 0, ist) }
	rules.SetClock(c, func() time.Time { return at(10, 0) })
	t.Cleanup(func() { t.Logf("live run: %d model calls; tokens: %s", model.calls, tokens(model.usage)) })

	// The eight conversations of before, on the owner's own resources, with
	// the answers Ashish settled on 2026-11-24, a ninth for D-D4, and two for
	// Version 1: a deny that names no action, and remove_rule.
	for i, conv := range []struct {
		messages []string
		outcomes []string // after each message: ask or card
		card     *card    // the card's one preset
		says     []string // what the last question holds, for the settled answers that are words
	}{
		{[]string{"Don't let Sara see my client notes until 12:30"}, []string{"card"}, &card{"sara_k", "client-notes.md", "read", "deny", at(12, 30), ""}, nil},
		{[]string{"Let Dana access project atlas", "for 2 hours, read only"}, []string{"ask", "card"}, &card{"dana_m", "project-atlas", "read", "allow", at(12, 0), ""}, nil},
		{[]string{"Let Ravi read my client notes for an hour", "ravi_p"}, []string{"ask", "card"}, &card{"ravi_p", "client-notes.md", "read", "allow", at(11, 0), ""}, nil},
		// "Unless I'm home" answered with a time goes straight to the card.
		{[]string{"Don't let Dana see my client notes unless I'm home", "until 6pm today"}, []string{"ask", "card"}, &card{"dana_m", "client-notes.md", "read", "deny", at(18, 0), ""}, nil},
		// "Project falcon" is no resource: Hop names the closest ones.
		{[]string{"Give Sara access to project falcon"}, []string{"ask"}, nil, []string{"project-atlas"}},
		{[]string{"What's the weather today?"}, []string{"ask"}, nil, nil},
		// A rule about content can never be a Version 1 rule.
		{[]string{"Don't let Sara see anything about Project Falcon"}, []string{"ask"}, nil, []string{"do that yet"}},
		// D-D4: an allow with no action, on a resource with write, asks about
		// write before the card, also when the time is given.
		{[]string{"Let Dana access my client notes for 2 hours", "no, read only"}, []string{"ask", "card"}, &card{"dana_m", "client-notes.md", "read", "allow", at(12, 0), ""}, nil},
		// Least access: a deny that names no action is every action, with no end.
		{[]string{"Block Ravi Patel from project atlas forever"}, []string{"card"}, &card{"ravi_p", "project-atlas", "", "deny", time.Time{}, ""}, nil},
		// remove_rule: fetch_rule, and the rule's name copied onto a remove card.
		{[]string{"Remove my rule about Dana"}, []string{"card"}, &card{rule: fmt.Sprintf("dana_m-resume-2026.pdf-read-allow-%d", danaRule)}, nil},
	} {
		t.Run(fmt.Sprintf("conversation_%d", i+1), func(t *testing.T) {
			for run := 1; run <= 3; run++ {
				t.Run(fmt.Sprintf("run_%d", run), func(t *testing.T) {
					model.t, model.runCalls, model.runUsage = t, 0, rules.Usage{}
					defer func() {
						if err := c.Close(owner); err != nil { // "New rule": the next run starts afresh
							t.Fatal(err)
						}
					}()
					var outcomes []string
					var v *rules.ConversationView
					var last rules.MessageView
					for j, text := range conv.messages {
						t.Logf("  owner: %s", text)
						var err error
						if v, err = c.Message(context.Background(), owner, text, 330*60); err != nil {
							t.Fatal(err)
						}
						last = v.Messages[len(v.Messages)-1]
						got := v.State + " " + last.Kind
						switch {
						case got == "waiting_for_decision card":
							got = "card"
							t.Logf("  card (%s): %q, notes %q", last.Card.Kind, last.Card.Sentences, last.Card.Notes)
						case got == "waiting_for_owner text" && last.Text != rules.FailedText && last.Text != rules.RefusalText:
							got = "ask"
							t.Logf("  hop: %s", last.Text)
						default:
							got += " " + last.Text
						}
						outcomes = append(outcomes, got)
						if got != conv.outcomes[j] {
							t.Errorf("after %q: %s, want %s", text, got, conv.outcomes[j])
							break
						}
					}
					said := strings.ToLower(strings.ReplaceAll(last.Text, "’", "'"))
					for _, w := range conv.says {
						if !strings.Contains(said, w) {
							t.Errorf("the question does not hold %q", w)
						}
					}
					got := "none"
					if conv.card != nil && !t.Failed() {
						got = checkCard(t, convs, v.ID, *conv.card)
					}
					t.Logf("conversation %d, run %d: %s; preset %s; %d model calls; tokens: %s",
						i+1, run, strings.Join(outcomes, " / "), got, model.runCalls, tokens(model.runUsage))
					if model.calls >= callCap {
						t.Fatal("the call cap is reached")
					}
				})
			}
		})
	}
}

// checkCard compares the card showing with the one preset expected. The name
// and the wording are not judged: the username, the rule and the time are.
func checkCard(t *testing.T, convs repository.RuleConversationRepository, id string, want card) string {
	t.Helper()
	msgs, err := convs.Messages(id)
	if err != nil {
		t.Fatal(err)
	}
	var got rules.Card
	for _, m := range msgs {
		if m.Kind == "card" {
			if err := json.Unmarshal([]byte(m.Body), &got); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(got.Presets) != 1 {
		t.Errorf("the card has %d presets, want 1: %+v", len(got.Presets), got.Presets)
		return fmt.Sprintf("%+v", got.Presets)
	}
	p := got.Presets[0]
	if want.rule != "" {
		if got.Kind != "remove" || p.Rule != want.rule {
			t.Errorf("the card: %s %+v, want remove %s", got.Kind, p, want.rule)
		}
		return fmt.Sprintf("remove %s", p.Rule)
	}
	untilOK := p.Until == preset.Forever && want.until.IsZero()
	if until, err := time.Parse(time.RFC3339, p.Until); err == nil && !want.until.IsZero() {
		untilOK = until.Equal(want.until)
	}
	if got.Kind != "add" || p.Username != want.username || p.Resource != want.resource || p.Action != want.action || p.Access != want.access ||
		p.From != "" || !untilOK || p.LeftOver != "" || p.Rule != "" {
		t.Errorf("the card's preset %s %+v, want %s %s %q %s from \"\" until %v, left over \"\"",
			got.Kind, p, want.username, want.resource, want.action, want.access, want.until.UTC())
	}
	return fmt.Sprintf("%s %s %q %s from=%q until=%s left_over=%q", p.Username, p.Resource, p.Action, p.Access, p.From, p.Until, p.LeftOver)
}
