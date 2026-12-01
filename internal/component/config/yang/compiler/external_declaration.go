// Design: docs/architecture/config/yang-config-design.md -- joining an external plugin's module.

package compiler

import (
	"errors"
	"slices"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// ExternalModuleFromText answers the declaration of a module text that has no
// declaration beside it: the module name and the namespace are the ones the
// text states. It is for a Go caller that holds a text and no plugin's Stage 1
// declaration; origin takes the place of the plugin name in a refusal. A text
// that does not parse alone is refused here, as Join refuses it.
func ExternalModuleFromText(origin, text string) (configyang.ExternalModule, error) {
	external := configyang.ExternalModule{Plugin: origin, Text: text}
	module, err := parseExternal(external)
	if err != nil {
		return configyang.ExternalModule{}, err
	}
	external.Module = module.Name
	external.Namespace = module.Namespace.Name
	return external, nil
}

// DefinesConfig reports whether external, an external module, adds config to
// the schema: its name ends in -conf, so the config schema takes its top-level
// nodes (Resolved.ConfModuleNames), or it is neither a -cmd nor an -api module
// and carries an augment, which reaches a config node. A -cmd module and an
// -api module add commands and rpcs, never config. The name is the declared
// one, which Join refuses when it differs from the text, so only a module of
// another name is parsed. The error is a text that does not parse alone, as
// Join refuses it.
func DefinesConfig(external configyang.ExternalModule) (bool, error) {
	if strings.HasSuffix(external.Module, "-conf") {
		return true, nil
	}
	if strings.HasSuffix(external.Module, "-cmd") {
		return false, nil
	}
	if strings.HasSuffix(external.Module, "-api") {
		return false, nil
	}
	module, err := parseExternal(external)
	if err != nil {
		return false, err
	}
	return len(module.Augment) > 0, nil
}

// parseExternal parses one external module text alone, with no other module
// loaded, and answers its one module. Imports are not resolved here: that is
// Resolve's work over the joined set. The module it answers always states a
// namespace, so a caller reads module.Namespace.Name with no nil check.
func parseExternal(external configyang.ExternalModule) (*gyang.Module, error) {
	scratch := gyang.NewModules()
	if err := scratch.Parse(external.Text, externalFile(external)); err != nil {
		return nil, configyang.RefuseExternalModule(external, err)
	}
	// goyang stores a module that declares a revision under two keys, so the
	// count is of modules and not of keys.
	var parsed []*gyang.Module
	for _, module := range scratch.Modules {
		if !slices.Contains(parsed, module) {
			parsed = append(parsed, module)
		}
	}
	if len(scratch.SubModules) > 0 {
		return nil, configyang.RefuseExternalModuleCount(external)
	}
	if len(parsed) != 1 {
		return nil, configyang.RefuseExternalModuleCount(external)
	}
	module := parsed[0]
	if module.Namespace == nil {
		return nil, configyang.RefuseExternalNamespace(external, module.Name)
	}
	if module.Namespace.Name == "" {
		return nil, configyang.RefuseExternalNamespace(external, module.Name)
	}
	return module, nil
}

// externalFile is the file name an external module is parsed under, which the
// loader's error locations then carry.
func externalFile(external configyang.ExternalModule) string {
	return external.Plugin + "/" + external.Module + ".yang"
}

// failingExternal answers the first declared module, in the order declared, that
// an error of the joined resolve belongs to, and whether there is one, reading
// where each producer records the module at fault and never the text an error
// quotes:
//
//   - a goyang error belongs to the module whose file it begins with: goyang
//     writes the location of the node it was building first (entry.go
//     newError and errorf; Entry.merge begins with the augment or uses that
//     adds a node already held, then quotes the node it met). Each declared
//     module is parsed under a file name of its own (externalFile);
//   - a pre-process cycle error belongs to the module that declared the closing
//     grouping or identity (cycleError), and skips moduleCheckErrors because
//     goyang's Process did not run;
//   - a leafref error belongs to the module whose statement wrote the leaf
//     (leafrefError, declaration provenance), which for a leaf augmented into a
//     compiled-in container is the augmenting module;
//   - an extension, pattern or structure error belongs to the module those
//     checks refuse when they judge it alone over the processed set
//     (moduleCheckErrors), since they judged the declared modules only.
func failingExternal(loader *Loader, declared []configyang.CompiledExternalModule, resolveErr error) (configyang.ExternalModule, bool) {
	goyangErrs, moduleOwners := resolveErrorOrigins(resolveErr)
	skipPostProcess := errors.Is(resolveErr, ErrCyclicGrouping)
	if errors.Is(resolveErr, ErrCyclicIdentity) {
		skipPostProcess = true
	}
	for _, module := range declared {
		if moduleOwners[module.Module.Name] {
			return module.Declaration, true
		}
		file := externalFile(module.Declaration) + ":"
		for _, err := range goyangErrs {
			if strings.HasPrefix(err.Error(), file) {
				return module.Declaration, true
			}
		}
		if skipPostProcess {
			continue
		}
		parsed := loader.modules.Modules.Modules[module.Module.Name]
		if parsed == nil {
			panic("BUG: yang.failingExternal: declared module " + module.Module.Name + " is not in the loader that parsed it")
		}
		if loader.moduleCheckErrors(parsed) != nil {
			return module.Declaration, true
		}
	}
	return configyang.ExternalModule{}, false
}

// resolveErrorOrigins walks the error tree of a resolve and answers goyang's
// errors (processError) and the name of each module that owns a pre-process
// cycle error (cycleError) or a refused leafref (leafrefError). The walk is an
// explicit stack bounded by the errors one resolve joins.
func resolveErrorOrigins(resolveErr error) (goyangErrs []error, moduleOwners map[string]bool) {
	moduleOwners = map[string]bool{}
	pending := []error{resolveErr}
	for len(pending) > 0 {
		err := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		// The walk judges each node of the tree itself, so a type assertion and
		// not errors.As, which would answer the first match of the whole tree.
		if goyang, isGoyang := err.(*processError); isGoyang { //nolint:errorlint // one node of the walk, see above
			goyangErrs = append(goyangErrs, goyang.errs...)
			continue
		}
		if cycle, isCycle := err.(*cycleError); isCycle { //nolint:errorlint // one node of the walk, see above
			if cycle.module != "" {
				moduleOwners[cycle.module] = true
			}
			continue
		}
		if leafref, isLeafref := err.(*configyang.LeafrefError); isLeafref { //nolint:errorlint // one node of the walk, see above
			if leafref.Origin.Module != "" {
				moduleOwners[leafref.Origin.Module] = true
			}
			continue
		}
		if conflict, isConflict := err.(*configyang.LinkConflict); isConflict { //nolint:errorlint // one node of the walk, see above
			if conflict.Module != "" {
				moduleOwners[conflict.Module] = true
			}
			continue
		}
		if joined, isJoined := err.(interface{ Unwrap() []error }); isJoined {
			pending = append(pending, joined.Unwrap()...)
		}
	}
	return goyangErrs, moduleOwners
}
