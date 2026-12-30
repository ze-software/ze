// Design: docs/architecture/policyroute/policy-routing.md -- policy group resolution and lowering for policy routes
// Overview: sets.go -- parsePolicySections, verifyPolicySections, resolvePolicyGroups

package policyroute

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// policyRouteWithLeaves builds a policy/route section whose single rule carries
// the given JSON "when" fields and an accept action.
func policyRouteWithLeaves(whenJSON string) sdk.ConfigSection {
	return sdk.ConfigSection{
		Root: configRoot,
		Data: `{"policy":{"route":{"steer":{"interface":"eth0","rule":{"bypass":{` +
			`"when":{` + whenJSON + `},"then":{"accept":{}}}}}}}}`,
	}
}

// policyRouteWithAddress builds a policy/route section whose single rule
// matches the destination-address leaf value (JSON string or JSON array).
func policyRouteWithAddress(valueJSON string) sdk.ConfigSection {
	return policyRouteWithLeaves(`"destination-address":` + valueJSON)
}

// policyGroupsSection builds a delivered policy ConfigSection carrying the
// provided JSON body inside {"policy":{...}}.
func policyGroupsSection(bodyJSON string) sdk.ConfigSection {
	return sdk.ConfigSection{
		Root: configRootPolicy,
		Data: `{"policy":{` + bodyJSON + `}}`,
	}
}

// translatePolicyResult runs one delivery through parsePolicySections and
// allocator.translate, returning the full translationResult.
func translatePolicyResult(t *testing.T, sections ...sdk.ConfigSection) *translationResult {
	t.Helper()
	policies, err := parsePolicySections(sections)
	if err != nil {
		t.Fatalf("parsePolicySections: %v", err)
	}
	result, err := newAllocator().translate(policies)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	return result
}

func translatePolicyTable(t *testing.T, sections ...sdk.ConfigSection) firewall.Table {
	t.Helper()
	result := translatePolicyResult(t, sections...)
	if len(result.Tables) != 1 {
		t.Fatalf("translate produced %d tables, want 1", len(result.Tables))
	}
	return result.Tables[0]
}

