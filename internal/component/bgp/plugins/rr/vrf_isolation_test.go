// Design: docs/architecture/bgp/structural-forwarding.md -- per-VRF route reflector isolation
// Related: host.go -- rrHost
// Related: doctor.go -- checkReflectorAttachGrantsTree

package rr

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRRIsolatesVRFs verifies that rrHost isolates overlapping peer IP
// 192.0.2.2 in default, red, and blue across peer state, CLI commands
// (show rr / show rr peers with Instance: true), and peer-down cleanup, and
// that rr's attach-grants doctor check walks network/instance/*/bgp and names
// network instance red in findings and fixes.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (rr per-VRF isolation & doctor).
// PREVENTS: cross-VRF bleed on RR peers or silent skip of VRF bus grants in doctor.
func TestRRIsolatesVRFs(t *testing.T) {
	t.Parallel()

	for _, decl := range commandDecls() {
		assert.True(t, decl.Instance, "command %q must declare Instance: true", decl.Name)
	}
	assert.True(t, command.AnswersInInstance(cmdShowRR))
	assert.True(t, command.AnswersInInstance(cmdShowRRPeers))

	host := newRRHost(nil, context.Background())
	t.Cleanup(func() { host.stopAll(false) })

	// Bring up 1 peer in default, 2 peers in red, 1 peer in blue (all sharing 192.0.2.2!).
	require.NoError(t, host.handleStructuredEvents([]any{
		&rpc.StructuredEvent{
			NetworkInstance: "", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.2", PeerOwner: 10, ConnectionID: 1, SessionGeneration: 1, DestinationSession: 1, RouteReflectorClient: true,
		},
		&rpc.StructuredEvent{
			NetworkInstance: "red", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.2", PeerOwner: 10, ConnectionID: 1, SessionGeneration: 1, DestinationSession: 1, RouteReflectorClient: true,
		},
		&rpc.StructuredEvent{
			NetworkInstance: "red", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.3", PeerOwner: 11, ConnectionID: 2, SessionGeneration: 2, DestinationSession: 2, RouteReflectorClient: true,
		},
		&rpc.StructuredEvent{
			NetworkInstance: "blue", EventType: rpc.EventKindState, State: rpc.SessionStateUp,
			PeerAddress: "192.0.2.2", PeerOwner: 10, ConnectionID: 1, SessionGeneration: 1, DestinationSession: 1, RouteReflectorClient: true,
		},
	}))

	peersUp := func(inst string) int {
		st, data, err := host.handleCommand(sdk.CommandInstance{Name: inst}, cmdShowRR, nil, nil)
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
			PeerAddress: "192.0.2.2", PeerOwner: 10, ConnectionID: 1, DestinationSession: 1,
		},
	}))
	assert.Equal(t, 1, peersUp(""))
	assert.Equal(t, 1, peersUp("red"))
	assert.Equal(t, 1, peersUp("blue"))

	// Post-config attach-grants doctor check walks network/instance/red/bgp when
	// top-level bgp is absent and names "network instance red" in finding & fix.
	tree := config.NewTree()
	ep := config.NewTree()
	ep.Set("internal", rrPluginName)
	tree.GetOrCreateContainer("bus").AddListEntry("endpoint", "rr1", ep)

	peerNode := config.NewTree()
	sendNode := peerNode.GetOrCreateContainer("bus").GetOrCreateContainer("send")
	sendNode.SetSlice("to", []string{"/bus/endpoint/rr1"})
	recvNode := peerNode.GetOrCreateContainer("bus").GetOrCreateContainer("receive")
	recvNode.Set("allow", "none")

	instNode := config.NewTree()
	instNode.GetOrCreateContainer("bgp").AddListEntry("peer", "192.0.2.2", peerNode)
	tree.GetOrCreateContainer("network").AddListEntry("instance", "red", instNode)

	findings := checkReflectorAttachGrantsTree(tree)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPRRGrantMissing, findings[0].Code)
	assert.Contains(t, findings[0].Message, "network instance red bgp peer 192.0.2.2")
	assert.Contains(t, findings[0].Fix, "set network instance red bgp peer 192.0.2.2")
}
