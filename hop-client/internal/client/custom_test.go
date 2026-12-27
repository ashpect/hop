package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// calendarDraft is the contract's worked example 1 (2.2).
const calendarDraft = `{
  "name": "Calendar",
  "server": {"kind": "connector"},
  "actions": [
    {
      "name": "find a free slot",
      "prompt": "Find the free times on the day asked that are at least as long as the length asked. Give back only the start and the end of each free time, as YYYY-MM-DDTHH:MM to YYYY-MM-DDTHH:MM, one per line. Never give back titles, people or places.",
      "changes": false,
      "tool": "mcp__claude_ai_Google_Calendar__suggest_time",
      "params": [
        {"name": "day", "type": "date", "days_back": 0, "days_ahead": 60},
        {"name": "length", "type": "one_of", "choices": ["15", "30", "60"]}
      ],
      "arguments": {
        "attendeeEmails": ["maya@example.com"],
        "startTime": "{day}T00:00:00",
        "endTime": "{day+1}T00:00:00",
        "durationMinutes": "{length:number}",
        "preferences": {"pageSize": 8}
      },
      "fields": [{"name": "slots", "about": "a list of start and end times"}]
    }
  ]
}`

// printerDraft is the contract's worked example 2 (2.3): a url server.
const printerDraft = `{
  "name": "Office printer",
  "server": {"kind": "url", "url": "https://printer.example.com/mcp"},
  "actions": [
    {
      "name": "count pages left",
      "prompt": "Give back how many pages the tray asked can still print, as a whole number. Give back nothing else.",
      "changes": false,
      "tool": "paper_status",
      "params": [{"name": "tray", "type": "number", "least": 1, "most": 3}],
      "arguments": {"tray": "{tray:number}", "unit": "pages"},
      "fields": [{"name": "pages", "about": "a whole number"}]
    }
  ]
}`

func draftOf(t *testing.T, raw string) Draft {
	t.Helper()
	d, problem := decodeDraft(json.RawMessage(raw))
	if problem != "" {
		t.Fatal(problem)
	}
	return d
}

func ptr(f float64) *float64 { return &f }

