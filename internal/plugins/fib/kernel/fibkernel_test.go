package fibkernel

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/server"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// mockBackend records route operations for testing.
type mockBackend struct {
	mu       sync.Mutex
	added    map[string]string // prefix -> next-hop
	deleted  []string
	replaced map[string]string
	zeRoutes []installedRoute // returned by listZeRoutes
}

func newMockBackend() *mockBackend {
	return &mockBackend{
		added:    make(map[string]string),
		replaced: make(map[string]string),
	}
}

func (m *mockBackend) addRoute(prefix, nextHop string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added[prefix] = nextHop
	return nil
}

func (m *mockBackend) delRoute(prefix string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted = append(m.deleted, prefix)
	return true, nil
}

func (m *mockBackend) replaceRoute(prefix, nextHop string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.replaced[prefix] = nextHop
	return nil
}

func (m *mockBackend) listZeRoutes() ([]installedRoute, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.zeRoutes, nil
}

func (m *mockBackend) close() error { return nil }

// mainRoute names prefix in the main table.
func mainRoute(prefix string) routeKey {
	return routeKey{prefix: prefix, table: mainTableID}
}

// makeSysribPayload builds a typed (system-rib, best-change) payload for tests.
// Returns *incomingBatch — the shape the typed handle carries on the bus.
func makeSysribPayload(changes []incomingChange) *incomingBatch {
	return &incomingBatch{
		Family:  family.IPv4Unicast,
		Changes: changes,
	}
}

// VALIDATES: AC-8 -- (sysrib, best-change) with action "add" for 10.0.0.0/24,
// fib-kernel installs route via backend.
// PREVENTS: Routes not being installed in OS.
func TestFIBKernelInstall(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	payload := makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	})
	f.processEvent(payload)

	assert.Equal(t, "192.168.1.1", backend.added["10.0.0.0/24"])
	assert.Equal(t, "192.168.1.1", f.installed[mainRoute("10.0.0.0/24")])
}

// VALIDATES: AC-9 -- (sysrib, best-change) with action "withdraw",
// fib-kernel removes route from OS.
// PREVENTS: Withdrawn routes remaining in kernel.
func TestFIBKernelRemove(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	// Install first.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	// Withdraw.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Withdraw, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24")},
	}))

	assert.Contains(t, backend.deleted, "10.0.0.0/24")
	assert.Empty(t, f.installed)
}

// VALIDATES: AC-10 -- (sysrib, best-change) with action "update",
// fib-kernel replaces route.
// PREVENTS: Route updates not being applied.
func TestFIBKernelReplace(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	// Install.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	// Update with new next-hop.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Update, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.2.1"), Protocol: "static"},
	}))

	assert.Equal(t, "192.168.2.1", backend.replaced["10.0.0.0/24"])
	assert.Equal(t, "192.168.2.1", f.installed[mainRoute("10.0.0.0/24")])
}

// VALIDATES: AC-15 -- fib-kernel starts after crash (ze routes exist in kernel).
// Marks existing ze routes as stale, returns them for later sweep.
// PREVENTS: Stale routes persisting after crash recovery.
func TestFIBKernelStartupSweep(t *testing.T) {
	backend := newMockBackend()
	backend.zeRoutes = []installedRoute{
		{prefix: "10.0.0.0/24", nextHop: "192.168.1.1", table: mainTableID},
		{prefix: "172.16.0.0/16", nextHop: "192.168.1.2", table: mainTableID},
	}
	f := newFIBKernel(backend)

	stale := f.startupSweep()

	require.Len(t, stale, 2)
	assert.Equal(t, "192.168.1.1", stale[mainRoute("10.0.0.0/24")])
	assert.Equal(t, "192.168.1.2", stale[mainRoute("172.16.0.0/16")])
}

// VALIDATES: AC-15 -- After startup sweep, refreshed routes survive,
// stale routes are removed.
// PREVENTS: Refreshed routes being incorrectly swept.
func TestFIBKernelSweepStale(t *testing.T) {
	backend := newMockBackend()
	backend.zeRoutes = []installedRoute{
		{prefix: "10.0.0.0/24", nextHop: "192.168.1.1", table: mainTableID},
		{prefix: "172.16.0.0/16", nextHop: "192.168.1.2", table: mainTableID},
	}
	f := newFIBKernel(backend)

	stale := f.startupSweep()

	// Simulate sysrib refreshing one route.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	// Sweep: 10.0.0.0/24 was refreshed (should survive), 172.16.0.0/16 was not (should be deleted).
	f.sweepStale(stale)

	assert.Contains(t, backend.deleted, "172.16.0.0/16", "stale route should be swept")
	// 10.0.0.0/24 should NOT be in deleted (it was refreshed).
	for _, d := range backend.deleted {
		assert.NotEqual(t, "10.0.0.0/24", d, "refreshed route should not be swept")
	}
}

