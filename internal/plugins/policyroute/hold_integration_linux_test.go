//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- the move of an interface under traffic, in a real kernel
// Related: hold_test.go -- every order and every failure, over a fake kernel
// Related: member_integration_linux_test.go -- countPackets and sendAlways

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

// VALIDATES: spec-vrf-3-linux-instances AC-33, AC-35 -- a host sends without a pause while
// its interface joins red and then leaves it. From the hold to the install every packet that
// arrives is dropped: none leaves by the ordinary route of either network instance, by the
// table of the old configuration, or early by that of the new one. The same holds for a
// move that is undone, where release refuses while the interface is away and gives the old
// policy back after it. places answers where the kernel has the interface at each step.
// PREVENTS: packets of a policy out by the routes of the wrong network instance during a
// commit or its rollback.
// MUTATION: hold answering nil at once turns "in the new place, before the undo" red. toHold
// answering nothing turns "an install before the move" red. places without InstanceTable
// turns the release of the interface that is away red.
func TestPolicyHoldNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	if err := os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	red := vrftest.AddDevice(t, redPlace.Instance, redPlace.Table, vrfnet.OwnedAliasPrefix+redPlace.Instance)
	near, far := addVeth(t, "zeho0", "zeho1")
	if err := netlink.LinkSetUp(near); err != nil {
		t.Fatal(err)
	}
	vrftest.AddAddress(t, near, "10.0.0.1/24")

	leaving := make(map[string]func() uint64)
	exit := func(device string, master netlink.Link, table int) {
		t.Helper()
		link := vrftest.AddDummy(t, device, master)
		addDefaultRoute(t, &netlink.Route{LinkIndex: link.Attrs().Index, Table: table, Scope: netlink.SCOPE_LINK}, "0.0.0.0/0")
		leaving[device] = countPackets(t, "watch-"+device, nftables.ChainHookForward, *nftables.ChainPriorityFilter, expr.MetaKeyOIFNAME, device, false)
	}
	exit("zeho2", nil, 100)
	exit("zeho3", red, 200)
	exit("zeho4", nil, 254)
	exit("zeho5", red, int(redPlace.Table))
	arriving := countPackets(t, "watch-arriving", nftables.ChainHookPrerouting, *nftables.ChainPriorityRaw, expr.MetaKeyIIFNAME, "zeho0", false)

	// flows waits for packets that count counts from now on.
	flows := func(when string, count func() uint64) {
		t.Helper()
		before := count()
		deadline := time.Now().Add(15 * time.Second) // A move ends the neighbor entries of the host.
		for count()-before < steeredPackets {
			if time.Now().After(deadline) {
				t.Fatalf("%s: only %d packets", when, count()-before)
			}
			time.Sleep(10 * time.Millisecond) // sleep(poll-interval): the counter of the kernel has no event to wait on
		}
	}
	config := func(at place, table int) policyConfig {
		policy := on(steering("p", table), "zeho0@"+at.Instance)
		policy.Rules[0].Match.Protocol = "udp"
		return policyConfig{policies: []PolicyRoute{policy}, instances: tables()}
	}
	move := func(to place) {
		t.Helper()
		var err error
		if to == redPlace {
			err = netlink.LinkSetMaster(near, red)
		} else {
			err = netlink.LinkSetNoMaster(near)
		}
		if err != nil {
			t.Fatal(err)
		}
	}

	s := &policyState{openKernel: policyRouting.openKernel, register: policyRouting.register, reconcile: policyRouting.reconcile}
	t.Cleanup(func() { s.stop(true, true) })
	mustDo(t, s.apply(config(place{}, 100)))
	sendAlways(t, addNeighbor(t, far))
	flows("the first policy", leaving["zeho2"])

	nothingLeaves := func(step string, do func()) {
		t.Helper()
		before := make(map[string]uint64, len(leaving))
		for device, count := range leaving {
			before[device] = count()
		}
		do()
		flows(step, arriving)
		for device, count := range leaving {
			if got := count() - before[device]; got != 0 {
				t.Errorf("%s: %d packets left by %s", step, got, device)
			}
		}
	}
	// cycle moves the interface from one place to the other, first undone and then for good.
	cycle := func(from, to place, newTable int, oldExit, newExit string) {
		t.Helper()
		s.beginReload()
		mustDo(t, s.hold(moves("zeho0")))
		flows("the hold", arriving) // A packet that was past the hook has left by now.
		nothingLeaves("in the new place, before the undo", func() { move(to) })
		nothingLeaves("release while the interface is away", func() {
			if err := s.release(); err == nil {
				t.Error("release found the interface in its old place")
			}
		})
		nothingLeaves("back in the old place", func() { move(from) })
		mustDo(t, s.release())
		flows("after the release", leaving[oldExit])
		s.endReload()

		s.beginReload()
		mustDo(t, s.hold(moves("zeho0")))
		flows("the second hold", arriving)
		nothingLeaves("an install before the move", func() { mustDo(t, s.apply(config(to, newTable))) })
		nothingLeaves("an event and a tick", func() { wakeOnce(s); s.settle() })
		nothingLeaves("in the new place", func() { move(to) })
		mustDo(t, s.apply(config(to, newTable)))
		flows("after the install", leaving[newExit])
		s.endReload()
	}
	cycle(place{}, redPlace, 200, "zeho2", "zeho3")
	cycle(redPlace, place{}, 100, "zeho3", "zeho2")
	for _, device := range []string{"zeho4", "zeho5"} {
		if got := leaving[device](); got != 0 {
			t.Errorf("%d packets took the ordinary route over %s", got, device)
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-33 -- an IPv6 address that the interface gets back
// during a hold is still checked against the other hosts: the answer of the host that has it
// already comes in, and the kernel marks the address as a duplicate.
// PREVENTS: two hosts with one address, because the hold dropped the only answer that says so.
// MUTATION: holdChain without its first term turns this red: the kernel hears no answer and
// takes the address.
func TestPolicyHoldKeepsTheDuplicateCheckNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	near, far := addVeth(t, "zeho0", "zeho1")
	if err := netlink.LinkSetUp(near); err != nil {
		t.Fatal(err)
	}
	addNeighbor(t, far) // It has 2001:db8::9.

	s := &policyState{openKernel: policyRouting.openKernel, register: policyRouting.register, reconcile: policyRouting.reconcile}
	t.Cleanup(func() { s.stop(true, true) })
	policy := on(steering("p", 100), "zeho0")
	policy.Rules[0].Match.Protocol = "" // It takes every packet, neighbor discovery included.
	mustDo(t, s.apply(policyConfig{policies: []PolicyRoute{policy}}))
	mustDo(t, s.hold(moves("zeho0")))

	taken := net.IPNet{IP: net.ParseIP("2001:db8::9"), Mask: net.CIDRMask(64, 128)}
	if err := netlink.AddrAdd(near, &netlink.Addr{IPNet: &taken}); err != nil {
		t.Fatal(err)
	}
	flags := func() int {
		t.Helper()
		addresses, err := netlink.AddrList(near, netlink.FAMILY_V6)
		if err != nil {
			t.Fatal(err)
		}
		for i := range addresses {
			if addresses[i].IP.Equal(taken.IP) {
				return addresses[i].Flags
			}
		}
		t.Fatal("the address is gone")
		return 0
	}
	deadline := time.Now().Add(15 * time.Second)
	for flags()&unix.IFA_F_DADFAILED == 0 {
		if flags()&unix.IFA_F_TENTATIVE == 0 {
			t.Fatal("the kernel took an address that another host has")
		}
		if time.Now().After(deadline) {
			t.Fatal("the duplicate check did not end")
		}
		time.Sleep(10 * time.Millisecond) // sleep(poll-interval): the end of the check is read from the flags of the address
	}
}
