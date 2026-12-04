// Design: docs/guide/route-policy.md -- prefix-list conditions
package filter_prefix

import (
	"fmt"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// TestPrefixListConditionMatchesLocRIB proves the Loc-RIB prefix-list condition
// gives the same single-prefix membership verdict as the BGP prefix-list
// condition. Independent expected decisions cover family, subnet and ge/le
// boundaries, including an unmatched prefix: neither side can pass by copying
// the other's mistake.
//
// VALIDATES: BGP and Loc-RIB prefix-list conditions agree on every boundary.
// PREVENTS: Divergence between BGP and Loc-RIB prefix-list matching.
func TestPrefixListConditionMatchesLocRIB(t *testing.T) {
	listCfg := map[string]any{"entry": map[string]any{
		"allow-10": map[string]any{"prefix": "10.0.0.0/8", "ge": "16", "le": "24"}}}
	resolve := func(name, listType string) (map[string]any, error) {
		if name == "protected" && listType == filterTypeName {
			return listCfg, nil
		}
		return nil, fmt.Errorf("unexpected lookup %s %q", listType, name)
	}
	routeCheck, err := compileRouteCondition("protected", resolve)
	if err != nil {
		t.Fatal(err)
	}
	chain := matchChain(t)
	for _, tc := range []struct {
		prefix string
		reject bool
	}{
		{"10.0.0.0/8", true},
		{"10.0.0.0/15", true},
		{"10.1.0.0/16", false},
		{"10.1.2.0/24", false},
		{"10.1.2.0/25", true},
		{"192.0.2.0/24", true},
		{"2001:db8::/32", true},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			prefix := netip.MustParsePrefix(tc.prefix)
			matched, evalErr := routeCheck(&ribpolicy.Route{Prefix: prefix})
			if evalErr != nil {
				t.Fatalf("Loc-RIB condition failed on %s: %v", prefix, evalErr)
			}
			address := prefix.Addr().AsSlice()
			nlri := append([]byte{byte(prefix.Bits())}, address[:(prefix.Bits()+7)/8]...)
			var attrs []byte
			if prefix.Addr().Is6() {
				nextHop := netip.MustParseAddr("2001:db8::1").As16()
				attrs = mpReach(2, 1, nextHop[:], nlri)
				nlri = nil
			}
			var view policyview.View
			view.Reset(bgpUpdate(t, nil, attrs, nlri), policyview.Session{})
			defer view.Clear()
			var sets policychain.RunSets
			outcome := chain.Run(&view, &sets)
			if outcome.Failed {
				t.Fatalf("BGP condition failed instead of judging %s", prefix)
			}
			bgpReject := outcome.Action == policychain.OutcomeReject
			localReject := !matched
			if localReject != tc.reject {
				t.Errorf("Loc-RIB reject = %v, want %v", localReject, tc.reject)
			}
			if bgpReject != tc.reject {
				t.Errorf("BGP reject = %v, want %v", bgpReject, tc.reject)
			}
		})
	}
}
