// Design: docs/architecture/core-design.md -- le's registration adapter
// Detail: dispatch.go -- the loop that runs the commands registered here
// Detail: group.go -- the five groups a registration names, and their order
//
// Package leroot is how an le tool joins the shared command engine. It declares
// no registry, grammar, or operator of its own. Each tool registers structured
// data at its full `le <tool>` path in the command registry.
//
// Run preserves the tool verdict while it renders the payload. This differs
// from the general local-data shortcut, which returns before rendering a
// payload when the handler reports a nonzero code.
package leroot

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// Answer is what an le tool implements. The payload MUST be structured data a
// JSON encoder can take: a map, a slice, or a struct. It MUST NOT be text a
// renderer already formatted, because the caller chooses the rendering.
//
// The code is the tool's verdict and it reaches the process exit status
// unchanged. A gate that fails with 3 exits 3.
type Answer func(args []string) (payload any, code int)

// Prose is a payload that has a rendering of its own for a person to read.
//
// A tool whose answer is a REPORT has one: a severity list grouped by check,
// colored, with a summary line, is what its reader expects and what the gate
// printed before it was a command. The engine renders rows as a table, which is
// the right answer for an inventory and the wrong one for a report, so a
// payload that knows better says so by implementing this.
//
// It is the DEFAULT rendering and nothing more. `| json`, `| yaml`, `| table`
// and every data operator go to the engine exactly as they do for a payload
// that implements nothing, because the operator who typed one has chosen the
// rendering. The payload stays structured either way: Text is a second reading
// of the same data, never a substitute for it, and a tool that answers finished
// text instead of a payload has broken ai/rules/cli.md rather than satisfied it.
//
// The precedent is pluginserver.RegisterMonitorEventFormatter, which gives ze's
// monitor commands a compact default in place of the table.
type Prose interface {
	// Text renders the whole answer, ending in a newline. It is called only
	// when the operator typed no pipe chain.
	Text() string
}

const pathPrefix = "le "

// pipeWord separates a tool's own arguments from the operator chain. Dispatch
// and splitChain both need to know where the command ends, so the word is
// spelled once: two readers of one contract cannot drift apart, and a second
// place that decides where a chain begins is how a lookup and a split come to
// disagree.
const pipeWord = "|"

// Owned answers every le command name from the shared local-data registry.
func Owned() []string {
	commands := command.ListLocal()
	owned := make([]string, 0, len(commands))
	for _, entry := range commands {
		if name, ok := strings.CutPrefix(entry.Path, pathPrefix); ok {
			owned = append(owned, name)
		}
	}
	return owned
}

// Owns reports whether le registered name at its canonical local-data path.
func Owns(name string) bool {
	return command.HasLocal(CommandPath(name))
}

// Register wires one tool into the shared registry at `le <name>`.
//
// group says what the tool is for, and help renders the commands under it
// (group.go). It is a parameter rather than a field of Meta, so a new tool
// that names no group does not compile.
//
// Meta MUST carry a Description, a Mode, and a Section. A registration missing
// one is a programming error at init, so it panics instead of publishing blank
// help.
func Register(name string, group Group, answer Answer, meta registry.Meta) {
	if answer == nil {
		panic("BUG: leroot.Register: nil answer; see the init frame above for the tool")
	}
	if !KnownGroup(group) {
		panic("BUG: leroot.Register: unknown group; see group.go for the five le renders")
	}
	if meta.ShortHelp == "" || meta.Mode == "" || meta.Section == "" {
		panic("BUG: leroot.Register: Meta needs Description, Mode and Section")
	}
	setGroup(name, group)
	command.MustRegisterLocalData(
		CommandPath(name),
		toolHandler(answer),
		meta,
		command.RenderLocalAnswer,
	)
}

// toolHandler is the shared-registry form of an le tool: the tool reads the
// judged tokens. An le tool parses its own words, so its Answer keeps the
// token slice, and every route that runs the registered handler has judged
// them first: ServeLocal, the plain local handler, and Run.
func toolHandler(answer Answer) command.LocalDataHandler {
	return func(args command.ValidatedArgs) command.LocalAnswer {
		payload, code := answer(args.Tokens())
		return command.LocalAnswer{Payload: payload, Code: code}
	}
}

