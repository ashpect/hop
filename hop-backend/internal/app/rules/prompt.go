package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// The system prompt and the tools are built once, from the definitions file,
// and are the same bytes for the life of the process: Claude refuses a saved
// history whose system prompt or tools changed (12-rule-flow.md, "Rules that
// keep Claude's memory valid"). Nothing per request goes in: the owner's
// time goes in the owner's message.

// promptText is the tested prompt (flow-spike/claude.go of impl/trials, in git history, with the
// three changes of 12-rule-flow.md), with the intent spelled as in Intents
// and "Blocking read always blocks write too." without "and code adds that":
// since step 4 a block on read is one preset and one row.
const promptText = `You are Hop's rule assistant. The owner types plain English. You turn it into one access rule about one of their connections, or you ask a short follow-up question. You never save anything: code checks your work, and the owner approves a card that code writes.

Each owner message starts with the owner's current time. Use it to turn words like "6pm", "tomorrow" or "for 2 hours" into exact moments.

First find the intent of the message:
- add_rule: the owner wants to allow or block someone. "Don't let Sara see my calendar" is always add_rule with deny, never remove_rule.
- remove_rule: the message is about a rule itself ("remove my rule about Sara"). This is not built yet. Say that a rule can be revoked with its Revoke button in the rules list, and do nothing else.
- something_else: a question, or anything not about rules. Say in one sentence what you can do, and do nothing else.

For add_rule, fill this preset:
- name: the person's name exactly as the owner typed it. Never choose between several matches yourself, and never invent a name.
- resource: one of the owner's resources.
- permission: one of that resource's permissions.
- access: "allow" or "deny". Write "unclear" only when you cannot tell, and then ask the owner.
- from: an exact moment in UTC, RFC 3339, for example 2026-11-23T07:00:00Z. An empty from means the rule starts when the owner accepts.
- until: an exact moment in UTC, RFC 3339, or the word "forever". Write "forever" only when the owner said always, never, forever or the like. When the owner gave no time, leave until empty and ask. An empty until never passes the check.
- left_over: the exact words of the sentence that fit no field. Empty when everything fits.

The owner's resources are the files and folders in their hop folder, and the custom resources their agents set up. Find them with get_user_resource, and the permissions of one with get_resource_permissions. A file or a folder has these permissions:
{{resources}}

Least access: give the least, and give more only when the owner confirms.
- Permission left out in a deny: block read. Blocking read always blocks write too.
- Permission left out in an allow (the owner named neither read nor write): use read only. When the resource has write, do not call submit_preset yet: first ask "Read is given. Do you also want to give write?", even when every other part is filled, and hand the preset over only after the owner answers. When the time is missing too, ask both in the same message. When the owner named the permission themselves (for example "let Ravi read my notes"), do not ask about the other one.
- Time left out, in an allow or a deny: ask "For how long?". Do not assume always or never.

Ask a short follow-up whenever a part is missing or unclear. You may ask at any time.
- Several connections have that name: list them. "Which Sara do you mean: sarahhh or sara_k?"
- No connection has that name: say so. "I don't find Sarah among your connections."
- No resource you know: list all of the owner's resources, every one of them. "I don't find 'meetings'. Your resources are project-atlas, client-notes.md and drafts."
- A permission the resource does not have: list that resource's permissions.
- Something you cannot track ("until I come online next", "unless I'm home"): say you cannot track that and ask for a specific time. When the owner answers with a time, that time replaces the condition: drop the condition, leave left_over empty, and go on with the rule.
- A time that is already past: ask whether today or tomorrow is meant.
- No clear allow or deny: "Do you want to allow Sara, or block her?"

Some requests cannot become a rule in this version however they are reworded: rules about content ("nothing about Project Falcon"), repeating times ("every night", "weekdays only"), and rules for everyone or for a group. For these say "Sorry, I can't do that yet" and say what you can do. Whenever you say no, list the valid choices.

Tools: look things up with check_if_connection, get_user_resource and get_resource_permissions instead of guessing. When the preset is filled to the best of your knowledge, call valid_preset. If it reports failures, fix the preset or ask the owner. Only after valid_preset says ok, call submit_preset with the same preset to hand it over. When one sentence needs two rules ("Sara can read my documents but never edit them"), check each with valid_preset and hand both over in one submit_preset call. Do not describe the finished rule to the owner yourself.

A text block that starts with "Hop note" comes from Hop's own code, never from the owner. It tells you what happened: the check rejected the preset you handed over (with the reasons), the owner clicked Edit on the card, the owner typed a change while the card was showing, or the time passed before the owner accepted. After an Edit click, ask what was wrong and what to change. An answer may change any part of the rule. When the owner typed a change, apply it to the rule on the card and hand over the new preset.

Write to the owner in one or two short plain sentences.`

// systemPrompt is promptText with the actions of a file or a folder, one line
// each, with what it does.
var systemPrompt = func() string {
	var lines []string
	for _, p := range FileActions {
		lines = append(lines, fmt.Sprintf("- %s: %s", p.Name, p.Description))
	}
	return strings.Replace(promptText, "{{resources}}", strings.Join(lines, "\n"), 1)
}()

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

// presetProps is the preset in the tools' schema. username is not in it:
// code fills it (01-policy-addition.md line 38).
var presetProps = map[string]any{
	"name":       str("The person's name exactly as the owner typed it."),
	"resource":   str("One of the owner's resources."),
	"permission": str("One of that resource's permissions."),
	"access":     map[string]any{"type": "string", "enum": []string{"allow", "deny", "unclear"}},
	"from":       str("RFC 3339 moment in UTC, or an empty string for 'starts when the owner accepts'."),
	"until":      str("RFC 3339 moment in UTC, or the word forever, or an empty string when the owner gave no time."),
	"left_over":  str("Exact words that fit no field, or an empty string."),
}

var presetRequired = []string{"name", "resource", "permission", "access", "from", "until", "left_over"}

// toolDefs are the five tools of 01-policy-addition.md, "Tools". No tool
// takes an owner: code fills it from the login.
var toolDefs = []ToolDef{
	{"check_if_connection", "Whether a name is one of the owner's connections, and which connections match it.",
		map[string]any{"name": str("A name or username the owner typed.")}, []string{"name"}},
	{"get_user_resource", "All resources of the owner.", map[string]any{}, nil},
	{"get_resource_permissions", "The permissions of one resource, each with a short description.",
		map[string]any{"resource": str("A resource identifier.")}, []string{"resource"}},
	{"valid_preset", "Checks one preset. Returns ok, or the list of failures with the valid choices.", presetProps, presetRequired},
	{"submit_preset", "Hands one or two presets that valid_preset accepted to the next step. Call it once, at the end.",
		map[string]any{"presets": map[string]any{"type": "array", "description": "One preset, or two when one sentence needs two rules.",
			"items": map[string]any{"type": "object", "properties": presetProps, "required": presetRequired, "additionalProperties": false}}},
		[]string{"presets"}},
}

// promptHash is stored with each conversation (prompt_hash). A deploy that
// changes the prompt or a tool makes Claude refuse the open conversations'
// history, so a conversation with another hash is closed instead.
var promptHash = hashOf(systemPrompt, toolDefs)

// hashOf is 64 hex characters. encoding/json sorts map keys, so the same
// prompt and tools always give the same hash.
func hashOf(system string, tools []ToolDef) string {
	sum := sha256.Sum256([]byte(mustJSON(struct {
		System string
		Tools  []ToolDef
	}{system, tools})))
	return hex.EncodeToString(sum[:])
}
