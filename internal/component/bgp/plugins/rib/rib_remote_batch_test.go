// Design: docs/architecture/forked-route-install.md -- one event sends its routes together
// Related: rib_remote_batch.go -- the batch these tests drive
// Related: rib_remote_test.go -- the same transport over a socket

package rib

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// forkedTableRoutes is the size of the table that receiveForkedTable delivers.
const forkedTableRoutes = 700

// forkedBatchFewRequests is what the tests accept as "few" for forkedTableRoutes routes.
const forkedBatchFewRequests = 4

// countingEngine is the engine side of a forked bgp-rib: it holds the routes it
// was sent, and counts the requests that carried them. It takes the installs as
// a routeinstall.Client, and the next-hop questions through answerMetrics.
//
// It keeps the last installed path of a prefix. Like the engine, it removes a path
// only under the instance that installed it.
type countingEngine struct {
	mu       sync.Mutex
	routes   map[string]rpc.RouteInstallEntry
	installs int
	removes  int
	metrics  int
	// answer, when set, answers one next-hop question from the routes held.
	answer func(routes map[string]rpc.RouteInstallEntry) rpc.RouteMetric
}

func (e *countingEngine) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.installs++
	for i := range routes {
		e.routes[routes[i].Prefix] = routes[i]
	}
	return uint32(len(routes)), nil
}

func (e *countingEngine) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.removes++
	for i := range routes {
		if held, found := e.routes[routes[i].Prefix]; found && held.Instance == routes[i].Instance {
			delete(e.routes, routes[i].Prefix)
		}
	}
	return uint32(len(routes)), nil
}

func (e *countingEngine) Close() error { return nil }

func (e *countingEngine) answerMetrics(_ context.Context, method string, body json.RawMessage) (json.RawMessage, error) {
	if method != rpc.MethodRouteMetrics {
		return nil, errors.New("unexpected engine RPC method: " + method)
	}
	var input rpc.RouteMetricsInput
	if err := json.Unmarshal(body, &input); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.metrics++
	out := rpc.RouteMetricsOutput{Revision: 1}
	for range input.Addresses {
		answer := rpc.RouteMetric{Resolved: true, Cost: 10}
		if e.answer != nil {
			answer = e.answer(e.routes)
		}
		out.Distances = append(out.Distances, answer)
	}
	return json.Marshal(out)
}

func (e *countingEngine) holds(prefix string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, held := e.routes[prefix]
	return held
}

func (e *countingEngine) counts() (routes, installs, metrics int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.routes), e.installs, e.metrics
}

func (e *countingEngine) removeCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.removes
}

// newCountingEngine returns an engine and a plugin connection that asks it about
// next hops.
func newCountingEngine(t *testing.T) (*countingEngine, *sdk.Plugin) {
	t.Helper()
	engine := &countingEngine{routes: make(map[string]rpc.RouteInstallEntry)}
	clientSide, engineSide := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDeliverEvents(func([]string) error { return nil })
	bridge.SetDispatchRPC(engine.answerMetrics)
	bridge.SetReady()
	client := sdk.NewWithConn("bgp-rib", rpc.NewBridgedConn(clientSide, bridge))
	t.Cleanup(func() {
		require.NoError(t, client.Close())
		require.NoError(t, engineSide.Close())
	})
	return engine, client
}

func newCountedForkedRIB(t *testing.T) (*RIBManager, *countingEngine) {
	t.Helper()
	engine, client := newCountingEngine(t)
	r := newRIBManager(client)
	r.setupRemoteRIB(t.Context())
	r.forkRIB.sink = routeinstall.New(t.Context(), engine)
	t.Cleanup(func() {
		for _, routes := range r.bgpPeers {
			routes.Release()
		}
	})
	return r, engine
}

// captureForkedBus gives the test the bus of a forked bgp-rib for its duration.
func captureForkedBus(t *testing.T, onEmit func(eventType string, payload any)) {
	t.Helper()
	previous := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	SetEventBus(&replayHookBus{onEmit: func(_, eventType string, payload any) error {
		onEmit(eventType, payload)
		return nil
	}})
}

func forkedBatchPrefix(i int) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i / 250), byte(i % 250), 0}), 24)
}

