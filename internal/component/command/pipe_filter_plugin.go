// Design: docs/architecture/api/commands.md — command-owned pipe filters
// Related: pipe_filter.go — the registry, and the in-tree entry point
// Related: alias.go — RegisterPluginAliases, the entry point this one is shaped like

package command

import (
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// PluginPipeFilter is one pipe operation a caller outside this repository
// declares on one of its own command paths: the path, and the operation as an
// in-tree command states one.
type PluginPipeFilter struct {
	// Command is the command path the operation sits on.
	Command string
	// Filter is the name, the description and the argument kind.
	Filter PipeFilter
}

// RegisterPluginPipeFilters declares the pipe operations of a caller outside
// this repository into pipeFilterRegistry, the one registry of a command's own
// operations, under the owner's name. It reports a bad declaration rather than
// panicking on it.
//
// It refuses what RegisterPipeFilters refuses, through the same checks, and
// only the answer differs: RegisterPipeFilters is called from init(), so a bad
// declaration there is a Ze defect and a panic, while these strings arrived
// over a socket, so a bad one is an operating error and the daemon keeps
// running. Each refusal names the operation and what it collides with:
//
//   - a generic operator's name the catalog does not let a command override,
//     an override whose argument kind is not the generic's, and a kind outside
//     the closed vocabulary (declaredFilterRefusal);
//   - a name a pipe alias carries on an overlapping command path, in-tree or
//     another plugin's, and a global alias's name (aliasShadowing): the
//     operation would resolve first and the alias would never be reached;
//   - a command path that already holds a non-empty operation set, an in-tree
//     package's or another owner's. A path holds one set, and replacing it
//     would take operations a command already answers to. The one exception is
//     the equal set a compiled-in plugin recorded from init()
//     (RegisterDeclaredPipes), which its Stage 1 restates: that is no
//     collision, and nothing is recorded under the owner for it, so the
//     owner's stop or rollback leaves the init declaration in place;
//   - one name declared twice on one path in one message, where the later of
//     the two would win in silence.
//
// Nothing is recorded when any one declaration is refused: every declaration
// is checked before the first is stored, and a write that still fails
// withdraws what this call wrote. A caller therefore never undoes a partial
// declaration it did not ask for.
//
// The commands are every command path the owner declares. The empty set that
// stops a declared set reaching a command below the one it sits on is derived
// from them, as aliasBarriers derives it for aliases, so a declaring author
// never has to know how a command resolves its operations. Whether the owner
// may name a path at all is decided before the declaration arrives here.
//
// The owner is the name UnregisterPluginPipeFilters takes the declaration back
// under. It is opaque: nothing else in this package reads it.
//
// The caller MUST serialize two owners' registrations against each other, as
// plugin startup does (startupRegistrationMu), because the checks and the
// writes take the registry's lock separately.
func RegisterPluginPipeFilters(owner string, commands []string, declared []PluginPipeFilter) error {
	if len(declared) == 0 {
		return nil
	}
	sets, paths, err := pluginPipeFilterSets(declared)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := pluginPipeFilterCollision(path, sets[path]); err != nil {
			return err
		}
	}

	for _, path := range paths {
		if err := pipeFilterRegistry.declareFor(owner, path, sets[path]); err != nil {
			UnregisterPluginPipeFilters(owner)
			return err
		}
	}
	// Only a compiled-in declaration stands for a barrier of this owner's. What
	// another plugin declared on the path leaves with that plugin, so this
	// owner records its own barrier beside it.
	holds := func(path string) bool {
		_, held := pipeFilterRegistry.get(path)
		return held && pipeFilterRegistry.ownerOf(path) == compiledInOwner
	}
	for _, path := range inheritanceBarriers(commands, paths, holds) {
		if err := pipeFilterRegistry.declareFor(owner, path, pipeFilterSet{}); err != nil {
			UnregisterPluginPipeFilters(owner)
			return err
		}
	}
	return nil
}

// UnregisterPluginPipeFilters takes back every operation set, and every
// barrier, the owner declared, and nothing another owner did: a path an
// in-tree package declared empty returns to that empty declaration, and a path
// nobody else declared becomes undeclared again (declarationRegistry.withdraw).
//
// It reports nothing. A caller tears an owner down without knowing whether
// that owner ever declared an operation.
//
// Safe for concurrent use.
func UnregisterPluginPipeFilters(owner string) {
	pipeFilterRegistry.withdraw(owner)
}

