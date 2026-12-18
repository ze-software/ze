// VALIDATES: DeclaredForCommand resolves the registry channel and the plugin
// channel by path length TOGETHER, and answers what the same declarations would
// leave in the registries inside a running daemon.
// PREVENTS: a command that declares its own answer publishing an ancestor's,
// which would put a parent table's route columns and address fields on a
// child command such as `show rib rpf`.

package command

import (
	"net"
	"slices"
	"testing"

	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// declarationOwner is the plugin name the daemon half of these tests writes
// under, and the name RegisterPluginShapes takes a declaration back under.
const declarationOwner = "declaring-plugin"

// TestDeclaredPrefersTheExactPathOverAnAncestor pins the ORDER the two channels
// resolve in, over the three commands of BLOCKER 1 and not only over them.
//
// The registry holds a declaration on an ANCESTOR and the plugin declares the
// command itself. A daemon answers the plugin's, because registerPluginShapes
// writes it into the registry at the exact path and the resolution is longest
// path wins. A reader that consults the plugin only when the registry answered
// nothing answers the ancestor's, which is a different answer for one command.
func TestDeclaredPrefersTheExactPathOverAnAncestor(t *testing.T) {
	resetDeclarations(t)

	RegisterShape([]string{"show demo"}, ShapeTab)
	RegisterColumns([]string{"show demo"},
		ColumnOrder{"peer", "prefix", "next-hop"})
	RegisterAddressFields([]string{"show demo"}, "peer", "next-hop")

	registerDeclaringPlugin(t, rpc.CommandDecl{Name: "show demo help", Shape: "doc"})

	declared := DeclaredForCommand("show demo help")
	if !declared.ShapeDeclared || declared.Shape != ShapeDoc {
		t.Errorf("shape = %v (declared %v), and the plugin declares doc on the command itself",
			declared.Shape, declared.ShapeDeclared)
	}
	if len(declared.Columns) != 0 {
		t.Errorf("column orders = %v, and the command declares none: an ancestor's order is not its own",
			declared.Columns)
	}
	if len(declared.AddressFields) != 0 {
		t.Errorf("address fields = %v, and the command declares none: `| resolve` would decorate a field it does not write",
			declared.AddressFields)
	}
}

// TestDeclaredMatchesTheRegistriesADaemonWrites is the same tree of
// declarations, read the way a RUNNING daemon reads it: the plugin's Stage 1
// message goes into the registries through the write path the plugin server
// uses, and the three registry readers are asked directly.
//
// The two tests together are the claim. A reader that answers something the
// daemon does not is a catalog promising an operator an answer no running
// command gives.
func TestDeclaredMatchesTheRegistriesADaemonWrites(t *testing.T) {
	resetDeclarations(t)

	RegisterShape([]string{"show demo"}, ShapeTab)
	RegisterColumns([]string{"show demo"},
		ColumnOrder{"peer", "prefix", "next-hop"})
	RegisterAddressFields([]string{"show demo"}, "peer", "next-hop")

	if err := RegisterPluginShapes(declarationOwner, []PluginShape{
		{Command: "show demo help", Shape: ShapeDoc},
	}); err != nil {
		t.Fatalf("the daemon's own write path refused the declaration: %v", err)
	}

	if shape, declared := ShapeForCommand("show demo help"); !declared || shape != ShapeDoc {
		t.Errorf("the daemon holds shape %v (declared %v), want doc", shape, declared)
	}
	if orders := ColumnsForCommand("show demo help"); len(orders) != 0 {
		t.Errorf("the daemon holds column orders %v, want none", orders)
	}
	if fields := AddressFieldsForCommand("show demo help"); len(fields) != 0 {
		t.Errorf("the daemon holds address fields %v, want none", fields)
	}
}

// TestDeclaredKeepsAnAncestorPluginDeclaration is the other half of the same
// rule. A command the plugin does NOT declare still inherits the nearest
// declared ancestor, on the plugin channel as on the registry one, because that
// is what the registries do once the declaration is written into them.
func TestDeclaredKeepsAnAncestorPluginDeclaration(t *testing.T) {
	resetDeclarations(t)

	registerDeclaringPlugin(t, rpc.CommandDecl{
		Name:          "show demo",
		Shape:         "tab",
		Columns:       []string{"prefix", "asn"},
		AddressFields: []string{"prefix"},
	})

	declared := DeclaredForCommand("show demo rows")
	if !declared.ShapeDeclared || declared.Shape != ShapeTab {
		t.Errorf("shape = %v (declared %v), want the ancestor's tab", declared.Shape, declared.ShapeDeclared)
	}
	if len(declared.Columns) != 1 || !slices.Equal(declared.Columns[0], []string{"prefix", "asn"}) {
		t.Errorf("column orders = %v, want the ancestor's [prefix asn]", declared.Columns)
	}
	if !slices.Equal(declared.AddressFields, []string{"prefix"}) {
		t.Errorf("address fields = %v, want the ancestor's [prefix]", declared.AddressFields)
	}
}

// TestDeclaredPassesOverADeclarationWithNoShape pins the one CommandDecl a
// daemon writes nothing for, and it is the only one a daemon accepts: a shape
// that is empty, with no column and no address field beside it. Anything else
// with no shape, and any shape ParseAnswerShape does not know, is refused by
// validateShapeDecls (internal/component/plugin/server/startup.go), and that
// refusal fails the plugin's WHOLE Stage 1 registration.
//
// registerPluginShapes writes nothing for this declaration, so the command
// reaches no registry and inherits its nearest declared ancestor. A reader that
// took the declaration as a barrier would publish NO column order for a command
// a running daemon renders with its ancestor's.
func TestDeclaredPassesOverADeclarationWithNoShape(t *testing.T) {
	resetDeclarations(t)

	RegisterShape([]string{"show demo"}, ShapeTab)
	RegisterColumns([]string{"show demo"}, ColumnOrder{"peer", "prefix"})

	registerDeclaringPlugin(t, rpc.CommandDecl{Name: "show demo help"})

	declared := DeclaredForCommand("show demo help")
	if !declared.ShapeDeclared || declared.Shape != ShapeTab {
		t.Errorf("shape = %v (declared %v), want the ancestor's tab: a declaration with no shape reaches no registry",
			declared.Shape, declared.ShapeDeclared)
	}
	if len(declared.Columns) != 1 || !slices.Equal(declared.Columns[0], []string{"peer", "prefix"}) {
		t.Errorf("column orders = %v, want the ancestor's: a declaration with no shape reaches no registry",
			declared.Columns)
	}
}

// TestDeclaredAliasesTakeTheLongestDeclaredPath pins the alias channel to the
// resolution the other three already use: the longest declared path answers,
// and a shorter one is SHADOWED rather than added to it.
//
// A daemon writes the plugin's alias into the registry at the plugin's own
// path, and lookupAlias reads one path only. A reader that added the plugin's
// aliases to whatever the registry answered for an ancestor would publish
// `show demo rows | brief` over a payload that carries no such rows.
func TestDeclaredAliasesTakeTheLongestDeclaredPath(t *testing.T) {
	resetDeclarations(t)

	RegisterAliases([]string{"show demo"},
		Alias{Name: "brief", Description: "The aggregates alone", Expansion: "select local-as"})

	registerDeclaringPluginAliases(t,
		[]rpc.CommandDecl{{Name: "show demo rows", Shape: "tab"}},
		[]rpc.PipeDecl{{
			Command:     "show demo rows",
			Name:        "peers",
			Description: "The peer rows alone",
			Expansion:   "select peers",
		}})

	names := aliasNames(DeclaredForCommand("show demo rows"))
	if !slices.Equal(names, []string{"peers"}) {
		t.Errorf("aliases = %v, want the plugin's own: the ancestor's sits on a shorter path", names)
	}
}

// TestDeclaredAliasesStopAtAPluginBarrier pins the read side of aliasBarriers
// (alias.go). A command the same plugin declares BELOW its alias path answers
// no alias at all, because the daemon writes an empty declaration there and
// nothing above it is read.
//
// The in-tree alias on the ancestor is what makes this discriminating: a reader
// that only skipped the PLUGIN's alias would still publish `brief` here, and
// a running daemon publishes neither.
func TestDeclaredAliasesStopAtAPluginBarrier(t *testing.T) {
	resetDeclarations(t)

	RegisterAliases([]string{"show demo"},
		Alias{Name: "brief", Description: "The aggregates alone", Expansion: "select local-as"})

	// The alias sits on `show demo`, and the plugin declares both commands:
	// validatePipeDecls (internal/component/plugin/server/startup.go) refuses an
	// alias on a command its own message does not declare.
	registerDeclaringPluginAliases(t,
		[]rpc.CommandDecl{
			{Name: "show demo", Shape: "tab"},
			{Name: "show demo rows", Shape: "tab"},
		},
		[]rpc.PipeDecl{{
			Command:     "show demo",
			Name:        "peers",
			Description: "The peer rows alone",
			Expansion:   "select peers",
		}})

	if names := aliasNames(DeclaredForCommand("show demo rows")); len(names) != 0 {
		t.Errorf("aliases = %v, want none: the plugin's declaration is a barrier on this command", names)
	}
	if names := aliasNames(DeclaredForCommand("show demo")); !slices.Equal(names, []string{"brief", "peers"}) {
		t.Errorf("aliases = %v, want both: the barrier sits below this path, not on it", names)
	}
}

// aliasNames answers the alias names of a declaration, which is what these
// tests assert on: the description and the expansion travel with the name.
func aliasNames(declared Declared) []string {
	names := make([]string, 0, len(declared.Aliases))
	for _, alias := range declared.Aliases {
		names = append(names, alias.Name)
	}
	return names
}

// registerDeclaringPluginAliases registers one plugin carrying both declaration
// lists. registerDeclaringPlugin covers the command list alone, which is what
// most of these tests need.
func registerDeclaringPluginAliases(t *testing.T, decls []rpc.CommandDecl, pipes []rpc.PipeDecl) {
	t.Helper()

	err := pluginregistry.Register(pluginregistry.Registration{
		Name:       declarationOwner,
		RunEngine:  func(net.Conn) int { return 0 },
		CLIHandler: func([]string) int { return 0 },
		Commands:   decls,
		Pipes:      pipes,
	})
	if err != nil {
		t.Fatalf("register the declaring plugin: %v", err)
	}
}

// resetDeclarations empties every registry these tests write, before and after,
// so a declaration never crosses into another test in this binary.
func resetDeclarations(t *testing.T) {
	t.Helper()

	clear := func() {
		ResetShapesForTest()
		ResetColumnsForTest()
		ResetAddressFieldsForTest()
		ResetAliasesForTest()
		ResetFailuresForTest()
		pluginregistry.Reset()
	}
	clear()
	t.Cleanup(clear)
}

// registerDeclaringPlugin registers one plugin carrying decls and nothing else.
// Register refuses a registration with no RunEngine and no CLIHandler, and
// neither is ever called: this gate reads the declaration, it does not run the
// plugin.
func registerDeclaringPlugin(t *testing.T, decls ...rpc.CommandDecl) {
	t.Helper()

	err := pluginregistry.Register(pluginregistry.Registration{
		Name:       declarationOwner,
		RunEngine:  func(net.Conn) int { return 0 },
		CLIHandler: func([]string) int { return 0 },
		Commands:   decls,
	})
	if err != nil {
		t.Fatalf("register the declaring plugin: %v", err)
	}
}

// TestDeclaredForCommandMergesFailuresWithoutInheritance verifies that offline
// DeclaredForCommand merges exact-path failure declarations from in-tree
// failureRegistry and compiled-in plugin Registration.Commands (visible and
// hidden, with or without Shape), applies declarationSite precedence at equal
// path, returns defensive clones, and never inherits from ancestor paths.
//
// VALIDATES: AC-1, AC-2, AC-3 offline failure lookup without prefix inheritance.
// PREVENTS: hidden or shapeless plugin commands losing their declared failures,
// or child commands inheriting parent failures in offline help and catalogs.
func TestDeclaredForCommandMergesFailuresWithoutInheritance(t *testing.T) {
	resetDeclarations(t)

	const (
		demoParentCmd = "show demo"
		demoPluginCmd = "show demo plugin"
		demoHiddenCmd = "request demo hidden replay"
		demoFloorCmd  = "show demo floor"
		demoBothCmd   = "show demo both"
	)

	inTreeFailure := CommandFailure{
		Message: "in-tree failure on parent",
		Fix:     "ze show status",
	}
	pluginVisibleFailure := rpc.CommandFailureDecl{
		Message: "plugin visible command failed",
		Why:     "The backing table is not initialized.",
		Fix:     "ze request plugin restart bgp-rib",
	}
	pluginHiddenFailure := rpc.CommandFailureDecl{
		Message: "hidden replay target missing",
		Fix:     "ze show bgp peer list",
	}
	pluginFloorOverride := rpc.CommandFailureDecl{
		Message: "plugin failure over empty floor",
		Fix:     "ze show demo floor",
	}
	pluginConflictFailure := rpc.CommandFailureDecl{
		Message: "plugin failure shadowed by in-tree",
		Fix:     "ze show demo both",
	}

	RegisterFailures([]string{demoParentCmd}, inTreeFailure)
	RegisterFailures([]string{demoFloorCmd})
	RegisterFailures([]string{demoBothCmd}, inTreeFailure)

	// Plugin commands intentionally omit Shape to prove failures resolve
	// independently of declaredByPlugin's shape walk.
	registerDeclaringPlugin(t,
		rpc.CommandDecl{
			Name:     demoPluginCmd,
			Failures: []rpc.CommandFailureDecl{pluginVisibleFailure},
		},
		rpc.CommandDecl{
			Name:     demoHiddenCmd,
			Failures: []rpc.CommandFailureDecl{pluginHiddenFailure},
		},
		rpc.CommandDecl{
			Name:     demoFloorCmd,
			Failures: []rpc.CommandFailureDecl{pluginFloorOverride},
		},
		rpc.CommandDecl{
			Name:     demoBothCmd,
			Failures: []rpc.CommandFailureDecl{pluginConflictFailure},
		},
	)

	// Exact in-tree path returns its failure, while its child inherits nothing.
	parentDeclared := DeclaredForCommand(demoParentCmd)
	if !slices.Equal(parentDeclared.Failures, []CommandFailure{inTreeFailure}) {
		t.Errorf("parent failures = %+v, want [%+v]", parentDeclared.Failures, inTreeFailure)
	}
	if child := DeclaredForCommand("show demo child"); len(child.Failures) != 0 {
		t.Errorf("child command inherited in-tree parent failures: %+v", child.Failures)
	}

	// Visible plugin command without Shape returns its failures; its child inherits nothing.
	visibleDeclared := DeclaredForCommand(demoPluginCmd)
	wantVisible := []CommandFailure{{
		Message: pluginVisibleFailure.Message,
		Why:     pluginVisibleFailure.Why,
		Fix:     pluginVisibleFailure.Fix,
	}}
	if !slices.Equal(visibleDeclared.Failures, wantVisible) {
		t.Errorf("visible plugin failures = %+v, want %+v", visibleDeclared.Failures, wantVisible)
	}
	if pluginChild := DeclaredForCommand("show demo plugin detail"); len(pluginChild.Failures) != 0 {
		t.Errorf("child command inherited plugin parent failures: %+v", pluginChild.Failures)
	}

	// A command whose node is hidden (ze:hidden) returns its failures on exact
	// lookup: the lookup is keyed by path and never reads the node.
	hiddenDeclared := DeclaredForCommand(demoHiddenCmd)
	wantHidden := []CommandFailure{{
		Message: pluginHiddenFailure.Message,
		Fix:     pluginHiddenFailure.Fix,
	}}
	if !slices.Equal(hiddenDeclared.Failures, wantHidden) {
		t.Errorf("hidden plugin failures = %+v, want %+v", hiddenDeclared.Failures, wantHidden)
	}

	// Empty in-tree floor yields to non-empty plugin declaration.
	floorDeclared := DeclaredForCommand(demoFloorCmd)
	wantFloor := []CommandFailure{{
		Message: pluginFloorOverride.Message,
		Fix:     pluginFloorOverride.Fix,
	}}
	if !slices.Equal(floorDeclared.Failures, wantFloor) {
		t.Errorf("floor path failures = %+v, want %+v", floorDeclared.Failures, wantFloor)
	}

	// Non-empty in-tree declaration wins over plugin declaration at equal path.
	bothDeclared := DeclaredForCommand(demoBothCmd)
	if !slices.Equal(bothDeclared.Failures, []CommandFailure{inTreeFailure}) {
		t.Errorf("both path failures = %+v, want in-tree [%+v]", bothDeclared.Failures, inTreeFailure)
	}

	// Defensive clone: mutating returned slice does not affect subsequent calls.
	bothDeclared.Failures[0].Message = "mutated"
	if again := DeclaredForCommand(demoBothCmd); !slices.Equal(again.Failures, []CommandFailure{inTreeFailure}) {
		t.Errorf("DeclaredForCommand returned non-cloned Failures slice: %+v", again.Failures)
	}
}

// TestDeclaredForCommandJoinsExamplesAcrossChannels verifies that
// ReadDeclarations().ForCommand merges exact-path example declarations from
// in-tree exampleRegistry and compiled-in plugin Registration.Commands
// (visible and hidden, with or without Shape), applies declarationSite
// precedence at equal path, returns defensive clones, never inherits from
// ancestor paths, and exposes every declared path via AllExamples.
//
// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- offline example join
// across both declaration channels with exact-path precedence.
// PREVENTS: hidden or shapeless plugin commands losing their declared examples,
// or child commands inheriting parent examples in offline help and catalogs.
func TestDeclaredForCommandJoinsExamplesAcrossChannels(t *testing.T) {
	t.Cleanup(EmptyExamplesForTest())
	snapshot := pluginregistry.Snapshot()
	pluginregistry.Reset()
	t.Cleanup(func() { pluginregistry.Restore(snapshot) })

	const (
		demoParentCmd = "show demo"
		demoPluginCmd = "show demo plugin"
		demoHiddenCmd = "request demo hidden replay"
		demoFloorCmd  = "show demo floor"
		demoBothCmd   = "show demo both"
	)

	inTreeExample := CommandExample{
		Command: demoParentCmd + " | json",
		Summary: "Show demo output as JSON.",
	}
	inTreeBothExample := CommandExample{
		Command: demoBothCmd + " | json",
		Summary: "In-tree example winning over plugin.",
	}
	pluginVisibleExample := rpc.CommandExampleDecl{
		Command: demoPluginCmd + " | table",
		Summary: "Show plugin output as a table.",
	}
	pluginHiddenExample := rpc.CommandExampleDecl{
		Command: demoHiddenCmd,
		Summary: "Replay hidden demo state.",
	}
	pluginFloorExample := rpc.CommandExampleDecl{
		Command: demoFloorCmd,
		Summary: "Plugin example overriding empty floor.",
	}
	pluginConflictExample := rpc.CommandExampleDecl{
		Command: demoBothCmd,
		Summary: "Plugin example shadowed by in-tree.",
	}

	RegisterExamples([]string{demoParentCmd}, inTreeExample)
	RegisterExamples([]string{demoFloorCmd})
	RegisterExamples([]string{demoBothCmd}, inTreeBothExample)

	registerDeclaringPlugin(t,
		rpc.CommandDecl{
			Name:     demoPluginCmd,
			Examples: []rpc.CommandExampleDecl{pluginVisibleExample},
		},
		rpc.CommandDecl{
			Name:     demoHiddenCmd,
			Examples: []rpc.CommandExampleDecl{pluginHiddenExample},
		},
		rpc.CommandDecl{
			Name:     demoFloorCmd,
			Examples: []rpc.CommandExampleDecl{pluginFloorExample},
		},
		rpc.CommandDecl{
			Name:     demoBothCmd,
			Examples: []rpc.CommandExampleDecl{pluginConflictExample},
		},
	)

	decls := ReadDeclarations()

	// Exact in-tree path hits; child inherits nothing.
	if got := decls.ForCommand(demoParentCmd).Examples; !slices.Equal(got, []CommandExample{inTreeExample}) {
		t.Errorf("parent examples = %+v, want [%+v]", got, inTreeExample)
	}
	if child := decls.ForCommand("show demo child").Examples; len(child) != 0 {
		t.Errorf("child inherited parent examples: %+v", child)
	}

	// Visible plugin command without Shape resolves; child inherits nothing.
	wantVisible := []CommandExample{{Command: pluginVisibleExample.Command, Summary: pluginVisibleExample.Summary}}
	if got := decls.ForCommand(demoPluginCmd).Examples; !slices.Equal(got, wantVisible) {
		t.Errorf("visible plugin examples = %+v, want %+v", got, wantVisible)
	}
	if child := decls.ForCommand("show demo plugin detail").Examples; len(child) != 0 {
		t.Errorf("child inherited plugin parent examples: %+v", child)
	}

	// A command whose node is hidden (ze:hidden) resolves on exact lookup: the
	// lookup is keyed by path and never reads the node.
	wantHidden := []CommandExample{{Command: pluginHiddenExample.Command, Summary: pluginHiddenExample.Summary}}
	if got := decls.ForCommand(demoHiddenCmd).Examples; !slices.Equal(got, wantHidden) {
		t.Errorf("hidden plugin examples = %+v, want %+v", got, wantHidden)
	}

	// Empty in-tree floor yields to non-empty plugin declaration.
	wantFloor := []CommandExample{{Command: pluginFloorExample.Command, Summary: pluginFloorExample.Summary}}
	if got := decls.ForCommand(demoFloorCmd).Examples; !slices.Equal(got, wantFloor) {
		t.Errorf("floor examples = %+v, want %+v", got, wantFloor)
	}

	// Non-empty in-tree declaration wins over plugin declaration at equal path.
	both := decls.ForCommand(demoBothCmd)
	if !slices.Equal(both.Examples, []CommandExample{inTreeBothExample}) {
		t.Errorf("both examples = %+v, want [%+v]", both.Examples, inTreeBothExample)
	}

	// Defensive clone check.
	both.Examples[0].Summary = "mutated"
	if again := decls.ForCommand(demoBothCmd).Examples; !slices.Equal(again, []CommandExample{inTreeBothExample}) {
		t.Errorf("ForCommand returned non-cloned Examples slice: %+v", again)
	}

	// AllExamples enumerates all five declared paths in sorted order.
	all := decls.AllExamples()
	gotPaths := make([]string, 0, len(all))
	for _, entry := range all {
		gotPaths = append(gotPaths, entry.Command)
	}
	wantPaths := []string{demoHiddenCmd, demoParentCmd, demoBothCmd, demoFloorCmd, demoPluginCmd}
	if !slices.Equal(gotPaths, wantPaths) {
		t.Errorf("AllExamples() paths = %v, want %v", gotPaths, wantPaths)
	}
}
