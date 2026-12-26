// Design: docs/architecture/api/commands.md -- cmdutil tests

package cmdutil

import (
	"encoding/json"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	cli "github.com/ze-software/ze/internal/component/cli/client"
	cmd "github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	cmdregistry "github.com/ze-software/ze/internal/component/command/registry"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// localAtStartup is the local-handler registry as the binary's init() functions
// left it, captured before any test runs.
//
// cmd.ResetLocalForTest clears EVERY local registration, production ones included, and
// nothing puts them back: the registry has no unregister and no restore. Several
// tests here need a synthetic registration and use it to clean up, so a test that
// reads cmd.ListLocal() gets whatever the tests before it happened to leave.
// Snapshotting in TestMain makes that ordering irrelevant.
var localAtStartup []cmd.LocalCommandEntry

func TestMain(m *testing.M) {
	localAtStartup = cmd.ListLocal()
	os.Exit(m.Run())
}

// declaredCommandPaths returns every absolute CLI path a registered built-in
// declares, deduplicated and skipping bare verbs. It reads the two registries
// BuildVerbCommandTree reads, so the expected set is DERIVED rather than a
// second hardcoded copy (ai/rules/evidence.md).
func declaredCommandPaths(t testing.TB) []string {
	t.Helper()
	wireToPaths := wireToPathsForTest(t)
	seen := make(map[string]bool)
	var out []string
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		for _, path := range wireToPaths[reg.WireMethod] {
			if seen[path] || !strings.Contains(path, " ") {
				continue
			}
			seen[path] = true
			out = append(out, path)
		}
	}
	return out
}

// VALIDATES: every ze:command a built-in declares still resolves when a shell
// hands `ze` the whole path, verb included.
// PREVENTS: the tree/argv misalignment that made `ze show rib rpf` (and
// earlier multi-word `ze show` commands) answer `unknown command`.
// cli.BuildVerbCommandTree is RELATIVE to the verb (`rib rpf`) while argv is
// absolute (`show rib rpf`), and RunCommand walked the relative tree with the
// absolute words. 56 of the 63 `ze show` commands were unreachable, and every
// other verb with them; the daemon and the interactive CLI resolve on a
// different path, so no functional test saw it until three interop scenarios
// went red on their RIB status query alone.
//
// This drives resolveCommand rather than isValidCommand: a test that strips the
// verb itself would encode the correct alignment and pass against the defect.
func TestDeclaredCommandsResolveFromArgv(t *testing.T) {
	paths := declaredCommandPaths(t)
	if len(paths) < 100 {
		t.Fatalf("declared command paths = %d, want >= 100: the registry is empty, so this test proves nothing", len(paths))
	}
	declared := make(map[string]bool, len(paths))
	for _, path := range paths {
		declared[path] = true
	}

	for _, path := range paths {
		argv := strings.Fields(path)
		verb := argv[0]

		res, ok := resolveForTest(t, argv, verb)
		if !ok {
			t.Errorf("resolveCommand(%q) refused to resolve", path)
			continue
		}
		if !res.Valid {
			t.Errorf("`ze %s` does not resolve: relative words %q are not in the %q tree", path, res.Relative, verb)
			continue
		}
		if !res.Declared {
			t.Errorf("`ze %s` resolved but is not declared: no registered command owns it", path)
			continue
		}
		if got := textbuf.Join(res.Path, " "); got != path {
			t.Errorf("`ze %s` dispatches on %q, want %q: the daemon is keyed on the absolute path", path, got, path)
			continue
		}

		// Second walk: every read-only command rooted under ANOTHER verb is also
		// reachable as `ze show <path>`, because verbContextPath carries it into
		// the show tree unchanged. AbsoluteVerbPath must carry it back out
		// unchanged rather than prefixing `show`. Driving every such path here,
		// rather than one hand-picked `monitor ping`, is what makes the
		// inversion provable: the set is DERIVED from IsReadOnlyPath, the same
		// predicate verbContextPath consults.
		if verb == "show" || !plugindispatch.IsReadOnlyPath(path) {
			continue
		}
		underShow := append([]string{"show"}, argv...)
		res, ok = resolveForTest(t, underShow, "show")
		if !ok || !res.Valid {
			t.Errorf("`ze show %s` does not resolve (ok=%v valid=%v): a read-only command must stay reachable under show", path, ok, res.Valid)
			continue
		}
		got := textbuf.Join(res.Path, " ")
		if got == path {
			continue
		}
		// A second registration may declare `show <path>` outright, which then
		// occupies the same node of the show tree, as `show system subsystem list`
		// did beside `system subsystem list` until the latter was retired.
		// Dispatching to the declared show-rooted command is right there; prefixing `show` onto a
		// path nothing declares is the inversion this walk exists to catch.
		if declared[got] && got == "show "+path {
			continue
		}
		t.Errorf("`ze show %s` dispatches on %q, want %q: the verb must not be prefixed to a carried path", path, got, path)
	}
}

// valueTakingCommands returns every node of the `show` tree that declares its
// own arguments and has no children, as a verb-relative path. That shape is the
// one the walk used to abandon, so the set is DERIVED from the live tree rather
// than listed: a value-taking command registered tomorrow is covered the day it
// registers, and a hardcoded list would go on passing without it.
func valueTakingCommands(t *testing.T) [][]string {
	t.Helper()
	var out [][]string
	var walk func(node *cli.Command, rel []string)
	walk = func(node *cli.Command, rel []string) {
		if len(rel) > 0 && len(node.Children) == 0 && len(node.ArgDefs) > 0 {
			out = append(out, rel)
		}
		for name, child := range node.Children {
			walk(child, append(append([]string{}, rel...), name))
		}
	}
	walk(verbTreeForTest(t, "show"), nil)
	sort.Slice(out, func(i, j int) bool {
		return strings.Join(out[i], " ") < strings.Join(out[j], " ")
	})
	return out
}

