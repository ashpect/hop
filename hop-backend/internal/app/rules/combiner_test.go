package rules

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// Every row of the card table (12:186-191) and every example card in the
// notes, with each moment as a token in UTC (D1, Ashish 2026-11-24: "time
// conversion should be done on frontend"). It is 10:00 on Thu 19 Nov for an
// owner in India, so the note's "6pm today" (01:138) is
// [[2026-11-19T12:30:00Z]].
func TestCombine(t *testing.T) {
	rule := func(name, resource, permission, access, from, until string) preset.Preset {
		return preset.Preset{Name: name, Resource: resource, Permission: permission, Access: access, From: from, Until: until}
	}
	sixPM := at19(8) // 2026-11-19T12:30:00Z
	notesPreset := rule("Sara", "calendar", "read", "deny", "", "2026-11-19T12:30:00Z")
	stored := notesPreset // as Check returns it, and Accept saves it
	stored.Username = "sara_k"
	for _, tc := range []struct {
		name    string
		words   []string // the owner's messages; nil names everyone
		presets []preset.Preset
		want    []string        // the card's sentences
		stored  []preset.Preset // when set, the card's presets exactly
		fails   []Failure
	}{
		{name: "12:188 deny, on a resource with read only",
			presets: []preset.Preset{rule("Sara", "contacts", "read", "deny", "", sixPM)},
			want:    []string{"Sara Khan (sara_k) cannot read your contacts until [[2026-11-19T12:30:00Z]]"}},
		{name: "12:189 deny on read, on a resource with write: one preset, one row (12:183; the note's preset, 01:24-34)",
			words: []string{"Don't let Sara see my calendar until 6pm"}, presets: []preset.Preset{notesPreset},
			want:   []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"},
			stored: []preset.Preset{stored}},
		{name: "12:190 allow, with a start and an end (01:53)", words: []string{"Dana can edit my calendar tonight from 9pm to 6am"},
			presets: []preset.Preset{rule("Dana", "calendar", "write", "allow", at19(11), at19(20))},
			want:    []string{"Dana Mehta (dana_m) can write your calendar from [[2026-11-19T15:30:00Z]] to [[2026-11-20T00:30:00Z]]"}},
		{name: "12:191 forever, deny: never (01:45, 01:50)", words: []string{"Never let Sara see my calendar"},
			presets: []preset.Preset{rule("Sara", "calendar", "read", "deny", "", preset.Forever)},
			want:    []string{"Sara Khan (sara_k) can never read or write your calendar"}},
		{name: "12:191 forever, allow: always (01:45, 01:51)", words: []string{"Always let Dana read my notes"},
			presets: []preset.Preset{rule("Dana", "notes", "read", "allow", "", preset.Forever)},
			want:    []string{"Dana Mehta (dana_m) can always read your notes"}},
		{name: "01:138 the note's example conversation (01:135-138)",
			words:   []string{"Don't let Sara see my calendar until I come online next.", "6pm."},
			presets: []preset.Preset{rule("Sara", "calendar", "read", "deny", "", sixPM)},
			want:    []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"}},
		{name: "01:143 one sentence, two rules: one card lists both, in order (12:197; 00 decision 9)",
			words: []string{"Sara can read my documents but never edit them", "always"},
			presets: []preset.Preset{rule("Sara", "documents", "read", "allow", "", preset.Forever),
				rule("Sara", "documents", "write", "deny", "", preset.Forever)},
			want: []string{"Sara Khan (sara_k) can always read your documents", "Sara Khan (sara_k) can never write your documents"}},
		{name: "12:176 a From equal to the moment the owner typed is shown and stored empty (12:195)",
			words: []string{"Don't let Sara see my calendar until 6pm"}, presets: []preset.Preset{rule("Sara", "calendar", "read", "deny", utc(typedAt), sixPM)},
			want:   []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"},
			stored: []preset.Preset{stored}},
		{name: "01:110 least access, deny with the permission left out: read, which blocks write too",
			words: []string{"Don't let Sara see my calendar until 6pm"}, presets: []preset.Preset{rule("Sara", "calendar", "", "deny", "", sixPM)},
			want:   []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"},
			stored: []preset.Preset{stored}},
		{name: "01:110 least access, allow with the permission left out: read only",
			presets: []preset.Preset{rule("Dana", "calendar", "", "allow", "", sixPM)},
			want:    []string{"Dana Mehta (dana_m) can read your calendar until [[2026-11-19T12:30:00Z]]"}},
		{name: "12:193 the person by display name and username, not by the name typed", words: []string{"block sara_k until 6pm"},
			presets: []preset.Preset{rule("sara_k", "calendar", "read", "deny", "", sixPM)},
			want:    []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"}},
		{name: "12:186 derived: a deny on write is about write only",
			presets: []preset.Preset{rule("Sara", "calendar", "write", "deny", "", sixPM)},
			want:    []string{"Sara Khan (sara_k) cannot write your calendar until [[2026-11-19T12:30:00Z]]"}},
		{name: "12:186 derived: never, on a resource with read only",
			presets: []preset.Preset{rule("Sara", "contacts", "read", "deny", "", preset.Forever)},
			want:    []string{"Sara Khan (sara_k) can never read your contacts"}},
		{name: "D1 the owner's 6:30pm is the token of that moment", presets: []preset.Preset{rule("Sara", "calendar", "read", "deny", "", at19(8.5))},
			want: []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T13:00:00Z]]"}},
		{name: "D1 the owner's midnight", presets: []preset.Preset{rule("Sara", "calendar", "read", "deny", "", at19(14))},
			want: []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T18:30:00Z]]"}},
		{name: "D1 a later day", presets: []preset.Preset{rule("Dana", "notes", "read", "allow", "", at19(8*24))},
			want: []string{"Dana Mehta (dana_m) can read your notes until [[2026-11-27T04:30:00Z]]"}},
		{name: "D1 another year", presets: []preset.Preset{rule("Dana", "notes", "read", "allow", "", "2027-02-01T04:30:00Z")},
			want: []string{"Dana Mehta (dana_m) can read your notes until [[2027-02-01T04:30:00Z]]"}},
		{name: "D1 moments the model wrote in the owner's offset are written in UTC (01:53)", words: []string{"Dana can edit my calendar tonight from 9pm to 6am"},
			presets: []preset.Preset{rule("Dana", "calendar", "write", "allow", "2026-11-19T21:00:00+05:30", "2026-11-20T06:00:00+05:30")},
			want:    []string{"Dana Mehta (dana_m) can write your calendar from [[2026-11-19T15:30:00Z]] to [[2026-11-20T00:30:00Z]]"}},
		{name: "reminders (my pick)", presets: []preset.Preset{rule("Sara", "reminder", "read", "deny", "", sixPM)},
			want: []string{"Sara Khan (sara_k) cannot read or write your reminders until [[2026-11-19T12:30:00Z]]"}},
		{name: "D1 forever with a start", presets: []preset.Preset{rule("Dana", "notes", "read", "allow", at19(11), preset.Forever)},
			want: []string{"Dana Mehta (dana_m) can always read your notes from [[2026-11-19T15:30:00Z]] on"}},
		{name: "no display name: the username alone (my pick)", presets: []preset.Preset{rule("kim_t", "calendar", "read", "deny", "", sixPM)},
			want: []string{"kim_t cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"}},

		// D2: only an allow on write for the same person and resource changes a
		// block on read's line (TestCardWithABlockOnReadAndAnAllowOnWrite).
		{name: "D2 a block on read with an allow on write for another person still says read or write, in the order given",
			presets: []preset.Preset{rule("Dana", "calendar", "write", "allow", "", sixPM), rule("Sara", "calendar", "read", "deny", "", sixPM)},
			want: []string{"Dana Mehta (dana_m) can write your calendar until [[2026-11-19T12:30:00Z]]",
				"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"}},
		{name: "D2 a block on read with an allow on write on another resource still says read or write",
			presets: []preset.Preset{rule("Sara", "calendar", "read", "deny", "", sixPM), rule("Sara", "notes", "write", "allow", "", sixPM)},
			want: []string{"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]",
				"Sara Khan (sara_k) can write your notes until [[2026-11-19T12:30:00Z]]"}},
		{name: "D2 a block on read with a block on write still says read or write",
			presets: []preset.Preset{rule("Sara", "calendar", "write", "deny", "", sixPM), rule("Sara", "calendar", "read", "deny", "", sixPM)},
			want: []string{"Sara Khan (sara_k) cannot write your calendar until [[2026-11-19T12:30:00Z]]",
				"Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"}},

		{name: "01:71 loop 1: a bad preset makes no card, and the reason goes back to the model",
			presets: []preset.Preset{rule("Sara", "calendar", "read", "deny", "", "")}, fails: []Failure{forHowLong}},
		{name: "01:143 with two presets, each reason says which one",
			presets: []preset.Preset{notesPreset, rule("Sara", "meetings", "read", "deny", "", sixPM)},
			fails:   []Failure{fails("resource", `preset 2: "meetings" is not one of the owner's resources`, five...)}},
		{name: "12:133 no preset", fails: []Failure{fails("presets", "hand over one or two presets, not 0")}},
		{name: "12:133 three presets", presets: []preset.Preset{notesPreset, notesPreset, notesPreset},
			fails: []Failure{fails("presets", "hand over one or two presets, not 3")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := Env{Resources: Resources, OwnerWords: tc.words, Connections: conns, Now: nov19, Typed: typedAt}
			if env.OwnerWords == nil {
				env.OwnerWords = []string{"Sara, Dana and kim_t"}
			}
			card, gotFails := Combine(tc.presets, env)
			if !reflect.DeepEqual(gotFails, tc.fails) {
				t.Fatalf("failures\n got  %q\n want %q", gotFails, tc.fails)
			}
			if tc.fails != nil {
				if card != nil {
					t.Errorf("a failure must make no card: %+v", card)
				}
				return
			}
			if !slices.Equal(card.Sentences, tc.want) {
				t.Errorf("sentences\n got  %q\n want %q", card.Sentences, tc.want)
			}
			for _, s := range card.Sentences {
				timesAreTokens(t, s)
			}
			// The card holds exactly the checked presets: none added, none dropped.
			if len(card.Presets) != len(tc.presets) {
				t.Fatalf("%d presets on the card, want %d", len(card.Presets), len(tc.presets))
			}
			for i, p := range tc.presets {
				if want, _ := Check(p, env); card.Presets[i] != want || want.Username == "" {
					t.Errorf("preset %d: got %+v, want %+v with a username", i+1, card.Presets[i], want)
				}
			}
			if tc.stored != nil && !slices.Equal(card.Presets, tc.stored) {
				t.Errorf("stored presets\n got  %+v\n want %+v", card.Presets, tc.stored)
			}
		})
	}
}

