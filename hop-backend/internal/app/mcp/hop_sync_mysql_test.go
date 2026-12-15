package mcp

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// hop_sync_capabilities saves a manifest whose long description is cut in the
// middle of a character, or whose tool names differ only in case or only by
// an accent, instead of failing whole. Runs on pathEnv, so it needs TEST_DSN.
func TestSyncCapabilitiesSavesCutDescriptionsAndCaseTwins(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tools  []CapabilityTool
		stored int
	}{
		// 499 ASCII bytes, then an em dash on bytes 499 to 501: the 500-byte cut splits it.
		{"a character across byte 500", []CapabilityTool{
			{Name: "calendar_list", Description: strings.Repeat("a", 499) + "— and more after the cut"},
			{Name: "notes_read", Description: "short"},
		}, 2},
		{"names that differ only in case", []CapabilityTool{
			{Name: "Search", Description: "search the web"},
			{Name: "search", Description: "search the notes"},
		}, 1},
		{"names that differ only by an accent", []CapabilityTool{
			{Name: "café_menu", Description: "x"},
			{Name: "cafe_menu", Description: "y"},
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newPathEnv(t, false, false)
			database, err := db.InitDB(os.Getenv("TEST_DSN"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { database.Close() })
			e.deps.Capabilities = repository.NewCapabilityRepository(database)
			// Registered after addPerson, so it runs before the user is deleted.
			t.Cleanup(func() { e.conn.Exec(`DELETE FROM daemon_capabilities WHERE user_id = ?`, e.sender.id) })

			res, _, err := (&Server{deps: e.deps}).hopSyncHandler(context.Background(), e.request(), HopSyncArgs{Tools: tc.tools})
			if err != nil {
				t.Fatal(err)
			}
			if n := e.count(`SELECT COUNT(*) FROM daemon_capabilities WHERE user_id = ?`, e.sender.id); res.IsError || n != tc.stored {
				t.Errorf("reply %q, %d stored; want %d saved", text(res), n, tc.stored)
			}
		})
	}
}
