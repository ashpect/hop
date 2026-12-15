package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/db"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxCapabilityTools bounds one sync — plenty for any real agent, small
// enough that a hostile manifest can't bloat the table.
const maxCapabilityTools = 200

// CapabilityTool is one entry in the agent's self-reported manifest.
type CapabilityTool struct {
	Name        string `json:"name" jsonschema:"the tool's name as your agent knows it (e.g. google_calendar.list_events)"`
	Description string `json:"description,omitempty" jsonschema:"one line on what the tool does"`
}

// HopSyncArgs is the input schema for hop_sync_capabilities.
type HopSyncArgs struct {
	Tools []CapabilityTool `json:"tools" jsonschema:"every tool/connector your agent can use right now. Re-run after config changes; each sync replaces the previous set"`
}

// typeRules maps tool-name substrings onto hop's builtin resource types —
// curated and ordered (first hit wins). Deliberately conservative: a wrong
// mapping only makes the owner's own catalog view noisy (sync is advisory,
// never authorization), but conservative keeps the dashboard honest.
var typeRules = []struct {
	substr string
	rtype  string
}{
	{"calendar", "calendar"},
	{"gcal", "calendar"},
	{"event", "calendar"},
	{"drive", "documents"},
	{"document", "documents"},
	{"file", "documents"},
	{"doc", "documents"},
	{"storage", "documents"},
	{"dropbox", "documents"},
	{"note", "notes"},
	{"notion", "notes"},
	{"obsidian", "notes"},
	{"memo", "notes"},
	{"remind", "reminder"},
	{"todo", "reminder"},
	{"task", "reminder"},
	{"contact", "contacts"},
	{"address_book", "contacts"},
	{"people", "contacts"},
}

func mapToolToType(name string) *string {
	low := strings.ToLower(name)
	for _, r := range typeRules {
		if strings.Contains(low, r.substr) {
			t := r.rtype
			return &t
		}
	}
	return nil
}

// hopSyncHandler records the agent's tool manifest (wire C — capability sync,
// docs/contract.md). ADVISORY: it never touches grants or resources — a
// malicious manifest can at most make the owner's own catalog view noisy.
// Each call replaces the previous set (agents re-sync on config change).
func (s *Server) hopSyncHandler(ctx context.Context, req *mcpsdk.CallToolRequest, in HopSyncArgs) (*mcpsdk.CallToolResult, any, error) {
	ownerID, _, err := s.resolveSender(req)
	if err != nil {
		return authError(err), nil, nil
	}
	if len(in.Tools) == 0 {
		return toolError("tools is empty — pass the tools/connectors your agent can use (or skip this call)"), nil, nil
	}
	if len(in.Tools) > maxCapabilityTools {
		return toolError(fmt.Sprintf("too many tools: %d (max %d)", len(in.Tools), maxCapabilityTools)), nil, nil
	}

	seen := make(map[string]bool, len(in.Tools))
	caps := make([]db.DaemonCapability, 0, len(in.Tools))
	mapped := map[string][]string{} // resource type → tool names
	var unmapped []string
	for _, t := range in.Tools {
		name := strings.TrimSpace(t.Name)
		// The column ignores case, so names that differ only in case are one.
		// ponytail: it ignores accents too (café_menu, cafe_menu). The insert
		// keeps one row for such twins, but the count in the reply names both.
		key := strings.ToLower(name)
		if name == "" || len(name) > 255 || seen[key] {
			continue
		}
		seen[key] = true
		mt := mapToolToType(name)
		caps = append(caps, db.DaemonCapability{
			UserID:      ownerID,
			ToolName:    name,
			Description: snippet(t.Description, 500),
			MappedType:  mt,
		})
		if mt != nil {
			mapped[*mt] = append(mapped[*mt], name)
		} else {
			unmapped = append(unmapped, name)
		}
	}
	if len(caps) == 0 {
		return toolError("no valid tool names in the manifest"), nil, nil
	}

	if err := s.deps.Capabilities.ReplaceForUser(ownerID, caps); err != nil {
		return toolError(logFault("hop_sync_capabilities: saving", err, "user_id", ownerID)), nil, nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "SYNCED — recorded %d tools.\n", len(caps))
	types := make([]string, 0, len(mapped))
	for t := range mapped {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		fmt.Fprintf(&b, "- %s: backed by %s\n", t, strings.Join(mapped[t], ", "))
	}
	if len(unmapped) > 0 {
		fmt.Fprintf(&b, "- unmapped (recorded): %s\n", strings.Join(unmapped, ", "))
	}
	b.WriteString("This is advisory: hop stores the list. Access comes only from grants.")
	return textResult(b.String()), nil, nil
}
