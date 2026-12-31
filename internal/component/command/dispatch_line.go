// Design: docs/architecture/api/commands.md — the pipe chain: declared operations and the residual chain
// Related: pipe_partition.go — the one split of a chain between the command and the engine
// Related: invocation_scan.go — the one grammar the line is scanned with
// Related: instance_line.go — the instance form, taken out of the line here
//
// dispatch_line.go is the command package's entry point for the daemon
// dispatcher: a typed line read once, under the one grammar, into what
// accounting, authorization, the handler and the answer step each read.

package command

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DispatchLine is a typed line as the dispatcher reads it, scanned once.
//
// text is the line as read (Text). words is its command part decoded into
// words. chain is each operation of its pipe chain, its decoded words, name
// first, before any alias is expanded, for accounting and authorization. part
// is the partition of the expanded chain for the command part, and style is
// the command's display settings for the answer step.
//
// instance is the network instance a line of the instance form names, and ""
// for any other line. text and TypedTokens name it. words and part are those of
// the bare command, so every declaration is read for the command that runs.
//
// A DispatchLine is read-only after ReadDispatchLine returns it, and safe for
// concurrent use.
type DispatchLine struct {
	text     string
	words    []string
	chain    [][]string
	part     pipePartition
	style    tableStyle
	instance string
}

// CommandResolution is the command a line's words name, as the route that runs
// the line resolves it (CommandResolver).
//
// Path is the command's path, normalized (lower-case words joined by one
// space), and Consumed is how many leading words name it, which is more than
// the words of Path when a selector value is typed inside the command (`show
// bgp peer edge1 detail`). The words after Consumed are the command's tail,
// which the reader judges. Known is false when the words name no command: the
// line is then answered unjudged, for the route that resolves it to refuse as
// unknown, and Path is empty.
//
// HoldsArgDefs is true when the resolver answers ArgDefs, the leaves the route
// that runs the command validates its arguments against (the daemon
// dispatcher's Command.ArgDefs for a builtin): the tail is then judged against
// those leaves, so the judgment and ValidateArgs read one declaration, and nil
// ArgDefs means the command declares no leaf. When it is false the judgment
// reads the leaves the model declares for Path (RegisterArgDefSource).
//
// HeadBound names the leaves a value typed inside the Consumed words already
// fills (`request peer edge1 pause` binds selector to edge1 in the head): the
// judgment counts each as typed, so no word of the tail is offered to it, and
// a word after the command it would have taken is left over and refused.
//
// GuardedLeaf names a leaf the route that runs the command answers for itself
// when no bare word is that leaf's alone: the daemon dispatcher's selector
// guard, for a command that requires a selector given neither inside its path
// nor out of band. When the tail holds more bare words than the command's open
// leaves take and that leaf is one of them, the judgment takes no word as its
// value by position (the first bare word of `announce unicast 10.0.0.0/24` is
// no more the selector than the second), keeps the words as typed, and the
// route's guard refuses the line, saying why none was taken (guardAnswers).
// Empty when the route has no such guard.
type CommandResolution struct {
	Path         string
	Consumed     int
	Known        bool
	HoldsArgDefs bool
	ArgDefs      []ArgDef
	HeadBound    []string
	GuardedLeaf  string
}

// CommandResolver answers the command a line's words name, as the route that
// runs the line resolves it (CommandResolution). err is the resolver's failure
// to answer.
//
// A resolver MUST NOT keep words, and MUST be safe for concurrent use.
type CommandResolver func(words []string) (CommandResolution, error)