// TestPolicyRouteGroupSets covers AC-10 and AC-21 for policy-routing group
// lowering: dual-family address groups with multi-interface adjacent twins,
// mixed group + bare host literals, port groups with ranges and 65535, explicit
// none / @quarantine / empty complements, unknown & wrong-kind refusals,
// family incompatibility, group-only reload diffing, and service block
// registration.
//
// VALIDATES: policy routes resolve typed policy groups directly from the
// delivered policy section into ze_pr without reading firewall tables.
// PREVENTS: stale firewall table-set lookup, dropped none/empty-complement
// predicates, missing IPv6 twins or IPv6 ip rules, or silent skip on group-only
// edits.
func TestPolicyRouteGroupSets(t *testing.T) {
	t.Run("dual-family address group with table 100 and multi-interface twins", func(t *testing.T) {
		groups := policyGroupsSection(`"address-group":{` +
			`"noc":{"cidr":["198.51.100.0/24","192.0.2.7","2001:db8:100::/48"]}` +
			`}`)
		route := sdk.ConfigSection{
			Root: configRoot,
			Data: `{"policy":{"route":{"pbr":{` +
				`"interface":["eth0","eth1"],` +
				`"rule":{"r1":{"when":{"source-address":"@noc"},"then":{"table":"100","accept":""}}}` +
				`}}}}`,
		}

		res := translatePolicyResult(t, route, groups)
		if len(res.Tables) != 1 {
			t.Fatalf("tables = %d, want 1", len(res.Tables))
		}
		table := res.Tables[0]
		if table.Name != policyRoutingTable {
			t.Fatalf("table name = %q, want %s", table.Name, policyRoutingTable)
		}
		if len(table.Sets) != 2 {
			t.Fatalf("ze_pr sets = %+v, want 2 (pg4_noc and pg6_noc)", table.Sets)
		}
		v4Set, v6Set := table.Sets[0], table.Sets[1]
		if v4Set.Name != "pg4_noc" || v4Set.Type != firewall.SetTypeIPv4 || v4Set.Flags != firewall.SetFlagInterval {
			t.Fatalf("v4 set = %+v, want pg4_noc ipv4 interval", v4Set)
		}
		if got := setElementValues(v4Set); got != "192.0.2.7/32,198.51.100.0/24" {
			t.Fatalf("pg4_noc elements = %q, want 192.0.2.7/32,198.51.100.0/24", got)
		}
		if v6Set.Name != "pg6_noc" || v6Set.Type != firewall.SetTypeIPv6 || v6Set.Flags != firewall.SetFlagInterval {
			t.Fatalf("v6 set = %+v, want pg6_noc ipv6 interval", v6Set)
		}
		if got := setElementValues(v6Set); got != "2001:db8:100::/48" {
			t.Fatalf("pg6_noc elements = %q, want 2001:db8:100::/48", got)
		}

		terms := policyTerms(t, table)
		wantNames := []string{"pbr-r1-1", "pbr-r1-2", "pbr-r1_v6-1", "pbr-r1_v6-2"}
		if len(terms) != len(wantNames) {
			t.Fatalf("terms = %d, want %d (%v)", len(terms), len(wantNames), wantNames)
		}
		for i, want := range wantNames {
			if terms[i].Name != want {
				t.Errorf("term %d name = %q, want %q", i, terms[i].Name, want)
			}
		}
		wantSets := []string{"pg4_noc", "pg4_noc", "pg6_noc", "pg6_noc"}
		for i, wantSet := range wantSets {
			inSet, ok := findSetMatch(terms[i].Matches)
			if !ok {
				t.Fatalf("term %d (%s) missing MatchInSet: %+v", i, terms[i].Name, terms[i].Matches)
			}
			if inSet.SetName != wantSet || inSet.MatchField != firewall.SetFieldSourceAddr {
				t.Errorf("term %d set match = %+v, want %s on source-address", i, inSet, wantSet)
			}
		}

		// Both IPv4 and IPv6 ip rules must be installed for the dual-family table action.
		if len(res.IPRules) != 2 {
			t.Fatalf("IPRules = %+v, want 2 (IPv4 and IPv6)", res.IPRules)
		}
		if res.IPRules[0].IsV6 || !res.IPRules[1].IsV6 {
			t.Errorf("IPRules families = (%v, %v), want (false, true)", res.IPRules[0].IsV6, res.IPRules[1].IsV6)
		}
		if res.IPRules[0].Table != 100 || res.IPRules[1].Table != 100 {
			t.Errorf("IPRules tables = (%d, %d), want (100, 100)", res.IPRules[0].Table, res.IPRules[1].Table)
		}
		if res.IPRules[0].Mark != res.IPRules[1].Mark {
			t.Errorf("IPRules marks differ: 0x%x vs 0x%x", res.IPRules[0].Mark, res.IPRules[1].Mark)
		}
	})

	t.Run("mixed group and bare host literal lowers to anonymous v4 set and single v6 compare", func(t *testing.T) {
		groups := policyGroupsSection(`"address-group":{` +
			`"noc":{"cidr":["198.51.100.0/24","2001:db8:100::/48"]}` +
			`}`)
		route := policyRouteWithLeaves(`"source-address":["@noc","192.0.2.7"]`)
		table := translatePolicyTable(t, route, groups)

		if len(table.Sets) != 0 {
			t.Fatalf("mixed list created named sets %+v, want none (anonymous set / masked compare)", table.Sets)
		}
		terms := table.Chains[0].Terms
		if len(terms) != 2 {
			t.Fatalf("terms = %d, want 2 (IPv4 and IPv6 twin)", len(terms))
		}
		if terms[0].Name != "steer-bypass" || terms[1].Name != "steer-bypass_v6" {
			t.Fatalf("term names = (%q, %q), want (steer-bypass, steer-bypass_v6)", terms[0].Name, terms[1].Name)
		}

		v4Match, ok := findSourceAddrMatch(terms[0].Matches)
		if !ok {
			t.Fatalf("IPv4 term missing MatchSourceAddress: %+v", terms[0].Matches)
		}
		wantV4 := []netip.Prefix{netip.MustParsePrefix("192.0.2.7/32"), netip.MustParsePrefix("198.51.100.0/24")}
		if len(v4Match.Prefixes) != len(wantV4) || v4Match.Prefixes[0] != wantV4[0] || v4Match.Prefixes[1] != wantV4[1] {
			t.Fatalf("IPv4 prefixes = %v, want %v", v4Match.Prefixes, wantV4)
		}

		v6Match, ok := findSourceAddrMatch(terms[1].Matches)
		if !ok {
			t.Fatalf("IPv6 term missing MatchSourceAddress: %+v", terms[1].Matches)
		}
		wantV6 := netip.MustParsePrefix("2001:db8:100::/48")
		if len(v6Match.Prefixes) != 1 || v6Match.Prefixes[0] != wantV6 {
			t.Fatalf("IPv6 prefixes = %v, want [%v]", v6Match.Prefixes, wantV6)
		}
	})

	t.Run("port group with ranges and 65535 builds pgp_web interval set", func(t *testing.T) {
		groups := policyGroupsSection(`"port-group":{` +
			`"web":{"port":["80","443","8080-8090","60000-65535"]},` +
			`"ssh":{"port":["22"]}` +
			`}`)
		table := translatePolicyTable(t, policyRouteWithLeaves(`"protocol":"tcp","destination-port":"@web","source-port":"@ssh"`), groups)

		if len(table.Sets) != 2 {
			t.Fatalf("ze_pr sets = %+v, want 2 (pgp_web and pgp_ssh)", table.Sets)
		}
		webSet, sshSet := table.Sets[0], table.Sets[1]
		if webSet.Name != "pgp_web" || webSet.Type != firewall.SetTypeInetService || webSet.Flags != firewall.SetFlagInterval {
			t.Fatalf("pgp_web = %+v, want inet-service interval set", webSet)
		}
		if got := setElementValues(webSet); got != "80,443,8080-8090,60000-65535" {
			t.Fatalf("pgp_web elements = %q, want 80,443,8080-8090,60000-65535", got)
		}
		if sshSet.Name != "pgp_ssh" || sshSet.Type != firewall.SetTypeInetService || sshSet.Flags != 0 {
			t.Fatalf("pgp_ssh = %+v, want inet-service scalar set (flags=0)", sshSet)
		}
		if got := setElementValues(sshSet); got != "22" {
			t.Fatalf("pgp_ssh elements = %q, want 22", got)
		}
		if len(table.Chains[0].Terms) != 1 {
			t.Fatalf("port group terms = %d, want 1", len(table.Chains[0].Terms))
		}
		var sawDestPort, sawSrcPort bool
		for _, m := range table.Chains[0].Terms[0].Matches {
			inSet, ok := m.(firewall.MatchInSet)
			if !ok {
				continue
			}
			if inSet.SetName == "pgp_web" && inSet.MatchField == firewall.SetFieldDestPort {
				sawDestPort = true
			}
			if inSet.SetName == "pgp_ssh" && inSet.MatchField == firewall.SetFieldSourcePort {
				sawSrcPort = true
			}
		}
		if !sawDestPort || !sawSrcPort {
			t.Fatalf("port group term matches = %+v, want MatchInSet(pgp_web, DestPort) and MatchInSet(pgp_ssh, SourcePort)",
				table.Chains[0].Terms[0].Matches)
		}
	})

	t.Run("destination-address @group lowers to SetFieldDestAddr and literal rule builds no sets", func(t *testing.T) {
		groups := policyGroupsSection(`"address-group":{"bypass":{"cidr":["192.0.2.0/24"]}}`)
		table := translatePolicyTable(t, policyRouteWithAddress(`"@bypass"`), groups)
		if len(table.Sets) != 1 || table.Sets[0].Name != "pg4_bypass" {
			t.Fatalf("ze_pr sets = %+v, want [pg4_bypass]", table.Sets)
		}
		inSet, ok := findSetMatch(table.Chains[0].Terms[0].Matches)
		if !ok || inSet.SetName != "pg4_bypass" || inSet.MatchField != firewall.SetFieldDestAddr {
			t.Fatalf("destination-address term match = %+v, want MatchInSet(pg4_bypass, SetFieldDestAddr)",
				table.Chains[0].Terms[0].Matches)
		}

		literalTable := translatePolicyTable(t, policyRouteWithAddress(`"192.0.2.0/24"`), groups)
		if len(literalTable.Sets) != 0 {
			t.Fatalf("literal-only rule built unexpected sets = %+v, want none", literalTable.Sets)
		}
	})

	t.Run("none, @quarantine, and @empty-comp lower to empty sets and never drop predicate", func(t *testing.T) {
		groups := policyGroupsSection(`"address-group":{` +
			`"quarantine":{"cidr":["none"]},` +
			`"empty-comp":{"cidr":["0.0.0.0/0"],"invert":"yes"}` +
			`}`)

		for _, tc := range []struct {
			name     string
			srcJSON  string
			wantSets []string
		}{
			{"literal none", `["none"]`, []string{firewall.EmptySetNameIPv4, firewall.EmptySetNameIPv6}},
			{"quarantine group", `"@quarantine"`, []string{firewall.EmptySetNameIPv4, firewall.EmptySetNameIPv6}},
			{"empty complement", `"@empty-comp"`, []string{firewall.EmptySetNameIPv4}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				table := translatePolicyTable(t, policyRouteWithLeaves(`"source-address":`+tc.srcJSON), groups)
				if len(table.Sets) != len(tc.wantSets) {
					t.Fatalf("sets = %+v, want %v", table.Sets, tc.wantSets)
				}
				for i, wantName := range tc.wantSets {
					if table.Sets[i].Name != wantName {
						t.Errorf("set %d name = %q, want %q", i, table.Sets[i].Name, wantName)
					}
					if len(table.Sets[i].Elements) != 0 {
						t.Errorf("set %q must be empty, got %+v", table.Sets[i].Name, table.Sets[i].Elements)
					}
				}
				terms := table.Chains[0].Terms
				if len(terms) != len(tc.wantSets) {
					t.Fatalf("terms = %d, want %d", len(terms), len(tc.wantSets))
				}
				for i, wantName := range tc.wantSets {
					inSet, ok := findSetMatch(terms[i].Matches)
					if !ok {
						t.Fatalf("term %d dropped its address predicate: %+v", i, terms[i].Matches)
					}
					if inSet.SetName != wantName || inSet.MatchField != firewall.SetFieldSourceAddr {
						t.Errorf("term %d match = %+v, want %s on source-address", i, inSet, wantName)
					}
				}
			})
		}
	})

	t.Run("unknown @missing refused naming policy address-group", func(t *testing.T) {
		groups := policyGroupsSection(`"address-group":{"other":{"cidr":["192.0.2.0/24"]}}`)
		err := verifyPolicyConfig([]sdk.ConfigSection{policyRouteWithAddress(`"@missing"`), groups})
		if err == nil {
			t.Fatal("verify accepted unknown @missing address group")
		}
		if !strings.Contains(err.Error(), "policy address-group") {
			t.Fatalf("verify error = %q, want it to name policy address-group", err)
		}
	})

	t.Run("wrong group kind refused", func(t *testing.T) {
		groups := policyGroupsSection(
			`"address-group":{"noc":{"cidr":["192.0.2.0/24"]}},` +
				`"port-group":{"web":{"port":["80","443"]}}`,
		)
		if err := verifyPolicyConfig([]sdk.ConfigSection{policyRouteWithLeaves(`"destination-port":"@noc"`), groups}); err == nil {
			t.Fatal("verify accepted an address-group on destination-port")
		} else if !strings.Contains(err.Error(), "port-group") {
			t.Fatalf("wrong-kind port error = %q, want port-group named", err)
		}

		if err := verifyPolicyConfig([]sdk.ConfigSection{policyRouteWithLeaves(`"source-port":"@noc"`), groups}); err == nil {
			t.Fatal("verify accepted an address-group on source-port")
		} else if !strings.Contains(err.Error(), "port-group") {
			t.Fatalf("wrong-kind source-port error = %q, want port-group named", err)
		}

		if err := verifyPolicyConfig([]sdk.ConfigSection{policyRouteWithAddress(`"@web"`), groups}); err == nil {
			t.Fatal("verify accepted a port-group on destination-address")
		} else if !strings.Contains(err.Error(), "policy address-group") {
			t.Fatalf("wrong-kind address error = %q, want policy address-group named", err)
		}
	})

	t.Run("disjoint address families and IPv4 next-hop narrowing", func(t *testing.T) {
		groups := policyGroupsSection(`"address-group":{` +
			`"v4only":{"cidr":["192.0.2.0/24"]},` +
			`"v6only":{"cidr":["2001:db8::/32"]},` +
			`"dual":{"cidr":["192.0.2.0/24","2001:db8::/32"]}` +
			`}`)

		// Disjoint source and destination families are refused.
		err := verifyPolicyConfig([]sdk.ConfigSection{
			policyRouteWithLeaves(`"source-address":"@v4only","destination-address":"@v6only"`),
			groups,
		})
		if err == nil {
			t.Fatal("verify accepted v4-only source with v6-only destination")
		}

		// IPv6-only source beside IPv4 next-hop is refused.
		v6NextHop := sdk.ConfigSection{
			Root: configRoot,
			Data: `{"policy":{"route":{"pbr":{"rule":{"r1":{"when":{"source-address":"@v6only"},"then":{"next-hop":"10.0.0.1","accept":""}}}}}}}`,
		}
		if err := verifyPolicyConfig([]sdk.ConfigSection{v6NextHop, groups}); err == nil {
			t.Fatal("verify accepted v6-only source with IPv4 next-hop")
		} else if !strings.Contains(err.Error(), "v6only") {
			t.Fatalf("v6NextHop error = %q, want group v6only named", err)
		}

		// Dual-family group beside IPv4 next-hop narrows to IPv4 only.
		dualNextHop := sdk.ConfigSection{
			Root: configRoot,
			Data: `{"policy":{"route":{"pbr":{"rule":{"r1":{"when":{"source-address":"@dual"},"then":{"next-hop":"10.0.0.1","accept":""}}}}}}}`,
		}
		res := translatePolicyResult(t, dualNextHop, groups)
		if len(res.Tables[0].Sets) != 1 || res.Tables[0].Sets[0].Name != "pg4_dual" {
			t.Fatalf("sets = %+v, want only pg4_dual for IPv4 next-hop", res.Tables[0].Sets)
		}
		if terms := policyTerms(t, res.Tables[0]); len(terms) != 1 {
			t.Fatalf("terms = %d, want 1 (narrowed to IPv4)", len(terms))
		}
		if len(res.IPRules) != 1 || res.IPRules[0].IsV6 {
			t.Fatalf("IPRules = %+v, want single IPv4 rule", res.IPRules)
		}
	})

	t.Run("group-only edit triggers reinstall and unrelated group edit skips reinstall", func(t *testing.T) {
		route := policyRouteWithLeaves(`"source-address":["@standby","10.0.0.0/8"],"destination-address":"@bypass"`)
		parse := func(policyBody string) []PolicyRoute {
			t.Helper()
			policies, err := verifyPolicySections([]sdk.ConfigSection{route, policyGroupsSection(policyBody)})
			if err != nil {
				t.Fatalf("verifyPolicySections: %v", err)
			}
			return policies
		}

		installed := parse(`"address-group":{` +
			`"standby":{},` +
			`"bypass":{"cidr":["192.0.2.10"]},` +
			`"other":{"cidr":["198.51.100.1"]}` +
			`}`)
		unrelatedEdit := parse(`"address-group":{` +
			`"standby":{},` +
			`"bypass":{"cidr":["192.0.2.10"]},` +
			`"other":{"cidr":["198.51.100.2"]}` +
			`}`)
		bypassEdit := parse(`"address-group":{` +
			`"standby":{},` +
			`"bypass":{"cidr":["192.0.2.20"]},` +
			`"other":{"cidr":["198.51.100.1"]}` +
			`}`)
		standbyEdit := parse(`"address-group":{` +
			`"standby":{"cidr":["192.0.2.7"]},` +
			`"bypass":{"cidr":["192.0.2.10"]},` +
			`"other":{"cidr":["198.51.100.1"]}` +
			`}`)

		result := &translationResult{}
		if !policiesUnchanged(result, installed, unrelatedEdit) {
			t.Fatal("editing an unreferenced policy group counted as a policy change")
		}
		if policiesUnchanged(result, installed, bypassEdit) {
			t.Fatal("editing a referenced lone group counted as unchanged")
		}
		if policiesUnchanged(result, installed, standbyEdit) {
			t.Fatal("populating a standby group in a mixed list counted as unchanged")
		}
		if policiesUnchanged(nil, nil, nil) {
			t.Fatal("with nothing installed, an install counted as unchanged")
		}

		// The state has no kernel and no firewall, so an install that touched one panics.
		state := &policyState{current: &policyInstall{policies: installed, result: result}}
		if err := state.install(unrelatedEdit, nil); err != nil {
			t.Fatalf("install over unchanged policies: %v", err)
		}
		if state.current.result != result {
			t.Fatal("install replaced installed result for an unrelated policy edit")
		}
	})

	t.Run("policy/route address leaf is not a service block", func(t *testing.T) {
		// Per the 2026-12-23 ruling, Ze never starts with a policy route left
		// out; a refusal inside policy/route leads to the earlier configuration.
		concretePath, service, matched := config.MatchServiceBlock("policy/route[pbr]/rule[r1]/when/source-address")
		if matched {
			t.Fatalf("MatchServiceBlock = (%q, %q, true), want no match",
				concretePath, service)
		}
	})
}

