//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- a next hop of a member under traffic, in a real kernel
// Related: guard_integration_linux_test.go -- addNeighbor, addVeth, and the route of a member that is lost
// Related: left_integration_linux_test.go -- newKernelState, heldNow

package policyroute

import (
	"errors"
	"net/netip"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// countPackets puts a counter on hook, in a table of the test, and answers its reader. It
// counts the UDP packets to guardPort whose interface name, read by key, is device, and
// with marked those alone that have a mark of policy routing. The kernel sends no such
// packet by itself, so the count is exact.
func countPackets(t *testing.T, name string, hook *nftables.ChainHook, priority nftables.ChainPriority, key expr.MetaKey, device string, marked bool) func() uint64 {
	t.Helper()
	padded := make([]byte, unix.IFNAMSIZ)
	copy(padded, device)
	match := []expr.Any{
		&expr.Meta{Key: key, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: padded},
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_UDP}},
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 2, Len: 2},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binaryutil.BigEndian.PutUint16(guardPort)},
	}
	if marked {
		match = append(match,
			&expr.Meta{Key: expr.MetaKeyMARK, Register: 1},
			&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: binaryutil.NativeEndian.PutUint32(0xFFFF0000), Xor: make([]byte, 4)},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binaryutil.NativeEndian.PutUint32(fwmarkBase)},
		)
	}
	conn, err := openNftables()
	if err != nil {
		t.Fatal(err)
	}
	table := conn.AddTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: name})
	chain := conn.AddChain(&nftables.Chain{Name: "count", Table: table, Type: nftables.ChainTypeFilter, Hooknum: hook, Priority: &priority})
	conn.AddRule(&nftables.Rule{Table: table, Chain: chain, Exprs: append(match, &expr.Counter{})})
	if err := conn.Flush(); err != nil {
		t.Fatalf("add the counter %s: %v", name, err)
	}
	return func() uint64 {
		t.Helper()
		conn, err := openNftables()
		if err != nil {
			t.Fatal(err)
		}
		rules, err := conn.GetRules(table, chain)
		if err != nil {
			t.Fatalf("read the counter %s: %v", name, err)
		}
		for _, rule := range rules {
			for _, part := range rule.Exprs {
				if counter, ok := part.(*expr.Counter); ok {
					return counter.Packets
				}
			}
		}
		t.Fatalf("the counter %s is gone", name)
		return 0
	}
}

// sendAlways sends a packet to 203.0.113.7 several times each millisecond until the test
// ends. A packet the kernel has no room for is not sent, and the next one follows.
func sendAlways(t *testing.T, host neighbor) {
	t.Helper()
	to := &unix.SockaddrInet4{Port: guardPort, Addr: [4]byte{203, 0, 113, 7}}
	done := make(chan struct{})
	var sender sync.WaitGroup
	sender.Go(func() {
		pace := time.NewTicker(200 * time.Microsecond)
		defer pace.Stop()
		for {
			select {
			case <-done:
				return
			case <-pace.C:
				if err := unix.Sendto(host.ipv4, []byte("x"), 0, to); err != nil && !errors.Is(err, unix.ENOBUFS) {
					t.Errorf("send: %v", err)
					return
				}
			}
		}
	})
	t.Cleanup(func() {
		close(done)
		sender.Wait()
	})
}

// refusingKernel refuses every new routing rule.
type refusingKernel struct {
	policyKernel
	refusal error
}

func (k *refusingKernel) applyIPRules([]ipRuleSpec) error { return k.refusal }

