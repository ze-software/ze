// Design: docs/architecture/config/apply-ordering.md -- per-VRF BGP config operations
// Related: operation.go -- VerifyConfigOperation, ApplyConfigOperation
// Related: instance_reconcile.go -- ReconcileInstanceWithJournal, SetInstanceFileReloadFunc

package reactor

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/configop"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-32 -- VerifyConfigOperation and
// ApplyConfigOperation (RemovePeer, AddPeer, ModifyPeer, ReconcilePeers) act on
// the named network instance's peer map while leaving an identically named and
// identically addressed peer in default untouched, and journal rollback restores
// the named instance's prior peer.
// PREVENTS: named-instance peer operations failing with "is not running" or
// accidentally removing/modifying default-instance peers that share the same
// peer name or IP address.
func TestConfigOperationsScopedToNamedInstance(t *testing.T) {
	r := New(&Config{ConfigPath: "ze.conf", LocalAS: 65000, RouterID: 0x0a000001})
	bus := &operationEventBus{}
	r.SetEventBus(bus)

	defPeer := NewPeerSettings(mustParseAddr("192.0.2.2"), 65000, 65001, 0)
	defPeer.Name = "edge"
	defPeer.LocalAddress = mustParseAddr("192.0.2.1")
	require.NoError(t, r.AddPeer(defPeer))

	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{LocalAS: 65100, RouterID: 0xc0000201}))
	redPeer := NewPeerSettings(mustParseAddr("192.0.2.2"), 65100, 65010, 0)
	redPeer.Name = "edge"
	redPeer.NetworkInstance = "red"
	redPeer.LocalAddress = mustParseAddr("192.0.2.1")
	require.NoError(t, r.AddPeerInInstance("red", redPeer))

	rebound := *redPeer
	rebound.LocalAddress = mustParseAddr("192.0.2.11")
	r.SetInstanceFileReloadFunc(func(instance, _ string) ([]*PeerSettings, Globals, UpdateDelay, []*DynamicGroupConfig, error) {
		if instance != "red" {
			return nil, Globals{}, UpdateDelay{}, nil, nil
		}
		return []*PeerSettings{&rebound}, Globals{LocalAS: 65100, RouterID: 0xc0000201}, UpdateDelay{}, nil, nil
	})

	removeOp := &rpc.ConfigOperation{
		ID:              "red:bgp-remove-peer-edge",
		Root:            "network/instance/red/bgp",
		Owner:           "bgp",
		Type:            configop.RemovePeer,
		NetworkInstance: "red",
		Target:          rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "edge", NetworkInstance: "red"},
		Params:          rpc.ConfigOperationParams{Peer: "edge"},
	}
	addOp := &rpc.ConfigOperation{
		ID:              "red:bgp-add-peer-edge",
		Root:            "network/instance/red/bgp",
		Owner:           "bgp",
		Type:            configop.AddPeer,
		NetworkInstance: "red",
		Target:          rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "edge", NetworkInstance: "red"},
		Params:          rpc.ConfigOperationParams{Peer: "edge"},
	}

	require.NoError(t, r.VerifyConfigOperation("tx-rebind", removeOp))
	require.NoError(t, r.VerifyConfigOperation("tx-rebind", addOp))

	j := sdk.NewJournal()
	_, err := r.ApplyConfigOperation(removeOp, j)
	require.NoError(t, err)
	assert.Empty(t, r.PeersInInstance("red"), "red peer removed")
	require.Len(t, r.Peers(), 1, "default peer must remain untouched")
	assert.Equal(t, mustParseAddr("192.0.2.1"), r.Peers()[0].Settings().LocalAddress)

	addOut, err := r.ApplyConfigOperation(addOp, j)
	require.NoError(t, err)
	require.Len(t, addOut.Readiness, 1)
	assert.Equal(t, "192.0.2.11", addOut.Readiness[0].Resource)
	var ready bgpListenerReadyPayload
	for _, ev := range bus.events {
		if ev.EventType == bgpevents.EventListenerReady {
			payload, ok := ev.Payload.(string)
			require.True(t, ok)
			require.NoError(t, json.Unmarshal([]byte(payload), &ready))
		}
	}
	assert.Equal(t, bgpListenerReadyPayload{Address: "192.0.2.11", NetworkInstance: "red"}, ready)
	redPeers := r.PeersInInstance("red")
	require.Len(t, redPeers, 1)
	assert.Equal(t, mustParseAddr("192.0.2.11"), redPeers[0].Settings().LocalAddress)
	assert.Equal(t, "red", redPeers[0].Settings().NetworkInstance)
	assert.Equal(t, mustParseAddr("192.0.2.1"), r.Peers()[0].Settings().LocalAddress, "default peer still untouched")

	// Rollback restores red's original local address without disturbing default.
	require.Empty(t, j.Rollback())
	redPeers = r.PeersInInstance("red")
	require.Len(t, redPeers, 1)
	assert.Equal(t, mustParseAddr("192.0.2.1"), redPeers[0].Settings().LocalAddress)
	assert.Equal(t, mustParseAddr("192.0.2.1"), r.Peers()[0].Settings().LocalAddress)
}

// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-21 & AC-50 -- publishDeliveryGraphLocked
// publishes named-instance peers (even with no default-instance peers) with
// their NetworkInstance and /network/instance/<vrf>/bgp/peer/<name> paths so
// MaySendInInstance permits redistribute-orchestrator to originate BGP routes
// into overlapping peer IPs across VRFs.
// PREVENTS: named-VRF peers missing from DeliveryGraph and send-permission
// checks failing closed for redistribution and BGP plugins in VRFs.
func TestDeliveryGraphPublishesNamedInstancePeers(t *testing.T) {
	r := New(&Config{})
	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{LocalAS: 65001, RouterID: 0xc0000201}))
	require.NoError(t, r.ConfigureInstance("blue", 1002, "blue", []string{"eth2"}, &Config{LocalAS: 65002, RouterID: 0xc0000201}))

	redPeer := NewPeerSettings(mustParseAddr("192.0.2.2"), 65001, 65010, 0)
	redPeer.Name = "customer-red"
	redPeer.NetworkInstance = "red"
	require.NoError(t, r.AddPeerInInstance("red", redPeer))

	bluePeer := NewPeerSettings(mustParseAddr("192.0.2.2"), 65002, 65020, 0)
	bluePeer.Name = "customer-blue"
	bluePeer.NetworkInstance = "blue"
	require.NoError(t, r.AddPeerInInstance("blue", bluePeer))

	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()

	g := r.DeliveryGraph()
	require.NotNil(t, g)
	assert.Equal(t, "/network/instance/red/bgp/peer/customer-red", g.ParticipantPathForAddrInInstance("red", "192.0.2.2"))
	assert.Equal(t, "/network/instance/blue/bgp/peer/customer-blue", g.ParticipantPathForAddrInInstance("blue", "192.0.2.2"))
	assert.Empty(t, g.ParticipantPathForAddrInInstance("", "192.0.2.2"), "default instance has no peer")
}
