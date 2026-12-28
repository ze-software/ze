// Design: docs/architecture/rib/unified-locrib.md -- kernel route redistribution
// Detail: held.go -- the kernel routes held for a prefix and the preferred one
// Detail: follow.go -- the reads and events that keep them true to the kernel
// Detail: doctor.go -- the faults it reports to the operator
// Related: events/events.go -- typed EventBus handle for route-change

package kernel

import (
	"context"
	"maps"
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

// tablePrefix keys held and announced routes by (TableID, Prefix) so each
// network instance table tracks and announces prefixes independently of main.
type tablePrefix struct {
	table  uint32
	prefix netip.Prefix
}

// tableFollower holds the per-table read, fault, and cancellation state for
// one followed kernel routing table. Guarded by routeObserver.mu.
type tableFollower struct {
	tableID      uint32
	owed         byFamily[owedReads]
	read         currentRead
	dropping     bool
	faults       byFamily[*importFault]
	roundFailed  bool
	losses       uint64
	lossReported time.Time
	cancel       context.CancelFunc
	done         chan struct{}
}

func newTableFollower(tableID uint32) *tableFollower {
	return &tableFollower{tableID: tableID}
}

type routeObserver struct {
	bus ze.EventBus

	// mu orders everything the importer publishes: a route change, a replay,
	// a table removal withdrawal, and the final withdraw each hold it from
	// their change of announced until their last emit returns, so subscribers
	// see them in the order announced changed. The bus calls engine subscribers
	// inside Emit, so a subscriber MUST NOT call back into the importer on the
	// same goroutine.
	mu sync.Mutex
	// routes holds every owned-table route the kernel has for a (TableID, Prefix)
	// and the importer may announce. announced follows it through publishPreferred.
	routes map[tablePrefix]heldRoutes
	// announced holds the owned-table routes announced and not yet withdrawn.
	announced map[tablePrefix]announcedRoute
	// configuredTables holds the kernel table IDs owned by this importer:
	// DefaultTableID (254) always, plus each configured network instance table.
	configuredTables map[uint32]bool
	// tableFollowers holds per-table follow state keyed by table ID.
	tableFollowers map[uint32]*tableFollower
	// running is true from the start of run until withdrawAll. Without it, no fault
	// means that nothing looked.
	running bool
	// stopped is set by withdrawAll. A route event that arrives after it is
	// dropped, because nothing would withdraw its announcement.
	stopped bool
	// runCtx is the active run context while run is active, used to spawn
	// followers for newly added instance tables on live config reload.
	runCtx context.Context //nolint:containedctx // parent run lifetime for dynamic table followers on live reload
	wg     sync.WaitGroup

	// issues carries reports to the daemon. It MUST be set before run, and a nil
	// one refuses each report.
	issues *issuequeue.Queue

	// open opens the kernel's main table. Tests replace it before run.
	open func() (mainTable, error)
	// openTableByID opens any configured kernel table. Tests may replace it.
	openTableByID func(tableID uint32) (mainTable, error)
}

// announcedRoute is what the importer last announced for a (TableID, Prefix),
// and what a replay states again.
type announcedRoute struct {
	nextHop netip.Addr
	metric  uint32
}

func newRouteObserver(bus ze.EventBus) *routeObserver {
	return &routeObserver{
		bus:              bus,
		routes:           make(map[tablePrefix]heldRoutes),
		announced:        make(map[tablePrefix]announcedRoute),
		configuredTables: map[uint32]bool{networkinstance.DefaultTableID: true},
		tableFollowers:   map[uint32]*tableFollower{networkinstance.DefaultTableID: newTableFollower(networkinstance.DefaultTableID)},
		open:             openTable,
		openTableByID:    openKernelTable,
	}
}

// tableFollowerLocked returns the follower state for tableID, creating one if
// missing. Caller MUST hold o.mu.
func (o *routeObserver) tableFollowerLocked(tableID uint32) *tableFollower {
	tf, ok := o.tableFollowers[tableID]
	if !ok {
		tf = newTableFollower(tableID)
		o.tableFollowers[tableID] = tf
	}
	return tf
}

// isOwnedTable reports whether tableID is owned by this importer (254 or a
// configured network instance table). Caller MUST hold o.mu.
func (o *routeObserver) isOwnedTableLocked(tableID uint32) bool {
	return o.configuredTables[tableID]
}

// applyConfiguredTables reconciles the followed kernel routing tables with
// tables (always retaining DefaultTableID). On live reload, newly added instance
// tables start following immediately and removed instance tables stop following
// and withdraw their announced routes.
func (o *routeObserver) applyConfiguredTables(tables []uint32) error {
	want := map[uint32]bool{networkinstance.DefaultTableID: true}
	for _, id := range tables {
		if id == 0 {
			continue
		}
		if id != networkinstance.DefaultTableID {
			if err := networkinstance.ValidateRouteTable(id); err != nil {
				continue
			}
		}
		want[id] = true
	}

	var stopWait []chan struct{}
	var removedIDs []uint32

	o.mu.Lock()
	for id := range o.configuredTables {
		if want[id] {
			continue
		}
		delete(o.configuredTables, id)
		removedIDs = append(removedIDs, id)
		if tf := o.tableFollowers[id]; tf != nil {
			if tf.cancel != nil {
				tf.cancel()
			}
			if tf.done != nil {
				stopWait = append(stopWait, tf.done)
			}
			delete(o.tableFollowers, id)
		}
	}
	o.mu.Unlock()

	for _, ch := range stopWait {
		<-ch
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	if len(removedIDs) > 0 {
		removedSet := make(map[uint32]bool, len(removedIDs))
		for _, id := range removedIDs {
			removedSet[id] = true
			// followTable reads/rounds call tableFollowerLocked while winding down;
			// remove any entry recreated before tf.done closed.
			if !o.configuredTables[id] {
				delete(o.tableFollowers, id)
			}
		}
		for key := range o.routes {
			if removedSet[key.table] {
				delete(o.routes, key)
			}
		}
		for key, route := range o.announced {
			if !removedSet[key.table] {
				continue
			}
			delete(o.announced, key)
			o.emit(redistevents.ActionRemove, key.table, key.prefix, route, 0)
		}
	}
	if o.stopped {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(want)) {
		if o.configuredTables[id] {
			continue
		}
		o.configuredTables[id] = true
		tf := o.tableFollowerLocked(id)
		if o.running && o.runCtx != nil && tf.cancel == nil {
			o.startTableFollowerLocked(id, tf)
		}
	}
	return nil
}

// startTableFollowerLocked spawns followTable for tableID under o.runCtx.
// Caller MUST hold o.mu and have verified o.running && o.runCtx != nil.
func (o *routeObserver) startTableFollowerLocked(tableID uint32, tf *tableFollower) {
	tableCtx, cancel := context.WithCancel(o.runCtx)
	done := make(chan struct{})
	tf.cancel = cancel
	tf.done = done
	o.wg.Go(func() {
		defer close(done)
		o.followTable(tableCtx, tableID, tf)
	})
}

// openForTable opens tableID using o.open for DefaultTableID (preserving test
// seams) or o.openTableByID for named instance tables.
func (o *routeObserver) openForTable(tableID uint32) (mainTable, error) {
	if tableID == networkinstance.DefaultTableID && o.open != nil {
		return o.open()
	}
	if o.openTableByID != nil {
		return o.openTableByID(tableID)
	}
	return openKernelTable(tableID)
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
// changes for (ev.TableID, ev.Prefix) if ev.TableID is an owned table.
func (o *routeObserver) handleRouteEvent(ev routewatch.RouteEvent) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopped {
		return
	}
	if !o.isOwnedTableLocked(ev.TableID) {
		return
	}
	tf := o.tableFollowerLocked(ev.TableID)
	key := tablePrefix{table: ev.TableID, prefix: ev.Prefix}
	v6 := ev.Prefix.Addr().Is6()
	held := o.routes[key]
	if !importable(ev) {
		if ev.Placement != routewatch.PlacementReplaces {
			return
		}
		// The replaced route may be a held one, which no other event tells.
		tf.read.noteChange(ev.Prefix)
		if slices.ContainsFunc(held, kernelRouteOf(ev).sameRank) {
			tf.oweCheck(v6)
		}
		return
	}
	tf.read.noteChange(ev.Prefix)
	var inDoubt bool
	switch ev.Action {
	case routewatch.ActionAdd:
		held, inDoubt = held.add(ev)
	case routewatch.ActionRemove:
		held, inDoubt = held.remove(ev)
	default:
		panic("BUG: invalid normalized kernel route action")
	}
	o.routes[key] = held
	if inDoubt {
		tf.oweCheck(v6)
	}
	o.publishPreferred(key)
}

// publishPreferred brings the announcement of key in line with the routes
// held for it: the preferred one is announced when it differs from what was
// announced last, and the prefix is withdrawn when none is left. A route that the
// last read missed keeps an announcement it has, but is given no new one, because
// it is probably gone. The caller MUST hold mu.
func (o *routeObserver) publishPreferred(key tablePrefix) {
	last, announced := o.announced[key]
	preferred, ok := o.routes[key].preferred()
	if !ok {
		delete(o.routes, key)
		o.withdraw(key)
		return
	}
	route := announcedRoute{nextHop: preferred.nextHop(), metric: preferred.metric}
	if announced && last == route {
		return
	}
	if preferred.missed {
		o.withdraw(key)
		return
	}
	o.announced[key] = route
	o.emit(redistevents.ActionAdd, key.table, key.prefix, route, 0)
}

// withdraw withdraws key when it is announced. The caller MUST hold mu.
func (o *routeObserver) withdraw(key tablePrefix) {
	last, announced := o.announced[key]
	if !announced {
		return
	}
	delete(o.announced, key)
	o.emit(redistevents.ActionRemove, key.table, key.prefix, last, 0)
}

// emit publishes one route. replayID is zero for a route change, and the token
// of the request for a replay. The caller MUST hold mu.
func (o *routeObserver) emit(action redistevents.RouteAction, table uint32, prefix netip.Prefix, route announcedRoute, replayID uint64) {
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
		// The importer announces one route per (table, prefix), the preferred one.
		SourceInstance: 0,
		Action:         action,
		Prefix:         prefix,
		NextHop:        route.nextHop,
		Metric:         route.metric,
		Table:          table,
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
	for key, route := range o.announced {
		o.emit(redistevents.ActionAdd, key.table, key.prefix, route, replayID)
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
	for key := range o.announced {
		o.emit(redistevents.ActionRemove, key.table, key.prefix, announcedRoute{}, 0)
	}
	clear(o.announced)
	clear(o.routes)
}

// run imports routes until ctx ends. It returns once every table follower has
// stopped and everything announced is withdrawn.
func (o *routeObserver) run(ctx context.Context) {
	// Before the first route is announced, so that a request which arrives in
	// between is not missed.
	unsubscribeReplay := o.subscribeReplay()
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	o.mu.Lock()
	o.running = true
	o.runCtx = runCtx
	for _, id := range slices.Sorted(maps.Keys(o.configuredTables)) {
		tf := o.tableFollowerLocked(id)
		o.startTableFollowerLocked(id, tf)
	}
	o.mu.Unlock()
	logger().Info("kernel: route observer started")

	<-ctx.Done()
	o.mu.Lock()
	o.running = false
	o.runCtx = nil
	o.mu.Unlock()
	runCancel()
	o.wg.Wait()

	unsubscribeReplay()
	o.withdrawAll()
	logger().Info("kernel: route observer stopped")
}
