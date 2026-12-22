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
// its key cannot parse (host bits set, not an address, a family not named
// `<afi>/<safi>`). The refusals of what
// the dispatcher refuses first (a missing value, an undeclared key, a value
// its kind refuses, an undeclared operation, a second answer-replacing view)
// are guards, and their why names the dispatcher defect that let the line
// through; the key given twice, which the dispatcher does not refuse, is the
// one real refusal.
// PREVENTS: a line read as no narrowing, which answers rows the operator
// excluded, and a guard that reads as an ordinary operator refusal.
func TestQueryRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		ops   [][]string
		want  string
		guard bool
	}{
		"missing value":  {[][]string{{OperationLimit, KeyExact}}, "takes one key and one value", true},
		"key twice":      {[][]string{{OperationLimit, KeyProtocol, "bgp"}, {OperationLimit, KeyProtocol, "ospf"}}, "is given twice", false},
		"unknown key":    {[][]string{{OperationLimit, "peer", "edge1"}}, "has no | limit key peer", true},
		"unknown view":   {[][]string{{"detail"}}, "has no operation detail", true},
		"two answers":    {[][]string{{ViewTotals}, {ViewHistogram}}, "answers one of", true},
		"host bits":      {[][]string{{OperationLimit, KeyExact, "10.0.0.1/24"}}, "limit exact was handed 10.0.0.1/24", true},
		"not address":    {[][]string{{OperationLimit, KeyCovering, "10.0.0.0/8"}}, "limit covering was handed 10.0.0.0/8", true},
		"family":         {[][]string{{OperationLimit, KeyFamily, "ipv4"}}, "limit family was handed ipv4", true},
		"family no afi":  {[][]string{{OperationLimit, KeyFamily, "/unicast"}}, "limit family was handed /unicast", true},
		"family no safi": {[][]string{{OperationLimit, KeyFamily, "ipv4/"}}, "limit family was handed ipv4/", true},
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
		namesDefect := strings.Contains(refusal.Why(), "the dispatcher refuses it before show rib reads the line")
		if tc.guard && !namesDefect {
			t.Errorf("%s: why %q does not name the dispatcher defect the guard catches", name, refusal.Why())
		}
		if !tc.guard && namesDefect {
			t.Errorf("%s: why %q names a dispatcher defect for a line the dispatcher does not refuse", name, refusal.Why())
		}
	}
}

// VALIDATES: `| limit family` narrows by the canonical family name the
// dispatcher judged, with no lookup of its own: a name absent from this
// process's family registry, as a family a plugin declared at Stage 1 is
// absent from a forked system RIB's, is accepted and keeps no row of another
// family; and a row of that family, once the name is registered (the daemon's
// registry, which judged it), is kept by the query read before the
// registration.
// PREVENTS: a forked producer refusing, with a false why, a family the
// dispatcher accepted (the second refusal of one value the 2026-12-13 row of
// docs/architecture/api/commands.md forbids).
func TestQueryFamilyNarrowsByTheJudgedName(t *testing.T) {
	const declaredName = "plugin-afi/plugin-declared"
	declared := family.FamilyRegistration{AFI: 65010, SAFI: 218, AFIName: "plugin-afi", SAFIName: "plugin-declared"}
	if _, held := family.LookupFamily(declaredName); held {
		t.Fatalf("%s is registered in this process; the test needs a name it does not hold", declaredName)
	}
	var q Query
	if err := q.Add(OperationLimit, []string{KeyFamily, declaredName}); err != nil {
		t.Fatalf("| limit family %s, judged by the dispatcher, refused: %v", declaredName, err)
	}
	rows := []Row[testAttributes]{
		testRow("10.0.0.0/8", "static", "192.0.2.8"),
		testRow("2001:db8::/32", "isis", "2001:db8::1"),
	}
	for i := range rows {
		if q.Keeps(&rows[i].Core) {
			t.Errorf("| limit family %s kept the %s row %s", declaredName, rows[i].Family, rows[i].Prefix)
		}
	}
	added, err := family.RegisterFamilyBatch([]family.FamilyRegistration{declared})
	if err != nil {
		t.Fatalf("register %s: %v", declaredName, err)
	}
	t.Cleanup(func() { family.UnregisterFamilyBatch(added) })
	declaredRow := testRow("10.9.0.0/16", "external", "192.0.2.9")
	declaredRow.Family = family.Family{AFI: declared.AFI, SAFI: declared.SAFI}
	if !q.Keeps(&declaredRow.Core) {
		t.Errorf("| limit family %s dropped a row of that family", declaredName)
	}
	if q.Keeps(&rows[0].Core) {
		t.Errorf("| limit family %s kept the %s row once the name was registered", declaredName, rows[0].Family)
	}
}

// VALIDATES: spec-vrf-2 AC-18, the row half: `| limit table-id` keeps a row by
// its table's number whether or not the table has a name, and a row in no table,
// a BMP station's, matches no number.
// PREVENTS: a null `table` read as one meaning, which would list a row of no
// table under a number or lose an unnamed table's rows.
func TestTableNullTellsNoNameFromNoTable(t *testing.T) {
	named := testRow("10.0.0.0/24", "static", "")
	unnamed := testRow("10.0.1.0/24", "static", "")
	unnamed.Table, unnamed.TableID = "", 1001
	nowhere := testRow("10.0.2.0/24", "bmp", "")
	nowhere.Table = ""
	for number, want := range map[string][]bool{
		"254": {true, false, false}, "1001": {false, true, false}, "1002": {false, false, false},
	} {
		q := queryOf(t, []string{OperationLimit, KeyTableID, number})
		for i, row := range []Row[testAttributes]{named, unnamed, nowhere} {
			if got := q.Keeps(&row.Core); got != want[i] {
				t.Errorf("table-id %s keeps %s: %v, want %v", number, row.Prefix, got, want[i])
			}
		}
	}
	var refused Query
	if err := refused.Add(OperationLimit, []string{KeyTableID, "0"}); err == nil {
		t.Error("table-id 0 accepted, which every row in no table would match")
	}
}
