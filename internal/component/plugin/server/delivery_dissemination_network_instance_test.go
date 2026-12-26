// Design: docs/architecture/api/architecture.md -- VRF-scoped DeliveryGraph, Dissemination, ExclusiveClaims, and SourcePolicy tests
// Related: delivery_graph.go, dissemination.go, startup_claims.go, source_policy.go

package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	testOverlapPeerIP = "192.0.2.2"
	testVRFRed        = "red"
	testVRFBlue       = "blue"
)

// VALIDATES: DeliveryGraph and Dissemination isolate overlapping peer IP
// 192.0.2.2 across default and named VRFs for both top-level paths
// (/bgp/peer/..., /bgp/group/.../peer/...) and VRF paths
// (/network/instance/<vrf>/bgp/peer/..., /network/instance/<vrf>/bgp/group/.../peer/...),
// restrict dissemination source/destination matching strictly to the same
// network instance while keeping DisseminationProcess.Name single-name, and
// share a single-compile-per-generation roleGraph across instances (AC-4).
// PREVENTS: cross-VRF collision in DeliveryGraph.peers/pathToAddr or a source
// in VRF red satisfying dissemination for a destination in default.
func TestDeliveryGraphAndDisseminationOverlappingIP(t *testing.T) {
	t.Run("delivery graph overlapping IP and VRF paths", func(t *testing.T) {
		ns, update, state := graphIDs(t)

		defPeerPath := "/" + graphNS + "/peer/ce-def"
		defGroupPeerPath := "/" + graphNS + "/group/g-def/peer/ce-g"
		redPeerPath := "/network/instance/red/" + graphNS + "/peer/ce-red"
		redGroupPeerPath := "/network/instance/red/" + graphNS + "/group/g-red/peer/ce-g"

		peers := []busgraph.DeliveryPeer{
			{
				Addr: testOverlapPeerIP,
				Name: "ce-def",
				Path: defPeerPath,
				Bus: plugin.BusBlock{
					Send: plugin.BusDirectionBlock{
						TargetsPresent: true,
						Targets:        []string{plugin.EndpointPath("def-watcher")},
					},
				},
			},
			{
				Addr:       "192.0.2.3",
				Name:       "ce-g-def",
				Path:       defGroupPeerPath,
				ParentPath: "/" + graphNS + "/group/g-def",
			},
			{
				Addr: testOverlapPeerIP,
				Name: "ce-red",
				Path: redPeerPath,
				Bus: plugin.BusBlock{
					Send: plugin.BusDirectionBlock{
						TargetsPresent: true,
						Targets:        []string{plugin.EndpointPath("red-watcher")},
					},
				},
			},
			{
				Addr:       "192.0.2.3",
				Name:       "ce-g-red",
				Path:       redGroupPeerPath,
				ParentPath: "/network/instance/red/" + graphNS + "/group/g-red",
			},
		}

		endpoints := []busgraph.BusParticipantInput{
			{
				Path:         plugin.EndpointPath("def-watcher"),
				EndpointName: "def-watcher",
				Receives: []rpc.MessageReceiveDecl{
					{Message: graphMsg(graphUpdate), Tags: graphDirTag(events.DirectionReceived)},
					{Message: graphMsg(graphState)},
				},
				Sends: []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}},
				OwnBlock: plugin.BusBlock{
					Send: plugin.BusDirectionBlock{
						TargetsPresent: true,
						Targets:        []string{defPeerPath},
					},
				},
			},
			{
				Path:         plugin.EndpointPath("red-watcher"),
				EndpointName: "red-watcher",
				Receives: []rpc.MessageReceiveDecl{
					{Message: graphMsg(graphUpdate), Tags: graphDirTag(events.DirectionReceived)},
					{Message: graphMsg(graphState)},
				},
				Sends: []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}},
				OwnBlock: plugin.BusBlock{
					Send: plugin.BusDirectionBlock{
						TargetsPresent: true,
						Targets:        []string{redPeerPath},
					},
				},
			},
		}

		g, err := busgraph.BuildDeliveryGraph(graphNS, peers, plugin.BusConfig{}, endpoints)
		require.NoError(t, err)
		assert.Equal(t, 4, g.Len())

		// Default instance and "default" wire spelling resolve the same peer.
		assert.Equal(t, []string{"def-watcher"}, g.Receivers(ns, update, events.DirReceived, testOverlapPeerIP))
		assert.Equal(t, []string{"def-watcher"}, g.ReceiversInInstance(networkinstance.DefaultName, ns, update, events.DirReceived, testOverlapPeerIP))
		assert.Equal(t, []string{"red-watcher"}, g.ReceiversInInstance(testVRFRed, ns, update, events.DirReceived, testOverlapPeerIP))
		assert.Empty(t, g.ReceiversInInstance(testVRFBlue, ns, update, events.DirReceived, testOverlapPeerIP))

		assert.True(t, g.MaySend(testOverlapPeerIP, "def-watcher", graphUpdate))
		assert.False(t, g.MaySend(testOverlapPeerIP, "red-watcher", graphUpdate))
		assert.True(t, g.MaySendInInstance(testVRFRed, testOverlapPeerIP, "red-watcher", graphUpdate))
		assert.False(t, g.MaySendInInstance(testVRFRed, testOverlapPeerIP, "def-watcher", graphUpdate))

		assert.Equal(t, defPeerPath, g.ParticipantPathForAddr(testOverlapPeerIP))
		assert.Equal(t, redPeerPath, g.ParticipantPathForAddrInInstance(testVRFRed, testOverlapPeerIP))
		assert.Equal(t, defGroupPeerPath, g.ParticipantPathForAddr("192.0.2.3"))
		assert.Equal(t, redGroupPeerPath, g.ParticipantPathForAddrInInstance(testVRFRed, "192.0.2.3"))

		assert.True(t, g.ProcessReceivesState(testOverlapPeerIP, "def-watcher"))
		assert.False(t, g.ProcessReceivesState(testOverlapPeerIP, "red-watcher"))
		assert.True(t, g.ProcessReceivesStateInInstance(testVRFRed, testOverlapPeerIP, "red-watcher"))
		assert.False(t, g.ProcessReceivesStateInInstance(testVRFRed, testOverlapPeerIP, "def-watcher"))

		// Inspect preserves default empty NetworkInstance and reports "red" on VRF peers.
		inspected := g.Inspect()
		require.Len(t, inspected, 4)
		byPath := make(map[string]busgraph.PeerEdges, len(inspected))
		for _, pe := range inspected {
			byPath[pe.Path] = pe
		}
		assert.Empty(t, byPath[defPeerPath].NetworkInstance)
		assert.Equal(t, testVRFRed, byPath[redPeerPath].NetworkInstance)
		assert.Equal(t, testVRFRed, byPath[redGroupPeerPath].NetworkInstance)

		// Default-instance state subscriptions through Server.PeerScopedProcsInInstance.
		s := newSubscriptionServer()
		require.NoError(t, s.UpdateDeliveryGraphWithEndpoints(graphNS, peers, endpoints))
		defProc := process.NewProcess(plugin.PluginConfig{Name: "def-watcher"})
		redProc := process.NewProcess(plugin.PluginConfig{Name: "red-watcher"})
		s.subscriptions.Add(defProc, &Subscription{Namespace: ns, EventType: state, Direction: events.DirBoth})
		s.subscriptions.Add(redProc, &Subscription{Namespace: ns, EventType: state, Direction: events.DirBoth})

		gotDef := s.PeerScopedProcsInInstance("", ns, state, events.DirUnspecified, testOverlapPeerIP, "ce-def")
		require.Len(t, gotDef, 1)
		assert.Equal(t, "def-watcher", gotDef[0].Name())

		gotRed := s.PeerScopedProcsInInstance(testVRFRed, ns, state, events.DirUnspecified, testOverlapPeerIP, "ce-red")
		require.Len(t, gotRed, 1)
		assert.Equal(t, "red-watcher", gotRed[0].Name())
	})

	t.Run("dissemination restricts source matching to same network instance and shares roleGraph", func(t *testing.T) {
		defDstPath := "/" + disseminationTestNamespace + "/peer/dst-def"
		redSrcPath := "/network/instance/red/" + disseminationTestNamespace + "/peer/src-red"
		redDstPath := "/network/instance/red/" + disseminationTestNamespace + "/peer/dst-red"

		// Source exists ONLY in red (not in default). Both default and red have
		// destination peers at overlapping IP 192.0.2.2 receiving destination
		// grants from the single-name process "bgp-rib".
		peers := []busgraph.DeliveryPeer{
			{
				Addr: testOverlapPeerIP,
				Name: "dst-def",
				Path: defDstPath,
				// Opt out of sending received updates so dst-def is destination-only (not a source).
				Bus: plugin.BusBlock{
					Send: plugin.BusDirectionBlock{
						AllowPresent: true,
						Allow:        []string{disseminationMsg("state"), disseminationMsg("refresh"), disseminationMsg("update")},
						Messages: map[string]*plugin.BusMessageRule{
							disseminationMsg("update"): {
								Tags: map[string][]string{events.TagDirection: {events.DirectionSent}},
							},
						},
					},
				},
			},
			{
				Addr: "192.0.2.10",
				Name: "src-red",
				Path: redSrcPath,
			},
			{
				Addr: testOverlapPeerIP,
				Name: "dst-red",
				Path: redDstPath,
			},
		}

		endpoints := []busgraph.BusParticipantInput{
			disseminationEndpointInput("bgp-rib", plugin.BusBlock{}),
		}

		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, peers, plugin.BusConfig{}, endpoints)
		require.NoError(t, err)

		procs := []busgraph.DisseminationProcess{disseminationTestProcess("bgp-rib", false)}

		// In VRF red, src-red supplies SourceReceive -> bgp-rib owns dst-red.
		redOwner, err := g.ResolveDisseminationOwnerInInstance(testVRFRed, testOverlapPeerIP, disseminationTestRole, procs)
		require.NoError(t, err)
		assert.True(t, redOwner.IsSet())
		assert.Equal(t, "bgp-rib", redOwner.Name())

		// In default, NO source exists in default -> src-red MUST NOT cross into default.
		defOwner, err := g.ResolveDisseminationOwnerInInstance("", testOverlapPeerIP, disseminationTestRole, procs)
		require.NoError(t, err)
		assert.False(t, defOwner.IsSet(), "source in VRF red must never satisfy default destination")

		// ValidateDisseminationBindings refuses dst-def because it has no source in default.
		err = g.ValidateDisseminationBindings(procs)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no complete source")

		// Add a source in default and verify single-compile-per-generation roleGraph
		// serves both default and red peers from one cached entry.
		defSrcPath := "/" + disseminationTestNamespace + "/peer/src-def"
		peersWithDefSrc := append(busgraph.CloneDeliveryPeers(peers), busgraph.DeliveryPeer{
			Addr: "192.0.2.11",
			Name: "src-def",
			Path: defSrcPath,
		})
		s := newSubscriptionServer()
		s.config = &ServerConfig{Plugins: []plugin.PluginConfig{{Name: "bgp-rib", Internal: true}}}
		pm := process.NewProcessManager(nil)
		ribProc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib", Internal: true})
		ribProc.SetRegistration(&plugin.PluginRegistration{
			Name:          "bgp-rib",
			Sends:         disseminationTestSends(),
			Receives:      disseminationTestReceives(),
			Dissemination: []rpc.DisseminationDecl{disseminationTestDeclaration()},
		})
		require.NoError(t, pm.Add("bgp-rib", ribProc))
		s.procManager.Store(pm)
		require.NoError(t, s.UpdateDeliveryGraphWithEndpoints(disseminationTestNamespace, peersWithDefSrc, endpoints))

		assert.True(t, s.DeliveryGraph().HoldsNode(&peersWithDefSrc[0]))
		assert.True(t, s.DeliveryGraph().HoldsNode(&peersWithDefSrc[2]))

		gotDefOwner, _, err := s.ResolveDisseminationOwnerWithRIB(peersWithDefSrc[0], disseminationTestRole)
		require.NoError(t, err)
		assert.Equal(t, "bgp-rib", gotDefOwner.Name())
		s.roleGraphMu.Lock()
		firstRoleGraph := s.roleGraphs[0]
		s.roleGraphMu.Unlock()
		require.NotNil(t, firstRoleGraph)

		gotRedOwner, _, err := s.ResolveDisseminationOwnerWithRIB(peersWithDefSrc[2], disseminationTestRole)
		require.NoError(t, err)
		assert.Equal(t, "bgp-rib", gotRedOwner.Name())
		s.roleGraphMu.Lock()
		secondRoleGraph := s.roleGraphs[0]
		s.roleGraphMu.Unlock()
		assert.Same(t, firstRoleGraph, secondRoleGraph, "roleGraph must stay single-compile-per-generation across VRFs")
	})
}

