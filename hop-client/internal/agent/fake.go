package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Fake is the agent for tests: it answers from a script (docs/internals.md,
// part 8.2). It is used only when HOP_FAKE_AGENT names the script.
type Fake struct {
	Answers    []FakeAnswer         `json:"answers"`
	Connectors []ServerState        `json:"connectors"` // what Servers gives
	Listing    float64              `json:"listing_seconds"`
	Email      string               `json:"account"` // what Account gives
	CustomRuns []FakeCustom         `json:"custom"`  // how custom runs end
	Drafts     map[string]FakeDraft `json:"draft"`   // what a run that drafts actions gives, by the connector's shown name
	Clear      *FakeAnswer          `json:"clear"`   // what a clear gives; a script without it fails
}

// FakeDraft is how a run that drafts actions ends.
type FakeDraft struct {
	Answer       json.RawMessage `json:"answer"` // {"actions": [...]}, as the model gives it
	Called       string          `json:"called"` // a tool that was called and not refused
	SleepSeconds float64         `json:"sleep_seconds"`
}

// FakeCustom is how a custom run or dry run ends: the first whose "when"
// occurs in the job's prompt or action name.
type FakeCustom struct {
	When         string            `json:"when"`
	Fields       map[string]string `json:"fields"`      // a run's answer; default "fake <name>" for each field; a question's one field is answer
	Result       json.RawMessage   `json:"result"`      // what a run's tool gives back; default {"ok": true}
	Error        string            `json:"error"`       // a run's tool gives back this error
	OtherTools   []string          `json:"other_tools"` // a dry run's other tools of the server, by their own names
	DryNoCall    bool              `json:"dry_no_call"` // a dry run calls nothing, so it does not pass
	SleepSeconds float64           `json:"sleep_seconds"`
}

// FakeAnswer is one line of the script.
type FakeAnswer struct {
	When  string `json:"when"`
	Text  string `json:"text"`
	Write *struct {
		Path   string `json:"path"`
		Append string `json:"append"`
	} `json:"write"`
	SleepSeconds float64 `json:"sleep_seconds"`
	Fail         bool    `json:"fail"`
}

// LoadFake reads a script.
func LoadFake(path string) (*Fake, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &Fake{}
	if err := json.Unmarshal(data, f); err != nil {
		return nil, err
	}
	return f, nil
}

// Run answers or writes as the first script line whose "when" occurs in the
// question or instruction says, inside the same box a real agent would get.
func (f *Fake) Run(ctx context.Context, j Job) (string, error) {
	if j.Action == "clear" {
		if f.Clear == nil || f.Clear.Fail {
			return "", errors.New("the fake agent's script has no clear, or one that fails")
		}
		return f.Clear.Text, sleep(ctx, f.Clear.SleepSeconds)
	}
	var a *FakeAnswer
	for i := range f.Answers {
		if strings.Contains(strings.ToLower(j.Text), strings.ToLower(f.Answers[i].When)) {
			a = &f.Answers[i]
			break
		}
	}
	if a != nil {
		if err := sleep(ctx, a.SleepSeconds); err != nil {
			return "", err
		}
	}
	if a != nil && a.Fail {
		return "", errors.New("the fake agent was told to fail")
	}
	if j.Action == "ask" {
		if a == nil || a.Text == "" {
			return "I could not find that in the file.", nil
		}
		return a.Text, nil
	}
	rel, text := "", j.Text+"\n"
	if a != nil && a.Write != nil {
		rel, text = a.Write.Path, a.Write.Append
	}
	if j.Folder && rel == "" {
		rel = "NOTES.md"
	}
	copyRoot := filepath.Join(j.Dir, j.Name)
	target := filepath.Join(copyRoot, filepath.FromSlash(rel))
	if target != copyRoot && !strings.HasPrefix(target, copyRoot+string(filepath.Separator)) {
		return "", errors.New("the fake agent's path leaves the copy")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return "", err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := out.WriteString(text); err != nil {
		out.Close()
		return "", err
	}
	return "Done.", out.Close()
}

// fakeRefusal is what check-call refuse writes, as a dry run's record shows it.
const fakeRefusal = "hop: this is a dry run; the call was not sent"

// Custom gives the record a scoped run would give when all went right (or a
// dry run's, refused by the hook), as the script says. It starts nothing.
func (f *Fake) Custom(ctx context.Context, j CustomJob) (Record, error) {
	var fc FakeCustom
	for _, c := range f.CustomRuns {
		w := strings.ToLower(c.When)
		if strings.Contains(strings.ToLower(j.Prompt), w) || strings.Contains(strings.ToLower(j.Action), w) {
			fc = c
			break
		}
	}
	if j.Mode == "run" { // the call goes out first, as hop's check would leave it, and its tool takes the time
		if err := os.WriteFile(filepath.Join(j.Tmp, "binding.json.used"), nil, 0o600); err != nil {
			return Record{}, err
		}
	}
	if err := sleep(ctx, fc.SleepSeconds); err != nil {
		return Record{}, err
	}
	if j.Mode != "run" && j.Mode != "dry" {
		return Record{}, errors.New("the fake agent runs only a run or a dry run")
	}
	rec := Record{Started: true, Servers: []ServerState{{j.Server.Name, "connected"}}, Tools: []string{j.Tool, "StructuredOutput"}}
	if j.Mode == "dry" {
		part, _, _ := strings.Cut(strings.TrimPrefix(j.Tool, "mcp__"), "__")
		for _, t := range fc.OtherTools {
			rec.Tools = append(rec.Tools, "mcp__"+part+"__"+t)
		}
	}
	if j.Init != nil && !j.Init(rec) {
		return rec, nil
	}
	if j.Mode == "dry" {
		if fc.DryNoCall {
			rec.Done = &Done{Subtype: "success"}
			return rec, nil
		}
		rec.Calls = []Call{{Tool: j.Tool, Input: j.Arguments, Answered: true, IsError: true, Text: fakeRefusal, Decision: "reject", Source: "hook"}}
		rec.Done = &Done{Subtype: "success", Denials: 1}
		return rec, nil
	}
	fields := fc.Fields
	if fields == nil {
		fields = map[string]string{}
		for _, fl := range j.Fields {
			fields[fl.Name] = "fake " + fl.Name
		}
	}
	structured, _ := json.Marshal(fields)
	result := `{"ok": true}`
	if len(fc.Result) > 0 {
		result = string(fc.Result)
	}
	if fc.Error != "" {
		result = fc.Error
	}
	rec.Calls = []Call{{Tool: j.Tool, Input: j.Arguments, Answered: true, IsError: fc.Error != "", Text: result, Decision: "accept", Source: "hook", Message: "1"},
		{Tool: "StructuredOutput", Input: structured, Answered: true, Message: "2"}}
	rec.Done = &Done{Subtype: "success", Structured: structured}
	return rec, nil
}

// Draft gives the script's draft for the connector, with the tools it names
// as the ones the run had. It starts nothing.
func (f *Fake) Draft(ctx context.Context, j CustomJob) (Record, error) {
	fd, ok := f.Drafts[j.Server.Name]
	if !ok {
		return Record{}, errors.New("the fake agent's script has no draft for " + j.Server.Name)
	}
	if err := sleep(ctx, fd.SleepSeconds); err != nil {
		return Record{}, err
	}
	rec := Record{Started: true, Servers: []ServerState{{j.Server.Name, "connected"}}, Tools: []string{"StructuredOutput"}}
	var answer struct{ Actions []struct{ Tool string } }
	json.Unmarshal(fd.Answer, &answer)
	for _, a := range answer.Actions {
		rec.Tools = append(rec.Tools, a.Tool)
	}
	if j.Init != nil && !j.Init(rec) {
		return rec, nil
	}
	if fd.Called != "" {
		rec.Calls = []Call{{Tool: fd.Called, Input: json.RawMessage(`{}`), Answered: true, Text: `{"ok": true}`}}
	}
	rec.Done = &Done{Subtype: "success", Structured: fd.Answer}
	return rec, nil
}

func sleep(ctx context.Context, seconds float64) error {
	select {
	case <-time.After(time.Duration(seconds * float64(time.Second))):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Servers gives the script's connectors.
func (f *Fake) Servers(ctx context.Context, dir, tmp string) ([]ServerState, error) {
	if err := sleep(ctx, f.Listing); err != nil {
		return nil, err
	}
	return f.Connectors, nil
}

// Account gives the script's account.
func (f *Fake) Account(ctx context.Context, tmp string) (string, error) {
	return f.Email, nil
}
