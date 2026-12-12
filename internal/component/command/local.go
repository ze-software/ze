// Design: docs/architecture/api/commands.md — where a command is served
// Related: local_data.go — the data handlers whose `ze <verb>` form registers here
//
// local.go holds the commands that run in THIS process and print their own
// answer: the `ze <verb>` local handlers and the offline fallbacks the CLI
// serves when the daemon is unreachable.

package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// LocalHandler runs a CLI command in-process (no daemon required) and answers
// the process exit code.
//
// It takes the value ValidateArgs returned, never a token slice: only a
// successful judgment of the arguments against the leaves the command's YANG
// declares builds one, so no route can run a local handler on tokens nobody
// judged. Every route that runs one calls InvokeLocal, which judges first.
type LocalHandler func(args ValidatedArgs) int

// DaemonUnanswered is why the daemon did not answer the command an offline
// fallback is run for, and the command that gets the daemon's answer. The
// route that asked the daemon builds it from the failure it met; a fallback
// words its own answer with it and never guesses the cause.
//
// Build it with NewDaemonUnanswered. The zero value names no cause and is not
// a valid one: ServeOfflineDataWithOptions refuses it.
type DaemonUnanswered struct {
	why string
	fix string
}

// NewDaemonUnanswered builds the cause an offline fallback receives. why is a
// clause with no capital and no full stop that says why no daemon answered,
// naming the address when it is known ("no ze listens at 127.0.0.1:2222
// (connection refused)"). fix is the one command that gets the daemon's
// answer, alone, as opererr.New takes it. Both are text the route writes
// around the failure it met, so an empty one is a defect of that route and
// panics with BUG.
func NewDaemonUnanswered(why, fix string) DaemonUnanswered {
	if why == "" {
		panic("BUG: command.NewDaemonUnanswered called with an empty why")
	}
	if fix == "" {
		panic("BUG: command.NewDaemonUnanswered called with an empty fix for: " + why)
	}
	return DaemonUnanswered{why: why, fix: fix}
}

// Why answers why no daemon answered, as a clause with no capital and no full
// stop.
func (u DaemonUnanswered) Why() string { return u.why }

// Fix answers the command that gets the daemon's answer, without a label.
func (u DaemonUnanswered) Fix() string { return u.fix }

// OfflineDataHandler answers a command with structured DATA in this process
// after the daemon did not answer it, so its answer runs through the full pipe
// layer (declared pipe operations, aliases, generic row/tree operators, and
// rendering formats) identically to the daemon dispatcher. args is the judged
// value a LocalDataHandler takes, with the pipe operations the command
// declares attached (ValidatedArgs.PipeOperations), as the daemon hands them.
//
// unanswered is why the daemon did not answer: a fallback that holds the
// answer in this process (hardware inventory, crash files) answers it with
// code 0, and ServeOfflineDataWithOptions then tells the operator the answer
// is this process's and why. A fallback whose answer only the daemon holds
// refuses (LocalRefusal), and its refusal MUST name unanswered.Why and end on
// unanswered.Fix, never a cause of its own.
//
// As with LocalDataHandler, an OfflineDataHandler MUST NOT write to stdout or
// stderr; it returns its structured payload, exit code, and optional diagnostic
// in LocalAnswer. When the handler exits 0, ServeOfflineDataWithOptions prints
// the rendered answer on stdout and then writes the offlineAnswerNote to stderr.
type OfflineDataHandler func(args ValidatedArgs, unanswered DaemonUnanswered) LocalAnswer

// LocalCommandEntry pairs a registered local-command path with its metadata.
type LocalCommandEntry struct {
	Path string
	Meta registry.Meta
}

// local holds the local handlers, their metadata and the offline fallbacks. It
// lives here rather than in the registry package because its handler type
// names ValidatedArgs, which only this package can build, and the registry
// cannot import this package. Safe for concurrent use.
var local = struct {
	sync.RWMutex
	handlers map[string]LocalHandler
	meta     map[string]registry.Meta
	// answers holds the paths whose handler answers data the route renders
	// (RegisterLocalData, RegisterLocalAnswer), the only handlers a pipe
	// chain typed on the `ze <verb>` route can reach (judgeLocalLine).
	answers   map[string]bool
	fallbacks map[string]OfflineDataHandler
}{
	handlers:  make(map[string]LocalHandler),
	meta:      make(map[string]registry.Meta),
	answers:   make(map[string]bool),
	fallbacks: make(map[string]OfflineDataHandler),
}

