// Package llm holds concrete LLM-provider implementations of the ai.Sampler
// and rules.Model ports. Keeping vendor SDKs out of internal/app/ai and
// internal/app/rules means both can be tested and reasoned about without any
// network or SDK surface; only this package depends on a specific provider.
package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/conscience-ai/netlayer/internal/app/ai"
)

// DefaultModel is the model id used when NewAnthropicSampler is constructed
// with an empty model string. Kept here as a single source of truth so a
// future model rev only touches this constant.
const DefaultModel = "claude-haiku-4-5"

// AnthropicSampler is an ai.Sampler backed by the Anthropic Messages API.
//
// It replaces the deprecated MCP-sampling adapter (no mainstream MCP client
// implements `sampling/createMessage`, and the spec deprecated the feature as
// of protocol version 2026-07-28). The hop server now performs the parser's
// LLM call itself using its own API key.
//
// Drop-in replacement for mcp.sessionSampler: same ai.Sampler interface,
// same contract (single-turn, returns the first text block as a string).
type AnthropicSampler struct {
	client anthropic.Client
	model  string
}

// NewAnthropicSampler constructs a sampler with the given API key and model.
// If model is empty, defaults to DefaultModel. apiKey is not validated here;
// auth errors surface from the first Sample call.
func NewAnthropicSampler(apiKey, model string) *AnthropicSampler {
	if model == "" {
		model = DefaultModel
	}
	return &AnthropicSampler{
		client: anthropic.NewClient(option.WithAPIKey(apiKey)),
		model:  model,
	}
}

// Sample implements ai.Sampler. Maps SampleRequest{SystemPrompt, UserMessage,
// MaxTokens} onto a single-turn Messages call and returns the first text
// block. Returns a wrapped error on transport / API failure or on missing /
// empty text content.
func (a *AnthropicSampler) Sample(ctx context.Context, req ai.SampleRequest) (string, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 512
	}

	// Raw LLM in/out at debug level — slog's Enabled check makes this free
	// when LOG_LEVEL is above debug. The system prompt is logged by size
	// only: the classify prompt embeds a whole catalog.
	slog.Debug("llm request",
		"model", a.model, "system_bytes", len(req.SystemPrompt),
		"max_tokens", maxTokens, "user_message", req.UserMessage)

	msg, err := a.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(a.model),
		MaxTokens: int64(maxTokens),
		System: []anthropic.TextBlockParam{
			{Text: req.SystemPrompt},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(req.UserMessage)),
		},
	})
	if err != nil {
		return "", fmt.Errorf("llm.AnthropicSampler.Sample: %w", err)
	}
	if len(msg.Content) == 0 {
		return "", errors.New("llm.AnthropicSampler.Sample: response had no content blocks")
	}
	for _, block := range msg.Content {
		if block.Type == "text" && block.Text != "" {
			slog.Debug("llm response", "raw", block.Text)
			return block.Text, nil
		}
	}
	return "", errors.New("llm.AnthropicSampler.Sample: no text block in response")
}