// TestPolicyOnlyDeliveryHasNoPolicies proves that delivering only the policy
// read root without policy/route never creates a route, and that omitting the
// policy section still allows literal rules while failing closed on @group.
//
// VALIDATES: Data Flow 2 delivery semantics for policy-routes.
// PREVENTS: a policy-only commit creating bogus routes or an omitted policy
// delivery silently keeping stale group membership.
func TestPolicyOnlyDeliveryHasNoPolicies(t *testing.T) {
	groups := policyGroupsSection(`"address-group":{"noc":{"cidr":["192.0.2.0/24"]}}`)
	policies, err := parsePolicySections([]sdk.ConfigSection{groups})
	if err != nil {
		t.Fatalf("parsePolicySections: %v", err)
	}
	if len(policies) != 0 {
		t.Fatalf("policy-only delivery produced policies %+v, want none", policies)
	}
	if hasPolicySection([]sdk.ConfigSection{groups}) {
		t.Fatal("hasPolicySection reported a policy/route section in a policy-only delivery")
	}
	if !hasPolicySection([]sdk.ConfigSection{groups, policyRouteWithAddress(`"192.0.2.0/24"`)}) {
		t.Fatal("hasPolicySection missed the policy/route section")
	}

	// Literal rules work when policy is omitted; @group fails closed.
	if err := verifyPolicyConfig([]sdk.ConfigSection{policyRouteWithAddress(`"192.0.2.7"`)}); err != nil {
		t.Fatalf("literal host without policy section must verify: %v", err)
	}
	if err := verifyPolicyConfig([]sdk.ConfigSection{policyRouteWithAddress(`"@noc"`)}); err == nil {
		t.Fatal("@noc without delivered policy section must fail closed")
	}
}

