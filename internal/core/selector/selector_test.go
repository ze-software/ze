package selector

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

// TestParseAll verifies "*" matches all peers.
//
// VALIDATES: Wildcard selector parses correctly.
// PREVENTS: All-peer operations failing.
func TestParseAll(t *testing.T) {
	sel, err := Parse("*")
	if err != nil {
		t.Fatalf("Parse(*) error: %v", err)
	}
	if sel.SelectorKind() != KindAll {
		t.Errorf("expected KindAll, got %v", sel.SelectorKind())
	}
}

// TestParseIP verifies specific IP parsing.
//
// VALIDATES: IP selectors parse correctly.
// PREVENTS: Single-peer operations failing.
func TestParseIP(t *testing.T) {
	tests := []struct {
		input string
		want  netip.Addr
	}{
		{"10.0.0.1", netip.MustParseAddr("10.0.0.1")},
		{"192.168.1.1", netip.MustParseAddr("192.168.1.1")},
		{"2001:db8::1", netip.MustParseAddr("2001:db8::1")},
	}

	for _, tt := range tests {
		sel, err := Parse(tt.input)
		if err != nil {
			t.Errorf("Parse(%q) error: %v", tt.input, err)
			continue
		}
		if sel.SelectorKind() != KindAddr {
			t.Errorf("Parse(%q) kind = %v, want KindAddr", tt.input, sel.SelectorKind())
		}
		if sel.IP() != tt.want {
			t.Errorf("Parse(%q).IP() = %v, want %v", tt.input, sel.IP(), tt.want)
		}
	}
}

// TestParseNegated verifies !<ip> parsing.
//
// VALIDATES: !<ip> matches all except specified.
// PREVENTS: Wrong peer selection, route loops.
func TestParseNegated(t *testing.T) {
	sel, err := Parse("!10.0.0.1")
	if err != nil {
		t.Fatalf("Parse(!10.0.0.1) error: %v", err)
	}
	if sel.SelectorKind() != KindAddr || !sel.IsExclude() {
		t.Errorf("expected KindAddr+exclude, got %v exclude=%v", sel.SelectorKind(), sel.IsExclude())
	}
	want := netip.MustParseAddr("10.0.0.1")
	if sel.IP() != want {
		t.Errorf("IP() = %v, want %v", sel.IP(), want)
	}
}

// TestParseNegatedIPv6 verifies IPv6 negation.
//
// VALIDATES: IPv6 negation works correctly.
// PREVENTS: IPv6 exclusion bugs.
func TestParseNegatedIPv6(t *testing.T) {
	sel, err := Parse("!2001:db8::1")
	if err != nil {
		t.Fatalf("Parse(!2001:db8::1) error: %v", err)
	}
	want := netip.MustParseAddr("2001:db8::1")
	if sel.IP() != want {
		t.Errorf("IP() = %v, want %v", sel.IP(), want)
	}
}

// TestParseEdgeCases verifies invalid selectors rejected.
//
// VALIDATES: !*, contradictions return errors.
// PREVENTS: Undefined behavior on bad input.
func TestParseEdgeCases(t *testing.T) {
	tests := []struct {
		input   string
		wantErr bool
	}{
		{"!*", true},             // Cannot exclude all
		{"!", true},              // Empty exclude
		{"!!10.0.0.1", true},     // Double exclusion, which excluded no peer
		{"!!", true},             // Double exclusion of nothing
		{"! !edge1", true},       // Double exclusion with a space between
		{"!invalid", false},      // Exclude peer name
		{"", true},               // Empty
		{"  ", true},             // Whitespace only
		{"10.0.0.1", false},      // Valid IP
		{"!10.0.0.1", false},     // Valid exclude
		{"*", false},             // Valid all
		{"  10.0.0.1  ", false},  // Whitespace trimmed
		{"  !10.0.0.1  ", false}, // Whitespace with exclude
	}

	for _, tt := range tests {
		_, err := Parse(tt.input)
		if tt.wantErr && err == nil {
			t.Errorf("Parse(%q) expected error", tt.input)
		}
		if !tt.wantErr && err != nil {
			t.Errorf("Parse(%q) unexpected error: %v", tt.input, err)
		}
	}
}

// TestParseMultiIP verifies comma-separated IP parsing.
//
// VALIDATES: Multiple IPs parse correctly into IPs slice.
// PREVENTS: Multi-peer operations failing.
func TestParseMultiIP(t *testing.T) {
	tests := []struct {
		input string
		want  []netip.Addr
	}{
		{
			"10.0.0.1,10.0.0.2",
			[]netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2")},
		},
		{
			"10.0.0.1,10.0.0.2,10.0.0.3",
			[]netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2"), netip.MustParseAddr("10.0.0.3")},
		},
		{
			"2001:db8::1,2001:db8::2",
			[]netip.Addr{netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("2001:db8::2")},
		},
		{
			"10.0.0.1,2001:db8::1", // Mixed IPv4/IPv6
			[]netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("2001:db8::1")},
		},
		{
			" 10.0.0.1 , 10.0.0.2 ", // Whitespace around IPs
			[]netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2")},
		},
	}

	for _, tt := range tests {
		sel, err := Parse(tt.input)
		if err != nil {
			t.Errorf("Parse(%q) error: %v", tt.input, err)
			continue
		}
		if sel.SelectorKind() != KindAddrs {
			t.Errorf("Parse(%q) kind = %v, want KindAddrs", tt.input, sel.SelectorKind())
			continue
		}
		ips := sel.IPs()
		if len(ips) != len(tt.want) {
			t.Errorf("Parse(%q).IPs() len = %d, want %d", tt.input, len(ips), len(tt.want))
			continue
		}
		for i, ip := range ips {
			if ip != tt.want[i] {
				t.Errorf("Parse(%q).IPs()[%d] = %v, want %v", tt.input, i, ip, tt.want[i])
			}
		}
	}
}

