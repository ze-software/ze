// Design: docs/guide/logging.md -- a value its sender chooses is cut before it is logged
// Overview: slogutil.go -- core logging infrastructure

package slogutil

import (
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// boundedTextMax is how many bytes of one value BoundText keeps.
const boundedTextMax = 256

// BoundText returns text unchanged when short, or its first bytes with a
// byte-count suffix. A log line uses it for a value its sender chooses and may
// make very long: an SSH exec command that carries a whole BGP UPDATE in hex, or
// the username of a login that was not accepted.
func BoundText(text string) string {
	if len(text) <= boundedTextMax {
		return text
	}
	// Back off to a UTF-8 rune boundary so a multi-byte rune straddling the cut
	// is never logged half-encoded.
	cut := boundedTextMax
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	var b textbuf.Buffer
	return b.Str(text[:cut]).Str("...(").Int(int64(len(text))).Str(" bytes total)").String()
}