// TestTranslateRefusesUnresolvedGroupReference proves direct translate fails
// closed when a PolicyRoute names @group without prior policy resolution.
//
// VALIDATES: ensureResolvedPolicies fails closed on unresolved @group.
// PREVENTS: emitting a MatchInSet for a set ze_pr does not carry.
func TestTranslateRefusesUnresolvedGroupReference(t *testing.T) {
	policy := PolicyRoute{
		Name:  "steer",
		Rules: []PolicyRule{{Name: "bypass", Match: PolicyMatch{DestinationAddresses: []string{"@bypass"}}, Action: PolicyAction{Disposition: DispositionAccept}}},
	}
	_, err := newAllocator().translate([]PolicyRoute{policy})
	if err == nil {
		t.Fatal("translate accepted an unresolved @bypass group reference")
	}
	if !strings.Contains(err.Error(), "policy section was not delivered") {
		t.Fatalf("translate refused with %q, want missing policy delivery diagnostic", err)
	}
}

// TestPolicyTwinRuleNameCollisionRefused proves that a dual-family rule whose
// generated <rule>_v6 twin collides with an explicit rule name is refused at
// verify time.
//
// VALIDATES: twinRuleCollisionError guards generated IPv6 twin names.
// PREVENTS: silent counter merging or shadowing between explicit and twin rules.
func TestPolicyTwinRuleNameCollisionRefused(t *testing.T) {
	groups := policyGroupsSection(`"address-group":{"noc":{"cidr":["192.0.2.0/24","2001:db8::/32"]}}`)
	route := sdk.ConfigSection{
		Root: configRoot,
		Data: `{"policy":{"route":{"pbr":{"rule":{` +
			`"r1":{"when":{"source-address":"@noc"},"then":{"accept":{}}},` +
			`"r1_v6":{"when":{"protocol":"tcp"},"then":{"drop":{}}}` +
			`},"@rule":["r1","r1_v6"]}}}}`,
	}
	err := verifyPolicyConfig([]sdk.ConfigSection{route, groups})
	if err == nil {
		t.Fatal("verify accepted a dual-family rule colliding with explicit r1_v6")
	}
	if !strings.Contains(err.Error(), "r1_v6") {
		t.Fatalf("verify error = %q, want r1_v6 named", err)
	}
}

