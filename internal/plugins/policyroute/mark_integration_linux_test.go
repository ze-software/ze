//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- how long the mark of a policy lives, in a real kernel
// Related: guard_integration_linux_test.go -- addNeighbor, addVeth, addDefaultRoute, received
// Related: member_integration_linux_test.go -- countPackets
// Related: circle_integration_linux_test.go -- a route that leads into the device of an instance

package policyroute

import (
	"encoding/binary"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The interfaces of these tests. A host sends to markIn.
const (
	markIn   = "zemk0"
	markNear = "zemk2" // The end of the pair that a policy sends to.
	markFar  = "zemk3" // The end where the packet comes back in.
	markSink = "zemk4" // Where the ordinary routes behind markFar lead.
)

// enterForwarder puts the test in a namespace that forwards, and that takes a packet
// whatever its source is. The interfaces that the test makes afterwards inherit both.
func enterForwarder(t *testing.T) {
	t.Helper()
	enterNamespace(t)
	for path, value := range map[string]string{
		"/proc/sys/net/ipv4/ip_forward":             "1",
		"/proc/sys/net/ipv6/conf/all/forwarding":    "1",
		"/proc/sys/net/ipv4/conf/all/rp_filter":     "0",
		"/proc/sys/net/ipv4/conf/default/rp_filter": "0",
	} {
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// installMarking installs policies as a commit does, and takes them out when the test ends.
func installMarking(t *testing.T, policies ...PolicyRoute) {
	t.Helper()
	s := &policyState{openKernel: policyRouting.openKernel, register: policyRouting.register, reconcile: policyRouting.reconcile}
	if err := s.install(policies, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.stop(true, true) })
}

// steerAll answers a policy that sends each packet of device to table.
func steerAll(name, device, instance string, table uint32) PolicyRoute {
	return PolicyRoute{Name: name, Interfaces: []InterfaceSpec{{Name: device, Instance: instance}}, Rules: everyPacketTo(table)}
}

// addUp puts link in master, when there is one, and sets it up.
func addUp(t *testing.T, link, master netlink.Link) {
	t.Helper()
	if master != nil {
		if err := netlink.LinkSetMaster(link, master); err != nil {
			t.Fatalf("put %s in %s: %v", link.Attrs().Name, master.Attrs().Name, err)
		}
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatalf("set %s up: %v", link.Attrs().Name, err)
	}
}

// addMarkIn makes the interface that the host of addNeighbor sends to, and answers the end
// that goes to the host.
func addMarkIn(t *testing.T, master netlink.Link) netlink.Link {
	t.Helper()
	in, hostEnd := addVeth(t, markIn, "zemk1")
	addUp(t, in, master)
	vrftest.AddAddress(t, in, "10.0.0.1/24")
	vrftest.AddAddress(t, in, "2001:db8::1/64")
	return hostEnd
}

// addDefaults gives table a default route of both families over link, with no gateway.
func addDefaults(t *testing.T, link netlink.Link, table int) {
	t.Helper()
	addDefaultRoute(t, &netlink.Route{LinkIndex: link.Attrs().Index, Table: table, Scope: netlink.SCOPE_LINK}, "0.0.0.0/0")
	addDefaultRoute(t, &netlink.Route{LinkIndex: link.Attrs().Index, Table: table}, "::/0")
}

// waitPackets waits until count answers at least want, for five seconds at the most, and
// answers what it counted last.
func waitPackets(count func() uint64, want uint64) uint64 {
	got := count()
	for deadline := time.Now().Add(5 * time.Second); got < want && time.Now().Before(deadline); got = count() {
		time.Sleep(10 * time.Millisecond) // sleep(poll-interval): the counter of the kernel has no event to wait on
	}
	return got
}

// removeArrivalRule takes the jump to the arrival chain out of ze_pr.
func removeArrivalRule(t *testing.T) {
	t.Helper()
	conn, err := openNftables()
	if err != nil {
		t.Fatal(err)
	}
	chains, err := conn.ListChainsOfTableFamily(nftables.TableFamilyINet)
	if err != nil {
		t.Fatal(err)
	}
	removed := 0
	for _, chain := range chains {
		if chain.Table.Name != policyRoutingTable {
			continue
		}
		rules, err := conn.GetRules(chain.Table, chain)
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range rules {
			for _, part := range rule.Exprs {
				verdict, isVerdict := part.(*expr.Verdict)
				if !isVerdict {
					continue
				}
				if verdict.Kind != expr.VerdictJump || verdict.Chain != arrivalChain {
					continue
				}
				if err := conn.DelRule(rule); err != nil {
					t.Fatal(err)
				}
				removed++
			}
		}
	}
	if err := conn.Flush(); err != nil {
		t.Fatalf("take the arrival rule out: %v", err)
	}
	if removed != 1 {
		t.Fatalf("%s has %d jumps to the chain %s, want 1", policyRoutingTable, removed, arrivalChain)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-5, AC-15, AC-24 -- the mark of a policy ends when
// its packet arrives again. A policy sends the packets of an interface to a table whose
// route leads over a veth pair with both ends in this namespace. Each packet crosses the
// pair once, and then follows the routes of the place of the far end. The policy steers
// the interface all the same when a VRF device, of Ze or made by hand, passes the packet to
// the hook a second time. In an instance, the router also gets a packet for its own address
// there.
// Method: a counter of the kernel counts the arrivals at the far end. As the positive
// control the test takes the arrival rule out, and the same packet crosses the pair again
// and again.
// PREVENTS: a packet that a policy of `red` sent to `blue` and that circles until its TTL
// ends, and a policy that steers nothing on a member.
//
// MUTATION: leave the term arrival-clear out of arrivalRule, and each packet arrives more
// than once. Leave the term arrival-instance out, and the packet of a VRF device loses its
// mark on its second pass, so none reaches the far end. Widen the match of the jump to every
// mark, and "a mark of another program" loses its mark.
func TestPolicyMarkEndsOnArrivalNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	noDevice := func(*testing.T) netlink.Link { return nil }
	for _, test := range []struct {
		name string
		// near and far make the master of each end. None is the default instance.
		near, far func(t *testing.T) netlink.Link
		farTable  int
		instance  string // The instance of the policy.
	}{
		{
			name: "from red to blue",
			near: func(t *testing.T) netlink.Link {
				return vrftest.AddDevice(t, redPlace.Instance, redPlace.Table, vrfnet.OwnedAliasPrefix+"red")
			},
			far: func(t *testing.T) netlink.Link {
				return vrftest.AddDevice(t, "blue", 1002, vrfnet.OwnedAliasPrefix+"blue")
			},
			farTable: 1002,
			instance: redPlace.Instance,
		},
		{
			name:     "from a VRF device made by hand",
			near:     func(t *testing.T) netlink.Link { return vrftest.AddDevice(t, "hand", 900, "") },
			far:      noDevice,
			farTable: unix.RT_TABLE_MAIN,
		},
		{name: "in the default instance", near: noDevice, far: noDevice, farTable: unix.RT_TABLE_MAIN},
	} {
		t.Run(test.name, func(t *testing.T) {
			enterForwarder(t)
			nearMaster, farMaster := test.near(t), test.far(t)
			moveLocalRule(t)
			hostEnd := addMarkIn(t, nearMaster)
			near, far := addVeth(t, markNear, markFar)
			addUp(t, near, nearMaster)
			addUp(t, far, farMaster)
			sink := vrftest.AddDummy(t, markSink, farMaster, "10.9.0.1/24", "2001:db8:9::1/64")
			addDefaults(t, sink, test.farTable)
			leadOverPair(t, near, far)
			installMarking(t, steerAll("p", markIn, test.instance, operatorTable))
			host := addNeighbor(t, hostEnd)
			arrivals := countPackets(t, "watch-far", nftables.ChainHookPrerouting, *nftables.ChainPriorityMangle+10, expr.MetaKeyIIFNAME, markFar, false)
			left := countPackets(t, "watch-sink", nftables.ChainHookPostrouting, *nftables.ChainPriorityMangle+10, expr.MetaKeyOIFNAME, markSink, false)

			strangers := []string{"203.0.113.7", "2001:db8:ffff::7"}
			for _, to := range strangers {
				arrived, gone := arrivals(), left()
				host.send(t, to, guardPort)
				if got := waitPackets(left, gone+1) - gone; got != 1 {
					t.Errorf("%d packets for %s left by the ordinary route behind the pair, want 1", got, to)
				}
				if got := arrivals() - arrived; got != 1 {
					t.Errorf("the packet for %s arrived %d times over the pair, want once", to, got)
				}
			}
			if farMaster != nil {
				expectOwnAddresses(t, host, farMaster.Attrs().Name)
			}

			removeArrivalRule(t)
			const circles = 10 // Far below the TTL of 64, and far above the one pass that is right.
			for _, to := range strangers {
				before := arrivals()
				host.send(t, to, guardPort)
				if got := waitPackets(arrivals, before+circles) - before; got < circles {
					t.Errorf("with no arrival rule the packet for %s arrived %d times, want at least %d: this pair cannot show a mark that lives on", to, got, circles)
				}
			}
		})
	}
	t.Run("the packet inside a tunnel", checkTunnelMark)
	t.Run("a mark of another program", checkForeignMark)
}

// leadOverPair gives operatorTable a default route of both families over near. The gateway
// is an address of nobody, and its neighbor entry leads to far.
func leadOverPair(t *testing.T, near, far netlink.Link) {
	t.Helper()
	for gateway, prefix := range map[string]string{"10.8.0.2": "0.0.0.0/0", "fe80::2": "::/0"} {
		ip := net.ParseIP(gateway)
		if err := netlink.NeighAdd(&netlink.Neigh{
			LinkIndex: near.Attrs().Index, IP: ip, HardwareAddr: far.Attrs().HardwareAddr, State: netlink.NUD_PERMANENT,
		}); err != nil {
			t.Fatalf("add the neighbor %s: %v", gateway, err)
		}
		addDefaultRoute(t, &netlink.Route{LinkIndex: near.Attrs().Index, Table: operatorTable, Gw: ip, Flags: int(netlink.FLAG_ONLINK)}, prefix)
	}
}

// expectOwnAddresses sends a packet to each address of the router in an instance, and
// expects it on a socket there.
func expectOwnAddresses(t *testing.T, host neighbor, instance string) {
	t.Helper()
	for _, own := range []struct {
		family   int
		address  string
		wildcard unix.Sockaddr
	}{
		{unix.AF_INET, "10.9.0.1", &unix.SockaddrInet4{Port: guardPort}},
		{unix.AF_INET6, "2001:db8:9::1", &unix.SockaddrInet6{Port: guardPort}},
	} {
		fd := udpSocket(t, own.family)
		if err := vrfnet.Bind(fd, instance); err != nil {
			t.Fatal(err)
		}
		if own.family == unix.AF_INET6 {
			if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
				t.Fatal(err)
			}
		}
		if err := unix.Bind(fd, own.wildcard); err != nil {
			t.Fatal(err)
		}
		host.send(t, own.address, guardPort)
		if !received(t, fd, 3*time.Second) {
			t.Errorf("the router did not receive the packet for %s, its address in %s", own.address, instance)
		}
	}
}

// socketOfHost opens a raw IPIP socket in the namespace of host.
func socketOfHost(t *testing.T, host neighbor) int {
	t.Helper()
	router, err := netns.Get()
	if err != nil {
		t.Fatal(err)
	}
	space, err := unix.IoctlRetInt(host.ipv4, unix.SIOCGSKNS)
	if err != nil {
		t.Fatalf("open the namespace of the host: %v", err)
	}
	defer func() {
		if err := errors.Join(router.Close(), unix.Close(space)); err != nil {
			t.Error(err)
		}
	}()
	if err := netns.Set(netns.NsHandle(space)); err != nil {
		t.Fatal(err)
	}
	fd, socketErr := unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_IPIP)
	if err := netns.Set(router); err != nil {
		t.Fatal(err)
	}
	if socketErr != nil {
		t.Fatal(socketErr)
	}
	t.Cleanup(func() {
		if err := unix.Close(fd); err != nil {
			t.Error(err)
		}
	})
	return fd
}

// sendInTunnel sends a UDP packet from the host to guardPort of address, inside an IPIP
// packet for the router. The kernel writes the outer header.
//
//	0                 20            28   29
//	| IPv4 header     | UDP header  | x  |
func sendInTunnel(t *testing.T, fd int, address string) {
	t.Helper()
	const ipOctets, udpOctets = 20, 8
	packet := make([]byte, ipOctets+udpOctets+1)
	packet[0] = 0x45 // Version 4, five words.
	binary.BigEndian.PutUint16(packet[2:], uint16(len(packet)))
	packet[8], packet[9] = 64, unix.IPPROTO_UDP // The TTL and the protocol.
	copy(packet[12:], net.IPv4(10, 0, 0, 9).To4())
	copy(packet[16:], net.ParseIP(address).To4())
	sum := uint32(0)
	for at := 0; at < ipOctets; at += 2 {
		sum += uint32(binary.BigEndian.Uint16(packet[at:]))
	}
	sum = sum>>16 + sum&0xFFFF
	sum += sum >> 16
	binary.BigEndian.PutUint16(packet[10:], ^uint16(sum))
	udp := packet[ipOctets:] // Its checksum of 0 says that there is none.
	binary.BigEndian.PutUint16(udp[0:], guardPort)
	binary.BigEndian.PutUint16(udp[2:], guardPort)
	binary.BigEndian.PutUint16(udp[4:], udpOctets+1)
	udp[udpOctets] = 'x'
	if err := unix.Sendto(fd, packet, 0, &unix.SockaddrInet4{Addr: [4]byte{10, 0, 0, 1}}); err != nil {
		t.Fatalf("send to %s in the tunnel: %v", address, err)
	}
}

// checkTunnelMark has a policy that marks the outer packets of an IPIP tunnel which ends on
// this router. The policies of the tunnel interface alone judge the inner packet: one that
// none of them takes leaves by main, and one that they take goes to their table.
func checkTunnelMark(t *testing.T) {
	enterForwarder(t)
	hostEnd := addMarkIn(t, nil)
	attributes := netlink.NewLinkAttrs()
	attributes.Name = "zemk5"
	tunnel := &netlink.Iptun{LinkAttrs: attributes, Local: net.IPv4(10, 0, 0, 1), Remote: net.IPv4(10, 0, 0, 9)}
	err := netlink.LinkAdd(tunnel)
	if errors.Is(err, unix.EOPNOTSUPP) {
		t.Skip("this kernel has no IPIP driver (CONFIG_NET_IPIP)")
	}
	if err != nil {
		t.Fatalf("add the tunnel: %v", err)
	}
	addUp(t, tunnel, nil)

	const ofOuter, ofTunnel = operatorTable, operatorTable + 1
	leftBy := map[int]func() uint64{}
	for table, name := range map[int]string{unix.RT_TABLE_MAIN: markSink, ofOuter: "zemk6", ofTunnel: "zemk7"} {
		addDefaults(t, vrftest.AddDummy(t, name, nil), table)
		leftBy[table] = countPackets(t, "watch-"+name, nftables.ChainHookPostrouting, *nftables.ChainPriorityMangle+10, expr.MetaKeyOIFNAME, name, false)
	}
	const plain, taken = "203.0.113.7", "203.0.113.8"
	ofTunnelPolicy := steerAll("q", attributes.Name, "", ofTunnel)
	ofTunnelPolicy.Rules = ofTunnelPolicy.Rules[:1] // The one of IPv4.
	ofTunnelPolicy.Rules[0].Match.DestinationAddresses = []string{taken + "/32"}
	installMarking(t, steerAll("p", markIn, "", ofOuter), ofTunnelPolicy)
	fd := socketOfHost(t, addNeighbor(t, hostEnd))

	expect := func(when, to string, wanted int) {
		t.Helper()
		before := map[int]uint64{}
		for table, count := range leftBy {
			before[table] = count()
		}
		sendInTunnel(t, fd, to)
		waitPackets(leftBy[wanted], before[wanted]+1)
		for table, count := range leftBy {
			want := uint64(0)
			if table == wanted {
				want = 1
			}
			if got := count() - before[table]; got != want {
				t.Errorf("%s: %d packets for %s left by table %d, want %d", when, got, to, table, want)
			}
		}
	}
	expect("no policy of the tunnel takes it", plain, unix.RT_TABLE_MAIN)
	expect("the policy of the tunnel takes it", taken, ofTunnel)
	removeArrivalRule(t)
	expect("the control, with no arrival rule", plain, ofOuter)
}

// checkForeignMark has another program that marks with 0x1 in front of ze_pr. Behind it the
// packet still has that mark.
func checkForeignMark(t *testing.T) {
	enterForwarder(t)
	hostEnd := addMarkIn(t, nil)
	vrftest.AddDummy(t, markSink, nil)
	installMarking(t, steerAll("p", markSink, "", operatorTable)) // It takes no packet of the host.
	host := addNeighbor(t, hostEnd)

	conn, err := openNftables()
	if err != nil {
		t.Fatal(err)
	}
	table := conn.AddTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: "another-program"})
	addChain := func(name string, priority nftables.ChainPriority, behindProbe ...expr.Any) *nftables.Chain {
		chain := conn.AddChain(&nftables.Chain{
			Name: name, Table: table, Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookPrerouting, Priority: &priority,
		})
		ofProbe := []expr.Any{
			&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_UDP}},
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 2, Len: 2},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binaryutil.BigEndian.PutUint16(guardPort)},
		}
		conn.AddRule(&nftables.Rule{Table: table, Chain: chain, Exprs: append(ofProbe, behindProbe...)})
		return chain
	}
	one := binaryutil.NativeEndian.PutUint32(1)
	addChain("before", *nftables.ChainPriorityMangle-10,
		&expr.Immediate{Register: 1, Data: one}, &expr.Meta{Key: expr.MetaKeyMARK, SourceRegister: true, Register: 1})
	behind := addChain("behind", *nftables.ChainPriorityMangle+10,
		&expr.Meta{Key: expr.MetaKeyMARK, Register: 1}, &expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: one}, &expr.Counter{})
	if err := conn.Flush(); err != nil {
		t.Fatalf("add the rules of another program: %v", err)
	}
	kept := func() uint64 {
		t.Helper()
		rules, err := conn.GetRules(table, behind)
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range rules {
			for _, part := range rule.Exprs {
				if counter, ok := part.(*expr.Counter); ok {
					return counter.Packets
				}
			}
		}
		t.Fatal("the counter behind ze_pr is gone")
		return 0
	}
	host.send(t, "10.0.0.1", guardPort)
	host.send(t, "2001:db8::1", guardPort)
	if got := waitPackets(kept, 2); got != 2 {
		t.Errorf("%d packets have the mark 0x1 of another program behind ze_pr, want 2", got)
	}
}

