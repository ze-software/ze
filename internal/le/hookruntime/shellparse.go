// Design: docs/contributing/running-commands.md -- session identity, and what each agent owns
// Related: runtime.go -- the context that holds the one parse of a call
// Related: session.go -- commandOutsideReaders, the parse's first reader
package hookruntime

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// commandParse is the result of reading one command line as bash: the
// statement tree, or the reason the line did not parse. Exactly one of the two
// is set, and a caller asks parsed before it reads the tree.
type commandParse struct {
	// file is the statement tree, nil when the line did not parse.
	file *syntax.File
	// failure says why the line did not parse, in words a refusal carries.
	// It is set exactly when file is nil.
	failure string
}

// parsed reports whether the line parsed as bash. A line that did not is no
// reader line: nothing the hook could read from it may lift a verdict.
func (parse commandParse) parsed() bool {
	return parse.file != nil
}

// shellParse holds the one parse of a Bash call's command for the whole hook
// call. It lives in the call's shared state (callState, runtime.go): Run's
// checks each receive a copy of the context, and the copies share that
// state, so the first check that asks parses the line and every later one
// reads that result. It is not safe for concurrent use: Run calls its checks
// one after another.
type shellParse struct {
	done   bool
	result commandParse
}

// commandParse answers the parse of the call's command, parsing it on the
// first ask. A context built without newContext (a unit test's literal)
// holds no call state, so the line is parsed for that one ask and the result
// is the same.
func (ctx context) commandParse() commandParse {
	command := stringInput(ctx.input, "command")
	if ctx.call == nil {
		return parseCommandLine(command)
	}
	if !ctx.call.parse.done {
		ctx.call.parse.result = parseCommandLine(command)
		ctx.call.parse.done = true
	}
	return ctx.call.parse.result
}

// parseBashLine is the parser parseCommandLine calls. It is a variable only
// so a test can put a parser that panics in its place and prove the
// containment (TestParserPanicIsAnUnparsedLine).
var parseBashLine = parseBash

// parseBash reads a line with the bash grammar of mvdan.cc/sh, the parser
// behind shfmt. Every option is passed here rather than left to the library's
// default: the bash variant, because the Bash tool runs bash, and the
// comments kept in the tree, because a comment that ends in a backslash is
// one the parser reads otherwise than bash (treeMisreadsLine). A comment runs
// nothing, and no walk of the hook reads a Comment node as a command.
func parseBash(line string) (*syntax.File, error) {
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash), syntax.KeepComments(true))
	return parser.Parse(strings.NewReader(line), "")
}

// The two shapes of a parsed line whose tree names fewer commands than bash
// runs. Each completes "It holds ...", as the reader-line constructs do.
const (
	outsideCommentJoin = "a comment that ends in a backslash: the parser joins the next line into the comment's statement, while bash ends the comment there and runs that line"
	outsideDollarJoin  = "a `$` followed by a backslash-newline: bash joins the lines and reads the expansion or substitution that follows, while the parser reads the `$` as text"
)

// treeMisreadsLine answers why bash runs a parsed line otherwise than its
// tree shows, and "" when the hook knows no such reason. A line it names is
// read by no walk of the tree: the reader-line predicate puts it outside,
// and the guards and the identity check judge it by its text.
//
// All three shapes come from the lexer (vendor/mvdan.cc/sh/v3/syntax/lexer.go):
// it drops a carriage return before a newline and every NUL byte, while bash
// keeps them in words (which can also hide the two shapes below from a byte
// scan); it joins a backslash-newline before it ends a comment, so the next
// line becomes words of the commented statement; and after a `$` it looks at
// the next byte as typed, so `$` then a backslash-newline is a literal `$`
// where bash, which removes the backslash-newline first, reads `$(`, `${` or
// `$name`. The `$` test is on the text and so also fires inside single
// quotes, where bash keeps it literal, which is the refusing side.
func treeMisreadsLine(command string, parse commandParse) string {
	if strings.ContainsAny(command, "\r\x00") {
		return outsideControlByte
	}
	if strings.Contains(command, "$\\\n") {
		return outsideDollarJoin
	}
	if !parse.parsed() {
		return ""
	}
	joined := false
	syntax.Walk(parse.file, func(node syntax.Node) bool {
		comment, ok := node.(*syntax.Comment)
		if !ok {
			return !joined
		}
		if commentJoins(command, comment) {
			joined = true
		}
		return !joined
	})
	if joined {
		return outsideCommentJoin
	}
	return ""
}