// VALIDATES: a command whose grammar ends in a positional VALUE resolves from a
// shell argv, and the daemon is asked to run the line exactly as it was typed.
// PREVENTS: the walk giving up at a node with no children before it consults
// that node's ArgDefs. `ze show pki certificate name web` answered `unknown
// command`, and so did every other command ending in a value: nothing declares
// the typed path, no fallback covers it, and only `show crashes` and `show host`
// looked healthy because an offline fallback answered them.
//
// The inline subtest is the contrast that makes this discriminating. That shape
// WORKED throughout, because its selector sits mid-path where the node still has
// children, and it is the one shape whose dispatch REORDERS. A repair that
// lifted trailing values by making everything trailing would go green above and
// red there.
func TestTrailingValueCommandsResolveFromArgv(t *testing.T) {
	const value = "a-value"

	paths := valueTakingCommands(t)
	if len(paths) < 20 {
		t.Fatalf("value-taking commands in the `show` tree = %d, want >= 20: the tree is empty, so this test proves nothing", len(paths))
	}

	covered := 0
	for _, rel := range paths {
		argv := append([]string{"show"}, rel...)
		base, ok := resolveForTest(t, argv, "show")
		if !ok || !base.Valid || !base.Declared {
			// The command itself does not resolve, which is a different defect
			// with its own test (TestDeclaredCommandsResolveFromArgv).
			continue
		}
		covered++
		t.Run(strings.Join(rel, " "), func(t *testing.T) {
			withValue := append(append([]string{}, argv...), value)
			res, ok := resolveForTest(t, withValue, "show")
			if !ok || !res.Valid || !res.Declared {
				t.Fatalf("`ze %s` does not resolve (ok=%v valid=%v declared=%v): a trailing value must not cost the command its path", strings.Join(withValue, " "), ok, res.Valid, res.Declared)
			}
			want := textbuf.Join(base.Path, " ") + " " + value
			if got := res.dispatchString(); got != want {
				t.Errorf("dispatch = %q, want %q: a trailing value is passed through in the position it was typed", got, want)
			}
		})
	}
	if covered < 20 {
		t.Errorf("declared value-taking commands exercised = %d, want >= 20", covered)
	}

	// `update bgp peer` declares the mandatory selector every command below it
	// inherits (ze-peer-cmd.yang), so `prefix` is an action word typed after an
	// inline selector, with nothing behind it.
	t.Run("inline selector still reorders", func(t *testing.T) {
		res, ok := resolveForTest(t, []string{"update", "bgp", "peer", "edge1", "prefix"}, "update")
		if !ok || !res.Valid || !res.Declared {
			t.Fatalf("`ze update bgp peer edge1 prefix` does not resolve (ok=%v valid=%v declared=%v)", ok, res.Valid, res.Declared)
		}
		const want = "update bgp peer prefix edge1"
		if got := res.dispatchString(); got != want {
			t.Errorf("dispatch = %q, want %q: an inline selector moves to the end, the daemon is keyed on the action word", got, want)
		}
	})
}

// TestInlineSelectorAndATailBothResolve pins the one argv shape that carries
// both: a destination typed inline, and a message typed after the form word.
//
// `send bgp <selector> raw <encoding> <data>` is that shape. The walk used to
// lift the selector and stop, which left `hex` and the data in the path, so the
// client answered `unknown command` for a line the daemon accepts. Reaching the
// daemon at all is what this asserts, so it drives resolveCommand rather than a
// helper: the client refuses before any dispatch, and no daemon-side test can
// see that refusal.
//
// VALIDATES: the path ends at the declared command, the tail stays a set of
// values, and the selector keeps the interior slot it was typed in.
// PREVENTS: an operator being unable to inject raw octets from argv, which is
// the whole reason the raw form exists.
func TestInlineSelectorAndATailBothResolve(t *testing.T) {
	argv := []string{"send", "bgp", "192.0.2.1", "raw", "hex", "DEADBEEF"}

	res, ok := resolveForTest(t, argv, "send")
	if !ok || !res.Valid || !res.Declared {
		t.Fatalf("`ze %s` does not resolve (ok=%v valid=%v declared=%v)", strings.Join(argv, " "), ok, res.Valid, res.Declared)
	}

	const want = "send bgp 192.0.2.1 raw hex DEADBEEF"
	if got := res.dispatchString(); got != want {
		t.Errorf("dispatch = %q, want %q: a selector with a tail behind it keeps the slot it was typed in, because the daemon adopts a trailing one only when it is the lone spare token", got, want)
	}
}

// TestOnlyAValueTheDaemonReadsInsideACommandIsSplit asks whether the client takes a
// word out of the command's words where the daemon reads it there, and nowhere
// else.
//
// VALIDATES: a value the model anchors to the word in front of it, and one that word
// names, keep the place they were typed in, a lone one included; a plugin name
// typed inside `request plugin restart` names no command, while the same name after
// it does.
// PREVENTS: the client splitting a line the daemon then refuses as unknown, and
// refusing one the daemon runs, such as `ze clear interface name eth0 counters`.
// MUTATION: skip the leaf the keyword names in inlineLeaf, and the `clear interface`,
// `outgoing-call`, `fleet divergence` and `config artifact` rows stop resolving (the
// `delete interface` row still does, because `delete interface name` is a command of
// its own, and the `create interface name` row still does, because its `name` leaf
// is also anchored to `name`); answer false from keepsInlineSlot for a lone value,
// and the `clear interface` and `config artifact` rows send the value after the
// command; answer any mandatory string leaf from inlineLeaf, and `request bgp-rib
// plugin restart` resolves. Skipping the anchored leaf breaks no row here, because
// every anchored leaf the tree holds repeats its anchor's word:
// TestInlineLeafReadsTheLeafAnchoredToTheKeyword holds that case.
func TestOnlyAValueTheDaemonReadsInsideACommandIsSplit(t *testing.T) {
	for _, line := range []string{
		"create interface name eth0 address 10.0.0.1/24",
		"request config artifact " + strings.Repeat("0123456789abcdef", 4) + " download begin",
		"clear interface name eth0 counters",
		"delete interface name eth0 address 10.0.0.1/24",
		"request l2tp outgoing-call remote lns1 called 5551234",
		"update fleet divergence name edge-01 adopt version 3f9c2a7e1b0d4c58",
		"request plugin restart bgp-rib",
	} {
		argv := strings.Fields(line)
		res, ok := resolveForTest(t, argv, argv[0])
		if !ok || !res.Valid || !res.Declared {
			t.Errorf("`ze %s` does not resolve (ok=%v valid=%v declared=%v)", line, ok, res.Valid, res.Declared)
			continue
		}
		if got := res.dispatchString(); got != line {
			t.Errorf("dispatch = %q, want %q", got, line)
		}
	}

	res, ok := resolveForTest(t, []string{"request", "bgp-rib", "plugin", "restart"}, "request")
	if ok && res.Valid && res.Declared {
		t.Errorf("`ze request bgp-rib plugin restart` resolves to %q, which the daemon does not read", res.dispatchString())
	}
}

// TestInlineLeafReadsTheLeafAnchoredToTheKeyword asks whether the client reads a
// value typed behind a path word as the leaf a container above the command declares
// there, when the leaf's name is not that word.
//
// Method: a command node built here, whose `name` leaf is anchored to `interface`
// (the shape `create interface <name> address` had before the grammar named it), so
// only the anchor can name the leaf.
//
// VALIDATES: inlineLeaf answers the anchored leaf for its anchor word, and no leaf for
// a word that neither names nor anchors one.
// PREVENTS: the client keeping in place a value an external plugin's model anchors
// to a path word, which the daemon reads there (command.MatchInvocationPathFields),
// once no compiled-in command spells its anchored leaf apart from its word.
// MUTATION: skip the anchor in inlineLeaf, and the anchored lookup answers "".
func TestInlineLeafReadsTheLeafAnchoredToTheKeyword(t *testing.T) {
	node := &cli.Command{
		Name: "address",
		ArgDefs: []cmd.ArgDef{
			commandtest.Must(cmd.NewStringArg("name", nil, nil, cmd.ArgOptions{Mandatory: true, Anchor: "interface"})),
			commandtest.Must(cmd.NewStringArg("prefix", nil, nil, cmd.ArgOptions{Mandatory: true})),
		},
	}
	if got := inlineLeaf(node, "interface"); got != "name" {
		t.Errorf("inlineLeaf(anchored to interface, %q) = %q, want %q: the daemon reads the value behind the anchor word as the anchored leaf", "interface", got, "name")
	}
	if got := inlineLeaf(node, "create"); got != "" {
		t.Errorf("inlineLeaf(anchored to interface, %q) = %q, want none: no leaf is named or anchored there", "create", got)
	}
}

