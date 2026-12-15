package llm

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/conscience-ai/netlayer/internal/app/rules"
)

// AnthropicRuleModel is the rule conversation's Claude node behind
// rules.Model: one call with tools, with the settings of 12-rule-flow.md,
// "The Claude node". It keeps nothing between calls: the whole history comes
// with each one, so it is safe for many owners at once.
type AnthropicRuleModel struct {
	client anthropic.Client
	model  string
}

// NewAnthropicRuleModel builds the node on the server's key and RULES_MODEL
// (config gives claude-haiku-5-5 when it is unset). The SDK retries
// connection errors, 408, 409, 429 and 5xx twice, and never a timeout.
func NewAnthropicRuleModel(apiKey, model string) *AnthropicRuleModel {
	return &AnthropicRuleModel{client: anthropic.NewClient(option.WithAPIKey(apiKey)), model: model}
}

// Call sends the system prompt, the tools and the history to Claude once. It
// ends when ctx does: the flow gives every call 30 seconds. The stop reason
// is the flow's to judge.
func (a *AnthropicRuleModel) Call(ctx context.Context, req rules.ModelRequest) (rules.ModelReply, error) {
	params, err := a.params(req)
	if err != nil {
		return rules.ModelReply{}, err
	}
	resp, err := a.client.Messages.New(ctx, params)
	if err != nil {
		return rules.ModelReply{}, fmt.Errorf("llm.AnthropicRuleModel.Call: %w", err)
	}
	out := rules.ModelReply{Model: string(resp.Model), StopReason: string(resp.StopReason), Usage: rules.Usage{
		InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens,
		CacheReadTokens: resp.Usage.CacheReadInputTokens, CacheWriteTokens: resp.Usage.CacheCreationInputTokens,
	}}
	for _, b := range resp.Content {
		switch v := b.AsAny().(type) {
		case nil: // a block type this SDK does not know: ToParam would panic on it
			return rules.ModelReply{}, fmt.Errorf("llm.AnthropicRuleModel.Call: unknown content block %q", b.Type)
		case anthropic.TextBlock:
			out.Text += v.Text
		case anthropic.ToolUseBlock:
			out.ToolCalls = append(out.ToolCalls, rules.ToolCall{ID: v.ID, Name: v.Name, Input: string(v.Input)})
		}
	}
	// The reply joins the history in the SDK's own form, thinking blocks
	// included even with empty text: Claude checks them on later calls.
	msg, err := json.Marshal(resp.ToParam())
	if err != nil {
		return rules.ModelReply{}, fmt.Errorf("llm.AnthropicRuleModel.Call: %w", err)
	}
	out.Message = string(msg)
	return out, nil
}

// params is the whole request; between two calls of a conversation only the
// history grows. Thinking is left unset (adaptive, on by default on Haiku
// 5.5), and so are temperature and the other sampling settings, which this
// model refuses.
func (a *AnthropicRuleModel) params(req rules.ModelRequest) (anthropic.MessageNewParams, error) {
	history := make([]anthropic.MessageParam, len(req.History))
	for i, m := range req.History {
		if err := json.Unmarshal([]byte(m), &history[i]); err != nil {
			return anthropic.MessageNewParams{}, fmt.Errorf("llm.AnthropicRuleModel.Call: history message %d: %w", i, err)
		}
	}
	// Strict tools: the arguments always match the schema. These bytes are
	// part of what Claude saw, outside prompt_hash: change them only together
	// with the prompt, so open conversations are closed.
	tools := make([]anthropic.ToolUnionParam, len(req.Tools))
	for i, d := range req.Tools {
		tools[i] = anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
			Name:        d.Name,
			Description: anthropic.String(d.Description),
			Strict:      anthropic.Bool(true),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: d.Properties, Required: d.Required,
				ExtraFields: map[string]any{"additionalProperties": false}},
		}}
	}
	return anthropic.MessageNewParams{
		Model:     anthropic.Model(a.model),
		MaxTokens: 4096, // room for thinking and a short reply
		// The marker on the system prompt caches the tools and the prompt for
		// every conversation; the top-level one caches the history between
		// the calls of one turn.
		System:       []anthropic.TextBlockParam{{Text: req.System, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
		Messages:     history,
		Tools:        tools,
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
	}, nil
}

// UserMessage is the SDK's JSON for one user message: the owner's words, a
// Hop note, or every tool result of one reply, in the order of the calls.
func (a *AnthropicRuleModel) UserMessage(blocks []rules.UserBlock) (string, error) {
	content := make([]anthropic.ContentBlockParamUnion, len(blocks))
	for i, b := range blocks {
		content[i] = anthropic.NewTextBlock(b.Text)
		if b.ToolUseID != "" {
			content[i] = anthropic.NewToolResultBlock(b.ToolUseID, b.Text, b.IsError)
		}
	}
	msg, err := json.Marshal(anthropic.NewUserMessage(content...))
	if err != nil {
		return "", fmt.Errorf("llm.AnthropicRuleModel.UserMessage: %w", err)
	}
	return string(msg), nil
}
