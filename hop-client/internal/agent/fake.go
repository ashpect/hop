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

// Fake is the agent for tests: it answers from a script (impl/21-contract.md,
// part 8.2). It is used only when HOP_FAKE_AGENT names the script.
type Fake struct {
	Answers []FakeAnswer `json:"answers"`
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
