// Design: docs/architecture/core-design.md -- kernel route redistribution
// Overview: kernel.go -- the importer that holds and announces the routes
// Related: held.go -- what one event or one read changes for a prefix
// Related: doctor.go -- what the operator is told when this fails

package kernel

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routewatch"
)

const (
	// listsNeeded is how many full reads of a family follow a start or a gap. One
	// read can pass over a route while another is removed.
	listsNeeded = 2
	// readPause is the least time between two rounds of reads of one family. It
	// bounds how often links that change all the time cost a read.
	readPause = time.Second
	// restFactor keeps the reads of a family to a tenth of the time: a round that
	// took T is followed by a pause of restFactor*T at least.
	restFactor = 9
	// readTimeout bounds a read, from its request to the end of its answer. The
	// events that arrive meanwhile do not extend it, or a lost answer would block
	// every later read for as long as routes change.
	readTimeout = time.Minute
	// reopenMin and reopenMax bound the wait before the main table is opened
	// again. It doubles with each failure.
	reopenMin = time.Second
	reopenMax = 32 * time.Second
)

// mainTable is routewatch.MainTable, which only a Linux kernel provides. Tests
// give the importer one of their own.
type mainTable interface {
	AwaitLinkChanges() error
	ReadRoutes(ipv6 bool, protocol int) error
	Receive(wait time.Duration, h routewatch.TableHandler) error
	Close()
}

// openTable is how a new importer opens the main table. Tests of the plugin's entry
// point replace it, so that they touch no kernel.
var openTable = openMainTable

func openMainTable() (mainTable, error) {
	table, err := routewatch.OpenMainTable(importableProtocol)
	if err != nil {
		return nil, err // Not table, which would make a non-nil interface.
	}
	return table, nil
}

func openKernelTable(tableID uint32) (mainTable, error) {
	table, err := routewatch.OpenTable(tableID, importableProtocol)
	if err != nil {
		return nil, err // Not table, which would make a non-nil interface.
	}
	return table, nil
}

// tableRead is one read of the main table: every importable route of a family, or
// those of one protocol.
type tableRead struct {
	v6       bool
	protocol int
}

func (r tableRead) covers(route kernelRoute) bool {
	if route.v6 != r.v6 {
		return false
	}
	return r.protocol == routewatch.ProtocolAny || route.protocol == r.protocol
}

// byFamily holds one T for each address family.
type byFamily[T any] struct{ v4, v6 T }

func (b *byFamily[T]) of(v6 bool) *T {
	if v6 {
		return &b.v6
	}
	return &b.v4
}

// owedReads is the reads of one family still to make.
type owedReads struct {
	// full counts full reads. They find routes that are not held.
	full int
	// check owes a round that finds which held routes are gone. It costs no read
	// when none is held.
	check bool
}

// currentRead is the read under way, the zero value when there is none.
type currentRead struct {
	tableRead
	active bool
	// changed holds the prefixes an event changed since the read began.
	changed map[netip.Prefix]struct{}
	// again is set when the read listed a route that may be out of date.
	again bool
	// lost is set when events were, or may have been, lost during the read.
	lost bool
}

func (r *currentRead) noteChange(prefix netip.Prefix) {
	if r.active {
		r.changed[prefix] = struct{}{}
	}
}

// oweFullReads owes the reads that find every route of both families. The caller
// MUST hold routeObserver.mu.
func (tf *tableFollower) oweFullReads() {
	tf.owed.v4.full = listsNeeded
	tf.owed.v6.full = listsNeeded
}

// oweCheck owes a round that finds which held routes of a family are gone. In IPv6
// it is a full read even when none is held, because the read before it may have
// passed over a route not held yet. The caller MUST hold routeObserver.mu.
func (tf *tableFollower) oweCheck(v6 bool) {
	if v6 {
		tf.owed.v6.full = max(tf.owed.v6.full, 1)
		return
	}
	tf.owed.v4.check = true
}

