// Design: docs/architecture/api/commands.md — the dispatcher judges the words after a command
// Related: dispatch_line.go — ReadDispatchLine, which reads the line this file rewrites
// Related: render_counted_document.go — the surface formatter, which reads the same line
// Related: command_scope.go — the default selector and retired spellings judged here
// Related: value_kind.go — the kinds a `| limit` value and a default-key word are judged by
// Related: local_data.go — validateModelArgsAs, the model route that runs the same judgment
//
// tail_judgment.go is the ONE place the words typed after a command are
// judged and the line is rewritten into its pipe form. Every consumer of a
// line reads it through here: the daemon dispatcher (ReadDispatchLineWith,
// with the commands it resolves itself), the surfaces that render the chain
// themselves (prepareDocumentPipes), the local routes (ServeLocal) and
// `ze <verb>` (CanonicalLine), so accounting, authorization, the handler and
// the formatter see one line.

package command

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// commandPathWordsMax bounds how many leading words of a line are tried as a
// command path. A command path is a handful of words; a long line (an update
// with its attributes and prefixes) then costs at most this many lookups
// rather than one per word.
const commandPathWordsMax = 16

// commandKeyBytesInline sizes the stack buffer a line's candidate command
// path is built in (commandPathKey). A longer run of words grows it on the
// heap and stays correct; a command path fits in far less.
const commandKeyBytesInline = 128

// tailJudgment is what judgeTail answers for the words typed after a command:
// the words that stay its arguments, in the order typed, and the pipe stages
// the rest became, each its operation name first. stages is nil when nothing
// was rewritten.
type tailJudgment struct {
	kept   []string
	stages [][]string
}

// tailVerdict is what judgeCommandTail answers for a line: the command path it
// names (known is false when it names none, and path is then empty), and,
// when a word after the command was rewritten (rewritten), the line in its
// pipe form (text).
type tailVerdict struct {
	path      string
	known     bool
	rewritten bool
	text      string
}

// CanonicalLine answers input as every consumer reads it: the words typed
// after the command judged in the order of docs/architecture/api/commands.md,
// "The dispatcher takes the line with its pipe chain", a view word or a
// default-selector value rewritten into the pipe form, and the value of each
// `| limit <key> <value>` the command declares replaced by the canonical
// value its key's kind answers. A line nothing rewrote is answered unchanged,
// byte for byte. A refused word or value answers the operator error and no
// line.
//
// It reads the line as the dispatcher does (readDispatchLine), so the
// `| limit` operations it judges are the ones the partition hands the
// command. A line the scanner refuses is answered unchanged, for the reader
// that runs it to refuse with the column.
//
// The command is the longest leading run of words this process knows as a
// command (dispatchedCommand). A line naming none is answered unchanged: the
// route that reads it refuses an unknown command itself. It is for a process
// that holds no dispatcher; a route inside the daemon reads the line with the
// dispatcher's resolver (ReadDispatchLineWith, ReadStreamLineWith), which also
// knows the commands only the daemon holds.
//
// CanonicalLine is idempotent: the line it answers holds no word after its
// command that it would rewrite again. Safe for concurrent use.
func CanonicalLine(input string) (string, error) {
	return CanonicalLineWith(input, dispatchedCommand)
}

// CanonicalLineWith is CanonicalLine with the command resolved by resolve: a
// formatter inside the daemon passes its dispatcher's resolver
// (Dispatcher.LineResolver, through RenderOptions.Resolve), so it judges the
// line under the command the dispatcher runs, a selector typed inside a
// builtin and a plugin's deprecated alias included. Safe for concurrent use
// when resolve is.
func CanonicalLineWith(input string, resolve CommandResolver) (string, error) {
	line, scanErr, err := readDispatchLine(input, resolve)
	// refuse-by-default: guards ReadDispatchLine -- a line the scanner refuses is answered by its reader with the column; no word of it can be judged here.
	if scanErr != nil {
		return input, nil //nolint:nilerr // the scan error is the reader's to refuse with the column; this line is not judged here
	}
	if err != nil {
		return "", err
	}
	return line.text, nil
}