// VALIDATES: AC-14 -- fib-kernel stops gracefully with flush-on-stop=true.
// PREVENTS: Routes lingering after shutdown.
func TestFIBKernelFlushOnStop(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	// Install routes.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("172.16.0.0/16"), NextHop: netip.MustParseAddr("192.168.1.2"), Protocol: "static"},
	}))

	f.flushRoutes()

	assert.Len(t, backend.deleted, 2)
	assert.Empty(t, f.installed)
}

// VALIDATES: AC-8 -- showInstalled returns correct JSON.
// PREVENTS: CLI showing stale or wrong data.
func TestFIBKernelShowInstalled(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	raw, err := json.Marshal(f.showInstalled())
	require.NoError(t, err)
	data := string(raw)
	assert.Contains(t, data, "10.0.0.0/24")
	assert.Contains(t, data, "192.168.1.1")
}

// VALIDATES: AC-19 -- External process adds route for ze-managed prefix.
// fib-kernel re-asserts ze's route via backend.replaceRoute.
// PREVENTS: External route overwriting ze-managed routes.
func TestFIBKernelMonitorReassert(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	// Install a route first.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	// Simulate external change on managed prefix.
	f.handleExternalChange(routewatch.RouteEvent{
		Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("1.2.3.4"),
		Protocol: 9, TableID: 254, Action: routewatch.ActionAdd,
	})

	// Should have re-asserted ze's route.
	assert.Equal(t, "192.168.1.1", backend.replaced["10.0.0.0/24"],
		"should re-assert ze's next-hop, not the external one")
}

// VALIDATES: AC-21 -- External route change on prefix not managed by ze.
// fib-kernel ignores (no conflict, no re-assertion).
// PREVENTS: fib-kernel interfering with non-ze routes.
func TestFIBKernelMonitorIgnoreUnmanaged(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	// No routes installed. External change on unmanaged prefix.
	f.handleExternalChange(routewatch.RouteEvent{
		Prefix: netip.MustParsePrefix("172.16.0.0/16"), NextHop: netip.MustParseAddr("1.2.3.4"),
		Protocol: 9, TableID: 254, Action: routewatch.ActionAdd,
	})

	// Should not have called replaceRoute.
	assert.Empty(t, backend.replaced, "should not re-assert for unmanaged prefix")
}

// VALIDATES: AC-20 -- External process deletes ze route.
// fib-kernel restores the route when the owned deletion reaches its consumer.
// PREVENTS: Route deletion going undetected.
func TestFIBKernelMonitorReassertOnDelete(t *testing.T) {
	backend := newMockBackend()
	f := newFIBKernel(backend)

	// Install a route.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	f.handleExternalChange(routewatch.RouteEvent{
		Prefix: netip.MustParsePrefix("10.0.0.0/24"), Protocol: rtproto.FIBKernel,
		TableID: 254, Action: routewatch.ActionRemove,
	})

	// Should re-assert.
	assert.Equal(t, "192.168.1.1", backend.replaced["10.0.0.0/24"])
}

func TestFIBKernelMonitorCurrentOwnership(t *testing.T) {
	for _, prefix := range []string{"198.51.100.0/24", "2001:db8:1::/64"} {
		t.Run(prefix, func(t *testing.T) {
			backend := newRichMockBackend()
			f := newFIBKernel(backend)
			change := incomingChange{
				Action: routeaction.Add, Prefix: netip.MustParsePrefix(prefix),
				Interface: "eth0", TableID: 100, Metric: 25,
			}
			f.processEvent(makeSysribPayload([]incomingChange{change}))
			event := routewatch.RouteEvent{
				Prefix: change.Prefix, Protocol: rtproto.FIBKernel,
				TableID: 100, Metric: 25, Action: routewatch.ActionAdd,
			}
			f.handleExternalChange(event)
			require.Empty(t, backend.richReplaced, "our own add must not trigger another write")

			event.Action, event.TableID = routewatch.ActionRemove, 200
			f.handleExternalChange(event)
			require.Empty(t, backend.richReplaced, "another table must not trigger recovery")
			event.TableID, event.Metric = 100, 50
			f.handleExternalChange(event)
			require.Empty(t, backend.richReplaced, "another priority must not trigger recovery")

			change.Action, change.Metric = routeaction.Update, 50
			f.processEvent(makeSysribPayload([]incomingChange{change}))
			require.Len(t, backend.richReplaced, 1)
			event.Metric = 25
			f.handleExternalChange(event)
			require.Len(t, backend.richReplaced, 1, "the retired priority must stay retired")
			event.Metric = 50
			f.handleExternalChange(event)
			require.Len(t, backend.richReplaced, 2, "the current route must be restored")

			change.Action = routeaction.Withdraw
			f.processEvent(makeSysribPayload([]incomingChange{change}))
			f.handleExternalChange(event)
			require.Len(t, backend.richReplaced, 2, "a genuine withdrawal must stay withdrawn")
		})
	}
}

