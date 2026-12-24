// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: sender_linux.go -- the send loop, which owns a defaultsWatch
// Related: advertiser.go -- the Router Lifetime decided from these routes
//
// RFC: standards/rfc/short/rfc7084.md

package ifacera

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
)

const (
	// reportSourceIface is the source of this package's reports on the report bus.
	reportSourceIface = "iface"
	// fixDefaultRoutesUnread lists each cause met. The follower tries again itself.
	fixDefaultRoutesUnread = "ze show log recent | limit level warn"
)

const (
	// mainRouteTable is the kernel's main routing table (RT_TABLE_MAIN), that of an
	// interface in no named network instance.
	mainRouteTable = networkinstance.DefaultTableID
	// defaultsReadPause is the least time between two reads of the default routes.
	defaultsReadPause = 100 * time.Millisecond
	// defaultsRestFactor keeps the reads to a tenth of the time: a read that took T
	// is followed by a pause of defaultsRestFactor*T at least.
	defaultsRestFactor = 9
	// defaultsReadTimeout bounds a read, from its request to the end of its answer,
	// whatever events arrive meanwhile.
	defaultsReadTimeout = time.Minute
	// defaultsReopenMin and defaultsReopenMax bound the wait before the table
	// is opened again. It doubles with each failure, until a read succeeds.
	defaultsReopenMin = time.Second
	defaultsReopenMax = 32 * time.Second
)

// linkSet is a set of kernel interface indexes.
type linkSet map[int]struct{}

// addHops adds the device of every next hop of ev, so each member of a multipath
// route counts.
func (s linkSet) addHops(ev routewatch.RouteEvent) {
	for _, hop := range ev.Hops() {
		s[hop.OutIfindex] = struct{}{}
	}
}

// wanDefaults is the devices an IPv6 default route of one table leaves through. An
// unreachable default route, such as the one Ze puts in the table of a network
// instance, is no default route of a WAN: Linux gives each IPv6 route that refuses
// packets the device lo (fib6_nh_init). The follower writes it and the send loop
// reads it. Bounded by the default routes the kernel holds. Safe for concurrent use.
type wanDefaults struct {
	mu    sync.Mutex
	links linkSet
}

func newWANDefaults() *wanDefaults {
	return &wanDefaults{links: linkSet{}}
}

// holds reports whether a default route leaves through ifindex.
func (w *wanDefaults) holds(ifindex int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, held := w.links[ifindex]
	return held
}

// settle takes the devices a read found, and reports whether the set changed. A
// read that is not complete may have passed over a route, so a device it did not
// find stays, unless it is in removed: an event said that a route through it went.
func (w *wanDefaults) settle(found, removed linkSet, complete bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := maps.Clone(found)
	if !complete {
		for ifindex := range w.links {
			if _, gone := removed[ifindex]; !gone {
				next[ifindex] = struct{}{}
			}
		}
	}
	if maps.Equal(w.links, next) {
		return false
	}
	w.links = next
	return true
}

// isDefaultIn reports whether ev names an IPv6 default route in table. The copy that the kernel
// keeps behind a route of Ze is none: it is there for a router that Ze no longer uses too.
func isDefaultIn(ev routewatch.RouteEvent, table uint32) bool {
	if ev.TableID != table {
		return false
	}
	if !ev.Prefix.Addr().Is6() {
		return false
	}
	if ev.Prefix.Bits() != 0 {
		return false
	}
	return !rtproto.IsDemotedRA(ev.Protocol, ev.Metric)
}

// defaultsTable is routewatch.MainTable, which only a Linux kernel provides. Tests
// give the follower one of their own.
type defaultsTable interface {
	AwaitLinkChanges() error
	ReadRoutes(ipv6 bool, protocol int) error
	Receive(wait time.Duration, h routewatch.TableHandler) error
	Close()
}

// defaultsWatch keeps the default routes of one sender: those of the table of the
// network instance its interface is in. It follows one table at a time, with one
// goroutine and one socket, and both are gone before another table is opened.
//
// NOT safe for concurrent use. The caller MUST call stop.
type defaultsWatch struct {
	lan  string
	log  *slog.Logger
	open func(table uint32) (defaultsTable, error)
	// changed is marked when the routes of held changed.
	changed chan struct{}
	// table is the table followed, and held its default routes.
	table uint32
	held  *wanDefaults
	// end ends the follower and waits for it. It is nil while there is none.
	end func()
}

