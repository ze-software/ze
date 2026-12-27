//go:build integration && linux

// Design: docs/architecture/mpls/mpls-kernel.md -- L3VPN VRF DEAG pop and [transport, vpn] push on live Linux kernel
// Related: mplsentry_linux.go -- netlinkBackend.resolveVRFDevice
// Related: mplsframe_integration_linux_test.go -- veth frame injection helpers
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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/iprule"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/test/userns"
)

const ipv6HeaderLen = 40

// VALIDATES: spec-vrf-8a AC-1, AC-4 -- live-kernel L3VPN dataplane on Linux:
//  1. Missing VRF TableID (1001) fails closed without falling back to lo.
//  2. Ingress VRF DEAG OpPop (TableID 1000) installs AF_MPLS routes pointing
//     at *netlink.Vrf LinkIndex, strips the VPN label, and delivers inner IPv4
//     and IPv6 packets via VRF table 1000 out the VRF-enslaved CE link, while
//     input=0, non-VRF (lo) pop, and withdrawn labels drop.
//  3. Egress VRF 2-label [transport, vpn] OpPush route in table 1000 imposes
//     both labels [16001 (S=0), 80000 (S=1)] in exact outermost-first order
//     onto forwarded VRF IP packets.
//
// PREVENTS: VRF DEAG pop falling back to lo/main table, missing VRF device
// silently programming lo, or multi-label VRF push reordering/truncating labels.
func TestMPLSIntegration_L3VPN(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()

		enableNetnsMPLS(t)
		enableL3VPNForwarding(t)

		loLink, err := h.LinkByName("lo")
		require.NoError(t, err)
		require.NoError(t, h.LinkSetUp(loLink))

		const vrfTableID uint32 = 1000
		vrfAttrs := netlink.NewLinkAttrs()
		vrfAttrs.Name = "vrf1000"
		vrfDev := &netlink.Vrf{LinkAttrs: vrfAttrs, Table: vrfTableID}
		if addErr := h.LinkAdd(vrfDev); addErr != nil {
			if errors.Is(addErr, unix.EOPNOTSUPP) {
				t.Skip("this kernel has no VRF driver (CONFIG_NET_VRF)")
			}
			require.NoError(t, addErr)
		}
		vrfLink, err := h.LinkByName("vrf1000")
		require.NoError(t, err)
		require.NoError(t, h.LinkSetUp(vrfLink))
		require.NoError(t, iprule.L3mdev{Family: unix.AF_INET}.Add())
		require.NoError(t, iprule.L3mdev{Family: unix.AF_INET6}.Add())

		// Core-facing veth pair (default table / global MPLS space).
		coreVeth := &netlink.Veth{PeerName: mplsPeerLink}
		coreVeth.Name = mplsZeLink
		require.NoError(t, h.LinkAdd(coreVeth))
		coreZe, err := h.LinkByName(mplsZeLink)
		require.NoError(t, err)
		corePeer, err := h.LinkByName(mplsPeerLink)
		require.NoError(t, err)
		require.NoError(t, h.LinkSetUp(coreZe))
		require.NoError(t, h.LinkSetUp(corePeer))

		addAddrV4(t, h, coreZe, "10.0.0.1/24")
		addAddrV6NoDAD(t, h, coreZe, "2001:db8:1::1/64")
		addPermanentNeighbor(t, h, coreZe, mplsNextHop, mplsNextMAC)
		addPermanentNeighborV6(t, h, coreZe, netip.MustParseAddr("2001:db8:1::2"), mplsNextMAC)

		// CE-facing veth pair: zece0 enslaved to vrf1000, zece1 as VRF receiver/injector.
		const (
			ceZeName   = "zece0"
			cePeerName = "zece1"
		)
		ceVeth := &netlink.Veth{PeerName: cePeerName}
		ceVeth.Name = ceZeName
		require.NoError(t, h.LinkAdd(ceVeth))
		ceZe, err := h.LinkByName(ceZeName)
		require.NoError(t, err)
		cePeer, err := h.LinkByName(cePeerName)
		require.NoError(t, err)
		require.NoError(t, h.LinkSetMaster(ceZe, vrfLink))
		require.NoError(t, h.LinkSetUp(ceZe))
		require.NoError(t, h.LinkSetUp(cePeer))

		enableLinkSysctls(t, "vrf1000", mplsZeLink, ceZeName)

		addAddrV4(t, h, ceZe, "10.10.10.1/24")
		addAddrV6NoDAD(t, h, ceZe, "2001:db8:10::1/64")
		ceDestV4 := netip.MustParseAddr("10.10.10.2")
		ceDestV6 := netip.MustParseAddr("2001:db8:10::2")
		addPermanentNeighbor(t, h, ceZe, ceDestV4, cePeer.Attrs().HardwareAddr)
		addPermanentNeighborV6(t, h, ceZe, ceDestV6, cePeer.Attrs().HardwareAddr)

		coreInjectFD := openRawPacketSocket(t, corePeer.Attrs().Index, mplsPeerLink)
		coreCaptureFD := openRawPacketSocket(t, corePeer.Attrs().Index, mplsPeerLink)
		ceInjectFD := openRawPacketSocket(t, cePeer.Attrs().Index, cePeerName)
		ceCaptureFD := openRawPacketSocket(t, cePeer.Attrs().Index, cePeerName)

		f := newFIBKernel(newTestBackend(h))
		bus := newMPLSApplyBus(t, f)

		// 1. Fail-closed check: missing VRF TableID 1001 must refuse without touching lo.
		missingErr := mplsfibevents.Apply(bus, []mplsfibevents.Entry{{
			Action:  mplsfibevents.ActionAdd,
			Op:      mplsfibevents.OpPop,
			InLabel: 80003,
			TableID: 1001,
			FEC:     netip.MustParsePrefix("10.10.10.0/24"),
			Source:  1,
		}})
		require.Error(t, missingErr)
		assert.Contains(t, missingErr.Error(), "no VRF device found for table 1001")
		_, leaked := mplsRoutes(t, h)[80003]
		assert.False(t, leaked, "missing-VRF pop must fail closed without programming lo")

		// 2. Install VRF DEAG OpPop entries (IPv4 80000 and IPv6 80001) + non-VRF lo control (80002).
		require.NoError(t, mplsfibevents.Apply(bus, []mplsfibevents.Entry{
			{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80000,
				TableID: vrfTableID,
				FEC:     netip.MustParsePrefix("10.10.10.0/24"),
				Source:  1,
			},
			{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80001,
				TableID: vrfTableID,
				FEC:     netip.MustParsePrefix("2001:db8:10::/64"),
				Source:  1,
			},
			{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80002,
				TableID: 0,
				FEC:     netip.MustParsePrefix("10.10.10.0/24"),
				Source:  1,
			},
		}))

		routes := mplsRoutes(t, h)
		for _, lbl := range []int{80000, 80001} {
			r, ok := routes[lbl]
			require.True(t, ok, "AF_MPLS pop route %d missing from kernel", lbl)
			assert.Nil(t, r.NewDst, "pop route %d must carry no out-labels", lbl)
			assert.Equal(t, vrfLink.Attrs().Index, r.LinkIndex, "pop route %d must target *netlink.Vrf", lbl)
		}
		nonVRFR, ok := routes[80002]
		require.True(t, ok, "control lo pop route 80002 missing")
		assert.Equal(t, loLink.Attrs().Index, nonVRFR.LinkIndex)

		// 3. Control: net.mpls.conf.zempls0.input=0 must drop labeled frames.
		innerV4 := ipv4UDP(netip.MustParseAddr("192.0.2.10"), ceDestV4, 4000, []byte("vrf-v4"))
		sendRawMPLSFrame(t, coreInjectFD, corePeer.Attrs().Index, coreZe.Attrs().HardwareAddr, []uint32{80000}, innerV4)
		requireNoMatchingFrame(t, ceCaptureFD, "input=0 on "+mplsZeLink, isIPUDPTo(ceDestV4, 4000))

		require.NoError(t, os.WriteFile(mplsInput, []byte("1"), 0o644))

		// 4. Control: non-VRF lo pop (80002) cannot reach VRF-only 10.10.10.2.
		sendRawMPLSFrame(t, coreInjectFD, corePeer.Attrs().Index, coreZe.Attrs().HardwareAddr, []uint32{80002}, innerV4)
		requireNoMatchingFrame(t, ceCaptureFD, "non-VRF lo pop 80002", isIPUDPTo(ceDestV4, 4000))

		// 5. Ingress VRF DEAG Pop (IPv4).
		sendRawMPLSFrame(t, coreInjectFD, corePeer.Attrs().Index, coreZe.Attrs().HardwareAddr, []uint32{80000}, innerV4)
		poppedV4 := awaitMatchingFrame(t, ceCaptureFD, "VRF IPv4 DEAG popped packet", isIPUDPTo(ceDestV4, 4000))
		v4Pkt := poppedV4[ethernetHeaderLen:]
		require.GreaterOrEqual(t, len(v4Pkt), ipv4HeaderLen+udpHeaderLen+len("vrf-v4"))
		assert.Equal(t, uint8(mplsTTL-1), v4Pkt[8], "MPLS TTL must propagate into popped IPv4 header")
		assert.Equal(t, []byte("vrf-v4"), v4Pkt[ipv4HeaderLen+udpHeaderLen:ipv4HeaderLen+udpHeaderLen+len("vrf-v4")])

		// 6. Ingress VRF DEAG Pop (IPv6).
		innerV6 := l3vpnIPv6UDP(netip.MustParseAddr("2001:db8:20::10"), ceDestV6, 4001, []byte("vrf-v6"))
		sendRawMPLSFrame(t, coreInjectFD, corePeer.Attrs().Index, coreZe.Attrs().HardwareAddr, []uint32{80001}, innerV6)
		poppedV6 := awaitMatchingFrame(t, ceCaptureFD, "VRF IPv6 DEAG popped packet", isIPUDPTo(ceDestV6, 4001))
		v6Pkt := poppedV6[ethernetHeaderLen:]
		require.GreaterOrEqual(t, len(v6Pkt), ipv6HeaderLen+udpHeaderLen+len("vrf-v6"))
		assert.Equal(t, uint8(mplsTTL-1), v6Pkt[7], "MPLS TTL must propagate into popped IPv6 hop limit")
		assert.Equal(t, []byte("vrf-v6"), v6Pkt[ipv6HeaderLen+udpHeaderLen:ipv6HeaderLen+udpHeaderLen+len("vrf-v6")])

		// 7. Withdraw removes 80000 and stops VRF delivery.
		require.NoError(t, mplsfibevents.Apply(bus, []mplsfibevents.Entry{{
			Action:  mplsfibevents.ActionRemove,
			Op:      mplsfibevents.OpPop,
			InLabel: 80000,
			TableID: vrfTableID,
			FEC:     netip.MustParsePrefix("10.10.10.0/24"),
			Source:  1,
		}}))
		_, stillPresent := mplsRoutes(t, h)[80000]
		assert.False(t, stillPresent)
		sendRawMPLSFrame(t, coreInjectFD, corePeer.Attrs().Index, coreZe.Attrs().HardwareAddr, []uint32{80000}, innerV4)
		requireNoMatchingFrame(t, ceCaptureFD, "withdrawn VRF pop 80000", isIPUDPTo(ceDestV4, 4000))

		// 8. Egress VRF 2-Label [transport, vpn] Push:
		// Install VRF table 1000 route with Labels [16001, 80000] via 10.0.0.2.
		f.processEvent(makeSysribPayload([]incomingChange{{
			Action:   routeaction.Add,
			TableID:  vrfTableID,
			Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
			NextHop:  mplsNextHop,
			Protocol: "bgp",
			Labels:   []uint32{16001, 80000},
		}}))

		vrfRoutes, err := h.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{Table: int(vrfTableID)}, netlink.RT_FILTER_TABLE)
		require.NoError(t, err)
		var pushRoute *netlink.Route
		for i := range vrfRoutes {
			if vrfRoutes[i].Protocol == rtprotZE && vrfRoutes[i].Dst != nil && vrfRoutes[i].Dst.String() == "198.51.100.0/24" {
				pushRoute = &vrfRoutes[i]
				break
			}
		}
		require.NotNil(t, pushRoute, "VRF table 1000 2-label push route missing")
		encap, ok := pushRoute.Encap.(*netlink.MPLSEncap)
		require.True(t, ok, "push route encap is %T, want *netlink.MPLSEncap", pushRoute.Encap)
		assert.Equal(t, []int{16001, 80000}, encap.Labels)

		egressInner := ipv4UDP(ceDestV4, netip.MustParseAddr("198.51.100.1"), 4002, []byte("egress-2lbl"))
		sendRawEtherFrame(t, ceInjectFD, cePeer.Attrs().Index, ceZe.Attrs().HardwareAddr, cePeer.Attrs().HardwareAddr, unix.ETH_P_IP, egressInner)

		egressOut := awaitMatchingFrame(t, coreCaptureFD, "VRF 2-label MPLS push frame", isMPLS)
		assert.Equal(t, mplsNextMAC, net.HardwareAddr(egressOut[0:6]))
		require.GreaterOrEqual(t, len(egressOut), ethernetHeaderLen+2*labelEntryLen+len(egressInner))
		lse0 := binary.BigEndian.Uint32(egressOut[ethernetHeaderLen : ethernetHeaderLen+labelEntryLen])
		lse1 := binary.BigEndian.Uint32(egressOut[ethernetHeaderLen+labelEntryLen : ethernetHeaderLen+2*labelEntryLen])
		assert.Equal(t, uint32(16001), lse0>>12, "outer label must be transport 16001")
		assert.Zero(t, lse0&(1<<8), "outer transport label must have S=0")
		assert.Equal(t, uint32(80000), lse1>>12, "inner label must be VPN 80000")
		assert.NotZero(t, lse1&(1<<8), "inner VPN label must have S=1")
		assert.Equal(t, []uint32{16001, 80000}, labelStack(egressOut))

		pushedInner := egressOut[ethernetHeaderLen+2*labelEntryLen:]
		assert.Equal(t, uint8(mplsTTL-1), pushedInner[8])
		assert.Equal(t, []byte("egress-2lbl"), pushedInner[ipv4HeaderLen+udpHeaderLen:ipv4HeaderLen+udpHeaderLen+len("egress-2lbl")])
	})
}