// markLocalAnswer records that path's local handler answers data the route
// renders, so a pipe chain typed after it is applied rather than refused.
func markLocalAnswer(path string) {
	local.Lock()
	local.answers[path] = true
	local.Unlock()
}

// rendersLocalAnswer reports whether path's local handler answers data the
// route renders (markLocalAnswer).
func rendersLocalAnswer(path string) bool {
	local.RLock()
	defer local.RUnlock()
	return local.answers[path]
}

// errRegisterLocalEmptyPath is the refusal of a local handler or offline
// fallback registered with no command path.
var errRegisterLocalEmptyPath = errors.New("command.RegisterLocal: empty path")

// RegisterLocal registers a handler for a CLI command path (for example,
// "show version" or "ping"). The path is the full space-separated command.
// Called at startup before dispatch.
func RegisterLocal(path string, handler LocalHandler) error {
	if path == "" {
		return errRegisterLocalEmptyPath
	}
	if handler == nil {
		return fmt.Errorf("command.RegisterLocal: nil handler for %q", path)
	}
	local.Lock()
	local.handlers[path] = handler
	local.Unlock()
	return nil
}

// RegisterLocalMeta registers a handler AND its human-facing metadata.
// Metadata is surfaced by `ze help ai`.
//
// A meta.DaemonPath equal to path is refused: the field names ANOTHER path
// that answers on the daemon, and naming itself would hide a missing YANG
// node behind a declaration that looks satisfied.
func RegisterLocalMeta(path string, handler LocalHandler, meta registry.Meta) error {
	if meta.DaemonPath == path {
		return fmt.Errorf("command.RegisterLocalMeta: %q declares itself as its daemon path; leave DaemonPath empty when the local path is the YANG path", path)
	}
	if err := RegisterLocal(path, handler); err != nil {
		return err
	}
	local.Lock()
	local.meta[path] = meta
	local.Unlock()
	return nil
}

// MustRegisterLocal is the panicking variant, intended for init().
func MustRegisterLocal(path string, handler LocalHandler) {
	if err := RegisterLocal(path, handler); err != nil {
		panic("BUG: command.MustRegisterLocal: " + err.Error())
	}
}

// MustRegisterLocalMeta is the panicking variant, intended for init().
func MustRegisterLocalMeta(path string, handler LocalHandler, meta registry.Meta) {
	if err := RegisterLocalMeta(path, handler, meta); err != nil {
		panic("BUG: command.MustRegisterLocalMeta: " + err.Error())
	}
}

