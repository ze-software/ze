// Design: docs/features/interfaces.md -- tunnel kinds
// Related: tunnel_packetlab_linux_test.go -- the router and the wires these tests drive
// Related: tunnel_rfc_integration_linux_test.go -- encapLimitOption, and the limit found in the packet
// Related: tunnel_linux.go -- buildIp6tnl, which writes the encapsulation limit
//
// VALIDATES: RFC 2473 Sections 4.1.1, 4.1.2, 7.1, 7.2 and 8: the entry point of
// the ip6tnl and ipip6 tunnels Ze installs honors and adds the Tunnel
// Encapsulation Limit, does not encapsulate toward itself, and reports a packet
// that is too big, or an error from inside the tunnel, to the source.
// PREVENTS: a nested or looped tunnel that encapsulates without end, and a
// tunnel that loses packets without telling the host that sent them.

//go:build linux

package ifacenetlink

import (
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	// ip6TunnelOverhead is the outer IPv6 header and the 8-octet Destination
	// Options header that carries the Tunnel Encapsulation Limit.
	ip6TunnelOverhead = ipv6HeaderLen + 8
)

// limitHeader is a Destination Options header that holds a Tunnel Encapsulation
// Limit option (RFC 2473 Section 4.1.1) and two octets of padding.
func limitHeader(next, limit byte) []byte {
	return []byte{next, 0, 4, 1, limit, 1, 1, 0}
}

// paddingHeader is an options header, Hop-by-Hop or Destination, that holds
// only padding.
func paddingHeader(next byte) []byte {
	return []byte{next, 0, 1, 4, 0, 0, 0, 0}
}

// tunnelError sends the router the ICMPv6 error a node inside the tunnel
// answers an outer packet with.
func (l *tunnelLab) tunnelError(t *testing.T, outer []byte, kind byte, mtu uint32) {
	t.Helper()
	l.under.send(t, buildICMPv6(labTransit6, labRouter6, kind, mtu, outer[:min(len(outer), 1232)]))
}

// RFC requirement: RFC2473-4.1.1-1 positive -- a packet that enters the ip6tnl tunnel Ze installs with a Tunnel Encapsulation Limit of 0 is not encapsulated, and its source receives an ICMPv6 Parameter Problem with Code 0 and Pointer 44, the octet that holds the limit, while the same packet with a limit of 1 is encapsulated.
func TestRFC2473EncapLimitZeroDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, ip6tnlSpec(iface.TunnelKindIP6Tnl, labRemote6), farPrefix6)

		zero := buildIPv6(labHost6, labFar6, protoDstOpts, 64, limitHeader(protoNone, 0))
		lab.inside.send(t, zero)
		// The option starts after the IPv6 header and two octets of the
		// Destination Options header; its third octet is the limit.
		lab.inside.receiveICMPError(t, zero, icmp6ParamProblem, 0, ipv6HeaderLen+2+2)
		lab.under.silent(t, "the encapsulated packet with a limit of 0", inIPv6Tunnel(labRemote6, zero))

		one := buildIPv6(labHost6, labFar6, protoDstOpts, 64, limitHeader(protoNone, 1))
		lab.inside.send(t, one)
		lab.under.receive(t, "the encapsulated packet with a limit of 1", inIPv6Tunnel(labRemote6, one))
	})
}

// requireOuterLimit compares the Tunnel Encapsulation Limit of an outer packet.
func requireOuterLimit(t *testing.T, outer []byte, want byte) {
	t.Helper()
	limit, present := encapLimitOption(t, outer)
	if !present {
		t.Fatalf("the encapsulating headers carry no Tunnel Encapsulation Limit option: %x", outer[:ip6TunnelOverhead])
	}
	if limit != want {
		t.Fatalf("outer Tunnel Encapsulation Limit = %d, want %d", limit, want)
	}
}

