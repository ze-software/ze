// RFC: standards/rfc/short/rfc9494.md -- Long-Lived Graceful Restart requirement bindings.
//
// These tests bind RFC 9494 MUST-level requirements to the producing functions in
// this package: capability declaration and decoding (gr_llgr.go).

package gr

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// configWithLLST is a peer config carrying short-lived GR and per-family long-lived LLGR.
const configWithLLST = `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120},"long-lived":{"family":{"ipv4/unicast":{"stale-time":3600}}}}}}}}}}`

// configGROnly is a peer config carrying short-lived graceful-restart without long-lived.
const configGROnly = `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120}}}}}}}}`

// TestRFC9494_LLGRCapDeclaredWithGRCap verifies the LLGR capability is only ever
// declared together with the Graceful Restart capability.
//
// VALIDATES: a config that enables LLGR also declares code 64.
// PREVENTS: advertising code 71 alone, which a peer must disregard.
//
// RFC requirement: RFC9494-3.1-1 positive -- LLGR (code 71) is derived from the same
// "graceful-restart" capability container that produces GR (code 64): parseLLGRCapValue
// (internal/component/bgp/plugins/gr/gr_llgr.go:124) reads grData from capMap["graceful-restart"]
// and parseGRCapValue (internal/component/bgp/plugins/gr/gr_capability.go) reads the same key, so a
// peer declared with code 71 is always also declared with code 64.
func TestRFC9494_LLGRCapDeclaredWithGRCap(t *testing.T) {
	t.Parallel()

	grCaps := extractGRCapabilities(configWithLLST)
	llgrCaps := extractLLGRCapabilities(configWithLLST)

	require.Len(t, llgrCaps, 1, "LLGR capability declared")
	assert.Equal(t, uint8(71), llgrCaps[0].Code)
	require.Len(t, grCaps, 1, "GR capability declared alongside LLGR")
	assert.Equal(t, uint8(64), grCaps[0].Code)
	assert.Equal(t, llgrCaps[0].Peers, grCaps[0].Peers, "both capabilities target the same peer")
}

// TestRFC9494_NoLLGRCapWithoutGRContainer verifies code 71 is not emitted when the
// graceful-restart container (the source of code 64) is absent.
//
// VALIDATES: a long-lived block outside the graceful-restart container declares nothing.
// PREVENTS: an LLGR-only declaration reaching the OPEN message.
//
// RFC requirement: RFC9494-3.1-1 negative -- with long-lived placed outside the
// "graceful-restart" container, parseLLGRCapValue returns "" at its grData type assertion
// (internal/component/bgp/plugins/gr/gr_llgr.go), so neither code 71 nor code 64 is
// declared: there is no configuration shape that yields LLGR without GR.
func TestRFC9494_NoLLGRCapWithoutGRContainer(t *testing.T) {
	t.Parallel()

	jsonStr := `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"long-lived":{"family":{"ipv4/unicast":{"stale-time":3600}}}}}}}}}`

	assert.Empty(t, extractLLGRCapabilities(jsonStr), "no LLGR capability without the graceful-restart container")
	assert.Empty(t, extractGRCapabilities(jsonStr), "no GR capability either")
}

// TestRFC9494_FlagsReservedBitsZeroOnSend verifies the configured value sets no bit of the Flags octet.
//
// VALIDATES: the per-family Flags octet of the configured value is exactly 0x00: reserved bits
// zero, and F clear until the reactor sets it for an OPEN (TestForwardingStateBitPerFamily).
// PREVENTS: garbage in the reserved bits of an advertised LLGR capability.
//
// RFC requirement: RFC9494-3.1-2 positive -- the value that extractLLGRCapabilities declares for
// a family has the Flags octet 0x00, so every reserved bit is zero.
func TestRFC9494_FlagsReservedBitsZeroOnSend(t *testing.T) {
	t.Parallel()

	caps := extractLLGRCapabilities(configWithLLST)
	require.Len(t, caps, 1)

	payload, err := hex.DecodeString(caps[0].Payload)
	require.NoError(t, err)
	require.Len(t, payload, 7, "one AFI/SAFI tuple")
	assert.Equal(t, byte(0x00), payload[3], "Flags octet has zero reserved bits, and F clear")
}

// configForwardingAlways is a peer config with two long-lived families, one of which is
// under forwarding-state-always.
const configForwardingAlways = `{"bgp":{"peer":{"192.168.1.1":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":120},"long-lived":{"family":{"ipv4/unicast":{"stale-time":3600},"ipv6/unicast":{"stale-time":3600}}},"forwarding-state-always":"ipv4/unicast"}}}}}}}`