// LookupLocal finds the longest prefix of words that matches a registered
// local handler. Returns the handler and the remaining words as args. Returns
// nil handler if no match. The caller MUST run the handler through
// InvokeLocal, with the registered path, so the remaining words are judged.
//
// Lookup matches whole decoded words against registered path segments,
// longest first, so "show bgp decode" is preferred over "show bgp" or "show".
//
// THE MATCH IS REFUSED WHEN THE ARGV REACHES A DECLARED COMMAND FURTHER DOWN.
// Longest-prefix alone gives a handler registered at a SHORT path the whole
// subtree below it, including paths another owner declared as commands of their
// own. `show interface` is registered locally
// (internal/component/iface/cli/register.go) and declares seven children in
// ze-iface-interface-cmd.yang; every one of them landed on that handler, which
// reads its first argument as an interface NAME, so `ze show interface brief`
// looked for an interface called "brief". Every trailing word that names no
// declared command stays an argument of the handler, and InvokeLocal judges it
// against the leaves the model declares for the path before the handler runs.
//
// declared answers whether an absolute path is a registered ze:command; pass
// cli.IsDeclaredCommand. A nil declared makes every match unprovable, so none is
// served: this is a dispatch guard, and a guard with no data must fail closed
// rather than return the shadowing match it cannot judge (ai/rules/evidence.md).
// For the same reason an error from declared refuses the match, and is returned
// so the caller reports why no handler was served.
//
// The offline fallbacks keep plain longest-prefix on purpose. A fallback is
// consulted only after the daemon is unreachable, so covering a declared child
// is the point rather than a collision: `show host` answers hardware inventory
// with no daemon running, while `show host trend` registers its own longer
// fallback to report that trend history needs the daemon.
func LookupLocal(words []string, declared func(path string) (bool, error)) (LocalHandler, []string, error) {
	if declared == nil {
		return nil, nil, nil
	}
	handler, matched := longestLocalPrefix(words)
	if handler == nil {
		return nil, nil, nil
	}
	// Evaluated outside the registry lock: declared is a foreign callback that
	// reads the RPC registry, and holding one registry's lock across another's
	// is how a lock order gets invented by accident.
	for i := matched + 1; i <= len(words); i++ {
		isDeclared, err := declared(textbuf.Join(words[:i], " "))
		if err != nil {
			return nil, nil, fmt.Errorf("local command %q: %w", textbuf.Join(words[:matched], " "), err)
		}
		if isDeclared {
			return nil, nil, nil
		}
	}
	return handler, append([]string(nil), words[matched:]...), nil
}

// longestLocalPrefix returns the handler registered at the longest prefix of
// words, and how many words that prefix consumed. matched is 0 when no prefix
// is registered, and the handler is then nil.
func longestLocalPrefix(words []string) (LocalHandler, int) {
	local.RLock()
	defer local.RUnlock()
	for i := len(words); i > 0; i-- {
		path := textbuf.Join(words[:i], " ")
		if handler, ok := local.handlers[path]; ok {
			if !invocationMatchesPathPrefix(words[:i], path) {
				continue
			}
			return handler, i
		}
	}
	return nil, 0
}

// InvokeLocal judges args against the leaves the model declares for the
// registered path and runs handler on the value that judgment returned. A
// refusal is written to stderr and exits 1 without reaching the handler. Every
// route that runs a handler LookupLocal answered MUST call this with the path
// it matched and every token it will pass: the `ze <verb>` routes (R6). The
// daemon-down fallback (R7) is served by ServeOfflineDataWithOptions, which
// judges the same way.
func InvokeLocal(path string, handler LocalHandler, args []string) int {
	validated, judged := judgeLocalArgs(path, args)
	if !judged {
		return 1
	}
	return handler(validated)
}

// judgeLocalArgs judges args against the leaves the model declares for path.
// judged is false when the model refused them: the refusal is then already on
// stderr, and the caller exits 1 without running a handler. A flag the path
// does not declare, among the words before any pipe chain, is refused by name
// first (RefuseUndeclaredFlags), with the fix starting at the path as every
// judgment's fix does. A pipe chain typed after the command (localChainAt) is
// read with the line (judgeLocalLine).
func judgeLocalArgs(path string, args []string) (validated ValidatedArgs, judged bool) {
	invocation := "ze " + path
	at := localChainAt(args)
	words := args
	if at >= 0 {
		words = args[:at]
	}
	if refusal := RefuseUndeclaredFlags(path, words); refusal != nil {
		writeLocalRefusal(invocation, refusal)
		return ValidatedArgs{}, false
	}
	if at >= 0 {
		return judgeLocalLine(invocation, path, words, args[at:])
	}
	validated, err := validateModelArgsAs(invocation, path, args, nil)
	if err != nil {
		writeLocalRefusal(invocation, err)
		return ValidatedArgs{}, false
	}
	return validated, true
}

// localChainAt answers the index of the argv word that starts the pipe chain
// typed after a `ze <verb>` command (`ze show interface '|' json`): the first
// word that begins with `|`, as the line scanner reads an unquoted `|`. -1
// when args holds no chain.
func localChainAt(args []string) int {
	for i, word := range args {
		if strings.HasPrefix(word, "|") {
			return i
		}
	}
	return -1
}

