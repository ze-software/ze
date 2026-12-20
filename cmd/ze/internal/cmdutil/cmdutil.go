// Design: docs/architecture/api/commands.md — shared CLI command utilities
//
// Package cmdutil provides shared logic for unified CLI verb dispatch.
// Verb commands (show, set, del, etc.) use this package for tree walking,
// local handler lookup, validation, flag extraction, and help formatting.
package cmdutil

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/cmd/ze/internal/suggest"
	cli "github.com/ze-software/ze/internal/component/cli/client"
	cmd "github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// matchLocalHandler is a thin adapter over cmd.LookupLocal that
// re-applies the values-as-trailing-args convention used by RunCommand.
//
// cli.IsDeclaredCommand is what lets the lookup refuse a handler registered
// above a declared command (cmd.LookupLocal, the shadow rule). The
// registry cannot answer that itself: it is a leaf package by design and must
// not import the CLI, so the caller that already knows both namespaces supplies
// the answer. The error is the declaration source's (a refused YANG schema),
// and no handler is served with it.
func matchLocalHandler(words, values []string) (cmd.LocalHandler, []string, error) {
	handler, args, err := cmd.LookupLocal(words, cli.IsDeclaredCommand)
	if err != nil {
		return nil, nil, err
	}
	if handler == nil {
		return nil, nil, nil
	}
	return handler, append(args, values...), nil
}

// invokeLocalHandler runs a handler matchLocalHandler answered (route R6).
// InvokeLocal judges every token the handler will see, the argv values
// included, against the leaves the model declares for the matched path, and
// the handler runs on the judged value only. args is matchLocalHandler's answer
// for words and values, so the matched path is the words its tail did not
// take.
//
// chain is the pipe chain the client appends after every argument
// (localInvocation), nil when there is none.
func invokeLocalHandler(handler cmd.LocalHandler, words, values, args, chain []string) int {
	path := strings.Join(words[:len(words)-(len(args)-len(values))], " ")
	return cmd.InvokeLocal(path, handler, slices.Concat(args, chain))
}

// localInvocation answers the local handler for res, the words it was matched
// on, its arguments, and the pipe chain the client appends after them.
//
// A trailing output-format word (res.Format) is the format on the daemon
// route, where the client sends it as `--format`. Local keeps it, so a
// handler registered at a path that itself ends in the word still matches.
// When the matched path does not end in it, the word is no argument of the
// handler: it is taken out of the words and appended as `| <format>`, after
// every argument, so `ze show interface json` renders JSON as `ze show
// interface | json` does, and never reaches the handler as a name.
//
// A chain typed in argv (`ze show skills '|' json`) is cut from the words
// first and appended after every argument as typed, so a lifted value never
// lands inside it, and the format word, which is then the chain's own last
// word, is never appended a second time.
func localInvocation(res Resolution) (handler cmd.LocalHandler, words, args, chain []string, err error) {
	if at := slices.IndexFunc(res.Local, startsChain); at >= 0 {
		words = res.Local[:at:at]
		handler, args, err = matchLocalHandler(words, res.LocalValues)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		return handler, words, args, res.Local[at:], nil
	}
	handler, args, err = matchLocalHandler(res.Local, res.LocalValues)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if res.Format == "" {
		return handler, res.Local, args, nil, nil
	}
	last := len(res.Local) - 1
	if last < 0 {
		return handler, res.Local, args, nil, nil
	}
	if res.Local[last] != res.Format {
		return handler, res.Local, args, nil, nil
	}
	// The matched path ends in the format word when the handler took every
	// word of Local, leaving only the lifted values as arguments.
	if handler != nil && len(args) == len(res.LocalValues) {
		return handler, res.Local, args, nil, nil
	}
	words = res.Local[:last:last]
	handler, args, err = matchLocalHandler(words, res.LocalValues)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if handler == nil {
		return nil, words, args, nil, nil
	}
	return handler, words, args, []string{"|", res.Format}, nil
}

// startsChain reports whether an argv word starts the pipe chain: it begins
// with `|`, as the line scanner reads an unquoted `|` (command.InvokeLocal
// reads the chain from the same word).
func startsChain(word string) bool {
	return strings.HasPrefix(word, "|")
}

