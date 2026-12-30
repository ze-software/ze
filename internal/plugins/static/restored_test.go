// Design: docs/architecture/static-routes.md -- named-table routes after a VPP restart
// Related: restored.go -- reinstallAfterVPPRestart
// Related: backend_select_test.go -- recordingPlaneBackend and the candidate sections

package static

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/routingtable"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// connectionBackends opens a new backend instance each time, as each VPP
// connection has its own channel, and keeps them in order. refuse, while it is
// not nil, fails an open. Safe for concurrent use across the restore worker.
type connectionBackends struct {
	mu     sync.Mutex
	opened []*recordingPlaneBackend
	refuse error
}

func (c *connectionBackends) open(plane string) (routeBackend, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refuse != nil {
		return nil, c.refuse
	}
	b := &recordingPlaneBackend{plane: plane}
	c.opened = append(c.opened, b)
	return b, nil
}

func (c *connectionBackends) setRefuse(err error) {
	c.mu.Lock()
	c.refuse = err
	c.mu.Unlock()
}

func (c *connectionBackends) snapshot() []*recordingPlaneBackend {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.opened)
}

type restoredTestBus struct {
	mu     sync.Mutex
	nextID int
	subs   map[string]map[int]func(any)
}

var _ ze.EventBus = (*restoredTestBus)(nil)

func (b *restoredTestBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	key := namespace + "/" + eventType
	handlers := make([]func(any), 0, len(b.subs[key]))
	for _, fn := range b.subs[key] {
		handlers = append(handlers, fn)
	}
	b.mu.Unlock()
	for _, fn := range handlers {
		fn(payload)
	}
	return len(handlers), nil
}

func (b *restoredTestBus) Subscribe(namespace, eventType string, fn func(any)) func() {
	b.mu.Lock()
	if b.subs == nil {
		b.subs = make(map[string]map[int]func(any))
	}
	key := namespace + "/" + eventType
	if b.subs[key] == nil {
		b.subs[key] = make(map[int]func(any))
	}
	id := b.nextID
	b.nextID++
	b.subs[key][id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs[key], id)
		b.mu.Unlock()
	}
}

// commitNamedTableRoute applies the one route of testRoutingTableLNS on the
// data plane ifaceData selects.
func commitNamedTableRoute(t *testing.T, ifaceData string) (*routeManager, *connectionBackends) {
	t.Helper()
	routes, plane, found, err := verifyCandidateStaticWithDataPlane([]sdk.ConfigSection{
		{Root: routingtable.ConfigRoot, Data: testRoutingTableLNS},
		{Root: iface.ConfigRoot, Data: ifaceData},
	})
	if err != nil {
		t.Fatalf("verifyCandidateStaticWithDataPlane: %v", err)
	}
	if !found {
		t.Fatal("expected static section found")
	}

	backends := &connectionBackends{}
	rm := newRouteManager(nil)
	rm.setBackendOpener(backends.open)
	if err := rm.applyRoutesForDataPlane(routes, plane); err != nil {
		t.Fatalf("applyRoutesForDataPlane: %v", err)
	}
	if len(backends.opened) != 1 {
		t.Fatalf("the backend was opened %d time(s) at the commit, want 1", len(backends.opened))
	}
	if got := len(backends.opened[0].applied); got != 1 {
		t.Fatalf("the commit programmed %d route(s), want 1", got)
	}
	return rm, backends
}

// VALIDATES: R-5 "Ze puts back everything it had configured": after a VPP
// restart the named-table route is programmed on a new channel, and the channel
// of the ended connection is closed.
// PREVENTS: a named-table route lost for good at a VPP restart, or written to
// the channel of the connection that ended.
func TestStaticVPPRestartProgramsNamedTableRoutesAgain(t *testing.T) {
	rm, backends := commitNamedTableRoute(t, testIfaceVPP)

	rm.reinstallAfterVPPRestart()

	if len(backends.opened) != 2 {
		t.Fatalf("the backend was opened %d time(s), want 2", len(backends.opened))
	}
	before, after := backends.opened[0], backends.opened[1]
	if !before.closed {
		t.Error("the channel of the previous VPP connection is still open")
	}
	if len(before.applied) != 1 {
		t.Errorf("the previous channel received %d route(s), want 1", len(before.applied))
	}
	if len(after.applied) != 1 {
		t.Fatalf("the restarted VPP received %d route(s), want 1", len(after.applied))
	}
	if after.applied[0].Table != 100 {
		t.Errorf("the route is in table %d, want 100", after.applied[0].Table)
	}
	if skipped := rm.skippedRoutes(); len(skipped) != 0 {
		t.Errorf("skipped routes = %+v, want none", skipped)
	}
}