// VALIDATES: ExclusiveClaims keys advertised and dynamic claims by
// claimScope{instance, token}, supports runtime RecordClaim / RetractClaim /
// ReplaceClaims without cross-VRF interference, refuses unstated Scope, and
// threads networkinstance.Scope through UnheldRolesInInstance while preserving
// Stage-2 bootstrap delivery and default-instance UnheldRoles (AC-4).
// PREVENTS: a claim retraction or VRF-pinned claimant in red from leaking into
// default or blue.
func TestExclusiveClaimsPerInstanceAndDynamicRetraction(t *testing.T) {
	const roleReplay = "bgp-peer-up-replay"
	const roleOther = "bgp-other-role"

	defScope := networkinstance.DefaultScope()
	redScope, err := networkinstance.NamedScope(testVRFRed)
	require.NoError(t, err)
	blueScope, err := networkinstance.NamedScope(testVRFBlue)
	require.NoError(t, err)

	s := &Server{
		config:        &ServerConfig{},
		registry:      plugin.NewPluginRegistry(),
		loadedPlugins: make(map[string]bool),
	}

	// Unstated zero Scope is refused fail-closed.
	require.ErrorIs(t, s.RecordClaim(networkinstance.Scope{}, roleReplay, "bgp-rs"), networkinstance.ErrUnstatedScope)
	require.ErrorIs(t, s.RetractClaim(networkinstance.Scope{}, roleReplay, "bgp-rs"), networkinstance.ErrUnstatedScope)
	require.ErrorIs(t, s.ReplaceClaims(networkinstance.Scope{}, "bgp-rs", []string{roleReplay}), networkinstance.ErrUnstatedScope)

	// Record claims in default and red for the same single-name process "bgp-rs".
	require.NoError(t, s.RecordClaim(defScope, roleReplay, "bgp-rs"))
	require.NoError(t, s.RecordClaim(redScope, roleReplay, "bgp-rs"))
	require.NoError(t, s.RecordClaim(redScope, roleOther, "exabgp-red"))

	rsProc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rs", Internal: true})
	adjProc := process.NewProcess(plugin.PluginConfig{Name: "bgp-adj-rib-in", Internal: true})
	pinnedRed := process.NewProcess(plugin.PluginConfig{Name: "exabgp-red", NetworkInstance: testVRFRed})

	// When bgp-rs is in procs: default and red both see roleReplay held.
	assert.Empty(t, s.UnheldRoles([]*process.Process{adjProc, rsProc}, nil))
	assert.Empty(t, s.UnheldRolesInInstance(defScope, []*process.Process{adjProc, rsProc}, nil))
	assert.Equal(t, []string{roleOther}, s.UnheldRolesInInstance(redScope, []*process.Process{adjProc, rsProc}, nil))
	assert.Empty(t, s.UnheldRolesInInstance(redScope, []*process.Process{adjProc, rsProc, pinnedRed}, nil))
	assert.Empty(t, s.UnheldRolesInInstance(blueScope, []*process.Process{adjProc}, nil))

	// A red-pinned claimant cannot satisfy a default-instance claim even if named.
	require.NoError(t, s.RecordClaim(defScope, roleOther, "exabgp-red"))
	assert.Equal(t, []string{roleOther}, s.UnheldRolesInInstance(defScope, []*process.Process{rsProc, pinnedRed}, nil))
	require.NoError(t, s.RetractClaim(defScope, roleOther, "exabgp-red"))

	// Dynamic retraction in red leaves default completely intact.
	require.NoError(t, s.RetractClaim(redScope, roleReplay, "bgp-rs"))
	assert.Equal(t, []string{roleReplay}, s.UnheldRolesInInstance(defScope, []*process.Process{adjProc}, nil))
	assert.Equal(t, []string{roleOther}, s.UnheldRolesInInstance(redScope, []*process.Process{adjProc}, nil))

	// ReplaceClaims atomically replaces red claims for exabgp-red without
	// touching default claims.
	require.NoError(t, s.ReplaceClaims(redScope, "exabgp-red", []string{roleReplay}))
	assert.Equal(t, []string{roleReplay}, s.UnheldRolesInInstance(redScope, []*process.Process{adjProc}, nil))
	assert.Empty(t, s.UnheldRolesInInstance(redScope, []*process.Process{adjProc, pinnedRed}, nil))
	assert.Equal(t, []string{roleReplay}, s.UnheldRolesInInstance(defScope, []*process.Process{adjProc}, nil))

	// Retracting all claims for exabgp-red in red clears its red entries.
	require.NoError(t, s.ReplaceClaims(redScope, "exabgp-red", nil))
	assert.Empty(t, s.UnheldRolesInInstance(redScope, []*process.Process{adjProc}, nil))
	assert.Equal(t, []string{roleReplay}, s.UnheldRoles([]*process.Process{adjProc}, nil))
}

