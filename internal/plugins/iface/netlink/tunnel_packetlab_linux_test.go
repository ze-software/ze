// Design: docs/features/interfaces.md -- tunnel kinds
// Related: tunnel_linux_test.go -- withTunnelNetNS, the netns harness
// Related: tunnel_rfc_integration_linux_test.go -- upLink, encapLimitOption
// Related: rfc4213_tunnel_mtu_integration_linux_test.go -- sit MTU and DF
// Related: rfc4213_decapsulation_integration_linux_test.go -- sit receive path
// Related: rfc4213_neighbor_integration_linux_test.go -- sit links and Neighbor Discovery
// Related: rfc2473_tunnel_integration_linux_test.go -- ip6tnl and ipip6
//
// The packet lab the tunnel RFC tests share. The namespace is a router with two
// veth links: "und0", the underlay the tunnel packets cross, and "in0", the
// network of the host whose packets enter the tunnel. The test holds the far
// end of each link through an AF_PACKET socket: it is the inside host, the
// tunnel's remote end and any router between them, and it reads every packet
// the router sends.
//
// Every neighbor of the router is a permanent entry for one link-layer address
// no device carries, so the far ends' own IP stack never takes a packet.

//go:build linux

package ifacenetlink

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	// labWait bounds the wait for a packet the test requires.
	labWait = 3 * time.Second
	// labQuiet is how long a test listens for a packet that must not come.
	labQuiet = 300 * time.Millisecond

	labUnderlayMTU = 1500

	// farPrefix6 and farPrefix4 hold the hosts behind the tunnel's remote end.
	farPrefix6 = "2001:db8:b::/64"
	farPrefix4 = "203.0.113.0/24"

	protoICMPv4  = 1
	protoIPIP    = 4
	protoUDP     = 17
	protoIPv6    = 41
	protoICMPv6  = 58
	protoNone    = 59
	protoDstOpts = 60

	ipv4HeaderLen = 20
	ipv6HeaderLen = 40
	udpHeaderLen  = 8
	icmpHeaderLen = 8

	icmp6Unreachable  = 1
	icmp6TooBig       = 2
	icmp6TimeExceeded = 3
	icmp6ParamProblem = 4
)

var (
	labRouter4   = netip.MustParseAddr("192.0.2.1")
	labRemote4   = netip.MustParseAddr("192.0.2.2")
	labSecond4   = netip.MustParseAddr("192.0.2.3")
	labStranger4 = netip.MustParseAddr("192.0.2.66")
	labTransit4  = netip.MustParseAddr("192.0.2.254")

	labRouter6  = netip.MustParseAddr("2001:db8:1::1")
	labRemote6  = netip.MustParseAddr("2001:db8:1::2")
	labMoved6   = netip.MustParseAddr("2001:db8:1::9")
	labTransit6 = netip.MustParseAddr("2001:db8:1::fe")

	labHost6 = netip.MustParseAddr("2001:db8:a::2")
	labFar6  = netip.MustParseAddr("2001:db8:b::2")
	labHost4 = netip.MustParseAddr("198.51.100.2")
	labFar4  = netip.MustParseAddr("203.0.113.2")

	// labPeerMAC is the link-layer address of every neighbor of the router.
	labPeerMAC = net.HardwareAddr{0x02, 0, 0, 0, 0, 0x99}
)

// packetTap reads whole IP packets from an AF_PACKET socket.
type packetTap struct{ fd int }

// openPacketTap taps one device, or every device of the namespace for index 0.
func openPacketTap(t *testing.T, index int) packetTap {
	t.Helper()
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, int(hostToNet16(unix.ETH_P_ALL)))
	if err != nil {
		t.Fatalf("packet socket: %v", err)
	}
	t.Cleanup(func() { unix.Close(fd) }) //nolint:errcheck // test socket
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: hostToNet16(unix.ETH_P_ALL), Ifindex: index}); err != nil {
		t.Fatalf("bind packet socket to device %d: %v", index, err)
	}
	timeout := unix.NsecToTimeval(int64(20 * time.Millisecond))
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout); err != nil {
		t.Fatalf("packet socket receive timeout: %v", err)
	}
	return packetTap{fd: fd}
}

