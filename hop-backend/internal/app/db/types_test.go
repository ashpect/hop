package db

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// FitText keeps a text of 65,535 bytes or less as it is, and cuts a longer
// one to whole characters plus the mark, in 65,535 bytes at most.
func TestFitTextFitsATextColumn(t *testing.T) {
	const mark = "…[truncated]"
	a := func(n int) string { return strings.Repeat("a", n) }

	for _, s := range []string{"", a(65535), strings.Repeat("é", 32767) + "a"} {
		if got := FitText(s); got != s {
			t.Errorf("a text of %d bytes must be kept as it is, got %d bytes", len(s), len(got))
		}
	}

	cut := func(name, s, kept string) {
		t.Helper()
		got := FitText(s)
		if got != kept+mark || len(got) > 65535 || !utf8.ValidString(got) {
			t.Errorf("%s: got %d bytes ending %q, want the first %d bytes and the mark",
				name, len(got), got[max(0, len(got)-20):], len(kept))
		}
	}
	cut("65,536 bytes", a(65536), a(65521))
	cut("a character that ends at the cut", a(65519)+"é"+a(100), a(65519)+"é")
	// The mark takes 14 bytes, so the text keeps 65,521: a character that
	// starts before that byte and ends after it is dropped whole.
	for _, c := range []string{"é", "€", "😀"} {
		for start := 65522 - len(c); start <= 65520; start++ {
			cut(fmt.Sprintf("%d-byte character at byte %d", len(c), start), a(start)+c+a(100), a(start))
		}
	}
	cut("only 4-byte characters", strings.Repeat("😀", 20000), strings.Repeat("😀", 16380))
}

// A text that is not valid UTF-8, as an agent's raw reply can be, comes back
// valid: each run of bad bytes becomes U+FFFD, so the column takes it.
func TestFitTextMakesValidUTF8(t *testing.T) {
	if got, want := FitText("ok \xff\xfe done \xe2\x82"), "ok "+string(utf8.RuneError)+" done "+string(utf8.RuneError); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := FitText(strings.Repeat("a\xff", 40000)); len(got) > 65535 || !utf8.ValidString(got) {
		t.Errorf("a long text with bad bytes: %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}
