// Design: docs/architecture/api/commands.md -- family narrowing preserves show bgp metadata

package peer

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
)

// TestShowBGPFamilyArgumentsKeepSummaryMetadata checks that retired
// `show bgp family <afi> <safi>` refuses with fix
// `show bgp | limit family <afi/safi>` for every registered family, while
// `show bgp | limit family <afi/safi>` resolves against `show bgp`'s declared
// metadata.
func TestShowBGPFamilyArgumentsKeepSummaryMetadata(t *testing.T) {
	paths := family.RegisteredFamilyNames()
	require.NotEmpty(t, paths, "the family population must be linked")

	parentShape, parentDeclared := command.ShapeForCommand(cmdBgp)
	require.True(t, parentDeclared)
	parentColumns := command.ColumnsForCommand(cmdBgp)
	require.NotEmpty(t, parentColumns)
	parentFields := command.AddressFieldsForCommand(cmdBgp)
	require.NotEmpty(t, parentFields)
	parentAliases := command.AliasesForCommand(cmdBgp)
	require.NotEmpty(t, parentAliases)
	wantDeclared := command.DeclaredForCommand(cmdBgp)
	require.Equal(t, cmdBgp, wantDeclared.AliasesPath)

	ctx := newDispatchContext(&mockReactor{})

	for _, name := range paths {
		t.Run(name, func(t *testing.T) {
			// Retired `show bgp family <afi> <safi>` refuses with exact Stage 3 fix.
			retiredLine := "show bgp family " + strings.Replace(name, "/", " ", 1)
			retiredResp, retiredErr := ctx.Server.Dispatcher().Dispatch(ctx, retiredLine)
			require.Error(t, retiredErr)
			assert.ErrorIs(t, retiredErr, pluginserver.ErrUnknownCommand)
			require.NotNil(t, retiredResp)
			assert.Equal(t, plugin.StatusError, retiredResp.Status)
			assert.Contains(t, retiredResp.Error, "show bgp | limit family "+name)

			// `show bgp | limit family <afi/safi>` preserves `show bgp` metadata.
			pipeLine := "show bgp | limit family " + name
			cmdPart, _, errMsg := command.ProcessPipesDefaultFormatChecked(pipeLine, "")
			require.Empty(t, errMsg, "pipe chain %q must be accepted", pipeLine)
			require.Equal(t, cmdBgp, cmdPart)

			shape, declared := command.ShapeForCommand(cmdPart)
			require.True(t, declared)
			require.Equal(t, parentShape, shape)
			require.Equal(t, parentColumns, command.ColumnsForCommand(cmdPart))
			require.Equal(t, parentFields, command.AddressFieldsForCommand(cmdPart))
			require.Equal(t, parentAliases, command.AliasesForCommand(cmdPart))
			require.Equal(t, wantDeclared, command.DeclaredForCommand(cmdPart))
		})
	}
}
