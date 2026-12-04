// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Commit-time rejection matrix
// Related: verify.go -- verifyOnePrefix

package firewallvpp

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

func twoPrefixes() []netip.Prefix {
	return []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.0.2.0/24")}
}

// VALIDATES: the VPP verifier refuses an address match carrying a list of
// prefixes, in a filter chain and in a dnat term, with an operator error
// naming the leaf and the prefix count; one prefix stays accepted.
// PREVENTS: a VPP ACL rule built from the first prefix of a list only.
func TestVerifyRejectsAddressList(t *testing.T) {
	filter := []struct {
		name  string
		match firewall.Match
		leaf  string
	}{
		{"source list", firewall.MatchSourceAddress{Prefixes: twoPrefixes()}, "source-address with 2 prefixes"},
		{"destination list", firewall.MatchDestinationAddress{Prefixes: twoPrefixes()}, "destination-address with 2 prefixes"},
	}
	for _, tc := range filter {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(simpleTable(baseChain(firewall.Term{
				Name:    "list",
				Matches: []firewall.Match{tc.match},
				Actions: []firewall.Action{firewall.Accept{}},
			})))
			if err == nil {
				t.Fatal("address list accepted by backend vpp")
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("error %v is not an operator error", err)
			}
			if !strings.Contains(err.Error(), tc.leaf) {
				t.Errorf("error = %v, want it to name %q", err, tc.leaf)
			}
		})
	}

	dnat := natTable(natChain(firewall.HookPrerouting, firewall.Term{
		Name: "dnat-list",
		Matches: []firewall.Match{
			firewall.MatchProtocol{Protocol: "tcp"},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}},
			firewall.MatchDestinationAddress{Prefixes: twoPrefixes()},
		},
		Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.1"), Port: 8080}},
	}))
	if err := Verify(dnat); err == nil || !strings.Contains(err.Error(), "destination-address with 2 prefixes") {
		t.Errorf("dnat term with an address list: err = %v, want the list refusal", err)
	}

	one := simpleTable(baseChain(firewall.Term{
		Name:    "one",
		Matches: []firewall.Match{firewall.MatchSourceAddress{Prefixes: twoPrefixes()[:1]}},
		Actions: []firewall.Action{firewall.Accept{}},
	}))
	if err := Verify(one); err != nil {
		t.Errorf("one prefix refused by backend vpp: %v", err)
	}
}
