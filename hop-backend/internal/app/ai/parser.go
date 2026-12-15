package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/types"
)

// Max tokens per stage. Stage 1 returns one tiny JSON object; stage 2 also
// carries the cleaned instruction text, so it gets more room. Some samplers
// reject MaxTokens==0, so both are set explicitly.
const (
	recipientMaxTokens = 128
	classifyMaxTokens  = 512
)

// ErrNoRecipient is returned by ExtractRecipient when the message names no
// recipient at all ("what's on the calendar?" — whose?). hop_send maps it to
// an invalid hop with a clear message back to the sender.
var ErrNoRecipient = errors.New("no recipient in message")

// NotInCatalogError is returned by Classify when the request doesn't map
// onto the receiver's catalog — either no resource type fits at all, or the
// type exists but doesn't offer the implied verb (e.g. contacts/write).
// hop_send maps it to an invalid hop ("no resource of this type").
type NotInCatalogError struct {
	ResourceType string // what the model thought, "" if nothing fit
	Action       string // the implied verb, "" when the type itself didn't fit
	Reason       string // the model's own explanation
}

func (e *NotInCatalogError) Error() string {
	switch {
	case e.ResourceType == "":
		if e.Reason != "" {
			return "no catalog resource fits the request: " + e.Reason
		}
		return "no catalog resource fits the request"
	case e.Action != "":
		return fmt.Sprintf("resource %q does not offer action %q", e.ResourceType, e.Action)
	default:
		return fmt.Sprintf("resource %q is not in the receiver's catalog", e.ResourceType)
	}
}

// Classification is the result of stage 2: the canonical catalog entry/verb
// the message maps onto (IDs included, so the grant check needs no further
// lookups) and the cleaned instruction for the receiver's agent.
type Classification struct {
	Entry   types.CatalogEntry
	Verb    types.CatalogVerb
	Message string
}

// Parser turns a sender's free-form message into typed intent in two stages:
//
//  1. ExtractRecipient — pull the recipient handle out of the message, so
//     the caller can resolve who is being asked.
//  2. Classify — with the *receiver's* catalog loaded, map the message onto
//     one (resource type, verb) pair from that catalog.
//
// The split exists because the allowed enums are per-receiver data, not
// constants: we must know who is being asked before we know what can be
// asked of them. The Parser stays pure — no DB, no vendor SDK; the catalog
// arrives as an argument and the LLM through the Sampler port.
//
// Parser is stateless; New() returns a value safe for concurrent use.
type Parser struct{}

// New returns a fresh Parser.
func New() *Parser { return &Parser{} }

// ExtractRecipient runs stage 1: one sample (plus one retry on bad JSON)
// that extracts the recipient handle exactly as the sender wrote it.
// Returns ErrNoRecipient when the message names nobody.
func (p *Parser) ExtractRecipient(ctx context.Context, s Sampler, msg string) (string, error) {
	if s == nil {
		return "", errors.New("ai.Parser.ExtractRecipient: sampler is nil")
	}
	if strings.TrimSpace(msg) == "" {
		return "", errors.New("ai.Parser.ExtractRecipient: message is empty")
	}

	var out recipientOutput
	if err := p.sampleJSON(ctx, s, recipientSystemPrompt, buildUserMessage(msg), recipientMaxTokens, &out); err != nil {
		return "", fmt.Errorf("ai.Parser.ExtractRecipient: %w", err)
	}

	handle := strings.TrimSpace(out.ToUser)
	if handle == "" {
		return "", fmt.Errorf("ai.Parser.ExtractRecipient: %w", ErrNoRecipient)
	}
	return handle, nil
}

// Classify runs stage 2: one sample (plus one retry on bad JSON) that maps
// the message onto the receiver's catalog. The returned Classification
// carries the catalog's canonical casing and IDs. Returns *NotInCatalogError
// when the request doesn't fit the catalog — that is an answer, not a
// failure: the hop is invalid.
func (p *Parser) Classify(ctx context.Context, s Sampler, msg string, catalog types.Catalog) (*Classification, error) {
	if s == nil {
		return nil, errors.New("ai.Parser.Classify: sampler is nil")
	}
	if strings.TrimSpace(msg) == "" {
		return nil, errors.New("ai.Parser.Classify: message is empty")
	}
	if len(catalog) == 0 {
		return nil, errors.New("ai.Parser.Classify: catalog is empty")
	}

	var out classifyOutput
	if err := p.sampleJSON(ctx, s, buildClassifySystemPrompt(catalog), buildUserMessage(msg), classifyMaxTokens, &out); err != nil {
		return nil, fmt.Errorf("ai.Parser.Classify: %w", err)
	}

	resourceType := strings.TrimSpace(out.ResourceType)
	action := strings.TrimSpace(out.Action)
	if resourceType == "" {
		return nil, fmt.Errorf("ai.Parser.Classify: %w",
			&NotInCatalogError{Reason: strings.TrimSpace(out.Reason)})
	}
	entry := catalog.FindType(resourceType)
	if entry == nil {
		return nil, fmt.Errorf("ai.Parser.Classify: %w",
			&NotInCatalogError{ResourceType: resourceType, Reason: strings.TrimSpace(out.Reason)})
	}
	verb := entry.FindVerb(action)
	if verb == nil {
		return nil, fmt.Errorf("ai.Parser.Classify: %w",
			&NotInCatalogError{ResourceType: entry.Type, Action: action})
	}

	message := strings.TrimSpace(out.Message)
	if message == "" {
		// The cleaned instruction is a nicety; never fail the hop over it.
		message = strings.TrimSpace(msg)
	}

	return &Classification{Entry: *entry, Verb: *verb, Message: message}, nil
}

// sampleJSON runs one sample and one retry-on-bad-JSON against the given
// prompts, decoding the response into v.
func (p *Parser) sampleJSON(ctx context.Context, s Sampler, system, user string, maxTokens int, v any) error {
	raw, err := s.Sample(ctx, SampleRequest{
		SystemPrompt: system,
		UserMessage:  user,
		MaxTokens:    maxTokens,
	})
	if err != nil {
		return fmt.Errorf("sampler: %w", err)
	}

	if parseErr := parseJSON(raw, v); parseErr != nil {
		retryRaw, retryErr := s.Sample(ctx, SampleRequest{
			SystemPrompt: system,
			UserMessage:  buildRetryMessage(user, raw),
			MaxTokens:    maxTokens,
		})
		if retryErr != nil {
			return fmt.Errorf("sampler retry: %w", retryErr)
		}
		if parseErr = parseJSON(retryRaw, v); parseErr != nil {
			return fmt.Errorf("parse retry: %w (raw=%q)", parseErr, truncate(retryRaw, 200))
		}
	}
	return nil
}

// parseJSON is lenient: it strips ```json fences if the model added them,
// and if the whole string still doesn't parse it extracts the first {…}
// substring as a last-ditch fallback.
func parseJSON(s string, v any) error {
	s = stripFences(strings.TrimSpace(s))

	if err := json.Unmarshal([]byte(s), v); err == nil {
		return nil
	}

	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(s[start:end+1]), v); err == nil {
			return nil
		}
	}

	return fmt.Errorf("not valid JSON: %q", truncate(s, 200))
}

func stripFences(s string) string {
	switch {
	case strings.HasPrefix(s, "```json"):
		s = strings.TrimPrefix(s, "```json")
	case strings.HasPrefix(s, "```"):
		s = strings.TrimPrefix(s, "```")
	}
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
