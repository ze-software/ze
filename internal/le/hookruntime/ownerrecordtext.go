// Design: docs/contributing/spec-workflow.md -- what bashOwnerRecord reads as naming tmp/spec-design/
// Related: ownerrecord.go -- bashOwnerRecord and the brace readings these helpers serve
// Related: shellparse.go -- readWord, the word value a word's shell text is read beside
package hookruntime

import (
	"path"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// shellQuoting follows bash's quoting through a text one byte at a time, from
// outside any quote or from inside one. It is not safe for concurrent use.
type shellQuoting struct {
	// open is the quote that is open, `'` or `"`, and 0 outside quotes.
	open byte
	// escaped is set after a backslash, which quotes the byte that follows.
	escaped bool
}

// next reads one byte and reports whether bash reads it unquoted: outside
// quotes, not escaped, and neither a quote nor a backslash. A backslash
// inside double quotes is read as quoting the next byte whatever it is, which
// only matters for `\"`, the one escape that keeps the quote open.
func (quoting *shellQuoting) next(character byte) bool {
	if quoting.escaped {
		quoting.escaped = false
		return false
	}
	if quoting.open == '\'' {
		if character == '\'' {
			quoting.open = 0
		}
		return false
	}
	if character == '\\' {
		quoting.escaped = true
		return false
	}
	if quoting.open == '"' {
		if character == '"' {
			quoting.open = 0
		}
		return false
	}
	if character == '\'' {
		quoting.open = character
		return false
	}
	if character == '"' {
		quoting.open = character
		return false
	}
	return true
}

// shellQuoteRemoved answers text after bash's quote removal, read from outside
// any quote: the bytes shellQuoteKeeps keeps.
func shellQuoteRemoved(text string) string {
	keeps := shellQuoteKeeps(text)
	var removed strings.Builder
	for index := range len(text) {
		if keeps[index] {
			removed.WriteByte(text[index])
		}
	}
	return removed.String()
}

// shellQuoteKeeps answers, for each byte of text, whether bash's quote removal
// keeps it, read from outside any quote. A backslash outside quotes drops and
// keeps the byte after it; inside double quotes it does so only before `$`, a
// backquote, `"`, a backslash or a newline. A backslash-newline drops whole.
// Single and double quotes drop, and a quote that never closes runs to the
// end of text. braceWalk reads a word's brace alternatives from the same
// answer, so what it walks is what shellQuoteRemoved makes of each.
func shellQuoteKeeps(text string) []bool {
	keeps := make([]bool, len(text))
	var open byte
	for index := 0; index < len(text); index++ {
		character := text[index]
		if open == '\'' {
			if character == '\'' {
				open = 0
				continue
			}
			keeps[index] = true
			continue
		}
		if character == '\\' {
			if shellEscapes(text, index, open) {
				index++
				if text[index] != '\n' {
					keeps[index] = true
				}
				continue
			}
			keeps[index] = true
			continue
		}
		if character == '"' {
			if open == '"' {
				open = 0
				continue
			}
			open = '"'
			continue
		}
		if character == '\'' {
			if open == 0 {
				open = '\''
				continue
			}
		}
		keeps[index] = true
	}
	return keeps
}

// shellEscapes reports whether the backslash at text[index] escapes the byte
// after it, inside the quote open (0 for none): always outside quotes, and
// inside double quotes only before `$`, a backquote, `"`, a backslash or a
// newline. A backslash that ends text escapes nothing.
func shellEscapes(text string, index int, open byte) bool {
	if index+1 == len(text) {
		return false
	}
	if open == 0 {
		return true
	}
	return strings.IndexByte("$`\"\\\n", text[index+1]) >= 0
}

// wordShellText answers a parsed word as bash's brace expansion reads it: its
// literal parts with their quoting kept, so a quoted or escaped brace or comma
// stays literal, and marker where a part bash expands stands, as
// readWordMarking writes it. A quote that is a literal byte of a part, as in
// a here-document body, is written escaped, so it quotes nothing. Only a word
// readWord reads is passed; shellQuoteRemoved turns each brace alternative of
// the answer back into readWordMarking's text.
func wordShellText(word *syntax.Word, marker string) string {
	var text strings.Builder
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			literalQuotesEscaped(&text, part.Value)
		case *syntax.SglQuoted:
			text.WriteByte('\'')
			text.WriteString(part.Value)
			text.WriteByte('\'')
		case *syntax.DblQuoted:
			text.WriteByte('"')
			for _, inner := range part.Parts {
				literal, isLiteral := inner.(*syntax.Lit)
				if !isLiteral {
					text.WriteString(marker)
					continue
				}
				text.WriteString(literal.Value)
			}
			text.WriteByte('"')
		default:
			// Every other part is one bash expands.
			text.WriteString(marker)
		}
	}
	return text.String()
}