// RegisterActions records the action table one area declared, so the dispatcher
// can publish that area's grammar and render it WITHOUT calling the area's
// handler. `le test stress-repro run suite --help` started a multi-hour burn because
// the only surface holding the grammar was the handler itself.
//
// It is a second call beside Register rather than a fifth argument to it,
// because an area's init may run either call first. The table is not optional:
// Dispatch and Tree refuse to start while any registered area holds none
// (requireEveryAreaHasATable).
func RegisterActions(name string, actions func() leaction.List) {
	if actions == nil {
		panic("BUG: leroot.RegisterActions: nil actions; see the init frame above for the tool")
	}
	setActions(name, actions)
}

// registrationsChecked runs the startup checks once per process, on the first
// Dispatch or Tree: every init has run by then, so a table or a namespace
// summary registered after its area's Register call is seen. Safe for
// concurrent use.
var registrationsChecked sync.Once

// checkRegistrations stops le before its first answer when an area registered
// no action table and no pass-through declaration, a namespace registered
// no summary (requireEveryNamespaceHasASummary), an area, action, keyword
// or declared value carries no text (requireEveryItemHasText), or a slot
// declaration sits on something light (requireSlotDeclarationsAreHeavy). MUST run after
// every init, which the first Dispatch or Tree guarantees.
func checkRegistrations() {
	registrationsChecked.Do(func() {
		owned := Owned()
		requireEveryAreaHasATable(owned)
		requireEveryNamespaceHasASummary(owned)
		requireEveryItemHasText(Commands())
		requireNoAICommandShadowsASection(owned)
		requireSlotDeclarationsAreHeavy(owned)
	})
}

// requireEveryAreaHasATable panics naming the first of names that holds no
// action table. Such an area publishes no grammar, so the manifest, help,
// completion and the dispatch guard would each answer for it from nothing:
// a Ze defect only its author can fix, never an operating error.
func requireEveryAreaHasATable(names []string) {
	for _, name := range names {
		if _, declared := ActionsOf(name); declared {
			continue
		}
		panic("BUG: le area \"" + name + "\" registers no action table: call leroot.RegisterActions(\"" +
			name + "\", Actions), or leroot.RegisterForwarding for an area whose words are another program's, " +
			"from the area's register.go")
	}
}

// actionEntry caches one area's action table after its first read so repeated
// callers (startup checks, tree builds, help, completion) do not rebuild every
// area's table on each lookup. setActions installs a fresh entry on
// re-registration, so tests that replace an area see the new table.
type actionEntry struct {
	provider func() leaction.List
	once     sync.Once
	list     leaction.List
}

// actionTables holds the action table of every area that declared one.
// Registration runs in init() and every read happens after it, but help runs on
// any goroutine, so the map is guarded. Safe for concurrent use.
var actionTables struct {
	sync.RWMutex
	byName map[string]*actionEntry
}

// ActionsOf answers the action table an area registered, and whether it
// registered one. An area that hand-rolls its own dispatch answers false, which
// a caller tells apart from an area whose table is empty.
//
// The manifest renders it, the help guard reads one action's grammar out of it,
// and the composition root asks it of every registered area, so the question
// "what did this area publish" is answered in one place.
//
// The first read also records each verb of the table as a command path of the
// shared engine (recordActionPaths), before any reader holds the table, so Run
// never reads a line whose verb the engine does not know.
func ActionsOf(name string) (leaction.List, bool) {
	actionTables.RLock()
	entry, declared := actionTables.byName[name]
	actionTables.RUnlock()
	if !declared {
		return leaction.List{}, false
	}
	entry.once.Do(func() {
		entry.list = entry.provider()
		recordActionPaths(name, entry.list)
	})
	return entry.list, true
}

// recordActionPaths records `le <name> <verb>` for every verb of an area's
// action table in the engine's command paths (command.RegisterCommandPath).
// Run puts the verb on the line it reads (runWithStartup), and the engine
// judges every word typed after a command against what that command declares:
// a verb it did not know as part of the command would be a leftover word and
// the line refused. Recorded, the verb is part of the command the line names,
// so the line holds no word after it. The action's own words never join that
// line: they stay argv, judged by the table's parser.
//
// The table is the one declaration of an area's verbs, so they are recorded
// from it, when it is first read, after every init. A verb named like a view
// of its area (a pipe operation or a pipe alias) is a Ze defect only the area's
// author can fix, so it panics, as the other registration checks do.
func recordActionPaths(name string, list leaction.List) {
	for i := range list.Actions {
		verb := list.Actions[i].Verb
		// refuse-by-default: guards runWithStartup -- an area's sole verbless action puts no verb on the line, so it has no path beyond the area's own.
		if verb == "" {
			continue
		}
		var tb textbuf.Buffer
		path := tb.Str(pathPrefix).Str(name).Byte(' ').Str(verb).String()
		if err := command.RegisterCommandPath(path); err != nil {
			panic("BUG: leroot: le " + name + " declares action " + verb + " named like a view of the area: " + err.Error())
		}
	}
}

