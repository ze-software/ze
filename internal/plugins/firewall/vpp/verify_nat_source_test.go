// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- exact-or-reject NAT44 source-address match refusal
// Related: nat_plan.go -- validateNATSourceMatches, validateNATDestMatches

package firewallvpp

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: spec-vpp-nat44-pool-ownership AC-15 -- under firewall backend vpp,
// snat, masquerade, and dnat terms carrying a source-address match are refused
// naming table, chain, term, reason, and the two-backend kernel fix (with dnat
// warning that deleting source-address opens the server to everyone); snat and
// masquerade with only output-interface in a family ip postrouting NAT chain
// are accepted.
// PREVENTS: silent widening of a source-scoped NAT rule on VPP NAT44.
func TestVerifyNATSourceMatchRefused(t *testing.T) {
	srcMatch := firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}}
	oifMatch := firewall.MatchOutputInterface{Name: "wan0"}
	ipNAT := func(chains ...firewall.Chain) []firewall.Table {
		return []firewall.Table{{Name: "nat", Family: firewall.FamilyIP, Chains: chains}}
	}

	refusedCases := []struct {
		name   string
		term   string
		action firewall.Action
	}{
		{
			name:   "snat with source address match",
			term:   "snat-lan",
			action: firewall.SNAT{Address: netip.MustParseAddr("198.51.100.1")},
		},
		{
			name:   "masquerade with source address match",
			term:   "masq-lan",
			action: firewall.Masquerade{},
		},
	}

	for _, tc := range refusedCases {
		t.Run(tc.name, func(t *testing.T) {
			tables := ipNAT(natChain(firewall.HookPostrouting, firewall.Term{
				Name:    tc.term,
				Matches: []firewall.Match{oifMatch, srcMatch},
				Actions: []firewall.Action{tc.action},
			}))

			err := Verify(tables)
			if err == nil {
				t.Fatalf("%s must be refused by backend vpp", tc.name)
			}
			oe, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("expected *opererr.Error in chain, got %T: %v", err, err)
			}
			msg := err.Error()
			for _, want := range []string{
				`table "nat"`,
				`chain "natchain"`,
				`term "` + tc.term + `"`,
				"source-address match is not supported",
				"translates every new connection that leaves by the interface",
				kernelFix,
			} {
				if !strings.Contains(msg, want) {
					t.Errorf("refusal missing %q:\n%s", want, msg)
				}
			}
			if !strings.Contains(oe.Fix(), kernelFix) {
				t.Errorf("fix = %q, want %q", oe.Fix(), kernelFix)
			}
		})
	}

	t.Run("snat without source match is accepted", func(t *testing.T) {
		tables := ipNAT(natChain(firewall.HookPostrouting, firewall.Term{
			Name:    "snat-all",
			Matches: []firewall.Match{oifMatch},
			Actions: []firewall.Action{firewall.SNAT{Address: netip.MustParseAddr("198.51.100.1")}},
		}))
		if err := Verify(tables); err != nil {
			t.Fatalf("snat without source match should be accepted, got %v", err)
		}
	})

	t.Run("masquerade without source match is accepted", func(t *testing.T) {
		tables := ipNAT(natChain(firewall.HookPostrouting, firewall.Term{
			Name:    "masq-all",
			Matches: []firewall.Match{oifMatch},
			Actions: []firewall.Action{firewall.Masquerade{}},
		}))
		if err := Verify(tables); err != nil {
			t.Fatalf("masquerade without source match should be accepted, got %v", err)
		}
	})

	t.Run("dnat with source match is refused", func(t *testing.T) {
		srcCh := natChain(firewall.HookPostrouting, firewall.Term{
			Name:    "out",
			Matches: []firewall.Match{oifMatch},
			Actions: []firewall.Action{firewall.Masquerade{}},
		})
		srcCh.Name = "srcnat"
		tables := ipNAT(srcCh, natChain(firewall.HookPrerouting, firewall.Term{
			Name: "dnat-scoped",
			Matches: []firewall.Match{
				firewall.MatchInputInterface{Name: "wan0"},
				firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}},
				srcMatch,
				firewall.MatchProtocol{Protocol: "tcp"},
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
			},
			Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.10"), Port: 8443}},
		}))
		err := Verify(tables)
		if err == nil {
			t.Fatal("dnat with source-address match must be refused by backend vpp")
		}
		for _, want := range []string{"source-address", "opens the server to everyone", kernelFix} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("dnat refusal missing %q:\n%s", want, err.Error())
			}
		}
	})
}
