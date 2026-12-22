// Design: docs/architecture/rib/unified-locrib.md -- kernel route redistribution
// Related: kernel.go -- subscribeReplay, reemitAll, withdrawAll
// Related: main_table_test.go -- the table filter on the incremental path
// Related: follow_test.go -- fakeKernel

package kernel

import (
	"context"
	"math"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	replayToken      uint64 = 77
	subscribeTimeout        = 5 * time.Second
	replayKey               = redistevents.ReplayNamespace + ":" + redistevents.ReplayRequestEventType
)

var (
	replayPrefixA     = netip.MustParsePrefix("192.0.2.0/24")
	replayPrefixB     = netip.MustParsePrefix("198.51.100.0/24")
	replayPrefixV6    = netip.MustParsePrefix("2001:db8:1::/48")
	replayPrefixOther = netip.MustParsePrefix("203.0.113.0/24")
)

// announcement is one route entry as a subscriber received it.
type announcement struct {
	replayID uint64
	action   redistevents.RouteAction
	prefix   netip.Prefix
	nextHop  netip.Addr
	metric   uint32
}

// replayedRoute is what a replay states about one prefix.
type replayedRoute struct {
	nextHop netip.Addr
	metric  uint32
}

// replayBus dispatches synchronously as the engine bus does, honors
// unsubscribe, and keeps the announcements of the test prefixes in order. An
// importer on a real kernel can announce other routes too, so every other prefix
// is left out.
type replayBus struct {
	// onAnnounce, when set, runs for each announcement of a test prefix before
	// it is recorded. It MUST be set before the importer starts.
	onAnnounce func(announcement)
	// subscribed is closed by the first replay-request subscription.
	subscribed     chan struct{}
	subscribedOnce sync.Once

	mu            sync.Mutex
	nextID        int
	subs          map[string]map[int]func(any)
	announcements []announcement
}

var _ ze.EventBus = (*replayBus)(nil)

func newReplayBus() *replayBus {
	return &replayBus{
		subscribed: make(chan struct{}),
		subs:       make(map[string]map[int]func(any)),
	}
}

func (b *replayBus) Emit(namespace, eventType string, payload any) (int, error) {
	if batch, ok := payload.(*redistevents.RouteChangeBatch); ok {
		for i := range batch.Entries {
			b.announce(announcement{
				replayID: batch.ReplayID,
				action:   batch.Entries[i].Action,
				prefix:   batch.Entries[i].Prefix,
				nextHop:  batch.Entries[i].NextHop,
				metric:   batch.Entries[i].Metric,
			})
		}
	}
	b.mu.Lock()
	handlers := make([]func(any), 0, len(b.subs[namespace+":"+eventType]))
	for _, handler := range b.subs[namespace+":"+eventType] {
		handlers = append(handlers, handler)
	}
	b.mu.Unlock()
	for _, handler := range handlers {
		handler(payload)
	}
	return 0, nil
}

func (b *replayBus) announce(a announcement) {
	switch a.prefix {
	case replayPrefixA, replayPrefixB, replayPrefixV6, replayPrefixOther:
	default:
		return
	}
	if b.onAnnounce != nil {
		b.onAnnounce(a)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.announcements = append(b.announcements, a)
}

func (b *replayBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	key := namespace + ":" + eventType
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	id := b.nextID
	if b.subs[key] == nil {
		b.subs[key] = make(map[int]func(any))
	}
	b.subs[key][id] = handler
	if key == replayKey {
		b.subscribedOnce.Do(func() { close(b.subscribed) })
	}
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.subs[key], id)
	}
}

func (b *replayBus) replaySubscribers() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs[replayKey])
}

func (b *replayBus) recorded() []announcement {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]announcement(nil), b.announcements...)
}

// replayed answers the routes the replay carrying token stated.
func (b *replayBus) replayed(t *testing.T, token uint64) map[netip.Prefix]replayedRoute {
	t.Helper()
	routes := make(map[netip.Prefix]replayedRoute)
	for _, a := range b.recorded() {
		if a.replayID != token {
			continue
		}
		require.Equal(t, redistevents.ActionAdd, a.action, "a replay states the routes held now")
		require.NotContains(t, routes, a.prefix, "one replay states a prefix once")
		routes[a.prefix] = replayedRoute{nextHop: a.nextHop, metric: a.metric}
	}
	return routes
}

// held answers whether a consumer that applied every announcement in order
// ends up holding prefix.
func (b *replayBus) held(prefix netip.Prefix) bool {
	holds := false
	for _, a := range b.recorded() {
		if a.prefix == prefix {
			holds = a.action == redistevents.ActionAdd
		}
	}
	return holds
}