// TestParseMultiIPErrors verifies invalid multi-IP selectors rejected.
//
// VALIDATES: Invalid multi-IP formats return errors.
// PREVENTS: Bad input causing undefined behavior.
func TestParseMultiIPErrors(t *testing.T) {
	tests := []string{
		"10.0.0.1,",          // Trailing comma
		",10.0.0.1",          // Leading comma
		"10.0.0.1,,10.0.0.2", // Empty item
		"10.0.0.1,invalid",   // Invalid IP in list
		"invalid,10.0.0.1",   // Invalid IP first
		"!10.0.0.1,10.0.0.2", // Negation with multi-IP not supported
		"*,10.0.0.1",         // Wildcard mixed with IP (invalid)
		"10.0.0.1,*",         // IP mixed with wildcard (invalid)
	}

	for _, input := range tests {
		_, err := Parse(input)
		if err == nil {
			t.Errorf("Parse(%q) expected error", input)
		}
	}
}

// TestMatchesMultiIP verifies multi-IP matching logic.
//
// VALIDATES: Selector.Matches() works with IPs slice.
// PREVENTS: Multi-peer selection bugs.
func TestMatchesMultiIP(t *testing.T) {
	sel, err := Parse("10.0.0.1,10.0.0.3")
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	tests := []struct {
		peer netip.Addr
		want bool
	}{
		{netip.MustParseAddr("10.0.0.1"), true},  // In list
		{netip.MustParseAddr("10.0.0.2"), false}, // Not in list
		{netip.MustParseAddr("10.0.0.3"), true},  // In list
		{netip.MustParseAddr("10.0.0.4"), false}, // Not in list
	}

	for _, tt := range tests {
		got := sel.Matches(tt.peer)
		if got != tt.want {
			t.Errorf("Selector(%q).Matches(%v) = %v, want %v",
				"10.0.0.1,10.0.0.3", tt.peer, got, tt.want)
		}
	}
}

// TestStringMultiIP verifies String() for multi-IP selector.
//
// VALIDATES: Multi-IP selector serializes correctly.
// PREVENTS: Display/logging bugs.
func TestStringMultiIP(t *testing.T) {
	sel, err := Parse("10.0.0.1,10.0.0.2")
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	got := sel.String()
	if got != "10.0.0.1,10.0.0.2" {
		t.Errorf("String() = %q, want %q", got, "10.0.0.1,10.0.0.2")
	}
}

// TestMatches verifies peer matching logic.
//
// VALIDATES: Selector.Matches() works correctly.
// PREVENTS: Wrong peer selection.
func TestMatches(t *testing.T) {
	peers := []netip.Addr{
		netip.MustParseAddr("10.0.0.1"),
		netip.MustParseAddr("10.0.0.2"),
		netip.MustParseAddr("10.0.0.3"),
	}

	tests := []struct {
		selector string
		peer     netip.Addr
		want     bool
	}{
		// All selector
		{"*", peers[0], true},
		{"*", peers[1], true},
		{"*", peers[2], true},
		// Specific IP
		{"10.0.0.1", peers[0], true},
		{"10.0.0.1", peers[1], false},
		{"10.0.0.2", peers[1], true},
		// Exclude
		{"!10.0.0.1", peers[0], false},
		{"!10.0.0.1", peers[1], true},
		{"!10.0.0.1", peers[2], true},
	}

	for _, tt := range tests {
		sel, err := Parse(tt.selector)
		if err != nil {
			t.Fatalf("Parse(%q) error: %v", tt.selector, err)
		}
		got := sel.Matches(tt.peer)
		if got != tt.want {
			t.Errorf("Selector(%q).Matches(%v) = %v, want %v",
				tt.selector, tt.peer, got, tt.want)
		}
	}
}

// TestParseASN verifies "as<N>" selector parsing.
//
// VALIDATES: ASN selectors parse correctly.
// PREVENTS: ASN-based peer selection failing.
func TestParseASN(t *testing.T) {
	tests := []struct {
		input   string
		wantASN uint32
	}{
		{"as65000", 65000},
		{"AS65000", 65000},
		{"As1", 1},
		{"as4294967295", 4294967295},
	}
	for _, tt := range tests {
		sel, err := Parse(tt.input)
		if err != nil {
			t.Errorf("Parse(%q) error: %v", tt.input, err)
			continue
		}
		if sel.SelectorKind() != KindASN {
			t.Errorf("Parse(%q) kind = %v, want KindASN", tt.input, sel.SelectorKind())
		}
		if sel.ASNValue() != tt.wantASN {
			t.Errorf("Parse(%q).ASNValue() = %d, want %d", tt.input, sel.ASNValue(), tt.wantASN)
		}
	}
}

// TestParseGlob verifies glob pattern selector parsing.
//
// VALIDATES: Glob selectors parse correctly.
// PREVENTS: Pattern-based peer selection failing.
func TestParseGlob(t *testing.T) {
	tests := []string{
		"192.168.*.*",
		"10.*.0.1",
		"*.*.*.1",
	}
	for _, input := range tests {
		sel, err := Parse(input)
		if err != nil {
			t.Errorf("Parse(%q) error: %v", input, err)
			continue
		}
		if sel.SelectorKind() != KindGlob {
			t.Errorf("Parse(%q) kind = %v, want KindGlob", input, sel.SelectorKind())
		}
		if sel.globPattern() != input {
			t.Errorf("Parse(%q).GlobPattern() = %q", input, sel.globPattern())
		}
	}
}

// TestParseName verifies peer name selector parsing.
//
// VALIDATES: Name selectors parse correctly.
// PREVENTS: Name-based peer selection failing.
func TestParseName(t *testing.T) {
	tests := []string{
		"peer1",
		"my-router",
		"core_rr_01",
	}
	for _, input := range tests {
		sel, err := Parse(input)
		if err != nil {
			t.Errorf("Parse(%q) error: %v", input, err)
			continue
		}
		if sel.SelectorKind() != KindName {
			t.Errorf("Parse(%q) kind = %v, want KindName", input, sel.SelectorKind())
		}
		if sel.NameValue() != input {
			t.Errorf("Parse(%q).NameValue() = %q", input, sel.NameValue())
		}
	}
}

