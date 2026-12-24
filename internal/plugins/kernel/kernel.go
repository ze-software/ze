// Design: docs/architecture/rib/unified-locrib.md -- kernel route redistribution
// Detail: held.go -- the kernel routes held for a prefix and the preferred one
// Detail: follow.go -- the reads and events that keep them true to the kernel
// Detail: doctor.go -- the faults it reports to the operator
// Related: events/events.go -- typed EventBus handle for route-change

package kernel

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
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
	// routes holds every main-table route the kernel has for a prefix and the
	// importer may announce. announced follows it through publishPreferred.
	routes map[netip.Prefix]heldRoutes
	// announced holds the main-table routes announced and not yet withdrawn.
	announced map[netip.Prefix]announcedRoute
	// running is true from the start of run until withdrawAll. Without it, no fault
	// means that nothing looked.
	running bool
	// stopped is set by withdrawAll. A route event that arrives after it is
	// dropped, because nothing would withdraw its announcement.
	stopped bool

	// owed is the reads still to make, and read the one under way.
	owed byFamily[owedReads]
	read currentRead
	// dropping is set by lost events until the next read begins. The kernel goes on
	// dropping events with no word of it, at the latest until that read ends
	// (routewatch.ErrEventsLost).
	dropping bool
	// faults is why the routes held of a family can be out of date, nil for none.
	// One lasts until a round of reads of the family succeeds.
	faults byFamily[*importFault]
	// roundFailed says that a read of the round under way failed.
	roundFailed bool

	// losses counts the times events were lost, and lossReported is when that was
	// last reported.
	losses       uint64
	lossReported time.Time
	// issues carries reports to the daemon. It MUST be set before run, and a nil
	// one refuses each report.
	issues *issuequeue.Queue

	// open opens the kernel's main table. Tests replace it before run.
	open func() (mainTable, error)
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
		routes:    make(map[netip.Prefix]heldRoutes),
		announced: make(map[netip.Prefix]announcedRoute),
		open:      openTable,
	}
}

// importableProtocol reports whether a route of protocol was installed by another
// program: not by Ze, and not by the kernel itself.
func importableProtocol(protocol int) bool {
	if rtproto.IsZe(protocol) {
		return false
	}
	return protocol != rtprotKernel && protocol != rtprotRedirect
}

// importable reports whether the route of ev is one to import. The kernel keeps a copy of each
// IPv6 default route that Ze learned from a router, behind that of Ze. It is no second route.
func importable(ev routewatch.RouteEvent) bool {
	return importableProtocol(ev.Protocol) && !rtproto.IsDemotedRA(ev.Protocol, ev.Metric)
}

// handleRouteEvent applies one route change of the kernel, and announces what it
// changes for the prefix.
func (o *routeObserver) handleRouteEvent(ev routewatch.RouteEvent) {
	// announced is keyed by prefix alone and emit states the main table, so a
	// route of another table would be announced as a main-table route, and its
	// removal would withdraw the main-table one.
	if ev.TableID != networkinstance.DefaultTableID {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopped {
		return
	}
	v6 := ev.Prefix.Addr().Is6()
	held := o.routes[ev.Prefix]
	if !importable(ev) {
		if ev.Placement != routewatch.PlacementReplaces {
			return
		}
		// The replaced route may be a held one, which no other event tells.
		o.read.noteChange(ev.Prefix)
		if slices.ContainsFunc(held, kernelRouteOf(ev).sameRank) {
			o.oweCheck(v6)
		}
		return
	}
	o.read.noteChange(ev.Prefix)
	var inDoubt bool
	switch ev.Action {
	case routewatch.ActionAdd:
		held, inDoubt = held.add(ev)
	case routewatch.ActionRemove:
		held, inDoubt = held.remove(ev)
	default:
		panic("BUG: invalid normalized kernel route action")
	}
	o.routes[ev.Prefix] = held
	if inDoubt {
		o.oweCheck(v6)
	}
	o.publishPreferred(ev.Prefix)
}

// publishPreferred brings the announcement of prefix in line with the routes
// held for it: the preferred one is announced when it differs from what was
// announced last, and the prefix is withdrawn when none is left. A route that the
// last read missed keeps an announcement it has, but is given no new one, because
// it is probably gone. The caller MUST hold mu.
func (o *routeObserver) publishPreferred(prefix netip.Prefix) {
	last, announced := o.announced[prefix]
	preferred, ok := o.routes[prefix].preferred()
	if !ok {
		delete(o.routes, prefix)
		o.withdraw(prefix)
		return
	}
	route := announcedRoute{nextHop: preferred.nextHop(), metric: preferred.metric}
	if announced && last == route {
		return
	}
	if preferred.missed {
		o.withdraw(prefix)
		return
	}
	o.announced[prefix] = route
	o.emit(redistevents.ActionAdd, prefix, route, 0)
}

// withdraw withdraws prefix when it is announced. The caller MUST hold mu.
func (o *routeObserver) withdraw(prefix netip.Prefix) {
	last, announced := o.announced[prefix]
	if !announced {
		return
	}
	delete(o.announced, prefix)
	o.emit(redistevents.ActionRemove, prefix, last, 0)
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
		// The importer announces one route per prefix, the preferred one.
		SourceInstance: 0,
		Action:         action,
		Prefix:         prefix,
		NextHop:        route.nextHop,
		Metric:         route.metric,
		Table:          networkinstance.DefaultTableID,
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
	o.running = false
	o.stopped = true
	for prefix := range o.announced {
		o.emit(redistevents.ActionRemove, prefix, announcedRoute{}, 0)
	}
	clear(o.announced)
	clear(o.routes)
}

// run imports routes until ctx ends. It returns once everything announced is
// withdrawn and the kernel's table is closed.
func (o *routeObserver) run(ctx context.Context) {
	// Before the first route is announced, so that a request which arrives in
	// between is not missed.
	unsubscribeReplay := o.subscribeReplay()
	o.mu.Lock()
	o.running = true
	o.mu.Unlock()
	logger().Info("kernel: route observer started")

	o.followMainTable(ctx)

	unsubscribeReplay()
	o.withdrawAll()
	logger().Info("kernel: route observer stopped")
}
