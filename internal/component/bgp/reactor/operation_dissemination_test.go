// Design: docs/architecture/api/architecture.md -- runtime ownership at config operations.
package reactor

import (
	"context"
	"encoding/json"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestOperationCandidateResolvesRuntimeOwner reaches the real per-transaction
// candidate producer and modify-peer apply. Pure builders supply no owner;
// final-only changes must keep the authenticated live owner and connection.
func TestOperationCandidateResolvesRuntimeOwner(t *testing.T) {
	for _, dynamic := range []bool{false, true} {
		name := "static source"
		if dynamic {
			name = "dynamic group source"
		}
		t.Run(name, func(t *testing.T) {
			runtime := newOriginRuntimeSDKFixture(t, true)
			f := runtime.writer
			f.api.r.bindEvents = bgpserver.NewEventDispatcher(runtime.host)
			f.peer.settings.Name = "destination"
			live := f.peer.selectedOwnerSnapshot()
			require.NotNil(t, live)
			require.NoError(t, live.err)
			require.True(t, live.owner.IsSet())
			destination := f.peer.settingsSnapshot()
			destination.DisseminationOwner = busgraph.DisseminationOwner{}
			destination.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
			source := &PeerSettings{Name: "source", Address: netip.MustParseAddr("192.0.2.79"),
				Bus: testBusSourceLease(runtime.name)}
			peers := []*PeerSettings{source, destination}
			var groups []*DynamicGroupConfig
			if dynamic {
				source.Address = netip.Addr{}
				peers = []*PeerSettings{destination}
				groups = []*DynamicGroupConfig{{GroupName: "sources", Settings: source}}
			}
			var loads atomic.Int32
			f.api.r.SetConfigPath("runtime-operation-owner")
			f.api.r.SetReloadFunc(func(string) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
				loads.Add(1)
				return peers, Globals{}, groups, nil
			})
			op := &rpc.ConfigOperation{ID: "bgp-modify-peer-destination", Root: "bgp", Owner: "bgp",
				Type: configop.ModifyPeer, Target: rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "destination"},
				Params: rpc.ConfigOperationParams{Peer: "destination"}}
			const tx = "runtime-owner-final-only"
			resolved, _, err := f.api.resolveOperationCandidate(tx, op)
			require.NoError(t, err)
			require.Equal(t, live.owner, resolved.DisseminationOwner)
			require.False(t, destination.DisseminationOwner.IsSet(), "resolution mutated the cached pure candidate")
			require.False(t, source.DisseminationOwner.IsSet(), "resolution mutated the source template")
			require.NoError(t, f.api.r.VerifyConfigOperation(tx, op))
			session, owner := f.peer.currentSession(), f.peer.sourceOwner
			j := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: tx, deadline: time.Now().Add(time.Minute)}
			_, err = f.api.r.ApplyConfigOperation(op, j)
			require.NoError(t, err)
			require.Same(t, f.peer, f.api.r.peers[f.peer.settings.PeerKey()])
			require.Same(t, session, f.peer.currentSession())
			require.Equal(t, owner, f.peer.sourceOwner)
			require.Equal(t, routepolicy.FinalReject, f.peer.ExportPolicy().Final())
			require.Equal(t, int32(1), loads.Load(), "verify and apply must share only the pure parse")
			require.NoError(t, f.api.r.CompleteSourcePolicyTx(context.Background(), tx, true))
		})
	}
}