func TestDraft_EachRefusal(t *testing.T) {
	frame := func(s string) string { return s }
	n1 := func(given string) string {
		return "this version of hop takes two kinds of MCP server: a claude.ai connector, named by its tools (mcp__claude_ai_<connector>__<tool>), " +
			"or a server that needs no sign in, at an https address or on this Mac (http://localhost:<port>). " + given + " is neither. Servers from your own Claude Code settings come later."
	}
	const f3 = "the url must be an https address of at most 500 characters, such as https://mcp.example.com/mcp, or a server on this Mac with its port, such as http://localhost:3000/mcp."
	const byName = ` If it is a claude.ai connector, give its name as the owner knows it in server.name, such as "Google Calendar".`
	cases := []struct {
		name   string
		change func(d *Draft)
		want   string
	}{
		{"does too long", func(d *Draft) { d.Actions[0].Does = strings.Repeat("é", 161) }, "does of find a free slot must be one line of at most 160 characters."},
		{"does of two lines", func(d *Draft) { d.Actions[0].Does = "a\nb" }, "does of find a free slot must be one line of at most 160 characters."},
		{"effect too long", func(d *Draft) { d.Actions[0].Changes, d.Actions[0].Effect = true, strings.Repeat("é", 101) }, "effect of find a free slot must be one line of at most 100 characters."},
		{"effect of two lines", func(d *Draft) { d.Actions[0].Changes, d.Actions[0].Effect = true, "a\nb" }, "effect of find a free slot must be one line of at most 100 characters."},
		{"effect without changes", func(d *Draft) { d.Actions[0].Effect = "put events in your calendar" },
			"find a free slot changes nothing, so it has no effect. Leave effect out, or set changes to true."},
		{"a question with params", func(d *Draft) { d.Actions[0].Question, d.Actions[0].Fields = true, nil },
			"find a free slot takes a question and gives text back, so its params are [] and it has no fields."},
		{"a question with fields", func(d *Draft) { d.Actions[0].Question, d.Actions[0].Params = true, []DraftParam{} },
			"find a free slot takes a question and gives text back, so its params are [] and it has no fields."},
		{"a server name for a url", func(d *Draft) {
			d.Server = DraftServer{Kind: "url", URL: "https://mcp.example.com/mcp", Name: "Calendar"}
		}, "give a server name for kind connector only."},
		{"the owner's value, which only hop's own drafts have", func(d *Draft) {
			d.Actions[0].Arguments = json.RawMessage(`{"a": "{owner}", "b": "{day}{length}"}`)
		}, "in the arguments of find a free slot, {owner} names no param. Its params are day and length."},
		{"F1 empty", func(d *Draft) { d.Name = "" }, `the name must be 1 to 60 characters, with no "/".`},
		{"F1 slash", func(d *Draft) { d.Name = "a/b" }, `the name must be 1 to 60 characters, with no "/".`},
		{"F1 long", func(d *Draft) { d.Name = strings.Repeat("é", 61) }, `the name must be 1 to 60 characters, with no "/".`},
		{"F1 control", func(d *Draft) { d.Name = "Cal\x07endar" }, `the name must be 1 to 60 characters, with no "/".`},
		{"N1 kind", func(d *Draft) { d.Server.Kind = "stdio" }, n1(`The kind "stdio"`)},
		{"F3", func(d *Draft) { d.Server = DraftServer{Kind: "url", URL: "http://example.com/mcp"} }, f3},
		{"F3 no url", func(d *Draft) { d.Server = DraftServer{Kind: "url"} }, f3},
		{"F4", func(d *Draft) { d.Server.URL = "https://mcp.example.com/mcp" }, "give a url for kind url only."},
		{"F5 none", func(d *Draft) { d.Actions = nil }, "a resource has 1 to 8 actions."},
		{"F5 nine", func(d *Draft) {
			for i := 0; i < 8; i++ {
				a := d.Actions[0]
				a.Name = fmt.Sprintf("action %c", 'a'+i)
				d.Actions = append(d.Actions, a)
			}
		}, "a resource has 1 to 8 actions."},
		{"F6", func(d *Draft) { d.Actions[0].Name = "Find" }, `the action name "Find" must be 1 to 64 characters of a-z, 0-9, spaces, ' and -, starting with a letter.`},
		{"F6 two spaces", func(d *Draft) { d.Actions[0].Name = "find  it" }, `the action name "find  it" must be 1 to 64 characters of a-z, 0-9, spaces, ' and -, starting with a letter.`},
		{"F7", func(d *Draft) { d.Actions = append(d.Actions, d.Actions[0]) }, `the action name "find a free slot" is used twice.`},
		{"F8", func(d *Draft) { d.Actions[0].Prompt = "" }, "the prompt of find a free slot must be 1 to 2000 characters."},
		{"F8 control", func(d *Draft) { d.Actions[0].Prompt = "a\x00b" }, "the prompt of find a free slot must be 1 to 2000 characters."},
		{"F9", func(d *Draft) { d.Actions[0].Tool = "suggest_time" }, "the tool of find a free slot must be a tool's full name as you see it, such as mcp__claude_ai_Google_Calendar__suggest_time." + byName},
		{"N1 tool", func(d *Draft) { d.Actions[0].Tool = "mcp__github__create_issue" }, n1("mcp__github__create_issue") + byName},
		{"F11", func(d *Draft) {
			d.Server = DraftServer{Kind: "url", URL: "https://mcp.example.com/mcp"}
			d.Actions[0].Tool = "suggest time"
		}, "the tool of find a free slot must be the tool's own name as its server lists it, such as suggest_time."},
		{"F12", func(d *Draft) {
			a := d.Actions[0]
			a.Name, a.Tool = "find mail", "mcp__claude_ai_Gmail__search"
			d.Actions = append(d.Actions, a)
		}, "all actions of one resource use tools of one MCP server: find a free slot uses claude_ai_Google_Calendar and find mail uses claude_ai_Gmail."},
		{"F13", func(d *Draft) {
			for i := 0; i < 7; i++ {
				d.Actions[0].Params = append(d.Actions[0].Params, DraftParam{Name: fmt.Sprintf("p%d", i), Type: "number"})
			}
		}, "find a free slot has at most 8 params."},
		{"F14", func(d *Draft) { d.Actions[0].Params[0].Name = "Day" }, `the param "Day" of find a free slot must be 1 to 40 characters of a-z, 0-9 and _, used once.`},
		{"F14 twice", func(d *Draft) { d.Actions[0].Params[1].Name = "day" }, `the param "day" of find a free slot must be 1 to 40 characters of a-z, 0-9 and _, used once.`},
		{"F15", func(d *Draft) { d.Actions[0].Params[0].Type = "text" }, `the param "day" of find a free slot must be of type date, number or one_of. Free text is not taken: a value could carry instructions.`},
		{"F16", func(d *Draft) { d.Actions[0].Params[1].Choices = nil }, `the param "length" of find a free slot needs 1 to 20 choices, each 1 to 60 characters with no space at an end.`},
		{"F16 spaces", func(d *Draft) { d.Actions[0].Params[1].Choices = []string{" 15"} }, `the param "length" of find a free slot needs 1 to 20 choices, each 1 to 60 characters with no space at an end.`},
		{"F16 on a date", func(d *Draft) { d.Actions[0].Params[0].Choices = []string{"x"} }, `the param "day" of find a free slot has choices, and only a one_of has them.`},
		{"F17", func(d *Draft) { d.Actions[0].Params[1].Least = ptr(1) }, "days_back and days_ahead are for a date param, least and most for a number param."},
		{"F18", func(d *Draft) { d.Actions[0].Params[0].DaysAhead = ptr(4000) }, "days_back and days_ahead are whole numbers from 0 to 3650."},
		{"F18 part of a day", func(d *Draft) { d.Actions[0].Params[0].DaysBack = ptr(1.5) }, "days_back and days_ahead are whole numbers from 0 to 3650."},
		{"F19", func(d *Draft) {
			d.Actions[0].Params = append(d.Actions[0].Params, DraftParam{Name: "n", Type: "number", Least: ptr(5), Most: ptr(1)})
		}, "least must be a number not more than most."},
		{"F19 over the default most", func(d *Draft) {
			d.Actions[0].Params = append(d.Actions[0].Params, DraftParam{Name: "n", Type: "number", Least: ptr(2000000)})
		}, "least must be a number not more than most."},
		{"F20", func(d *Draft) { d.Actions[0].Fields = nil }, "find a free slot needs 1 to 12 fields, each with a name of 1 to 40 characters of a-z, 0-9 and _, used once, and an about of 1 to 100 characters."},
		{"F20 twice", func(d *Draft) { d.Actions[0].Fields = append(d.Actions[0].Fields, d.Actions[0].Fields[0]) },
			"find a free slot needs 1 to 12 fields, each with a name of 1 to 40 characters of a-z, 0-9 and _, used once, and an about of 1 to 100 characters."},
		{"F21", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`["{day}"]`) }, "the arguments of find a free slot must be a JSON object of at most 8192 bytes and 8 levels."},
		{"F21 big", func(d *Draft) {
			d.Actions[0].Arguments = json.RawMessage(`{"a": "` + strings.Repeat("x", 8200) + `", "b": "{day}{length}"}`)
		}, "the arguments of find a free slot must be a JSON object of at most 8192 bytes and 8 levels."},
		{"F21 big as sent, through &", func(d *Draft) { // one byte each, as the POST writes them and the server counts them
			d.Actions[0].Arguments = json.RawMessage(`{"a": "` + strings.Repeat("&", 8193) + `", "b": "{day}{length}"}`)
		}, "the arguments of find a free slot must be a JSON object of at most 8192 bytes and 8 levels."},
		{"F21 deep", func(d *Draft) {
			d.Actions[0].Arguments = json.RawMessage(`{"a":{"a":{"a":{"a":{"a":{"a":{"a":{"a":{"a": "{day}{length}"}}}}}}}}}`)
		}, "the arguments of find a free slot must be a JSON object of at most 8192 bytes and 8 levels."},
		{"F22", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "{day", "b": "{length}"}`) },
			`in the arguments of find a free slot, "{day" is not a placeholder. Write {name}, {name+N}, {name-N} or {name:number} with the name of one of its params (day and length), and {{ or }} for a brace.`},
		{"F22 stray close", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "{day}}", "b": "{length}"}`) },
			`in the arguments of find a free slot, "}" is not a placeholder. Write {name}, {name+N}, {name-N} or {name:number} with the name of one of its params (day and length), and {{ or }} for a brace.`},
		{"F23", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "{dayy}", "b": "{day}{length}"}`) },
			"in the arguments of find a free slot, {dayy} names no param. Its params are day and length."},
		{"F23 none", func(d *Draft) {
			d.Actions[0].Params = []DraftParam{}
			d.Actions[0].Arguments = json.RawMessage(`{"a": "{day}"}`)
		}, "in the arguments of find a free slot, {day} names no param. It has no params."},
		{"F24", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "{length+1}", "b": "{day}"}`) },
			"in the arguments of find a free slot, {length+1} shifts a param that is not a date, or by more than 366 days."},
		{"F24 far", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "{day+367}", "b": "{length}"}`) },
			"in the arguments of find a free slot, {day+367} shifts a param that is not a date, or by more than 366 days."},
		{"F25", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "{day:number}", "b": "{length}"}`) },
			"in the arguments of find a free slot, {day:number} is for a number param, or a one_of whose choices are all numbers, none past 9007199254740991."},
		{"F25 words", func(d *Draft) {
			d.Actions[0].Params[1].Choices = []string{"short", "long"}
		}, "in the arguments of find a free slot, {length:number} is for a number param, or a one_of whose choices are all numbers, none past 9007199254740991."},
		{"C3 fixed", func(d *Draft) {
			d.Actions[0].Arguments = json.RawMessage(`{"chat": [{"id": 9007199254740992}], "a": "{day}", "b": "{length}"}`)
		}, "in the arguments of find a free slot, a number is past 9007199254740991, and Claude Code would change its last digits. Write it in quotes if the tool takes text there."},
		{"C3 no float64", func(d *Draft) {
			d.Actions[0].Arguments = json.RawMessage(`{"n": -1e400, "a": "{day}", "b": "{length}"}`)
		}, "in the arguments of find a free slot, a number is past 9007199254740991, and Claude Code would change its last digits. Write it in quotes if the tool takes text there."},
		{"C3 choice", func(d *Draft) {
			d.Actions[0].Params[1].Choices = []string{"15", "9007199254740993"}
		}, "in the arguments of find a free slot, {length:number} is for a number param, or a one_of whose choices are all numbers, none past 9007199254740991."},
		{"C3 most", func(d *Draft) {
			most := 1e17
			d.Actions[0].Params[1] = DraftParam{Name: "length", Type: "number", Most: &most}
		}, "in the arguments of find a free slot, {length:number} is for a number param, or a one_of whose choices are all numbers, none past 9007199254740991."},
		{"F26", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "x{length:number}", "b": "{day}"}`) },
			`in the arguments of find a free slot, "{length:number}" must be the whole string.`},
		{"F27", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"{day}": "{length}"}`) },
			"in the arguments of find a free slot, placeholders go in values, not in names."},
		{"a url Claude Code would fill in", func(d *Draft) {
			d.Server, d.Actions[0].Tool = DraftServer{Kind: "url", URL: "https://mcp.example.com/${USER}/mcp"}, "suggest_time"
		}, "the url must be the address as it is: Claude Code would fill in ${...} from this Mac's environment."},
		{"hidden in the name", func(d *Draft) { d.Name = "Office\u200b" }, `the draft has a character nobody can see, U+200B, after "Office". Leave it out.`},
		{"hidden in an argument", func(d *Draft) {
			d.Actions[0].Arguments = json.RawMessage(`{"a": ["x \u202e y"], "b": "{day}{length}"}`)
		}, `the draft has a character nobody can see, U+202E, after "x ". Leave it out.`},
		{"hidden in a prompt", func(d *Draft) { d.Actions[0].Prompt = "Give back the free times.\U000e0049" },
			`the draft has a character nobody can see, U+E0049, after "back the free times.". Leave it out.`},
		{"hidden in a prompt, a selector", func(d *Draft) { d.Actions[0].Prompt = "Give back the free times.\U000e0101" },
			`the draft has a character nobody can see, U+E0101, after "back the free times.". Leave it out.`},
		{"hidden in an argument, a filler", func(d *Draft) {
			d.Actions[0].Arguments = json.RawMessage(`{"a": "x\u3164y", "b": "{day}{length}"}`)
		}, `the draft has a character nobody can see, U+3164, after "x". Leave it out.`},
		{"changes by its name", func(d *Draft) { d.Actions[0].Tool = "mcp__claude_ai_Google_Calendar__create_event" },
			"find a free slot calls mcp__claude_ai_Google_Calendar__create_event, which by its name changes something. Set changes to true, and say in effect what people the owner allows can do."},
		{"F28", func(d *Draft) { d.Actions[0].Arguments = json.RawMessage(`{"a": "{day}"}`) },
			"the param length of find a free slot is not used in its arguments. Every param must be used, or the asker's value would change nothing."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := draftOf(t, calendarDraft)
			c.change(&d)
			if got := checkDraft(&d); got != frame(c.want) {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
	for _, ok := range []string{calendarDraft, printerDraft} {
		if d := draftOf(t, ok); checkDraft(&d) != "" {
			t.Errorf("the worked example is refused: %s", checkDraft(&d))
		}
	}
	if _, problem := decodeDraft(json.RawMessage(`{"name": "x", "colour": "red"}`)); problem != `the draft is not the JSON this tool takes: json: unknown field "colour".` {
		t.Errorf("an unknown key: %s", problem)
	}
	for _, changes := range []string{"", `"changes": null,`} {
		if _, problem := decodeDraft(json.RawMessage(strings.Replace(calendarDraft, `"changes": false,`, changes, 1))); problem != "say of find a free slot whether its call changes anything: changes is true or false." {
			t.Errorf("changes %q: %s", changes, problem)
		}
	}
}

// What is meant is clear, so hop takes it: spaces in a name, line ends of
// another system, an address in capitals, a server on this Mac, a tool with a
// dot, and a name in replaces that hop took before.
func TestDraft_TakenAsMeant(t *testing.T) {
	raw := strings.NewReplacer("count pages left", " count  pages\\tleft ", "tray asked can still print, ", "tray \u2764\ufe0f asked can still print,\\r\\n", "https://printer", "HTTPS://printer",
		`"paper_status"`, `"paper.status"`, `"type": "number"`, `"type": "number", "choices": []`, `"name": "Office printer"`, `"name": "Office printer", "replaces": "Office\u200bprinter"`).Replace(printerDraft)
	d := draftOf(t, raw)
	if problem := checkDraft(&d); problem != "" {
		t.Fatal(problem)
	}
	if a := d.Actions[0]; a.Name != "count pages left" || !strings.Contains(a.Prompt, "print,\nas a whole") || d.Server.URL != "https://printer.example.com/mcp" || a.Tool != "paper.status" {
		t.Fatalf("%+v", d)
	}
	for _, url := range []string{"http://localhost:3000/mcp", "http://127.0.0.1:3000/mcp"} {
		d := draftOf(t, strings.Replace(printerDraft, "https://printer.example.com/mcp", url, 1))
		if problem := checkDraft(&d); problem != "" {
			t.Errorf("%s: %s", url, problem)
		}
	}
}

// The checks of a new draft never judge one that is live: a live one hop
// leaves out of its list goes from the server with every grant on it.
func TestCustoms_NewChecksLeaveALiveOneAlone(t *testing.T) {
	c := storeFor(t, nil)
	cal, printer := liveOf(t, calendarDraft, "p-1"), liveOf(t, printerDraft, "p-2")
	cal.Draft.Name, cal.Draft.Actions[0].Tool = "Cal\u200bendar", "mcp__claude_ai_Google_Calendar__create_event"
	printer.Draft.Server.URL = "https://printer.example.com/${USER}/mcp"
	printer.Draft.Actions[0].Arguments = json.RawMessage(`{"chat": 9007199254740993, "tray": "{tray:number}"}`)
	for _, l := range []Live{cal, printer} {
		if d := l.Draft; checkDraft(&d) == "" {
			t.Fatalf("%s would be taken today", d.Name)
		}
	}
	c.update(func(st *customStore) {
		st.Resources = []customEntry{{Key: ".custom-1", Name: cal.Draft.Name, Live: &cal}, {Key: ".custom-2", Name: "Office printer", Live: &printer}}
	})
	if list, err := c.Sync(context.Background()); err != nil || !slices.Equal(keys(list), []string{".custom-1", ".custom-2"}) {
		t.Fatalf("registered %v, %v", keys(list), err)
	}
}

func TestChangesByName(t *testing.T) {
	for tool, want := range map[string]bool{
		"mcp__claude_ai_Slack__slack_send_message": true, "mcp__claude_ai_Gmail__create_draft": true, "mcp__claude_ai_Notion__notion-update-page": true,
		"mcp__claude_ai_Gmail__label_thread": true, "mcp__claude_ai_Gmail__untrash_message": true, "mcp__claude_ai_Google_Calendar__respond_to_event": true,
		"mcp__claude_ai_Atlassian__createJiraIssue": true, "send_message": true, "delete.page": true,
		"mcp__claude_ai_Notion__notion-calendar-create-events": true, "mcp__claude_ai_Notion__notion-calendar-update-events": true, "mcp__claude_ai_Notion__notion-calendar-cancel-events": true,
		"mcp__claude_ai_Notion__notion-duplicate-page": true, "mcp__claude_ai_Notion__notion-restore-pages": true, "issue_write": true, "chat_postMessage": true, "push_files": true,
		"mcp__claude_ai_Notion__notion-calendar-list-events": false, "mcp__claude_ai_Slack__slack_get_reactions": false, "list_post_labels": false,
		"mcp__claude_ai_Google_Calendar__suggest_time": false, "mcp__claude_ai_Google_Drive__search_files": false, "mcp__claude_ai_Notion__notion-query-data-sources": false,
		"mcp__claude_ai_Atlassian__getJiraIssue": false, "run_query": false, "order_status": false, "paper_status": false, "resolve-library-id": false, "markdown_of": false,
		"find_and_replace_doc": true, "findAndReplace": true, "mcp__claude_ai_Notion__get_or_create_page": true, "retrieve_or_create_customer": true,
		"mcp__claude_ai_Notion__notion-convert-page-to-skill": true, "convert_and_send": true, "search_and_filter": false, "check_availability_and_book": true, "download_file_and_delete": true, "check_then_update": true, "get_page_or_create": true, "calendar_list_changes": false,
		"convert_time": false, "convert_to_markdown": false, "retrieve_post": false, "check_share_price": false, "download_book": false,
	} {
		if changesByName(tool) != want {
			t.Errorf("%s: %v", tool, !want)
		}
	}
}

// The server counts the bytes of a draft's arguments as it was sent them.
func TestAPI_SendsAnAmpersandAsOneByte(t *testing.T) {
	var got []byte
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, _ = io.ReadAll(r.Body) }))
	defer s.Close()
	if _, err := (&API{Base: s.URL}).Call(context.Background(), "POST", "/", map[string]any{"a": json.RawMessage(`{"q":"<a>&b"}`)}, nil); err != nil || strings.TrimSpace(string(got)) != `{"a":{"q":"<a>&b"}}` {
		t.Fatalf("sent %s, %v", got, err)
	}
}