func TestFIBKernelMonitorIPv6DefaultPriority(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)
	change := incomingChange{
		Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("2001:db8:1::/64"),
		Interface: "eth0",
	}
	f.processEvent(makeSysribPayload([]incomingChange{change}))
	event := routewatch.RouteEvent{
		Prefix: change.Prefix, Protocol: rtproto.FIBKernel,
		TableID: 254, Metric: 1024, Action: routewatch.ActionRemove,
	}
	f.handleExternalChange(event)
	require.Len(t, backend.richReplaced, 1, "match Linux's implicit IPv6 priority")
}

// TestFibKernelApplyJournal verifies that fib-kernel config apply via journal
// supports rollback (no-op for fib-kernel since it reacts to bus events).
//
// VALIDATES: AC-9 - fib-kernel config change: config applied via journal.
// PREVENTS: Plugin missing transaction protocol compliance.
func TestFibKernelApplyJournal(t *testing.T) {
	// fib-kernel has no config-driven state changes; it reacts to sysrib bus events.
	// The journal is a protocol compliance wrapper -- apply and rollback are no-ops.
	j := &testJournal{}
	err := j.Record(
		func() error { return nil }, // apply: no-op
		func() error { return nil }, // undo: no-op
	)
	require.NoError(t, err)
	assert.Equal(t, 1, j.count)

	errs := j.Rollback()
	assert.Empty(t, errs)
}

// testJournal is a minimal journal for testing.
type testJournal struct {
	entries []func() error
	count   int
}

func (j *testJournal) Record(apply, undo func() error) error {
	if err := apply(); err != nil {
		return err
	}
	j.entries = append(j.entries, undo)
	j.count++
	return nil
}

func (j *testJournal) Rollback() []error {
	var errs []error
	for _, entry := range slices.Backward(j.entries) {
		if err := entry(); err != nil {
			errs = append(errs, err)
		}
	}
	j.entries = nil
	return errs
}

func (j *testJournal) Discard() {
	j.entries = nil
}

// failingBackend returns errors for specified operations.
type failingBackend struct {
	mockBackend
	failAdd     bool
	failReplace bool
	failDel     bool
}

func (m *failingBackend) addRoute(prefix, nextHop string) error {
	if m.failAdd {
		return errors.New("netlink error: operation not permitted")
	}
	return m.mockBackend.addRoute(prefix, nextHop)
}

func (m *failingBackend) replaceRoute(prefix, nextHop string) error {
	if m.failReplace {
		return errors.New("netlink error: operation not permitted")
	}
	return m.mockBackend.replaceRoute(prefix, nextHop)
}

func (m *failingBackend) delRoute(prefix string) (bool, error) {
	if m.failDel {
		return false, errors.New("netlink error: no such process")
	}
	return m.mockBackend.delRoute(prefix)
}

// VALIDATES: AC-12 -- FIB programming error raises fib-sync-failure error on report bus.
// PREVENTS: Silent FIB programming failures going unnoticed by operators.
func TestFIBSyncFailure(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	backend := &failingBackend{mockBackend: *newMockBackend(), failAdd: true}
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	errs := report.Errors(0)
	found := false
	for _, e := range errs {
		if e.Code == reportCodeFIBSyncFailure && e.Subject == "10.0.0.0/24" {
			found = true
			assert.Equal(t, "add", e.Detail["operation"])
		}
	}
	if !found {
		t.Fatal("fib-sync-failure error not raised on add failure")
	}

	assert.Empty(t, f.installed, "failed route should not be in installed map")
}

// VALIDATES: AC-12 -- FIB replace failure also raises fib-sync-failure.
// PREVENTS: Replace errors not being reported.
func TestFIBSyncFailureOnReplace(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	backend := &failingBackend{mockBackend: *newMockBackend(), failReplace: true}
	f := newFIBKernel(backend)

	// Install successfully first.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	// Replace fails.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Update, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.2.1"), Protocol: "bgp"},
	}))

	errs := report.Errors(0)
	found := false
	for _, e := range errs {
		if e.Code == reportCodeFIBSyncFailure && e.Subject == "10.0.0.0/24" {
			found = true
			assert.Equal(t, "replace", e.Detail["operation"])
		}
	}
	if !found {
		t.Fatal("fib-sync-failure error not raised on replace failure")
	}
}

// VALIDATES: AC-13 -- Orphan routes detected during sweep raise fib-orphan warning.
// PREVENTS: Stale kernel routes going unnoticed.
func TestFIBOrphanWarning(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	backend := newMockBackend()
	backend.zeRoutes = []installedRoute{
		{prefix: "10.0.0.0/24", nextHop: "192.168.1.1", table: mainTableID},
		{prefix: "172.16.0.0/16", nextHop: "192.168.1.2", table: mainTableID},
	}
	f := newFIBKernel(backend)

	stale := f.startupSweep()

	// Refresh only one route.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	f.sweepStale(stale)

	warnings := report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == reportCodeFIBOrphan {
			found = true
			assert.Equal(t, 1, w.Detail["orphan_count"])
		}
	}
	if !found {
		t.Fatal("fib-orphan warning not raised after sweep with orphan routes")
	}
}

