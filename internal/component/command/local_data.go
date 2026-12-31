// Design: docs/architecture/api/commands.md — where a command is served
// Detail: pipe.go — the chain this runs over a local answer
// Related: docs/architecture/api/commands.md — why a local command answers through the pipe layer
//
// local_data.go serves a command in THIS process and runs the pipe chain over
// its answer.
//
// 38 commands reached no pipe layer on any surface. For 18 there is no daemon
// RPC to reach at all. For the other 20 a wire method is declared in YANG and
// no daemon handler implements it, so the published catalog (`ze help command`)
// said `global-pipes: true` while the daemon answered `unknown command`:
//
//	$ ze cli -c "show env list | json"
//	error: unknown command
//
// Their register files call MustRegisterLocal, so the handler printed text and
// returned an exit code and RunCommand never reached the pipe layer.
//
// The fix is one mechanism rather than 20 new daemon handlers: a command that
// answers with DATA is served here, and the same chain that renders a daemon
// answer renders this one. It also removes the dual-registration asymmetry as a
// side effect, because both forms of a command now run one chain over one
// payload.

package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// LocalDataHandler answers a command with structured DATA instead of printing
// text, so the answer can go through the pipe layer like any other.
//
// It takes the value ValidateArgs returned, never a token slice: only a
// successful judgment of the arguments against the leaves the command's YANG
// declares builds one, so no route can run a data handler on tokens nobody
// judged. Both routes that run one call the validator first: ServeLocal, and
// InvokeLocal for the plain local handler RegisterLocalData builds.
//
// A LocalHandler prints and returns an exit code, which is why 38
// commands reached no pipe layer on any surface: by the time RunCommand had a
// result there was nothing left but an int, and `ze cli -c "show env list |
// json"` answered `unknown command` because the daemon serves no such method.
// A data handler returns the payload, and the caller renders it.
//
// The value MUST be structured data a JSON encoder can take: a map, a slice, or
// a struct. It MUST NOT be text a renderer already formatted, for the reason
// ai/rules/cli.md gives for every other handler: `| json`, `| yaml` and
// `| table` are three renderings of ONE payload.
//
// A handler MUST NOT write to the process's stdout or stderr, and neither may
// any helper it calls. Everything it has to say comes back in its LocalAnswer,
// and the route that called it decides where that goes: the local routes print
// it, and a route that serves the command for a remote caller hands it back to
// that caller. A handler that wrote its own refusal to stderr put that refusal
// on the daemon's stderr when the daemon ran it, and the caller got an empty
// failure.
type LocalDataHandler func(args ValidatedArgs) LocalAnswer

// LocalAnswer is everything a local-data handler has to say.
//
// The three fields are INDEPENDENT. Payload holds a structured answer to
// render, Code says what the process exits with, and a command MAY have both:
// `show config validation` answers the diagnostics of a config it rejects and
// exits 1. Diagnostic is text for the operator, rendered by the local routes
// verbatim on stderr, before the payload on stdout.
//
// A completed check MAY report its verdict in Diagnostic without a Payload:
// `ze config fmt --check` exits 1 with "<path> needs formatting" after it has
// successfully compared the source. That is an answer, not a refusal to check.
// Neither a nonzero Code nor a nil Payload alone makes a result a refusal.
// A handler that cannot answer uses LocalRefusal with its operator error in
// Diagnostic. A Diagnostic beside a payload is a warning about the answer,
// such as parse warnings for a config `show config dump` still resolved.
// Diagnostic holds whole lines, each ending in a newline, exactly as the
// operator reads them.
type LocalAnswer struct {
	Payload    any
	Code       int
	Diagnostic string
}

// LocalRefusal records a handler's inability to answer: no payload, the exit
// code, and the operator error with its recovery action. A completed check's
// negative verdict uses LocalAnswer directly; it was able to answer.
func LocalRefusal(code int, refusal *opererr.Error) LocalAnswer {
	return LocalAnswer{Code: code, Diagnostic: LocalErrorLine(refusal)}
}

// LocalUsage returns a usage page or a parser diagnostic verbatim. A help
// request can succeed while a syntax error exits with a nonzero code.
func LocalUsage(code int, diagnostic string) LocalAnswer {
	return LocalAnswer{Code: code, Diagnostic: diagnostic}
}

// LocalErrorLine is one refusal line in the shape every local-data handler
// writes: "error: <reason>" and a newline.
func LocalErrorLine(err error) string {
	var tb textbuf.Buffer
	return tb.Str("error: ").Err(err).Byte('\n').String()
}

