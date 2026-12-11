// Design: docs/architecture/config/yang-config-design.md -- YANG module registration.

package yang

import (
	"reflect"
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/callsite"
)

func init() {
	command.RegisterArgDefSource(commandArgDefs)
	command.RegisterDeclaredCommandSource(commandDeclared)
	command.RegisterModifierClaimSource(commandModifierClaims)
}

var compiledModules []*model.Module
var moduleRegistrars = make(map[string]string)

// RegisterCompiledModule registers the immutable output of the YANG generator.
// Generated module packages call it during init, before the schema is linked.
func RegisterCompiledModule(module *model.Module) {
	if module == nil {
		panic("BUG: cannot register a nil compiled YANG module")
	}
	if module.Name == "" {
		panic("BUG: cannot register an unnamed compiled YANG module")
	}
	if defaultSchema.entry.schema != nil {
		panic("BUG: compiled YANG module registered after the schema was linked: " + module.Name)
	}
	if _, held := moduleRegistrars[module.Name]; held {
		panic("BUG: compiled YANG module registered twice: " + module.Name)
	}
	compiledModules = append(compiledModules, module)
	moduleRegistrars[module.Name] = callsite.Package(2)
}

// RegisteredCompiledModules returns detached module records and source tables.
// The compiled schema data referenced by those records remains immutable.
func RegisteredCompiledModules() []*model.Module {
	modules := make([]*model.Module, 0, len(compiledModules))
	for _, module := range compiledModules {
		snapshot := *module
		snapshot.Sources = slices.Clone(module.Sources)
		modules = append(modules, &snapshot)
	}
	return modules
}

// IsRegisteredCompiledModule reports whether module matches a declaration
// passed to the registry during init, either directly or as a detached copy
// returned by registry snapshots or plugin lookups.
func IsRegisteredCompiledModule(module *model.Module) bool {
	if module == nil {
		return false
	}
	for _, registered := range compiledModules {
		if registered == module {
			return true
		}
		if registered.Name != module.Name {
			continue
		}
		if !slices.Equal(registered.Sources, module.Sources) {
			continue
		}
		if reflect.DeepEqual(registered, module) {
			return true
		}
	}
	return false
}

// ModuleRegistrar reports the package whose init registered the named module.
func ModuleRegistrar(module string) (string, bool) {
	registrar, found := moduleRegistrars[module]
	return registrar, found
}
