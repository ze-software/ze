// Design: docs/architecture/gtsm.md -- when the reactor publishes no GTSM kernel state
// Overview: gtsm_publisher.go -- KeepGTSMFromKernel and publishesGTSMLocked, the code under test
// Related: gtsm_withdrawn_test.go, gtsm_transaction_test.go -- gtsmTestPeer, recordGTSMSets

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/gtsm"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
)

// countGTSMFilters counts the publications of the filter alone, which
// recordGTSMSets does not see.
func countGTSMFilters(t *testing.T) *int {
	t.Helper()
	filters := new(int)
	previous := setGTSMFilter
	setGTSMFilter = func([]gtsm.Peer, []gtsm.Range) error {
		*filters++
		return nil
	}
	t.Cleanup(func() { setGTSMFilter = previous })
	return filters
}

// TestReactorThatNeverStartedWithdrawsNothing withdraws the state of a reactor
// whose start was refused before its first publication, while another reactor runs
// and after that one closed. It then ends an addition.
//
// VALIDATES: the reactor that never started publishes no empty set, and nothing
// after it. The one that runs keeps its publications.
// PREVENTS: a refused `bgp` start taking away the routes and the rules of the
// engine that runs, or of the Ze that runs on the same machine.
func TestReactorThatNeverStartedWithdrawsNothing(t *testing.T) {
	published := recordGTSMSets(t)
	countGTSMFilters(t)
	running := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	require.NoError(t, running.AddPeer(gtsmTestPeer("127.0.0.72")))
	running.publishGTSMFilter()

	refused := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	end := refused.publishGTSMWithJoining([]*PeerSettings{gtsmTestPeer("127.0.0.73")})
	*published = nil
	refused.WithdrawGTSMKernelState()
	end()
	require.Empty(t, *published, "a reactor that never started, beside one that runs")

	running.publishGTSMAtPeerStart()
	require.Len(t, *published, 1, "the reactor that runs still publishes")

	running.CloseGTSMPublications()
	*published = nil
	New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true}).WithdrawGTSMKernelState()
	require.Empty(t, *published, "a reactor that never started, with no publisher")
}

// TestGTSMStaysOffTheKernelOfASimulation takes a reactor with a simulated network
// through every publication, while another reactor of the process runs.
//
// VALIDATES: it publishes nothing and withdraws nothing, and the other reactor
// stays the publisher.
// PREVENTS: `le chaos run --in-process`, run as root on a router, removing the
// GTSM routes and the ze_gtsm table of the Ze that runs there.
func TestGTSMStaysOffTheKernelOfASimulation(t *testing.T) {
	published, filters := recordGTSMSets(t), countGTSMFilters(t)
	running := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	running.publishGTSMFilter()
	t.Cleanup(running.CloseGTSMPublications)
	*published, *filters = nil, 0

	simulated := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	simulated.KeepGTSMFromKernel()
	require.NoError(t, simulated.AddPeer(gtsmTestPeer("127.0.0.74")))
	simulated.publishGTSMFilter()
	simulated.publishGTSMAtPeerStart()
	end := simulated.publishGTSMWithJoining([]*PeerSettings{gtsmTestPeer("127.0.0.75")})
	end()
	simulated.publishGTSMKernelState()
	simulated.WithdrawGTSMKernelState()

	require.Empty(t, *published, "the peers, the routes and the withdrawal")
	require.Zero(t, *filters, "the filter")
	require.Same(t, running, gtsmPublisher.Load(), "the publisher")
}

// stoppingPluginServer is the plugin server of a daemon that runs, or stops.
type stoppingPluginServer struct {
	registry.PluginServerAccessor
	running bool
}

func (s *stoppingPluginServer) Running() bool                     { return s.running }
func (*stoppingPluginServer) SetMetricsRegistry(metrics.Registry) {}

// TestGTSMPublishesNothingWhileTheDaemonStops has a peer join before and after the
// daemon began to stop, with the reactor still running, as it is until its own
// plugin is stopped.
//
// VALIDATES: the join before the stop is published and the one after it is not.
// PREVENTS: a member that connects during the stop loading the firewall backend
// again after the firewall plugin removed its tables, so ze_gtsm stays in the
// kernel after Ze ended.
func TestGTSMPublishesNothingWhileTheDaemonStops(t *testing.T) {
	stored := registry.GetPluginServer()
	t.Cleanup(func() { registry.SetPluginServer(stored) })
	published := recordGTSMSets(t)
	countGTSMFilters(t)
	server := &stoppingPluginServer{running: true}
	registry.SetPluginServer(server)
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	r.publishGTSMFilter()
	t.Cleanup(r.CloseGTSMPublications)
	r.publishGTSMAtPeerStart()

	*published = nil
	end := r.publishGTSMWithJoining([]*PeerSettings{gtsmTestPeer("127.0.0.76")})
	require.Len(t, *published, 1, "a join while the daemon runs")

	server.running = false
	*published = nil
	end()
	r.publishGTSMKernelState()
	require.Empty(t, *published, "a join while the daemon stops")
}