// find reads until a received packet satisfies match, or window ends. Packets
// that do not match are dropped: the kernel's own MLD and router solicitations
// cross the same links.
func (p packetTap) find(t *testing.T, window time.Duration, match func([]byte) bool) ([]byte, bool) {
	t.Helper()
	buf := make([]byte, 1<<16)
	for deadline := time.Now().Add(window); time.Now().Before(deadline); {
		n, from, err := unix.Recvfrom(p.fd, buf, 0)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			t.Fatalf("read packet socket: %v", err)
		}
		link, ok := from.(*unix.SockaddrLinklayer)
		if !ok {
			t.Fatalf("packet socket answered a %T source", from)
		}
		if link.Pkttype == unix.PACKET_OUTGOING {
			continue // The same packet is read again where it arrives.
		}
		if n > 0 && match(buf[:n]) {
			return bytes.Clone(buf[:n]), true
		}
	}
	return nil, false
}

// receive answers the first packet that satisfies match, which must come.
func (p packetTap) receive(t *testing.T, what string, match func([]byte) bool) []byte {
	t.Helper()
	pkt, ok := p.find(t, labWait, match)
	if !ok {
		t.Fatalf("not received within %s: %s", labWait, what)
	}
	return pkt
}

// silent fails the test when a packet that satisfies match arrives.
func (p packetTap) silent(t *testing.T, what string, match func([]byte) bool) {
	t.Helper()
	if pkt, ok := p.find(t, labQuiet, match); ok {
		t.Fatalf("received, and must not be: %s\n%x", what, pkt[:min(len(pkt), 128)])
	}
}

// labWire is one veth link of the router. The test drives its far end.
type labWire struct {
	packetTap
	name      string
	nearIndex int
	nearMAC   net.HardwareAddr
	farIndex  int
}

// newLabWire creates the link, both ends up. The far end runs no IPv6, so
// every IPv6 packet read there is the router's.
func newLabWire(t *testing.T, name string, mtu int) *labWire {
	t.Helper()
	far := name + "p"
	attrs := netlink.NewLinkAttrs()
	attrs.Name = name
	if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: attrs, PeerName: far}); err != nil {
		t.Fatalf("veth %s: %v", name, err)
	}
	labSysctl(t, "ipv6/conf/"+far+"/disable_ipv6", "1")
	for _, end := range []string{name, far} {
		link, err := netlink.LinkByName(end)
		if err != nil {
			t.Fatalf("lookup %s: %v", end, err)
		}
		if err := netlink.LinkSetMTU(link, mtu); err != nil {
			t.Fatalf("mtu %d on %s: %v", mtu, end, err)
		}
	}
	upLink(t, name)
	upLink(t, far)
	nearLink, farLink := labLinkOperUp(t, name), labLinkOperUp(t, far)
	return &labWire{
		packetTap: openPacketTap(t, farLink.Attrs().Index),
		name:      name,
		nearIndex: nearLink.Attrs().Index,
		nearMAC:   nearLink.Attrs().HardwareAddr,
		farIndex:  farLink.Attrs().Index,
	}
}

