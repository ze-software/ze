// Design: docs/guide/graceful-restart.md -- the End-of-RIB purge of a returned neighbor's stale routes.
// Related: llgr_down_writer_test.go -- the same real GR, RIB and TCP path across a peer DOWN.
// Related: rfc4724_down_queued_update_test.go -- the same held queue across a peer DOWN.
// Related: llgr_forked_filter_test.go -- pluginOnItsOwnConnection, and the held queue with bgp-gr on a connection.
// Related: rfc4271_selected_boundaries_test.go -- the drains and capture joins used here.
// RFC 4724 Section 4.2 -- see standards/rfc/short/rfc4724.md.
package reactor

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// grPurgeGateItems is the most events one delivery batch takes
// (eventDeliveryBatchMax in the process package). An UPDATE queued behind that
// many gates is never in the batch the delivery loop already holds.
const grPurgeGateItems = 512

// grPurgeAdmissions counts the events admitted to bgp-rib's queue, through the
// counter the process manager publishes for each plugin. It reads the queue
// without adding to it, which no drain can do.
type grPurgeAdmissions struct {
	metrics.NopRegistry
	rib atomic.Int64
}

func (r *grPurgeAdmissions) CounterVec(name, help string, labels []string) metrics.CounterVec {
	if name != "ze_plugin_events_delivered_total" {
		return r.NopRegistry.CounterVec(name, help, labels)
	}
	return grPurgeAdmissionVec{owner: r}
}

type grPurgeAdmissionVec struct{ owner *grPurgeAdmissions }

func (v grPurgeAdmissionVec) With(labels ...string) metrics.Counter {
	if labels[0] != "bgp-rib" {
		return metrics.NopRegistry{}.Counter("", "")
	}
	return grPurgeAdmissionCounter{rib: &v.owner.rib}
}

func (grPurgeAdmissionVec) Delete(...string) bool { return false }

type grPurgeAdmissionCounter struct{ rib *atomic.Int64 }

func (c grPurgeAdmissionCounter) Inc()          { c.rib.Add(1) }
func (c grPurgeAdmissionCounter) Add(n float64) { c.rib.Add(int64(n)) }

// TestEndOfRIBPurgeKeepsAQueuedResentRoute asks it with bgp-rib in the daemon, and
// with bgp-rib on a connection, as in its own process (grPurgeKeepsAQueuedRoute).
//
// VALIDATES: a route re-sent before End-of-RIB is never withdrawn from an ordinary
// client, and one that was not sent again is. The declaration that keeps the order
// reaches the engine from both placements of bgp-rib (AC-31 (a) and (e)).
// PREVENTS: purge-stale overtaking the neighbor's UPDATEs in bgp-rib's event queue.
//
// RFC requirement: RFC4724-4.2-10 positive -- a returned neighbor sends a stale route again and then its End-of-RIB while the UPDATE waits in bgp-rib's queue: bgp-rib ends with the route fresh, and the client receives no withdrawal of it.
// RFC requirement: RFC4724-4.2-11 positive -- in the same run the End-of-RIB removes the stale route that the neighbor did not send again, and the client receives its withdrawal.
func TestEndOfRIBPurgeKeepsAQueuedResentRoute(t *testing.T) {
	t.Run("bgp-rib in the daemon", func(t *testing.T) { grPurgeKeepsAQueuedRoute(t, false) })
	t.Run("bgp-rib on its own connection", func(t *testing.T) {
		pluginOnItsOwnConnection(t, "bgp-rib")
		grPurgeKeepsAQueuedRoute(t, false)
	})
}

// TestPurgeAfterEarlierFailedEvent asks the two questions of the queued UPDATE after
// bgp-rib failed one event, which its queue keeps for the life of the process.
//
// VALIDATES: AC-31 (c): the purge and the retention still run, and behind the UPDATE.
// PREVENTS: one failed event of bgp-rib ending every later retention and purge.
func TestPurgeAfterEarlierFailedEvent(t *testing.T) {
	t.Run("End-of-RIB", func(t *testing.T) { grPurgeKeepsAQueuedRoute(t, true) })
	t.Run("lost session", func(t *testing.T) { grDownKeepsAQueuedRoute(t, grDownCase{changed: true, failedEvent: true}) })
}

