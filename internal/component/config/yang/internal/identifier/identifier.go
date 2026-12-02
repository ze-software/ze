// Design: docs/architecture/config/yang-config-design.md -- lexical YANG identifiers.
// RFC: standards/rfc/short/rfc7950.md -- Section 14, identifier and identifier-ref.

package identifier

// isALPHA reports whether c is an RFC 5234 ALPHA, %x41-5A / %x61-7A.
func isALPHA(c byte) bool {
	return ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z')
}

// isDIGIT reports whether c is an RFC 5234 DIGIT, %x30-39.
func isDIGIT(c byte) bool {
	return '0' <= c && c <= '9'
}

// Length answers how many bytes of one identifier open text, zero
// when text opens with none.
//
// RFC 7950 Section 14: "identifier = (ALPHA / "_") *(ALPHA / DIGIT / "_" /
// "-" / ".")".
func Length(text string) int {
	if text == "" {
		return 0
	}
	if !isALPHA(text[0]) && text[0] != '_' {
		return 0
	}
	n := 1
	for n < len(text) {
		c := text[n]
		if !isALPHA(c) && !isDIGIT(c) && c != '_' && c != '-' && c != '.' {
			break
		}
		n++
	}
	return n
}

// ReferenceLength answers how many bytes of one identifier-ref open text.
//
// RFC 7950 Section 14: "identifier-ref = [prefix ":"] identifier" and
// "prefix = identifier".
func ReferenceLength(text string) int {
	n := Length(text)
	if n == 0 {
		return 0
	}
	if n < len(text) && text[n] == ':' {
		local := Length(text[n+1:])
		if local == 0 {
			return 0
		}
		return n + 1 + local
	}
	return n
}