// VALIDATES: a route the restarted VPP did not take is listed as skipped, and
// the next restart programs it.
// PREVENTS: a route that is lost with nothing said, or that no later restart
// tries again.
func TestStaticVPPRestartRecordsARouteItCouldNotProgram(t *testing.T) {
	rm, backends := commitNamedTableRoute(t, testIfaceVPP)

	backends.refuse = staticVPPChannelError(errors.New("vpp: not connected"))
	rm.reinstallAfterVPPRestart()
	if skipped := rm.skippedRoutes(); len(skipped) != 1 {
		t.Fatalf("skipped routes = %+v, want the one VPP did not take", skipped)
	}

	backends.refuse = nil
	rm.reinstallAfterVPPRestart()
	if skipped := rm.skippedRoutes(); len(skipped) != 0 {
		t.Errorf("skipped routes = %+v after VPP took the route, want none", skipped)
	}
	if len(backends.opened) != 2 {
		t.Fatalf("the backend was opened %d time(s), want 2", len(backends.opened))
	}
	if got := len(backends.opened[1].applied); got != 1 {
		t.Errorf("the restarted VPP received %d route(s), want 1", got)
	}
}

// VALIDATES: a VPP reconnect changes nothing when the interfaces run on the
// Linux kernel.
// PREVENTS: kernel routes withdrawn or written twice because VPP restarted.
func TestStaticVPPRestartLeavesTheKernelPlaneAlone(t *testing.T) {
	rm, backends := commitNamedTableRoute(t, testIfaceKernel)

	rm.reinstallAfterVPPRestart()

	if len(backends.opened) != 1 {
		t.Fatalf("the backend was opened %d time(s), want 1", len(backends.opened))
	}
	kernel := backends.opened[0]
	if kernel.closed {
		t.Error("the kernel backend was closed")
	}
	if len(kernel.applied) != 1 {
		t.Errorf("the kernel received %d route(s), want 1", len(kernel.applied))
	}
	if len(kernel.removed) != 0 {
		t.Errorf("%d route(s) were removed from the kernel, want 0", len(kernel.removed))
	}
}

