// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: register.go -- runKernelPlugin, the entry point under test
// Related: follow_test.go -- fakeKernel
// Related: replay_test.go -- the recording bus and the route event builders

package kernel

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/ze"
)

// pluginStep bounds the wait for the plugin to announce its route, and for it to
// return.
const pluginStep = 5 * time.Second

// VALIDATES: when a reload removes the plugin, its entry point returns only after
// the importer withdrew what it announced, closed the kernel's table and gave up
// its replay subscription.
// METHOD: the plugin's own entry point runs beside an engine that says bye, as the
// plugin server does. What the bus holds is read at the moment it returns.
// PREVENTS: a removed plugin whose routes stay announced and whose importer goes
// on, beside the one a second start brings.
func TestKernelPluginStopWithdrawsBeforeItReturns(t *testing.T) {
	type atReturn struct {
		code        int
		recorded    []announcement
		subscribers int
		tableClosed bool
	}
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			bus := newReplayBus()
			announced := make(chan struct{})
			var once sync.Once
			bus.onAnnounce = func(announcement) { once.Do(func() { close(announced) }) }
			useEventBus(t, bus)
			k := &fakeKernel{routes: []routewatch.RouteEvent{mainTableAdd(replayPrefixA, "192.0.2.1", 100)}}
			useTable(t, k.open)

			returned := make(chan atReturn, 1)
			engine := pluginengine.Start(t, transport, func(conn net.Conn) int {
				code := runKernelPlugin(conn)
				returned <- atReturn{
					code: code, recorded: bus.recorded(),
					subscribers: bus.replaySubscribers(), tableClosed: k.tableClosed(),
				}
				return code
			})
			select {
			case <-announced:
			case <-time.After(pluginStep):
				t.Fatal("the plugin did not announce the route the kernel holds")
			}

			require.NoError(t, engine.Bye(t.Context(), "removed"))

			var got atReturn
			select {
			case got = <-returned:
			case <-time.After(pluginStep):
				t.Fatal("the plugin did not return after the engine said bye")
			}
			require.Zero(t, got.code)
			require.Equal(t, []announcement{
				added(replayPrefixA, "192.0.2.1", 100),
				{action: redistevents.ActionRemove, prefix: replayPrefixA},
			}, got.recorded)
			require.Zero(t, got.subscribers)
			require.True(t, got.tableClosed)
		})
	}
}

// useEventBus gives the plugin bus until the test ends.
func useEventBus(t *testing.T, bus ze.EventBus) {
	t.Helper()
	previous := eventBusPtr.Swap(&bus)
	t.Cleanup(func() { eventBusPtr.Store(previous) })
}

// useTable makes every importer that starts before the test ends open its main
// table with open.
func useTable(t *testing.T, open func() (mainTable, error)) {
	t.Helper()
	previous := openTable
	openTable = open
	t.Cleanup(func() { openTable = previous })
}

// tableClosed reports whether the importer closed the table it opened last.
func (k *fakeKernel) tableClosed() bool {
	k.mu.Lock()
	table := k.table
	k.mu.Unlock()
	select {
	case <-table.closed:
		return true
	default:
		return false
	}
}
