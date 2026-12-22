// Design: docs/architecture/api/commands.md — the dispatcher judges the words after a command
// Related: dispatch_line.go — ReadDispatchLine, which reads the line this file rewrites
// Related: render_counted_document.go — the surface formatter, which reads the same line
// Related: command_scope.go — the default selector judged here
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
// names (known is false when it names none, and path is then empty), and, when
// a word that names the command was respelled or a word after it became a pipe
// stage (rewritten), the line as read (text).
type tailVerdict struct {
	path      string
	known     bool
	rewritten bool
	text      string
}

// CanonicalLine answers input as every consumer reads it: the words that name
// the command written as Ze spells them (spellCommandWords), the words typed
// after it judged in the order of docs/architecture/api/commands.md,
// "The dispatcher takes the line with its pipe chain", a view word or a
// default-selector value rewritten into the pipe form, and the value of each
// `| limit <key> <value>` the command declares replaced by the canonical
// value its key's kind answers. On a command its owner opened to protocol
// providers, a `| limit protocol <p>` stage typed after other `| limit` stages
// is moved first among the stages (protocolFirstLine): `show rib | limit
// family ipv4/unicast | limit protocol bgp` answers `show rib | limit protocol
// bgp | limit family ipv4/unicast`. A line nothing rewrote or moved is
// answered unchanged, byte for byte. A refused word or value answers the
// operator error and no line.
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
	return canonicalLineWith(input, dispatchedCommand)
}

// canonicalLineWith is CanonicalLine with the command resolved by resolve: a
// formatter inside the daemon passes its dispatcher's resolver
// (Dispatcher.LineResolver, through RenderOptions.Resolve), so it judges the
// line under the command the dispatcher runs, a selector typed inside a
// builtin included. Safe for concurrent use when resolve is.
func canonicalLineWith(input string, resolve CommandResolver) (string, error) {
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
// the line as read: the command as Ze spells it (spellCommandWords), the words
// that stay arguments, the stages the rest became, then the chain typed after
// pipeAt (-1 when none), byte for byte.
//
// A line naming no known command is answered unrewritten, and one with no word
// after its command before any model lookup. Every other line has its tail
// judged, whatever its command declares: a word no declaration takes is
// refused (leftoverRefusal), never passed to the handler. A refusal quotes the
// command as typed.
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
	judged, err := judgeResolvedTail(&resolved, head, tail)
	if err != nil {
		return tailVerdict{}, err
	}
	spelled, respelled := spellCommandWords(resolved.Path, head)
	kept := judged.kept
	if judged.stages == nil {
		// refuse-by-default: guards readDispatchLine -- nothing was rewritten, so the line typed is the line read, and verdict already names its command.
		if !respelled {
			return verdict, nil
		}
		kept = tail
	}
	var tb textbuf.Buffer
	writeLineWords(&tb, spelled)
	writeLineWords(&tb, kept)
	for _, stage := range judged.stages {
		writePipeStage(&tb, stage)
	}
	if pipeAt >= 0 {
		tb.Byte(' ').Str(strings.TrimSpace(input[pipeAt:]))
	}
	verdict.rewritten, verdict.text = true, tb.String()
	return verdict, nil
}

// spellCommandWords answers head, the words of a line that name the command at
// path, with each word of the path written as path writes it and each value
// typed between two of them (`request peer Edge1 pause`) as typed. respelled is
// false, and the answer is head itself, when every word is already so.
//
// The resolver matches a command without regard to case, and authorization
// reads the line it resolved. A TACACS+ server may compare letters exactly, so
// with the letters as typed a rule on `request peer` would not see `REQUEST
// peer`.
//
// head holds as many values as it has words more than path. The matcher never
// takes a word equal to the next path word as a value (MatchInvocationPath), so
// the first such word is that path word. A head with fewer words than path does
// not name it word by word, so it is answered as typed: written over it, the path
// would lose its last words, and the line would name another command.
func spellCommandWords(path string, head []string) (words []string, respelled bool) {
	words = head
	values := len(head) - (strings.Count(path, " ") + 1)
	if values < 0 {
		return head, false
	}
	rest := path
	for i, word := range head {
		name, after, _ := strings.Cut(rest, " ")
		if values > 0 {
			if !strings.EqualFold(word, name) {
				values--
				continue
			}
		}
		rest = after
		if word == name {
			continue
		}
		if !respelled {
			words, respelled = slices.Clone(head), true
		}
		words[i] = name
	}
	return words, respelled
}

