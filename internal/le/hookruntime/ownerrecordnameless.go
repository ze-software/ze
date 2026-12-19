// Design: docs/contributing/spec-workflow.md -- what bashOwnerRecord reads as naming tmp/spec-design/
// Related: ownerrecord.go -- ownerRecordNamed, which leaves out of its readings the bodies this answers for
package hookruntime

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ownerRecordNamelessBodies answers the here-document bodies of file in which
// nothing may stand for the last name of ownerRecordsDir
// (recordsNameMayStand). A path into the directory holds a segment that stands
// for that name, unless it is read from inside the directory, so such a body
// names no record, whatever the readings of ownerRecordNamed make of a brace
// or a bracket in it. A line with a start inside the directory has no such
// body, and neither has a body the outer shell expands a part of: what the
// expansion holds is not known.
func ownerRecordNamelessBodies(file *syntax.File, starts []string) map[*syntax.Word]bool {
	nameless := map[*syntax.Word]bool{}
	if ownerRecordStandingOf(starts).inside {
		return nameless
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		redirect, isRedirect := node.(*syntax.Redirect)
		if !isRedirect {
			return true
		}
		body := hereDocumentBody(redirect)
		if body == nil {
			return true
		}
		if text, literal := literalText(body); literal {
			nameless[body] = !recordsNameMayStand(text)
		}
		return true
	})
	return nameless
}

// literalText answers the text of a word the shell expands no part of, as
// typed, and false for every other word.
func literalText(word *syntax.Word) (string, bool) {
	var text strings.Builder
	for _, part := range word.Parts {
		literal, isLiteral := part.(*syntax.Lit)
		if !isLiteral {
			return "", false
		}
		text.WriteString(literal.Value)
	}
	return text.String(), true
}

// recordsNameUnread matches what recordsNameMayStand does not follow in a text
// as typed: a `$`, which opens every expansion and `$'...'`, and an escape that
// may write any character (`\163`, `\x73`).
var recordsNameUnread = regexp.MustCompile(`\$|\\[0-7xuUN]`)

// recordsNameUnreadGlob matches what recordsNameMayStand does not follow in a
// text with its quotes and backslashes dropped, as zsh reads it under
// extendedglob: a `#` that repeats what stands before it, and `(#` before a
// letter or a brace group, a globbing flag, under which a name matches what it
// does not spell.
var recordsNameUnreadGlob = regexp.MustCompile(`[^\s(#]#|\(#+[A-Za-z{]`)

// recordsNameMayStand reports whether a stretch of text may stand for the last
// name of ownerRecordsDir once a shell has read the text. It looks for that one
// name and for no path: a `tmp` beside it, a `/`, a `..` and a cd decide
// nothing, so no spelling of the way to the directory hides the name. It
// answers true, the refusing side, for what it does not follow
// (recordsNameUnread, recordsNameUnreadGlob).
func recordsNameMayStand(text string) bool {
	if recordsNameUnread.MatchString(text) {
		return true
	}
	// A shell drops a backslash-newline whole, as it drops a quote.
	text = strings.ReplaceAll(text, "\\\n", `"`)
	if recordsNameUnreadGlob.MatchString(braceRangeUnquoted.Replace(text)) {
		return true
	}
	reading := newNameReading(ownerRecordsDir[strings.LastIndexByte(ownerRecordsDir, '/')+1:])
	for _, character := range text {
		if reading.next(character) {
			return true
		}
	}
	return reading.ends()
}

// nameReach says how far a name may have been spelled: bit n for its first n
// bytes. Bit 0 says a pattern may begin here. A typed letter may begin the name
// anywhere, so `-Cspec-design` spells it.
type nameReach uint16