// VALIDATES: a list with an IPv4 and an IPv6 prefix written out is refused at the verify, on
// both address leaves, and the refusal names the policy, the rule and the leaf. The same two
// prefixes in one policy address-group are accepted.
// PREVENTS: a rule that takes the packets of one family alone and says nothing.
//
// MUTATION: ParseAddressList without refuseMixedAddressFamily accepts both lists.
func TestPolicyMixedLiteralFamiliesRefused(t *testing.T) {
	groups := policyGroupsSection(`"address-group":{"both":{"cidr":["192.0.2.0/24","2001:db8::/32"]}}`)
	for _, leaf := range []string{leafSourceAddr, leafDestAddr} {
		written := policyRouteWithLeaves(`"` + leaf + `":["192.0.2.0/24","2001:db8::/32"]`)
		_, err := verifyPolicySections([]sdk.ConfigSection{written, groups})
		requireRefusal(t, err, `policy route "steer"`, `rule "bypass"`, leaf+" mixes IPv4 and IPv6 members")

		grouped := policyRouteWithLeaves(`"` + leaf + `":["@both"]`)
		_, err = verifyPolicySections([]sdk.ConfigSection{grouped, groups})
		mustDo(t, err)
	}
}

// TestReplaceRulesDiffsIPv4AndIPv6 proves replaceRules treats IPv4 and IPv6
// fwmark rules as distinct entries so adding an IPv6 family to a policy group
// installs the IPv6 ip rule without touching the unchanged IPv4 ip rule.
//
// VALIDATES: ipRuleSpec.IsV6 participates in replaceRules diffing.
// PREVENTS: IPv6 ip rules being skipped as duplicates of IPv4 rules sharing
// the same mark, table, and priority.
func TestReplaceRulesDiffsIPv4AndIPv6(t *testing.T) {
	v4 := ipRuleSpec{Priority: 100, Mark: 0x50000, Mask: 0xFFFFFFFF, Table: 100}
	v6 := ipRuleSpec{Priority: 100, Mark: 0x50000, Mask: 0xFFFFFFFF, Table: 100, IsV6: true}
	old := &translationResult{IPRules: []ipRuleSpec{v4}}
	next := &translationResult{IPRules: []ipRuleSpec{v4, v6}}

	rec := &recordingDualRules{}
	if err := replaceRules(rec, old, next, tablesUnchanged); err != nil {
		t.Fatalf("replaceRules: %v", err)
	}
	if len(rec.addedRules) != 1 || rec.addedRules[0] != v6 {
		t.Fatalf("added = %+v, want only %+v", rec.addedRules, v6)
	}
	if len(rec.removedRules) != 0 {
		t.Fatalf("removed = %+v, want none", rec.removedRules)
	}
}

