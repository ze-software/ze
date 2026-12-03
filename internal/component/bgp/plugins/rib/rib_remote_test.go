package rib

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The RIB has no local routing table or shared igpcost callback here. The engine
// computes real recursive distances and the selected path leaves over the SDK
// socket transport used by subprocesses. Server-side registered dispatch is
// covered independently by TestRouteMetricsTransportResolvesRecursiveChanges.
func TestSocketMetricFeedReselectsRetainedRoutes(t *testing.T) {
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	engineRIB := locrib.NewRIB()
	protocol := redistevents.RegisterProtocol("aigp-remote-test")
	metric := func(addr string, cost uint32) {
		engineRIB.Insert(family.IPv4Unicast, netip.MustParsePrefix(addr+"/32"), locrib.Path{Source: protocol, Metric: cost})
	}
	metric("198.51.100.1", 5)
	metric("198.51.100.2", 20)
	installed := make(chan rpc.RouteInstallEntry, 8)
	serverErrors := make(chan error, 1)
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		for req := range engine.Requests() {
			var result any
			var err error
			switch req.Method {
			case rpc.MethodRouteMetrics:
				var input rpc.RouteMetricsInput
				err = json.Unmarshal(req.Params, &input)
				out := &rpc.RouteMetricsOutput{Revision: engineRIB.Revision()}
				for _, text := range input.Addresses {
					addr, parseErr := netip.ParseAddr(text)
					if parseErr != nil {
						err = parseErr
						break
					}
					distance := igpcost.Resolve(engineRIB, addr)
					out.Distances = append(out.Distances, rpc.RouteMetric{Cost: distance.Cost, Resolved: distance.Resolved, Recursive: distance.Recursive, MissingAIGP: distance.MissingAIGP})
				}
				result = out
			case rpc.MethodRouteInstall:
				var input rpc.RouteInstallInput
				err = json.Unmarshal(req.Params, &input)
				for _, entry := range input.Routes {
					installed <- entry
				}
				result = &rpc.RouteInstallOutput{Installed: uint32(len(input.Routes))}
			case rpc.MethodRouteRemove:
				result = &rpc.RouteRemoveOutput{}
			default:
				err = fmt.Errorf("unexpected engine call %s", req.Method)
			}
			if err == nil {
				err = engine.SendResult(ctx, req.ID, result)
			}
			if err != nil {
				select {
				case serverErrors <- err:
				default:
				}
				_ = engine.SendError(ctx, req.ID, err.Error())
				return
			}
		}
	}()
	t.Cleanup(func() { cancel(); _ = client.Close(); _ = engine.Close(); <-serverDone })
	r := newRIBManager(client)
	r.setupRemoteRIB(ctx)
	pollStopped := make(chan struct{})
	go func() { defer close(pollStopped); r.runAIGPSelection(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-pollStopped
		for _, routes := range r.bgpPeers {
			routes.Release()
		}
	})
	receivedMetric := uint64(10)
	for i, peer := range []string{"192.0.2.1", "192.0.2.2"} {
		attrs := aigpSelectionAttrs([4]byte{198, 51, 100, byte(i + 1)}, &receivedMetric, 100, 1)
		encoded := fmt.Sprintf(`{"type":"bgp","bgp":{"peer-owner":%d,"message":{"type":"update","id":%d},"peer":{"address":%q,"remote":{"address":%q,"as":65001},"local":{"as":65000}},"raw":{"attributes":%q,"nlri":{"ipv4/unicast":"180a1400"}},"update":{"nlri":{"ipv4/unicast":[{"action":"add","next-hop":"198.51.100.%d","nlri":["10.20.0.0/24"]}]}}}}`, i+1, i+1, peer, peer, hex.EncodeToString(attrs), i+1)
		event, err := parseEvent([]byte(encoded))
		require.NoError(t, err)
		r.dispatch(event)
	}
	awaitPath := func(nextHop string) {
		t.Helper()
		select {
		case entry := <-installed:
			require.Equal(t, "10.20.0.0/24", entry.Prefix)
			require.Equal(t, nextHop, entry.NextHop)
			require.True(t, entry.AIGPPresent)
			require.Equal(t, uint64(10), entry.AIGP, "recursive consumers need received AIGP, not accumulated selection cost")
		case err := <-serverErrors:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("remote metric change did not publish a selected path")
		}
	}
	awaitPath("198.51.100.1")
	metric("198.51.100.1", 30)
	awaitPath("198.51.100.2")
}