// Resolution is what one argv resolves to against one verb's command tree.
//
// Every path field is ABSOLUTE, verb included, because the local-handler
// registry, the offline-fallback registry and the daemon dispatcher are all
// keyed on the absolute path. Relative holds the same command as the tree
// spells it, which is the only form the tree can be walked with.
type Resolution struct {
	// Tree is the verb's command tree, built once and shared by every walk.
	Tree *cli.Command
	// Local is the path a local handler is looked up under. It keeps the
	// output-format keyword, so a handler registered at a path ending in
	// `json` still matches; when the matched path does not end in it, the
	// word becomes the `| <format>` chain (localInvocation), never an
	// argument. It keeps every trailing word, because cmd.LookupLocal ends
	// the path itself (extractLocalValues).
	Local []string
	// LocalValues are the values an INLINE selector was lifted out of Local
	// into. A trailing value is not lifted: it stays in Local, where
	// cmd.LookupLocal's own longest-prefix match returns it as an argument.
	LocalValues []string
	// Path is the absolute command the daemon dispatches on.
	Path []string
	// Relative is Path as the verb-relative tree spells it.
	Relative []string
	// Values are the positional values lifted out of Path, in the order they
	// were typed. Empty when the argv named a command and nothing else.
	Values []string
	// InlineAt is the index in Relative that an inline selector was typed
	// BEFORE, or -1 when no selector was lifted. Values[0] is that selector.
	InlineAt int
	// Format is the trailing yaml/json/table keyword, empty when none was typed.
	Format string
	// Valid reports that Relative names a node in Tree.
	Valid bool
	// Declared reports that a registered command declares Path exactly. False
	// with children under Relative means a grouping container such as `show bgp`.
	Declared bool
}

// dispatchable reports whether anything will answer Path.
//
// Two things can: a registered command that declares the path exactly, or an
// offline fallback covering it. The second kind is the reason this is not just
// Declared.
//
// NO PRODUCTION REGISTRATION REACHES THE SECOND BRANCH TODAY (checked
// 2026-08-08). Both offline fallbacks cover a declared path: `show host`
// (internal/plugins/host/register.go) declares ze-host:show-all and
// `show crashes` (internal/plugins/crashes/register.go) declares
// ze-crashes:show-crashes. The branch is kept for the next plugin that registers a
// fallback before declaring its path, and
// TestSyntheticOfflineFallbackBeatsGroupingContainer keeps it working from a
// synthetic registration. `show host` was that case until it was declared: with
// no ze:command and nine children it read as a bare grouping container, so
// RunCommand printed a subcommand list, exited 1, and the offline fallback
// (internal/plugins/host) was unreachable through `ze show host`.
//
// The fallback lookup is longest-prefix, matching cmd.LookupLocal: a
// fallback at `show host` also covers `show host cpu`, a path no command
// declares. `cpu` names a view of `show host`, so RunCommand sends the line
// rewritten into its pipe form, `show host | cpu` (cmd.CanonicalLine), and the
// word runs as that view. The pipe chain is no part of the path, so
// `show host | cpu` is the `show host` fallback answering, which is what lets
// an operator read hardware inventory with no daemon running.
func (r Resolution) dispatchable() bool {
	if r.Declared {
		return true
	}
	_, covered := cmd.OfflineFallbackPath(r.Path)
	return covered
}