// judgeCommandTail judges the words typed after the command resolve names in
// words (judgeTail) and answers the command and, when a word was rewritten,
// the line in pipe form: the command as typed, the words that stay arguments,
// the stages the rest became, then the chain typed after pipeAt (-1 when
// none), byte for byte.
//
// A line naming no known command, with no word after its command, or whose
// command declares nothing the judgment reads (tailJudgedFor) is answered
// unrewritten before any word of its tail is read, so a long line of a
// command that declares nothing costs no allocation here.
//
// A line whose words name the command under another spelling (a plugin's
// deprecated alias, CommandResolution.Respelled) is always answered
// rewritten, the command's own path in place of those words, and its tail is
// judged under that path: the alias carries none of the declarations the
// judgment and the pipe partition read by the typed words.
func judgeCommandTail(input string, words []string, pipeAt int, resolve CommandResolver) (tailVerdict, error) {
	resolved, err := resolve(words)
	if err != nil {
		return tailVerdict{}, err
	}
	verdict := tailVerdict{path: resolved.Path, known: resolved.Known}
	// refuse-by-default: guards ReadDispatchLine -- a line naming no known command is refused as unknown by the route that resolves it, so nothing here may rewrite it.
	if !resolved.Known {
		return verdict, nil
	}
	if resolved.Consumed < 1 {
		return tailVerdict{}, errors.New("BUG: the command resolver named a command with no word of the line")
	}
	if resolved.Consumed > len(words) {
		return tailVerdict{}, errors.New("BUG: the command resolver consumed more words than the line holds")
	}
	head, tail := words[:resolved.Consumed], words[resolved.Consumed:]
	if resolved.Respelled {
		head = strings.Fields(resolved.Path)
	}
	judged, err := judgeResolvedTail(resolved.Path, head, tail)
	if err != nil {
		return tailVerdict{}, err
	}
	if judged.stages == nil {
		if !resolved.Respelled {
			return verdict, nil
		}
		judged.kept = tail
	}
	var tb textbuf.Buffer
	writeLineWords(&tb, head)
	writeLineWords(&tb, judged.kept)
	for _, stage := range judged.stages {
		writePipeStage(&tb, stage)
	}
	if pipeAt >= 0 {
		tb.Byte(' ').Str(strings.TrimSpace(input[pipeAt:]))
	}
	verdict.rewritten, verdict.text = true, tb.String()
	return verdict, nil
}

// judgeResolvedTail judges tail, the words typed after the command path names
// as head (judgeTail). Its stages are nil when nothing was rewritten: no word
// after the command, or a command that declares nothing the judgment reads
// (tailJudgedFor).
func judgeResolvedTail(path string, head, tail []string) (tailJudgment, error) {
	if len(tail) == 0 {
		return tailJudgment{}, nil
	}
	if !tailJudgedFor(path, head) {
		return tailJudgment{}, nil
	}
	defs, err := tailArgDefs(path)
	if err != nil {
		return tailJudgment{}, err
	}
	groups, err := tailModifierClaims(path)
	if err != nil {
		return tailJudgment{}, err
	}
	return judgeTail(path, head, tail, defs, groups)
}

// tailJudgedFor reports whether path, typed as head, declares anything
// judgeTail reads: a pipe operation or a pipe alias reaching it, a default
// selector or retired spellings at it. A command that declares none of them
// keeps every word after it as its argument. The lookups read the words
// already scanned and the normalized path, so they build no string.
func tailJudgedFor(path string, head []string) bool {
	if _, found := lookupPipeFiltersWords(head); found {
		return true
	}
	if _, found := aliasRegistry.lookupWords(head); found {
		return true
	}
	if pathHeld(&defaultSelectorRegistry.commandRegistry, path) {
		return true
	}
	return pathHeld(&retiredSpellingRegistry.commandRegistry, path)
}

// pathHeld reports whether r holds a declaration at exactly path, which MUST
// already be normalized (lowercase words joined by one space), so no string
// is built. An empty declaration counts: the caller then judges it in full.
func pathHeld[T any](r *commandRegistry[T], path string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, held := r.byCommand[path]
	return held
}

// judgeDeclaredLimits judges the value of each `| limit <key> <value>` the
// command declares, as the partition handed them to it (line.part.declared),
// by its key's kind (JudgeKeyValue). A refused value answers the operator
// error, whose fix repeats the command and the operations typed before the
// refused one. An accepted value whose canonical spelling differs is replaced
// in the typed chain, and the line is answered rewritten (changed). An
// untyped or undeclared key keeps its value: the partition judged its form.
//
// A declared `| limit` is matched to the typed operation it came from by
// walking the chain in order. One a pipe alias expanded into has no typed
// operation: a value its kind refuses is still refused, and an accepted one
// stays as the alias spells it, because the line holds no word to rewrite.
//
// A `| limit <key> ""` the partition refused for its empty value alone
// (line.part.emptyValues) is judged too, in the order it was typed among the
// declared ones, so a typed key answers its kind's problem, why and fix rather
// than the partition's generic sentence (judgeEmptyLimitValue).
func judgeDeclaredLimits(path string, line *DispatchLine) (text string, changed bool, err error) {
	var chain [][]string
	cursor := 0
	empties := line.part.emptyValues
	for declaredAt, operation := range line.part.declared {
		for len(empties) > 0 && empties[0].declaredBefore == declaredAt {
			if refusal := judgeEmptyLimitValue(path, line.chain, empties[0].operation); refusal != nil {
				return "", false, refusal
			}
			empties = empties[1:]
		}
		if operation.Name != pipeNameLimit {
			continue
		}
		if len(operation.Args) != 2 {
			continue
		}
		key, value := operation.Args[0], operation.Args[1]
		typedAt := typedLimitAt(line.chain, cursor, key, value)
		before := cursor
		if typedAt >= 0 {
			before, cursor = typedAt, typedAt+1
		}
		var fixHead textbuf.Buffer
		fixHead.Str(path)
		for _, typed := range line.chain[:before] {
			writePipeStage(&fixHead, typed)
		}
		canonical, verdict, refusal := JudgeKeyValue(path, fixHead.String(), operation.Name, key, value)
		switch verdict {
		case KeyValueRefused:
			return "", false, refusal
		case KeyValueAccepted:
			if canonical == value {
				continue
			}
			if typedAt < 0 {
				continue
			}
			if chain == nil {
				chain = slices.Clone(line.chain)
			}
			chain[typedAt] = []string{line.chain[typedAt][0], line.chain[typedAt][1], canonical}
		case KeyValueUntyped, KeyValueUndeclared, KeyValueUnspecified:
			// Not judged by a kind: the partition judged the operation's form.
		}
	}
	for _, empty := range empties {
		if refusal := judgeEmptyLimitValue(path, line.chain, empty.operation); refusal != nil {
			return "", false, refusal
		}
	}
	if chain == nil {
		return line.text, false, nil
	}
	var tb textbuf.Buffer
	writeLineWords(&tb, line.words)
	for _, typed := range chain {
		writePipeStage(&tb, typed)
	}
	return tb.String(), true, nil
}