func enableL3VPNForwarding(t *testing.T) {
	t.Helper()
	disableReversePathFilter(t)
	for _, knob := range []struct {
		path  string
		value string
	}{
		{"/proc/sys/net/ipv4/ip_forward", "1"},
		{"/proc/sys/net/ipv4/conf/all/forwarding", "1"},
		{"/proc/sys/net/ipv6/conf/all/disable_ipv6", "0"},
		{"/proc/sys/net/ipv6/conf/default/disable_ipv6", "0"},
		{"/proc/sys/net/ipv6/conf/lo/disable_ipv6", "0"},
		{"/proc/sys/net/ipv6/conf/all/forwarding", "1"},
	} {
		err := os.WriteFile(knob.path, []byte(knob.value), 0o644)
		if errors.Is(err, os.ErrNotExist) {
			t.Skipf("kernel lacks %s (%v)", knob.path, err)
		}
		require.NoError(t, err, "write %s", knob.path)
	}
}

func enableLinkSysctls(t *testing.T, links ...string) {
	t.Helper()
	for _, name := range links {
		for _, knob := range []struct {
			path  string
			value string
		}{
			{"/proc/sys/net/ipv4/conf/" + name + "/rp_filter", "0"},
			{"/proc/sys/net/ipv4/conf/" + name + "/forwarding", "1"},
			{"/proc/sys/net/ipv6/conf/" + name + "/disable_ipv6", "0"},
			{"/proc/sys/net/ipv6/conf/" + name + "/forwarding", "1"},
		} {
			err := os.WriteFile(knob.path, []byte(knob.value), 0o644)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			require.NoError(t, err, "write %s", knob.path)
		}
	}
}