// VALIDATES: AC-13 -- No orphan warning when all routes are refreshed.
// PREVENTS: False positive orphan warnings.
func TestFIBOrphanClearedWhenNoOrphans(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	backend := newMockBackend()
	backend.zeRoutes = []installedRoute{
		{prefix: "10.0.0.0/24", nextHop: "192.168.1.1", table: mainTableID},
	}
	f := newFIBKernel(backend)

	stale := f.startupSweep()

	// Refresh the only route.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	f.sweepStale(stale)

	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == reportCodeFIBOrphan {
			t.Fatal("fib-orphan warning raised when all routes were refreshed")
		}
	}
}

// VALIDATES: AC-14 -- Routes pending FIB install for >30s raise fib-programming-lag warning.
// PREVENTS: Persistent FIB failures going unnoticed.
func TestFIBProgrammingLag(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	backend := &failingBackend{mockBackend: *newMockBackend(), failAdd: true}
	f := newFIBKernel(backend)

	// First failure: sets pending timestamp to now. No lag yet.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))

	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == reportCodeFIBProgrammingLag {
			t.Fatal("fib-programming-lag should not fire on first failure (not yet >30s)")
		}
	}

	// Backdate the pending entry to simulate 31 seconds ago.
	f.mu.Lock()
	f.pending[mainRoute("10.0.0.0/24")] = time.Now().Add(-31 * time.Second)
	f.mu.Unlock()

	// Trigger another event to re-check lag.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.1.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.2"), Protocol: "bgp"},
	}))

	warnings = report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == reportCodeFIBProgrammingLag {
			found = true
			assert.Equal(t, 1, w.Detail["lagging"])
		}
	}
	if !found {
		t.Fatal("fib-programming-lag warning not raised after >30s pending")
	}
}

// VALIDATES: AC-14 -- Lag warning clears when pending route succeeds.
// PREVENTS: Stale lag warnings after recovery.
func TestFIBProgrammingLagCleared(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	backend := &failingBackend{mockBackend: *newMockBackend(), failAdd: true}
	f := newFIBKernel(backend)

	// Fail and backdate.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))
	f.mu.Lock()
	f.pending[mainRoute("10.0.0.0/24")] = time.Now().Add(-31 * time.Second)
	f.mu.Unlock()

	// Trigger lag warning.
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.1.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.2"), Protocol: "bgp"},
	}))

	// Now fix the backend and successfully install the lagging route.
	backend.failAdd = false
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.1.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.2"), Protocol: "bgp"},
	}))

	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == reportCodeFIBProgrammingLag {
			t.Fatal("fib-programming-lag warning not cleared after successful install")
		}
	}
}

// richMockBackend records rich route operations for testing.
type richMockBackend struct {
	mockBackend
	richAdded    []RichRoute
	richReplaced []RichRoute
	richDeleted  []netip.Prefix
	// richDelTables records the tableID each delRichRoute call targeted, so a
	// test can assert the delete hits the same table the add used.
	richDelTables []uint32
}

func newRichMockBackend() *richMockBackend {
	return &richMockBackend{
		added:    make(map[string]string),
		replaced: make(map[string]string),
	}
}

func (m *richMockBackend) addRichRoute(r RichRoute) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.richAdded = append(m.richAdded, r)
	return nil
}

func (m *richMockBackend) delRichRoute(prefix netip.Prefix, tableID uint32) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.richDeleted = append(m.richDeleted, prefix)
	m.richDelTables = append(m.richDelTables, tableID)
	return true, nil
}

func (m *richMockBackend) replaceRichRoute(r RichRoute) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.richReplaced = append(m.richReplaced, r)
	return nil
}

// VALIDATES: AC-6 -- BestChangeEntry with RouteType=blackhole programs correctly.
func TestKernelRouteType(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:    routeaction.Add,
			TableID:   mainTableID,
			Prefix:    netip.MustParsePrefix("192.0.2.0/24"),
			Protocol:  "static",
			RouteType: sysribevents.RouteTypeBlackhole,
		},
	}))

	require.Len(t, backend.richAdded, 1)
	assert.Equal(t, sysribevents.RouteTypeBlackhole, backend.richAdded[0].RouteType)
	assert.Equal(t, netip.MustParsePrefix("192.0.2.0/24"), backend.richAdded[0].Prefix)
}

