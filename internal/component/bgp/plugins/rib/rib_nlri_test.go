package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// TestFormatNLRIAsPrefixKeepsAPathIdentifierOfZero verifies that
// formatNLRIAsPrefix strips the 4-octet RFC 7911 Path Identifier (zero or
// non-zero) and answers the bare prefix alone, leaving path-id and add-path
// under row attributes (spec-show-rib-5-bgp-rib AC-4, C-2).
//
// VALIDATES: ADD-PATH zero, non-zero, and plain wire NLRIs all format to the
// bare CIDR prefix without a [pathID=N] suffix.
// PREVENTS: a [pathID=N] suffix leaking into core prefix and splitting
// prefixes-total across paths of one prefix.
func TestFormatNLRIAsPrefixKeepsAPathIdentifierOfZero(t *testing.T) {
	fam, ok := parseFamily("ipv4/unicast")
	require.True(t, ok)

	// [00 00 00 00][18 0a 00 00] = Path Identifier 0, then 10.0.0.0/24.
	addPathZero := []byte{0, 0, 0, 0, 24, 10, 0, 0}
	assert.Equal(t, "10.0.0.0/24", formatNLRIAsPrefix(fam, addPathZero, true))

	// [00 00 00 07][18 0a 00 00] = Path Identifier 7, then 10.0.0.0/24.
	addPathSeven := []byte{0, 0, 0, 7, 24, 10, 0, 0}
	assert.Equal(t, "10.0.0.0/24", formatNLRIAsPrefix(fam, addPathSeven, true))

	// The same prefix with no ADD-PATH carries no identifier and gets no clause.
	plain := []byte{24, 10, 0, 0}
	assert.Equal(t, "10.0.0.0/24", formatNLRIAsPrefix(fam, plain, false))
	assert.Equal(t, "10.0.0.0/24", formatNLRIAsPrefix(fam, plain))
}

// TestFormatNLRIAsPrefixIPv6AddPathZero holds the same fact for IPv6, whose
// prefix bytes are read by the other arm of wireToPrefix.
//
// VALIDATES: an IPv6 ADD-PATH route with identifier zero strips the 4-octet
// path identifier and answers the bare IPv6 prefix.
// PREVENTS: the IPv6 arm retaining a [pathID=N] suffix or misreading the
// prefix length octet.
func TestFormatNLRIAsPrefixIPv6AddPathZero(t *testing.T) {
	fam := family.IPv6Unicast

	// [00 00 00 00][20 20 01 0d b8] = Path Identifier 0, then 2001:db8::/32.
	wire := []byte{0, 0, 0, 0, 32, 0x20, 0x01, 0x0d, 0xb8}
	assert.Equal(t, "2001:db8::/32", formatNLRIAsPrefix(fam, wire, true))
}

func makeVPNTestNLRI(labels []uint32, rd [8]byte, prefixBits uint8, prefixOctets []byte) []byte {
	totalBits := byte(len(labels)*24) + vpnRDBits + prefixBits
	out := []byte{totalBits}
	for i, label := range labels {
		low := byte(label << 4)
		if i == len(labels)-1 {
			low |= 0x01
		}
		out = append(out, byte(label>>12), byte(label>>4), low)
	}
	out = append(out, rd[:]...)
	return append(out, prefixOctets...)
}

func makeIPv4UnicastUpdateBody(nextHop [4]byte, nlriBytes []byte) []byte {
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9, // AS_PATH = [65001]
		0x40, 0x03, 0x04, nextHop[0], nextHop[1], nextHop[2], nextHop[3], // NEXT_HOP
	}
	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))} //nolint:gosec // test attrs fit in 16 bits
	body = append(body, attrs...)
	return append(body, nlriBytes...)
}

func makeMPReachUpdateBody(fam family.Family, nextHop, nlriBytes []byte) []byte {
	mpReach := []byte{
		byte(fam.AFI >> 8), byte(fam.AFI),
		byte(fam.SAFI),
		byte(len(nextHop)), //nolint:gosec // test next-hop is <= 24 bytes
	}
	mpReach = append(mpReach, nextHop...)
	mpReach = append(mpReach, 0x00) // Reserved
	mpReach = append(mpReach, nlriBytes...)

	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9, // AS_PATH = [65001]
	}
	attrs = append(attrs, 0x80, 0x0e, byte(len(mpReach))) //nolint:gosec // test MP_REACH fits in 1-byte length
	attrs = append(attrs, mpReach...)

	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))} //nolint:gosec // test attrs fit in 16 bits
	return append(body, attrs...)
}

