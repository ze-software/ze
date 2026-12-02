// Design: docs/architecture/api/commands.md -- family arguments preserve summary metadata

package peer

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
)

// TestShowBGPFamilyArgumentsKeepSummaryMetadata checks the summary command's
// metadata after both values, using every family registered in the binary.
func TestShowBGPFamilyArgumentsKeepSummaryMetadata(t *testing.T) {
	paths := family.RegisteredFamilyNames()
	require.NotEmpty(t, paths, "the family population must be linked")
	parentShape, parentDeclared := command.ShapeForCommand("show bgp")
	require.True(t, parentDeclared)
	parentColumns := command.ColumnsForCommand("show bgp")
	require.NotEmpty(t, parentColumns)
	parentFields := command.AddressFieldsForCommand("show bgp")
	require.NotEmpty(t, parentFields)
	parentAliases := command.AliasesForCommand("show bgp")
	require.NotEmpty(t, parentAliases)
	for _, name := range paths {
		t.Run(name, func(t *testing.T) {
			path := "show bgp family " + strings.Replace(name, "/", " ", 1)
			shape, declared := command.ShapeForCommand(path)
			require.True(t, declared)
			require.Equal(t, parentShape, shape)
			require.Equal(t, parentColumns, command.ColumnsForCommand(path))
			require.Equal(t, parentFields, command.AddressFieldsForCommand(path))
			require.Equal(t, parentAliases, command.AliasesForCommand(path))
			require.Equal(t, command.DeclaredForCommand("show bgp"), command.DeclaredForCommand(strings.ToLower(path)))
		})
	}
}