// VALIDATES: AC-12 -- a named-table static route skipped because VPP was not
// connected is programmed on the first VPP connection via
// iface.FollowDataplaneRestored with no commit, clearing skipped routes and
// doctor-static-route-skipped.
// PREVENTS: named-table static routes staying skipped after the first VPP
// connection until an operator commits again.
func TestStaticSkippedRouteGoesInAtTheFirstConnection(t *testing.T) {
	routes, plane, found, err := verifyCandidateStaticWithDataPlane([]sdk.ConfigSection{
		{Root: routingtable.ConfigRoot, Data: testRoutingTableLNS},
		{Root: iface.ConfigRoot, Data: testIfaceVPP},
	})
	if err != nil {
		t.Fatalf("verifyCandidateStaticWithDataPlane: %v", err)
	}
	if !found {
		t.Fatal("expected static section found")
	}

	backends := &connectionBackends{refuse: staticVPPChannelError(errors.New("vpp: not connected"))}
	rm := newRouteManager(nil)
	rm.setBackendOpener(backends.open)
	if err := rm.applyRoutesForDataPlane(routes, plane); err != nil {
		t.Fatalf("applyRoutesForDataPlane: %v", err)
	}
	if skipped := rm.skippedRoutes(); len(skipped) != 1 {
		t.Fatalf("skipped routes before first connect = %+v, want 1", skipped)
	}

	prevRM := activeRouteManager.Swap(rm)
	t.Cleanup(func() { activeRouteManager.Store(prevRM) })
	diags := checkRouteSkipped(registry.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("doctor diagnostics before first connect = %+v, want 1", diags)
	}
	if diags[0].Code != doctorCodeRouteSkipped {
		t.Fatalf("doctor code before first connect = %q, want %s", diags[0].Code, doctorCodeRouteSkipped)
	}

	bus := &restoredTestBus{}
	follower := iface.FollowDataplaneRestored(bus, rm.reinstallAfterVPPRestart)
	t.Cleanup(func() {
		follower.Stop()
		follower.Wait()
	})

	backends.setRefuse(nil)
	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventConnected, ""); err != nil {
		t.Fatalf("emit EventConnected: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(rm.skippedRoutes()) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if skipped := rm.skippedRoutes(); len(skipped) != 0 {
		t.Fatalf("skipped routes after first connect = %+v, want none", skipped)
	}
	opened := backends.snapshot()
	if len(opened) != 1 {
		t.Fatalf("opened backends = %d, want 1", len(opened))
	}
	if len(opened[0].applied) != 1 {
		t.Fatalf("applied routes = %+v, want 1 route", opened[0].applied)
	}
	if opened[0].applied[0].Table != 100 {
		t.Fatalf("applied route table = %d, want 100", opened[0].applied[0].Table)
	}
	if diags := checkRouteSkipped(registry.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("doctor diagnostics after first connect = %+v, want none", diags)
	}
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 (Phase 5) -- publishing
// vpp/adopted causes static via iface.FollowDataplaneRestored to open a fresh
// VPP channel and reapply named-table routes via reinstallAfterVPPRestart
// without withdrawing active routes, and Stop/Wait exits cleanly without
// leaking goroutines.
// PREVENTS: named-table VPP routes staying on a stale channel or missing
// reapply after form 1 adoption, or goroutine leaks on static shutdown.
func TestStaticVPPAdoptedReappliesNamedTableRoutes(t *testing.T) {
	rm, backends := commitNamedTableRoute(t, testIfaceVPP)
	t.Cleanup(rm.shutdown)

	baseline := runtime.NumGoroutine()
	bus := &restoredTestBus{}
	reapplied := make(chan struct{}, 1)
	follower := iface.FollowDataplaneRestored(bus, func() {
		rm.reinstallAfterVPPRestart()
		select {
		case reapplied <- struct{}{}:
		default:
		}
	})
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			follower.Stop()
			follower.Wait()
		}
	})

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "{}"); err != nil {
		t.Fatalf("emit EventAdopted: %v", err)
	}

	select {
	case <-reapplied:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for vpp/adopted reapply")
	}

	opened := backends.snapshot()
	if len(opened) != 2 {
		t.Fatalf("opened backends after vpp/adopted = %d, want 2", len(opened))
	}
	before, after := opened[0], opened[1]
	if !before.closed {
		t.Error("previous VPP channel is still open after vpp/adopted")
	}
	if len(before.removed) != 0 || len(after.removed) != 0 {
		t.Errorf("removed routes = (before=%d, after=%d), want (0, 0)", len(before.removed), len(after.removed))
	}
	if len(after.applied) != 1 || after.applied[0].Table != 100 {
		t.Fatalf("applied routes on fresh channel = %+v, want 1 route in table 100", after.applied)
	}
	if skipped := rm.skippedRoutes(); len(skipped) != 0 {
		t.Errorf("skipped routes = %+v, want none", skipped)
	}

	follower.Stop()
	follower.Wait()
	stopped = true

	if leaked := waitStaticGoroutineBaseline(baseline); leaked > 0 {
		t.Fatalf("FollowDataplaneRestored Stop/Wait leaked %d goroutine(s)", leaked)
	}

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "{}"); err != nil {
		t.Fatalf("emit EventAdopted after Stop: %v", err)
	}
	if got := len(backends.snapshot()); got != 2 {
		t.Fatalf("opened backends after Stop = %d, want 2", got)
	}
}

// adoptedChannelBackend wraps recordingPlaneBackend with an optional apply
// error so tests can leave a route unanswered on one VPP channel before
// vpp/adopted opens a fresh channel. Safe for concurrent use.
type adoptedChannelBackend struct {
	mu       sync.Mutex
	applyErr error
	inner    recordingPlaneBackend
}

func (b *adoptedChannelBackend) applyRoute(r staticRoute) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.applyErr != nil {
		return b.applyErr
	}
	return b.inner.applyRoute(r)
}

func (b *adoptedChannelBackend) removeRoute(r staticRoute) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.inner.removeRoute(r)
}

func (b *adoptedChannelBackend) listRoutes() ([]installedStaticRoute, error) {
	return nil, nil
}

func (b *adoptedChannelBackend) close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.inner.close()
}

