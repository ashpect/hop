package client

// Custom resources on this device (contract parts 2 and 4): the draft that
// Claude Code proposes through hop mcp, its checks, the argument template,
// the limits of each param, and the device's own store of what is live and
// what waits for the owner.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// Draft is a custom resource as hop_propose_resource takes it (contract 2.1).
type Draft struct {
	Name     string        `json:"name"`
	Replaces string        `json:"replaces,omitempty"`
	Server   DraftServer   `json:"server"`
	Actions  []DraftAction `json:"actions"`
}

// DraftServer is where the tools are: a claude.ai connector, or a url.
type DraftServer struct {
	Kind string `json:"kind"`           // connector | url
	Name string `json:"name,omitempty"` // connector: as the owner knows it, for tools the Claude desktop app names with an id
	URL  string `json:"url,omitempty"`
}

// DraftAction is one action: one call of one tool.
type DraftAction struct {
	Name      string          `json:"name"`
	Does      string          `json:"does,omitempty"` // "" in a store from before it
	Prompt    string          `json:"prompt"`
	Changes   bool            `json:"changes"`
	Effect    string          `json:"effect,omitempty"`   // with changes: "put events in your calendar"
	Question  bool            `json:"question,omitempty"` // an ask: it needs a question and gives text
	Tool      string          `json:"tool"`
	Params    []DraftParam    `json:"params"`
	Arguments json.RawMessage `json:"arguments"`
	Fields    []wire.Field    `json:"fields,omitempty"` // none for a question

	answer string // hop's own integrations: which of answers writes the answer; no agent can set it
}

// DraftParam is one typed param, with its limits (decision D-7). Days are
// read as numbers so that a part of a day is said plainly (F18).
type DraftParam struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"` // date | number | one_of
	Choices   []string `json:"choices,omitempty"`
	DaysBack  *float64 `json:"days_back,omitempty"`
	DaysAhead *float64 `json:"days_ahead,omitempty"`
	Least     *float64 `json:"least,omitempty"`
	Most      *float64 `json:"most,omitempty"`
}

const (
	customAgent = "Claude Code"
	customAbout = "Set up by Claude Code"
	maxCustom   = 20 // custom resources on one device, live or waiting
	maxArgs     = 8192
	maxDepth    = 8
)

