package slogutil

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// VALIDATES: BoundText keeps a text of up to 256 bytes as it is, and cuts a
// longer one on a rune boundary, naming its whole length.
// PREVENTS: a client choosing the size of a log line, or a cut that writes half
// a rune.
func TestBoundText(t *testing.T) {
	for _, text := range []string{"", "alice", strings.Repeat("a", 256)} {
		if got := BoundText(text); got != text {
			t.Errorf("BoundText of %d bytes = %q, want it unchanged", len(text), got)
		}
	}
	if got, want := BoundText(strings.Repeat("a", 257)), strings.Repeat("a", 256)+"...(257 bytes total)"; got != want {
		t.Errorf("BoundText of 257 bytes = %q, want %q", got, want)
	}
	if got := BoundText(strings.Repeat("a", 255) + "é" + "tail"); !utf8.ValidString(got) {
		t.Errorf("BoundText cut a rune in two: %q", got)
	}
}
