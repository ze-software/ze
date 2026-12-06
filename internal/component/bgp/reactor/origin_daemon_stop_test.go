// Design: docs/architecture/api/process-protocol.md -- a whole-daemon stop writes no plugin-exit withdrawal.
// Related: register_source_lease.go -- sourceGenerationCleanup seals an owner the daemon's stop closed.
// Related: origin_runtime.go -- SealOriginOwner joins origin work and writes nothing.
// Related: origin_participant_exit_test.go -- the exit policy outside a stop, and the fixtures used here.

package reactor

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	daemonStopEndpoint = "ep-daemon-stop"
	daemonStopRoute    = "198.18.7.0/24"
)

// directOriginStopFixture announces daemonStopRoute to a direct peer (no
// bgp-rib) from a running endpoint with the default on-exit withdraw policy.
// It returns the server the endpoint's generation cleanup runs under.
func directOriginStopFixture(t *testing.T) (*reactorAPIAdapter, *pluginserver.Server, *process.Process, *recordingConn) {
	t.Helper()
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	require.NoError(t, registry.Register(registry.Registration{
		Name:       daemonStopEndpoint,
		CLIHandler: func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			<-t.Context().Done()
			_ = conn.Close()
			return 0
		},
	}))
	api, peer, conn := newDirectOriginPeerFixture(t, daemonStopEndpoint)
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, api)
	require.NoError(t, err)
	proc := process.NewProcess(plugin.PluginConfig{Name: daemonStopEndpoint, Internal: true})
	require.NoError(t, proc.StartWithContext(t.Context()))
	require.NoError(t, proc.InitConns())
	proc.StartDelivery(t.Context())
	t.Cleanup(func() { proc.Stop() })
	owner, err := proc.SelectedOwner()
	require.NoError(t, err)
	require.NoError(t, api.AnnounceNLRIBatch(
		t.Context(), selector.ParseDefault(peer.addrString),
		participantBatch(daemonStopRoute, "192.0.2.10", owner), owner.Sender(),
	))
	require.Len(t, updateBodies(t, conn.written()), 1)
	return api, srv, proc, conn
}

// VALIDATES: an endpoint the whole-daemon teardown closed keeps its direct-path
// route advertised. Under a stopping server sourceGenerationCleanup seals the
// owner and writes no withdrawal, although the endpoint's on-exit is withdraw.
// PREVENTS: every daemon stop sending a peer a withdrawal just before the
// session's own end (test/plugin/bus-route-ownership.ci, run 1).
func TestDaemonStopKeepsDirectOriginAdvertised(t *testing.T) {
	api, srv, proc, conn := directOriginStopFixture(t)

	srv.Stop()
	proc.Stop()
	sourceGenerationCleanup(srv, proc)

	require.Len(t, updateBodies(t, conn.written()), 1, "a daemon stop must not withdraw the endpoint's route")
	api.r.directOrigins.mu.Lock()
	defer api.r.directOrigins.mu.Unlock()
	require.Len(t, api.r.directOrigins.entries, 1, "the route stays recorded as advertised")
	require.Empty(t, api.r.directOrigins.byOwner, "the ended owner is sealed and holds nothing")
}

// VALIDATES: the same endpoint ending while the daemon keeps running is an
// exit: sourceGenerationCleanup withdraws its direct-path route (on-exit
// withdraw). The only difference from the test above is the server's stop.
// PREVENTS: the daemon-stop guard silencing the exit policy of a plugin that
// crashed, was removed or was restarted.
func TestEndpointExitOutsideDaemonStopWithdrawsDirectOrigin(t *testing.T) {
	_, srv, proc, conn := directOriginStopFixture(t)

	proc.Stop()
	sourceGenerationCleanup(srv, proc)

	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 2)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix(daemonStopRoute)}, updatePrefixes(t, bodies[1], true))
}

// selectedOwnerStopFixture writes one selected route (daemonStopRoute) from a
// selecting process to a destination session, then ends that process. It
// returns the server the process's generation cleanup runs under.
func selectedOwnerStopFixture(t *testing.T) (*selectedWriterFixture, *pluginserver.Server, *process.Process) {
	t.Helper()
	f := newSelectedWriterFixture(t, false)
	proc := selectedCleanupProcess(t, f, sourceLeaseProcessFactory(t))
	answer, err := f.send(t, t.Context(), f.route(t, 1, "192.0.2.79", 0, false))
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	require.Len(t, updateBodies(t, f.conn.written()), 1)
	host, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, f.api)
	require.NoError(t, err)
	return f, host, proc
}