// resolveCommand matches argv -- verb first, exactly as a shell hands it to
// `ze` -- against that verb's command tree.
//
// argv carries the verb (`show rib rpf`) while cli.BuildVerbCommandTree
// is RELATIVE to it (`rib rpf`). This function is where the two are
// aligned, and where every absolute form is rebuilt with cli.AbsoluteVerbPath.
// Walking the relative tree with absolute words made 56 of the 63 `ze show`
// commands answer `unknown command`, and every other verb with them.
//
// RunCommand is the production caller. It is exported because RunCommand ends
// in an SSH dispatch and cannot run without a daemon, so this is the seam a
// test drives with a real argv to prove a declared verb still resolves.
// ok is false when the verb was typed with nothing after it. The error is the
// YANG loader's refusal of the schema, which leaves no tree to resolve against.
func resolveCommand(args []string, cmdName string) (Resolution, bool, error) {
	if len(args) == 0 {
		return Resolution{}, false, nil
	}
	verbWords := args
	if args[0] == cmdName {
		verbWords = args[1:]
	}
	if len(verbWords) == 0 {
		return Resolution{}, false, nil
	}

	tree, err := cli.BuildVerbCommandTree(cmdName)
	if err != nil {
		return Resolution{}, false, err
	}
	res := Resolution{Tree: tree, InlineAt: -1}

	// Separate the command words from the positional values typed after or
	// inside them, for example `update bgp peer edge1 prefix`.
	localRel, localValues, _ := extractLocalValues(verbWords, res.Tree)
	res.Local, _, err = cli.AbsoluteVerbPath(cmdName, localRel)
	if err != nil {
		return Resolution{}, false, err
	}
	res.LocalValues = localValues

	// Extract the output format keyword (yaml/json/table) from the end of the
	// command. Done after Local so format keywords are not silently stripped
	// from commands that do not support them.
	verbWords, res.Format = extractOutputFormat(verbWords)
	if len(verbWords) == 0 {
		return res, false, nil // every word was the format keyword
	}
	res.Relative, res.Values, res.InlineAt, err = extractDeclaredValues(verbWords, res.Tree, cmdName)
	if err != nil {
		return Resolution{}, false, err
	}
	res.Path, res.Declared, err = cli.AbsoluteVerbPath(cmdName, res.Relative)
	if err != nil {
		return Resolution{}, false, err
	}
	res.Valid = isValidCommand(res.Relative, res.Tree)
	return res, true, nil
}

// dispatchString is the command line the daemon is asked to run: the absolute
// path with the positional values put back where the daemon binds them.
//
// RunCommand is the production caller. It is a method rather than four lines
// inside RunCommand because RunCommand ends in an SSH dispatch, so a test that
// wants to assert what the daemon receives has no other way to read it, and a
// test that rebuilt the string itself would assert against its own copy.
//
// The two extraction shapes end differently here, on purpose. A trailing value
// (`show pki certificate name web`) comes back in the position it was typed. A lone
// inline selector (`update bgp peer edge1 prefix`) is REORDERED to sit after the
// action word, which is the form the daemon is keyed on. Every other inline value
// keeps its slot (keepsInlineSlot).
func (r Resolution) dispatchString() string {
	var tb textbuf.Buffer

	if r.keepsInlineSlot() {
		// Path carries the verb in front of Relative, so the value sits that
		// many words further along than the index the walk recorded.
		split := r.InlineAt + len(r.Path) - len(r.Relative)
		tb.Join(r.Path[:split], " ")
		tb.Byte(' ').Str(r.Values[0])
		for _, word := range r.Path[split:] {
			tb.Byte(' ').Str(word)
		}
		for _, value := range r.Values[1:] {
			tb.Byte(' ').Str(value)
		}
		return tb.String()
	}

	tb.Join(r.Path, " ")
	for _, value := range r.Values {
		tb.Byte(' ').Str(value)
	}
	return tb.String()
}

// keepsInlineSlot reports whether the daemon is sent the inline value in the slot it
// was typed in, between two words of the command.
//
// An inline selector followed by a TAIL keeps it. The daemon adopts a trailing
// selector only when it is the lone spare token (validateCommandArgs,
// internal/component/plugin/server/command.go), so moving this one behind the tail
// would leave the command with no destination and the dispatcher would refuse it.
// Typed where it was, it fills the interior slot matchCommandTokens binds.
//
// The value of any other leaf keeps it too. The word in front of the value is what
// names that leaf, as in `clear interface name eth0 counters`, so the line the
// daemon binds is the one typed.
func (r Resolution) keepsInlineSlot() bool {
	if r.InlineAt < 0 {
		return false
	}
	if len(r.Values) > 1 {
		return true
	}
	node := FindNode(r.Relative, r.Tree)
	if node == nil {
		return true
	}
	keyword := ""
	if r.InlineAt > 0 {
		keyword = r.Relative[r.InlineAt-1]
	}
	return inlineLeaf(node, keyword) != cmd.SelectorLeaf
}

