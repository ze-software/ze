//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- the guard and the next hop of a member in a real kernel
// Related: guard_linux.go -- instanceAddresses, syncGuardSet
// Related: rules_integration_linux_test.go -- enterNamespace

package policyroute

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"

	// The kernel backend registers itself. The verdict of the kernel on ze_pr is the point
	// of these tests.
	_ "github.com/ze-software/ze/internal/plugins/firewall/nft"
)

const (
	guardPort   = 7001 // Taken by the rule of its address family alone.
	droppedPort = 7002 // Dropped by the last rule.
	// steeredPackets is far above what the kernel sends over a new interface by itself.
	steeredPackets = 50
)

// everyPacketTo answers the rules that send each packet to table: one for each address
// family, because a policy refuses a written list with both. Each has a mark of its own.
func everyPacketTo(table uint32) []PolicyRule {
	action := PolicyAction{Type: ActionTable, Disposition: DispositionContinue, Table: table}
	return []PolicyRule{
		{Name: "steer4", Match: PolicyMatch{DestinationAddresses: []string{"0.0.0.0/0"}}, Action: action},
		{Name: "steer6", Order: 1, Match: PolicyMatch{DestinationAddresses: []string{"::/0"}}, Action: action},
	}
}

// withRed answers a configuration with the network instance `red` and its route table. Without
// that table each member counts as out of its place, and repair writes no route over it.
func withRed(configured []configuredAddress, policies ...PolicyRoute) policyConfig {
	return policyConfig{policies: policies, configured: configured, instances: tables()}
}

// neighbor is a host behind the arriving interface of the router, in a namespace of its own.
type neighbor struct{ ipv4, ipv6 int }

func (n neighbor) send(t *testing.T, to string, port int) {
	t.Helper()
	address := netip.MustParseAddr(to)
	var err error
	if address.Is4() {
		err = unix.Sendto(n.ipv4, []byte("x"), 0, &unix.SockaddrInet4{Port: port, Addr: address.As4()})
	} else {
		err = unix.Sendto(n.ipv6, []byte("x"), 0, &unix.SockaddrInet6{Port: port, Addr: address.As16()})
	}
	if err != nil {
		t.Fatalf("send to %s: %v", to, err)
	}
}

func udpSocket(t *testing.T, family int) int {
	t.Helper()
	fd, err := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(fd); err != nil {
			t.Error(err)
		}
	})
	return fd
}

func addVeth(t *testing.T, name, peer string) (netlink.Link, netlink.Link) {
	t.Helper()
	attributes := netlink.NewLinkAttrs()
	attributes.Name = name
	if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: attributes, PeerName: peer}); err != nil {
		t.Fatalf("add the veth pair %s: %v", name, err)
	}
	near, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatal(err)
	}
	far, err := netlink.LinkByName(peer)
	if err != nil {
		t.Fatal(err)
	}
	return near, far
}

func addDefaultRoute(t *testing.T, route netlink.Route, prefix string) {
	t.Helper()
	_, destination, err := net.ParseCIDR(prefix)
	if err != nil {
		t.Fatal(err)
	}
	route.Dst = destination
	if err := netlink.RouteAdd(&route); err != nil {
		t.Fatalf("add %s to table %d: %v", prefix, route.Table, err)
	}
}

// addNeighbor puts far in a new namespace, with addresses beside those of the router and
// its default routes over the router. The sockets keep that namespace.
func addNeighbor(t *testing.T, far netlink.Link) neighbor {
	t.Helper()
	router, err := netns.Get()
	if err != nil {
		t.Fatal(err)
	}
	host, err := netns.New() // The thread is in it now.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(host.Close(), router.Close()); err != nil {
			t.Error(err)
		}
	})
	if err := netns.Set(router); err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetNsFd(far, int(host)); err != nil {
		t.Fatal(err)
	}
	if err := netns.Set(host); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := netns.Set(router); err != nil {
			t.Fatal(err)
		}
	}()
	link, err := netlink.LinkByName(far.Attrs().Name)
	if err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatal(err)
	}
	vrftest.AddAddress(t, link, "10.0.0.9/24")
	vrftest.AddAddress(t, link, "2001:db8::9/64")
	addDefaultRoute(t, netlink.Route{Gw: net.ParseIP("10.0.0.1")}, "0.0.0.0/0")
	addDefaultRoute(t, netlink.Route{Gw: net.ParseIP("2001:db8::1")}, "::/0")
	n := neighbor{ipv4: udpSocket(t, unix.AF_INET), ipv6: udpSocket(t, unix.AF_INET6)}
	if err := unix.SetsockoptInt(n.ipv4, unix.SOL_SOCKET, unix.SO_BROADCAST, 1); err != nil {
		t.Fatal(err)
	}
	return n
}

