//go:build linux

// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- the groups VRRP advertisements are sent to
// Related: backend_linux.go -- addRoute, the forwarding state this router holds
// Related: integration_linux_test.go -- withNetNS
//
// VALIDATES: a router whose default route Ze installed forwards a unicast
// datagram and does not forward one addressed to the VRRP multicast groups.
// PREVENTS: a default route that also carries link-local scope multicast off
// the link it belongs to.
package fibkernel

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

const (
	scopeWait      = 5 * time.Second
	scopeProtoVRRP = 112 // RFC 5798 Section 5.1.1.4
)

// scopeFamily is the addressing of one family across the two links.
type scopeFamily struct {
	name      string
	group     netip.Addr // the VRRP group, and its link-layer address
	groupMAC  net.HardwareAddr
	host      netip.Addr // the sender on the first link
	near, far string     // Ze's address on each link
	nextHop   netip.Addr
	prefix    string // the default route Ze installs
	remote    netip.Addr
}

// scopeRouter is a router with two veth links. The test holds the far end of
// each, sends on the first and captures on both.
type scopeRouter struct {
	t       *testing.T
	in, out scopeLink
}

type scopeLink struct {
	ze   netlink.Link
	peer netlink.Link
	fd   int // a packet socket on the peer end
}

func newScopeLink(t *testing.T, h *netlink.Handle, name string) scopeLink {
	t.Helper()
	pair := &netlink.Veth{Name: name, PeerName: name + "p"}
	require.NoError(t, h.LinkAdd(pair), "create the veth pair")
	ze, err := h.LinkByName(pair.Name)
	require.NoError(t, err)
	peer, err := h.LinkByName(pair.PeerName)
	require.NoError(t, err)
	scopeSysctl(t, "ipv6/conf/"+pair.PeerName+"/disable_ipv6", "1")
	require.NoError(t, h.LinkSetUp(ze))
	require.NoError(t, h.LinkSetUp(peer))

	const every = uint16(unix.ETH_P_ALL&0xff) << 8
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, int(every))
	require.NoError(t, err, "packet socket")
	t.Cleanup(func() { _ = unix.Close(fd) })
	require.NoError(t, unix.Bind(fd, &unix.SockaddrLinklayer{Ifindex: peer.Attrs().Index, Protocol: every}))
	return scopeLink{ze: ze, peer: peer, fd: fd}
}

func scopeSysctl(t *testing.T, knob, value string) {
	t.Helper()
	require.NoError(t, os.WriteFile("/proc/sys/net/"+knob, []byte(value), 0o644), "write %s", knob)
}

// read returns the next packet the router sent on this link, or nil when none is
// queued. The test's own frames pass the socket on their way out and are skipped
// by their packet type.
func (l scopeLink) read(t *testing.T) []byte {
	t.Helper()
	buf := make([]byte, 2048)
	for {
		n, from, err := unix.Recvfrom(l.fd, buf, 0)
		if errors.Is(err, unix.EAGAIN) {
			return nil
		}
		require.NoError(t, err, "read the packet socket")
		if link, ok := from.(*unix.SockaddrLinklayer); ok && link.Pkttype == unix.PACKET_OUTGOING {
			continue
		}
		if n > 14 {
			return buf[14:n]
		}
	}
}

// send puts packet on the first link, addressed to the link-layer address mac.
func (r *scopeRouter) send(mac net.HardwareAddr, packet []byte) {
	r.t.Helper()
	frame := append(bytes.Clone(mac), r.in.peer.Attrs().HardwareAddr...)
	if packet[0]>>4 == 6 {
		frame = append(frame, 0x86, 0xdd)
	} else {
		frame = append(frame, 0x08, 0x00)
	}
	frame = append(frame, packet...)
	require.NoError(r.t, unix.Sendto(r.in.fd, frame, 0,
		&unix.SockaddrLinklayer{Ifindex: r.in.peer.Attrs().Index, Halen: 6}), "send on the first link")
}

