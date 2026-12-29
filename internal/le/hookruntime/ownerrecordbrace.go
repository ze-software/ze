// Design: docs/contributing/spec-workflow.md -- what bashOwnerRecord reads as naming tmp/spec-design/
// Related: ownerrecord.go -- ownerRecordWordNamed, which asks these two answers before and beside its brace readings
// Related: ownerrecordtext.go -- segmentMatches and shellQuoteKeeps, the matcher and the quote removal the walk reads beside
package hookruntime

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// ownerRecordStanding says where the starts of a line stand beside the records
// directory, which decides what a word may name without spelling both of the
// directory's names itself.
type ownerRecordStanding struct {
	// inside is set when a start holds the directory's segments in a row, so
	// any word read from it may lie there.
	inside bool
	// below is set when the last segment of a start may stand for the
	// directory's first name (the line starts in `tmp/`), so a word with no
	// slash may name the directory.
	below bool
	// above is set when any segment of a start may stand for the directory's
	// first name, which a word reaches by a `..` segment.
	above bool
}

// ownerRecordStandingOf answers where starts stand, each read as
// ownerRecordValueNamed resolves a word from it: cleaned, and its segments
// matched as globs.
func ownerRecordStandingOf(starts []string) ownerRecordStanding {
	directory := strings.Split(ownerRecordsDir, "/")
	var standing ownerRecordStanding
	for _, start := range starts {
		segments := strings.Split(path.Clean(start), "/")
		if ownerRecordSegments(segments, true) {
			standing.inside = true
		}
		for index, segment := range segments {
			if !segmentMatches(segment, directory[0], true) {
				continue
			}
			standing.above = true
			if index+1 == len(segments) {
				standing.below = true
			}
		}
	}
	return standing
}

// ownerRecordSlashless reports that no reading of a word can name the records
// directory because none of texts, the word's value and its shell text, holds
// a `/`, and no start stands in `tmp/` or in the directory.
//
// Why it is sound: every reading the hook or a later shell makes of a word
// drops bytes the word typed (a brace alternative, quote removal) or writes a
// `*` where a group stood, with one exception: a character range `{c..d}`
// writes every byte between its two ends, typed or not (zsh prints `x/y` for
// `x{...0}y`). So a word with no `/` and no range that covers `/`
// (braceRangeCovers) has no reading with one, whatever its braces close on. A
// reading with no `/` is one relative segment. Read from a start it names the
// directory only when the start already holds the directory's segments, or
// ends in a segment that stands for `tmp` with the reading standing for
// `spec-design`, and ownerRecordWord needs the `/` too. This holds for a
// shell's readings only. What an expansion itself holds, and what a program
// builds from the text (a string joined from parts, a decoded escape), is the
// path built at run time that bashOwnerRecord names as not seen.
func ownerRecordSlashless(standing ownerRecordStanding, texts ...string) bool {
	if standing.inside {
		return false
	}
	if standing.below {
		return false
	}
	for _, text := range texts {
		if strings.Contains(text, "/") {
			return false
		}
		if braceRangeCovers(text, '/') {
			return false
		}
		// A later shell removes quotes and backslashes before it reads a range.
		if braceRangeCovers(braceRangeUnquoted.Replace(text), '/') {
			return false
		}
	}
	return true
}