// outerRouter is a router with an interface for main and one for the table of a policy. Each
// of the two has a default route over its own interface.
type outerRouter struct {
	host           neighbor
	ofMain, ofMark netlink.Link
}

func newOuterRouter(t *testing.T) *outerRouter {
	t.Helper()
	enterForwarder(t)
	hostEnd := addMarkIn(t, nil)
	r := &outerRouter{
		ofMain: vrftest.AddDummy(t, markSink, nil, "192.0.2.1/24", "2001:db8:a::1/64"),
		ofMark: vrftest.AddDummy(t, "zemk6", nil, "10.7.0.1/24", "2001:db8:b::1/64"),
	}
	addDefaults(t, r.ofMain, unix.RT_TABLE_MAIN)
	addDefaults(t, r.ofMark, operatorTable)
	r.host = addNeighbor(t, hostEnd)
	return r
}

// expect sends packets to 203.0.113.7, and checks which of the two interfaces they leave by.
// The kernel sends a few packets over a new interface by itself, far fewer than the test.
func (r *outerRouter) expect(t *testing.T, when string, byMark bool) {
	t.Helper()
	main, mark := transmitted(t, r.ofMain), transmitted(t, r.ofMark)
	for range steeredPackets {
		r.host.send(t, "203.0.113.7", guardPort)
	}
	waitPackets(func() uint64 {
		return max(transmitted(t, r.ofMain)-main, transmitted(t, r.ofMark)-mark)
	}, steeredPackets)
	wanted, other := transmitted(t, r.ofMain)-main, transmitted(t, r.ofMark)-mark
	if byMark {
		wanted, other = other, wanted
	}
	if wanted < steeredPackets || other >= steeredPackets/2 {
		t.Errorf("%s: of %d packets %d left by the wanted table and %d by the other", when, steeredPackets, wanted, other)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-14 -- which routes the outer packet takes when a
// policy marked the packet inside. That of an SRv6 route is looked up with the mark, so it
// leaves by the table of a policy rule that takes both address families. That
// of a tunnel-mode IPsec SA as Ze writes it is looked up with no mark, so it leaves by the
// ordinary table.
// Method: main and the table of the policy each have a default route to an interface of
// their own, and the counters of the two say which one took the packets. The controls: with
// no policy the same SRv6 route sends the outer packet by main, and the same SA with the
// mark as its output mark sends it by the table of the policy.
// PREVENTS: a page that says of a tunnel what the kernel does not do, and an SA of Ze that a
// policy steers.
//
// MUTATION: give the state of xfrmStateFromParams an OutputMark with the mark of the policy,
// and the packets of "IPsec" leave by its table. The SRv6 half pins the kernel: no line of
// Ze is in its lookup.
func TestPolicyMarkOnOuterPacketNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	t.Run("SRv6", checkMarkOnSRv6)
	t.Run("IPsec", checkMarkOnIPsec)
}

func checkMarkOnSRv6(t *testing.T) {
	r := newOuterRouter(t)
	_, to, err := net.ParseCIDR("203.0.113.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []int{unix.RT_TABLE_MAIN, operatorTable} {
		err := netlink.RouteAdd(&netlink.Route{
			LinkIndex: r.ofMark.Attrs().Index, Table: table, Dst: to, Scope: netlink.SCOPE_LINK,
			// Mode 1 is SEG6_IPTUN_MODE_ENCAP, which buildSEG6Encap of fib-kernel writes.
			Encap: &netlink.SEG6Encap{Mode: 1, Segments: []net.IP{net.ParseIP("2001:db8:5::1")}},
		})
		if errors.Is(err, unix.EOPNOTSUPP) {
			t.Skip("this kernel has no SRv6 encapsulation (CONFIG_IPV6_SEG6_LWTUNNEL)")
		}
		if err != nil {
			t.Fatalf("add the SRv6 route to table %d: %v", table, err)
		}
	}
	r.expect(t, "the control, with no policy", false)
	// The outer packet is an IPv6 one with the mark of the IPv4 packet inside. Only a rule
	// that takes both families gives that mark a routing rule for IPv6 too, and an address
	// group is how a policy writes one.
	groups, err := policyLookupFromSections([]sdk.ConfigSection{
		policyGroupsSection(`"address-group":{"both":{"cidr":["203.0.113.0/24","2001:db8:ffff::/48"]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	policies := []PolicyRoute{steerAll("p", markIn, "", operatorTable)}
	policies[0].Rules = policies[0].Rules[:1]
	policies[0].Rules[0].Match.DestinationAddresses = []string{"@both"}
	if err := resolvePolicyGroups(policies, groups); err != nil {
		t.Fatal(err)
	}
	installMarking(t, policies...)
	r.expect(t, "with the policy", true)
}

func checkMarkOnIPsec(t *testing.T) {
	r := newOuterRouter(t)
	backend, err := dataplane.GetOrLoad("kernel")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dataplane.CloseBackend(); err != nil {
			t.Error(err)
		}
	})
	const reqID = 91
	source, target := net.ParseIP("192.0.2.1"), net.ParseIP("198.51.100.9")
	if err := backend.InstallSA(dataplane.SAParams{
		SPI: 0x43010091, Src: source, Dst: target, Proto: dataplane.ProtoESP, Mode: dataplane.ModeTunnel, ReqID: reqID,
		Dir: dataplane.SADirOut, IsAEAD: true, EncAlgo: "aes256gcm", EncKey: make([]byte, 36),
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.InstallPolicy(dataplane.SPParams{
		Src: &net.IPNet{IP: net.IPv4(10, 0, 0, 0).To4(), Mask: net.CIDRMask(24, 32)},
		Dst: &net.IPNet{IP: net.IPv4(203, 0, 113, 0).To4(), Mask: net.CIDRMask(24, 32)},
		Dir: dataplane.SADirOut, Proto: dataplane.ProtoESP, Mode: dataplane.ModeTunnel, ReqID: reqID,
		Owner: "outer-mark", Priority: dataplane.PriorityChildSA, TunnelSrc: source, TunnelDst: target,
	}); err != nil {
		t.Fatal(err)
	}
	installMarking(t, steerAll("p", markIn, "", operatorTable))
	r.expect(t, "the SA as Ze writes it", false)

	rules, err := netlink.RuleList(netlink.FAMILY_V4)
	if err != nil {
		t.Fatal(err)
	}
	ofPolicy := uint32(0)
	for i := range rules {
		if rules[i].Table == operatorTable {
			ofPolicy = rules[i].Mark
		}
	}
	if ofPolicy == 0 {
		t.Fatal("the policy has no routing rule with a mark")
	}
	states, err := netlink.XfrmStateList(netlink.FAMILY_V4)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 {
		t.Fatalf("the kernel has %d SAs, want the one of this test", len(states))
	}
	state := &states[0]
	if err := netlink.XfrmStateDel(state); err != nil {
		t.Fatal(err)
	}
	state.Selector = nil // The dump fills it with zeros. InstallSA sends none.
	state.OutputMark = &netlink.XfrmMark{Value: ofPolicy, Mask: 0xFFFFFFFF}
	if err := netlink.XfrmStateAdd(state); err != nil {
		t.Fatalf("add the SA with an output mark: %v", err)
	}
	r.expect(t, "the control, the SA with an output mark", true)
}
