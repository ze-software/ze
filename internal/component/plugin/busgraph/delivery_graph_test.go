// Design: docs/architecture/api/architecture.md -- pure DeliveryGraph compilation, lookup, and dissemination resolution
// Related: delivery_graph.go -- BuildDeliveryGraph, DeliveryGraph, DeliveryPeer
// Related: dissemination.go -- DeliveryGraph.ResolveDisseminationOwner

package busgraph

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBuildDeliveryGraph verifies end-to-end pure compilation and hot-path
// queries in package busgraph: BuildDeliveryGraph, Receivers, MaySend,
// ResolveDisseminationOwner, InspectEdges, and zero-alloc runtime tag filtering.
//
// VALIDATES: spec-plugin-server-split Phase 2 wiring entry point in busgraph.
// PREVENTS: regressions in pure bus graph compilation or zero-alloc lookups.
func TestBuildDeliveryGraph(t *testing.T) {
	registerTestBusMessages(t)
	ns := events.LookupNamespaceID(testNSProto)
	etUpdate := events.LookupEventTypeID("update")
	etState := events.LookupEventTypeID("state")

	peers := []DeliveryPeer{
		{
			Addr:           "192.0.2.1",
			Name:           "edge1",
			Path:           "/" + testNSProto + "/peer/edge1",
			SecondaryPaths: []string{"/" + testNSProto + "/ip/192.0.2.1"},
		},
		{
			Addr:           "192.0.2.2",
			Name:           "edge2",
			Path:           "/" + testNSProto + "/peer/edge2",
			SecondaryPaths: []string{"/" + testNSProto + "/ip/192.0.2.2"},
		},
	}

	dirBoth := []rpc.MessageTagDecl{{Name: "direction", Values: []string{events.DirectionReceived, events.DirectionSent}}}

	ribEndpoint := BusParticipantInput{
		Path:         plugin.EndpointPath("rib"),
		EndpointName: "rib",
		Sends:        []rpc.MessageSendDecl{{Message: testMsgUpdate}},
		Receives: []rpc.MessageReceiveDecl{
			{Message: testMsgState},
			{Message: testMsgUpdate, Tags: dirBoth},
		},
		Dissemination: []rpc.DisseminationDecl{{
			Namespace:          testNSProto,
			Role:               "selected-output",
			SourceReceive:      []string{"state", "update"},
			DestinationReceive: []string{"state", "update-sent"},
			DestinationSend:    []string{"update"},
		}},
		DisseminationExplicit: true,
	}

	peerSender := func(p *DeliveryPeer) BusParticipantInput {
		return BusParticipantInput{
			Path:           p.Path,
			SecondaryPaths: p.SecondaryPaths,
			Sends: []rpc.MessageSendDecl{
				{Message: testMsgState},
				{Message: testMsgUpdate, Tags: []rpc.MessageTagDecl{{Name: "direction", Values: []string{events.DirectionReceived, events.DirectionSent}}}},
			},
			Receives: []rpc.MessageReceiveDecl{{Message: testMsgUpdate}},
		}
	}

	// Build via BuildDeliveryGraph using explicit peer-like endpoints and verify
	// compiled graph lookup, inspection, and dissemination resolution.
	compiled, err := CompileBus(NewTagInterner(), []BusParticipantInput{
		peerSender(&peers[0]),
		peerSender(&peers[1]),
		ribEndpoint,
	})
	require.NoError(t, err)

	g := NewDeliveryGraphFromCompiled(testNSProto, peers, compiled)
	require.Equal(t, 2, g.Len())
	assert.Equal(t, []string{"rib"}, g.Receivers(ns, etUpdate, events.DirReceived, "192.0.2.1"))
	assert.Equal(t, []string{"rib"}, g.Receivers(ns, etState, events.DirUnspecified, "192.0.2.2"))
	assert.True(t, g.MaySend("192.0.2.1", "rib", "update"))
	assert.NotEmpty(t, g.InspectEdges())

	procs := []DisseminationProcess{{
		Name:         "rib",
		Declarations: ribEndpoint.Dissemination,
	}}
	require.NoError(t, g.ValidateDisseminationBindings(procs))
	owner, err := g.ResolveDisseminationOwner("192.0.2.1", "selected-output", procs)
	require.NoError(t, err)
	assert.True(t, owner.IsSet())
	assert.Equal(t, "rib", owner.Name())
	assert.False(t, owner.Explicit())

	// Also verify BuildDeliveryGraph with an empty busCfg succeeds and constructs
	// a valid non-nil DeliveryGraph.
	built, err := BuildDeliveryGraph(testNSProto, peers, plugin.BusConfig{}, []BusParticipantInput{ribEndpoint})
	require.NoError(t, err)
	require.NotNil(t, built)
	assert.Equal(t, 2, built.Len())

	// Verify unfiltered runtime tag filtering allocates nothing.
	proc := process.NewProcess(plugin.PluginConfig{Name: "rib"})
	candidates := []*process.Process{proc}
	allocs := testing.AllocsPerRun(200, func() {
		candidates[0] = proc
		kept := FilterReceiversByCompiledSender(compiled, peers[0].Path, ns, etUpdate, events.DirReceived, nil, candidates)
		if len(kept) != 1 {
			t.Fatalf("kept = %d, want 1", len(kept))
		}
	})
	assert.Zero(t, allocs, "unfiltered FilterReceiversByCompiledSender must allocate nothing")
}