// TestReconcilePeersVerifyRuntimeOwnerPreflight invokes the residual handler
// directly. Another modify-peer may also verify a whole transaction; this
// control claims only that the residual handler itself refuses before mutation.
func TestReconcilePeersVerifyRuntimeOwnerPreflight(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		refresh               bool
		badDynamicDestination bool
		wantError             string
	}{
		{name: "missing route refresh", wantError: "session did not negotiate Route Refresh"},
		{name: "negotiated route refresh", refresh: true},
		{name: "incomplete dynamic destination", refresh: true, badDynamicDestination: true, wantError: "incomplete destination grants"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSelectedWriterFixture(t, false)
			live := f.peer.selectedOwnerSnapshot()
			require.NotNil(t, live)
			require.NoError(t, live.err)
			require.True(t, live.owner.IsSet())
			f.peer.mu.Lock()
			f.peer.settings.Name = "destination"
			f.peer.settings.DisseminationOwner = live.owner
			f.peer.settings.ImportPolicy = filterapi.Policy{}
			f.peer.mu.Unlock()
			f.peer.negotiated.Store(relaxNegotiated(tc.refresh))
			before, session := f.peer.settingsSnapshot(), f.peer.currentSession()
			destination := *before
			destination.DisseminationOwner = busgraph.DisseminationOwner{}
			if !tc.badDynamicDestination {
				destination.ImportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
			}
			source := &PeerSettings{Name: "source", Address: netip.MustParseAddr("192.0.2.79"),
				Bus: testBusSourceLease(selectedWriterProcess)}
			var groups []*DynamicGroupConfig
			if tc.badDynamicDestination {
				groups = []*DynamicGroupConfig{{GroupName: "incomplete-destination", Settings: &PeerSettings{
					Bus: testBusBoth(selectedWriterProcess, []string{"state", "update-sent"}, []string{"update"}),
				}}}
			}
			f.api.r.SetConfigPath("residual-runtime-preflight")
			f.api.r.SetReloadFunc(func(string) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
				return []*PeerSettings{source, &destination}, Globals{}, groups, nil
			})
			op := &rpc.ConfigOperation{ID: "bgp-reconcile-peers", Root: "bgp", Owner: "bgp", Type: configop.ReconcilePeers,
				Params: rpc.ConfigOperationParams{Config: json.RawMessage(`{}`)}}
			err := f.api.r.VerifyConfigOperation("residual-runtime-preflight", op)
			if tc.wantError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantError)
			}
			require.Equal(t, *before, *f.peer.settingsSnapshot(), "verify mutated running settings")
			require.Same(t, session, f.peer.currentSession(), "verify replaced the established connection")
			require.Same(t, live, f.peer.selectedOwnerSnapshot(), "verify changed live output authority")
		})
	}
}

