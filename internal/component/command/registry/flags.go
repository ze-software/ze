// Design: docs/architecture/cli/plugin-modes.md -- command flag inventory

package registry

import (
	"slices"
	"sort"
)

// Value-hint kinds for FlagSpec.ValueHint. Every nonempty hint consumes a
// value. Text has no suggested candidates; Family and File name their value
// sources. None means a boolean/switch with no value.
const (
	FlagValueNone   = ""
	FlagValueText   = "text"
	FlagValueFamily = "family"
	FlagValueFile   = "file"
)

// FlagSpec describes one flag a command reads: shell completion offers it by
// name and, when it carries a value, completes that value, and the tail
// judgment (command.tailArguments) leaves the flag and its value out of the
// command's grammar. It is the one declaration of a command's flags and of
// which of them takes a value; the shell generators read it rather than spell
// per-subcommand flag lists inline.
type FlagSpec struct {
	Name        string // full flag token, e.g. "--family"
	Description string // one-line help shown next to the flag
	ValueHint   string // one of the FlagValue* constants
}

// TakesValue reports whether the flag takes the word after it as its value
// (`--path <store>`): every hint but FlagValueNone consumes one.
func (f FlagSpec) TakesValue() bool {
	return f.ValueHint != FlagValueNone
}

var commandFlags = make(map[string][]FlagSpec)

// RegisterCommandFlags records the flags a command path accepts. The path is
// the space-separated command path the operator types after `ze`, by exact
// path and never inherited by a child: "exabgp plugin" for an offline root's
// subcommand, and the dispatcher's own path ("show data cat") for a command
// whose local handler reads a flag. Registering the same path again replaces
// the prior set. Safe for concurrent use; call it from init()/register.go.
func RegisterCommandFlags(path string, flags []FlagSpec) {
	mu.Lock()
	defer mu.Unlock()
	cp := make([]FlagSpec, len(flags))
	copy(cp, flags)
	commandFlags[path] = cp
}

// CommandFlags returns the flags registered for a command path, sorted by name.
// It returns nil when nothing is registered for the path.
func CommandFlags(path string) []FlagSpec {
	mu.RLock()
	defer mu.RUnlock()
	flags, ok := commandFlags[path]
	if !ok {
		return nil
	}
	out := make([]FlagSpec, len(flags))
	copy(out, flags)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// CommandFlag answers the flag path declares under name, the flag token as
// typed with no `=value`, and false when path declares no flag by that name.
// It copies and sorts nothing, so the dispatcher may ask it for every flag of
// a line. Safe for concurrent use.
func CommandFlag(path, name string) (FlagSpec, bool) {
	mu.RLock()
	defer mu.RUnlock()
	for _, flag := range commandFlags[path] {
		if flag.Name == name {
			return flag, true
		}
	}
	return FlagSpec{}, false
}

// CommandFlagPaths returns every registered flag-bearing command path, sorted.
// Used by tests and introspection.
func CommandFlagPaths() []string {
	mu.RLock()
	defer mu.RUnlock()
	paths := make([]string, 0, len(commandFlags))
	for p := range commandFlags {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths
}