// writeLocalDiagnostic prints a handler's Diagnostic on stderr, verbatim. It is
// the local routes' half of the contract that a handler writes nothing itself.
func writeLocalDiagnostic(diagnostic string) {
	if diagnostic == "" {
		return
	}
	os.Stderr.WriteString(diagnostic) //nolint:errcheck // CLI diagnostic
}

// localData holds the commands that answer with data in this process. It lives
// here rather than in the registry package because its handler type names
// ValidatedArgs, which only this package can build, and the registry cannot
// import this package. Safe for concurrent use.
var localData = struct {
	sync.RWMutex
	handlers map[string]LocalDataHandler
}{handlers: make(map[string]LocalDataHandler)}

// errLocalDataEmptyPath is the refusal of a data handler registered with no
// command path.
var errLocalDataEmptyPath = errors.New("command.RegisterLocalData: empty path")

// RegisterLocalData registers a command that answers with structured data in
// this process, so its answer reaches the pipe layer.
//
// It ALSO registers a plain local handler (RegisterLocalMeta), built
// from the same data handler, so `ze <verb>` prints exactly what it printed
// before and the two forms of one command cannot drift apart. That drift is
// real: `ze show interface` took the local path and `ze cli -c "show
// interface"` took the daemon's, and only the second honored a pipe.
func RegisterLocalData(path string, handler LocalDataHandler, meta registry.Meta, render func(string, any) int) error {
	if path == "" {
		return errLocalDataEmptyPath
	}
	if handler == nil {
		return fmt.Errorf("command.RegisterLocalData: nil handler for %q", path)
	}
	if render == nil {
		return fmt.Errorf("command.RegisterLocalData: nil renderer for %q", path)
	}
	if err := RegisterLocalMeta(path, plainLocalData(path, handler, render), meta); err != nil {
		return err
	}
	markLocalAnswer(path)
	localData.Lock()
	defer localData.Unlock()
	localData.handlers[path] = handler
	return nil
}

// RegisterLocalAnswer registers the `ze <verb>` form of a command whose
// handler answers data, and no `ze cli -c` form: its answer is about the host
// the caller runs on, so `ze cli -c` asks the daemon, which answers the same
// path from the same producer with a builtin of its own (commands.md, "Local
// commands already served by the daemon under the same path"). The route
// renders the payload as RegisterLocalData's `ze <verb>` form does, through
// the pipe chain the operator typed.
func RegisterLocalAnswer(path string, handler LocalDataHandler, render func(string, any) int) error {
	if handler == nil {
		return fmt.Errorf("command.RegisterLocalAnswer: nil handler for %q", path)
	}
	if render == nil {
		return fmt.Errorf("command.RegisterLocalAnswer: nil renderer for %q", path)
	}
	if err := RegisterLocal(path, plainLocalData(path, handler, render)); err != nil {
		return err
	}
	markLocalAnswer(path)
	return nil
}

// MustRegisterLocalAnswer is RegisterLocalAnswer, panicking on a programming
// defect at init().
func MustRegisterLocalAnswer(path string, handler LocalDataHandler, render func(string, any) int) {
	if err := RegisterLocalAnswer(path, handler, render); err != nil {
		panic("BUG: command.MustRegisterLocalAnswer: " + err.Error())
	}
}

// MustRegisterLocalAnswerMeta is MustRegisterLocalAnswer for a command that
// also carries the help metadata RegisterLocalMeta records (its one-line help
// and its mode), which the help pages and the command catalog list. It panics
// on a programming defect at init().
func MustRegisterLocalAnswerMeta(path string, handler LocalDataHandler, render func(string, any) int, meta registry.Meta) {
	if handler == nil {
		panic("BUG: command.MustRegisterLocalAnswerMeta: nil handler for " + path)
	}
	if render == nil {
		panic("BUG: command.MustRegisterLocalAnswerMeta: nil renderer for " + path)
	}
	if err := RegisterLocalMeta(path, plainLocalData(path, handler, render), meta); err != nil {
		panic("BUG: command.MustRegisterLocalAnswerMeta: " + err.Error())
	}
	markLocalAnswer(path)
}

// plainLocalData builds the `ze <verb>` form of a data command: run the
// handler on the value its route judged, render its payload: through the
// pipe chain the operator typed after the command when there is one, as
// ServeLocal renders it on `ze cli -c`, and through render otherwise.
//
// The arguments are judged before this runs, by InvokeLocal on every route
// that serves a local handler, as ServeLocal judges them on the `ze cli -c`
// route. This route once ran the handler on raw words, so `ze show env get`
// with a 129-character key reached it although the leaf declares 1..128.
func plainLocalData(path string, handler LocalDataHandler, render func(string, any) int) LocalHandler {
	return func(validated ValidatedArgs) int {
		answer := handler(validated.onRoute(RouteLocal))
		if validated.chain == nil {
			return printLocalAnswer(path, answer, render)
		}
		return printChainAnswer(path, validated.chain, answer)
	}
}

