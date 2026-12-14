// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the VPP verifier refuses the destination-local match
// Related: verify.go -- the match switch under test

package firewallvpp

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestVPPVerifierRefusesLocalDestination proves the VPP verifier refuses the
// destination-local match, which a VPP ACL cannot express, with a message that
// names the match and the backend that can carry it. The control is the same
// term without the match, which the verifier accepts, so the refusal is tied
// to the match and not to the term around it.
func TestVPPVerifierRefusesLocalDestination(t *testing.T) {
	term := func(matches ...firewall.Match) []firewall.Table {
		return simpleTable(baseChain(firewall.Term{
			Name:    "published",
			Matches: matches,
			Actions: []firewall.Action{firewall.Accept{}},
		}))
	}
	port := firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 6379, Hi: 6379}}}
	protocol := firewall.MatchProtocol{Protocol: "tcp"}

	if err := Verify(term(protocol, port)); err != nil {
		t.Fatalf("control: the term without destination-local was refused: %v", err)
	}
	err := Verify(term(protocol, port, firewall.MatchDestinationLocal{}))
	if err == nil {
		t.Fatal("a term with destination-local was accepted by the vpp verifier")
	}
	for _, want := range []string{"destination-local", "backend vpp", "use backend kernel"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not say %q", err.Error(), want)
		}
	}

	// The use that matters: a destination translation in a base NAT chain. The
	// refusal must be the one that names the leaf, never the generic arm that
	// names a Go type.
	const natConfig = `{"firewall":{"table":{"nat":{"family":"ip","chain":{"prerouting":{` +
		`"type":"nat","hook":"prerouting","priority":"-100","policy":"accept",` +
		`"term":{"published":{"when":{"protocol":"tcp","destination-port":"6379","destination-local":""},` +
		`"then":{"dnat":{"to":"192.0.2.10:6379"}}}}}}}}}}`
	nat, err := firewall.ParseFirewallConfig(natConfig, policygroup.FromSection(map[string]any{}))
	if err != nil {
		t.Fatalf("parse the translation: %v", err)
	}
	err = Verify(nat)
	if err == nil {
		t.Fatal("a destination translation with destination-local was accepted by the vpp verifier")
	}
	if !strings.Contains(err.Error(), "destination-local match not supported with dnat by backend vpp") {
		t.Fatalf("the NAT refusal does not name the destination-local match: %v", err)
	}
}

// TestVerifyRejectsPolicyGroupSets proves the VPP verifier rejects firewall
// tables parsed from policy group terms (lone @group named sets for address,
// port, and interface groups, plus multi-prefix mixed lists) at commit time
// while accepting the same term with a single literal prefix.
//
// VALIDATES: spec-address-group-consumers-1-forwarding A-3 -- VPP refuses
// policy group sets and multi-prefix anonymous sets at verify.
// PREVENTS: a policy-group rule passing VPP commit verify and failing only
// when programmed into the data plane.
func TestVerifyRejectsPolicyGroupSets(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"trusted": map[string]any{
				"cidr": []any{"10.0.0.0/8", "192.0.2.0/24"},
			},
		},
		"port-group": map[string]any{
			"web": map[string]any{
				"port": []any{"80", "443"},
			},
		},
		"interface-group": map[string]any{
			"uplinks": map[string]any{
				"interface": []any{"eth0", "eth1"},
			},
		},
	})

	wrapTable := func(whenJSON string) string {
		return `{"firewall":{"table":{"edge":{"family":"ip","chain":{"input":{` +
			`"type":"filter","hook":"input","priority":"0","policy":"drop",` +
			`"term":{"allow":{"when":{` + whenJSON + `},"then":{"accept":""}}}}}}}}}`
	}

	// Positive control: single literal prefix is accepted by VPP Verify.
	controlTables, err := firewall.ParseFirewallConfig(wrapTable(`"source-address":"192.0.2.0/24"`), groups)
	if err != nil {
		t.Fatalf("control parse: %v", err)
	}
	if err := Verify(controlTables); err != nil {
		t.Fatalf("control single-prefix term refused by VPP Verify: %v", err)
	}

	cases := []struct {
		name string
		when string
	}{
		{"lone address group", `"source-address":"@trusted"`},
		{"mixed address list", `"source-address":["@trusted","198.51.100.1"]`},
		{"port group", `"protocol":"tcp","destination-port":"@web"`},
		{"interface group", `"input-interface":"@uplinks"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tables, err := firewall.ParseFirewallConfig(wrapTable(tc.when), groups)
			if err != nil {
				t.Fatalf("parse %s: %v", tc.name, err)
			}
			if err := Verify(tables); err == nil {
				t.Fatalf("VPP Verify accepted %s, want refusal", tc.name)
			}
		})
	}
}
