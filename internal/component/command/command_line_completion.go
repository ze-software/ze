// Design: docs/architecture/cli/command-completion.md -- command-line argument inner words, tail offsets, and escaping

package command

import (
	"slices"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// CompletionAnswer carries the candidates returned by TreeCompleter together
// with whether live candidates are waiting for an explicit request and how many
// trailing raw bytes of the input a candidate replaces on insertion.
type CompletionAnswer struct {
	Suggestions []Suggestion
	Pending     bool
	TailBytes   int
}

type rawTokenSpan struct {
	start  int
	end    int
	quoted bool
}

// PathValueAnchorIndex answers the zero-based word index in path at which the
// named path-value leaf is anchored, or -1 if path or its definitions declare
// no such ancestor position.
func PathValueAnchorIndex(path string, node *Node, leafName string) int {
	pathFields := splitFields(path)
	if len(pathFields) < 2 {
		return -1
	}
	defs := argDefsForCompletion(path, node)
	var def *ArgDef
	for i := range defs {
		if strings.EqualFold(defs[i].Name(), leafName) {
			def = &defs[i]
			break
		}
	}
	if def == nil {
		return -1
	}
	for i := range len(pathFields) - 1 {
		if def.Anchor() != "" && strings.EqualFold(pathFields[i], def.Anchor()) {
			return i
		}
		if strings.EqualFold(pathFields[i], def.Name()) {
			return i
		}
	}
	return -1
}

// CommandLineInsertText formats candidate for insertion into an operational
// command line carrying an ArgumentCommandLine leaf. wholeOuterQuoted is true
// when the candidate sits inside an open outer double quote (such as `run "...`),
// and false when the outer line has no enclosing quote around the inner line.
func CommandLineInsertText(candidate string, wholeOuterQuoted bool) string {
	inner := formatInvocationValue(candidate)
	if wholeOuterQuoted {
		var tb textbuf.Buffer
		for i := range len(inner) {
			c := inner[i]
			if c == '"' || c == '\\' {
				tb.Byte('\\')
			}
			tb.Byte(c)
		}
		return tb.String()
	}
	if inner == candidate {
		return inner
	}
	return formatInvocationValue(inner)
}

func formatInvocationValue(value string) string {
	var tb textbuf.Buffer
	WriteInvocationValue(&tb, value)
	return tb.String()
}

// scanOuterTokenSpans returns the raw byte spans of tokens in rawInput before
// any unquoted pipe, matching scanInvocation token boundaries.
func scanOuterTokenSpans(rawInput string) []rawTokenSpan {
	trimmed := strings.TrimLeftFunc(rawInput, unicode.IsSpace)
	lead := len(rawInput) - len(trimmed)
	if trimmed == "" {
		return nil
	}
	var spans []rawTokenSpan
	inQuote := false
	tokenStart := -1
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if inQuote {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			if tokenStart < 0 {
				tokenStart = lead + i
			}
			inQuote = true
			continue
		}
		if c == '|' {
			break
		}
		isSpace := c == ' ' || c == '\t'
		if isSpace {
			if tokenStart >= 0 {
				spans = append(spans, rawTokenSpan{
					start:  tokenStart,
					end:    lead + i,
					quoted: rawInput[tokenStart] == '"',
				})
				tokenStart = -1
			}
			continue
		}
		if tokenStart < 0 {
			tokenStart = lead + i
		}
	}
	if tokenStart >= 0 {
		spans = append(spans, rawTokenSpan{
			start:  tokenStart,
			end:    len(rawInput),
			quoted: rawInput[tokenStart] == '"',
		})
	}
	return spans
}

func lastOuterTokenBytes(rawInput string, quoteOpen bool) int {
	if quoteOpen {
		spans := scanOuterTokenSpans(rawInput)
		if len(spans) == 0 {
			return 0
		}
		return len(rawInput) - spans[len(spans)-1].start
	}
	if invocationEndsWithSpace(rawInput) {
		return 0
	}
	spans := scanOuterTokenSpans(rawInput)
	if len(spans) == 0 {
		return 0
	}
	return len(rawInput) - spans[len(spans)-1].start
}

// decodeQuotedWithOffsets decodes rawInner (the bytes following an opening `"`)
// under quotedEscape rules and returns the decoded string alongside offsets[j],
// mapping each decoded byte index j (and sentinel len(decoded)) to its raw byte
// offset inside rawInner.
func decodeQuotedWithOffsets(rawInner string) (decoded string, offsets []int, err error) {
	var tb textbuf.Buffer
	offsets = make([]int, 0, len(rawInner)+1)
	for i := 0; i < len(rawInner); {
		c := rawInner[i]
		if c == '\\' {
			b, ok := quotedEscape(rawInner, i)
			if !ok {
				return "", nil, ErrBackslashInInvocation
			}
			offsets = append(offsets, i)
			tb.Byte(b)
			i += 2
			continue
		}
		if c == '"' {
			// Unescaped quote inside rawInner closes the outer quote unexpectedly;
			// stop decoding cleanly.
			offsets = append(offsets, i)
			return tb.String(), offsets, nil
		}
		offsets = append(offsets, i)
		tb.Byte(c)
		i++
	}
	offsets = append(offsets, len(rawInner))
	return tb.String(), offsets, nil
}