// printChainAnswer prints a data handler's answer through the pipe chain the
// operator typed on the `ze <verb>` route: its Diagnostic on stderr, then the
// payload rendered by the residual chain on stdout, or the chain's refusal on
// stderr, and answers the exit code. A failed write of the answer answers 1,
// whatever the handler's code: the answer did not reach the operator whole,
// and WriteAnswer has said so on stderr.
func printChainAnswer(path string, plan *documentPipePlan, answer LocalAnswer) int {
	writeLocalDiagnostic(answer.Diagnostic)
	if answer.Payload == nil {
		return answer.Code
	}
	rendered, code := renderLocalPayload(path, plan, answer)
	if IsPipeError(rendered) {
		// The chain's refusal is the pipe's own operator text, which names its
		// fix; it reaches stderr the way a handler's Diagnostic does.
		writeLocalDiagnostic(rendered + "\n")
		return code
	}
	if err := WriteAnswer(rendered); err != nil {
		return 1
	}
	return code
}

// renderLocalPayload renders a handler's payload through plan's residual
// chain, after checking it against the shape the command declares for the
// operations it was handed, and answers the rendered text and the exit code:
// the handler's own, or 1 with a pipe error (IsPipeError) as the text when the
// payload, its shape or the chain refused. Both local routes that hold a
// typed chain render through here (ServeLocalWithOptions, printChainAnswer).
func renderLocalPayload(path string, plan *documentPipePlan, answer LocalAnswer) (string, int) {
	encoded, err := json.Marshal(answer.Payload)
	if err != nil {
		var tb textbuf.Buffer
		return pipeError(tb.Str("the answer could not be encoded: ").Str(err.Error()).String()), 1
	}
	outcome := AnswerDone
	if answer.Code != 0 {
		outcome = AnswerFailed
	}
	if shapeErr := CheckOverrideAnswer(path, plan.declared, outcome, string(encoded)); shapeErr != nil {
		return pipeError(shapeErr.Error()), 1
	}
	rendered, failure := applyPipesStyled(string(encoded), plan.ops, plan.meta, plan.style)
	if failure != "" {
		return pipeError(failure), 1
	}
	return rendered, answer.Code
}

// PrintLocalAnswer prints a local-data answer the way the `ze <verb>` route
// does: its Diagnostic on stderr, then its payload through RenderLocalAnswer,
// and answers the exit code. An owner's own root spelling of a command (`ze
// config cat`) prints through here, so the two spellings cannot drift apart.
func PrintLocalAnswer(path string, answer LocalAnswer) int {
	return printLocalAnswer(path, answer, RenderLocalAnswer)
}

// PrintLocalAnswerWith is PrintLocalAnswer for a command registered with its
// own render func: the owner's own entry point (`doctor.Run`) prints through
// the drawing its registration declares, so the two cannot drift apart.
func PrintLocalAnswerWith(path string, answer LocalAnswer, render func(string, any) int) int {
	return printLocalAnswer(path, answer, render)
}

func printLocalAnswer(path string, answer LocalAnswer, render func(string, any) int) int {
	// A nonzero code with a payload is an ANSWER the command exits nonzero
	// on, not an error with nothing to say: `show config validation` renders
	// the diagnostics of a config it rejects and exits 1. The renderer's own
	// failure wins, because then nothing was printed.
	writeLocalDiagnostic(answer.Diagnostic)
	if answer.Payload == nil {
		return answer.Code
	}
	if renderCode := render(path, answer.Payload); renderCode != 0 {
		return renderCode
	}
	return answer.Code
}

// MustRegisterLocalData is RegisterLocalData, and panics rather than letting a
// command register half.
func MustRegisterLocalData(path string, handler LocalDataHandler, meta registry.Meta, render func(string, any) int) {
	err := RegisterLocalData(path, handler, meta, render)
	if err == nil {
		return
	}
	// The detail goes to stderr and the panic value is a literal. A registration
	// failure is a programming error at init, so the process must stop, and the
	// error already names the path that could not register.
	writeLocalRefusal(path, err)
	panic("BUG: command.MustRegisterLocalData")
}

// DeclaredCommandSource reports whether path is a declared command node in the
// YANG command tree (carrying a ze:command wire method). LookupLocalData checks
// it so a local-data handler registered on a parent path (such as `show fleet`)
// does not shadow declared daemon-only child commands (`show fleet devices`,
// `show fleet alarm`, etc.), matching LookupLocal's child-command guard.
type DeclaredCommandSource func(path string) (bool, error)

var declaredCommandSource DeclaredCommandSource

