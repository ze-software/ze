//go:build linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the receive requirement on the OSPFv3 socket
// Related: ipsec_install.go -- secure and transportSocketProtector, the producers under test
// Related: ipsec_shared.go -- the kernel entries two instances share
// Related: ipsec_wire_integration_linux_test.go -- newWireEnds, and the test's own ESP code
package ospf

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	_ "github.com/ze-software/ze/internal/plugins/iface/netlink" // the product iface backend, which the transport resolves the link through
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	"github.com/ze-software/ze/internal/test/userns"
)

// wireInstance is one OSPFv3 instance on Ze's end of the pair: the daemon's own transport,
// with its own OSPF socket, and the daemon's own IPsec installer.
type wireInstance struct {
	t         *testing.T
	w         *ipsecWire
	name      string
	id        uint8 // the Instance ID, which the transport reads at octet 14
	transport *ospfv3transport.Transport
	inst      *ipsecInstaller
}

// wireSocketBench enters a namespace with the pair and the product's iface backend. It
// answers false in the parent process, which only runs the child.
func wireSocketBench(t *testing.T) (*ipsecWire, string, bool) {
	t.Helper()
	if !userns.Enter(t) {
		return nil, "", false
	}
	requireXFRM(t)
	if err := iface.LoadBackend("kernel"); err != nil {
		t.Fatalf("load the iface backend: %v", err)
	}
	t.Cleanup(func() { _ = iface.CloseBackend() })
	w, name := newWireEnds(t)
	return w, name, true
}

func newWireInstance(t *testing.T, w *ipsecWire, name string, id uint8, source func() (ipsecDataplane, error)) *wireInstance {
	t.Helper()
	transport := ospfv3transport.New(ospfv3transport.NewBackend())
	inst := newIPsecInstaller(nil, nil)
	inst.dpSource = source
	inst.setTransportSource(transport.InterfaceSource)
	inst.setSocketProtector(transportSocketProtector(transport))
	transport.SetSecurer(inst.secure)
	transport.OnInterfaceDown(inst.onInterfaceDown)
	t.Cleanup(inst.Close)
	t.Cleanup(transport.Close)
	return &wireInstance{t: t, w: w, name: name, id: id, transport: transport, inst: inst}
}

// reopen gives the interface block, or none, the way engine.reconcile does.
func (i *wireInstance) reopen(block *ipsecInterfaceConfig) {
	i.t.Helper()
	i.inst.setConfig([]interfaceConfig{{Name: i.name, IPsec: block}})
	i.transport.DisableInterface(i.name)
	i.transport.EnableInterface(i.name, i.id)
	if err := i.transport.HandleLinkUp(i.name); err != nil {
		i.t.Fatalf("open the OSPFv3 socket on %s: %v", i.name, err)
	}
}

// payload is an OSPF payload for this instance. A tag stays under 15 octets.
func (i *wireInstance) payload(tag string) []byte {
	payload := wirePayload(tag)
	payload[14] = i.id
	return payload
}

// receive waits for one packet and requires it to be the wanted payload, so a payload that
// had to be discarded fails here if it arrived first.
func (i *wireInstance) receive(what string, want []byte) {
	i.t.Helper()
	select {
	case got := <-i.transport.Receive():
		if !bytes.Equal(got.Payload, want) {
			i.t.Fatalf("instance %d received %q, want %s", i.id, bytes.TrimRight(got.Payload, "\x00"), what)
		}
	case <-time.After(wireWait):
		i.t.Fatalf("instance %d did not receive %s inside %s", i.id, what, wireWait)
	}
}

