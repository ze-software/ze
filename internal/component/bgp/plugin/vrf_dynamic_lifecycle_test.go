// Design: docs/architecture/update-building.md — BGP instance-scoped drain dispatch and decomposed lifecycle ordering
// Related: drain.go — handleBGPDrain, bgpInstanceDrainReactor
// Related: operation.go — decomposeBGPOperations, bgpResidualOperation

package plugin

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configtx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type stubWholeOnlyDrainReactor struct {
	registry.BGPReactorHandle
	wait         time.Duration
	stopCalls    int
	lastWait     time.Duration
	lastDeadline time.Time
}

func (s *stubWholeOnlyDrainReactor) DrainOnShutdown() time.Duration { return s.wait }
func (s *stubWholeOnlyDrainReactor) RunStopDrain(_ context.Context, _ uint64, wait time.Duration, deadline time.Time) error {
	s.stopCalls++
	s.lastWait = wait
	s.lastDeadline = deadline
	return nil
}

type stubInstanceDrainReactor struct {
	stubWholeOnlyDrainReactor
	instanceCalls int
	lastInstances []string
}

func (s *stubInstanceDrainReactor) RunInstanceDrain(_ context.Context, instances []string, _ uint64, wait time.Duration, deadline time.Time) error {
	s.instanceCalls++
	s.lastInstances = slices.Clone(instances)
	s.lastWait = wait
	s.lastDeadline = deadline
	return nil
}

// TestBGPPluginHandleInstanceScopedDrain verifies that handleBGPDrain routes
// instance-scoped DrainInput to RunInstanceDrain without ever falling back to
// whole-daemon RunStopDrain.
//
// VALIDATES: spec-vrf-5-dynamic.md Phase 3a
// PREVENTS: Removed-instance drain triggering whole-daemon graceful shutdown across default and surviving VRFs.
func TestBGPPluginHandleInstanceScopedDrain(t *testing.T) {
	t.Parallel()

	deadline := time.Now().Add(5 * time.Second)
	scopedInput := rpc.DrainInput{
		Kind:             rpc.DrainKindStop,
		Deadline:         deadline,
		NetworkInstances: []string{"blue", "green"},
	}

	wholeOnly := &stubWholeOnlyDrainReactor{wait: 3 * time.Second}
	err := handleBGPDrain(t.Context(), scopedInput, wholeOnly)
	require.Error(t, err)
	assert.Zero(t, wholeOnly.stopCalls, "instance-scoped drain must never fall back to whole-daemon RunStopDrain")

	zeroWait := &stubInstanceDrainReactor{}
	require.NoError(t, handleBGPDrain(t.Context(), scopedInput, zeroWait))
	assert.Zero(t, zeroWait.instanceCalls)
	assert.Zero(t, zeroWait.stopCalls)

	instDrainer := &stubInstanceDrainReactor{}
	instDrainer.wait = 3 * time.Second
	require.NoError(t, handleBGPDrain(t.Context(), scopedInput, instDrainer))
	assert.Equal(t, 1, instDrainer.instanceCalls)
	assert.Zero(t, instDrainer.stopCalls)
	assert.Equal(t, []string{"blue", "green"}, instDrainer.lastInstances)
	assert.Equal(t, 3*time.Second, instDrainer.lastWait)
	assert.Equal(t, deadline, instDrainer.lastDeadline)

	wholeInput := rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: deadline}
	require.NoError(t, handleBGPDrain(t.Context(), wholeInput, instDrainer))
	assert.Equal(t, 1, instDrainer.stopCalls)
	assert.Equal(t, 1, instDrainer.instanceCalls)
}