// TestValueInsideALocalCommandReachesItsHandler asks whether `ze` still finds the
// handler a command registers in this process when its value is typed between the
// command's words.
//
// Method: the handlers the binary registers at startup, and the path and the words
// the client looks a handler up with.
//
// VALIDATES: the two fleet divergence commands, typed as docs/guide/command-reference.md
// shows them, lead to their own registration with the client's name as a value.
// PREVENTS: `unknown command` in place of the refusal that names `ze start`, when the
// hub is stopped.
// MUTATION: skip the leaf the keyword names in inlineLeaf; the words keep the name
// inside the path, which no handler is registered at.
func TestValueInsideALocalCommandReachesItsHandler(t *testing.T) {
	for _, test := range []struct{ line, path string }{
		{"update fleet divergence name edge-01 adopt version 3f9c2a7e1b0d4c58",
			"update fleet divergence name adopt"},
		{"request fleet divergence name edge-01 revert version 3f9c2a7e1b0d4c58 hub-version 8a1d0c6e2f4b9a73",
			"request fleet divergence name revert"},
	} {
		if !slices.ContainsFunc(localAtStartup, func(entry cmd.LocalCommandEntry) bool { return entry.Path == test.path }) {
			t.Fatalf("no local handler is registered at %q, so this test proves nothing", test.path)
		}
		argv := strings.Fields(test.line)
		res, ok := resolveForTest(t, argv, argv[0])
		if !ok {
			t.Errorf("`ze %s` does not resolve", test.line)
			continue
		}
		if !strings.HasPrefix(strings.Join(res.Local, " "), test.path+" version ") {
			t.Errorf("`ze %s` looks a handler up at %q, want %q and its options", test.line, strings.Join(res.Local, " "), test.path)
		}
		if !slices.Equal(res.LocalValues, []string{"edge-01"}) {
			t.Errorf("`ze %s` lifts %q, want the client's name", test.line, res.LocalValues)
		}
	}
}

// valueCommandFloor is the smallest sample this test accepts.
//
// The model held 95 such commands and 104 verb forms over them when this floor
// was set (2026-08-31, every feature tag on). The floor sits just under that,
// so retiring one command is not a red and a collapse of the sample is.
const valueCommandFloor = 90

// declaredValueCommands returns every registered ze:command whose GENERATED
// invocation form carries a value the operator supplies, as an absolute CLI
// path.
//
// THE SAMPLE COMES FROM THE MODEL, WHICH IS WHERE THE INVOCATION FORM IS
// DECLARED. command.Usage (internal/component/command/usage.go) is the one
// producer of that form: it reads the path and node.ArgDefs, reaches no
// description, and marks a token UsageValue for a value the command needs
// positionally. Every other kind either puts a keyword in front of its value
// or is a keyword itself, so UsageValue alone names the free positional this
// test types.
//
// Reading node.ArgDefs here instead would restate Usage's own rule. Usage is
// what decides which definition becomes a bare positional and which sits behind
// a keyword, and it is the form the published catalog carries (the `grammar`
// key of `ze help command '|' json`).
//
// THE SAMPLE AND THE SUBJECT KEY ON DIFFERENT PRODUCERS, which is what makes
// the test worth running. extractDeclaredValues ends a path where endsDeclaredCommand
// says it ends, and that asks cli.AbsoluteVerbPath, the RPC registration. The
// sample asks command.Usage, the YANG grammar. Neither can excuse the other.
//
// A description was the sample until 2026-08-31, when
// plan/spec-yang-short-and-long-command-help.md made every description a
// one-sentence summary and took the grammar spellings out of it. The sample
// went to zero, which is the whole reason prose was the wrong producer for a
// question the model answers.
//
// THE FILTER IS WHERE THIS TEST LEANS ON THE RESOLVER'S OWN KEY. The walk
// keeps a node only when registered[node.WireMethod] holds, over
// cli.YANGCommandTree -- the same population cli.WireToPaths carries and
// cli.AbsoluteVerbPath scans. So res.Declared is true by construction for every
// case here: this test can prove the value ARRIVES and the dispatch string is
// rebuilt, and it cannot prove that the declaration verdict itself is right.
// What can is the daemon, asked directly: test/ui/cli-verb-daemon-dispatch.ci
// checks 11 and 14 run the same argv as `ze <verb> ...` and as `ze cli -c`
// against one live daemon and require the two answers to agree.
//
// The filter is not droppable. A wire method this binary's build tags left out
// has no handler to reach at all, so keeping it would fail the test on a fact
// about the build rather than about the resolver.
func declaredValueCommands(t *testing.T) []string {
	t.Helper()

	registered := make(map[string]bool)
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		registered[reg.WireMethod] = true
	}

	var out []string
	var walk func(node *cli.Command, path []string)
	walk = func(node *cli.Command, path []string) {
		if len(path) > 0 && node.WireMethod != "" && registered[node.WireMethod] &&
			takesPositionalValue(path, node) {
			out = append(out, strings.Join(path, " "))
		}
		for name, child := range node.Children {
			walk(child, append(append([]string{}, path...), name))
		}
	}
	walk(yangTreeForTest(t), nil)
	slices.Sort(out)
	return out
}

// takesPositionalValue reports whether the node's generated invocation form
// asks the operator for a value with no keyword of its own.
func takesPositionalValue(path []string, node *cli.Command) bool {
	for _, token := range cmd.Usage(path, node) {
		if token.Kind == cmd.UsageValue {
			return true
		}
	}
	return false
}