// grPurgeKeepsAQueuedRoute restarts a graceful neighbor over real sessions. It
// re-sends one of its two routes and its End-of-RIB while bgp-rib has not yet
// taken the UPDATE off its event queue. The UPDATE was received before the
// marker, so the purge the marker starts must not withdraw that route.
// RFC 4724 Section 4.2: "Once the End-of-RIB marker for an address family is
// received from the peer, it MUST immediately remove any routes from the peer
// that are still marked as stale for that address family."
//
// The queue is held on a channel. It is released on one of two states: the
// client received a withdrawal, or something joined bgp-rib's queue behind the
// UPDATE and the End-of-RIB, which is what a purge that waits for them does.
//
// With failedEvent, bgp-rib fails an event before the queue is held.
func grPurgeKeepsAQueuedRoute(t *testing.T, failedEvent bool) {
	t.Helper()
	const hop = "198.18.249.1"
	prefix := netip.MustParsePrefix("198.19.241.0/24")
	gone := netip.MustParsePrefix("198.19.244.0/24")
	attrs := ordinarySelectedAttrs(hop, 100)
	admissions := &grPurgeAdmissions{}
	peers, srv := grPurgeRouter(t, admissions)
	installLiveNextHop(t, netip.MustParseAddr(hop))
	declared := srv.Dispatcher().Registry().Lookup("request bgp rib source purge-stale")
	require.NotNil(t, declared)
	require.True(t, declared.AfterQueuedEvents, "the engine did not keep what bgp-rib declared")
	source := grPurgeConnect(t, peers[0], 0x0a00f101)
	client := lowLiveConnect(t, peers[1], 0x0a00f102)
	address := source.peer.Settings().Address.String()
	stored := func(want map[string]uint8) func() bool {
		return func() bool {
			rows := llgrWriterRoutes(t, srv, "received", address)
			if len(rows) != len(want) {
				return false
			}
			for _, row := range rows {
				level, wanted := want[row.Prefix]
				if !wanted {
					return false
				}
				if row.Attributes.StaleLevel != level {
					return false
				}
			}
			return true
		}
	}
	bothStale := map[string]uint8{prefix.String(): 1, gone.String(): 1}

	ownershipLiveSend(t, source, nil, attrs, prefix, gone)
	lowEventually(t, stored(map[string]uint8{prefix.String(): 0, gone.String(): 0}), "the first announcement stored fresh")
	ordinarySelectedWire(t, client, prefix, hop)
	ordinarySelectedWire(t, client, gone, hop)

	lowLiveDepart(t, source)
	lowEventually(t, stored(bothStale), "the routes retained as stale after the DOWN")
	returned := grPurgeConnect(t, peers[0], 0x0a00f101)
	lowEventually(t, stored(bothStale), "the routes still stale after the reconnect")
	// Nothing of the reconnect may reach bgp-rib's queue once it is counted.
	ordinaryBoundaryDrain(t, returned)
	ordinaryBoundaryCapture(t, client)
	require.Zero(t, ownershipLiveRead(t, client).withdrawals[prefix],
		"control: graceful restart kept the route at the client until the End-of-RIB")

	rib := srv.ProcessManager().Get("bgp-rib")
	require.NotNil(t, rib)
	if failedEvent {
		grPurgeFailOneEvent(t, rib)
	}
	release := grPurgeHoldQueue(t, rib)
	held := admissions.rib.Load()
	require.GreaterOrEqual(t, held, int64(grPurgeGateItems), "control: the counter sees bgp-rib's queue")
	ownershipLiveSend(t, returned, nil, attrs, prefix)
	// The IPv4 unicast End-of-RIB is an empty UPDATE. bgp-rib is given it as an
	// UPDATE too, so these two sends are two admissions and a third is a waiter.
	returned.send(t, message.PackTo(&message.Update{}, nil))
	lowEventually(t, func() bool {
		if admissions.rib.Load() > held+2 {
			return true
		}
		return ownershipLiveRead(t, client).withdrawals[prefix] != 0
	}, "the End-of-RIB purge to withdraw the route or to wait for bgp-rib's queue")
	release()

	// Join the purge, the re-sent UPDATE and the client's capture before judging.
	// The strict drain refuses for ever after a failed event.
	if !failedEvent {
		ordinaryBoundaryDrain(t, returned)
	}
	grDownSettle(t, srv, returned.peer.reactor)
	lowEventually(t, stored(map[string]uint8{prefix.String(): 0}), "the re-sent route stored fresh, and the other one purged")
	ordinarySelectedWire(t, client, prefix, hop)
	lowEventually(t, func() bool { return ownershipLiveRead(t, client).withdrawals[gone] != 0 },
		"the withdrawal of the route that was not sent again")
	ordinaryBoundaryCapture(t, client)
	require.Zero(t, ownershipLiveRead(t, client).withdrawals[prefix],
		"the client received a withdrawal of a route its neighbor re-sent before End-of-RIB")
}

