// Design: docs/features/interfaces.md -- tunnel kinds
// Related: tunnel_packetlab_linux_test.go -- the router and the wires these tests drive
// Related: tunnel_linux.go -- buildSittun, which writes the local endpoint
//
// VALIDATES: RFC 4213 Sections 3.7, 3.8 and 5: a sit tunnel Ze installs is an
// IPv6 link of its own. It has a link-local address, answers a Neighbor
// Unreachability Detection probe, ignores link-layer address options, and keeps
// its Neighbor Discovery apart from the other tunnels.
// PREVENTS: a tunnel a routing protocol cannot run over, and a remote end that
// changes the state of another link.

//go:build linux

package ifacenetlink

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	ndSolicitation  = 135
	ndAdvertisement = 136

	ndOptSourceLinkLayer = 1
	ndOptTargetLinkLayer = 2

	naSolicited = 1 << 30
	naOverride  = 1 << 29
)

// neighborProbe is the unicast Neighbor Solicitation of Neighbor Unreachability
// Detection, for the address it is sent to.
func neighborProbe(source, target netip.Addr, options ...byte) []byte {
	return buildICMPv6(source, target, ndSolicitation, 0, append(target.AsSlice(), options...))
}

// advertisementTo matches a Neighbor Advertisement for target, sent to prober
// through the sit tunnel whose remote end is remote.
func advertisementTo(remote, prober, target netip.Addr) func([]byte) bool {
	return func(pkt []byte) bool {
		if len(pkt) < ipv4HeaderLen+ipv6HeaderLen+24 || pkt[0] != 0x45 || pkt[9] != protoIPv6 {
			return false
		}
		if !bytes.Equal(pkt[16:20], remote.AsSlice()) {
			return false
		}
		inner := pkt[ipv4HeaderLen:]
		if inner[6] != protoICMPv6 || inner[ipv6HeaderLen] != ndAdvertisement {
			return false
		}
		return bytes.Equal(inner[24:40], prober.AsSlice()) && bytes.Equal(inner[48:64], target.AsSlice())
	}
}

// linkLocalOf waits for the link-local address of a tunnel.
func linkLocalOf(t *testing.T, link netlink.Link) *netlink.Addr {
	t.Helper()
	for deadline := time.Now().Add(labWait); ; {
		addrs, err := netlink.AddrList(link, netlink.FAMILY_V6)
		if err != nil {
			t.Fatalf("addresses of %s: %v", link.Attrs().Name, err)
		}
		for i := range addrs {
			if addrs[i].IP.IsLinkLocalUnicast() {
				return &addrs[i]
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s has no link-local address after %s: %v", link.Attrs().Name, labWait, addrs)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// RFC requirement: RFC4213-3.7-1 positive -- the sit tunnel Ze installs with the local endpoint 192.0.2.1 has the link-local address fe80::c000:201/64, formed from that endpoint, and one installed with no local endpoint has a link-local address too.
func TestRFC4213TunnelHasALinkLocalAddress(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)

		withLocal := linkLocalOf(t, lab.create(t, sitSpec("tsit1", labRemote4), ""))
		if got := withLocal.IPNet.String(); got != "fe80::c000:201/64" {
			t.Fatalf("link-local address = %s, want fe80::c000:201/64", got)
		}

		spec := sitSpec("tsit2", labSecond4)
		spec.LocalAddress = ""
		linkLocalOf(t, lab.create(t, spec, ""))
	})
}

// RFC requirement: RFC4213-3.8-1 positive -- a unicast Neighbor Solicitation that arrives through the sit tunnel Ze installs, for the tunnel's own address, is answered through the tunnel with a Neighbor Advertisement for that address with the Solicited flag set.
func TestRFC4213TunnelAnswersNeighborUnreachabilityProbe(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		labAddress(t, lab.create(t, sitSpec("tsit1", labRemote4), ""), tunnelRouter6+"/64")
		router, prober := netip.MustParseAddr(tunnelRouter6), netip.MustParseAddr(tunnelNeighbor6)

		lab.fromTunnel(t, labRemote4, neighborProbe(prober, router))
		answer := lab.under.receive(t, "a Neighbor Advertisement that answers the probe",
			advertisementTo(labRemote4, prober, router))
		if flags := answer[ipv4HeaderLen+ipv6HeaderLen+4]; flags&0x40 == 0 {
			t.Fatalf("the advertisement has flags %#x, want the Solicited flag set", flags)
		}
	})
}