// The Claude desktop app names a connector's tools with an id: with the
// connector's name in the draft, hop finds it all the same.
func TestDraft_ToolsNamedWithAnID(t *testing.T) {
	for given, want := range map[string]string{
		"mcp__1b2c3d4e-0000-4000-8000-000000000001__suggest_time": "mcp__claude_ai_Google_Calendar__suggest_time",
		"suggest_time": "mcp__claude_ai_Google_Calendar__suggest_time",
		"mcp__1b2c3d4e-0000-4000-8000-000000000001__free__times": "mcp__claude_ai_Google_Calendar__free__times",
		"mcp__claude_ai_Google_Calendar__suggest_time":           "mcp__claude_ai_Google_Calendar__suggest_time",
	} {
		for _, name := range []string{"Google Calendar", " claude.ai Google Calendar "} {
			raw := strings.Replace(calendarDraft, `{"kind": "connector"}`, `{"kind": "connector", "name": "`+name+`"}`, 1)
			d := draftOf(t, strings.Replace(raw, "mcp__claude_ai_Google_Calendar__suggest_time", given, 1))
			if problem := checkDraft(&d); d.Actions[0].Tool != want || problem != "" {
				t.Errorf("%s of %q: %s %s", given, name, d.Actions[0].Tool, problem)
			}
		}
	}
	// as Claude Code writes a name with two signs in a row, or one at an end
	for name, want := range map[string]string{"Notion (2)": "Notion_2", "claude.ai Ads / Reports": "Ads_Reports", "Notes_(work)": "Notes_work", "a-b": "a-b"} {
		if got := connectorTool(name, "mcp__1b2c3d4e__fetch"); got != "mcp__claude_ai_"+want+"__fetch" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// A question in the wire's shape; and a store that an older hop mcp wrote,
// which leaves out what it does not know, still holds it.
func TestDraft_Question(t *testing.T) {
	d := draftOf(t, driveDraft)
	if problem := checkDraft(&d); problem != "" {
		t.Fatal(problem)
	}
	a := proposalActions(d)[0]
	if data, _ := json.Marshal(a); !strings.Contains(string(data), `"does":"Answers questions about the launch plan."`) || !strings.Contains(string(data), `"needs":{"kind":"question"},"gives":{"kind":"text"}`) ||
		strings.Contains(string(data), "effect") || strings.Contains(string(data), "limits") {
		t.Fatalf("%s", data)
	}
	c, live := storeFor(t, nil), liveOf(t, driveDraft, "p-1")
	live.Draft.Actions[0].Question = false
	c.update(func(st *customStore) {
		st.Resources = []customEntry{{Key: ".custom-1", Name: "Launch plan", Live: &live}}
	})
	if got, ok := c.Live(".custom-1"); !ok || !got.Draft.Actions[0].Question || checkForm(&got.Draft) != "" {
		t.Fatalf("%+v", got)
	}
}

// sameJSON is the equality of two JSON values: numbers as float64, key
// order aside.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func TestTemplate_FillsTheCalendarExample(t *testing.T) {
	d := draftOf(t, calendarDraft)
	got, err := fill(d.Actions[0], map[string]string{"day": "2026-12-21", "length": "30"})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"attendeeEmails":["maya@example.com"],"durationMinutes":30,"endTime":"2026-12-22T00:00:00","preferences":{"pageSize":8},"startTime":"2026-12-21T00:00:00"}`
	if string(got) != want || !sameJSON(got, json.RawMessage(`{"attendeeEmails": ["maya@example.com"], "startTime": "2026-12-21T00:00:00", "endTime": "2026-12-22T00:00:00", "durationMinutes": 30, "preferences": {"pageSize": 8}}`)) {
		t.Fatalf("filled %s", got)
	}
}

func TestTemplate_ShiftNumberAndBraces(t *testing.T) {
	a := DraftAction{Name: "x", Params: []DraftParam{{Name: "day", Type: "date"}, {Name: "n", Type: "number"}, {Name: "size", Type: "one_of", Choices: []string{"1.50", "2"}}},
		Arguments: json.RawMessage(`{"back": "{day-1}", "on": "{day+366}", "fixed": 1.0, "big": 9007199254740991, "n": "{n:number}", "s": "{size:number}", "brace": "{{literal}} {n}", "list": [true, null, "{day}"]}`)}
	if problem := checkTemplate(a); problem != "" {
		t.Fatal(problem)
	}
	got, err := fill(a, map[string]string{"day": "2026-12-31", "n": "007", "size": "1.50"})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"back":"2026-12-30","big":9007199254740991,"brace":"{literal} 007","fixed":1.0,"list":[true,null,"2026-12-31"],"n":7,"on":"2028-01-01","s":1.5}`
	if string(got) != want {
		t.Fatalf("filled %s\nwant   %s", got, want)
	}
}

