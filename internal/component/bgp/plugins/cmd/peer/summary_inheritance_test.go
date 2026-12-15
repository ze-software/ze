// Design: docs/architecture/api/commands.md -- family narrowing preserves show bgp metadata

package peer

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
)

// TestShowBGPFamilyArgumentsKeepSummaryMetadata checks that the former
// `show bgp family <afi> <safi>` gets the ordinary leftover-word refusal for
// every registered family (no former spelling is recognized,
// docs/architecture/api/commands.md, Design decisions, 2026-12-13), while
// `show bgp peer | limit family <afi/safi>` resolves against `show bgp peer`'s declared
// metadata.
func TestShowBGPFamilyArgumentsKeepSummaryMetadata(t *testing.T) {
	paths := family.RegisteredFamilyNames()
	require.NotEmpty(t, paths, "the family population must be linked")

	parentShape, parentDeclared := command.ShapeForCommand(cmdBgpPeer)
	require.True(t, parentDeclared)
	parentColumns := command.ColumnsForCommand(cmdBgpPeer)
	require.NotEmpty(t, parentColumns)
	parentFields := command.AddressFieldsForCommand(cmdBgpPeer)
	require.NotEmpty(t, parentFields)
	// The peer list declares `| capabilities` and `| statistics`, each a
	// `| select` over the row, and no `| peers`, which went with the subject
	// becoming the peer list (docs/architecture/api/commands.md, Design
	// decisions, the 2026-12-14 rows).
	parentAliases := command.AliasesForCommand(cmdBgpPeer)
	aliasExpansions := make(map[string]string, len(parentAliases))
	for _, alias := range parentAliases {
		aliasExpansions[alias.Name] = alias.Expansion
	}
	require.Equal(t, aliasCapabilitiesExpansion, aliasExpansions[pipeOpCapabilities])
	require.Equal(t, aliasStatisticsExpansion, aliasExpansions[pipeOpStatistics])
	require.NotContains(t, aliasExpansions, "peers")
	wantDeclared := command.DeclaredForCommand(cmdBgpPeer)
	require.Equal(t, cmdBgpPeer, wantDeclared.AliasesPath)
	require.Equal(t, parentColumns, wantDeclared.Columns)

	ctx := newDispatchContext(&mockReactor{})

	for _, name := range paths {
		t.Run(name, func(t *testing.T) {
			// The former `show bgp family <afi> <safi>` is three words, never
			// the default selector's value, so it gets the ordinary
			// leftover-word refusal and names no family.
			formerLine := "show bgp peer family " + strings.Replace(name, "/", " ", 1)
			pipeLine := "show bgp peer | limit family " + name
			dispatcher := ctx.Server.Dispatcher()
			assert.Nil(t, dispatcher.Lookup(formerLine), "former path %q must not be a registered command", formerLine)
			formerResp, formerErr := dispatcher.Dispatch(ctx, formerLine)
			require.Error(t, formerErr)
			require.NotNil(t, formerResp)
			assert.Equal(t, plugin.StatusError, formerResp.Status)
			assert.Nil(t, formerResp.Data, "a refused line answers no data")
			assertLeftoverWords(t, formerErr, formerLine)
			assert.Contains(t, formerResp.Error, "fix: "+leftoverFix)
			assert.NotContains(t, formerResp.Error, pipeLine, "no fix names the family the former words spelled")

			// The family is reached through `show bgp peer | limit family
			// <afi/safi>`, which preserves `show bgp peer` metadata.
			cmdPart, _, errMsg := command.ProcessPipesDefaultFormatChecked(pipeLine, "")
			require.Empty(t, errMsg, "pipe chain %q must be accepted", pipeLine)
			require.Equal(t, cmdBgpPeer, cmdPart)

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