// RFC requirement: RFC2473-4.1.1-3 positive -- a packet without a Tunnel Encapsulation Limit option that enters an ip6tnl or ipip6 tunnel Ze installs with an encapsulation limit of 4 or 7 leaves with a Tunnel Encapsulation Limit option of that configured value in the encapsulating headers.
func TestRFC2473ConfiguredEncapLimitSent(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	plain6, plain4 := buildUDP(labHost6, labFar6, 5001, 100), buildUDP(labHost4, labFar4, 5001, 100)
	cases := []struct {
		name  string
		kind  iface.TunnelKind
		far   string
		limit uint8
		inner []byte
	}{
		{"ip6tnl with the default limit", iface.TunnelKindIP6Tnl, farPrefix6, 4, plain6},
		{"ip6tnl with a limit of 7", iface.TunnelKindIP6Tnl, farPrefix6, 7, plain6},
		{"ipip6 with the default limit", iface.TunnelKindIPIP6, farPrefix4, 4, plain4},
		{"ipip6 with a limit of 7", iface.TunnelKindIPIP6, farPrefix4, 7, plain4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withTunnelNetNS(t, func(b iface.Backend) {
				lab := newTunnelLab(t, b, 1500)
				spec := ip6tnlSpec(tc.kind, labRemote6)
				spec.EncapLimit = tc.limit
				lab.create(t, spec, tc.far)
				lab.inside.send(t, tc.inner)
				outer := lab.under.receive(t, "the encapsulated packet", inIPv6Tunnel(labRemote6, tc.inner))
				requireOuterLimit(t, outer, tc.limit)
			})
		})
	}
}

// RFC requirement: RFC2473-4.1.1-4 positive -- the tunnel entry point finds a limit behind a Hop-by-Hop Options header and in the second of two Destination Options headers, takes the first of two limits, and stops at another IPv6 header and at a UDP header, where octets that read as a limit of 0 are not taken as one.
func TestRFC2473EncapLimitFoundInHeaderOrder(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		const configured, hopByHop = 9, 0
		lab := newTunnelLab(t, b, 1500)
		spec := ip6tnlSpec(iface.TunnelKindIP6Tnl, labRemote6)
		spec.EncapLimit = configured
		lab.create(t, spec, farPrefix6)

		nested := buildIPv6(labHost6, labFar6, protoDstOpts, 64, limitHeader(protoNone, 0))
		cases := []struct {
			name    string
			next    byte
			payload []byte
			want    byte
		}{
			{"a limit of 3 behind a Hop-by-Hop Options header", hopByHop,
				append(paddingHeader(protoDstOpts), limitHeader(protoNone, 3)...), 2},
			{"a limit of 6 in the second Destination Options header", protoDstOpts,
				append(paddingHeader(protoDstOpts), limitHeader(protoNone, 6)...), 5},
			{"limits of 3 and 5, in that order", protoDstOpts,
				append(limitHeader(protoDstOpts, 3), limitHeader(protoNone, 5)...), 2},
			{"a limit of 0 behind another IPv6 header", protoIPv6, nested, configured},
			{"octets that read as a limit of 0 in a UDP header", protoUDP,
				limitHeader(protoNone, 0), configured},
		}
		for _, tc := range cases {
			t.Log(tc.name)
			inner := buildIPv6(labHost6, labFar6, tc.next, 64, tc.payload)
			lab.inside.send(t, inner)
			outer := lab.under.receive(t, "the encapsulated packet with "+tc.name, inIPv6Tunnel(labRemote6, inner))
			requireOuterLimit(t, outer, tc.want)
		}
	})
}