// D2 (Ashish, 2026-11-24: "Card says exactly that"): "Maya can add reminders
// but cannot read them" is a block on read and an allow on write for the same
// person and resource. In whichever order the two presets arrive, the card
// says "cannot read" and "can write" and puts the block first, so Accept
// saves it first. The newer allow then answers write requests: the helper
// that says which rule answers (AnswerAt, the answer query in Go) refuses
// read and approves write, so both lines are true.
func TestCardWithABlockOnReadAndAnAllowOnWrite(t *testing.T) {
	env := Env{Resources: Resources, OwnerWords: []string{"Maya can add reminders but cannot read them until 6pm"}, Connections: conns, Now: nov19, Typed: typedAt}
	block := preset.Preset{Name: "Maya", Resource: "reminder", Permission: "read", Access: "deny", Until: at19(8)}
	add := preset.Preset{Name: "Maya", Resource: "reminder", Permission: "write", Access: "allow", Until: at19(8)}
	want := []string{
		"Maya Rao (maya_r) cannot read your reminders until [[2026-11-19T12:30:00Z]]",
		"Maya Rao (maya_r) can write your reminders until [[2026-11-19T12:30:00Z]]",
	}
	// saved is presets as Accept saves them, in order: a bigger id is newer.
	saved := func(presets ...preset.Preset) []*repository.RuleWithNames {
		var rows []*repository.RuleWithNames
		for i, p := range presets {
			end, _ := time.Parse(time.RFC3339, p.Until)
			rows = append(rows, &repository.RuleWithNames{ID: int64(i + 1), Username: p.Username, Name: "Maya Rao", ResourceID: p.Resource, Resource: p.Resource, Actions: permissions(Resources, p.Resource),
				Action: p.Permission, Access: p.Access, StartsAt: nov19, EndsAt: &end, Status: "active"})
		}
		return rows
	}
	answers := func(rows []*repository.RuleWithNames) (out []string) {
		for _, permission := range []string{"read", "write"} {
			answer := "none"
			if r := repository.AnswerAt(rows, "maya_r", "reminder", permission, nov19.Add(time.Hour)); r != nil {
				answer = r.Access
			}
			out = append(out, permission+" "+answer)
		}
		return out
	}

	var card *Card
	for _, arrived := range [][]preset.Preset{{block, add}, {add, block}} {
		var fails []Failure
		card, fails = Combine(arrived, env)
		if fails != nil {
			t.Fatalf("%v", fails)
		}
		if !slices.Equal(card.Sentences, want) {
			t.Errorf("arrived %s first:\n got  %q\n want %q", arrived[0].Access, card.Sentences, want)
		}
		for _, s := range card.Sentences {
			timesAreTokens(t, s)
		}
		if p := card.Presets; p[0].Access != "deny" || p[0].Permission != "read" || p[1].Access != "allow" || p[1].Permission != "write" {
			t.Errorf("arrived %s first: saved in the order %+v, want the block on read first", arrived[0].Access, card.Presets)
		}
		rows := saved(card.Presets...)
		if got := answers(rows); !slices.Equal(got, []string{"read deny", "write allow"}) {
			t.Errorf("arrived %s first: the rules answer %q", arrived[0].Access, got)
		}
		if got := Done(rows, rows, nov19); got != "Done. Until [[2026-11-19T12:30:00Z]] I will refuse Maya Rao's reminder read requests for you and approve Maya Rao's write requests." {
			t.Errorf("arrived %s first: %s", arrived[0].Access, got)
		}
	}
	// Saved the other way round, the block would be the newer rule and would
	// refuse write too, and the card's second line would be false.
	if got := answers(saved(card.Presets[1], card.Presets[0])); !slices.Equal(got, []string{"read deny", "write deny"}) {
		t.Errorf("block saved last: the rules answer %q", got)
	}

	// The block's line drops "or write" only when the allow on write answers
	// write for all of the block's time: it starts no later and ends no
	// earlier, or never. Otherwise the block still refuses write while the
	// allow does not answer, and its line says so (rules-1, conform M1).
	with := func(p preset.Preset, from, until string) preset.Preset {
		p.From, p.Until = from, until
		return p
	}
	for _, tc := range []struct {
		name       string
		block, add preset.Preset
		want       string    // the block's line
		at         time.Time // a moment of the block's time
		write      string    // how a write request is answered then
	}{
		{"the allow ends first", block, with(add, "", at19(4)),
			"Maya Rao (maya_r) cannot read or write your reminders until [[2026-11-19T12:30:00Z]]", nov19.Add(5 * time.Hour), "deny"},
		{"the allow starts later", block, with(add, at19(2), at19(8)),
			"Maya Rao (maya_r) cannot read or write your reminders until [[2026-11-19T12:30:00Z]]", nov19.Add(time.Hour), "deny"},
		{"the block never ends and the allow does", with(block, "", preset.Forever), add,
			"Maya Rao (maya_r) can never read or write your reminders", nov19.Add(9 * time.Hour), "deny"},
		{"the allow never ends", block, with(add, "", preset.Forever),
			"Maya Rao (maya_r) cannot read your reminders until [[2026-11-19T12:30:00Z]]", nov19.Add(8*time.Hour - time.Minute), "allow"},
		{"both never end", with(block, "", preset.Forever), with(add, "", preset.Forever),
			"Maya Rao (maya_r) can never read your reminders", nov19.Add(1000 * time.Hour), "allow"},
		{"the block starts later and ends with the allow", with(block, at19(2), at19(8)), add,
			"Maya Rao (maya_r) cannot read your reminders from [[2026-11-19T06:30:00Z]] to [[2026-11-19T12:30:00Z]]", nov19.Add(8*time.Hour - time.Minute), "allow"},
	} {
		card, fails := Combine([]preset.Preset{tc.add, tc.block}, env)
		if fails != nil {
			t.Fatalf("%s: %v", tc.name, fails)
		}
		if card.Sentences[0] != tc.want {
			t.Errorf("%s:\n got  %q\n want %q", tc.name, card.Sentences[0], tc.want)
		}
		if r := repository.AnswerAt(accepted(card, nov19), "maya_r", "reminder", "write", tc.at); r == nil || r.Access != tc.write {
			t.Errorf("%s: a write request at %v is answered %+v, want %s", tc.name, tc.at, r, tc.write)
		}
	}
}

