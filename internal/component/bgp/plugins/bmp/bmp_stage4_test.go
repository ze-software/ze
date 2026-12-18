// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 BMP show payload contract
// Related: bmp.go -- commandDecls shape, column, and address-field declarations

package bmp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
)

func registerBMPDeclarationsForTest(t *testing.T) {
	t.Helper()
	const owner = "test-bmp-stage4"
	shapes, err := command.PluginShapesFromDecls(commandDecls())
	require.NoError(t, err)
	require.NoError(t, command.RegisterPluginShapes(owner, shapes))
	t.Cleanup(func() { command.UnregisterPluginShapes(owner) })
}

func TestBMPStage4RegistryParityAndDeclarations(t *testing.T) {
	registerBMPDeclarationsForTest(t)

	reg := registry.Lookup(bmpPluginName)
	require.NotNil(t, reg, "bgp-bmp must be registered")
	assert.Equal(t, commandDecls(), reg.Commands, "registry and SDK commandDecls must match")

	for _, decl := range commandDecls() {
		assert.Equal(t, "tab", decl.Shape, "command %s must declare tab shape", decl.Name)
		assert.NotEmpty(t, decl.Columns, "command %s must declare human-first columns", decl.Name)
		assert.NotEmpty(t, decl.AddressFields, "command %s must declare address fields", decl.Name)

		declared := command.DeclaredForCommand(decl.Name)
		metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{{
			Command:          decl.Name,
			PipeLayerReached: true,
			ShapeDeclared:    declared.ShapeDeclared,
			Shape:            declared.Shape,
			ColumnOrders:     len(declared.Columns),
		}})
		require.Empty(t, metaFindings, "%s Gate 1 findings", decl.Name)
	}
}

func TestBMPStage4PayloadContracts(t *testing.T) {
	registerBMPDeclarationsForTest(t)

	st := newBMPState()
	st.addRouter("192.0.2.1:11019")
	st.setRouterInfo("192.0.2.1:11019", "edge-1", "Ze router", []string{"init-info"})

	var ph PeerHeader
	ph.PeerAS = 65001
	ph.PeerBGPID = 0xc0000201
	ph.Address[12] = 192
	ph.Address[13] = 0
	ph.Address[14] = 2
	ph.Address[15] = 2
	st.peerUp("192.0.2.1:11019", ph, []family.Family{family.IPv4Unicast}, []string{"up"})

	// Bare `show bmp` carries the session, peer and collector rows beside the
	// totals; each retired subcommand is now one branch of that tree. The RIB
	// branch relays `request bgp rib query-routes | limit protocol bmp`, whose
	// payload contract is that command's own.
	senders := []*senderSession{{name: "col-1", address: "198.51.100.10", port: 11019}}
	rows := bmpShowRows{sessions: st.sessionRows(), peers: st.peerRows(), collectors: collectorRows(senders)}
	raw, err := json.Marshal(bmpOverviewPayload(rows))
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowBMP, raw)
}