// ReadDispatchLine reads input as every consumer reads it (CanonicalLine):
// scanned once under the one grammar, its pipe chain partitioned for the
// command part (partitionPipeChain), the words that name the command written as
// Ze spells them, the words after it judged, a view word or default-selector
// value rewritten into its pipe stage, and the value of each `| limit` the
// command declares judged by its key's kind. A line the judgment leaves
// unchanged is scanned once (readDispatchLine). It
// refuses a word or a `| limit` value the judgment refuses, and, with the
// column, an unfinished quote anywhere on the line and a backslash outside
// quotes in the command part (scanExecution). A refused word is answered
// here, before the caller asks ResidualRefusal about an unknown pipe. A fault of the chain itself (an unknown operation on a
// command that declares a set, a declared operation typed after a residual
// one, a bad argument) is no read error: the partition carries it in the
// residual chain, and ResidualRefusal reports it for the caller that applies
// that chain.
//
// The command is the one this process knows from its registries
// (dispatchedCommand), so it is for a route that holds no dispatcher (a
// client process). A route inside the daemon reads the line with
// ReadDispatchLineWith and the dispatcher's resolver, the one source of the
// commands the daemon runs.
func ReadDispatchLine(input string) (DispatchLine, error) {
	return ReadDispatchLineWith(input, dispatchedCommand)
}

// ReadDispatchLineWith is ReadDispatchLine with the command resolved by
// resolve, the resolver of the route that runs the line, so the words judged
// are the tail of the command that route runs: a child command it holds wins
// over a word of its parent, and a selector value typed inside the command
// belongs to the command, never to its tail. resolve is called once, on the
// words as typed, and never kept.
func ReadDispatchLineWith(input string, resolve CommandResolver) (DispatchLine, error) {
	line, scanErr, err := readDispatchLine(input, resolve)
	if scanErr != nil {
		return DispatchLine{}, scanErr
	}
	if err != nil {
		return DispatchLine{}, err
	}
	return line, nil
}

// readDispatchLine reads input once (scanDispatchLine) and judges it: the
// words that name the command resolve answers, respelled, and the words after
// them (judgeCommandTail), then the value of
// each `| limit` the partition hands the command, and of each it refused only
// for the value it lacks (a declared key typed with no value, or with an empty
// one), by its key's kind (judgeDeclaredLimits). On a command its
// owner opened to protocol providers, a `| limit protocol <p>` stage typed
// after other `| limit` stages then moves first among the stages
// (protocolFirstLine), so authorization reads one prefix whatever order the
// operator typed them in. A line the judgment leaves unchanged and nothing
// moved is answered from that one scan; a rewritten or moved line is read
// again, so every field of the answer describes the line as read.
//
// A line of the instance form (SplitInstance) loses the instance here, once,
// and is read as the bare command. The answer keeps the instance beside it.
// scanErr is the scanner's refusal of input, with the column; err is the
// judgment's refusal of a word or value.
func readDispatchLine(input string, resolve CommandResolver) (line DispatchLine, scanErr, err error) {
	line, pipeAt, scanErr := scanDispatchLine(input)
	if scanErr != nil {
		return DispatchLine{}, scanErr, nil
	}
	bareWords, instance := SplitInstance(line.words)
	if instance == "" {
		line, _, err = judgeDispatchLine(input, &line, pipeAt, resolve)
		return line, nil, err
	}
	bare := lineOfWords(bareWords, input, pipeAt)
	bareLine, barePipeAt, err := scanDispatchLine(bare)
	if err != nil {
		return DispatchLine{}, nil, err
	}
	judged, known, err := judgeDispatchLine(bare, &bareLine, barePipeAt, resolve)
	if err != nil {
		return DispatchLine{}, nil, err
	}
	if known {
		return judged.inInstance(instance), nil, nil
	}
	origJudged, origKnown, err := judgeDispatchLine(input, &line, pipeAt, resolve)
	if err != nil {
		return DispatchLine{}, nil, err
	}
	if origKnown {
		return origJudged, nil, nil
	}
	return judged.inInstance(instance), nil, nil
}

// judgeDispatchLine judges scanned, the scan of input, for readDispatchLine.
// input names no instance.
func judgeDispatchLine(input string, scanned *DispatchLine, pipeAt int, resolve CommandResolver) (DispatchLine, bool, error) {
	line := *scanned
	tail, err := judgeCommandTail(input, line.words, pipeAt, resolve)
	if err != nil {
		return DispatchLine{}, false, err
	}
	// refuse-by-default: guards ReadDispatchLine -- a line naming no known command is refused as unknown by the route that resolves it, so no `| limit` of it is judged here.
	if !tail.known {
		return line, false, nil
	}
	if tail.rewritten {
		// The rewrite writes every word in the chain grammar, so a refusal of
		// it here is a defect of the writer, answered rather than run.
		line, _, err = scanDispatchLine(tail.text)
		if err != nil {
			return DispatchLine{}, true, err
		}
	}
	text, changed, err := judgeDeclaredLimits(tail.path, &line)
	if err != nil {
		return DispatchLine{}, true, err
	}
	if changed {
		line, _, err = scanDispatchLine(text)
		if err != nil {
			return DispatchLine{}, true, err
		}
	}
	if moved, protocolFirst := protocolFirstLine(tail.path, &line); protocolFirst {
		line, _, err = scanDispatchLine(moved)
		if err != nil {
			return DispatchLine{}, true, err
		}
	}
	return line, true, nil
}