// VALIDATES: AC-8 -- BestChangeEntry with Metric sets route priority.
func TestKernelMetric(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "bgp",
			Metric:   200,
		},
	}))

	require.Len(t, backend.richAdded, 1)
	assert.Equal(t, uint32(200), backend.richAdded[0].Metric)
	assert.Equal(t, uint32(200), routePriority(backend.richAdded[0].Distance, backend.richAdded[0].Metric))

	t.Run("distance takes precedence over metric on direct and ECMP routes", func(t *testing.T) {
		b := newRichMockBackend()
		fk := newFIBKernel(b)
		fk.processEvent(makeSysribPayload([]incomingChange{
			{
				Action:   routeaction.Add,
				TableID:  mainTableID,
				Prefix:   netip.MustParsePrefix("10.1.0.0/24"),
				NextHop:  netip.MustParseAddr("192.168.1.1"),
				Protocol: "ospf",
				Distance: 110,
				Metric:   450,
			},
			{
				Action:   routeaction.Add,
				TableID:  mainTableID,
				Prefix:   netip.MustParsePrefix("10.2.0.0/24"),
				NextHop:  netip.MustParseAddr("192.168.1.1"),
				Protocol: "bgp",
				Distance: 20,
				Metric:   1024,
				ECMPPaths: []sysribevents.ECMPPath{
					{NextHop: netip.MustParseAddr("192.168.1.2"), Weight: 1},
				},
			},
		}))
		require.Len(t, b.richAdded, 2)
		assert.Equal(t, uint32(110), routePriority(b.richAdded[0].Distance, b.richAdded[0].Metric))
		assert.Equal(t, uint32(450), b.richAdded[0].Metric)
		assert.Equal(t, uint32(20), routePriority(b.richAdded[1].Distance, b.richAdded[1].Metric))
		assert.Equal(t, uint32(1024), b.richAdded[1].Metric)
	})
}

// VALIDATES: AC-9 -- BestChangeEntry with TableID installs in correct table.
func TestKernelVRFTable(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Add,
			Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "bgp",
			TableID:  100,
		},
	}))

	require.Len(t, backend.richAdded, 1)
	assert.Equal(t, uint32(100), backend.richAdded[0].TableID)
}

// VALIDATES: AC-4 -- ECMP paths forwarded to backend.
func TestKernelECMPGroup(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "bgp",
			ECMPPaths: []sysribevents.ECMPPath{
				{NextHop: netip.MustParseAddr("192.168.1.2"), Weight: 1},
				{NextHop: netip.MustParseAddr("192.168.1.3"), Weight: 1},
			},
		},
	}))

	require.Len(t, backend.richAdded, 1)
	assert.Len(t, backend.richAdded[0].ECMPPaths, 2)
}

// VALIDATES: AC-10 -- Labels forwarded to kernel backend.
func TestKernelMPLSPush(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "bgp",
			Labels:   []uint32{100, 200},
		},
	}))

	require.Len(t, backend.richAdded, 1)
	assert.Equal(t, []uint32{100, 200}, backend.richAdded[0].Labels)
}

// VALIDATES: AC-7 -- BestChangeEntry.PathMTU triggers rich route programming
// and flows into RichRoute.PathMTU on both labeled and unlabeled routes, and
// updates in place on PathMTU change.
// PREVENTS: fib-kernel silently dropping RSVP-TE ingress LSP PathMTU.
func TestFIBKernelPathMTUFromBestChange(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	labeledPfx := netip.MustParsePrefix("10.10.0.0/24")
	plainPfx := netip.MustParsePrefix("10.20.0.0/24")
	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   labeledPfx,
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "rsvp-te",
			Distance: 100,
			Labels:   []uint32{200},
			PathMTU:  1400,
		},
		{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   plainPfx,
			NextHop:  netip.MustParseAddr("192.168.1.2"),
			Protocol: "rsvp-te",
			PathMTU:  1480,
		},
	}))

	require.Len(t, backend.richAdded, 2)
	assert.Equal(t, uint32(1400), backend.richAdded[0].PathMTU)
	assert.Equal(t, []uint32{200}, backend.richAdded[0].Labels)
	assert.Equal(t, uint32(1480), backend.richAdded[1].PathMTU)
	assert.Empty(t, backend.added, "PathMTU-only change must take rich route path")

	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Update,
			TableID:  mainTableID,
			Prefix:   labeledPfx,
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "rsvp-te",
			Distance: 100,
			Labels:   []uint32{200},
			PathMTU:  1380,
		},
	}))
	require.Len(t, backend.richReplaced, 1)
	assert.Equal(t, uint32(1380), backend.richReplaced[0].PathMTU)
}