// judgeEmptyLimitValue judges the empty value of operation, a `| limit <key>
// ""` the partition refused, by the key's kind, and answers the kind's
// refusal, whose fix repeats path and the operations typed before it. It
// answers nil for a key that is untyped or undeclared, or whose kind accepts
// the empty value: the partition's refusal in the residual chain then stands,
// so the empty value is refused on every route either way.
func judgeEmptyLimitValue(path string, chain [][]string, operation PipeOperation) *opererr.Error {
	if operation.Name != pipeNameLimit {
		return nil
	}
	key := operation.Args[0]
	var fixHead textbuf.Buffer
	fixHead.Str(path)
	if typedAt := typedLimitAt(chain, 0, key, ""); typedAt >= 0 {
		for _, typed := range chain[:typedAt] {
			writePipeStage(&fixHead, typed)
		}
	}
	_, verdict, refusal := JudgeKeyValue(path, fixHead.String(), operation.Name, key, "")
	if verdict == KeyValueRefused {
		return refusal
	}
	return nil
}

// typedLimitAt answers the index of the first operation of chain, from from
// on, typed as `limit <key> <value>` with key (folded) and value (exact), or -1.
func typedLimitAt(chain [][]string, from int, key, value string) int {
	for i := from; i < len(chain); i++ {
		typed := chain[i]
		if len(typed) != 3 {
			continue
		}
		if !strings.EqualFold(typed[0], pipeNameLimit) {
			continue
		}
		if !strings.EqualFold(typed[1], key) {
			continue
		}
		if typed[2] == value {
			return i
		}
	}
	return -1
}

// writeLineWords writes words, each in the chain grammar, separated by one
// space from what the buffer already holds.
func writeLineWords(tb *textbuf.Buffer, words []string) {
	for _, word := range words {
		if tb.Len() > 0 {
			tb.Byte(' ')
		}
		WriteInvocationValue(tb, word)
	}
}

// writePipeStage writes one pipe stage, its operation name first.
func writePipeStage(tb *textbuf.Buffer, stage []string) {
	tb.Str(" |")
	for _, word := range stage {
		tb.Byte(' ')
		WriteInvocationValue(tb, word)
	}
}

