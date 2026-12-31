//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- a route of one network instance that leads into the device of another
// Related: guard_integration_linux_test.go -- addNeighbor, addVeth, addDefaultRoute, received
// Related: member_integration_linux_test.go -- countPackets

package policyroute

import (
	"net"
	"os"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: a packet that a route of `red` sends out of the device of `blue` comes back in
// once, and does not circle. When blue has its address, the router receives it there after
// one pass of the prerouting hook with blue as input device. When blue has no route for it,
// it is dropped with no pass at all. This holds for IPv4 and IPv6 when the table of red has
// the route, and for IPv4 when a policy with a mark takes the packet to it.
// The IPv6 packet of such a policy does circle, until its hop limit ends, and nobody receives
// it. That is the known limit of docs/architecture/policyroute/policy-routing.md. Ze refuses
// the static route that would lead there (TestStaticRouteIntoAnInstance of
// internal/plugins/static), so the route of this test is one that another program wrote.
// Method: vrf_process_v4_outbound in drivers/net/vrf.c of Linux v7.4 looks the packet up in
// the table of blue, with no mark. vrf_process_v6_outbound sets flowi6_mark to the mark of the
// packet, so the routing rule of the policy, in front of the l3mdev rule, answers the route
// into blue again. vrf_local_xmit gives the packet the route it found, and the receive path
// does not ask for one again. A counter in the kernel counts the passes. The receipt of the
// last packet, or the end of the wait for it, says that the others are through.
// PREVENTS: a packet of IPv4, or of no policy, that comes back again and again, and a page
// that says of IPv6 what the kernel does not do.
//
// MUTATION: with no install of the policy, or no route into blue, nothing is received and
// nothing passes. The counts pin the kernel: no line of Ze is in them. A kernel that looks the
// IPv6 packet up with no mark turns this red, and then the known limit goes from the page.
func TestPolicyPacketDoesNotCircleNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	t.Run("a policy with a mark", func(t *testing.T) { checkNoCircle(t, true) })
	t.Run("the table of red", func(t *testing.T) { checkNoCircle(t, false) })
}

func checkNoCircle(t *testing.T, steered bool) {
	enterNamespace(t)
	for _, path := range []string{"/proc/sys/net/ipv4/ip_forward", "/proc/sys/net/ipv6/conf/all/forwarding"} {
		if err := os.WriteFile(path, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	red := vrftest.AddDevice(t, redPlace.Instance, redPlace.Table, vrfnet.OwnedAliasPrefix+"red")
	blue := vrftest.AddDevice(t, "blue", 1002, vrfnet.OwnedAliasPrefix+"blue")
	moveLocalRule(t)
	near, far := addVeth(t, "zeci0", "zeci1")
	if err := netlink.LinkSetMaster(near, red); err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetUp(near); err != nil {
		t.Fatal(err)
	}
	vrftest.AddAddress(t, near, "10.0.0.1/24")
	vrftest.AddAddress(t, near, "2001:db8::1/64")
	vrftest.AddDummy(t, "zeci2", blue, "10.9.0.1/24", "2001:db8:9::1/64")

	table := int(redPlace.Table)
	if steered {
		table = operatorTable
	}
	addDefaultRoute(t, &netlink.Route{LinkIndex: blue.Attrs().Index, Table: table, Scope: netlink.SCOPE_LINK}, "0.0.0.0/0")
	addDefaultRoute(t, &netlink.Route{LinkIndex: blue.Attrs().Index, Table: table}, "::/0")
	if steered {
		policy := PolicyRoute{Name: "p", Interfaces: []InterfaceSpec{{Name: "zeci0", Instance: "red"}}, Rules: everyPacketTo(operatorTable)}
		s := &policyState{openKernel: policyRouting.openKernel, register: policyRouting.register, reconcile: policyRouting.reconcile}
		if err := s.install([]PolicyRoute{policy}, nil); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.stop(true, true) })
	}

	host := addNeighbor(t, far)
	passes := countPackets(t, "watch-blue", nftables.ChainHookPrerouting, *nftables.ChainPriorityMangle+10, expr.MetaKeyIIFNAME, "blue", false)
	for _, tc := range []struct {
		family        int
		wildcard      unix.Sockaddr
		own, unrouted string
	}{
		{unix.AF_INET, &unix.SockaddrInet4{Port: guardPort}, "10.9.0.1", "203.0.113.7"},
		{unix.AF_INET6, &unix.SockaddrInet6{Port: guardPort}, "2001:db8:9::1", "2001:db8:ffff::7"},
	} {
		fd := udpSocket(t, tc.family)
		if err := vrfnet.Bind(fd, "blue"); err != nil {
			t.Fatal(err)
		}
		if tc.family == unix.AF_INET6 {
			if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
				t.Fatal(err)
			}
		}
		if err := unix.Bind(fd, tc.wildcard); err != nil {
			t.Fatal(err)
		}
		before := passes()
		host.send(t, tc.unrouted, guardPort)
		host.send(t, tc.own, guardPort)
		if steered && tc.family == unix.AF_INET6 {
			// The host sends with the hop limit 64. Each of the two packets loses one at each
			// pass, and one that arrives with the hop limit 1 is not forwarded.
			const circle = 2 * 63
			if received(t, fd, 3*time.Second) {
				t.Errorf("the router received the packet for %s, so this kernel does not look it up with its mark", tc.own)
			}
			if got := passes() - before; got != circle {
				t.Errorf("the packets for %s and %s passed the hook %d times from blue, want %d", tc.own, tc.unrouted, got, circle)
			}
			continue
		}
		if !received(t, fd, 3*time.Second) {
			t.Errorf("the router did not receive the packet for %s, an address of blue", net.ParseIP(tc.own))
		}
		if got := passes() - before; got != 1 {
			t.Errorf("the packets for %s and %s passed the hook %d times from blue, want once for the first and never for the second", tc.own, tc.unrouted, got)
		}
	}
}

// VALIDATES: the command that doctor-policy-route-held tells the operator to type puts the
// interface in its place, as one line in a shell. An interface that is down is up after it.
// PREVENTS: a fix that an operator pastes and the shell or ip refuses.
//
// MUTATION: name another instance in heldInterface.fix, and the master is wrong.
func TestHeldInterfaceCommandNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, tc := range []struct {
		name string
		held heldInterface
	}{
		{"into red", heldInterface{Wanted: redPlace, Up: true}},
		{"into red, from down", heldInterface{Wanted: redPlace}},
		{"out of red", heldInterface{Is: redPlace, Up: true}},
		{"out of red, from down", heldInterface{Is: redPlace}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enterNamespace(t)
			red := vrftest.AddDevice(t, redPlace.Instance, redPlace.Table, vrfnet.OwnedAliasPrefix+"red")
			held := tc.held
			held.Name, held.Device, held.Ready = "zeci3", "zeci3", true
			var master netlink.Link
			want := red.Attrs().Index
			if held.Is.Instance != "" {
				master, want = red, 0
			}
			device := vrftest.AddDummy(t, held.Device, master)
			if !held.Up {
				if err := netlink.LinkSetDown(device); err != nil {
					t.Fatal(err)
				}
			}
			vrftest.RunCommand(t, held.fix())
			now, err := netlink.LinkByName(held.Device)
			if err != nil {
				t.Fatal(err)
			}
			if got := now.Attrs().MasterIndex; got != want {
				t.Errorf("%q leaves the interface with master %d, want %d", held.fix(), got, want)
			}
			if now.Attrs().Flags&net.FlagUp == 0 {
				t.Errorf("%q leaves the interface down", held.fix())
			}
		})
	}
}
