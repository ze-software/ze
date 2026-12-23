// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: wan_defaults.go -- defaultsWatch, under test
// Related: wan_defaults_test.go -- testRoutes, the routes and reads of a kernel

package ifacera

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/routewatch"
)

const (
	testLoIfindex = 1
	testRedTable  = 1001
	testBlueTable = 1002
)

var errTestSecondTable = errors.New("a table was opened while another was open")

// tablesOpened opens the tables of one kernel, and refuses a second one while the
// first is open. Only one follower at a time uses it.
type tablesOpened struct {
	kernel *testRoutes
	// numbers is the table of each opening, in order.
	numbers []uint32
	// overlapped says that two tables were open at once.
	overlapped bool
}

func (o *tablesOpened) open(number uint32) (defaultsTable, error) {
	if last := o.kernel.table; last != nil {
		select {
		case <-last.closed:
		default:
			o.overlapped = true
			return nil, errTestSecondTable
		}
	}
	o.numbers = append(o.numbers, number)
	return o.kernel.open()
}

// watchingTables runs body in a synctest bubble with a watch that follows no table yet.
// The kernel lists the routes of every table in each read, as Linux before 4.20 does.
func watchingTables(t *testing.T, k *testRoutes, body func(t *testing.T, w *defaultsWatch, opened *tablesOpened, log *bytes.Buffer)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		opened := &tablesOpened{kernel: k}
		log := &bytes.Buffer{}
		w := newDefaultsWatch("lan0", slog.New(slog.NewTextHandler(log, nil)), opened.open)
		defer w.stop()
		body(t, w, opened, log)
		require.False(t, opened.overlapped, "one table is open at a time")
	})
}

// VALIDATES: the WAN of a LAN in a network instance has a default route when the table
// of that instance holds one, whatever the main table holds, and the reverse for a LAN
// in none. The unreachable default route Ze puts in the table of an instance is none
// (RFC 7084 G-4). The answer is known when follow returns.
// PREVENTS: IPv6 hosts in an instance with no default router, and hosts sent to a
// router that has no way out for them.
// MUTATION: isDefaultIn without its look at the table holds the WAN for "only in main"
// and "outside, only in an instance"; a follow that ignores its table opens 254 for
// each member.
func TestWANDefaultsOfAnInstance(t *testing.T) {
	const wan = testWANIfindex
	for _, tc := range []struct {
		name   string
		table  uint32
		opens  uint32
		routes []routewatch.RouteEvent
		held   bool
	}{
		{"in its table", testRedTable, testRedTable, []routewatch.RouteEvent{listedDefault(wan, testRedTable)}, true},
		{"beside the unreachable one", testRedTable, testRedTable, []routewatch.RouteEvent{
			listedDefault(wan, testRedTable), listedDefault(testLoIfindex, testRedTable),
		}, true},
		{"no route", testRedTable, testRedTable, nil, false},
		{"only the unreachable one", testRedTable, testRedTable, []routewatch.RouteEvent{listedDefault(testLoIfindex, testRedTable)}, false},
		{"only in main", testRedTable, testRedTable, []routewatch.RouteEvent{listedDefault(wan, mainRouteTable)}, false},
		{"only in another instance", testRedTable, testRedTable, []routewatch.RouteEvent{listedDefault(wan, testBlueTable)}, false},
		{"outside, in main", 0, mainRouteTable, []routewatch.RouteEvent{listedDefault(wan, mainRouteTable)}, true},
		{"outside, only in an instance", 0, mainRouteTable, []routewatch.RouteEvent{listedDefault(wan, testRedTable)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			watchingTables(t, &testRoutes{routes: tc.routes}, func(t *testing.T, w *defaultsWatch, opened *tablesOpened, _ *bytes.Buffer) {
				w.follow(t.Context(), tc.table)
				require.Equal(t, tc.held, w.held.holds(wan))
				require.Equal(t, []uint32{tc.opens}, opened.numbers)
			})
		})
	}
}

