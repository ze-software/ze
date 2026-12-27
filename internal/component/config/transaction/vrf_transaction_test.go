// Design: docs/architecture/config/apply-ordering.md -- VRF-isolated disturbed addresses, mixed-instance coverage, and per-VRF routing distance buckets
// Related: depgraph.go -- resourceIdentity with NetworkInstance
// Related: operation.go -- DisturbedAddressesInInstance, DisturbedAddressesByInstance, SectionApplyBucketNode
// Related: solver.go -- RoutingBucket, InstanceRoutingPriorities, TopologicalSortWithInstancePriorities
// Related: executor.go -- bucket stagger, network-instances activate hook, instance-aware settlement waiter
// Related: orchestrator_budget.go -- RoutingStaggerAllowance bucket counting

package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testInstanceRed     = "red"
	testInstanceBlue    = "blue"
	testInstanceGreen   = "green"
	testInstanceBGPRoot = "network/instance/*/bgp"
)

// TestDisturbedAddressStaysInItsInstance verifies that ResourceRef.NetworkInstance
// isolates resource identities, derived graph edges, disturbed-address sets,
// and (bgp, listener-ready) settlement waiters strictly within each VRF even
// when default, red, and blue all configure the exact same IP address.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-32 -- moving/removing 192.0.2.1 in
// red disturbs only red, derives edges only against red's peers, and settles
// only on (bgp, listener-ready) carrying network-instance "red".
// PREVENTS: a disturbed address or listener-ready event in one VRF bouncing or
// waking BGP peers in default or another VRF sharing the same IP.
func TestDisturbedAddressStaysInItsInstance(t *testing.T) {
	removeRed := ConfigOperation{
		ID:       "iface-remove-red-192.0.2.1",
		Root:     "interface",
		Owner:    "interface",
		Type:     testOpRemoveAddress,
		Verb:     VerbDestroy,
		Target:   ResourceRef{Kind: ResourceAddress, Interface: "dum1", Address: "192.0.2.1/24", NetworkInstance: testInstanceRed},
		Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/24", NetworkInstance: testInstanceRed}},
	}
	addRed := ConfigOperation{
		ID:       "iface-add-red-192.0.2.1",
		Root:     "interface",
		Owner:    "interface",
		Type:     testOpAddAddress,
		Verb:     VerbCreate,
		Target:   ResourceRef{Kind: ResourceAddress, Interface: "dum2", Address: "192.0.2.1/24", NetworkInstance: testInstanceRed},
		Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/24", NetworkInstance: testInstanceRed}},
	}
	removePeerRed := ConfigOperation{
		ID:              "red:bgp-remove-peer-edge",
		Root:            testInstanceBGPRoot,
		Owner:           testRoutingOwnerBGP,
		Type:            testOpRemovePeer,
		Verb:            VerbDestroy,
		NetworkInstance: testInstanceRed,
		Target:          ResourceRef{Kind: ResourcePeer, Peer: "edge", Address: "192.0.2.1", NetworkInstance: testInstanceRed},
		Produces:        []ResourceRef{{Kind: ResourcePeer, Peer: "edge", NetworkInstance: testInstanceRed}},
		Consumes:        []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1", NetworkInstance: testInstanceRed}},
	}
	addPeerRed := ConfigOperation{
		ID:              "red:bgp-add-peer-edge",
		Root:            testInstanceBGPRoot,
		Owner:           testRoutingOwnerBGP,
		Type:            testOpAddPeer,
		Verb:            VerbCreate,
		NetworkInstance: testInstanceRed,
		Target:          ResourceRef{Kind: ResourcePeer, Peer: "edge", Address: "192.0.2.1", NetworkInstance: testInstanceRed},
		Produces:        []ResourceRef{{Kind: ResourcePeer, Peer: "edge", NetworkInstance: testInstanceRed}},
		Consumes:        []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1", NetworkInstance: testInstanceRed}},
	}
	addPeerDefault := ConfigOperation{
		ID:       "bgp-add-peer-edge",
		Root:     testRoutingOwnerBGP,
		Owner:    testRoutingOwnerBGP,
		Type:     testOpAddPeer,
		Verb:     VerbCreate,
		Target:   ResourceRef{Kind: ResourcePeer, Peer: "edge", Address: "192.0.2.1"},
		Produces: []ResourceRef{{Kind: ResourcePeer, Peer: "edge"}},
		Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1"}},
	}
	addPeerBlue := ConfigOperation{
		ID:              "blue:bgp-add-peer-edge",
		Root:            testInstanceBGPRoot,
		Owner:           testRoutingOwnerBGP,
		Type:            testOpAddPeer,
		Verb:            VerbCreate,
		NetworkInstance: testInstanceBlue,
		Target:          ResourceRef{Kind: ResourcePeer, Peer: "edge", Address: "192.0.2.1", NetworkInstance: testInstanceBlue},
		Produces:        []ResourceRef{{Kind: ResourcePeer, Peer: "edge", NetworkInstance: testInstanceBlue}},
		Consumes:        []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1", NetworkInstance: testInstanceBlue}},
	}

	ifaceOps := []ConfigOperation{removeRed, addRed}
	assert.Empty(t, DisturbedAddresses(ifaceOps), "default instance must not see red's disturbed address")
	assert.Empty(t, DisturbedAddressesInInstance(ifaceOps, "default"))
	assert.Equal(t, []string{"192.0.2.1"}, DisturbedAddressesInInstance(ifaceOps, testInstanceRed))
	assert.Empty(t, DisturbedAddressesInInstance(ifaceOps, testInstanceBlue))
	assert.Equal(t, map[string][]string{testInstanceRed: {"192.0.2.1"}}, DisturbedAddressesByInstance(ifaceOps))

	// A blank ResourceRef carrying only NetworkInstance still has empty identity and is refused.
	assert.Empty(t, resourceIdentity(&ResourceRef{Kind: ResourceAddress, NetworkInstance: testInstanceRed}))
	require.ErrorIs(t, ValidateOperations([]ConfigOperation{{
		ID: "bad-blank-vrf-ref", Root: "interface", Owner: "interface", Type: testOpAddAddress, Verb: VerbCreate,
		Produces: []ResourceRef{{Kind: ResourceAddress, NetworkInstance: testInstanceRed}},
	}}), ErrOperationBlankResource)

	// Derived edges stay strictly inside red and never cross into default or blue.
	allOps := []ConfigOperation{removeRed, addRed, removePeerRed, addPeerRed, addPeerDefault, addPeerBlue}
	graph, err := BuildOperationGraph(allOps, survivingIfaceRules())
	require.NoError(t, err)
	assert.True(t, graph.HasEdge(removePeerRed.ID, removeRed.ID))
	assert.True(t, graph.HasEdge(addRed.ID, addPeerRed.ID))
	assert.False(t, graph.HasEdge(addRed.ID, addPeerDefault.ID), "red address add must not order default peer")
	assert.False(t, graph.HasEdge(removeRed.ID, addPeerDefault.ID), "red address remove must not order default peer")
	assert.False(t, graph.HasEdge(addRed.ID, addPeerBlue.ID), "red address add must not order blue peer")
	assert.False(t, graph.HasEdge(removeRed.ID, addPeerBlue.ID), "red address remove must not order blue peer")

	// Settlement waiter matches BOTH resource value and network-instance on (bgp, listener-ready).
	snap := SnapshotOperationRegistry()
	t.Cleanup(func() { RestoreOperationRegistry(snap) })
	RestoreOperationRegistry(OperationRegistrySnapshot{})
	require.NoError(t, RegisterSettlementRule(SettlementRule{
		ID:           "test-vrf-bgp-listener-ready",
		Operation:    OperationSelector{Type: testOpAddPeer, ResourceKind: ResourcePeer},
		Readiness:    ConfigOperationReadiness{Namespace: "bgp", EventType: "listener-ready"},
		ResourceFrom: SettlementResourceAddress,
		Timeout:      100 * time.Millisecond,
	}))

	ackBGPRollback := func(t *testing.T, gw *testGateway) {
		t.Helper()
		gw.SubscribeConfigEvent(EventOperationRollbackFor(testRoutingOwnerBGP), func(payload []byte) {
			var ev ConfigOperationRollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			for i := range ev.Operations {
				ack, err := json.Marshal(ConfigOperationRollbackAck{
					TransactionID: ev.TransactionID, Plugin: ev.Operations[i].Owner, OperationID: ev.Operations[i].ID, Status: CodeOK,
				})
				require.NoError(t, err)
				gw.mustEmit(EventOperationRollbackOK, ack)
			}
		})
	}

	t.Run("named instance ignores default and other VRF listener-ready", func(t *testing.T) {
		gw := newTestGateway()
		exec := NewOperationExecutor(gw, "tx-settle-red")
		exec.SetRollbackBudget(200 * time.Millisecond)
		ackBGPRollback(t, gw)
		gw.SubscribeConfigEvent(EventOperationApplyFor(testRoutingOwnerBGP), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, err := json.Marshal(ConfigOperationApplyAck{
				TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK,
			})
			require.NoError(t, err)
			gw.mustEmit(EventOperationApplyOK, ack)
			// Wrong-instance events arrive immediately; only red must wake the waiter.
			gw.emitEvent("bgp", "listener-ready", `{"address":"192.0.2.1"}`)
			gw.emitEvent("bgp", "listener-ready", `{"address":"192.0.2.1","network-instance":"blue"}`)
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := exec.Execute(ctx, []ConfigOperation{addPeerRed})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "settlement timeout")
		assert.Contains(t, err.Error(), "in network instance red")
	})

	t.Run("named instance wakes on matching network-instance", func(t *testing.T) {
		gw := newTestGateway()
		exec := NewOperationExecutor(gw, "tx-settle-red-ok")
		exec.SetRollbackBudget(200 * time.Millisecond)
		ackBGPRollback(t, gw)
		gw.SubscribeConfigEvent(EventOperationApplyFor(testRoutingOwnerBGP), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, err := json.Marshal(ConfigOperationApplyAck{
				TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK,
			})
			require.NoError(t, err)
			gw.mustEmit(EventOperationApplyOK, ack)
			gw.emitEvent("bgp", "listener-ready", `{"address":"192.0.2.1","network-instance":"blue"}`)
			gw.emitEvent("bgp", "listener-ready", `{"address":"192.0.2.1","network-instance":"red"}`)
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, exec.Execute(ctx, []ConfigOperation{addPeerRed}))
	})

	t.Run("default instance ignores named-instance listener-ready and wakes on absent instance", func(t *testing.T) {
		gw := newTestGateway()
		exec := NewOperationExecutor(gw, "tx-settle-default")
		exec.SetRollbackBudget(200 * time.Millisecond)
		ackBGPRollback(t, gw)
		gw.SubscribeConfigEvent(EventOperationApplyFor(testRoutingOwnerBGP), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, err := json.Marshal(ConfigOperationApplyAck{
				TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK,
			})
			require.NoError(t, err)
			gw.mustEmit(EventOperationApplyOK, ack)
			gw.emitEvent("bgp", "listener-ready", `{"address":"192.0.2.1","network-instance":"red"}`)
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := exec.Execute(ctx, []ConfigOperation{addPeerDefault})
		require.Error(t, err, "red's listener-ready must not satisfy default's waiter")
		assert.Contains(t, err.Error(), "settlement timeout")

		// Now emit default listener-ready (network-instance omitted) -> succeeds.
		gw2 := newTestGateway()
		exec2 := NewOperationExecutor(gw2, "tx-settle-default-ok")
		exec2.SetRollbackBudget(200 * time.Millisecond)
		ackBGPRollback(t, gw2)
		gw2.SubscribeConfigEvent(EventOperationApplyFor(testRoutingOwnerBGP), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, err := json.Marshal(ConfigOperationApplyAck{
				TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK,
			})
			require.NoError(t, err)
			gw2.mustEmit(EventOperationApplyOK, ack)
			gw2.emitEvent("bgp", "listener-ready", `{"address":"192.0.2.1"}`)
		})
		ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel2()
		require.NoError(t, exec2.Execute(ctx2, []ConfigOperation{addPeerDefault}))
	})
}