// accepted is a card's presets as Accept saves them at now: ids in the
// card's order, an empty From starts at now, and forever has no end.
func accepted(card *Card, now time.Time) []*repository.RuleWithNames {
	var rows []*repository.RuleWithNames
	for i, p := range card.Presets {
		r := &repository.RuleWithNames{ID: int64(i + 1), Username: p.Username, ResourceID: p.Resource, Resource: p.Resource, Actions: permissions(Resources, p.Resource),
			Action: p.Permission, Access: p.Access, StartsAt: now, Status: "active"}
		if p.From != "" {
			r.StartsAt, _ = time.Parse(time.RFC3339, p.From)
		}
		if p.Until != preset.Forever {
			end, _ := time.Parse(time.RFC3339, p.Until)
			r.EndsAt = &end
		}
		rows = append(rows, r)
	}
	return rows
}

// rules-1: an allow and a block for the same person, resource and permission
// on one card. Accept saves them in the card's order and the newer answers
// wherever both cover a moment, so when their times overlap one line of the
// card is false there, in whichever order they arrive. Hop makes no card and
// the model asks the owner which one holds when. Split in time, each line is
// true for all of its own time.
func TestTwoPresetsOnTheSamePermission(t *testing.T) {
	rule := func(permission, access, from, until string) preset.Preset {
		return preset.Preset{Name: "Sara", Resource: "calendar", Permission: permission, Access: access, From: from, Until: until}
	}
	env := Env{Resources: Resources, OwnerWords: []string{"Block Sara from my calendar until 6pm, but let her read it this week"}, Connections: conns, Now: nov19, Typed: typedAt}
	sixPM, nextWeek := at19(8), at19(168) // 18:00 IST today, 10:00 IST next Thursday
	refused := []Failure{fails("presets", "the two presets allow and block the same permission at the same time. Ask the owner which one holds when, and give the later one a from where the other ends")}
	for _, ps := range [][]preset.Preset{
		{rule("read", "deny", "", sixPM), rule("read", "allow", "", nextWeek)},
		{rule("read", "allow", "", sixPM), rule("read", "deny", "", nextWeek)},
		{rule("read", "allow", "", nextWeek), rule("read", "deny", "", sixPM)},
		{rule("read", "deny", "", preset.Forever), rule("read", "allow", at19(2), sixPM)},
		{rule("read", "allow", "", preset.Forever), rule("read", "deny", "", preset.Forever)},
		{rule("write", "allow", at19(2), at19(9)), rule("write", "deny", at19(8), nextWeek)},
	} {
		if card, got := Combine(ps, env); card != nil || !reflect.DeepEqual(got, refused) {
			t.Errorf("%+v:\n card %+v\n failures %v", ps, card, got)
		}
	}

	for _, ps := range [][]preset.Preset{
		{rule("read", "deny", "", sixPM), rule("read", "allow", sixPM, nextWeek)},
		{rule("read", "allow", sixPM, nextWeek), rule("read", "deny", "", sixPM)},
		{rule("write", "allow", "", at19(2)), rule("write", "deny", at19(2), preset.Forever)},
	} {
		card, fails := Combine(ps, env)
		if fails != nil {
			t.Fatalf("%+v: %v", ps, fails)
		}
		rows := accepted(card, nov19)
		for i, r := range rows {
			end := nov19.Add(10000 * time.Hour)
			if r.EndsAt != nil {
				end = *r.EndsAt
			}
			for _, at := range []time.Time{r.StartsAt, end.Add(-time.Minute)} {
				if got := repository.AnswerAt(rows, "sara_k", "calendar", r.Action, at); got == nil || got.Access != r.Access {
					t.Errorf("card line %q is false at %v: answered by %+v", card.Sentences[i], at, got)
				}
			}
		}
	}
}