// RegisterDeclaredCommandSource installs the source LookupLocalData consults
// when trailing words follow a matched local-data prefix. Called from init();
// not safe for concurrent use with any route.
func RegisterDeclaredCommandSource(source DeclaredCommandSource) {
	declaredCommandSource = source
}

// longestLocalDataPrefix returns the data handler registered at the longest
// prefix of words and how many words that prefix consumed.
func longestLocalDataPrefix(words []string) (LocalDataHandler, int) {
	localData.RLock()
	defer localData.RUnlock()
	for i := len(words); i > 0; i-- {
		path := textbuf.Join(words[:i], " ")
		if handler, ok := localData.handlers[path]; ok {
			if !invocationMatchesPathPrefix(words[:i], path) {
				continue
			}
			return handler, i
		}
	}
	return nil, 0
}

// LookupLocalData answers the data handler for a command path, by longest
// registered prefix, with the words that follow it as its arguments. The
// caller MUST judge those arguments (ValidateModelArgs, with the registered
// path) and MUST invoke the handler only with the value that judgment
// returned.
//
// As in LookupLocal, a match is refused when trailing words reach a declared
// command further down the YANG command tree, so a local-data handler on a
// parent subject (`show fleet`) never shadows daemon-only child commands
// (`show fleet devices`, `show fleet alarm`, `show fleet audit`).
func LookupLocalData(words []string) (LocalDataHandler, []string) {
	handler, matched := longestLocalDataPrefix(words)
	if handler == nil {
		return nil, nil
	}
	// Evaluated outside localData.RLock to avoid lock ordering against schema
	// loading.
	if matched < len(words) && declaredCommandSource != nil {
		for i := matched + 1; i <= len(words); i++ {
			isDeclared, err := declaredCommandSource(textbuf.Join(words[:i], " "))
			if err != nil {
				// refuse-by-default: guards ServeLocal -- when the command model cannot be read, do not shadow a potential declared child command
				return nil, nil
			}
			if isDeclared {
				return nil, nil
			}
		}
	}
	return handler, words[matched:]
}

// AddLocalDataForTest registers handler under path for one test and answers
// the function that takes it out again, putting back whatever path held
// before. The caller MUST run the returned function when its test ends,
// normally through t.Cleanup, so the handler never reaches another test of
// the binary. Only LookupLocalData sees it: no plain local handler, metadata
// or listing entry is registered, so help, ListLocal and the startup checks
// that read them never meet the path. Safe for concurrent use.
func AddLocalDataForTest(path string, handler LocalDataHandler) (restore func()) {
	localData.Lock()
	defer localData.Unlock()
	previous, held := localData.handlers[path]
	localData.handlers[path] = handler
	return func() {
		localData.Lock()
		defer localData.Unlock()
		if held {
			localData.handlers[path] = previous
			return
		}
		delete(localData.handlers, path)
	}
}

// ResetLocalDataForTest clears every registered data handler.
func ResetLocalDataForTest() {
	localData.Lock()
	defer localData.Unlock()
	localData.handlers = make(map[string]LocalDataHandler)
}

// stdoutWidthHook supplies live stdout terminal width for local-data rendering
// without adding a golang.org/x/term dependency to this package. Safe for
// concurrent use.
var stdoutWidthHook = struct {
	sync.RWMutex
	fn func() int
}{}

// RegisterStdoutWidthFunc installs a callback that returns the width in columns
// of the screen stdout reaches (or 0 when there is none). Passing nil clears
// the callback and restores the default unbounded (0) width. Safe for
// concurrent use.
func RegisterStdoutWidthFunc(fn func() int) {
	stdoutWidthHook.Lock()
	stdoutWidthHook.fn = fn
	stdoutWidthHook.Unlock()
}

func currentStdoutWidth() (int, bool) {
	stdoutWidthHook.RLock()
	fn := stdoutWidthHook.fn
	stdoutWidthHook.RUnlock()
	if fn == nil {
		return 0, false
	}
	width := fn()
	if width <= 0 {
		return 0, false
	}
	return width, true
}

// ServeLocal answers a command in this process when a local data handler covers
// it, rendering the answer through the pipe chain the operator typed.
//
// served is false when no local data handler covers the command, and the caller
// then dispatches as it did before. Nothing about this changes which command
// wins: a path with no data handler is untouched.
//
// The chain is expanded LOCALLY, so `| save` is allowed: this is the operator's
// own process writing as the operator.
func ServeLocal(input, sessionFormat string) (answer string, code int, served bool) {
	return ServeLocalWithOptions(input, sessionFormat, RenderOptions{})
}

