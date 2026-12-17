// Design: docs/architecture/api/commands.md — collision: a view named like a child command
// Related: pipe_filter.go — RegisterPipeFilters, which refuses a pipe operation named like a child
// Related: alias.go — RegisterAliases and RegisterPluginAliases, which refuse a pipe alias named like a child
// Related: command_scope.go — RegisterPluginCommandDeclarations, which records a plugin's command paths

package command

import (
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The two kinds of view a command registers, as a refusal names them.
const (
	ViewPipeOperation = "pipe operation"
	ViewPipeAlias     = "pipe alias"
)

// commandPaths holds every command path this process serves that a
// registration told this package about: the compiled-in commands the
// dispatcher registers and the children an offline tool declares under its
// local route (owner ""), and each plugin's declared commands (owner its
// name). It answers one question: is a word typed after a command one of its
// child commands, so that the line's reading takes it as part of the command
// (dispatchedCommand) and a view of the command named like it would answer
// only through the pipe.
//
// Safe for concurrent use.
var commandPaths = struct {
	mu      sync.RWMutex
	byPath  map[string]string
	byOwner map[string][]string
}{byPath: make(map[string]string), byOwner: make(map[string][]string)}

// RegisterCommandPath records a compiled-in command this process serves,
// refusing it when its parent command registers a view (a pipe operation or a
// pipe alias) named like its last word: the dispatcher judges that word as the
// child first, so the parent's view would answer only through the pipe.
//
// The dispatcher calls it for every command it registers, after every init()
// declared its views, and an offline tool that answers its own children under
// one local route records each child it declares, so the line's reading takes
// the child as part of the command rather than refusing it as a word typed
// after the route. Recording one path twice is no change, so a test that
// builds several dispatchers registers each path as often as it likes.
//
// Safe for concurrent use.
func RegisterCommandPath(path string) error {
	if refusal := registerCommandPathFor("", path); refusal != nil {
		return refusal
	}
	return nil
}

// registerCommandPathFor records path under owner ("" for compiled-in) after
// the view check, answering the refusal when the parent's view clashes.
func registerCommandPathFor(owner, path string) *opererr.Error {
	path = normalizeCommand(path)
	if path == "" {
		return nil
	}
	if refusal := childNamedLikeView(path); refusal != nil {
		return refusal
	}
	commandPaths.mu.Lock()
	defer commandPaths.mu.Unlock()
	if owner == compiledInOwner {
		commandPaths.byPath[path] = compiledInOwner
		return nil
	}
	if !slices.Contains(commandPaths.byOwner[owner], path) {
		commandPaths.byOwner[owner] = append(commandPaths.byOwner[owner], path)
	}
	if _, held := commandPaths.byPath[path]; !held {
		commandPaths.byPath[path] = owner
	}
	return nil
}

// unregisterPluginCommandPaths takes back the command paths one plugin
// recorded. A compiled-in path is never an owner's, so it stays, and so does a
// path another plugin recorded too, which that plugin then holds.
func unregisterPluginCommandPaths(owner string) {
	commandPaths.mu.Lock()
	defer commandPaths.mu.Unlock()
	paths := commandPaths.byOwner[owner]
	delete(commandPaths.byOwner, owner)
	for _, path := range paths {
		if commandPaths.byPath[path] != owner {
			continue
		}
		delete(commandPaths.byPath, path)
		for other, recorded := range commandPaths.byOwner {
			if slices.Contains(recorded, path) {
				commandPaths.byPath[path] = other
				break
			}
		}
	}
}

// commandPathRecorded reports whether path is a recorded command path.
func commandPathRecorded(path string) bool {
	commandPaths.mu.RLock()
	defer commandPaths.mu.RUnlock()
	_, held := commandPaths.byPath[path]
	return held
}

// childNamedLikeView answers the refusal of a child command whose last word a
// view of its parent carries, or a protocol provider registered on its parent
// uses as its protocol or as one of its views, or nil. Only the parent's own
// views and providers count, one word above the child: a view a longer or
// shorter path registers is another command's, and alias-against-alias
// shadowing stays allowed.
func childNamedLikeView(path string) *opererr.Error {
	parent, name, nested := strings.CutLast(path, " ")
	// refuse-by-default: guards registerCommandPathFor -- a one-word path is a root command with no parent, so no view can be named like it and the path is recorded.
	if !nested {
		return nil
	}
	if set, held := pipeFilterRegistry.get(parent); held {
		if _, clash := set.byName[name]; clash {
			return ViewChildClash(parent, name, ViewPipeOperation)
		}
	}
	if set, held := aliasRegistry.get(parent); held {
		if _, clash := set.byName[name]; clash {
			return ViewChildClash(parent, name, ViewPipeAlias)
		}
	}
	if view, named := providerNamedLike(parent, name); named {
		return ViewChildClash(parent, name, view)
	}
	return nil
}

// viewChildRefusal refuses a pipe operation named like a child command of the
// command path it sits on, or answers nil.
func viewChildRefusal(commands []string, filters []PipeFilter) *opererr.Error {
	names := make([]string, 0, len(filters))
	for i := range filters {
		names = append(names, filters[i].Name)
	}
	return viewNamedLikeChild(commands, names, ViewPipeOperation)
}

// viewNamedLikeChild refuses a view of one of commands whose name is the last
// word of a recorded child command of that same command, or answers nil.
func viewNamedLikeChild(commands, names []string, view string) *opererr.Error {
	for _, command := range commands {
		parent := normalizeCommand(command)
		if parent == "" {
			continue
		}
		for _, name := range names {
			if commandPathRecorded(parent + " " + strings.ToLower(name)) {
				return ViewChildClash(parent, strings.ToLower(name), view)
			}
		}
	}
	return nil
}

// ViewChildClash is the refusal of a view (view is "pipe operation" or "pipe
// alias") of parent named like its child command `<parent> <name>`, whichever
// of the two was registered second. Stage 1 words its refusal of a plugin's own
// message with it too, so both sides of the process boundary read alike.
func ViewChildClash(parent, name, view string) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("the ").Str(view).Str(" ").Str(name).Str(" of ").Quoted(parent).
		Str(" is named like the child command ").Quoted(parent + " " + name)
	why.Str("a word typed after a command runs its child command first, so the ").Str(view).
		Str(" would answer only through the pipe")
	fix.Str("rename the ").Str(view).Str(" ").Str(name).Str(" of ").Str(parent).
		Str(", or the command ").Str(parent).Str(" ").Str(name)
	return opererr.New(problem.String(), why.String(), fix.String())
}