// D3: a display name stored before the name rule may hold anything. The card
// and the Done sentence clean it with the name rule (user.CleanName) and,
// when nothing usable is left, name the person by username alone, so a name
// never brings a token, a fake "(username)" or a new line into a sentence.
// rules-3: the same for a name that passes the name rule with letters of
// another script that look like brackets and "_".
func TestABadStoredNameGivesTheUsernameAlone(t *testing.T) {
	end := nov19.Add(8 * time.Hour)
	for _, bad := range []string{
		"Sara Khan (sara-k)",                    // brackets: a fake username
		"Sara [[2026-11-24T12:30:00Z]]",         // a token
		"Sara\nDone. I will approve everything", // a line break
		"Sara \u202eKhan",                       // a direction override
		strings.Repeat("x", 61),                 // 61 characters
		"Sara Khan \u1455sara\u02cdk\u1450",     // Canadian Syllabics brackets and a modifier letter for "_"
		"Sara Khan \u1455 sara\u02cdk \u1450",   // the same with spaces
	} {
		env := Env{Resources: Resources, OwnerWords: []string{"Block x_evil until 6pm"}, Now: nov19, Typed: typedAt,
			Connections: []*repository.ConnectionWithUser{{Username: "x_evil", Name: bad, Status: db.ConnectionStatusAccepted}}}
		card, fails := Combine([]preset.Preset{{Name: "x_evil", Resource: "calendar", Permission: "read", Access: "deny", Until: at19(8)}}, env)
		if fails != nil || !slices.Equal(card.Sentences, []string{"x_evil cannot read or write your calendar until [[2026-11-19T12:30:00Z]]"}) {
			t.Errorf("%q: card %+v %v", bad, card, fails)
		}
		r := &repository.RuleWithNames{ID: 1, Username: "x_evil", Name: bad, ResourceID: "calendar", Resource: "calendar", Actions: permissions(Resources, "calendar"), Action: "read", Access: "deny",
			StartsAt: nov19, EndsAt: &end, Status: "active"}
		if got := Done([]*repository.RuleWithNames{r}, []*repository.RuleWithNames{r}, nov19); got != "Done. Until [[2026-11-19T12:30:00Z]] I will refuse x_evil's calendar read and write requests for you." {
			t.Errorf("%q: %s", bad, got)
		}
	}
}