// labLinkOperUp waits until the kernel reports the link operational. A veth
// drops what it is given between the carrier and that state.
func labLinkOperUp(t *testing.T, name string) netlink.Link {
	t.Helper()
	for deadline := time.Now().Add(labWait); ; {
		link, err := netlink.LinkByName(name)
		if err != nil {
			t.Fatalf("lookup %s: %v", name, err)
		}
		if link.Attrs().OperState == netlink.OperUp {
			return link
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is %s after %s, want up", name, link.Attrs().OperState, labWait)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// labSysctl writes one network sysctl of the namespace.
func labSysctl(t *testing.T, key, value string) {
	t.Helper()
	if err := os.WriteFile("/proc/sys/net/"+key, []byte(value), 0o600); err != nil {
		t.Fatalf("sysctl net/%s=%s: %v", key, value, err)
	}
}

// labAddress adds an address, without Duplicate Address Detection.
func labAddress(t *testing.T, link netlink.Link, prefix string) {
	t.Helper()
	addr, err := netlink.ParseAddr(prefix)
	if err != nil {
		t.Fatalf("parse %s: %v", prefix, err)
	}
	addr.Flags = unix.IFA_F_NODAD
	if err := netlink.AddrAdd(link, addr); err != nil {
		t.Fatalf("address %s on %s: %v", prefix, link.Attrs().Name, err)
	}
}

// labRoute answers the route that sends prefix into link.
func labRoute(t *testing.T, link netlink.Link, prefix string) *netlink.Route {
	t.Helper()
	_, dst, err := net.ParseCIDR(prefix)
	if err != nil {
		t.Fatalf("parse %s: %v", prefix, err)
	}
	return &netlink.Route{LinkIndex: link.Attrs().Index, Dst: dst, Scope: netlink.SCOPE_LINK}
}

// neighbor resolves addr on the router's side of the link.
func (w *labWire) neighbor(t *testing.T, addr netip.Addr) {
	t.Helper()
	family := unix.AF_INET6
	if addr.Is4() {
		family = unix.AF_INET
	}
	if err := netlink.NeighSet(&netlink.Neigh{
		LinkIndex: w.nearIndex, Family: family, State: netlink.NUD_PERMANENT,
		IP: addr.AsSlice(), HardwareAddr: labPeerMAC,
	}); err != nil {
		t.Fatalf("neighbor %s on %s: %v", addr, w.name, err)
	}
}

// send puts one IP packet on the wire, addressed to the router.
func (w *labWire) send(t *testing.T, pkt []byte) {
	t.Helper()
	etherType := uint16(unix.ETH_P_IPV6)
	if pkt[0]>>4 == 4 {
		etherType = unix.ETH_P_IP
	}
	to := unix.SockaddrLinklayer{Protocol: hostToNet16(etherType), Ifindex: w.farIndex, Halen: 6}
	copy(to.Addr[:], w.nearMAC)
	if err := unix.Sendto(w.fd, pkt, 0, &to); err != nil {
		t.Fatalf("send %d octets on %s: %v", len(pkt), w.name, err)
	}
}

// tunnelLab is the router, the backend that installs its tunnels, and its wires.
type tunnelLab struct {
	backend       iface.Backend
	under, inside *labWire
}

// newTunnelLab builds the router in the current namespace.
func newTunnelLab(t *testing.T, b iface.Backend, insideMTU int) *tunnelLab {
	t.Helper()
	labSysctl(t, "ipv4/ip_forward", "1")
	labSysctl(t, "ipv4/conf/all/rp_filter", "0")
	labSysctl(t, "ipv4/conf/default/rp_filter", "0")
	labSysctl(t, "ipv6/conf/all/forwarding", "1")
	upLink(t, "lo")
	l := &tunnelLab{
		backend: b,
		under:   newLabWire(t, "und0", labUnderlayMTU),
		inside:  newLabWire(t, "in0", insideMTU),
	}
	under, inside := labLinkOperUp(t, l.under.name), labLinkOperUp(t, l.inside.name)
	labAddress(t, under, labRouter4.String()+"/24")
	labAddress(t, under, labRouter6.String()+"/64")
	labAddress(t, inside, "198.51.100.1/24")
	labAddress(t, inside, "2001:db8:a::1/64")
	for _, addr := range []netip.Addr{labRemote4, labSecond4, labStranger4, labRemote6} {
		l.under.neighbor(t, addr)
	}
	l.inside.neighbor(t, labHost6)
	l.inside.neighbor(t, labHost4)
	return l
}

// create installs a tunnel through the backend and routes the prefix far,
// when one is given, into it.
func (l *tunnelLab) create(t *testing.T, spec iface.TunnelSpec, far string) netlink.Link {
	t.Helper()
	if err := l.backend.CreateTunnel(spec); err != nil {
		t.Fatalf("create %s tunnel %s: %v", spec.Kind, spec.Name, err)
	}
	link, err := netlink.LinkByName(spec.Name)
	if err != nil {
		t.Fatalf("lookup %s: %v", spec.Name, err)
	}
	if far == "" {
		return link
	}
	if err := netlink.RouteAdd(labRoute(t, link, far)); err != nil {
		t.Fatalf("route %s into %s: %v", far, spec.Name, err)
	}
	return link
}

// sitSpec is a sit tunnel with the values the configuration defaults give.
func sitSpec(name string, remote netip.Addr) iface.TunnelSpec {
	return iface.TunnelSpec{
		Kind: iface.TunnelKindSIT, Name: name,
		LocalAddress: labRouter4.String(), RemoteAddress: remote.String(),
		TTL: 64, TTLSet: true, TosSet: true,
	}
}

// ip6tnlSpec is an ip6tnl or ipip6 tunnel with the values the configuration
// defaults give.
func ip6tnlSpec(kind iface.TunnelKind, remote netip.Addr) iface.TunnelSpec {
	return iface.TunnelSpec{
		Kind: kind, Name: "tel0",
		LocalAddress: labRouter6.String(), RemoteAddress: remote.String(),
		HopLimit: 64, HopLimitSet: true, TClassSet: true,
		EncapLimit: 4, EncapLimitSet: true,
	}
}

// fromTunnel sends inner to the router in an IPv4 Protocol 41 packet.
func (l *tunnelLab) fromTunnel(t *testing.T, source netip.Addr, inner []byte) {
	t.Helper()
	l.under.send(t, buildIPv4(source, labRouter4, protoIPv6, false, inner))
}

// ---- packets ----

// onesSum adds data to a running Internet checksum.
func onesSum(sum uint32, data []byte) uint32 {
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(data[i:]))
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return sum
}

// checksum6 is the checksum of an upper-layer packet over the IPv6 pseudo-header.
func checksum6(source, destination netip.Addr, next byte, upper []byte) uint16 {
	sum := onesSum(uint32(next), source.AsSlice())
	sum = onesSum(sum, destination.AsSlice())
	sum = onesSum(sum+uint32(len(upper)), upper)
	return ^uint16(sum)
}

func buildIPv6(source, destination netip.Addr, next, hops byte, payload []byte) []byte {
	pkt := make([]byte, ipv6HeaderLen, ipv6HeaderLen+len(payload))
	pkt[0] = 0x60
	binary.BigEndian.PutUint16(pkt[4:], uint16(len(payload)))
	pkt[6], pkt[7] = next, hops
	copy(pkt[8:], source.AsSlice())
	copy(pkt[24:], destination.AsSlice())
	return append(pkt, payload...)
}

func buildIPv4(source, destination netip.Addr, protocol byte, dontFragment bool, payload []byte) []byte {
	pkt := make([]byte, ipv4HeaderLen, ipv4HeaderLen+len(payload))
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:], uint16(ipv4HeaderLen+len(payload)))
	binary.BigEndian.PutUint16(pkt[4:], 0x1234)
	if dontFragment {
		pkt[6] = 0x40
	}
	pkt[8], pkt[9] = 64, protocol
	copy(pkt[12:], source.AsSlice())
	copy(pkt[16:], destination.AsSlice())
	binary.BigEndian.PutUint16(pkt[10:], ^uint16(onesSum(0, pkt)))
	return append(pkt, payload...)
}

