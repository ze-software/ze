// Design: docs/architecture/api/commands.md -- a compiled-in plugin's pipe operations and default selector recorded at init
// Related: declared_shapes_test.go -- the same channel for answer shapes

package command

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	declaredPipesProbe      = "show declared-pipes-probe"
	declaredPipesProbeChild = "show declared-pipes-probe child"
)

// declaredPipesProbeDecls is one compiled-in plugin's declarations: a command,
// its child, a view and a keyed `| limit` on the command.
func declaredPipesProbeDecls() ([]rpc.CommandDecl, []rpc.PipeDecl) {
	commands := []rpc.CommandDecl{{Name: declaredPipesProbe}, {Name: declaredPipesProbeChild}}
	pipes := []rpc.PipeDecl{
		{Command: declaredPipesProbe, Name: "best", Argument: "none"},
		{
			Command: declaredPipesProbe, Name: "limit", Argument: "text",
			Keys:      []string{"protocol"},
			KeyValues: []rpc.KeyValueDecl{{Key: "Protocol", Kind: ValueKindName}},
		},
	}
	return commands, pipes
}

// limitKindOf answers the kind the `| limit protocol` key of command declares,
// and false when the command reads no `| limit`.
func limitKindOf(command string) (string, bool) {
	for _, filter := range PipeFiltersForCommand(command) {
		if filter.Name != "limit" {
			continue
		}
		return filter.KeyKinds["protocol"], true
	}
	return "", false
}

// pipeNamesOf answers the names of the operations a command reads, sorted.
func pipeNamesOf(command string) []string {
	var names []string
	for _, filter := range PipeFiltersForCommand(command) {
		names = append(names, filter.Name)
	}
	slices.Sort(names)
	return names
}

// TestRegisterDeclaredPipesWritesWhatStage1Restates holds the init() channel of
// a compiled-in plugin's pipe operations to the declaration its Stage 1
// message sends.
//
// VALIDATES: RegisterDeclaredPipes records the operations of each declared
// path, a key's kind under its lower-case key, and an empty barrier below the
// path for the plugin's child command; the Stage 1 restatement of the same
// declarations is accepted with no record under the plugin's name; another
// owner's different set on the path is still refused; withdrawing the plugin
// leaves the init declaration and the barrier in place.
// PREVENTS: a line of a builtin proxy's command reading no operation of the
// command before the plugin's Stage 1, a Stage 1 restatement refused as a
// duplicate, and the plugin's stop or rollback erasing what init() recorded.
func TestRegisterDeclaredPipesWritesWhatStage1Restates(t *testing.T) {
	t.Cleanup(EmptyPipeFiltersForTest())
	commands, pipes := declaredPipesProbeDecls()
	if err := RegisterDeclaredPipes(commands, pipes); err != nil {
		t.Fatalf("RegisterDeclaredPipes: %v", err)
	}

	requireDeclared := func(when string) {
		t.Helper()
		if got := pipeNamesOf(declaredPipesProbe); !slices.Equal(got, []string{"best", "limit"}) {
			t.Errorf("%s: %s reads %v, want [best limit]", when, declaredPipesProbe, got)
		}
		if kind, found := limitKindOf(declaredPipesProbe); kind != ValueKindName {
			t.Errorf("%s: | limit protocol has kind %q (found %v), want %q", when, kind, found, ValueKindName)
		}
		if _, held := pipeFilterRegistry.get(declaredPipesProbeChild); !held {
			t.Errorf("%s: %s holds no barrier", when, declaredPipesProbeChild)
		}
		if got := PipeFiltersForCommand(declaredPipesProbeChild); len(got) != 0 {
			t.Errorf("%s: %s inherits %v, want no operation", when, declaredPipesProbeChild, got)
		}
		if owner := pipeFilterRegistry.ownerOf(declaredPipesProbe); owner != "" {
			t.Errorf("%s: %s is recorded under %q, want the compiled-in declaration", when, declaredPipesProbe, owner)
		}
	}
	requireDeclared("after init")

	operations, aliases, err := PluginPipesFromDecls(pipes)
	if err != nil {
		t.Fatalf("PluginPipesFromDecls: %v", err)
	}
	if len(aliases) != 0 {
		t.Fatalf("PluginPipesFromDecls answered aliases %v for operations only", aliases)
	}
	names := []string{declaredPipesProbe, declaredPipesProbeChild}
	const owner = "declared-pipes-owner"
	t.Cleanup(func() { UnregisterPluginPipeFilters(owner) })
	if err := RegisterPluginPipeFilters(owner, names, operations); err != nil {
		t.Fatalf("the Stage 1 restatement is refused: %v", err)
	}
	requireDeclared("after the Stage 1 restatement")

	const other = "declared-pipes-other"
	t.Cleanup(func() { UnregisterPluginPipeFilters(other) })
	// pluginPipeFilterCollision names the path, quoted, and the compiled-in
	// command that holds it.
	err = RegisterPluginPipeFilters(other, names, operations[:1])
	if err == nil {
		t.Fatalf("another owner's different set on %s is accepted", declaredPipesProbe)
	}
	for _, want := range []string{`"` + declaredPipesProbe + `"`, "a compiled-in command"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q of another owner's different set does not name %s", err, want)
		}
	}

	// A third owner restating the equal init set is accepted the same way, and
	// takes no ownership of the path either.
	const third = "declared-pipes-third"
	t.Cleanup(func() { UnregisterPluginPipeFilters(third) })
	if err := RegisterPluginPipeFilters(third, names, operations); err != nil {
		t.Errorf("a third owner's equal set on %s is refused: %v", declaredPipesProbe, err)
	}
	requireDeclared("after a third owner restated the set")

	UnregisterPluginPipeFilters(owner)
	requireDeclared("after the plugin stopped")
}