// TestParseInvalidNowName verifies strings that were previously rejected as
// "not an IP" are now parsed as peer names.
//
// VALIDATES: Parse accepts peer names that look like invalid IPs.
// PREVENTS: Regression on name support.
func TestParseInvalidNowName(t *testing.T) {
	sel, err := Parse("invalid")
	if err != nil {
		t.Fatalf("Parse(%q) error: %v", "invalid", err)
	}
	if sel.SelectorKind() != KindName {
		t.Errorf("Parse(%q) kind = %v, want KindName", "invalid", sel.SelectorKind())
	}
}

// TestStringRoundTrip verifies that Parse(sel.String()) == sel for all kinds.
//
// VALIDATES: String representation round-trips through Parse.
// PREVENTS: Serialization bugs at RPC boundaries.
func TestStringRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		sel  *Selector
		want string
	}{
		{"all", All(), "*"},
		{"addr", Addr(netip.MustParseAddr("10.0.0.1")), "10.0.0.1"},
		{"exclude-addr", ExcludeAddr(netip.MustParseAddr("10.0.0.1")), "!10.0.0.1"},
		{"exclude-name", excludeName("upstream"), "!upstream"},
		{"multi", multiAddr([]netip.Addr{
			netip.MustParseAddr("10.0.0.1"),
			netip.MustParseAddr("10.0.0.2"),
		}), "10.0.0.1,10.0.0.2"},
		{"name", PeerName("peer1"), "peer1"},
		{"asn", ASN(65000), "as65000"},
		{"glob", Glob("192.168.*.*"), "192.168.*.*"},
	}

	for _, tt := range tests {
		got := tt.sel.String()
		if got != tt.want {
			t.Errorf("%s: String() = %q, want %q", tt.name, got, tt.want)
		}
		reparsed, err := Parse(got)
		if err != nil {
			t.Errorf("%s: Parse(%q) error: %v", tt.name, got, err)
			continue
		}
		if reparsed.SelectorKind() != tt.sel.SelectorKind() {
			t.Errorf("%s: round-trip kind = %v, want %v", tt.name, reparsed.SelectorKind(), tt.sel.SelectorKind())
		}
	}
}

// TestConstructorMatchesEquivalence verifies constructors produce the same
// matching behavior as Parse.
//
// VALIDATES: Constructors and Parse are interchangeable.
// PREVENTS: Constructor/Parse divergence.
func TestConstructorMatchesEquivalence(t *testing.T) {
	addr := netip.MustParseAddr("10.0.0.1")
	other := netip.MustParseAddr("10.0.0.2")

	pairs := []struct {
		name string
		a    *Selector
		b    *Selector
	}{
		{"all", All(), must(Parse("*"))},
		{"addr", Addr(addr), must(Parse("10.0.0.1"))},
		{"exclude", ExcludeAddr(addr), must(Parse("!10.0.0.1"))},
	}

	for _, p := range pairs {
		for _, peer := range []netip.Addr{addr, other} {
			a := p.a.Matches(peer)
			b := p.b.Matches(peer)
			if a != b {
				t.Errorf("%s: constructor.Matches(%v) = %v, Parse.Matches(%v) = %v",
					p.name, peer, a, peer, b)
			}
		}
	}
}

// TestNameASNMatchesReturnsFalse verifies that Matches returns false
// for kinds that require more than an IP address.
//
// VALIDATES: Name/ASN selectors don't accidentally match by IP.
// PREVENTS: False positive peer selection.
func TestNameASNMatchesReturnsFalse(t *testing.T) {
	addr := netip.MustParseAddr("10.0.0.1")
	sels := []*Selector{
		PeerName("peer1"),
		ASN(65000),
	}
	for _, sel := range sels {
		if sel.Matches(addr) {
			t.Errorf("%v.Matches(%v) = true, want false", sel, addr)
		}
	}
}

// TestGlobMatches verifies that Matches handles glob patterns correctly,
// including exclude patterns.
//
// VALIDATES: Glob selectors match by IP octet pattern.
// PREVENTS: Glob silently returning no results.
func TestGlobMatches(t *testing.T) {
	tests := []struct {
		selector string
		addr     string
		want     bool
	}{
		{"10.*.*.*", "10.0.0.1", true},
		{"10.*.*.*", "192.168.0.1", false},
		{"192.168.1.*", "192.168.1.55", true},
		{"192.168.1.*", "192.168.2.55", false},
		{"*", "10.0.0.1", true},
		{"!10.*.*.*", "10.0.0.1", false},
		{"!10.*.*.*", "192.168.0.1", true},
		{"!192.168.1.*", "192.168.1.55", false},
	}
	for _, tt := range tests {
		sel, err := Parse(tt.selector)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tt.selector, err)
		}
		addr := netip.MustParseAddr(tt.addr)
		if got := sel.Matches(addr); got != tt.want {
			t.Errorf("Parse(%q).Matches(%s) = %v, want %v", tt.selector, tt.addr, got, tt.want)
		}
	}
}

// TestMatchesPeerKeyGlob verifies that MatchesPeerKey handles glob patterns.
//
// VALIDATES: MatchesPeerKey delegates glob matching correctly.
// PREVENTS: Glob returning false for all keys in MatchesPeerKey.
func TestMatchesPeerKeyGlob(t *testing.T) {
	tests := []struct {
		selector string
		peerKey  string
		want     bool
	}{
		{"10.*.*.*", "10.0.0.1", true},
		{"10.*.*.*", "192.168.0.1", false},
		{"!10.*.*.*", "10.0.0.1", false},
		{"!10.*.*.*", "192.168.0.1", true},
		{"10.*.*.*", "router1:peer1", false},
	}
	for _, tt := range tests {
		sel, err := Parse(tt.selector)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tt.selector, err)
		}
		if got := sel.MatchesPeerKey(tt.peerKey); got != tt.want {
			t.Errorf("Parse(%q).MatchesPeerKey(%q) = %v, want %v", tt.selector, tt.peerKey, got, tt.want)
		}
	}
}