// buildUDP answers an IP packet of exactly size octets holding one UDP
// datagram, in the family of its addresses. The port tells the packets of one
// test apart. An IPv4 packet has the Don't Fragment bit set.
func buildUDP(source, destination netip.Addr, port uint16, size int) []byte {
	header := ipv6HeaderLen
	if source.Is4() {
		header = ipv4HeaderLen
	}
	udp := make([]byte, size-header)
	for i := range udp {
		udp[i] = byte(i % 251)
	}
	binary.BigEndian.PutUint16(udp[0:], port)
	binary.BigEndian.PutUint16(udp[2:], port)
	binary.BigEndian.PutUint16(udp[4:], uint16(len(udp)))
	binary.BigEndian.PutUint16(udp[6:], 0)
	if source.Is4() {
		return buildIPv4(source, destination, protoUDP, true, udp)
	}
	sum := checksum6(source, destination, protoUDP, udp)
	if sum == 0 {
		sum = 0xffff
	}
	binary.BigEndian.PutUint16(udp[6:], sum)
	return buildIPv6(source, destination, protoUDP, 64, udp)
}

// buildICMPv6 answers an ICMPv6 message of Code 0 whose second 32-bit word is word.
func buildICMPv6(source, destination netip.Addr, kind byte, word uint32, body []byte) []byte {
	msg := make([]byte, icmpHeaderLen, icmpHeaderLen+len(body))
	msg[0] = kind
	binary.BigEndian.PutUint32(msg[4:], word)
	msg = append(msg, body...)
	binary.BigEndian.PutUint16(msg[2:], checksum6(source, destination, protoICMPv6, msg))
	// Neighbor Discovery requires a Hop Limit of 255, and an error allows it.
	return buildIPv6(source, destination, protoICMPv6, 255, msg)
}

