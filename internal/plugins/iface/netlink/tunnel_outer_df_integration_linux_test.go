// Design: docs/features/interfaces.md -- Path MTU Discovery and the outer TTL
// Related: tunnel_packetlab_linux_test.go -- the router and the wires these tests drive
// Related: tunnel_linux.go -- the builders, which write PMtuDisc and Ttl

//go:build linux

package ifacenetlink

import (
	"errors"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	protoGRE = 47
	// greBaseHeaderLen is the GRE header with no key, checksum or sequence.
	greBaseHeaderLen  = 4
	ethernetHeaderLen = 14

	// labForwardedTTL is the TTL of a packet the inside host sent with 64, once
	// the router forwarded it into the tunnel. It differs from 64, so an outer
	// TTL copied from the inner packet never reads as the schema default.
	labForwardedTTL = 63
)

// v4Underlay is one tunnel kind over IPv4: the outer Protocol, the octets
// between the outer header and the inner packet, and the inner family.
type v4Underlay struct {
	kind     iface.TunnelKind
	protocol byte
	shim     int
	inner6   bool
}

var (
	underGRE    = v4Underlay{kind: iface.TunnelKindGRE, protocol: protoGRE, shim: greBaseHeaderLen}
	underGRETap = v4Underlay{kind: iface.TunnelKindGRETap, protocol: protoGRE, shim: greBaseHeaderLen + ethernetHeaderLen}
	underIPIP   = v4Underlay{kind: iface.TunnelKindIPIP, protocol: protoIPIP}
	underSIT    = v4Underlay{kind: iface.TunnelKindSIT, protocol: protoIPv6, inner6: true}
)

// spec is a tunnel of the kind with an outer TTL and the
// no-pmtu-discovery leaf present or absent.
func (u v4Underlay) spec(ttl uint8, noDiscovery bool) iface.TunnelSpec {
	return iface.TunnelSpec{
		Kind: u.kind, Name: "tdf0",
		LocalAddress: labRouter4.String(), RemoteAddress: labRemote4.String(),
		TTL: ttl, TTLSet: true, TosSet: true,
		NoPMTUDiscovery: noDiscovery,
	}
}

// far is the prefix behind the tunnel's remote end, in the inner family.
func (u v4Underlay) far() string {
	if u.inner6 {
		return farPrefix6
	}
	return farPrefix4
}

// throughTunnel sends one small packet from the inside host into link and
// answers the outer packet that crosses the underlay.
//
// An inner IPv4 packet leaves with Don't Fragment clear: the kernel copies a
// set bit onto the outer header, which would hide what the device does.
func (u v4Underlay) throughTunnel(t *testing.T, lab *tunnelLab, link netlink.Link) []byte {
	t.Helper()
	inner := buildUDP(labHost6, labFar6, 4001, 200)
	if !u.inner6 {
		inner = buildIPv4(labHost4, labFar4, protoUDP, false, buildUDP(labHost4, labFar4, 4001, 200)[ipv4HeaderLen:])
	}
	if u.kind == iface.TunnelKindGRETap {
		device := labWire{name: link.Attrs().Name, nearIndex: link.Attrs().Index}
		device.neighbor(t, labFar4)
	}
	lab.inside.send(t, inner)
	return lab.under.receive(t, "the "+u.kind.String()+" packet that carries the inside host's packet", func(pkt []byte) bool {
		if len(pkt) <= ipv4HeaderLen+u.shim || pkt[0] != 0x45 || pkt[9] != u.protocol {
			return false
		}
		return samePacket(inner)(pkt[ipv4HeaderLen+u.shim:])
	})
}

// requireOuter compares the Don't Fragment bit and the TTL of an outer header.
func requireOuter(t *testing.T, outer []byte, dontFragment bool, ttl uint8) {
	t.Helper()
	if got := outerDontFragment(outer); got != dontFragment {
		t.Errorf("outer Don't Fragment = %t, want %t: %x", got, dontFragment, outer[:ipv4HeaderLen])
	}
	if outer[8] != ttl {
		t.Errorf("outer TTL = %d, want %d: %x", outer[8], ttl, outer[:ipv4HeaderLen])
	}
}

