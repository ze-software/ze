//go:build linux

// Design: docs/architecture/gtsm.md -- when Ze resolves the next hop of a peer again
// Overview: route_linux.go -- settle and followsItsSubnet, the code under test
// Related: route_linux_test.go -- standInRoutes; route_step_linux_test.go -- recordAdds; doctor_route.go -- the finding for a refused route

package gtsm

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
)

// TestTwoPeersAtOneAddressShareTheirRoute settles two peers that differ in the
// port alone. The kernel refuses a second route, as it does for the same prefix.
// The second step fails the lookup.
//
// VALIDATES: one route is written and no peer is missing. A failure names both.
// PREVENTS: the second peer taking away the route of the first, and a warning
// about a route that is there.
func TestTwoPeersAtOneAddressShareTheirRoute(t *testing.T) {
	first, second := gtsmPeer(), gtsmPeer()
	second.Port = 1179
	keep := false
	standInRoutes(t, nil, &keep)
	added := recordAdds(func(write int) error {
		if write > 0 {
			return unix.EEXIST
		}
		return nil
	})
	if err := applyHopLimitRoutes([]Peer{first, second}, nil); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	if len(*added) != 1 {
		t.Errorf("wrote %v, want one route", *added)
	}

	routeResolve = func(net.IP) ([]netlink.Route, error) { return nil, unix.ENETUNREACH }
	err := applyHopLimitRoutes([]Peer{first, second}, nil)
	missing, ok := errors.AsType[*routesMissingError](err)
	if !ok || !slices.Equal(missing.peers, []Peer{first, second}) {
		t.Fatalf("applyHopLimitRoutes = %v, want both peers missing", err)
	}
	if !errors.Is(missing.byAddr[first.Addr], unix.ENETUNREACH) {
		t.Errorf("the error of %s is %v, want the answer of the kernel", first.Addr, missing.byAddr[first.Addr])
	}
}

// interfaceAddr is an address with a /24 on an interface.
func interfaceAddr(link int, address string) netlink.Addr {
	return netlink.Addr{LinkIndex: link, IPNet: &net.IPNet{IP: net.ParseIP(address).To4(), Mask: net.CIDRMask(24, 32)}}
}

// TestRouteFollowsTheSubnetOfAnUnchangedPeer settles an unchanged peer whose route
// goes to interface 2.
//
// VALIDATES: the route is written again when it goes straight to interface 2 and the
// peer's subnet is on interface 3 alone, and when it has a gateway and the subnet is
// on any interface. It stays in every other case.
// An IPv4 link-local peer has one route, as any other IPv4 peer, and the same rule.
// PREVENTS: a directly connected peer staying on its old link after its subnet
// moved, or on the default route that it got while its interface was down, and a
// good route taken away because the addresses say nothing.
func TestRouteFollowsTheSubnetOfAnUnchangedPeer(t *testing.T) {
	covering, other := "192.0.2.254", "198.51.100.1"
	const linkLocal, coveringLinkLocal = "169.254.0.1", "169.254.0.254"
	gateway := net.IPv4(198, 51, 100, 9)
	for name, test := range map[string]struct {
		peer    string // 192.0.2.1 when empty
		gateway net.IP
		addrs   []netlink.Addr
		err     error
		moved   bool
	}{
		"the subnet moved":           {addrs: []netlink.Addr{interfaceAddr(2, other), interfaceAddr(3, covering)}, moved: true},
		"the subnet is where it was": {addrs: []netlink.Addr{interfaceAddr(2, covering)}},
		"both links have it":         {addrs: []netlink.Addr{interfaceAddr(3, covering), interfaceAddr(2, covering)}},
		"no address covers the peer": {addrs: []netlink.Addr{interfaceAddr(3, other)}},
		"a gateway to the subnet":    {gateway: gateway, addrs: []netlink.Addr{interfaceAddr(3, covering)}, moved: true},
		"a gateway on its link":      {gateway: gateway, addrs: []netlink.Addr{interfaceAddr(2, covering)}, moved: true},
		"a gateway to a remote peer": {gateway: gateway, addrs: []netlink.Addr{interfaceAddr(2, other)}},
		"the read fails":             {err: unix.EBUSY},
		"a gateway, the read fails":  {gateway: gateway, err: unix.EBUSY},

		"the IPv4 link-local subnet moved":           {peer: linkLocal, addrs: []netlink.Addr{interfaceAddr(2, other), interfaceAddr(3, coveringLinkLocal)}, moved: true},
		"the IPv4 link-local subnet is where it was": {peer: linkLocal, addrs: []netlink.Addr{interfaceAddr(2, coveringLinkLocal)}},
		"a gateway to the IPv4 link-local subnet":    {peer: linkLocal, gateway: gateway, addrs: []netlink.Addr{interfaceAddr(3, coveringLinkLocal)}, moved: true},
	} {
		t.Run(name, func(t *testing.T) {
			peer := gtsmPeer() // 192.0.2.1
			if test.peer != "" {
				peer.Addr = netip.MustParseAddr(test.peer)
			}
			keep := false
			deleted := standInRoutes(t, []netlink.Route{ownRouteThrough(peer, test.gateway)}, &keep)
			added := recordAdds(acceptEveryWrite)
			interfaceAddrs = func() ([]netlink.Addr, error) { return test.addrs, test.err }
			routeResolve = func(net.IP) ([]netlink.Route, error) { return []netlink.Route{{LinkIndex: 3}}, nil }

			if err := applyHopLimitRoutes([]Peer{peer}, []Peer{peer}); err != nil {
				t.Fatalf("applyHopLimitRoutes: %v", err)
			}
			if !test.moved {
				if len(*deleted)+len(*added) != 0 {
					t.Errorf("deleted %v and wrote %v, want the route left alone", *deleted, *added)
				}
				return
			}
			if len(*deleted) != 1 || len(*added) != 1 || (*added)[0].LinkIndex != 3 {
				t.Errorf("deleted %v and wrote %v, want the route on interface 3", *deleted, *added)
			}
		})
	}
}

