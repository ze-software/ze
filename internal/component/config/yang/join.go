// Design: docs/architecture/config/yang-config-design.md — joining an external plugin's module
// Related: loader.go — Loader, Resolved and the checks Resolve runs
// Related: validator_registry.go — the ze:validate registry the join reads
// Related: reference_source.go — the ze:reference sources the join reads

package yang

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ExternalModule is one YANG module an external plugin declares: one entry of
// the `schemas` list of its Stage 1 declaration, with the name of the plugin
// that sent it. A plugin that brings several modules is several of them.
// It is the raw declaration, and nothing in it is checked until Join reads it.
type ExternalModule struct {
	// Plugin is the name of the plugin that declared the module.
	Plugin string
	// Module is the module name the declaration states beside the text.
	Module string
	// Namespace is the namespace the declaration states beside the text.
	Namespace string
	// Text is the YANG text of the module.
	Text string
}

// CompiledExternalModule pairs a checked compiler output with the exact
// declaration whose plugin and source the operator sees in a refusal.
type CompiledExternalModule struct {
	Declaration ExternalModule
	Module      *model.Module
}

// declaredModule is an external module whose text parsed alone and whose
// declaration agrees with it. Only declaredModules builds one.
type declaredModule struct {
	external  ExternalModule
	name      string
	namespace string
}

// Join answers the module set that holds every module of compiled and every
// external module, resolved and checked, or an operator error that names the
// plugin and the module it refuses. The compiler has checked each source
// declaration. Join composes and validates their contributions against
// the selected linked graph. Its operator refusals cover:
//
//   - the declared module name or namespace differs from the text
//   - the module name is held by a module of compiled, at any revision, or by
//     an earlier external module
//   - the namespace is held the same way
//   - the module declares definitions no reader of ze takes: its name does not
//     end in -conf, it augments nothing, it is not a -cmd module that writes a
//     ze:command or a ze:help into the command tree, it holds no rpc, and no
//     other module of the set imports it (refuseIdleModules, the rule the
//     compiled-in modules are held to as well). A module that declares no
//     statement at all loses nothing and is joined, as the compiled-in set
//     holds such modules (EmptyModuleNames)
//   - a command path or wire method another module holds, or a ze:rpc or wire
//     method PublishedRPCs refuses (refuseCommandConflicts)
//   - a top-level node of a -conf external module is already defined by a
//     -conf module of compiled or by an earlier external module
//   - the module names a ze:validate function validators does not hold, or a
//     ze:reference source no component registered
//   - the module adds a node inside a config subtree ze reads before any
//     plugin runs (FirstPassPaths), or deviates from a nested one
//
// The join does not judge ze:decorate and ze:backend: their registries live
// in packages that import this one, so a name ze does not hold is accepted
// here. A decorator name the web registry does not hold decorates nothing
// (web.DecoratorRegistry.Get answers none for it), and a backend name is read
// when a config uses the node (config backend_gate.go).
//
// The same redefinition check judges the compiled-in set and external modules.
//
// With no external module Join answers compiled itself and resolves nothing.
// A caller MAY rely on that identity: a start that declares no external plugin
// keeps the Resolved, and every cache keyed on it, that DefaultLoader answered.
//
// The joined set links the base and external declarations with one participant
// target snapshot and shares immutable declarations with compiled. Pass the
// registry the validator is built with (config.RegisterValidators). Safe for
// concurrent use.
func Join(compiled *Resolved, externals []CompiledExternalModule, validators *ValidatorRegistry) (*Resolved, error) {
	if validators == nil {
		panic("BUG: yang.Join was called with no validator registry; pass the registry the validator is built with")
	}
	if len(externals) == 0 {
		if err := RefuseRedefinedRoots(compiled); err != nil {
			return nil, err
		}
		return compiled, nil
	}
	declared, err := declaredModules(compiled, externals)
	if err != nil {
		return nil, err
	}
	firstPass := compiled.FirstPassPaths()
	if err := refuseFirstPassDeviations(compiled, externals, firstPass); err != nil {
		return nil, err
	}
	targets := busParticipantTargetsIncluding(compiled.participantTargets)
	joined, err := linkExternalCandidate(compiled, externals, targets)
	if err != nil {
		return nil, externalLinkRefusal(compiled, externals, targets, err)
	}
	if err := refuseIdleModules(joined, declared); err != nil {
		return nil, err
	}
	if err := refuseRedefinedRoots(compiled, joined, declared); err != nil {
		return nil, err
	}
	if err := refuseUnheldRegistrations(joined, declared, validators, firstPass); err != nil {
		return nil, err
	}
	if err := refuseCommandConflicts(compiled, joined, declared); err != nil {
		return nil, err
	}
	joined.firstPassPaths = firstPass
	joined.moduleEndpoints = make(map[string]string, len(compiled.moduleEndpoints)+len(declared))
	maps.Copy(joined.moduleEndpoints, compiled.moduleEndpoints)
	for _, module := range declared {
		joined.moduleEndpoints[module.name] = module.external.Plugin
	}
	return joined, nil
}