// dispatchedCommand is the CommandResolver of a route that holds no command
// registry of its own (ReadDispatchLine, CanonicalLine). It answers the
// command a line names: the longest leading run of words, at most
// commandPathWordsMax, that is a command path the process recorded
// (RegisterCommandPath, a plugin's declared commands) or a local route
// registered, else one the model declares (DeclaredCommandSource). The
// recorded paths are read first because they are map lookups; the model is
// asked when none matched, as in a process with no dispatcher, and when a
// local route matched with words after it, because a local route registers
// no child the model declares under it. It knows only literal paths: a
// selector value typed inside a command ends the run.
//
// The candidates are prefixes of one key built on the stack (commandPathKey),
// so a line naming no recorded or local path costs no allocation until the
// model is asked; the path string is built only for the one that matched.
//
// It knows no other spelling of a command, so it never answers Respelled: a
// plugin's deprecated alias is held by the daemon dispatcher alone, whose
// resolver the daemon's routes read with (ReadDispatchLineWith,
// ReadStreamLineWith).
func dispatchedCommand(words []string) (CommandResolution, error) {
	var keyBytes [commandKeyBytesInline]byte
	var ends [commandPathWordsMax]int
	key, count := commandPathKey(keyBytes[:0], &ends, words)
	// refuse-by-default: guards judgeCommandTail -- a line whose first word no command path holds names no command, so the line is answered unchanged.
	if count == 0 {
		return CommandResolution{}, nil
	}
	recorded, routed := recordedPathWords(key, ends[:count]), localPathWords(key, ends[:count])
	n := max(recorded, routed)
	// A local route is no list of its children: `show interface` is a local
	// route while `show interface rate` is a command only the model declares.
	// So when a local route is the longest match and words follow it, the
	// model is asked about the longer candidates first, or the child's name
	// would be judged as a word of its parent (`rate` taken as an interface
	// name). A recorded path needs no such check: the dispatcher that records
	// paths records every command it runs, children included.
	modelChild := routed > recorded && count > n
	if n > 0 && !modelChild {
		return CommandResolution{Path: string(key[:ends[n-1]]), Consumed: n, Known: true}, nil
	}
	// refuse-by-default: guards CanonicalLine -- a process with no model source knows no other command, so the line is answered as the recorded or local match, or unchanged.
	if declaredCommandSource == nil {
		if n > 0 {
			return CommandResolution{Path: string(key[:ends[n-1]]), Consumed: n, Known: true}, nil
		}
		return CommandResolution{}, nil
	}
	joined := string(key[:ends[count-1]])
	for candidateWords := count; candidateWords > n; candidateWords-- {
		candidate := joined[:ends[candidateWords-1]]
		declared, sourceErr := declaredCommandSource(candidate)
		if sourceErr != nil {
			var tb textbuf.Buffer
			return CommandResolution{}, errors.New(tb.Str("command ").Quoted(candidate).Str(": ").Err(sourceErr).String())
		}
		if declared {
			return CommandResolution{Path: candidate, Consumed: candidateWords, Known: true}, nil
		}
	}
	if n > 0 {
		return CommandResolution{Path: joined[:ends[n-1]], Consumed: n, Known: true}, nil
	}
	return CommandResolution{}, nil
}

// commandPathKey appends to key the leading words of a line a command path can
// hold, at most commandPathWordsMax, ASCII-lowercased and joined by one space
// as normalizeCommand writes a path, and records in ends the byte end of each,
// so the candidate of n words is key[:ends[n-1]] and probing it builds no
// string. It answers the key and how many words it holds.
//
// The run ends at the first word no command path holds (commandPathWord): that
// word and every word after it are the command's tail.
func commandPathKey(key []byte, ends *[commandPathWordsMax]int, words []string) ([]byte, int) {
	count := 0
	for _, word := range words[:min(len(words), commandPathWordsMax)] {
		if !commandPathWord(word) {
			break
		}
		if count > 0 {
			key = append(key, ' ')
		}
		for i := range len(word) {
			c := word[i]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			key = append(key, c)
		}
		ends[count] = len(key)
		count++
	}
	return key, count
}

// commandPathWord reports whether word can be a word of a command path: not
// empty, and only printable ASCII with no space. A command path is YANG
// identifiers, so an empty quoted word, a quoted word holding a space and a
// word outside ASCII each end the command.
func commandPathWord(word string) bool {
	if word == "" {
		return false
	}
	for i := range len(word) {
		if word[i] <= ' ' {
			return false
		}
		if word[i] >= 0x7f {
			return false
		}
	}
	return true
}

// recordedPathWords answers how many words the longest candidate of key
// (ends, as commandPathKey wrote them) that is a recorded command path holds,
// or 0.
func recordedPathWords(key []byte, ends []int) int {
	commandPaths.mu.RLock()
	defer commandPaths.mu.RUnlock()
	for n := len(ends); n > 0; n-- {
		if _, held := commandPaths.byPath[string(key[:ends[n-1]])]; held {
			return n
		}
	}
	return 0
}

// localPathWords answers how many words the longest candidate of key (ends,
// as commandPathKey wrote them) with a local or local-data handler registered
// at exactly that path holds, or 0. Each registry is read under its own lock,
// never both at once.
func localPathWords(key []byte, ends []int) int {
	plain := 0
	local.RLock()
	for n := len(ends); n > 0; n-- {
		if _, held := local.handlers[string(key[:ends[n-1]])]; held {
			plain = n
			break
		}
	}
	local.RUnlock()
	localData.RLock()
	defer localData.RUnlock()
	for n := len(ends); n > plain; n-- {
		if _, held := localData.handlers[string(key[:ends[n-1]])]; held {
			return n
		}
	}
	return plain
}

// tailArgDefs answers the leaves the model declares for path.
func tailArgDefs(path string) ([]ArgDef, error) {
	// refuse-by-default: guards CanonicalLine -- a process with no model source declares no leaf, so no word is claimed by a keyword and the view and pipe-operation rules alone apply.
	if argDefSource == nil {
		return nil, nil
	}
	defs, err := argDefSource(modelPath(path))
	if err != nil {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("argument definitions of ").Quoted(path).Str(": ").Err(err).String())
	}
	return defs, nil
}