// RFC requirement: RFC2473-4.1.2-1 positive -- while the exit point configured for the ip6tnl tunnel Ze installs is an address of the same node, and while the route to the exit point leads back into the tunnel, a packet routed into the tunnel is not encapsulated on any device. Once the exit point is another node the same tunnel encapsulates it.
func TestRFC2473LoopbackEncapsulationAvoided(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		under := labLinkOperUp(t, lab.under.name)
		own, err := netlink.ParseAddr(labMoved6.String() + "/128")
		if err != nil {
			t.Fatalf("parse the exit point: %v", err)
		}
		labAddress(t, under, own.IPNet.String())
		tunnel := lab.create(t, ip6tnlSpec(iface.TunnelKindIP6Tnl, labMoved6), farPrefix6)
		// A packet to an address of the node crosses no wire, so tap every device.
		everywhere := openPacketTap(t, 0)

		toItself := buildUDP(labHost6, labFar6, 5101, 100)
		lab.inside.send(t, toItself)
		everywhere.silent(t, "a packet encapsulated toward the node itself", inIPv6Tunnel(labMoved6, toItself))

		if err := netlink.AddrDel(under, own); err != nil {
			t.Fatalf("move the exit point off the node: %v", err)
		}
		lab.under.neighbor(t, labMoved6)
		remote := buildUDP(labHost6, labFar6, 5102, 100)
		lab.inside.send(t, remote)
		everywhere.receive(t, "the packet encapsulated toward another node", inIPv6Tunnel(labMoved6, remote))

		loop := labRoute(t, tunnel, labMoved6.String()+"/128")
		if err := netlink.RouteAdd(loop); err != nil {
			t.Fatalf("route the exit point into the tunnel: %v", err)
		}
		looped := buildUDP(labHost6, labFar6, 5103, 100)
		lab.inside.send(t, looped)
		everywhere.silent(t, "a packet encapsulated into its own tunnel", inIPv6Tunnel(labMoved6, looped))

		if err := netlink.RouteDel(loop); err != nil {
			t.Fatalf("remove the looping route: %v", err)
		}
		after := buildUDP(labHost6, labFar6, 5104, 100)
		lab.inside.send(t, after)
		everywhere.receive(t, "the packet encapsulated once the loop is gone", inIPv6Tunnel(labMoved6, after))
	})
}

// RFC requirement: RFC2473-7.1-3 positive -- the ip6tnl tunnel Ze installs over a 1500-octet path encapsulates a 1452-octet IPv6 packet, and discards a 1453-octet one with an ICMPv6 Packet Too Big of MTU 1452 to its source. At a path MTU of 1400 it does the same for a 1353-octet packet with MTU 1352, and at a path MTU of 1300, where the tunnel MTU is below 1280, it discards a 1281-octet packet with MTU 1280.
func TestRFC2473PacketTooBigForIPv6(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, ip6tnlSpec(iface.TunnelKindIP6Tnl, labRemote6), farPrefix6)

		fits := buildUDP(labHost6, labFar6, 5201, labUnderlayMTU-ip6TunnelOverhead)
		lab.inside.send(t, fits)
		outer := lab.under.receive(t, "the encapsulated 1452-octet packet", inIPv6Tunnel(labRemote6, fits))

		steps := []struct {
			pathMTU uint32 // Reported by a router in the tunnel; 0 for none.
			size    int
			want    uint32
		}{
			{0, 1453, 1452},
			{1400, 1353, 1352},
			{1300, 1281, 1280},
		}
		for i, step := range steps {
			if step.pathMTU != 0 {
				lab.tunnelError(t, outer, icmp6TooBig, step.pathMTU)
				// The entry point relays the error about the first packet.
				lab.inside.receiveICMPError(t, fits, icmp6TooBig, 0, step.want)
			}
			over := buildUDP(labHost6, labFar6, uint16(5210+i), step.size)
			lab.inside.send(t, over)
			lab.inside.receiveICMPError(t, over, icmp6TooBig, 0, step.want)
			lab.under.silent(t, "the encapsulated packet that is too big", inIPv6Tunnel(labRemote6, over))
		}
	})
}

