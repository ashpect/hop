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
	Answers    []FakeAnswer  `json:"answers"`
	Connectors []ServerState `json:"connectors"` // what Servers gives
	Listing    float64       `json:"listing_seconds"`
	Email      string        `json:"account"` // what Account gives
	CustomRuns []FakeCustom  `json:"custom"`  // how custom runs end
}

// FakeCustom is how a custom run or dry run ends: the first whose "when"
// occurs in the job's prompt or action name.
type FakeCustom struct {
	When         string            `json:"when"`
	Fields       map[string]string `json:"fields"`      // a run's answer; default "fake <name>" for each field
	Result       json.RawMessage   `json:"result"`      // what a run's tool gives back; default {"ok": true}
	OtherTools   []string          `json:"other_tools"` // a dry run's other tools of the server, by their own names
	DryArgs      json.RawMessage   `json:"dry_args"`    // what a dry run's call carries; default the job's arguments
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
	var a *FakeAnswer
	for i := range f.Answers {
		if strings.Contains(strings.ToLower(j.Text), strings.ToLower(f.Answers[i].When)) {
			a = &f.Answers[i]
			break
		}
	}
	if a != nil && a.SleepSeconds > 0 {
		select {
		case <-time.After(time.Duration(a.SleepSeconds * float64(time.Second))):
		case <-ctx.Done():
			return "", ctx.Err()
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
	if fc.SleepSeconds > 0 {
		select {
		case <-time.After(time.Duration(fc.SleepSeconds * float64(time.Second))):
		case <-ctx.Done():
			return Record{}, ctx.Err()
		}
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
		args := j.Arguments
		if s := strings.TrimSpace(string(fc.DryArgs)); s != "" && s != "null" {
			args = fc.DryArgs
		}
		rec.Calls = []Call{{Tool: j.Tool, Input: args, Answered: true, IsError: true, Text: fakeRefusal, Decision: "reject", Source: "hook"}}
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
	rec.Calls = []Call{{Tool: j.Tool, Input: j.Arguments, Answered: true, Text: result, Decision: "accept", Source: "hook"}}
	rec.Done = &Done{Subtype: "success", Structured: structured}
	return rec, nil
}

// Servers gives the script's connectors.
func (f *Fake) Servers(ctx context.Context, dir, tmp string) ([]ServerState, error) {
	select {
	case <-time.After(time.Duration(f.Listing * float64(time.Second))):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return f.Connectors, nil
}

// Account gives the script's account.
func (f *Fake) Account(ctx context.Context, tmp string) (string, error) {
	return f.Email, nil
}