// commentJoins reports whether a comment's line, as typed, ends in a
// backslash, or its text holds a newline: either way the lexer read the
// newline as joined, and bash ends a comment at every newline.
func commentJoins(command string, comment *syntax.Comment) bool {
	if strings.ContainsRune(comment.Text, '\n') {
		return true
	}
	start := comment.Hash.Offset()
	if start >= uint(len(command)) {
		// An offset outside the line is a comment the hook cannot place,
		// answered on the refusing side.
		return true
	}
	rest := command[start:]
	end := strings.IndexByte(rest, '\n')
	if end < 1 {
		// The comment ends the line, where a trailing backslash is
		// refused on its own (trailingBackslash).
		return false
	}
	return rest[end-1] == '\\'
}

// parseCommandLine reads one command line as bash. The parser is third-party
// code on the path of every Bash call of every session, so a panic inside it
// is contained here and answered as a line that did not parse. Run's own
// recover would answer exit 0 for it, and a line the hook cannot read would
// then pass every check unjudged: a hook that cannot read a line never clears
// it.
func parseCommandLine(line string) (parse commandParse) {
	defer func() {
		if recovered := recover(); recovered != nil {
			parse = commandParse{failure: "the bash parser failed on it (" + fmt.Sprint(recovered) + ")"}
		}
	}()
	// The parser drops a carriage return that comes before a newline, and
	// bash keeps it in the word (TestWordValuesMatchBash: bash passes `x\r`
	// where the tree reads `x`). A tree that disagrees with bash proves
	// nothing, so such a line is one the hook cannot read.
	if strings.ContainsRune(line, '\r') {
		return commandParse{failure: "it holds a carriage return, which bash keeps in the word and the parser drops"}
	}
	file, err := parseBashLine(line)
	if err != nil {
		return commandParse{failure: err.Error()}
	}
	if file == nil {
		return commandParse{failure: "the bash parser answered no statement tree and no error"}
	}
	return commandParse{file: file}
}

// wordValue is one parsed word as bash hands it to the command that receives
// it, read by readWord.
type wordValue struct {
	// text is the word with its quoting removed. When expands is false it is
	// exactly the argument bash passes. When expands is true it holds only the
	// word's literal parts, and nothing may take it for the argument: bash
	// replaces the expansions, then may split the result or match it against
	// the files of the working directory.
	text string
	// expands reports that the shell changes the word before the command
	// receives it: a parameter expansion, a command or process substitution,
	// arithmetic, an unquoted glob character, a brace expansion, an extended
	// glob, or a tilde prefix.
	expands bool
}

// wordNotRead is readWord's answer for a word whose value it cannot give.
// Its message completes "the word ...", so a refusal can carry it as is.
type wordNotRead struct {
	reason string
}

func (err wordNotRead) Error() string {
	return "its value is not read: " + err.reason
}

// readWord reads one word of the parsed line into the value bash passes for
// it. This is the only hand-written reading of shell text the hook keeps, and
// it works inside one word the parser already delimited: the parser has
// already joined each backslash-newline outside single quotes (the lexer's
// escNewl never reaches a Lit's Value), and a Lit keeps every other backslash
// as written, so the quote removal below is bash's own:
//
//   - outside quotes, a backslash drops and keeps the next character;
//   - inside double quotes, a backslash drops only before `$`, a backtick,
//     `"`, `\` and a newline;
//   - a single-quoted part is taken whole;
//   - a `$` the parser leaves in a Lit (`"foo$"`, a lone `$`) is that
//     character.
//
// ANSI-C quoting (`$'...'`) and locale quoting (`$"..."`) answer wordNotRead:
// bash decodes their escapes or translates them, and the hook does neither.
// A part of a kind this function does not list answers wordNotRead too, so a
// word nobody taught it to read is never given a value. TestWordValuesMatchBash
// compares the reading with what a real bash passes.
func readWord(word *syntax.Word) (wordValue, error) {
	return readWordMarking(word, "")
}

// readWordMarking is readWord with marker written where each part bash
// expands stands, inside double quotes included, so a reader of the text
// knows what the expansions may add and where (ownerRecordWordNamed). With
// marker "" it is readWord.
func readWordMarking(word *syntax.Word, marker string) (wordValue, error) {
	reading := wordReading{marker: marker}
	for index, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			reading.unquoted(part.Value, index == 0)
		case *syntax.SglQuoted:
			if part.Dollar {
				return wordValue{}, wordNotRead{reason: "it holds ANSI-C quoting ($'...'), whose escapes bash decodes and the hook does not"}
			}
			reading.text.WriteString(part.Value)
		case *syntax.DblQuoted:
			if part.Dollar {
				return wordValue{}, wordNotRead{reason: `it holds locale quoting ($"..."), which bash translates through the message catalog`}
			}
			if err := reading.doubleQuoted(part.Parts); err != nil {
				return wordValue{}, err
			}
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp, *syntax.ProcSubst, *syntax.ExtGlob, *syntax.BraceExp:
			reading.expands = true
			reading.text.WriteString(reading.marker)
		default:
			return wordValue{}, wordNotRead{reason: "it holds a part of a kind the hook does not read"}
		}
	}
	return wordValue{text: reading.text.String(), expands: reading.expands}, nil
}