// refuse sends a clear packet and waits until the kernel counts it as unprotected. A later
// receive proves that it did not arrive.
func (i *wireInstance) refuse(to netip.Addr) {
	i.t.Helper()
	counted := xfrmStat(i.t, wireStatUnprotected)
	i.w.inject(wireIPv6(wireTo(to), ospfv3transport.Protocol, i.payload("clear")))
	deadline := time.Now().Add(wireWait)
	for xfrmStat(i.t, wireStatUnprotected) == counted {
		if time.Now().After(deadline) {
			i.t.Fatalf("the kernel did not count an unprotected packet to %s under %s", to, wireStatUnprotected)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestOSPFv3TransportSocketRequiresIPsec runs the daemon's own OSPFv3 socket and installer
// over a veth pair, and sends unicast OSPF to it as a neighbor would.
//
// VALIDATES: with an ipsec block, an unprotected OSPF packet to the router's link-local or
// to its global address is discarded and counted as unprotected, and a protected one is
// delivered. Without the block, the interface receives the unprotected packet.
// PREVENTS: the inbound policy alone guarding the interface. It matches no unicast packet,
// because the kernel compares its interface with lo, the device of a local route.
func TestOSPFv3TransportSocketRequiresIPsec(t *testing.T) {
	w, name, ok := wireSocketBench(t)
	if !ok {
		return
	}
	global := netip.MustParseAddr("fd00::1")
	wireAddGlobal(t, w.zeIndex, global)

	spec := wireESPConfig("")
	sa := wireSAFrom(spec)
	ospf := newWireInstance(t, w, name, 0, defaultDataplaneSource)
	ospf.reopen(&spec)

	before := ospf.payload("before")
	w.inject(sa.protect(t, wireTo(wireZe), 1, before))
	ospf.receive("the protected packet", before)
	for _, to := range []netip.Addr{wireZe, global} {
		ospf.refuse(to)
	}
	after := ospf.payload("after")
	w.inject(sa.protect(t, wireTo(wireZe), 2, after))
	ospf.receive("the protected packet that followed the unprotected ones", after)

	ospf.reopen(nil)
	plain := ospf.payload("plain")
	w.inject(wireIPv6(wireTo(wireZe), ospfv3transport.Protocol, plain))
	ospf.receive("the plain packet after the ipsec block was removed", plain)
}

// awaitClear waits for a packet of the socket that is open now, on an interface without IPsec.
func (i *wireInstance) awaitClear() {
	i.t.Helper()
	timeout := time.After(wireWait)
	for {
		select {
		case got := <-i.transport.Receive():
			if !got.Stale() {
				return
			}
		case <-timeout:
			i.t.Fatalf("no clear packet arrived without IPsec inside %s", wireWait)
		}
	}
}

// frame puts the Ethernet header of the neighbor in front of an IPv6 packet for Ze's end.
func (w *ipsecWire) frame(packet []byte) []byte {
	return slices.Concat(w.zeMAC, w.peerMAC, []byte{0x86, 0xdd}, packet)
}

// offer sends a frame as the neighbor. A full device queue refuses a frame under a flood,
// so the caller MUST send again until it sees what the frame causes.
func (w *ipsecWire) offer(frame []byte) {
	_ = unix.Sendto(w.packetFD, frame, 0, &unix.SockaddrLinklayer{Ifindex: w.peerIndex, Halen: 6})
}

// secureAfterClear makes each open wait until the new socket holds a clear packet, and
// protect the socket only then. The neighbor MUST send clear packets all the time.
func (i *wireInstance) secureAfterClear() {
	i.transport.SetSecurer(func(ifindex int, name string) error {
		socket, err := i.transport.InterfaceSocket(name)
		if err != nil {
			return err
		}
		if err := awaitQueued(socket); err != nil {
			return err
		}
		return i.inst.secure(ifindex, name)
	})
}

// awaitQueued waits until the socket holds a packet, and does not read it.
func awaitQueued(socket syscall.RawConn) error {
	var waitErr error
	if err := socket.Control(func(fd uintptr) {
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		deadline := time.Now().Add(wireWait)
		for poll[0].Revents&unix.POLLIN == 0 {
			left := time.Until(deadline)
			if left <= 0 {
				waitErr = fmt.Errorf("the new socket got no clear packet inside %s", wireWait)
				return
			}
			if _, err := unix.Poll(poll, int(left.Milliseconds())); err != nil && !errors.Is(err, unix.EINTR) {
				waitErr = fmt.Errorf("poll the new socket: %w", err)
				return
			}
		}
	}); err != nil {
		return err
	}
	return waitErr
}

// requireGuarded waits until the kernel refuses a clear packet for the socket that is open
// now. It then sends a packet protected with spec, and requires it to be the first one that
// OSPF gets from this socket. Packets keep their order from the socket to Receive, so a clear
// packet the socket let in before comes out first and fails here.
func (i *wireInstance) requireGuarded(change int, spec *ipsecInterfaceConfig) {
	i.t.Helper()
	counted := xfrmStat(i.t, wireStatUnprotected)
	deadline := time.Now().Add(wireWait)
	for xfrmStat(i.t, wireStatUnprotected) == counted {
		if time.Now().After(deadline) {
			i.t.Fatalf("change %d: the kernel refused no clear packet inside %s", change, wireWait)
		}
		time.Sleep(time.Millisecond)
	}

	sa, valid := wireSAFrom(*spec), i.payload("valid")
	resend := time.NewTicker(100 * time.Millisecond)
	defer resend.Stop()
	timeout := time.After(wireWait)
	seq := uint32(1)
	i.w.offer(i.w.frame(sa.protect(i.t, wireTo(wireZe), seq, valid)))
	for {
		select {
		case got := <-i.transport.Receive():
			if got.Stale() { // the engine drops a stale one
				continue
			}
			if !bytes.Equal(got.Payload, valid) {
				i.t.Fatalf("change %d let a clear packet in: %q", change, bytes.TrimRight(got.Payload, "\x00"))
			}
			return
		case <-resend.C:
			seq++
			i.w.offer(i.w.frame(sa.protect(i.t, wireTo(wireZe), seq, valid)))
		case <-timeout:
			i.t.Fatalf("change %d: no packet protected with the new key arrived inside %s", change, wireWait)
		}
	}
}

// TestOSPFv3KeyChangeAcceptsNoClearPacket adds, changes and removes the ipsec block again
// and again while a neighbor sends clear packets without a pause, to the group and to both
// addresses of the router.
//
// The flood alone does not put a clear packet on the wire during a change. le gives a test
// run a quarter of the cores, which is GOMAXPROCS=1 on a machine with four, and the sender
// then runs only while the test waits. So each change waits for the packets it needs: one in
// the new socket before the protection is on, and one refused after.
//
// VALIDATES: RFC 4552 Section 3 through every open and every key change: no clear packet
// reaches OSPF, and each new key works.
// PREVENTS: a clear packet that comes in while the socket is new, or while the old
// protection is off and the next one is not on.
func TestOSPFv3KeyChangeAcceptsNoClearPacket(t *testing.T) {
	w, name, ok := wireSocketBench(t)
	if !ok {
		return
	}
	ospf := newWireInstance(t, w, name, 0, newSharedIPsecDataplane(defaultDataplaneSource).open)
	ospf.secureAfterClear()

	global := netip.MustParseAddr("fd00::1")
	wireAddGlobal(t, w.zeIndex, global)
	var frames [][]byte
	for _, dst := range []netip.Addr{wireZe, global, wireGroup} {
		frames = append(frames, w.frame(wireIPv6(wireTo(dst), ospfv3transport.Protocol, ospf.payload("clear"))))
	}
	stop := make(chan struct{})
	var sender sync.WaitGroup
	sender.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				for _, frame := range frames {
					w.offer(frame)
				}
			}
		}
	})
	defer func() { close(stop); sender.Wait() }()

	esp, otherKey, ah := wireESPConfig(""), wireESPConfig(""), wireAHConfig(0)
	otherKey.AuthKey = hexKeyOf("7d", 32) // the same SPI under another key
	ah.SPI++
	specs := []*ipsecInterfaceConfig{nil, &esp, &otherKey, nil, &ah}
	for change := range 12 * len(specs) {
		spec := specs[change%len(specs)]
		ospf.reopen(spec)
		if spec == nil {
			ospf.awaitClear()
			continue
		}
		ospf.requireGuarded(change, spec)
	}
}