// judgeLocalLine judges a `ze <verb>` line whose argv carries a pipe chain:
// words are the command's arguments, chain the argv words of the chain. The
// line is read as ServeLocalWithOptions reads it on `ze cli -c` (CanonicalLine,
// then the partition every route runs), so the operations the command
// declares reach its handler in the declared list and the residual chain
// renders its answer (plainLocalData). Only a handler that answers data the
// route renders can take a chain; any other prints its own answer, so a chain
// typed after it is refused rather than dropped.
func judgeLocalLine(invocation, path string, words, chain []string) (ValidatedArgs, bool) {
	if !rendersLocalAnswer(path) {
		writeLocalRefusal(invocation, unrenderedChainRefusal(invocation, words))
		return ValidatedArgs{}, false
	}
	var line textbuf.Buffer
	line.Str(path)
	for _, word := range words {
		line.Byte(' ')
		WriteInvocationValue(&line, word)
	}
	for _, word := range chain {
		line.Byte(' ').Str(word)
	}
	canonical, err := CanonicalLine(line.String())
	if err != nil {
		writeLocalRefusal(invocation, err)
		return ValidatedArgs{}, false
	}
	tokens, _, err := ScanExecution(canonical)
	if err != nil {
		writeLocalRefusal(invocation, err)
		return ValidatedArgs{}, false
	}
	var opts RenderOptions
	if width, ok := currentStdoutWidth(); ok {
		opts.Width = width
	}
	plan, problem := prepareCanonicalDocumentPipes(canonical, "", true, opts)
	if problem != "" {
		writeLocalRefusal(invocation, errors.New(problem))
		return ValidatedArgs{}, false
	}
	head := len(strings.Fields(path))
	if len(tokens) < head {
		panic("BUG: command.judgeLocalLine: the canonical line lost the words of " + path)
	}
	validated, err := validateModelArgsAs(invocation, path, tokens[head:], nil)
	if err != nil {
		writeLocalRefusal(invocation, err)
		return ValidatedArgs{}, false
	}
	validated = validated.WithPipeOperations(plan.declared)
	validated.chain = &plan
	return validated, true
}

// unrenderedChainRefusal is the refusal of a pipe chain typed after a local
// command whose handler prints its own answer, so no chain can reach it.
func unrenderedChainRefusal(invocation string, words []string) *opererr.Error {
	var problem, fix textbuf.Buffer
	problem.Str(invocation).Str(" takes no pipe chain")
	fix.Str(invocation)
	for _, word := range words {
		fix.Byte(' ')
		WriteInvocationValue(&fix, word)
	}
	return opererr.New(problem.String(),
		"its handler prints its own answer, so a chain typed after it would be dropped", fix.String())
}

// offlineAnswerNote is the text ServeOfflineDataWithOptions writes after a fallback
// answered from this process: whose answer it is, why the daemon did not give
// one, and the command that gets the daemon's.
func offlineAnswerNote(path string, unanswered DaemonUnanswered) *opererr.Error {
	var problem, why textbuf.Buffer
	problem.Str("note: this ze process answered ").Str(path).Str(" itself, because the daemon did not")
	why.Str("the daemon was asked first and gave no answer: ").Str(unanswered.why)
	return opererr.New(problem.String(), why.String(), unanswered.fix)
}

// RegisterOfflineDataFallback registers an in-process handler for a read-only
// command path (for example "show crashes" or "show host") that is served ONLY
// when the daemon did not answer. Unlike RegisterLocal, a fallback is never
// consulted while the daemon answers, so it does not shadow the daemon command:
// the CLI asks the daemon first and calls the fallback only after that ask
// failed, handing it why (OfflineDataHandler, DaemonUnanswered). Intended for
// host-local read-only data (crash files, hardware inventory) an operator must
// still be able to read with no daemon running. A path below such a fallback
// whose answer only the daemon holds registers a fallback of its own, which
// refuses with the cause it was handed.
//
// The handler answers data, so the pipe chain the operator typed (`| latest`,
// `| limit name <file>`, `| cpu`, `| where ...`, `| json`, `| table`) runs over
// its answer identically to the daemon (ServeOfflineDataWithOptions). This is
// the only offline route: one that ran a handler on the command words alone
// dropped the chain, and answered `show crashes | limit name <file>` with the
// whole listing.
func RegisterOfflineDataFallback(path string, handler OfflineDataHandler) error {
	if path == "" {
		return errRegisterLocalEmptyPath
	}
	if handler == nil {
		return fmt.Errorf("command.RegisterOfflineDataFallback: nil handler for %q", path)
	}
	local.Lock()
	local.fallbacks[path] = handler
	local.Unlock()
	return nil
}

