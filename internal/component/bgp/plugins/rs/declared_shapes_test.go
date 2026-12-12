package rs

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// VALIDATES: `show bgp rs` declares its answer shape from this package's init()
// (register.go): a tab of rows read against peer, address, remote and up, whose
// address field is address, the values commandDecls sends at Stage 1. The
// Stage 1 restatement is accepted and withdrawing it leaves the declaration.
// PREVENTS: the command the daemon serves through its builtin proxy resolving
// no shape in a process that never ran this plugin's Stage 1, so the pipe layer
// refuses no row operator before dispatch and nothing publishes the answer's
// columns (TestEveryShowBgpPathDeclaresAShape in cmd/peer failed on it).
func TestShowBGPRSDeclaresItsShapeInCore(t *testing.T) {
	if shape, declared := command.ShapeForCommand(cmdShowBGPRS); !declared || shape != command.ShapeTab {
		t.Errorf("%s = %v/%v, want tab/declared", cmdShowBGPRS, shape, declared)
	}
	columns := command.ColumnsForCommand(cmdShowBGPRS)
	if len(columns) != 1 || !slices.Equal(columns[0], command.ColumnOrder{"peer", "address", "remote", "up"}) {
		t.Errorf("%s columns = %v, want [[peer address remote up]]", cmdShowBGPRS, columns)
	}
	if fields := command.AddressFieldsForCommand(cmdShowBGPRS); !slices.Equal(fields, []string{"address"}) {
		t.Errorf("%s address fields = %v, want [address]", cmdShowBGPRS, fields)
	}

	commandtest.RequireDeclaredShapesInCore(t, commandDecls())
}
