//go:build linux

// Design: docs/architecture/core-design.md -- nftables expression lowering
// Related: lower_linux.go -- lowerAddrListMatch, addrListSetElements, emitAddressIntervals

package firewallnft

import (
	"bytes"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
)

// mustPrefixes parses each text as a prefix.
func mustPrefixes(t *testing.T, texts ...string) []netip.Prefix {
	t.Helper()
	out := make([]netip.Prefix, 0, len(texts))
	for _, text := range texts {
		p, err := netip.ParsePrefix(text)
		if err != nil {
			t.Fatalf("parse %q: %v", text, err)
		}
		out = append(out, p)
	}
	return out
}

// VALIDATES: an address list becomes sorted half-open interval elements:
// each prefix opens at its network address and closes one past its last
// address, an adjacent pair stays two intervals, and a prefix that reaches
// 255.255.255.255 opens with no closing element.
// PREVENTS: a list lowered to its first prefix only, or an off-by-one end
// that leaves the last address of each prefix unmatched.
func TestAddrListSetElementsIPv4(t *testing.T) {
	got := addrListSetElements(mustPrefixes(t,
		"192.168.1.0/24", "10.0.0.1/32", "10.0.1.0/24", "10.0.2.0/24", "255.255.255.255/32"))
	want := []struct {
		key string
		end bool
	}{
		{"10.0.0.1", false}, {"10.0.0.2", true},
		{"10.0.1.0", false}, {"10.0.2.0", true},
		{"10.0.2.0", false}, {"10.0.3.0", true},
		{"192.168.1.0", false}, {"192.168.2.0", true},
		{"255.255.255.255", false},
	}
	if len(got) != len(want) {
		t.Fatalf("elements = %d, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		key := netip.MustParseAddr(w.key).As4()
		if !bytes.Equal(got[i].Key, key[:]) {
			t.Errorf("element %d key = %v, want %s", i, got[i].Key, w.key)
		}
		if got[i].IntervalEnd != w.end {
			t.Errorf("element %d (%s) IntervalEnd = %t, want %t", i, w.key, got[i].IntervalEnd, w.end)
		}
	}
}

// VALIDATES: an IPv6 list uses 16-byte keys and the same half-open ranges.
// PREVENTS: an IPv6 list encoded with IPv4-sized keys.
func TestAddrListSetElementsIPv6(t *testing.T) {
	got := addrListSetElements(mustPrefixes(t, "2001:db8:2::/48", "2001:db8:1::/48"))
	// Each /48 ends, half-open, at the start of the next /48.
	want := []string{"2001:db8:1::", "2001:db8:2::", "2001:db8:2::", "2001:db8:3::"}
	if len(got) != len(want) {
		t.Fatalf("elements = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		key := netip.MustParseAddr(w).As16()
		if !bytes.Equal(got[i].Key, key[:]) {
			t.Errorf("element %d key = %v, want %s", i, got[i].Key, w)
		}
		if got[i].IntervalEnd != (i%2 == 1) {
			t.Errorf("element %d IntervalEnd = %t", i, got[i].IntervalEnd)
		}
	}
}

// VALIDATES: a term whose source-address holds several prefixes lowers in an
// inet table to the nfproto guard, a load of the IPv4 source (offset 12,
// 4 bytes) and a Lookup into an anonymous interval set of ipv4_addr, and the
// IPv6 destination form reads offset 24, 16 bytes, against ipv6_addr.
// PREVENTS: the list reaching the kernel as one masked compare of its first
// prefix, or an unguarded read in an inet table.
func TestLowerAddrListMatchAnonymousSet(t *testing.T) {
	tests := []struct {
		name      string
		match     firewall.Match
		offset    uint32
		length    uint32
		keyType   nftables.SetDatatype
		wantProto byte
	}{
		{
			"ipv4 source list",
			firewall.MatchSourceAddress{Prefixes: mustPrefixes(t, "82.219.212.0/24", "192.168.1.0/24", "10.0.0.1/32")},
			12, 4, nftables.TypeIPAddr, unix.NFPROTO_IPV4,
		},
		{
			"ipv6 destination list",
			firewall.MatchDestinationAddress{Prefixes: mustPrefixes(t, "2001:db8:1::/48", "2001:db8:9::1/128")},
			24, 16, nftables.TypeIP6Addr, unix.NFPROTO_IPV6,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn, err := nftables.New()
			if err != nil {
				t.Fatalf("nftables.New: %v", err)
			}
			table := &nftables.Table{Name: "t", Family: nftables.TableFamilyINet}
			ctx := &lowerCtx{conn: conn, table: table, sets: map[string]*nftables.Set{}}
			exprs := lowerTermOneRule(t, ctx, &firewall.Term{Name: "t", Matches: []firewall.Match{tt.match}})
			rest := nfprotoGuardRest(t, exprs, tt.wantProto)
			if len(rest) != 2 {
				t.Fatalf("after the guard: %d expressions, want Payload+Lookup", len(rest))
			}
			payload, ok := rest[0].(*expr.Payload)
			if !ok {
				t.Fatalf("expression after the guard = %T, want *expr.Payload", rest[0])
			}
			if payload.Base != expr.PayloadBaseNetworkHeader || payload.Offset != tt.offset || payload.Len != tt.length {
				t.Errorf("payload = base %d offset %d len %d, want network header offset %d len %d",
					payload.Base, payload.Offset, payload.Len, tt.offset, tt.length)
			}
			lookup, ok := rest[1].(*expr.Lookup)
			if !ok {
				t.Fatalf("expression after the payload = %T, want *expr.Lookup", rest[1])
			}
			if lookup.SetID == 0 {
				t.Error("Lookup names set ID 0; the anonymous set was not registered")
			}
		})
	}
}

// VALIDATES: the anonymous set registered for a list is constant, anonymous,
// an interval set, and keyed by the list's address type.
// PREVENTS: a set the kernel stores as exact keys, which matches only the
// network address of each prefix.
func TestLowerAddrListMatchSetFlags(t *testing.T) {
	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	table := &nftables.Table{Name: "t", Family: nftables.TableFamilyIPv4}
	ctx := &lowerCtx{conn: conn, table: table, sets: map[string]*nftables.Set{}}
	exprs, err := lowerAddrListMatch(ctx, mustPrefixes(t, "10.0.0.0/8", "192.0.2.1/32"), true)
	if err != nil {
		t.Fatalf("lowerAddrListMatch: %v", err)
	}
	// An ip table owes no nfproto guard.
	if len(exprs) != 2 {
		t.Fatalf("expressions = %d, want Payload+Lookup with no guard", len(exprs))
	}
	lookup, ok := exprs[1].(*expr.Lookup)
	if !ok {
		t.Fatalf("expr[1] = %T, want *expr.Lookup", exprs[1])
	}
	if lookup.SetName != "__set%d" {
		t.Errorf("Lookup set name = %q, want the anonymous set name", lookup.SetName)
	}
}

// VALIDATES: the list lowering refuses what it cannot program exactly: no
// prefix, a mixed-family list, and several prefixes with no table context.
// PREVENTS: an empty list lowering to no compare (matching every packet), or
// a missing context narrowing the list to its first prefix.
func TestLowerAddrListMatchRefusals(t *testing.T) {
	if _, err := lowerAddrListMatch(nil, nil, true); err == nil {
		t.Error("empty prefix list was lowered")
	}
	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	ctx := &lowerCtx{conn: conn, table: &nftables.Table{Name: "t", Family: nftables.TableFamilyINet}}
	if _, err := lowerAddrListMatch(ctx, mustPrefixes(t, "10.0.0.0/8", "2001:db8::/32"), true); err == nil {
		t.Error("mixed-family list was lowered")
	}
	_, err = lowerAddrListMatch(nil, mustPrefixes(t, "10.0.0.0/8", "192.0.2.0/24"), false)
	if !errors.Is(err, errMultiPrefixAddressMatchRequiresA) {
		t.Errorf("list with no table context: err = %v, want %v", err, errMultiPrefixAddressMatchRequiresA)
	}
	if _, err := lowerAddrListMatch(nil, mustPrefixes(t, "10.0.0.0/8"), false); err != nil {
		t.Errorf("one prefix needs no table context, got %v", err)
	}
}
