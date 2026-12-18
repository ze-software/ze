// Design: docs/architecture/api/commands.md -- internal plugin-only plumbing commands refused when typed by an operator
// Related: protocol_provider.go -- protocol provider hidden commands refused by the same dispatch guard

package command

import (
	"strings"
	"sync"
)

// internalOnlyCommands maps normalized command paths that are internal
// cross-plugin or provider plumbing to the operator-facing command that
// replaces them.
//
// Safe for concurrent use.
var internalOnlyCommands = struct {
	mu     sync.RWMutex
	byPath map[string]string
}{byPath: make(map[string]string)}

// RegisterInternalOnlyCommand declares, from init(), that path is an internal
// plugin-only plumbing command that an operator may not invoke directly, and
// records the operator-facing fix command shown in the refusal. An empty path
// or fix is a Ze defect and panics with BUG.
func RegisterInternalOnlyCommand(path, fix string) {
	normalized := normalizeCommand(path)
	if normalized == "" {
		panic("BUG: command.RegisterInternalOnlyCommand: no command path")
	}
	trimmedFix := strings.TrimSpace(fix)
	if trimmedFix == "" {
		panic("BUG: command.RegisterInternalOnlyCommand: no fix for " + normalized)
	}
	internalOnlyCommands.mu.Lock()
	defer internalOnlyCommands.mu.Unlock()
	internalOnlyCommands.byPath[normalized] = trimmedFix
}

// InternalOnlyCommandFix reports whether path is registered as an internal-only
// plumbing command and returns its operator-facing fix command.
//
// Safe for concurrent use.
func InternalOnlyCommandFix(path string) (string, bool) {
	normalized := normalizeCommand(path)
	if normalized == "" {
		return "", false
	}
	internalOnlyCommands.mu.RLock()
	defer internalOnlyCommands.mu.RUnlock()
	fix, ok := internalOnlyCommands.byPath[normalized]
	return fix, ok
}

// EmptyInternalOnlyCommandsForTest empties the internal-only command registry
// for one test and returns the function that restores what it held, which the
// test MUST call when it ends, typically through t.Cleanup. Not safe for
// concurrent use with another test that empties the registry.
func EmptyInternalOnlyCommandsForTest() (restore func()) {
	internalOnlyCommands.mu.Lock()
	defer internalOnlyCommands.mu.Unlock()
	saved := internalOnlyCommands.byPath
	internalOnlyCommands.byPath = make(map[string]string)
	return func() {
		internalOnlyCommands.mu.Lock()
		defer internalOnlyCommands.mu.Unlock()
		internalOnlyCommands.byPath = saved
	}
}
