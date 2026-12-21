// Design: docs/features/interfaces.md -- the GRE-family key
// Related: tunnel_packetlab_linux_test.go -- the router and the wires these tests drive
// Related: tunnel_outer_df_integration_linux_test.go -- the GRE and Ethernet header lengths
// Related: tunnel_linux.go -- buildGretun and buildGretap, which set the key

//go:build linux

package ifacenetlink

import (
	"encoding/binary"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	greKeyFlag    = 0x2000 // The K bit (RFC 2890 Section 2).
	greKeyLen     = 4
	greProtoIPv4  = 0x0800
	greProtoTEB   = 0x6558
	greTestTunnel = "tkey0"
)

// greKey is the key of a tunnel, or of a packet: absent, or a value.
type greKey struct {
	present bool
	value   uint32
}

// greSpec is a GRE-family tunnel of the kind, between the lab's endpoints.
func greSpec(kind iface.TunnelKind, key greKey) iface.TunnelSpec {
	spec := iface.TunnelSpec{Kind: kind, Name: greTestTunnel, Key: key.value, KeySet: key.present}
	if kind.IsV6Underlay() {
		spec.LocalAddress, spec.RemoteAddress = labRouter6.String(), labRemote6.String()
		spec.HopLimit, spec.HopLimitSet, spec.TClassSet = 64, true, true
		return spec
	}
	spec.LocalAddress, spec.RemoteAddress = labRouter4.String(), labRemote4.String()
	spec.TTL, spec.TTLSet, spec.TosSet = 64, true, true
	return spec
}

// grePacket answers the GRE header and payload of an outer packet, or nil when
// the packet is not GRE.
func grePacket(outer []byte) []byte {
	if len(outer) > ipv4HeaderLen && outer[0] == 0x45 {
		if outer[9] != protoGRE {
			return nil
		}
		return outer[ipv4HeaderLen:]
	}
	if len(outer) < ipv6HeaderLen+8 || outer[0]>>4 != 6 {
		return nil
	}
	next, offset := outer[6], ipv6HeaderLen
	if next == protoDstOpts {
		next, offset = outer[ipv6HeaderLen], offset+(int(outer[ipv6HeaderLen+1])+1)*8
	}
	if next != protoGRE || offset >= len(outer) {
		return nil
	}
	return outer[offset:]
}

// buildGRE answers a GRE packet that carries an IPv4 packet under key.
func buildGRE(key greKey, inner []byte) []byte {
	header := make([]byte, greBaseHeaderLen, greBaseHeaderLen+greKeyLen+len(inner))
	binary.BigEndian.PutUint16(header[2:], greProtoIPv4)
	if key.present {
		binary.BigEndian.PutUint16(header, greKeyFlag)
		header = binary.BigEndian.AppendUint32(header, key.value)
	}
	return append(header, inner...)
}

// TestGREKeyOnTheWire reads the GRE header each kind of the family sends for a
// tunnel with no key, with key 0 and with key 7.
//
//	 0                   1                   2                   3
//	|C| |K|S| Reserved0       | Ver |         Protocol Type         |
//	|                         Key (when K is 1)                     |
//
// VALIDATES: key 0 is sent as a key, the K bit set and 0 in the Key field, and
// a tunnel with no key sends neither.
// PREVENTS: a tunnel whose operator wrote key 0 and whose packets carry no key,
// which the remote end drops or delivers to another tunnel.
func TestGREKeyOnTheWire(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, kind := range []iface.TunnelKind{
		iface.TunnelKindGRE, iface.TunnelKindGRETap, iface.TunnelKindIP6GRE, iface.TunnelKindIP6GRETap,
	} {
		for _, row := range []struct {
			name string
			key  greKey
		}{
			{"no_key", greKey{}},
			{"key_0", greKey{present: true}},
			{"key_7", greKey{present: true, value: 7}},
		} {
			t.Run(kind.String()+"_"+row.name, func(t *testing.T) {
				withTunnelNetNS(t, func(b iface.Backend) {
					requireGRESent(t, newTunnelLab(t, b, labUnderlayMTU), greSpec(kind, row.key))
				})
			})
		}
	}
}