// TestRegisterDeclaredPipesRefusesWhatInitCannotRecord judges the declarations
// RegisterDeclaredPipes cannot record from init().
//
// VALIDATES: a pipe alias and an argument outside the closed vocabulary are
// each refused with an error naming the entry and why, and nothing is
// recorded.
// PREVENTS: an alias recorded from init() that the plugin's Stage 1 would then
// be refused for restating, and an argument kind guessed for a spelling the
// vocabulary does not name.
func TestRegisterDeclaredPipesRefusesWhatInitCannotRecord(t *testing.T) {
	t.Cleanup(EmptyPipeFiltersForTest())
	commands, pipes := declaredPipesProbeDecls()
	for _, tc := range []struct {
		name  string
		entry rpc.PipeDecl
		want  []string
	}{
		{
			"alias", rpc.PipeDecl{Command: declaredPipesProbe, Name: "short", Expansion: "| best"},
			[]string{`"short"`, "cannot be recorded from init()"},
		},
		{
			"argument outside the vocabulary", rpc.PipeDecl{Command: declaredPipesProbe, Name: "odd", Argument: "number"},
			[]string{`"odd"`, `"number"`, "outside the vocabulary"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			declared := append(slices.Clone(pipes), tc.entry)
			err := RegisterDeclaredPipes(commands, declared)
			if err == nil {
				t.Fatalf("RegisterDeclaredPipes accepted the %s %q", tc.name, tc.entry.Name)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q does not name %s", err, want)
				}
			}
			if got := PipeFiltersForCommand(declaredPipesProbe); len(got) != 0 {
				t.Errorf("a refused declaration recorded %v on %s", got, declaredPipesProbe)
			}
		})
	}
}