// setActions records one area's action table. RegisterActions calls it after it
// has refused a nil provider, so a call through a nil function never reaches
// the map.
func setActions(name string, actions func() leaction.List) {
	actionTables.Lock()
	defer actionTables.Unlock()
	if actionTables.byName == nil {
		actionTables.byName = make(map[string]*actionEntry, 64)
	}
	actionTables.byName[name] = &actionEntry{provider: actions}
}

// RegisterForwarding records an area whose every word after its name is the
// command line of program, handed over verbatim: `le mrt statistics --help` is
// the MRT analyzer's own `statistics --help`. The area owns no grammar for those
// words, so the table it registers is the pass-through declaration
// (leaction.PassesWords): the manifest publishes `passes-words`, help and the
// derived tree print where the words go, and the dispatcher hands a trailing
// help word to the program rather than answering it with le's page
// (asksForUsage). The program's help is the real help, and its exit code is
// the area's.
//
// It is the area-wide form of a forwarding action row (leaction.Action
// AnswerWords), for an area whose first word is already the program's. A bare
// invocation still reaches the handler, which lists what the program holds.
// program names the program in the words help prints, as "the MRT analyzer".
func RegisterForwarding(name, program string) {
	// Built here so a missing program panics at init, not on the first help.
	leaction.PassesWords(name, program)
	setActions(name, func() leaction.List { return leaction.PassesWords(name, program) })
}

// Forwards reports whether an area registered itself as forwarding its words to
// another program (RegisterForwarding). The answer is read from the table the
// area registered, so the declaration is held once.
func Forwards(name string) bool {
	list, declared := ActionsOf(name)
	if !declared {
		return false
	}
	return list.PassesWords
}

// RegisterAdmitted records an area whose run takes a slot through the job
// registry (internal/le/job) before it works: a test runner that starts ze
// daemons by the dozen. The answer does the admitting. This mark is what a
// reader outside the area consults: HeavyLine (heavy.go) answers heavy for
// every line of the area that runs something, and the pretool hook asks
// HeavyLine for both of its guards, the piped-command refusal and the
// heavy-work check of a subagent's line (internal/le/hookruntime,
// expensiveWords and bashSubagentHeavy). The hook holds no list of names.
//
// An area that runs inside a test, a helper tool, MUST NOT register: the suite
// that started it already holds the slot, and a second wait would queue the
// helper behind its own parent.
func RegisterAdmitted(name string) {
	admittedAreas.Lock()
	defer admittedAreas.Unlock()
	if admittedAreas.byName == nil {
		admittedAreas.byName = make(map[string]bool, 32)
	}
	admittedAreas.byName[name] = true
}

// Admits reports whether an area registered its run as admitted through the
// job registry (RegisterAdmitted).
func Admits(name string) bool {
	admittedAreas.RLock()
	defer admittedAreas.RUnlock()
	return admittedAreas.byName[name]
}

// admittedAreas holds every area that registered as admitted. Registration
// runs in init() and the hook reads it on any goroutine, so the set is guarded.
// Safe for concurrent use.
var admittedAreas struct {
	sync.RWMutex
	byName map[string]bool
}

// RegisterExpensive records an le action whose run a caller judges by its
// whole output, as it judges a test suite: a selftest such as `ai hooks unit`,
// whose last lines are a summary and whose failing rows print before it. The
// mark makes the line heavy, so the dispatcher admits it into one slot like
// any heavy line (SlotOfLine), unless its declaration says it takes none, as
// `ai hooks unit` does (RegisterNoSlot, leaction.Action.NoSlot). HeavyLine (heavy.go) reads the registration
// for a line that resolves to the registered area and names the verb, and
// the pretool hook asks HeavyLine: piping such a line through a filter that
// drops lines is refused (bashLossyPipe), and a subagent's line is handed
// back to the main thread (bashSubagentHeavy). name is the action's whole
// command name, its area and its verb; a name that resolves to no registered
// command is never read. MUST be called from init.
func RegisterExpensive(name string) {
	expensiveActions.Lock()
	defer expensiveActions.Unlock()
	if expensiveActions.byName == nil {
		expensiveActions.byName = make(map[string]bool, 8)
	}
	expensiveActions.byName[name] = true
}