// CheckExternalDeclarations refuses mismatched names, namespaces and clashes
// before the compiler tries to resolve the declared modules together.
func CheckExternalDeclarations(base *Resolved, candidates []CompiledExternalModule) error {
	_, err := declaredModules(base, candidates)
	return err
}

func linkExternalCandidate(compiled *Resolved, externals []CompiledExternalModule, targets []string) (*Resolved, error) {
	modules := slices.Clone(compiled.declarations)
	owners := make(map[string]bool, len(externals))
	for _, external := range externals {
		modules = append(modules, external.Module)
		owners[external.Module.Name] = true
	}
	joined, err := LinkWithBusParticipants(modules, targets)
	if err != nil {
		return nil, err
	}
	if err := joined.checkExternalReferences(owners); err != nil {
		return nil, err
	}
	return joined, nil
}

func externalLinkRefusal(base *Resolved, externals []CompiledExternalModule, targets []string, cause error) error {
	if len(externals) == 1 {
		return RefuseExternalModule(externals[0].Declaration, cause)
	}
	owners := externalLinkErrorOwners(cause)
	for _, external := range externals {
		if owners[external.Module.Name] {
			return RefuseExternalModule(external.Declaration, cause)
		}
	}
	// A built-in leaf can refer to a target removed by an external deviation.
	// Isolate a sole contributor by leave-one-out without compiling any source
	// again, so a valid module that depends on another external module is not
	// blamed for failing alone.
	culprit := -1
	for index := range externals {
		reduced := make([]CompiledExternalModule, 0, len(externals)-1)
		reduced = append(reduced, externals[:index]...)
		reduced = append(reduced, externals[index+1:]...)
		if _, err := linkExternalCandidate(base, reduced, targets); err == nil {
			if culprit >= 0 {
				return RefuseExternalTogether(externals, cause)
			}
			culprit = index
		}
	}
	if culprit >= 0 {
		return RefuseExternalModule(externals[culprit].Declaration, cause)
	}
	return RefuseExternalTogether(externals, cause)
}

func externalLinkErrorOwners(cause error) map[string]bool {
	owners := make(map[string]bool)
	pending := []error{cause}
	for len(pending) > 0 {
		last := len(pending) - 1
		err := pending[last]
		pending = pending[:last]
		switch typed := err.(type) { //nolint:errorlint // the walk visits each wrapped error independently
		case *LinkConflict:
			owners[typed.Module] = true
		case *LeafrefError:
			owners[typed.Origin.Module] = true
		case interface{ Unwrap() []error }:
			pending = append(pending, typed.Unwrap()...)
		default:
			if child := errors.Unwrap(err); child != nil {
				pending = append(pending, child)
			}
		}
	}
	return owners
}

// declaredModules checks each external module against the selected set: a declaration that
// differs from its text, a module name already held, a namespace already held.
func declaredModules(set *Resolved, externals []CompiledExternalModule) ([]declaredModule, error) {
	namespaces := set.namespaceHolders()
	declared := make([]declaredModule, 0, len(externals))
	for _, external := range externals {
		module := external.Module
		if module == nil {
			panic("BUG: join received a nil compiled external module")
		}
		next := declaredModule{
			external:  external.Declaration,
			name:      module.Name,
			namespace: module.Namespace,
		}
		if err := refuseDeclarationMismatch(next); err != nil {
			return nil, err
		}
		if err := refuseNameClash(set, declared, next); err != nil {
			return nil, err
		}
		if err := refuseNamespaceClash(namespaces, declared, next); err != nil {
			return nil, err
		}
		declared = append(declared, next)
	}
	return declared, nil
}