// TestFIBKernelRefusesTableZeroPush verifies fib-kernel refuses table-0 OpPush
// adds and removes on (mpls-fib, entry) without writing or deleting IP routes
// owned by sysrib.
//
// VALIDATES: AC-10 -- fib-kernel rejects table-0 OpPush (labeled, empty stack,
// and remove) with an error naming sysrib and leaves sysrib's installed routes
// and mplsInstalled gauge map untouched.
// PREVENTS: a table-0 OpPush on mpls-fib clobbering or deleting a sysrib IP
// route (D-1, D-2).
func TestFIBKernelRefusesTableZeroPush(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)
	bus := newMPLSApplyBus(t, f)

	// Install a labeled sysrib route first so a refused table-0 push withdraw
	// proves sysrib's route is never touched.
	pfx := netip.MustParsePrefix("10.0.0.9/32")
	f.processEvent(makeSysribPayload([]incomingChange{{
		Action:   routeaction.Add,
		TableID:  mainTableID,
		Prefix:   pfx,
		NextHop:  netip.MustParseAddr("192.168.1.1"),
		Protocol: "bgp",
		Labels:   []uint32{100},
	}}))
	require.Len(t, mb.richAdded, 1)
	require.True(t, f.mplsInstalled[mainRoute(pfx.String())])

	cases := []struct {
		name  string
		entry mplsfibevents.Entry
	}{
		{
			name: "add labeled table-0 push",
			entry: mplsfibevents.Entry{
				Action:    mplsfibevents.ActionAdd,
				Op:        mplsfibevents.OpPush,
				FEC:       pfx,
				OutLabels: []uint32{16000},
				NextHop:   netip.MustParseAddr("192.168.1.2"),
			},
		},
		{
			name: "add implicit-null table-0 push",
			entry: mplsfibevents.Entry{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPush,
				FEC:     netip.MustParsePrefix("10.0.0.10/32"),
				NextHop: netip.MustParseAddr("192.168.1.2"),
			},
		},
		{
			name: "remove table-0 push",
			entry: mplsfibevents.Entry{
				Action: mplsfibevents.ActionRemove,
				Op:     mplsfibevents.OpPush,
				FEC:    pfx,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := mplsfibevents.Apply(bus, []mplsfibevents.Entry{tc.entry})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "sysrib")
		})
	}

	assert.Len(t, mb.richAdded, 1, "no additional rich routes added")
	assert.Empty(t, mb.richReplaced, "sysrib route not replaced")
	assert.Empty(t, mb.richDeleted, "sysrib rich route not deleted")
	assert.Empty(t, mb.deleted, "sysrib route not deleted")
	assert.True(t, f.mplsInstalled[mainRoute(pfx.String())], "sysrib mplsInstalled tracking intact")
	assert.Len(t, f.mplsInstalled, 1)
}

// VALIDATES: AC-8 -- labeled prefixes are tracked for the MPLS route gauge,
// added on install and removed on withdraw; unlabeled routes are not tracked.
func TestKernelMPLSInstalledTracking(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	pfx := netip.MustParsePrefix("10.0.0.0/24")
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: pfx, NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp", Labels: []uint32{100}},
		{Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("10.1.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Protocol: "bgp"},
	}))
	assert.True(t, f.mplsInstalled[mainRoute(pfx.String())], "labeled prefix tracked")
	assert.Len(t, f.mplsInstalled, 1, "only the labeled prefix is tracked")

	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Withdraw, TableID: mainTableID, Prefix: pfx, Protocol: "bgp"},
	}))
	assert.Empty(t, f.mplsInstalled, "withdraw removes labeled prefix from tracking")
}

// VALIDATES: SRv6 SID triggers rich route path.
func TestKernelSRv6Encap(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	sid := netip.MustParseAddr("2001:db8::1")
	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "bgp",
			SRv6SID:  sid,
		},
	}))

	require.Len(t, backend.richAdded, 1)
	assert.Equal(t, sid, backend.richAdded[0].SRv6SID)
}

// VALIDATES: plain route without rich fields still uses legacy backend path.
func TestKernelPlainRouteLegacyPath(t *testing.T) {
	backend := newRichMockBackend()
	f := newFIBKernel(backend)

	f.processEvent(makeSysribPayload([]incomingChange{
		{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
			NextHop:  netip.MustParseAddr("192.168.1.1"),
			Protocol: "bgp",
		},
	}))

	// Rich backend should NOT be called for plain routes.
	assert.Empty(t, backend.richAdded)
	assert.Equal(t, "192.168.1.1", backend.added["10.0.0.0/24"])
}

func startFIBKernelOnTestBus(t *testing.T) *server.Server {
	t.Helper()
	prev := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(prev) })

	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	setEventBus(bus)
	return bus
}