// VALIDATES: a command whose generated invocation form declares a positional
// value accepts that value from a shell argv, and dispatches on the declared
// path with the value behind it.
// PREVENTS: extractDeclaredValues deciding where a path ends by a rule the daemon does
// not use. matchCommandTokens (internal/component/plugin/server/command.go)
// matches a registered key as a PREFIX and hands tokens[inIdx:] to the handler,
// consulting no ArgDefs to find the boundary. extractDeclaredValues consulted ArgDefs,
// which are derived from ze:command LEAVES, so the 30 declared commands whose
// YANG declares no leaf lost their value to treeWords: isValidCommand then
// rejected the path and the operator got `unknown command` for a line
// `ze cli -c` ran. handleRouteLookup (internal/component/iface/cmd/
// show_route_lookup.go) reads args[0] while `container lookup`
// (internal/component/iface/yang/ze-iface-show-cmd.yang) declared no leaf, so
// `ze show route lookup 1.2.3.4` was unreachable while the same words through
// `ze cli -c` were not.
func TestDeclaredValueCommandsAcceptTheirValue(t *testing.T) {
	const value = "a-value"

	paths := declaredValueCommands(t)
	if len(paths) < valueCommandFloor {
		t.Fatalf("registered commands whose generated usage carries a value token = %d, want >= %d. The sample is command.Usage over cli.YANGCommandTree, kept where pluginserver.AllBuiltinRPCs registers the wire method, so a count this low says one of those three went missing and the test proves nothing", len(paths), valueCommandFloor)
	}

	exercised := 0
	for _, path := range paths {
		for _, form := range verbForms(t, path) {
			exercised++
			t.Run(strings.Join(form.argv, " "), func(t *testing.T) {
				base, ok := resolveForTest(t, form.argv, form.verb)
				if !ok || !base.Valid || !base.Declared {
					t.Fatalf("`ze %s` does not resolve on its own (ok=%v valid=%v declared=%v)", strings.Join(form.argv, " "), ok, base.Valid, base.Declared)
				}
				if got := textbuf.Join(base.Path, " "); got != path {
					t.Fatalf("dispatch path = %q, want %q", got, path)
				}

				withValue := append(append([]string{}, form.argv...), value)
				res, ok := resolveForTest(t, withValue, form.verb)
				if !ok || !res.Valid || !res.Declared {
					t.Fatalf("`ze %s` does not resolve (ok=%v valid=%v declared=%v): the invocation form declares a value, so the value must not cost the command its path", strings.Join(withValue, " "), ok, res.Valid, res.Declared)
				}
				if got, want := res.dispatchString(), path+" "+value; got != want {
					t.Errorf("dispatch = %q, want %q", got, want)
				}
			})
		}
	}
	if exercised < valueCommandFloor {
		t.Errorf("verb forms exercised = %d, want >= %d", exercised, valueCommandFloor)
	}
}

// verbForm is one argv shape that reaches an absolute CLI path.
type verbForm struct {
	verb string
	argv []string
}

// verbForms returns every argv RunCommand can be handed for one absolute path.
//
// Two exist, and verbContextPath (internal/component/cli/client/verb_tree.go)
// owns both conditions, so this reads them rather than restating them: a command
// rooted under its own verb is reached as `ze <verb> <rest>`, and a read-only
// command rooted under ANOTHER verb is ALSO reached as `ze show <path>` whole.
//
// A single-word path yields no form. `announce` is one word and takes its
// family as a value, so it has no verb-relative remainder at all and
// `ze announce ...` never enters resolveCommand. `withdraw` was the same until
// it became three commands, one per form, and `withdraw tag` now has one.
//
// The reachability test is FindNode over the base path, which walks tree
// children only. It does not ask whether anything declares the path, so a
// resolver that wrongly forgot a declaration cannot make its own case
// disappear from this list.
func verbForms(t testing.TB, path string) []verbForm {
	t.Helper()
	words := strings.Fields(path)
	var out []verbForm
	if len(words) > 1 {
		if FindNode(words[1:], verbTreeForTest(t, words[0])) != nil {
			out = append(out, verbForm{verb: words[0], argv: words})
		}
	}
	if words[0] != "show" && plugindispatch.IsReadOnlyPath(path) {
		if FindNode(words, verbTreeForTest(t, "show")) != nil {
			out = append(out, verbForm{verb: "show", argv: append([]string{"show"}, words...)})
		}
	}
	return out
}

// VALIDATES: every command a plugin registers a LOCAL handler for is still
// reached from a shell argv, with and without a trailing value.
// PREVENTS: the daemon's path boundary being applied to the local-handler
// lookup, whose keys are a different namespace. `show debug` is a declared
// ze:command and `profile` is no node of the show tree, so that boundary ends
// `ze show debug profile name default` at `show debug` -- a key no local handler
// holds. runShowProfile (internal/plugins/debug/register.go registers it at
// `show debug profile`) became unreachable and the command went to the daemon,
// which answered `no credentials`.
//
// THE CASES COME FROM cmd.ListLocal, A THIRD SOURCE. The repair keys on
// cli.AbsoluteVerbPath (the RPC registry) and the sibling test above keys on
// YANG descriptions; neither can see a local-only path, which is exactly what
// this one broke. The local registry is populated by each plugin's register.go
// and reads no YANG at all.
//
// THIS BINARY CANNOT SEE EVERY REGISTRATION, AND THE SYNTHETIC CASE IS WHY IT
// IS HERE. `internal/plugins/debug`, which owns the path that actually broke, is
// imported by cmd/ze and cmd/ze imports this package, so linking it here is an
// import cycle. The 13 registrations reachable from this package all sit under a
// tree node with children, so none of them reproduces the shape. The synthetic
// subtest registers one that does, and the live path is covered end to end by
// test/ui/cli-verb-daemon-dispatch.ci and test/ui/debug-enable-show.ci.
func TestRegisteredLocalCommandsStayReachable(t *testing.T) {
	entries := cmd.ListLocal()
	if len(entries) < 10 {
		t.Fatalf("registered local commands = %d, want >= 10: the registry is empty, so this test proves nothing", len(entries))
	}

	exercised := 0
	for _, entry := range entries {
		words := strings.Fields(entry.Path)
		if len(words) < 2 {
			continue // a bare verb is a root dispatch, not a verb dispatch
		}
		exercised++
		t.Run(entry.Path, func(t *testing.T) {
			for _, argv := range [][]string{words, append(append([]string{}, words...), "a-value")} {
				res, _ := resolveForTest(t, argv, words[0])
				handler, _ := matchLocalForTest(t, res.Local, res.LocalValues)
				if handler == nil {
					t.Errorf("`ze %s` reaches no local handler: Local=%q LocalValues=%q, but %q is registered", strings.Join(argv, " "), res.Local, res.LocalValues, entry.Path)
				}
			}
		})
	}
	if exercised < 10 {
		t.Errorf("multi-word local commands exercised = %d, want >= 10", exercised)
	}

	t.Run("under a declared leaf the tree does not extend", func(t *testing.T) {
		defer cmd.ResetLocalForTest()

		leaf := declaredChildlessNode(t)
		path := textbuf.Join(leaf, " ") + " profile"
		cmd.MustRegisterLocal(path, func(cmd.ValidatedArgs) int { return 0 })

		argv := append(append([]string{}, leaf...), "profile", "name", "default")
		res, _ := resolveForTest(t, argv, leaf[0])
		handler, args := matchLocalForTest(t, res.Local, res.LocalValues)
		if handler == nil {
			t.Fatalf("`ze %s` reaches no local handler: Local=%q LocalValues=%q, but %q is registered", strings.Join(argv, " "), res.Local, res.LocalValues, path)
		}
		if len(args) != 2 || args[0] != "name" || args[1] != "default" {
			t.Errorf("handler args = %q, want [name default]", args)
		}
	})
}