// tailModifierClaims answers what the modifier groups the model declares for
// path claim of the words typed after it (ModifierClaims). The source answers
// from claims it built when the model was loaded, so a line costs one lookup.
func tailModifierClaims(path string) (ModifierClaims, error) {
	// refuse-by-default: guards CanonicalLine -- a process with no model source declares no modifier group, so the command's own leaves alone claim words.
	if modifierClaimSource == nil {
		return ModifierClaims{}, nil
	}
	claims, err := modifierClaimSource(modelPath(path))
	if err != nil {
		var tb textbuf.Buffer
		return ModifierClaims{}, errors.New(tb.Str("modifier groups of ").Quoted(path).Str(": ").Err(err).String())
	}
	return claims, nil
}

// judgeTail judges tail, the words typed after path, in this order: a word a
// keyword of the model claims (a keyword-form leaf of the command and its
// value, or a word of one of its modifier groups: a group's keyword with its
// leaves' words, or a choice group's word);
// a lone word that is a view of path (one of its pipe operations or pipe
// aliases), which becomes that pipe stage; for a command that declares
// retired spellings, a retired spelling matching the whole leftover (the
// words no keyword claimed and no open positional leaf takes), most specific
// first, refused with its declared why and fix; a pipe operation typed inside
// a longer tail that no retired spelling matched, refused with the line in
// pipe form as its fix. A child command is judged before any of these by the
// line's CommandResolver, which takes the longest known path.
//
// A command that declares a default selector or retired spellings then has
// its leftover words judged: one word is the value of its default selector
// when the selector's kind accepts it, and any other leftover is refused. A
// command that declares neither keeps its words as arguments, judged by
// ValidateArgs and its handler as before, until every command declares its
// selector.
//
// The client's invocation flags typed in tail (tailArguments) are no words of
// the command's grammar: they are left out of the judgment and kept, each
// where it was typed among the words that stay arguments, so the daemon's
// flag refusal and a local route that reads a flag (`--path <store>`) still
// see them. Which flag takes the word after it is path's declaration
// (registry.RegisterCommandFlags); a flag the path does not declare is kept alone
// here, and the daemon refuses it by name with every other flag (flagRefusal).
//
// A line holding a flag the path does not declare is not refused here for
// its other words: nothing says whether that flag takes the word after it, so
// a refusal of the words around it would quote a line the operator never
// typed (`show route --limit 50` as "show route 50"). The line is kept as
// typed instead, and the undeclared flag is answered by name where it is
// read: the daemon's flag refusal, or the local handler that reads it.
func judgeTail(path string, head, tail []string, defs []ArgDef, groups ModifierClaims) (tailJudgment, error) {
	args, flag := tailArguments(path, tail)
	judged, err := judgeTailWords(path, head, args, defs, groups)
	if err != nil {
		if holdsUndeclaredFlag(path, tail) {
			if _, refused := errors.AsType[*opererr.Error](err); refused {
				return tailJudgment{kept: tail}, nil
			}
		}
		return tailJudgment{}, err
	}
	judged.kept = restoreFlags(tail, flag, judged.kept)
	return judged, nil
}

// tailArguments answers the words of tail the judgment reads, with the
// client's invocation flags left out, and which words of tail are those flags
// (nil, with tail itself, when it holds none, so a line with no flag costs no
// allocation). A flag is a flag-shaped word (FlagShaped). Only a flag path
// declares as taking a value (registry.FlagSpec.TakesValue), not written
// `--name=value`, takes the word after it (`--path <store>`), and only when
// that word is not flag-shaped too; any other flag stands alone, so a
// value-less or undeclared flag never swallows the word after it, which stays
// an argument the judgment reads.
func tailArguments(path string, tail []string) (args []string, flag []bool) {
	if !slices.ContainsFunc(tail, FlagShaped) {
		return tail, nil
	}
	flag = make([]bool, len(tail))
	args = make([]string, 0, len(tail))
	for i := 0; i < len(tail); i++ {
		if !FlagShaped(tail[i]) {
			args = append(args, tail[i])
			continue
		}
		flag[i] = true
		if strings.Contains(tail[i], "=") {
			continue
		}
		declared, found := declaredFlag(path, tail[i])
		if !found {
			continue
		}
		if !declared.TakesValue() {
			continue
		}
		if i+1 < len(tail) && !FlagShaped(tail[i+1]) {
			i++
			flag[i] = true
		}
	}
	return args, flag
}