// TestBGPPluginDecomposeInstanceAddRemovePlacement verifies Phase 3a decomposition
// for named network instances: AddPeer/ReconcilePeers carry placement spec on
// instance add and placement-only rebind, and instance removal produces
// phaseStopBinder VerbDestroy operations ordered RemovePeer -> ReconcilePeers -> Zone 2.
//
// VALIDATES: spec-vrf-5-dynamic.md Phase 3a
// PREVENTS: Zone 2 VRF teardown racing BGP withdrawal or AddPeer/ReconcilePeers losing instance table/interfaces.
func TestBGPPluginDecomposeInstanceAddRemovePlacement(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	// 1. Instance ADD carries Table + Interfaces in Params.Spec on both AddPeer and ReconcilePeers.
	addData := `{"network":{"instance":{"blue":{"bgp":{"router-id":"192.0.2.10","local-as":65010,"peer":{"p1":{"connection":{"remote":{"ip":"192.0.2.11","as":65011},"local":{"ip":"192.0.2.10"}}}}}}}}}`
	addOps, err := decomposeBGPOperations(ctx, configtx.DecomposeRequest{
		Root:            instanceRootBGP,
		NetworkInstance: "blue",
		ActiveRoot:      `{}`,
		CandidateRoot:   addData,
		Diff: configtx.DiffSection{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Added:           addData,
			Table:           1001,
			Interfaces:      []string{"vrf-blue0"},
		},
	})
	require.NoError(t, err)
	require.Len(t, addOps, 2)
	for _, op := range addOps {
		var spec bgpInstancePlacementSpec
		require.NoError(t, json.Unmarshal(op.Params.Spec, &spec), "op %s must carry placement spec", op.ID)
		assert.Equal(t, uint32(1001), spec.Table)
		assert.Equal(t, []string{"vrf-blue0"}, spec.Interfaces)
	}

	// 2. Placement-only rebind (unchanged BGP JSON, empty text diff, new table/interfaces) emits ReconcilePeers with placement spec.
	rebindOps, err := decomposeBGPOperations(ctx, configtx.DecomposeRequest{
		Root:            instanceRootBGP,
		NetworkInstance: "blue",
		ActiveRoot:      addData,
		CandidateRoot:   addData,
		Diff: configtx.DiffSection{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Table:           1002,
			Interfaces:      []string{"vrf-blue1"},
		},
	})
	require.NoError(t, err)
	require.Len(t, rebindOps, 1)
	assert.Equal(t, configop.ReconcilePeers, rebindOps[0].Type)
	var rebindSpec bgpInstancePlacementSpec
	require.NoError(t, json.Unmarshal(rebindOps[0].Params.Spec, &rebindSpec))
	assert.Equal(t, uint32(1002), rebindSpec.Table)
	assert.Equal(t, []string{"vrf-blue1"}, rebindSpec.Interfaces)

	// 3. Instance REMOVE emits VerbDestroy operations that sort into phaseStopBinder
	// strictly ahead of Zone 2 addressing/VRF ops: RemovePeer -> ReconcilePeers -> Zone 2.
	rmOps, err := decomposeBGPOperations(ctx, configtx.DecomposeRequest{
		Root:            instanceRootBGP,
		NetworkInstance: "blue",
		ActiveRoot:      addData,
		CandidateRoot:   `{}`,
		Diff: configtx.DiffSection{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Removed:         addData,
			Table:           1001,
		},
	})
	require.NoError(t, err)
	require.Len(t, rmOps, 2)
	assert.Equal(t, configop.RemovePeer, rmOps[0].Type)
	assert.Equal(t, configtx.VerbDestroy, rmOps[0].Verb)
	assert.Equal(t, configop.ReconcilePeers, rmOps[1].Type)
	assert.Equal(t, configtx.VerbDestroy, rmOps[1].Verb)
	assert.Empty(t, rmOps[1].Params.Spec, "removal must not invent candidate placement from active diff table")

	zone2DestroyIface := configtx.ConfigOperation{
		ID:     "iface-delete-vrf-blue",
		Root:   "interface",
		Owner:  "iface",
		Type:   "delete-interface",
		Verb:   configtx.VerbDestroy,
		Target: configtx.ResourceRef{Kind: configtx.ResourceInterface, Interface: "vrf-blue0", NetworkInstance: "blue"},
		Produces: []configtx.ResourceRef{
			{Kind: configtx.ResourceAddress, Address: "192.0.2.10", NetworkInstance: "blue"},
		},
	}
	all := append(slices.Clone(rmOps), zone2DestroyIface)
	graph, err := configtx.BuildOperationGraph(all, nil)
	require.NoError(t, err)
	sorted, err := configtx.TopologicalSort(graph)
	require.NoError(t, err)

	ids := make([]string, len(sorted))
	for i := range sorted {
		ids[i] = sorted[i].ID
	}
	assert.Less(t, slices.Index(ids, "blue:bgp-remove-peer-p1"), slices.Index(ids, "blue:bgp-reconcile-peers"))
	assert.Less(t, slices.Index(ids, "blue:bgp-reconcile-peers"), slices.Index(ids, "iface-delete-vrf-blue"))
}