// findInnerPartialWord scans segment (either a pipe-free command part or the
// final pipe stage after the last "|") and returns the unfinished trailing word
// and its start byte offset inside segment, or hasPartial=false when segment
// ends with unquoted whitespace or is empty.
func findInnerPartialWord(segment string, backslashLiteralOutsideQuotes bool) (word string, wordStart int, hasPartial bool, err error) {
	if strings.TrimSpace(segment) == "" {
		return "", len(segment), false, nil
	}
	var current textbuf.Buffer
	wordStarted := false
	tokenStart := 0
	inQuote := false
	for i := 0; i < len(segment); {
		c := segment[i]
		if inQuote {
			if c == '\\' {
				b, ok := quotedEscape(segment, i)
				if !ok {
					return "", 0, false, ErrBackslashInInvocation
				}
				current.Byte(b)
				i += 2
				continue
			}
			if c == '"' {
				inQuote = false
				i++
				continue
			}
			current.Byte(c)
			i++
			continue
		}
		if c == '\\' {
			if !backslashLiteralOutsideQuotes {
				return "", 0, false, ErrBackslashInInvocation
			}
			if !wordStarted {
				tokenStart = i
				wordStarted = true
				current.Reset()
			}
			current.Byte(c)
			i++
			continue
		}
		if c == '"' {
			inQuote = true
			if !wordStarted {
				tokenStart = i
				wordStarted = true
				current.Reset()
			}
			i++
			continue
		}
		if unicode.IsSpace(rune(c)) {
			if wordStarted {
				wordStarted = false
				current.Reset()
			}
			i++
			continue
		}
		if !wordStarted {
			tokenStart = i
			wordStarted = true
			current.Reset()
		}
		current.Byte(c)
		i++
	}
	if inQuote {
		return current.String(), tokenStart, true, nil
	}
	if !wordStarted {
		return "", len(segment), false, nil
	}
	if invocationEndsWithSpace(segment) {
		return "", len(segment), false, nil
	}
	return current.String(), tokenStart, true, nil
}

// commandLineWordAndTail extracts the inner word to match and how many trailing
// raw bytes of rawInput a chosen candidate replaces. wholeOuterQuoted is true
// when the command line argument sits inside a single open outer double quote.
func commandLineWordAndTail(rawInput, partial string, quoteOpen, wholeOuterQuoted bool) (word string, tailBytes int, err error) {
	if !wholeOuterQuoted {
		return partial, lastOuterTokenBytes(rawInput, quoteOpen), nil
	}
	spans := scanOuterTokenSpans(rawInput)
	if len(spans) == 0 {
		return "", 0, nil
	}
	lastSpan := spans[len(spans)-1]
	if !lastSpan.quoted {
		return "", 0, nil
	}
	rawInner := rawInput[lastSpan.start+1:]
	innerText, offsets, err := decodeQuotedWithOffsets(rawInner)
	if err != nil {
		return "", 0, err
	}
	scanned, scanErr := scanInvocation(innerText, true)
	if scanErr != nil {
		return "", 0, scanErr
	}
	if scanned.pipeAt < 0 {
		partialWord, wordStart, hasPartial, wErr := findInnerPartialWord(innerText, false)
		if wErr != nil {
			return "", 0, wErr
		}
		// refuse-by-default: guards TreeCompleter.completeWordsAnswer -- trailing whitespace inside an outer quote has no partial word and replaces zero bytes
		if !hasPartial {
			return "", 0, nil
		}
		rawWordStart := lastSpan.start + 1 + offsets[wordStart]
		return partialWord, len(rawInput) - rawWordStart, nil
	}
	typed, stage, stageErr := typedPipeStage(innerText, scanned.pipeAt)
	if stageErr != nil {
		return "", 0, stageErr
	}
	partialWord, stageWordStart, hasPartial, wErr := findInnerPartialWord(stage, true)
	if wErr != nil {
		return "", 0, wErr
	}
	// refuse-by-default: guards TreeCompleter.completeWordsAnswer -- trailing whitespace after an inner pipe has no partial word and replaces zero bytes
	if !hasPartial {
		return "", 0, nil
	}
	stageBase := scanned.pipeAt + 1 + len(typed)
	rawWordStart := lastSpan.start + 1 + offsets[stageBase+stageWordStart]
	return partialWord, len(rawInput) - rawWordStart, nil
}