// literalQuotesEscaped writes an unquoted literal to text with each quote it
// holds as a byte escaped, and each backslash pair it holds as written.
func literalQuotesEscaped(text *strings.Builder, literal string) {
	for index := 0; index < len(literal); index++ {
		character := literal[index]
		if character == '\\' {
			text.WriteByte(character)
			if index+1 < len(literal) {
				index++
				text.WriteByte(literal[index])
			}
			continue
		}
		if strings.IndexByte(`'"`, character) >= 0 {
			text.WriteByte('\\')
		}
		text.WriteByte(character)
	}
}

// braceOpening answers the index of the first `{` of text that bash reads
// unquoted, and -1 when text holds none.
func braceOpening(text string) int {
	var quoting shellQuoting
	for index := range len(text) {
		if !quoting.next(text[index]) {
			continue
		}
		if text[index] == '{' {
			return index
		}
	}
	return -1
}

// braceJoinedEnd answers where the token of text from start to end ends once
// joined with the text up to the farthest brace past end that closes one of
// its `{`, and how many bytes past end it scanned. A `{` joins only through
// blanks and newlines bash reads quoted or escaped, since an unquoted one
// splits the word and the group with it, so a block of code over several
// lines joins nothing. The token is read from each quoting it may start in
// (outside quotes, inside a single and inside a double quote), because a token
// of a here-document body is cut from text whose quoting is not known. It
// answers end when no group closes past it.
func braceJoinedEnd(text string, start, end int) (int, int) {
	joined := end
	scanned := 0
	if strings.IndexByte(text[start:end], '{') < 0 {
		return joined, scanned
	}
	for _, open := range []byte{0, '\'', '"'} {
		closing, more := braceJoinClose(text, start, end, open)
		scanned += more
		if closing < end {
			continue
		}
		after := strings.IndexFunc(text[closing:], hereTokenSeparator)
		if after < 0 {
			return len(text), scanned
		}
		joined = max(joined, closing+after)
	}
	return joined, scanned
}

// braceJoinClose answers the farthest brace past end that closes a `{` the
// token of text from start to end holds unquoted, read from the quote open (0
// for none), or -1 when none closes past end; and how many bytes past end it
// scanned. The scan stops at the first blank or newline past end that bash
// reads unquoted, and once every such `{` has closed.
func braceJoinClose(text string, start, end int, open byte) (int, int) {
	quoting := shellQuoting{open: open}
	opens := []int{}
	tokenOpens := 0
	farthest := -1
	scanned := 0
	for index := start; index < len(text); index++ {
		if index >= end {
			if tokenOpens == 0 {
				break
			}
			scanned++
		}
		character := text[index]
		if !quoting.next(character) {
			continue
		}
		if index >= end {
			if hereTokenSeparator(rune(character)) {
				break
			}
		}
		if character == '{' {
			opens = append(opens, index)
			if index < end {
				tokenOpens++
			}
			continue
		}
		if character != '}' {
			continue
		}
		if len(opens) == 0 {
			continue
		}
		opened := opens[len(opens)-1]
		opens = opens[:len(opens)-1]
		if opened >= end {
			continue
		}
		tokenOpens--
		if index >= end {
			farthest = index
		}
	}
	return farthest, scanned
}

// goGlob answers a bash glob as path.Match reads it. A bracket expression is
// translated (goBracket); a `[` that opens none is a literal to bash and is
// written escaped, and so is a backslash that ends the pattern.
func goGlob(pattern string) string {
	var translated strings.Builder
	for index := 0; index < len(pattern); index++ {
		character := pattern[index]
		if character == '\\' {
			translated.WriteByte('\\')
			if index+1 < len(pattern) {
				index++
				translated.WriteByte(pattern[index])
				continue
			}
			translated.WriteByte('\\')
			continue
		}
		if character != '[' {
			translated.WriteByte(character)
			continue
		}
		end := bracketEnd(pattern, index)
		if end < 0 {
			translated.WriteString(`\[`)
			continue
		}
		translated.WriteString(goBracket(pattern[index:end]))
		index = end - 1
	}
	return translated.String()
}