// startImporter runs the importer, as runImporter does, beside a fake kernel that
// refuses to open its main table. The routes a test gives the importer are then
// all it holds, and no read of a table without them drops them.
func startImporter(t *testing.T, bus *replayBus, importer *routeObserver) (stop func()) {
	t.Helper()
	importer.open = (&fakeKernel{refuse: math.MaxInt}).open
	return runImporter(t, bus, importer)
}

// runImporter runs the importer as the plugin does and returns once it
// listens for replay requests. The returned stop ends it and joins it.
func runImporter(t *testing.T, bus *replayBus, importer *routeObserver) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		importer.run(ctx)
	}()
	stop = func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	select {
	case <-bus.subscribed:
	case <-time.After(subscribeTimeout):
		t.Fatal("the running importer did not subscribe to the replay request")
	}
	return stop
}

func requestReplay(t *testing.T, bus *replayBus, token uint64) {
	t.Helper()
	_, err := redistevents.ReplayRequestEvent.Emit(bus, &redistevents.ReplayRequest{ReplayID: token})
	require.NoError(t, err)
}

func mainTableAdd(prefix netip.Prefix, nextHop string, metric uint32) routewatch.RouteEvent {
	return routewatch.RouteEvent{
		Prefix:   prefix,
		NextHop:  netip.MustParseAddr(nextHop),
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Metric:   metric,
		Action:   routewatch.ActionAdd,
	}
}

func removalOf(ev routewatch.RouteEvent) routewatch.RouteEvent {
	ev.Action = routewatch.ActionRemove
	return ev
}

// TestKernelImporterReplaysCurrentRoutes announces an IPv4 and an IPv6 route,
// then requests a replay as the orchestrator does for a late consumer or peer.
//
// VALIDATES: the running importer re-announces every route it holds, each with
// its next hop, its metric and the token of the request.
// PREVENTS: a consumer that registers late never learning the kernel routes.
func TestKernelImporterReplaysCurrentRoutes(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	startImporter(t, bus, importer)
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))
	importer.handleRouteEvent(mainTableAdd(replayPrefixV6, "2001:db8::1", 1024))
	require.Len(t, bus.replayed(t, 0), 2, "an ordinary announcement carries no token")

	requestReplay(t, bus, replayToken)

	require.Equal(t, map[netip.Prefix]replayedRoute{
		replayPrefixA:  {nextHop: netip.MustParseAddr("192.0.2.1"), metric: 100},
		replayPrefixV6: {nextHop: netip.MustParseAddr("2001:db8::1"), metric: 1024},
	}, bus.replayed(t, replayToken))
}

// TestKernelReplayOmitsRemovedRoute removes one of two announced routes before
// the replay request.
//
// VALIDATES: the replay holds the remaining route and not the removed one.
// PREVENTS: a replay reviving a route the kernel no longer has.
func TestKernelReplayOmitsRemovedRoute(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	startImporter(t, bus, importer)
	removed := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	importer.handleRouteEvent(removed)
	importer.handleRouteEvent(mainTableAdd(replayPrefixB, "192.0.2.2", 200))
	importer.handleRouteEvent(removalOf(removed))

	requestReplay(t, bus, replayToken)

	require.Equal(t, map[netip.Prefix]replayedRoute{
		replayPrefixB: {nextHop: netip.MustParseAddr("192.0.2.2"), metric: 200},
	}, bus.replayed(t, replayToken))
}

// TestKernelReplayCarriesChangedNextHop announces one prefix twice, the second
// time through another gateway and at another metric.
//
// VALIDATES: the replay states the prefix once, with the values announced last.
// PREVENTS: a late consumer receiving a next hop the route no longer uses.
func TestKernelReplayCarriesChangedNextHop(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	startImporter(t, bus, importer)
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.9", 50))

	requestReplay(t, bus, replayToken)

	require.Equal(t, map[netip.Prefix]replayedRoute{
		replayPrefixA: {nextHop: netip.MustParseAddr("192.0.2.9"), metric: 50},
	}, bus.replayed(t, replayToken))
}

// TestKernelReplayExcludesOtherTables holds one prefix in the main table and in
// table 1001, and a second prefix in table 1001 alone.
//
// VALIDATES: the replay holds the main-table route with its own next hop, and
// nothing of table 1001.
// PREVENTS: a replay announcing another table's route as a main-table route.
func TestKernelReplayExcludesOtherTables(t *testing.T) {
	const instanceTable uint32 = 1001
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	startImporter(t, bus, importer)
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))
	samePrefix := mainTableAdd(replayPrefixA, "192.0.2.66", 1)
	samePrefix.TableID = instanceTable
	importer.handleRouteEvent(samePrefix)
	otherPrefix := mainTableAdd(replayPrefixOther, "192.0.2.66", 1)
	otherPrefix.TableID = instanceTable
	importer.handleRouteEvent(otherPrefix)

	requestReplay(t, bus, replayToken)

	require.Equal(t, map[netip.Prefix]replayedRoute{
		replayPrefixA: {nextHop: netip.MustParseAddr("192.0.2.1"), metric: 100},
	}, bus.replayed(t, replayToken))
}

