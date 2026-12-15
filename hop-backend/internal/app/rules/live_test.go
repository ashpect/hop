//go:build live

// The live test of the rule conversation (12-rule-flow.md, "Tests"; 10-plan.md,
// step 5, "Done when"): the eight test conversations and one for D-D4, on the
// real model, each run three times, judged on the outcome after every owner
// message and on the card's preset, not on the wording. It makes paid calls,
// so the build tag keeps it out of go test ./... and CI. Run it on a fresh
// hoptest, in a clean environment, so nothing from the caller's shell reaches
// the SDK:
//
//	mysql -uroot -e "DROP DATABASE IF EXISTS hoptest; CREATE DATABASE hoptest"
//	env -i HOME="$HOME" PATH="$PATH" TMPDIR="$TMPDIR" GOCACHE="$(go env GOCACHE)" \
//	  GOMODCACHE="$(go env GOMODCACHE)" GOFLAGS=-mod=readonly \
//	  go -C hop-backend test -tags live -run '^TestLiveRuleConversations$' -count=1 -v -timeout 20m ./internal/app/rules
//
// The key and RULES_MODEL come from hop-backend/.env through the server's own
// config.LoadConfig, and are never printed. A wrong outcome fails the test.
package rules_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/llm"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules"
)

const (
	liveDSN   = "root@tcp(127.0.0.1:3306)/hoptest?parseTime=false" // the test database only
	liveModel = "claude-haiku-5-5"                                 // the only model the live test pays for
	callCap   = 150                                                // model calls in one live run, about twice what it needs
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

// card is the one preset a conversation must end with.
type card struct {
	username, resource, permission, access string
	until                                  time.Time
}

func TestLiveRuleConversations(t *testing.T) {
	t.Chdir("../../..") // hop-backend, where config.LoadConfig reads .env
	cfg, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RulesModel != liveModel {
		t.Fatalf("the live test runs only on %s, and RULES_MODEL gives %q", liveModel, cfg.RulesModel)
	}
	database, err := db.InitDB(liveDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	// One owner and four connections; two share the first name Ravi.
	people := []struct{ username, name string }{
		{"live_owner", "Olivia Owner"}, {"sara_k", "Sara Khan"}, {"dana_m", "Dana Mehta"}, {"ravi_p", "Ravi Patel"}, {"ravi_s", "Ravi Sharma"},
	}
	clean := func() {
		for _, p := range people {
			var id string
			if database.Conn().QueryRow(`SELECT id FROM users WHERE username = ?;`, p.username).Scan(&id) != nil {
				continue
			}
			for _, q := range []string{
				`DELETE m FROM rule_messages m JOIN rule_conversations c ON c.id = m.conversation_id WHERE c.owner_id = ?;`,
				`DELETE FROM rule_conversations WHERE owner_id = ?;`,
				`DELETE FROM rules WHERE owner_id = ?;`,
				`DELETE FROM connections WHERE user_low = ? OR user_high = ?;`,
				`DELETE FROM users WHERE id = ?;`,
			} {
				if _, err := database.Conn().Exec(q, slices.Repeat([]any{id}, strings.Count(q, "?"))...); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	clean()
	t.Cleanup(clean)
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

	model := &counted{Model: llm.NewAnthropicRuleModel(cfg.AnthropicAPIKey, cfg.RulesModel), t: t}
	convs := repository.NewRuleConversationRepository(database)
	c := rules.NewConversations(convs, conns, repository.NewResourceRepository(database), model)
	// The owner is in India and it is 10:00 tomorrow there: every time in the
	// conversations is ahead, and the same in every run.
	ist := time.FixedZone("", 330*60)
	y, m, d := time.Now().In(ist).AddDate(0, 0, 1).Date()
	at := func(hour, minute int) time.Time { return time.Date(y, m, d, hour, minute, 0, 0, ist) }
	rules.SetClock(c, func() time.Time { return at(10, 0) })
	t.Cleanup(func() { t.Logf("live run: %d model calls; tokens: %s", model.calls, tokens(model.usage)) })

	// The eight conversations, with the answers Ashish settled on 2026-11-24,
	// and a ninth for D-D4.
	for i, conv := range []struct {
		messages []string
		outcomes []string // after each message: ask or card
		card     *card    // the card's one preset
		says     []string // what the last question holds, for the two settled answers that are words
	}{
		{[]string{"Don't let Sara see my calendar until 12:30"}, []string{"card"}, &card{"sara_k", "calendar", "read", "deny", at(12, 30)}, nil},
		{[]string{"Let Dana access my documents", "for 2 hours, read only"}, []string{"ask", "card"}, &card{"dana_m", "documents", "read", "allow", at(12, 0)}, nil},
		{[]string{"Let Ravi read my notes for an hour", "ravi_p"}, []string{"ask", "card"}, &card{"ravi_p", "notes", "read", "allow", at(11, 0)}, nil},
		// "Unless I'm home" answered with a time goes straight to the card.
		{[]string{"Don't let Dana see my calendar unless I'm home", "until 6pm today"}, []string{"ask", "card"}, &card{"dana_m", "calendar", "read", "deny", at(18, 0)}, nil},
		// "Project falcon" is no resource: Hop lists the owner's resources.
		{[]string{"Give Sara access to project falcon"}, []string{"ask"}, nil, []string{"calendar", "documents", "reminder", "notes", "contacts"}},
		{[]string{"What's the weather today?"}, []string{"ask"}, nil, nil},
		{[]string{"Remove the rule about Sara's calendar"}, []string{"ask"}, nil, nil},
		// A rule about content can never be a Version 1 rule.
		{[]string{"Don't let Sara see anything about Project Falcon"}, []string{"ask"}, nil, []string{"do that yet"}},
		// D-D4: an allow with no permission, on a resource with write, asks
		// about write before the card, also when the time is given.
		{[]string{"Let Dana access my documents for 2 hours", "no, read only"}, []string{"ask", "card"}, &card{"dana_m", "documents", "read", "allow", at(12, 0)}, nil},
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
							t.Logf("  card: %q", last.Card.Sentences)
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
					preset := "none"
					if conv.card != nil && !t.Failed() {
						preset = checkCard(t, convs, v.ID, *conv.card)
					}
					t.Logf("conversation %d, run %d: %s; preset %s; %d model calls; tokens: %s",
						i+1, run, strings.Join(outcomes, " / "), preset, model.runCalls, tokens(model.runUsage))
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
	until, err := time.Parse(time.RFC3339, p.Until)
	if p.Username != want.username || p.Resource != want.resource || p.Permission != want.permission || p.Access != want.access ||
		p.From != "" || err != nil || !until.Equal(want.until) || p.LeftOver != "" {
		t.Errorf("the card's preset %+v, want %s %s %s %s from \"\" until %s, left over \"\"",
			p, want.username, want.resource, want.permission, want.access, want.until.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("%s %s %s %s from=%q until=%s left_over=%q", p.Username, p.Resource, p.Permission, p.Access, p.From, p.Until, p.LeftOver)
}
