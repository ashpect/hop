// Package connectors embeds the per-agent connect guides (docs/contract.md)
// served at GET /connect/{agent}.md. Each guide is written FOR the
// connecting agent to execute: add hop's MCP server, enable its own trigger,
// then call hop_setup + hop_sync_capabilities. The {{BROKER_URL}} placeholder
// is substituted with config.PublicBaseURL at serve time; the user's hop_ key
// is never in these files — the dashboard's paste-prompt carries it.
package connectors

import (
	"embed"
	"strings"
)

//go:embed openclaw.md hermes.md claude-code.md
var packs embed.FS

// Get returns the connect guide for one agent slug ("openclaw", "hermes",
// "claude-code"), with {{BROKER_URL}} substituted. ok=false for unknown slugs
// (the caller 404s — the slug is user input).
func Get(agent, brokerURL string) (string, bool) {
	b, err := packs.ReadFile(agent + ".md")
	if err != nil {
		return "", false
	}
	return strings.ReplaceAll(string(b), "{{BROKER_URL}}", brokerURL), true
}

// List returns the known agent slugs (for the index response).
func List() []string {
	return []string{"openclaw", "hermes", "claude-code"}
}