// startFollowing owes full reads, for a table that was just opened. What was held
// before stays announced until they decide.
func (o *routeObserver) startFollowing() {
	o.startFollowingFor(networkinstance.DefaultTableID)
}

func (o *routeObserver) startFollowingFor(tableID uint32) {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	tf.read = currentRead{}
	tf.dropping = false
	tf.oweFullReads()
}

// noteLostEvents owes full reads, because any route may have changed.
func (o *routeObserver) noteLostEvents() {
	o.noteLostEventsFor(networkinstance.DefaultTableID)
}

func (o *routeObserver) noteLostEventsFor(tableID uint32) {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	o.reportLostEventsFor(tableID)
	tf.read.lost = true
	tf.dropping = true
	tf.oweFullReads()
}

// noteLinkChange owes a check of the routes held in IPv4, and in IPv6 when the
// kernel may have dropped routes of it with no event.
func (o *routeObserver) noteLinkChange(ipv6 bool) {
	o.noteLinkChangeFor(networkinstance.DefaultTableID, ipv6)
}

func (o *routeObserver) noteLinkChangeFor(tableID uint32, ipv6 bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	tf.owed.v4.check = true
	if ipv6 {
		tf.owed.v6.check = true
	}
}

func (o *routeObserver) readOwed(v6 bool) bool {
	return o.readOwedFor(networkinstance.DefaultTableID, v6)
}

func (o *routeObserver) readOwedFor(tableID uint32, v6 bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	owed := tf.owed.of(v6)
	return owed.check || owed.full > 0
}

// takeRound returns the reads of a family to make now, none when no held route
// needs one. A check reads each protocol held in IPv4, so the kernel does not send
// Ze's own routes for it. In IPv6 it is a full read, because the routes of one
// multipath route can have several protocols, and a read of one protocol would
// show the route in parts.
func (o *routeObserver) takeRound(v6 bool) []tableRead {
	return o.takeRoundFor(networkinstance.DefaultTableID, v6)
}

func (o *routeObserver) takeRoundFor(tableID uint32, v6 bool) []tableRead {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	tf.roundFailed = false
	owed := tf.owed.of(v6)
	owed.check = false
	if owed.full > 0 {
		return []tableRead{{v6: v6, protocol: routewatch.ProtocolAny}}
	}
	var round []tableRead
	for key, held := range o.routes {
		if key.table != tableID {
			continue
		}
		for _, route := range held {
			if route.v6 != v6 {
				continue
			}
			read := tableRead{v6: v6, protocol: route.protocol}
			if v6 {
				read.protocol = routewatch.ProtocolAny
			}
			if !slices.Contains(round, read) {
				round = append(round, read)
			}
		}
	}
	if len(round) == 0 {
		// The route a failed check was in doubt about is gone by an event.
		*tf.faults.of(v6) = nil
	}
	return round
}

// endRound ends a round of reads of a family. When all of them succeeded, what is
// held is true to the kernel again.
func (o *routeObserver) endRound(v6 bool) {
	o.endRoundFor(networkinstance.DefaultTableID, v6)
}

func (o *routeObserver) endRoundFor(tableID uint32, v6 bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	if !tf.roundFailed {
		*tf.faults.of(v6) = nil
	}
}

func (o *routeObserver) beginRead(read tableRead) {
	o.beginReadFor(networkinstance.DefaultTableID, read)
}

func (o *routeObserver) beginReadFor(tableID uint32, read tableRead) {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	tf.read = currentRead{
		tableRead: read, active: true, lost: tf.dropping, changed: make(map[netip.Prefix]struct{}),
	}
	tf.dropping = false
	for key, held := range o.routes {
		if key.table != tableID {
			continue
		}
		for i := range held {
			if read.covers(held[i]) {
				held[i].seen = false
			}
		}
	}
}