// ServeLocalWithOptions is ServeLocal with explicit human-rendering options
// (terminal width, nesting depth, and table orientation).
func ServeLocalWithOptions(input, sessionFormat string, opts RenderOptions) (answer string, code int, served bool) {
	// The line is read as every route reads it (CanonicalLine): a view word or
	// a default-selector value typed after the command is its pipe stage here
	// too, so the handler and the residual chain see what the daemon would.
	canonical, canonicalErr := CanonicalLine(input)
	// refuse-by-default: guards writeLocalRefusal -- the line's refusal is written to stderr and exit code 1 reports failure
	if canonicalErr != nil {
		path, _ := ReadCommandPart(input)
		if handler, _ := LookupLocalData(strings.Fields(path)); handler == nil {
			return "", 0, false
		}
		// The line's own refusal (a word the command's grammar does not take,
		// a view word inside a longer line) is the refusal the daemon
		// dispatcher answers for the same line, so it reaches the operator in
		// the same words and on the channel every local refusal uses: the
		// "error:" line on stderr. A pipe error marks a chain that failed over
		// an answer, and no answer exists here.
		writeLocalRefusal(path, canonicalErr)
		return "", 1, true
	}
	input = canonical
	words, _, scanErr := ScanExecution(input)
	if scanErr != nil {
		// A malformed invocation still belongs to its registered local prefix.
		// Raw words are used only to attribute this refusal, never as values
		// passed to argument validation or a producer.
		path, _ := ReadCommandPart(input)
		handler, _ := LookupLocalData(strings.Fields(path))
		if handler == nil {
			return "", 0, false
		}
		return pipeError(scanErr.Error()), 1, true
	}
	handler, args := LookupLocalData(words)
	if handler == nil {
		return "", 0, false
	}
	path := strings.Join(words[:len(words)-len(args)], " ")
	// A flag the path does not declare is refused by name before anything
	// else is judged or run (RefuseUndeclaredFlags), so no handler refuses
	// one itself: every undeclared flag gets the path's help as its fix.
	if refusal := RefuseUndeclaredFlags(path, args); refusal != nil {
		writeLocalRefusal(path, refusal)
		return "", 1, true
	}
	// The chain is validated against the command's DECLARED shape before source
	// work starts, so a command that says it holds one document refuses a row
	// operator here rather than answering something the published catalog says
	// it does not support.
	//
	// The same partition every route runs splits the chain: the operations the
	// command declares reach its handler in the declared list, and the residual
	// chain renders the answer here (partitionPipeChain). input is already the
	// canonical line, so it is not judged again.
	plan, problem := prepareCanonicalDocumentPipes(input, sessionFormat, true, opts)
	if problem != "" {
		return pipeError(problem), 1, true
	}

	// The arguments are judged against the leaves the command's YANG declares,
	// by the validator the daemon dispatcher calls, before the handler runs.
	// This route once called no validator at all, so a declared length,
	// pattern or range constrained nothing here: `show env get` with a
	// 129-character name reached the handler although the leaf says 1..128.
	//
	// The route writes the argument refusal on the same channel as the
	// handler's diagnostic, adding the command's help hint when needed.
	validated, argErr := validateLocalArgs(words, args)
	// refuse-by-default: guards writeLocalRefusal -- the route writes the argument error to stderr and exits 1 before the handler runs
	if argErr != nil {
		writeLocalRefusal(path, argErr)
		return "", 1, true
	}

	// The PAYLOAD decides whether there is an answer to render, and the CODE
	// decides what the process exits with. They are independent: `validate
	// config` answers the diagnostics of a config it rejects and exits 1, so a
	// handler that returns both MUST have both honored. A handler with nothing
	// to say returns a nil payload and its reason as the diagnostic, which
	// this local route prints on stderr where the operator always read it.
	result := handler(validated.WithPipeOperations(plan.declared).onRoute(RouteLocal))
	writeLocalDiagnostic(result.Diagnostic)
	if result.Payload == nil {
		return "", result.Code, true
	}
	rendered, code := renderLocalPayload(path, &plan, result)
	return rendered, code, true
}

// LocalLine is a line typed into THIS process, read once by the partition
// every route runs (prepareDocumentPipes, as ServeLocal reads its line): the
// operations its command declares, which the route hands to its handler, and
// the residual chain, which renders the handler's answer here, `| save`
// included. Read-only after ReadLocalLine returns it.
type LocalLine struct {
	plan documentPipePlan
}

// ReadLocalLine reads input for a route that answers it in this process with
// a handler of its own (`le <tool>`), or answers the refusal of its chain.
// sessionFormat is the caller's format override; pass "" for none.
func ReadLocalLine(input, sessionFormat string) (LocalLine, string) {
	plan, problem := prepareDocumentPipes(input, sessionFormat, true)
	if problem != "" {
		return LocalLine{}, problem
	}
	return LocalLine{plan: plan}, ""
}