// requireForwarded sends a unicast datagram and waits for it on the second
// link. Any packet carrying refused on the way is a forwarded group datagram.
func (r *scopeRouter) requireForwarded(f *scopeFamily, tag string, refused []byte) {
	r.t.Helper()
	r.send(r.in.ze.Attrs().HardwareAddr, scopePacket(f.host, f.remote, 64, unix.IPPROTO_UDP, []byte(tag)))
	deadline := time.Now().Add(scopeWait)
	for {
		packet := r.out.read(r.t)
		if packet == nil {
			require.False(r.t, time.Now().After(deadline), "the router did not forward the unicast datagram %q", tag)
			time.Sleep(2 * time.Millisecond)
			continue
		}
		require.False(r.t, bytes.Contains(packet, refused), "the router forwarded a datagram sent to %s", f.group)
		if bytes.HasSuffix(packet, []byte(tag)) {
			return
		}
	}
}

// scopePacket builds one IP packet of either family.
func scopePacket(src, dst netip.Addr, ttl, protocol uint8, payload []byte) []byte {
	if src.Is6() {
		packet := make([]byte, 40, 40+len(payload))
		packet[0], packet[6], packet[7] = 0x60, protocol, ttl
		binary.BigEndian.PutUint16(packet[4:6], uint16(len(payload)))
		copy(packet[8:24], src.AsSlice())
		copy(packet[24:40], dst.AsSlice())
		return append(packet, payload...)
	}
	packet := make([]byte, 20, 20+len(payload))
	packet[0], packet[8], packet[9] = 0x45, ttl, protocol
	binary.BigEndian.PutUint16(packet[2:4], uint16(20+len(payload)))
	copy(packet[12:16], src.AsSlice())
	copy(packet[16:20], dst.AsSlice())
	sum := uint32(0)
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(packet[i:]))
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	binary.BigEndian.PutUint16(packet[10:12], ^uint16(sum))
	return append(packet, payload...)
}

// scopeListen joins the group on Ze's end of the first link, as a VRRP router
// does, and returns the socket that receives its datagrams.
func scopeListen(t *testing.T, f *scopeFamily, ifindex int) int {
	t.Helper()
	domain := unix.AF_INET
	if f.group.Is6() {
		domain = unix.AF_INET6
	}
	fd, err := unix.Socket(domain, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, scopeProtoVRRP)
	require.NoError(t, err, "raw VRRP socket")
	t.Cleanup(func() { _ = unix.Close(fd) })
	if f.group.Is6() {
		require.NoError(t, unix.SetsockoptIPv6Mreq(fd, unix.IPPROTO_IPV6, unix.IPV6_JOIN_GROUP,
			&unix.IPv6Mreq{Multiaddr: f.group.As16(), Interface: uint32(ifindex)}), "join %s", f.group)
		return fd
	}
	require.NoError(t, unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_ADD_MEMBERSHIP,
		&unix.IPMreqn{Multiaddr: f.group.As4(), Ifindex: int32(ifindex)}), "join %s", f.group)
	return fd
}

// scopeAwaitLocal waits until the group datagram carrying tag is delivered on
// the router itself, which shows it arrived and was processed.
func scopeAwaitLocal(t *testing.T, fd int, tag []byte) {
	t.Helper()
	buf := make([]byte, 2048)
	deadline := time.Now().Add(scopeWait)
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err == nil {
			if bytes.HasSuffix(buf[:n], tag) {
				return
			}
			continue
		}
		require.ErrorIs(t, err, unix.EAGAIN, "read the raw VRRP socket")
		require.False(t, time.Now().After(deadline), "the group datagram %q never reached the router", tag)
		time.Sleep(2 * time.Millisecond)
	}
}