// restoreFlags answers kept, the arguments the judgment kept from the words
// tailArguments left, with the flags of tail put back where they were typed.
// kept is in the order typed, so it is matched against tail in one walk.
func restoreFlags(tail []string, flag []bool, kept []string) []string {
	if flag == nil {
		return kept
	}
	restored := make([]string, 0, len(tail))
	next := 0
	for i, word := range tail {
		if flag[i] {
			restored = append(restored, word)
			continue
		}
		if next < len(kept) && kept[next] == word {
			restored = append(restored, word)
			next++
		}
	}
	return restored
}

// judgeTailWords is judgeTail over tail with no invocation flag in it.
func judgeTailWords(path string, head, tail []string, defs []ArgDef, groups ModifierClaims) (tailJudgment, error) {
	if len(tail) == 0 {
		return tailJudgment{kept: tail}, nil
	}
	claimed, typed := keywordClaims(tail, defs, groups)
	if len(tail) == 1 && !claimed[0] && isViewOf(path, head, tail[0]) {
		return tailJudgment{stages: [][]string{{strings.ToLower(tail[0])}}}, nil
	}
	// A declared retired spelling is its owner's own answer for the whole
	// leftover tail, so it is matched before the generic refusal of a pipe
	// operation typed inside the tail: `show bgp rib best status` holds the
	// view `best`, and its declared why and fix answer it.
	retired := hasRetiredSpellings(path)
	var kept, leftover []string
	var outcome RetiredOutcome
	if retired {
		kept, leftover = leftoverWords(tail, defs, claimed, typed)
		if len(leftover) > 0 {
			outcome = MatchRetiredSpelling(path, leftover)
		}
		if outcome.Matched {
			return tailJudgment{}, RetiredRefusal(path, leftover, outcome)
		}
	}
	if refusal := operationWordRefusal(path, head, tail, claimed); refusal != nil {
		return tailJudgment{}, refusal
	}
	selector, hasSelector := DefaultSelectorForCommand(path)
	if !hasSelector && !retired {
		return tailJudgment{kept: tail}, nil
	}
	if !retired {
		kept, leftover = leftoverWords(tail, defs, claimed, typed)
	}
	if len(leftover) == 0 {
		return tailJudgment{kept: tail}, nil
	}
	refusedKinds := outcome.RefusedKinds
	if hasSelector && len(leftover) == 1 {
		stage, refusedKind, accepted := selectorStage(path, selector, leftover[0])
		if accepted {
			return tailJudgment{kept: kept, stages: [][]string{stage}}, nil
		}
		if refusedKind != "" && !slices.Contains(refusedKinds, refusedKind) {
			refusedKinds = append(refusedKinds, refusedKind)
		}
	}
	return tailJudgment{}, leftoverRefusal(path, leftover, selector, hasSelector, refusedKinds)
}

// keywordClaims marks the words of tail a keyword of the model claims: the
// keyword of one of the command's own leaves and, unless the leaf is a flag,
// the value after it; every word after the keyword of a rest-of-line leaf; and
// the words of the command's modifier groups (ModifierClaims.claimAt), whose
// leaves the model declares on the group rather than on the command. A word
// naming one of the command's own leaves is that leaf's before it is a group's.
// typed names each of the command's own leaves whose keyword was typed; a
// group's leaf is never counted there, so it opens or closes no positional
// leaf of the command.
func keywordClaims(tail []string, defs []ArgDef, groups ModifierClaims) (claimed []bool, typed map[string]bool) {
	claimed = make([]bool, len(tail))
	if len(defs) == 0 && groups.IsEmpty() {
		return claimed, nil
	}
	if len(defs) > 0 {
		typed = make(map[string]bool, len(defs))
	}
	for i := 0; i < len(tail); i++ {
		def := argDefNamed(defs, tail[i])
		if def == nil {
			if last, matched := groups.claimAt(tail, i, claimed); matched {
				i = last
			}
			continue
		}
		claimed[i] = true
		typed[def.name] = true
		if def.rest {
			for j := i + 1; j < len(tail); j++ {
				claimed[j] = true
			}
			return claimed, typed
		}
		if def.kind == ArgFlag {
			continue
		}
		if i+1 < len(tail) {
			i++
			claimed[i] = true
		}
	}
	return claimed, typed
}

// argDefNamed answers the definition whose keyword is word, without regard to
// case (keywordOf), as ValidateArgs reads a keyword, or nil.
func argDefNamed(defs []ArgDef, word string) *ArgDef {
	keyword := keywordOf(word)
	for i := range defs {
		if defs[i].name == keyword {
			return &defs[i]
		}
	}
	return nil
}

// isViewOf reports whether word names a view of path: one of the pipe
// operations it runs where the typed head resolves them, or one of its own
// pipe aliases. A global alias belongs to no command, so it is no view.
func isViewOf(path string, head []string, word string) bool {
	if declared, found := lookupPipeFilters(path); found && len(declared.filters) > 0 {
		if _, operation := pipeOperationWordAt(declared, head, []string{word}, 0); operation {
			return true
		}
	}
	set, held := aliasRegistry.lookupWords(head)
	if !held {
		return false
	}
	_, alias := set.byName[strings.ToLower(word)]
	return alias
}