// RFC requirement: RFC4213-3.8-2 positive -- a Neighbor Solicitation with a Source Link-Layer Address option of 8 octets that names 198.51.100.9 is answered through the configured remote, and after a Neighbor Advertisement whose Target Link-Layer Address option names the same address no neighbor of the tunnel holds it, and a packet for that neighbor is still sent to the configured remote.
func TestRFC4213LinkLayerAddressOptionsIgnored(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		tunnel := lab.create(t, sitSpec("tsit1", labRemote4), "")
		labAddress(t, tunnel, tunnelRouter6+"/64")
		router, neighbor := netip.MustParseAddr(tunnelRouter6), netip.MustParseAddr(tunnelNeighbor6)
		content := []byte{198, 51, 100, 9, 0, 0}

		lab.fromTunnel(t, labRemote4, neighborProbe(neighbor, router,
			append([]byte{ndOptSourceLinkLayer, 1}, content...)...))
		lab.under.receive(t, "an answer to the solicitation with a Source Link-Layer Address option",
			advertisementTo(labRemote4, neighbor, router))

		target := append(neighbor.AsSlice(), ndOptTargetLinkLayer, 1)
		lab.fromTunnel(t, labRemote4, buildICMPv6(neighbor, router, ndAdvertisement,
			naSolicited|naOverride, append(target, content...)))

		// The packet follows the advertisement through the router, so its
		// arrival also shows the advertisement was taken in.
		pkt := buildUDP(labHost6, neighbor, 4600, 100)
		lab.inside.send(t, pkt)
		outer := lab.under.receive(t, "the packet for the tunnel neighbor", inSixInFour(pkt))
		if !bytes.Equal(outer[16:20], labRemote4.AsSlice()) {
			t.Fatalf("outer destination = %v, want the configured remote %s", outer[16:20], labRemote4)
		}

		entries, err := netlink.NeighList(tunnel.Attrs().Index, netlink.FAMILY_V6)
		if err != nil {
			t.Fatalf("neighbors of the tunnel: %v", err)
		}
		known := false
		for i := range entries {
			if bytes.Equal(entries[i].LLIPAddr, content[:4]) || bytes.HasPrefix(entries[i].HardwareAddr, content[:4]) {
				t.Fatalf("neighbor %s took the address in the option: %+v", entries[i].IP, entries[i])
			}
			known = known || entries[i].IP.Equal(neighbor.AsSlice())
		}
		if !known {
			t.Fatalf("the solicitation left no entry for %s, so there is nothing to compare: %+v", neighbor, entries)
		}

		// Reported, not required: an option of another length is a different
		// case, which the requirement above does not claim.
		long := append([]byte{ndOptSourceLinkLayer, 2}, make([]byte, 14)...)
		lab.fromTunnel(t, labRemote4, neighborProbe(neighbor, router, long...))
		_, answered := lab.under.find(t, labQuiet, advertisementTo(labRemote4, neighbor, router))
		t.Logf("a solicitation whose Source Link-Layer Address option is 16 octets long is answered: %t", answered)
	})
}

// RFC requirement: RFC4213-5-3 positive -- of two sit tunnels Ze installs from one local endpoint, a Neighbor Solicitation for an address of the first is answered when it arrives through the first and not when it arrives through the second, and the link-local address both hold is answered on each through that tunnel's own remote.
func TestRFC4213TunnelsAreSeparateLinks(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		first := lab.create(t, sitSpec("tsit1", labRemote4), "")
		second := lab.create(t, sitSpec("tsit2", labSecond4), "")
		labAddress(t, first, tunnelRouter6+"/64")
		router := netip.MustParseAddr(tunnelRouter6)
		neighbor := netip.MustParseAddr("fe80::9")

		lab.fromTunnel(t, labSecond4, neighborProbe(neighbor, router))
		lab.under.silent(t, "an answer on tsit2 for an address of tsit1", advertisementTo(labSecond4, neighbor, router))
		lab.fromTunnel(t, labRemote4, neighborProbe(neighbor, router))
		lab.under.receive(t, "the answer on tsit1 for its own address", advertisementTo(labRemote4, neighbor, router))

		firstLocal, secondLocal := linkLocalOf(t, first), linkLocalOf(t, second)
		if !firstLocal.IP.Equal(secondLocal.IP) {
			t.Fatalf("link-local addresses %s and %s differ, want one address on two links", firstLocal.IP, secondLocal.IP)
		}
		shared := netip.MustParseAddr(firstLocal.IP.String())
		for _, remote := range []netip.Addr{labRemote4, labSecond4} {
			lab.fromTunnel(t, remote, neighborProbe(neighbor, shared))
			lab.under.receive(t, "the answer for the link-local address through "+remote.String(),
				advertisementTo(remote, neighbor, shared))
		}
	})
}