// wordReading is the state of readWord across the parts of one word. The
// glob and brace marks span parts because bash matches a pattern or a brace
// expansion over the whole word: `[a"b"]` is still a bracket expression.
type wordReading struct {
	text    strings.Builder
	expands bool
	// marker is written where each expansion stands (readWordMarking); ""
	// for readWord, whose text holds only the literal parts.
	marker string
	// assignment is set when the word starts with a name and `=`. Bash, out
	// of POSIX mode, expands a tilde after that `=` or after a `:` in such a
	// word even when it is a command's argument.
	assignment bool
	// bracketOpen is set by an unquoted `[`: a later unquoted `]` makes the
	// word a pattern. A lone `[` is a literal.
	bracketOpen bool
	// braceOpen and braceSeparator follow an unquoted `{` and an unquoted `,`
	// or `..` after it; a later unquoted `}` makes a brace expansion. The
	// test is wider than bash's (it ignores nesting and the shape of a
	// sequence), so a word it marks may be one bash leaves alone, which is
	// the safe side: an expanded word is never taken for its text.
	braceOpen      bool
	braceSeparator bool
}

// unquoted reads one unquoted literal. first reports that it opens the word,
// where a tilde prefix and an assignment's name can start.
func (reading *wordReading) unquoted(raw string, first bool) {
	if first && assignmentShaped(raw) {
		reading.assignment = true
	}
	for index := 0; index < len(raw); index++ {
		character := raw[index]
		if character == '\\' && index+1 < len(raw) {
			index++
			if raw[index] != '\n' {
				reading.text.WriteByte(raw[index])
			}
			continue
		}
		reading.markExpansion(raw, index, first)
		reading.text.WriteByte(character)
	}
}

// markExpansion sets expands when the unquoted, unescaped byte at raw[index]
// makes bash change the word. Every byte it tests is ASCII, so it never
// splits a UTF-8 sequence.
func (reading *wordReading) markExpansion(raw string, index int, first bool) {
	switch raw[index] {
	case '*', '?':
		reading.expands = true
	case '[':
		reading.bracketOpen = true
	case ']':
		if reading.bracketOpen {
			reading.expands = true
		}
	case '{':
		reading.braceOpen = true
	case ',':
		if reading.braceOpen {
			reading.braceSeparator = true
		}
	case '.':
		if reading.braceOpen && index+1 < len(raw) && raw[index+1] == '.' {
			reading.braceSeparator = true
		}
	case '}':
		if reading.braceOpen && reading.braceSeparator {
			reading.expands = true
		}
	case '~':
		if first && index == 0 {
			reading.expands = true
			return
		}
		if reading.assignment && index > 0 && strings.IndexByte("=:", raw[index-1]) >= 0 {
			reading.expands = true
		}
	}
}

// doubleQuoted reads the parts inside one pair of double quotes. Glob and
// brace characters are literal there, and a tilde is not a prefix.
func (reading *wordReading) doubleQuoted(parts []syntax.WordPart) error {
	for _, part := range parts {
		switch part := part.(type) {
		case *syntax.Lit:
			reading.doubleQuotedLiteral(part.Value)
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
			reading.expands = true
			reading.text.WriteString(reading.marker)
		default:
			return wordNotRead{reason: "it holds, inside double quotes, a part of a kind the hook does not read"}
		}
	}
	return nil
}

// doubleQuotedLiteral reads one literal inside double quotes, where a
// backslash drops only before `$`, a backtick, `"`, `\` and a newline, and a
// backslash-newline joins the lines.
func (reading *wordReading) doubleQuotedLiteral(raw string) {
	for index := 0; index < len(raw); index++ {
		character := raw[index]
		if character == '\\' && index+1 < len(raw) && strings.IndexByte("$`\"\\\n", raw[index+1]) >= 0 {
			index++
			if raw[index] != '\n' {
				reading.text.WriteByte(raw[index])
			}
			continue
		}
		reading.text.WriteByte(character)
	}
}

// assignmentShaped reports whether a word's opening literal is a shell name
// followed by `=`, the shape bash gives a tilde after `=` or `:` in.
func assignmentShaped(raw string) bool {
	equals := strings.IndexByte(raw, '=')
	if equals < 1 {
		return false
	}
	for index := range equals {
		character := raw[index]
		letter := character == '_' || (character|0x20 >= 'a' && character|0x20 <= 'z')
		if letter {
			continue
		}
		if index > 0 && character >= '0' && character <= '9' {
			continue
		}
		return false
	}
	return true
}
