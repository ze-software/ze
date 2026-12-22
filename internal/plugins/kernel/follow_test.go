// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: follow.go -- the reads and events under test
// Related: held_test.go -- added, placed
// Related: replay_test.go -- the recording bus and the route event builders

package kernel

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
)

// settled is long enough for the reads that follow a start or one change.
const settled = 10 * time.Second

var (
	errFakeRefused = errors.New("too many open files")
	errFakeClosed  = errors.New("the table is closed")
)

// fakeKernel holds the routes of a main table, and answers the reads of the
// importer from them. The importer has only the messages in queue, so a route
// dropped with no message is one it has to read for.
type fakeKernel struct {
	// readCost is how long the answer to each read takes.
	readCost time.Duration
	// answer, when set, changes what read number n (from 0) finds.
	answer func(n int, read tableRead, routes []routewatch.RouteEvent) (found []routewatch.RouteEvent, mayMiss bool, err error)
	// unanswered, when set, says that read number n (from 0) gets no answer.
	unanswered func(n int) bool
	// hidesIPv6 says that the kernel is set to drop IPv6 routes with no event.
	hidesIPv6 bool

	mu     sync.Mutex
	routes []routewatch.RouteEvent
	// flushing is the routes of links that changed. They stay readable until the
	// importer waits for the change.
	flushing []routewatch.RouteEvent
	refuse   int
	opens    int
	reads    []tableRead
	table    *fakeTable
}

type fakeTable struct {
	kernel *fakeKernel
	queue  chan func(routewatch.TableHandler) error
	closed chan struct{}
	once   sync.Once
}

func (k *fakeKernel) open() (mainTable, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.opens++
	if k.refuse > 0 {
		k.refuse--
		return nil, errFakeRefused
	}
	k.table = &fakeTable{
		kernel: k,
		queue:  make(chan func(routewatch.TableHandler) error, 4096),
		closed: make(chan struct{}),
	}
	return k.table, nil
}

func (k *fakeKernel) send(message func(routewatch.TableHandler) error) {
	k.mu.Lock()
	table := k.table
	k.mu.Unlock()
	table.queue <- message
}

func (k *fakeKernel) sendEvent(ev routewatch.RouteEvent) {
	k.send(func(h routewatch.TableHandler) error {
		h.RouteChanged(ev)
		return nil
	})
}

// drop removes a route with no message, and is not told to the importer.
func (k *fakeKernel) drop(gone ...routewatch.RouteEvent) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.routes = slices.DeleteFunc(k.routes, func(ev routewatch.RouteEvent) bool {
		return slices.Contains(gone, ev)
	})
}

func (k *fakeKernel) hold(routes ...routewatch.RouteEvent) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.routes = append(k.routes, routes...)
}

// changeLink announces a link change, for which the kernel is still to drop gone.
func (k *fakeKernel) changeLink(gone ...routewatch.RouteEvent) {
	k.mu.Lock()
	k.flushing = append(k.flushing, gone...)
	k.mu.Unlock()
	k.send(func(h routewatch.TableHandler) error {
		h.LinkChanged(k.hidesIPv6)
		return nil
	})
}

func (k *fakeKernel) readsMade() []tableRead {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.reads)
}

func (k *fakeKernel) opensMade() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.opens
}

func (f *fakeTable) Close() { f.once.Do(func() { close(f.closed) }) }

func (f *fakeTable) AwaitLinkChanges() error {
	k := f.kernel
	k.mu.Lock()
	gone := k.flushing
	k.flushing = nil
	k.mu.Unlock()
	k.drop(gone...)
	return nil
}

func (f *fakeTable) ReadRoutes(ipv6 bool, protocol int) error {
	k := f.kernel
	read := tableRead{v6: ipv6, protocol: protocol}
	k.mu.Lock()
	n := len(k.reads)
	k.reads = append(k.reads, read)
	var found []routewatch.RouteEvent
	for _, ev := range k.routes {
		if importableProtocol(ev.Protocol) && read.covers(kernelRouteOf(ev)) {
			found = append(found, ev)
		}
	}
	k.mu.Unlock()
	if k.unanswered != nil && k.unanswered(n) {
		return nil
	}

	var mayMiss bool
	var err error
	if k.answer != nil {
		found, mayMiss, err = k.answer(n, read, found)
	}
	f.queue <- func(h routewatch.TableHandler) error {
		time.Sleep(k.readCost)
		for _, ev := range found {
			h.RouteListed(ev)
		}
		h.ReadEnded(mayMiss, err)
		return nil
	}
	return nil
}

