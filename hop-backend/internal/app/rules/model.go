package rules

import "context"

// Model is the rule conversation's port onto Claude (12-rule-flow.md, "The
// Claude node"). internal/app/llm implements it with the Claude API, the
// only package that imports a vendor SDK; tests use a fake. No SDK type
// crosses it: a history entry is the SDK's JSON for one message, appended
// unchanged and never edited.
type Model interface {
	// Call sends the system prompt, the tools and the history to Claude once.
	// The caller sets the call's time limit on ctx.
	Call(ctx context.Context, req ModelRequest) (ModelReply, error)
	// UserMessage returns the SDK's JSON for one user message made of blocks.
	UserMessage(blocks []UserBlock) (string, error)
}

// ModelRequest is one call. System and Tools are the same bytes for a whole
// conversation: prompt_hash is taken over them.
type ModelRequest struct {
	System  string
	Tools   []ToolDef
	History []string // oldest first, one SDK-JSON document per message
}

// ToolDef is one tool. The model sends it strict, with additionalProperties
// false, so the arguments always match the schema.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Properties  map[string]any `json:"properties"`
	Required    []string       `json:"required"`
}

// UserBlock is a text block, or, with ToolUseID set, that tool call's result.
type UserBlock struct {
	Text      string
	ToolUseID string
	IsError   bool
}

// ModelReply is Claude's next message.
type ModelReply struct {
	Message    string     // the reply as SDK JSON (resp.ToParam()), thinking blocks included
	StopReason string     // end_turn | tool_use | refusal | max_tokens | ...
	Text       string     // the text blocks, joined
	ToolCalls  []ToolCall // in the reply's order
	Usage      Usage
	Model      string // the model that answered, as the API names it: for the trace and the log
}

// ToolCall is one tool use. Input is the tool's JSON arguments.
type ToolCall struct{ ID, Name, Input string }

// Usage is a call's token counts.
type Usage struct{ InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64 }
