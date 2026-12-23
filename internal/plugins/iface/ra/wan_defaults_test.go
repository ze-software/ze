// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: wan_defaults.go -- the follower under test

package ifacera

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/routewatch"
)

const (
	testWANIfindex   = 7
	testOtherIfindex = 8
)

var (
	errTestRefused = errors.New("too many open files")
	errTestClosed  = errors.New("the table is closed")
)

// listedDefault is an IPv6 default route of table through ifindex, as a read
// gives it.
func listedDefault(ifindex int, table uint32) routewatch.RouteEvent {
	return routewatch.RouteEvent{
		Prefix:     netip.MustParsePrefix("::/0"),
		NextHop:    netip.MustParseAddr("fe80::1"),
		Metric:     1024,
		TableID:    table,
		OutIfindex: ifindex,
		Action:     routewatch.ActionAdd,
	}
}

func removalOf(ev routewatch.RouteEvent) routewatch.RouteEvent {
	ev.Action = routewatch.ActionRemove
	return ev
}

// testRoutes holds the routes of a main table, and answers the follower's reads.
type testRoutes struct {
	// answer, when set, answers read number n (from 0) in place of the routes held.
	answer func(n int, h routewatch.TableHandler)
	// readCost is how long the answer to a read takes.
	readCost time.Duration

	mu     sync.Mutex
	routes []routewatch.RouteEvent
	// flushing is the routes of a link that changed. They stay readable until the
	// follower waits for the change.
	flushing []routewatch.RouteEvent
	refuse   int
	opens    int
	reads    int
	table    *testTable
}

type testTable struct {
	routes *testRoutes
	queue  chan func(routewatch.TableHandler) error
	closed chan struct{}
	once   sync.Once
}

func (k *testRoutes) open() (defaultsTable, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.opens++
	if k.refuse > 0 {
		k.refuse--
		return nil, errTestRefused
	}
	k.table = &testTable{
		routes: k,
		queue:  make(chan func(routewatch.TableHandler) error, 4096),
		closed: make(chan struct{}),
	}
	return k.table, nil
}

// set replaces the routes held, with no message.
func (k *testRoutes) set(routes ...routewatch.RouteEvent) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.routes = routes
}

func (k *testRoutes) send(message func(routewatch.TableHandler) error) {
	k.mu.Lock()
	table := k.table
	k.mu.Unlock()
	table.queue <- message
}

func (k *testRoutes) sendEvent(ev routewatch.RouteEvent) {
	k.send(func(h routewatch.TableHandler) error {
		h.RouteChanged(ev)
		return nil
	})
}

func (k *testRoutes) readsMade() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.reads
}

func (k *testRoutes) opensMade() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.opens
}

func (f *testTable) Close() { f.once.Do(func() { close(f.closed) }) }

func (f *testTable) AwaitLinkChanges() error {
	k := f.routes
	k.mu.Lock()
	defer k.mu.Unlock()
	k.routes = slices.DeleteFunc(slices.Clone(k.routes), func(ev routewatch.RouteEvent) bool {
		return slices.Contains(k.flushing, ev)
	})
	k.flushing = nil
	return nil
}

func (f *testTable) ReadRoutes(ipv6 bool, protocol int) error {
	if !ipv6 || protocol != routewatch.ProtocolAny {
		return errors.New("the follower read something else than the IPv6 main table")
	}
	k := f.routes
	k.mu.Lock()
	n := k.reads
	k.reads++
	found := slices.Clone(k.routes)
	k.mu.Unlock()
	f.queue <- func(h routewatch.TableHandler) error {
		time.Sleep(k.readCost)
		if k.answer != nil {
			k.answer(n, h)
			return nil
		}
		list(h, false, found...)
		return nil
	}
	return nil
}

// list gives h a whole answer.
func list(h routewatch.TableHandler, mayMiss bool, routes ...routewatch.RouteEvent) {
	for _, ev := range routes {
		h.RouteListed(ev)
	}
	h.ReadEnded(mayMiss, nil)
}

func (f *testTable) Receive(wait time.Duration, h routewatch.TableHandler) error {
	var expired <-chan time.Time
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-f.closed:
		return errTestClosed
	case message := <-f.queue:
		return message(h)
	case <-expired:
		return routewatch.ErrNoMessage
	}
}

// watch is a follower under test and what it signaled.
type watch struct {
	defaults          *wanDefaults
	changed, answered chan struct{}
	log               *bytes.Buffer
}

func (w *watch) warnings() int { return strings.Count(w.log.String(), "level=WARN") }