func (f *fakeTable) Receive(wait time.Duration, h routewatch.TableHandler) error {
	var expired <-chan time.Time
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-f.closed:
		return errFakeClosed
	case message := <-f.queue:
		return message(h)
	case <-expired:
		return routewatch.ErrNoMessage
	}
}

// following runs body in a synctest bubble, beside an importer that follows k.
func following(t *testing.T, k *fakeKernel, body func(t *testing.T, bus *replayBus)) {
	t.Helper()
	followingPrepared(t, k, func(*testing.T, *routeObserver) {}, func(t *testing.T, bus *replayBus, _ *routeObserver) {
		body(t, bus)
	})
}

// followingPrepared is following with an importer that prepare changes before it
// runs, and that body can ask.
func followingPrepared(
	t *testing.T, k *fakeKernel, prepare func(*testing.T, *routeObserver),
	body func(t *testing.T, bus *replayBus, importer *routeObserver),
) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		bus := newReplayBus()
		importer := newRouteObserver(bus)
		importer.open = k.open
		prepare(t, importer)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			importer.run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()
		pass(settled)
		body(t, bus, importer)
	})
}

// pass lets d go by, and everything due in it happen.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func withdrawals(bus *replayBus) int {
	count := 0
	for _, a := range bus.recorded() {
		if a.action == redistevents.ActionRemove {
			count++
		}
	}
	return count
}

func lastAnnounced(t *testing.T, bus *replayBus) announcement {
	t.Helper()
	recorded := bus.recorded()
	require.NotEmpty(t, recorded)
	return recorded[len(recorded)-1]
}

// VALIDATES: the routes present before the importer started are announced, each
// prefix once and by its preferred route, and an idle importer reads no more.
// PREVENTS: those routes never announced, and a table read again and again.
func TestKernelImporterAnnouncesWhatTheTableHolds(t *testing.T) {
	k := &fakeKernel{routes: []routewatch.RouteEvent{
		mainTableAdd(replayPrefixA, "192.0.2.1", 100),
		mainTableAdd(replayPrefixA, "192.0.2.2", 200),
	}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		require.Equal(t, []announcement{added(replayPrefixA, "192.0.2.1", 100)}, bus.recorded())
		require.Len(t, k.readsMade(), 2*listsNeeded)

		pass(time.Hour)
		require.Len(t, k.readsMade(), 2*listsNeeded)
	})
}

// VALIDATES: after a link change the importer waits for the kernel to drop the
// routes before it reads, and then announces the route that is left.
// METHOD: the fake kernel drops the route only when it is waited for, as Linux
// drops it after the message, under the lock AwaitLinkChanges needs.
// PREVENTS: a read that still finds the dead route, with nothing to read again.
func TestKernelImporterReadsAfterTheLinkChangeEnded(t *testing.T) {
	wired := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	wireless := mainTableAdd(replayPrefixA, "192.0.2.2", 200)
	k := &fakeKernel{routes: []routewatch.RouteEvent{wired, wireless}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.changeLink(wired)
		synctest.Wait()

		require.Equal(t, []announcement{
			added(replayPrefixA, "192.0.2.1", 100),
			added(replayPrefixA, "192.0.2.2", 200),
		}, bus.recorded(), "one read is enough to fall back")

		pass(settled)
		require.Len(t, bus.recorded(), 2)
	})
}

// VALIDATES: when the route that took over is removed before a second read, the
// prefix is withdrawn, and the route that went with its link is not announced again.
// PREVENTS: the gateway of a dead link announced anew.
func TestKernelImporterDoesNotReturnToAMissedRoute(t *testing.T) {
	wired := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	wireless := mainTableAdd(replayPrefixA, "192.0.2.2", 200)
	k := &fakeKernel{routes: []routewatch.RouteEvent{wired, wireless}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.changeLink(wired)
		synctest.Wait()
		k.drop(wireless)
		k.sendEvent(removalOf(wireless))
		pass(settled)

		require.Len(t, bus.recorded(), 3)
		require.Equal(t, added(replayPrefixA, "192.0.2.2", 200), bus.recorded()[1])
		require.False(t, bus.held(replayPrefixA))
	})
}

// VALIDATES: a prefix whose only route went with its link is withdrawn once two
// reads missed it, within two pauses, and is announced again when it comes back.
// PREVENTS: a route the kernel no longer has announced for ever.
func TestKernelImporterWithdrawsWhenTheOnlyLinkGoesDown(t *testing.T) {
	only := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{only}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.changeLink(only)
		synctest.Wait()
		require.True(t, bus.held(replayPrefixA), "one read can pass over a route")

		pass(2 * readPause)
		require.False(t, bus.held(replayPrefixA))
		require.Equal(t, 1, withdrawals(bus))

		k.hold(only)
		k.sendEvent(placed(only, routewatch.PlacementFirst))
		synctest.Wait()
		require.True(t, bus.held(replayPrefixA))
	})
}