// TestRegisterDeclaredCommandDeclarationsWritesWhatStage1Restates holds the
// init() channel of a compiled-in plugin's default selectors to the
// declaration its Stage 1 message sends.
//
// VALIDATES: RegisterDeclaredCommandDeclarations records a selector of choices
// in its order and stores no entry for a command that declares none; the
// Stage 1 restatement is accepted with no record of the selector under the
// plugin's name, and stores no entry for that command either; withdrawing the
// plugin leaves the selector in place.
// PREVENTS: a one-word selector line unread before the plugin's Stage 1, and a
// plugin stop erasing the selector.
func TestRegisterDeclaredCommandDeclarationsWritesWhatStage1Restates(t *testing.T) {
	t.Cleanup(EmptyDefaultSelectorsForTest())
	t.Cleanup(leftoverRedirectRegistry.emptyForTest())
	const (
		selecting = "show declared-selector-probe"
		plain     = "show declared-selector-probe plain"
	)
	decls := []rpc.CommandDecl{
		{Name: selecting, DefaultSelectorChoices: []rpc.SelectorChoiceDecl{{Key: "exact", Kind: ValueKindName}, {Key: "protocol"}}},
		{Name: plain},
	}
	if err := RegisterDeclaredCommandDeclarations(decls); err != nil {
		t.Fatalf("RegisterDeclaredCommandDeclarations: %v", err)
	}
	want := SelectByFirstAccepting(SelectorChoice{Key: "exact", Kind: ValueKindName}, SelectorChoice{Key: "protocol"})
	requireSelector := func(when string) {
		t.Helper()
		got, declared := DefaultSelectorForCommand(selecting)
		if !declared {
			t.Errorf("%s: %s holds no selector, want %v", when, selecting, want)
		}
		if !slices.Equal(got.Choices(), want.Choices()) {
			t.Errorf("%s: %s selector = %v, want %v", when, selecting, got, want)
		}
		if owner := defaultSelectorRegistry.ownerOf(selecting); owner != "" {
			t.Errorf("%s: %s is recorded under %q, want the compiled-in declaration", when, selecting, owner)
		}
	}
	// requireNoEntry reads the registry itself rather than
	// DefaultSelectorForCommand, which answers "none" for a stored zero
	// selector as well as for a path that holds no entry.
	requireNoEntry := func(when string) {
		t.Helper()
		if held, found := defaultSelectorRegistry.get(plain); found {
			t.Errorf("%s: %s holds the entry %v, want none for a command that declares no selector", when, plain, held)
		}
	}
	requireSelector("after init")
	requireNoEntry("after init")

	const owner = "declared-selector-owner"
	t.Cleanup(func() { UnregisterPluginCommandDeclarations(owner) })
	if err := RegisterPluginCommandDeclarations(owner, PluginCommandDeclarationsFromDecls(decls)); err != nil {
		t.Fatalf("the Stage 1 restatement is refused: %v", err)
	}
	requireSelector("after the Stage 1 restatement")
	requireNoEntry("after the Stage 1 restatement")
	UnregisterPluginCommandDeclarations(owner)
	requireSelector("after the plugin stopped")
	requireNoEntry("after the plugin stopped")
}

// TestRegisterDeclaredCommandDeclarationsRefusesMalformedSelector judges a
// declaration list RegisterDeclaredCommandDeclarations cannot record from
// init().
//
// VALIDATES: a selector of choices naming one key is refused with an error
// naming its command path and the two-key requirement, and the list's valid
// selector on another path is not stored either.
// PREVENTS: a list recorded in part before its malformed entry is found, and a
// refusal that does not say which command declared what.
func TestRegisterDeclaredCommandDeclarationsRefusesMalformedSelector(t *testing.T) {
	t.Cleanup(EmptyDefaultSelectorsForTest())
	t.Cleanup(leftoverRedirectRegistry.emptyForTest())
	const (
		good = "show declared-selector-probe good"
		bad  = "show declared-selector-probe bad"
	)
	refused := []rpc.CommandDecl{
		{Name: good, DefaultSelector: "name"},
		{Name: bad, DefaultSelectorChoices: []rpc.SelectorChoiceDecl{{Key: "exact"}}},
	}
	err := RegisterDeclaredCommandDeclarations(refused)
	if err == nil {
		t.Fatalf("a selector of one choice is accepted on %s", bad)
	}
	for _, want := range []string{bad + ": ", "two or more keys"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}
	for _, path := range []string{good, bad} {
		if held, found := defaultSelectorRegistry.get(path); found {
			t.Errorf("a refused list stored the entry %v on %s", held, path)
		}
	}
}