// MustRegisterOfflineDataFallback is RegisterOfflineDataFallback, panicking on
// a programming defect at init().
func MustRegisterOfflineDataFallback(path string, handler OfflineDataHandler) {
	if err := RegisterOfflineDataFallback(path, handler); err != nil {
		panic("BUG: command.MustRegisterOfflineDataFallback: " + err.Error())
	}
}

// longestOfflineFallback returns the handler registered at the longest prefix
// of words, so `show host trend` beats `show host`, and how many words that
// prefix consumed. matched is 0 when no prefix is registered, and the handler
// is then nil.
func longestOfflineFallback(words []string) (handler OfflineDataHandler, matched int) {
	local.RLock()
	defer local.RUnlock()
	for i := len(words); i > 0; i-- {
		if handler, ok := local.fallbacks[textbuf.Join(words[:i], " ")]; ok {
			return handler, i
		}
	}
	return nil, 0
}

// ServeOfflineDataWithOptions serves an offline data fallback (route R7) over
// a full operator command line (including any `| ...` pipe chain), matching
// ServeLocalWithOptions's return contract. It returns (rendered, exitCode, true)
// when a registered OfflineDataHandler owns the longest matching fallback
// prefix, or ("", 0, false) when no fallback covers the command.
//
// The handler receives the pipe operations its command declares
// (ValidatedArgs.PipeOperations) and the residual chain renders its answer, so
// no part of the chain the operator typed is dropped on the way.
func ServeOfflineDataWithOptions(input, sessionFormat string, opts RenderOptions, unanswered func() DaemonUnanswered) (answer string, code int, served bool) {
	// The line is read as every route reads it (CanonicalLine), and both the
	// handler's words and the pipe plan come from that one canonical line: a
	// view word typed after the command (`show host cpu`) is its pipe stage
	// here as on the daemon (`show host | cpu`), never also a positional word.
	canonical, canonicalErr := CanonicalLine(input)
	if canonicalErr != nil {
		cmdPart, _ := ReadCommandPart(input)
		if handler, _ := longestOfflineFallback(strings.Fields(cmdPart)); handler == nil {
			return "", 0, false
		}
		// The line's own refusal is the one the daemon answers for the same
		// line, written as every local refusal is (ServeLocalWithOptions):
		// the "error:" line on stderr, never a pipe error over no answer.
		writeLocalRefusal(cmdPart, canonicalErr)
		return "", 1, true
	}
	input = canonical
	words, _, scanErr := ScanExecution(input)
	if scanErr != nil {
		// A malformed line still belongs to its registered fallback prefix: the
		// raw words only attribute the refusal and reach no handler.
		cmdPart, _ := ReadCommandPart(input)
		handler, _ := longestOfflineFallback(strings.Fields(cmdPart))
		if handler == nil {
			return "", 0, false
		}
		return pipeError(scanErr.Error()), 1, true
	}

	dataHandler, matchedLen := longestOfflineFallback(words)
	if dataHandler == nil {
		return "", 0, false
	}

	path := textbuf.Join(words[:matchedLen], " ")
	args := append([]string(nil), words[matchedLen:]...)

	// A flag the path does not declare is refused by name before anything
	// else is judged, as on the other local routes (RefuseUndeclaredFlags),
	// by the writer the argument refusal below uses.
	if refusal := RefuseUndeclaredFlags(path, args); refusal != nil {
		writeLocalRefusal(path, refusal)
		return "", 1, true
	}

	plan, problem := prepareCanonicalDocumentPipes(input, sessionFormat, true, opts)
	if problem != "" {
		return pipeError(problem), 1, true
	}

	validated, argErr := validateLocalArgs(words, args)
	// The refusal is the one judgeLocalArgs writes for the plain `ze <verb>`
	// route: the same writer, so both local routes word it alike.
	// refuse-by-default: guards writeLocalRefusal -- argument refusal is written to stderr and exit code 1 reports failure
	if argErr != nil {
		writeLocalRefusal(path, argErr)
		return "", 1, true
	}

	cause := unanswered()
	if cause.why == "" {
		panic("BUG: command.ServeOfflineDataWithOptions called with no cause for: " + path)
	}

	result := dataHandler(validated.WithPipeOperations(plan.declared).onRoute(RouteLocal), cause)
	writeLocalDiagnostic(result.Diagnostic)
	if result.Payload == nil {
		if result.Code == 0 {
			os.Stderr.WriteString(offlineAnswerNote(path, cause).Error() + "\n") //nolint:errcheck // CLI diagnostic
		}
		return "", result.Code, true
	}

	encoded, err := json.Marshal(result.Payload)
	if err != nil {
		var tb textbuf.Buffer
		return pipeError(tb.Str("the answer could not be encoded: ").Str(err.Error()).String()), 1, true
	}

	outcome := AnswerDone
	if result.Code != 0 {
		outcome = AnswerFailed
	}
	if shapeErr := CheckOverrideAnswer(path, plan.declared, outcome, string(encoded)); shapeErr != nil {
		return pipeError(shapeErr.Error()), 1, true
	}

	rendered, failure := applyPipesStyled(string(encoded), plan.ops, plan.meta, plan.style)
	if failure != "" {
		return pipeError(failure), 1, true
	}

	if result.Code == 0 {
		os.Stderr.WriteString(offlineAnswerNote(path, cause).Error() + "\n") //nolint:errcheck // CLI diagnostic
	}
	return rendered, result.Code, true
}