// braceRangeUnquoted drops the quotes and backslashes that may stand inside a
// character range a later shell reads (`{.'..'0}`).
var braceRangeUnquoted = strings.NewReplacer(`'`, "", `"`, "", `\`, "")

// braceRangeWritten are the bytes a character range may write that `*`, the
// reading of a group with no comma, does not stand for: a `/` ends a segment,
// and a `.` makes the `.` and `..` segments a path is cleaned by.
const braceRangeWritten = "/."

// braceRangeAt reads a character range that opens at text[open], which MUST
// be a `{`: `{c..d}` or the stepped `{c..d..n}`, with one character each
// side. It answers the two ends in order and the index after the `}`, and
// false for any other group. bash expands such a range between letters, and
// zsh between any two characters, so `{...0}` writes `.`, `/` and `0`. A range of numbers of
// more than one digit writes digits and `-` alone, which `*` stands for.
//
// Each end is one character, not one byte: zsh reads `{-..é}` as the code
// points from `-` to `é`, which hold `/`. An end that is no valid UTF-8, or
// the replacement character, makes the range cover every code point, the
// refusing side.
func braceRangeAt(text string, open int) (low, high rune, end int, isRange bool) {
	first, size := firstRune(text[open+1:])
	if size == 0 {
		return 0, 0, 0, false
	}
	end = open + 1 + size
	if !strings.HasPrefix(text[end:], "..") {
		return 0, 0, 0, false
	}
	end += 2
	second, size := firstRune(text[end:])
	if size == 0 {
		return 0, 0, 0, false
	}
	end += size
	low, high = min(first, second), max(first, second)
	if first == braceRangeUnread {
		low, high = 0, braceRangeUnread
	}
	if second == braceRangeUnread {
		low, high = 0, braceRangeUnread
	}
	if strings.HasPrefix(text[end:], "..") {
		end += 2
		if strings.HasPrefix(text[end:], "-") {
			end++
		}
		digits := end
		for end < len(text) && text[end] >= '0' && text[end] <= '9' {
			end++
		}
		if end == digits {
			return 0, 0, 0, false
		}
	}
	if end >= len(text) {
		return 0, 0, 0, false
	}
	if text[end] != '}' {
		return 0, 0, 0, false
	}
	return low, high, end + 1, true
}

// braceRangeCovers reports whether a character range anywhere in text, read
// at each `{` whatever the quoting or the braces around it, covers character.
func braceRangeCovers(text string, character rune) bool {
	for open := range len(text) {
		if text[open] != '{' {
			continue
		}
		low, high, _, isRange := braceRangeAt(text, open)
		if !isRange {
			continue
		}
		if low > character {
			continue
		}
		if high >= character {
			return true
		}
	}
	return false
}

// braceRangeWrites answers the bytes of braceRangeWritten that group, a brace
// group with no comma from its `{` through its `}`, writes as a character
// range, and none for any other group. braceAlternatives, braceReadings and
// braceWalk read each beside the `*` they read such a group as.
func braceRangeWrites(group string) []byte {
	low, high, end, isRange := braceRangeAt(group, 0)
	// refuse-by-default: guards braceAlternatives -- no byte is the answer for a group that is no character range: its caller still reads the group as `*`
	if !isRange {
		return nil
	}
	if end != len(group) {
		return nil
	}
	written := []byte{}
	for index := range len(braceRangeWritten) {
		character := braceRangeWritten[index]
		if low > rune(character) {
			continue
		}
		if high >= rune(character) {
			written = append(written, character)
		}
	}
	return written
}

// braceRangeUnread is what firstRune answers for bytes that are no valid
// UTF-8, and for the replacement character itself.
const braceRangeUnread = '�'

// firstRune answers the first character of text and its length in bytes, and
// a length of 0 for an empty text.
func firstRune(text string) (rune, int) {
	size := len(text)
	var first rune
	for index, character := range text {
		if index > 0 {
			size = index
			break
		}
		first = character
	}
	return first, size
}

// ownerRecordUnlistedNamed reports whether a reading of text, a word past
// braceAlternativesMax alternatives, may name the records directory. It
// answers for every alternative at once (braceWalk) where braceAlternatives
// would list them, so a body of code with many comma groups is judged by what
// its readings hold, not by how many there are. quoted reads text as
// braceAlternatives does with quoted: a word's shell text, whose quoted braces
// and commas are literal and whose alternatives lose their quoting
// (shellQuoteKeeps).
//
// It answers true, the refusing side, wherever it cannot answer: a `{` that
// does not close in this reading (braceLayoutOf), which is the brace
// braceAlternatives could not place; a start inside the directory; a
// directory of other than two names, which the walk is not written for; and a
// walk past its bounds.
func ownerRecordUnlistedNamed(text string, quoted bool, standing ownerRecordStanding, work *ownerRecordWork) bool {
	return ownerRecordUnlistedNamedReason(text, quoted, standing, work) != ""
}

func ownerRecordUnlistedNamedReason(text string, quoted bool, standing ownerRecordStanding, work *ownerRecordWork) string {
	// refuse-by-default: guards ownerRecordWordNamed -- true is the refusing side: the walk follows two names, the directory's parent and the directory
	if strings.Count(ownerRecordsDir, "/") != 1 {
		return "records directory shape unsupported (ownerRecordUnlistedNamed)"
	}
	// refuse-by-default: guards ownerRecordWordNamed -- true is the refusing side: any word read from inside the directory may lie there
	if standing.inside {
		return "word " + ownerRecordSnippet(text) + " evaluated from inside tmp/spec-design/ (ownerRecordUnlistedNamed)"
	}
	layout, laid := braceLayoutOf(text, quoted)
	// refuse-by-default: guards ownerRecordWordNamed -- true is the refusing side: a `{` that does not close is the brace braceAlternatives could not place
	if !laid {
		return "word " + ownerRecordSnippet(text) + " holds an unclosed '{' that cannot be placed (ownerRecordUnlistedNamed)"
	}
	walk := braceWalk{layout: layout, standing: standing, work: work}
	states := walk.span(0, len(text), 0, []braceWalkPlace{{behind: standing.below}})
	for _, state := range states {
		walk.closed(state)
	}
	if !walk.named {
		return ""
	}
	return walk.reason + " in " + ownerRecordSnippet(text)
}

// braceLayout is the brace groups of one reading of a word, as
// braceAlternatives expands them.
type braceLayout struct {
	text string
	// closes holds, for each `{` that opens a group, the index of the `}` that
	// closes it, and -1 for every other byte (braceCloses).
	closes []int
	// commas holds, for each group's `{`, the commas at the group's own level.
	commas map[int][]int
	// keeps says which bytes quote removal keeps (shellQuoteKeeps); nil keeps
	// every byte.
	keeps []bool
}

// braceLayoutOf answers the layout of text, and false when a `{` of this
// reading never closes. With quoted, a brace or comma inside quotes or after
// a backslash is a literal (shellQuoting), and the layout keeps only the
// bytes quote removal keeps. Every `{` closing is what makes the layout the
// whole answer: braceAlternatives then expands the same groups in every
// alternative, since an alternative holds whole groups and, with quoted,
// whole quotes, so no brace is left for it to refuse.
func braceLayoutOf(text string, quoted bool) (braceLayout, bool) {
	layout := braceLayout{text: text, closes: braceCloses(text, quoted), commas: map[int][]int{}}
	if quoted {
		layout.keeps = shellQuoteKeeps(text)
	}
	var quoting shellQuoting
	opens := []int{}
	for index := range len(text) {
		if quoted {
			if !quoting.next(text[index]) {
				continue
			}
		}
		switch text[index] {
		case '{':
			if layout.closes[index] < 0 {
				return braceLayout{}, false
			}
			opens = append(opens, index)
		case '}':
			if len(opens) > 0 {
				opens = opens[:len(opens)-1]
			}
		case ',':
			if len(opens) > 0 {
				open := opens[len(opens)-1]
				layout.commas[open] = append(layout.commas[open], index)
			}
		}
	}
	return layout, true
}

// kept reports whether the byte at index is one a reading holds.
func (layout braceLayout) kept(index int) bool {
	if layout.keeps == nil {
		return true
	}
	return layout.keeps[index]
}

// braceWalkDepthMax bounds the brace groups braceWalk follows one inside
// another; a word nested deeper is read as naming the directory.
const braceWalkDepthMax = 64

// braceWalkPlacesMax bounds the states braceWalk carries at one byte; a word
// that needs more is read as naming the directory.
const braceWalkPlacesMax = 64

// braceWalkPlace is what braceWalk knows of one or more readings at a byte:
// enough to tell whether a reading that goes on from here may name the
// records directory. The zero value past spelled and behind is a segment
// with no byte yet.
type braceWalkPlace struct {
	// spelled counts the leading bytes of ownerRecordsDir the reading's last
	// bytes spell (ownerRecordWord's text).
	spelled int
	// behind is set once a segment that may stand for the directory's first
	// name lies behind, in the reading or in a start.
	behind bool
	// dots follows the segment so far: 0 no byte, 1 `.`, 2 `..`, 3 any other.
	dots int
	// offFirst and offLast are set once the segment holds a byte that neither
	// name's letters nor `*` and `?` account for.
	offFirst bool
	offLast  bool
	// bracket and escape are set by a `[` and a backslash, which may make the
	// segment a pattern path.Match matches or cannot read.
	bracket bool
	escape  bool
	// expansion is set by a byte segmentEndsElsewhere answers false for
	// anywhere in a segment, and by substitutionMark.
	expansion bool
	// inertEnd is set while the segment's last byte, past its quotes, is one
	// segmentEndsElsewhere answers true for.
	inertEnd bool
	// flagOpen is set while the segment's last byte is `(`, which a `#` turns
	// into a zsh globbing flag.
	flagOpen bool
}

// braceWalk answers whether any brace alternative of a word may name the
// records directory, without listing them. It reads the word once, carrying
// a set of states: at a group it reads each alternative from the states
// before the group and joins what they leave, so its work grows with the
// word's length, where the alternatives grow with the product of the groups.
// It is not safe for concurrent use.
//
// Why it is sound: a reading is named only by its text spelling the
// directory (ownerRecordWord), or by two segments in a row of its cleaned
// path standing for the directory's two names (ownerRecordSegments). The walk
// reads wider than both. It follows the spelling byte by byte (spelled). And
// it calls the reading named once a segment that may stand for the last name
// follows, anywhere behind it, a segment that may stand for the first, which
// a start supplies when the line starts in `tmp/` (below) or when a `..`
// segment climbs to one (above). A segment may stand for a name when every
// byte of it is a letter of the name, `*` or `?`, which is all a pattern
// without `[` and backslash matches a name with, or when it holds a `[` or a
// backslash, which segmentMatches may match or fail to read; for the first
// name, such a segment is left out only where segmentEndsElsewhere leaves it
// out. A `=` may start the value of an option, so it also starts a segment.
type braceWalk struct {
	layout   braceLayout
	standing ownerRecordStanding
	work     *ownerRecordWork
	// named is set once a reading may name the directory, or a bound is
	// passed.
	named  bool
	reason string
}

func (walk *braceWalk) setNamed(reason string) {
	walk.named = true
	if walk.reason == "" {
		walk.reason = reason
	}
}

// span reads text from index from up to to, from states, and answers the
// states after it. depth counts the groups around the span; the recursion
// through group is bounded by braceWalkDepthMax.
func (walk *braceWalk) span(from, to, depth int, states []braceWalkPlace) []braceWalkPlace {
	for index := from; index < to; index++ {
		if walk.named {
			return nil
		}
		closing := walk.layout.closes[index]
		if closing >= 0 {
			states = walk.group(index, closing, depth, states)
			index = closing
			continue
		}
		if walk.layout.kept(index) {
			states = walk.feed(states, walk.layout.text[index])
		}
	}
	return states
}

// group reads the group from open to closing as braceAlternatives expands it:
// each alternative from states, joined, and a group with no comma at its own
// level as `*`, with substitutionMark after it when the group holds one, and
// as each byte a character range writes beside it (braceRangeWrites).
func (walk *braceWalk) group(open, closing, depth int, states []braceWalkPlace) []braceWalkPlace {
	commas := walk.layout.commas[open]
	if len(commas) == 0 {
		text := walk.layout.text[open : closing+1]
		joined := walk.feed(states, '*')
		if strings.Contains(text, substitutionMark) {
			joined = walk.feed(joined, substitutionMark[0])
		}
		for _, written := range braceRangeWrites(text) {
			for _, state := range walk.feed(states, written) {
				joined = walk.join(joined, state)
			}
		}
		return joined
	}
	// refuse-by-default: guards ownerRecordUnlistedNamed -- named is the refusing side: a word nested past the bound is not walked further
	if depth == braceWalkDepthMax {
		walk.setNamed("brace nesting deeper than " + strconv.Itoa(braceWalkDepthMax) + " levels (braceWalk)")
		return nil
	}
	joined := []braceWalkPlace{}
	from := open + 1
	for alternative := range len(commas) + 1 {
		end := closing
		if alternative < len(commas) {
			end = commas[alternative]
		}
		for _, state := range walk.span(from, end, depth+1, states) {
			joined = walk.join(joined, state)
		}
		from = end + 1
	}
	return joined
}

// join adds state to states unless they hold it, and sets named past
// braceWalkPlacesMax states.
func (walk *braceWalk) join(states []braceWalkPlace, state braceWalkPlace) []braceWalkPlace {
	if slices.Contains(states, state) {
		return states
	}
	// refuse-by-default: guards ownerRecordUnlistedNamed -- named is the refusing side: a word that needs more states than the bound is not walked further
	if len(states) == braceWalkPlacesMax {
		walk.setNamed("brace walk exceeded " + strconv.Itoa(braceWalkPlacesMax) + " states (braceWalk)")
		return states
	}
	return append(states, state)
}

// feed reads one byte of a reading from each of states and answers the states
// after it. It charges one unit of work per state, and sets named once the
// line's budget is spent.
func (walk *braceWalk) feed(states []braceWalkPlace, character byte) []braceWalkPlace {
	// refuse-by-default: guards ownerRecordUnlistedNamed -- named is the refusing side: a line past its work budget is read as naming the directory
	if !walk.work.spend(0, len(states)) {
		walk.setNamed("brace walk exceeded work budget (braceWalk)")
		return nil
	}
	after := make([]braceWalkPlace, 0, len(states)+1)
	for _, state := range states {
		if character == substitutionMark[0] {
			state.expansion = true
			after = walk.join(after, state)
			continue
		}
		if character == '/' {
			state = braceWalkPlace{spelled: state.spelled, behind: walk.closed(state)}
			state.spelled = walk.spell(state.spelled, character)
			after = walk.join(after, state)
			continue
		}
		state = walk.read(state, character)
		after = walk.join(after, state)
		if character == '=' {
			after = walk.join(after, braceWalkPlace{spelled: state.spelled, behind: state.behind})
		}
	}
	return after
}

// read answers state after one byte of a segment.
func (walk *braceWalk) read(state braceWalkPlace, character byte) braceWalkPlace {
	directory := strings.Split(ownerRecordsDir, "/")
	// refuse-by-default: guards ownerRecordUnlistedNamed -- named is the refusing side: `(#` opens a zsh globbing flag, under which a segment may match a name it does not spell (ownerRecordFlaggedNamed)
	if character == '#' {
		if state.flagOpen {
			walk.setNamed("zsh globbing flag '(#' in brace alternative (braceWalk)")
		}
	}
	state.flagOpen = character == '('
	state.spelled = walk.spell(state.spelled, character)
	state.dots = min(state.dots+1, 3)
	if character != '.' {
		state.dots = 3
	}
	if !segmentByteFits(character, directory[0]) {
		state.offFirst = true
	}
	if !segmentByteFits(character, directory[1]) {
		state.offLast = true
	}
	switch character {
	case '[':
		state.bracket = true
	case '\\':
		state.escape = true
	case '$', '^', '~':
		state.expansion = true
	case '\'', '"':
		// segmentEndsElsewhere reads the segment's end past its quotes.
		return state
	}
	state.inertEnd = false
	if !segmentEndsName(character, directory[0]) {
		state.inertEnd = segmentEndInert(character)
	}
	return state
}

// spell answers how many leading bytes of ownerRecordsDir a reading spells
// after character, and sets named once it spells them all.
func (walk *braceWalk) spell(spelled int, character byte) int {
	for spelled > 0 && ownerRecordsDir[spelled] != character {
		spelled = ownerRecordsDirBorders[spelled-1]
	}
	if ownerRecordsDir[spelled] == character {
		spelled++
	}
	if spelled == len(ownerRecordsDir) {
		walk.setNamed("brace alternative spells tmp/spec-design (braceWalk)")
		return 0
	}
	return spelled
}

// closed judges the segment state holds, at the slash or the end of the
// reading that closes it. It sets named when the segment may stand for the
// directory's last name with its first name behind, and answers whether the
// first name lies behind the next segment.
func (walk *braceWalk) closed(state braceWalkPlace) bool {
	if state.dots == 0 {
		return state.behind
	}
	if state.behind {
		if braceWalkMayBeLast(state) {
			walk.setNamed("brace alternative matches tmp/spec-design/ segment pattern (braceWalk)")
		}
	}
	if braceWalkMayBeFirst(state) {
		return true
	}
	if state.dots == 2 {
		if walk.standing.above {
			return true
		}
	}
	return state.behind
}

// braceWalkMayBeLast reports whether the segment state holds may stand for the
// directory's last name: every byte fits it, or a `[` or a backslash makes it
// a pattern segmentMatches may match or fail to read.
func braceWalkMayBeLast(state braceWalkPlace) bool {
	if !state.offLast {
		return true
	}
	if state.bracket {
		return true
	}
	return state.escape
}

// braceWalkMayBeFirst reports whether the segment state holds, which stands
// before a slash, may stand for the directory's first name: every byte fits
// it, or it holds a backslash, or it holds a `[` and segmentEndsElsewhere
// would not leave it out. The walk leaves out less than segmentEndsElsewhere
// does: it keeps any segment with a backslash, where that keeps one whose
// backslash stands far from its end.
func braceWalkMayBeFirst(state braceWalkPlace) bool {
	if !state.offFirst {
		return true
	}
	if state.escape {
		return true
	}
	if !state.bracket {
		return false
	}
	if state.expansion {
		return true
	}
	return !state.inertEnd
}

// segmentByteFits reports whether a segment that matches name with neither a
// `[` nor a backslash may hold character: a byte of name, `*` or `?`.
func segmentByteFits(character byte, name string) bool {
	if strings.IndexByte(name, character) >= 0 {
		return true
	}
	return strings.IndexByte("*?", character) >= 0
}

// ownerRecordsDirBorders is the prefix function of ownerRecordsDir: for each
// index, the length of the longest proper prefix of the text up to it that
// also ends it, which is where braceWalk.spell resumes after a byte that
// breaks the spelling.
var ownerRecordsDirBorders = prefixBorders(ownerRecordsDir)

// prefixBorders answers the prefix function of text.
func prefixBorders(text string) []int {
	borders := make([]int, len(text))
	matched := 0
	for index := 1; index < len(text); index++ {
		for matched > 0 && text[index] != text[matched] {
			matched = borders[matched-1]
		}
		if text[index] == text[matched] {
			matched++
		}
		borders[index] = matched
	}
	return borders
}