var (
	actionNameRule = regexp.MustCompile(`^[a-z][a-z0-9 '-]{0,63}$`)
	fieldNameRule  = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	toolPartRule   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	ownToolRule    = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`) // Claude Code writes a dot as _
	numberRule     = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	dateRule       = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	holeRule       = regexp.MustCompile(`^([a-z0-9_]{1,40})(?:([+-])([0-9]+)|(:number))?$`)
)

// decodeDraft reads the tool's arguments (step 1 of 3.6). It gives the
// reason of a refusal, or "".
func decodeDraft(raw json.RawMessage) (Draft, string) {
	var d Draft
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, "the draft is not the JSON this tool takes: " + err.Error() + "."
	}
	// The server trims names; so does hop, so the store and the server agree.
	d.Name, d.Replaces = strings.TrimSpace(d.Name), strings.TrimSpace(d.Replaces)
	var said struct {
		Actions []struct {
			Changes *bool `json:"changes"`
		} `json:"actions"`
	}
	json.NewDecoder(bytes.NewReader(raw)).Decode(&said)
	for i := range d.Actions {
		a := &d.Actions[i]
		a.Name = strings.Join(strings.Fields(a.Name), " ")
		a.Prompt = strings.ReplaceAll(a.Prompt, "\r\n", "\n")
		if said.Actions[i].Changes == nil {
			return d, fmt.Sprintf("say of %s whether its call changes anything: changes is true or false.", a.Name)
		}
	}
	if scheme, rest, ok := strings.Cut(d.Server.URL, "://"); ok {
		d.Server.URL = strings.ToLower(scheme) + "://" + rest
	}
	if d.Server.Name = strings.TrimSpace(d.Server.Name); d.Server.Name != "" {
		for i := range d.Actions {
			d.Actions[i].Tool = connectorTool(d.Server.Name, d.Actions[i].Tool)
		}
	}
	return d, ""
}

const claudeTool = "mcp__claude_ai_"

// connectorTool is a tool's full name in a run. The Claude desktop app names
// a connector's tools with an id: only its shown name says which one it is.
func connectorTool(connector, tool string) string {
	if strings.HasPrefix(tool, claudeTool) {
		return tool
	}
	if rest, ok := strings.CutPrefix(tool, "mcp__"); ok {
		if _, own, ok := strings.Cut(rest, "__"); ok { // as splitTool: a tool's own name may have a __
			tool = own
		}
	}
	return "mcp__" + shownPart("claude.ai "+strings.TrimPrefix(connector, "claude.ai ")) + "__" + tool
}

// checkDraft is every check of the draft's form, F1 to F28 and N1, in the
// order of the contract's table.
func checkDraft(d *Draft) string {
	if problem := checkForm(d); problem != "" {
		return problem
	}
	if strings.Contains(d.Server.URL, "${") {
		return "the url must be the address as it is: Claude Code would fill in ${...} from this Mac's environment."
	}
	if problem := checkHidden(*d); problem != "" {
		return problem
	}
	for _, a := range d.Actions {
		if !a.Changes && changesByName(a.Tool) {
			return fmt.Sprintf("%s calls %s, which by its name changes something. Set changes to true, and say in effect what people the owner allows can do.", a.Name, a.Tool)
		}
		if problem := checkTemplate(a); problem != "" {
			return problem
		}
	}
	return ""
}

// checkHidden refuses a character nobody can see in any text of the draft: the
// owner reads the draft, so what it holds must be what it looks like. A name in
// replaces is one hop took before.
func checkHidden(d Draft) string {
	d.Replaces = ""
	data, _ := json.Marshal(d)
	v, _ := decodeTemplate(data)
	problem := ""
	look := func(s string) {
		if i := strings.IndexFunc(s, unseen); i >= 0 && problem == "" {
			r, _ := utf8.DecodeRuneInString(s[i:])
			problem = fmt.Sprintf("the draft has a character nobody can see, %U, after %q. Leave it out.", r, lastRunes(s[:i], 20))
		}
	}
	walk(v, look, look)
	return problem
}

// unseen says whether nobody can see a character. U+FE0F is left out: it
// belongs to ordinary emoji.
func unseen(r rune) bool {
	return r != '\ufe0f' && unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

func lastRunes(s string, n int) string {
	r := []rune(s)
	return string(r[max(0, len(r)-n):])
}

// nameIt ends the refusal of a tool that names no connector hop can find.
const nameIt = ` If it is a claude.ai connector, give its name as the owner knows it in server.name, such as "Google Calendar".`

// neither is N1: a kind of MCP server this version does not take.
func neither(given string) string {
	return "this version of hop takes two kinds of MCP server: a claude.ai connector, named by its tools (mcp__claude_ai_<connector>__<tool>), " +
		"or a server that needs no sign in, at an https address or on this Mac (http://localhost:<port>). " + given + " is neither. Servers from your own Claude Code settings come later."
}

// checkForm is F1 to F20 and N1: the client's copy of the server's rules
// (hop-backend/internal/app/client/check.go) and hop mcp's own. The watcher
// checks every live draft with it before it registers it.
func checkForm(d *Draft) string {
	if n := utf8.RuneCountInString(d.Name); n < 1 || n > 60 || strings.Contains(d.Name, "/") || strings.ContainsFunc(d.Name, unicode.IsControl) {
		return `the name must be 1 to 60 characters, with no "/".`
	}
	switch d.Server.Kind {
	case "connector", "url":
	default:
		return neither(fmt.Sprintf("The kind %q", d.Server.Kind))
	}
	if d.Server.Kind == "url" && !serverURL(d.Server.URL) {
		return "the url must be an https address of at most 500 characters, such as https://mcp.example.com/mcp, or a server on this Mac with its port, such as http://localhost:3000/mcp."
	}
	if (d.Server.Kind == "connector") == (d.Server.URL != "") {
		return "give a url for kind url only."
	}
	if d.Server.Kind == "url" && d.Server.Name != "" {
		return "give a server name for kind connector only."
	}
	if len(d.Actions) < 1 || len(d.Actions) > 8 {
		return "a resource has 1 to 8 actions."
	}
	names := map[string]bool{}
	firstAction, firstPart := "", ""
	for _, a := range d.Actions {
		if !actionNameRule.MatchString(a.Name) || strings.Contains(a.Name, "  ") || strings.HasSuffix(a.Name, " ") {
			return fmt.Sprintf(`the action name "%s" must be 1 to 64 characters of a-z, 0-9, spaces, ' and -, starting with a letter.`, a.Name)
		}
		if names[a.Name] {
			return fmt.Sprintf(`the action name "%s" is used twice.`, a.Name)
		}
		names[a.Name] = true
		if n := utf8.RuneCountInString(a.Prompt); n < 1 || n > 2000 || strings.ContainsFunc(a.Prompt, func(r rune) bool {
			return unicode.IsControl(r) && r != '\n' && r != '\t'
		}) {
			return fmt.Sprintf("the prompt of %s must be 1 to 2000 characters.", a.Name)
		}
		if utf8.RuneCountInString(a.Does) > 160 || strings.ContainsFunc(a.Does, unicode.IsControl) {
			return fmt.Sprintf("does of %s must be one line of at most 160 characters.", a.Name)
		}
		if utf8.RuneCountInString(a.Effect) > 100 || strings.ContainsFunc(a.Effect, unicode.IsControl) {
			return fmt.Sprintf("effect of %s must be one line of at most 100 characters.", a.Name)
		}
		if a.Effect != "" && !a.Changes {
			return fmt.Sprintf("%s changes nothing, so it has no effect. Leave effect out, or set changes to true.", a.Name)
		}
		if d.Server.Kind == "connector" {
			part, _, ok := splitTool(a.Tool)
			if !ok || len(a.Tool) > 200 {
				return fmt.Sprintf("the tool of %s must be a tool's full name as you see it, such as mcp__claude_ai_Google_Calendar__suggest_time.", a.Name) + nameIt
			}
			if !strings.HasPrefix(part, "claude_ai_") {
				return neither(a.Tool) + nameIt
			}
			if firstPart == "" {
				firstAction, firstPart = a.Name, part
			} else if part != firstPart {
				return fmt.Sprintf("all actions of one resource use tools of one MCP server: %s uses %s and %s uses %s.", firstAction, firstPart, a.Name, part)
			}
		} else if !ownToolRule.MatchString(a.Tool) {
			return fmt.Sprintf("the tool of %s must be the tool's own name as its server lists it, such as suggest_time.", a.Name)
		}
		if a.Question && (len(a.Params) > 0 || len(a.Fields) > 0) {
			return fmt.Sprintf("%s takes a question and gives text back, so its params are [] and it has no fields.", a.Name)
		}
		if len(a.Params) > 8 {
			return fmt.Sprintf("%s has at most 8 params.", a.Name)
		}
		params := map[string]bool{}
		for _, p := range a.Params {
			if problem := checkParam(a.Name, p, params); problem != "" {
				return problem
			}
		}
		if !a.Question && (len(a.Fields) < 1 || len(a.Fields) > 12 || slices.ContainsFunc(a.Fields, badField(a.Fields))) {
			return fmt.Sprintf("%s needs 1 to 12 fields, each with a name of 1 to 40 characters of a-z, 0-9 and _, used once, and an about of 1 to 100 characters.", a.Name)
		}
	}
	return ""
}

