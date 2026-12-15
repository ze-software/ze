// Design: docs/architecture/config/yang-config-design.md -- Closed address interval math tests

package policygroup

import (
	"net/netip"
	"slices"
	"testing"
)

// VALIDATES: interval merge coalesces overlapping and adjacent ranges, complement
// produces exact closed disjoint intervals with zero IPv6 CIDR blowup, full-family
// cover complements to empty, and IntervalsContain matches accurately via binary search.
// PREVENTS: IPv6 host inversion exploding past DatasetFamilyMax or mis-merging adjacent ranges.
func TestIntervalMergeAndComplement(t *testing.T) {
	// Adjacent IPv4 intervals merge into one closed interval.
	merged := PrefixesToIntervals([]netip.Prefix{
		netip.MustParsePrefix("10.0.1.0/24"),
		netip.MustParsePrefix("10.0.0.0/24"),
		netip.MustParsePrefix("10.0.0.128/25"),
	})
	wantMerged := []AddrInterval{{
		Lo: netip.MustParseAddr("10.0.0.0"),
		Hi: netip.MustParseAddr("10.0.1.255"),
	}}
	if !slices.Equal(merged, wantMerged) {
		t.Fatalf("adjacent merge = %+v, want %+v", merged, wantMerged)
	}

	// Single IPv6 host complement produces exactly 2 intervals (no 128-prefix CIDR blowup).
	hostV6 := PrefixesToIntervals([]netip.Prefix{netip.MustParsePrefix("2001:db8::1/128")})
	compV6 := ComplementIntervals(hostV6, true)
	wantCompV6 := []AddrInterval{
		{Lo: netip.MustParseAddr("::"), Hi: netip.MustParseAddr("2001:db8::")},
		{Lo: netip.MustParseAddr("2001:db8::2"), Hi: maxIPv6},
	}
	if !slices.Equal(compV6, wantCompV6) {
		t.Fatalf("IPv6 host complement = %+v, want %+v", compV6, wantCompV6)
	}
	if !IntervalsContain(compV6, netip.MustParseAddr("::")) ||
		!IntervalsContain(compV6, netip.MustParseAddr("2001:db8::")) ||
		IntervalsContain(compV6, netip.MustParseAddr("2001:db8::1")) ||
		!IntervalsContain(compV6, netip.MustParseAddr("2001:db8::2")) ||
		!IntervalsContain(compV6, maxIPv6) {
		t.Fatal("IntervalsContain disagreed with IPv6 host complement")
	}
	// Cross-family lookup is always false.
	if IntervalsContain(compV6, netip.MustParseAddr("10.0.0.1")) {
		t.Fatal("IPv6 intervals must not contain IPv4 address")
	}

	// Double complement recovers the original merged intervals.
	roundTripV6 := ComplementIntervals(compV6, true)
	if !slices.Equal(roundTripV6, hostV6) {
		t.Fatalf("double complement = %+v, want %+v", roundTripV6, hostV6)
	}

	// Empty input -> nil complement (never universal).
	if got := ComplementIntervals(nil, false); got != nil {
		t.Fatalf("empty IPv4 complement = %+v, want nil", got)
	}
	if got := ComplementIntervals(nil, true); got != nil {
		t.Fatalf("empty IPv6 complement = %+v, want nil", got)
	}

	// Full-family cover -> nil complement.
	fullV4 := PrefixesToIntervals([]netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")})
	if got := ComplementIntervals(fullV4, false); got != nil {
		t.Fatalf("full IPv4 cover complement = %+v, want nil", got)
	}
	fullV6 := PrefixesToIntervals([]netip.Prefix{netip.MustParsePrefix("::/0")})
	if got := ComplementIntervals(fullV6, true); got != nil {
		t.Fatalf("full IPv6 cover complement = %+v, want nil", got)
	}

	// Boundary endpoints: zero address only and max address only.
	onlyMinV4 := []AddrInterval{{Lo: minIPv4, Hi: minIPv4}}
	wantAfterMin := []AddrInterval{{Lo: netip.MustParseAddr("0.0.0.1"), Hi: maxIPv4}}
	if got := ComplementIntervals(onlyMinV4, false); !slices.Equal(got, wantAfterMin) {
		t.Fatalf("min-only IPv4 complement = %+v, want %+v", got, wantAfterMin)
	}
	onlyMaxV4 := []AddrInterval{{Lo: maxIPv4, Hi: maxIPv4}}
	wantBeforeMax := []AddrInterval{{Lo: minIPv4, Hi: netip.MustParseAddr("255.255.255.254")}}
	if got := ComplementIntervals(onlyMaxV4, false); !slices.Equal(got, wantBeforeMax) {
		t.Fatalf("max-only IPv4 complement = %+v, want %+v", got, wantBeforeMax)
	}

	// NextAddr and PrevAddr carry/borrow across the 64-bit word boundary in IPv6.
	loMax := netip.MustParseAddr("0:0:0:0:ffff:ffff:ffff:ffff")
	hiOne := netip.MustParseAddr("0:0:0:1::")
	if next, ok := NextAddr(loMax); !ok || next != hiOne {
		t.Fatalf("NextAddr(%s) = %s, %t, want %s, true", loMax, next, ok, hiOne)
	}
	if prev, ok := PrevAddr(hiOne); !ok || prev != loMax {
		t.Fatalf("PrevAddr(%s) = %s, %t, want %s, true", hiOne, prev, ok, loMax)
	}
	if _, ok := NextAddr(maxIPv4); ok {
		t.Fatal("NextAddr(maxIPv4) should return false")
	}
	if _, ok := NextAddr(maxIPv6); ok {
		t.Fatal("NextAddr(maxIPv6) should return false")
	}
	if _, ok := PrevAddr(minIPv4); ok {
		t.Fatal("PrevAddr(minIPv4) should return false")
	}
	if _, ok := PrevAddr(minIPv6); ok {
		t.Fatal("PrevAddr(minIPv6) should return false")
	}

	// IntervalsContain across multiple disjoint IPv4 intervals.
	multiV4 := PrefixesToIntervals([]netip.Prefix{
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
	})
	if IntervalsContain(multiV4, netip.MustParseAddr("192.0.1.255")) ||
		!IntervalsContain(multiV4, netip.MustParseAddr("192.0.2.0")) ||
		!IntervalsContain(multiV4, netip.MustParseAddr("198.51.100.42")) ||
		IntervalsContain(multiV4, netip.MustParseAddr("198.51.101.0")) ||
		!IntervalsContain(multiV4, netip.MustParseAddr("203.0.113.255")) ||
		IntervalsContain(multiV4, netip.MustParseAddr("203.0.114.0")) {
		t.Fatal("IntervalsContain failed on multi-interval IPv4 set")
	}
}
