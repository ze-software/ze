// Design: docs/architecture/config/syntax.md -- shared word boundaries and quoting.

package configtext

import "testing"

// TestQuoteCommandWordQuotesEveryByteTheLineReaderSplitsOn writes words that
// hold a byte the command line reader cuts or refuses a bare word at.
//
// VALIDATES: a word holding a pipe anywhere (`a|b`, `|x`, `x|`), a backslash,
// or any Unicode space (vertical tab, form feed, no-break space) is written
// quoted, and a plain word, including a bracketed address after a colon,
// stays bare.
// PREVENTS: `a|b` written bare, which the line reader reads as the word `a`
// followed by the pipe operation `b`; the round trip through the reader itself
// is TestQuoteCommandWordSurvivesTheLineReader in internal/component/command.
func TestQuoteCommandWordQuotesEveryByteTheLineReaderSplitsOn(t *testing.T) {
	cases := []struct{ word, want string }{
		{"|", `"|"`},
		{"a|b", `"a|b"`},
		{"|x", `"|x"`},
		{"x|", `"x|"`},
		{`a\b`, `"a\\b"`},
		{"a\vb", "\"a\vb\""},
		{"a\fb", "\"a\fb\""},
		{"a b", "\"a b\""},
		{"a b", `"a b"`},
		{"", `""`},
		{"edge1", "edge1"},
		{"192.0.2.0/24", "192.0.2.0/24"},
		{"redirect:[::1]:100", "redirect:[::1]:100"},
	}
	for _, tc := range cases {
		if got := QuoteCommandWord(tc.word); got != tc.want {
			t.Errorf("QuoteCommandWord(%q) = %q, want %q", tc.word, got, tc.want)
		}
	}
}