// TestTunnelOuterDontFragmentFollowsTheLeaf reads the outer header each tunnel
// kind over IPv4 puts on the wire, with no-pmtu-discovery absent and present.
//
// VALIDATES: no-pmtu-discovery clears the outer Don't Fragment bit and leaves
// the outer TTL at what the config asks for: the schema default 64 on gre,
// gretap and sit, and the inner packet's own TTL on ipip with ttl 0. Without
// the leaf every kind sets the bit.
// PREVENTS: a sit tunnel whose operator set the leaf and whose packets still
// carry Don't Fragment, because the kernel sets the bit for a TTL it is given.
func TestTunnelOuterDontFragmentFollowsTheLeaf(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, row := range []struct {
		name         string
		under        v4Underlay
		ttl          uint8
		noDiscovery  bool
		dontFragment bool
		outerTTL     uint8
	}{
		{"gre_discovery", underGRE, 64, false, true, 64},
		{"gretap_discovery", underGRETap, 64, false, true, 64},
		{"ipip_discovery", underIPIP, 64, false, true, 64},
		{"sit_discovery", underSIT, 64, false, true, 64},
		{"gre_no_discovery", underGRE, 64, true, false, 64},
		{"gretap_no_discovery", underGRETap, 64, true, false, 64},
		{"sit_no_discovery", underSIT, 64, true, false, 64},
		{"ipip_no_discovery_ttl_0", underIPIP, 0, true, false, labForwardedTTL},
	} {
		t.Run(row.name, func(t *testing.T) {
			withTunnelNetNS(t, func(b iface.Backend) {
				lab := newTunnelLab(t, b, labUnderlayMTU)
				link := lab.create(t, row.under.spec(row.ttl, row.noDiscovery), row.under.far())
				requireOuter(t, row.under.throughTunnel(t, lab, link), row.dontFragment, row.outerTTL)
			})
		})
	}
}

// TestKernelSetsDontFragmentForAFixedTTL creates the devices Ze refuses to
// create, with the netlink library alone, and reads what the kernel sends.
//
// VALIDATES: the reason TunnelSpec.CheckNoPMTUDiscovery gives for its refusal.
// An ipip or sit device that is given a TTL sets Don't Fragment even though it
// is told to do no path MTU discovery (ip_tunnel_netlink_parms,
// net/ipv4/ip_tunnel_core.c).
// PREVENTS: a refusal that outlives the kernel behavior it rests on. The day
// this test is red, the refusal can go.
func TestKernelSetsDontFragmentForAFixedTTL(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	local, remote := labRouter4.AsSlice(), labRemote4.AsSlice()
	for _, row := range []struct {
		name  string
		under v4Underlay
		link  netlink.Link
		ttl   uint8
	}{
		{"ipip", underIPIP, &netlink.Iptun{
			LinkAttrs: linkAttrsForName("tdf0"), Local: local, Remote: remote,
			Proto: protoIPIP, Ttl: 64, PMtuDisc: 0,
		}, 64},
		{"sit", underSIT, &netlink.Sittun{
			LinkAttrs: linkAttrsForName("tdf0"), Local: local, Remote: remote,
			Proto: protoIPv6, Ttl: 33, PMtuDisc: 0,
		}, 33},
	} {
		t.Run(row.name, func(t *testing.T) {
			withTunnelNetNS(t, func(b iface.Backend) {
				lab := newTunnelLab(t, b, labUnderlayMTU)
				if err := netlink.LinkAdd(row.link); err != nil {
					t.Fatalf("create %s: %v", row.name, err)
				}
				link := upLink(t, "tdf0")
				if err := netlink.RouteAdd(labRoute(t, link, row.under.far())); err != nil {
					t.Fatalf("route %s into tdf0: %v", row.under.far(), err)
				}
				requireOuter(t, row.under.throughTunnel(t, lab, link), true, row.ttl)
			})
		})
	}
}

// TestBuildTunnelLinkRefusesAFixedTTLWithoutDiscovery drives the backend path
// with specs that never passed config verify.
//
// VALIDATES: the kernel backend makes the same check verify makes, and builds
// the specs next to the refused ones.
// PREVENTS: an ipip or sit device whose no-pmtu-discovery has no effect, when
// a spec reaches CreateTunnel another way.
func TestBuildTunnelLinkRefusesAFixedTTLWithoutDiscovery(t *testing.T) {
	for _, row := range []struct {
		name    string
		spec    iface.TunnelSpec
		refused bool
	}{
		{"ipip_64", underIPIP.spec(64, true), true},
		{"ipip_1", underIPIP.spec(1, true), true},
		{"ipip_0", underIPIP.spec(0, true), false},
		{"ipip_64_discovery", underIPIP.spec(64, false), false},
		{"sit_63", underSIT.spec(63, true), true},
		{"sit_65", underSIT.spec(65, true), true},
		{"sit_64", underSIT.spec(64, true), false},
		{"sit_33_discovery", underSIT.spec(33, false), false},
		{"gre_33", underGRE.spec(33, true), false},
		{"gretap_33", underGRETap.spec(33, true), false},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := buildTunnelLink(row.spec)
			if !row.refused {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Fatalf("want an operator error, got %v", err)
			}
		})
	}
}
