// VALIDATES: CaptureAppliedBusSnapshot, CompileReadOnlyDeliveryPreview, and
// VerifyAppliedBusSnapshot operate without acquiring Server.txLock, refuse
// active reloads/deferred acceptances, detect concurrent appliedGen/graph/
// sender changes, and deduplicate ambiguous secondary IP aliases without
// mutating Server.deliveryGraph.
// PREVENTS: Read-only peer inspection blocking operator commits via txLock or
// leaking staged candidate bus grants.

package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestAppliedBusSnapshotNonBlockingAndDetectsInterveningChanges(t *testing.T) {
	s := &Server{dispatcher: dispatch.NewDispatcher(), subscriptions: newSubscriptionManager()}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	t.Cleanup(s.cancel)

	pm := process.NewProcessManager(nil)
	proc := process.NewProcess(plugin.PluginConfig{Name: "script-a"})
	proc.SetRegistration(&plugin.PluginRegistration{
		Done:  true,
		Sends: []rpc.MessageSendDecl{{Message: "cli:show bgp peer"}},
	})
	require.NoError(t, pm.Add("script-a", proc))
	s.procManager.Store(pm)

	s.SetBusConfig(plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"script-a": {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/p1", "/bgp/peer/p2"},
				},
			},
		},
	})
	require.NoError(t, s.SetDeliveryGraph("bgp", []busgraph.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "p1", Path: "/bgp/peer/p1", SecondaryPaths: []string{"/bgp/ip/192.0.2.1"}},
	}))

	cmdCtx := &dispatch.CommandContext{
		Server:        s,
		Process:       proc,
		Sender:        plugin.SenderOf("script-a"),
		BusCLIMessage: "cli:show bgp peer",
	}

	// Capture succeeds without acquiring txLock: concurrent operator txLock.tryAcquire MUST succeed.
	snap, err := s.CaptureAppliedBusSnapshot(cmdCtx, "bgp")
	require.NoError(t, err)
	require.True(t, s.txLock.tryAcquire(), "read snapshot must never block concurrent txLock.tryAcquire")

	// While txLock is held, both VerifyAppliedBusSnapshot and fresh captures MUST refuse with ErrReloadInProgress.
	err = VerifyAppliedBusSnapshot(snap)
	require.ErrorIs(t, err, ErrReloadInProgress)
	_, err = s.CaptureAppliedBusSnapshot(cmdCtx, "bgp")
	require.ErrorIs(t, err, ErrReloadInProgress)

	s.txLock.release()

	// After txLock release with no mutation, snapshot still verifies cleanly.
	require.NoError(t, VerifyAppliedBusSnapshot(snap))

	// Compiling a read-only preview with a missing same-IP peer deduplicates
	// the ambiguous secondary IP alias and never mutates Server.deliveryGraph.
	activeBefore := s.DeliveryGraph()
	preview, err := CompileReadOnlyDeliveryPreview(snap, []busgraph.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "p2", Path: "/bgp/peer/p2", SecondaryPaths: []string{"/bgp/ip/192.0.2.1"}},
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(1), s.ReadPreviewCompileCount())
	assert.Same(t, activeBefore, s.DeliveryGraph(), "preview must never replace active delivery graph")
	assert.Nil(t, s.DeliveryGraph().Compiled().Filter("/bgp/peer/p2"), "active graph must not gain preview peer")

	ok1, _ := preview.Compiled().MaySend(plugin.EndpointPath("script-a"), "cli:show bgp peer", "/bgp/peer/p1")
	ok2, _ := preview.Compiled().MaySend(plugin.EndpointPath("script-a"), "cli:show bgp peer", "/bgp/peer/p2")
	assert.True(t, ok1)
	assert.True(t, ok2)
	assert.Equal(t, 1, s.DeliveryGraph().Len())

	// An intervening bus config update advances appliedGen and invalidates snap.
	s.SetBusConfig(s.BusConfig())
	err = VerifyAppliedBusSnapshot(snap)
	require.ErrorIs(t, err, ErrAppliedConfigChanged)
}