// TestKernelReplayIgnoresZeroToken requests a replay with token zero, which
// marks an ordinary announcement, and then one with a real token.
//
// VALIDATES: the zero request is not answered, and the importer still answers
// the next one.
// PREVENTS: a replay that reaches every consumer as an ordinary announcement.
func TestKernelReplayIgnoresZeroToken(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	startImporter(t, bus, importer)
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))

	requestReplay(t, bus, 0)
	require.Len(t, bus.recorded(), 1, "only the ordinary announcement")

	requestReplay(t, bus, replayToken)
	require.Len(t, bus.replayed(t, replayToken), 1)
}

// TestKernelRemovalDuringReplayEndsWithdrawn removes a route at the moment its
// replay reaches the bus, before a consumer has it. When the importer's lock is
// free there, the removal runs to its end first, which is the order that would
// revive the route. Otherwise the removal waits for the replay on its own
// goroutine.
//
// VALIDATES: the removal follows the replay, so a consumer that applies both in
// order ends without the route.
// PREVENTS: a replay reviving a kernel route removed while it was under way.
func TestKernelRemovalDuringReplayEndsWithdrawn(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	removed := make(chan struct{})
	remove := func() {
		defer close(removed)
		importer.handleRouteEvent(removalOf(route))
	}
	bus.onAnnounce = func(a announcement) {
		if a.replayID != replayToken {
			return
		}
		if importer.mu.TryLock() {
			importer.mu.Unlock()
			remove()
			return
		}
		go remove()
	}
	startImporter(t, bus, importer)
	importer.handleRouteEvent(route)

	requestReplay(t, bus, replayToken)

	require.Len(t, bus.replayed(t, replayToken), 1, "the route was held when the replay began")
	<-removed
	require.False(t, bus.held(replayPrefixA), "the removal must follow the replay")
}

// TestKernelStopDuringAnnouncementEndsWithdrawn stops the importer at the
// moment an ordinary announcement reaches the bus, with the interleaving of
// TestKernelRemovalDuringReplayEndsWithdrawn.
//
// VALIDATES: the final withdraw follows an announcement already under way.
// PREVENTS: a consumer keeping a route announced by a stopped importer.
func TestKernelStopDuringAnnouncementEndsWithdrawn(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	withdrawn := make(chan struct{})
	withdraw := func() {
		defer close(withdrawn)
		importer.withdrawAll()
	}
	bus.onAnnounce = func(a announcement) {
		if a.action != redistevents.ActionAdd {
			return
		}
		if importer.mu.TryLock() {
			importer.mu.Unlock()
			withdraw()
			return
		}
		go withdraw()
	}

	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))

	<-withdrawn
	require.Len(t, bus.recorded(), 2, "one announcement and its withdrawal")
	require.False(t, bus.held(replayPrefixA), "the final withdraw must follow the announcement")
}

// TestKernelStoppedImporterAnnouncesNothing delivers a route event after the
// final withdraw.
//
// VALIDATES: the late event is not announced.
// PREVENTS: an announcement nobody is left to withdraw.
func TestKernelStoppedImporterAnnouncesNothing(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))
	importer.withdrawAll()

	importer.handleRouteEvent(mainTableAdd(replayPrefixB, "192.0.2.2", 200))

	require.Len(t, bus.recorded(), 2, "the announcement and its withdrawal, nothing after them")
	require.False(t, bus.held(replayPrefixA))
	require.False(t, bus.held(replayPrefixB))
}

// TestKernelStopEndsReplayBeforeWithdraw stops a running importer that holds a
// route, counting the replay subscriptions left when the withdrawal goes out.
//
// VALIDATES: the importer unsubscribes, then withdraws, and answers no later
// request.
// PREVENTS: a stopped importer still answering replay requests.
func TestKernelStopEndsReplayBeforeWithdraw(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	subscribersAtWithdraw := -1
	bus.onAnnounce = func(a announcement) {
		if a.action == redistevents.ActionRemove {
			subscribersAtWithdraw = bus.replaySubscribers()
		}
	}
	stop := startImporter(t, bus, importer)
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))

	stop()

	require.False(t, bus.held(replayPrefixA), "the stop withdraws the route")
	require.Zero(t, subscribersAtWithdraw, "the subscription ends before the final withdraw")
	requestReplay(t, bus, replayToken)
	require.Empty(t, bus.replayed(t, replayToken))
}
