// Design: docs/architecture/api/commands.md -- family narrowing preserves show bgp metadata

package peer

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestShowBGPFamilyArgumentsKeepSummaryMetadata checks that retired
// `show bgp family <afi> <safi>` refuses with fix
// `show bgp | limit family <afi/safi>` for every registered family, while
// that same fix line resolves against `show bgp`'s declared metadata. The
// refusal is the dispatcher's answer to the retired spelling `show bgp`
// declares (show_bgp_retired.go, spec-cli-command-rationalization-families
// AC-11): the declared why, and the family filled in from the typed
// placeholder only because the address-family kind holds it.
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
			pipeLine := "show bgp | limit family " + name
			dispatcher := ctx.Server.Dispatcher()
			assert.Nil(t, dispatcher.Lookup(retiredLine), "retired path %q must not be a registered command", retiredLine)
			retiredResp, retiredErr := dispatcher.Dispatch(ctx, retiredLine)
			require.Error(t, retiredErr)
			require.NotNil(t, retiredResp)
			assert.Equal(t, plugin.StatusError, retiredResp.Status)
			assert.Nil(t, retiredResp.Data, "a refused line answers no data")
			refusal, isRefusal := errors.AsType[*opererr.Error](retiredErr)
			require.True(t, isRefusal, "%q: want an operator refusal, got %v", retiredLine, retiredErr)
			assert.Equal(t, `"`+retiredLine+`" is a retired spelling`, refusal.Problem())
			assert.Equal(t, whyRetiredFamily, refusal.Why())
			assert.Equal(t, pipeLine, refusal.Fix(), "the fix is the pipe line whose metadata is checked below")
			assert.Contains(t, retiredResp.Error, "fix: "+pipeLine)

			// The fix line `show bgp | limit family <afi/safi>` preserves
			// `show bgp` metadata.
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