// VALIDATES: link changes cost no read while no IPv4 route is held.
// PREVENTS: a router whose table is all Ze's reading it for every link change.
func TestKernelImporterReadsNothingWhenItHoldsNothing(t *testing.T) {
	owned := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	owned.Protocol = rtprotKernel
	k := &fakeKernel{routes: []routewatch.RouteEvent{
		owned, mainTableAdd(replayPrefixV6, "2001:db8::1", 1024),
	}}
	following(t, k, func(t *testing.T, _ *replayBus) {
		before := len(k.readsMade())
		for range 100 {
			k.changeLink()
			pass(readPause / 10)
		}
		pass(settled)
		require.Len(t, k.readsMade(), before)
	})
}

// VALIDATES: however often links change, a round of reads follows the last one by
// the pause, the reads take a tenth of the time at most, and each asks for the
// protocol held alone.
// PREVENTS: a flapping link that keeps the importer reading without end.
func TestKernelImporterBoundsTheReadsOfABurst(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readCost time.Duration
		most     int
	}{
		{"quick reads", 0, 101},
		{"reads of one second", time.Second, 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
			k := &fakeKernel{readCost: tc.readCost, routes: []routewatch.RouteEvent{route}}
			following(t, k, func(t *testing.T, bus *replayBus) {
				pass(time.Minute)
				before := len(k.readsMade())
				for range 10_000 {
					k.changeLink()
					pass(10 * time.Millisecond)
				}
				reads := k.readsMade()[before:]
				require.NotEmpty(t, reads)
				require.LessOrEqual(t, len(reads), tc.most)
				for _, read := range reads {
					require.Equal(t, tableRead{protocol: route.Protocol}, read)
				}
				require.Len(t, bus.recorded(), 1)
			})
		})
	}
}

// VALIDATES: the importer opens the table again after more refusals than the
// shared watcher takes, at its start and after it ran, and announces what changed
// in between.
// PREVENTS: a short lack of descriptors ending the importer until a restart.
func TestKernelImporterRecoversFromRefusedOpens(t *testing.T) {
	first := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	second := mainTableAdd(replayPrefixB, "192.0.2.2", 100)
	k := &fakeKernel{refuse: 5, routes: []routewatch.RouteEvent{first}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		pass(2 * time.Minute)
		require.Equal(t, 6, k.opensMade())
		require.True(t, bus.held(replayPrefixA))

		k.mu.Lock()
		k.refuse = 5
		k.mu.Unlock()
		k.drop(first)
		k.hold(second)
		k.send(func(routewatch.TableHandler) error { return errFakeClosed })
		pass(2 * time.Minute)
		require.Equal(t, 12, k.opensMade())
		require.False(t, bus.held(replayPrefixA))
		require.True(t, bus.held(replayPrefixB))
	})
}

// VALIDATES: a route replaced by another is dropped, and the removal of the new
// one then withdraws the prefix.
// PREVENTS: a replaced route announced for ever.
func TestKernelImporterForgetsAReplacedRoute(t *testing.T) {
	old := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	renewed := mainTableAdd(replayPrefixA, "192.0.2.2", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{old}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.drop(old)
		k.hold(renewed)
		k.sendEvent(placed(renewed, routewatch.PlacementReplaces))
		pass(settled)
		require.Equal(t, []announcement{
			added(replayPrefixA, "192.0.2.1", 100),
			added(replayPrefixA, "192.0.2.2", 100),
		}, bus.recorded())

		k.drop(renewed)
		k.sendEvent(removalOf(renewed))
		synctest.Wait()
		require.False(t, bus.held(replayPrefixA))
	})
}

// VALIDATES: a route replaced by one the importer skips is withdrawn.
// PREVENTS: the replaced route announced for ever: the only event of it is an add
// of the other protocol.
func TestKernelImporterWithdrawsARouteReplacedByASkippedOne(t *testing.T) {
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		skipped := placed(route, routewatch.PlacementReplaces)
		skipped.Protocol = rtprotKernel
		k.drop(route)
		k.sendEvent(skipped)
		pass(settled)
		require.False(t, bus.held(replayPrefixA))
	})
}

