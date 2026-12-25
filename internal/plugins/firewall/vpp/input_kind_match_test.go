package firewallvpp

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: spec-vrf-3-linux-instances AC-5 -- the VPP verifier refuses the match on
// the kind of the input device in a filter chain and in both sorts of NAT chain, and
// says which backend has it.
// PREVENTS: a VPP rule that leaves the match out and takes every packet, and a refusal
// that names a Go type.
func TestInputKindMatchReaders(t *testing.T) {
	kind := []firewall.Match{firewall.MatchInputInterfaceKind{Kind: "vrf"}}
	cases := map[string]struct {
		tables  []firewall.Table
		wantFix string
	}{
		"filter": {
			tables: simpleTable(baseChain(firewall.Term{
				Name: "t", Matches: kind, Actions: []firewall.Action{firewall.Accept{}},
			})),
			wantFix: "use backend kernel",
		},
		"masquerade": {
			tables: natTable(natChain(firewall.HookPostrouting, firewall.Term{
				Name: "t", Matches: kind, Actions: []firewall.Action{firewall.Masquerade{}},
			})),
			wantFix: kernelFix,
		},
		"dnat": {
			tables: natTable(natChain(firewall.HookPrerouting, firewall.Term{
				Name: "t", Matches: kind,
				Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("192.0.2.1"), Port: 80}},
			})),
			wantFix: kernelFix,
		},
	}
	for name, tc := range cases {
		err := Verify(tc.tables)
		if err == nil {
			t.Errorf("%s: the match is accepted", name)
			continue
		}
		for _, want := range []string{`input-interface kind "vrf"`, tc.wantFix} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal does not say %q: %v", name, want, err)
			}
		}
		if strings.Contains(err.Error(), "firewall.Match") {
			t.Errorf("%s: the refusal names a Go type: %v", name, err)
		}
	}
}