// TestOperationConfigFallbackResolvesRuntimeOwner proves the
// peerSettingsFromOperationConfig fallback (used when no reloadFunc or
// ConfigPath is available) resolves DisseminationOwner against the running
// static peers and dynamic groups, and rejects incomplete destination grants.
//
// VALIDATES: resolveOperationCandidate fallback sets DisseminationOwner equal
// to the live owner for both static-peer and dynamic-group sources, installs
// that owner on AddPeer apply, and rejects incomplete grants on verify.
// PREVENTS: Fallback operations producing zero DisseminationOwner and causing
// spurious restarts or bypassing dissemination validation.
func TestOperationConfigFallbackResolvesRuntimeOwner(t *testing.T) {
	destBusJSON := `"bus": {
		"send": {
			"allow": ["bgp:state", "bgp:refresh", "bgp:update"],
			"to": ["/bus/endpoint/` + selectedWriterProcess + `"],
			"message": {"bgp:update": {"tag": {"direction": {"value": ["sent"]}}}}
		},
		"receive": {
			"allow": ["bgp:update"],
			"from": ["/bus/endpoint/` + selectedWriterProcess + `"]
		}
	}`
	destinationConfig := json.RawMessage(`{
		"connection": {"remote": {"ip": "192.0.2.80"}, "local": {"ip": "192.0.2.254"}},
		"session": {"asn": {"local": "65000", "remote": "65001"}, "router-id": "1.2.3.80"},
		` + destBusJSON + `
	}`)

	for _, dynamic := range []bool{false, true} {
		name := "static source"
		if dynamic {
			name = "dynamic group source"
		}
		t.Run(name, func(t *testing.T) {
			f := newSelectedWriterFixture(t, false)
			f.peer.settings.Name = "destination"
			live := f.peer.selectedOwnerSnapshot()
			require.NotNil(t, live)
			require.NoError(t, live.err)
			require.True(t, live.owner.IsSet())

			sourceSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.79"), 65000, 65002, 0x0102034F)
			sourceSettings.Name = "source"
			sourceSettings.Bus = testBusSourceLease(selectedWriterProcess)
			if dynamic {
				sourceSettings.Address = netip.Addr{}
				f.api.r.dynamicGroups = []*DynamicGroupConfig{{GroupName: "sources", Settings: sourceSettings}}
			} else {
				sourcePeer := NewPeer(sourceSettings)
				f.api.r.peers[sourceSettings.PeerKey()] = sourcePeer
			}

			// No reloadFunc / ConfigPath configured -> resolveOperationCandidate
			// must fall back to peerSettingsFromOperationConfig.
			modifyOp := &rpc.ConfigOperation{
				ID:     "bgp-modify-peer-destination",
				Root:   "bgp",
				Owner:  "bgp",
				Type:   configop.ModifyPeer,
				Target: rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "destination"},
				Params: rpc.ConfigOperationParams{Peer: "destination", Config: destinationConfig},
			}
			resolved, policyResolved, err := f.api.resolveOperationCandidate("", modifyOp)
			require.NoError(t, err)
			require.False(t, policyResolved, "must exercise peerSettingsFromOperationConfig fallback")
			require.Equal(t, live.owner, resolved.DisseminationOwner)
			require.False(t, sourceSettings.DisseminationOwner.IsSet(), "resolution must not mutate running source settings")
			require.NoError(t, f.api.r.VerifyConfigOperation("", modifyOp))

			// AddPeer through the same fallback installs a peer with resolved DisseminationOwner.
			addConfig := json.RawMessage(`{
				"connection": {"remote": {"ip": "192.0.2.81"}, "local": {"ip": "192.0.2.254"}},
				"session": {"asn": {"local": "65000", "remote": "65003"}, "router-id": "1.2.3.81"},
				` + destBusJSON + `
			}`)
			addOp := &rpc.ConfigOperation{
				ID:     "bgp-add-peer-destination2",
				Root:   "bgp",
				Owner:  "bgp",
				Type:   configop.AddPeer,
				Target: rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "destination2"},
				Params: rpc.ConfigOperationParams{Peer: "destination2", Config: addConfig},
			}
			j := &testJournal{}
			_, err = f.api.r.ApplyConfigOperation(addOp, j)
			require.NoError(t, err)
			added := f.api.r.peers[netip.MustParseAddrPort("192.0.2.81:179")]
			require.NotNil(t, added)
			require.Equal(t, live.owner, added.settingsSnapshot().DisseminationOwner)
		})
	}

	t.Run("incomplete destination grants refused on fallback", func(t *testing.T) {
		f := newSelectedWriterFixture(t, false)
		f.peer.settings.Name = "destination"
		sourceSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.79"), 65000, 65002, 0x0102034F)
		sourceSettings.Name = "source"
		sourceSettings.Bus = testBusSourceLease(selectedWriterProcess)
		f.api.r.peers[sourceSettings.PeerKey()] = NewPeer(sourceSettings)
		incompleteConfig := json.RawMessage(`{
			"connection": {"remote": {"ip": "192.0.2.81"}, "local": {"ip": "192.0.2.254"}},
			"session": {"asn": {"local": "65000", "remote": "65003"}, "router-id": "1.2.3.81"},
			"bus": {
				"send": {
					"allow": ["bgp:state", "bgp:update"],
					"to": ["/bus/endpoint/` + selectedWriterProcess + `"],
					"message": {"bgp:update": {"tag": {"direction": {"value": ["sent"]}}}}
				},
				"receive": {
					"allow": ["bgp:update"],
					"from": ["/bus/endpoint/` + selectedWriterProcess + `"]
				}
			}
		}`)
		addOp := &rpc.ConfigOperation{
			ID:     "bgp-add-peer-incomplete",
			Root:   "bgp",
			Owner:  "bgp",
			Type:   configop.AddPeer,
			Target: rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "incomplete"},
			Params: rpc.ConfigOperationParams{Peer: "incomplete", Config: incompleteConfig},
		}
		err := f.api.r.VerifyConfigOperation("", addOp)
		require.ErrorContains(t, err, "incomplete destination grants")
	})
}