// VALIDATES: a selecting process (a route server, a reflector, the RIB) the
// whole-daemon teardown closed leaves its selected output on the session:
// sourceGenerationCleanup under a stopping server retires nothing.
// PREVENTS: a peer receiving withdrawals of forwarded routes where the Cease
// is due (test/plugin/bgp-graceful-shutdown-drain-rr-matrix.ci, peer e2).
func TestDaemonStopKeepsSelectedOutputAdvertised(t *testing.T) {
	f, host, proc := selectedOwnerStopFixture(t)

	host.Stop()
	proc.Stop()
	sourceGenerationCleanup(host, proc)

	require.Len(t, updateBodies(t, f.conn.written()), 1, "a daemon stop must not withdraw selected output")
	require.Len(t, f.peer.adjOut.routes, 1, "the route stays in the session's Adj-RIB-Out")
}

// VALIDATES: the same selecting process ending while the daemon keeps running
// has its selected output withdrawn by the engine. The only difference from
// the test above is the server's stop.
// PREVENTS: the daemon-stop guard leaving a dead selector's routes at a peer.
func TestSelectorExitOutsideDaemonStopWithdrawsSelectedOutput(t *testing.T) {
	f, host, proc := selectedOwnerStopFixture(t)

	proc.Stop()
	sourceGenerationCleanup(host, proc)

	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix(daemonStopRoute)}, updatePrefixes(t, bodies[1], true))
}

// ribOriginStopFixture originates daemonStopRoute from one producer through a
// live deciding provider (the bgp-rib path), checks the announcement is on the
// wire, then ends the producer.
func ribOriginStopFixture(t *testing.T, provider string) (*multiProducerRIBFixture, plugin.SelectedOwner) {
	t.Helper()
	const producer = "script-stop"
	f := newMultiProducerRIBFixture(t, provider)
	f.grantProducer(producer)
	owner, stop := originOwnerFixture(t, producer)
	_, err := f.writer.api.AnnounceNLRIBatchResult(
		f.ctx, selector.ParseDefault(f.writer.peer.addrString),
		participantBatch(daemonStopRoute, "192.0.2.10", owner), owner.Sender(),
	)
	require.NoError(t, err)
	prefix := netip.MustParsePrefix(daemonStopRoute)
	// The provider's selection is written before the announce call returns, as
	// the exit tests of origin_participant_exit_test.go rely on.
	announced := slices.ContainsFunc(updateBodies(t, f.writer.conn.written()), func(body []byte) bool {
		return slices.Contains(updatePrefixes(t, body, false), prefix)
	})
	require.True(t, announced, "the route must be on the wire before its producer ends")
	stop()
	return f, owner
}

// VALIDATES: SealOriginOwner, the origin step of a daemon stop, sends the live
// provider no retirement, so a route originated through the RIB path is not
// withdrawn from the peer.
// PREVENTS: the provider, still live because dependents stop before providers,
// withdrawing a stopped endpoint's route at every daemon stop.
func TestSealOriginOwnerKeepsRIBOriginAdvertised(t *testing.T) {
	f, owner := ribOriginStopFixture(t, "multi-rib-daemon-stop")

	require.NoError(t, f.writer.api.SealOriginOwner(f.ctx, owner))

	for _, body := range updateBodies(t, f.writer.conn.written()) {
		require.Empty(t, updatePrefixes(t, body, true), "a daemon stop must not withdraw the producer's route")
	}
}

// VALIDATES: on the same fixture EndOriginOwner, the origin step of a producer
// exit, has the live provider withdraw the route from the peer.
// PREVENTS: the test above passing because this fixture never withdraws.
func TestEndOriginOwnerWithdrawsRIBOrigin(t *testing.T) {
	f, owner := ribOriginStopFixture(t, "multi-rib-producer-exit")

	require.NoError(t, f.writer.api.EndOriginOwner(f.ctx, owner))

	bodies := updateBodies(t, f.writer.conn.written())
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix(daemonStopRoute)}, updatePrefixes(t, bodies[len(bodies)-1], true))
}
