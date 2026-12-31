// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Related: backend_linux.go -- listZeRoutes

//go:build linux

package fibkernel

import (
	"net"
	"testing"

	"github.com/vishvananda/netlink"
)

// interruptedListHandle is a kernel whose route table changes while the first
// dumps are read: each of those lacks a route and says that it was interrupted.
type interruptedListHandle struct {
	netlinkHandle
	routes      []netlink.Route
	interrupted int
	dumps       int
}

func (h *interruptedListHandle) RouteListFiltered(int, *netlink.Route, uint64) ([]netlink.Route, error) {
	h.dumps++
	if h.dumps <= h.interrupted {
		return h.routes[:1], netlink.ErrDumpInterrupted
	}
	return h.routes, nil
}

// VALIDATES: a listing of Ze's routes that was read while the table changed is read
// again, and one that is always interrupted is an error with no route.
// Method: a fake kernel that interrupts one dump, then one that interrupts all.
//
// PREVENTS: a planned restart on a router whose table changes that records no route
// at all, and so loses the forwarding state it promised to keep.
func TestInterruptedRouteListingIsReadAgain(t *testing.T) {
	var routes []netlink.Route
	for _, prefix := range []string{"198.51.100.0/24", "203.0.113.0/24"} {
		_, destination, err := net.ParseCIDR(prefix)
		if err != nil {
			t.Fatal(err)
		}
		routes = append(routes, netlink.Route{Dst: destination, Table: int(mainTableID), Protocol: rtprotZE})
	}

	once := &interruptedListHandle{routes: routes, interrupted: 1}
	listed, err := (&netlinkBackend{handle: once}).listZeRoutes()
	if err != nil {
		t.Fatalf("one interrupted dump: %v", err)
	}
	if len(listed) != len(routes) {
		t.Errorf("one interrupted dump: listed %v, want %d routes", listed, len(routes))
	}

	always := &interruptedListHandle{routes: routes, interrupted: 100}
	listed, err = (&netlinkBackend{handle: always}).listZeRoutes()
	if err == nil {
		t.Fatalf("every dump interrupted: listed %v, want an error", listed)
	}
}