// DeclaredOperations answers a copy of the operations the command declares,
// in chain order. The route MUST attach them to the value its handler receives
// (ValidatedArgs.WithPipeOperations), and MUST NOT add them to its arguments.
func (l *LocalLine) DeclaredOperations() []PipeOperation {
	return append([]PipeOperation(nil), l.plan.declared...)
}

// Render runs the residual chain over a handler's encoded answer, or answers
// the chain's refusal as a pipe error (IsPipeError, IsSaveWriteFailure), as the
// formatter ProcessPipesDefaultFormatLocal answers does.
func (l *LocalLine) Render(rawJSON string) string {
	rendered, failure := applyPipesStyled(rawJSON, l.plan.ops, l.plan.meta, l.plan.style)
	if failure != "" {
		return pipeError(failure)
	}
	return rendered
}

// ArgDefSource answers the argument definitions the YANG model declares for a
// command path, nil when the path declares none, or an error naming why the
// model could not answer.
type ArgDefSource func(path string) ([]ArgDef, error)

// argDefSource is the model's answer for the local route. The YANG package
// registers it (config/yang register.go), because that package already imports
// this one and so this one cannot import it.
var argDefSource ArgDefSource

// RegisterArgDefSource installs the source every route outside the daemon
// dispatcher reads argument definitions from (ValidateModelArgs), which the
// `ze <verb>` routes reach through InvokeLocal and the offline-fallback route
// through ServeOfflineDataWithOptions. One call covers every route, so none can be
// left unvalidated. Called from init();
// not safe for concurrent use with any route.
func RegisterArgDefSource(source ArgDefSource) {
	argDefSource = source
}

// ReplaceArgDefSourceForTest installs source and answers the source it
// replaced, which the test MUST reinstall the same way when it ends. It lets a
// test of another package judge a command whose definitions the model does not
// declare. Not safe for concurrent use with any route.
func ReplaceArgDefSourceForTest(source ArgDefSource) ArgDefSource {
	replaced := argDefSource
	argDefSource = source
	return replaced
}

// ReplaceDeclaredCommandSourceForTest installs source and answers the source
// it replaced, which the test MUST reinstall the same way when it ends. It lets
// a test of another package declare a command node the model does not hold.
// Not safe for concurrent use with any route.
func ReplaceDeclaredCommandSourceForTest(source DeclaredCommandSource) DeclaredCommandSource {
	replaced := declaredCommandSource
	declaredCommandSource = source
	return replaced
}

// validateLocalArgs judges the arguments of a local-data command.
//
// words is the command as typed and args the tail LookupLocalData left after
// the registered path, so the path is the words before that tail.
func validateLocalArgs(words, args []string) (ValidatedArgs, error) {
	return ValidateModelArgs(strings.Join(words[:len(words)-len(args)], " "), args, nil)
}

// MatchModelPath matches tokens against the registered command path key using
// the seeded YANG argument definitions, returning the trailing argument words
// and any values bound inside the path (such as anchored container leaves).
func MatchModelPath(tokens []string, key string) (args []string, preMatched map[string]string, ok bool) {
	var defs []ArgDef
	if argDefSource != nil {
		defs, _ = argDefSource(modelPath(key))
	}
	return MatchInvocationPath(tokens, key, defs)
}

// ValidateModelArgs judges args against the leaves and the modifier groups the
// model declares for the command path, as ValidateCommandArgs does, and is how
// every route that holds no definitions of its own validates: the local
// routes, SSH streaming, the RPC wrapper and plugin forwarding. preMatched is
// ValidateArgs's: the values a route already bound by keyword or selector, or
// nil.
//
// A path the model declares nothing for is validated against no definitions:
// a word after it that names no view of it is refused as a leftover word
// (judgeTail), never passed through. A process with no source registered refuses
// rather than skipping the check, because a skipped check and a passed one
// look the same to the operator.
//
// A local command at an offline root is judged by the leaves of the YANG path
// its registration declares as its daemon form (modelPath), since no node can
// sit at the root itself.
//
// A line refused with an *ArgumentFaults (several faults, one value its leaf
// refuses, or one missing mandatory argument) is restated as every route restates it
// (ArgumentFaults.RestatedForLine), with path as the command the operator
// types, so a line missing only arguments, or holding a refused value, is
// given the whole command as its fix here as on the daemon dispatcher.
func ValidateModelArgs(path string, args []string, preMatched map[string]string) (ValidatedArgs, error) {
	return validateModelArgsAs(path, path, args, preMatched)
}

