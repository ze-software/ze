// Design: docs/architecture/static-routes.md -- named-table routes after a VPP restart
// Related: restored.go -- reinstallAfterVPPRestart
// Related: backend_select_test.go -- recordingPlaneBackend and the candidate sections

package static

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/routingtable"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// connectionBackends opens a new backend instance each time, as each VPP
// connection has its own channel, and keeps them in order. refuse, while it is
// not nil, fails an open.
type connectionBackends struct {
	opened []*recordingPlaneBackend
	refuse error
}

func (c *connectionBackends) open(plane string) (routeBackend, error) {
	if c.refuse != nil {
		return nil, c.refuse
	}
	b := &recordingPlaneBackend{plane: plane}
	c.opened = append(c.opened, b)
	return b, nil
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