// TestMatchesPeerKeyExcludeNonIP verifies that an IP-exclude selector
// correctly includes non-IP peer keys (e.g. BMP "router1:peer1").
//
// VALIDATES: MatchesPeerKey with exclude + non-IP peer returns true.
// PREVENTS: Regression where non-IP peers were wrongly excluded by IP selectors.
func TestMatchesPeerKeyExcludeNonIP(t *testing.T) {
	sel := ExcludeAddr(netip.MustParseAddr("10.0.0.1"))

	tests := []struct {
		peerKey string
		want    bool
	}{
		{"10.0.0.1", false},         // excluded IP
		{"10.0.0.2", true},          // different IP
		{"router1:peer1", true},     // non-IP key, not excluded
		{"bmp-collector:rr1", true}, // non-IP key, not excluded
	}

	for _, tt := range tests {
		got := sel.MatchesPeerKey(tt.peerKey)
		if got != tt.want {
			t.Errorf("ExcludeAddr(10.0.0.1).MatchesPeerKey(%q) = %v, want %v",
				tt.peerKey, got, tt.want)
		}
	}
}

// TestMatchesPeerKeyNameExclude verifies that name-exclude works on both
// IP and non-IP peer keys.
//
// VALIDATES: MatchesPeerKey with !name excludes named peer, includes others.
// PREVENTS: Name exclusion breaking for IP-keyed peers.
func TestMatchesPeerKeyNameExclude(t *testing.T) {
	sel := must(Parse("!upstream"))

	tests := []struct {
		peerKey string
		want    bool
	}{
		{"upstream", false},  // excluded name
		{"downstream", true}, // different name
		{"10.0.0.1", true},   // IP key, not the excluded name
	}

	for _, tt := range tests {
		got := sel.MatchesPeerKey(tt.peerKey)
		if got != tt.want {
			t.Errorf("Parse(\"!upstream\").MatchesPeerKey(%q) = %v, want %v",
				tt.peerKey, got, tt.want)
		}
	}
}

// TestParseDefaultMalformedMultiIP verifies that malformed multi-IP input
// falls back to PeerName (fail-closed) instead of All (fail-open).
//
// VALIDATES: ParseDefault on malformed input doesn't match everything.
// PREVENTS: Regression where parse errors caused match-all.
func TestParseDefaultMalformedMultiIP(t *testing.T) {
	sel := ParseDefault("10.0.0.1,,10.0.0.2")
	if sel.SelectorKind() != KindName {
		t.Errorf("ParseDefault malformed multi-IP: kind = %v, want KindName", sel.SelectorKind())
	}
	if sel.MatchesPeerKey("10.0.0.1") {
		t.Error("malformed multi-IP should not match any peer")
	}
}

// TestParseExclamationName verifies that "!<name>" is a valid exclude-by-name
// selector, not an error. A peer literally named "!router1" cannot be expressed
// in the string syntax (the "!" is always parsed as exclude prefix).
//
// VALIDATES: AC-7 -- "!" prefix is always exclusion, never part of a name.
// PREVENTS: Confusion between exclude syntax and peer names containing "!".
func TestParseExclamationName(t *testing.T) {
	sel, err := Parse("!router1")
	if err != nil {
		t.Fatalf("Parse(\"!router1\") error: %v", err)
	}
	if sel.SelectorKind() != KindName {
		t.Errorf("Parse(\"!router1\") kind = %v, want KindName", sel.SelectorKind())
	}
	if !sel.IsExclude() {
		t.Error("Parse(\"!router1\") should have exclude flag set")
	}
	if sel.NameValue() != "router1" {
		t.Errorf("Parse(\"!router1\").NameValue() = %q, want \"router1\"", sel.NameValue())
	}
	if sel.String() != "!router1" {
		t.Errorf("String() = %q, want \"!router1\"", sel.String())
	}
}

// TestParseDefaultEmpty verifies ParseDefault("") returns KindAll.
//
// VALIDATES: AC-8 -- empty string defaults to all peers.
// PREVENTS: Empty selector causing errors or matching nothing.
func TestParseDefaultEmpty(t *testing.T) {
	sel := ParseDefault("")
	if sel.SelectorKind() != KindAll {
		t.Errorf("ParseDefault(\"\") kind = %v, want KindAll", sel.SelectorKind())
	}
}

// TestParseDefaultStar verifies ParseDefault("*") returns KindAll.
//
// VALIDATES: AC-8 -- star defaults to all peers.
// PREVENTS: Wildcard handling inconsistency.
func TestParseDefaultStar(t *testing.T) {
	sel := ParseDefault("*")
	if sel.SelectorKind() != KindAll {
		t.Errorf("ParseDefault(\"*\") kind = %v, want KindAll", sel.SelectorKind())
	}
}

// TestKindZeroIsInvalid verifies the zero Kind is distinct from all named kinds.
//
// VALIDATES: iota+1 offset keeps zero-value Kind invalid.
// PREVENTS: Zero-value Selector accidentally matching as KindAll.
func TestKindZeroIsInvalid(t *testing.T) {
	var zero Kind
	if zero == KindAll {
		t.Error("Kind(0) must not equal KindAll")
	}
	if zero == KindAddr {
		t.Error("Kind(0) must not equal KindAddr")
	}
	var sel Selector
	if sel.Matches(netip.MustParseAddr("192.0.2.1")) {
		t.Error("zero Selector must not match a peer address")
	}
	if sel.MatchesPeerKey("192.0.2.1") {
		t.Error("zero Selector must not match a peer key")
	}
}

