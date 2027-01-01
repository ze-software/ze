//go:build linux

// Design: docs/features/interfaces.md -- what a route lookup answers
// Related: route_linux.go -- RouteLookup, describeMatch

package ifacenetlink

import (
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: a lookup answers the prefix, the protocol and the metric of the route that
// the kernel matched, for a route of fib-kernel in both families, with the gateway and
// the interface of the path. The default route of each family has a prefix of that
// family. A route of a network instance is answered the same way.
// PREVENTS: an IPv4 lookup that answers the host prefix and no protocol, so that nobody
// can tell who owns the route to an operator.
//
// MUTATION: take the call of describeMatch out of RouteLookup.
func TestLookupAnswersMatchedRouteNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	if err := backend.SetAdminUp("red"); err != nil {
		t.Fatal(err)
	}
	mainLink := vrftest.AddDummy(t, "main0", nil, "192.0.2.1/24", "2001:db8::1/64")
	redLink := vrftest.AddDummy(t, "red0", readLink(t, "red"), "192.0.2.2/24")

	const metric = 10
	addRoute := func(destination, gateway string, link netlink.Link, table int) {
		t.Helper()
		prefix, err := netlink.ParseIPNet(destination)
		if err != nil {
			t.Fatal(err)
		}
		route := &netlink.Route{
			Dst: prefix, Gw: net.ParseIP(gateway), LinkIndex: link.Attrs().Index, Table: table,
			Protocol: rtproto.FIBKernel, Priority: metric,
		}
		if err := netlink.RouteAdd(route); err != nil {
			t.Fatalf("add %s: %v", destination, err)
		}
	}
	addRoute("203.0.113.0/24", "192.0.2.254", mainLink, 0)
	addRoute("0.0.0.0/0", "192.0.2.252", mainLink, 0)
	addRoute("2001:db8:1::/48", "2001:db8::fe", mainLink, 0)
	addRoute("::/0", "2001:db8::fd", mainLink, 0)
	addRoute("203.0.113.0/24", "192.0.2.253", redLink, int(redTable))

	registry, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "red", TableID: redTable}})
	if err != nil {
		t.Fatal(err)
	}
	red, err := registry.Ref("red")
	if err != nil {
		t.Fatal(err)
	}
	mark, _ := rtproto.Name(rtproto.FIBKernel)

	for _, want := range []struct {
		instance                           networkinstance.Ref
		address, prefix, gateway, outgoing string
	}{
		{networkinstance.Ref{}, "203.0.113.9", "203.0.113.0/24", "192.0.2.254", "main0"},
		{networkinstance.Ref{}, "2001:db8:1::9", "2001:db8:1::/48", "2001:db8::fe", "main0"},
		{networkinstance.Ref{}, "198.51.100.9", "0.0.0.0/0", "192.0.2.252", "main0"},
		{networkinstance.Ref{}, "2001:db8:2::9", "::/0", "2001:db8::fd", "main0"},
		{red, "203.0.113.9", "203.0.113.0/24", "192.0.2.253", "red0"},
	} {
		route, err := backend.RouteLookup(want.instance, netip.MustParseAddr(want.address))
		if err != nil {
			t.Fatalf("%s in %s: %v", want.address, want.instance.Name(), err)
		}
		for key, value := range map[string]any{
			"prefix": want.prefix, "protocol": mark, "metric": metric, "next-hop": want.gateway, "interface": want.outgoing,
		} {
			if route[key] != value {
				t.Errorf("%s in %s: %s = %v, want %v", want.address, want.instance.Name(), key, route[key], value)
			}
		}
	}
}