func (r *Resolved) holdsName(name string) bool {
	if _, found := r.Module(name); found {
		return true
	}
	for _, module := range r.declarations {
		for _, source := range module.Sources {
			if source.Name == name {
				return true
			}
		}
	}
	return false
}

func (r *Resolved) namespaceHolders() map[string]string {
	names := r.ModuleNames()
	holders := make(map[string]string, len(names))
	for _, name := range names {
		module, _ := r.Module(name)
		if _, held := holders[module.Namespace]; !held {
			holders[module.Namespace] = name
		}
	}
	return holders
}

// moduleUse is what one module of a set gives ze, by the one rule every
// module obeys, compiled-in or external. The zero value is uninitialized:
// moduleUseOf never answers it, and every reader compares with a named value,
// so a zero matches no use and refuses or names no module.
type moduleUse uint8

const (
	// The zero value is no use, so an unclassified module is never taken for
	// one that adds, is empty or is idle.
	_ moduleUse = iota
	// moduleUseAdds: a reader of ze takes something the module declares.
	moduleUseAdds
	// moduleUseEmpty: the module declares no statement at all, only its
	// header, imports and revisions, so it brings ze nothing but a name and a
	// namespace.
	moduleUseEmpty
	// moduleUseIdle: the module declares definitions no reader of ze takes,
	// so ze would drop them in silence.
	moduleUseIdle
)

// refuseIdleModules refuses an external module that adds nothing to ze: one
// whose definitions ze would drop in silence (moduleUseIdle), and one that
// declares no statement at all (moduleUseEmpty). The config schema takes
// top-level nodes only from a config module (Resolved.ConfModuleNames), any
// other module reaches it by an augment, the command tree takes nodes only
// from a -cmd module (BuildCommandTree), which reads a ze:command and, on a
// navigation node, a ze:help summary, and the rpcs that describe command
// parameters are read from every module (PublishedRPCs). A module another
// module of the set imports adds what its importers take from it (a typedef,
// a grouping, an extension), as the compiled-in ze-types and ze-ppp-lcp do.
//
// It is the rule every module obeys: IdleModuleNames and EmptyModuleNames
// apply it to a whole set, and the test of the shipped modules holds the
// compiled-in set to it (TestNoShippedModuleAddsNothing), so neither set
// carries an idle or an empty module. Only the time differs, which is the
// transport: a compiled-in module is judged when ze is built, an external one
// when ze joins it at start.
func refuseIdleModules(joined *Resolved, declared []declaredModule) error {
	imported := importedModules(joined)
	for _, module := range declared {
		use, commands := moduleUseOf(joined, module.name, imported)
		switch use {
		case moduleUseAdds:
		case moduleUseEmpty:
			return emptyModuleRefusal(module)
		case moduleUseIdle:
			return idleModuleRefusal(module, commands)
		default:
			panic("BUG: yang.moduleUseOf answered no use for module " + module.name + "; it answers a named moduleUse for every module of the set")
		}
	}
	return nil
}

// IdleModuleNames answers, sorted, the modules of schema whose definitions no
// reader of ze takes, by the rule refuseIdleModules refuses an external module
// by: not a config module, no augment, no ze:command or ze:help the command
// tree reads under a -cmd name, no rpc, imported by no other module of schema,
// and at least one statement declared.
func IdleModuleNames(schema *Resolved) []string {
	return moduleNamesOfUse(schema, moduleUseIdle)
}

// EmptyModuleNames answers, sorted, the modules of schema that declare no
// statement at all: a header, imports and revisions only, and imported by no
// other module of schema. The join refuses one from an external plugin
// (refuseIdleModules), and the compiled-in set is held to ship none
// (TestNoShippedModuleAddsNothing).
func EmptyModuleNames(schema *Resolved) []string {
	return moduleNamesOfUse(schema, moduleUseEmpty)
}