// checkParam is F14 to F19 for one param.
func checkParam(action string, p DraftParam, seen map[string]bool) string {
	if !fieldNameRule.MatchString(p.Name) || seen[p.Name] {
		return fmt.Sprintf(`the param "%s" of %s must be 1 to 40 characters of a-z, 0-9 and _, used once.`, p.Name, action)
	}
	seen[p.Name] = true
	switch p.Type {
	case "date", "number", "one_of":
	default:
		return fmt.Sprintf(`the param "%s" of %s must be of type date, number or one_of. Free text is not taken: a value could carry instructions.`, p.Name, action)
	}
	badChoice := func(c string) bool {
		n := utf8.RuneCountInString(c)
		return n < 1 || n > 60 || strings.TrimSpace(c) != c
	}
	if p.Type == "one_of" && (len(p.Choices) < 1 || len(p.Choices) > 20 || slices.ContainsFunc(p.Choices, badChoice)) {
		return fmt.Sprintf(`the param "%s" of %s needs 1 to 20 choices, each 1 to 60 characters with no space at an end.`, p.Name, action)
	}
	if p.Type != "one_of" && len(p.Choices) > 0 {
		return fmt.Sprintf(`the param "%s" of %s has choices, and only a one_of has them.`, p.Name, action)
	}
	days, bounds := p.DaysBack != nil || p.DaysAhead != nil, p.Least != nil || p.Most != nil
	if (days && p.Type != "date") || (bounds && p.Type != "number") {
		return "days_back and days_ahead are for a date param, least and most for a number param."
	}
	for _, v := range []*float64{p.DaysBack, p.DaysAhead} {
		if v != nil && (*v != math.Trunc(*v) || *v < 0 || *v > 3650) {
			return "days_back and days_ahead are whole numbers from 0 to 3650."
		}
	}
	if p.Type == "number" {
		least, most := orDefault(p.Least, 0), orDefault(p.Most, 1000000)
		if math.IsInf(least, 0) || math.IsNaN(least) || math.IsInf(most, 0) || math.IsNaN(most) || least > most {
			return "least must be a number not more than most."
		}
	}
	return ""
}

func badField(all []wire.Field) func(wire.Field) bool {
	return func(f wire.Field) bool {
		n, same := utf8.RuneCountInString(f.About), 0
		for _, g := range all {
			if g.Name == f.Name {
				same++
			}
		}
		return !fieldNameRule.MatchString(f.Name) || same > 1 || n < 1 || n > 100
	}
}

func orDefault(v *float64, def float64) float64 {
	if v == nil {
		return def
	}
	return *v
}

// serverURL is F3: an https address with a host, or a server on this Mac.
func serverURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || len(s) > 500 || u.Hostname() == "" {
		return false
	}
	if strings.HasPrefix(s, "https://") {
		return true
	}
	return strings.HasPrefix(s, "http://") && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") && u.Port() != ""
}

// splitTool reads a tool's full name, mcp__<server>__<tool>.
func splitTool(full string) (part, short string, ok bool) {
	rest, ok := strings.CutPrefix(full, "mcp__")
	if !ok {
		return "", "", false
	}
	part, short, ok = strings.Cut(rest, "__")
	return part, short, ok && toolPartRule.MatchString(part) && toolPartRule.MatchString(short)
}

// hole is one placeholder of a template string.
type hole struct {
	name  string
	shift int  // days, for a date
	num   bool // :number
	text  string
}

// piece is a template string's literal text, or one placeholder.
type piece struct {
	lit  string
	hole *hole
}