// shadowedDeclaredChildren returns, for every LOCAL registration this binary
// holds, the absolute paths of the ze:commands declared BELOW it -- the paths a
// longest-prefix local lookup captures without being registered for them.
//
// THE SELECTION SOURCE IS THE AUTHORED YANG TREE, NOT THE RPC REGISTRY THE FIX
// KEYS ON. cli.IsDeclaredCommand, which is what cmd.LookupLocal asks, reads
// AllCLIRPCs x cli.WireToPaths. cli.YANGCommandTree is yang.BuildCommandTree over
// the module text: a node carries WireMethod because a `ze:command` statement is
// written on its container, and no registration is consulted. A child this
// binary's build tags left unregistered is therefore still listed here, and the
// case fails rather than disappearing -- which is the whole point, because a
// child nothing serves must still not be answered by an interface-name lookup.
//
// A CHILD THAT HOLDS ITS OWN LOCAL REGISTRATION IS NOT SHADOWED, AND IS LEFT
// OUT. longestLocalPrefix (internal/component/command/registry/registry.go)
// walks the words from the longest prefix down, so the registration AT the
// child answers it and the one above it is never consulted: the capture this
// test names cannot happen there. `show plugin declarations config` is that
// shape -- internal/component/plugin/register.go registers it beside `show
// plugin declarations`, and both are offline commands no built-in RPC declares,
// so the daemon-dispatch question the caller's second assertion asks does not
// arise for it either.
func shadowedDeclaredChildren(t *testing.T) map[string][]string {
	t.Helper()

	served := make(map[string]struct{}, len(localAtStartup))
	for _, entry := range localAtStartup {
		served[entry.Path] = struct{}{}
	}

	out := make(map[string][]string)
	for _, entry := range localAtStartup {
		node := yangTreeForTest(t)
		for word := range strings.FieldsSeq(entry.Path) {
			if node == nil {
				break
			}
			node = node.Children[word]
		}
		if node == nil {
			continue // local-only path, nothing in YANG below it
		}
		var walk func(n *cli.Command, path []string)
		walk = func(n *cli.Command, path []string) {
			if len(path) > 0 && n.WireMethod != "" {
				childPath := entry.Path + " " + strings.Join(path, " ")
				if _, ownRegistration := served[childPath]; !ownRegistration {
					out[entry.Path] = append(out[entry.Path], childPath)
				}
			}
			for name, child := range n.Children {
				walk(child, append(append([]string{}, path...), name))
			}
		}
		walk(node, nil)
		slices.Sort(out[entry.Path])
	}
	return out
}

// VALIDATES: a command declared BELOW a locally registered path is not answered
// by that path's handler, whether it is typed bare or with a value after it.
// PREVENTS: longest-prefix local lookup handing a short registration the whole
// subtree below it. `show interface` is registered at two words
// (internal/component/iface/cli/register.go) while ze-iface-interface-cmd.yang
// declares seven commands under it, so all seven reached cmdShow
// (internal/component/iface/cli/show.go), which reads args[0] as an interface
// NAME: `ze show interface brief` looked for an interface called "brief", and
// the same for scan, type, errors, rate, name <n> detail and name <n> counters.
// Every one of them is published in docs/guide/command-reference.md.
//
// THIS IS THE FAST PIN, NOT THE INDEPENDENT ORACLE. It asserts only that the
// local handler is refused; what the operator then GETS is the daemon's answer,
// and only the daemon can be asked for it. test/ui/cli-verb-daemon-dispatch.ci
// check 14 runs each of these argvs against a live daemon twice, once as
// `ze show interface <child>` and once as `ze cli -c "show interface <child>"`,
// and requires the two to agree.
func TestLocalHandlerDoesNotSwallowDeclaredChildren(t *testing.T) {
	shadowed := shadowedDeclaredChildren(t)
	total := 0
	for _, children := range shadowed {
		total += len(children)
	}
	if total == 0 {
		t.Fatal("no local registration in this binary has a ze:command declared below it: the shape this test pins cannot be built, so it proves nothing")
	}

	for local, children := range shadowed {
		for _, child := range children {
			words := strings.Fields(child)
			for _, argv := range [][]string{words, append(append([]string{}, words...), "a-value")} {
				t.Run(strings.Join(argv, " "), func(t *testing.T) {
					res, _ := resolveForTest(t, argv, words[0])
					handler, args := matchLocalForTest(t, res.Local, res.LocalValues)
					if handler != nil {
						t.Errorf("`ze %s` reached the handler registered at %q with args %q: a declared command was answered by the registration above it", strings.Join(argv, " "), local, args)
					}
					if !res.Declared {
						t.Errorf("`ze %s` does not resolve to a declared path (Path=%q): refusing the local handler leaves it with nothing to dispatch", strings.Join(argv, " "), res.Path)
					}
				})
			}
		}
	}
}

// declaredChildlessNode returns the absolute path of a `show` tree node that
// ends a declared command and has no children, which is the shape a local-only
// subcommand hangs below. The three properties are the search predicate, so a
// tree that stops holding such a node fails the test rather than passing over
// nothing.
func declaredChildlessNode(t *testing.T) []string {
	t.Helper()
	tree := verbTreeForTest(t, "show")
	names := make([]string, 0, len(tree.Children))
	for name := range tree.Children {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		child := tree.Children[name]
		if len(child.Children) > 0 {
			continue
		}
		if abs, declared := absoluteVerbPathForTest(t, "show", []string{name}); declared {
			return abs
		}
	}
	t.Fatal("no declared childless node in the `show` tree: the shape a local-only subcommand hangs below can no longer be built, so this test proves nothing")
	return nil
}