// TestOSPFv3InstancesOnOneInterfaceShareTheSA runs two address-family instances on one
// interface, each with its own socket.
//
// VALIDATES: RFC 5838 Section 4, both instances use the one SA: each refuses a clear
// packet and receives a protected one, and the second still does after the first stops.
// PREVENTS: a second OSPF socket on a protected interface that accepts clear packets.
func TestOSPFv3InstancesOnOneInterfaceShareTheSA(t *testing.T) {
	w, name, ok := wireSocketBench(t)
	if !ok {
		return
	}
	spec := wireESPConfig("")
	sa := wireSAFrom(spec)
	shared := newSharedIPsecDataplane(defaultDataplaneSource)
	first := newWireInstance(t, w, name, afIPv6UnicastMin, shared.open)
	second := newWireInstance(t, w, name, afIPv4UnicastMin, shared.open)
	first.reopen(&spec)
	second.reopen(&spec)

	// RFC requirement: RFC5838-4-1 positive -- an IPv6-unicast and an IPv4-unicast instance on one interface each receive packets protected with the same SPI and key and discard a clear one, and the IPv4-unicast instance still does after the other stops
	seq := uint32(0)
	check := func(instance *wireInstance, tag string) {
		t.Helper()
		instance.refuse(wireZe)
		seq++
		payload := instance.payload(tag)
		w.inject(sa.protect(t, wireTo(wireZe), seq, payload))
		instance.receive("the protected packet", payload)
	}
	check(first, "first")
	check(second, "second")
	first.transport.DisableInterface(name)
	check(second, "second alone")
}