// judgeResolvedTail judges tail, the words typed after the command path names
// as head (judgeTail). Its stages are nil when nothing was rewritten: no word
// after the command, or a tail the command's declared leaves and groups take
// whole. The leaves are the ones the resolver answered when it holds them
// (CommandResolution.HoldsArgDefs), so the daemon judges a builtin's words
// against the leaves its ValidateArgs reads; else the model's (tailArgDefs).
func judgeResolvedTail(resolved *CommandResolution, head, tail []string) (tailJudgment, error) {
	if len(tail) == 0 {
		return tailJudgment{}, nil
	}
	path := resolved.Path
	defs := resolved.ArgDefs
	if !resolved.HoldsArgDefs {
		modelDefs, err := tailArgDefs(path)
		if err != nil {
			return tailJudgment{}, err
		}
		defs = modelDefs
	}
	groups, err := tailModifierClaims(path)
	if err != nil {
		return tailJudgment{}, err
	}
	return judgeTail(path, head, tail, defs, groups, tailLeaves{bound: resolved.HeadBound, guarded: resolved.GuardedLeaf})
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
// A `| limit <key>` typed with no value, and a `| limit <key> ""`, that the
// partition refused for the value alone (line.part.valueless) are judged too,
// in the order they were typed among the declared ones, so the key answers
// its kind's problem, why and fix rather than the partition's generic
// sentence (judgeValuelessLimit).
func judgeDeclaredLimits(path string, line *DispatchLine) (text string, changed bool, err error) {
	var chain [][]string
	cursor := 0
	valueless := line.part.valueless
	// A line the partition handed no operation and no valueless key holds no
	// `| limit` value to judge: answered before any registry is read, so an
	// unpiped line pays no lookup here.
	if len(line.part.declared) == 0 {
		if len(valueless) == 0 {
			return line.text, false, nil
		}
	}
	// The set the line reads, its selected provider's keys and families
	// included, judges every `| limit` value (operationsForProtocol).
	operations := operationsForProtocol(path, line.part.protocol)
	for declaredAt, operation := range line.part.declared {
		for len(valueless) > 0 && valueless[0].declaredBefore == declaredAt {
			if refusal := judgeValuelessLimit(&operations, path, line.chain, valueless[0].operation); refusal != nil {
				return "", false, refusal
			}
			valueless = valueless[1:]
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
		canonical, verdict, refusal := judgeKeyValue(&operations, path, fixHead.String(), operation.Name, key, value)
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
	for _, lacking := range valueless {
		if refusal := judgeValuelessLimit(&operations, path, line.chain, lacking.operation); refusal != nil {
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

// judgeValuelessLimit judges operation, a `| limit <key>` the partition
// refused for the value it lacks, by the key's kind on line, the operation set
// the line reads, and answers the refusal, whose fix repeats path and the
// operations typed before it. A key typed with no value is refused by
// judgeMissingKeyValue, so the fix types the key with its kind's example. An
// empty value is judged by the kind's check (judgeKeyValue); it answers nil
// for a key that is untyped or undeclared, or whose kind accepts the empty
// value: the partition's refusal in the residual chain then stands, so the
// empty value is refused on every route either way.
func judgeValuelessLimit(line *lineOperations, path string, chain [][]string, operation PipeOperation) *opererr.Error {
	if operation.Name != pipeNameLimit {
		return nil
	}
	key := operation.Args[0]
	var fixHead textbuf.Buffer
	fixHead.Str(path)
	if typedAt := valuelessLimitAt(chain, operation); typedAt >= 0 {
		for _, typed := range chain[:typedAt] {
			writePipeStage(&fixHead, typed)
		}
	}
	if len(operation.Args) == 1 {
		return judgeMissingKeyValue(line, path, fixHead.String(), operation.Name, key)
	}
	_, verdict, refusal := judgeKeyValue(line, path, fixHead.String(), operation.Name, key, "")
	if verdict == KeyValueRefused {
		return refusal
	}
	return nil
}

// valuelessLimitAt answers the index of the first operation of chain typed as
// operation, a `limit <key>` with no value (Args the key alone) or with an
// empty one (Args the key and ""), the key folded, or -1.
func valuelessLimitAt(chain [][]string, operation PipeOperation) int {
	key := operation.Args[0]
	if len(operation.Args) == 2 {
		return typedLimitAt(chain, 0, key, "")
	}
	for i, typed := range chain {
		if len(typed) != 2 {
			continue
		}
		if !strings.EqualFold(typed[0], pipeNameLimit) {
			continue
		}
		if strings.EqualFold(typed[1], key) {
			return i
		}
	}
	return -1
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
	longer, err := longestDeclared(key, ends[:count], n)
	if err != nil {
		return CommandResolution{}, err
	}
	if longer.Known {
		return longer, nil
	}
	if n > 0 {
		return CommandResolution{Path: string(key[:ends[n-1]]), Consumed: n, Known: true}, nil
	}
	return CommandResolution{}, nil
}

// LongestDeclaredCommand answers the longest leading run of words, longer than
// floor words and at most commandPathWordsMax, that is a command node the model
// declares (DeclaredCommandSource): its path and how many words name it, Known
// true. Known is false when no such run is declared, or when the process holds
// no model source. A route that matched a command a registry records at floor
// words asks it for a deeper `ze:command` node the model declares below that
// one (`show acme-monitor target` below a plugin's `show acme-monitor`), so the
// words naming that node are judged as the command they name, never as its
// parent's arguments. err is the model's failure to answer.
func LongestDeclaredCommand(words []string, floor int) (CommandResolution, error) {
	var keyBytes [commandKeyBytesInline]byte
	var ends [commandPathWordsMax]int
	key, count := commandPathKey(keyBytes[:0], &ends, words)
	return longestDeclared(key, ends[:count], floor)
}

// longestDeclared is LongestDeclaredCommand over a key commandPathKey wrote.
func longestDeclared(key []byte, ends []int, floor int) (CommandResolution, error) {
	// refuse-by-default: guards LongestDeclaredCommand -- a process with no model source declares no command node, so no deeper command is named.
	if declaredCommandSource == nil {
		return CommandResolution{}, nil
	}
	if len(ends) <= floor {
		return CommandResolution{}, nil
	}
	joined := string(key[:ends[len(ends)-1]])
	for candidateWords := len(ends); candidateWords > floor; candidateWords-- {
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
	// refuse-by-default: guards CanonicalLine -- a process with no model source declares no leaf, so no word is claimed by a keyword: a word no view or default selector takes is refused.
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
// aliases), which becomes that pipe stage; a pipe operation typed inside a
// longer tail, refused with the line in pipe form as its fix. A child command
// is judged before any of these by the
// line's CommandResolver, which takes the longest known path.
//
// The leftover words of every command are then judged. A leftover beside a
// bare word the route's own guard answers for (leaves.guarded, guardAnswers)
// keeps the line as typed for that guard, which refuses it without taking any
// word as that leaf's value. Else one word is the value of its default
// selector when it declares one and the selector's kind accepts it, and any
// other leftover is refused (leftoverRefusal), whatever the command declares.
// Only the words its leaves and modifier groups take reach ValidateArgs and
// its handler.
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
//
// leaves carries what the route knows of the command's leaves before its tail
// is read (tailLeaves).
func judgeTail(path string, head, tail []string, defs []ArgDef, groups ModifierClaims, leaves tailLeaves) (tailJudgment, error) {
	args, flag := tailArguments(path, tail)
	judged, err := judgeTailWords(path, head, args, defs, groups, leaves)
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

// tailLeaves is what the route that runs a command knows of its leaves before
// the words after it are judged (CommandResolution): bound names the leaves a
// value typed in the command's head already fills (HeadBound), which take no
// word of the tail, and guarded the leaf the route's own guard answers for
// when no bare word is that leaf's alone (GuardedLeaf, guardAnswers), "" when
// the route has no such guard.
type tailLeaves struct {
	bound   []string
	guarded string
}

// judgeTailWords is judgeTail over tail with no invocation flag in it.
func judgeTailWords(path string, head, tail []string, defs []ArgDef, groups ModifierClaims, leaves tailLeaves) (tailJudgment, error) {
	if len(tail) == 0 {
		return tailJudgment{kept: tail}, nil
	}
	claimed, typed := keywordClaims(path, tail, defs, groups)
	if len(tail) == 1 && !claimed[0] && isViewOf(path, head, tail[0]) {
		return tailJudgment{stages: [][]string{{strings.ToLower(tail[0])}}}, nil
	}
	kept, leftover, leftoverAt := leftoverWords(tail, defs, claimed, typed, leaves.bound)
	if refusal := operationWordRefusal(path, head, tail, claimed); refusal != nil {
		return tailJudgment{}, refusal
	}
	selector, hasSelector := DefaultSelectorForCommand(path)
	if len(leftover) == 0 {
		return tailJudgment{kept: tail}, nil
	}
	line := leftoverLine{
		head: head, tail: tail, kept: kept, leftover: leftover, leftoverAt: leftoverAt,
		defs: defs, typed: typed, claimed: claimed, bound: leaves.bound,
		guarded: openGuardedLeaf(defs, typed, leaves),
	}
	// No refusal here may guess which bare word is the guarded leaf's value:
	// its fix would run the command on a word the operator did not give it
	// (`announce unicast` for `announce unicast 10.0.0.0/24`). The line is
	// kept as typed, and the route's guard refuses it.
	if guardAnswers(line, hasSelector) {
		return tailJudgment{kept: tail}, nil
	}
	// A word typed after `<command> <p>` on a command open to providers is a
	// second word after the command: never run, refused with the fix of the
	// leftover-word redirect read on the line of <p>.
	if protocol, selected := providerLeftover(path, line); selected {
		return tailJudgment{}, providerWordRefusal(path, line, selector, protocol)
	}
	var refused []KindRefusal
	if hasSelector && len(leftover) == 1 {
		stage, refusedBySelector, accepted := selectorStage(path, selector, leftover[0])
		if accepted {
			return tailJudgment{kept: kept, stages: [][]string{stage}}, nil
		}
		for _, refusal := range refusedBySelector {
			if refusal.Kind != "" && !slices.Contains(refused, refusal) {
				refused = append(refused, refusal)
			}
		}
	}
	return tailJudgment{}, leftoverRefusal(path, line, selector, hasSelector, refused)
}

// leftoverLine is the line a leftover refusal answers: the command as typed
// (head), every word typed after it (tail), and how the judgment split those
// words into the ones the command's grammar took (kept) and the ones left over
// (leftover, and leftoverAt the index in tail of each, so the refusal names
// each word as redact.Command masks it in the line). defs are the command's
// own leaves and typed names each one whose keyword the line holds (keywordClaims), so the refusal can name the keyword a leftover
// value was typed without (loneKeywordValue). claimed marks the words of tail
// a keyword claimed, bound the leaves a value typed in the head fills
// (tailLeaves.bound), and guarded is the leaf the route's own guard answers
// for while a bare word is offered to it (openGuardedLeaf), nil otherwise.
type leftoverLine struct {
	head, tail     []string
	kept, leftover []string
	leftoverAt     []int
	defs           []ArgDef
	typed          map[string]bool
	claimed        []bool
	bound          []string
	guarded        *ArgDef
}

// guardAnswers reports whether line's words are left for the route's own
// guard (line.guarded, CommandResolution.GuardedLeaf) rather than refused
// here: words are left over, so the line holds more bare words than the
// command's open leaves take, and the guarded leaf is one of those open
// leaves. It takes no bare word by position, so nothing says which word is
// its value.
//
// The one exception is a line whose words have one reading in which a bare
// word is the value of a keyword-only leaf typed without its keyword, on a
// command with no default selector (loneKeywordValue): every bare word then
// has one place, and the leftover refusal names that reading (`clear bgp rib
// out * ipv4/unicast` and `clear bgp rib out ipv4/unicast *` both get `clear
// bgp rib out * family ipv4/unicast`). Words with two readings (`clear bgp rib
// out ipv4/unicast ipv6/unicast`, either of which may be the selector) or
// none stay the guard's.
func guardAnswers(line leftoverLine, hasSelector bool) bool {
	if line.guarded == nil {
		return false
	}
	if len(line.leftover) == 0 {
		return false
	}
	if hasSelector {
		return true
	}
	_, oneReading := loneKeywordValue(line)
	return !oneReading
}

// openGuardedLeaf answers the leaf the route's own guard answers for
// (leaves.guarded) while it is open to a bare word (openToBareWord): no
// keyword and no value typed in the head filled it, and a value given out of
// band leaves the route no guard, so leaves.guarded is then empty. It answers
// nil when the route has no such guard or the leaf is filled.
func openGuardedLeaf(defs []ArgDef, typed map[string]bool, leaves tailLeaves) *ArgDef {
	if leaves.guarded == "" {
		return nil
	}
	def := argDefNamed(defs, leaves.guarded)
	// refuse-by-default: guards judgeTailWords -- a command that declares no guarded leaf has no bare word the route's guard answers for, so its leftover is refused here.
	if def == nil {
		return nil
	}
	if !openToBareWord(def, typed, leaves.bound) {
		return nil
	}
	return def
}

// openToBareWord reports whether def is a leaf a bare word of the tail may
// fill: one a spare word may have been typed for (awaitsPositional), whose
// keyword the line does not hold (typed) and which no value typed in the
// command's head fills (bound).
func openToBareWord(def *ArgDef, typed map[string]bool, bound []string) bool {
	if !awaitsPositional(def) {
		return false
	}
	if typed[def.name] {
		return false
	}
	return !slices.Contains(bound, def.name)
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
//
// A word spelled like a leaf's keyword is claimed as that keyword unless it is
// typed where it is a value (keywordIsValueAt), as ValidateArgs binds it, so
// the judgment and the binder agree on which word is which leaf's value.
func keywordClaims(path string, tail []string, defs []ArgDef, groups ModifierClaims) (claimed []bool, typed map[string]bool) {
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
		if keywordIsValueAt(path, tail, i, def, defs, typed) {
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
// is the keyword's value, never an operation.
func operationWordRefusal(path string, head, tail []string, claimed []bool) *opererr.Error {
	if len(tail) < 2 {
		return nil
	}
	if refusal, selected := providerOperationWordRefusal(path, head, tail, claimed); selected {
		return refusal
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

// providerOperationWordRefusal is operationWordRefusal on a line whose first
// word after path selects a protocol provider and that holds two or more
// words after it (`show rib bgp best status`): a word is an operation typed as
// an argument when it is one of the line's merged set (operationsForProtocol),
// the command's own operations and the provider's views, because the
// protocol word names no command, so no lookup by the typed words finds the
// provider's views. One word after the protocol is the leftover-word
// redirect's to judge (providerLeftover), and selected is false on every
// other line, which operationWordRefusal judges by the command's own set.
func providerOperationWordRefusal(path string, head, tail []string, claimed []bool) (refusal *opererr.Error, selected bool) {
	if len(tail) < 3 {
		return nil, false
	}
	if claimed[0] {
		return nil, false
	}
	// refuse-by-default: guards operationWordRefusal -- on a command no owner opened to providers no word selects a protocol, and the command's own set judges the line.
	if !isProviderPath(path) {
		return nil, false
	}
	protocol, typed := typedProtocol(path, tail[0])
	if !typed {
		return nil, false
	}
	operations := operationsForProtocol(path, protocol)
	if !operations.selected {
		return nil, false
	}
	for i := 1; i < len(tail); i++ {
		if claimed[i] {
			continue
		}
		if operationTypedAt(operations.set, tail, i) {
			return providerOperationRefusal(path, protocol, head, tail, i, operations.set), true
		}
	}
	return nil, true
}

// pipeOperationRefusal words the refusal of tail[first], an operation of path
// typed as an argument, on a line that selects no protocol provider: one word
// alone after path runs as its view (isViewOf), so the why says so.
func pipeOperationRefusal(path string, head, tail []string, first int, set pipeFilterSet) *opererr.Error {
	var why textbuf.Buffer
	why.Str(path).Str(" runs its own pipe operations, which are typed after a pipe; one word alone runs as its view")
	return operationArgumentRefusal(path, why.String(), head, tail, first, set)
}

// providerOperationRefusal words the refusal of tail[first], an operation of
// the line that selects protocol on path, typed as an argument. The operation
// belongs to that line's merged set, so the refusal names the provider's line
// (providerLine, `show rib bgp`) as its owner, never path, whose own set may
// not hold it. Its why names no view run by one word: one word after
// `<command> <p>` is the second word after the command, which is never run
// (providerWordRefusal).
func providerOperationRefusal(path, protocol string, head, tail []string, first int, set pipeFilterSet) *opererr.Error {
	subject := providerLine(path, protocol)
	var why textbuf.Buffer
	why.Str(subject).Str(" runs its own pipe operations, which are typed after a pipe")
	return operationArgumentRefusal(subject, why.String(), head, tail, first, set)
}

// operationArgumentRefusal words the refusal of tail[first], an operation of
// subject typed as an argument, with why as its reason. The fix starts with
// the command as typed (head), so a selector value inside the path stays where
// the operator put it.
func operationArgumentRefusal(subject, why string, head, tail []string, first int, set pipeFilterSet) *opererr.Error {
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
	var problem textbuf.Buffer
	problem.Str(echoValue(tail[first])).Str(" is a pipe operation of ").Str(subject).Str(", not an argument")
	// The fix repeats the operator's arguments, so a secret among them is
	// masked as every echo of a line is (redact.Command).
	return opererr.New(problem.String(), why, redact.Command(fix.String()))
}

// pipeOperationWordAt reports whether args[at] is typed where it is a pipe
// operation, and answers the operations it belongs to. declared is what the
// dispatched path declares; only a word it holds is a candidate.
//
// The words before the candidate (head, then args before it) resolve its
// operations as the pipe partition resolves the command part of a line
// (partitionPipeChainWords), so the fix pipes the word exactly where the
// partition would take it. Past a child boundary those words name another
// subject, which declares nothing of the parent's: in `show bgp peer history`
// the word `peer` sits below the boundary of `show bgp`, and the fix
// `show bgp peer | history` would name an operation nobody runs. The word is
// then judged against those operations (operationTypedAt).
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
	if !operationTypedAt(scoped, args, at) {
		return pipeFilterSet{}, false
	}
	return scoped, true
}

// operationTypedAt reports whether args[at] is typed where it is one of the
// operations of set. An operation that takes no argument and is followed by a
// word that is not an operation is not an operation typed as an argument: its
// pipe form would hand that word to an operation that takes none, so the
// leftover-word refusal answers the line.
func operationTypedAt(set pipeFilterSet, args []string, at int) bool {
	op, operation := set.byName[strings.ToLower(args[at])]
	if !operation {
		return false
	}
	if op.Argument == ArgNone {
		if at+1 < len(args) {
			if _, nextIsOp := set.byName[strings.ToLower(args[at+1])]; !nextIsOp {
				return false
			}
		}
	}
	if len(op.Keys) > 0 {
		// A keyed operation takes `<key> <value>`. Without a key it declares
		// and a value after it, its pipe form would itself be refused by the
		// partition (validateKeyedDeclaredArgument), so the words are no
		// operation typed as an argument and the leftover-word refusal, whose
		// fix the command does run, answers the line.
		if at+2 >= len(args) {
			return false
		}
		if !slices.Contains(op.Keys, strings.ToLower(args[at+1])) {
			return false
		}
	}
	return true
}

// leftoverWords splits tail into the words the command's grammar takes (kept,
// in the order typed) and the words left over: the words no keyword claimed,
// after each open positional leaf took one. A rest-of-line leaf takes every
// word, so nothing is left over, unless it is keyword-only too. A leaf is open only when ValidateArgs would
// offer it a spare word (awaitsPositional): a flag never takes one, and a
// keyword-only leaf (ze:keyword-only) takes its value after its keyword alone,
// so a bare word is never its value (`show l2tp session 7` leaves `7` to the
// default selector, not to the `tunnel-id` qualifier). A leaf a value typed
// in the command's head fills (bound, CommandResolution.HeadBound) is given as
// a typed one is, so `request peer edge1 pause extra` leaves `extra` over.
// leftoverAt holds the index in tail of each leftover word, in the same order.
func leftoverWords(tail []string, defs []ArgDef, claimed []bool, typed map[string]bool, bound []string) (kept, leftover []string, leftoverAt []int) {
	open := 0
	for i := range defs {
		// A rest-of-line leaf that is keyword-only takes no bare word, so a
		// word left over beside it is judged as on any other command.
		if defs[i].rest && !defs[i].keywordOnly {
			return tail, nil, nil
		}
		if openToBareWord(&defs[i], typed, bound) {
			open++
		}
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
		leftoverAt = append(leftoverAt, i)
	}
	return kept, leftover, leftoverAt
}

// selectorStage judges word as the value of path's default selector and
// answers the pipe stage it becomes. refused holds each value kind that
// refused it, with the reason its check gave, in the order they judged it,
// for the refusal's why; it is empty when no kind judged it.
func selectorStage(path string, selector DefaultSelector, word string) (stage []string, refused []KindRefusal, accepted bool) {
	if selector.IsFirst() {
		count, err := strconv.Atoi(word)
		if err != nil {
			return nil, nil, false
		}
		if count <= 0 {
			return nil, nil, false
		}
		return []string{pipeNameFirst, strconv.Itoa(count)}, nil, true
	}
	if choices := selector.Choices(); len(choices) > 0 {
		return choiceStage(path, choices, word)
	}
	key, keyed := selector.Key()
	if !keyed {
		return nil, nil, false
	}
	canonical, verdict, _ := JudgeKeyValue(path, path, pipeNameLimit, key, word)
	switch verdict {
	case KeyValueAccepted:
		return []string{pipeNameLimit, key, canonical}, nil, true
	case KeyValueUntyped:
		// An untyped key takes the word as typed, as `| limit` does, until
		// the registry walk test refuses every untyped key.
		return []string{pipeNameLimit, key, word}, nil, true
	case KeyValueRefused:
		return nil, []KindRefusal{refuseByKind(limitKeyKinds(path)[key], word)}, false
	case KeyValueUndeclared, KeyValueUnspecified:
		// The selector names a key the command's `| limit` does not declare
		// (the registry walk test refuses that declaration), so no word is
		// its value.
		return nil, nil, false
	}
	return nil, nil, false
}

// choiceStage judges word against the choices of a SelectByFirstAccepting
// selector, in their order, and answers the `| limit` stage of the first one
// that takes it. A choice takes the word when its own kind, if it names one,
// accepts the word, and the key's own type then accepts what that kind
// answered, so the rewritten line passes the same judgment as the pipe form
// typed in full. refused holds each kind that refused the word, with the
// reason its check gave.
func choiceStage(path string, choices []SelectorChoice, word string) (stage []string, refused []KindRefusal, accepted bool) {
	for _, choice := range choices {
		value := word
		if choice.Kind != "" {
			kind, registered := LookupValueKind(choice.Kind)
			// refuse-by-default: guards choiceStage -- a choice whose kind no package in this build registered cannot judge the word, so it takes none, and the registry walk test refuses the declaration.
			if !registered {
				continue
			}
			canonical, verdict, reason := kind.Check(word)
			if verdict != ValueAccepted {
				refused = append(refused, KindRefusal{Kind: choice.Kind, Reason: reason})
				continue
			}
			value = canonical
		}
		canonical, verdict, _ := JudgeKeyValue(path, path, pipeNameLimit, choice.Key, value)
		switch verdict {
		case KeyValueAccepted:
			return []string{pipeNameLimit, choice.Key, canonical}, nil, true
		case KeyValueRefused:
			refused = append(refused, refuseByKind(limitKeyKinds(path)[choice.Key], value))
		case KeyValueUntyped, KeyValueUndeclared, KeyValueUnspecified:
			// An untyped key would take every word and leave the choices after
			// it unjudged, and an undeclared one takes none; the registry walk
			// test refuses both declarations, so the choice takes no word.
		}
	}
	return nil, refused, false
}

// leftoverRefusal refuses the words left over after path's grammar. The
// problem quotes the line as the operator typed it, every word of it: the
// words an open leaf took stay in the quote, so it never names a line nobody
// typed (`clear bgp rib in * extra`, never `clear bgp rib in extra`). It then
// names the words left over (writeLeftoverWords), or the one value a
// keyword-only leaf reads where one does (loneKeywordValue), so the operator
// reads which of the words typed path refused: `"show host bogus extra" holds
// the words bogus extra, which show host does not take`. The why
// says why each value kind that refused a word refused it (KindRefusal.Why:
// the reason its check gave, else what the kind expects) and, for a command
// with no default selector, names its views (commandViews), so the operator
// who typed a section as a word learns the ones that exist; the fix is the
// command as typed (head, as operationArgumentRefusal writes it, so a selector
// value typed inside the path stays where the operator put it: `request peer
// edge1 pause`) with the words its grammar took and usage for missing required
// keywords, followed by the suggested pipe where one applies. When exactly
// one keyword-only leaf takes a lone word (keywordOnlyTaker), the fix types
// the word after its keyword. When a SelectByFirstAccepting selector refuses
// a lone word, the fix types it for the key a registered redirect takes it as,
// read in the one order of the leftover-word redirect (writeChoiceFix); when
// several protocol providers' redirects take it, the why names the line of
// each and the fix is the command's help.
func leftoverRefusal(path string, line leftoverLine, selector DefaultSelector, hasSelector bool, refused []KindRefusal) *opererr.Error {
	var typed textbuf.Buffer
	writeTypedLine(&typed, line)
	// A line with one reading in which a bare word is the value of a
	// keyword-only leaf, whose keyword the line does not hold, holds that value
	// typed without its keyword (`clear bgp rib out * ipv4/unicast`, or `clear
	// bgp rib out ipv4/unicast *` when the selector is guarded). That value is
	// the word refused, wherever the open leaves left it: with the selector
	// guarded, the word left over by position may be the selector's. A command
	// with a default selector reads one word as the selector's value, so a word
	// its kind refused was typed for the selector, and no such reading holds.
	refusedAt := line.leftoverAt
	reading, keywordRead := keywordValue{}, false
	if !hasSelector {
		reading, keywordRead = loneKeywordValue(line)
	}
	if keywordRead {
		refusedAt = []int{reading.at}
	}
	var problem textbuf.Buffer
	problem.Quoted(redact.Command(typed.String()))
	if len(refusedAt) == 1 {
		problem.Str(" holds the word ")
	} else {
		problem.Str(" holds the words ")
	}
	writeLeftoverWords(&problem, line, refusedAt)
	problem.Str(", which ").Str(path).Str(" does not take")

	var why textbuf.Buffer
	why.Str(path).Str(" declares no argument or view that takes them")
	if hasSelector && len(line.leftover) > 1 {
		why.Str("; one word after it is the value of its default selector, never two or more")
	}
	for _, refusal := range refused {
		if sentence := refusal.Why(); sentence != "" {
			why.Str("; ").Str(sentence)
		}
	}
	var views []string
	if !hasSelector {
		views = commandViews(path)
	}
	if len(views) > 0 {
		why.Str("; its views, typed after a pipe, are ").Str(strings.Join(views, ", "))
	}

	var fix textbuf.Buffer
	writeLineWords(&fix, line.head)
	// For the value of a keyword-only leaf typed without its keyword, the fix
	// keeps every other word where it was typed and types the value after the
	// keyword, so it runs what the operator meant, and names no pipe form. A
	// command with a default selector keeps the `| limit` fix.
	if keywordRead {
		value := line.tail[reading.at]
		why.Str("; ").Str(echoValue(value)).Str(" is a value of ").Str(reading.leaf.name).Str(", typed after its keyword")
		for at, word := range line.tail {
			if at == reading.at {
				continue
			}
			fix.Byte(' ')
			WriteInvocationValue(&fix, word)
		}
		fix.Byte(' ').Str(reading.leaf.name).Byte(' ')
		WriteInvocationValue(&fix, value)
		return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
	}
	for _, word := range line.kept {
		fix.Byte(' ')
		WriteInvocationValue(&fix, word)
	}
	// A bare value cannot fill a keyword-only leaf. Show the required
	// syntax without assigning the refused words to particular leaves.
	for i := range line.defs {
		def := &line.defs[i]
		if !def.mandatory {
			continue
		}
		if !def.keywordOnly {
			continue
		}
		if line.typed[def.name] {
			continue
		}
		if slices.Contains(line.bound, def.name) {
			continue
		}
		fix.Byte(' ').Str(keywordUsage(def))
	}
	keys := limitKeys(path)
	switch key, keyed := selector.Key(); {
	case hasSelector && selector.IsFirst():
		fix.Str(" | ").Str(pipeNameFirst).Str(" <n>")
	case hasSelector && keyed:
		writeLimitUsage(&fix, path, key)
	case hasSelector && len(selector.Choices()) > 0:
		if writeChoiceFix(&fix, &why, path, selector.Choices(), line.leftover) {
			return opererr.New(problem.String(), why.String(), commandHelpFix(path))
		}
	case len(keys) > 0:
		writeLimitUsage(&fix, path, keys[0])
	case len(views) > 0:
		// Keep the requested view when an extra word prevented the
		// lone-view rewrite. Never read a credential as a view name.
		view := views[0]
		if !typedAfterCredentialKeyword(line, line.leftoverAt[0]) {
			if index, found := slices.BinarySearch(views, strings.ToLower(line.leftover[0])); found {
				view = views[index]
			}
		}
		// Only the kept words came from the operator. Redacting the
		// registered stage with them would mask the pipe itself when
		// the last kept word was a credential keyword.
		var viewFix textbuf.Buffer
		viewFix.Str(redact.Command(fix.String())).Str(" | ").Str(view)
		return opererr.New(problem.String(), why.String(), viewFix.String())
	}
	// The fix repeats the words the grammar took, so a secret among them is
	// masked as every echo of a line is (redact.Command).
	return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
}

// writeLeftoverWords writes the words of line.tail at the indexes refusedAt
// (the words left over, or the one value a keyword-only leaf reads), in the
// order typed and separated by a space, for the problem of the leftover
// refusal. Each word is masked as redact.Command masks it in the quoted line:
// a word typed after a credential keyword (redact.IsCredentialKeyword, judged on the last field of
// the word before it, the head's last word for the first word of the tail) is
// written as redact.Placeholder, and any other word through redact.Command,
// then cut to echoMax (echoValue) after the redaction, so a secret is never
// half shown. A word that holds a space is quoted (WriteInvocationValue), so
// the operator reads where each word ends.
func writeLeftoverWords(tb *textbuf.Buffer, line leftoverLine, refusedAt []int) {
	for i, at := range refusedAt {
		if i > 0 {
			tb.Byte(' ')
		}
		if typedAfterCredentialKeyword(line, at) {
			tb.Str(redact.Placeholder)
			continue
		}
		WriteInvocationValue(tb, echoValue(redact.Command(line.tail[at])))
	}
}

// typedAfterCredentialKeyword reports whether the word typed before tail[at]
// (the head's last word when at is 0) ends in a credential keyword, the token
// redact.Command replaces the next token after.
func typedAfterCredentialKeyword(line leftoverLine, at int) bool {
	var before string
	switch {
	case at > 0:
		before = line.tail[at-1]
	case len(line.head) > 0:
		before = line.head[len(line.head)-1]
	default:
		return false
	}
	fields := strings.Fields(before)
	if len(fields) == 0 {
		return false
	}
	return redact.IsCredentialKeyword(fields[len(fields)-1])
}

// keywordValue is a reading of a line in which the bare word tail[at] is the
// value of leaf, a keyword-only leaf typed without its keyword.
type keywordValue struct {
	leaf *ArgDef
	at   int
}

// loneKeywordValue answers the one reading of line, which left one word over,
// in which a bare word is the value of a keyword-only leaf typed without its
// keyword (keywordOnlyTaker). It answers false when the line left more than
// one word over, or when no reading or two or more readings hold, because the
// refusal then cannot say which value the operator typed without its keyword.
//
// Position decides which word that is unless the guard answers for one of the
// line's leaves (line.guarded): the open leaves took the first bare words, so
// the value is the word left over. The guarded leaf takes no word by position,
// so any bare word may be the value: a reading holds when one keyword-only
// leaf takes that word and the open leaves (openToBareWord) accept every other
// bare word, in the order typed. `clear bgp rib out ipv4/unicast *` has one
// reading, whose `*` is the selector, and `clear bgp rib out ipv4/unicast
// ipv6/unicast` two, since either word may be the selector. A word typed
// twice reads the same either way, so it counts once.
func loneKeywordValue(line leftoverLine) (keywordValue, bool) {
	if len(line.leftover) != 1 {
		return keywordValue{}, false
	}
	var reading keywordValue
	readings := 0
	for at, word := range slices.Backward(line.tail) {
		if line.claimed[at] {
			continue
		}
		leaf, found := keywordOnlyTaker(line, word)
		// With no guarded leaf, position decides: the open leaves took the
		// bare words before the last one (leftoverWords), so the last bare
		// word, the one left over, is the only candidate.
		if line.guarded == nil {
			if !found {
				return keywordValue{}, false
			}
			return keywordValue{leaf: leaf, at: at}, true
		}
		if !found {
			continue
		}
		if !openLeavesTakeTheRest(line, at) {
			continue
		}
		if readings > 0 && reading.leaf == leaf && line.tail[reading.at] == word {
			continue
		}
		readings++
		reading = keywordValue{leaf: leaf, at: at}
	}
	if readings != 1 {
		return keywordValue{}, false
	}
	return reading, true
}

// openLeavesTakeTheRest reports whether the bare words of line other than
// tail[skip] fill its open leaves (openToBareWord), each accepted by the leaf
// that takes it: the words in the order typed, the leaves in the order the
// command declares them, as ValidateArgs binds them.
func openLeavesTakeTheRest(line leftoverLine, skip int) bool {
	next := 0
	for at, word := range line.tail {
		if at == skip {
			continue
		}
		if line.claimed[at] {
			continue
		}
		leaf := nextOpenLeaf(line, next)
		if leaf < 0 {
			return false
		}
		if ValidateArgString(word, &line.defs[leaf]) != nil {
			return false
		}
		next = leaf + 1
	}
	return true
}

// nextOpenLeaf answers the index of the first of line's leaves, from index
// from, that a bare word may fill (openToBareWord), or -1 when none is left.
func nextOpenLeaf(line leftoverLine, from int) int {
	for i := from; i < len(line.defs); i++ {
		if openToBareWord(&line.defs[i], line.typed, line.bound) {
			return i
		}
	}
	return -1
}

// keywordOnlyTaker answers the one leaf of line's command that takes word
// after a keyword: a keyword-only leaf (ze:keyword-only) whose keyword the
// line does not hold, that is no flag, and whose value check accepts the word.
// It answers false when no leaf or two or more leaves take the word, because
// the refusal then cannot say which keyword the operator left out.
func keywordOnlyTaker(line leftoverLine, word string) (*ArgDef, bool) {
	var taker *ArgDef
	for i := range line.defs {
		def := &line.defs[i]
		if !def.keywordOnly {
			continue
		}
		if def.kind == ArgFlag {
			continue
		}
		if line.typed[def.name] {
			continue
		}
		if ValidateArgString(word, def) != nil {
			continue
		}
		if taker != nil {
			return nil, false
		}
		taker = def
	}
	return taker, taker != nil
}

// commandViews answers, sorted, the views of path a word typed alone after it
// runs (isViewOf): the pipe operations path declares that take no argument,
// and the pipe aliases registered for it. A global alias belongs to no
// command, so it is no view. Both come from the registrations the owner made
// (RegisterPipeFilters, RegisterAliases), never from a list kept here.
func commandViews(path string) []string {
	var views []string
	if declared, found := lookupPipeFilters(path); found {
		for _, filter := range declared.filters {
			if filter.Argument == ArgNone {
				views = append(views, filter.Name)
			}
		}
	}
	if set, held := aliasRegistry.lookup(path); held {
		for name := range set.byName {
			if !slices.Contains(views, name) {
				views = append(views, name)
			}
		}
	}
	slices.Sort(views)
	return views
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

// writeChoiceFix writes the fix of a word no choice of a SelectByFirstAccepting
// selector took: the word typed for the key a registered redirect takes it as
// (writeRedirectFix), with that entry's sentence added to why, so `show rib
// edge1` is fixed by `show rib bgp | limit peer edge1`; else, and for two or
// more words, the usage form of the first choice's key. It answers true when
// several protocol providers' redirects take the word: why then names the line
// of each, and the refusal's one fix is the command's help (commandHelpFix).
func writeChoiceFix(fix, why *textbuf.Buffer, path string, choices []SelectorChoice, leftover []string) (helpFix bool) {
	if len(leftover) == 1 {
		written, several := writeRedirectFix(fix, why, path, leftover[0])
		if several {
			return true
		}
		if written {
			return false
		}
	}
	writeLimitUsage(fix, path, choices[0].Key)
	return false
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
