package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestConfigTxBridgeVerifyOnlyLeavesCapabilitiesUntouched verifies that
// running TxCoordinator.VerifyOnly through configTxBridge collects Warnings,
// emits EventVerifyAbort, and never installs staged OPEN capabilities into the
// live capability injector.
//
// VALIDATES: AC-3 and A-2 across configTxBridge and capabilityStage.
// PREVENTS: commit verify mutating live OPEN capabilities before an apply runs.
func TestConfigTxBridgeVerifyOnlyLeavesCapabilitiesUntouched(t *testing.T) {
	t.Parallel()

	wantWarnings := []rpc.VerifyWarning{
		{
			Code:     "bgp-session-path",
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "peer-1",
			Message:  "peer carries management route",
			Fix:      "commit confirmed 120",
		},
	}
	plugins := []pluginDef{
		{
			name:  "bgp",
			roots: []string{"bgp"},
			verifyResp: &rpc.ConfigVerifyOutput{
				Status:       rpc.StatusOK,
				Capabilities: roleDeclaration("03"),
				Warnings:     wantWarnings,
			},
		},
	}
	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, plugins)
	s.capInjector = plugin.NewCapabilityInjector()
	seedCapabilities(t, s, "bgp", roleDeclaration("00"))

	gw := newConfigEventGateway(s)
	verifySections := map[string][]rpc.ConfigSection{
		"bgp": {{Root: "bgp", Data: `{"router-id":"5.6.7.8"}`}},
	}
	bridge := newConfigTxBridge(s, gw, []string{"bgp"}, verifySections)
	bridge.capabilities.verifiers = map[string]bool{"bgp": false}
	require.NoError(t, bridge.Subscribe(context.Background()))
	defer bridge.Close()

	coord, err := transaction.NewTxCoordinator(gw, []transaction.Participant{
		{Name: "bgp", Scope: instancekey.Default(), ConfigRoots: []string{"bgp"}},
	}, nil)
	require.NoError(t, err)
	coord.SetVerifyOrigin(&rpc.VerifyOrigin{
		Surface:         "ssh",
		RemoteAddr:      "198.51.100.7",
		SupportsConfirm: true,
	})

	res := coord.VerifyOnly(context.Background(), map[string][]transaction.DiffSection{
		"bgp": {{Root: "bgp", Changed: `{}`}},
	})
	assert.Equal(t, transaction.StateAborted, res.State)
	assert.NoError(t, res.Err)
	assert.Equal(t, wantWarnings, res.Warnings)

	// Restore capabilities (no-op since nothing was installed) and confirm live store is unchanged.
	require.NoError(t, bridge.restoreCapabilities())
	got := s.GetPluginCapabilitiesForSelectors(capabilityReloadPeer)
	require.Len(t, got, 1)
	assert.Equal(t, "bgp", got[0].Plugin)
	assert.Equal(t, []byte{0x00}, got[0].Value)
	assert.Equal(t, 1, plugins[0].responder.getVerifyCalls())
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls())
}
