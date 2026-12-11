// Design: docs/architecture/api/commands.md -- the argument definitions every dispatch route judges
// Related: command.go -- PathToArgDefs, which builds them

package yang

import (
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The command model every dispatch route judges a line against is three maps
// built from one command tree: modelArgDefs (PathToArgDefs, the leaves of
// each command), modelDeclaredCommands (declaredCommandPaths, the paths that
// carry a ze:command) and modelModifierClaims (pathToModifierClaims, what the
// modifier groups of each command claim of the words typed after it). Each is
// built over the default model on its first use, or installed together with
// the others by a process that already built them (SeedCommandModel). Only a
// SUCCESS is kept: the shipped model is embedded and cannot fail differently
// on a retry, but a test that registers a broken module for its own duration
// (RegisterModuleForTest) must not leave every later caller in the process
// refused. sync.OnceValues would keep that failure forever.
//
// The maps can be built before the process publishes the modules of its
// external plugins: the first route that judges a command's words
// (command.ValidateModelArgs, the tail judgment) builds them, and nothing
// orders that use after the publish. They are therefore not left to the order
// of the start: a publish that changes the module set builds each one that was
// built again from the joined set (PublishExternalModules,
// rebuildCommandArgDefs), and when one was not built its first use reads the
// set DefaultLoader answers then.
var (
	modelArgDefsMu        sync.Mutex
	modelArgDefs          map[string][]command.ArgDef
	modelDeclaredCommands map[string]bool
	modelModifierClaims   map[string]command.ModifierClaims
)

// commandModel is the command model as held at one moment: each map nil when
// it was neither built nor seeded. A test that puts the model away and back
// holds it in this form (heldCommandModel, installCommandModel).
type commandModel struct {
	argDefs  map[string][]command.ArgDef
	declared map[string]bool
	claims   map[string]command.ModifierClaims
}

// SeedCommandModel installs the argument definitions, the declared command
// paths and the modifier-group claims of m as the model every dispatch route
// judges a line against (command.ValidateModelArgs, the tail judgment). m
// MUST be BuildCommandMetadata over the schema DefaultLoader answered, which
// is the model each map would otherwise be built from on first use, so the
// three always describe one tree. A caller that seeds from a Resolved it
// keeps for its own life (the plugin server) MUST record itself with
// KeepsModuleSet before it asks DefaultLoader, so a publish cannot run
// between its read and its seed.
//
// The daemon seeds them at startup because building them on first use is not
// free: before DefaultLoader shared one resolution per process, the model was
// loaded and resolved a second time there, about 70 ms on a laptop, paid by
// the first plugin command, which then reached the plugin after the first BGP
// UPDATE it was meant to precede. Seeding the definitions alone left the
// first judged line to build the claims and the declared paths from the
// model again. Safe for concurrent use; the maps are shared and MUST NOT be
// written after the call.
func SeedCommandModel(m CommandMetadata) {
	installCommandModel(commandModel{argDefs: m.ArgDefs, declared: m.Declared, claims: m.ModifierClaims})
}

// installCommandModel installs held as the command model, each map as held.
// Safe for concurrent use.
func installCommandModel(held commandModel) {
	modelArgDefsMu.Lock()
	defer modelArgDefsMu.Unlock()
	modelArgDefs = held.argDefs
	modelDeclaredCommands = held.declared
	modelModifierClaims = held.claims
}

// heldCommandModel answers the command model as held now, each map nil when
// it was neither built nor seeded. Safe for concurrent use.
func heldCommandModel() commandModel {
	modelArgDefsMu.Lock()
	defer modelArgDefsMu.Unlock()
	return commandModel{argDefs: modelArgDefs, declared: modelDeclaredCommands, claims: modelModifierClaims}
}

// ResetCommandArgDefsForTest empties the command model (the argument
// definitions, the declared command paths and the modifier-group claims), so
// the next use of each loads the model, and returns the function that
// restores them. A test in another package uses it to prove a producer
// seeded the model rather than inheriting it from an earlier test.
// MUST be paired with the returned restore, typically through t.Cleanup. Not
// safe for use in parallel with another test that validates arguments.
func ResetCommandArgDefsForTest() (restore func()) {
	modelArgDefsMu.Lock()
	saved := commandModel{argDefs: modelArgDefs, declared: modelDeclaredCommands, claims: modelModifierClaims}
	modelArgDefs = nil
	modelDeclaredCommands = nil
	modelModifierClaims = nil
	modelArgDefsMu.Unlock()
	return func() { installCommandModel(saved) }
}

// commandArgDefs is the command.ArgDefSource every dispatch route reads: the
// argument definitions the default model declares at path, nil when it
// declares none. The first call loads the model unless SeedCommandModel ran.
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

// commandDeclared is the command.DeclaredCommandSource LookupLocalData and the
// tail judgment's resolver read: true when path is a declared ze:command node
// in the default model. The first call builds the declared paths unless
// SeedCommandModel ran. Safe for concurrent use.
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

// commandModifierClaims is the command.ModifierClaimSource the tail judgment
// reads: what the modifier groups the default model declares for the command
// at path claim, the zero value when it declares none. The first call builds
// the claims of every command unless SeedCommandModel ran, so a judged line
// costs one map lookup. Safe for concurrent use.
func commandModifierClaims(path string) (command.ModifierClaims, error) {
	modelArgDefsMu.Lock()
	defer modelArgDefsMu.Unlock()
	if modelModifierClaims == nil {
		schema, err := DefaultLoader()
		if err != nil {
			return command.ModifierClaims{}, err
		}
		modelModifierClaims = pathToModifierClaims(schema)
	}
	return modelModifierClaims[path], nil
}

// pathToModifierClaims walks all -cmd YANG modules of schema and builds, for
// each command whose modifier groups claim a word, what they claim, by CLI
// path. It reads the same command tree PathToArgDefs reads, so a group's
// leaves and the command's own are declared once, in the model.
func pathToModifierClaims(schema *Resolved) map[string]command.ModifierClaims {
	result := make(map[string]command.ModifierClaims)
	collectModifierClaims(BuildCommandTree(schema), "", result)
	return result
}

// collectModifierClaims records the claims of every command at or below node.
// The recursion follows the command tree this process built from its own
// modules; no peer chooses its depth.
func collectModifierClaims(node *command.Node, prefix string, result map[string]command.ModifierClaims) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		if child == nil {
			continue
		}
		path := name
		if prefix != "" {
			var tb textbuf.Buffer
			path = tb.Str(prefix).Byte(' ').Str(name).String()
		}
		if child.WireMethod != "" {
			if claims := command.ModifierClaimsOf(child); !claims.IsEmpty() {
				result[path] = claims
			}
		}
		collectModifierClaims(child, path, result)
	}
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