// TestFormatNLRIAsPrefixVPN verifies that formatNLRIAsPrefix decodes MPLS label
// stacks and 8-octet Route Distinguishers for IPv4 and IPv6 VPN routes into
// "<RD> <prefix>" across RD types 0, 1, and 2, multi-label stacks, and ADD-PATH.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-7 (rib_nlri.go).
// PREVENTS: VPN NLRIs being misread by wireToPrefix as bogus /112 IPv4 prefixes.
func TestFormatNLRIAsPrefixVPN(t *testing.T) {
	ipv4VPNFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	ipv6VPNFam := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}

	rdType0 := [8]byte{0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64} // 65001:100
	rdType1 := [8]byte{0x00, 0x01, 192, 0, 2, 1, 0x00, 0x64}           // 192.0.2.1:100
	rdType2 := [8]byte{0x00, 0x02, 0x00, 0x01, 0x00, 0x00, 0x00, 0x64} // 65536:100

	v4Wire := makeVPNTestNLRI([]uint32{100}, rdType0, 24, []byte{10, 0, 0})
	assert.Equal(t, "65001:100 10.0.0.0/24", formatNLRIAsPrefix(ipv4VPNFam, v4Wire, false))

	v6Wire := makeVPNTestNLRI([]uint32{200}, rdType0, 48, []byte{0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00})
	assert.Equal(t, "65001:100 2001:db8::/48", formatNLRIAsPrefix(ipv6VPNFam, v6Wire, false))

	// RD Type 1 (IPv4:assigned) and Type 2 (4-byte ASN:assigned).
	v4RD1 := makeVPNTestNLRI([]uint32{100}, rdType1, 24, []byte{10, 1, 2})
	assert.Equal(t, "192.0.2.1:100 10.1.2.0/24", formatNLRIAsPrefix(ipv4VPNFam, v4RD1, false))
	v6RD2 := makeVPNTestNLRI([]uint32{200}, rdType2, 48, []byte{0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01})
	assert.Equal(t, "65536:100 2001:db8:1::/48", formatNLRIAsPrefix(ipv6VPNFam, v6RD2, false))

	// Two-label stack before RD.
	v4MultiLabel := makeVPNTestNLRI([]uint32{100, 200}, rdType0, 24, []byte{10, 2, 0})
	assert.Equal(t, "65001:100 10.2.0.0/24", formatNLRIAsPrefix(ipv4VPNFam, v4MultiLabel, false))

	// ADD-PATH with zero and non-zero path identifiers strips the 4-octet header
	// and answers the bare RD-prefixed VPN prefix.
	v4AddPathZero := append([]byte{0, 0, 0, 0}, v4Wire...)
	assert.Equal(t, "65001:100 10.0.0.0/24", formatNLRIAsPrefix(ipv4VPNFam, v4AddPathZero, true))
	v6AddPathSeven := append([]byte{0, 0, 0, 7}, v6Wire...)
	assert.Equal(t, "65001:100 2001:db8::/48", formatNLRIAsPrefix(ipv6VPNFam, v6AddPathSeven, true))

	// Truncated VPN NLRI falls back to hex encoding rather than misparsing.
	truncated := []byte{112, 0x00, 0x06, 0x41, 0x00, 0x00}
	assert.Equal(t, "hex:700006410000", formatNLRIAsPrefix(ipv4VPNFam, truncated, false))
}

