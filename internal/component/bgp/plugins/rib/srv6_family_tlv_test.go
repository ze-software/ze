// Design: docs/architecture/fib/fib-depth-4-srv6.md -- RIB family-scoped SRv6 Service TLV extraction
// Related: rib_bestchange.go -- isSRv6Ineligible and entrySRv6SID

package rib

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/family"
)

func buildSRv6ServiceTLVForTest(tlvType byte, sid netip.Addr, withSID bool) []byte {
	serviceValue := []byte{0} // Reserved
	if withSID {
		sidVal := make([]byte, 21)
		ip6 := sid.As16()
		copy(sidVal[1:17], ip6[:])
		serviceValue = append(serviceValue, 1, 0, byte(len(sidVal)))
		serviceValue = append(serviceValue, sidVal...)
	}
	return append([]byte{tlvType, byte(len(serviceValue) >> 8), byte(len(serviceValue))}, serviceValue...)
}

// TestRIBSRv6ServiceTLVScopedByFamily verifies that RIB best-path admission
// (isSRv6Ineligible) and SID extraction (entrySRv6SID) select L3 Service TLVs
// for VPN routes and L2 Service TLVs for EVPN routes without cross-type fallback.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-5 (rib_bestchange.go + pool/srv6sid.go).
// PREVENTS: a VPN route falling through to an L2 Service TLV SID or an EVPN
// route falling through to an L3 Service TLV SID during best-path selection.
func TestRIBSRv6ServiceTLVScopedByFamily(t *testing.T) {
	l3SID := netip.MustParseAddr("2001:db8:5::10")
	l2SID := netip.MustParseAddr("2001:db8:6::20")
	ipv6VPN := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}
	evpn := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}

	l3Valid := buildSRv6ServiceTLVForTest(5, l3SID, true)
	l2Valid := buildSRv6ServiceTLVForTest(6, l2SID, true)
	l3Empty := buildSRv6ServiceTLVForTest(5, netip.Addr{}, false)
	l2Empty := buildSRv6ServiceTLVForTest(6, netip.Addr{}, false)

	// Both TLVs present (L2 before L3): VPN must extract L3 SID, EVPN must extract L2 SID.
	bothL2First := makeRouteEntryWithOtherAttrs(buildOtherAttrsWithPrefixSID(append(slices.Clone(l2Valid), l3Valid...)))
	defer bothL2First.Release()

	assert.False(t, isSRv6Ineligible(ipv4VPN, bothL2First))
	assert.Equal(t, l3SID, entrySRv6SID(ipv4VPN, storedPath{}, bothL2First))
	assert.False(t, isSRv6Ineligible(ipv6VPN, bothL2First))
	assert.Equal(t, l3SID, entrySRv6SID(ipv6VPN, storedPath{}, bothL2First))
	assert.False(t, isSRv6Ineligible(evpn, bothL2First))
	assert.Equal(t, l2SID, entrySRv6SID(evpn, storedPath{}, bothL2First))

	// Empty L3 + valid L2: VPN must be ineligible and yield no SID; EVPN stays eligible with L2 SID.
	emptyL3ValidL2 := makeRouteEntryWithOtherAttrs(buildOtherAttrsWithPrefixSID(append(slices.Clone(l3Empty), l2Valid...)))
	defer emptyL3ValidL2.Release()

	assert.True(t, isSRv6Ineligible(ipv4VPN, emptyL3ValidL2))
	assert.False(t, entrySRv6SID(ipv4VPN, storedPath{}, emptyL3ValidL2).IsValid())
	assert.True(t, isSRv6Ineligible(ipv6VPN, emptyL3ValidL2))
	assert.False(t, entrySRv6SID(ipv6VPN, storedPath{}, emptyL3ValidL2).IsValid())
	assert.False(t, isSRv6Ineligible(evpn, emptyL3ValidL2))
	assert.Equal(t, l2SID, entrySRv6SID(evpn, storedPath{}, emptyL3ValidL2))

	// Empty L2 + valid L3: EVPN must be ineligible and yield no SID; VPN stays eligible with L3 SID.
	emptyL2ValidL3 := makeRouteEntryWithOtherAttrs(buildOtherAttrsWithPrefixSID(append(slices.Clone(l2Empty), l3Valid...)))
	defer emptyL2ValidL3.Release()

	assert.True(t, isSRv6Ineligible(evpn, emptyL2ValidL3))
	assert.False(t, entrySRv6SID(evpn, storedPath{}, emptyL2ValidL3).IsValid())
	assert.False(t, isSRv6Ineligible(ipv4VPN, emptyL2ValidL3))
	assert.Equal(t, l3SID, entrySRv6SID(ipv4VPN, storedPath{}, emptyL2ValidL3))
}