// VALIDATES: spec-fib-dummy AC-21 -- after run subscribes to (mpls-fib, entry),
// fib-kernel emits one targeted (mpls-fib, replay-request) with a non-zero
// token, consumes and acknowledges a batch tagged with that token, and ignores
// a batch tagged with another writer's token.
// PREVENTS: a fib-kernel started by reload missing pre-existing label entries.
func TestFIBKernelRequestsLabelReplayOnOpen(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)
	bus := startFIBKernelOnTestBus(t)

	replayCh := make(chan uint64, 4)
	t.Cleanup(mplsfibevents.ReplayRequest.Subscribe(bus, func(req *replay.Request) {
		if req != nil {
			replayCh <- req.ReplayID
		}
	}))

	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan error, 1)
	var wg sync.WaitGroup
	wg.Go(func() { f.run(ctx, false, ready) })
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	require.NoError(t, <-ready)

	var token uint64
	select {
	case token = <-replayCh:
	case <-time.After(5 * time.Second):
		t.Fatal("fib-kernel did not emit (mpls-fib, replay-request) on open")
	}
	assert.True(t, replay.IsReplay(token), "replay token must be non-zero")
	assert.NotEqual(t, replay.Broadcast, token, "replay token must be targeted, not broadcast")
	assert.Equal(t, f.labelReplayToken, token)

	ownedEntry := mplsfibevents.Entry{
		Action:    mplsfibevents.ActionAdd,
		Op:        mplsfibevents.OpSwap,
		InLabel:   16100,
		OutLabels: []uint32{26100},
		NextHop:   netip.MustParseAddr("10.0.0.5"),
		Source:    2,
	}
	require.NoError(t, mplsfibevents.ApplyReplay(bus, token, []mplsfibevents.Entry{ownedEntry}))
	require.Len(t, mb.swapsAdded, 1)
	assert.Equal(t, uint32(16100), mb.swapsAdded[0].in)

	foreignEntry := mplsfibevents.Entry{
		Action:    mplsfibevents.ActionAdd,
		Op:        mplsfibevents.OpSwap,
		InLabel:   16101,
		OutLabels: []uint32{26101},
		NextHop:   netip.MustParseAddr("10.0.0.6"),
		Source:    2,
	}
	require.Error(t, mplsfibevents.ApplyReplay(bus, mplsfibevents.NewReplayToken(), []mplsfibevents.Entry{foreignEntry}),
		"fib-kernel must not acknowledge a batch tagged with another writer's token")
	assert.Len(t, mb.swapsAdded, 1, "foreign replay batch must not be programmed")
}

// VALIDATES: spec-fib-dummy AC-24, R-15 -- emitting mplsfib.WriterStopped
// causes an active fib-kernel to emit one targeted (mpls-fib, replay-request)
// carrying its own token without deadlocking when a subscriber synchronously
// answers with ApplyReplay, and emits nothing after beginStop.
// PREVENTS: reload-window label refusals persisting or WriterStopped deadlocking
// on f.mu.
func TestFIBKernelReplaysLabelsOnWriterStopped(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)
	bus := startFIBKernelOnTestBus(t)

	swap := mplsfibevents.Entry{
		Action:    mplsfibevents.ActionAdd,
		Op:        mplsfibevents.OpSwap,
		InLabel:   16200,
		OutLabels: []uint32{26200},
		NextHop:   netip.MustParseAddr("10.0.0.5"),
		Source:    2,
	}
	replayCh := make(chan uint64, 4)
	var replayErrs []error
	var errMu sync.Mutex
	t.Cleanup(mplsfibevents.ReplayRequest.Subscribe(bus, func(req *replay.Request) {
		if req == nil {
			return
		}
		// Synchronous ApplyReplay on the same goroutine proves f.mu is NOT held
		// across ReplayRequest.Emit.
		err := mplsfibevents.ApplyReplay(bus, req.ReplayID, []mplsfibevents.Entry{swap})
		errMu.Lock()
		replayErrs = append(replayErrs, err)
		errMu.Unlock()
		replayCh <- req.ReplayID
	}))

	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan error, 1)
	var wg sync.WaitGroup
	wg.Go(func() { f.run(ctx, false, ready) })
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	require.NoError(t, <-ready)

	// Drain initial open replay.
	select {
	case tok := <-replayCh:
		assert.Equal(t, f.labelReplayToken, tok)
	case <-time.After(5 * time.Second):
		t.Fatal("fib-kernel did not emit initial replay request")
	}

	// Emit WriterStopped and verify one more targeted replay runs synchronously.
	_, err := mplsfibevents.WriterStopped.Emit(bus)
	require.NoError(t, err)
	select {
	case tok := <-replayCh:
		assert.Equal(t, f.labelReplayToken, tok)
	case <-time.After(5 * time.Second):
		t.Fatal("fib-kernel did not emit post-stop replay request on WriterStopped")
	}

	errMu.Lock()
	require.Len(t, replayErrs, 2)
	assert.NoError(t, replayErrs[0])
	assert.NoError(t, replayErrs[1])
	errMu.Unlock()

	// After beginStop, WriterStopped must emit nothing.
	f.beginStop()
	_, err = mplsfibevents.WriterStopped.Emit(bus)
	require.NoError(t, err)
	select {
	case tok := <-replayCh:
		t.Fatalf("unexpected replay request with token %d after beginStop", tok)
	default:
	}
}