// PluginPipesFromDecls converts Stage 1 pipe entries into what
// RegisterPluginPipeFilters and RegisterPluginAliases write: an entry with an
// argument is an operation, an entry with an expansion an alias. It is the one
// conversion, which Stage 1 and RegisterDeclaredPipes both call, so a
// compiled-in plugin's init() declaration and its Stage 1 restatement are one
// value. An argument outside the closed vocabulary is refused, naming the
// entry.
func PluginPipesFromDecls(pipes []rpc.PipeDecl) (operations []PluginPipeFilter, aliases []PluginAlias, err error) {
	for i := range pipes {
		p := &pipes[i]
		if p.Argument == "" {
			aliases = append(aliases, PluginAlias{
				Command: p.Command,
				Alias:   Alias{Name: p.Name, Description: p.Description, Expansion: p.Expansion},
			})
			continue
		}
		argument, known := PipeArgKindNamed(p.Argument)
		if !known {
			var tb textbuf.Buffer
			tb.Str("pipe operation ").Quoted(p.Name).Str(" on ").Quoted(p.Command).
				Str(" states argument ").Quoted(p.Argument).Str(", outside the vocabulary")
			return nil, nil, errors.New(tb.String())
		}
		operations = append(operations, PluginPipeFilter{
			Command: p.Command,
			Filter: PipeFilter{
				Name:           p.Name,
				Description:    p.Description,
				Argument:       argument,
				Keys:           slices.Clone(p.Keys),
				KeyKinds:       declaredKeyKinds(p.KeyValues),
				ReplacesAnswer: p.ReplacesAnswer,
			},
		})
	}
	return operations, aliases, nil
}

// declaredKeyKinds converts the key-values of a Stage 1 pipe entry into the
// PipeFilter.KeyKinds the partition and JudgeKeyValue read, or nil when the
// entry types no key.
func declaredKeyKinds(values []rpc.KeyValueDecl) map[string]string {
	// refuse-by-default: guards PluginPipesFromDecls -- an entry that types no key answers nil, the value PipeFilter.KeyKinds holds for a filter with no typed key.
	if len(values) == 0 {
		return nil
	}
	kinds := make(map[string]string, len(values))
	for _, kv := range values {
		kinds[strings.ToLower(kv.Key)] = kv.Kind
	}
	return kinds
}

// RegisterDeclaredPipes records, from init(), the pipe operations a compiled-in
// plugin's own declarations name: the pipeDecls() and commandDecls() lists the
// plugin also sends at Stage 1, so the two channels carry one declaration and
// never two copies. RegisterDeclaredShapes is its sibling for answer shapes,
// and RegisterDeclaredCommandDeclarations for default selectors.
//
// A plugin whose command the daemon serves through a builtin proxy whether or
// not the plugin runs calls it beside that registration. Without it, until the
// plugin's Stage 1 a line of the command reads no operation of the command:
// no `| limit` key is judged, and on a command opened to protocol providers no
// `| limit protocol <p>` selects a provider, so the line reaches the proxy of a
// plugin that is not running yet.
//
// It converts and checks what Stage 1 converts and checks
// (PluginPipesFromDecls, pluginPipeFilterSets, pluginPipeFilterCollision),
// stores each set through declare, as RegisterPipeFilters does, and writes the
// empty barrier below each declared path that Stage 1 derives
// (inheritanceBarriers). The Stage 1 restatement is therefore the equal value
// RegisterPluginPipeFilters accepts with no record under the plugin's name,
// so UnregisterPluginPipeFilters on the plugin's stop or rollback leaves this
// declaration in place.
//
// A pipe alias is refused: the alias registry holds no record of which
// compiled-in package wrote a name, so its Stage 1 restatement would be
// refused as already registered. Only a Ze defect reaches any error here, so
// the caller panics on it.
//
// MUST be called from init(): the checks and the writes take the registry's
// lock separately, and init() is what serializes them.
func RegisterDeclaredPipes(commands []rpc.CommandDecl, pipes []rpc.PipeDecl) error {
	operations, aliases, err := PluginPipesFromDecls(pipes)
	if err != nil {
		return err
	}
	if len(aliases) > 0 {
		var tb textbuf.Buffer
		tb.Str("pipe alias ").Quoted(aliases[0].Alias.Name).Str(" on ").Quoted(aliases[0].Command).
			Str(" cannot be recorded from init(), which records pipe operations only")
		return errors.New(tb.String())
	}
	if len(operations) == 0 {
		return nil
	}
	sets, paths, err := pluginPipeFilterSets(operations)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := pluginPipeFilterCollision(path, sets[path]); err != nil {
			return err
		}
	}
	for _, path := range paths {
		pipeFilterRegistry.declare([]string{path}, sets[path])
	}
	names := make([]string, 0, len(commands))
	for i := range commands {
		names = append(names, commands[i].Name)
	}
	holds := func(path string) bool {
		_, held := pipeFilterRegistry.get(path)
		return held
	}
	for _, path := range inheritanceBarriers(names, paths, holds) {
		pipeFilterRegistry.declare([]string{path}, pipeFilterSet{})
	}
	return nil
}