// TestKindString verifies Kind.String() for valid and out-of-range kinds.
//
// VALIDATES: String() returns correct names and "unknown" for out-of-range.
// PREVENTS: Wrong kind names in logs, panic on invalid kind.
func TestKindString(t *testing.T) {
	tests := []struct {
		kind Kind
		want string
	}{
		{KindAll, "all"},
		{KindAddr, "addr"},
		{KindAddrs, "addrs"},
		{KindName, "name"},
		{KindASN, "asn"},
		{KindGlob, "glob"},
		{Kind(255), "unknown"},
	}
	for _, tt := range tests {
		got := tt.kind.String()
		if got != tt.want {
			t.Errorf("Kind(%d).String() = %q, want %q", tt.kind, got, tt.want)
		}
	}
}

// TestMultiAddrIPSetThreshold verifies ipSet is built for >16 IPs.
//
// VALIDATES: Large IP lists use O(1) set lookup.
// PREVENTS: O(N) scan on large peer lists.
func TestMultiAddrIPSetThreshold(t *testing.T) {
	ips := make([]netip.Addr, 20)
	for i := range ips {
		ips[i] = netip.AddrFrom4([4]byte{10, 0, 0, byte(i + 1)})
	}
	sel := multiAddr(ips)
	if sel.ipSet == nil {
		t.Fatal("ipSet should be non-nil for >16 IPs")
	}
	if !sel.Matches(ips[0]) {
		t.Error("should match first IP via ipSet")
	}
	if !sel.Matches(ips[19]) {
		t.Error("should match last IP via ipSet")
	}
	if sel.Matches(netip.MustParseAddr("10.0.0.99")) {
		t.Error("should not match absent IP")
	}
}

// TestMultiAddrBelowThreshold verifies ipSet is nil for <=16 IPs.
//
// VALIDATES: Small IP lists use slice scan, no map overhead.
// PREVENTS: Unnecessary allocation for small lists.
func TestMultiAddrBelowThreshold(t *testing.T) {
	ips := make([]netip.Addr, 16)
	for i := range ips {
		ips[i] = netip.AddrFrom4([4]byte{10, 0, 0, byte(i + 1)})
	}
	sel := multiAddr(ips)
	if sel.ipSet != nil {
		t.Error("ipSet should be nil for <=16 IPs")
	}
	if !sel.Matches(ips[0]) {
		t.Error("should match first IP via slice")
	}
}

// TestMatchesPeerKeyAllBranches exercises every MatchesPeerKey branch.
//
// VALIDATES: All selector kinds handle IP and non-IP peer keys correctly.
// PREVENTS: Missing branch coverage in MatchesPeerKey switch.
func TestMatchesPeerKeyAllBranches(t *testing.T) {
	tests := []struct {
		name    string
		sel     *Selector
		peerKey string
		want    bool
	}{
		{"all-ip", All(), "10.0.0.1", true},
		{"all-name", All(), "router1", true},
		{"name-match", PeerName("router1"), "router1", true},
		{"name-no-match", PeerName("router1"), "router2", false},
		{"addr-ip-match", Addr(netip.MustParseAddr("10.0.0.1")), "10.0.0.1", true},
		{"addr-ip-no-match", Addr(netip.MustParseAddr("10.0.0.1")), "10.0.0.2", false},
		{"addr-nonip-string-match", Addr(netip.MustParseAddr("10.0.0.1")), "10.0.0.1", true},
		{"addr-nonip-no-match", Addr(netip.MustParseAddr("10.0.0.1")), "router1", false},
		{"addrs-ip-match", multiAddr([]netip.Addr{netip.MustParseAddr("10.0.0.1")}), "10.0.0.1", true},
		{"addrs-nonip", multiAddr([]netip.Addr{netip.MustParseAddr("10.0.0.1")}), "router1", false},
		{"asn-returns-false", ASN(65000), "10.0.0.1", false},
		{"glob-returns-false", Glob("10.*"), "10.0.0.1", false},
	}
	for _, tt := range tests {
		got := tt.sel.MatchesPeerKey(tt.peerKey)
		if got != tt.want {
			t.Errorf("%s: MatchesPeerKey(%q) = %v, want %v", tt.name, tt.peerKey, got, tt.want)
		}
	}
}

// TestMatchesPeerKeyAddrNonIPExclude verifies addr-exclude with a non-IP key
// falls back to string comparison and correctly negates.
//
// VALIDATES: Non-IP peer keys compared by string with IP.String().
// PREVENTS: Non-IP keys always matching or never matching exclude selectors.
func TestMatchesPeerKeyAddrNonIPExclude(t *testing.T) {
	sel := ExcludeAddr(netip.MustParseAddr("10.0.0.1"))
	if sel.MatchesPeerKey("10.0.0.1") {
		t.Error("excluded IP string should not match")
	}
	if !sel.MatchesPeerKey("router1") {
		t.Error("non-matching name should be included")
	}
}

// TestParseASNRejection verifies ParseASNSelector rejects non-ASN strings.
//
// VALIDATES: Only "as<digits>" (case-insensitive) parses as ASN.
// PREVENTS: Random strings parsing as ASN selectors.
func TestParseASNRejection(t *testing.T) {
	rejects := []string{
		"a",     // too short
		"as",    // no number
		"AS",    // no number
		"bs100", // wrong first char
		"ab100", // wrong second char
		"aS",    // no number
		"as-1",  // not a number
		// `as1.5` used to be here as "not an integer". It names AS 65541 now:
		// ParseASNSelector reads RFC 5396 dotted spellings, so the
		// rejection moved to tokens that still name no AS number.
		"as1.99999", // low field over 16 bits
		"as65536.0", // high field over 16 bits
		"as1.2.3",   // three fields
		"asXYZ",     // not a number
	}
	for _, s := range rejects {
		sel, err := Parse(s)
		if err != nil {
			t.Errorf("Parse(%q) error: %v (should parse as name, not error)", s, err)
			continue
		}
		if sel.SelectorKind() == KindASN {
			t.Errorf("Parse(%q) should not be KindASN", s)
		}
	}
}