// inInstance answers the line of the instance form whose bare command l is.
func (l *DispatchLine) inInstance(instance string) DispatchLine {
	line := *l
	var tb textbuf.Buffer
	writeLineWords(&tb, WithInstance(l.words, instance))
	for _, operation := range l.chain {
		writePipeStage(&tb, operation)
	}
	line.text = tb.String()
	line.instance = instance
	return line
}

// scanDispatchLine scans input once under the one grammar and partitions its
// pipe chain for the command part (partitionPipeChain), judging no word. It
// also answers the byte offset of the first unquoted pipe, -1 when none.
func scanDispatchLine(input string) (DispatchLine, int, error) {
	scanned, chain, err := scanExecution(input)
	if err != nil {
		return DispatchLine{}, -1, err
	}
	line := DispatchLine{text: input, words: scanned.tokens}
	commandPart := strings.TrimSpace(input)
	if scanned.pipeAt < 0 {
		line.part = partitionPipeChain(commandPart, nil)
		return line, -1, nil
	}
	commandPart = strings.TrimSpace(input[:scanned.pipeAt])
	line.chain = chain.operations
	ops := expandPipeChainWords(scanned.tokens, chainPipeOps(chain.operations))
	line.part = partitionPipeChainWords(commandPart, scanned.tokens, ops)
	if hasTableStyleOp(line.part.residual) {
		line.style = line.part.renderStyle()
	}
	line.style = applyRenderOptions(line.style, RenderOptions{}, line.part.renderDepth)
	return line, scanned.pipeAt, nil
}

// TypedLineTokens scans input under the one grammar and answers its typed
// tokens (DispatchLine.TypedTokens), with no partition: the accountant reads
// the masked line this way, text the dispatcher never runs.
func TypedLineTokens(input string) ([]string, error) {
	scanned, chain, err := scanExecution(input)
	if err != nil {
		return nil, err
	}
	if scanned.pipeAt < 0 {
		return scanned.tokens, nil
	}
	return typedTokens(scanned.tokens, chain.operations), nil
}

func invocationEndsWithSpace(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsSpace(r)
}

type incompleteInvocation struct {
	completeTokens []string
	incompleteWord string
}

func scanIncompleteInvocation(input string) (incompleteInvocation, error) {
	scanned, err := scanInvocation(input, true)
	if err != nil {
		return incompleteInvocation{}, err
	}
	if scanned.pipeAt < 0 {
		if len(scanned.tokens) == 0 {
			return incompleteInvocation{}, nil
		}
		if scanned.quoteAt >= 0 {
			n := len(scanned.tokens) - 1
			return incompleteInvocation{
				completeTokens: slices.Clone(scanned.tokens[:n]),
				incompleteWord: scanned.tokens[n],
			}, nil
		}
		if !invocationEndsWithSpace(input) {
			n := len(scanned.tokens) - 1
			return incompleteInvocation{
				completeTokens: slices.Clone(scanned.tokens[:n]),
				incompleteWord: scanned.tokens[n],
			}, nil
		}
		return incompleteInvocation{completeTokens: slices.Clone(scanned.tokens)}, nil
	}
	chainText := input[scanned.pipeAt+1:]
	chain, err := scanChain(chainText)
	if err != nil {
		return incompleteInvocation{}, err
	}
	tail := chainText[chain.lastStageAt:]
	if strings.TrimSpace(tail) == "" {
		return incompleteInvocation{completeTokens: append(typedTokens(scanned.tokens, chain.operations), "|")}, nil
	}
	ops := make([][]string, len(chain.operations))
	for i, op := range chain.operations {
		ops[i] = slices.Clone(op)
	}
	var word string
	if len(ops) > 0 {
		last := len(ops) - 1
		if chain.quoteAt >= 0 && len(ops[last]) > 0 {
			word = ops[last][len(ops[last])-1]
			ops[last] = ops[last][:len(ops[last])-1]
		} else if !invocationEndsWithSpace(tail) && len(ops[last]) > 0 {
			word = ops[last][len(ops[last])-1]
			ops[last] = ops[last][:len(ops[last])-1]
		}
	}
	return incompleteInvocation{
		completeTokens: typedTokens(scanned.tokens, ops),
		incompleteWord: word,
	}, nil
}

