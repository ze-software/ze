// Design: docs/architecture/api/commands.md -- internal plugin-only plumbing commands refused when typed by an operator
// Related: internal_only.go -- RegisterInternalOnlyCommand and InternalOnlyCommandFix

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: RegisterInternalOnlyCommand normalizes command paths, returns the
// registered fix via InternalOnlyCommandFix, rejects empty paths or fixes with
// a BUG panic, and EmptyInternalOnlyCommandsForTest restores prior entries.
// PREVENTS: silent loss or mis-normalization of internal-only command guards.
func TestRegisterInternalOnlyCommand(t *testing.T) {
	t.Cleanup(EmptyInternalOnlyCommandsForTest())

	_, found := InternalOnlyCommandFix("request bgp rib query-routes")
	assert.False(t, found)

	RegisterInternalOnlyCommand("  Request   BGP Rib Query-Routes ", " show rib bgp ")

	fix, found := InternalOnlyCommandFix("request bgp rib query-routes")
	require.True(t, found)
	assert.Equal(t, "show rib bgp", fix)

	fix, found = InternalOnlyCommandFix("REQUEST  BGP  RIB  QUERY-ROUTES")
	require.True(t, found)
	assert.Equal(t, "show rib bgp", fix)

	_, found = InternalOnlyCommandFix("")
	assert.False(t, found)

	assert.PanicsWithValue(t, "BUG: command.RegisterInternalOnlyCommand: no command path", func() {
		RegisterInternalOnlyCommand("   ", "show rib bgp")
	})
	assert.PanicsWithValue(t, "BUG: command.RegisterInternalOnlyCommand: no fix for request bgp rib query-selected", func() {
		RegisterInternalOnlyCommand("request bgp rib query-selected", "   ")
	})
}