// requireGRESent creates the tunnel, sends one packet through it, and compares
// the flags, the protocol and the key of the GRE header it leaves with. It
// answers the outer packet.
func requireGRESent(t *testing.T, lab *tunnelLab, spec iface.TunnelSpec) []byte {
	t.Helper()
	link := lab.create(t, spec, farPrefix4)
	wantFlags, wantProto, innerAt := uint16(0), uint16(greProtoIPv4), greBaseHeaderLen
	if spec.KeySet {
		wantFlags = greKeyFlag
		innerAt += greKeyLen
	}
	if spec.Kind == iface.TunnelKindGRETap || spec.Kind == iface.TunnelKindIP6GRETap {
		wantProto = greProtoTEB
		innerAt += ethernetHeaderLen
		device := labWire{name: greTestTunnel, nearIndex: link.Attrs().Index}
		device.neighbor(t, labFar4)
	}

	inner := buildUDP(labHost4, labFar4, 4001, 200)
	lab.inside.send(t, inner)
	// The inner packet ends the outer one whatever the header holds, so a wrong
	// header is read and reported rather than never matched.
	outer := lab.under.receive(t, "the GRE packet that carries the inside host's packet", func(pkt []byte) bool {
		gre := grePacket(pkt)
		return len(gre) >= greBaseHeaderLen+len(inner) && samePacket(inner)(gre[len(gre)-len(inner):])
	})
	gre := grePacket(outer)
	if got := binary.BigEndian.Uint16(gre); got != wantFlags {
		t.Fatalf("GRE flags = %#04x, want %#04x: %x", got, wantFlags, gre[:greBaseHeaderLen+greKeyLen])
	}
	if got := binary.BigEndian.Uint16(gre[2:]); got != wantProto {
		t.Errorf("GRE protocol = %#04x, want %#04x", got, wantProto)
	}
	if got := len(gre) - len(inner); got != innerAt {
		t.Fatalf("%d octets before the inner packet, want %d", got, innerAt)
	}
	if spec.KeySet {
		if got := binary.BigEndian.Uint32(gre[greBaseHeaderLen:]); got != spec.Key {
			t.Errorf("GRE key = %d, want %d", got, spec.Key)
		}
	}
	return outer
}

// TestGREKeyZeroReceive sends packets with key 0, with no key and with key 7 to
// a tunnel that has key 0.
//
// VALIDATES: the tunnel receives key 0 and refuses key 7. On gre it refuses a
// packet with no key (ip_tunnel_key_match, net/ipv4/ip_tunnel.c). On ip6gre
// Linux receives that packet, because ip6gre_tunnel_lookup (net/ipv6/ip6_gre.c)
// compares the key value and not the K bit.
// PREVENTS: a gre tunnel with key 0 that takes traffic with no key, and a page
// that states the ip6gre difference after the kernel stops making it.
func TestGREKeyZeroReceive(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, row := range []struct {
		kind        iface.TunnelKind
		keylessSeen bool
	}{
		{iface.TunnelKindGRE, false},
		{iface.TunnelKindIP6GRE, true},
	} {
		t.Run(row.kind.String(), func(t *testing.T) {
			withTunnelNetNS(t, func(b iface.Backend) {
				lab := newTunnelLab(t, b, labUnderlayMTU)
				lab.create(t, greSpec(row.kind, greKey{present: true}), farPrefix4)
				arrive := func(key greKey, port uint16) []byte {
					inner := buildUDP(labFar4, labHost4, port, 200)
					gre := buildGRE(key, inner)
					if row.kind.IsV6Underlay() {
						lab.under.send(t, buildIPv6(labRemote6, labRouter6, protoGRE, 64, gre))
					} else {
						lab.under.send(t, buildIPv4(labRemote4, labRouter4, protoGRE, false, gre))
					}
					return inner
				}

				lab.inside.receive(t, "the packet with key 0", samePacket(arrive(greKey{present: true}, 4001)))
				lab.inside.silent(t, "the packet with key 7", samePacket(arrive(greKey{present: true, value: 7}, 4002)))
				keyless := samePacket(arrive(greKey{}, 4003))
				if row.keylessSeen {
					lab.inside.receive(t, "the packet with no key", keyless)
				} else {
					lab.inside.silent(t, "the packet with no key", keyless)
				}
			})
		})
	}
}