// pieces reads a template string (contract 2.4). bad is the text from a
// brace that is not a placeholder, {{ or }}, to the next }, at most 40
// characters.
func pieces(s string) (out []piece, bad string) {
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			out = append(out, piece{lit: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "{{"):
			lit.WriteByte('{')
			i += 2
		case strings.HasPrefix(s[i:], "}}"):
			lit.WriteByte('}')
			i += 2
		case s[i] == '}':
			return nil, "}"
		case s[i] == '{':
			end := strings.IndexByte(s[i+1:], '}')
			if end < 0 {
				return nil, cutRunes(s[i:], 40)
			}
			text := s[i+1 : i+1+end]
			m := holeRule.FindStringSubmatch(text)
			if m == nil {
				return nil, cutRunes(s[i:i+2+end], 40)
			}
			h := &hole{name: m[1], num: m[4] != "", text: text}
			if m[2] != "" {
				n, err := strconv.Atoi(m[3])
				if err != nil {
					n = math.MaxInt32
				}
				if m[2] == "-" {
					n = -n
				}
				h.shift = n
			}
			flush()
			out = append(out, piece{hole: h})
			i += end + 2
		default:
			lit.WriteByte(s[i])
			i++
		}
	}
	flush()
	return out, ""
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// decodeTemplate reads a template, numbers kept as written.
func decodeTemplate(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func depth(v any) int {
	d := 0
	switch v := v.(type) {
	case map[string]any:
		for _, c := range v {
			d = max(d, depth(c))
		}
		return d + 1
	case []any:
		for _, c := range v {
			d = max(d, depth(c))
		}
		return d + 1
	}
	return 0
}

// whole says whether Claude Code sends f with every digit: it reads the numbers
// of a call as JavaScript does, and past this one they lose digits.
func whole(f float64) bool { return math.Abs(f) <= 1<<53-1 }

// allWhole says whether every number of a template is.
func allWhole(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		for _, c := range v {
			if !allWhole(c) {
				return false
			}
		}
	case []any:
		return !slices.ContainsFunc(v, func(c any) bool { return !allWhole(c) })
	case json.Number:
		f, _ := v.Float64() // one too big for a float64 is infinite
		return whole(f)
	}
	return true
}

// walk visits every key and every string of a template, keys sorted.
func walk(v any, key func(string), str func(string)) {
	switch v := v.(type) {
	case map[string]any:
		ks := make([]string, 0, len(v))
		for k := range v {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			key(k)
			walk(v[k], key, str)
		}
	case []any:
		for _, c := range v {
			walk(c, key, str)
		}
	case string:
		str(v)
	}
}

// checkTemplate is F21 to F28 for one action: of every problem in its
// arguments, the one earliest in the contract's table is said.
func checkTemplate(a DraftAction) string {
	v, err := decodeTemplate(a.Arguments)
	obj, isObj := v.(map[string]any)
	var sent bytes.Buffer // as API.Call sends it, and the server counts it
	cerr := json.Compact(&sent, a.Arguments)
	if err != nil || !isObj || cerr != nil || sent.Len() > maxArgs || depth(obj) > maxDepth {
		return fmt.Sprintf("the arguments of %s must be a JSON object of at most %d bytes and %d levels.", a.Name, maxArgs, maxDepth)
	}
	if !allWhole(obj) {
		return fmt.Sprintf("in the arguments of %s, a number is past 9007199254740991, and Claude Code would change its last digits. Write it in quotes if the tool takes text there.", a.Name)
	}
	types := map[string]DraftParam{}
	var names []string
	for _, p := range a.Params {
		types[p.Name] = p
		names = append(names, p.Name)
	}
	list := "it has none"
	if len(names) > 0 {
		list = listWith(names, " and ")
	}
	rank, said := 99, ""
	say := func(r int, s string) {
		if r < rank {
			rank, said = r, s
		}
	}
	used := map[string]bool{}
	in := "in the arguments of " + a.Name + ", "
	walk(obj, func(k string) {
		if strings.ContainsAny(k, "{}") {
			say(27, in+"placeholders go in values, not in names.")
		}
	}, func(s string) {
		ps, bad := pieces(s)
		if bad != "" {
			say(22, fmt.Sprintf(`%s"%s" is not a placeholder. Write {name}, {name+N}, {name-N} or {name:number} with the name of one of its params (%s), and {{ or }} for a brace.`, in, bad, list))
			return
		}
		for _, pc := range ps {
			h := pc.hole
			if h == nil {
				continue
			}
			p, ok := types[h.name]
			switch {
			case !ok:
				its := "It has no params."
				if len(names) > 0 {
					its = "Its params are " + listWith(names, " and ") + "."
				}
				say(23, fmt.Sprintf("%s{%s} names no param. %s", in, h.name, its))
				continue
			case h.shift != 0 && (p.Type != "date" || h.shift < -366 || h.shift > 366):
				say(24, fmt.Sprintf("%s{%s} shifts a param that is not a date, or by more than 366 days.", in, h.text))
			case h.text != h.name && h.shift == 0 && !h.num: // {p+0} or {p-0}
				say(24, fmt.Sprintf("%s{%s} shifts a param that is not a date, or by more than 366 days.", in, h.text))
			case h.num && !numeric(p):
				say(25, fmt.Sprintf("%s{%s:number} is for a number param, or a one_of whose choices are all numbers, none past 9007199254740991.", in, h.name))
			case h.num && len(ps) != 1:
				say(26, fmt.Sprintf(`%s"{%s:number}" must be the whole string.`, in, h.name))
			}
			used[h.name] = true
		}
	})
	if said != "" {
		return said
	}
	for _, p := range a.Params {
		if !used[p.Name] {
			return fmt.Sprintf("the param %s of %s is not used in its arguments. Every param must be used, or the asker's value would change nothing.", p.Name, a.Name)
		}
	}
	return ""
}

