// Design: docs/architecture/api/commands.md — what a command declares about its answer
// Related: answer_shape.go — the shape and address-field registries this reads first
// Related: column_order.go — the column-order registry this reads first
//
// declared.go joins the two channels a command declaration travels, for a
// reader that has to answer for a plugin's commands as well as for the ones
// its own process compiled in.

package command

import (
	"slices"

	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Declared is what one command states about its answer: whether the answer has
// rows, the order a person reads its columns in, and which of its fields hold
// an IP address.
//
// ShapeDeclared sits beside Shape because ShapeDoc is the zero AnswerShape and
// is also a legitimate declaration. Without the flag a reader cannot tell "this
// command declares one document" from "this command declares nothing", and the
// two publish different operator lists (ai/rules/principles.md).
type Declared struct {
	// Shape is what the answer holds. It is meaningful only when
	// ShapeDeclared is true.
	Shape AnswerShape
	// ShapeDeclared reports whether any package or plugin declared a shape.
	ShapeDeclared bool
	// Columns are the declared column orders, one per record shape the command
	// renders. Empty declares no order, and every column then renders
	// alphabetically.
	Columns []ColumnOrder
	// AddressFields are the answer's JSON keys whose value holds an IP address
	// or a prefix. Empty declares none, which refuses the address operators.
	AddressFields []string
	// Aliases are the pipe chains the command answers to by name, sorted by
	// name: the global ones, the ones an in-tree package registered on this
	// path, and the ones a registered plugin puts on it.
	Aliases []Alias
	// AliasesPath is the declared path the non-global Aliases come from: the
	// command itself when it declares its own, an ancestor's path when it
	// inherits them, and empty when only the global aliases apply. It is what
	// tells a child that declares its parent's set on purpose from one that
	// inherits it.
	AliasesPath string
	// Operations are the pipe operations the command runs in its own handler,
	// sorted by name: an override of a generic or a name of its own, declared
	// by an in-tree package (RegisterPipeFilters) or by a registered plugin's
	// `Pipes` entry that states an argument.
	Operations []PipeFilter
	// Failures are the operational failure modes declared for this exact
	// command path, either in-tree (RegisterFailures) or by a compiled-in
	// plugin (CommandDecl.Failures). Failure declarations never inherit from
	// ancestor paths.
	Failures []CommandFailure
	// Examples are the canonical example invocations declared for this exact
	// command path, either in-tree (RegisterExamples) or by a compiled-in
	// plugin (CommandDecl.Examples). Example declarations never inherit from
	// ancestor paths.
	Examples []CommandExample
}

// DeclaredForCommand answers what a command states about its answer, reading
// both channels a declaration travels.
//
// Inside a DAEMON there is only one channel. registerPluginShapes
// (internal/component/plugin/server/startup.go) writes each Stage 1 declaration
// into the three registries below, at the plugin's own command path, and every
// later read resolves by the longest declared path that is a prefix of the
// command. This function answers what those registries would hold, for a reader
// that starts no engine and therefore never receives a Stage 1 message:
// Registration.Commands is the only place a plugin's declaration exists there.
// Both channels carry the same commandDecls() slice, so they cannot disagree,
// and `./le plugin declarations check` refuses a plugin that lets them.
//
// The two channels are weighed by PATH LENGTH together rather than one after
// the other. A reader that asked the registries first and the plugin second
// would give an ancestor's registry declaration to a command that declares its
// own: `show bgp rib` declares eleven route columns in the tree, and
// `show bgp rib help` answers subcommands, so the second published the first's
// columns and its address fields until this resolution replaced that one.
//
// A plugin declaration that names no column and no address field is a BARRIER
// and not an absence, which is the same rule RegisterPluginShapes writes into
// the registries: a path that declares nothing inherits its nearest declared
// ancestor, so a command whose answer has no columns has to say so.
//
// Resolution stays per registry, because the three do not declare at one
// granularity: an in-tree command package declares a shape for a path whose
// plugin declares the column order beside it.
func DeclaredForCommand(name string) Declared {
	return ReadDeclarations().ForCommand(name)
}

// Declarations is one detached read of the plugin registrations' command
// declarations, for a reader that resolves many commands in one pass.
//
// Reading the registry deep-copies every registration by reflection, and a
// catalog asks for every command it lists, so a catalog that read it once per
// command grew with commands times registrations: `ze help command` took
// seconds. A catalog reads it once and asks ForCommand for each command.
//
// The registrations are fixed once init() has run, so one read answers the
// whole pass. Safe for concurrent use: ForCommand only reads.
type Declarations struct {
	plugins []*pluginregistry.Registration
}

// ReadDeclarations reads the plugin registrations' command declarations once.
// Only the declarations are copied, never the compiled YANG, which a deep copy
// would walk node by node and nothing here reads.
func ReadDeclarations() Declarations {
	return Declarations{plugins: pluginregistry.AllWithoutYANG()}
}

// ForCommand answers what a command states about its answer, as
// DeclaredForCommand does, from the registrations this read holds.
func (declarations Declarations) ForCommand(name string) Declared {
	plugins := declarations.plugins
	shapes, shapePath, shapeFound := shapeRegistry.lookupPath(name)
	orders, columnPath, columnFound := columnRegistry.lookupPath(name)
	fields, addressPath, addressFound := addressFieldRegistry.lookupPath(name)

	aliases, aliasesPath := aliasesIncludingPlugins(name, plugins)
	declared := Declared{
		Shape:         ShapeDoc,
		ShapeDeclared: shapeFound && len(shapes) > 0,
		Aliases:       aliases,
		AliasesPath:   aliasesPath,
		Operations:    operationsIncludingPlugins(name, plugins),
		Failures:      failuresIncludingPlugins(name, plugins),
		Examples:      examplesIncludingPlugins(name, plugins),
	}
	if declared.ShapeDeclared {
		declared.Shape = shapes[0]
	}
	if columnFound {
		declared.Columns = orders
	}
	if addressFound {
		declared.AddressFields = fields
	}

	decl, declPath, found := declaredByPlugin(name, plugins)
	if !found {
		return declared
	}

	// The shape is never empty on this channel: registerPluginShapes writes
	// nothing for a declaration that states none, and declaredByPlugin passes
	// over the same ones for the same reason.
	declaresShape := declarationSite{path: declPath, declared: true}
	if declaresShape.winsOver(declarationSite{path: shapePath, declared: shapeFound, empty: len(shapes) == 0}) {
		declared.Shape, declared.ShapeDeclared = ParseAnswerShape(decl.Shape)
	}

	order := normalizedNames(decl.Columns)
	declaresColumns := declarationSite{path: declPath, declared: true, empty: len(order) == 0}
	if declaresColumns.winsOver(declarationSite{path: columnPath, declared: columnFound, empty: len(orders) == 0}) {
		declared.Columns = nil
		if len(order) > 0 {
			declared.Columns = []ColumnOrder{order}
		}
	}

	addresses := normalizedNames(decl.AddressFields)
	declaresAddresses := declarationSite{path: declPath, declared: true, empty: len(addresses) == 0}
	if declaresAddresses.winsOver(declarationSite{path: addressPath, declared: addressFound, empty: len(fields) == 0}) {
		declared.AddressFields = addresses
	}
	return declared
}

// declarationSite is where one channel's answer for a command comes from: the
// declared path it resolved to, whether that path declares anything at all, and
// whether what it declares is a barrier rather than a value.
type declarationSite struct {
	path     string
	declared bool
	empty    bool
}

// winsOver reports whether this site's declaration is the one a daemon's
// registry would hold for the command, against the other channel's site.
//
// The longer path wins, because that is how the registries resolve a command
// once a plugin's declaration has been written into them. At the SAME path the
// registry's declaration wins unless it is a barrier, which is declareFor's
// rule (column_order.go): a declaration of nothing is a floor that stops
// inheritance and states nothing, so a value replaces one and never the
// reverse. A conflict between two values at one path is refused there, and the
// registry's is what the daemon keeps.
func (s declarationSite) winsOver(other declarationSite) bool {
	if !s.declared {
		return false
	}
	if !other.declared {
		return true
	}
	if len(s.path) != len(other.path) {
		return len(s.path) > len(other.path)
	}
	return other.empty && !s.empty
}

// aliasesIncludingPlugins answers the aliases a command answers to, resolved
// the way a RUNNING daemon resolves them: over the alias registry this process
// holds, and over the registrations of the plugins it compiled in.
//
// AliasesForCommand is left alone deliberately. It is what a running daemon
// reads, and a daemon has already written each started plugin's Stage 1
// aliases into the registry, so adding a registration's aliases there would
// offer an operator a name no running command answers to.
//
// The two channels are weighed by PATH LENGTH, which is how DeclaredForCommand
// weighs the other three. A daemon writes a plugin's aliases into the registry
// at the plugin's own path, and lookupAlias then reads the LONGEST registered
// path that is a prefix of the command and never falls back to a shorter one.
// A reader that added the plugin's set to whatever the registry answered would
// publish an ancestor's aliases beside a plugin's own, which no daemon does.
//
// At ONE path the two sets merge, which is what mergedAliases (alias.go) does
// when a plugin registers on a path the tree already holds. An alias the
// registry holds there WINS: Stage 1 refuses that collision
// (RegisterPluginAliases, through aliasOnPath), so keeping the registry's is
// the answer a daemon reaches.
//
// The global aliases sit under both, as they sit under every registered set.
// The path answered is the winning declaration's, and empty when neither
// channel declares for the command, so only the global aliases apply.
func aliasesIncludingPlugins(name string, plugins []*pluginregistry.Registration) ([]Alias, string) {
	name = normalizeCommand(name)

	registered, registryPath, registryFound := aliasRegistry.lookupPath(name)
	declared, pluginPath, pluginFound := aliasesByPlugin(name, plugins)

	bestLen := 0
	bestPath := ""
	if registryFound {
		bestLen = len(registryPath)
		bestPath = registryPath
	}
	if pluginFound && len(pluginPath) > bestLen {
		bestLen = len(pluginPath)
		bestPath = pluginPath
	}

	byName := globalAliasesByName()
	// The plugin's set goes first, so a name the registry holds replaces it.
	if pluginFound && len(pluginPath) == bestLen {
		for _, alias := range declared {
			byName[alias.Name] = alias
		}
	}
	if registryFound && len(registryPath) == bestLen {
		addAliases(byName, registered)
	}
	return sortedAliases(byName), bestPath
}

// aliasesByPlugin answers the aliases a registered plugin puts on this command,
// the path they are declared on, and whether any plugin declares for it at all.
//
// The longest declared alias path that is a prefix of the command wins, and
// several plugins declaring on ONE path merge, which is how the daemon's
// registry holds them.
//
// A command the SAME plugin declares BELOW its alias path answers no alias, and
// the path reported for it is then the command itself. That is the read side of
// aliasBarriers (alias.go): the daemon writes an EMPTY declaration on such a
// command, and no path is longer than the command itself, so nothing above it
// is answered -- not the plugin's alias, and not an in-tree ancestor's either.
//
// aliasBarriers writes no barrier on a path that ALREADY carries a
// declaration, and this reader needs no such condition. That declaration sits
// on the command itself, so it wins on length either way; the daemon's
// condition exists to stop the barrier ERASING it, which a reader cannot do.
//
// The walk is bounded by the registered plugin count and each plugin's
// declaration lists, both fixed once init() has run.
func aliasesByPlugin(name string, plugins []*pluginregistry.Registration) ([]Alias, string, bool) {
	decls, path, found := pipeDeclsByPlugin(name, pipeDeclAlias, plugins)
	aliases := make([]Alias, 0, len(decls))
	for _, decl := range decls {
		aliases = append(aliases, Alias{
			Name:        decl.Name,
			Description: decl.Description,
			Expansion:   decl.Expansion,
		})
	}
	return aliases, path, found
}

// operationsIncludingPlugins answers the pipe operations a command runs
// itself, resolved the way a RUNNING daemon resolves them: over the operation
// registry this process holds, and over the registrations of the plugins it
// compiled in, sorted by name.
//
// A daemon writes a plugin's operations into the registry at the plugin's own
// path (registerPluginPipes, internal/component/plugin/server/startup.go), and
// PipeFiltersForCommand reads the LONGEST declared path that is a prefix of the
// command. The two channels are weighed by that length; at one path the
// registry's set wins unless it is a barrier, because RegisterPluginPipeFilters
// refuses a plugin set on a path that already holds another one, and accepts
// only the equal set a compiled-in plugin recorded from init()
// (RegisterDeclaredPipes), which reads the same either way (declarationSite).
func operationsIncludingPlugins(name string, plugins []*pluginregistry.Registration) []PipeFilter {
	registered, registryPath, registryFound := pipeFilterRegistry.lookupPath(name)
	decls, pluginPath, pluginFound := pipeDeclsByPlugin(name, pipeDeclOperation, plugins)

	plugin := declarationSite{path: pluginPath, declared: pluginFound, empty: len(decls) == 0}
	registry := declarationSite{path: registryPath, declared: registryFound, empty: len(registered.filters) == 0}
	if !plugin.winsOver(registry) {
		return PipeFiltersForCommand(name)
	}
	operations := make([]PipeFilter, 0, len(decls))
	for _, decl := range decls {
		// An argument outside the vocabulary fails the plugin's whole Stage 1
		// registration (registerPluginPipes), so a daemon answers no
		// operation for it, and neither does this reader.
		argument, known := PipeArgKindNamed(decl.Argument)
		if !known {
			continue
		}
		operations = append(operations, PipeFilter{
			Name:        normalizeCommand(decl.Name),
			Description: decl.Description,
			Argument:    argument,
			Keys:        normalizePipeFilterKeys(decl.Keys),
		})
	}
	return sortedPipeFilters(operations)
}

// pipeDeclKind selects which of a plugin's `Pipes` entries a walk reads. An
// entry carries exactly one of an expansion and an argument (validatePipeDecls
// refuses both and neither), so the two kinds partition the list.
type pipeDeclKind uint8

const (
	pipeDeclUnspecified pipeDeclKind = iota
	// pipeDeclAlias is an entry with an expansion: a named chain.
	pipeDeclAlias
	// pipeDeclOperation is an entry with an argument: an operation the
	// plugin's handler runs.
	pipeDeclOperation
)

// holds reports whether decl is an entry of this kind.
func (kind pipeDeclKind) holds(decl *rpc.PipeDecl) bool {
	switch kind {
	case pipeDeclAlias:
		return decl.Argument == ""
	case pipeDeclOperation:
		return decl.Argument != ""
	case pipeDeclUnspecified:
		panic("BUG: pipe declaration walk without a kind")
	default:
		panic("BUG: unknown pipe declaration kind")
	}
}

// pipeDeclsByPlugin answers the `Pipes` entries of one kind a registered
// plugin puts on this command, the path they are declared on, and whether any
// plugin declares for it at all.
//
// The longest declared path that is a prefix of the command wins, and several
// plugins declaring on ONE path merge, which is how the daemon's registry
// holds them. A command the SAME plugin declares BELOW that path answers
// nothing, and the path reported for it is then the command itself: the read
// side of the barrier the daemon writes (inheritanceBarriers, alias.go).
//
// The walk is bounded by the registered plugin count and each plugin's
// declaration lists, both fixed once init() has run.
func pipeDeclsByPlugin(name string, kind pipeDeclKind, plugins []*pluginregistry.Registration) ([]*rpc.PipeDecl, string, bool) {
	name = normalizeCommand(name)

	var decls []*rpc.PipeDecl
	bestPath := ""
	bestLen := -1
	for _, registration := range plugins {
		barrier := false
		for index := range registration.Pipes {
			decl := &registration.Pipes[index]
			if !kind.holds(decl) {
				continue
			}
			path := normalizeCommand(decl.Command)
			if path == "" || decl.Name == "" || !commandMatchesPrefix(name, path) {
				continue
			}
			if path != name && declaresCommand(registration.Commands, name) {
				barrier = true
				continue
			}
			if len(path) < bestLen {
				continue
			}
			if len(path) > bestLen {
				decls = decls[:0]
				bestPath = path
				bestLen = len(path)
			}
			decls = append(decls, decl)
		}
		if barrier && len(name) > bestLen {
			decls = decls[:0]
			bestPath = name
			bestLen = len(name)
		}
	}
	return decls, bestPath, bestLen >= 0
}

// declaresCommand reports whether the plugin names this exact command path.
func declaresCommand(commands []rpc.CommandDecl, name string) bool {
	for index := range commands {
		if normalizeCommand(commands[index].Name) == name {
			return true
		}
	}
	return false
}

// ColumnNames answers column orders as plain string lists, which is the form
// every JSON answer publishes them in.
//
// The answer stays a list of lists rather than one flat list, because a command
// that renders two record shapes declares two orders and a flat list would
// state neither (ColumnOrder). It answers nil for no order, so a `,omitempty`
// key leaves the answer rather than publishing an empty list.
func ColumnNames(orders []ColumnOrder) [][]string {
	if len(orders) == 0 {
		return nil
	}
	names := make([][]string, 0, len(orders))
	for _, order := range orders {
		names = append(names, []string(order))
	}
	return names
}

// declaredByPlugin answers the declaration a registered plugin makes for the
// longest declared command path that is a prefix of name, and the path it was
// declared on.
//
// A declaration that states no answer shape is passed over, because a daemon
// writes nothing for one, and that is the ONE such declaration a daemon
// tolerates. validateShapeDecls (internal/component/plugin/server/startup.go)
// judges the list before any registry is written, and it returns an error both
// for a shape no AnswerShape spells (AnswerShapeSpellings) and for an empty shape carrying a
// column order or an address field. That error fails the WHOLE Stage 1
// registration, so a plugin declaring either serves none of its commands. What
// reaches registerPluginShapes, and what this walk passes over, is a
// declaration whose shape is empty and which names no column and no address
// field: it reaches no registry, so it inherits its nearest declared ancestor
// exactly as an undeclared command does.
//
// The pass-over is written as ParseAnswerShape rather than as a test for the
// empty string, so a spelling a daemon refuses publishes nothing here either.
// It is not a state a reader can meet in a tree this repository builds:
// TestEveryDeclaredShapeIsOneStage1Accepts
// (internal/component/plugin/all/all_test.go) holds every in-tree declaration
// to what Stage 1 accepts, because a catalog that passed over the one
// mis-spelled command and published the plugin's others would name commands the
// daemon refused to register at all.
//
// The walk is bounded by the registered plugin count and by each plugin's
// declaration list, both of which are fixed once init() has run. Nothing on a
// wire path reads this: the callers are the command catalog generators and
// `ze help command`.
func declaredByPlugin(name string, plugins []*pluginregistry.Registration) (rpc.CommandDecl, string, bool) {
	name = normalizeCommand(name)

	var best rpc.CommandDecl
	bestPath := ""
	bestLen := -1
	found := false
	for _, registration := range plugins {
		for index := range registration.Commands {
			decl := &registration.Commands[index]
			if _, known := ParseAnswerShape(decl.Shape); !known {
				continue
			}
			path := normalizeCommand(decl.Name)
			if !commandMatchesPrefix(name, path) {
				continue
			}
			if len(path) <= bestLen {
				continue
			}
			best = *decl
			bestPath = path
			bestLen = len(path)
			found = true
		}
	}
	return best, bestPath, found
}

// failuresIncludingPlugins answers the failure modes declared for this exact
// command path across both channels: the in-tree failureRegistry and
// compiled-in plugin registrations (Registration.Commands).
//
// Unlike shape, column order, address fields, and pipes, failure declarations
// match exact normalized command paths only and never inherit from an ancestor.
// At equal path, declarationSite precedence applies: a non-empty in-tree
// declaration wins over a plugin declaration, while an absent entry or empty
// floor yields to a non-empty plugin declaration. The returned slice is a
// defensive clone or nil when none are declared.
func failuresIncludingPlugins(name string, plugins []*pluginregistry.Registration) []CommandFailure {
	path := normalizeCommand(name)
	if path == "" {
		return nil
	}

	registered, registryFound := failureRegistry.get(path)
	pluginFailures, pluginFound := failuresByPlugin(path, plugins)

	registrySite := declarationSite{path: path, declared: registryFound, empty: len(registered) == 0}
	pluginSite := declarationSite{path: path, declared: pluginFound, empty: len(pluginFailures) == 0}
	if pluginSite.winsOver(registrySite) {
		return slices.Clone(pluginFailures)
	}
	if len(registered) == 0 {
		return nil
	}
	return slices.Clone(registered)
}

// failuresByPlugin answers the valid failure declarations a compiled-in plugin
// states on this exact command path (visible or hidden). Declarations that
// Stage 1 validation would refuse are skipped so offline readers never publish
// what a daemon refuses to register.
func failuresByPlugin(name string, plugins []*pluginregistry.Registration) ([]CommandFailure, bool) {
	name = normalizeCommand(name)
	if name == "" {
		return nil, false
	}
	for _, registration := range plugins {
		for index := range registration.Commands {
			decl := &registration.Commands[index]
			if len(decl.Failures) == 0 {
				continue
			}
			if normalizeCommand(decl.Name) != name {
				continue
			}
			failures := commandFailuresFromDecls(decl.Failures)
			if ValidateCommandFailures(decl.Name, failures) != nil {
				continue
			}
			return failures, true
		}
	}
	return nil, false
}

// AllExamples answers every command path holding non-empty canonical example
// declarations across both channels (in-tree exampleRegistry and compiled-in
// plugin Registration.Commands), sorted by normalized command path.
//
// Safe for concurrent use.
func (declarations Declarations) AllExamples() []PluginExamples {
	plugins := filterPluginsForExamples(declarations.plugins)
	seen := make(map[string]struct{})
	for _, path := range registeredExamplePaths() {
		seen[path] = struct{}{}
	}
	for _, registration := range plugins {
		for index := range registration.Commands {
			decl := &registration.Commands[index]
			if len(decl.Examples) == 0 {
				continue
			}
			path := normalizeCommand(decl.Name)
			if path == "" {
				continue
			}
			seen[path] = struct{}{}
		}
	}
	paths := make([]string, 0, len(seen))
	for path := range seen {
		paths = append(paths, path)
	}
	slices.Sort(paths)

	out := make([]PluginExamples, 0, len(paths))
	for _, path := range paths {
		examples := examplesIncludingPlugins(path, plugins)
		if len(examples) == 0 {
			continue
		}
		out = append(out, PluginExamples{
			Command:  path,
			Examples: examples,
		})
	}
	return out
}

// examplesIncludingPlugins answers the canonical examples declared for this
// exact command path across both channels: the in-tree exampleRegistry and
// compiled-in plugin registrations (Registration.Commands).
//
// Like failure declarations, example declarations match exact normalized
// command paths only and never inherit from an ancestor. At equal path,
// declarationSite precedence applies: a non-empty in-tree declaration wins
// over a plugin declaration, while an absent entry or empty floor yields to a
// non-empty plugin declaration. The returned slice is a defensive clone or nil
// when none are declared.
func examplesIncludingPlugins(name string, plugins []*pluginregistry.Registration) []CommandExample {
	path := normalizeCommand(name)
	if path == "" {
		return nil
	}

	registered, registryFound := exampleRegistry.get(path)
	plugins = filterPluginsForExamples(plugins)
	pluginExamples, pluginFound := examplesByPlugin(path, plugins)

	registrySite := declarationSite{path: path, declared: registryFound, empty: len(registered) == 0}
	pluginSite := declarationSite{path: path, declared: pluginFound, empty: len(pluginExamples) == 0}
	if pluginSite.winsOver(registrySite) {
		return slices.Clone(pluginExamples)
	}
	if len(registered) == 0 {
		return nil
	}
	return slices.Clone(registered)
}

// examplesByPlugin answers the valid example declarations a compiled-in plugin
// states on this exact command path (visible or hidden). Declarations that
// Stage 1 validation would refuse are skipped so offline readers never publish
// what a daemon refuses to register.
func examplesByPlugin(name string, plugins []*pluginregistry.Registration) ([]CommandExample, bool) {
	name = normalizeCommand(name)
	if name == "" {
		return nil, false
	}
	for _, registration := range plugins {
		for index := range registration.Commands {
			decl := &registration.Commands[index]
			if len(decl.Examples) == 0 {
				continue
			}
			if normalizeCommand(decl.Name) != name {
				continue
			}
			examples := commandExamplesFromDecls(decl.Examples)
			if ValidateCommandExamples(decl.Name, examples) != nil {
				continue
			}
			return examples, true
		}
	}
	return nil, false
}