// commandLineOuterState determines whether an ArgumentCommandLine leaf in
// rawInput has already closed its outer quote (nothing more to ask), whether
// it is currently inside one open outer quote (wholeOuterQuoted), and the
// joined inner line text.
func commandLineOuterState(
	rawInput string,
	res resolvedPath,
	instance string,
	partial string,
	quoteOpen bool,
) (restActive, closedQuote, wholeOuterQuoted bool, innerLine string) {
	allArgs := append(slices.Clone(res.arguments), partial)
	defs := argDefsForCompletion(textbuf.Join(res.registered, " "), res.node)
	start, from, _ := CommandLineArgRange(res.typed, allArgs, defs, res.bound)
	if start < 0 {
		return false, false, false, ""
	}
	spans := scanOuterTokenSpans(rawInput)
	instCount := 0
	if instance != "" {
		instCount = 3
	}
	firstInnerToken := len(res.typed) + instCount + from
	if firstInnerToken < len(spans) && spans[firstInnerToken].quoted {
		if !quoteOpen {
			// The rest-of-line leaf opened and closed an outer double quote.
			return true, true, false, ""
		}
		if from == len(res.arguments) {
			wholeOuterQuoted = true
		}
	}
	return true, false, wholeOuterQuoted, strings.Join(allArgs[from:], " ")
}

// CommandLineArgRange answers the argument-slice indices of the command-line
// argument (start before any keyword introducing it, [from:end) holding the
// inner command text). When defs declares a ze:rest-of-line leaf, RestOfLineRange
// decides it; otherwise a trailing non-path string leaf (when every other
// mandatory leaf is already bound in preMatched) is matched either by its
// keyword pair or as a lone bare token.
func CommandLineArgRange(pathWords, args []string, defs []ArgDef, preMatched map[string]string) (start, from, end int) {
	if s, f := RestOfLineRange(args, defs, preMatched); s >= 0 {
		return s, f, len(args)
	}
	var cmdLeaf *ArgDef
	for i := range defs {
		def := &defs[i]
		if def.Kind() == ArgFlag {
			continue
		}
		if def.PositionalOnly() {
			continue
		}
		if _, isBound := preMatched[def.Name()]; isBound {
			continue
		}
		if isPathPlacedDef(pathWords, def) {
			if def.Mandatory() {
				return -1, -1, -1
			}
			continue
		}
		if cmdLeaf == nil && def.Kind() == ArgString {
			cmdLeaf = def
			continue
		}
		if def.Mandatory() {
			return -1, -1, -1
		}
	}
	if cmdLeaf == nil {
		return -1, -1, -1
	}
	if len(args) >= 2 {
		if strings.EqualFold(args[0], cmdLeaf.Name()) {
			return 0, 1, 2
		}
	}
	if len(args) == 1 {
		return 0, 0, 1
	}
	return -1, -1, -1
}

func isPathPlacedDef(typedPath []string, def *ArgDef) bool {
	if def.Anchor() != "" {
		return true
	}
	for _, tok := range typedPath {
		if strings.EqualFold(tok, def.Name()) {
			return true
		}
	}
	return false
}

// GhostTextFromAnswer derives the inline ghost text from a CompletionAnswer.
// For candidates carrying an InsertText/TailBytes (path values and command line
// arguments), ghost text appears only when InsertText starts with the typed
// tail, and a common prefix across multiple candidates appears only when each
// candidate is inserted literally as it is shown.
func GhostTextFromAnswer(input string, ans CompletionAnswer) string {
	if ans.Pending {
		return ""
	}
	if len(ans.Suggestions) == 0 {
		return ""
	}
	if input == "" {
		return ""
	}
	if ans.TailBytes == 0 && !hasInsertText(ans.Suggestions) {
		return GhostTextFrom(input, ans.Suggestions)
	}
	if ans.TailBytes <= 0 {
		return ""
	}
	if ans.TailBytes > len(input) {
		return ""
	}
	for _, s := range ans.Suggestions {
		if s.Type == SuggestionError {
			return ""
		}
	}
	typedTail := input[len(input)-ans.TailBytes:]
	if len(ans.Suggestions) == 1 {
		ins := ans.Suggestions[0].InsertText
		if ins == "" {
			ins = ans.Suggestions[0].Text
		}
		if !strings.HasPrefix(ins, typedTail) {
			return ""
		}
		return ins[len(typedTail):]
	}
	var matching []Suggestion
	for _, s := range ans.Suggestions {
		ins := s.InsertText
		if ins != "" && ins != s.Text {
			return ""
		}
		if strings.HasPrefix(s.Text, typedTail) {
			matching = append(matching, s)
		}
	}
	if len(matching) == 0 {
		return ""
	}
	common := matching[0].Text
	for _, m := range matching[1:] {
		common = commonPrefix(common, m.Text)
	}
	if len(common) <= len(typedTail) {
		return ""
	}
	return common[len(typedTail):]
}

func hasInsertText(suggestions []Suggestion) bool {
	for _, s := range suggestions {
		if s.InsertText != "" {
			return true
		}
	}
	return false
}