// TestGTSMDoctorNamesWhyThePeerHasNoRoute publishes a peer whose route is not
// installed, and asks the registered check.
//
// VALIDATES: a cause that a restart meets again is named with the command that
// shows it, and the restart is not the fix. A peer without a path at the time of
// the publication, which the kernel has now, gets the restart.
// PREVENTS: an operator who restarts Ze, and ends every session, for a route that
// the kernel refuses again.
func TestGTSMDoctorNamesWhyThePeerHasNoRoute(t *testing.T) {
	peer := ipv6Peer()
	address := peer.Addr.String()
	for name, test := range map[string]struct {
		write, resolve, resolveNow error
		fix                        string
	}{
		"another route has the metric": {write: errors.Join(errors.New("metric 1 is taken"), unix.EEXIST), fix: "ip -6 route show exact " + address + "/128"},
		"the write is refused":         {write: unix.EINVAL, fix: "ip route get " + address},
		"no path, then or now":         {resolve: unix.ENETUNREACH, resolveNow: unix.ENETUNREACH, fix: "ip route get " + address},
		"no path then, one now":        {resolve: unix.ENETUNREACH, fix: privilege.RestartRemedy()},
	} {
		t.Run(name, func(t *testing.T) {
			captureSeams(t)
			applyRoutes = applyHopLimitRoutes
			keep := false
			standInRoutes(t, nil, &keep)
			recordAdds(func(int) error { return test.write })
			kernel := &kernelStandIn{resolveErr: test.resolve, tables: FilterTables([]Peer{peer}, nil)}
			standInKernel(t, kernel)
			if err := SetPeers([]Peer{peer}, nil); err == nil {
				t.Fatal("SetPeers = nil, want the route that was not installed")
			}

			kernel.resolveErr = test.resolveNow
			diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
			if len(diags) != 1 || diags[0].Path != address {
				t.Fatalf("diagnostics = %+v, want one for %s", diags, address)
			}
			if diags[0].Fix != test.fix || !strings.HasSuffix(diags[0].Message, test.fix) {
				t.Errorf("diagnostic = %+v, want the fix %q", diags[0], test.fix)
			}
			if cause := errors.Join(test.write, test.resolveNow); cause != nil && !strings.Contains(diags[0].Message, cause.Error()) {
				t.Errorf("message = %q, want the cause %q", diags[0].Message, cause)
			}
		})
	}
}