// TestMixedInstanceBGPOperationCoverage verifies that checkOperationRootCoverage
// accepts mixed-instance BGP commits when BGP emits covering operations for
// every changed (root, network-instance) section (default + red + blue) and
// refuses commits leaving any changed instance section uncovered.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-53 -- mixed-instance commits
// editing peers in default and adding/removing bgp in red and blue pass
// checkOperationRootCoverage and roll back atomically on failure.
// PREVENTS: coverage guard rejecting valid mixed-instance commits or silently
// skipping an unapplied instance section.
func TestMixedInstanceBGPOperationCoverage(t *testing.T) {
	participants := []Participant{{
		Name:        testRoutingOwnerBGP,
		ConfigRoots: []string{testRoutingOwnerBGP, testInstanceBGPRoot},
		WantsConfig: []string{"bfd"},
		IsRouting:   true,
	}}
	diffs := map[string][]DiffSection{
		testRoutingOwnerBGP: {{Root: testRoutingOwnerBGP, Changed: `{"bgp/peer/edge":{}}`}},
		testInstanceBGPRoot: {
			{Root: testInstanceBGPRoot, NetworkInstance: testInstanceBlue, Removed: `{"network/instance/blue/bgp":{}}`},
			{Root: testInstanceBGPRoot, NetworkInstance: testInstanceRed, Added: `{"network/instance/red/bgp":{}}`},
		},
		"bfd": {{Root: "bfd", Added: `{"bfd/profile/fast":{}}`}},
	}

	opDefault := ConfigOperation{
		ID: "bgp-modify-peer-edge", Root: testRoutingOwnerBGP, Owner: testRoutingOwnerBGP,
		Type: testOpModifyPeer, Verb: VerbModify, Target: ResourceRef{Kind: ResourcePeer, Peer: "edge"},
	}
	opRed := ConfigOperation{
		ID: "red:bgp-reconcile-peers", Root: testInstanceBGPRoot, Owner: testRoutingOwnerBGP,
		Type: testOpReconcilePeers, Verb: VerbModify, NetworkInstance: testInstanceRed,
		Target: ResourceRef{Kind: ResourcePeer, NetworkInstance: testInstanceRed},
	}
	opBlue := ConfigOperation{
		ID: "blue:bgp-reconcile-peers", Root: testInstanceBGPRoot, Owner: testRoutingOwnerBGP,
		Type: testOpReconcilePeers, Verb: VerbModify, NetworkInstance: testInstanceBlue,
		Target: ResourceRef{Kind: ResourcePeer, NetworkInstance: testInstanceBlue},
	}

	coord := &TxCoordinator{participants: participants}
	// Missing blue -> fails closed naming blue.
	err := coord.checkOperationRootCoverage([]ConfigOperation{opDefault, opRed}, diffs)
	require.ErrorIs(t, err, ErrParticipantRootUncovered)
	assert.Contains(t, err.Error(), "network instance blue")

	// Missing default -> fails closed naming root bgp.
	err = coord.checkOperationRootCoverage([]ConfigOperation{opRed, opBlue}, diffs)
	require.ErrorIs(t, err, ErrParticipantRootUncovered)
	assert.Contains(t, err.Error(), "root bgp")

	// All three (root, network-instance) sections covered (bfd is a read root) -> passes.
	require.NoError(t, coord.checkOperationRootCoverage([]ConfigOperation{opDefault, opRed, opBlue}, diffs))

	// End-to-end rollback on third op failure rolls back prior instances in reverse order.
	gw := newTestGateway()
	exec := NewOperationExecutor(gw, "tx-mixed-rollback")
	var applied, rolledBack []string
	gw.SubscribeConfigEvent(EventOperationApplyFor(testRoutingOwnerBGP), func(payload []byte) {
		var ev ConfigOperationApplyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		applied = append(applied, ev.Operation.ID)
		if ev.Operation.ID == opBlue.ID {
			ack, _ := json.Marshal(ConfigOperationApplyAck{
				TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID,
				Status: CodeError, Error: "blue apply failed",
			})
			gw.mustEmit(EventOperationApplyFailed, ack)
			return
		}
		ack, _ := json.Marshal(ConfigOperationApplyAck{
			TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK,
		})
		gw.mustEmit(EventOperationApplyOK, ack)
	})
	gw.SubscribeConfigEvent(EventOperationRollbackFor(testRoutingOwnerBGP), func(payload []byte) {
		var ev ConfigOperationRollbackEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		for i := range ev.Operations {
			rolledBack = append(rolledBack, ev.Operations[i].ID)
			ack, _ := json.Marshal(ConfigOperationRollbackAck{
				TransactionID: ev.TransactionID, Plugin: ev.Operations[i].Owner, OperationID: ev.Operations[i].ID, Status: CodeOK,
			})
			gw.mustEmit(EventOperationRollbackOK, ack)
		}
	})
	err = exec.Execute(context.Background(), []ConfigOperation{opDefault, opRed, opBlue})
	require.Error(t, err)
	assert.Equal(t, []string{opDefault.ID, opRed.ID, opBlue.ID}, applied)
	assert.Equal(t, []string{opRed.ID, opDefault.ID}, rolledBack)
}

