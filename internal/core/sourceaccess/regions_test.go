// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: regions.go -- disjoint winning region computation
// Related: policy.go -- Policy.Allows reference semantics

package sourceaccess

import (
	"net/netip"
	"testing"
)

func evalRegions(rs *RegionSet, src netip.Addr) bool {
	src = src.Unmap().WithZone("")
	var fam *FamilyRegions
	if src.Is4() {
		fam = &rs.IPv4
	} else {
		fam = &rs.IPv6
	}
	for _, p := range fam.Deny {
		if p.Contains(src) {
			return false
		}
	}
	if rs.AllowWritten {
		for _, p := range fam.Allow {
			if p.Contains(src) {
				return true
			}
		}
		return false
	}
	return true
}

func assertDisjointFamily(t *testing.T, label string, fam *FamilyRegions) {
	t.Helper()
	checkSortedDisjoint := func(kind string, prefixes []netip.Prefix) {
		for i := range prefixes {
			if !prefixes[i].IsValid() || prefixes[i] != prefixes[i].Masked() {
				t.Errorf("%s %s[%d]: non-canonical prefix %v", label, kind, i, prefixes[i])
			}
			if i == 0 {
				continue
			}
			prev := prefixes[i-1]
			cur := prefixes[i]
			if prev.Addr().Compare(cur.Addr()) >= 0 {
				t.Errorf("%s %s not strictly sorted: %s then %s", label, kind, prev, cur)
			}
			if prev.Overlaps(cur) {
				t.Errorf("%s %s overlaps: %s and %s", label, kind, prev, cur)
			}
		}
	}
	checkSortedDisjoint("allow", fam.Allow)
	checkSortedDisjoint("deny", fam.Deny)
	for _, a := range fam.Allow {
		for _, d := range fam.Deny {
			if a.Overlaps(d) {
				t.Errorf("%s allow %s overlaps deny %s", label, a, d)
			}
		}
	}
}

func boundaryAddrs(fam *FamilyRegions) []netip.Addr {
	var addrs []netip.Addr
	collect := func(prefixes []netip.Prefix) {
		for _, p := range prefixes {
			first := p.Masked().Addr()
			addrs = append(addrs, first)
			if prev := first.Prev(); prev.IsValid() {
				addrs = append(addrs, prev)
			}
			last := lastPrefixAddr(p)
			addrs = append(addrs, last)
			if next := last.Next(); next.IsValid() {
				addrs = append(addrs, next)
			}
		}
	}
	collect(fam.Allow)
	collect(fam.Deny)
	return addrs
}

func lastPrefixAddr(p netip.Prefix) netip.Addr {
	bytes := p.Masked().Addr().AsSlice()
	for bit := p.Bits(); bit < len(bytes)*8; bit++ {
		bytes[bit/8] |= 0x80 >> uint(bit%8)
	}
	addr, ok := netip.AddrFromSlice(bytes)
	if !ok {
		panic("BUG: sourceaccess test: invalid address slice")
	}
	return addr
}