func addAddrV4(t *testing.T, h *netlink.Handle, link netlink.Link, cidr string) {
	t.Helper()
	addr, err := netlink.ParseAddr(cidr)
	require.NoError(t, err)
	require.NoError(t, h.AddrAdd(link, addr))
}

func addAddrV6NoDAD(t *testing.T, h *netlink.Handle, link netlink.Link, cidr string) {
	t.Helper()
	addr, err := netlink.ParseAddr(cidr)
	require.NoError(t, err)
	addr.Flags = unix.IFA_F_NODAD
	require.NoError(t, h.AddrAdd(link, addr))
}

func addPermanentNeighborV6(t *testing.T, h *netlink.Handle, link netlink.Link, addr netip.Addr, mac net.HardwareAddr) {
	t.Helper()
	err := h.NeighSet(&netlink.Neigh{
		LinkIndex:    link.Attrs().Index,
		Family:       unix.AF_INET6,
		State:        netlink.NUD_PERMANENT,
		IP:           net.IP(addr.AsSlice()),
		HardwareAddr: mac,
	})
	require.NoError(t, err, "neighbor %s", addr)
}

func openRawPacketSocket(t *testing.T, ifIndex int, linkName string) int {
	t.Helper()
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW, int(ethPAllNetworkOrder))
	if err != nil {
		t.Fatalf("open packet socket on %s: %v", linkName, err)
	}
	t.Cleanup(func() { unix.Close(fd) }) //nolint:errcheck // best-effort cleanup
	addr := &unix.SockaddrLinklayer{
		Protocol: ethPAllNetworkOrder,
		Ifindex:  ifIndex,
	}
	require.NoError(t, unix.Bind(fd, addr), "bind packet socket to %s", linkName)
	timeout := unix.NsecToTimeval(int64(100 * time.Millisecond))
	require.NoError(t, unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout))
	return fd
}