// TestShowBGPRIBBestFormatsVPNRoute is the wiring test proving `show rib bgp | best`
// renders IPv4 VPN and IPv6 VPN routes as "<RD> <prefix>" while keeping IPv4
// and IPv6 unicast prefixes unchanged.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-7 & Wiring Test table.
// PREVENTS: `show rib bgp | best` displaying VPN routes as bogus /112 IPv4 prefixes.
func TestShowBGPRIBBestFormatsVPNRoute(t *testing.T) {
	r := newTestRIBManager(t)
	nhV4 := netip.MustParseAddr("10.0.0.1")
	nhV6 := netip.MustParseAddr("2001:db8:ff::1")
	electionFixtureLocRIB(t, r, nhV4, nhV6)

	peer := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peer, PeerASN: 65001, LocalASN: 65000}
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	ipv4VPNFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	ipv6VPNFam := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}
	rd65001 := [8]byte{0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64} // 65001:100

	// IPv4 VPN route: 65001:100 10.0.0.0/24 (RFC 4364 Section 4.3.2 12-octet next hop).
	vpnV4NH := append(make([]byte, 8), nhV4.AsSlice()...)
	vpnV4NLRI := makeVPNTestNLRI([]uint32{100}, rd65001, 24, []byte{10, 0, 0})
	feedReceived(r, 1, peer, ctxID, makeMPReachUpdateBody(ipv4VPNFam, vpnV4NH, vpnV4NLRI))

	// IPv6 VPN route: 65001:100 2001:db8::/48 (RFC 4659 Section 3.2.1.1 24-octet next hop).
	vpnV6NH := append(make([]byte, 8), nhV6.AsSlice()...)
	vpnV6NLRI := makeVPNTestNLRI([]uint32{200}, rd65001, 48, []byte{0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00})
	feedReceived(r, 1, peer, ctxID, makeMPReachUpdateBody(ipv6VPNFam, vpnV6NH, vpnV6NLRI))

	// IPv4 and IPv6 unicast controls to verify standard rendering stays unchanged.
	feedReceived(r, 1, peer, ctxID, makeIPv4UnicastUpdateBody(nhV4.As4(), []byte{24, 198, 51, 100}))
	feedReceived(r, 1, peer, ctxID, makeMPReachUpdateBody(family.IPv6Unicast, nhV6.AsSlice(), []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x02}))

	status, payload, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(pipeOpBest)...)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var decoded map[string][]map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, payload), &decoded))
	rows := decoded["routes"]
	require.Len(t, rows, 4)

	gotByFamily := make(map[string]string, len(rows))
	for _, row := range rows {
		famStr, _ := row["family"].(string)
		pfxStr, _ := row["prefix"].(string)
		gotByFamily[famStr] = pfxStr
	}

	assert.Equal(t, "65001:100 10.0.0.0/24", gotByFamily["ipv4/mpls-vpn"])
	assert.Equal(t, "65001:100 2001:db8::/48", gotByFamily["ipv6/mpls-vpn"])
	assert.Equal(t, "198.51.100.0/24", gotByFamily["ipv4/unicast"])
	assert.Equal(t, "2001:db8:2::/48", gotByFamily["ipv6/unicast"])
}

// TestFormatNLRIAsPrefixStripsAddPathIDOnMalformedFallback verifies that when
// a CIDR or VPN wire NLRI received under ADD-PATH fails to decode and falls
// back to hex rendering, formatNLRIAsPrefix strips the 4-octet Path Identifier
// before formatting so two paths of the same malformed route produce the same
// prefix string.
//
// VALIDATES: RFC 7911 Section 3 Path Identifier stripping on malformed CIDR and
// VPN fallback paths in formatNLRIAsPrefix.
// PREVENTS: malformed ADD-PATH CIDR/VPN routes leaking their 4-octet Path ID
// into the `hex:` fallback prefix.
func TestFormatNLRIAsPrefixStripsAddPathIDOnMalformedFallback(t *testing.T) {
	ipv4VPNFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}

	// Malformed IPv4 unicast NLRI (prefix length 40 > 32) under two ADD-PATH IDs.
	malformedCIDR := []byte{40, 10, 0, 0, 1}
	cidrPath1 := append([]byte{0x00, 0x00, 0x00, 0x01}, malformedCIDR...)
	cidrPath2 := append([]byte{0x00, 0x00, 0x00, 0x09}, malformedCIDR...)
	assert.Equal(t, "hex:280a000001", formatNLRIAsPrefix(family.IPv4Unicast, cidrPath1, true))
	assert.Equal(t, formatNLRIAsPrefix(family.IPv4Unicast, cidrPath1, true),
		formatNLRIAsPrefix(family.IPv4Unicast, cidrPath2, true))

	// Truncated IPv4 VPN NLRI under two ADD-PATH IDs.
	malformedVPN := []byte{112, 0x00, 0x06, 0x41, 0x00, 0x00}
	vpnPath1 := append([]byte{0x00, 0x00, 0x00, 0x07}, malformedVPN...)
	vpnPath2 := append([]byte{0x00, 0x00, 0x00, 0x42}, malformedVPN...)
	assert.Equal(t, "hex:700006410000", formatNLRIAsPrefix(ipv4VPNFam, vpnPath1, true))
	assert.Equal(t, formatNLRIAsPrefix(ipv4VPNFam, vpnPath1, true),
		formatNLRIAsPrefix(ipv4VPNFam, vpnPath2, true))

	// Shorter than 4 octets under ADD-PATH cannot strip 4 bytes and falls back safely.
	short := []byte{0x01, 0x02}
	assert.Equal(t, "hex:0102", formatNLRIAsPrefix(family.IPv4Unicast, short, true))
}