// VALIDATES: an offline fallback registered on an UNDECLARED grouping container
// makes that container dispatchable, so RunCommand serves it instead of printing
// its subcommands and exiting 1.
//
// THE FALLBACK REGISTRATION HERE IS SYNTHETIC, AND SO IS THE SHAPE IT PINS. No
// production registration has all three of (no ze:command, children in the verb
// tree, a registered offline fallback), so do not go hunting for the real one.
// Both live fallbacks cover a DECLARED path and reach Dispatchable through its
// Declared branch instead:
//
//	`show host`    internal/plugins/host/register.go     -> ze-host:show-all
//	`show crashes` internal/plugins/crashes/register.go  -> ze-crashes:show-crashes
//
// The fallback branch of Resolution.Dispatchable is therefore unreachable from
// today's registrations. It is kept as insurance for the next plugin that
// registers one before declaring its path, and this test is what keeps it
// working. Checked 2026-08-08.
//
// PREVENTS: the regression that made the offline fallback (internal/plugins/host)
// unreachable through `ze show host` when `container host` still declared no
// ze:command. RunCommand gated its subcommand-list branch on Declared alone,
// printed the list and exited 1, and the fallback lookup two lines above it
// changed nothing.
//
// the Valid / not-Declared / has-children assertions this test used
// to make against the hardcoded `show host` are not dropped. They are the
// SELECTION PREDICATE of undeclaredGroupingContainer below, which fails the test
// when no node in the live tree satisfies them. `show host` gained a ze:command
// on 2026-08-08, so a hardcoded path here would now assert about a case it no
// longer covers.
func TestSyntheticOfflineFallbackBeatsGroupingContainer(t *testing.T) {
	defer cmd.ResetLocalForTest()

	path, res := undeclaredGroupingContainer(t)
	joined := strings.Join(path, " ")
	t.Logf("grouping container under test: `%s`", joined)

	if res.dispatchable() {
		t.Fatalf("`%s` is dispatchable with no fallback registered", joined)
	}

	cmd.MustRegisterOfflineDataFallback(joined, func(cmd.ValidatedArgs, cmd.DaemonUnanswered) cmd.LocalAnswer { return cmd.LocalAnswer{} })
	if !res.dispatchable() {
		t.Errorf("`%s` is not dispatchable with an offline fallback registered: RunCommand will print its subcommands and exit 1 instead of serving it", joined)
	}

	// The fallback is longest-prefix, so it also covers a trailing argument an
	// operator types with no daemon running.
	sub, ok := resolveForTest(t, append(append([]string{}, path...), "no-such-child"), "show")
	if !ok {
		t.Fatalf("`ze %s no-such-child` does not resolve", joined)
	}
	if !sub.dispatchable() {
		t.Errorf("`ze %s no-such-child` is not dispatchable: the fallback lookup is not longest-prefix", joined)
	}
}

// undeclaredGroupingContainer finds a `show` subtree node that has children and
// that no registered command declares, and returns its absolute path with the
// resolution for it. The three properties the caller needs -- resolves, Valid,
// not Declared, children present -- are the search predicate, so a tree that
// stops holding such a node fails the test rather than passing over nothing.
func undeclaredGroupingContainer(t *testing.T) ([]string, Resolution) {
	t.Helper()
	tree := verbTreeForTest(t, "show")
	var walk func(node *cli.Command, rel []string) ([]string, Resolution, bool)
	walk = func(node *cli.Command, rel []string) ([]string, Resolution, bool) {
		names := make([]string, 0, len(node.Children))
		for name := range node.Children {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			child := node.Children[name]
			if len(child.Children) == 0 {
				continue
			}
			childRel := append(append([]string{}, rel...), name)
			argv := append([]string{"show"}, childRel...)
			if res, ok := resolveForTest(t, argv, "show"); ok && res.Valid && !res.Declared {
				return argv, res, true
			}
			if p, res, ok := walk(child, childRel); ok {
				return p, res, true
			}
		}
		return nil, Resolution{}, false
	}
	path, res, ok := walk(tree, nil)
	if !ok {
		t.Fatal("no undeclared grouping container in the `show` tree: the fallback branch of Resolution.Dispatchable can no longer be exercised, so either delete it or restore a case that reaches it")
	}
	return path, res
}

// VALIDATES: a local handler registered at a path whose last word is a format
// keyword is still reached.
// PREVENTS: resolveCommand's `every word was the format keyword` early return
// shadowing the local registry. resolveCommand answers ok=false there, and
// RunCommand consults matchLocalHandler BEFORE that verdict for exactly this
// case; checking ok first would answer `unknown show command: json`.
func TestLocalHandlerWithFormatKeywordPathStillRuns(t *testing.T) {
	defer cmd.ResetLocalForTest()

	called := false
	if err := cmd.RegisterLocal("show json", func(cmd.ValidatedArgs) int {
		called = true
		return 7
	}); err != nil {
		t.Fatal(err)
	}

	if code := RunCommand([]string{"show", "json"}, "show"); code != 7 {
		t.Errorf("RunCommand(`ze show json`) = %d, want 7", code)
	}
	if !called {
		t.Error("the local handler registered at `show json` was never called")
	}
}

// VALIDATES: item 18 of the CLI rationalization: a trailing output-format word
// typed after a local command whose path does not end in it is the format,
// as on the daemon route: `ze show <cmd> json` runs as `ze show <cmd> | json`,
// renders the handler's payload as JSON, and never hands the handler `json`
// as an argument. A handler that prints its own answer cannot take that
// chain, so the line is refused rather than the format dropped.
// PREVENTS: `ze show interface json` reaching the handler as
// `| limit name json` and answering "unknown interface json".
// METHOD: synthetic local commands reached through RunCommand, stdout read
// from a pipe.
func TestLocalFormatWordBecomesThePipe(t *testing.T) {
	defer cmd.ResetLocalForTest()

	var tokens []string
	var operations []cmd.PipeOperation
	ran := false
	if err := cmd.RegisterLocalAnswer("show fmtprobe", func(validated cmd.ValidatedArgs) cmd.LocalAnswer {
		ran, tokens, operations = true, validated.Tokens(), validated.PipeOperations()
		return cmd.LocalAnswer{Payload: map[string]any{"probe": []map[string]any{{"name": "one"}}}}
	}, cmd.RenderLocalAnswer); err != nil {
		t.Fatal(err)
	}

	// The bare format word, and the chain typed in argv, whose last word the
	// client also reads as the format: both render the payload as JSON once.
	for _, argv := range [][]string{{"show", "fmtprobe", "json"}, {"show", "fmtprobe", "|", "json"}} {
		ran, tokens, operations = false, nil, nil
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		saved := os.Stdout
		os.Stdout = writer
		code := RunCommand(argv, "show")
		os.Stdout = saved
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		out, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if code != 0 || !ran {
			t.Fatalf("RunCommand(%q) = %d, handler ran %v; want 0 and the handler run", argv, code, ran)
		}
		if len(tokens) != 0 || len(operations) != 0 {
			t.Errorf("%q: handler got tokens %q and operations %v; want neither: `json` is the format", argv, tokens, operations)
		}
		// `| json` unwraps a single-key wrapper holding a list on every route
		// (command.applyJSON), so the rows arrive as a bare array.
		var decoded []map[string]string
		if err := json.Unmarshal(out, &decoded); err != nil {
			t.Fatalf("%q printed %q, want the payload's rows as JSON: %v", argv, out, err)
		}
		if len(decoded) != 1 || decoded[0]["name"] != "one" {
			t.Errorf("%q: JSON answer = %v, want the handler's rows", argv, decoded)
		}
	}

	printed := false
	if err := cmd.RegisterLocal("show plainprobe", func(cmd.ValidatedArgs) int {
		printed = true
		return 0
	}); err != nil {
		t.Fatal(err)
	}
	if code := RunCommand([]string{"show", "plainprobe", "json"}, "show"); code != 1 {
		t.Errorf("RunCommand(`ze show plainprobe json`) = %d, want 1: its handler prints its own answer", code)
	}
	if printed {
		t.Error("a handler that prints its own answer ran with the `| json` chain dropped")
	}
}