// receiveForkedTable delivers one UPDATE that announces forkedTableRoutes prefixes, in the
// JSON form a forked bgp-rib receives.
func receiveForkedTable(t *testing.T, r *RIBManager) {
	t.Helper()
	attrs := aigpSelectionAttrs([4]byte{198, 51, 100, 1}, nil, 100, 1)
	var wire []byte
	texts := make([]string, 0, forkedTableRoutes)
	for i := range forkedTableRoutes {
		prefix := forkedBatchPrefix(i)
		wire = append(wire, encodeForkedIPv4Prefix(prefix)...)
		texts = append(texts, `"`+prefix.String()+`"`)
	}
	event, err := parseEvent(fmt.Appendf(nil,
		`{"type":"bgp","bgp":{"peer-owner":1,"message":{"type":"update","id":1},"peer":{"address":"192.0.2.1","remote":{"address":"192.0.2.1","as":65001},"local":{"as":65000}},"raw":{"attributes":%q,"nlri":{"ipv4/unicast":%q}},"update":{"nlri":{"ipv4/unicast":[{"action":"add","next-hop":"198.51.100.1","nlri":[%s]}]}}}}`,
		hex.EncodeToString(attrs), hex.EncodeToString(wire), strings.Join(texts, ",")))
	require.NoError(t, err)
	r.dispatch(event)
}

// VALIDATES: a forked bgp-rib sends the routes of one received UPDATE in a few
// requests, and asks the engine once about the next hop they share.
// PREVENTS: a request per prefix inside the event handler, which passes the
// delivery limit of the engine with some thousand routes and fails the plugin's
// delivery for good.
func TestForkedUpdateInstallsItsRoutesTogether(t *testing.T) {
	r, engine := newCountedForkedRIB(t)
	events := 0
	captureForkedBus(t, func(eventType string, _ any) {
		if eventType == ribevents.EventBestChange {
			events++
		}
	})
	receiveForkedTable(t, r)

	routes, installs, metrics := engine.counts()
	require.Equal(t, forkedTableRoutes, routes, "every selected route must be in the engine when the handler returns")
	require.LessOrEqual(t, installs, forkedBatchFewRequests, "route-install requests for one UPDATE")
	require.LessOrEqual(t, metrics, forkedBatchFewRequests, "route-metrics requests for one shared next hop")
	require.Positive(t, events, "the UPDATE must be announced on the bus")
	require.LessOrEqual(t, events, forkedBatchFewRequests, "best-change events for one UPDATE")
}

// VALIDATES: the release of a deferred family sends the table in a few requests,
// and the family is reported complete only when the engine holds all of it.
// PREVENTS: the request per prefix in the handler of the last End-of-RIB.
func TestForkedDeferredFamilyInstallsItsRoutesTogether(t *testing.T) {
	r, engine := newCountedForkedRIB(t)
	completions := 0
	captureForkedBus(t, func(eventType string, _ any) {
		if eventType != ribevents.EventFamilySelectionComplete {
			return
		}
		completions++
		routes, _, _ := engine.counts()
		require.Equal(t, forkedTableRoutes, routes, "family complete before the engine holds the table")
	})
	require.True(t, r.selectionDefer.arm(clock.RealClock{}, 30*time.Second,
		[]netip.Addr{netip.MustParseAddr("192.0.2.1")}, r.reselectDeferredFamily, func() {}))
	t.Cleanup(r.selectionDefer.stop)
	receiveForkedTable(t, r)
	routes, _, _ := engine.counts()
	require.Zero(t, routes, "a deferred family selects nothing")

	r.selectionDefer.releaseAll()

	routes, installs, metrics := engine.counts()
	require.Equal(t, forkedTableRoutes, routes)
	require.LessOrEqual(t, installs, forkedBatchFewRequests, "route-install requests for one release")
	require.LessOrEqual(t, metrics, forkedBatchFewRequests, "route-metrics requests for one release")
	require.Equal(t, 1, completions, "the release must be announced once")
}