// goBracket answers one bash bracket expression, from its `[` to its closing
// `]`, as path.Match reads one: a leading `!` or `^` negates, and each member
// is written escaped, so a `]` or `-` that bash reads as a member stays one.
// An expression that holds a class, an equivalence class or a collating
// symbol (`[:alpha:]`, `[=a=]`, `[.a.]`) is `?`, which matches any one
// character and so reads it as matching wider than bash, never narrower.
func goBracket(expression string) string {
	set := expression[1 : len(expression)-1]
	for _, member := range []string{"[:", "[=", "[."} {
		if strings.Contains(set, member) {
			return "?"
		}
	}
	var translated strings.Builder
	translated.WriteByte('[')
	if set != "" {
		if strings.IndexByte("!^", set[0]) >= 0 {
			translated.WriteByte('^')
			set = set[1:]
		}
	}
	members := []rune(set)
	for index := 0; index < len(members); index++ {
		index = bracketMemberWritten(&translated, members, index)
		if index+2 >= len(members) {
			continue
		}
		if members[index+1] != '-' {
			continue
		}
		translated.WriteByte('-')
		index = bracketMemberWritten(&translated, members, index+2)
	}
	translated.WriteByte(']')
	return translated.String()
}

// bracketMemberWritten writes the member of a bracket set at members[index],
// escaped, and answers the index of its last rune: a backslash and the rune
// it escapes are one member.
func bracketMemberWritten(translated *strings.Builder, members []rune, index int) int {
	if members[index] == '\\' {
		if index+1 < len(members) {
			index++
		}
	}
	translated.WriteByte('\\')
	translated.WriteRune(members[index])
	return index
}

// bracketEnd answers the index just past the bracket expression that opens at
// pattern[open], read as bash reads one: a `!` or `^` after the `[` negates, a
// `]` first in the set is a member, a backslash escapes the byte after it, and
// a class, an equivalence class or a collating symbol is one member. It
// answers -1 when the expression never closes; bash then reads the `[` as a
// literal.
func bracketEnd(pattern string, open int) int {
	index := open + 1
	if index < len(pattern) {
		if strings.IndexByte("!^", pattern[index]) >= 0 {
			index++
		}
	}
	if index < len(pattern) {
		if pattern[index] == ']' {
			index++
		}
	}
	for index < len(pattern) {
		switch pattern[index] {
		case ']':
			return index + 1
		case '\\':
			index += 2
			continue
		case '[':
			index = bracketClassEnd(pattern, index)
			continue
		}
		index++
	}
	return -1
}

// bracketClassEnd answers the index after the class, equivalence class or
// collating symbol that opens at pattern[open] inside a bracket expression
// (`[:alpha:]`, `[=a=]`, `[.a.]`), and open+1 when the `[` opens none and is
// a member.
func bracketClassEnd(pattern string, open int) int {
	if open+1 == len(pattern) {
		return open + 1
	}
	kind := pattern[open+1]
	if strings.IndexByte(":=.", kind) < 0 {
		return open + 1
	}
	closing := strings.Index(pattern[open+2:], string([]byte{kind, ']'}))
	if closing < 0 {
		return open + 1
	}
	return open + 2 + closing + 2
}

// globTyped reports whether a glob segment holds anything but `*`: only a
// segment of bare stars matches any name at all. `spec-desig?`, `t?p`, `s*`,
// `?` and `[t][m][p]` are typed, since each narrows the names it matches.
func globTyped(segment string) bool {
	return strings.Trim(segment, "*") != ""
}

// segmentMatches reports whether a glob segment matches name, as path.Match
// reads it or as bash reads it: path.Match over the segment with bash's
// bracket syntax translated (goGlob). Either match counts, so the bash reading
// only adds matches. substitutionMark is dropped before the segment is read.
//
// A segment path.Match cannot read, as written or translated, is read as
// matching, as HEAD read one, with two corrections, neither where an expansion
// stands in it. followed says the segment stands before a slash, as every
// segment that stands for a name other than the directory's last does. Such a
// segment matches nothing when it cannot end name (segmentEndsElsewhere): an
// expansion may end the segment with any byte. The last one matches nothing
// when it opens with a byte name does not hold (segmentStartsElsewhere).
func segmentMatches(segment, name string, followed bool) bool {
	plain := strings.ReplaceAll(segment, substitutionMark, "")
	matched, err := path.Match(plain, name)
	if matched {
		return true
	}
	bashMatched, bashErr := path.Match(goGlob(plain), name)
	if bashMatched {
		return true
	}
	if err == nil {
		if bashErr == nil {
			return false
		}
	}
	// refuse-by-default: guards bashOwnerRecord -- true is the refusing side: an expansion stands in the segment and may end it with any byte
	if plain != segment {
		return true
	}
	if bashErr == nil {
		if unclosedNegatedBracket(plain, name) {
			return false
		}
	}
	// refuse-by-default: guards bashOwnerRecord -- true is the refusing side: a glob path.Match cannot read is read as reaching the directory, so its line is judged rather than passed
	if !followed {
		return !segmentStartsElsewhere(plain, name)
	}
	return !segmentEndsElsewhere(plain, name)
}