// validateModelArgsAs is ValidateModelArgs for a route whose operator types
// the command as invocation, which may differ from its registered path (the
// `ze <verb>` routes prefix `ze`).
func validateModelArgsAs(invocation, path string, args []string, preMatched map[string]string) (ValidatedArgs, error) {
	if argDefSource == nil {
		return ValidatedArgs{}, errNoArgDefSource
	}
	defs, err := argDefSource(modelPath(path))
	if err != nil {
		return ValidatedArgs{}, fmt.Errorf("argument definitions of %q: %w", path, err)
	}
	// The words after the command are judged before any argument is bound, by
	// the judgment every line reader runs (judgeTail): a lone view word becomes
	// the operation the handler receives in its declared list, a pipe
	// operation inside a longer line is refused with the pipe form as its fix,
	// and the words left over after the command's grammar are rewritten into
	// its default selector's stage or refused. The fix starts at the path: a
	// route here binds any selector out of band (preMatched), so no value sits
	// inside it, and the `ze <verb>` prefix of invocation would put the pipe in
	// the operator's shell. The words of the command's modifier groups are
	// claimed as on the dispatcher's route, so a group's keyword and its value
	// stay arguments for the handler that parses them.
	groups, err := tailModifierClaims(path)
	if err != nil {
		return ValidatedArgs{}, err
	}
	judged, err := judgeTail(path, strings.Fields(path), args, defs, groups, tailLeaves{})
	if err != nil {
		return ValidatedArgs{}, err
	}
	operations, err := modelRouteOperations(path, judged.stages)
	if err != nil {
		return ValidatedArgs{}, err
	}
	// The same claims bind the words of each group to its leaves, so the
	// handler reads a group's leaf with ValidatedArgs.Value, as on the
	// dispatcher's route (ValidateCommandArgs).
	validated, err := validateArgs(path, judged.kept, defs, groups, preMatched)
	faults, listed := errors.AsType[*ArgumentFaults](err)
	if !listed {
		if err == nil && len(operations) > 0 {
			validated = validated.WithPipeOperations(operations)
		}
		return validated, err
	}
	head, written := modelLineHead(invocation, defs, preMatched)
	if !written {
		return validated, err
	}
	return validated, faults.RestatedForLine(nil, invocation, head, judged.kept, "", "")
}

// modelRouteOperations answers the pipe stages judgeTail made of a tail as the
// declared operations a handler receives. The model route holds no pipe chain
// to run, so a stage that is not one of the command's own operations (a pipe
// alias, `| first` on a command that does not run it) is refused with the
// pipe form, which a route that reads the whole line runs.
func modelRouteOperations(path string, stages [][]string) ([]PipeOperation, error) {
	if len(stages) == 0 {
		return nil, nil
	}
	declared, _ := lookupPipeFilters(path)
	operations := make([]PipeOperation, 0, len(stages))
	for _, stage := range stages {
		filter, owned := declared.byName[stage[0]]
		if !owned {
			var problem, why, fix textbuf.Buffer
			problem.Str(stage[0]).Str(" runs as a pipe of ").Str(path).Str(", not as an argument")
			why.Str("this route hands ").Str(path).Str(" only the pipe operations it runs itself")
			fix.Str(path)
			writePipeStage(&fix, stage)
			return nil, opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
		}
		args := argumentWords(stage)
		if msg := validateDeclaredArgument(filter, args); msg != "" {
			return nil, errors.New(msg)
		}
		operations = append(operations, PipeOperation{Name: filter.Name, Args: args})
	}
	return operations, nil
}

// modelLineHead writes the command as typed on a model route, then each value
// the route bound out of band (preMatched) by its keyword, in definition
// order, since the operator who types the line must type those too. A bound
// value whose leaf the model does not declare is not part of the line the
// model judges, so it is not written. written is false when a bound leaf takes
// the rest of the line: its words would swallow every word written after it,
// so no whole command can be written and the refusal keeps the general fix.
func modelLineHead(invocation string, defs []ArgDef, preMatched map[string]string) (head string, written bool) {
	var tb textbuf.Buffer
	tb.Str(invocation)
	for i := range defs {
		value, bound := preMatched[defs[i].name]
		if !bound {
			continue
		}
		if defs[i].rest {
			return "", false
		}
		tb.Byte(' ').Str(defs[i].name)
		if defs[i].kind == ArgFlag {
			continue
		}
		tb.Byte(' ')
		WriteInvocationValue(&tb, value)
	}
	return tb.String(), true
}

// errNoArgDefSource is the refusal of a process that registered no argument
// definition source.
var errNoArgDefSource = errors.New("argument definitions are not loaded in this process")