// VALIDATES: while a host behind a member of red sends without a pause, no packet takes the
// ordinary route during an install that changes the next hop, one that adds a policy in
// front, one that fails before ze_pr changes, one whose ze_pr is in and its answer lost, or a
// start over what an earlier process left. After a failure the packets go to the old next
// hop, and the kernel holds what it held. A next hop behind a member that is down is owed:
// the packets take the ordinary route until repair writes it.
// PREVENTS: a commit that lets the packets of a policy out by the ordinary route.
//
// MUTATION: repair without writeLostRoutes, and nothing leaves "after the member is up".
func TestPolicyMemberSteersThroughEachInstallNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	if err := os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	red := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
	near, far := addVeth(t, "zems0", "zems1")
	if err := netlink.LinkSetMaster(near, red); err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetUp(near); err != nil {
		t.Fatal(err)
	}
	vrftest.AddAddress(t, near, "10.0.0.1/24")
	vrftest.AddDummy(t, "zems2", red, "10.1.0.1/24")
	vrftest.AddDummy(t, "zems3", red, "10.2.0.1/24")
	late := vrftest.AddDummy(t, "zems4", red, "10.3.0.1/24")
	if err := netlink.LinkSetDown(late); err != nil {
		t.Fatal(err)
	}
	ordinary := vrftest.AddDummy(t, "zems5", red)
	addDefaultRoute(t, &netlink.Route{LinkIndex: ordinary.Attrs().Index, Table: 1001, Scope: netlink.SCOPE_LINK}, "0.0.0.0/0")
	configured := []configuredAddress{
		{Interface: "zems2", Prefix: netip.MustParsePrefix("10.1.0.1/24"), Instance: "red"},
		{Interface: "zems3", Prefix: netip.MustParsePrefix("10.2.0.1/24"), Instance: "red"},
		{Interface: "zems4", Prefix: netip.MustParsePrefix("10.3.0.1/24"), Instance: "red"},
	}
	leaving := make(map[string]func() uint64)
	for _, device := range []string{"zems2", "zems3", "zems4", "zems5"} {
		leaving[device] = countPackets(t, "watch-"+device, nftables.ChainHookForward, *nftables.ChainPriorityFilter, expr.MetaKeyOIFNAME, device, false)
	}
	// flows waits for packets that leave by device from now on.
	flows := func(when, device string) {
		t.Helper()
		before := leaving[device]()
		deadline := time.Now().Add(5 * time.Second)
		for leaving[device]()-before < steeredPackets {
			if time.Now().After(deadline) {
				t.Fatalf("%s: only %d packets left by %s", when, leaving[device]()-before, device)
			}
			time.Sleep(10 * time.Millisecond) // sleep(poll-interval): the counter of the kernel has no event to wait on
		}
	}
	// over answers a policy that sends the packets of the host to hop behind member.
	over := func(member, hop string) PolicyRoute {
		policy := on(steering("p", hop), "zems0@red")
		policy.Rules[0].Match.Protocol = "udp"
		policy.Rules[0].Action.Member = member
		return policy
	}
	first, second := over("zems2", "10.1.0.9"), over("zems3", "10.2.0.9")

	newState := func() *policyState {
		return &policyState{openKernel: policyRouting.openKernel, register: policyRouting.register, reconcile: policyRouting.reconcile}
	}
	s := newState()
	t.Cleanup(func() { s.stop(true, true) })
	sendAlways(t, addNeighbor(t, far))
	flows("with no policy", "zems5")
	if err := s.apply(withRed(configured, first)); err != nil {
		t.Fatal(err)
	}
	flows("after the first install", "zems2")

	// steered runs change and says that no packet took the ordinary route meanwhile.
	steered := func(when, device string, change func()) {
		t.Helper()
		before := leaving["zems5"]()
		change()
		flows(when, device)
		if got := leaving["zems5"]() - before; got != 0 {
			t.Errorf("%s: %d packets took the ordinary route", when, got)
		}
	}
	install := func(policies ...PolicyRoute) func() {
		return func() {
			t.Helper()
			if err := s.apply(withRed(configured, policies...)); err != nil {
				t.Fatal(err)
			}
		}
	}
	steered("a changed next hop", "zems3", install(second))
	inFront := over("zems2", "10.1.0.9")
	inFront.Name = "first"
	inFront.Rules[0].Match.Protocol = "tcp"
	steered("a policy in front", "zems3", install(inFront, second))
	steered("the policy in front goes", "zems3", install(second))

	refused := errors.New("refused by the test")
	fails := func() {
		t.Helper()
		before, _ := heldNow(t)
		if err := s.apply(withRed(configured, first)); !errors.Is(err, refused) {
			t.Fatalf("install = %v, want the refusal", err)
		}
		after, _ := heldNow(t)
		if !slices.Equal(after.IPRules, before.IPRules) || !slices.Equal(after.AutoRoutes, before.AutoRoutes) {
			t.Errorf("after the failure the kernel holds %+v, want %+v", after, before)
		}
	}
	steered("a failure before ze_pr", "zems3", func() {
		open := s.openKernel
		s.openKernel = func() (policyKernel, error) {
			kernel, err := open()
			if err != nil {
				return nil, err
			}
			return &refusingKernel{policyKernel: kernel, refusal: refused}, nil
		}
		fails()
		s.openKernel = open
	})
	steered("a failure after ze_pr", "zems3", func() {
		reconcile, lost := s.reconcile, false
		s.reconcile = func() error {
			err := reconcile()
			if !lost {
				lost = true
				return errors.Join(refused, err)
			}
			return err
		}
		fails()
		s.reconcile = reconcile
	})

	steered("a start over what is there", "zems2", func() {
		s = newState()
		install(first)()
	})
	if held, _ := heldNow(t); len(held.IPRules) != 1 || len(held.AutoRoutes) != 1 {
		t.Errorf("after the start the kernel holds %+v, want one rule and one route", held)
	}

	install(over("zems4", "10.3.0.9"))()
	flows("a next hop behind a member that is down", "zems5")
	if err := netlink.LinkSetUp(late); err != nil {
		t.Fatal(err)
	}
	s.repair()
	flows("after the member is up", "zems4")
}