// received reports whether a datagram arrives at fd, and takes it.
func received(t *testing.T, fd int, wait time.Duration) bool {
	t.Helper()
	timeout := unix.NsecToTimeval(wait.Nanoseconds())
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 16)
	_, _, err := unix.Recvfrom(fd, buffer, 0)
	if errors.Is(err, unix.EAGAIN) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

func transmitted(t *testing.T, link netlink.Link) uint64 {
	t.Helper()
	now, err := netlink.LinkByIndex(link.Attrs().Index)
	if err != nil {
		t.Fatal(err)
	}
	return now.Attrs().Statistics.TxPackets
}

// moveLocalRule puts the rule of the local table at priority 1001, where it is on a router
// with an instance.
func moveLocalRule(t *testing.T) {
	t.Helper()
	for _, family := range []int{netlink.FAMILY_V4, netlink.FAMILY_V6} {
		rule := netlink.NewRule()
		rule.Family = family
		rule.Table = unix.RT_TABLE_LOCAL
		rule.Priority = 1001
		if err := netlink.RuleAdd(rule); err != nil {
			t.Fatal(err)
		}
		rule.Priority = 0
		if err := netlink.RuleDel(rule); err != nil {
			t.Fatal(err)
		}
	}
}

// VALIDATES: the addresses of an instance are those of its members and of its own device,
// and not one of an interface outside it.
// PREVENTS: a packet for an address on the VRF device itself that a policy steers away.
func TestPolicyInstanceAddressesNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	device := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
	vrftest.AddAddress(t, device, "10.0.9.1/32")
	vrftest.AddDummy(t, "zegu2", device, "10.0.1.1/32")
	vrftest.AddDummy(t, "zegu3", nil, "10.0.2.1/32")

	manager, err := newRuleManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.close()
	addresses, err := manager.instanceAddresses("red")
	if err != nil {
		t.Fatal(err)
	}
	held := make(map[netip.Addr]bool)
	for _, address := range addresses {
		held[address] = true
	}
	for text, want := range map[string]bool{"10.0.9.1": true, "10.0.1.1": true, "10.0.2.1": false} {
		if held[netip.MustParseAddr(text)] != want {
			t.Errorf("%s among the addresses of red = %v, want %v (all: %v)", text, !want, want, addresses)
		}
	}
}

