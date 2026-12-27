// Design: docs/architecture/bgp/structural-forwarding.md -- per-VRF route server isolation
// Related: host.go -- rsHost
// Related: config_tx.go -- parseQueueSizeSections

package rs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestSingleProcessPluginsIsolateVRFs verifies that the single-process route
// server isolates overlapping peer IP 192.0.2.2 across default, red, and blue
// (peer state, show bgp rs per-instance command dispatch, peer-down cleanup,
// and RFC 7947 Section 2.2.2.1 import as-path-prepend checks in named VRFs)
// with zero cross-VRF bleed.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (rs per-VRF isolation).
// PREVENTS: cross-VRF bleed on route-server peers, CLI views, or prepend checks.
func TestSingleProcessPluginsIsolateVRFs(t *testing.T) {
	t.Parallel()

	for _, decl := range commandDecls() {
		assert.True(t, decl.Instance, "command %q must declare Instance: true", decl.Name)
	}
	assert.True(t, command.AnswersInInstance(cmdShowBGPRS))

	host := newRSHost(nil, workerQueueSizeDefault)
	t.Cleanup(func() { host.stopAll(true) })

	// Bring up overlapping peer IP 192.0.2.2 across default, red, and blue
	// (plus a second client in red).
	require.NoError(t, host.handleStructuredEvents([]any{
		&rpc.StructuredEvent{
			NetworkInstance: "", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.2", PeerName: "p-def", PeerOwner: 10, ConnectionID: 1, DestinationSession: 1, RSClient: true,
		},
		&rpc.StructuredEvent{
			NetworkInstance: "red", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.2", PeerName: "p-red-1", PeerOwner: 10, ConnectionID: 1, DestinationSession: 1, RSClient: true,
		},
		&rpc.StructuredEvent{
			NetworkInstance: "red", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.3", PeerName: "p-red-2", PeerOwner: 11, ConnectionID: 2, DestinationSession: 2, RSClient: true,
		},
		&rpc.StructuredEvent{
			NetworkInstance: "blue", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.2", PeerName: "p-blue", PeerOwner: 10, ConnectionID: 1, DestinationSession: 1, RSClient: true,
		},
	}))

	peersUp := func(inst string) int {
		st, data, err := host.handleCommandWithPipes(sdk.CommandInstance{Name: inst}, cmdShowBGPRS, []sdk.PipeOperation{{Name: pipeOpSummary}})
		require.NoError(t, err)
		require.Equal(t, statusDone, st)
		doc, ok := data.(map[string]any)
		require.True(t, ok)
		n, _ := doc["peers-up"].(int)
		return n
	}

	assert.Equal(t, 1, peersUp(""))
	assert.Equal(t, 2, peersUp("red"))
	assert.Equal(t, 1, peersUp("blue"))

	// Taking 192.0.2.2 down in red drops ONLY red's count; default and blue stay 1.
	require.NoError(t, host.handleStructuredEvents([]any{
		&rpc.StructuredEvent{
			NetworkInstance: "red", EventType: rpc.EventKindState, State: rpc.SessionStateDown,
			PeerAddress: "192.0.2.2", PeerName: "p-red-1", PeerOwner: 10, ConnectionID: 1, DestinationSession: 1, RSClient: true,
		},
	}))
	assert.Equal(t, 1, peersUp(""))
	assert.Equal(t, 1, peersUp("red"))
	assert.Equal(t, 1, peersUp("blue"))

	// RFC 7947 Section 2.2.2.1 import as-path-prepend check enforces named VRFs
	// and names "network instance red" in the refusal error.
	badSections := []sdk.ConfigSection{
		{
			Root: policy.RootName,
			Data: `{"policy":{"statement":{"prepend-in":{"rule":{"r1":{"set":{"as-path-prepend":"65000"},"action":"accept"}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"session":{"rs-client":true},"filter":{"import":{"filters":["prepend-in"]}}}}}}}}}`,
		},
	}
	_, _, err := parseQueueSizeSections(badSections)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red peer 192.0.2.2")
}