// inlineLeaf answers the leaf of node the daemon fills with a value typed between two
// words of node's path, behind the word keyword, "" when it reads none there. It is
// the daemon's rule (command.MatchInvocationPathFields), in its three cases:
//
//   - the leaf keyword names, as in `clear interface name eth0 counters` or
//     `request config artifact <artifact> download begin`;
//   - the leaf the model anchors to keyword, the container above the command that
//     declares it (cmd.ArgDef.Anchor), as `create interface name <name> address`
//     anchors `name` to its `name` container;
//   - the command's selector, between any two words (command.ImplicitInvocationArg).
//
// Any other leaf takes its value after the command. A line that types it earlier
// names no command there, so it is not split here.
func inlineLeaf(node *cli.Command, keyword string) string {
	for i := range node.ArgDefs {
		def := node.ArgDefs[i]
		if def.Kind() == cmd.ArgFlag {
			continue
		}
		if def.PositionalOnly() {
			continue
		}
		if strings.EqualFold(def.Name(), keyword) {
			return def.Name()
		}
		if def.Anchor() == "" {
			continue
		}
		if strings.EqualFold(def.Anchor(), keyword) {
			return def.Name()
		}
	}
	for i := range node.ArgDefs {
		def := node.ArgDefs[i]
		if def.Name() != cmd.SelectorLeaf {
			continue
		}
		if def.Kind() != cmd.ArgString {
			continue
		}
		if !def.Mandatory() {
			continue
		}
		// The dispatcher never reads a keyword-only leaf from a bare token
		// (implicitSelectorDef, internal/component/plugin/server), so it is
		// no selector here either.
		if def.KeywordOnly() {
			continue
		}
		return def.Name()
	}
	return ""
}

// RunCommand resolves argv against the verb's command tree and delegates
// execution. Local handlers run in-process; daemon commands go through cli.Run
// via SSH. A path the tree does not hold is put to the running ze before it is
// refused (unheldRoute.answer). The cmdName is used in error/hint messages.
//
// Read-only filtering does NOT happen here. It is structural: verbContextPath
// (internal/component/cli/client/verb_tree.go) admits a command into the `show`
// tree only when it is rooted under `show` or pluginserver.IsReadOnlyPath says
// so, and a path outside the tree never reaches this function with Valid set.
// A readOnly parameter was carried here until 2026-08-08 and rejected nothing.
func RunCommand(args []string, cmdName string) int {
	res, ok, err := resolveCommand(args, cmdName)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // one-shot error to stderr
		return 1
	}

	// Check the local handler registry first (offline commands like version,
	// completion). Longest prefix match: "show bgp decode update hex" matches
	// handler "show bgp decode" with remaining args ["update", "hex"].
	//
	// This runs BEFORE the resolution verdict on purpose. res.Local keeps the
	// output-format keyword, and resolveCommand answers ok=false when every word
	// after the verb was one, so a handler registered at a path ending in
	// `json`, `yaml` or `table` is reachable only from here.
	//
	// Running first does NOT make a local handler beat a declared command: the
	// lookup itself refuses a match that would swallow one (cmd.LookupLocal,
	// the shadow rule), so the order decides only what happens when nothing is
	// declared below the handler's path.
	handler, localWords, handlerArgs, chain, err := localInvocation(res)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // one-shot error to stderr
		return 1
	}
	if handler != nil {
		return invokeLocalHandler(handler, localWords, res.LocalValues, handlerArgs, chain)
	}
	if !ok {
		return -1 // signal caller to show usage
	}

	// A command absent from this binary's local command tree may still be a
	// daemon command with a registered offline fallback (e.g. show crashes, show
	// host). Route those to the daemon path below: cli.Run serves them from the
	// daemon when reachable and from the in-process fallback when not, so they
	// are never rejected as unknown and the fallback never shadows the daemon.
	//
	// Any other path the tree does not hold may be a command an external
	// plugin brought in its own YANG, which only a running ze holds. It is put
	// to the running ze before it is refused (unheld.go).
	dispatchable := res.dispatchable()
	if !res.Valid && !dispatchable {
		return unheldPaths.answer(res, args, cmdName)
	}

	// Grouping container (`show bgp`): nothing declares this exact path and no
	// offline fallback covers it, so there is nothing to dispatch. List its
	// members and exit 1, the code ai/rules/cli.md gives an incomplete command.
	if !dispatchable {
		if node := FindNode(res.Relative, res.Tree); node != nil && len(node.Children) > 0 {
			fmt.Fprintf(os.Stderr, "%s subcommands:\n", textbuf.Join(res.Path, " "))
			printChildren(node)
			return 1
		}
	}

	// The CLI resolves the structural command path, then passes the extracted
	// values as regular handler arguments.
	runCmd := res.dispatchString()
	// The daemon is sent the line it runs (cmd.CanonicalLine): a view word or
	// a default-selector value typed after the command goes as its pipe stage.
	// A line this process refuses goes as typed, so the daemon refuses it the
	// same way and accounts it as an entered command.
	if canonical, canonicalErr := cmd.CanonicalLine(runCmd); canonicalErr == nil {
		runCmd = canonical
	}

	var cliArgs []string
	if res.Format != "" {
		cliArgs = append(cliArgs, "--format", res.Format)
	}
	cliArgs = append(cliArgs, "-c", runCmd)

	return cli.Run(cliArgs)
}