// VALIDATES: disjoint winning regions agree 100% with Policy.Allows across every
// specificity tier, inverted group, /0 tie, explicit nobody, member order, and
// IPv4/IPv6 boundary address.
// PREVENTS: WireGuard firewall region lowering diverging from socket checks.
func TestBuildRegionsAgreesWithPolicyAllows(t *testing.T) {
	fixedProbes := []string{
		"0.0.0.0",
		"10.0.0.1",
		"127.0.0.1",
		"127.0.0.2",
		"127.1.0.1",
		"127.1.1.255",
		"127.1.2.0",
		"127.1.2.5",
		"127.1.2.255",
		"127.1.3.0",
		"128.0.0.0",
		"192.0.0.1",
		"192.0.1.1",
		"192.0.2.0",
		"192.0.2.1",
		"192.0.2.66",
		"192.0.2.255",
		"198.51.100.1",
		"203.0.113.5",
		"255.255.255.255",
		"::",
		"2001:db8::1",
		"2001:db8::2",
		"2001:db8:2::1",
		"2001:db8:2:1::1",
		"2001:db9::1",
		"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
	}

	cases := []struct {
		name  string
		allow []string
		deny  []string
	}{
		{name: "both absent"},
		{name: "allow only host", allow: []string{other}},
		{name: "deny only host", deny: []string{host}},
		{name: "allow none", allow: []string{"none"}},
		{name: "deny none", deny: []string{"none"}},
		{name: "allow nobody group", allow: []string{"@nobody"}},
		{name: "deny nobody group", deny: []string{"@nobody"}},
		{name: "allow empty complement", allow: []string{"@whole"}},
		{name: "allow none with explicit deny", allow: []string{"none"}, deny: []string{host}},
		{name: "allow /8 deny /16 allow /24 order A", allow: []string{lan, "127.1.2.0/24", v6}, deny: []string{"127.1.0.0/16", host, "2001:db8::/64"}},
		{name: "allow /8 deny /16 allow /24 order B", allow: []string{v6, "127.1.2.0/24", lan}, deny: []string{"2001:db8::/64", host, "127.1.0.0/16"}},
		{name: "allow /8 deny /16 allow /24 deny /32", allow: []string{lan, "127.1.2.0/24"}, deny: []string{"127.1.0.0/16", "127.1.2.5"}},
		{name: "host allow inside /8 deny", allow: []string{host}, deny: []string{lan}},
		{name: "equal length ties", allow: []string{host, v6, "192.0.2.0/24"}, deny: []string{host, v6, "192.0.2.0/24"}},
		{name: "inverted allow beaten by explicit deny", allow: []string{not19202}, deny: []string{net19200}},
		{name: "inverted deny beaten by explicit allow", allow: []string{net19200}, deny: []string{not19202}},
		{name: "inverted allow vs inverted deny tie at /0", allow: []string{not19202}, deny: []string{outside}},
		{name: "same inverted group in allow and deny", allow: []string{not19202}, deny: []string{not19202}},
		{name: "default allow vs inverted deny tie at /0", allow: []string{defaultV4}, deny: []string{not19202}},
		{name: "inverted allow vs default deny tie at /0", allow: []string{not19202}, deny: []string{defaultV4}},
		{name: "deny only inverted group", deny: []string{not19202}},
		{name: "allow only inverted group", allow: []string{not19202}},
		{name: "ipv6 inverted allow beaten by explicit deny", allow: []string{notV6Sub}, deny: []string{v6Net48}},
		{name: "ipv6 inverted deny beaten by explicit allow", allow: []string{v6Net48}, deny: []string{notV6Sub}},
		{name: "ipv6 default vs explicit", allow: []string{"::/0"}, deny: []string{v6Net48}},
		{name: "empty group beside members", allow: []string{"@empty", "@nobody", lan}, deny: []string{host, "@empty"}},
		{name: "top of space hosts", allow: []string{"255.255.255.255/32", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128"}, deny: []string{defaultV4, "::/0"}},
		{name: "adjacent siblings merge", allow: []string{"192.0.2.0/25", "192.0.2.128/25"}, deny: []string{"192.0.2.66"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := build(t, tc.allow, tc.deny)
			rs, err := BuildRegions(service, tc.allow, tc.deny, groups())
			if err != nil {
				t.Fatalf("BuildRegions: %v", err)
			}
			if rs.AllowWritten != (tc.allow != nil) {
				t.Errorf("AllowWritten = %t, want %t", rs.AllowWritten, tc.allow != nil)
			}
			if rs.DenyWritten != (tc.deny != nil) {
				t.Errorf("DenyWritten = %t, want %t", rs.DenyWritten, tc.deny != nil)
			}

			assertDisjointFamily(t, tc.name+" ipv4", &rs.IPv4)
			assertDisjointFamily(t, tc.name+" ipv6", &rs.IPv6)

			probes := make([]netip.Addr, 0, len(fixedProbes))
			for _, s := range fixedProbes {
				probes = append(probes, netip.MustParseAddr(s))
			}
			probes = append(probes, boundaryAddrs(&rs.IPv4)...)
			probes = append(probes, boundaryAddrs(&rs.IPv6)...)

			for _, addr := range probes {
				want := p.Allows(addr)
				got := evalRegions(&rs, addr)
				if got != want {
					t.Errorf("addr %s: evalRegions=%t, Policy.Allows=%t (v4 allow=%v deny=%v; v6 allow=%v deny=%v)",
						addr, got, want, rs.IPv4.Allow, rs.IPv4.Deny, rs.IPv6.Allow, rs.IPv6.Deny)
				}
			}
		})
	}
}

// VALIDATES: adjacent binary sibling regions of identical disposition collapse
// into their parent prefix.
// PREVENTS: redundant split prefixes inflating firewall interval sets.
func TestRegionsMergesAdjacentSiblings(t *testing.T) {
	rs, err := BuildRegions(service, []string{"192.0.2.0/25", "192.0.2.128/25"}, nil, groups())
	if err != nil {
		t.Fatalf("BuildRegions: %v", err)
	}
	want := netip.MustParsePrefix("192.0.2.0/24")
	if len(rs.IPv4.Allow) != 1 || rs.IPv4.Allow[0] != want {
		t.Fatalf("IPv4.Allow = %v, want [%s]", rs.IPv4.Allow, want)
	}
	if len(rs.IPv4.Deny) != 0 {
		t.Fatalf("IPv4.Deny = %v, want empty", rs.IPv4.Deny)
	}

	rsWhole, err := BuildRegions(service, []string{"0.0.0.0/1", "128.0.0.0/1"}, nil, groups())
	if err != nil {
		t.Fatalf("BuildRegions whole: %v", err)
	}
	wantWhole := netip.MustParsePrefix("0.0.0.0/0")
	if len(rsWhole.IPv4.Allow) != 1 || rsWhole.IPv4.Allow[0] != wantWhole {
		t.Fatalf("IPv4.Allow = %v, want [%s]", rsWhole.IPv4.Allow, wantWhole)
	}
}

// VALIDATES: Regions refuses nil, zero-value, and multi-check composed policies.
// PREVENTS: a failed or composed policy silently turning into an empty region set.
func TestRegionsRefusesNilEmptyAndComposedPolicies(t *testing.T) {
	a := build(t, []string{lan}, nil)
	b := build(t, nil, []string{host})
	for _, p := range []*Policy{nil, {}, Compose(a, b)} {
		if _, ok := p.Regions(); ok {
			t.Errorf("Regions() unexpectedly succeeded for %v", p)
		}
	}
}

// VALIDATES: service always-admitted exceptions override deny prefixes in Regions.
// PREVENTS: Regions disagreeing with Policy.Allows when always prefixes exist.
func TestRegionsAlwaysAdmittedBeatsDeny(t *testing.T) {
	p := build(t, nil, []string{host, v6}, netip.MustParsePrefix(lan))
	rs, ok := p.Regions()
	if !ok {
		t.Fatal("Regions() returned false")
	}
	assertDisjointFamily(t, "always ipv4", &rs.IPv4)
	assertDisjointFamily(t, "always ipv6", &rs.IPv6)
	if len(rs.IPv4.Deny) != 0 {
		t.Fatalf("IPv4.Deny = %v, want empty because %s is always admitted", rs.IPv4.Deny, lan)
	}
	if !evalRegions(&rs, netip.MustParseAddr(host)) {
		t.Fatalf("host %s refused by regions despite always exception", host)
	}
	if evalRegions(&rs, netip.MustParseAddr(v6)) {
		t.Fatalf("v6 %s admitted by regions despite deny", v6)
	}
}
