// Design: docs/architecture/fib/fib-depth-4-srv6.md -- family-scoped SRv6 Service TLV selection
// Related: srv6sid.go -- ExtractSRv6SIDForFamily, the reader under test

package pool

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// TestExtractSRv6SIDForFamilyScopesL3AndL2ServiceTLVs verifies that VPN and
// global L3 families read only SRv6 L3 Service TLVs (type 5) and EVPN reads
// only SRv6 L2 Service TLVs (type 6), with no silent fall-through across TLV
// types regardless of TLV ordering.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-5 (RFC 9252 Sections 5 & 7).
// PREVENTS: a VPN route extracting an L2 Service TLV SID (or vice versa) when
// both TLVs appear in one Prefix-SID attribute.
func TestExtractSRv6SIDForFamilyScopesL3AndL2ServiceTLVs(t *testing.T) {
	l3SID := netip.MustParseAddr("2001:db8:5::1")
	l2SID := netip.MustParseAddr("2001:db8:6::1")

	l3Valid := buildServiceTLV(tlvTypeSRv6L3Service, buildSIDInfoSubTLV(l3SID.As16()))
	l2Valid := buildServiceTLV(tlvTypeSRv6L2Service, buildSIDInfoSubTLV(l2SID.As16()))
	l3Empty := buildServiceTLV(tlvTypeSRv6L3Service, nil)
	l2Empty := buildServiceTLV(tlvTypeSRv6L2Service, nil)

	l2ThenL3 := append(slices.Clone(l2Valid), l3Valid...)
	l3ThenL2 := append(slices.Clone(l3Valid), l2Valid...)
	emptyL3ThenValidL2 := append(slices.Clone(l3Empty), l2Valid...)
	emptyL2ThenValidL3 := append(slices.Clone(l2Empty), l3Valid...)

	ipv4VPN := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	ipv6VPN := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}
	evpn := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	flowSpec := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}

	tests := []struct {
		name string
		fam  family.Family
		attr []byte
		want netip.Addr
	}{
		{"ipv4-vpn l2-then-l3 selects l3", ipv4VPN, l2ThenL3, l3SID},
		{"ipv4-vpn l3-then-l2 selects l3", ipv4VPN, l3ThenL2, l3SID},
		{"ipv4-vpn empty-l3-then-l2 does not fall through", ipv4VPN, emptyL3ThenValidL2, netip.Addr{}},
		{"ipv4-vpn l2-only yields no sid", ipv4VPN, l2Valid, netip.Addr{}},
		{"ipv6-vpn l2-then-l3 selects l3", ipv6VPN, l2ThenL3, l3SID},
		{"ipv6-vpn empty-l3-then-l2 does not fall through", ipv6VPN, emptyL3ThenValidL2, netip.Addr{}},
		{"ipv4-unicast l2-then-l3 selects l3", family.IPv4Unicast, l2ThenL3, l3SID},
		{"ipv6-unicast l2-then-l3 selects l3", family.IPv6Unicast, l2ThenL3, l3SID},
		{"evpn l3-then-l2 selects l2", evpn, l3ThenL2, l2SID},
		{"evpn l2-then-l3 selects l2", evpn, l2ThenL3, l2SID},
		{"evpn empty-l2-then-l3 does not fall through", evpn, emptyL2ThenValidL3, netip.Addr{}},
		{"evpn l3-only yields no sid", evpn, l3Valid, netip.Addr{}},
		{"flowspec ignores service tlvs", flowSpec, l3ThenL2, netip.Addr{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractSRv6SIDForFamily(tc.fam, tc.attr)
			if got.SID != tc.want {
				t.Errorf("ExtractSRv6SIDForFamily(%s) SID = %v, want %v", tc.fam, got.SID, tc.want)
			}
		})
	}
}

// TestExtractSRv6SIDForFamilyFirstInstanceRuleHolds verifies that scoping by
// family still ignores a second instance of the matching Service TLV type when
// the first instance carries no valid SID.
//
// VALIDATES: RFC 9252 Section 7 first-instance rule under ExtractSRv6SIDForFamily.
// PREVENTS: family scoping bypassing the first-instance guard.
func TestExtractSRv6SIDForFamilyFirstInstanceRuleHolds(t *testing.T) {
	second := netip.MustParseAddr("2001:db8::2")
	ipv4VPN := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	evpn := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}

	l3Dup := append(buildServiceTLV(tlvTypeSRv6L3Service, nil), buildServiceTLV(tlvTypeSRv6L3Service, buildSIDInfoSubTLV(second.As16()))...)
	if got := ExtractSRv6SIDForFamily(ipv4VPN, l3Dup); got.SID.IsValid() {
		t.Errorf("ipv4/mpls-vpn second L3 TLV yielded %v, want none", got.SID)
	}

	l2Dup := append(buildServiceTLV(tlvTypeSRv6L2Service, nil), buildServiceTLV(tlvTypeSRv6L2Service, buildSIDInfoSubTLV(second.As16()))...)
	if got := ExtractSRv6SIDForFamily(evpn, l2Dup); got.SID.IsValid() {
		t.Errorf("l2vpn/evpn second L2 TLV yielded %v, want none", got.SID)
	}
}
