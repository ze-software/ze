package iface

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSessionRouteNamesOwningProtocol gives the resolver what a data plane answers for a
// route the system RIB selected: the mark of the FIB writer, which is the same for every
// protocol.
//
// VALIDATES: RouteProtocol is the protocol whose path the Loc-RIB of that table selected
// for that prefix, and is empty when the Loc-RIB cannot tell.
// PREVENTS: the mark of the FIB writer given to the risk checks as a protocol, which each
// of them read as "not mine".
func TestSessionRouteNamesOwningProtocol(t *testing.T) {
	mark, named := rtproto.Name(rtproto.FIBKernel)
	if !named {
		t.Fatal("the protocol of fib-kernel has no name")
	}
	static := redistevents.RegisterProtocol("static")
	ospf := redistevents.RegisterProtocol("ospf")
	leak := redistevents.RegisterVRFLeakProtocol()
	const instanceTable = 1001

	insert := func(t *testing.T, table uint32, prefix string, source redistevents.ProtocolID) {
		t.Helper()
		rib, err := locrib.DefaultTables().Table(table)
		if err != nil {
			t.Fatal(err)
		}
		destination := netip.MustParsePrefix(prefix)
		unicast := family.IPv6Unicast
		if destination.Addr().Is4() {
			unicast = family.IPv4Unicast
		}
		rib.Insert(unicast, destination, locrib.Path{Source: source, NextHop: destination.Addr().Next()})
		t.Cleanup(func() { rib.Remove(unicast, destination, source, 0) })
	}
	insert(t, networkinstance.DefaultTableID, "203.0.113.0/24", static)
	insert(t, networkinstance.DefaultTableID, "0.0.0.0/0", ospf)
	insert(t, networkinstance.DefaultTableID, "2001:db8:1::/48", ospf)
	insert(t, networkinstance.DefaultTableID, "192.0.2.0/24", leak)
	insert(t, instanceTable, "203.0.113.0/24", ospf)

	for _, test := range []struct {
		name   string
		mark   string
		table  int
		prefix string
		want   string
	}{
		{"static route", mark, 254, "203.0.113.0/24", "static"},
		{"table of the default instance not numbered", mark, 0, "203.0.113.0/24", "static"},
		{"default route", mark, 254, "0.0.0.0/0", "ospf"},
		{"IPv6 route", mark, 254, "2001:db8:1::/48", "ospf"},
		{"route of an instance", mark, instanceTable, "203.0.113.0/24", "ospf"},
		{"route the Loc-RIB does not hold", mark, 254, "198.51.100.0/24", ""},
		{"table with no route", mark, 1999, "203.0.113.0/24", ""},
		{"no prefix in the answer", mark, 254, "", ""},
		{"leaked route", mark, 254, "192.0.2.0/24", ""},
		{"path with no protocol", "unspec", 254, "203.0.113.9/32", ""},
		{"route of the kernel", "kernel", 254, "203.0.113.0/24", "kernel"},
		{"static route of a named table", "ze-static", 100, "203.0.113.0/24", "static"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := resolveSessionRouteWith(netip.MustParseAddr("203.0.113.9"), func(netip.Addr) (map[string]any, error) {
				return map[string]any{"interface": "eth0", "protocol": test.mark, "table": test.table, "prefix": test.prefix}, nil
			}, nil)
			if got.RouteProtocol != test.want {
				t.Fatalf("RouteProtocol = %q, want %q", got.RouteProtocol, test.want)
			}
		})
	}
}

// VALIDATES: the route of a session in a network instance is looked up in that instance,
// and its owner comes from the Loc-RIB of that table. VRF names the instance also when
// the lookup fails.
// PREVENTS: an operator in a management instance judged by the default table, whose route
// to the same address is another one.
func TestSessionRouteIsThatOfTheSessionInstance(t *testing.T) {
	registry, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "mgmt", TableID: 1002, Interfaces: []string{"uplink"}}})
	if err != nil {
		t.Fatal(err)
	}
	previous := networkinstance.GetRegistry()
	networkinstance.SetRegistry(registry)
	t.Cleanup(func() { networkinstance.SetRegistry(previous) })

	mark, _ := rtproto.Name(rtproto.FIBKernel)
	prefix := netip.MustParsePrefix("203.0.113.0/24")
	for table, protocol := range map[uint32]string{networkinstance.DefaultTableID: "ospf", 1002: "static"} {
		rib, err := locrib.DefaultTables().Table(table)
		if err != nil {
			t.Fatal(err)
		}
		source := redistevents.RegisterProtocol(protocol)
		rib.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: source, NextHop: netip.MustParseAddr("192.0.2.1")})
		t.Cleanup(func() { rib.Remove(family.IPv4Unicast, prefix, source, 0) })
	}
	working := func(instance networkinstance.Ref, _ netip.Addr) (map[string]any, error) {
		return map[string]any{
			"interface": "device-of-" + instance.Name(), "protocol": mark,
			"table": int(instance.TableID()), "prefix": prefix.String(),
		}, nil
	}
	failed := func(networkinstance.Ref, netip.Addr) (map[string]any, error) { return nil, errors.New("no backend") }
	wrongInstance := func() ([]InterfaceInfo, error) {
		t.Error("the interfaces of the default instance were searched")
		return []InterfaceInfo{}, errors.New("searched the wrong instance")
	}

	for _, test := range []struct {
		name, instance string
		lookup         func(networkinstance.Ref, netip.Addr) (map[string]any, error)
		want           rpc.SessionRoute
	}{
		{"default instance", "", working, rpc.SessionRoute{EgressInterface: "device-of-default", RoutePrefix: "203.0.113.0/24", RouteProtocol: "ospf"}},
		{"named instance", "mgmt", working, rpc.SessionRoute{EgressInterface: "device-of-mgmt", VRF: "mgmt", RoutePrefix: "203.0.113.0/24", RouteProtocol: "static"}},
		{"lookup fails", "mgmt", failed, rpc.SessionRoute{VRF: "mgmt"}},
		{"instance that is gone", "old", working, rpc.SessionRoute{VRF: "old"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := resolveInstanceSessionRouteWith(test.instance, netip.MustParseAddr("203.0.113.9"), test.lookup, wrongInstance)
			if got != test.want {
				t.Fatalf("route = %+v, want %+v", got, test.want)
			}
		})
	}
}

// VALIDATES: a loopback session has a known owner when the lookup fails, and a session
// from elsewhere has none.
// PREVENTS: a commit from the router itself refused as if a protocol could carry it.
func TestSessionRouteOfLoopbackNeedsNoLookup(t *testing.T) {
	failed := func(netip.Addr) (map[string]any, error) { return nil, errors.New("no backend") }
	for address, want := range map[string]string{"127.0.0.1": routeOwnerKernel, "::1": routeOwnerKernel, "203.0.113.9": ""} {
		if got := resolveSessionRouteWith(netip.MustParseAddr(address), failed, nil); got.RouteProtocol != want {
			t.Errorf("%s: RouteProtocol = %q, want %q", address, got.RouteProtocol, want)
		}
	}
}