// Expensive reports whether name is the whole command name of an action that
// registered its run as expensive (RegisterExpensive).
func Expensive(name string) bool {
	expensiveActions.RLock()
	defer expensiveActions.RUnlock()
	return expensiveActions.byName[name]
}

// expensiveActions holds every action that registered as expensive.
// Registration runs in init() and the hook reads it on any goroutine, so the
// set is guarded. Safe for concurrent use.
var expensiveActions struct {
	sync.RWMutex
	byName map[string]bool
}

// CommandPath answers the canonical local-data path for one le tool.
func CommandPath(name string) string {
	var tb textbuf.Buffer
	return tb.Str(pathPrefix).Str(name).String()
}

// LookupCommand answers the handler registered for one whole command name.
//
// A name may hold a space once a family is a namespace, so the name is split
// into path words rather than passed as one. Trailing words mean the name is a
// prefix of a registered command rather than a command, and that is not a
// match.
//
// This is the only resolver. Dispatch reaches it from argv through resolve,
// and the verification dispatcher reaches it from a stage Identity here, so no
// second place decides what a registered name means. A lookup and its refusal
// spelled twice is how the two come to disagree.
func LookupCommand(name string) command.LocalDataHandler {
	handler, trailing := command.LookupLocalData(strings.Fields(CommandPath(name)))
	if len(trailing) != 0 {
		return nil
	}
	return handler
}

// RegisterShape declares the answer shape at the same full path as Register.
// RegisterShape's slice holds complete command paths, not path words.
func RegisterShape(name string, shape command.AnswerShape) {
	command.RegisterShape([]string{CommandPath(name)}, shape)
}

// Run is the whole of an le command's behavior: split the operator's pipe
// chain off the tool's own arguments, run the tool, render its payload through
// the chain, and answer the tool's exit code.
//
// out and errOut are parameters so a test drives the same code path the binary
// runs, rather than a copy of it.
func Run(name string, handler command.LocalDataHandler, args []string, out, errOut io.Writer) int {
	return runWithStartup(name, handler, args, out, errOut, nil)
}