// TestPerVRFRoutingDistanceOrdering verifies Phase 5b (owner, distance) bucket
// sorting, zero intra-bucket stagger across VRFs sharing one (owner, distance)
// bucket, 1 s inter-bucket stagger between distinct distance steps,
// RoutingStaggerAllowance bucket counting, and network-instances activation
// hooks (multi-bucket vs exact nil/"{}" for single-bucket/default).
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-25 -- 10+ VRFs split across
// eBGP (distance 20) and iBGP (distance 200) interleave cleanly around OSPF
// (110) and IS-IS (115) with zero stagger inside each (bgp, distance) bucket
// and 1 s stagger between distinct buckets.
// PREVENTS: paying N-second stagger across N VRFs of one distance class, or
// activating iBGP VRFs ahead of OSPF/IS-IS.
func TestPerVRFRoutingDistanceOrdering(t *testing.T) {
	// 6 eBGP instances (default + ebgp1..ebgp5 at distance 20) and
	// 5 iBGP instances (ibgp1..ibgp5 at distance 200) -> 11 BGP instances in 2 buckets.
	ebgpInstances := []string{"", "ebgp1", "ebgp2", "ebgp3", "ebgp4", "ebgp5"}
	ibgpInstances := []string{"ibgp1", "ibgp2", "ibgp3", "ibgp4", "ibgp5"}
	bgpInstanceDists := make(map[string]int, len(ebgpInstances)+len(ibgpInstances))
	for _, inst := range ebgpInstances {
		bgpInstanceDists[inst] = 20
	}
	for _, inst := range ibgpInstances {
		bgpInstanceDists[inst] = 200
	}

	participants := []Participant{
		{Name: testRoutingOwnerStatic, ConfigRoots: []string{testRoutingOwnerStatic}, RoutingPriority: 10, IsRouting: true},
		{Name: testRoutingOwnerBGP, ConfigRoots: []string{testRoutingOwnerBGP, testInstanceBGPRoot}, RoutingPriority: 20, IsRouting: true, InstanceRoutingPriorities: bgpInstanceDists},
		{Name: testRoutingOwnerOSPF, ConfigRoots: []string{testRoutingOwnerOSPF}, RoutingPriority: 110, IsRouting: true},
		{Name: testRoutingOwnerISIS, ConfigRoots: []string{testRoutingOwnerISIS}, RoutingPriority: 115, IsRouting: true},
	}

	// 5 distinct buckets: (static,10), (bgp,20), (ospf,110), (isis,115), (bgp,200) -> 4 * 1s = 4s.
	assert.Equal(t, 4*time.Second, RoutingStaggerAllowance(participants, DefaultRoutingStagger))

	// When all 10+ BGP VRFs share one distance class (all eBGP=20), only 4 buckets exist -> 3s.
	allEBGP := make(map[string]int, len(ebgpInstances)+len(ibgpInstances))
	for inst := range bgpInstanceDists {
		allEBGP[inst] = 20
	}
	singleBucketParticipants := slices.Clone(participants)
	singleBucketParticipants[1].InstanceRoutingPriorities = allEBGP
	assert.Equal(t, 3*time.Second, RoutingStaggerAllowance(singleBucketParticipants, DefaultRoutingStagger))

	// Build mixed Zone 3 ops in reverse order so only the solver puts them in bucket order.
	ops := []ConfigOperation{
		SectionApplyNode(testRoutingOwnerISIS, nil),
		SectionApplyNode(testRoutingOwnerOSPF, nil),
		SectionApplyNode(testRoutingOwnerStatic, nil),
	}
	for _, inst := range ibgpInstances {
		ops = append(ops, ConfigOperation{
			ID: inst + ":bgp-add-peer-p1", Root: testInstanceBGPRoot, Owner: testRoutingOwnerBGP,
			Type: testOpAddPeer, Verb: VerbCreate, NetworkInstance: inst,
			Target: ResourceRef{Kind: ResourcePeer, Peer: "p1", NetworkInstance: inst},
		})
	}
	for _, inst := range ebgpInstances {
		id := "bgp-add-peer-p1"
		root := testRoutingOwnerBGP
		if inst != "" {
			id = inst + ":" + id
			root = testInstanceBGPRoot
		}
		ops = append(ops, ConfigOperation{
			ID: id, Root: root, Owner: testRoutingOwnerBGP,
			Type: testOpAddPeer, Verb: VerbCreate, NetworkInstance: inst,
			Target: ResourceRef{Kind: ResourcePeer, Peer: "p1", NetworkInstance: inst},
		})
	}

	graph, err := BuildOperationGraph(ops, nil)
	require.NoError(t, err)
	priorities := RoutingPrioritiesFromParticipants(participants)
	instPriorities := InstanceRoutingPrioritiesFromParticipants(participants)
	sorted, err := TopologicalSortWithInstancePriorities(graph, priorities, instPriorities)
	require.NoError(t, err)

	// Verify exact bucket order: static(10) -> 6 eBGP(20) -> ospf(110) -> isis(115) -> 5 iBGP(200).
	wantOrder := []string{
		"section-apply-static",
		"bgp-add-peer-p1", "ebgp1:bgp-add-peer-p1", "ebgp2:bgp-add-peer-p1",
		"ebgp3:bgp-add-peer-p1", "ebgp4:bgp-add-peer-p1", "ebgp5:bgp-add-peer-p1",
		"section-apply-ospf",
		"section-apply-isis",
		"ibgp1:bgp-add-peer-p1", "ibgp2:bgp-add-peer-p1", "ibgp3:bgp-add-peer-p1",
		"ibgp4:bgp-add-peer-p1", "ibgp5:bgp-add-peer-p1",
	}
	gotIDs := make([]string, len(sorted))
	for i := range sorted {
		gotIDs[i] = sorted[i].ID
	}
	require.Equal(t, wantOrder, gotIDs)

	// Execute with deterministic clock and assert exact stagger timestamps:
	// static @ 0s, all 6 eBGP VRFs @ 1s (zero intra-bucket wait), ospf @ 2s, isis @ 3s, all 5 iBGP VRFs @ 4s.
	gw := newTestGateway()
	clk := newFakeStaggerClock(true)
	startTime := clk.Now()
	type stamp struct {
		id string
		at time.Duration
	}
	var recorded []stamp
	for _, owner := range []string{testRoutingOwnerStatic, testRoutingOwnerOSPF, testRoutingOwnerISIS} {
		gw.SubscribeConfigEvent(EventApplyFor(owner), func(payload []byte) {
			var ev ApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			recorded = append(recorded, stamp{id: "section-apply-" + owner, at: clk.Now().Sub(startTime)})
			ack, _ := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: owner, Status: CodeOK})
			gw.mustEmit(EventApplyOK, ack)
		})
	}
	gw.SubscribeConfigEvent(EventOperationApplyFor(testRoutingOwnerBGP), func(payload []byte) {
		var ev ConfigOperationApplyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		recorded = append(recorded, stamp{id: ev.Operation.ID, at: clk.Now().Sub(startTime)})
		ack, _ := json.Marshal(ConfigOperationApplyAck{
			TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK,
		})
		gw.mustEmit(EventOperationApplyOK, ack)
	})

	exec := NewOperationExecutor(gw, "tx-vrf-stagger")
	exec.SetClock(clk)
	exec.SetRoutingStagger(DefaultRoutingStagger)
	exec.SetRoutingPriorities(priorities)
	exec.SetInstanceRoutingPriorities(instPriorities)
	exec.SetSectionDiffs(func(name string) ([]DiffSection, bool) {
		return []DiffSection{{Root: name, Added: `{}`}}, true
	})

	require.NoError(t, exec.Execute(context.Background(), sorted))
	assert.Equal(t, []time.Duration{time.Second, time.Second, time.Second, time.Second}, clk.Waits(),
		"only 4 inter-bucket waits for 5 distinct (owner, distance) buckets across 11 BGP VRFs")

	wantStamps := []stamp{
		{"section-apply-static", 0},
		{"bgp-add-peer-p1", time.Second},
		{"ebgp1:bgp-add-peer-p1", time.Second},
		{"ebgp2:bgp-add-peer-p1", time.Second},
		{"ebgp3:bgp-add-peer-p1", time.Second},
		{"ebgp4:bgp-add-peer-p1", time.Second},
		{"ebgp5:bgp-add-peer-p1", time.Second},
		{"section-apply-ospf", 2 * time.Second},
		{"section-apply-isis", 3 * time.Second},
		{"ibgp1:bgp-add-peer-p1", 4 * time.Second},
		{"ibgp2:bgp-add-peer-p1", 4 * time.Second},
		{"ibgp3:bgp-add-peer-p1", 4 * time.Second},
		{"ibgp4:bgp-add-peer-p1", 4 * time.Second},
		{"ibgp5:bgp-add-peer-p1", 4 * time.Second},
	}
	assert.Equal(t, wantStamps, recorded)

	// Verify ActivateRouting bucket delivery: multi-bucket passes sorted network-instances;
	// single-bucket/default passes nil (so wire payload stays exact "{}").
	t.Run("multi-bucket activate hook passes network-instances per distance step", func(t *testing.T) {
		gwAct := newTestGateway()
		clkAct := newFakeStaggerClock(true)
		t0 := clkAct.Now()
		type activationCall struct {
			owner     string
			instances []string
			at        time.Duration
		}
		var calls []activationCall

		actParticipants := []Participant{
			{Name: testRoutingOwnerBGP, RoutingPriority: 20, IsRouting: true, ActivateOnly: true, InstanceRoutingPriorities: map[string]int{"": 20, testInstanceRed: 20, testInstanceBlue: 200}},
			{Name: testRoutingOwnerOSPF, RoutingPriority: 110, IsRouting: true, ActivateOnly: true},
		}
		coord, err := NewTxCoordinator(gwAct, actParticipants, nil)
		require.NoError(t, err)
		coord.SetClock(clkAct)
		coord.SetRoutingStagger(DefaultRoutingStagger)
		coord.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) { return nil, nil })
		coord.SetRoutingActivateInstanceHooks(map[string]RoutingActivateInstanceHook{
			testRoutingOwnerBGP: func(_ context.Context, instances []string) error {
				calls = append(calls, activationCall{owner: testRoutingOwnerBGP, instances: slices.Clone(instances), at: clkAct.Now().Sub(t0)})
				return nil
			},
			testRoutingOwnerOSPF: func(_ context.Context, instances []string) error {
				calls = append(calls, activationCall{owner: testRoutingOwnerOSPF, instances: slices.Clone(instances), at: clkAct.Now().Sub(t0)})
				return nil
			},
		})
		res := coord.Execute(context.Background(), map[string][]DiffSection{})
		require.Equal(t, StateCommitted, res.State, "err: %v", res.Err)
		assert.Equal(t, []activationCall{
			{owner: testRoutingOwnerBGP, instances: []string{"default", testInstanceRed}, at: 0},
			{owner: testRoutingOwnerOSPF, instances: nil, at: time.Second},
			{owner: testRoutingOwnerBGP, instances: []string{testInstanceBlue}, at: 2 * time.Second},
		}, calls)
		assert.Equal(t, 2*time.Second, RoutingStaggerAllowance(actParticipants, DefaultRoutingStagger))
	})

	t.Run("single-bucket activate hook passes nil for default-identical empty object", func(t *testing.T) {
		gwAct := newTestGateway()
		var gotInstances [][]string
		actParticipants := []Participant{{
			Name: testRoutingOwnerBGP, RoutingPriority: 20, IsRouting: true, ActivateOnly: true,
			InstanceRoutingPriorities: map[string]int{"": 20, testInstanceRed: 20, testInstanceGreen: 20},
		}}
		coord, err := NewTxCoordinator(gwAct, actParticipants, nil)
		require.NoError(t, err)
		coord.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) { return nil, nil })
		coord.SetRoutingActivateInstanceHooks(map[string]RoutingActivateInstanceHook{
			testRoutingOwnerBGP: func(_ context.Context, instances []string) error {
				gotInstances = append(gotInstances, instances)
				return nil
			},
		})
		res := coord.Execute(context.Background(), map[string][]DiffSection{})
		require.Equal(t, StateCommitted, res.State, "err: %v", res.Err)
		require.Len(t, gotInstances, 1)
		assert.Nil(t, gotInstances[0], "single-bucket routing-activate must pass nil so wire payload stays exact {}")
		assert.Equal(t, time.Duration(0), RoutingStaggerAllowance(actParticipants, DefaultRoutingStagger))
	})

	// Dependency inversion across distance buckets is still rejected as ErrOperationCycle.
	t.Run("edge from higher-distance VRF to lower-distance VRF is rejected", func(t *testing.T) {
		ebgpOp := ConfigOperation{
			ID: "red:bgp-add-peer-p1", Root: testInstanceBGPRoot, Owner: testRoutingOwnerBGP,
			Type: testOpAddPeer, Verb: VerbCreate, NetworkInstance: testInstanceRed,
			Target:   ResourceRef{Kind: ResourcePeer, Peer: "p1", NetworkInstance: testInstanceRed},
			Consumes: []ResourceRef{{Kind: ResourcePeer, Peer: "dep", NetworkInstance: testInstanceBlue}},
		}
		ibgpOp := ConfigOperation{
			ID: "blue:bgp-add-peer-dep", Root: testInstanceBGPRoot, Owner: testRoutingOwnerBGP,
			Type: testOpAddPeer, Verb: VerbCreate, NetworkInstance: testInstanceBlue,
			Target:   ResourceRef{Kind: ResourcePeer, Peer: "dep", NetworkInstance: testInstanceBlue},
			Produces: []ResourceRef{{Kind: ResourcePeer, Peer: "dep", NetworkInstance: testInstanceBlue}},
		}
		g, err := BuildOperationGraph([]ConfigOperation{ebgpOp, ibgpOp}, nil)
		require.NoError(t, err)
		_, err = TopologicalSortWithInstancePriorities(g,
			RoutingPriorities{testRoutingOwnerBGP: 20},
			InstanceRoutingPriorities{testRoutingOwnerBGP: {testInstanceRed: 20, testInstanceBlue: 200}},
		)
		require.Error(t, err)
		assert.True(t, errors.Is(err, ErrOperationCycle))
	})
}
