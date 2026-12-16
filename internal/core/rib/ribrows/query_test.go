package ribrows

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

// testRow is a row of one path for the query tests.
func testRow(prefix, protocol, nextHop string) Row[testAttributes] {
	row := Row[testAttributes]{
		Prefix: netip.MustParsePrefix(prefix), Family: family.IPv4Unicast, Protocol: protocol, Table: "default",
	}
	if row.Prefix.Addr().Is6() {
		row.Family = family.IPv6Unicast
	}
	if nextHop != "" {
		row.NextHop = Address(netip.MustParseAddr(nextHop))
	}
	return row
}

// queryOf reads the operations into a query, failing the test on a refusal.
func queryOf(t *testing.T, ops ...[]string) *Query {
	t.Helper()
	var q Query
	for _, op := range ops {
		if err := q.Add(op[0], op[1:]); err != nil {
			t.Fatalf("| %s: %v", strings.Join(op, " "), err)
		}
	}
	return &q
}

// VALIDATES: each shared `| limit` key keeps exactly the rows holding its
// value: protocol, family, covering, next-hop, exact (which also names the
// one prefix an indexed read needs), longer (the prefix itself included),
// prefix text and table.
// PREVENTS: a key that keeps a row it should drop, or drops one it should keep.
func TestQueryLimitKeysKeepTheirRows(t *testing.T) {
	rows := []Row[testAttributes]{
		testRow("10.0.0.0/8", "static", "192.0.2.8"),
		testRow("10.1.0.0/16", "ospf", "192.0.2.16"),
		testRow("10.1.1.0/24", "bgp", "192.0.2.24"),
		testRow("2001:db8::/32", "isis", "2001:db8::1"),
	}
	rows[3].Table = ""
	for _, tc := range []struct {
		key, value string
		want       []string
	}{
		{KeyProtocol, "ospf", []string{"10.1.0.0/16"}},
		{KeyFamily, "ipv6/unicast", []string{"2001:db8::/32"}},
		{KeyCovering, "10.1.1.1", []string{"10.0.0.0/8", "10.1.0.0/16", "10.1.1.0/24"}},
		{KeyNextHop, "192.0.2.16", []string{"10.1.0.0/16"}},
		{KeyExact, "10.1.0.0/16", []string{"10.1.0.0/16"}},
		{KeyLonger, "10.1.0.0/16", []string{"10.1.0.0/16", "10.1.1.0/24"}},
		{KeyPrefix, "10.1", []string{"10.1.0.0/16", "10.1.1.0/24"}},
		{KeyTable, "default", []string{"10.0.0.0/8", "10.1.0.0/16", "10.1.1.0/24"}},
	} {
		q := queryOf(t, []string{OperationLimit, tc.key, tc.value})
		var kept []string
		for i := range rows {
			if q.Keeps(&rows[i].Core) {
				kept = append(kept, rows[i].Prefix.String())
			}
		}
		if strings.Join(kept, " ") != strings.Join(tc.want, " ") {
			t.Errorf("| limit %s %s kept %v, want %v", tc.key, tc.value, kept, tc.want)
		}
	}
	if exact := queryOf(t, []string{OperationLimit, KeyExact, "10.1.0.0/16"}).Exact(); exact != netip.MustParsePrefix("10.1.0.0/16") {
		t.Errorf("| limit exact names %v as the prefix to read, want 10.1.0.0/16", exact)
	}
	if exact := queryOf(t).Exact(); exact.IsValid() {
		t.Errorf("a line with no | limit exact names %v as the prefix to read", exact)
	}
}

// VALIDATES: a line the shared query cannot read is refused with an operator
// error naming the fix: a `| limit` with no value, a key given twice, a key or
// an operation show rib does not have, two answer-replacing views, and a value
// its key cannot read (host bits set, not an address, not a registered
// family).
// PREVENTS: a line read as no narrowing, which answers rows the operator
// excluded.
func TestQueryRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		ops  [][]string
		want string
	}{
		"missing value": {[][]string{{OperationLimit, KeyExact}}, "takes one key and one value"},
		"key twice":     {[][]string{{OperationLimit, KeyProtocol, "bgp"}, {OperationLimit, KeyProtocol, "ospf"}}, "is given twice"},
		"unknown key":   {[][]string{{OperationLimit, "peer", "edge1"}}, "has no | limit key peer"},
		"unknown view":  {[][]string{{"detail"}}, "has no operation detail"},
		"two answers":   {[][]string{{ViewTotals}, {ViewHistogram}}, "answers one of"},
		"host bits":     {[][]string{{OperationLimit, KeyExact, "10.0.0.1/24"}}, "cannot read 10.0.0.1/24"},
		"not address":   {[][]string{{OperationLimit, KeyCovering, "10.0.0.0/8"}}, "cannot read 10.0.0.0/8"},
		"family":        {[][]string{{OperationLimit, KeyFamily, "ipv4"}}, "cannot read ipv4"},
	} {
		var q Query
		var err error
		for _, op := range tc.ops {
			if err = q.Add(op[0], op[1:]); err != nil {
				break
			}
		}
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Errorf("%s: %v, want an operator refusal", name, err)
			continue
		}
		if !strings.Contains(refusal.Problem(), tc.want) || !strings.HasPrefix(refusal.Fix(), "ze show rib") {
			t.Errorf("%s: refusal %v, want a problem naming %q and a show rib fix", name, err, tc.want)
		}
	}
}
