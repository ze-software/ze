package rpki

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// VALIDATES: `show bgp rpki` declares its answer shape from this package's
// init() (register.go): a tab of cache-server rows read against the declared
// column order, whose address field is address, the values commandDecls sends
// at Stage 1. The Stage 1 restatement is accepted and withdrawing it leaves the
// declaration.
// PREVENTS: the command the daemon serves through its builtin proxy
// (register_commands.go) resolving no shape in a process that never ran this
// plugin's Stage 1, so the pipe layer refuses no row operator before dispatch.
func TestShowBGPRPKIDeclaresItsShapeInCore(t *testing.T) {
	if shape, declared := command.ShapeForCommand(commandShowRPKI); !declared || shape != command.ShapeTab {
		t.Errorf("%s = %v/%v, want tab/declared", commandShowRPKI, shape, declared)
	}
	if fields := command.AddressFieldsForCommand(commandShowRPKI); !slices.Equal(fields, []string{"address"}) {
		t.Errorf("%s address fields = %v, want [address]", commandShowRPKI, fields)
	}

	commandtest.RequireDeclaredShapesInCore(t, commandDecls())
}