type recordingDualRules struct {
	addedRules, removedRules   []ipRuleSpec
	addedRoutes, removedRoutes []autoRouteSpec
}

func (r *recordingDualRules) applyAutoRoutes(routes []autoRouteSpec) error {
	r.addedRoutes = append(r.addedRoutes, routes...)
	return nil
}

func (r *recordingDualRules) applyIPRules(rules []ipRuleSpec) error {
	r.addedRules = append(r.addedRules, rules...)
	return nil
}

func (r *recordingDualRules) removeIPRules(rules []ipRuleSpec) error {
	r.removedRules = append(r.removedRules, rules...)
	return nil
}

func (r *recordingDualRules) removeAutoRoutes(routes []autoRouteSpec) error {
	r.removedRoutes = append(r.removedRoutes, routes...)
	return nil
}

func setElementValues(set firewall.Set) string {
	values := make([]string, 0, len(set.Elements))
	for _, element := range set.Elements {
		values = append(values, element.Value)
	}
	return strings.Join(values, ",")
}

func findSetMatch(matches []firewall.Match) (firewall.MatchInSet, bool) {
	for _, m := range matches {
		if in, ok := m.(firewall.MatchInSet); ok {
			return in, true
		}
	}
	return firewall.MatchInSet{}, false
}

func findSourceAddrMatch(matches []firewall.Match) (firewall.MatchSourceAddress, bool) {
	for _, m := range matches {
		if src, ok := m.(firewall.MatchSourceAddress); ok {
			return src, true
		}
	}
	return firewall.MatchSourceAddress{}, false
}