// RFC requirement: RFC2473-7.2-1 positive -- the ipip6 tunnel Ze installs over a 1500-octet path encapsulates a 1452-octet IPv4 packet with Don't Fragment set, and discards a 1453-octet one with an ICMP Destination Unreachable, Fragmentation Needed, of MTU 1452 to its source. At a path MTU of 1400 it does the same for a 1353-octet packet with MTU 1352.
func TestRFC2473FragmentationNeededForIPv4(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		const unreachable, fragmentationNeeded = 3, 4
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, ip6tnlSpec(iface.TunnelKindIPIP6, labRemote6), farPrefix4)

		fits := buildUDP(labHost4, labFar4, 5301, labUnderlayMTU-ip6TunnelOverhead)
		lab.inside.send(t, fits)
		outer := lab.under.receive(t, "the encapsulated 1452-octet packet", inIPv6Tunnel(labRemote6, fits))

		over := buildUDP(labHost4, labFar4, 5302, 1453)
		lab.inside.send(t, over)
		lab.inside.receiveICMPError(t, over, unreachable, fragmentationNeeded, 1452)
		lab.under.silent(t, "the encapsulated 1453-octet packet", inIPv6Tunnel(labRemote6, over))

		lab.tunnelError(t, outer, icmp6TooBig, 1400)
		// The entry point relays the error about the first packet.
		lab.inside.receiveICMPError(t, fits, unreachable, fragmentationNeeded, 1352)
		nowOver := buildUDP(labHost4, labFar4, 5303, 1353)
		lab.inside.send(t, nowOver)
		lab.inside.receiveICMPError(t, nowOver, unreachable, fragmentationNeeded, 1352)
		lab.under.silent(t, "the encapsulated 1353-octet packet", inIPv6Tunnel(labRemote6, nowOver))
	})
}

// RFC requirement: RFC2473-8-1 positive -- an ICMPv6 Destination Unreachable, Time Exceeded or Packet Too Big that a node inside the ip6tnl tunnel Ze installs sends the entry point is relayed to the source of the original IPv6 packet, quoting that packet, as address unreachable or as too big with the reported MTU less the tunnel headers. For an ipip6 tunnel, Destination Unreachable reaches the IPv4 source as host unreachable.
func TestRFC2473TunnelErrorRelayedToTheSource(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	small6, large6 := buildUDP(labHost6, labFar6, 5401, 200), buildUDP(labHost6, labFar6, 5401, 1452)
	small4 := buildUDP(labHost4, labFar4, 5401, 200)
	const (
		addressUnreachable = 3 // ICMPv6 Destination Unreachable.
		icmp4Unreachable   = 3
		hostUnreachable    = 1 // ICMP Destination Unreachable.
	)
	cases := []struct {
		name       string
		kind       iface.TunnelKind
		far        string
		original   []byte
		inside     byte // The type of the error from inside the tunnel.
		insideMTU  uint32
		kindWant   byte
		codeWant   byte
		wantedWord uint32
	}{
		{"ip6tnl, destination unreachable", iface.TunnelKindIP6Tnl, farPrefix6, small6,
			icmp6Unreachable, 0, icmp6Unreachable, addressUnreachable, 0},
		{"ip6tnl, hop limit exceeded", iface.TunnelKindIP6Tnl, farPrefix6, small6,
			icmp6TimeExceeded, 0, icmp6Unreachable, addressUnreachable, 0},
		{"ip6tnl, packet too big", iface.TunnelKindIP6Tnl, farPrefix6, large6,
			icmp6TooBig, 1400, icmp6TooBig, 0, 1400 - ip6TunnelOverhead},
		{"ipip6, destination unreachable", iface.TunnelKindIPIP6, farPrefix4, small4,
			icmp6Unreachable, 0, icmp4Unreachable, hostUnreachable, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A tunnel of its own, because the kernel remembers a recent error.
			withTunnelNetNS(t, func(b iface.Backend) {
				lab := newTunnelLab(t, b, 1500)
				lab.create(t, ip6tnlSpec(tc.kind, labRemote6), tc.far)
				lab.inside.send(t, tc.original)
				outer := lab.under.receive(t, "the encapsulated packet", inIPv6Tunnel(labRemote6, tc.original))
				lab.inside.silent(t, "an error before the tunnel reported one", icmpErrorAbout(tc.original, tc.kindWant))
				lab.tunnelError(t, outer, tc.inside, tc.insideMTU)
				lab.inside.receiveICMPError(t, tc.original, tc.kindWant, tc.codeWant, tc.wantedWord)
			})
		})
	}
}