// extractOutputFormat removes a trailing format keyword (yaml/json/table) from command words.
func extractOutputFormat(words []string) ([]string, string) {
	if len(words) == 0 {
		return words, ""
	}
	last := words[len(words)-1]
	switch last {
	case "yaml", "json", "table":
		return words[:len(words)-1], last
	}
	return words, ""
}

// isValidCommand checks if the command words match a path in the given tree.
func isValidCommand(words []string, tree *cli.Command) bool {
	if len(words) == 0 {
		return false
	}
	current := tree

	for _, word := range words {
		if current.Children == nil {
			return false
		}
		child, ok := current.Children[word]
		if !ok {
			return false
		}
		current = child
	}

	return current.ShortHelp != "" || len(current.Children) > 0
}

// suggestFromTree returns a "did you mean?" suggestion for the first command word.
func suggestFromTree(word string, tree *cli.Command) string {
	if tree.Children == nil {
		return ""
	}
	candidates := make([]string, 0, len(tree.Children))
	for k := range tree.Children {
		candidates = append(candidates, k)
	}
	return suggest.Command(word, candidates)
}

// CommandEntry holds a top-level command name and description for help display.
type CommandEntry struct {
	Name string
	Desc string
}

// commandList returns sorted top-level commands from the tree.
func commandList(tree *cli.Command) []CommandEntry {
	if tree.Children == nil {
		return nil
	}

	keys := make([]string, 0, len(tree.Children))
	for k := range tree.Children {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	entries := make([]CommandEntry, 0, len(keys))
	for _, name := range keys {
		child := tree.Children[name]
		entries = append(entries, CommandEntry{
			Name: name,
			Desc: DescribeCommand(child),
		})
	}
	return entries
}

// extractDeclaredValues splits command words into the words that name a node in the
// tree and the positional values typed with them.
//
// THE RULE IS THE DAEMON'S, TRANSPLANTED, NOT A HEURISTIC OF ITS OWN.
// matchCommandTokens (internal/component/plugin/server/command.go) walks the
// registered command keys longest-first and returns tokens[inIdx:] as the
// handler's arguments, so on the daemon a DECLARED path is a prefix and every
// word after it is a value. It never consults ArgDefs to find where the path
// ends. Any rule here that answers differently ships as `unknown command` for a
// line `ze cli -c` runs, which is the whole defect class this function has now
// produced twice.
//
// Two shapes exist, and they differ in where the value sits:
//
//   - INLINE, tried first because the daemon tries it first: its longest-key
//     walk consumes a selector mid-path rather than stopping short of the
//     action word. The value sits between a resource token and a later action
//     token, and a node further down the remaining path declares a mandatory
//     argument for it: "update bgp peer edge1 prefix" ->
//     treeWords=["update","bgp","peer","prefix"], values=["edge1"]. Only this
//     shape reorders, and DispatchString is where the value goes back.
//
//   - TRAILING. The walk reaches a node that ENDS A DECLARED COMMAND and meets
//     a word that is not one of its children, so that word and every word after
//     it is one of its values: "show pki certificate name web" ->
//     treeWords=["show","pki","certificate","name"], values=["web"].
//     Keying this on ArgDefs was the second defect: 30 declared commands read
//     args[0] in their handler while their YANG declares no leaf, so ArgDefs is
//     empty for them and `ze show route lookup 1.2.3.4` answered `unknown
//     command` while `ze cli -c "show route lookup 1.2.3.4"` ran. ArgDefs are
//     derived from ze:command leaves, so a node that has them is declared:
//     keying on declaration widens the rule without dropping a case.
//
// Taking every remaining word in the trailing shape, rather than one, is what
// keeps a multi-value grammar (`show bgp irr check <peer> <prefix>`) and a
// keyword-value tail (`show system sockets port 179`) intact: DispatchString then
// rebuilds exactly the typed line.
//
// THE TRADE, unchanged in kind by the widening: under a node that takes values,
// a mistyped subcommand (`show capture rwa`) becomes a value and reaches the
// daemon's positional matcher instead of suggestFromTree, so the operator gets
// an empty result rather than "did you mean". The daemon answers the same argv
// the same way, so this is the two resolvers agreeing rather than a client-side
// loss, and the alternative -- refusing a value because it could have been a
// typo -- is the defect above.
//
// The error is the YANG loader's refusal of the schema, met while asking where
// a declared command ends. The split is then unprovable and is not returned.
func extractDeclaredValues(words []string, tree *cli.Command, verb string) (treeWords, values []string, inlineAt int, err error) {
	var declaredErr error
	treeWords, values, inlineAt = extractValues(words, tree, func(prefix []string) bool {
		declared, err := endsDeclaredCommand(verb, prefix)
		if err != nil {
			// The answer is discarded below: the error replaces the split.
			declaredErr = err
			return false
		}
		return declared
	})
	if declaredErr != nil {
		return nil, nil, -1, declaredErr
	}
	return treeWords, values, inlineAt, nil
}

// extractLocalValues splits words for the LOCAL-HANDLER lookup, which is keyed
// on a different registry and therefore ends its paths somewhere else.
//
// cmd.LookupLocal already does a longest-prefix match over the words it is
// handed and returns the rest as the handler's arguments, so the TRAILING split
// is done, by the registry that owns those keys. Doing it here as well cuts the
// path short wherever a local handler sits below a declared ze:command at a
// path the show TREE does not hold. `ze show debug profile` was that case while
// `profile` was no node of the show TREE: runShowProfile is registered at
// `show debug profile` (internal/plugins/debug/register.go), `show debug` is a
// declared ze:command, and the daemon's boundary ended the path at
// `show debug`, which no local handler holds, so the command went to the daemon
// and answered `no credentials` (test/ui/debug-enable-show.ci).
// ze-debug-cmd.yang now declares `show debug profile` as a node of its own, and
// the profile is named with `| limit name <name>`.
//
// The INLINE shape still applies here, because it REORDERS rather than trims: a
// handler registered at `update bgp peer prefix` would not be reachable from the words
// `update bgp peer edge1 prefix` in the order they were typed.
func extractLocalValues(words []string, tree *cli.Command) (treeWords, values []string, inlineAt int) {
	return extractValues(words, tree, nil)
}

// extractValues is the shared walk. endsCommand is the TRAILING boundary and is
// nil for a caller that has its own.
//
// The inline branch lifts the selector and WALKS ON over the words behind it,
// because one command takes both shapes: `send bgp <selector> raw <encoding>
// <data>` names its destination inline and its message after the form word.
// Stopping at the selector would leave the tail in the path, and the client
// would answer `unknown command` for a line matchCommandTokens accepts.
//
// The walk on is a recursive call over a shorter argv, and one word leaves on
// each call, so the depth is at most len(words). Each lifted value keeps the
// position it was typed in relative to the others, which is the order the
// daemon binds them in (validateCommandArgs reads the definitions in the order
// inheritArgDefs left them, the anchored selector first).
func extractValues(words []string, tree *cli.Command, endsCommand func(prefix []string) bool) (treeWords, values []string, inlineAt int) {
	if len(words) < 2 {
		return words, nil, -1
	}

	current := tree
	for i, word := range words {
		if child, ok := current.Children[word]; ok {
			current = child
			continue
		}
		if shouldExtractSelector(current, words, i) {
			rest := make([]string, 0, len(words)-1)
			rest = append(rest, words[:i]...)
			rest = append(rest, words[i+1:]...)
			tailWords, tailValues, _ := extractValues(rest, tree, endsCommand)
			return tailWords, append(words[i:i+1:i+1], tailValues...), i
		}
		// i == 0 would leave no words naming a command at all, and RunCommand
		// reads Relative[0] to build its suggestion.
		if i > 0 && endsCommand != nil && endsCommand(words[:i]) {
			return words[:i:i], words[i:], -1
		}
		return words, nil, -1
	}
	return words, nil, -1
}

// endsDeclaredCommand reports whether rel, verb-relative, names a command some
// registered ze:command declares. It asks cli.AbsoluteVerbPath, which reads the
// same two registrations the daemon's dispatcher is keyed on, so the client
// cannot decide a path ends somewhere the daemon would not. The error is the
// YANG loader's refusal of the schema.
func endsDeclaredCommand(verb string, rel []string) (bool, error) {
	if len(rel) == 0 {
		return false, nil
	}
	_, declared, err := cli.AbsoluteVerbPath(verb, rel)
	return declared, err
}

// shouldExtractSelector reports whether words[idx] is an INLINE selector: a
// value with more command words after it, where those later words reach a node
// declaring a mandatory argument the selector fills. It is asked before the
// trailing shape because the daemon asks it first: matchBuiltinTokens sorts its
// keys longest-first, so `update bgp peer 192.0.2.1 prefix` binds to the
// four-word key `update bgp peer prefix` with a selector rather than to a
// shorter key with two spare arguments.
//
// THE looksLikeSelector BRANCH DECIDES NOTHING. Its condition is a conjunction
// whose second half is the very expression the next line returns, so both
// outcomes of looksLikeSelector reach the same verdict. What the word LOOKS like
// stopped mattering when the grammar became the test: a selector is whatever
// fills a mandatory argument, address-shaped or not. looksLikeSelector has no
// production caller outside TestLooksLikeSelector.
func shouldExtractSelector(current *cli.Command, words []string, idx int) bool {
	word := words[idx]
	if idx+1 >= len(words) || current.Children == nil {
		return false
	}
	if looksLikeSelector(word) && pathExpectsImplicitSelector(current, words[idx+1:]) {
		return true
	}
	return pathExpectsImplicitSelector(current, words[idx+1:])
}

// pathExpectsImplicitSelector reports whether a value typed behind current fills a
// leaf of a command the remaining words lead to (inlineLeaf).
func pathExpectsImplicitSelector(current *cli.Command, remaining []string) bool {
	node := current
	for _, word := range remaining {
		if node.Children == nil {
			return false
		}
		child, ok := node.Children[word]
		if !ok {
			return false
		}
		node = child
		if inlineLeaf(node, current.Name) != "" {
			return true
		}
	}
	return false
}

// looksLikeSelector returns true if the word looks like an IP address or glob pattern.
// Matches: "127.0.0.1", "192.168.*.*", "10.0.0.0/24", "*", "::1", "2001:db8::1".
func looksLikeSelector(s string) bool {
	if s == "*" {
		return true
	}
	if len(s) > 2 && (s[0] == 'a' || s[0] == 'A') && (s[1] == 's' || s[1] == 'S') {
		allDigits := true
		for i := 2; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return true
		}
	}
	// Contains dot (IPv4) or colon (IPv6)
	return strings.ContainsAny(s, ".:")
}

// FindNode returns the command node at the given path, or nil if not found.
func FindNode(words []string, tree *cli.Command) *cli.Command {
	current := tree
	for _, word := range words {
		if current.Children == nil {
			return nil
		}
		child, ok := current.Children[word]
		if !ok {
			return nil
		}
		current = child
	}
	return current
}

// printChildren prints the children of a command node to stderr.
func printChildren(node *cli.Command) {
	entries := commandList(node)
	for _, e := range entries {
		fmt.Fprintf(os.Stderr, "  %-20s %s\n", e.Name, e.Desc)
	}
}

// DescribeCommand returns a description for a command node.
// Uses the node's own description if it's a leaf, or summarizes children.
func DescribeCommand(cmd *cli.Command) string {
	if cmd.ShortHelp != "" {
		return cmd.ShortHelp
	}
	if len(cmd.Children) == 0 {
		return ""
	}
	subs := make([]string, 0, len(cmd.Children))
	for k := range cmd.Children {
		subs = append(subs, k)
	}
	slices.Sort(subs)
	var tb textbuf.Buffer
	return tb.Str("subcommands: ").Join(subs, ", ").String()
}