// nameReading looks for one name in a text whose quoting is not known, reading
// the text once. It is not safe for concurrent use.
//
// A quote and a backslash drop. A group of alternatives, `{a,b}` or `(a|b)`,
// keeps one of them, so from its opening the name may go on after any later
// separator, and from a separator after any later closing. A group may also
// stand for one character (`[a-z]`, `{a..z}`, zsh's `{abc}`), so from its
// opening the name may go on one character further after any later closing. A
// backquote closes too, since a substitution may print nothing. Which closing
// belongs to which opening depends on the quoting, so every later one is
// taken, of any kind and over any distance.
type nameReading struct {
	name string
	// whole is the bit of the whole name, and all is every bit up to it.
	whole nameReach
	all   nameReach
	// reach is where the name may have come to, and before is where it had come
	// to before the last character read.
	reach  nameReach
	before nameReach
	// last is the last character read that is no quote and no backslash.
	last rune
	// opened is where the name may go on after a later separator, and closing
	// where it may after a later closing.
	opened  nameReach
	closing nameReach
}

// newNameReading answers the reading at the start of a text. name MUST hold
// fewer than 15 bytes, which is what a nameReach has bits for.
func newNameReading(name string) *nameReading {
	whole := nameReach(1) << len(name)
	return &nameReading{name: name, whole: whole, all: whole<<1 - 1, reach: 1, last: '\n'}
}

// next reads one character, and reports whether the name may stand whole
// before it, or the character makes a pattern that may stand for any name.
func (reading *nameReading) next(character rune) bool {
	if !nameCharacter(character) {
		if reading.reach&reading.whole != 0 {
			return true
		}
	}
	if character == '\\' {
		return false
	}
	if strings.ContainsRune(`'"`, character) {
		// It drops, or it opens a string, where a pattern may begin.
		reading.reach |= 1
		return false
	}
	before := reading.reach
	if reading.anyName(character) {
		return true
	}
	switch character {
	case '*':
		// Every reach from the lowest one held on, and none from none.
		reading.reach = reading.all &^ (before&-before - 1)
	case '?':
		reading.reach = reading.further()
	case '{', '[':
		reading.closing |= reading.further()
		reading.reach |= 1
		reading.opened |= reading.reach
	case '(':
		reading.reach |= 1
		reading.opened |= reading.reach
	case ',', '|':
		reading.closing |= before
		reading.reach = reading.opened | 1
	case '}', ')', ']', '`':
		reading.closing |= before
		reading.reach = reading.closing | 1
	default:
		reading.reach = reading.typed(character)
	}
	reading.before = before
	reading.last = character
	return false
}

// anyName reports whether character makes a pattern that stands for a name it
// does not spell, in a place the name may have come to: zsh's `^x`, every name
// but `x`, outside a bracket expression; and a `(` after `!`, `+`, `*`, `?` or
// `@`, an extended glob.
func (reading *nameReading) anyName(character rune) bool {
	if character == '^' {
		return reading.last != '[' && reading.reach != 0
	}
	if character == '(' {
		return strings.ContainsRune("!+*?@", reading.last) && reading.before != 0
	}
	return false
}

// ends reports whether the name may stand whole at the end of the text, where
// a group that never closed is read as closed.
func (reading *nameReading) ends() bool {
	return (reading.reach|reading.closing)&reading.whole != 0
}

// further answers where the name may have come to once any one character is
// written.
func (reading *nameReading) further() nameReach {
	return (reading.reach | 1) << 1 & reading.all
}

// typed answers where the name may have come to after a character that stands
// for itself, in either case.
func (reading *nameReading) typed(character rune) nameReach {
	var after nameReach
	if !nameCharacter(character) {
		after = 1
	}
	held := reading.reach | 1
	for index := range len(reading.name) {
		if held&(1<<index) == 0 {
			continue
		}
		if strings.EqualFold(string(character), reading.name[index:index+1]) {
			after |= 1 << (index + 1)
		}
	}
	return after
}

// nameCharacter reports the characters a longer name would carry on with: an
// ASCII letter or digit, `_`, `.` and `-` (ownerRecordWord), and the wildcards
// `*` and `?`. Every other one ends a name and lets a pattern begin.
func nameCharacter(character rune) bool {
	if character >= 'a' && character <= 'z' {
		return true
	}
	if character >= 'A' && character <= 'Z' {
		return true
	}
	if character >= '0' && character <= '9' {
		return true
	}
	return strings.ContainsRune("_.-*?", character)
}