// watching runs body in a synctest bubble, beside a follower of k that had a
// second to start.
func watching(t *testing.T, k *testRoutes, body func(t *testing.T, w *watch)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &watch{
			defaults: newWANDefaults(), log: &bytes.Buffer{},
			changed: make(chan struct{}, 1), answered: make(chan struct{}, 1),
		}
		f := &defaultsFollower{
			lan: "lan0", log: slog.New(slog.NewTextHandler(w.log, nil)), open: k.open, table: mainRouteTable, defaults: w.defaults,
			changed: w.changed, answered: w.answered, done: make(chan struct{}),
		}
		ctx, cancel := context.WithCancel(t.Context())
		go f.follow(ctx)
		defer func() {
			cancel()
			<-f.done
		}()
		elapse(defaultsReopenMin / 2)
		body(t, w)
	})
}

// elapse lets d go by, and everything due in it happen.
func elapse(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func marked(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// VALIDATES: the first read holds the IPv6 default routes of the main table alone,
// answers the sender, signals the change, and is the only read while nothing changes.
// PREVENTS: a first advertisement with Router Lifetime 0 while the WAN has its
// default route, and a full table read again and again.
func TestWANDefaultsHoldWhatTheKernelHadAtTheStart(t *testing.T) {
	prefix := listedDefault(testOtherIfindex, mainRouteTable)
	prefix.Prefix = netip.MustParsePrefix("2001:db8::/32")
	k := &testRoutes{routes: []routewatch.RouteEvent{
		listedDefault(testWANIfindex, mainRouteTable), listedDefault(testOtherIfindex, 100), prefix,
	}}
	watching(t, k, func(t *testing.T, w *watch) {
		require.True(t, marked(w.answered))
		require.True(t, marked(w.changed))
		require.True(t, w.defaults.holds(testWANIfindex))
		require.False(t, w.defaults.holds(testOtherIfindex))
		elapse(time.Hour)
		require.Equal(t, 1, k.readsMade())
		require.False(t, marked(w.changed))
	})
}

// VALIDATES: each thing that can make the held routes wrong is followed by a read
// that puts them right, at once when none was made just before (RFC 7084 G-5).
// PREVENTS: a Router Lifetime above 0 for a default route that is gone, or 0 while
// the WAN has one.
func TestWANDefaultsReadAgain(t *testing.T) {
	old := listedDefault(testWANIfindex, mainRouteTable)
	replacement := listedDefault(testOtherIfindex, mainRouteTable)
	replacement.Placement = routewatch.PlacementReplaces
	for _, tc := range []struct {
		name   string
		change func(k *testRoutes)
		// wan and other say which devices are held afterwards.
		wan, other bool
	}{
		{"removed", func(k *testRoutes) {
			k.set()
			k.sendEvent(removalOf(old))
		}, false, false},
		{"added", func(k *testRoutes) {
			k.set(old, listedDefault(testOtherIfindex, mainRouteTable))
			k.sendEvent(listedDefault(testOtherIfindex, mainRouteTable))
		}, true, true},
		{"replaced, with no removal event", func(k *testRoutes) {
			k.set(replacement)
			k.sendEvent(replacement)
		}, false, true},
		{"one of two routes of one device removed", func(k *testRoutes) {
			second := old
			second.Metric = 2048
			k.set(second)
			k.sendEvent(removalOf(old))
		}, true, false},
		{"events lost", func(k *testRoutes) {
			k.set()
			k.send(func(routewatch.TableHandler) error { return routewatch.ErrEventsLost })
		}, false, false},
		{"dropped with its link, with no event", func(k *testRoutes) {
			k.mu.Lock()
			k.flushing = []routewatch.RouteEvent{old}
			k.mu.Unlock()
			k.send(func(h routewatch.TableHandler) error {
				h.LinkChanged(true)
				return nil
			})
		}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := &testRoutes{routes: []routewatch.RouteEvent{old}}
			watching(t, k, func(t *testing.T, w *watch) {
				require.True(t, w.defaults.holds(testWANIfindex))
				marked(w.changed)
				before := k.readsMade()
				tc.change(k)
				synctest.Wait()
				require.Equal(t, before+1, k.readsMade(), "the read is made at once")
				elapse(time.Second)
				require.Equal(t, tc.wan, w.defaults.holds(testWANIfindex))
				require.Equal(t, tc.other, w.defaults.holds(testOtherIfindex))
				require.Equal(t, !tc.wan || tc.other, marked(w.changed))
			})
		})
	}
}

// VALIDATES: a read made after lost events does not decide, because it can lose
// events itself: the one after it does.
// PREVENTS: a removal lost during that read, and the route held for good.
func TestWANDefaultsReadTwiceAfterLostEvents(t *testing.T) {
	route := listedDefault(testWANIfindex, mainRouteTable)
	k := &testRoutes{}
	k.answer = func(n int, h routewatch.TableHandler) {
		if n == 2 {
			list(h, false)
			return
		}
		list(h, false, route)
	}
	watching(t, k, func(t *testing.T, w *watch) {
		k.send(func(routewatch.TableHandler) error { return routewatch.ErrEventsLost })
		elapse(time.Second)
		require.Equal(t, 3, k.readsMade())
		require.False(t, w.defaults.holds(testWANIfindex))
	})
}

// VALIDATES: a default route that is removed after the read listed it, and before
// the read ends, is not held (RFC 7084 G-4). This is the race of a listing with the
// removal of what it lists.
// PREVENTS: a Router Lifetime above 0 until another change, for a route that is gone.
// MUTATION: a ReadEnded that applies a disturbed read holds the route.
func TestWANDefaultRemovedDuringARead(t *testing.T) {
	route := listedDefault(testWANIfindex, mainRouteTable)
	k := &testRoutes{}
	k.answer = func(n int, h routewatch.TableHandler) {
		if n > 0 {
			list(h, false)
			return
		}
		h.RouteListed(route)
		h.RouteChanged(removalOf(route))
		h.ReadEnded(false, nil)
	}
	watching(t, k, func(t *testing.T, w *watch) {
		require.Equal(t, 2, k.readsMade())
		require.False(t, w.defaults.holds(testWANIfindex))
		require.False(t, marked(w.changed), "the route was never held")
		require.True(t, marked(w.answered))
	})
}

// VALIDATES: every member of a multipath default route counts for its WAN.
// PREVENTS: Router Lifetime 0 on a LAN whose two WANs share one default route.
func TestWANDefaultsCountEveryMemberOfAMultipathRoute(t *testing.T) {
	route := listedDefault(0, mainRouteTable)
	route.NextHop = netip.Addr{}
	route.Multipath = &[]routewatch.Hop{
		{NextHop: netip.MustParseAddr("fe80::1"), OutIfindex: testWANIfindex},
		{NextHop: netip.MustParseAddr("fe80::2"), OutIfindex: testOtherIfindex},
	}
	k := &testRoutes{routes: []routewatch.RouteEvent{route}}
	watching(t, k, func(t *testing.T, w *watch) {
		require.True(t, w.defaults.holds(testWANIfindex))
		require.True(t, w.defaults.holds(testOtherIfindex))
	})
}

// VALIDATES: while every read may pass over a route, one that misses a default
// route drops it only when an event said that it went, and reading goes on at a
// tenth of the time until a read decides.
// PREVENTS: a live WAN taken from every host while BGP withdraws a full table, a
// lost WAN kept for as long as that lasts, and reads that take all the time.
func TestWANDefaultsWhenReadsMayMiss(t *testing.T) {
	route := listedDefault(testWANIfindex, mainRouteTable)
	k := &testRoutes{readCost: 200 * time.Millisecond}
	var mu sync.Mutex
	mayMiss := true
	k.answer = func(n int, h routewatch.TableHandler) {
		mu.Lock()
		defer mu.Unlock()
		if n == 0 {
			list(h, mayMiss, route)
			return
		}
		list(h, mayMiss)
	}
	watching(t, k, func(t *testing.T, w *watch) {
		before := k.readsMade()
		elapse(time.Minute)
		require.True(t, w.defaults.holds(testWANIfindex), "no event said that it went")
		require.InDelta(t, 30, k.readsMade()-before, 1)

		k.sendEvent(removalOf(route))
		elapse(5 * time.Second)
		require.False(t, w.defaults.holds(testWANIfindex))

		mu.Lock()
		mayMiss = false
		mu.Unlock()
		elapse(5 * time.Second)
		before = k.readsMade()
		elapse(time.Minute)
		require.Equal(t, before, k.readsMade())
	})
}

// VALIDATES: no change of a route that is not an IPv6 default route of the main
// table owes a read, and neither does a link change that hides no IPv6 loss.
// PREVENTS: a dump of a full IPv6 table for each BGP change.
func TestWANDefaultsReadNothingForOtherChanges(t *testing.T) {
	k := &testRoutes{}
	watching(t, k, func(t *testing.T, _ *watch) {
		bgp := listedDefault(testWANIfindex, mainRouteTable)
		bgp.Prefix = netip.MustParsePrefix("2001:db8::/32")
		ipv4 := listedDefault(testWANIfindex, mainRouteTable)
		ipv4.Prefix = netip.MustParsePrefix("0.0.0.0/0")
		for range 1000 {
			k.sendEvent(bgp)
			k.sendEvent(removalOf(bgp))
			k.sendEvent(ipv4)
			k.sendEvent(listedDefault(testWANIfindex, 100))
			synctest.Wait()
		}
		k.send(func(h routewatch.TableHandler) error {
			h.LinkChanged(false)
			return nil
		})
		elapse(time.Minute)
		require.Equal(t, 1, k.readsMade())
	})
}

// VALIDATES: a table that cannot be opened answers the sender, is logged once at
// WARN with the LAN's name, stands as a warning ze doctor shows, and is tried again
// until a read succeeds, which is logged and clears the warning.
// PREVENTS: a sender that never advertises, a log flood, and a Router Lifetime that
// stays 0 after the cause is gone.
func TestWANDefaultsSurviveATableThatCannotBeOpened(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	k := &testRoutes{refuse: 3, routes: []routewatch.RouteEvent{listedDefault(testWANIfindex, mainRouteTable)}}
	watching(t, k, func(t *testing.T, w *watch) {
		require.True(t, marked(w.answered))
		require.False(t, w.defaults.holds(testWANIfindex))
		standing := report.Warnings()
		require.Len(t, standing, 1)
		require.Equal(t, codeDoctorIfaceRADefaultRoutes, standing[0].Code)
		require.Equal(t, "lan0", standing[0].Subject)
		require.Contains(t, standing[0].Message, "Cause: "+errTestRefused.Error())
		elapse(10 * time.Second)
		require.Equal(t, 4, k.opensMade())
		require.True(t, w.defaults.holds(testWANIfindex))
		require.True(t, marked(w.changed))
		require.Equal(t, 1, w.warnings())
		require.Contains(t, w.log.String(), "iface=lan0")
		require.Contains(t, w.log.String(), "level=INFO")
		require.Empty(t, report.Warnings())
	})
}

// VALIDATES: a follower that stops while its table cannot be read takes its warning
// with it.
// PREVENTS: ze doctor reporting a LAN that no longer advertises.
func TestWANDefaultsStoppedClearsItsWarning(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	watching(t, &testRoutes{refuse: 100}, func(t *testing.T, _ *watch) {
		require.Len(t, report.Warnings(), 1)
	})
	require.Empty(t, report.Warnings())
}

// VALIDATES: a read that fails, a read that never ends and a table that ends are
// each followed by a new table, and what was held stays until it decides.
// PREVENTS: a sender that stops following its WAN, or withdraws it on an error.
func TestWANDefaultsOpenAnotherTableAfterAFailure(t *testing.T) {
	route := listedDefault(testWANIfindex, mainRouteTable)
	for _, tc := range []struct {
		name string
		// answer answers the second read, which a removal called for.
		answer func(h routewatch.TableHandler)
		change func(k *testRoutes)
		// until is when the failure is known.
		until time.Duration
	}{
		{"a read failed", func(h routewatch.TableHandler) { h.ReadEnded(false, errTestRefused) },
			func(k *testRoutes) { k.sendEvent(removalOf(route)) }, 0},
		{"a read never ended", func(routewatch.TableHandler) {},
			func(k *testRoutes) { k.sendEvent(removalOf(route)) }, defaultsReadTimeout},
		{"the table ended", func(h routewatch.TableHandler) { list(h, false) },
			func(k *testRoutes) {
				k.send(func(routewatch.TableHandler) error { return errTestClosed })
			}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := &testRoutes{}
			k.answer = func(n int, h routewatch.TableHandler) {
				switch n {
				case 0:
					list(h, false, route)
				case 1:
					tc.answer(h)
				default:
					list(h, false)
				}
			}
			watching(t, k, func(t *testing.T, w *watch) {
				tc.change(k)
				elapse(tc.until + defaultsReopenMin/2)
				require.Equal(t, 1, w.warnings())
				require.Equal(t, 1, k.opensMade())
				require.True(t, w.defaults.holds(testWANIfindex))
				elapse(defaultsReopenMin)
				require.Equal(t, 2, k.opensMade())
				require.False(t, w.defaults.holds(testWANIfindex))
			})
		})
	}
}