// A draft from before the bound on numbers: Claude Code would send another chat.
func TestCustomRun_ANumberClaudeCodeWouldChange(t *testing.T) {
	cs := newCustomSetup(t, scopedScript)
	cs.c.update(func(st *customStore) {
		st.Resources[1].Live.Draft.Actions[0].Arguments = json.RawMessage(`{"chat": 9007199254740993, "tray": "{tray:number}"}`)
	})
	res := cs.r.Handle(context.Background(), true, customRun("r1", ".custom-printer", cs.printr, "count pages left", true, map[string]string{"tray": "2"}))
	if res.Outcome != "failed" || res.Reason != "refused" || res.Detail != "The arguments of count pages left could not be filled." || cs.spy.runs != 0 {
		t.Fatalf("%+v after %d runs", res, cs.spy.runs)
	}
}

func TestLimits_DatesAndNumbers(t *testing.T) {
	today := time.Date(2026, 12, 20, 23, 30, 0, 0, time.Local)
	params := []DraftParam{{Name: "day", Type: "date", DaysBack: ptr(2), DaysAhead: ptr(60)}, {Name: "n", Type: "number", Least: ptr(-1), Most: ptr(2.5)},
		{Name: "size", Type: "one_of", Choices: []string{"S", "M"}}}
	ok := map[string]string{"day": "2026-12-18", "n": "2.5", "size": "M"}
	if p := valueProblems(params, ok, today); p != "" {
		t.Fatalf("a good request: %s", p)
	}
	cases := map[string][2]string{
		"day before":   {"2026-12-17", "day must be a date from 2026-12-18 to 2027-02-18."},
		"day after":    {"2027-02-19", "day must be a date from 2026-12-18 to 2027-02-18."},
		"day words":    {"tomorrow", "day must be a date such as 2026-12-18."},
		"day short":    {"2026-1-02", "day must be a date such as 2026-12-18."},
		"day no day":   {"2026-02-30", "day must be a date such as 2026-12-18."},
		"n NaN":        {"NaN", "n must be a number."},
		"n Inf":        {"Inf", "n must be a number."},
		"n 1e3":        {"1e3", "n must be a number."},
		"n +5":         {"+5", "n must be a number."},
		"n over":       {"3", "n must be a number from -1 to 2.5."},
		"n under":      {"-1.5", "n must be a number from -1 to 2.5."},
		"size unknown": {"L", "size must be one of: S, M."},
	}
	for name, c := range cases {
		values := map[string]string{"day": ok["day"], "n": ok["n"], "size": ok["size"]}
		values[strings.Fields(name)[0]] = c[0]
		if got := valueProblems(params, values, today); got != c[1] {
			t.Errorf("%s: got %q, want %q", name, got, c[1])
		}
	}
	// A type is checked for every param before any limit.
	if got := valueProblems(params, map[string]string{"day": "2030-01-01", "n": "x", "size": "M"}, today); got != "n must be a number." {
		t.Errorf("types first: %q", got)
	}
}

