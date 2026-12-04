// Design: docs/architecture/core-design.md — validated policy snapshots.

package filterapi

import (
	"testing"

	routepolicy "github.com/ze-software/ze/internal/component/policy"
)

// TestPolicyConstruction proves only named finals create configured policies,
// while zero/internal values retain absence and the IBGP acceptance contract.
func TestPolicyConstruction(t *testing.T) {
	for _, final := range []routepolicy.Final{0, 3, 255} {
		policy, err := NewPolicy(nil, final)
		if err == nil || policy.Configured() {
			t.Fatalf("NewPolicy(%d) = %+v, %v; want refusal and absent value", final, policy, err)
		}
	}
	for _, final := range []routepolicy.Final{routepolicy.FinalAccept, routepolicy.FinalReject} {
		policy, err := NewPolicy(nil, final)
		if err != nil {
			t.Fatal(err)
		}
		if !policy.Configured() || policy.Final() != final || policy.AcceptsAtEnd(true) != (final == routepolicy.FinalAccept) {
			t.Fatalf("explicit empty policy lost final %d: %+v", final, policy)
		}
		refs := []routepolicy.Ref{{Name: "test:one", Inactive: true}}
		replaced := policy.WithFilters(refs)
		if len(policy.Filters()) != 0 || replaced.Final() != final || &replaced.Filters()[0] != &refs[0] {
			t.Fatal("WithFilters changed the original, lost final, or copied borrowed refs")
		}
	}
	for _, policy := range []Policy{{}, InternalPolicy([]routepolicy.Ref{{Name: "automatic"}})} {
		if policy.Configured() || policy.Final() != 0 || !policy.AcceptsAtEnd(false) || policy.AcceptsAtEnd(true) {
			t.Fatalf("absent operator policy changed behavior: %+v", policy)
		}
	}
}

// TestPolicyVerdictAtExhaustion checks every operator final against both known
// session types, including automatic and inactive references that imply no policy.
func TestPolicyVerdictAtExhaustion(t *testing.T) {
	for _, refs := range [][]routepolicy.Ref{nil, {{Name: "automatic"}}, {{Name: "off", Inactive: true}}} {
		for _, final := range []routepolicy.Final{0, routepolicy.FinalAccept, routepolicy.FinalReject} {
			policy := InternalPolicy(refs)
			if final != 0 {
				var err error
				policy, err = NewPolicy(refs, final)
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, external := range []bool{false, true} {
				want := final == routepolicy.FinalAccept || final == 0 && !external
				if got := policy.AcceptsAtEnd(external); got != want {
					t.Errorf("final=%d external=%v refs=%v: accept=%v want=%v", final, external, refs, got, want)
				}
			}
		}
	}
}

// TestPolicyNamesExternalFilter proves the match a bgp:filter-definition-changed
// notice uses (AC-8): an active external text ref matches its own plugin and
// filter only, an inactive or in-process ref never matches, and a policy with a
// library chain answers from the chain's members, not from its text refs.
//
// VALIDATES: the reactor raises the watermark only on peers that run the
// changed member.
// PREVENTS: an inactive ref, a namesake filter of another plugin, or a text ref
// the library replaced re-judging a peer whose decisions did not change.
func TestPolicyNamesExternalFilter(t *testing.T) {
	text, err := NewPolicy([]routepolicy.Ref{
		{Name: "bgp-filter-community:EXPORT"},
		{Name: "bgp-filter-family:OFF", Inactive: true},
		{Name: "loop-detection"},
		{Name: "bgp-filter-remove-private-as:BOUND"},
	}, routepolicy.FinalAccept)
	if err != nil {
		t.Fatal(err)
	}
	text = text.WithBoundFilters(text.Filters(), []bool{false, false, false, true})
	library := text.WithLibrary(namingLibraryChain{"bgp-role", "otc-egress"})
	cases := []struct {
		name           string
		policy         Policy
		plugin, filter string
		want           bool
	}{
		{"active external ref", text, "bgp-filter-community", "EXPORT", true},
		{"same filter of another plugin", text, "bgp-filter-family", "EXPORT", false},
		{"another filter of the same plugin", text, "bgp-filter-community", "OTHER", false},
		{"inactive ref", text, "bgp-filter-family", "OFF", false},
		{"in-process ref", text, "bgp-filter-remove-private-as", "BOUND", false},
		{"ref without plugin", text, "", "loop-detection", false},
		{"absent policy", Policy{}, "bgp-filter-community", "EXPORT", false},
		{"library member", library, "bgp-role", "otc-egress", true},
		{"text ref the library replaced", library, "bgp-filter-community", "EXPORT", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.policy.NamesExternalFilter(tc.plugin, tc.filter); got != tc.want {
				t.Fatalf("NamesExternalFilter(%q, %q) = %v, want %v", tc.plugin, tc.filter, got, tc.want)
			}
		})
	}
}