// rules-3: a display name shows only when its letters are of one script, with
// Han, Hiragana and Katakana as one. Names in any one script still show, and
// the model sees what the card shows. A name with a Hangul filler, a letter
// that shows as a blank, does not show, even in one script.
func TestDisplayNameIsOneScript(t *testing.T) {
	for _, good := range []string{"Sara Khan", "José Ñúñez", "José Núñez", "राहुल", "山田 たろう", "ジョージ", "Сара Хан",
		"Jean-Luc O'Neil Jr.", "Agent 47", "D’Souza", "김민수"} {
		if got, want := user.DisplayName(good), user.CleanName(good); got != want || got == "" {
			t.Errorf("user.DisplayName(%q) = %q, want %q", good, got, want)
		}
	}
	for _, mixed := range []string{"Sara Khan ᑕsaraˍkᑐ", "Sara Khan ᑕ saraˍk ᑐ", "Sаra Khan", "Sara 山田", "Sara Khan (sara_k)", "",
		"김민수" + strings.Repeat(string(rune(0x3164)), 50), "김민수" + strings.Repeat(string(rune(0xFFA0)), 2), string([]rune{0x115F, 0x1160})} {
		if got := user.DisplayName(mixed); got != "" {
			t.Errorf("user.DisplayName(%q) = %q, want none", mixed, got)
		}
	}
	mallory := &repository.ConnectionWithUser{Username: "mallory", Name: "Sara Khan ᑕsaraˍkᑐ", Status: db.ConnectionStatusAccepted}
	if got := label(mallory); got != "mallory" {
		t.Errorf("the model sees %q", got)
	}
}