// belowHops answers the part of an IP packet a router leaves alone: everything
// after the hop limit, or after the TTL and header checksum. It is nil when
// pkt is no IP packet with addresses and eight octets of payload.
func belowHops(pkt []byte) []byte {
	if len(pkt) < ipv4HeaderLen+8 {
		return nil
	}
	if pkt[0]>>4 == 4 {
		return pkt[12:]
	}
	if len(pkt) < ipv6HeaderLen+8 {
		return nil
	}
	return pkt[8:]
}

// samePacket matches want after any number of router hops.
func samePacket(want []byte) func([]byte) bool {
	return func(pkt []byte) bool {
		return pkt[0]>>4 == want[0]>>4 && bytes.Equal(belowHops(pkt), belowHops(want))
	}
}

// inSixInFour matches an IPv4 Protocol 41 packet that carries inner.
func inSixInFour(inner []byte) func([]byte) bool {
	return func(pkt []byte) bool {
		if len(pkt) <= ipv4HeaderLen || pkt[0] != 0x45 || pkt[9] != protoIPv6 {
			return false
		}
		return samePacket(inner)(pkt[ipv4HeaderLen:])
	}
}

// inIPv6Tunnel matches an IPv6 packet to remote that carries inner, after a
// Destination Options header when there is one.
func inIPv6Tunnel(remote netip.Addr, inner []byte) func([]byte) bool {
	return func(pkt []byte) bool {
		if len(pkt) < ipv6HeaderLen+8 || pkt[0]>>4 != 6 || !bytes.Equal(pkt[24:40], remote.AsSlice()) {
			return false
		}
		next, offset := pkt[6], ipv6HeaderLen
		if next == protoDstOpts {
			next, offset = pkt[40], offset+(int(pkt[41])+1)*8
		}
		if next != protoIPv6 && next != protoIPIP {
			return false
		}
		return offset < len(pkt) && samePacket(inner)(pkt[offset:])
	}
}

// icmpErrorAbout matches an ICMP or ICMPv6 error of the given type, sent to the
// source of original and quoting original.
func icmpErrorAbout(original []byte, kind byte) func([]byte) bool {
	return func(pkt []byte) bool {
		if pkt[0]>>4 != original[0]>>4 {
			return false
		}
		header, protocol, sources, destinations := ipv6HeaderLen, 6, 8, 24
		want, addressLen := byte(protoICMPv6), 16
		if pkt[0]>>4 == 4 {
			header, protocol, sources, destinations = ipv4HeaderLen, 9, 12, 16
			want, addressLen = protoICMPv4, 4
		}
		if len(pkt) < header+icmpHeaderLen || pkt[protocol] != want || pkt[header] != kind {
			return false
		}
		if !bytes.Equal(pkt[destinations:destinations+addressLen], original[sources:sources+addressLen]) {
			return false
		}
		quoted := belowHops(pkt[header+icmpHeaderLen:])
		return len(quoted) > 0 && bytes.HasPrefix(belowHops(original), quoted)
	}
}

// receiveICMPError reads the error of type kind about original and compares its
// code and its second 32-bit word (the MTU, or the pointer).
func (w *labWire) receiveICMPError(t *testing.T, original []byte, kind, code byte, word uint32) {
	t.Helper()
	pkt := w.receive(t, "an ICMP error about the packet the host sent", icmpErrorAbout(original, kind))
	requireICMPError(t, pkt, code, word)
}

// requireICMPError compares the code and second 32-bit word of an ICMP packet.
func requireICMPError(t *testing.T, pkt []byte, code byte, word uint32) {
	t.Helper()
	header := ipv6HeaderLen
	if pkt[0]>>4 == 4 {
		header = ipv4HeaderLen
	}
	message := pkt[header:]
	if message[1] != code {
		t.Fatalf("ICMP type %d has code %d, want %d", message[0], message[1], code)
	}
	if got := binary.BigEndian.Uint32(message[4:]); got != word {
		t.Fatalf("ICMP type %d code %d carries %d, want %d", message[0], message[1], got, word)
	}
}