// VALIDATES: the route of a next hop stays when its member loses the carrier, and an install
// writes one over such a member and owes nothing. The route goes with a member that is
// deleted, an install then owes its next hop, and repair writes it over the device that
// takes the name later.
// PREVENTS: a next hop owed for a cable that is out, and a commit that fails because the
// device of a member is not there.
//
// MUTATION: repair without writeLostRoutes, and "with the member made again" finds no route.
func TestPolicyMemberLinkLossNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	red := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
	// addMember makes the member and answers it with the other end of its cable.
	addMember := func() (netlink.Link, netlink.Link) {
		t.Helper()
		member, peer := addVeth(t, "zeml0", "zeml1")
		if err := netlink.LinkSetMaster(member, red); err != nil {
			t.Fatal(err)
		}
		for _, link := range []netlink.Link{member, peer} {
			if err := netlink.LinkSetUp(link); err != nil {
				t.Fatal(err)
			}
		}
		vrftest.AddAddress(t, member, "10.0.0.1/24")
		return member, peer
	}
	member, peer := addMember()
	configured := []configuredAddress{{Interface: "zeml0", Prefix: netip.MustParsePrefix("10.0.0.1/24"), Instance: "red"}}
	s := newKernelState(t)
	install := func(hop string) {
		t.Helper()
		policy := on(steering("p", hop), "zeml0@red")
		policy.Rules[0].Action.Member = "zeml0"
		if err := s.apply(withRed(configured, policy)); err != nil {
			t.Fatal(err)
		}
	}
	// expect compares the routes of policy routing in the kernel with the ones installed.
	expect := func(when string, present bool) {
		t.Helper()
		var want []autoRouteSpec
		findings := 1
		if present {
			want, findings = s.current.result.AutoRoutes, 0
		}
		if held, _ := heldNow(t); !slices.Equal(held.AutoRoutes, want) {
			t.Errorf("%s: the kernel holds routes %+v, want %+v", when, held.AutoRoutes, want)
		}
		if found := s.checkNextHopRoutes(); len(found) != findings {
			t.Errorf("%s: findings %+v, want %d", when, found, findings)
		}
	}
	install("10.0.0.9")
	expect("after the install", true)

	if err := netlink.LinkSetDown(peer); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		now, err := netlink.LinkByIndex(member.Attrs().Index)
		if err != nil {
			t.Fatal(err)
		}
		if now.Attrs().OperState == netlink.OperLowerLayerDown || now.Attrs().OperState == netlink.OperDown {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the member is %s, want it with no carrier", now.Attrs().OperState)
		}
		time.Sleep(10 * time.Millisecond) // sleep(poll-interval): the state of a link is read, and the test has no monitor
	}
	expect("with no carrier", true)
	install("10.0.0.8")
	expect("an install with no carrier", true)

	if err := netlink.LinkDel(member); err != nil {
		t.Fatal(err)
	}
	expect("with the member deleted", false)
	install("10.0.0.7")
	expect("an install with the member deleted", false)
	s.repair()
	expect("a repair with the member deleted", false)
	addMember()
	s.repair()
	expect("with the member made again", true)
}

// VALIDATES: two interfaces of the default instance hold one prefix and the first is down:
// the route goes in over the one that is up, and nothing is owed, with and without an
// instance on the router.
// PREVENTS: a next hop owed to an interface that is down while another one reaches it.
func TestPolicyNextHopOfTwoInterfacesNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, instance := range []bool{false, true} {
		t.Run(map[bool]string{false: "no instance", true: "an instance"}[instance], func(t *testing.T) {
			enterNamespace(t)
			if instance {
				red := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
				vrftest.AddDummy(t, "zeptm", red, "192.0.2.4/24")
			}
			down := vrftest.AddDummy(t, "zept0", nil, "192.0.2.1/24")
			up := vrftest.AddDummy(t, "zept1", nil, "192.0.2.3/24")
			if err := netlink.LinkSetDown(down); err != nil {
				t.Fatal(err)
			}
			s := newKernelState(t)
			if err := s.install([]PolicyRoute{steering("p", "192.0.2.9")}, []configuredAddress{
				{Interface: "zept0", Prefix: netip.MustParsePrefix("192.0.2.1/24")},
				{Interface: "zept1", Prefix: netip.MustParsePrefix("192.0.2.3/24")},
			}); err != nil {
				t.Fatal(err)
			}
			table := int(s.current.result.AutoRoutes[0].Table)
			routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{Table: table}, netlink.RT_FILTER_TABLE)
			if err != nil {
				t.Fatal(err)
			}
			if len(routes) != 1 || routes[0].LinkIndex != up.Attrs().Index {
				t.Errorf("routes = %+v, want one over zept1", routes)
			}
			if found := s.checkNextHopRoutes(); len(found) != 0 {
				t.Errorf("findings = %+v, want none", found)
			}
		})
	}
}
