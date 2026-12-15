package rules

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// runTool runs one of the five tools on the owner's own data: the
// connections read for this turn and the definitions file. No tool takes an
// owner. handed is set only by submit_preset, the hand-over to the combiner.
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
	case "get_user_resource": // the owner's live resources, read for this turn
		return mustJSON(map[string]any{"resources": resourceNames(t.resources)}), false, nil
	case "get_resource_permissions":
		var in struct {
			Resource string `json:"resource"`
		}
		if err := json.Unmarshal([]byte(call.Input), &in); err != nil {
			return bad(err)
		}
		if r := findResource(t.resources, in.Resource); r != nil {
			return mustJSON(map[string]any{"resource": r.Name, "permissions": r.Permissions}), false, nil
		}
		return fmt.Sprintf("no resource %q. The owner's resources are: %s", in.Resource, strings.Join(resourceNames(t.resources), ", ")), true, nil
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
		// Strict tools cannot limit the list to two, so code checks the count.
		if len(in.Presets) < 1 || len(in.Presets) > 2 {
			return fmt.Sprintf("hand over one or two presets, got %d", len(in.Presets)), true, nil
		}
		return "handed over", false, in.Presets
	}
	return "unknown tool " + call.Name, true, nil
}

// mustJSON is for values of this package's own types, which always encode.
func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