func newDefaultsWatch(lan string, log *slog.Logger, open func(table uint32) (defaultsTable, error)) *defaultsWatch {
	return &defaultsWatch{lan: lan, log: log, open: open, changed: make(chan struct{}, 1), held: newWANDefaults()}
}

// follow makes held follow table until ctx ends, 0 for the main table. It does
// nothing when it follows that table already. For another one it starts with no
// route, because a route of one instance says nothing about the next.
//
// The call returns once the routes were read, reading them failed, or ctx ended.
// Without that wait the next advertisement would carry Router Lifetime 0 while the
// WAN has its default route, and hosts would drop Ze as their default router.
func (w *defaultsWatch) follow(ctx context.Context, table uint32) {
	table = cmp.Or(table, mainRouteTable)
	if w.end != nil {
		if w.table == table {
			return
		}
		w.stop()
	}
	w.table = table
	w.held = newWANDefaults()
	ctx, cancel := context.WithCancel(ctx)
	answered := make(chan struct{}, 1)
	f := &defaultsFollower{
		lan: w.lan, log: w.log, table: table, defaults: w.held,
		open:    func() (defaultsTable, error) { return w.open(table) },
		changed: w.changed, answered: answered, done: make(chan struct{}),
	}
	go f.follow(ctx)
	w.end = func() {
		cancel()
		<-f.done
	}
	select {
	case <-answered:
	case <-ctx.Done():
	}
}

// stop ends the follower and waits for it.
func (w *defaultsWatch) stop() {
	if w.end == nil {
		return
	}
	w.end()
	w.end = nil
}

// defaultsFollower keeps defaults true to the kernel. Only follow's goroutine uses
// it. Each channel holds one mark, which serves every signal until it is taken.
type defaultsFollower struct {
	lan  string
	log  *slog.Logger
	open func() (defaultsTable, error)
	// table is the kernel number of the table that open opens.
	table    uint32
	defaults *wanDefaults
	// changed is marked when the set changed, answered when a read succeeded or the
	// follower failed.
	changed, answered chan<- struct{}
	// done is closed when follow returns.
	done chan struct{}
	// failure is the error last logged, empty once a read succeeded after it.
	failure string
	// delay is the wait before the next opening.
	delay time.Duration
}

func mark(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// follow follows the table until ctx ends, and opens it again whenever it
// fails. What was held stays held until a read decides. Routes never read count as
// no default route: Router Lifetime 0, the answer RFC 7084 G-4 gives.
func (f *defaultsFollower) follow(ctx context.Context) {
	defer close(f.done)
	defer report.ClearWarning(reportSourceIface, codeDoctorIfaceRADefaultRoutes, f.lan)
	f.delay = defaultsReopenMin
	for {
		err := f.followOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		f.failed(err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(f.delay):
		}
		f.delay = min(2*f.delay, defaultsReopenMax)
	}
}

// followOnce opens the table and follows it until ctx ends or the table
// fails, and returns that error.
func (f *defaultsFollower) followOnce(ctx context.Context) error {
	table, err := f.open()
	if err != nil {
		return err
	}
	defer table.Close()
	// Ends a Receive that waits with no limit.
	stop := context.AfterFunc(ctx, table.Close)
	defer stop()

	r := defaultsReader{follower: f, table: table, owed: true, found: linkSet{}, removed: linkSet{}}
	for {
		wait, err := r.advance()
		if err != nil {
			return err
		}
		err = table.Receive(wait, &r)
		if errors.Is(err, routewatch.ErrEventsLost) {
			r.eventsLost()
			continue
		}
		if errors.Is(err, routewatch.ErrNoMessage) {
			continue // advance makes the read that is due, or ends one that took too long.
		}
		if err != nil {
			return err
		}
	}
}

// failed logs and reports an error that ended the table, once until a read
// succeeds or the error changes. The report stands until then.
func (f *defaultsFollower) failed(err error) {
	if reason := err.Error(); f.failure != reason {
		f.failure = reason
		f.log.Warn("iface-ra: IPv6 default routes not read, so the Router Lifetime may not match the WAN;"+
			" it stays 0 if they were never read; trying again",
			"iface", f.lan, "error", err, "fix", fixDefaultRoutesUnread, "code", codeDoctorIfaceRADefaultRoutes)
		report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceRADefaultRoutes, f.lan,
			report.FitMessage("Ze cannot read the IPv6 default routes, so the Router Lifetime it advertises on "+f.lan+
				" may not match the WAN. It tries again by itself. Cause: "+reason), fixDefaultRoutesUnread)
	}
	mark(f.answered)
}

