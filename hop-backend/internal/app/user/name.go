package user

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NameRule is the 400 message for a display name that breaks the rule.
const NameRule = "name must be 1-60 characters and use only letters, digits, spaces, dots, apostrophes or hyphens"

// ErrNameShape carries NameRule as its message.
var ErrNameShape = errors.New(NameRule)

// curly are the curly quotes a phone types for an apostrophe.
var curly = strings.NewReplacer("’", "'", "‘", "'")

// CleanName is the one rule for a display name. A display name is chosen by
// its own user and shown to other people inside sentences they approve, such
// as a rule's card, so it may hold only letters, combining marks, digits,
// spaces and . ' - : no brackets, so no time token and no fake "(username)",
// and no line break, control or direction-override character. CleanName trims
// the name, turns each run of spaces into one space and a curly apostrophe
// into a straight one, and returns that. It returns "" when the result is
// empty, longer than 60 characters or holds anything else: a name is used
// whole or not at all. Sign-up and the profile update refuse a name it
// empties; single sign-on stores what it returns, and the sentence writers
// fall back to the username when it returns "".
func CleanName(raw string) string {
	name := strings.Join(strings.FieldsFunc(curly.Replace(raw), func(r rune) bool { return unicode.Is(unicode.Zs, r) }), " ")
	if n := utf8.RuneCountInString(name); n < 1 || n > 60 {
		return ""
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" .'-", r) {
			return ""
		}
	}
	return name
}

// DisplayName is a display name as Hop shows it to another person, in a
// rule's sentences and on the owner's notification: it passes the name rule
// (CleanName) and its letters are of one script, so letters of another script
// that look like brackets or "_" cannot fake a "(username)" before the real
// one (rules-3). Han, Hiragana and Katakana count as one. It holds no Hangul
// filler either: those are letters that show as a blank, so a run of them
// could push the real "(username)" out of a cut-off title. "" when the name
// breaks any of these: Hop names the username alone.
func DisplayName(raw string) string {
	name, seen := CleanName(raw), ""
	if strings.ContainsAny(name, string([]rune{0x115F, 0x1160, 0x3164, 0xFFA0})) {
		return ""
	}
	for _, r := range name {
		script := ""
		for s, table := range unicode.Scripts {
			if s != "Common" && s != "Inherited" && unicode.Is(table, r) {
				script = s
			}
		}
		if script == "Hiragana" || script == "Katakana" {
			script = "Han"
		}
		if script == "" {
			continue
		}
		if seen != "" && script != seen {
			return ""
		}
		seen = script
	}
	return name
}