// ScanInvocationAuthzTokens scans a possibly incomplete operational line
// (such as an inner command line on Tab completion) under the invocation
// grammar and returns its completed words (command words, then "|" and each
// pipe stage's words), omitting the unfinished word at the end. An open
// quote is expected and belongs to the unfinished word. When the line ends
// with whitespace outside an open quote, every scanned word is complete.
func ScanInvocationAuthzTokens(input string) ([]string, error) {
	parsed, err := scanIncompleteInvocation(input)
	if err != nil {
		return nil, err
	}
	return parsed.completeTokens, nil
}

// IncompleteInvocationWord returns the unfinished last word of a possibly
// incomplete operational line under the invocation grammar, or "" when the
// line is empty or ends with whitespace outside an open quote (or after "|").
func IncompleteInvocationWord(input string) (string, error) {
	parsed, err := scanIncompleteInvocation(input)
	if err != nil {
		return "", err
	}
	return parsed.incompleteWord, nil
}

// Text answers the line as read (CanonicalLine): the line as typed, with the
// words that name the command as Ze spells them, or its pipe form when a word
// after the command was rewritten. On the line
// WithCommandWords answered, its command part is the words given there, so a
// selector the dispatcher moved is in its place. Accounting, authorization and
// every refusal after them name this line.
func (l *DispatchLine) Text() string {
	return l.text
}

// Instance answers the network instance the line names, and "" for a line that
// is not in the instance form.
func (l *DispatchLine) Instance() string {
	return l.instance
}

// Command answers the command part of the line as read, trimmed, without the
// instance (Instance).
func (l *DispatchLine) Command() string {
	return l.part.command
}

// WithCommandWords answers the line with words as its command part and the pipe
// chain it already holds. Every word is written in the invocation grammar
// and the line is scanned again, so each field of the answer (Text, Words,
// TypedTokens, the partition) describes the line it names. words MUST name the
// same command: they are not judged again. The dispatcher calls it when it
// moves a selector to the place the command's usage shows. The instance of the
// line stays.
func (l *DispatchLine) WithCommandWords(words []string) (DispatchLine, error) {
	var tb textbuf.Buffer
	writeLineWords(&tb, words)
	for _, operation := range l.chain {
		writePipeStage(&tb, operation)
	}
	line, _, err := scanDispatchLine(tb.String())
	if err != nil {
		return DispatchLine{}, err
	}
	if l.instance == "" {
		return line, nil
	}
	return line.inInstance(l.instance), nil
}

// Words answers a copy of the command part's decoded words, without the
// instance.
func (l *DispatchLine) Words() []string {
	return append([]string(nil), l.words...)
}

// LeadingWords answers a copy of the first count words of the command part, and
// false when the command part holds fewer. It is for a caller that judges the
// words naming the command and not the words after them, which a route line
// holds by the hundred.
func (l *DispatchLine) LeadingWords(count int) ([]string, bool) {
	if count > len(l.words) {
		return nil, false
	}
	return slices.Clone(l.words[:count]), true
}

// TypedTokens answers the tokens of the line as read (Text): the command
// part's words, then each operation of the chain as a pipe token, its name and
// its argument words, decoded by the chain grammar, so a backslash in the
// chain stays a literal character (`| match a\b`). They are for accounting and
// authorization only, which judge the line that runs; no handler receives a
// chain token.
func (l *DispatchLine) TypedTokens() []string {
	return typedTokens(WithInstance(l.words, l.instance), l.chain)
}