// TestVRRPGroupIsNeverForwarded sends VRRP datagrams to the group from one link
// of a forwarding router whose default route points out of the other.
func TestVRRPGroupIsNeverForwarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, f := range []scopeFamily{
		{
			// RFC requirement: RFC5798-5.1.1.2-1 positive -- a router with IPv4 forwarding on and a default route installed by the fib backend receives datagrams to 224.0.0.18 with TTL 255, 64 and 2, delivers them locally and forwards none, on either link
			// RFC requirement: RFC5798-5.1.1.2-1 negative -- the same router forwards a unicast datagram from the same sender over that default route, before and after them
			name: "ipv4", group: netip.MustParseAddr("224.0.0.18"),
			groupMAC: net.HardwareAddr{0x01, 0x00, 0x5e, 0, 0, 18},
			host:     netip.MustParseAddr("10.1.0.2"), near: "10.1.0.1/24", far: "10.2.0.1/24",
			nextHop: netip.MustParseAddr("10.2.0.2"), prefix: "0.0.0.0/0", remote: netip.MustParseAddr("198.51.100.7"),
		},
		{
			// RFC requirement: RFC5798-5.1.2.2-1 positive -- a router with IPv6 forwarding on and a default route installed by the fib backend receives datagrams to ff02::12 with Hop Limit 255, 64 and 2, delivers them locally and forwards none, on either link
			// RFC requirement: RFC5798-5.1.2.2-1 negative -- the same router forwards a unicast datagram from the same sender over that default route, before and after them
			name: "ipv6", group: netip.MustParseAddr("ff02::12"),
			groupMAC: net.HardwareAddr{0x33, 0x33, 0, 0, 0, 0x12},
			host:     netip.MustParseAddr("2001:db8:1::2"), near: "2001:db8:1::1/64", far: "2001:db8:2::1/64",
			nextHop: netip.MustParseAddr("2001:db8:2::2"), prefix: "::/0", remote: netip.MustParseAddr("2001:db8:9::7"),
		},
	} {
		t.Run(f.name, func(t *testing.T) {
			withNetNS(t, func() { checkGroupIsNotForwarded(t, &f) })
		})
	}
}

func checkGroupIsNotForwarded(t *testing.T, f *scopeFamily) {
	t.Helper()
	h, err := netlink.NewHandle()
	require.NoError(t, err)
	defer h.Close()
	r := &scopeRouter{t: t, in: newScopeLink(t, h, "zescope0"), out: newScopeLink(t, h, "zescope1")}
	scopeSysctl(t, "ipv4/ip_forward", "1")
	scopeSysctl(t, "ipv4/conf/all/rp_filter", "0")
	scopeSysctl(t, "ipv6/conf/all/forwarding", "1")
	for _, end := range []struct {
		link netlink.Link
		cidr string
	}{{r.in.ze, f.near}, {r.out.ze, f.far}} {
		address, err := netlink.ParseAddr(end.cidr)
		require.NoError(t, err)
		if f.group.Is6() {
			address.Flags = unix.IFA_F_NODAD
		}
		require.NoError(t, h.AddrAdd(end.link, address), "address %s", end.cidr)
	}
	neighborFamily := unix.AF_INET
	if f.group.Is6() {
		neighborFamily = unix.AF_INET6
	}
	require.NoError(t, h.NeighSet(&netlink.Neigh{
		LinkIndex: r.out.ze.Attrs().Index, Family: neighborFamily, State: netlink.NUD_PERMANENT,
		IP: f.nextHop.AsSlice(), HardwareAddr: net.HardwareAddr{0x02, 0, 0, 0, 0, 0x22},
	}), "pin the next hop")
	require.NoError(t, (&netlinkBackend{handle: h}).addRoute(f.prefix, f.nextHop.String()), "install the default route")
	listener := scopeListen(t, f, r.in.ze.Attrs().Index)

	refused := []byte("to the VRRP group")
	r.requireForwarded(f, "unicast before", refused)
	for _, ttl := range []uint8{255, 64, 2} {
		tag := append(bytes.Clone(refused), ' ', ttl)
		r.send(f.groupMAC, scopePacket(f.host, f.group, ttl, scopeProtoVRRP, tag))
		scopeAwaitLocal(t, listener, tag)
	}
	r.requireForwarded(f, "unicast after", refused)
	for packet := r.in.read(t); packet != nil; packet = r.in.read(t) {
		require.False(t, bytes.Contains(packet, refused), "the router sent the group datagram back out of the link it arrived on")
	}
}