// VALIDATES: with a static and an advertised default route of one metric, the
// static one replaced and its replacement deleted before the importer looks leave
// the advertised one announced, and the prefix is never withdrawn.
// PREVENTS: a guess at the replaced route that removes the one still in use.
func TestKernelImporterKeepsTheRouteAReplacementSpared(t *testing.T) {
	static := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	renewed := mainTableAdd(replayPrefixV6, "2001:db8::2", 1024)
	advertised := mainTableAdd(replayPrefixV6, "2001:db8::a", 1024)
	advertised.Protocol = 9 // RTPROT_RA
	k := &fakeKernel{routes: []routewatch.RouteEvent{static, advertised}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.drop(static)
		k.sendEvent(placed(renewed, routewatch.PlacementReplaces))
		k.sendEvent(removalOf(renewed))
		pass(settled)
		require.Equal(t, added(replayPrefixV6, "2001:db8::a", 1024), lastAnnounced(t, bus))
		require.Zero(t, withdrawals(bus))
	})
}

// VALIDATES: a route that a read lists after the event of its removal is dropped
// again by the reads that follow.
// PREVENTS: a message the kernel filled before the removal reviving the route.
func TestKernelImporterDropsARouteListedOutOfDate(t *testing.T) {
	route := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	k := &fakeKernel{}
	k.answer = func(n int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if n != 2*listsNeeded-1 {
			return routes, false, nil
		}
		// The last read of the start: the kernel adds the route, fills the answer,
		// removes the route, and then queues the answer.
		if !read.v6 {
			return nil, false, errors.New("BUG: the last read of the start is not of IPv6")
		}
		k.sendEvent(placed(route, routewatch.PlacementLast))
		k.sendEvent(removalOf(route))
		return []routewatch.RouteEvent{route}, false, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		require.Equal(t, 2, withdrawals(bus), "one for the event, one for the listed route")
		require.False(t, bus.held(replayPrefixV6))
	})
}

// VALIDATES: after lost events, a read that passes over a route the kernel still
// has does not withdraw it.
// PREVENTS: a live IPv6 route withdrawn with nothing to announce it again.
func TestKernelImporterKeepsARouteOneReadMissed(t *testing.T) {
	route := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	missed := false
	k.answer = func(n int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if n >= 2*listsNeeded && read.v6 && !missed {
			missed = true
			return nil, true, nil
		}
		return routes, false, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.send(func(routewatch.TableHandler) error { return routewatch.ErrEventsLost })
		pass(settled)
		require.True(t, missed)
		require.Equal(t, []announcement{added(replayPrefixV6, "2001:db8::1", 1024)}, bus.recorded())
	})
}

// VALIDATES: reads that may have passed over a route are made again until one
// cannot have, and the route is then announced.
// PREVENTS: a route present at the start never announced, because others were
// removed during each of the first reads.
func TestKernelImporterReadsAgainWhileARouteMayBeMissed(t *testing.T) {
	route := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	reads := 0
	k.answer = func(_ int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if !read.v6 {
			return routes, false, nil
		}
		reads++
		if reads <= listsNeeded+1 {
			return nil, true, nil
		}
		return routes, false, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		require.True(t, bus.held(replayPrefixV6))
		require.Equal(t, listsNeeded+2, reads)
	})
}

// VALIDATES: after lost events the importer reads on the table it has open,
// withdraws the route that vanished, keeps the one that stayed without a word, and
// announces the new one.
// PREVENTS: a change nobody told of never noticed.
func TestKernelImporterReconcilesAfterLostEvents(t *testing.T) {
	gone := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	kept := mainTableAdd(replayPrefixB, "192.0.2.2", 200)
	k := &fakeKernel{routes: []routewatch.RouteEvent{gone, kept}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.drop(gone)
		k.hold(mainTableAdd(replayPrefixV6, "2001:db8::1", 1024))
		k.send(func(routewatch.TableHandler) error { return routewatch.ErrEventsLost })
		pass(settled)

		require.Len(t, bus.recorded(), 4, "two adds, then one add and one withdrawal")
		require.False(t, bus.held(replayPrefixA))
		require.True(t, bus.held(replayPrefixB))
		require.True(t, bus.held(replayPrefixV6))
		require.Equal(t, 1, k.opensMade())
	})
}

// VALIDATES: a read that fails drops nothing, however often, and the first that
// succeeds decides.
// PREVENTS: every route withdrawn because the kernel refused to answer.
func TestKernelImporterDropsNothingOnAFailedRead(t *testing.T) {
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	var failing atomic.Bool
	failing.Store(true)
	k.answer = func(n int, _ tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if n >= 2*listsNeeded && failing.Load() {
			return nil, false, errFakeRefused
		}
		return routes, false, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.changeLink(route)
		pass(time.Minute)
		require.True(t, bus.held(replayPrefixA))
		require.Greater(t, len(k.readsMade()), 2*listsNeeded+2)

		failing.Store(false)
		pass(settled)
		require.False(t, bus.held(replayPrefixA))
	})
}