// grPurgeFailOneEvent has bgp-rib's handler panic on one event, which the delivery
// loop recovers and keeps as the first failure of the process. bgp-rib MUST run in
// the daemon and its queue MUST be empty.
func grPurgeFailOneEvent(t *testing.T, rib *process.Process) {
	t.Helper()
	require.True(t, rib.HasStructuredHandler(), "control: the event reaches bgp-rib's typed handler")
	failed := make(chan struct{})
	require.True(t, rib.Deliver(process.EventDelivery{
		Event: (*rpc.StructuredEvent)(nil), OnFailure: sync.OnceFunc(func() { close(failed) }),
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case <-failed:
	case <-ctx.Done():
		t.Fatal("control: bgp-rib never failed the event")
	}
	require.ErrorIs(t, rib.DrainEventsApplied(ctx), process.ErrEventApplicationFailed, "control: bgp-rib keeps the failure")
}

// grPurgeHoldQueue stops bgp-rib's delivery loop on an unbuffered channel and
// answers the function that lets it continue. The gates are barriers, so the
// plugin is handed nothing. The cleanup releases them too: a gate nobody
// receives would hold the shutdown.
func grPurgeHoldQueue(t *testing.T, rib *process.Process) func() {
	t.Helper()
	gate := make(chan process.EventResult)
	admitted := 0
	release := sync.OnceFunc(func() {
		for range admitted {
			<-gate
		}
	})
	t.Cleanup(release)
	for range grPurgeGateItems {
		require.True(t, rib.Deliver(process.EventDelivery{Barrier: true, Result: gate}), "bgp-rib refused a gate")
		admitted++
	}
	return release
}

// grPurgeRouteServer and grPurgeReflector are the forwarders grPurgeRouter can
// run beside bgp-rib.
const (
	grPurgeRouteServer = "bgp-rs"
	grPurgeReflector   = "bgp-rr"
)

// grPurgeRouter is grPurgeRouterWith with the client's settings as they are.
func grPurgeRouter(t *testing.T, admissions *grPurgeAdmissions, forwarders ...string) ([]*Peer, *pluginserver.Server) {
	t.Helper()
	return grPurgeRouterWith(t, admissions, func(*PeerSettings) {}, forwarders...)
}

// grPurgeRouterWith runs the real bgp-rib and bgp-gr for a graceful iBGP source and
// an ordinary eBGP client, which bgp-rib itself serves: neither bgp-rs nor
// bgp-rr runs. Neither peer it returns is connected. configureClient runs on the
// client's settings before the reactor takes them.
//
// forwarders names at most one of grPurgeRouteServer and grPurgeReflector. That
// plugin then runs too, and the client is an iBGP client it serves.
func grPurgeRouterWith(t *testing.T, admissions *grPurgeAdmissions, configureClient func(*PeerSettings), forwarders ...string) ([]*Peer, *pluginserver.Server) {
	t.Helper()
	require.LessOrEqual(t, len(forwarders), 1, "grPurgeRouterWith serves its client through one forwarder")
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	source := acceptingLiveSettings(t, "192.0.2.241", 65000, 65000)
	clientAS := uint32(65004)
	if len(forwarders) != 0 {
		clientAS = 65000
	}
	client := acceptingLiveSettings(t, "192.0.2.243", 65000, clientAS)
	for _, forwarder := range forwarders {
		receive := "update-received state open-received"
		switch forwarder {
		case grPurgeRouteServer: // The peers of llgrDownLiveRouter.
			for _, s := range []*PeerSettings{source, client} {
				s.RSClient = true
				s.RouteReflectorClient = true
				s.ClusterID = 0x0a0a0a0a
			}
		case grPurgeReflector: // The peers of rrLiveRouter.
			client.RouteReflectorClient = true
			receive += " refresh"
		default:
			t.Fatalf("BUG: grPurgeRouterWith knows no forwarder %q", forwarder)
		}
		lowLiveAttachProcess(t, source, forwarder, receive)
		lowLiveAttachProcess(t, client, forwarder, receive)
	}
	restart, err := capability.Parse([]byte{64, 6, 0, 120, 0, 1, 1, 0x80})
	require.NoError(t, err)
	source.Capabilities = append(source.Capabilities, restart...)
	addTestPeerBusGrant(source, testPeerEndpointGrant{Name: "bgp-gr", Receive: []string{"open", "state", "eor"}})
	configureClient(client)
	settings := []*PeerSettings{source, client}
	for _, s := range settings {
		lowLiveAttachProcess(t, s, "bgp-rib", "update state refresh")
		lowLiveAttachProcess(t, s, "bgp-adj-rib-in", "update-received state")
		require.NoError(t, r.AddPeer(s))
	}

	// This is flowForwardPluginServer with bgp-rs only on request, and with the
	// registry set before the manager creates a process, which is when the
	// counter is wired.
	names := []string{"bgp-rib", "bgp-adj-rib-in", routepolicy.PluginName, "bgp-gr"}
	names = append(names, forwarders...)
	configs := make([]plugin.PluginConfig, 0, len(names))
	for _, name := range names {
		configs = append(configs, plugin.PluginConfig{
			Name: name, Internal: true, Encoder: "json", DeliveryQueueMax: plugin.DefaultDeliveryQueueMax,
		})
	}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{Plugins: configs}, &reactorAPIAdapter{r: r})
	require.NoError(t, err)
	originalBus := registry.GetEventBus()
	registry.SetEventBus(srv)
	t.Cleanup(func() { registry.SetEventBus(originalBus) })
	mgr := pluginmgr.NewManager()
	mgr.SetMetricsRegistry(admissions)
	require.NoError(t, mgr.StartAll(context.Background(), srv, nil))
	t.Cleanup(func() {
		if err := mgr.StopAll(context.Background()); err != nil {
			t.Error(err)
		}
	})
	srv.SetProcessSpawner(mgr)
	t.Cleanup(func() {
		srv.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Wait(ctx); err != nil {
			t.Error(err)
		}
	})
	require.NoError(t, srv.StartWithContext(context.Background()))
	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	startBorrowedPeers(t, r, srv)
	peers := make([]*Peer, 0, len(settings))
	for _, s := range settings {
		peers = append(peers, r.peers[s.PeerKey()])
	}
	t.Cleanup(func() {
		// Stop the restart timers before the plugins and sockets are released.
		for _, peer := range peers {
			r.notifyPeerClosed(peer, closeWithReason(rpc.ReasonPeerRemoved))
		}
	})
	return peers, srv
}

// grPurgeConnect is lowLiveConnect for a neighbor whose OPEN carries Graceful
// Restart: 120 seconds, IPv4 unicast, forwarding state preserved. It serves the
// first session and the one after the restart.
func grPurgeConnect(t *testing.T, peer *Peer, identifier uint32) *lowLivePeer {
	t.Helper()
	return grPurgeConnectRestart(t, peer, identifier, 120)
}

// grPurgeConnectRestart is grPurgeConnect with another Restart Time, in seconds.
func grPurgeConnectRestart(t *testing.T, peer *Peer, identifier uint32, restart byte) *lowLivePeer {
	t.Helper()
	lowEventually(t, func() bool {
		if peer.currentSession() != nil && peer.SessionState() == fsm.StateActive {
			return true
		}
		lowLiveWakeReconnect(peer)
		return false
	}, "the graceful source to be Active")
	server, remote := net.Pipe()
	live := &lowLivePeer{peer: peer, remote: remote, stopped: make(chan struct{})}
	live.startCapture(t)
	t.Cleanup(func() {
		// MUST close before joining: the reader may be waiting for a header.
		_ = remote.Close()
		_ = server.Close()
		<-live.stopped
	})
	require.NoError(t, peer.acceptConnection(server))
	as := peer.Settings().PeerAS
	live.send(t, message.PackTo(&message.Open{
		Version: 4, MyAS: uint16(as), HoldTime: 90, BGPIdentifier: identifier,
		OptionalParams: []byte{
			2, 6, 65, 4, 0, 0, byte(as >> 8), byte(as), // ASN4.
			2, 6, 1, 4, 0, 1, 0, 1, // IPv4 unicast.
			2, 8, 64, 6, 0, restart, 0, 1, 1, 0x80, // Graceful Restart.
		},
	}, nil))
	lowEventually(t, func() bool { return peer.SessionState() == fsm.StateOpenConfirm }, "the graceful OPEN accepted")
	live.send(t, message.PackTo(message.NewKeepalive(), nil))
	lowEventually(t, func() bool {
		return peer.State() == PeerStateEstablished && !peer.pendingSync()
	}, "the graceful source's initial sync")
	return live
}