// typedTokens joins the command words and the chain operations into one
// token list, a pipe token before each operation. Its size is the sum of the
// words it copies, so nothing it reads is unbounded.
func typedTokens(words []string, chain [][]string) []string {
	size := len(words)
	for _, operation := range chain {
		size += 1 + len(operation)
	}
	tokens := make([]string, 0, size)
	tokens = append(tokens, words...)
	for _, operation := range chain {
		tokens = append(tokens, "|")
		tokens = append(tokens, operation...)
	}
	return tokens
}

// Provider answers the protocol provider the line selects on a command its
// owner opened to providers, `| limit protocol <protocol>` typed or rewritten
// from the one word after the command: the protocol and the hidden command a
// line selecting it is forwarded to. selected is false when the line selects
// none, and the command's own handler then answers it.
func (l *DispatchLine) Provider() (protocol, hiddenCommand string, selected bool) {
	if l.part.protocol == "" {
		return "", "", false
	}
	return l.part.protocol, l.part.hiddenCommand, true
}

// DeclaredOperations answers a copy of the operations the command declares,
// in chain order, which its handler receives.
func (l *DispatchLine) DeclaredOperations() []PipeOperation {
	return append([]PipeOperation(nil), l.part.declared...)
}

// DeclaredLine answers the command part as typed, followed by the operations
// the command declares, in chain order, each written in the chain grammar
// (WriteInvocationValue quotes a word that would change its token or open an
// operation). It is the line a renderer in another process sends, which holds
// no plugin.CallerIdentity to say it renders: the daemon runs the declared
// operations in the handler and answers data, and the sender MUST apply the
// residual chain itself. A command that declares nothing answers its command
// part alone.
func (l *DispatchLine) DeclaredLine() string {
	var tb textbuf.Buffer
	if l.instance == "" {
		tb.Str(l.part.command)
	} else {
		writeLineWords(&tb, WithInstance(l.words, l.instance))
	}
	for _, operation := range l.part.declared {
		tb.Str(" | ").Str(operation.Name)
		for _, word := range operation.Args {
			tb.Byte(' ')
			WriteInvocationValue(&tb, word)
		}
	}
	return tb.String()
}

// HasAnswerStep reports whether the engine changes the answer of this line
// for a caller that does not render the chain itself: a residual operation to
// run, or the metadata of an operation that shaped the answer (a declared one
// included) to inject. A line with no chain has neither, so its answer is the
// handler's, unchanged.
func (l *DispatchLine) HasAnswerStep() bool {
	return len(l.part.residual) > 0 || len(l.part.meta) > 0
}

// ResidualRefusal answers why the engine cannot apply the residual chain for
// a caller that receives one answer, or nil. Only the caller that applies the
// chain asks: a surface that renders the chain itself validates it on its own
// surface. `| save` is refused here, because the daemon never writes a
// caller's file, and so is every fault the partition carried.
func (l *DispatchLine) ResidualRefusal() error {
	msg := validatePipesForSurfaceAfterReplace(l.part.renderCommand(), l.part.residual, pipeSurfaceOneShot, false, l.part.answerReplaced)
	if msg == "" {
		return nil
	}
	return errors.New(msg)
}

// ApplyAnswerStep runs the residual chain over document, the answer's JSON,
// with the chain's metadata, as the operator surfaces run it
// (docs/architecture/api/commands.md). rendered is the result; text is true
// when the chain holds a format that prints text (`| ndjson`, `| table`,
// `| text`, `| yaml`), so rendered is that text rather than a JSON document.
// `| json` and `| raw` print a JSON document, so text is false for them.
// failure is the chain's refusal of this answer, or empty.
//
// It MUST be called only after ResidualRefusal answered nil.
func (l *DispatchLine) ApplyAnswerStep(document string) (rendered string, text bool, failure string) {
	if len(l.part.residual) == 0 {
		rendered, failure = injectPipeMeta(document, l.part.meta)
		return rendered, false, failure
	}
	rendered, failure = applyPipesStyled(document, l.part.residual, l.part.meta, l.style)
	return rendered, hasTextFormatOp(l.part.residual), failure
}