// VALIDATES: with a policy that takes every packet of the arriving interface, the router
// still receives a packet for each of its own addresses, for the address of another
// interface, for a broadcast and for an anycast address, IPv6 neighbour discovery works,
// and such a packet meets the next rule of the policy. A packet for another host is
// steered, as the positive control. It holds for a member, where the guard does it, and in
// the default instance with the local rule at 0 and at 1001, with no guard. The mark is read
// itself: on a member no packet for the router has one, in the default instance each has.
// PREVENTS: a policy on a member that steers the packets for the router away, and a mark
// that does no harm only because of the place of the local rule.
func TestPolicyGuardNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, test := range []struct {
		name, instance string
		localAt1001    bool
	}{
		{name: "a member", instance: "red"},
		{name: "a member, the local rule at 1001", instance: "red", localAt1001: true},
		{name: "the default instance"},
		{name: "the default instance, the local rule at 1001", localAt1001: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			enterNamespace(t)
			for _, path := range []string{"/proc/sys/net/ipv4/ip_forward", "/proc/sys/net/ipv6/conf/all/forwarding"} {
				if err := os.WriteFile(path, []byte("1"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var master netlink.Link
			if test.instance != "" {
				master = vrftest.AddDevice(t, test.instance, 1001, vrfnet.OwnedAliasPrefix+test.instance)
			}
			if test.localAt1001 {
				moveLocalRule(t)
			}
			near, far := addVeth(t, "zegu0", "zegu1")
			if master != nil {
				if err := netlink.LinkSetMaster(near, master); err != nil {
					t.Fatal(err)
				}
			}
			if err := netlink.LinkSetUp(near); err != nil {
				t.Fatal(err)
			}
			vrftest.AddAddress(t, near, "10.0.0.1/24")
			vrftest.AddAddress(t, near, "2001:db8::1/64")
			vrftest.AddDummy(t, "zegu2", master, "10.0.1.1/24", "2001:db8:1::1/64")
			sink := vrftest.AddDummy(t, "zegu3", master)
			addDefaultRoute(t, netlink.Route{LinkIndex: sink.Attrs().Index, Table: operatorTable, Scope: netlink.SCOPE_LINK}, "0.0.0.0/0")
			addDefaultRoute(t, netlink.Route{LinkIndex: sink.Attrs().Index, Table: operatorTable}, "::/0")

			policy := PolicyRoute{Name: "p", Interfaces: []InterfaceSpec{{Name: "zegu0", Instance: test.instance}}, Rules: append(everyPacketTo(operatorTable), PolicyRule{
				Name:   "later",
				Order:  2,
				Match:  PolicyMatch{Protocol: "udp", DestinationPort: "7002"},
				Action: PolicyAction{Disposition: DispositionDrop},
			})}
			s := &policyState{openKernel: policyRouting.openKernel, register: policyRouting.register, reconcile: policyRouting.reconcile}
			if err := s.install([]PolicyRoute{policy}, nil); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.stop(true, true) })
			if s.guardFailure != nil {
				t.Fatalf("the guard is not filled: %v", s.guardFailure)
			}

			listen := func(family, port int) int {
				fd := udpSocket(t, family)
				if test.instance != "" {
					if err := unix.SetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, test.instance); err != nil {
						t.Fatal(err)
					}
				}
				var address unix.Sockaddr = &unix.SockaddrInet4{Port: port}
				if family == unix.AF_INET6 {
					address = &unix.SockaddrInet6{Port: port}
					if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
						t.Fatal(err)
					}
				}
				if err := unix.Bind(fd, address); err != nil {
					t.Fatal(err)
				}
				return fd
			}
			open := map[bool]int{true: listen(unix.AF_INET, guardPort), false: listen(unix.AF_INET6, guardPort)}
			dropped := map[bool]int{true: listen(unix.AF_INET, droppedPort), false: listen(unix.AF_INET6, droppedPort)}
			host := addNeighbor(t, far)
			// It looks just behind ze_pr, at the packets to guardPort.
			marked := countPackets(t, "watch-marks", nftables.ChainHookPrerouting, *nftables.ChainPriorityMangle+10, expr.MetaKeyIIFNAME, "zegu0", true)
			marks := func(to string, before, want uint64) {
				t.Helper()
				if got := marked() - before; got != want {
					t.Errorf("%d packets for %s have a mark of policy routing, want %d", got, to, want)
				}
			}
			ownMarks := uint64(0) // For a packet to the router itself.
			if test.instance == "" {
				ownMarks = 1
			}

			for _, to := range []string{
				"10.0.0.1", "10.0.1.1", "10.0.0.255", "10.0.1.255",
				"2001:db8::1", "2001:db8:1::1", "2001:db8:1::",
			} {
				isIPv4 := netip.MustParseAddr(to).Is4()
				before := marked()
				host.send(t, to, guardPort)
				if !received(t, open[isIPv4], 3*time.Second) {
					t.Errorf("the router did not receive a packet for %s", to)
				}
				marks(to, before, ownMarks)
				host.send(t, to, droppedPort)
				if received(t, dropped[isIPv4], 100*time.Millisecond) {
					t.Errorf("a packet for %s did not meet the next rule of the policy", to)
				}
			}

			for _, to := range []string{"203.0.113.7", "2001:db8:ffff::7"} {
				before, unmarked := transmitted(t, sink), marked()
				for range steeredPackets {
					host.send(t, to, guardPort)
				}
				deadline := time.Now().Add(3 * time.Second)
				for transmitted(t, sink)-before < steeredPackets && time.Now().Before(deadline) {
					time.Sleep(10 * time.Millisecond) // sleep(poll): the counter of the kernel has no event to wait on
				}
				if got := transmitted(t, sink) - before; got < steeredPackets {
					t.Errorf("%d of %d packets for %s were steered", got, steeredPackets, to)
				}
				marks(to, unmarked, steeredPackets)
			}

			if test.instance == "" {
				return
			}
			// An address that comes later needs no commit, and one that goes is steered again.
			vrftest.AddAddress(t, near, "10.0.2.1/24")
			s.refreshGuards()
			before := marked()
			host.send(t, "10.0.2.1", guardPort)
			if !received(t, open[true], 3*time.Second) {
				t.Error("the router did not receive a packet for the address it got later")
			}
			marks("10.0.2.1", before, 0)
		})
	}
}

