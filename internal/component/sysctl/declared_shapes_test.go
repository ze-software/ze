package sysctl

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// VALIDATES: every command this component declares an answer shape for at
// Stage 1 holds that shape, its column order and its address fields in the
// registries from this package's init(), before any Stage 1 runs; the Stage 1
// restatement is accepted, and withdrawing it leaves the declaration in place.
// PREVENTS: a command the daemon serves through a builtin proxy
// (register_commands.go) resolving no shape in a process that never ran the
// plugin's Stage 1, so the pipe layer refuses no row operator before dispatch.
func TestCommandShapesDeclaredInCore(t *testing.T) {
	commandtest.RequireDeclaredShapesInCore(t, commandDecls())
}