// TestParseDefaultExclude verifies ParseDefault with "!" prefix parses as exclude.
//
// VALIDATES: ParseDefault doesn't short-circuit on strings <= "*".
// PREVENTS: Exclude selectors accidentally returning All().
func TestParseDefaultExclude(t *testing.T) {
	sel := ParseDefault("!10.0.0.1")
	if sel.SelectorKind() == KindAll {
		t.Error("ParseDefault(\"!10.0.0.1\") should not return KindAll")
	}
	if !sel.IsExclude() {
		t.Error("ParseDefault(\"!10.0.0.1\") should have exclude flag")
	}
}

// TestStringDefaultCase preserves zero-selector rendering and checks that a
// corrupted private discriminant cannot masquerade as an ordinary selector.
func TestStringDefaultCase(t *testing.T) {
	sel := &Selector{}
	if got := sel.String(); got != "<invalid>" {
		t.Errorf("String() for zero kind = %q, want %q", got, "<invalid>")
	}
	defer func() {
		if got := recover(); got != "BUG: selector: invalid kind" {
			t.Errorf("String() panic = %v, want invalid-kind assertion", got)
		}
	}()
	sel.kind = Kind(255)
	_ = sel.String()
}

// TestParseMultiIPEmptyPart verifies empty parts in comma-separated lists are rejected.
//
// VALIDATES: ",," or trailing "," returns error.
// PREVENTS: Silent acceptance of malformed IP lists.
func TestParseMultiIPEmptyPart(t *testing.T) {
	_, err := Parse("10.0.0.1,,10.0.0.2")
	if err == nil {
		t.Error("expected error for empty part in IP list")
	}
}

func must(sel *Selector, err error) *Selector {
	if err != nil {
		panic(err)
	}
	return sel
}

// TestGlobMatchesFieldByField verifies the glob walk compares four
// dot-separated fields in place, as splitting the texts on dots did, and
// allocates nothing.
//
// VALIDATES: a field of "*" matches any field, any other field only the same
// octets, a text with another number of fields matches nothing, and a pattern
// with no dot compares the whole text.
// PREVENTS: a prefix taken for a field ("1.2.3.4" matching "1.2.3.45"), a
// short pattern matching a longer address, and a per-event allocation when a
// monitor stream matches every event's peer against a glob.
func TestGlobMatchesFieldByField(t *testing.T) {
	tests := []struct {
		pattern string
		addr    string
		want    bool
	}{
		{"1.2.3.4", "1.2.3.4", true},
		{"1.2.3.4", "1.2.3.45", false},
		{"1.2.3.45", "1.2.3.4", false},
		{"10.*.*", "10.0.0.1", false},
		{"10.*.*.*.*", "10.0.0.1", false},
		{"*.*.*.1", "192.0.2.1", true},
		{"*.*.*.1", "192.0.2.10", false},
		{"2001:db8::*", "2001:db8::1", false},
	}
	for _, tt := range tests {
		sel := Glob(tt.pattern)
		addr := netip.MustParseAddr(tt.addr)
		if got := sel.Matches(addr); got != tt.want {
			t.Errorf("Glob(%q).Matches(%s) = %v, want %v", tt.pattern, tt.addr, got, tt.want)
		}
		if got := sel.MatchesPeerKey(tt.addr); got != tt.want {
			t.Errorf("Glob(%q).MatchesPeerKey(%q) = %v, want %v", tt.pattern, tt.addr, got, tt.want)
		}
		allocs := testing.AllocsPerRun(100, func() { sel.Matches(addr) })
		if allocs != 0 {
			t.Errorf("Glob(%q).Matches(%s) allocates %v times", tt.pattern, tt.addr, allocs)
		}
	}
}

// TestMatchesPeerName proves the one name comparison every view that selects a
// peer by its name shares (the RIB and the Adj-RIB-In) compares the name
// exactly, case included, and that a peer with no name is named by no
// selector.
//
// VALIDATES: MatchesPeerName over a name selector and its `!` exclusion, for a
// peer named the same, named in another case, named otherwise and unnamed;
// MatchesPeerKey answers a name key alike.
// PREVENTS: one `| limit peer edge-A` selecting `edge-a` in one view and not
// in another, when the config holds `edge-A` and `edge-a` as two peers.
func TestMatchesPeerName(t *testing.T) {
	named := must(Parse("edge-A"))
	excluded := must(Parse("!edge-A"))
	tests := []struct {
		label        string
		name         string
		known        bool
		wantNamed    bool
		wantExcluded bool
	}{
		{"same name", "edge-A", true, true, false},
		{"another case", "edge-a", true, false, true},
		{"another name", "edge-b", true, false, true},
		{"no name", "", false, false, true},
	}
	for _, tt := range tests {
		if got := named.MatchesPeerName(tt.name, tt.known); got != tt.wantNamed {
			t.Errorf("%s: edge-A selects %q (known %v) = %v, want %v", tt.label, tt.name, tt.known, got, tt.wantNamed)
		}
		if got := excluded.MatchesPeerName(tt.name, tt.known); got != tt.wantExcluded {
			t.Errorf("%s: !edge-A selects %q (known %v) = %v, want %v", tt.label, tt.name, tt.known, got, tt.wantExcluded)
		}
		if !tt.known {
			continue
		}
		if got := named.MatchesPeerKey(tt.name); got != tt.wantNamed {
			t.Errorf("%s: edge-A MatchesPeerKey(%q) = %v, want %v", tt.label, tt.name, got, tt.wantNamed)
		}
	}
}

// TestMatchesPeerNameRefusesAnotherKind proves MatchesPeerName is reached only
// through a dispatch on the name kind: a caller that hands it an address
// selector is a Ze defect, and it panics rather than answer.
//
// VALIDATES: the BUG panic of MatchesPeerName on a non-name selector.
// PREVENTS: an address selector answered as a name, selecting no peer.
func TestMatchesPeerNameRefusesAnotherKind(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("MatchesPeerName on an address selector did not panic")
		}
	}()
	Addr(netip.MustParseAddr("192.0.2.1")).MatchesPeerName("edge-A", true)
}