func sendRawMPLSFrame(t *testing.T, fd, ifIndex int, dstMAC net.HardwareAddr, labels []uint32, payload []byte) {
	t.Helper()
	frame := mplsFrame(dstMAC, labels, payload)
	addr := &unix.SockaddrLinklayer{
		Protocol: ethPAllNetworkOrder,
		Ifindex:  ifIndex,
		Halen:    6,
	}
	copy(addr.Addr[:], dstMAC)
	require.NoError(t, unix.Sendto(fd, frame, 0, addr), "inject MPLS frame")
}

func sendRawEtherFrame(t *testing.T, fd, ifIndex int, dstMAC, srcMAC net.HardwareAddr, ethertype uint16, payload []byte) {
	t.Helper()
	frame := make([]byte, ethernetHeaderLen+len(payload))
	copy(frame[0:6], dstMAC)
	copy(frame[6:12], srcMAC)
	binary.BigEndian.PutUint16(frame[12:14], ethertype)
	copy(frame[ethernetHeaderLen:], payload)
	addr := &unix.SockaddrLinklayer{
		Protocol: ethPAllNetworkOrder,
		Ifindex:  ifIndex,
		Halen:    6,
	}
	copy(addr.Addr[:], dstMAC)
	require.NoError(t, unix.Sendto(fd, frame, 0, addr), "inject Ethernet frame")
}

