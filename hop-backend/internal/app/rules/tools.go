package rules

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// runTool runs one of the six tools of 01-policy-addition.md, "Tools", on the
// owner's own data read for this turn: the connections, the resources and the
// rules. No tool takes an owner. handed is set only by submit_preset, the
// hand-over to the combiner.
func (t *turn) runTool(call ToolCall, s *FlowState) (result string, isErr bool, handed []preset.Preset) {
	bad := func(err error) (string, bool, []preset.Preset) { return "bad input: " + err.Error(), true, nil }
	switch call.Name {
	case "check_if_connection":
		var in struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(call.Input), &in); err != nil {
			return bad(err)
		}
		// A display name is chosen by that person, so it goes through
		// user.DisplayName, and is left out when nothing usable is left (10-plan.md, step 5).
		type match struct {
			Username string `json:"username"`
			Name     string `json:"name,omitempty"`
		}
		found := []match{}
		for _, c := range matches(in.Name, t.conns) {
			found = append(found, match{c.Username, user.DisplayName(c.Name)})
		}
		return mustJSON(map[string]any{"matches": found}), false, nil
	case "get_user_resource": // the owner's live resources whose name holds a word of the input
		var in struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(call.Input), &in); err != nil {
			return bad(err)
		}
		type item struct {
			Name    string   `json:"name"`
			Actions []string `json:"actions"`
		}
		found := []item{}
		for _, r := range t.resources {
			if len(found) < maxNames && holdsAWord(r.Name, in.Name) {
				found = append(found, item{r.Name, r.actionNames()})
			}
		}
		return mustJSON(map[string]any{"resources": found}), false, nil
	case "get_resource_actions":
		var in struct {
			Resource string `json:"resource"`
		}
		if err := json.Unmarshal([]byte(call.Input), &in); err != nil {
			return bad(err)
		}
		if r := findResource(t.resources, in.Resource); r != nil {
			return mustJSON(map[string]any{"resource": r.Name, "actions": r.Actions}), false, nil
		}
		return fmt.Sprintf("no resource %q. Resources with a similar name: %s", in.Resource, strings.Join(similar(t.resources, in.Resource), ", ")), true, nil
	case "valid_preset":
		var p preset.Preset
		if err := json.Unmarshal([]byte(call.Input), &p); err != nil {
			return bad(err)
		}
		checked, fails := Check(p, t.env(s, false))
		if fails != nil {
			return mustJSON(map[string]any{"ok": false, "failures": fails}), false, nil
		}
		return mustJSON(map[string]any{"ok": true, "username": checked.Username}), false, nil
	case "submit_preset":
		var in struct {
			Presets []preset.Preset `json:"presets"`
		}
		if err := json.Unmarshal([]byte(call.Input), &in); err != nil {
			return bad(err)
		}
		// Strict tools cannot limit the list, so code checks the count.
		removes := len(slices.DeleteFunc(slices.Clone(in.Presets), func(p preset.Preset) bool { return p.Rule == "" }))
		switch {
		case removes > 0 && removes < len(in.Presets):
			return "hand over rules to add or rules to remove, never both in one call", true, nil
		case removes > 10:
			return fmt.Sprintf("hand over one to ten rules to remove, got %d", removes), true, nil
		case removes == 0 && (len(in.Presets) < 1 || len(in.Presets) > 2):
			return fmt.Sprintf("hand over one or two presets, got %d", len(in.Presets)), true, nil
		}
		return "handed over", false, in.Presets
	case "fetch_rule":
		var in struct {
			Person   string `json:"person"`
			Resource string `json:"resource"`
		}
		if err := json.Unmarshal([]byte(call.Input), &in); err != nil {
			return bad(err)
		}
		type item struct {
			Name     string `json:"name"`
			Sentence string `json:"sentence"`
		}
		found := []item{}
		now := t.c.now()
		for _, r := range t.ownerRules {
			if live(r, now) && about(r, in.Person) && holdsAWord(r.Resource, in.Resource) {
				found = append(found, item{ruleName(r), r.CardSentence})
			}
		}
		return mustJSON(map[string]any{"rules": found}), false, nil
	}
	return "unknown tool " + call.Name, true, nil
}

// about is whether a rule is about the person a name names: their username,
// their display name, or one word of it, case ignored; "" names everyone.
func about(r *repository.RuleWithNames, name string) bool {
	key := strings.Join(words(name), " ")
	if key == "" {
		return true
	}
	names := words(user.DisplayName(r.Name))
	return strings.EqualFold(r.Username, key) || strings.Join(names, " ") == key || slices.Contains(names, key)
}

// mustJSON is for values of this package's own types, which always encode.
func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