// segmentStartsElsewhere reports that no reader of segment, the last of the
// path judged, can make it stand for name, because the bytes that open it hold
// one name does not: `*.ci'):` before code cannot stand for `spec-design`, for
// its `.`.
//
// Why it is sound: the segment opens right after a slash, and its leading run
// of letters, digits, `_`, `.`, `-`, `*`, `?` and quotes holds nothing that
// ends a word, opens a group or starts an expansion. So every shell keeps each
// typed byte of the run in the one segment, whatever follows, and a typed byte
// that name holds in neither case cannot be matched. `x#` is the exception,
// zsh's `x` repeated no times.
//
// It answers false, which leaves the segment read as matching, where the run is
// followed by a `$`, `^`, `~`, `#` or a backslash, which may change how its
// last bytes are read, or by a blank. Further on, those bytes change nothing
// that stands before them.
func segmentStartsElsewhere(segment, name string) bool {
	rest := strings.TrimLeftFunc(segment, func(character rune) bool {
		if strings.ContainsRune(`'"`, character) {
			return true
		}
		return nameCharacter(character)
	})
	if rest != "" {
		if strings.IndexByte("$^~#\\ \t\n", rest[0]) >= 0 {
			return false
		}
	}
	run := segment[:len(segment)-len(rest)]
	return strings.Trim(strings.ToLower(run), strings.ToLower(name)+`*?'"`) != ""
}

// unclosedNegatedBracket reports whether plain is a split regex character
// class (`[^` with no closing `]`, such as `r'/tmp/[^/]*'` split at `/`) with
// no wildcards or expansions and no leading prefix of name, which bash and zsh
// read as a literal `[` rather than a glob or `^x` negation.
func unclosedNegatedBracket(plain, name string) bool {
	if strings.ContainsAny(plain, "*?$\\") {
		return false
	}
	open := strings.Index(plain, "[^")
	if open < 0 {
		return false
	}
	if bracketEnd(plain, open) >= 0 {
		return false
	}
	prefix := plain[:open]
	if strings.ContainsAny(prefix, "[]^") {
		return false
	}
	if prefix != "" {
		if len(prefix) <= len(name) {
			if strings.EqualFold(prefix, name[:len(prefix)]) {
				return false
			}
		}
	}
	return true
}

// segmentEscapeMax is the longest escape an interpreter decodes into one
// byte, counted from its backslash: `\U00000070`, ten bytes.
const segmentEscapeMax = 10

// segmentEndsElsewhere reports that no reader of segment, a path segment that
// stands before a slash, can end it with the last byte of name, so segment
// cannot stand for name whatever else it holds.
//
// Why it is sound: the byte before the slash is the last byte of the segment
// for every reader. Quote removal drops only quotes and backslashes, a glob
// matches a pattern's last literal byte against the name's last byte, a brace
// expansion keeps the bytes outside its groups, and a later shell that splits
// the text at a blank still ends its word at the slash. So when the segment,
// read past the quotes and backslashes that close it, ends in a byte that
// cannot end a name (segmentEndInert) and is not name's last byte in either
// case, it ends where name does not.
//
// It answers false, which leaves the segment read as matching, wherever a
// reader may put another byte last: `$`, `^` or `~` anywhere in the segment
// (an expansion, a zsh modifier `$x:h`, zsh's `^q` and `x~y`), and a backslash
// within segmentEscapeMax bytes of the end, which may open an escape an
// interpreter decodes (`tm\x70`) or a line continuation. A segment of quotes
// and backslashes alone (the `\` before an escaped slash that opens a path,
// `s/x/\/usr/`) ends elsewhere too: a reader keeps it as those bytes or drops
// it whole, and a dropped segment after one that stands for the name before
// it is still matched as the last name, which this never leaves out.
func segmentEndsElsewhere(segment, name string) bool {
	if strings.ContainsAny(segment, "$^~") {
		return false
	}
	// A zsh globbing flag: under `(#a1)` a segment matches a name it does not
	// end as. ownerRecordFlaggedNamed judges the whole text before this.
	if strings.Contains(segment, "(#") {
		return false
	}
	core := strings.TrimRight(segment, `\'"`)
	if core == "" {
		return true
	}
	if strings.IndexByte(core[max(0, len(core)-segmentEscapeMax):], '\\') >= 0 {
		return false
	}
	last := core[len(core)-1]
	if segmentEndsName(last, name) {
		return false
	}
	return segmentEndInert(last)
}