func readNonOutgoingFrame(t *testing.T, fd int, buf []byte) []byte {
	t.Helper()
	n, from, err := unix.Recvfrom(fd, buf, 0)
	if err != nil {
		return nil
	}
	link, ok := from.(*unix.SockaddrLinklayer)
	require.True(t, ok, "packet socket answered a %T address", from)
	if link.Pkttype == unix.PACKET_OUTGOING {
		return nil
	}
	if n <= ethernetHeaderLen {
		return nil
	}
	return buf[:n]
}

func awaitMatchingFrame(t *testing.T, fd int, what string, want func(frame []byte) bool) []byte {
	t.Helper()
	buf := make([]byte, 2048)
	deadline := time.Now().Add(mplsForwardWait)
	for time.Now().Before(deadline) {
		frame := readNonOutgoingFrame(t, fd, buf)
		if frame == nil {
			continue
		}
		if want(frame) {
			out := make([]byte, len(frame))
			copy(out, frame)
			return out
		}
	}
	t.Fatalf("the kernel forwarded no %s within %s", what, mplsForwardWait)
	return nil
}

func requireNoMatchingFrame(t *testing.T, fd int, why string, match func(frame []byte) bool) {
	t.Helper()
	buf := make([]byte, 2048)
	deadline := time.Now().Add(mplsSilenceWait)
	for time.Now().Before(deadline) {
		frame := readNonOutgoingFrame(t, fd, buf)
		if frame == nil {
			continue
		}
		if match(frame) {
			t.Fatalf("%s, yet the kernel delivered a matching frame", why)
		}
	}
}