// writeLocalRefusal writes an argument refusal to stderr, where the local
// routes print a local-data handler's own refusals, so the operator reads both
// on one channel.
//
// invocation is the command as the operator types it on the calling route,
// without its arguments. A missing mandatory argument is followed by the help
// request for that command, because the refusal names only the leaves the line
// left out and the help page names every argument the command takes: that page
// is the fix. A line missing several leaves gets the hint once.
func writeLocalRefusal(invocation string, err error) {
	os.Stderr.WriteString(localRefusal(invocation, err)) //nolint:errcheck // CLI diagnostic
}

// ArgumentRefusal adds the command's help request to a missing-argument
// refusal. Every route uses the same operator text, while the wrapped cause
// remains available to errors.As. invocation is the command as the operator
// types it, without arguments; err MUST be non-nil.
func ArgumentRefusal(invocation string, err error) error {
	if _, missing := errors.AsType[*MissingArgumentError](err); missing {
		return fmt.Errorf("%w\nhint: run '%s help' to see the arguments it takes", err, invocation)
	}
	return err
}

// localRefusal is the text writeLocalRefusal writes, one line per statement.
func localRefusal(invocation string, err error) string {
	return LocalErrorLine(ArgumentRefusal(invocation, err))
}

// HasLocalData reports whether a command is served in this process, which is
// what the published catalog reads to say the command reaches the pipe layer.
func HasLocalData(path string) bool {
	handler, _ := LookupLocalData(strings.Fields(path))
	return handler != nil
}

// RenderLocalAnswer prints a local command's answer in the configured default
// format and answers the exit code.
//
// It is what a data handler's `ze <verb>` form uses, so the two forms of one
// command render through the same code and cannot drift apart.
//
// A Blob is printed as its bytes, unchanged: no format is applied and no
// newline is added, because the bytes are the answer (a stored file, a
// formatted config) and a shell redirect of this route must reproduce them.
//
// A failed write of the answer or of a Blob is reported on stderr and answers
// 1, so a closed pipe or a full disk under `> file` never reads as a whole
// answer.
func RenderLocalAnswer(path string, payload any) int {
	if blob, isBlob := payload.(Blob); isBlob {
		if _, err := os.Stdout.Write(blob); err != nil {
			reportAnswerWriteFailure(err)
			return 1
		}
		return 0
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return 1
	}
	// The PATH is passed, not a placeholder: the renderers read the column
	// order the command declared, and a placeholder resolves to none, so every
	// column comes out alphabetical.
	var opts RenderOptions
	if width, ok := currentStdoutWidth(); ok {
		opts.Width = width
	}
	_, format, errMsg := ProcessPipesDefaultFormatLocalWithOptions(path, "", opts)
	if errMsg != "" {
		return 1
	}
	rendered := format(string(encoded))
	if IsPipeError(rendered) {
		return 1
	}
	if err := WriteAnswer(rendered); err != nil {
		return 1
	}
	return 0
}

// WriteAnswer prints a rendered answer, ending it with exactly one newline,
// and answers the first write that failed.
//
// Every surface that prints a locally served answer MUST come through here.
// The `ze <verb>` and `ze cli -c` spellings of one command are two call sites
// in two packages, and a tool author is told they answer alike. While the CLI
// client used fmt.Println over the same rendered string, they did not: a table
// rendering already ends in a newline, so that surface added a second one, and
// `wc -l` disagreed by one between two spellings of one command.
//
// A failed write is reported on stderr and returned, never dropped, and every
// caller MUST exit non-zero on it: a closed pipe or a full disk under `> file`
// leaves the answer truncated or lost, and exit 0 would report it whole. An
// empty answer writes nothing and answers nil.
func WriteAnswer(rendered string) error {
	if rendered == "" {
		return nil
	}
	err := writeAnswerText(rendered)
	if err != nil {
		reportAnswerWriteFailure(err)
	}
	return err
}

// writeAnswerText writes rendered to stdout, ending it with exactly one
// newline, and answers the first write that failed.
func writeAnswerText(rendered string) error {
	if _, err := os.Stdout.WriteString(rendered); err != nil {
		return err
	}
	if strings.HasSuffix(rendered, "\n") {
		return nil
	}
	_, err := os.Stdout.WriteString("\n")
	return err
}

// reportAnswerWriteFailure tells the operator on stderr that the answer did
// not reach stdout whole, in the phrase the daemon route of `ze cli -c` uses
// when a failed command's output could not be completed, so a silent exit 1
// never leaves them guessing.
func reportAnswerWriteFailure(err error) {
	var tb textbuf.Buffer
	tb.Str("error: command output could not be completed: ").Err(err).Byte('\n')
	os.Stderr.Write(tb.Bytes()) //nolint:errcheck // best-effort diagnostic: stdout already failed
}