// VALIDATES: three commands the interop harness names resolve from a shell
// argv, one by one so a failure says which one.
//
// IT DOES NOT PROTECT THE HARNESS, AND NOTHING HERE DOES. Every scenario query
// now goes through the native interop runner, which dispatches `ze cli -c` and
// therefore never enters RunCommand at all. `show isis neighbor` is asked of
// FRR's vtysh, not of ze. `show rib` (the base of `show rib bgp | status`)
// and `show bgp` (the command the RADIUS checks in
// internal/le/interoplab/radius/checkers.go expect the operator profile to
// deny, and the parent of `show bgp peer`, which the session-state waits in
// internal/le/interoplab/bgp/checkers.go and the per-peer BGP checks send) are
// live harness queries, and they reach the daemon by the `ze cli -c` path this
// test does not exercise.
//
// So read this as three named paths kept resolving, no more. A regression in
// the verb form would go unnoticed by the interop suite; what covers the verb
// form end to end is test/ui/cli-verb-daemon-dispatch.ci.
func TestInteropHarnessCommandsResolve(t *testing.T) {
	for _, path := range []string{
		"show rib",
		"show bgp",
		"show isis neighbor",
	} {
		t.Run(path, func(t *testing.T) {
			res, ok := resolveForTest(t, strings.Fields(path), "show")
			if !ok || !res.Valid || !res.Declared {
				t.Fatalf("`ze %s` does not resolve (ok=%v valid=%v declared=%v)", path, ok, res.Valid, res.Declared)
			}
			if got := textbuf.Join(res.Path, " "); got != path {
				t.Errorf("dispatch path = %q, want %q", got, path)
			}
		})
	}
}

// VALIDATES: a read-only command rooted under another verb keeps its own root
// when it is reached through `ze show`.
// PREVENTS: rebuilding the absolute path by always prefixing the verb, which
// would send `show monitor ping` to a daemon keyed on `monitor ping`.
// verbContextPath carries such a path into the show tree unchanged, so
// AbsoluteVerbPath must carry it back out unchanged.
func TestReadOnlyCommandUnderShowKeepsItsRoot(t *testing.T) {
	res, ok := resolveForTest(t, []string{"show", "monitor", "ping"}, "show")
	if !ok || !res.Valid {
		t.Fatalf("`ze show monitor ping` does not resolve (ok=%v valid=%v)", ok, res.Valid)
	}
	if got := textbuf.Join(res.Path, " "); got != "monitor ping" {
		t.Errorf("dispatch path = %q, want %q", got, "monitor ping")
	}
}

// VALIDATES: a locally handled command reached through the verb keeps its `show`
// prefix, finds its handler, and hands the handler the flag typed after it.
// PREVENTS: `ze show version` losing its `show` prefix and missing the local
// handler, which is registered under the absolute path; and the flag being
// dropped on the way there.
//
// IT ASSERTS THE CALL, NOT THE INTERMEDIATE SHAPE, and the difference matters
// because res.Local is not where the flag gets separated. extractLocalValues
// passes endsCommand=nil, so the trailing branch never runs on the local path
// and `--extended` stays inside res.Local (["show","version","--extended"]),
// with res.LocalValues empty. What ends the path at the registered key is
// cmd.LookupLocal's own longest-prefix match, which returns `--extended` as
// the handler's argument. Asserting res.Local would therefore pin the shape of
// an intermediate that carries the flag either way, and would say nothing about
// whether the handler ever got it.
//
// The flag is one this test declares on the path (registry.RegisterCommandFlags):
// every local route refuses a flag its path does not declare before any
// handler runs (command.RefuseUndeclaredFlags), so only a declared flag can
// reach a handler, and `show version` itself declares none (its `--extended`
// is retired, fixed with `show version | extensive`).
func TestLocalHandlerUnderVerbGetsItsFlag(t *testing.T) {
	defer cmd.ResetLocalForTest()
	const path, flag = "show version", "--probe"
	prior := cmdregistry.CommandFlags(path)
	t.Cleanup(func() { cmdregistry.RegisterCommandFlags(path, prior) })
	cmdregistry.RegisterCommandFlags(path, []cmdregistry.FlagSpec{{Name: flag, Description: "a flag this test declares"}})

	var got []string
	if err := cmd.RegisterLocal(path, func(validated cmd.ValidatedArgs) int {
		args := validated.Tokens()
		got = args
		return 3
	}); err != nil {
		t.Fatal(err)
	}

	if code := RunCommand([]string{"show", "version", flag}, "show"); code != 3 {
		t.Errorf("RunCommand(`ze show version %s`) = %d, want 3: the local handler was not reached", flag, code)
	}
	if len(got) != 1 || got[0] != flag {
		t.Errorf("handler args = %v, want [%s]", got, flag)
	}
}

// VALIDATES: ExtractOutputFormat removes trailing format keyword.
// PREVENTS: format extraction breaking command dispatch.
func TestExtractOutputFormat(t *testing.T) {
	tests := []struct {
		name       string
		words      []string
		wantWords  []string
		wantFormat string
	}{
		{"json suffix", []string{"peer", "list", "json"}, []string{"peer", "list"}, "json"},
		{"yaml suffix", []string{"peer", "list", "yaml"}, []string{"peer", "list"}, "yaml"},
		{"table suffix", []string{"peer", "list", "table"}, []string{"peer", "list"}, "table"},
		{"no format", []string{"peer", "list"}, []string{"peer", "list"}, ""},
		{"format in middle", []string{"peer", "json", "list"}, []string{"peer", "json", "list"}, ""},
		{"only format", []string{"json"}, nil, "json"},
		{"empty", nil, nil, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			words, format := extractOutputFormat(tt.words)
			if format != tt.wantFormat {
				t.Errorf("format = %q, want %q", format, tt.wantFormat)
			}
			if len(words) != len(tt.wantWords) {
				t.Errorf("words = %v, want %v", words, tt.wantWords)
				return
			}
			for i, w := range words {
				if w != tt.wantWords[i] {
					t.Errorf("words[%d] = %q, want %q", i, w, tt.wantWords[i])
				}
			}
		})
	}
}

