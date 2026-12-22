// Design: docs/architecture/rib/unified-locrib.md -- kernel route redistribution
// Related: events/events.go -- typed EventBus handle for route-change

package kernel

import (
	"context"
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
	kernelevents "github.com/ze-software/ze/internal/plugins/kernel/events"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	rtprotKernel   = 2
	rtprotRedirect = 1
)

type routeObserver struct {
	bus ze.EventBus

	// mu orders everything the importer publishes: a route change, a replay and
	// the final withdraw each hold it from their change of announced until their
	// last emit returns, so subscribers see them in the order announced changed.
	// The bus calls engine subscribers inside Emit, so a subscriber MUST NOT
	// call back into the importer on the same goroutine.
	mu sync.Mutex
	// announced holds the main-table routes announced and not yet withdrawn.
	announced map[netip.Prefix]announcedRoute
	// stopped is set by withdrawAll. A route event that arrives after it is
	// dropped, because nothing would withdraw its announcement.
	stopped bool
}

// announcedRoute is what the importer last announced for a prefix, and what a
// replay states again.
type announcedRoute struct {
	nextHop netip.Addr
	metric  uint32
}

func newRouteObserver(bus ze.EventBus) *routeObserver {
	return &routeObserver{
		bus:       bus,
		announced: make(map[netip.Prefix]announcedRoute),
	}
}

// handleRouteEvent announces the main-table routes other programs install. The
// watcher delivers its first listing of the existing routes and every later
// change through here, so the filters below cover both.
func (o *routeObserver) handleRouteEvent(ev routewatch.RouteEvent) {
	// announced is keyed by prefix alone and a batch carries no table, so a
	// route of another table would be announced as a main-table route, and its
	// removal would withdraw the main-table one.
	if ev.TableID != networkinstance.DefaultTableID {
		return
	}
	if rtproto.IsZe(ev.Protocol) {
		return
	}
	if ev.Protocol == rtprotKernel || ev.Protocol == rtprotRedirect {
		return
	}

	route := announcedRoute{nextHop: ev.NextHop, metric: ev.Metric}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopped {
		return
	}
	switch ev.Action {
	case routewatch.ActionAdd:
		o.announced[ev.Prefix] = route
		o.emit(redistevents.ActionAdd, ev.Prefix, route, 0)
	case routewatch.ActionRemove:
		delete(o.announced, ev.Prefix)
		o.emit(redistevents.ActionRemove, ev.Prefix, route, 0)
	default:
		panic("BUG: invalid normalized kernel route action")
	}
}

// emit publishes one route. replayID is zero for a route change, and the token
// of the request for a replay. The caller MUST hold mu.
func (o *routeObserver) emit(action redistevents.RouteAction, prefix netip.Prefix, route announcedRoute, replayID uint64) {
	if o.bus == nil {
		return
	}
	var fam family.Family
	if prefix.Addr().Is4() {
		fam = family.IPv4Unicast
	} else {
		fam = family.IPv6Unicast
	}
	b := redistevents.AcquireBatch()
	defer redistevents.ReleaseBatch(b)
	b.Protocol = kernelevents.ProtocolID
	b.AFI = uint16(fam.AFI)
	b.SAFI = uint8(fam.SAFI)
	b.ReplayID = replayID
	b.Entries = append(b.Entries, redistevents.RouteChangeEntry{
		// The routewatch projection owns one aggregate per prefix.
		SourceInstance: 0,
		Action:         action,
		Prefix:         prefix,
		NextHop:        route.nextHop,
		Metric:         route.metric,
	})
	if _, err := kernelevents.RouteChange.Emit(o.bus, b); err != nil {
		logger().Warn("kernel: route-change emit failed", "error", err)
	}
}

// subscribeReplay answers the replay requests the redistribute orchestrator
// sends for a consumer or a BGP peer that arrived after the routes were
// announced. The caller MUST call the returned function before withdrawAll. A
// nil bus subscribes nothing.
func (o *routeObserver) subscribeReplay() (unsubscribe func()) {
	if o.bus == nil {
		return func() {}
	}
	return redistevents.ReplayRequestEvent.Subscribe(o.bus, func(r *redistevents.ReplayRequest) {
		o.reemitAll(r.ReplayID)
	})
}

// reemitAll announces every route in announced again, tagged with replayID, the
// token of the request it answers. It holds mu across the emits: released
// between reading a route and emitting it, a removal of that route could reach
// the consumer first, and the replay would then revive it. A zero replayID is a
// no-op, because zero marks a route change.
func (o *routeObserver) reemitAll(replayID uint64) {
	if replayID == 0 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for prefix, route := range o.announced {
		o.emit(redistevents.ActionAdd, prefix, route, replayID)
	}
}

// withdrawAll withdraws every announced route and stops the importer: a route
// event or a replay request still under way when it runs announces nothing
// after it.
func (o *routeObserver) withdrawAll() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stopped = true
	for prefix := range o.announced {
		o.emit(redistevents.ActionRemove, prefix, announcedRoute{}, 0)
	}
	clear(o.announced)
}

func (o *routeObserver) run(ctx context.Context) {
	w := routewatch.Global()

	// Before the first route is announced, so that a request which arrives in
	// between is not missed.
	unsubscribeReplay := o.subscribeReplay()
	unreg := w.Register(o.handleRouteEvent)

	w.Start(func(err error) {
		logger().Warn("routewatch: error", "error", err)
	})

	logger().Info("kernel: route observer started")

	<-ctx.Done()

	unreg()
	unsubscribeReplay()
	o.withdrawAll()

	logger().Info("kernel: route observer stopped")
}