// listRoute takes one route the read under way found. endRead announces it, once
// every route of its prefix is known.
func (o *routeObserver) listRoute(ev routewatch.RouteEvent) {
	if !importable(ev) {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopped {
		return
	}
	if !o.isOwnedTableLocked(ev.TableID) {
		return
	}
	tf := o.tableFollowerLocked(ev.TableID)
	if _, changed := tf.read.changed[ev.Prefix]; changed {
		// The kernel may have filled this message before the change.
		tf.read.again = true
	}
	key := tablePrefix{table: ev.TableID, prefix: ev.Prefix}
	o.routes[key] = o.routes[key].list(ev, tf.read.protocol == routewatch.ProtocolAny)
}

// endRead ends the read under way, drops the routes that two reads missed, and
// announces what changed. A read that failed drops nothing and is owed again.
func (o *routeObserver) endRead(mayMiss bool, err error) {
	o.endReadFor(networkinstance.DefaultTableID, mayMiss, err)
}

func (o *routeObserver) endReadFor(tableID uint32, mayMiss bool, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	read := tf.read
	tf.read = currentRead{}
	if o.stopped {
		return
	}
	if !o.isOwnedTableLocked(tableID) {
		return
	}
	if err != nil {
		if fault, first := o.noteReadFaultFor(tableID, read.v6, err); first {
			logger().Warn("kernel: cannot read routing table, so imported routes can be out of date; trying again",
				"code", codeRoutesUnreadable, "table", tableID, "ipv6", read.v6, "error", err, "fix", fault.fix)
		}
		tf.roundFailed = true
		tf.oweCheck(read.v6)
	} else {
		o.settleReadFor(tableID, tf, read, mayMiss)
	}
	for key := range o.routes {
		if key.table == tableID && key.prefix.Addr().Is6() == read.v6 {
			o.publishPreferred(key)
		}
	}
}

// settleReadFor applies a read that succeeded to the routes held in tableID and
// to the reads owed. The caller MUST hold mu.
func (o *routeObserver) settleReadFor(tableID uint32, tf *tableFollower, read currentRead, mayMiss bool) {
	again := read.again
	// A removal that makes a read miss a route can be among the lost events.
	sure := !mayMiss && !read.lost
	for key, held := range o.routes {
		if key.table != tableID {
			continue
		}
		after, missedOne := held.settle(read.covers, sure)
		o.routes[key] = after
		again = again || missedOne
	}
	owed := tf.owed.of(read.v6)
	if read.protocol == routewatch.ProtocolAny && !read.lost {
		owed.full = max(owed.full-1, 0)
	}
	if again || mayMiss {
		tf.oweCheck(read.v6)
	}
}

// followTable keeps the held routes of tableID true to the kernel until ctx ends.
// It opens the table again for as long as it takes.
func (o *routeObserver) followTable(ctx context.Context, tableID uint32, tf *tableFollower) {
	delay := reopenMin
	for {
		began := time.Now()
		err := o.followTableOnce(ctx, tableID, tf)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errors.ErrUnsupported) {
			fault := o.noteFollowFaultFor(tableID, err, true)
			logger().Warn("kernel: this system has no kernel routing table to follow, so no kernel routes are imported",
				"code", codeRoutewatchDown, "table", tableID, "error", err, "fix", fault.fix)
			<-ctx.Done()
			return
		}
		if time.Since(began) > reopenMax {
			delay = reopenMin
		}
		fault := o.noteFollowFaultFor(tableID, err, false)
		logger().Warn("kernel: cannot follow routing table, so imported routes can be out of date; trying again",
			"code", codeRoutewatchDown, "table", tableID, "error", err, "wait", delay, "fix", fault.fix)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(2*delay, reopenMax)
	}
}

