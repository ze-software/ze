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
//
// The declared metadata equals the summary command's in every field but one:
// AliasesPath names where the aliases come from, and show bgp family declares
// the summary set on its own path (bgp_child_barriers_test.go relies on that to
// tell a deliberate copy from an inherited one), so a family path inherits it
// from show bgp family, never from show bgp.
func TestShowBGPFamilyArgumentsKeepSummaryMetadata(t *testing.T) {
	const familyPath = "show bgp family"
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
	wantDeclared := command.DeclaredForCommand("show bgp")
	require.Equal(t, "show bgp", wantDeclared.AliasesPath)
	wantDeclared.AliasesPath = familyPath
	for _, name := range paths {
		t.Run(name, func(t *testing.T) {
			path := familyPath + " " + strings.Replace(name, "/", " ", 1)
			shape, declared := command.ShapeForCommand(path)
			require.True(t, declared)
			require.Equal(t, parentShape, shape)
			require.Equal(t, parentColumns, command.ColumnsForCommand(path))
			require.Equal(t, parentFields, command.AddressFieldsForCommand(path))
			require.Equal(t, parentAliases, command.AliasesForCommand(path))
			require.Equal(t, wantDeclared, command.DeclaredForCommand(strings.ToLower(path)))
		})
	}
}