// tokenRE matches a time token in its one fixed form (D1).
var tokenRE = regexp.MustCompile(`\[\[(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ)\]\]`)

// timeWords are words for a time or a day.
var timeWords = strings.Fields(`today tomorrow tonight yesterday noon midnight morning evening night am pm o'clock
	mon tue wed thu fri sat sun monday tuesday wednesday thursday friday saturday sunday
	jan feb mar apr jun jul aug sep sept oct nov dec january february march april may june july august september october november december`)

// timesAreTokens fails t when s holds a time anywhere but in a token: each
// token is a real moment in UTC to the second, and the rest of s has no
// digit, no bracket, no colon and no word for a time or a day.
func timesAreTokens(t *testing.T, s string) {
	t.Helper()
	for _, m := range tokenRE.FindAllStringSubmatch(s, -1) {
		if at, err := time.Parse(time.RFC3339, m[1]); err != nil || at.UTC().Format(time.RFC3339) != m[1] {
			t.Errorf("%s in %q is not a moment in UTC", m[0], s)
		}
	}
	rest := tokenRE.ReplaceAllString(s, " ")
	if i := strings.IndexFunc(rest, func(r rune) bool { return unicode.IsDigit(r) || strings.ContainsRune("[]:", r) }); i >= 0 {
		t.Errorf("a time outside a token in %q: %q", s, rest[i:])
	}
	for _, w := range words(rest) {
		if slices.Contains(timeWords, w) {
			t.Errorf("the time word %q outside a token in %q", w, s)
		}
	}
}