// pluginPipeFilterSets builds one set for each declared command path, in the
// order the paths first appear, refusing what no registry state can make
// right: a declaration that names no path or no operation, a name declared
// twice on one path, and a declaration RegisterPipeFilters would refuse.
func pluginPipeFilterSets(declared []PluginPipeFilter) (map[string]pipeFilterSet, []string, error) {
	sets := make(map[string]pipeFilterSet, len(declared))
	paths := make([]string, 0, len(declared))
	for _, declaration := range declared {
		path := normalizeCommand(declaration.Command)
		filter := declaration.Filter
		filter.Name = strings.ToLower(strings.TrimSpace(filter.Name))
		filter.Keys = normalizePipeFilterKeys(filter.Keys)
		filter.KeyKinds = normalizePipeFilterKeyKinds(filter.KeyKinds)
		if path == "" {
			var tb textbuf.Buffer
			return nil, nil, errors.New(tb.Str("pipe operation ").Str(filter.Name).Str(" names no command path").String())
		}
		if filter.Name == "" {
			var tb textbuf.Buffer
			return nil, nil, errors.New(tb.Quoted(path).Str(": a pipe operation has no name").String())
		}
		if refusal := declaredFilterRefusal([]string{path}, filter); refusal != "" {
			return nil, nil, errors.New(refusal)
		}
		set, seen := sets[path]
		if !seen {
			set = pipeFilterSet{byName: make(map[string]PipeFilter)}
			paths = append(paths, path)
		}
		if _, twice := set.byName[filter.Name]; twice {
			var tb textbuf.Buffer
			return nil, nil, errors.New(tb.Quoted(path).Str(": pipe operation ").Str(filter.Name).
				Str(" is declared twice in one message").String())
		}
		set.filters = append(set.filters, filter)
		set.byName[filter.Name] = filter
		sets[path] = set
	}
	return sets, paths, nil
}

// pluginPipeFilterCollision answers why one path's declared set collides with
// what the registries already hold, or nil when it does not.
func pluginPipeFilterCollision(path string, set pipeFilterSet) error {
	if refusal := viewChildRefusal([]string{path}, set.filters); refusal != nil {
		return refusal
	}
	if name, aliasPath, shadowed := aliasShadowing([]string{path}, set.filters); shadowed {
		var tb textbuf.Buffer
		tb.Quoted(path).Str(": pipe operation ").Str(name).Str(" is the name of ")
		if aliasPath == globalPath {
			tb.Str("a global pipe alias")
		} else {
			tb.Str("a pipe alias of ").Quoted(aliasPath)
		}
		return errors.New(tb.Str(", which it would shadow; give the operation a name of its own").String())
	}
	held, found := pipeFilterRegistry.get(path)
	if !found || len(held.filters) == 0 {
		return nil
	}
	holder := pipeFilterRegistry.ownerOf(path)
	// A compiled-in plugin's Stage 1 restates the set its init() recorded
	// (RegisterDeclaredPipes). Equal to a compiled-in declaration, it takes no
	// operation the command answers to, and declareFor stores no record of it,
	// so the plugin's stop leaves the init declaration where it was.
	if holder == "" && reflect.DeepEqual(held, set) {
		return nil
	}
	var tb textbuf.Buffer
	tb.Quoted(path).Str(" already holds the pipe operations ").Str(held.filterNames()).Str(" of ")
	writeDeclarationOwner(&tb, holder)
	return errors.New(tb.Str(", so it cannot also hold ").Str(set.filterNames()).String())
}