// operationWordRefusal refuses a tail of two or more words that holds one of
// the pipe operations path declares, typed where it is an operation, and gives
// the same line in the pipe form as its fix: the words before the first
// operation stay arguments, each operation starts a pipe stage, and the words
// after it until the next one are its argument words. A word a keyword claims
// is the keyword's value, never an operation. judgeTailWords asks it only
// after no declared retired spelling matched the leftover, so a declared
// spelling that holds a view word answers with its own why and fix.
func operationWordRefusal(path string, head, tail []string, claimed []bool) *opererr.Error {
	if len(tail) < 2 {
		return nil
	}
	declared, found := lookupPipeFilters(path)
	// refuse-by-default: guards judgeTail -- a command that declares no pipe operation has none an operator could type as an argument.
	if !found {
		return nil
	}
	if len(declared.filters) == 0 {
		return nil
	}
	for i := range tail {
		if claimed[i] {
			continue
		}
		if set, operation := pipeOperationWordAt(declared, head, tail, i); operation {
			return pipeOperationRefusal(path, head, tail, i, set)
		}
	}
	return nil
}

// pipeOperationRefusal words the refusal of tail[first], an operation of path
// typed as an argument. The fix starts with the command as typed (head), so a
// selector value inside the path stays where the operator put it.
func pipeOperationRefusal(path string, head, tail []string, first int, set pipeFilterSet) *opererr.Error {
	var fix textbuf.Buffer
	writeLineWords(&fix, head)
	for i, word := range tail {
		if i >= first {
			if _, operation := set.byName[strings.ToLower(word)]; operation {
				fix.Str(" |")
			}
		}
		fix.Byte(' ')
		WriteInvocationValue(&fix, word)
	}
	var problem, why textbuf.Buffer
	problem.Str(echoValue(tail[first])).Str(" is a pipe operation of ").Str(path).Str(", not an argument")
	why.Str(path).Str(" runs its own pipe operations, which are typed after a pipe; one word alone runs as its view")
	// The fix repeats the operator's arguments, so a secret among them is
	// masked as every echo of a line is (redact.Command).
	return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
}

// pipeOperationWordAt reports whether args[at] is typed where it is a pipe
// operation, and answers the operations it belongs to. declared is what the
// dispatched path declares; only a word it holds is a candidate.
//
// The words before the candidate (head, then args before it) resolve its
// operations as the pipe partition resolves the command part of a line
// (partitionPipeChainWords), so the fix pipes the word exactly where the
// partition would take it. Past a child boundary those words name another
// subject, which declares nothing of the parent's: `show bgp peer history`
// names the retired `show bgp peer` (`peer` sits below the boundary of
// `show bgp`), and the fix `show bgp peer | history` would name an operation
// nobody runs.
//
// An operation that takes no argument and is followed by a word that is not
// an operation is the command's own retired keyword with its value (`show bgp
// summary ipv4`), not an operation typed as an argument.
func pipeOperationWordAt(declared pipeFilterSet, head, args []string, at int) (pipeFilterSet, bool) {
	name := strings.ToLower(args[at])
	if _, candidate := declared.byName[name]; !candidate {
		return pipeFilterSet{}, false
	}
	typed := make([]string, 0, len(head)+at)
	typed = append(typed, head...)
	typed = append(typed, args[:at]...)
	scoped, found := lookupPipeFiltersWords(typed)
	if !found {
		return pipeFilterSet{}, false
	}
	op, operation := scoped.byName[name]
	if !operation {
		return pipeFilterSet{}, false
	}
	if op.Argument == ArgNone {
		if at+1 < len(args) {
			if _, nextIsOp := scoped.byName[strings.ToLower(args[at+1])]; !nextIsOp {
				return pipeFilterSet{}, false
			}
		}
	}
	return scoped, true
}

// hasRetiredSpellings reports whether path declares at least one retired
// spelling.
func hasRetiredSpellings(path string) bool {
	set, found := retiredSpellingRegistry.get(path)
	if !found {
		return false
	}
	return len(set.entries) > 0
}

// leftoverWords splits tail into the words the command's grammar takes (kept,
// in the order typed) and the words left over: the words no keyword claimed,
// after each open positional leaf took one. A rest-of-line leaf takes every
// word, so nothing is left over. A leaf is open only when ValidateArgs would
// offer it a spare word (awaitsPositional): a flag never takes one, and a
// keyword-only leaf (ze:keyword-only) takes its value after its keyword alone,
// so a bare word is never its value (`show l2tp session 7` leaves `7` to the
// default selector, not to the `tunnel-id` qualifier).
func leftoverWords(tail []string, defs []ArgDef, claimed []bool, typed map[string]bool) (kept, leftover []string) {
	open := 0
	for i := range defs {
		if defs[i].rest {
			return tail, nil
		}
		if !awaitsPositional(&defs[i]) {
			continue
		}
		if typed[defs[i].name] {
			continue
		}
		open++
	}
	kept = make([]string, 0, len(tail))
	for i, word := range tail {
		if claimed[i] {
			kept = append(kept, word)
			continue
		}
		if open > 0 {
			open--
			kept = append(kept, word)
			continue
		}
		leftover = append(leftover, word)
	}
	return kept, leftover
}

