// Package ai hosts hop's Parser: a small module that turns a sender's
// free-form natural-language request into typed intent in two stages —
// recipient extraction, then classification against the *receiver's*
// resource catalog (builtins + their custom types).
//
// The LLM is reached through the Sampler port so the parser stays free of
// any vendor SDK — the Anthropic-backed implementation lives in
// internal/app/llm; tests provide a fake. (The original design sampled the
// sender's own LLM via MCP sampling; the spec deprecated it and mainstream
// clients never shipped it, so sampling is server-side now.)
package ai

import "context"

// Sampler is the parser's port onto an LLM.
// The llm package provides the server-side Anthropic implementation; tests
// provide a fake.
type Sampler interface {
	Sample(ctx context.Context, req SampleRequest) (string, error)
}

// SampleRequest is the minimum surface the parser needs from the sampler.
// We intentionally do not expose temperature, model preferences, or stop
// sequences: the parser is opinionated about the shape it wants and pushes
// model choice down to the sampler implementation.
type SampleRequest struct {
	SystemPrompt string
	UserMessage  string
	MaxTokens    int
}

// recipientOutput is the raw JSON shape stage 1 asks the LLM to produce.
// Keep in sync with recipientSystemPrompt (prompts.go).
type recipientOutput struct {
	ToUser string `json:"to_user"`
}

// classifyOutput is the raw JSON shape stage 2 asks the LLM to produce.
// resource_type/action arrive as "" when the model returned null (nothing in
// the catalog fits); Classify converts that into *NotInCatalogError. Keep in
// sync with buildClassifySystemPrompt (prompts.go).
type classifyOutput struct {
	ResourceType string `json:"resource_type"`
	Action       string `json:"action"`
	Message      string `json:"message"`
	Reason       string `json:"reason"`
}