// VALIDATES: a watch goes with its LAN from the main table to one instance, to another,
// and back when the instance is gone. It takes no route along, knows those of the new
// table when follow returns, follows their changes there, and has one table open.
// PREVENTS: a move that needs a restart, a Router Lifetime decided by the instance the
// LAN left, and a socket and a goroutine left behind by each move.
// MUTATION: a follow that returns while any table is followed stays on 254 and still
// holds the route in red; one that does not stop the old follower opens two at once.
func TestWANDefaultsMoveWithTheInterface(t *testing.T) {
	k := &testRoutes{routes: []routewatch.RouteEvent{listedDefault(testWANIfindex, mainRouteTable)}}
	watchingTables(t, k, func(t *testing.T, w *defaultsWatch, opened *tablesOpened, _ *bytes.Buffer) {
		w.follow(t.Context(), 0)
		require.True(t, w.held.holds(testWANIfindex))

		w.follow(t.Context(), testRedTable)
		require.False(t, w.held.holds(testWANIfindex), "red has no default route")
		marked(w.changed)
		k.set(listedDefault(testWANIfindex, mainRouteTable), listedDefault(testWANIfindex, testRedTable))
		k.sendEvent(listedDefault(testWANIfindex, testRedTable))
		elapse(time.Second)
		require.True(t, w.held.holds(testWANIfindex), "red has one now")
		require.True(t, marked(w.changed), "the send loop is told")

		w.follow(t.Context(), testBlueTable)
		require.False(t, w.held.holds(testWANIfindex), "blue has none")

		w.follow(t.Context(), 0)
		require.True(t, w.held.holds(testWANIfindex), "main still has its own")
		require.Equal(t, []uint32{mainRouteTable, testRedTable, testBlueTable, mainRouteTable}, opened.numbers)
	})
}

// VALIDATES: with no network instance, a watch opens the main table once and reads it
// once, however often the sender is given a new spec.
// PREVENTS: a socket or a dump of the table for each lease renewal.
// MUTATION: a follow without its look at the table followed opens it five times.
func TestWANDefaultsOpenOneTableWithNoInstance(t *testing.T) {
	k := &testRoutes{routes: []routewatch.RouteEvent{listedDefault(testWANIfindex, mainRouteTable)}}
	watchingTables(t, k, func(t *testing.T, w *defaultsWatch, opened *tablesOpened, _ *bytes.Buffer) {
		for range 5 {
			w.follow(t.Context(), 0)
			elapse(time.Minute)
		}
		require.Equal(t, []uint32{mainRouteTable}, opened.numbers)
		require.Equal(t, 1, k.readsMade())
		require.True(t, w.held.holds(testWANIfindex))
	})
}

// VALIDATES: a table of an instance that cannot be read warns once, holds no route, and
// stands as a warning until the LAN goes to a table that can be read.
// PREVENTS: ze doctor naming a table that no LAN uses, and a log line for each try.
// MUTATION: follow of defaultsFollower without its deferred ClearWarning leaves the
// warning of the first table standing.
func TestWANDefaultsWarnOnceForTheTableOfAnInstance(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	k := &testRoutes{refuse: 3, routes: []routewatch.RouteEvent{listedDefault(testWANIfindex, testRedTable)}}
	watchingTables(t, k, func(t *testing.T, w *defaultsWatch, _ *tablesOpened, log *bytes.Buffer) {
		w.follow(t.Context(), testRedTable)
		elapse(4 * time.Second) // tries at 0, 1 and 3 seconds
		require.False(t, w.held.holds(testWANIfindex))
		require.Len(t, report.Warnings(), 1)
		require.Equal(t, 1, bytes.Count(log.Bytes(), []byte("level=WARN")))

		w.follow(t.Context(), 0)
		require.Empty(t, report.Warnings())
	})
}