func l3vpnIPv6UDP(source, destination netip.Addr, port uint16, payload []byte) []byte {
	udpLen := udpHeaderLen + len(payload)
	packet := make([]byte, ipv6HeaderLen+udpLen)
	packet[0] = 0x60
	binary.BigEndian.PutUint16(packet[4:6], uint16(udpLen))
	packet[6] = unix.IPPROTO_UDP
	packet[7] = mplsTTL
	copy(packet[8:24], source.AsSlice())
	copy(packet[24:40], destination.AsSlice())

	udp := packet[ipv6HeaderLen:]
	binary.BigEndian.PutUint16(udp[0:2], port)
	binary.BigEndian.PutUint16(udp[2:4], port)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen))
	copy(udp[udpHeaderLen:], payload)

	sum := ipv6TransportChecksum(packet[8:24], packet[24:40], unix.IPPROTO_UDP, udp)
	if sum == 0 {
		sum = 0xffff
	}
	binary.BigEndian.PutUint16(udp[6:8], sum)
	return packet
}

func isIPUDPTo(dst netip.Addr, port uint16) func(frame []byte) bool {
	if dst.Is4() {
		wantIP := dst.As4()
		return func(frame []byte) bool {
			if len(frame) < ethernetHeaderLen+ipv4HeaderLen+udpHeaderLen || !isIPv4(frame) {
				return false
			}
			pkt := frame[ethernetHeaderLen:]
			if pkt[9] != unix.IPPROTO_UDP || !bytes.Equal(pkt[16:20], wantIP[:]) {
				return false
			}
			ihl := int(pkt[0]&0x0f) * 4
			if len(pkt) < ihl+udpHeaderLen {
				return false
			}
			return binary.BigEndian.Uint16(pkt[ihl+2:ihl+4]) == port
		}
	}
	wantIP := dst.As16()
	return func(frame []byte) bool {
		if len(frame) < ethernetHeaderLen+ipv6HeaderLen+udpHeaderLen || binary.BigEndian.Uint16(frame[12:14]) != unix.ETH_P_IPV6 {
			return false
		}
		pkt := frame[ethernetHeaderLen:]
		if pkt[6] != unix.IPPROTO_UDP || !bytes.Equal(pkt[24:40], wantIP[:]) {
			return false
		}
		return binary.BigEndian.Uint16(pkt[ipv6HeaderLen+2:ipv6HeaderLen+4]) == port
	}
}