// TestRFC9494_FlagsReservedBitsZeroUnderForwardingAlways reads the Flags octets that the
// operator's setting changes.
//
// VALIDATES: forwarding-state-always sets the F bit of the family it names, and no other
// bit of any Flags octet.
// PREVENTS: a reserved bit in the OPEN of a route reflector that has the setting.
//
// RFC requirement: RFC9494-3.1-2 positive -- the value that extractLLGRCapabilities declares has
// the Flags octet 0x80 for a family under forwarding-state-always and 0x00 for a family beside it,
// so every reserved bit is zero.
func TestRFC9494_FlagsReservedBitsZeroUnderForwardingAlways(t *testing.T) {
	t.Parallel()

	caps := extractLLGRCapabilities(configForwardingAlways)
	require.Len(t, caps, 1)

	payload, err := hex.DecodeString(caps[0].Payload)
	require.NoError(t, err)
	require.Len(t, payload, 14, "two AFI/SAFI tuples")
	flags := make(map[byte]byte, 2) // by the low octet of the AFI
	for tuple := payload; len(tuple) >= 7; tuple = tuple[7:] {
		flags[tuple[1]] = tuple[3]
	}
	assert.Equal(t, map[byte]byte{1: 0x80, 2: 0x00}, flags, "ipv4/unicast has the F bit alone, ipv6/unicast has no bit")
}

// TestRFC9494_FlagsReservedBitsIgnoredOnReceive verifies reserved bits do not change decoding.
//
// VALIDATES: a Flags octet with every reserved bit set decodes exactly like 0x80.
// PREVENTS: rejecting or mis-reading a capability from a sender that sets reserved bits.
//
// RFC requirement: RFC9494-3.1-2 negative -- decodeLLGR masks the Flags octet with 0x80 and reads
// nothing else from it (internal/component/bgp/plugins/gr/gr_llgr.go:79), so a tuple with all
// reserved bits set yields the same ForwardState and LLST as the canonical encoding and is not
// treated as an error.
func TestRFC9494_FlagsReservedBitsIgnoredOnReceive(t *testing.T) {
	t.Parallel()

	canonical, err := decodeLLGR([]byte{0x00, 0x01, 0x01, 0x80, 0x00, 0x0E, 0x10})
	require.NoError(t, err)

	reservedSet, err := decodeLLGR([]byte{0x00, 0x01, 0x01, 0xFF, 0x00, 0x0E, 0x10})
	require.NoError(t, err, "reserved bits must not make the capability malformed")
	assert.Equal(t, canonical.Families, reservedSet.Families, "reserved bits are ignored on receive")

	// A clear F bit with reserved bits set still reads as F=0.
	fClear, err := decodeLLGR([]byte{0x00, 0x01, 0x01, 0x7F, 0x00, 0x0E, 0x10})
	require.NoError(t, err)
	require.Len(t, fClear.Families, 1)
	assert.False(t, fClear.Families[0].ForwardState, "reserved bits do not leak into the F bit")
	assert.Equal(t, uint32(3600), fClear.Families[0].LLST)
}

// TestRFC9494_LLGRNotEnabledByDefault verifies LLGR stays off until it is configured.
//
// VALIDATES: graceful-restart without long-lived family entries declares no LLGR capability,
// and the YANG stale-time leaf carries no default value.
// PREVENTS: LLGR turning itself on for every GR-enabled peer.
//
// RFC requirement: RFC9494-5-1 positive -- LLGR is off unless configured: parseLLGRCapValue
// returns "" when long-lived family entries are absent
// (internal/component/bgp/plugins/gr/gr_llgr.go), and the ze-graceful-restart YANG
// leaf stale-time under long-lived > family declares no default (unlike restart-time, which
// defaults to 120), so nothing supplies a value on the operator's behalf.
func TestRFC9494_LLGRNotEnabledByDefault(t *testing.T) {
	t.Parallel()

	assert.Empty(t, extractLLGRCapabilities(configGROnly), "no LLGR capability without explicit configuration")
	assert.Len(t, extractGRCapabilities(configGROnly), 1, "GR itself is configured")

	model := GetYANG()
	idx := strings.Index(model, "leaf stale-time")
	require.Positive(t, idx, "YANG model declares the stale-time leaf under long-lived family")
	end := strings.Index(model[idx:], "\n                    }")
	require.Positive(t, end, "leaf block is delimited")
	leafBlock := model[idx : idx+end]
	assert.NotContains(t, leafBlock, "default", "stale-time has no default value")
}

// TestRFC9494_LLGREnabledByExplicitConfig verifies the affirmative configuration works.
//
// VALIDATES: an explicit long-lived family entry declares code 71 with that LLST on the wire.
// PREVENTS: a broken extractor being mistaken for "off by default".
//
// RFC requirement: RFC9494-5-1 negative -- the contrast to the default state: with an explicit
// long-lived family entry, parseLLGRCapValue builds the 7-byte tuple and extractLLGRCapabilities
// emits the code-71 declaration (internal/component/bgp/plugins/gr/gr_llgr.go),
// proving the absent declaration above comes from the missing configuration, not from a
// capability that can never be produced.
func TestRFC9494_LLGREnabledByExplicitConfig(t *testing.T) {
	t.Parallel()

	caps := extractLLGRCapabilities(configWithLLST)
	require.Len(t, caps, 1)

	payload, err := hex.DecodeString(caps[0].Payload)
	require.NoError(t, err)
	require.Len(t, payload, 7)
	llst := uint32(payload[4])<<16 | uint32(payload[5])<<8 | uint32(payload[6])
	assert.Equal(t, uint32(3600), llst, "configured LLST reaches the wire")
}