// moduleNamesOfUse answers, sorted, the modules of schema whose use is want.
func moduleNamesOfUse(schema *Resolved, want moduleUse) []string {
	imported := importedModules(schema)
	var names []string
	for _, name := range schema.ModuleNames() {
		if use, _ := moduleUseOf(schema, name, imported); use == want {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// moduleUseOf answers what the module name of schema gives ze, and whether it
// declares a ze:command the tree would read under a -cmd name. imported holds
// the modules another module of schema imports.
func moduleUseOf(schema *Resolved, name string, imported map[string]bool) (use moduleUse, commands bool) {
	if slices.Contains(schema.ConfModuleNames(), name) {
		return moduleUseAdds, false
	}
	if imported[name] {
		return moduleUseAdds, false
	}
	module, found := schema.Module(name)
	if !found {
		panic("BUG: yang.moduleUseOf was asked about module " + name + ", which the set does not hold; callers pass a name of the set")
	}
	if module.DeclaresAugment {
		return moduleUseAdds, false
	}
	if len(module.Deviations) > 0 {
		return moduleUseAdds, false
	}
	entry := schema.ModuleRoot(name)
	commands = declaresTreeCommand(entry)
	if strings.HasSuffix(name, cmdModuleSuffix) && writesTreeNode(entry) {
		return moduleUseAdds, commands
	}
	if module.DeclaresRPC {
		return moduleUseAdds, commands
	}
	if !module.HasBody {
		return moduleUseEmpty, commands
	}
	return moduleUseIdle, commands
}

// importedModules answers the name of each module that another module of
// schema imports.
func importedModules(schema *Resolved) map[string]bool {
	imported := map[string]bool{}
	for _, name := range schema.ModuleNames() {
		module, _ := schema.Module(name)
		for _, imp := range module.Imports {
			if imp.Module != name {
				imported[imp.Module] = true
			}
		}
	}
	return imported
}

// idleModuleRefusal is the refusal of a module that adds nothing, with the one
// change that makes it add what it holds: commands is whether it declares a
// command the tree would read under a -cmd name.
func idleModuleRefusal(module declaredModule, commands bool) error {
	plugin := quoted(module.external.Plugin)
	problem := "Module " + quoted(module.name) + " of plugin " + plugin + " adds nothing to the config schema, the commands or the rpcs"
	why := "Ze reads config nodes only from a module whose name ends in -conf or that augments another module, " +
		"commands only from a module whose name ends in -cmd that declares a ze:command or a ze:help, rpcs from rpc statements, " +
		"and typedefs and groupings only through a module that imports them"
	switch {
	case commands:
		return opererr.New(problem, why,
			"rename the module to "+quoted(module.name+cmdModuleSuffix)+" in the schemas that plugin "+plugin+" declares, then restart ze")
	case strings.HasSuffix(module.name, cmdModuleSuffix):
		return opererr.New(problem, why,
			"add `config false;` and a ze:command statement to each command container of module "+quoted(module.name)+
				" in the schemas that plugin "+plugin+" declares, then restart ze")
	default:
		return opererr.New(problem, why,
			"rename the module to "+quoted(module.name+"-conf")+" in the schemas that plugin "+plugin+" declares, then restart ze")
	}
}

// emptyModuleRefusal is the refusal of a module that declares no statement at
// all. No rename makes it add anything, so the fix is to drop it from the
// declaration or give it the definitions it was meant to carry.
func emptyModuleRefusal(module declaredModule) error {
	plugin := quoted(module.external.Plugin)
	return opererr.New(
		"Module "+quoted(module.name)+" of plugin "+plugin+" adds nothing to the config schema, the commands or the rpcs: "+
			"it declares no statement, only its header, imports and revisions",
		"ze joins a module for the definitions it carries, and an empty one would hold a module name and a namespace "+
			"that no config node, command or rpc uses",
		"remove module "+quoted(module.name)+" from the schemas that plugin "+plugin+
			" declares, or add the definitions it is meant to carry, then restart ze")
}

// refuseUnheldRegistrations refuses an external module that names a daemon-side
// registration the daemon does not hold: a ze:validate function absent from
// validators, or a ze:reference source no component registered. Each name is
// judged against the registry its own extension reads. The walk covers every
// entry of the joined set and keeps the ones an external module wrote, so a
// leaf augmented into a compiled-in container is judged too.
func refuseUnheldRegistrations(joined *Resolved, declared []declaredModule, validators *ValidatorRegistry, firstPass []string) error {
	owners := make(map[string]declaredModule, len(declared))
	for _, module := range declared {
		owners[module.name] = module
	}
	for _, name := range joined.ModuleNames() {
		pending := []Cursor{joined.ModuleRoot(name)}
		for len(pending) > 0 {
			entry := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			pending = append(pending, schemaChildrenByName(entry)...)
			node := entry.Node()
			if node == nil {
				continue
			}
			owner, external := owners[node.Origin.Module]
			if !external {
				continue
			}
			if err := refuseFirstPassAddition(entry, owner, firstPass); err != nil {
				return err
			}
			if err := unheldRegistration(entry, owner, validators); err != nil {
				return err
			}
		}
	}
	return nil
}

// FirstPassPaths answers the sorted config data paths marked with ze:first-pass
// by compiled -conf modules. A selected subtree also selects all its children.
func (r *Resolved) FirstPassPaths() []string {
	r.requireLinked()
	return slices.Clone(r.firstPassPaths)
}

func collectFirstPassPaths(r *Resolved) []string {
	seen := make(map[string]struct{})
	for _, name := range r.ConfModuleNames() {
		pending := []Cursor{r.ModuleRoot(name)}
		for len(pending) != 0 {
			parent := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			for child := range parent.DataChildren() {
				node := child.Node()
				if node.EffectiveConfig == model.False {
					continue
				}
				if slices.ContainsFunc(node.Extensions, func(ext model.Extension) bool {
					return MatchesExtension(ext, "first-pass")
				}) {
					seen[firstPassDataPath(child)] = struct{}{}
					continue
				}
				if node.Kind == model.NodeContainer {
					pending = append(pending, child)
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// FirstPassRoots answers the marked paths that are top-level config roots.
func (r *Resolved) FirstPassRoots() []string {
	var roots []string
	for _, path := range r.FirstPassPaths() {
		if !strings.Contains(path, "/") {
			roots = append(roots, path)
		}
	}
	return roots
}

// FirstPassRoots answers the config roots ze reads before any plugin runs,
// derived from the ze:first-pass annotations of DefaultLoader's resolved modules.
func FirstPassRoots() []string {
	resolved, err := DefaultLoader()
	// refuse-by-default: guards DefaultLoader -- when default modules fail to resolve, callers fail at DefaultLoader/YANGSchema before using roots.
	if err != nil {
		return nil
	}
	return resolved.FirstPassRoots()
}

// refuseFirstPassAddition refuses a node an external module adds inside a
// first-pass subtree. Ze reads it before it starts a plugin, when the
// module is not known yet, and reads them strictly, so a config that used the
// added name would be refused as unknown before the plugin that declares it
// ran: the name could never be configured. Refusing the module at the join
// says so once, at start, in place of a refusal of the operator's config that
// names no module.
//
// entry MUST be a node owner's module wrote. A root of that name the module
// defines itself never reaches here: refuseRedefinedRoots refused it.
func refuseFirstPassAddition(entry Cursor, owner declaredModule, firstPass []string) error {
	if entry.Parent().Node() == nil {
		return nil
	}
	path := firstPassDataPath(entry)
	for _, selected := range firstPass {
		if strings.HasPrefix(path+"/", selected+"/") {
			kind := "root"
			if strings.Contains(selected, "/") {
				if !strings.HasSuffix(entry.Module().Name, "-conf") {
					continue
				}
				kind = "subtree"
			}
			plugin := quoted(owner.external.Plugin)
			return opererr.New(
				"Module "+quoted(owner.name)+" of plugin "+plugin+" adds "+entry.Path()+" under the config "+kind+" "+quoted(selected)+
					", which ze reads before it starts a plugin",
				"ze reads this block from its compiled schema before plugin "+plugin+" declares the added name",
				"move "+quoted(entry.Node().Name)+" out of "+quoted(selected)+" into a config path module "+quoted(owner.name)+
					" owns, then restart ze",
			)
		}
	}
	return nil
}

func firstPassDataPath(entry Cursor) string {
	var parts []string
	for node := entry.Node(); node != nil; node = entry.Node() {
		if !node.IsSchemaGroup() {
			parts = append(parts, node.Name)
		}
		entry = entry.Parent()
	}
	slices.Reverse(parts)
	return strings.Join(parts, "/")
}

// Reject changes to a newly reserved nested subtree before a deviation can
// remove its declaration or change what the full parser accepts there.
func refuseFirstPassDeviations(compiled *Resolved, externals []CompiledExternalModule, firstPass []string) error {
	for _, external := range externals {
		for i := range external.Module.Deviations {
			deviation := &external.Module.Deviations[i]
			entry := firstPassDeviationTarget(compiled, deviation.Target)
			if !entry.Valid() {
				continue
			}
			for _, selected := range firstPass {
				if !strings.Contains(selected, "/") {
					continue
				}
				if firstPassDeviationOverlaps(entry, selected) {
					return opererr.New(
						"Module "+quoted(external.Module.Name)+" of plugin "+quoted(external.Declaration.Plugin)+
							" changes the config subtree "+quoted(selected)+", which ze reads before it starts a plugin",
						"the first pass and the full parser require the same schema for this subtree",
						"remove the deviation for "+entry.Path()+" from module "+quoted(external.Module.Name)+", then restart ze",
					)
				}
			}
		}
	}
	return nil
}

func firstPassDeviationTarget(compiled *Resolved, target []model.QualifiedName) Cursor {
	if !validGraftTarget(target) {
		return Cursor{}
	}
	if !strings.HasSuffix(target[0].Module, "-conf") {
		return Cursor{}
	}
	entry := compiled.ModuleRoot(target[0].Module)
	for _, part := range target {
		entry = entry.Child(part.Local)
		if !entry.Valid() {
			return Cursor{}
		}
		if entry.Node().Module != part.Module {
			return Cursor{}
		}
	}
	return entry
}

func firstPassDeviationOverlaps(entry Cursor, selected string) bool {
	path := firstPassDataPath(entry)
	if strings.HasPrefix(path+"/", selected+"/") {
		return true
	}
	suffix, ok := strings.CutPrefix(selected, path+"/")
	if !ok {
		return false
	}
	for part := range strings.SplitSeq(suffix, "/") {
		entry = entry.DataChild(part)
		if !entry.Valid() {
			return false
		}
	}
	return true
}

// unheldRegistration answers the refusal for the first registration entry
// names that the daemon does not hold, or nil. unheldName judges the name, as
// it does for a compiled-in module (RefuseUnheldCompiledRegistrations); this
// refusal names the plugin whose module wrote entry.
func unheldRegistration(entry Cursor, owner declaredModule, validators *ValidatorRegistry) error {
	extension, name := unheldName(entry.Node(), validators)
	if name == "" {
		return nil
	}
	return unheldRegistrationRefusal(owner, entry, extension, name)
}

// refuseDeclarationMismatch refuses a declaration whose module or namespace
// field differs from what the text states.
func refuseDeclarationMismatch(module declaredModule) error {
	plugin := quoted(module.external.Plugin)
	if module.external.Module != module.name {
		return opererr.New(
			"Plugin "+plugin+" declares module "+quoted(module.external.Module)+" and its YANG text is module "+quoted(module.name),
			"the module field and the text must name one module, so Ze reports the module the plugin brings",
			"set the module field of the schema that plugin "+plugin+" declares to "+quoted(module.name)+", then restart ze",
		)
	}
	if module.external.Namespace != module.namespace {
		return opererr.New(
			"Plugin "+plugin+" declares namespace "+quoted(module.external.Namespace)+" for module "+
				quoted(module.name)+" and its YANG text states namespace "+quoted(module.namespace),
			"the namespace field and the text must state one namespace, so Ze reports the namespace the plugin brings",
			"set the namespace field of the schema that plugin "+plugin+" declares to "+quoted(module.namespace)+", then restart ze",
		)
	}
	return nil
}

// refuseNameClash refuses a module whose name the compiled-in set holds, at
// any revision, or that an earlier external module holds.
func refuseNameClash(set *Resolved, declared []declaredModule, next declaredModule) error {
	plugin := quoted(next.external.Plugin)
	fix := "rename module " + quoted(next.name) + " in the schema that plugin " + plugin + " declares, then restart ze"
	if set.holdsName(next.name) {
		holder := "a module compiled into ze"
		if registrar, registered := ModuleRegistrar(next.name); registered {
			holder += " (registered by " + registrar + ")"
		}
		return opererr.New(
			"Module "+quoted(next.name)+" of plugin "+plugin+" has the name of "+holder,
			"two modules with one name make the config schema ambiguous, whatever revision each declares",
			fix,
		)
	}
	for _, earlier := range declared {
		if earlier.name != next.name {
			continue
		}
		return opererr.New(
			"Module "+quoted(next.name)+" is declared by plugin "+quoted(earlier.external.Plugin)+" and by plugin "+plugin,
			"two modules with one name make the config schema ambiguous, whatever revision each declares",
			fix,
		)
	}
	return nil
}

// refuseNamespaceClash refuses a module whose namespace a module of the
// compiled-in set holds, or that an earlier external module holds.
func refuseNamespaceClash(compiledHolders map[string]string, declared []declaredModule, next declaredModule) error {
	plugin := quoted(next.external.Plugin)
	fix := "change the namespace of module " + quoted(next.name) + " in the schema that plugin " + plugin + " declares, then restart ze"
	if holder, held := compiledHolders[next.namespace]; held {
		return opererr.New(
			"Namespace "+quoted(next.namespace)+" of module "+quoted(next.name)+" of plugin "+plugin+
				" is the namespace of module "+quoted(holder)+", compiled into ze",
			"a namespace identifies one module, so two modules cannot state the same one",
			fix,
		)
	}
	for _, earlier := range declared {
		if earlier.namespace != next.namespace {
			continue
		}
		return opererr.New(
			"Namespace "+quoted(next.namespace)+" of module "+quoted(next.name)+" of plugin "+plugin+
				" is the namespace of module "+quoted(earlier.name)+" of plugin "+quoted(earlier.external.Plugin),
			"a namespace identifies one module, so two modules cannot state the same one",
			fix,
		)
	}
	return nil
}

// RefuseExternalModule is the refusal of a module the loader does not accept.
// cause is the loader's error, which carries the location in the text.
func RefuseExternalModule(external ExternalModule, cause error) error {
	plugin := quoted(external.Plugin)
	return opererr.Wrap(cause,
		"The YANG module "+quoted(external.Module)+" that plugin "+plugin+" declares is not valid",
		"Ze cannot read config under a module that does not compile",
		"correct the YANG text in the schema that plugin "+plugin+" declares, then restart ze",
	)
}

// RefuseExternalTogether is the refusal of several external modules that each
// resolve alone and fail together, so no one of them can be named.
func RefuseExternalTogether(declared []CompiledExternalModule, cause error) error {
	plugins := make([]string, 0, len(declared))
	for _, module := range declared {
		plugins = append(plugins, quoted(module.Declaration.Plugin))
	}
	list := strings.Join(plugins, ", ")
	return opererr.Wrap(cause,
		"The YANG modules that plugins "+list+" declare are not valid together",
		"each module compiles alone, and Ze cannot read config under a set of modules that does not compile",
		"correct the YANG text in the schemas that plugins "+list+" declare, then restart ze",
	)
}

// RefuseExternalModuleCount is the refusal of a text that holds no module, several
// modules, or a submodule.
func RefuseExternalModuleCount(external ExternalModule) error {
	plugin := quoted(external.Plugin)
	return opererr.New(
		"A YANG text that plugin "+plugin+" declares does not hold exactly one YANG module",
		"each entry of the schemas a plugin declares names one module, so a submodule or a second module in its text has no declared name",
		"write one module statement in each YANG text that plugin "+plugin+" declares, one entry for each module, then restart ze",
	)
}

// RefuseExternalNamespace is the refusal of a module that states no namespace.
func RefuseExternalNamespace(external ExternalModule, module string) error {
	plugin := quoted(external.Plugin)
	return opererr.New(
		"Module "+quoted(module)+" of plugin "+plugin+" states no namespace",
		"a namespace identifies the module, and Ze refuses a module it cannot tell from another",
		"add a namespace statement to module "+quoted(module)+" in the schema that plugin "+plugin+" declares, then restart ze",
	)
}

// unheldRegistrationRefusal is the refusal of an extension that names a
// registration the daemon does not hold.
func unheldRegistrationRefusal(owner declaredModule, entry Cursor, extension, name string) error {
	plugin := quoted(owner.external.Plugin)
	return opererr.New(
		"Module "+quoted(owner.name)+" of plugin "+plugin+" names "+extension+" "+quoted(name)+" at "+entry.Path()+", which ze does not hold",
		"an extension that names a registration the daemon lacks would check nothing",
		"remove "+extension+" "+quoted(name)+" from module "+quoted(owner.name)+
			" and check the value in the config verify step of plugin "+plugin+", then restart ze",
	)
}

// quoted answers s between double quotes, as a name reads in a refusal.
func quoted(s string) string {
	return `"` + s + `"`
}