// VALIDATES: SourcePolicy threads SourcePolicyIdentity.NetworkInstance through
// prepare/apply/abort/finalize on both DirectBridge and framed JSON RPC while
// keeping CaptureSourcePolicyOwnersOf single-name, so reloading (red, 192.0.2.2)
// drains/settles only red without disturbing (default, 192.0.2.2) (AC-7).
// PREVENTS: a VRF policy reload from draining or mutating default-instance state
// for the same overlapping peer IP, or a VRF-pinned owner accepting cross-VRF
// source-policy callbacks.
func TestSourcePolicyPerVRFDrainIsolation(t *testing.T) {
	type routeKey struct {
		instance string
		peer     string
	}

	for _, wire := range []bool{false, true} {
		t.Run(fmt.Sprintf("wire=%t", wire), func(t *testing.T) {
			var mu sync.Mutex
			active := map[routeKey]int{
				{instance: "", peer: testOverlapPeerIP}:         10,
				{instance: testVRFRed, peer: testOverlapPeerIP}: 20,
			}
			pinned := make(map[routeKey]int)
			var seen []rpc.SourcePolicyInput

			_, owner := startSourcePolicyOwner(t, wire, func(string) error { return nil }, func(_ context.Context, input rpc.SourcePolicyInput) error {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, input)
				key := routeKey{instance: input.Source.NetworkInstance, peer: input.Source.Peer}
				switch input.Operation {
				case rpc.SourcePolicyPrepare:
					pinned[key] = active[key]
				case rpc.SourcePolicyApply:
					active[key] = 0
				case rpc.SourcePolicyAbort:
					active[key] = pinned[key]
					delete(pinned, key)
				case rpc.SourcePolicyFinalize:
					delete(pinned, key)
				case rpc.SourcePolicyUnspecified:
					return errors.New("unspecified operation")
				default:
					return errors.New("unknown operation")
				}
				return nil
			})

			// Single-name owner identity preserved.
			assert.Equal(t, "source-policy-test-owner", owner.Name())

			mkInput := func(instance string, op rpc.SourcePolicyOperation, nextEpoch uint64) rpc.SourcePolicyInput {
				return rpc.SourcePolicyInput{
					TransactionID:   "tx-vrf-reload",
					Operation:       op,
					Source:          rpc.SourcePolicyIdentity{NetworkInstance: instance, Peer: testOverlapPeerIP, PeerOwner: 11, SessionGeneration: 12, PolicyEpoch: 13},
					NextPolicyEpoch: nextEpoch,
					DeadlineMS:      time.Now().Add(5 * time.Second).UnixMilli(),
				}
			}

			// Prepare -> Apply -> Abort on (red, 192.0.2.2) leaves (default, 192.0.2.2) untouched.
			require.NoError(t, owner.Call(t.Context(), mkInput(testVRFRed, rpc.SourcePolicyPrepare, 0)))
			require.NoError(t, owner.Call(t.Context(), mkInput(testVRFRed, rpc.SourcePolicyApply, 14)))
			mu.Lock()
			assert.Equal(t, 10, active[routeKey{instance: "", peer: testOverlapPeerIP}], "default peer must continue forwarding uninterrupted")
			assert.Equal(t, 0, active[routeKey{instance: testVRFRed, peer: testOverlapPeerIP}], "red peer drained on apply")
			mu.Unlock()

			require.NoError(t, owner.Call(t.Context(), mkInput(testVRFRed, rpc.SourcePolicyAbort, 15)))
			mu.Lock()
			assert.Equal(t, 10, active[routeKey{instance: "", peer: testOverlapPeerIP}])
			assert.Equal(t, 20, active[routeKey{instance: testVRFRed, peer: testOverlapPeerIP}], "red peer restored on abort")
			mu.Unlock()

			// Prepare -> Apply -> Finalize on (red, 192.0.2.2) settles only red.
			require.NoError(t, owner.Call(t.Context(), mkInput(testVRFRed, rpc.SourcePolicyPrepare, 0)))
			require.NoError(t, owner.Call(t.Context(), mkInput(testVRFRed, rpc.SourcePolicyApply, 16)))
			require.NoError(t, owner.Call(t.Context(), mkInput(testVRFRed, rpc.SourcePolicyFinalize, 0)))

			mu.Lock()
			assert.Equal(t, 10, active[routeKey{instance: "", peer: testOverlapPeerIP}], "default peer unaffected after red finalize")
			assert.Equal(t, 0, active[routeKey{instance: testVRFRed, peer: testOverlapPeerIP}], "red peer finalized")
			require.Len(t, seen, 6)
			for _, req := range seen {
				assert.Equal(t, testVRFRed, req.Source.NetworkInstance)
			}
			mu.Unlock()

			// Explicit "default" input normalizes to "" so default-instance wire bytes omit network-instance.
			require.NoError(t, owner.Call(t.Context(), mkInput(networkinstance.DefaultName, rpc.SourcePolicyPrepare, 0)))
			mu.Lock()
			assert.Empty(t, seen[len(seen)-1].Source.NetworkInstance)
			mu.Unlock()
		})
	}
}