// TestReconcileInstancePreservesAddPeerDisseminationOwner proves
// reconcileInstanceWithJournal resolves DisseminationOwner identically to
// AddPeer so an immediately following ReconcilePeers preserves the newly added
// VRF peer instead of removing and re-adding it via Cease Peer De-configured.
func TestReconcileInstancePreservesAddPeerDisseminationOwner(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	f.peer.settings.Name = "def-peer"
	blueSpec, err := json.Marshal(operationInstancePlacement{Table: 1001, Interfaces: []string{"eth1"}})
	require.NoError(t, err)
	peerBody := json.RawMessage(`{
		"connection": {"remote": {"ip": "198.51.100.2"}, "local": {"ip": "198.51.100.1"}},
		"session": {"asn": {"local": "65100", "remote": "65010"}, "router-id": "198.51.100.1"}
	}`)
	addOp := &rpc.ConfigOperation{
		ID:              "red:bgp-add-peer-customer-a",
		Root:            "network-instances/network-instance/bgp",
		Owner:           "bgp",
		Type:            configop.AddPeer,
		NetworkInstance: "red",
		Target:          rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "customer-a", NetworkInstance: "red"},
		Params:          rpc.ConfigOperationParams{Peer: "customer-a", Config: peerBody, Spec: blueSpec},
	}
	jAdd := sdk.NewJournal()
	_, err = f.api.r.ApplyConfigOperation(addOp, jAdd)
	require.NoError(t, err)
	jAdd.Discard()

	peersAfterAdd := f.api.r.PeersInInstance("red")
	require.Len(t, peersAfterAdd, 1)
	addedPeer := peersAfterAdd[0]
	require.True(t, addedPeer.settingsSnapshot().DisseminationOwner.IsSet())

	reconcileTree, err := json.Marshal(map[string]any{
		"router-id": "198.51.100.1",
		"session":   map[string]any{"asn": map[string]any{"local": "65100"}},
		"peer": map[string]any{
			"customer-a": map[string]any{
				"connection": map[string]any{
					"remote": map[string]any{"ip": "198.51.100.2"},
					"local":  map[string]any{"ip": "198.51.100.1"},
				},
				"session": map[string]any{
					"asn": map[string]any{"local": "65100", "remote": "65010"},
				},
			},
		},
	})
	require.NoError(t, err)
	reconcileOp := &rpc.ConfigOperation{
		ID:              "red:bgp-reconcile-peers",
		Root:            "network-instances/network-instance/bgp",
		Owner:           "bgp",
		Type:            configop.ReconcilePeers,
		NetworkInstance: "red",
		Target:          rpc.ResourceRef{Kind: rpc.ResourcePeer, NetworkInstance: "red"},
		Params:          rpc.ConfigOperationParams{Config: reconcileTree, Spec: blueSpec},
	}
	jRec := sdk.NewJournal()
	_, err = f.api.r.ApplyConfigOperation(reconcileOp, jRec)
	require.NoError(t, err)
	jRec.Discard()

	peersAfterReconcile := f.api.r.PeersInInstance("red")
	require.Len(t, peersAfterReconcile, 1)
	require.Same(t, addedPeer, peersAfterReconcile[0], "ReconcilePeers after AddPeer must keep the existing VRF peer instance")
}