// numeric says whether {p:number} may stand for p.
func numeric(p DraftParam) bool {
	switch p.Type {
	case "number":
		return whole(orDefault(p.Least, 0)) && whole(orDefault(p.Most, 1000000))
	case "one_of":
		return !slices.ContainsFunc(p.Choices, func(c string) bool {
			f, _ := strconv.ParseFloat(c, 64)
			return !numberRule.MatchString(c) || !whole(f)
		})
	}
	return false
}

// fill fills an action's template with values that passed their checks.
// The result is compact JSON, keys sorted.
func fill(a DraftAction, values map[string]string) (json.RawMessage, error) {
	v, err := decodeTemplate(a.Arguments)
	if err != nil {
		return nil, err
	}
	filled, err := fillValue(v, values)
	if err != nil {
		return nil, err
	}
	if !allWhole(filled) { // a draft from before this was checked
		return nil, errors.New("a number that Claude Code would change")
	}
	return json.Marshal(filled)
}

func fillValue(v any, values map[string]string) (any, error) {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, c := range v {
			f, err := fillValue(c, values)
			if err != nil {
				return nil, err
			}
			out[k] = f
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, c := range v {
			f, err := fillValue(c, values)
			if err != nil {
				return nil, err
			}
			out[i] = f
		}
		return out, nil
	case string:
		ps, bad := pieces(v)
		if bad != "" {
			return nil, errors.New("not a placeholder: " + bad)
		}
		var b strings.Builder
		for _, pc := range ps {
			h := pc.hole
			if h == nil {
				b.WriteString(pc.lit)
				continue
			}
			val, ok := values[h.name]
			if !ok {
				return nil, errors.New("no value for " + h.name)
			}
			switch {
			case h.num:
				f, err := strconv.ParseFloat(val, 64)
				if err != nil || len(ps) != 1 {
					return nil, errors.New("not a number: " + h.name)
				}
				return json.Number(strconv.FormatFloat(f, 'f', -1, 64)), nil
			case h.shift != 0:
				day, err := time.Parse(time.DateOnly, val)
				if err != nil {
					return nil, errors.New("not a date: " + h.name)
				}
				b.WriteString(day.AddDate(0, 0, h.shift).Format(time.DateOnly))
			default:
				b.WriteString(val)
			}
		}
		return b.String(), nil
	}
	return v, nil
}

// fillDefaults writes each limit's default into the draft (contract 2.5), so
// the store and the server copy always say which limits hold.
func fillDefaults(d *Draft) {
	d.Replaces = ""
	for i := range d.Actions {
		a := &d.Actions[i]
		if a.Params == nil {
			a.Params = []DraftParam{}
		}
		for j := range a.Params {
			p := &a.Params[j]
			set := func(v **float64, def float64) {
				if *v == nil {
					*v = &def
				}
			}
			switch p.Type {
			case "date":
				set(&p.DaysBack, 0)
				set(&p.DaysAhead, 60)
			case "number":
				set(&p.Least, 0)
				set(&p.Most, 1000000)
			}
		}
	}
}

// valueProblems is checks 8 and 9 of a run (contract 6.3): each value fits
// its type, then each is within its limits. today is this Mac's date.
func valueProblems(params []DraftParam, values map[string]string, today time.Time) string {
	for _, p := range params {
		v := values[p.Name]
		switch p.Type {
		case "date":
			if _, err := time.Parse(time.DateOnly, v); err != nil || !dateRule.MatchString(v) {
				return p.Name + " must be a date such as 2026-12-18."
			}
		case "number":
			if f, err := strconv.ParseFloat(v, 64); err != nil || !numberRule.MatchString(v) || math.IsInf(f, 0) || math.IsNaN(f) {
				return p.Name + " must be a number."
			}
		case "one_of":
			if !slices.Contains(p.Choices, v) {
				return p.Name + " must be one of: " + strings.Join(p.Choices, ", ") + "."
			}
		}
	}
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	for _, p := range params {
		v := values[p.Name]
		switch p.Type {
		case "date":
			from, to := day.AddDate(0, 0, -int(orDefault(p.DaysBack, 0))), day.AddDate(0, 0, int(orDefault(p.DaysAhead, 60)))
			if d, _ := time.Parse(time.DateOnly, v); d.Before(from) || d.After(to) {
				return fmt.Sprintf("%s must be a date from %s to %s.", p.Name, from.Format(time.DateOnly), to.Format(time.DateOnly))
			}
		case "number":
			least, most := orDefault(p.Least, 0), orDefault(p.Most, 1000000)
			if f, _ := strconv.ParseFloat(v, 64); f < least || f > most {
				return fmt.Sprintf("%s must be a number from %s to %s.", p.Name, numberWords(least), numberWords(most))
			}
		}
	}
	return ""
}