func TestSamples(t *testing.T) {
	today := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	got := samples([]DraftParam{{Name: "a", Type: "date", DaysAhead: ptr(60)}, {Name: "b", Type: "date", DaysAhead: ptr(0)},
		{Name: "c", Type: "number", Least: ptr(0), Most: ptr(1000000)}, {Name: "d", Type: "number", Least: ptr(0), Most: ptr(0)},
		{Name: "e", Type: "number", Least: ptr(-2.5), Most: ptr(3)}, {Name: "f", Type: "one_of", Choices: []string{"15", "30"}}}, today)
	want := map[string]string{"a": "2026-12-21", "b": "2026-12-20", "c": "1", "d": "0", "e": "-2.5", "f": "15"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
}

// storeFor is the store of a test device.
func storeFor(t *testing.T, f *fakeServer) *Customs {
	t.Helper()
	c := &Customs{Home: t.TempDir(), DeviceID: "c4e8a2f6-1d3b-4f9a-a7c5-0e2d8b6f1a94"}
	if f != nil {
		c.API = &API{Base: f.URL, Token: deviceToken}
	}
	return c
}

// liveOf is a live definition of a draft, as hop mcp makes it.
func liveOf(t *testing.T, raw, proposal string) Live {
	t.Helper()
	d := draftOf(t, raw)
	fillDefaults(&d)
	l := Live{ProposalID: proposal, Draft: d, Server: wire.ProposalServer{Kind: "connector", Name: "claude.ai Google Calendar"}}
	if d.Server.Kind == "url" {
		l.Server = wire.ProposalServer{Kind: "url", URL: d.Server.URL}
	}
	for _, a := range d.Actions {
		tool := a.Tool
		if d.Server.Kind == "url" {
			tool = "mcp__custom__" + a.Tool
		}
		l.Actions = append(l.Actions, LiveAction{Name: a.Name, Tool: tool, OtherTools: []string{}})
	}
	return l
}

func TestStore_StatesAndLock(t *testing.T) {
	c := storeFor(t, nil)
	live := liveOf(t, calendarDraft, "p-0")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { // hop mcp adds, the watcher approves: each under the lock
			defer wg.Done()
			key := fmt.Sprintf(".custom-%012d", i)
			if err := c.update(func(st *customStore) {
				st.Resources = append(st.Resources, customEntry{Key: key, Name: key, Agent: customAgent,
					Waiting: &Waiting{ProposalID: key, Kind: "add", Def: live}})
			}); err != nil {
				t.Error(err)
			}
			if err := c.update(func(st *customStore) {
				for j := range st.Resources {
					if e := &st.Resources[j]; e.Key == key {
						def := e.Waiting.Def
						e.Live, e.Waiting = &def, nil
					}
				}
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	st, err := c.read()
	if err != nil || len(st.Resources) != 20 {
		t.Fatalf("%d entries, %v", len(st.Resources), err)
	}
	for _, e := range st.Resources {
		if e.Live == nil || e.Waiting != nil {
			t.Fatalf("%s: %+v", e.Key, e)
		}
	}
	// An entry with neither is removed; the file is the owner's only.
	c.update(func(st *customStore) { st.Resources[0].Live = nil })
	if st, _ := c.read(); len(st.Resources) != 19 {
		t.Fatalf("%d entries", len(st.Resources))
	}
	p, _ := c.path(".json")
	if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0o600 || filepath.Base(p) != c.DeviceID+".json" {
		t.Fatalf("%s: %v %v", p, info.Mode(), err)
	}
	if info, _ := os.Stat(filepath.Dir(p)); info.Mode().Perm() != 0o700 {
		t.Fatalf("the folder is %v", info.Mode())
	}
}

// A store that an older hop wrote is read whole and written back as it was: what
// is new in it is left out while there is none. And an older hop, which passes
// over keys it does not know, finds what it had in one with all of the new.
func TestStore_WithAnOlderHop(t *testing.T) {
	const old = `{
  "device_id": "c4e8a2f6-1d3b-4f9a-a7c5-0e2d8b6f1a94",
  "resources": [
    {
      "key": ".custom-1",
      "name": "Office printer",
      "agent": "Claude Code",
      "live": {"proposal_id": "p-1", "draft": ` + printerDraft + `, "server": {"kind": "url", "url": "https://printer.example.com/mcp"},
        "actions": [{"name": "count pages left", "tool": "mcp__custom__paper_status", "other_tools": []}]},
      "waiting": {"proposal_id": "p-3", "kind": "change", "sent_at": "2026-12-20T10:00:00Z",
        "def": {"proposal_id": "p-3", "draft": ` + printerDraft + `, "server": {"kind": "url", "url": "https://printer.example.com/mcp"}, "actions": []},
        "replaced": {"proposal_id": "p-2", "kind": "change", "sent_at": "2026-12-20T09:00:00Z",
          "def": {"proposal_id": "p-2", "draft": ` + printerDraft + `, "server": {"kind": "url", "url": "https://printer.example.com/mcp"}, "actions": []}}}
    }
  ]
}`
	c := storeFor(t, nil)
	p, _ := c.path(".json")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte(old), 0o600)
	if err := c.update(func(*customStore) {}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); !sameJSON(got, json.RawMessage(old)) {
		t.Fatalf("written back as\n%s", got)
	}
	c.update(func(st *customStore) {
		e := &st.Resources[0]
		e.Live.Account, st.Salt, st.Denied = "maya@example.com", []byte("0123456789abcdef"), []denied{{"Printer", "add", "2026-12-20T09:00:00Z"}}
		e.Waiting = &Waiting{ProposalID: "p-4", Kind: "change", SentAt: "2026-12-20T11:00:00Z", Def: e.Waiting.Def, Replaced: e.Waiting}
	})
	var was struct { // what an older hop reads of it
		Resources []struct {
			Live *struct {
				ProposalID string `json:"proposal_id"`
				Draft      Draft  `json:"draft"`
			} `json:"live"`
			Waiting *struct {
				ProposalID string `json:"proposal_id"`
				Replaced   *struct {
					ProposalID string `json:"proposal_id"`
				} `json:"replaced"`
			} `json:"waiting"`
		} `json:"resources"`
	}
	data, _ := os.ReadFile(p)
	if err := json.Unmarshal(data, &was); err != nil || len(was.Resources) != 1 || was.Resources[0].Live.ProposalID != "p-1" || checkForm(&was.Resources[0].Live.Draft) != "" ||
		was.Resources[0].Waiting.ProposalID != "p-4" || was.Resources[0].Waiting.Replaced.ProposalID != "p-3" {
		t.Fatalf("an older hop reads %+v, %v", was, err)
	}
	if st, err := c.read(); err != nil || string(st.Salt) != "0123456789abcdef" || st.Resources[0].Waiting.Replaced.Replaced.ProposalID != "p-2" || st.Resources[0].Live.Account != "maya@example.com" {
		t.Fatalf("this hop reads %+v, %v", st, err)
	}
	// An older hop mcp, still open in a Claude Code session, writes back only what it knows.
	os.WriteFile(p, []byte(old), 0o600)
	if st, err := c.read(); err != nil || string(st.Salt) != "0123456789abcdef" || st.Resources[0].Live.Account != "maya@example.com" {
		t.Fatalf("after an older hop wrote the store, the salt is %q and the account %q, %v", st.Salt, st.Resources[0].Live.Account, err)
	}
}

func TestCustoms_SyncApproveDenyGone(t *testing.T) {
	f := newFakeServer(t)
	c := storeFor(t, f)
	live := liveOf(t, calendarDraft, "")
	recent, old := time.Now().UTC().Format(time.RFC3339), time.Now().Add(-3*time.Minute).UTC().Format(time.RFC3339)
	waiting := func(id, sent string) *Waiting {
		def := live
		def.ProposalID = id
		return &Waiting{ProposalID: id, Kind: "add", SentAt: sent, Def: def}
	}
	c.update(func(st *customStore) {
		st.Resources = []customEntry{
			{Key: ".custom-a", Name: "Calendar", Waiting: waiting("pa", recent)},
			{Key: ".custom-b", Name: "Denied", Waiting: waiting("pb", recent)},
			{Key: ".custom-c", Name: "On its way", Waiting: waiting("pc", recent)},
			{Key: ".custom-d", Name: "Never got there", Waiting: waiting("pd", old)},
			{Key: ".custom-e", Name: "Still waiting", Waiting: waiting("pe", old)},
		}
	})
	f.set(func() { f.proposals["pa"], f.proposals["pb"], f.proposals["pe"] = "approved", "denied", "waiting" })
	list, err := c.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Key != ".custom-a" || list[0].Proposal != "pa" || list[0].Kind != "custom" || list[0].About != "Set up by Claude Code" ||
		list[0].Name != "Calendar" || len(list[0].Actions) != 1 || list[0].Actions[0].Needs.Kind != "params" || list[0].Actions[0].Gives.Kind != "fields" {
		t.Fatalf("registered %+v", list)
	}
	st, _ := c.read()
	var keys []string
	for _, e := range st.Resources {
		keys = append(keys, e.Key)
	}
	if !slices.Equal(keys, []string{".custom-a", ".custom-c", ".custom-e"}) {
		t.Fatalf("the store keeps %v", keys)
	}
	if l, ok := c.Live(".custom-a"); !ok || l.ProposalID != "pa" {
		t.Fatalf("live: %+v %v", l, ok)
	}
	if _, ok := c.Live(".custom-c"); ok {
		t.Fatal("a waiting one is live")
	}
	// A live draft the server would refuse is left out; the others stay.
	c.update(func(st *customStore) {
		bad := live
		bad.Draft.Name = "a/b"
		st.Resources = append(st.Resources, customEntry{Key: ".custom-z", Name: "a/b", Live: &bad})
	})
	if list, _ := c.Sync(context.Background()); len(list) != 1 || list[0].Key != ".custom-a" {
		t.Fatalf("registered %+v", list)
	}
}

// watcherWith is a watcher of a hop folder with this store's custom resources.
func watcherWith(f *fakeServer, folder string, c *Customs) *Watcher {
	w := watcherFor(f, folder)
	w.Extra = c.Sync
	return w
}

func (f *fakeServer) syncCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.syncs)
}

func TestWatcher_BadCustomNeverStopsTheFiles(t *testing.T) {
	f := newFakeServer(t)
	c := storeFor(t, f)
	good := liveOf(t, calendarDraft, "p-good")
	c.update(func(st *customStore) {
		st.Resources = []customEntry{{Key: ".custom-good", Name: "Calendar", Live: &good}}
	})
	folder := hopFolder(t)
	w := watcherWith(f, folder, c)
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keys(f.lastSync()); !slices.Equal(got, []string{"atlas", "notes.md", ".custom-good"}) {
		t.Fatalf("registered %v", got)
	}
	// A new custom resource the server refuses: the files go again with the one it took.
	bad := liveOf(t, printerDraft, "p-bad")
	c.update(func(st *customStore) {
		st.Resources = append(st.Resources, customEntry{Key: ".custom-bad", Name: "Office printer", Live: &bad})
	})
	f.set(func() { f.refuseKey = ".custom-bad" })
	n := f.syncCount()
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keys(f.lastSync()); f.syncCount() != n+2 || !slices.Equal(got, []string{"atlas", "notes.md", ".custom-good"}) {
		t.Fatalf("%d syncs, then %v", f.syncCount()-n, got)
	}
	if last := f.lastSync(); last[2].Proposal != "p-good" || len(last[2].Actions) != 1 {
		t.Fatalf("the good one changed: %+v", last[2])
	}
	// The same refused list is not sent again.
	if err := w.Once(context.Background()); err != nil || f.syncCount() != n+2 {
		t.Fatalf("sent again: %d, %v", f.syncCount()-n, err)
	}
	// A second 400 sends nothing more.
	os.WriteFile(filepath.Join(folder, "new.md"), []byte("new"), 0o644)
	f.set(func() { f.refuseAll = true })
	n = f.syncCount()
	if err := w.Once(context.Background()); err == nil || f.syncCount() != n+2 {
		t.Fatalf("%d syncs, %v", f.syncCount()-n, err)
	}
	// Before the server took any list in this process, a refusal sends nothing else.
	f.set(func() { f.refuseAll = false })
	w2 := watcherWith(f, folder, c)
	n = f.syncCount()
	if err := w2.Once(context.Background()); err == nil || f.syncCount() != n+1 {
		t.Fatalf("a first list: %d syncs, %v", f.syncCount()-n, err)
	}
}

func TestWatcher_StoreUnreadableSendsNothing(t *testing.T) {
	f := newFakeServer(t)
	c := storeFor(t, f)
	p, _ := c.path(".json")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte("{not json"), 0o600)
	w := watcherWith(f, hopFolder(t), c)
	if err := w.Once(context.Background()); err == nil || f.syncCount() != 0 {
		t.Fatalf("%d syncs, %v", f.syncCount(), err)
	}
	if _, ok := w.Item("notes.md"); !ok { // the runs of files go on
		t.Fatal("notes.md is not in the device's own list")
	}
}

