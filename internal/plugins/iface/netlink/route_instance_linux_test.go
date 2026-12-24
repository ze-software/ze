//go:build linux

// Design: docs/features/interfaces.md -- the routes and local addresses of a network instance
// Related: route_instance_linux.go -- the reads this file asks the kernel about

package ifacenetlink

import (
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-4a AC-12 against the kernel -- with one prefix in the main table
// and in the table of red, each reader answers from the table of its instance. A
// destination that only the main table reaches has no route in red, with the unreachable
// default route of the instance and without it.
// PREVENTS: a route of another table in a list, a lookup that falls through to the main
// table, and an address of one instance that counts as local to the other.
//
// MUTATION: have listInstanceRoutes or routesTo take the branch of the default instance
// for a named one, take isLocalTableType out, or take the test of route.Table out of
// routesTo.
func TestReadersOfInstanceTableNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	for _, v6 := range []bool{false, true} {
		if err := backend.ReplaceUnreachableDefault(redTable, v6); err != nil {
			t.Fatal(err)
		}
	}
	if err := backend.SetAdminUp("red"); err != nil {
		t.Fatal(err)
	}
	mainLink := vrftest.AddDummy(t, "main0", nil, "192.0.2.1/24")
	redLink := vrftest.AddDummy(t, "red0", readLink(t, "red"), "192.0.2.2/24")

	const shared, mainOnly = "198.51.100.0/24", "203.0.113.0/24"
	addRoute := func(destination string, link netlink.Link, table int) {
		t.Helper()
		prefix, err := netlink.ParseIPNet(destination)
		if err != nil {
			t.Fatal(err)
		}
		route := &netlink.Route{Dst: prefix, Gw: net.ParseIP("192.0.2.254"), LinkIndex: link.Attrs().Index, Table: table}
		if err := netlink.RouteAdd(route); err != nil {
			t.Fatalf("add %s to table %d: %v", destination, table, err)
		}
	}
	addRoute(shared, mainLink, 0)
	addRoute(mainOnly, mainLink, 0)
	addRoute(shared, redLink, int(redTable))

	registry, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "red", TableID: redTable}})
	if err != nil {
		t.Fatal(err)
	}
	red, err := registry.Ref("red")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []struct {
		instance   networkinstance.Ref
		device     string
		other      string
		own        string
		otherLocal string
	}{
		{networkinstance.Ref{}, "main0", "red0", "192.0.2.1", "192.0.2.2"},
		{red, "red0", "main0", "192.0.2.2", "192.0.2.1"},
	} {
		name := want.instance.Name()
		routes, err := backend.ListKernelRoutes(want.instance, "", 1000)
		if err != nil {
			t.Fatal(err)
		}
		if got := devicesOf(routes, shared); len(got) != 1 || got[0] != want.device {
			t.Errorf("%s has %s by %v, want %s alone", name, shared, got, want.device)
		}
		for i := range routes {
			if routes[i].Device == want.other {
				t.Errorf("the list of %s has a route of the other table: %+v", name, routes[i])
			}
			if routes[i].Destination == want.own+"/32" {
				t.Errorf("the list of %s has the route to its own address: %+v", name, routes[i])
			}
		}
		route, err := backend.RouteLookup(want.instance, netip.MustParseAddr("198.51.100.7"))
		if err != nil {
			t.Fatal(err)
		}
		if route["interface"] != want.device {
			t.Errorf("lookup in %s = %v, want %s", name, route, want.device)
		}
		for address, isLocal := range map[string]bool{want.own: true, want.otherLocal: false} {
			got, err := backend.AddressIsLocal(want.instance, netip.MustParseAddr(address))
			if err != nil {
				t.Fatal(err)
			}
			if got != isLocal {
				t.Errorf("%s is local to %s = %v, want %v", address, name, got, isLocal)
			}
		}
	}

	noRoute := func(state string) {
		t.Helper()
		destination := netip.MustParseAddr("203.0.113.7")
		if route, err := backend.RouteLookup(red, destination); !errors.Is(err, iface.ErrNoRouteInInstance) {
			t.Errorf("%s: red answered the route %v and the error %v, want ErrNoRouteInInstance", state, route, err)
		}
		isLocal, err := backend.AddressIsLocal(red, destination)
		if err != nil || isLocal {
			t.Errorf("%s: an address red does not reach is local = %v, error %v", state, isLocal, err)
		}
	}
	noRoute("with the unreachable default route")
	if err := backend.DeleteUnreachableDefault(redTable, false); err != nil {
		t.Fatal(err)
	}
	noRoute("without the unreachable default route")
}

// VALIDATES: an address that no route covers is not local, in the main table and in the
// table of red, for IPv4 and IPv6. So is one behind an unreachable, blackhole or prohibit
// route. None of them is a failed read. A lookup of the route still gives an error.
// PREVENTS: a DDoS victim behind such a route reported as a read that failed.
//
// MUTATION: AddressIsLocal: remove the test of endsWithoutPath (every row of the main table
// goes red), or take EACCES or EINVAL out of endsWithoutPath (prohibit or blackhole).
func TestAddressWithoutPathIsNotLocalNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	if err := backend.SetAdminUp("red"); err != nil {
		t.Fatal(err)
	}
	registry, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "red", TableID: redTable}})
	if err != nil {
		t.Fatal(err)
	}
	red, err := registry.Ref("red")
	if err != nil {
		t.Fatal(err)
	}

	covered := []struct {
		state     string
		routeType int
		addresses [2]string
	}{
		{"no route", 0, [2]string{"203.0.113.1", "2001:db8::1"}},
		{"unreachable", unix.RTN_UNREACHABLE, [2]string{"203.0.113.2", "2001:db8::2"}},
		{"blackhole", unix.RTN_BLACKHOLE, [2]string{"203.0.113.3", "2001:db8::3"}},
		{"prohibit", unix.RTN_PROHIBIT, [2]string{"203.0.113.4", "2001:db8::4"}},
	}
	for _, instance := range []networkinstance.Ref{{}, red} {
		for _, row := range covered {
			for _, text := range row.addresses {
				address := netip.MustParseAddr(text)
				if row.routeType != 0 {
					route := &netlink.Route{
						Dst:   &net.IPNet{IP: address.AsSlice(), Mask: net.CIDRMask(address.BitLen(), address.BitLen())},
						Type:  row.routeType,
						Table: int(instance.TableID()),
					}
					if err := netlink.RouteAdd(route); err != nil {
						t.Fatalf("add the %s route to %s in %s: %v", row.state, address, instance.Name(), err)
					}
				}
				isLocal, err := backend.AddressIsLocal(instance, address)
				if err != nil || isLocal {
					t.Errorf("%s, %s in %s: local = %v, error %v, want neither", row.state, address, instance.Name(), isLocal, err)
				}
				if route, err := backend.RouteLookup(instance, address); err == nil {
					t.Errorf("%s, %s in %s: the lookup answered %v, want an error", row.state, address, instance.Name(), route)
				}
			}
		}
	}
}

// devicesOf answers the device of each route to destination.
func devicesOf(routes []iface.KernelRoute, destination string) []string {
	var devices []string
	for i := range routes {
		if routes[i].Destination == destination {
			devices = append(devices, routes[i].Device)
		}
	}
	return devices
}