func numberWords(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// samples are the dry run's values (contract 2.5).
func samples(params []DraftParam, today time.Time) map[string]string {
	out := map[string]string{}
	for _, p := range params {
		switch p.Type {
		case "date":
			day := today
			if orDefault(p.DaysAhead, 60) >= 1 {
				day = today.AddDate(0, 0, 1)
			}
			out[p.Name] = day.Format(time.DateOnly)
		case "number":
			least, most := orDefault(p.Least, 0), orDefault(p.Most, 1000000)
			if least == 0 && most >= 1 {
				least = 1
			}
			out[p.Name] = numberWords(least)
		case "one_of":
			out[p.Name] = p.Choices[0]
		}
	}
	return out
}

// listWith joins a list as the server's words do: "a, b and c".
func listWith(xs []string, last string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + last + xs[len(xs)-1]
}

// labelOf is the server in words, as the server's ServerWords says it.
func labelOf(s wire.ProposalServer) string {
	if s.Kind == "url" {
		u, _ := url.Parse(s.URL)
		return "the server at " + u.Hostname()
	}
	return strings.TrimPrefix(s.Name, "claude.ai ")
}

// shownPart is a connector's shown name as it is in its tools' names:
// claude.ai Google Calendar is claude_ai_Google_Calendar.
func shownPart(name string) string {
	part := strings.Map(func(r rune) rune {
		if r < 128 && (r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return '_'
	}, name)
	if strings.HasPrefix(name, "claude.ai ") { // Claude Code writes these with no _ twice in a row, or at an end
		part = strings.Join(strings.FieldsFunc(part, func(r rune) bool { return r == '_' }), "_")
	}
	return part
}

// needsOf and givesOf are what an action needs and gives, as the server holds it.
func needsOf(a DraftAction) wire.Needs {
	if a.Question {
		return wire.Needs{Kind: "question"}
	}
	if len(a.Params) == 0 {
		return wire.Needs{Kind: "nothing"}
	}
	n := wire.Needs{Kind: "params"}
	for _, p := range a.Params {
		n.Params = append(n.Params, wire.Param{Name: p.Name, Type: p.Type, Choices: p.Choices})
	}
	return n
}

func givesOf(a DraftAction) wire.Gives {
	if a.Question {
		return wire.Gives{Kind: "text"}
	}
	return wire.Gives{Kind: "fields", Fields: a.Fields}
}

// proposalActions are the draft's actions as the server keeps them (5.2).
func proposalActions(d Draft) []wire.ProposalAction {
	var out []wire.ProposalAction
	for _, a := range d.Actions {
		tool := a.Tool
		if d.Server.Kind == "connector" {
			_, tool, _ = splitTool(a.Tool)
		}
		pa := wire.ProposalAction{Name: a.Name, Prompt: a.Prompt, Does: a.Does, Effect: a.Effect, Changes: a.Changes, Tool: tool, Arguments: a.Arguments,
			Needs: needsOf(a), Gives: givesOf(a)}
		for _, p := range a.Params {
			var l wire.Limit
			switch p.Type {
			case "date":
				back, ahead := int(orDefault(p.DaysBack, 0)), int(orDefault(p.DaysAhead, 60))
				l.DaysBack, l.DaysAhead = &back, &ahead
			case "number":
				least, most := orDefault(p.Least, 0), orDefault(p.Most, 1000000)
				l.Least, l.Most = &least, &most
			default:
				continue
			}
			if pa.Limits == nil {
				pa.Limits = map[string]wire.Limit{}
			}
			pa.Limits[p.Name] = l
		}
		out = append(out, pa)
	}
	return out
}

// Live is a custom resource's definition on this device: the draft its
// agent handed in, the server it found, and each action's tools (4.2).
type Live struct {
	ProposalID string              `json:"proposal_id"`
	Draft      Draft               `json:"draft"`
	Server     wire.ProposalServer `json:"server"`
	Account    string              `json:"-"` // connector: who Claude Code was signed in as at the dry run; "" when it did not say. Kept in sideStore
	Actions    []LiveAction        `json:"actions"`
}

// another says whether account, who Claude Code is signed in as now, is
// known to be another than the one this was tried with: a connector of the
// same name then opens somebody else's calendar.
func (l Live) another(account string) bool {
	return l.Account != "" && account != "" && !strings.EqualFold(l.Account, account)
}

const otherAccount = "Claude Code is signed in to another claude.ai account than when this was set up."

// LiveAction is an action's tool as the run names it, and the server's other
// tools, kept out of a real run.
type LiveAction struct {
	Name       string   `json:"name"`
	Tool       string   `json:"tool"`
	OtherTools []string `json:"other_tools"`
	Answer     string   `json:"answer,omitempty"` // which of hop's answers writes the one field, in place of the model
	Was        []string `json:"was,omitempty"`    // the earlier proposals in which it made this same call
}

// follow notes in l, approved now, which actions make the call they made in
// was. Until this device has registered l, which waits while its list cannot be
// sent, the server goes on naming the proposal of was: such an action runs all
// the same, with its new words. It is never looser than the server's own word on
// what is another call. It goes by was alone: a call that was changed, and
// changed back before any list was sent, is refused until this one is registered.
func (l *Live) follow(was Live) {
	call := func(a DraftAction) DraftAction {
		a.Does, a.Prompt, a.Changes, a.Effect, a.Fields = "", "", false, "", nil
		return a
	}
	for i := range l.Actions {
		is, now, _ := l.action(l.Actions[i].Name)
		had, before, ok := was.action(l.Actions[i].Name)
		if ok && l.Server == was.Server && !l.another(was.Account) && now.Tool == before.Tool && sameShape(call(is), call(had)) {
			l.Actions[i].Was = append(slices.Clone(before.Was), was.ProposalID)
		}
	}
}

// Waiting is a draft that waits for the owner.
type Waiting struct {
	ProposalID string `json:"proposal_id"`
	Kind       string `json:"kind"` // add | change
	SentAt     string `json:"sent_at"`
	Def        Live   `json:"def"`
	// Replaced is the waiting draft this one took the place of, with the one
	// that took the place of before it, and so on. Each is kept until the server
	// has answered about it: the server may never have got this one, or got it
	// first, and then the owner may still approve an old one.
	Replaced *Waiting `json:"replaced,omitempty"`
}

// answered goes by the server's states over a draft and the ones it took the
// place of, newest first. It gives those that may still be approved, the
// newest approved one, and the denied ones: nothing older counts after an
// approved one.
func (w *Waiting) answered(state map[string]string) (left, approved *Waiting, no []*Waiting) {
	if w == nil {
		return nil, nil, nil
	}
	left, approved, no = w.Replaced.answered(state)
	switch state[w.ProposalID] {
	case "approved":
		return nil, w, nil
	case "denied":
		return left, approved, append(no, w)
	case "replaced":
		return left, approved, no
	case "gone": // it may be on its way to the server still
		if sent, err := time.Parse(time.RFC3339, w.SentAt); err != nil || time.Since(sent) > 2*time.Minute {
			return left, approved, no
		}
	}
	w.Replaced = left
	return w, approved, no
}

type customEntry struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Agent   string   `json:"agent"`
	Live    *Live    `json:"live"`
	Waiting *Waiting `json:"waiting"`
}

type customStore struct {
	DeviceID  string        `json:"device_id"`
	Resources []customEntry `json:"resources"`
	Denied    []denied      `json:"denied,omitempty"` // the newest maxDenied, until the same name is proposed again
	Salt      []byte        `json:"-"`                // of the marks hop's server is told (saltedMark). Kept in sideStore
}

// sideStore is what the store must not lose, in a file of its own beside it. A
// hop mcp from before an update goes on in an open Claude Code session, and
// writes the store without the keys it does not know: without the account no run
// is held to it, and with another salt nothing looks the same to hop's server.
type sideStore struct {
	Salt     []byte            `json:"salt,omitempty"`
	Accounts map[string]string `json:"accounts,omitempty"` // Live.Account by proposal: a few bytes each, never pruned
}

// defs visits every definition of the store, live or waiting.
func (st *customStore) defs(visit func(l *Live)) {
	for i := range st.Resources {
		if l := st.Resources[i].Live; l != nil {
			visit(l)
		}
		for w := st.Resources[i].Waiting; w != nil; w = w.Replaced {
			visit(&w.Def)
		}
	}
}

// denied is a draft the owner said no to, for the agent that asks how it went.
type denied struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // add | change
	At   string `json:"at"`   // when this device learned it
}