// segmentEndsName reports whether character is the last byte of name, in
// either case: zsh matches without case under `(#i)`, and so does a file
// system that folds case.
func segmentEndsName(character byte, name string) bool {
	return strings.EqualFold(string(character), name[len(name)-1:])
}

// segmentEndInert reports the bytes that cannot be the end of a name however
// a path segment is read: an ASCII letter or digit, `_`, `.` and `:`, which
// every reader keeps as themselves; a space, a tab and a newline, which a
// shell either keeps or splits the word at; and `(`, `=` and `,`, which a
// shell keeps or starts a group, a value or an alternative after, never
// before the slash that follows.
func segmentEndInert(character byte) bool {
	if character >= 'a' && character <= 'z' {
		return true
	}
	if character >= 'A' && character <= 'Z' {
		return true
	}
	if character >= '0' && character <= '9' {
		return true
	}
	return strings.IndexByte("_.:(=, \t\n", character) >= 0
}

// markedSegments answers text with substitutionMark dropped from each
// slash-separated segment that is empty, `.` or `..` without it. path.Clean
// then reads the answer as it reads text with every mark dropped, and every
// other segment keeps the marks that say an expansion stands in it
// (segmentMatches).
func markedSegments(text string) string {
	if !strings.Contains(text, substitutionMark) {
		return text
	}
	segments := strings.Split(text, "/")
	for index, segment := range segments {
		plain := strings.ReplaceAll(segment, substitutionMark, "")
		if oneOf(plain, "", ".", "..") {
			segments[index] = plain
		}
	}
	return strings.Join(segments, "/")
}

// ownerRecordUnparsedNamed reports whether a line the hook holds no tree for
// names the records directory, each of its tokens read as the tokens of a
// body a shell runs are read (ownerRecordTokenNamed): every word, split where
// bash splits one at a blank, a carriage return or an operator byte outside
// quotes, and every token split at each of those bytes whatever the quoting,
// since the quoting of a line the parser refused is not known. A token that
// starts with `!` is also read without it: the Bash tool runs zsh, where
// `>!`, `>>!` and `>&!` write the file after the `!` (zshForcedOverwrite).
// HEAD read such a line by its text alone, so this reading only adds. It
// answers true once work is spent.
func ownerRecordUnparsedNamed(command string, starts []string, work *ownerRecordWork) string {
	tokens := strings.FieldsFunc(command, unparsedSeparator)
	tokens = append(tokens, unparsedWords(command)...)
	var targets []string
	for _, token := range tokens {
		target, forced := strings.CutPrefix(token, "!")
		if !forced {
			continue
		}
		// A lone `!` (`if ! grep ...`) leaves no target to read.
		if target != "" {
			targets = append(targets, target)
		}
	}
	tokens = append(tokens, targets...)
	for _, token := range tokens {
		if reason := ownerRecordTokenNamedReason("unparsed token", "ownerRecordUnparsedNamed", token, starts, false, work); reason != "" {
			return reason
		}
	}
	// The tokens split at `(`, so a globbing flag is read from the line: under
	// one, the token after it may stand for a name it does not spell. Any `(#`
	// counts here, not only one before a letter (globFlagOpening): the line
	// is read as typed, so a backslash-newline or a quote between the `#` and
	// the flag's letter (`(#\<newline>a3)`), which zsh drops, still opens one.
	if !strings.Contains(command, "(#") {
		return ""
	}
	for _, token := range tokens {
		if reason := ownerRecordFlaggedNamedReason(globFlagText+token, starts); reason != "" {
			return "unparsed token " + ownerRecordSnippet(token) + ": " + reason + " (ownerRecordUnparsedNamed)"
		}
	}
	return ""
}

// unparsedSeparator reports the bytes the tokens of a line the parser refused
// split at: a blank, a newline, a carriage return and each byte of a bash
// operator.
func unparsedSeparator(character rune) bool {
	return strings.ContainsRune(" \t\n\r;&|<>()", character)
}

// unparsedWords answers the words of text split at each unparsedSeparator byte
// bash reads unquoted, with their quoting kept.
func unparsedWords(text string) []string {
	words := []string{}
	var quoting shellQuoting
	start := 0
	for index := range len(text) {
		if !quoting.next(text[index]) {
			continue
		}
		if !unparsedSeparator(rune(text[index])) {
			continue
		}
		if index > start {
			words = append(words, text[start:index])
		}
		start = index + 1
	}
	if start < len(text) {
		words = append(words, text[start:])
	}
	return words
}