// listedOSPFEntries counts the SAs and the policies in the kernel's own listing that
// removeLeftovers takes for OSPF's.
func listedOSPFEntries(t *testing.T) (sas, policies int) {
	t.Helper()
	dp, err := defaultDataplaneSource()
	if err != nil {
		t.Fatalf("reach the kernel's IPsec: %v", err)
	}
	states, err := dp.ListSAs(0)
	if err != nil {
		t.Fatalf("list the kernel's SAs: %v", err)
	}
	for i := range states {
		if isOSPFIPsecSA(&states[i]) {
			sas++
		}
	}
	listed, err := dp.ListPolicies()
	if err != nil {
		t.Fatalf("list the kernel's policies: %v", err)
	}
	for i := range listed {
		if _, ours := ospfIPsecPolicy(&listed[i]); ours {
			policies++
		}
	}
	return sas, policies
}

// TestOSPFv3OpensInClearAfterAKilledZe closes the socket of an instance with IPsec and leaves
// its kernel entries, as a kill does. A new instance then opens the interface without IPsec.
//
// VALIDATES: isOSPFIPsecSA and ospfIPsecPolicy know OSPF's own SAs and policies in the
// kernel's listing, for AH and for ESP. The new instance removes them and receives a clear
// packet to the group.
// PREVENTS: a leftover that Ze does not know again in the kernel's answer, such as an SA
// whose zero source the kernel lists in another form than Ze gave it.
func TestOSPFv3OpensInClearAfterAKilledZe(t *testing.T) {
	w, name, ok := wireSocketBench(t)
	if !ok {
		return
	}
	for _, spec := range []ipsecInterfaceConfig{wireESPConfig(""), wireAHConfig(0)} {
		killed := newWireInstance(t, w, name, 0, newSharedIPsecDataplane(defaultDataplaneSource).open)
		killed.reopen(&spec)
		killed.transport.OnInterfaceDown(func(int, string) {})
		killed.transport.DisableInterface(name)
		// The two groups and the link-local have an SA each. No neighbor was seen.
		if sas, policies := listedOSPFEntries(t); sas != 3 || policies != 3 {
			t.Fatalf("%s: Ze knows %d SAs and %d policies of the killed Ze in the kernel's listing, want 3 and 3", spec.Protocol, sas, policies)
		}

		ospf := newWireInstance(t, w, name, 0, newSharedIPsecDataplane(defaultDataplaneSource).open)
		ospf.reopen(nil)
		if sas, policies := listedOSPFEntries(t); sas != 0 || policies != 0 {
			t.Errorf("%s: %d SAs and %d policies of the killed Ze stay", spec.Protocol, sas, policies)
		}
		plain := ospf.payload("plain")
		w.inject(wireIPv6(wireTo(wireGroup), ospfv3transport.Protocol, plain))
		ospf.receive("the clear packet to the group", plain)
		ospf.transport.DisableInterface(name)
	}
}

// wireAddGlobal gives Ze's end a second, global address and waits until the kernel
// delivers to it.
func wireAddGlobal(t *testing.T, ifindex int, global netip.Addr) {
	t.Helper()
	link, err := netlink.LinkByIndex(ifindex)
	if err != nil {
		t.Fatalf("look up Ze's end: %v", err)
	}
	address, err := netlink.ParseAddr(global.String() + "/64")
	if err != nil {
		t.Fatalf("parse %s: %v", global, err)
	}
	address.Flags = unix.IFA_F_NODAD
	if err := netlink.AddrAdd(link, address); err != nil {
		t.Fatalf("add %s to Ze's end: %v", global, err)
	}
	ahProbeAwaitLocalRoute(t, ifindex, global)
}
