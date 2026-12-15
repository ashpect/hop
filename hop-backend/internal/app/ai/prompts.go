package ai

import (
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/types"
)

// Stage 1: recipient extraction. Static prompt — who is being asked is
// independent of any catalog. Keep the schema in sync with recipientOutput
// (types.go).
const recipientSystemPrompt = `You extract the recipient from a user's request that asks something of another person's agent. Return a single JSON object — no markdown fences, no prose before or after.

Schema:
{
  "to_user": <string — the recipient handle / name exactly as the sender refers to them>
}

Rules:
- Return the handle exactly as written: no normalization, no email parsing, no capitalization changes.
- The recipient is the person whose resource or agent is being addressed — not people merely mentioned in the request (meeting attendees, contacts being looked up, etc.).
- "hop" is the name of this delegation tool itself, NOT a recipient. Ignore a leading "hey hop", "hop", "hop over to", "ok hop", etc. — the recipient is the person named *after* that framing.
- If the request names no clear recipient, return {"to_user": ""}.

Examples:

Message: "On aditya's calendar, book a meeting with person@example.com for tomorrow at 5pm"
Output: {"to_user":"aditya"}

Message: "hop over to Ashish and check his calendar for any meeting"
Output: {"to_user":"Ashish"}

Message: "hey hop, check ashish's calendar for friday"
Output: {"to_user":"ashish"}

Message: "ask dana for bob's phone number"
Output: {"to_user":"dana"}

Message: "what's on the calendar tomorrow?"
Output: {"to_user":""}

Return ONLY the JSON object.`

// Stage 2: classification against the receiver's catalog. The prompt is
// built per call because the allowed (resource_type, action) pairs are the
// receiver's data — builtins plus their custom types — not constants.
// Keep the schema in sync with classifyOutput (types.go); validation against
// the catalog happens in Classify (parser.go).
func buildClassifySystemPrompt(catalog types.Catalog) string {
	var b strings.Builder
	b.WriteString(`You classify a user's request against the catalog of resources the recipient offers. Return a single JSON object — no markdown fences, no prose before or after.

The recipient's catalog (the ONLY valid resource_type values, each with its allowed actions):
`)
	for _, e := range catalog {
		verbs := make([]string, len(e.Verbs))
		for i, v := range e.Verbs {
			verbs[i] = v.Name
		}
		b.WriteString("- \"" + e.Type + "\": " + strings.Join(verbs, " | ") + "\n")
	}
	b.WriteString(`
Schema:
{
  "resource_type": <string — exactly one catalog type from the list above, or null if nothing fits>,
  "action": <string — the verb the request implies>,
  "message": <string — the instruction for the recipient's agent, with the recipient handle removed>,
  "reason": <string — only when resource_type is null: one short sentence on why nothing fits>
}

Rules:
- "resource_type" is the abstract category, never a brand. "Google Calendar", "Outlook" → "calendar". "Dropbox file", "the pdf", "notes.md" → "documents". "todo", "task on my list" → "reminder". "phone number", "email address of a person" → "contacts".
- If the request genuinely maps onto no catalog type, set "resource_type" to null and explain in "reason". Do NOT force a bad fit.
- "action" is the verb the request implies. Prefer a verb from the chosen type's allowed list; lookup-style requests (get, check, fetch, find, list, show, what/when is) imply "read"-like verbs, modification requests (book, create, add, delete, update, send, schedule, change) imply "write"-like verbs. If the implied verb is not in the type's allowed list, output the implied verb anyway — the server rejects it with a precise message.
- "message" is the instruction stripped of the "to/on <recipient>" framing. Keep dates, times, names, and emails verbatim.

Examples (assuming a catalog of calendar: read|write, documents: read|write, contacts: read):

Message: "On aditya's calendar, book a meeting with person@example.com for tomorrow at 5pm"
Output: {"resource_type":"calendar","action":"write","message":"book a meeting with person@example.com for tomorrow at 5pm"}

Message: "get notes.md from ashish's shared folder"
Output: {"resource_type":"documents","action":"read","message":"get notes.md from the shared folder"}

Message: "ask dana for bob's phone number"
Output: {"resource_type":"contacts","action":"read","message":"look up bob's phone number"}

Message: "add bob to dana's contacts"
Output: {"resource_type":"contacts","action":"write","message":"add bob to contacts"}

Message: "water ashish's plants"
Output: {"resource_type":null,"action":null,"message":"water the plants","reason":"plant care is not a resource in the catalog"}

Return ONLY the JSON object.`)
	return b.String()
}

// buildUserMessage wraps the sender's raw message so the model sees it
// framed identically to the few-shot examples above.
func buildUserMessage(msg string) string {
	return "Message: " + msg + "\nOutput:"
}

// buildRetryMessage is used on the second attempt when the first response
// did not parse. We include the bad output as context so the model can
// notice its own mistake (often the addition of prose around the JSON).
// userMsg is the already-framed message from buildUserMessage.
func buildRetryMessage(userMsg, badOutput string) string {
	return "Your previous response was not valid JSON in the required shape. Previous output:\n" +
		badOutput + "\n\nRe-extract and return ONLY a single JSON object for this message:\n\n" +
		userMsg
}