// VALIDATES: the route of a next hop in red leaves by the named member while main and blue
// hold the same prefix. It goes with the link, the master and the last address, is owed
// meanwhile, and repair writes it again. It stays when one of two addresses goes. The kernel then holds just what the state installed.
// PREVENTS: a packet of red that leaves by another instance.
//
// MUTATION: repair without writeLostRoutes, and "with the member up" finds no route.
func TestPolicyNextHopRouteNetNSOfMember(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	red := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
	blue := vrftest.AddDevice(t, "blue", 1002, vrfnet.OwnedAliasPrefix+"blue")
	vrftest.AddDummy(t, "zenh0", nil, "10.0.0.3/24")
	vrftest.AddDummy(t, "zenh2", blue, "10.0.0.2/24")
	member := vrftest.AddDummy(t, "zenh1", red, "10.0.0.1/24")

	policy := on(steering("p", "10.0.0.9"), "zenh1@red")
	policy.Rules[0].Action.Member = "zenh1"
	configured := []configuredAddress{{Interface: "zenh1", Prefix: netip.MustParsePrefix("10.0.0.1/24"), Instance: "red"}}
	s := newKernelState(t)
	if err := s.apply(withRed(configured, policy)); err != nil {
		t.Fatal(err)
	}
	leaves := func() string {
		t.Helper()
		table := int(s.current.result.AutoRoutes[0].Table)
		routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{Table: table}, netlink.RT_FILTER_TABLE)
		if err != nil {
			t.Fatal(err)
		}
		if len(routes) == 0 {
			return "none"
		}
		link, err := netlink.LinkByIndex(routes[0].LinkIndex)
		if err != nil {
			t.Fatal(err)
		}
		return link.Attrs().Name
	}
	returned := func(when string) {
		t.Helper()
		s.repair()
		if got := leaves(); got != "zenh1" {
			t.Errorf("%s the next hop is reached over %s, want zenh1", when, got)
		}
		if found := append(s.checkNextHopRoutes(), s.checkLeftPolicy()...); len(found) != 0 {
			t.Errorf("%s: findings %+v, want none", when, found)
		}
	}
	lost := func(when string) {
		t.Helper()
		s.repair()
		if got := leaves(); got != "none" {
			t.Errorf("%s the next hop is reached over %s, want no route", when, got)
		}
		if found := s.checkNextHopRoutes(); len(found) != 1 {
			t.Errorf("%s: findings %+v, want one", when, found)
		}
	}
	returned("after the install")

	if err := netlink.LinkSetDown(member); err != nil {
		t.Fatal(err)
	}
	lost("with the member down")
	if err := netlink.LinkSetUp(member); err != nil {
		t.Fatal(err)
	}
	returned("with the member up")

	if err := netlink.LinkSetNoMaster(member); err != nil {
		t.Fatal(err)
	}
	lost("with the member out of red")
	if err := netlink.LinkSetMaster(member, red); err != nil {
		t.Fatal(err)
	}
	returned("with the member back in red")

	remove := func(address string) {
		t.Helper()
		parsed, err := netlink.ParseAddr(address)
		if err != nil {
			t.Fatal(err)
		}
		if err := netlink.AddrDel(member, parsed); err != nil {
			t.Fatal(err)
		}
	}
	vrftest.AddAddress(t, member, "10.0.7.1/24")
	remove("10.0.0.1/24")
	if got := leaves(); got != "zenh1" {
		t.Errorf("with one of two addresses gone the next hop is reached over %s, want zenh1", got)
	}
	remove("10.0.7.1/24")
	lost("with the last address gone")
	vrftest.AddAddress(t, member, "10.0.0.1/24")
	returned("with the address back")
}
