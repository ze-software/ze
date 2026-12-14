// Design: docs/architecture/firewall/README.md -- Policy group set lowering and family narrowing tests
// Related: policy_group.go -- Functions and types under test
// Related: config.go -- ParseFirewallConfig integration

package firewall

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func wrapSingleTermTable(family, whenJSON, thenJSON string) string {
	if thenJSON == "" {
		thenJSON = `"accept":""`
	}
	var tb textbuf.Buffer
	return tb.Str(`{"firewall":{"table":{"edge":{"family":"`).Str(family).
		Str(`","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"drop","term":{"allow":{"when":{`).
		Str(whenJSON).Str(`},"then":{`).Str(thenJSON).Str(`}}}}}}}}}`).String()
}

func requireOperErr(t *testing.T, err error) *opererr.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("error %T (%v) does not wrap *opererr.Error", err, err)
	}
	return opErr
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-1 -- dual-stack
// address-group in inet emits adjacent IPv4 and _v6 terms targeting pg4_<name>
// and pg6_<name> with SetFlagInterval only and GroupName preserved; single-family
// groups emit one term in their family only.
// PREVENTS: missing IPv6 twins, unwanted flags on static group sets, or empty
// other-family terms for single-family groups.
func TestParseTermGroupSetsPerFamily(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"noc": map[string]any{
				"cidr": []any{"10.10.0.0/16", "2001:db8:10::/48"},
			},
			"v4only": map[string]any{
				"cidr": []any{"192.0.2.0/24"},
			},
			"v6only": map[string]any{
				"cidr": []any{"2001:db8:20::/48"},
			},
		},
	})

	tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@noc"`, ""), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(@noc): %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables(@noc): %v", err)
	}
	tbl := tables[0]
	terms := tbl.Chains[0].Terms
	if len(terms) != 2 {
		t.Fatalf("dual-stack @noc terms = %d, want 2: %+v", len(terms), terms)
	}
	if terms[0].Name != "allow" || terms[1].Name != "allow_v6" {
		t.Fatalf("term names = [%q %q], want [allow allow_v6]", terms[0].Name, terms[1].Name)
	}
	wantV4 := MatchInSet{SetName: "pg4_noc", MatchField: SetFieldSourceAddr}
	wantV6 := MatchInSet{SetName: "pg6_noc", MatchField: SetFieldSourceAddr}
	if terms[0].Matches[0] != wantV4 {
		t.Errorf("v4 match = %+v, want %+v", terms[0].Matches[0], wantV4)
	}
	if terms[1].Matches[0] != wantV6 {
		t.Errorf("v6 match = %+v, want %+v", terms[1].Matches[0], wantV6)
	}
	if len(tbl.Sets) != 2 {
		t.Fatalf("tbl.Sets len = %d, want 2: %+v", len(tbl.Sets), tbl.Sets)
	}
	for _, s := range tbl.Sets {
		if s.Flags != SetFlagInterval {
			t.Errorf("set %q flags = %v, want SetFlagInterval only", s.Name, s.Flags)
		}
		if s.GroupName != "noc" {
			t.Errorf("set %q GroupName = %q, want noc", s.Name, s.GroupName)
		}
	}

	// Single-family IPv4 group in inet emits one term, no _v6 twin.
	v4Tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@v4only"`, ""), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(@v4only): %v", err)
	}
	if len(v4Tables[0].Chains[0].Terms) != 1 || v4Tables[0].Chains[0].Terms[0].Name != "allow" {
		t.Errorf("@v4only terms = %+v, want single term allow", v4Tables[0].Chains[0].Terms)
	}
	if len(v4Tables[0].Sets) != 1 || v4Tables[0].Sets[0].Name != "pg4_v4only" {
		t.Errorf("@v4only sets = %+v, want [pg4_v4only]", v4Tables[0].Sets)
	}

	// Single-family IPv6 group in inet emits one term with its original name.
	v6Tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"destination-address":"@v6only"`, ""), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(@v6only): %v", err)
	}
	if len(v6Tables[0].Chains[0].Terms) != 1 || v6Tables[0].Chains[0].Terms[0].Name != "allow" {
		t.Errorf("@v6only terms = %+v, want single term allow", v6Tables[0].Chains[0].Terms)
	}
	if len(v6Tables[0].Sets) != 1 || v6Tables[0].Sets[0].Name != "pg6_v6only" {
		t.Errorf("@v6only sets = %+v, want [pg6_v6only]", v6Tables[0].Sets)
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-2 -- referencing one
// policy address-group from multiple terms in the same table reuses one set per
// family rather than duplicating table sets.
// PREVENTS: duplicate nftables set declarations causing Apply failure.
func TestGroupSetSharedAcrossTerms(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"noc": map[string]any{
				"cidr": []any{"10.10.0.0/16", "2001:db8:10::/48"},
			},
		},
	})
	cfg := `{"firewall":{"table":{"edge":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"drop",` +
		`"term":{"ssh":{"when":{"source-address":"@noc","protocol":"tcp","destination-port":"22"},"then":{"accept":""}},` +
		`"bgp":{"when":{"destination-address":"@noc","protocol":"tcp","destination-port":"179"},"then":{"accept":""}}},` +
		`"` + configorder.OrderKey("term") + `":["ssh","bgp"]}}}}}}`
	tables, err := ParseFirewallConfig(cfg, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables: %v", err)
	}
	if len(tables[0].Sets) != 2 {
		t.Fatalf("tbl.Sets len = %d, want 2 shared sets (pg4_noc, pg6_noc): %+v", len(tables[0].Sets), tables[0].Sets)
	}
	if len(tables[0].Chains[0].Terms) != 4 {
		t.Fatalf("terms len = %d, want 4 (ssh, ssh_v6, bgp, bgp_v6)", len(tables[0].Chains[0].Terms))
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-2 -- a mixed address
// list expands groups without counting expanded prefixes against the 128
// written-member cap (300 prefixes from two groups + literal succeed), collapses
// covered prefixes into minimal canonical prefixes in MatchSourceAddress with no
// named table set, and enforces 128 written members before expansion.
// PREVENTS: rejecting valid mixed lists whose expanded groups exceed 128 entries
// or failing to coalesce covered prefixes before anonymous interval lowering.
func TestMixedLeafAnonymousSet(t *testing.T) {
	g1 := make([]any, 150)
	g2 := make([]any, 150)
	var tb textbuf.Buffer
	for i := range 150 {
		g1[i] = tb.Reset().Str("10.1.").Int(int64(i)).Str(".0/24").String()
		g2[i] = tb.Reset().Str("10.2.").Int(int64(i)).Str(".0/24").String()
	}
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"g1": map[string]any{"cidr": g1},
			"g2": map[string]any{"cidr": g2},
			"covered": map[string]any{
				"cidr": []any{"198.51.100.0/24", "198.51.100.128/25"},
			},
		},
	})

	// 300 expanded prefixes + 1 literal (3 written members) succeeds and emits no named set.
	tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":["@g1","@g2","192.0.2.1"]`, ""), groups)
	if err != nil {
		t.Fatalf("300-prefix mixed list refused: %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables(300-prefix mixed): %v", err)
	}
	if len(tables[0].Sets) != 0 {
		t.Errorf("mixed list emitted named sets %+v, want none (anonymous literal path)", tables[0].Sets)
	}
	m, ok := tables[0].Chains[0].Terms[0].Matches[0].(MatchSourceAddress)
	if !ok {
		t.Fatalf("match = %T, want MatchSourceAddress", tables[0].Chains[0].Terms[0].Matches[0])
	}
	if len(m.Prefixes) != 301 {
		t.Errorf("expanded prefix count = %d, want 301", len(m.Prefixes))
	}

	// Covered prefixes across group + literal collapse cleanly.
	collapsedTables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":["@covered","198.51.100.5"]`, ""), groups)
	if err != nil {
		t.Fatalf("covered mixed list refused: %v", err)
	}
	cm, ok := collapsedTables[0].Chains[0].Terms[0].Matches[0].(MatchSourceAddress)
	if !ok {
		t.Fatalf("match = %T, want MatchSourceAddress", collapsedTables[0].Chains[0].Terms[0].Matches[0])
	}
	wantCollapsed := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	if len(cm.Prefixes) != 1 || cm.Prefixes[0] != wantCollapsed[0] {
		t.Errorf("collapsed prefixes = %v, want %v", cm.Prefixes, wantCollapsed)
	}

	// 129 written members (128 literals + 1 @group) is refused before expansion.
	written := make([]string, 0, maxAddressPrefixes+1)
	written = append(written, "@covered")
	for i := range maxAddressPrefixes {
		written = append(written, tb.Reset().Str("172.16.").Int(int64(i)).Str(".0/24").String())
	}
	_, capErr := ResolveAddressLeaf("source-address", written, groups)
	opErr := requireOperErr(t, capErr)
	if !strings.Contains(opErr.Problem(), "129 members") {
		t.Errorf("problem = %q, want 129 members", opErr.Problem())
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-3 -- an empty standby
// group beside a literal contributes nothing and lowers to the literal alone; a
// leaf referencing only an empty standby group is refused.
// PREVENTS: standby groups failing commit beside usable members or empty-only
// leaves silently matching every packet.
func TestStandbyGroupBesideLiteral(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"standby": map[string]any{},
		},
	})

	tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":["@standby","10.0.0.0/8"]`, ""), groups)
	if err != nil {
		t.Fatalf("standby beside literal refused: %v", err)
	}
	if len(tables[0].Sets) != 0 {
		t.Errorf("standby beside literal emitted named sets %+v, want none", tables[0].Sets)
	}
	if len(tables[0].Chains[0].Terms) != 1 {
		t.Fatalf("terms = %d, want 1", len(tables[0].Chains[0].Terms))
	}
	m, ok := tables[0].Chains[0].Terms[0].Matches[0].(MatchSourceAddress)
	if !ok || len(m.Prefixes) != 1 || m.Prefixes[0] != netip.MustParsePrefix("10.0.0.0/8") {
		t.Errorf("match = %+v, want MatchSourceAddress{10.0.0.0/8}", tables[0].Chains[0].Terms[0].Matches[0])
	}

	// Empty group alone is refused.
	_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@standby"`, ""), groups)
	_ = requireOperErr(t, err)
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-5 -- explicit `none`
// lowers to an empty named interval set (pg4__empty / pg6__empty) for every
// applicable family, never erasing the predicate or emitting an empty prefix list,
// and offline EvaluatePacket matches no packet against it.
// PREVENTS: `source-address none` collapsing into an unrestricted match-all rule.
func TestNoneLowersToEmptySet(t *testing.T) {
	groups := emptyPolicyGroups()
	tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"none"`, `"drop":""`), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(none in inet): %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables(none in inet): %v", err)
	}
	tbl := tables[0]
	if len(tbl.Chains[0].Terms) != 2 {
		t.Fatalf("terms = %+v, want 2 (allow, allow_v6)", tbl.Chains[0].Terms)
	}
	if tbl.Chains[0].Terms[0].Matches[0] != (MatchInSet{SetName: EmptySetNameIPv4, MatchField: SetFieldSourceAddr}) {
		t.Errorf("v4 match = %+v, want %s", tbl.Chains[0].Terms[0].Matches[0], EmptySetNameIPv4)
	}
	if tbl.Chains[0].Terms[1].Matches[0] != (MatchInSet{SetName: EmptySetNameIPv6, MatchField: SetFieldSourceAddr}) {
		t.Errorf("v6 match = %+v, want %s", tbl.Chains[0].Terms[1].Matches[0], EmptySetNameIPv6)
	}
	if len(tbl.Sets) != 2 || len(tbl.Sets[0].Elements) != 0 || len(tbl.Sets[1].Elements) != 0 {
		t.Fatalf("empty sets = %+v, want 2 empty interval sets", tbl.Sets)
	}

	// Change default policy to accept so we can prove the drop term matches nobody.
	tbl.Chains[0].Policy = PolicyAccept
	for _, src := range []string{"192.0.2.1", "2001:db8::1"} {
		res, traceErr := EvaluatePacket([]Table{tbl}, TraceQuery{
			Table:         "edge",
			Chain:         "input",
			SourceIP:      netip.MustParseAddr(src),
			DestinationIP: netip.MustParseAddr(src),
		})
		if traceErr != nil {
			t.Fatalf("EvaluatePacket(%s): %v", src, traceErr)
		}
		if res.Verdict != "accept" || res.MatchedTerm != "" {
			t.Errorf("EvaluatePacket(%s) = (verdict=%q term=%q), want default accept (drop term must match nobody)", src, res.Verdict, res.MatchedTerm)
		}
	}

	// In family ip, only pg4__empty is created.
	ipTables, err := ParseFirewallConfig(wrapSingleTermTable("ip", `"source-address":"none"`, `"drop":""`), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(none in ip): %v", err)
	}
	if len(ipTables[0].Sets) != 1 || ipTables[0].Sets[0].Name != EmptySetNameIPv4 {
		t.Errorf("ip sets = %+v, want [%s]", ipTables[0].Sets, EmptySetNameIPv4)
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-6 -- a policy group
// holding `none` lowers alone to empty interval sets, contributes zero prefixes
// beside a literal in a mixed list, and inherits the other address side's family
// when paired with a single-family peer predicate.
// PREVENTS: nobody groups being dropped or causing spurious family mismatches.
func TestNoneGroupInMixedList(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"nobody": map[string]any{"cidr": []any{"none"}},
			"v6only": map[string]any{"cidr": []any{"2001:db8::/32"}},
		},
	})

	// Alone in inet -> pg4__empty + pg6__empty.
	alone, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@nobody"`, `"drop":""`), groups)
	if err != nil {
		t.Fatalf("@nobody alone refused: %v", err)
	}
	if len(alone[0].Sets) != 2 || alone[0].Sets[0].Name != EmptySetNameIPv4 || alone[0].Sets[1].Name != EmptySetNameIPv6 {
		t.Errorf("@nobody alone sets = %+v, want [pg4__empty pg6__empty]", alone[0].Sets)
	}

	// Beside a literal -> literal only, no empty set.
	beside, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":["@nobody","10.0.0.0/8"]`, ""), groups)
	if err != nil {
		t.Fatalf("@nobody beside literal refused: %v", err)
	}
	if len(beside[0].Sets) != 0 {
		t.Errorf("@nobody beside literal emitted sets %+v, want none", beside[0].Sets)
	}
	m, ok := beside[0].Chains[0].Terms[0].Matches[0].(MatchSourceAddress)
	if !ok || len(m.Prefixes) != 1 || m.Prefixes[0] != netip.MustParsePrefix("10.0.0.0/8") {
		t.Errorf("@nobody beside literal match = %+v, want MatchSourceAddress{10.0.0.0/8}", beside[0].Chains[0].Terms[0].Matches[0])
	}

	// Paired with an IPv6-only peer destination -> IPv6 only with pg6__empty + pg6_v6only.
	paired, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@nobody","destination-address":"@v6only"`, ""), groups)
	if err != nil {
		t.Fatalf("@nobody paired with @v6only refused: %v", err)
	}
	if len(paired[0].Chains[0].Terms) != 1 {
		t.Fatalf("@nobody + @v6only terms = %d, want 1 IPv6 term", len(paired[0].Chains[0].Terms))
	}
	if paired[0].Chains[0].Terms[0].Matches[0] != (MatchInSet{SetName: EmptySetNameIPv6, MatchField: SetFieldSourceAddr}) {
		t.Errorf("source match = %+v, want %s", paired[0].Chains[0].Terms[0].Matches[0], EmptySetNameIPv6)
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-7 -- single-family
// tables (ip and ip6) refuse groups with no members in the table's family and
// narrow dual-stack groups to the table's family only.
// PREVENTS: silent drop of incompatible groups or emitting IPv6 sets inside
// family ip tables.
func TestGroupFamilyInIPTable(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"v4only": map[string]any{"cidr": []any{"10.0.0.0/8"}},
			"v6only": map[string]any{"cidr": []any{"2001:db8::/32"}},
			"mixed":  map[string]any{"cidr": []any{"10.0.0.0/8", "2001:db8::/32"}},
		},
	})

	// IPv6-only group in ip table -> refused naming group and table.
	_, err := ParseFirewallConfig(wrapSingleTermTable("ip", `"source-address":"@v6only"`, ""), groups)
	opErr := requireOperErr(t, err)
	if !strings.Contains(opErr.Problem(), "v6only") || !strings.Contains(opErr.Problem(), "IPv4") {
		t.Errorf("problem = %q, want v6only and IPv4", opErr.Problem())
	}

	// IPv4-only group in ip6 table -> refused naming group and IPv6.
	_, err = ParseFirewallConfig(wrapSingleTermTable("ip6", `"source-address":"@v4only"`, ""), groups)
	opErr = requireOperErr(t, err)
	if !strings.Contains(opErr.Problem(), "v4only") || !strings.Contains(opErr.Problem(), "IPv6") {
		t.Errorf("problem = %q, want v4only and IPv6", opErr.Problem())
	}

	// Mixed group in ip table -> narrowed to IPv4 only.
	ipTables, err := ParseFirewallConfig(wrapSingleTermTable("ip", `"source-address":"@mixed"`, ""), groups)
	if err != nil {
		t.Fatalf("@mixed in ip refused: %v", err)
	}
	if err := ValidateTables(ipTables); err != nil {
		t.Fatalf("ValidateTables(@mixed in ip): %v", err)
	}
	if len(ipTables[0].Sets) != 1 || ipTables[0].Sets[0].Name != "pg4_mixed" {
		t.Errorf("@mixed in ip sets = %+v, want [pg4_mixed]", ipTables[0].Sets)
	}
	if len(ipTables[0].Chains[0].Terms) != 1 {
		t.Errorf("@mixed in ip terms = %d, want 1", len(ipTables[0].Chains[0].Terms))
	}

	// Mixed group in ip6 table -> narrowed to IPv6 only.
	ip6Tables, err := ParseFirewallConfig(wrapSingleTermTable("ip6", `"source-address":"@mixed"`, ""), groups)
	if err != nil {
		t.Fatalf("@mixed in ip6 refused: %v", err)
	}
	if err := ValidateTables(ip6Tables); err != nil {
		t.Fatalf("ValidateTables(@mixed in ip6): %v", err)
	}
	if len(ip6Tables[0].Sets) != 1 || ip6Tables[0].Sets[0].Name != "pg6_mixed" {
		t.Errorf("@mixed in ip6 sets = %+v, want [pg6_mixed]", ip6Tables[0].Sets)
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-7 -- disjoint
// source-address and destination-address families in an inet table are refused.
// PREVENTS: emitting an unmatchable term pairing IPv4 source with IPv6 destination.
func TestGroupFamiliesDoNotMeet(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"v4only": map[string]any{"cidr": []any{"10.0.0.0/8"}},
			"v6only": map[string]any{"cidr": []any{"2001:db8::/32"}},
		},
	})
	_, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@v4only","destination-address":"@v6only"`, ""), groups)
	opErr := requireOperErr(t, err)
	if !strings.Contains(opErr.Problem(), "v4only") && !strings.Contains(opErr.Problem(), "v6only") {
		t.Errorf("problem = %q, want conflicting group name", opErr.Problem())
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-7 & Decision 3 -- a
// nonempty group with zero members in the term's narrowed family set is refused
// EVEN when placed beside a usable literal or mixed-family group.
// PREVENTS: silently dropping an incompatible group during union.
func TestWrongFamilyBesideUsableMember(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"v6only": map[string]any{"cidr": []any{"2001:db8::/32"}},
			"mixed":  map[string]any{"cidr": []any{"10.0.0.0/8", "2001:db8:1::/48"}},
		},
	})

	cases := []struct {
		name   string
		family string
		when   string
	}{
		{"v6 group beside v4 literal in ip table", "ip", `"source-address":["@v6only","10.0.0.0/8"]`},
		{"v6 group beside mixed group in ip table", "ip", `"source-address":["@v6only","@mixed"]`},
		{"v6 group beside v4 literal with v4 peer in inet", "inet", `"source-address":["@v6only","10.0.0.0/8"],"destination-address":"192.0.2.0/24"`},
		{"v6 group beside mixed group with icmp-type in inet", "inet", `"source-address":["@v6only","@mixed"],"icmp-type":"echo-request"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseFirewallConfig(wrapSingleTermTable(tc.family, tc.when, ""), groups)
			opErr := requireOperErr(t, err)
			if !strings.Contains(opErr.Problem(), "v6only") {
				t.Errorf("problem = %q, want group name v6only", opErr.Problem())
			}
		})
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-7 -- single-family
// non-address matches/actions (icmp-type, dscp, icmpv6-type, hop-limit,
// IPv4/IPv6 snat/dnat) and single-family peer address predicates narrow a
// dual-stack group in inet to the single compatible family and refuse an
// incompatible group; inverted 0.0.0.0/0 (EmptyComplements) retains its IPv4
// family for compatibility and lowers alone to pg4__empty or beside a host to
// the host only.
// PREVENTS: inet terms emitting invalid IPv6 twins beside IPv4-only matches or
// losing the family of an empty complement.
func TestInetSingleFamilyMatchWithGroup(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"mixed":  map[string]any{"cidr": []any{"10.0.0.0/8", "2001:db8::/32"}},
			"v4only": map[string]any{"cidr": []any{"10.0.0.0/8"}},
			"v6only": map[string]any{"cidr": []any{"2001:db8::/32"}},
			"inv4":   map[string]any{"invert": true, "cidr": []any{"0.0.0.0/0"}},
		},
	})

	narrowCases := []struct {
		name    string
		when    string
		then    string
		wantSet string
	}{
		{"icmp-type narrows mixed to v4", `"source-address":"@mixed","icmp-type":"echo-request"`, "", "pg4_mixed"},
		{"dscp narrows mixed to v4", `"source-address":"@mixed","dscp":"ef"`, "", "pg4_mixed"},
		{"icmpv6-type narrows mixed to v6", `"source-address":"@mixed","icmpv6-type":"echo-request"`, "", "pg6_mixed"},
		{"hop-limit narrows mixed to v6", `"source-address":"@mixed","hop-limit":"255"`, "", "pg6_mixed"},
		{"ipv4 snat narrows mixed to v4", `"source-address":"@mixed"`, `"snat":{"to":"198.51.100.1"}`, "pg4_mixed"},
		{"ipv6 dnat narrows mixed to v6", `"source-address":"@mixed"`, `"dnat":{"to":"2001:db8::1"}`, "pg6_mixed"},
		{"v4 peer literal narrows mixed dst to v4", `"source-address":"192.0.2.0/24","destination-address":"@mixed"`, "", "pg4_mixed"},
		{"v6 peer literal narrows mixed src to v6", `"source-address":"@mixed","destination-address":"2001:db8:99::/48"`, "", "pg6_mixed"},
	}
	for _, tc := range narrowCases {
		t.Run(tc.name, func(t *testing.T) {
			tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", tc.when, tc.then), groups)
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			if len(tables[0].Chains[0].Terms) != 1 {
				t.Fatalf("terms = %d, want 1 narrowed term", len(tables[0].Chains[0].Terms))
			}
			if len(tables[0].Sets) != 1 || tables[0].Sets[0].Name != tc.wantSet {
				t.Errorf("sets = %+v, want [%s]", tables[0].Sets, tc.wantSet)
			}
		})
	}

	refuseCases := []struct {
		name string
		when string
		then string
	}{
		{"icmp-type with v6only", `"source-address":"@v6only","icmp-type":"echo-request"`, ""},
		{"dscp with v6only", `"source-address":"@v6only","dscp":"ef"`, ""},
		{"icmpv6-type with v4only", `"source-address":"@v4only","icmpv6-type":"echo-request"`, ""},
		{"hop-limit with v4only", `"source-address":"@v4only","hop-limit":"255"`, ""},
		{"ipv4 snat with v6only", `"source-address":"@v6only"`, `"snat":{"to":"198.51.100.1"}`},
		{"ipv6 dnat with v4only", `"source-address":"@v4only"`, `"dnat":{"to":"2001:db8::1"}`},
		{"v4 peer literal with v6only dst", `"source-address":"192.0.2.0/24","destination-address":"@v6only"`, ""},
		{"inverted 0.0.0.0/0 with icmpv6-type", `"source-address":"@inv4","icmpv6-type":"echo-request"`, ""},
	}
	for _, tc := range refuseCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseFirewallConfig(wrapSingleTermTable("inet", tc.when, tc.then), groups)
			_ = requireOperErr(t, err)
		})
	}

	// Inverted 0.0.0.0/0 alone in inet -> IPv4 pg4__empty only, no _v6 twin.
	invAlone, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@inv4"`, `"drop":""`), groups)
	if err != nil {
		t.Fatalf("@inv4 alone in inet refused: %v", err)
	}
	if len(invAlone[0].Chains[0].Terms) != 1 {
		t.Fatalf("@inv4 alone terms = %d, want 1 (IPv4 only)", len(invAlone[0].Chains[0].Terms))
	}
	if len(invAlone[0].Sets) != 1 || invAlone[0].Sets[0].Name != EmptySetNameIPv4 {
		t.Errorf("@inv4 alone sets = %+v, want [%s]", invAlone[0].Sets, EmptySetNameIPv4)
	}

	// Inverted 0.0.0.0/0 beside an IPv4 host -> matches only the host.
	invHost, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":["@inv4","192.0.2.1"]`, ""), groups)
	if err != nil {
		t.Fatalf("@inv4 beside host refused: %v", err)
	}
	m, ok := invHost[0].Chains[0].Terms[0].Matches[0].(MatchSourceAddress)
	if !ok || len(m.Prefixes) != 1 || m.Prefixes[0] != netip.MustParsePrefix("192.0.2.1/32") {
		t.Errorf("@inv4 beside host match = %+v, want MatchSourceAddress{192.0.2.1/32}", invHost[0].Chains[0].Terms[0].Matches[0])
	}

	// Inverted 0.0.0.0/0 in family ip6 -> refused because its family is IPv4.
	_, err = ParseFirewallConfig(wrapSingleTermTable("ip6", `"source-address":"@inv4"`, ""), groups)
	_ = requireOperErr(t, err)
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-8 -- policy port-group
// lowers to a shared pgp_<name> inet-service Set, setting SetFlagInterval only
// when at least one entry is a port range (Lo != Hi).
// PREVENTS: port groups carrying unnecessary interval flags on single ports or
// omitting SetFlagInterval on ranges.
func TestPortGroupSet(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"port-group": map[string]any{
			"singles": map[string]any{"port": []any{"80", "443"}},
			"ranged":  map[string]any{"port": []any{"80", "8080-8090", "60000-65535"}},
		},
	})

	singleTables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"protocol":"tcp","destination-port":"@singles"`, ""), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(@singles): %v", err)
	}
	if err := ValidateTables(singleTables); err != nil {
		t.Fatalf("ValidateTables(@singles): %v", err)
	}
	s := singleTables[0].Sets[0]
	if s.Name != "pgp_singles" || s.Type != SetTypeInetService || s.Flags != 0 || s.GroupName != "singles" {
		t.Errorf("singles set = %+v, want pgp_singles inet-service flags=0", s)
	}

	rangedTables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"protocol":"tcp","source-port":"@ranged"`, ""), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(@ranged): %v", err)
	}
	if err := ValidateTables(rangedTables); err != nil {
		t.Fatalf("ValidateTables(@ranged): %v", err)
	}
	rs := rangedTables[0].Sets[0]
	if rs.Name != "pgp_ranged" || rs.Type != SetTypeInetService || rs.Flags != SetFlagInterval {
		t.Errorf("ranged set = %+v, want pgp_ranged inet-service flags=interval", rs)
	}
	wantElems := []string{"80", "8080-8090", "60000-65535"}
	if len(rs.Elements) != len(wantElems) {
		t.Fatalf("ranged elements = %+v, want %v", rs.Elements, wantElems)
	}
	for i, want := range wantElems {
		if rs.Elements[i].Value != want {
			t.Errorf("ranged element[%d] = %q, want %q", i, rs.Elements[i].Value, want)
		}
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-8 -- policy
// interface-group lowers to a shared pgi_<name> ifname Set with exact sorted
// names and zero flags.
// PREVENTS: interface-group sets carrying interval flags or duplicating sets
// across input-interface and output-interface.
func TestInterfaceGroupSet(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"interface-group": map[string]any{
			"uplinks": map[string]any{"interface": []any{"eth1", "eth0"}},
		},
	})
	tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"input-interface":"@uplinks","output-interface":"@uplinks"`, ""), groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig(@uplinks): %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables(@uplinks): %v", err)
	}
	if len(tables[0].Sets) != 1 {
		t.Fatalf("sets len = %d, want 1 shared pgi_uplinks set", len(tables[0].Sets))
	}
	s := tables[0].Sets[0]
	if s.Name != "pgi_uplinks" || s.Type != SetTypeIfname || s.Flags != 0 || s.GroupName != "uplinks" {
		t.Errorf("set = %+v, want pgi_uplinks ifname flags=0", s)
	}
	if len(s.Elements) != 2 || s.Elements[0].Value != "eth0" || s.Elements[1].Value != "eth1" {
		t.Errorf("elements = %+v, want sorted [eth0 eth1]", s.Elements)
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-9 -- raw JSON carrying
// the removed `firewall table <t> set` node is refused with an *opererr.Error
// naming the removed path and policy group replacements.
// PREVENTS: stale table-set JSON silently ignored after parseSet removal.
func TestRemovedSetListRefused(t *testing.T) {
	const cfg = `{"firewall":{"table":{"wan":{"family":"inet","set":{"blocked":{"type":"ipv4"}}}}}}`
	_, err := ParseFirewallConfig(cfg, emptyPolicyGroups())
	opErr := requireOperErr(t, err)
	if !strings.Contains(opErr.Problem(), "firewall table wan set") {
		t.Errorf("problem = %q, want firewall table wan set", opErr.Problem())
	}
	for _, want := range []string{"policy address-group", "policy port-group", "policy interface-group"} {
		if !strings.Contains(opErr.Fix(), want) {
			t.Errorf("fix = %q, missing %q", opErr.Fix(), want)
		}
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding A-5 -- a 251-byte group
// name fits within the 255-byte kernel set name limit as pg4_<name>; a 252-byte
// group name falls back to a deterministic 68-byte pgh_<sha256> name valid under
// ValidateName; distinct-origin collisions on one set name are refused naming
// both origins and a rename fix.
// PREVENTS: long policy group names failing ValidateName or colliding silently.
func TestGroupSetNameLength(t *testing.T) {
	name251 := strings.Repeat("a", maxNameLen-len(GroupSetPrefixIPv4))
	got251 := GroupSetName(policygroup.KindAddress, familyLabelIPv4, name251)
	if len(got251) != maxNameLen || !strings.HasPrefix(got251, GroupSetPrefixIPv4) {
		t.Fatalf("251-byte group set name len=%d prefix=%q, want 255 with pg4_", len(got251), got251[:4])
	}
	if err := ValidateName(got251); err != nil {
		t.Errorf("ValidateName(251-byte) failed: %v", err)
	}

	name252 := strings.Repeat("a", maxNameLen-len(GroupSetPrefixIPv4)+1)
	got252 := GroupSetName(policygroup.KindAddress, familyLabelIPv4, name252)
	if !strings.HasPrefix(got252, GroupSetPrefixHash) || len(got252) != len(GroupSetPrefixHash)+64 {
		t.Fatalf("252-byte group set name = %q (len %d), want 68-byte pgh_<sha256>", got252, len(got252))
	}
	if err := ValidateName(got252); err != nil {
		t.Errorf("ValidateName(252-byte hash) failed: %v", err)
	}
	got252v6 := GroupSetName(policygroup.KindAddress, familyLabelIPv6, name252)
	if got252 == got252v6 {
		t.Errorf("v4 and v6 hashed names collided: %q", got252)
	}

	// Collision check refuses two distinct origins claiming one kernel set name.
	collector := NewTableSetCollector()
	first := Set{Name: "pg4_dup", Type: SetTypeIPv4, Flags: SetFlagInterval}
	if err := collector.Add(first, "policy address-group dup (ipv4)"); err != nil {
		t.Fatalf("first Add: %v", err)
	}
	if err := collector.Add(first, "policy address-group dup (ipv4)"); err != nil {
		t.Fatalf("same-origin reuse Add: %v", err)
	}
	collErr := collector.Add(first, "policy address-group other (ipv4)")
	opErr := requireOperErr(t, collErr)
	for _, want := range []string{"pg4_dup", "policy address-group dup (ipv4)", "policy address-group other (ipv4)"} {
		if !strings.Contains(opErr.Problem(), want) {
			t.Errorf("collision problem = %q, missing %q", opErr.Problem(), want)
		}
	}
	if !strings.Contains(opErr.Fix(), "rename") {
		t.Errorf("collision fix = %q, want rename guidance", opErr.Fix())
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding R-1 & R-2 -- a term
// combining a dual-stack policy address-group with a provided IRR/domain set
// splits ONCE into allow (v4 + v4) and allow_v6 (v6 + v6); an IPv6-only group
// with a provided set emits one IPv6 term; and a generated <name>_v6 twin
// colliding with an explicit term name is refused.
// PREVENTS: double-splitting terms into 4 rules (including broken _v6_v6 twins)
// or silently duplicating term names in a chain.
func TestGroupMixedWithProvidedTwin(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"corp":   map[string]any{"cidr": []any{"10.0.0.0/8", "2001:db8::/32"}},
			"v6only": map[string]any{"cidr": []any{"2001:db8::/32"}},
		},
	})

	// Dual-stack @corp + destination-domain-group cdn splits ONCE into 2 terms.
	tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@corp","destination-domain-group":"cdn"`, ""), groups)
	if err != nil {
		t.Fatalf("dual-stack + provided failed: %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables(dual-stack + provided): %v", err)
	}
	terms := tables[0].Chains[0].Terms
	if len(terms) != 2 {
		t.Fatalf("terms len = %d, want 2 (split once): %+v", len(terms), terms)
	}
	if terms[0].Name != "allow" || terms[1].Name != "allow_v6" {
		t.Fatalf("term names = [%q %q], want [allow allow_v6]", terms[0].Name, terms[1].Name)
	}
	if terms[0].Matches[0] != (MatchInSet{SetName: "pg4_corp", MatchField: SetFieldSourceAddr}) {
		t.Errorf("v4 src = %+v, want pg4_corp", terms[0].Matches[0])
	}
	if terms[0].Matches[1] != (MatchInSet{SetName: "domain_v4_cdn", MatchField: SetFieldDestAddr, ProvidedType: SetTypeIPv4}) {
		t.Errorf("v4 dst = %+v, want domain_v4_cdn", terms[0].Matches[1])
	}
	if terms[1].Matches[0] != (MatchInSet{SetName: "pg6_corp", MatchField: SetFieldSourceAddr}) {
		t.Errorf("v6 src = %+v, want pg6_corp", terms[1].Matches[0])
	}
	if terms[1].Matches[1] != (MatchInSet{SetName: "domain_v6_cdn", MatchField: SetFieldDestAddr, ProvidedType: SetTypeIPv6}) {
		t.Errorf("v6 dst = %+v, want domain_v6_cdn", terms[1].Matches[1])
	}

	// IPv6-only @v6only + destination-domain-group cdn emits 1 IPv6 term.
	v6Tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@v6only","destination-domain-group":"cdn"`, ""), groups)
	if err != nil {
		t.Fatalf("v6only + provided failed: %v", err)
	}
	if err := ValidateTables(v6Tables); err != nil {
		t.Fatalf("ValidateTables(v6only + provided): %v", err)
	}
	v6Terms := v6Tables[0].Chains[0].Terms
	if len(v6Terms) != 1 || v6Terms[0].Name != "allow" {
		t.Fatalf("v6only + provided terms = %+v, want 1 term named allow", v6Terms)
	}
	if v6Terms[0].Matches[1] != (MatchInSet{SetName: "domain_v6_cdn", MatchField: SetFieldDestAddr, ProvidedType: SetTypeIPv6}) {
		t.Errorf("v6only provided match = %+v, want domain_v6_cdn", v6Terms[0].Matches[1])
	}

	// Generated allow_v6 colliding with an explicit allow_v6 term is refused.
	collideCfg := `{"firewall":{"table":{"edge":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"drop",` +
		`"term":{"allow":{"when":{"source-address":"@corp"},"then":{"accept":""}},` +
		`"allow_v6":{"when":{"protocol":"icmpv6"},"then":{"accept":""}}},` +
		`"` + configorder.OrderKey("term") + `":["allow","allow_v6"]}}}}}}`
	_, collErr := ParseFirewallConfig(collideCfg, groups)
	opErr := requireOperErr(t, collErr)
	if !strings.Contains(opErr.Problem(), "allow_v6") {
		t.Errorf("twin collision problem = %q, want allow_v6", opErr.Problem())
	}
}