// selectorStage judges word as the value of path's default selector and
// answers the pipe stage it becomes. refusedKind names the value kind that
// refused it, for the refusal's why; it is empty when no kind judged it.
func selectorStage(path string, selector DefaultSelector, word string) (stage []string, refusedKind string, accepted bool) {
	if selector.IsFirst() {
		count, err := strconv.Atoi(word)
		if err != nil {
			return nil, "", false
		}
		if count <= 0 {
			return nil, "", false
		}
		return []string{pipeNameFirst, strconv.Itoa(count)}, "", true
	}
	key, keyed := selector.Key()
	if !keyed {
		return nil, "", false
	}
	canonical, verdict, _ := JudgeKeyValue(path, path, pipeNameLimit, key, word)
	switch verdict {
	case KeyValueAccepted:
		return []string{pipeNameLimit, key, canonical}, "", true
	case KeyValueUntyped:
		// An untyped key takes the word as typed, as `| limit` does, until
		// the registry walk test refuses every untyped key.
		return []string{pipeNameLimit, key, word}, "", true
	case KeyValueRefused:
		return nil, limitKeyKinds(path)[key], false
	case KeyValueUndeclared, KeyValueUnspecified:
		// The selector names a key the command's `| limit` does not declare
		// (the registry walk test refuses that declaration), so no word is
		// its value.
		return nil, "", false
	}
	return nil, "", false
}

// leftoverRefusal refuses the words left over after path's grammar. The why
// says what each value kind that refused a word expected; the fix is the
// command in pipe form with usage text, never a refused word.
func leftoverRefusal(path string, leftover []string, selector DefaultSelector, hasSelector bool, refusedKinds []string) *opererr.Error {
	var typed textbuf.Buffer
	typed.Str(path)
	for _, word := range leftover {
		typed.Byte(' ').Str(echoValue(word))
	}
	var problem textbuf.Buffer
	problem.Quoted(redact.Command(typed.String())).Str(" holds words ").Str(path).Str(" does not take")

	var why textbuf.Buffer
	why.Str(path).Str(" declares no argument, view or retired spelling that takes them")
	if hasSelector && len(leftover) > 1 {
		why.Str("; one word after it is the value of its default selector, never two or more")
	}
	for _, name := range refusedKinds {
		if kind, registered := LookupValueKind(name); registered {
			why.Str("; ").Str(KindWhy(kind))
		}
	}

	var fix textbuf.Buffer
	fix.Str(path)
	switch key, keyed := selector.Key(); {
	case hasSelector && selector.IsFirst():
		fix.Str(" | ").Str(pipeNameFirst).Str(" <n>")
	case hasSelector && keyed:
		writeLimitUsage(&fix, path, key)
	default:
		if keys := limitKeys(path); len(keys) > 0 {
			writeLimitUsage(&fix, path, keys[0])
		}
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

// LimitFix answers `<path> | limit <key> <value>`, the pipe form a refusal
// names as its fix, written as the dispatcher's own leftover refusal writes
// it (writeLimitUsage): the value is the example of the kind path declares
// for key, so the fix runs when pasted. Ask it when the refusal is written,
// after init() registered path's pipe filters and the kinds. Safe for
// concurrent use.
func LimitFix(path, key string) string {
	var fix textbuf.Buffer
	fix.Str(path)
	writeLimitUsage(&fix, path, key)
	return fix.String()
}

// writeLimitUsage writes ` | limit <key> <value>` for the leftover refusal's
// fix: the value is the example of the kind key declares (KindExample), so the
// fix runs when pasted, and `<key>` as usage text for a key that names no kind
// this build registers. The value is never a word the operator typed.
func writeLimitUsage(fix *textbuf.Buffer, path, key string) {
	fix.Str(" | ").Str(pipeNameLimit).Byte(' ').Str(key).Byte(' ')
	if kind, registered := LookupValueKind(limitKeyKinds(path)[key]); registered {
		WriteInvocationValue(fix, KindExample(kind))
		return
	}
	fix.Byte('<').Str(key).Byte('>')
}

// limitKeys answers the keys of path's `| limit` operation, or nil.
func limitKeys(path string) []string {
	set, found := lookupPipeFilters(path)
	// refuse-by-default: guards leftoverRefusal -- a command with no pipe filters has no `| limit` key, so the fix names the command alone.
	if !found {
		return nil
	}
	return set.byName[pipeNameLimit].Keys
}
