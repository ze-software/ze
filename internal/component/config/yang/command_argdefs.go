// Design: docs/architecture/api/commands.md -- the argument definitions every dispatch route judges
// Related: command.go -- PathToArgDefs, which builds them

package yang

import (
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// modelArgDefs holds PathToArgDefs over the default model once it has been
// built, or once a process that already built it seeded it
// (SeedCommandArgDefs). Only a SUCCESS is kept: the shipped model is embedded
// and cannot fail differently on a retry, but a test that registers a broken
// module for its own duration (RegisterModuleForTest) must not leave every
// later caller in the process refused. sync.OnceValues would keep that
// failure forever.
//
// The definitions can be built before the process publishes the modules of
// its external plugins: the first route that judges a command's arguments
// (command.ValidateModelArgs) builds them, and nothing orders that use after
// the publish. They are therefore not left to the order of the start: a publish
// that changes the module set builds them again from the joined set
// (PublishExternalModules, rebuildCommandArgDefs), and when none were built
// the first use reads the set DefaultLoader answers then.
var (
	modelArgDefsMu        sync.Mutex
	modelArgDefs          map[string][]command.ArgDef
	modelDeclaredCommands map[string]bool
)

// SeedCommandArgDefs installs defs as the argument definitions every
// dispatch route judges a command against (command.ValidateModelArgs). defs
// MUST be PathToArgDefs over the schema DefaultLoader answered, which is the
// model commandArgDefs would otherwise build the definitions from on first use.
// A caller that seeds from a Resolved it keeps for its own life (the plugin
// server) MUST record itself with KeepsModuleSet before it asks DefaultLoader,
// so a publish cannot run between its read and its seed.
//
// The daemon seeds it at startup because building them on first use is not
// free: before DefaultLoader shared one resolution per process, the model was
// loaded and resolved a second time there, about
// 70 ms on a laptop, paid by the first plugin command, which then reached the
// plugin after the first BGP UPDATE it was meant to precede. Safe for
// concurrent use; the map is shared and MUST NOT be written after the call.
func SeedCommandArgDefs(defs map[string][]command.ArgDef) {
	modelArgDefsMu.Lock()
	defer modelArgDefsMu.Unlock()
	modelArgDefs = defs
}

// ResetCommandArgDefsForTest empties the argument definitions commandArgDefs
// holds, so the next call loads the model, and returns the function that
// restores them. A test in another package uses it to prove a producer
// seeded the definitions rather than inheriting them from an earlier test.
// MUST be paired with the returned restore, typically through t.Cleanup. Not
// safe for use in parallel with another test that validates arguments.
func ResetCommandArgDefsForTest() (restore func()) {
	modelArgDefsMu.Lock()
	saved := modelArgDefs
	savedDeclared := modelDeclaredCommands
	modelArgDefs = nil
	modelDeclaredCommands = nil
	modelArgDefsMu.Unlock()
	return func() {
		modelArgDefsMu.Lock()
		defer modelArgDefsMu.Unlock()
		modelArgDefs = saved
		modelDeclaredCommands = savedDeclared
	}
}

// commandArgDefs is the command.ArgDefSource every dispatch route reads: the
// argument definitions the default model declares at path, nil when it
// declares none. The first call loads the model unless SeedCommandArgDefs ran.
// Safe for concurrent use.
func commandArgDefs(path string) ([]command.ArgDef, error) {
	modelArgDefsMu.Lock()
	defer modelArgDefsMu.Unlock()
	if modelArgDefs == nil {
		schema, err := DefaultLoader()
		if err != nil {
			return nil, err
		}
		modelArgDefs = PathToArgDefs(schema)
	}
	return modelArgDefs[path], nil
}

// commandDeclared is the command.DeclaredCommandSource LookupLocalData reads:
// true when path is a declared ze:command node in the default model.
// Safe for concurrent use.
func commandDeclared(path string) (bool, error) {
	modelArgDefsMu.Lock()
	defer modelArgDefsMu.Unlock()
	if modelDeclaredCommands == nil {
		schema, err := DefaultLoader()
		if err != nil {
			return false, err
		}
		modelDeclaredCommands = declaredCommandPaths(schema)
	}
	return modelDeclaredCommands[path], nil
}

// declaredCommandPaths walks all -cmd YANG modules of schema and returns the
// set of CLI command paths carrying a ze:command wire method.
func declaredCommandPaths(schema *Resolved) map[string]bool {
	result := make(map[string]bool)
	collectDeclaredCommands(BuildCommandTree(schema), "", result)
	return result
}

func collectDeclaredCommands(node *command.Node, prefix string, result map[string]bool) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if child.WireMethod != "" {
			result[path] = true
		}
		collectDeclaredCommands(child, path, result)
	}
}