// VALIDATES: the last operation on a prefix decides, whichever order one event
// installs and removes it in.
// PREVENTS: a route left behind, or lost, because a batch sends its installs
// before its removes.
func TestForkedBatchKeepsTheLastOperationOfAPrefix(t *testing.T) {
	prefix := netip.MustParsePrefix("10.20.0.0/24")
	path := locrib.Path{Source: bgpProtocolID, NextHop: netip.MustParseAddr("198.51.100.1"), IsBGP: true}
	install := func(r *RIBManager) { r.insertLocRIB(family.IPv4Unicast, prefix, path, nil) }
	remove := func(r *RIBManager) { r.removeLocRIB(family.IPv4Unicast, prefix) }
	for _, tc := range []struct {
		name      string
		installed bool // Before the batch.
		ops       []func(*RIBManager)
		held      bool
	}{
		{name: "install then remove", ops: []func(*RIBManager){install, remove}},
		{name: "remove then install", ops: []func(*RIBManager){remove, install}, held: true},
		{name: "installed before, removed and installed", installed: true, ops: []func(*RIBManager){remove, install}, held: true},
		{name: "installed before, removed", installed: true, ops: []func(*RIBManager){remove}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, engine := newCountedForkedRIB(t)
			if tc.installed {
				install(r)
				require.True(t, engine.holds(prefix.String()), "outside a batch the route leaves at once")
			}
			batch := r.beginForkedBatch()
			for _, op := range tc.ops {
				op(r)
			}
			batch.end()
			require.Equal(t, tc.held, engine.holds(prefix.String()))
		})
	}
}

// VALIDATES: a best-change event leaves only when the engine holds the route it
// names.
// PREVENTS: a consumer of the event that reads the engine before the install.
func TestForkedBestChangeFollowsItsInstall(t *testing.T) {
	r, engine := newCountedForkedRIB(t)
	named := make(map[string]struct{})
	captureForkedBus(t, func(_ string, payload any) {
		batch, ok := payload.(*bestChangeBatch)
		if !ok {
			return
		}
		for i := range batch.Changes {
			prefix := batch.Changes[i].Prefix.String()
			named[prefix] = struct{}{}
			require.True(t, engine.holds(prefix), "best-change for %s before its install", prefix)
		}
	})
	receiveForkedTable(t, r)
	require.Len(t, named, forkedTableRoutes, "every route must be announced on the bus")
}

// VALIDATES: a next-hop question sees the routes its own batch still holds back,
// also when the next hop was answered before.
// PREVENTS: RFC 4271 Section 9.1.2 admission judged on a routing table that
// lacks a route the same event selected.
func TestForkedNextHopLookupSeesTheRoutesOfItsBatch(t *testing.T) {
	covering := netip.MustParsePrefix("198.51.100.0/24")
	r, engine := newCountedForkedRIB(t)
	engine.answer = func(routes map[string]rpc.RouteInstallEntry) rpc.RouteMetric {
		if _, held := routes[covering.String()]; held {
			return rpc.RouteMetric{Resolved: true, Cost: 2, Recursive: true}
		}
		return rpc.RouteMetric{Resolved: true, Cost: 1}
	}
	offer := locrib.Path{Source: bgpProtocolID, Instance: bgpLocRIBInstance,
		NextHop: netip.MustParseAddr("198.51.100.1"), IsBGP: true}
	ask := func(prefix string) uint64 {
		return r.forkRIB.prospectiveDistance(family.IPv4Unicast, netip.MustParsePrefix(prefix), offer).Cost
	}
	require.Equal(t, uint64(1), ask("10.1.0.0/24"))
	require.Equal(t, uint64(1), ask("10.2.0.0/24"))
	_, _, metrics := engine.counts()
	require.Equal(t, 1, metrics, "a next hop with a direct answer is asked for once")

	batch := r.beginForkedBatch()
	defer batch.end()
	r.insertLocRIB(family.IPv4Unicast, covering, locrib.Path{
		Source: bgpProtocolID, NextHop: netip.MustParseAddr("203.0.113.1"), IsBGP: true,
	}, nil)
	require.False(t, engine.holds(covering.String()), "the batch must hold the route back")
	require.Equal(t, uint64(2), ask("10.3.0.0/24"))
}

// VALIDATES: the prefix a route is offered for still counts when it covers the
// next hop, whatever was answered for another prefix.
// PREVENTS: a shared answer that hides a route capturing its own next hop.
func TestForkedNextHopAnswerIsNotSharedWithACoveringPrefix(t *testing.T) {
	r, engine := newCountedForkedRIB(t)
	offer := locrib.Path{Source: bgpProtocolID, Instance: bgpLocRIBInstance,
		NextHop: netip.MustParseAddr("198.51.100.1"), IsBGP: true}
	for i, prefix := range []string{"10.1.0.0/24", "198.51.100.0/24", "0.0.0.0/0"} {
		r.forkRIB.prospectiveDistance(family.IPv4Unicast, netip.MustParsePrefix(prefix), offer)
		_, _, metrics := engine.counts()
		require.Equal(t, i+1, metrics, "%s must have its own answer", prefix)
	}
}
