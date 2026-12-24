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

// startFollowing owes full reads, for a table that was just opened. What was held
// before stays announced until they decide.
func (o *routeObserver) startFollowing() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.read = currentRead{}
	o.dropping = false
	o.oweFullReads()
}

// oweFullReads owes the reads that find every route of both families. The caller
// MUST hold mu.
func (o *routeObserver) oweFullReads() {
	o.owed.v4.full = listsNeeded
	o.owed.v6.full = listsNeeded
}

// oweCheck owes a round that finds which held routes of a family are gone. In IPv6
// it is a full read even when none is held, because the read before it may have
// passed over a route not held yet. The caller MUST hold mu.
func (o *routeObserver) oweCheck(v6 bool) {
	if v6 {
		o.owed.v6.full = max(o.owed.v6.full, 1)
		return
	}
	o.owed.v4.check = true
}

// noteLostEvents owes full reads, because any route may have changed.
func (o *routeObserver) noteLostEvents() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reportLostEvents()
	o.read.lost = true
	o.dropping = true
	o.oweFullReads()
}

// noteLinkChange owes a check of the routes held in IPv4, and in IPv6 when the
// kernel may have dropped routes of it with no event.
func (o *routeObserver) noteLinkChange(ipv6 bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.owed.v4.check = true
	if ipv6 {
		o.owed.v6.check = true
	}
}

func (o *routeObserver) readOwed(v6 bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	owed := o.owed.of(v6)
	return owed.check || owed.full > 0
}

// takeRound returns the reads of a family to make now, none when no held route
// needs one. A check reads each protocol held in IPv4, so the kernel does not send
// Ze's own routes for it. In IPv6 it is a full read, because the routes of one
// multipath route can have several protocols, and a read of one protocol would
// show the route in parts.
func (o *routeObserver) takeRound(v6 bool) []tableRead {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.roundFailed = false
	owed := o.owed.of(v6)
	owed.check = false
	if owed.full > 0 {
		return []tableRead{{v6: v6, protocol: routewatch.ProtocolAny}}
	}
	var round []tableRead
	for _, held := range o.routes {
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
		*o.faults.of(v6) = nil
	}
	return round
}

// endRound ends a round of reads of a family. When all of them succeeded, what is
// held is true to the kernel again.
func (o *routeObserver) endRound(v6 bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.roundFailed {
		*o.faults.of(v6) = nil
	}
}

func (o *routeObserver) beginRead(read tableRead) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.read = currentRead{
		tableRead: read, active: true, lost: o.dropping, changed: make(map[netip.Prefix]struct{}),
	}
	o.dropping = false
	for _, held := range o.routes {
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
	if _, changed := o.read.changed[ev.Prefix]; changed {
		// The kernel may have filled this message before the change.
		o.read.again = true
	}
	o.routes[ev.Prefix] = o.routes[ev.Prefix].list(ev, o.read.protocol == routewatch.ProtocolAny)
}

// endRead ends the read under way, drops the routes that two reads missed, and
// announces what changed. A read that failed drops nothing and is owed again.
func (o *routeObserver) endRead(mayMiss bool, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	read := o.read
	o.read = currentRead{}
	if o.stopped {
		return
	}
	if err != nil {
		if fault, first := o.noteReadFault(read.v6, err); first {
			logger().Warn("kernel: cannot read the main table, so imported routes can be out of date; trying again",
				"code", codeRoutesUnreadable, "ipv6", read.v6, "error", err, "fix", fault.fix)
		}
		o.roundFailed = true
		o.oweCheck(read.v6)
	} else {
		o.settleRead(read, mayMiss)
	}
	for prefix := range o.routes {
		if prefix.Addr().Is6() == read.v6 {
			o.publishPreferred(prefix)
		}
	}
}

// settleRead applies a read that succeeded to the routes held and to the reads
// owed. The caller MUST hold mu.
func (o *routeObserver) settleRead(read currentRead, mayMiss bool) {
	again := read.again
	// A removal that makes a read miss a route can be among the lost events.
	sure := !mayMiss && !read.lost
	for prefix, held := range o.routes {
		after, missedOne := held.settle(read.covers, sure)
		o.routes[prefix] = after
		again = again || missedOne
	}
	owed := o.owed.of(read.v6)
	if read.protocol == routewatch.ProtocolAny && !read.lost {
		owed.full = max(owed.full-1, 0)
	}
	if again || mayMiss {
		o.oweCheck(read.v6)
	}
}

// followMainTable keeps the held routes true to the kernel until ctx ends. It
// opens the main table again for as long as it takes.
func (o *routeObserver) followMainTable(ctx context.Context) {
	delay := reopenMin
	for {
		began := time.Now()
		err := o.followOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errors.ErrUnsupported) {
			fault := o.noteFollowFault(err, true)
			logger().Warn("kernel: this system has no kernel routing table to follow, so no kernel routes are imported",
				"code", codeRoutewatchDown, "error", err, "fix", fault.fix)
			<-ctx.Done()
			return
		}
		if time.Since(began) > reopenMax {
			delay = reopenMin
		}
		fault := o.noteFollowFault(err, false)
		logger().Warn("kernel: cannot follow the main table, so imported routes can be out of date; trying again",
			"code", codeRoutewatchDown, "error", err, "wait", delay, "fix", fault.fix)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(2*delay, reopenMax)
	}
}

// followOnce opens the main table and follows it until ctx ends or the table
// fails, and returns that error.
func (o *routeObserver) followOnce(ctx context.Context) error {
	table, err := o.open()
	if err != nil {
		return err
	}
	defer table.Close()
	// Ends a Receive that waits with no limit.
	stop := context.AfterFunc(ctx, table.Close)
	defer stop()

	o.startFollowing()
	r := reader{importer: o, table: table}
	for {
		wait, err := r.advance()
		if err != nil {
			return err
		}
		err = table.Receive(wait, &r)
		if errors.Is(err, routewatch.ErrEventsLost) {
			o.noteLostEvents()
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
			return 0, errors.New("the kernel did not finish a read of the main table in time")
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
	r.importer.beginRead(read)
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
		if !r.importer.readOwed(v6) {
			continue
		}
		if left := time.Until(*r.next.of(v6)); left > 0 {
			if wait == 0 || left < wait {
				wait = left
			}
			continue
		}
		r.round = r.importer.takeRound(v6)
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

func (r *reader) LinkChanged(ipv6 bool) { r.importer.noteLinkChange(ipv6) }

func (r *reader) ReadEnded(mayMiss bool, err error) {
	r.importer.endRead(mayMiss, err)
	r.reading = false
	if len(r.round) > 0 {
		return
	}
	r.importer.endRound(r.roundV6)
	now := time.Now()
	*r.next.of(r.roundV6) = now.Add(max(readPause, restFactor*now.Sub(r.began)))
}