// TestParsePeerName verifies ParsePeerName accepts configured peer names and
// their exclusions while refusing addresses, ports, CIDRs, globs, lists,
// whitespace, control characters, and oversized names.
//
// VALIDATES: ParsePeerName keeps literal names (including as65001, AS1.10, and
// ipv4/unicast) and enforces length, character, CIDR, and non-name exclusions.
// PREVENTS: addresses, prefixes, whitespace, control characters, or huge comma
// inputs passing peer-name validation or driving unbounded allocations.
func TestParsePeerName(t *testing.T) {
	exactMax := strings.Repeat("a", PeerNameLenMax)
	accepts := []struct {
		input       string
		wantName    string
		wantExclude bool
		wantString  string
	}{
		{"edge1", "edge1", false, "edge1"},
		{"!edge1", "edge1", true, "!edge1"},
		{"as65001", "as65001", false, "as65001"},
		{"!as65001", "as65001", true, "!as65001"},
		{"AS1.10", "AS1.10", false, "AS1.10"},
		{"ipv4/unicast", "ipv4/unicast", false, "ipv4/unicast"},
		{exactMax, exactMax, false, exactMax},
		{"!" + exactMax, exactMax, true, "!" + exactMax},
	}
	for _, tc := range accepts {
		sel, err := ParsePeerName(tc.input)
		if err != nil {
			t.Errorf("ParsePeerName(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if sel.SelectorKind() != KindName {
			t.Errorf("ParsePeerName(%q) kind = %v, want KindName", tc.input, sel.SelectorKind())
		}
		if sel.NameValue() != tc.wantName {
			t.Errorf("ParsePeerName(%q).NameValue() = %q, want %q", tc.input, sel.NameValue(), tc.wantName)
		}
		if sel.IsExclude() != tc.wantExclude {
			t.Errorf("ParsePeerName(%q).IsExclude() = %v, want %v", tc.input, sel.IsExclude(), tc.wantExclude)
		}
		if sel.String() != tc.wantString {
			t.Errorf("ParsePeerName(%q).String() = %q, want %q", tc.input, sel.String(), tc.wantString)
		}
	}

	refuses := []string{
		"",
		"   ",
		strings.Repeat("a", PeerNameLenMax+1),
		"!" + strings.Repeat("a", PeerNameLenMax+1),
		"two words",
		"!two words",
		"ctl\x01char",
		"!foo\nbar",
		"192.0.2.0/24",
		"!192.0.2.0/24",
		"2001:db8::/32",
		"!2001:db8::/32",
		"192.0.2.1",
		"!192.0.2.1",
		"2001:db8::1",
		"192.0.2.1:179",
		"!192.0.2.1:179",
		"*",
		"!*",
		"!",
		"192.0.2.*",
		"192.0.2.1,192.0.2.2",
		strings.Repeat("a,", 10000),
	}
	for _, input := range refuses {
		sel, err := ParsePeerName(input)
		if err == nil {
			t.Errorf("ParsePeerName(%q) accepted as %v (%q), want error", input, sel.SelectorKind(), sel.String())
		}
	}
}

// TestParsePeerIP verifies ParsePeerIP accepts remote IP addresses, lists,
// valid IPv4 globs, and wildcard while refusing host:port values, prefixes,
// names, ASN selectors, and malformed globs, without changing Parse for
// host:port inputs.
//
// VALIDATES: ParsePeerIP handles whitespace consistently across addresses,
// exclusions, globs, and lists, rejects AddrPort values, and preserves Parse.
// PREVENTS: whitespace around an IP or after `!` failing inconsistently, or a
// port silently broadening peer-ip selection to every session on that address.
func TestParsePeerIP(t *testing.T) {
	accepts := []struct {
		input       string
		wantKind    Kind
		wantExclude bool
		wantString  string
	}{
		{"192.0.2.1", KindAddr, false, "192.0.2.1"},
		{"2001:db8::1", KindAddr, false, "2001:db8::1"},
		{"2001:DB8::1", KindAddr, false, "2001:db8::1"},
		{"fe80::1%eth0", KindAddr, false, "fe80::1%eth0"},
		{" 192.0.2.1 ", KindAddr, false, "192.0.2.1"},
		{"! 192.0.2.1", KindAddr, true, "!192.0.2.1"},
		{"!192.0.2.1", KindAddr, true, "!192.0.2.1"},
		{"192.0.2.*", KindGlob, false, "192.0.2.*"},
		{"!192.0.2.*", KindGlob, true, "!192.0.2.*"},
		{"192.0.2.1, 192.0.2.2", KindAddrs, false, "192.0.2.1,192.0.2.2"},
		{"*", KindAll, false, "*"},
	}
	for _, tc := range accepts {
		sel, err := ParsePeerIP(tc.input)
		if err != nil {
			t.Errorf("ParsePeerIP(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if sel.SelectorKind() != tc.wantKind {
			t.Errorf("ParsePeerIP(%q) kind = %v, want %v", tc.input, sel.SelectorKind(), tc.wantKind)
		}
		if sel.IsExclude() != tc.wantExclude {
			t.Errorf("ParsePeerIP(%q).IsExclude() = %v, want %v", tc.input, sel.IsExclude(), tc.wantExclude)
		}
		if sel.String() != tc.wantString {
			t.Errorf("ParsePeerIP(%q).String() = %q, want %q", tc.input, sel.String(), tc.wantString)
		}
	}

	refuses := []string{
		"",
		"  ",
		"192.0.2.1:179",
		"!192.0.2.1:179",
		"[2001:db8::1]:179",
		"192.0.2.0/24",
		"edge1",
		"as65001",
		"192.0.*.300",
		"010.0.0.*",
		"2001:db8::*",
		"10.*.*",
		"!*",
		"! *",
		"!",
		"!192.0.2.1,192.0.2.2",
		"fe80::1%eth0 bar",
		"fe80::1%eth0|raw",
		"fe80::1%eth0\"x",
		"fe80::1%eth0'x",
		"fe80::1%eth0\nx",
		"fe80::1%eth0\x00",
		"fe80::1%" + strings.Repeat("a", ipZoneLenMax+1),
		"192.0.2.1,fe80::1%a b",
	}
	for _, input := range refuses {
		sel, err := ParsePeerIP(input)
		if err == nil {
			t.Errorf("ParsePeerIP(%q) accepted as %v (%q), want error", input, sel.SelectorKind(), sel.String())
		}
	}

	if _, err := Parse("! *"); !errors.Is(err, errInvalidSelectorCannotExcludeAllPeers) {
		t.Errorf("Parse(\"! *\") err = %v, want errInvalidSelectorCannotExcludeAllPeers", err)
	}

	// Parse keeps host:port support unchanged for callers outside peer-ip.
	apSel, err := Parse("192.0.2.1:179")
	if err != nil {
		t.Fatalf("Parse(192.0.2.1:179) unexpected error: %v", err)
	}
	if apSel.SelectorKind() != KindAddr {
		t.Errorf("Parse(192.0.2.1:179) kind = %v, want KindAddr", apSel.SelectorKind())
	}
	if apSel.IP() != netip.MustParseAddr("192.0.2.1") {
		t.Errorf("Parse(192.0.2.1:179).IP() = %v, want 192.0.2.1", apSel.IP())
	}
}

// TestValidIPv4Glob verifies validIPv4Glob accepts only four-octet IPv4
// patterns with whole octets replaced by `*`.
//
// VALIDATES: validIPv4Glob accepts well-formed IPv4 octet globs and rejects
// out-of-range octets, leading zeros, partial octet wildcards, IPv6 globs, and
// wrong octet counts.
// PREVENTS: malformed glob patterns passing `| limit ip` validation and
// matching no peer silently.
func TestValidIPv4Glob(t *testing.T) {
	tests := []struct {
		pattern string
		want    bool
	}{
		{"192.0.2.*", true},
		{"*.*.*.*", true},
		{"10.*.0.1", true},
		{"255.255.255.*", true},
		{"192.0.*.300", false},
		{"010.0.0.*", false},
		{"2001:db8::*", false},
		{"10.*.*", false},
		{"10.*.*.*.*", false},
		{"192.0.2.1*", false},
		{"192.0.2.-1", false},
		{"*", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := validIPv4Glob(tc.pattern); got != tc.want {
			t.Errorf("validIPv4Glob(%q) = %v, want %v", tc.pattern, got, tc.want)
		}
	}
}

// TestParseMultiIPBoundedOnMalformedHugeInput verifies huge malformed comma
// inputs fail immediately without pre-sizing slices to the raw comma count, and
// that valid lists are bounded by multiIPMax.
//
// VALIDATES: streaming comma parsing keeps allocations bounded on 1 MB
// malformed inputs, ParsePeerName allocates zero on huge comma lists, and
// parseMultiIP enforces multiIPMax.
// PREVENTS: a large comma-separated input triggering multi-megabyte slice
// allocations before the first element is even validated.
func TestParseMultiIPBoundedOnMalformedHugeInput(t *testing.T) {
	hugeCommas := strings.Repeat(",", 1<<20)
	if _, err := ParsePeerIP(hugeCommas); !errors.Is(err, errInvalidSelectorEmptyIpInList) {
		t.Fatalf("ParsePeerIP(1MB commas) err = %v, want errInvalidSelectorEmptyIpInList", err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, err := ParsePeerIP(hugeCommas)
		if err == nil {
			t.Fatal("expected error")
		}
	}); allocs != 0 {
		t.Errorf("ParsePeerIP(1MB commas) allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, err := ParsePeerName(hugeCommas)
		if err == nil {
			t.Fatal("expected error")
		}
	}); allocs != 0 {
		t.Errorf("ParsePeerName(1MB commas) allocs = %v, want 0", allocs)
	}

	hugeBad := strings.Repeat("bad,", 250000)
	if _, err := ParsePeerIP(hugeBad); err == nil {
		t.Fatal("ParsePeerIP(1MB bad list) expected error")
	}
	if allocs := testing.AllocsPerRun(10, func() {
		_, err := ParsePeerIP(hugeBad)
		if err == nil {
			t.Fatal("expected error")
		}
	}); allocs > 10 {
		t.Errorf("ParsePeerIP(1MB bad list) allocs = %v, want <= 10 (fail on element 0)", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, err := ParsePeerName(hugeBad)
		if err == nil {
			t.Fatal("expected error")
		}
	}); allocs != 0 {
		t.Errorf("ParsePeerName(1MB bad list) allocs = %v, want 0", allocs)
	}

	hugeElem := strings.Repeat("a", 1<<20) + ",192.0.2.1"
	if _, err := ParsePeerIP(hugeElem); !errors.Is(err, errInvalidSelectorInvalidIPInList) {
		t.Fatalf("ParsePeerIP(1MB bad element) err = %v, want errInvalidSelectorInvalidIPInList", err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, err := ParsePeerIP(hugeElem)
		if err == nil {
			t.Fatal("expected error")
		}
	}); allocs != 0 {
		t.Errorf("ParsePeerIP(1MB bad element) allocs = %v, want 0", allocs)
	}

	atLimit := strings.TrimSuffix(strings.Repeat("192.0.2.1,", multiIPMax), ",")
	sel, err := ParsePeerIP(atLimit)
	if err != nil {
		t.Fatalf("ParsePeerIP(%d IPs) unexpected error: %v", multiIPMax, err)
	}
	if len(sel.IPs()) != multiIPMax {
		t.Errorf("ParsePeerIP(%d IPs) len = %d, want %d", multiIPMax, len(sel.IPs()), multiIPMax)
	}

	overLimit := atLimit + ",192.0.2.2"
	if _, err := ParsePeerIP(overLimit); !errors.Is(err, errInvalidSelectorTooManyIPs) {
		t.Errorf("ParsePeerIP(%d IPs) err = %v, want errInvalidSelectorTooManyIPs", multiIPMax+1, err)
	}
}