const maxDenied = 5

// names are the names an entry goes by: its own, and a waiting draft's.
func (e customEntry) names() []string {
	out := []string{e.Name}
	if e.Waiting != nil {
		out = append(out, e.Waiting.Def.Draft.Name)
	}
	return out
}

// goesBy says whether name is one of them. The server's names have no case.
func (e customEntry) goesBy(name string) bool {
	return slices.ContainsFunc(e.names(), func(n string) bool { return strings.EqualFold(n, name) })
}

// action is a live definition's action by name.
func (l Live) action(name string) (DraftAction, LiveAction, bool) {
	i := slices.IndexFunc(l.Draft.Actions, func(a DraftAction) bool { return a.Name == name })
	j := slices.IndexFunc(l.Actions, func(a LiveAction) bool { return a.Name == name })
	if i < 0 || j < 0 {
		return DraftAction{}, LiveAction{}, false
	}
	return l.Draft.Actions[i], l.Actions[j], true
}

// resource is the live definition as the server takes it.
func (l Live) resource(key string) wire.ClientResource {
	cr := wire.ClientResource{Key: key, Name: l.Draft.Name, Kind: "custom", About: customAbout, Proposal: l.ProposalID}
	for _, a := range l.Draft.Actions {
		cr.Actions = append(cr.Actions, wire.Action{Name: a.Name, Needs: needsOf(a), Gives: givesOf(a)})
	}
	return cr
}

// Customs is this device's custom resources: the store (contract part 4).
type Customs struct {
	Home     string // HOP_CLIENT_HOME
	DeviceID string // config.json's
	API      *API   // the device's server; set in hop app, hop run and hop mcp

	mu     sync.Mutex
	warned bool              // the answers could not be read, and that was said
	left   map[string]string // a live one left out of the registration: name to the problem said
}

var errNoDevice = errors.New("this device has no id")

func (c *Customs) path(ext string) (string, error) {
	return deviceFile(c.Home, "custom", c.DeviceID, ext)
}

// deviceFile is a file of one device in a folder of the client home. The id
// is the server's word, so it is never a path.
func deviceFile(home, folder, deviceID, ext string) (string, error) {
	if deviceID == "" || filepath.Base(deviceID) != deviceID || strings.HasPrefix(deviceID, ".") {
		return "", errNoDevice
	}
	return filepath.Join(home, folder, deviceID+ext), nil
}

// readFile reads one of the device's files; a missing one leaves v as it is.
func (c *Customs) readFile(ext string, v any) error {
	p, err := c.path(ext)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(data, v)
	}
	return err
}