// VALIDATES: looksLikeSelector matches IPv4, IPv6, and glob patterns.
// PREVENTS: IPv6 peer selectors not being recognized.
func TestLooksLikeSelector(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"127.0.0.1", true},
		{"192.168.*.*", true},
		{"*", true},
		{"::1", true},
		{"2001:db8::1", true},
		{"fe80::1%eth0", true},
		{"as65001", true},
		{"AS64512", true},
		{"as", false},
		{"assign", false},
		{"asset", false},
		{"peer-name", false},
		{"show", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := looksLikeSelector(tt.input)
			if got != tt.want {
				t.Errorf("looksLikeSelector(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// VALIDATES: DescribeCommand returns description or summarizes children.
// PREVENTS: garbled help output for group commands.
func TestDescribeCommand(t *testing.T) {
	// Leaf with description.
	leaf := &cli.Command{ShortHelp: "Show BGP peers"}
	if got := DescribeCommand(leaf); got != "Show BGP peers" {
		t.Errorf("leaf desc = %q, want %q", got, "Show BGP peers")
	}

	// Group with children.
	group := &cli.Command{
		Children: map[string]*cli.Command{
			"bgp":  {},
			"peer": {},
		},
	}
	got := DescribeCommand(group)
	want := "subcommands: bgp, peer"
	if got != want {
		t.Errorf("group desc = %q, want %q", got, want)
	}

	// Empty node.
	empty := &cli.Command{}
	if got := DescribeCommand(empty); got != "" {
		t.Errorf("empty desc = %q, want empty", got)
	}
}

// VALIDATES: suggestFromTree returns suggestions for typos.
// PREVENTS: missing "did you mean?" hints for unknown commands.
func TestSuggestFromTree(t *testing.T) {
	tree := &cli.Command{
		Children: map[string]*cli.Command{
			"peer":    {ShortHelp: "Peer commands"},
			"summary": {ShortHelp: "Summary"},
		},
	}

	// Close match should suggest.
	got := suggestFromTree("pear", tree)
	if got != "peer" {
		t.Errorf("suggestFromTree(pear) = %q, want %q", got, "peer")
	}

	// Nil tree children.
	got = suggestFromTree("anything", &cli.Command{})
	if got != "" {
		t.Errorf("suggestFromTree(nil children) = %q, want empty", got)
	}
}

// VALIDATES: RegisterLocalCommand stores handler and RunCommand dispatches it.
// PREVENTS: local handler registration silently failing.
func TestRegisterLocalCommandAndDispatch(t *testing.T) {
	// Clean up after test.
	defer cmd.ResetLocalForTest()

	called := false
	err := cmd.RegisterLocal("test cmd", func(cmd.ValidatedArgs) int {
		called = true
		return 42
	})
	if err != nil {
		t.Fatalf("RegisterLocal returned error: %v", err)
	}

	if !cmd.HasLocal("test cmd") {
		t.Fatal("handler not found in registry")
	}
	handler, _ := lookupLocalForTest(t, []string{"test", "cmd"})
	if handler == nil {
		t.Fatal("LookupLocal returned nil")
	}
	code := handler(commandtest.Args())
	if !called {
		t.Error("handler was not called")
	}
	if code != 42 {
		t.Errorf("handler returned %d, want 42", code)
	}
}

// VALIDATES: RegisterLocalCommand rejects empty path.
// PREVENTS: empty key in localHandlers map causing silent misdispatch.
func TestRegisterLocalCommandEmptyPath(t *testing.T) {
	err := cmd.RegisterLocal("", func(cmd.ValidatedArgs) int { return 0 })
	if err == nil {
		t.Error("expected error for empty path, got nil")
		cmd.ResetLocalForTest() // cleanup
	}
}

// VALIDATES: RegisterLocalCommand rejects nil handler.
// PREVENTS: nil function call panic at dispatch time.
func TestRegisterLocalCommandNilHandler(t *testing.T) {
	err := cmd.RegisterLocal("test nil", nil)
	if err == nil {
		t.Error("expected error for nil handler, got nil")
		cmd.ResetLocalForTest() // cleanup
	}
}

// VALIDATES: RegisterLocalCommand overwrites existing entry.
// PREVENTS: stale handlers persisting after re-registration.
func TestRegisterLocalCommandOverwrite(t *testing.T) {
	defer cmd.ResetLocalForTest()

	first := false
	second := false

	if err := cmd.RegisterLocal("overwrite", func(cmd.ValidatedArgs) int {
		first = true
		return 1
	}); err != nil {
		t.Fatal(err)
	}

	if err := cmd.RegisterLocal("overwrite", func(cmd.ValidatedArgs) int {
		second = true
		return 2
	}); err != nil {
		t.Fatal(err)
	}

	handler, _ := lookupLocalForTest(t, []string{"overwrite"})
	if handler == nil {
		t.Fatal("LookupLocal returned nil after overwrite")
	}
	code := handler(commandtest.Args())
	if first {
		t.Error("first handler was called after overwrite")
	}
	if !second {
		t.Error("second handler was not called")
	}
	if code != 2 {
		t.Errorf("handler returned %d, want 2", code)
	}
}

// VALIDATES: matchLocalHandler finds longest prefix and passes remaining args.
// PREVENTS: wrong prefix matching or lost arguments.
func TestMatchLocalHandler(t *testing.T) {
	defer cmd.ResetLocalForTest()

	// Register handlers for testing.
	short := func(cmd.ValidatedArgs) int { return 1 }
	long := func(cmd.ValidatedArgs) int { return 2 }
	if err := cmd.RegisterLocal("show bgp", short); err != nil {
		t.Fatal(err)
	}
	if err := cmd.RegisterLocal("show bgp decode", long); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		words    []string
		values   []string
		wantCode int // -1 means no match (nil handler)
		wantArgs []string
	}{
		{"exact match", []string{"show", "bgp", "decode"}, nil, 2, nil},
		{"prefix with remaining args", []string{"show", "bgp", "decode", "--update", "FF"}, nil, 2, []string{"--update", "FF"}},
		{"shorter prefix", []string{"show", "bgp", "foo"}, nil, 1, []string{"foo"}},
		{"longest wins over shorter", []string{"show", "bgp", "decode", "x"}, nil, 2, []string{"x"}},
		{"with selector", []string{"show", "bgp", "decode"}, []string{"1.2.3.4"}, 2, []string{"1.2.3.4"}},
		{"args and selector", []string{"show", "bgp", "decode", "x"}, []string{"1.2.3.4"}, 2, []string{"x", "1.2.3.4"}},
		// A trailing multi-value grammar reaches a local handler as separate
		// arguments, in the order typed. Joining them into one string and
		// splitting it again would lose a value that carries a space.
		{"several values", []string{"show", "bgp", "decode"}, []string{"count", "5"}, 2, []string{"count", "5"}},
		{"no match", []string{"unknown", "cmd"}, nil, -1, nil},
		{"empty words", nil, nil, -1, nil},
		{"single word no match", []string{"version"}, nil, -1, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, args := matchLocalForTest(t, tt.words, tt.values)
			if tt.wantCode == -1 {
				if handler != nil {
					t.Error("expected nil handler, got non-nil")
				}
				return
			}
			if handler == nil {
				t.Fatal("expected handler, got nil")
			}
			code := handler(commandtest.Args())
			if code != tt.wantCode {
				t.Errorf("handler returned %d, want %d", code, tt.wantCode)
			}
			if len(args) != len(tt.wantArgs) {
				t.Errorf("args = %v, want %v", args, tt.wantArgs)
				return
			}
			for i, a := range args {
				if a != tt.wantArgs[i] {
					t.Errorf("args[%d] = %q, want %q", i, a, tt.wantArgs[i])
				}
			}
		})
	}
}