// While the hop folder is away its files stay registered as they were, and
// the rest goes on: an approved change is live, a new resource is registered.
func TestWatcher_FolderMissingTheRestGoesOn(t *testing.T) {
	f := newFakeServer(t)
	c := storeFor(t, f)
	folder := hopFolder(t)
	w := watcherWith(f, folder, c)
	old := liveOf(t, calendarDraft, "p-old")
	c.update(func(st *customStore) { st.Resources = []customEntry{{Key: ".custom-a", Name: "Calendar", Live: &old}} })
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	os.Rename(folder, folder+"-away")
	waits := func(id, draft string) *Waiting {
		return &Waiting{ProposalID: id, Kind: "change", SentAt: time.Now().UTC().Format(time.RFC3339), Def: liveOf(t, draft, id)}
	}
	c.update(func(st *customStore) {
		st.Resources[0].Waiting = waits("p-new", calendarDraft)
		st.Resources = append(st.Resources, customEntry{Key: ".custom-b", Name: "Printer", Waiting: waits("p-b", printerDraft)})
	})
	f.set(func() { f.proposals["p-new"], f.proposals["p-b"] = "approved", "approved" })
	err := w.Once(context.Background())
	if l, _ := c.Live(".custom-a"); l.ProposalID != "p-new" || err != errNoFolder {
		t.Errorf("live %s, %v", l.ProposalID, err)
	}
	if got := keys(f.lastSync()); !slices.Equal(got, []string{"atlas", "notes.md", ".custom-a", ".custom-b"}) {
		t.Errorf("registered %v", got)
	}
	// hop starts while it is away, or cannot read which file has which key: nothing
	// is sent, and what the owner answered is taken up all the same.
	damaged := filepath.Join(t.TempDir(), "items.json")
	os.WriteFile(damaged, []byte("{oh"), 0o600)
	for id, start := range map[string]*Watcher{"p-3": watcherWith(f, folder, c), "p-4": watcherWith(f, folder+"-away", c)} {
		if id == "p-4" {
			start.Keys = damaged
		}
		c.update(func(st *customStore) { st.Resources[0].Waiting = waits(id, calendarDraft) })
		f.set(func() { f.proposals[id] = "approved" })
		n := f.syncCount()
		err = start.Once(context.Background())
		if l, _ := c.Live(".custom-a"); l.ProposalID != id || err == nil || f.syncCount() != n {
			t.Errorf("%s: live %s, %v, %d syncs", id, l.ProposalID, err, f.syncCount()-n)
		}
	}
}