// read reads the store without the lock: a write is one rename, so it sees
// the old file or the new one. A missing file is an empty store. The side store
// is read last and written first, so it has the account of all that is seen.
func (c *Customs) read() (customStore, error) {
	st, side := customStore{DeviceID: c.DeviceID}, sideStore{}
	err := c.readFile(".json", &st)
	if err == nil {
		err = c.readFile(".side.json", &side)
	}
	st.Salt = side.Salt
	st.defs(func(l *Live) {
		l.Account = side.Accounts[l.ProposalID]
		l.mark()
	})
	return st, err
}

// update reads, changes and writes the store under its lock.
func (c *Customs) update(change func(st *customStore)) error {
	p, err := c.path(".json")
	if err != nil {
		return err
	}
	lockPath, _ := c.path(".lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close() // the lock goes with the file
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	st, err := c.read()
	if err != nil {
		return err
	}
	change(&st)
	st.DeviceID = c.DeviceID
	st.Resources = slices.DeleteFunc(st.Resources, func(e customEntry) bool { return e.Live == nil && e.Waiting == nil })
	if st.Resources == nil {
		st.Resources = []customEntry{}
	}
	var side sideStore
	if err := c.readFile(".side.json", &side); err != nil {
		return err
	}
	side.Salt = st.Salt
	st.defs(func(l *Live) {
		if l.Account != "" {
			if side.Accounts == nil {
				side.Accounts = map[string]string{}
			}
			side.Accounts[l.ProposalID] = l.Account
		}
	})
	if len(side.Salt)+len(side.Accounts) > 0 {
		data, _ := json.Marshal(side)
		beside, _ := c.path(".side.json")
		if err := writePrivate(beside, append(data, '\n')); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(p, append(data, '\n'))
}

// Answers asks the server about the waiting drafts, makes an approved one
// live and drops a denied one (steps 1 and 2 below). hop mcp calls it too.
func (c *Customs) Answers(ctx context.Context) {
	st, err := c.read()
	if err != nil {
		return
	}
	var ids []string
	for _, e := range st.Resources {
		for w := e.Waiting; w != nil; w = w.Replaced {
			ids = append(ids, w.ProposalID)
		}
	}
	if len(ids) == 0 || c.API == nil {
		return
	}
	var states wire.ProposalStates
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err = c.API.Call(ctx, "GET", "/api/v1/client/proposals?ids="+url.QueryEscape(strings.Join(ids, ",")), nil, &states)
	c.mu.Lock()
	said := c.warned
	c.warned = err != nil
	c.mu.Unlock()
	if err != nil {
		if !said {
			slog.Warn("the answers to custom resources could not be read; trying again", "err", err)
		}
		return
	}
	if !slices.ContainsFunc(states.Proposals, func(s wire.ProposalState) bool { return s.State != "waiting" }) {
		return
	}
	state := map[string]string{}
	for _, s := range states.Proposals {
		state[s.ID] = s.State
	}
	// Under the lock, each entry is acted on only for the ids it still holds.
	err = c.update(func(st *customStore) {
		for i := range st.Resources {
			e := &st.Resources[i]
			left, approved, no := e.Waiting.answered(state)
			for _, w := range no {
				st.Denied = append(st.Denied, denied{w.Def.Draft.Name, w.Kind, time.Now().UTC().Format(time.RFC3339)})
			}
			if e.Waiting = left; approved != nil {
				if e.Live != nil {
					approved.Def.follow(*e.Live)
				}
				e.Live, e.Name = &approved.Def, approved.Def.Draft.Name
				slog.Info("a custom resource is approved", "name", e.Name)
			} else if e.Live == nil && left != nil { // a waiting add goes by its name
				e.Name = left.Def.Draft.Name
			}
		}
		st.Denied = st.Denied[max(0, len(st.Denied)-maxDenied):]
	})
	if err != nil {
		slog.Warn("the store of custom resources could not be written", "err", err)
	}
}

// Sync is Answers, then the live ones as the server takes them. An error
// only when the store exists and cannot be read or decoded.
func (c *Customs) Sync(ctx context.Context) ([]wire.ClientResource, error) {
	c.Answers(ctx)
	st, err := c.read()
	if errors.Is(err, errNoDevice) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the store of custom resources cannot be read: %w", err)
	}
	var list []wire.ClientResource
	for _, e := range st.Resources {
		if e.Live == nil {
			continue
		}
		// a draft the server would refuse would stop the whole registration
		if problem := checkForm(&e.Live.Draft); problem != "" {
			c.mu.Lock()
			if c.left == nil {
				c.left = map[string]string{}
			}
			said := c.left[e.Key] == problem
			c.left[e.Key] = problem
			c.mu.Unlock()
			if !said {
				slog.Warn("a custom resource is left out of the registration", "name", e.Name, "problem", problem)
			}
			continue
		}
		list = append(list, e.Live.resource(e.Key))
	}
	return list, nil
}

// Live is the live definition of a key, read from the store without the lock.
func (c *Customs) Live(key string) (Live, bool) {
	st, err := c.read()
	if err != nil {
		return Live{}, false
	}
	for _, e := range st.Resources {
		if e.Key == key && e.Live != nil {
			return *e.Live, true
		}
	}
	return Live{}, false
}