// followTableOnce opens tableID and follows it until ctx ends or the table
// fails, and returns that error.
func (o *routeObserver) followTableOnce(ctx context.Context, tableID uint32, tf *tableFollower) error {
	table, err := o.openForTable(tableID)
	if err != nil {
		return err
	}
	defer table.Close()
	// Ends a Receive that waits with no limit.
	stop := context.AfterFunc(ctx, table.Close)
	defer stop()

	o.startFollowingFor(tableID)
	r := reader{importer: o, tableID: tableID, follower: tf, table: table}
	for {
		wait, err := r.advance()
		if err != nil {
			return err
		}
		err = table.Receive(wait, &r)
		if errors.Is(err, routewatch.ErrEventsLost) {
			o.noteLostEventsFor(tableID)
			continue
		}
		if errors.Is(err, routewatch.ErrNoMessage) {
			continue // advance ends a read that took too long.
		}
		if err != nil {
			return err
		}
	}
}

// reader makes the reads the importer owes on one open table, in rounds of one
// family. It paces each family alone, so that the pause a long IPv6 read earns
// does not hold up IPv4. The table takes one read at a time, so a family still
// waits for a round of the other that is under way.
//
// The events, the link changes and the answers arrive in one order, so an event
// that a link change makes out of date is applied before the read that finds out.
// AwaitLinkChanges, before each round, makes sure the kernel has dropped the
// routes of the changes told so far. Link changes that come later owe a round of
// their own, however many they are.
type reader struct {
	importer *routeObserver
	tableID  uint32
	follower *tableFollower
	table    mainTable
	// round is the reads still to ask for in the round under way, which is of
	// family roundV6 and began at began.
	round   []tableRead
	roundV6 bool
	began   time.Time
	// reading says that a read is under way, which MUST end by deadline.
	reading  bool
	deadline time.Time
	// next is when another round of the family may begin.
	next byFamily[time.Time]
}

var _ routewatch.TableHandler = (*reader)(nil)

// advance asks for the next read when one is due. It returns how long to wait for
// a message, 0 for no limit. A read past its deadline is an error.
func (r *reader) advance() (time.Duration, error) {
	if r.reading {
		left := time.Until(r.deadline)
		if left <= 0 {
			return 0, errors.New("the kernel did not finish a read of the routing table in time")
		}
		return left, nil
	}
	if len(r.round) == 0 {
		wait, err := r.startRound()
		if err != nil {
			return 0, err
		}
		if len(r.round) == 0 {
			return wait, nil
		}
	}
	read := r.round[0]
	r.round = r.round[1:]
	r.importer.beginReadFor(r.tableID, read)
	r.deadline = time.Now().Add(readTimeout)
	if err := r.table.ReadRoutes(read.v6, read.protocol); err != nil {
		return 0, err
	}
	r.reading = true
	return readTimeout, nil
}

// startRound begins the round of a family that is due, IPv4 first. When it leaves
// round empty, wait is the time until one is due, 0 when none is owed.
func (r *reader) startRound() (wait time.Duration, err error) {
	for _, v6 := range []bool{false, true} {
		if !r.importer.readOwedFor(r.tableID, v6) {
			continue
		}
		if left := time.Until(*r.next.of(v6)); left > 0 {
			if wait == 0 || left < wait {
				wait = left
			}
			continue
		}
		r.round = r.importer.takeRoundFor(r.tableID, v6)
		if len(r.round) == 0 {
			continue
		}
		r.roundV6 = v6
		r.began = time.Now()
		return 0, r.table.AwaitLinkChanges()
	}
	return wait, nil
}

func (r *reader) RouteChanged(ev routewatch.RouteEvent) { r.importer.handleRouteEvent(ev) }

func (r *reader) RouteListed(ev routewatch.RouteEvent) { r.importer.listRoute(ev) }

func (r *reader) LinkChanged(ipv6 bool) { r.importer.noteLinkChangeFor(r.tableID, ipv6) }

func (r *reader) ReadEnded(mayMiss bool, err error) {
	r.importer.endReadFor(r.tableID, mayMiss, err)
	r.reading = false
	if len(r.round) > 0 {
		return
	}
	r.importer.endRoundFor(r.tableID, r.roundV6)
	now := time.Now()
	*r.next.of(r.roundV6) = now.Add(max(readPause, restFactor*now.Sub(r.began)))
}