func (b *adoptedChannelBackend) snapshot() (applied, removed []staticRoute, closed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.inner.applied), slices.Clone(b.inner.removed), b.inner.closed
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 (Phase 5a) -- publishing
// vpp/adopted settles unanswered named-table routes on a fresh VPP channel
// without withdrawing desired routes, and leaves the kernel data plane alone.
// PREVENTS: unknown VPP outcomes from while fenced staying unanswered after
// adoption, or kernel-plane named-table routes being touched on vpp/adopted.
func TestStaticVPPAdoptedSettlesUnansweredAndLeavesKernelAlone(t *testing.T) {
	t.Run("settles unanswered routes without withdrawing", func(t *testing.T) {
		routes, plane, found, err := verifyCandidateStaticWithDataPlane([]sdk.ConfigSection{
			{Root: routingtable.ConfigRoot, Data: testRoutingTableLNS},
			{Root: iface.ConfigRoot, Data: testIfaceVPP},
		})
		if err != nil {
			t.Fatalf("verifyCandidateStaticWithDataPlane: %v", err)
		}
		if !found {
			t.Fatal("expected static section found")
		}

		first := &adoptedChannelBackend{
			applyErr: fmt.Errorf("%w: fenced", errBackendReplyTimeout),
			inner:    recordingPlaneBackend{plane: plane},
		}
		second := &adoptedChannelBackend{
			inner: recordingPlaneBackend{plane: plane},
		}
		var openMu sync.Mutex
		opened := make([]*adoptedChannelBackend, 0, 2)

		rm := newRouteManager(nil)
		t.Cleanup(rm.shutdown)
		rm.setBackendOpener(func(string) (routeBackend, error) {
			openMu.Lock()
			defer openMu.Unlock()
			var next *adoptedChannelBackend
			if len(opened) == 0 {
				next = first
			} else {
				next = second
			}
			opened = append(opened, next)
			return next, nil
		})

		if err := rm.applyRoutesForDataPlane(routes, plane); err != nil {
			t.Fatalf("applyRoutesForDataPlane: %v", err)
		}
		if skipped := rm.skippedRoutes(); len(skipped) != 1 {
			t.Fatalf("skipped routes while fenced = %+v, want 1", skipped)
		}
		rm.mu.Lock()
		unansweredBefore := len(rm.unanswered.routes)
		rm.mu.Unlock()
		if unansweredBefore != 1 {
			t.Fatalf("unanswered routes before vpp/adopted = %d, want 1", unansweredBefore)
		}

		bus := &restoredTestBus{}
		reapplied := make(chan struct{}, 1)
		follower := iface.FollowDataplaneRestored(bus, func() {
			rm.reinstallAfterVPPRestart()
			select {
			case reapplied <- struct{}{}:
			default:
			}
		})
		t.Cleanup(func() {
			follower.Stop()
			follower.Wait()
		})

		if _, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "{}"); err != nil {
			t.Fatalf("emit EventAdopted: %v", err)
		}

		select {
		case <-reapplied:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for vpp/adopted settle reapply")
		}

		if skipped := rm.skippedRoutes(); len(skipped) != 0 {
			t.Fatalf("skipped routes after vpp/adopted = %+v, want none", skipped)
		}
		openMu.Lock()
		openedCount := len(opened)
		openMu.Unlock()
		if openedCount != 2 {
			t.Fatalf("opened backends = %d, want 2", openedCount)
		}
		_, firstRemoved, firstClosed := first.snapshot()
		if !firstClosed {
			t.Error("previous VPP channel is still open after vpp/adopted")
		}
		if len(firstRemoved) != 0 {
			t.Errorf("removed routes on first channel = %d, want 0", len(firstRemoved))
		}
		secondApplied, secondRemoved, _ := second.snapshot()
		if len(secondRemoved) != 0 {
			t.Errorf("removed routes on fresh channel = %d, want 0", len(secondRemoved))
		}
		if len(secondApplied) != 1 || secondApplied[0].Table != 100 {
			t.Fatalf("applied routes on fresh channel = %+v, want 1 route in table 100", secondApplied)
		}

		rm.mu.Lock()
		unansweredAfter := len(rm.unanswered.routes)
		rm.mu.Unlock()
		if unansweredAfter != 0 {
			t.Fatalf("unanswered routes after vpp/adopted = %d, want 0", unansweredAfter)
		}
	})

	t.Run("leaves kernel plane alone", func(t *testing.T) {
		rm, backends := commitNamedTableRoute(t, testIfaceKernel)
		t.Cleanup(rm.shutdown)

		bus := &restoredTestBus{}
		ran := make(chan struct{}, 1)
		follower := iface.FollowDataplaneRestored(bus, func() {
			rm.reinstallAfterVPPRestart()
			select {
			case ran <- struct{}{}:
			default:
			}
		})
		t.Cleanup(func() {
			follower.Stop()
			follower.Wait()
		})

		if _, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "{}"); err != nil {
			t.Fatalf("emit EventAdopted: %v", err)
		}
		select {
		case <-ran:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for vpp/adopted worker on kernel plane")
		}

		opened := backends.snapshot()
		if len(opened) != 1 {
			t.Fatalf("opened backends = %d, want 1", len(opened))
		}
		kernel := opened[0]
		if kernel.closed {
			t.Error("kernel backend was closed on vpp/adopted")
		}
		if len(kernel.applied) != 1 {
			t.Errorf("kernel applied = %d, want 1", len(kernel.applied))
		}
		if len(kernel.removed) != 0 {
			t.Errorf("kernel removed = %d, want 0", len(kernel.removed))
		}
	})
}