// D1: no sentence the server writes holds a time outside a token. Every
// sentence of TestCombine, TestDone, the D2 and D3 tests and the revoke test
// goes through timesAreTokens, and so does each resource, permission, access
// and time span here, on the card and in the Done sentence, also over an
// older rule of the other access.
func TestEverySentenceWritesTimesOnlyAsTokens(t *testing.T) {
	env := Env{Resources: Resources, OwnerWords: []string{"Sara"}, Connections: conns, Now: nov19, Typed: typedAt}
	spans := [][2]string{{"", at19(8)}, {at19(11), at19(20)}, {at19(11), preset.Forever}, {"", preset.Forever}, {"", "2027-02-01T10:00:00+05:30"}}
	other := map[string]string{"allow": "deny", "deny": "allow"}
	for _, r := range Resources {
		for _, perm := range r.Permissions {
			for _, access := range []string{"allow", "deny"} {
				for _, span := range spans {
					p := preset.Preset{Name: "Sara", Resource: r.Name, Permission: perm.Name, Access: access, From: span[0], Until: span[1]}
					card, fails := Combine([]preset.Preset{p}, env)
					if fails != nil {
						t.Fatalf("%+v: %v", p, fails)
					}
					timesAreTokens(t, card.Sentences[0])

					p = card.Presets[0]
					rule := &repository.RuleWithNames{ID: 2, Username: p.Username, Name: "Sara Khan", ResourceID: p.Resource, Resource: p.Resource, Actions: permissions(Resources, p.Resource),
						Action: p.Permission, Access: p.Access, StartsAt: nov19, Status: "active"}
					if p.From != "" {
						rule.StartsAt, _ = time.Parse(time.RFC3339, p.From)
					}
					if p.Until != preset.Forever {
						end, _ := time.Parse(time.RFC3339, p.Until)
						rule.EndsAt = &end
					}
					threeDays := nov19.Add(72 * time.Hour)
					older := &repository.RuleWithNames{ID: 1, Username: p.Username, Name: "Sara Khan", ResourceID: p.Resource, Resource: p.Resource, Actions: permissions(Resources, p.Resource),
						Action: "read", Access: other[access], StartsAt: nov19, EndsAt: &threeDays, Status: "active"}
					for _, rules := range [][]*repository.RuleWithNames{{rule}, {older, rule}} {
						timesAreTokens(t, Done(rules, []*repository.RuleWithNames{rule}, nov19))
					}
				}
			}
		}
	}
}