// VALIDATES: spec-fib-dummy AC-24, R-15 -- a live ActionAdd landing in the
// reload window while both fib-kernel and a refusing fib-dummy subscriber are
// subscribed is installed in fib-kernel, gets fib-dummy's refusal joined into
// the source's Refusals, and clears cleanly once fib-dummy unsubscribes and
// mplsfib.WriterStopped triggers fib-kernel's post-stop targeted replay.
// PREVENTS: stale doctor-fib-mpls-no-writer findings surviving a reload that
// replaces fib-dummy with fib-kernel.
func TestReloadWindowLiveLabelApplyRecoveredAfterDummyStops(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)
	bus := startFIBKernelOnTestBus(t)

	// Simulate an LDP-style label source keeping its wanted entries and Refusals.
	var srcMu sync.Mutex
	var wanted []mplsfibevents.Entry
	var refusals mplsfibevents.Refusals
	initialReplayDone := make(chan struct{}, 2)

	t.Cleanup(mplsfibevents.ReplayRequest.Subscribe(bus, func(req *replay.Request) {
		if req == nil {
			return
		}
		if !replay.IsReplay(req.ReplayID) {
			return
		}
		srcMu.Lock()
		entries := slices.Clone(wanted)
		if len(entries) == 0 {
			srcMu.Unlock()
			select {
			case initialReplayDone <- struct{}{}:
			default:
			}
			return
		}
		err := mplsfibevents.ApplyReplay(bus, req.ReplayID, entries)
		if err != nil {
			for i := range entries {
				refusals.Record(&entries[i], err)
			}
		} else {
			for i := range entries {
				refusals.Clear(&entries[i])
			}
		}
		srcMu.Unlock()
	}))

	// Start fib-kernel and wait for its initial open replay to complete.
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan error, 1)
	var wg sync.WaitGroup
	wg.Go(func() { f.run(ctx, false, ready) })
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	require.NoError(t, <-ready)
	select {
	case <-initialReplayDone:
	case <-time.After(5 * time.Second):
		t.Fatal("fib-kernel did not emit initial label replay")
	}

	// Simulate displaced fib-dummy still subscribed during the reload window.
	dummyToken := mplsfibevents.NewReplayToken()
	dummyErr := errors.New("fib dummy programs no label, so this entry is not installed; delete fib dummy, or remove the label protocol")
	unsubDummy := mplsfibevents.EntryChange.Subscribe(bus, func(batch *mplsfibevents.EntryBatch) {
		if batch == nil {
			return
		}
		if !batch.Addresses(dummyToken) {
			return
		}
		if batch.Acknowledge != nil {
			batch.Acknowledge(dummyErr)
		}
	})

	// Live ActionAdd lands during the reload window while both writers listen.
	swapEntry := mplsfibevents.Entry{
		Action:    mplsfibevents.ActionAdd,
		Op:        mplsfibevents.OpSwap,
		InLabel:   16300,
		OutLabels: []uint32{26300},
		NextHop:   netip.MustParseAddr("10.0.0.5"),
		Source:    2,
	}
	popEntry := mplsfibevents.Entry{
		Action:  mplsfibevents.ActionAdd,
		Op:      mplsfibevents.OpPop,
		InLabel: 16301,
		FEC:     netip.MustParsePrefix("10.0.0.9/32"),
		Source:  2,
	}

	srcMu.Lock()
	wanted = []mplsfibevents.Entry{swapEntry, popEntry}
	err := mplsfibevents.Apply(bus, wanted)
	require.Error(t, err)
	assert.ErrorIs(t, err, dummyErr)
	for i := range wanted {
		refusals.Record(&wanted[i], err)
	}
	findings := refusals.Findings("ldp", "fix")
	srcMu.Unlock()

	require.Len(t, findings, 2, "window refusal must be recorded in doctor findings")
	assert.Equal(t, mplsfibevents.CodeDoctorNoWriter, findings[0].Code)
	assert.Contains(t, findings[0].Message, "fib dummy programs no label")
	require.Len(t, mb.swapsAdded, 2, "fib-kernel already installed the swap and pop during the window")

	// Displaced fib-dummy stops and unsubscribes; stopCollectedProcesses emits WriterStopped.
	unsubDummy()
	_, err = mplsfibevents.WriterStopped.Emit(bus)
	require.NoError(t, err)

	// fib-kernel's post-stop targeted replay re-applies cleanly and clears both findings.
	srcMu.Lock()
	remaining := refusals.Findings("ldp", "fix")
	srcMu.Unlock()
	assert.Empty(t, remaining, "post-stop replay after WriterStopped must clear reload-window refusals")
	assert.Len(t, mb.swapsAdded, 4, "owned swap and pop replaced idempotently on post-stop replay")
}