// OfflineFallbackPath answers the registered offline fallback path that covers
// words: the longest registered prefix, the same longest-prefix semantics as
// LookupLocal, but a separate registry so fallbacks are only reachable through
// the daemon-unreachable path. covered is false when no fallback covers words.
//
// It answers the path and never the handler: the one route that runs a
// fallback is ServeOfflineDataWithOptions, which judges the arguments and
// hands the handler the pipe operations its command declares.
func OfflineFallbackPath(words []string) (path string, covered bool) {
	handler, matched := longestOfflineFallback(words)
	if handler == nil {
		return "", false
	}
	return textbuf.Join(words[:matched], " "), true
}

// ListLocal returns every registered local command sorted by path. Handlers
// are not returned; only path + metadata.
func ListLocal() []LocalCommandEntry {
	local.RLock()
	defer local.RUnlock()
	out := make([]LocalCommandEntry, 0, len(local.handlers))
	for path := range local.handlers {
		out = append(out, LocalCommandEntry{Path: path, Meta: local.meta[path]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// modelPath answers the YANG path whose leaves judge the arguments of path:
// the registration's DaemonPath for a local command at an offline root
// (registry.Meta.DaemonPath), path itself for every other command. Every
// route that validates a local command reads it, so `ze doctor` is judged by
// the leaves of `show doctor`, the node that answers it on the daemon.
func modelPath(path string) string {
	local.RLock()
	meta, ok := local.meta[path]
	local.RUnlock()
	if ok && meta.DaemonPath != "" {
		return meta.DaemonPath
	}
	return path
}

// HasLocal reports whether a handler is registered for the exact path.
func HasLocal(path string) bool {
	local.RLock()
	_, ok := local.handlers[path]
	local.RUnlock()
	return ok
}

// ResetLocalForTest clears the local handlers, their metadata and the offline
// fallbacks. Only intended for unit tests that want a clean slate.
func ResetLocalForTest() {
	local.Lock()
	defer local.Unlock()
	local.handlers = make(map[string]LocalHandler)
	local.meta = make(map[string]registry.Meta)
	local.answers = make(map[string]bool)
	local.fallbacks = make(map[string]OfflineDataHandler)
}