// VALIDATES: ending bgp-rib's plugin run context unblocks an in-flight forked
// route-install Sink.Flush without waiting for transport teardown (AC-7).
// PREVENTS: forked bgp-rib hanging on stop while waiting for an unanswered
// route-install RPC.
func TestRemoteSinkStopsWithPluginContext(t *testing.T) {
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))

	runCtx, cancelRun := context.WithCancel(context.Background())
	installSeen := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		for req := range engine.Requests() {
			if req.Method == rpc.MethodRouteInstall {
				// Leave the RPC unanswered so Sink.Flush blocks until runCtx ends.
				close(installSeen)
				return
			}
		}
	}()

	r := newRIBManager(client)
	r.setupRemoteRIB(runCtx)

	t.Cleanup(func() {
		cancelRun()
		_ = client.Close()
		_ = engine.Close()
		<-serverDone
	})

	flushDone := make(chan struct{})
	go func() {
		defer close(flushDone)
		r.insertLocRIB(family.IPv4Unicast, netip.MustParsePrefix("10.20.0.0/24"), locrib.Path{
			Source:   bgpProtocolID,
			Instance: bgpLocRIBInstance,
			NextHop:  netip.MustParseAddr("198.51.100.1"),
			IsBGP:    true,
		}, nil)
	}()

	select {
	case <-installSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("forked bgp-rib never sent route-install RPC")
	}

	cancelRun()

	select {
	case <-flushDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Sink.Flush did not return after bgp-rib's run context was canceled")
	}
}

// VALIDATES: ending bgp-rib's plugin run context unblocks an in-flight
// RIBManager.igpDistance lookup promptly, returns an unresolved distance,
// records the lookup failure once, and leaves cached distances readable (AC-8).
// PREVENTS: forked bgp-rib stalling up to nextHopMetricTimeout (5s) on shutdown
// while waiting for an unanswered route-metrics RPC.
func TestIGPDistanceStopsWithPluginContext(t *testing.T) {
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))

	runCtx, cancelRun := context.WithCancel(context.Background())
	metricsSeen := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		for req := range engine.Requests() {
			if req.Method == rpc.MethodRouteMetrics {
				// Leave the lookup unanswered so igpDistance blocks on its context.
				close(metricsSeen)
				return
			}
		}
	}()

	r := newRIBManager(client)
	r.setupRemoteRIB(runCtx)
	cachedAddr := netip.MustParseAddr("198.51.100.2")
	r.forkRIB.costs[cachedAddr] = igpcost.Distance{Cost: 7, Resolved: true}

	t.Cleanup(func() {
		cancelRun()
		_ = client.Close()
		_ = engine.Close()
		<-serverDone
	})

	resultCh := make(chan igpcost.Distance, 1)
	go func() {
		resultCh <- r.igpDistance(netip.MustParseAddr("198.51.100.9"))
	}()

	select {
	case <-metricsSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("RIBManager.igpDistance never sent route-metrics RPC")
	}

	cancelRun()

	select {
	case got := <-resultCh:
		require.False(t, got.Resolved, "canceled lookup must return unresolved distance")
	case <-time.After(2 * time.Second):
		t.Fatal("RIBManager.igpDistance did not unblock when bgp-rib's run context ended")
	}
	require.True(t, r.forkRIB.metricFailureActive(), "canceled lookup must record failure state")
	// Cached entry continues to be served without issuing an engine RPC.
	cached := r.igpDistance(cachedAddr)
	require.True(t, cached.Resolved)
	require.Equal(t, uint64(7), cached.Cost)
}

// VALIDATES: ending bgp-rib's plugin run context unblocks an in-flight
// remoteRIB.prospectiveDistance lookup promptly, returns an unresolved
// distance, and records the lookup failure (AC-8).
// PREVENTS: forked bgp-rib stalling up to nextHopMetricTimeout (5s) on shutdown
// while waiting for an unanswered prospective route-metrics RPC.
func TestProspectiveDistanceStopsWithPluginContext(t *testing.T) {
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))

	runCtx, cancelRun := context.WithCancel(context.Background())
	metricsSeen := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		for req := range engine.Requests() {
			if req.Method == rpc.MethodRouteMetrics {
				// Leave the prospective lookup unanswered until runCtx ends.
				close(metricsSeen)
				return
			}
		}
	}()

	r := newRIBManager(client)
	r.setupRemoteRIB(runCtx)

	t.Cleanup(func() {
		cancelRun()
		_ = client.Close()
		_ = engine.Close()
		<-serverDone
	})

	path := locrib.Path{
		Source:   bgpProtocolID,
		Instance: bgpLocRIBInstance,
		NextHop:  netip.MustParseAddr("198.51.100.9"),
		IsBGP:    true,
	}
	resultCh := make(chan igpcost.Distance, 1)
	go func() {
		resultCh <- r.forkRIB.prospectiveDistance(family.IPv4Unicast, netip.MustParsePrefix("10.30.0.0/24"), path)
	}()

	select {
	case <-metricsSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("remoteRIB.prospectiveDistance never sent route-metrics RPC")
	}

	cancelRun()

	select {
	case got := <-resultCh:
		require.False(t, got.Resolved, "canceled prospective lookup must return unresolved distance")
	case <-time.After(2 * time.Second):
		t.Fatal("remoteRIB.prospectiveDistance did not unblock when bgp-rib's run context ended")
	}
	require.True(t, r.forkRIB.metricFailureActive(), "canceled prospective lookup must record failure state")
}