// runWithStartup uses the area's own preparation before process startup.
// Ordinary handlers keep their existing startup-before-handler ordering.
func runWithStartup(name string, handler command.LocalDataHandler, args []string, out, errOut io.Writer, startup func()) int {
	toolArgs, pipeStr := splitChain(args)
	actions, declared := ActionsOf(name)

	// The action can declare a different answer from its area. Only a verb
	// in the area's grammar joins the metadata path: argument values stay
	// opaque argv, even when they contain spaces or pipe characters. ActionsOf
	// recorded each such verb as a command path (recordActionPaths), so the
	// line's reading takes it as part of the command, never as a word after it.
	var actionVerb string
	if len(toolArgs) != 0 {
		if declared {
			for i := range actions.Actions {
				if actions.Actions[i].Verb == toolArgs[0] {
					actionVerb = actions.Actions[i].Verb
					break
				}
			}
		}
	}
	path := CommandPath(name)
	input := path
	if actionVerb != "" || pipeStr != "" {
		var tb textbuf.Buffer
		tb.Str(path)
		if actionVerb != "" {
			tb.Byte(' ').Str(actionVerb)
		}
		if pipeStr != "" {
			tb.Str(" | ").Str(pipeStr)
		}
		input = tb.String()
	}

	// The words as typed, before a default verb joins them: what the slot
	// reading judges, as the hook judges the typed line.
	typed := toolArgs
	var prepare func([]string) (leaction.Prepared, int)
	if declared {
		prepare, toolArgs = actions.Preparer(toolArgs)
	}
	if prepare == nil {
		// Ordinary lines retain startup before pipe or argument refusals too.
		start(startup)
	}

	// The line is read once by the partition every route runs: the operations
	// the tool's path declares reach its handler in the declared list, never
	// as argv, and the residual chain renders its answer here.
	line, errMsg := command.ReadLocalLine(input, "")
	if errMsg != "" {
		// textbuf rather than Fprintf: `errOut` is injectable so tests can
		// capture it, which puts it outside c_sprintf_new's os.Stderr
		// exemption. Building the line and printing it satisfies both the
		// check and `performance.md`, and keeps the writer a seam.
		var tb textbuf.Buffer
		fmt.Fprintln(errOut, tb.Str("error: ").Str(errMsg).String()) //nolint:errcheck // CLI output
		return 2
	}
	// An le tool declares no argument definitions: its words are its own
	// grammar, parsed by the tool. They are judged against that empty set, as
	// every route judges a command's arguments against what it declares, so
	// the registered handler is only ever run on a judged value.
	validated, err := command.ValidateArgs(toolArgs, nil, nil)
	if err != nil {
		var tb textbuf.Buffer
		fmt.Fprintln(errOut, tb.Str("error: ").Str(err.Error()).String()) //nolint:errcheck // CLI output
		return 2
	}
	validated = validated.WithPipeOperations(line.DeclaredOperations())
	// The body runs inside the job slot its line takes: immediately before the
	// handler on the ordinary path, and between the preparation and the
	// startup on the prepared one, so a refused preparation holds nothing.
	var answer command.LocalAnswer
	if prepare != nil {
		prepared, code := prepare(toolArgs)
		if code != 0 {
			return code
		}
		admit, commandName, code := centralSlot(name, typed, toolArgs, true, actions, declared, errOut)
		if code != 0 {
			return code
		}
		answer = runInSlot(admit, commandName, name, typed, func() command.LocalAnswer {
			start(startup)
			payload, code := prepared.Answer()
			return command.LocalAnswer{Payload: payload, Code: code}
		})
	} else {
		admit, commandName, code := centralSlot(name, typed, toolArgs, false, actions, declared, errOut)
		if code != 0 {
			return code
		}
		answer = runInSlot(admit, commandName, name, typed, func() command.LocalAnswer { return handler(validated) })
	}
	io.WriteString(errOut, answer.Diagnostic) //nolint:errcheck // CLI output
	payload, code := answer.Payload, answer.Code
	if payload == nil {
		return code
	}

	// A payload that renders itself is rendered by itself when the operator
	// asked for nothing else. See Prose: this is the DEFAULT rendering, and
	// typing any operator hands the answer back to the engine.
	if prose, ok := payload.(Prose); ok && pipeStr == "" {
		text := prose.Text()
		io.WriteString(out, text) //nolint:errcheck // CLI output
		if text != "" && !strings.HasSuffix(text, "\n") {
			io.WriteString(out, "\n") //nolint:errcheck // CLI output
		}
		return code
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		var tb textbuf.Buffer
		message := tb.Str("error: ").Str(name).
			Str(" answered a payload that does not encode: ").Err(err).String()
		fmt.Fprintln(errOut, message) //nolint:errcheck // CLI output
		return 1
	}

	result := line.Render(string(raw))
	// A chain can be refused AFTER the tool has run, when the answer's shape
	// cannot support an operator. The caller then holds a refusal rather than
	// data, so it goes to stderr and the status says so. This is not the
	// flattening AC-8 bans: the tool's verdict is not what failed here.
	// A `| save` whose write failed (a missing directory, a permission, a full
	// disk) was well formed and could not deliver its answer: 3 (D-P5-save).
	// Every other refusal is of what the operator typed: 2 (D-Q8).
	if command.IsSaveWriteFailure(result) {
		fmt.Fprintln(errOut, result) //nolint:errcheck // CLI output
		return 3
	}
	if command.IsPipeError(result) {
		fmt.Fprintln(errOut, result) //nolint:errcheck // CLI output
		return 2
	}

	io.WriteString(out, result) //nolint:errcheck // CLI output
	if result != "" && !strings.HasSuffix(result, "\n") {
		io.WriteString(out, "\n") //nolint:errcheck // CLI output
	}
	return code
}

// splitChain divides argv at the first pipe operator: what precedes it is the
// tool's own arguments, and what follows is the chain the operator typed. The
// bar arrives as its own word because a shell would otherwise consume it, so
// `le doc check links | json` is typed as `le doc check links '|' json`.
func splitChain(args []string) (toolArgs []string, pipeStr string) {
	for i, arg := range args {
		if arg != pipeWord {
			continue
		}
		var tb textbuf.Buffer
		return args[:i:i], tb.Join(args[i+1:], " ").String()
	}
	return args, ""
}