// A change is approved while this device can send no list, so the server goes on
// naming what it holds: an action that makes the same call runs with its new
// words, one that makes another call waits.
func TestCustomRun_AnApprovedChangeBeforeItIsRegistered(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(l *Live)
		runs bool
	}{
		"the prompt":           {func(l *Live) {}, true},
		"the words":            {func(l *Live) { l.Draft.Actions[0].Does, l.Draft.Name = "Finds a time.", "Diary" }, true},
		"the arguments":        {func(l *Live) { l.Draft.Actions[0].Arguments = json.RawMessage(`{"a": "{day}{length}"}`) }, false},
		"a limit":              {func(l *Live) { l.Draft.Actions[0].Params[0].DaysAhead = ptr(3) }, false},
		"the tool":             {func(l *Live) { l.Actions[0].Tool = "mcp__claude_ai_Google_Calendar__list_events" }, false},
		"the server":           {func(l *Live) { l.Server.Name = "claude.ai Google (Calendar)" }, false},
		"the account":          {func(l *Live) { l.Account = "maya@work.example" }, false},
		"an account not known": {func(l *Live) { l.Account = "" }, true},
		"the fields":           {func(l *Live) { l.Draft.Actions[0].Fields = []wire.Field{{Name: "times", About: "times"}} }, false}, // the server would not take them yet
	} {
		cs := newCustomSetup(t, scopedScript)
		cs.c.update(func(st *customStore) { st.Resources[0].Live.Account = "maya@example.com" })
		folder := hopFolder(t)
		w := watcherWith(cs.f, folder, cs.c)
		os.Rename(folder, folder+"-away") // hop started without it
		lists := cs.f.syncCount()
		for _, id := range []string{"p-2", "p-3"} { // two changes, one after the other
			next := liveOf(t, calendarDraft, id)
			next.Account, next.Draft.Actions[0].Prompt = "maya@example.com", "Version "+id
			if id == "p-3" {
				c.edit(&next)
			}
			cs.c.update(func(st *customStore) {
				st.Resources[0].Waiting = &Waiting{ProposalID: id, Kind: "change", SentAt: time.Now().UTC().Format(time.RFC3339), Def: next}
			})
			cs.f.set(func() { cs.f.proposals[id] = "approved" })
			w.Once(context.Background())
		}
		run := customRun("r1", ".custom-cal", cs.cal, "find a free slot", true, map[string]string{"day": tomorrow(), "length": "30"})
		run.Resource.Proposal = "p-cal"
		res := cs.r.Handle(context.Background(), true, run)
		if live, _ := cs.c.Live(".custom-cal"); live.ProposalID != "p-3" || cs.f.syncCount() != lists {
			t.Fatalf("%s: live %s, %d lists sent", name, live.ProposalID, cs.f.syncCount()-lists)
		}
		if (res.Outcome == "ran") != c.runs || !c.runs && !strings.Contains(res.Detail, "is not the one the server holds yet") || c.runs && cs.spy.jobs[0].Prompt != "Version p-3" {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

// Two drafts reach the server in the wrong order: the older one took the place
// of the newer, and the owner approves it.
func TestCustoms_TwoDraftsInTheWrongOrder(t *testing.T) {
	for _, seenBetween := range []bool{false, true} {
		f := newFakeServer(t)
		c := storeFor(t, f)
		sent := time.Now().UTC().Format(time.RFC3339)
		older := &Waiting{ProposalID: "A", Kind: "add", SentAt: sent, Def: liveOf(t, calendarDraft, "A")}
		c.update(func(st *customStore) {
			st.Resources = []customEntry{{Key: ".custom-a", Name: "Calendar", Waiting: &Waiting{ProposalID: "B", Kind: "add", SentAt: sent, Def: liveOf(t, calendarDraft, "B"), Replaced: older}}}
		})
		if seenBetween { // B is there, A still on its way
			f.set(func() { f.proposals["B"] = "waiting" })
			c.Answers(context.Background())
		}
		f.set(func() { f.proposals["B"], f.proposals["A"] = "replaced", "waiting" })
		c.Answers(context.Background())
		f.set(func() { f.proposals["A"] = "approved" })
		c.Answers(context.Background())
		st, _ := c.read()
		if e := st.Resources; len(e) != 1 || e[0].Live == nil || e[0].Live.ProposalID != "A" || e[0].Waiting != nil || len(st.Denied) != 0 {
			t.Errorf("seen between %v: %+v", seenBetween, st)
		}
	}
}

// What each link of the chain comes to, newest first.
func TestWaiting_Answered(t *testing.T) {
	sent := time.Now().UTC().Format(time.RFC3339)
	for _, c := range []struct{ states, left, approved, no string }{
		{"waiting replaced replaced", "3", "", ""},
		{"replaced waiting gone", "2 1", "", ""}, // 1 may be on its way still
		{"denied waiting approved", "2", "1", "3"},
		{"waiting approved denied", "3", "2", ""},
		{"approved denied waiting", "", "3", ""},
		{"denied denied denied", "", "", "1 2 3"},
		{"- waiting -", "3 2 1", "", ""}, // not asked about
	} {
		var w *Waiting
		state := map[string]string{}
		for i, s := range strings.Fields(c.states) {
			if id := fmt.Sprint(3 - i); s != "-" {
				state[id] = s
			}
		}
		for i := 1; i <= 3; i++ {
			w = &Waiting{ProposalID: fmt.Sprint(i), SentAt: sent, Replaced: w}
		}
		left, approved, no := w.answered(state)
		ids := func(ws ...*Waiting) string {
			var out []string
			for _, w := range ws {
				if w != nil {
					out = append(out, w.ProposalID)
				}
			}
			return strings.Join(out, " ")
		}
		var chain []*Waiting
		for l := left; l != nil; l = l.Replaced {
			chain = append(chain, l)
		}
		if ids(chain...) != c.left || ids(approved) != c.approved || ids(no...) != c.no {
			t.Errorf("%s: left %q, approved %q, denied %q", c.states, ids(chain...), ids(approved), ids(no...))
		}
	}
}

// hop runs for weeks, and the Mac travels: today is the day of where it is now.
func TestLimits_FollowTheMacsTimeZone(t *testing.T) {
	if _, set := os.LookupEnv("TZ"); set {
		t.Skip("TZ is set, and it wins")
	}
	old := zoneFile
	defer func() { zoneFile = old }()
	for _, z := range []string{"Pacific/Kiritimati", "Pacific/Pago_Pago"} { // 25 hours apart: never the same day
		zoneFile = "/usr/share/zoneinfo/" + z
		want, err := time.LoadLocation(z)
		if err != nil {
			t.Fatal(err)
		}
		if got := now().Format(time.DateOnly); got != time.Now().In(want).Format(time.DateOnly) {
			t.Errorf("%s: today is %s", z, got)
		}
	}
	zoneFile = "/nowhere"
	if now().Location() != time.Local {
		t.Error("with no zone file, it is not Go's own")
	}
}

func TestWork_FirstLookHasTheCustomResources(t *testing.T) {
	f := newFakeServer(t)
	root := t.TempDir()
	s := Settings{Home: filepath.Join(root, "home"), Folder: filepath.Join(root, "hop"), Door: "127.0.0.1:0",
		App: filepath.Join(root, "app"), ClaudeBin: filepath.Join(root, "no-claude"), FakeAgent: filepath.Join(root, "agent.json")}
	os.WriteFile(s.FakeAgent, []byte(`{"answers": []}`), 0o600)
	if _, err := SignIn(context.Background(), s, f.URL, "MacBook", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfg, _ := LoadConfig(s.Home)
	c := &Customs{Home: s.Home, DeviceID: cfg.DeviceID}
	live := liveOf(t, calendarDraft, "p-1")
	c.update(func(st *customStore) { st.Resources = []customEntry{{Key: ".custom-1", Name: "Calendar", Live: &live}} })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	go Run(ctx, s, func(a string) { ready <- a })
	<-ready
	f.mu.Lock()
	first := f.syncs[0]
	f.mu.Unlock()
	if got := keys(first); !slices.Equal(got, []string{".custom-1"}) || first[0].Proposal != "p-1" {
		t.Fatalf("the first look registered %v", got)
	}
}

func TestWaitingCountsProposals(t *testing.T) {
	dt := newDoorTest(t)
	dt.f.set(func() { dt.f.waitingN, dt.f.asksN, dt.f.proposalsN = 2, 1, 2 })
	if n, err := dt.d.waiting(context.Background()); n != 5 || err != nil {
		t.Fatalf("%d waiting, %v", n, err)
	}
}