// settled takes a read that no change disturbed.
func (f *defaultsFollower) settled(found, removed linkSet, complete bool) {
	if f.failure != "" {
		f.failure = ""
		report.ClearWarning(reportSourceIface, codeDoctorIfaceRADefaultRoutes, f.lan)
		f.log.Info("iface-ra: IPv6 default routes read again", "iface", f.lan)
	}
	f.delay = defaultsReopenMin
	if f.defaults.settle(found, removed, complete) {
		mark(f.changed)
	}
	mark(f.answered)
}

// defaultsReader reads the IPv6 default routes from one open table. What is held
// comes from reads. An event only owes another one, so a replaced route, whose
// event does not name what is gone, needs no case of its own.
//
// A read is a dump of every IPv6 route of the table, because the kernel filters by
// table and protocol but not by prefix. That is accepted because few things owe
// one: the start, a change of a default route, lost events, and a link change on a
// kernel set to hide IPv6 losses. The change of any other route, such as those BGP
// installs, owes none. The pause after each read bounds the rest.
type defaultsReader struct {
	follower *defaultsFollower
	table    defaultsTable
	// owed says that a read is to be made, or made again.
	owed bool
	// reading says that a read is under way. It began at began.
	reading bool
	began   time.Time
	// disturbed says that a read under way may show routes as they no longer are.
	disturbed bool
	// dropping says that the next read can lose events too (ErrEventsLost).
	dropping bool
	// found is the devices the read under way found. removed is those a removal
	// event named since the last read that settled.
	found, removed linkSet
	// next is when another read may begin.
	next time.Time
	// err is why the last read failed.
	err error
}

var _ routewatch.TableHandler = (*defaultsReader)(nil)

// advance asks for a read when one is due. It returns how long to wait for a
// message, 0 for no limit. A read that failed or took too long is an error.
func (r *defaultsReader) advance() (time.Duration, error) {
	if r.err != nil {
		return 0, r.err
	}
	if r.reading {
		left := time.Until(r.began.Add(defaultsReadTimeout))
		if left <= 0 {
			return 0, errors.New("the kernel did not finish a read of the routing table in time")
		}
		return left, nil
	}
	if !r.owed {
		return 0, nil
	}
	if left := time.Until(r.next); left > 0 {
		return left, nil
	}
	r.reading = true
	r.began = time.Now()
	r.disturbed = r.dropping
	r.dropping = false
	clear(r.found)
	// A link change is announced before the kernel drops its routes.
	if err := r.table.AwaitLinkChanges(); err != nil {
		return 0, err
	}
	if err := r.table.ReadRoutes(true, routewatch.ProtocolAny); err != nil {
		return 0, err
	}
	return defaultsReadTimeout, nil
}

// readAgain owes a read, which begins after the change that calls for it.
func (r *defaultsReader) readAgain() {
	r.owed = true
	r.disturbed = true
}

func (r *defaultsReader) eventsLost() {
	r.readAgain()
	r.dropping = true
}

func (r *defaultsReader) RouteChanged(ev routewatch.RouteEvent) {
	if !isDefaultIn(ev, r.follower.table) {
		return
	}
	if ev.Action == routewatch.ActionRemove {
		r.removed.addHops(ev)
	}
	r.readAgain()
}

func (r *defaultsReader) RouteListed(ev routewatch.RouteEvent) {
	if isDefaultIn(ev, r.follower.table) {
		r.found.addHops(ev)
	}
}

// LinkChanged owes a read only when IPv6 routes may have gone with no event.
func (r *defaultsReader) LinkChanged(ipv6 bool) {
	if ipv6 {
		r.readAgain()
	}
}

// ReadEnded applies the read, unless something disturbed it. One that may have
// passed over a route is applied and made again: on a router whose IPv6 routes are
// removed all the time every read is such a one, and a WAN that lost its default
// route must not wait for the end of that (RFC 7084 G-5).
func (r *defaultsReader) ReadEnded(mayMiss bool, err error) {
	r.reading = false
	now := time.Now()
	r.next = now.Add(max(defaultsReadPause, defaultsRestFactor*now.Sub(r.began)))
	if err != nil {
		r.err = err
		return
	}
	if r.disturbed {
		return
	}
	r.owed = mayMiss
	r.follower.settled(r.found, r.removed, !mayMiss)
	clear(r.removed)
}
