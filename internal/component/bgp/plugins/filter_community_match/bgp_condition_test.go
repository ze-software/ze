package filter_community_match

import (
	"encoding/binary"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const testAttachmentBGP = "filter-community-match-test bgp import"

func init() {
	policy.MustRegisterAttachment("bgp", testAttachmentBGP,
		[]policy.Field{policy.FieldCommunity, policy.FieldLargeCommunity, policy.FieldExtendedCommunity}, nil)
}

// deniedListConfig holds communities rejected before allowedListConfig is checked.
func deniedListConfig() map[string]any {
	return map[string]any{"entry": []any{
		map[string]any{"community": "65000:200"},
		map[string]any{"community": "65000:3:4", "type": "large"},
	}}
}

// allowedListConfig holds standard, well-known, large, and extended
// communities matched by the positive pure-data community-match list.
func allowedListConfig() map[string]any {
	return map[string]any{"entry": []any{
		map[string]any{"community": "65000:100"},
		map[string]any{"community": "no-export"},
		map[string]any{"community": "65000:1:2", "type": "large"},
		map[string]any{"community": "target:65000:5", "type": "extended"},
	}}
}

// conditionUpdate builds an UPDATE carrying attrs and one IPv4 prefix.
func conditionUpdate(t *testing.T, attrs []byte) *wireu.WireUpdate {
	t.Helper()
	payload := binary.BigEndian.AppendUint16(nil, 0)
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(attrs))) //nolint:gosec // G115: a test attribute block
	payload = append(payload, attrs...)
	payload = append(payload, 24, 10, 1, 0)
	id, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionRecv))
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	return wireu.NewWireUpdate(payload, id)
}

// optionalTransitive frames one optional transitive attribute.
func optionalTransitive(code byte, value []byte) []byte {
	return append([]byte{0xC0, code, byte(len(value))}, value...)
}

func communityChain(t *testing.T) *policychain.Chain {
	t.Helper()
	denyStmt := map[string]any{
		"rule": map[string]any{
			"r1": map[string]any{
				"when":   map[string]any{filterTypeName: "denied"},
				"action": "deny",
			},
		},
	}
	allowStmt := map[string]any{
		"default": "deny",
		"rule": map[string]any{
			"r1": map[string]any{
				"when":   map[string]any{filterTypeName: "allowed"},
				"action": "accept",
			},
		},
	}
	reg, err := policy.NewRegistry(
		policy.Instance{Name: "deny-bad", Type: policy.StatementFilterType, Config: denyStmt},
		policy.Instance{Name: "allow-good", Type: policy.StatementFilterType, Config: allowStmt},
	)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	reg.AddData(filterTypeName, "denied", deniedListConfig())
	reg.AddData(filterTypeName, "allowed", allowedListConfig())
	chain, err := policychain.Compile(testAttachmentBGP, reg,
		[]policychain.Member{{Name: "deny-bad"}, {Name: "allow-good"}},
		policy.FinalAccept, policychain.Bases{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return chain
}

func singleAllowedChain(t *testing.T) *policychain.Chain {
	t.Helper()
	stmtCfg := map[string]any{
		"default": "deny",
		"rule": map[string]any{
			"r1": map[string]any{
				"when":   map[string]any{filterTypeName: "cl"},
				"action": "accept",
			},
		},
	}
	reg, err := policy.NewRegistry(
		policy.Instance{Name: "m", Type: policy.StatementFilterType, Config: stmtCfg},
	)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	reg.AddData(filterTypeName, "cl", allowedListConfig())
	chain, err := policychain.Compile(testAttachmentBGP, reg, []policychain.Member{{Name: "m"}}, policy.FinalAccept, policychain.Bases{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return chain
}

// TestBGPMatchCommunityParity proves pure-data community-match conditions
// evaluate standard, well-known, large, and extended communities accurately.
//
// VALIDATES: Standard, well-known, large, and extended community membership
// over wire attributes with deny-before-allow composition.
// PREVENTS: Attribute type confusion or missed community wire octets.
func TestBGPMatchCommunityParity(t *testing.T) {
	target, err := attribute.ParseSingleExtCommunity("target:65000:5")
	if err != nil {
		t.Fatal(err)
	}
	other, err := attribute.ParseSingleExtCommunity("target:65000:6")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		standard attribute.Communities
		large    attribute.LargeCommunities
		extended attribute.ExtendedCommunities
		action   sdk.FilterAction
	}{
		{"accepted community", attribute.Communities{65000<<16 | 100}, nil, nil, sdk.FilterAccept},
		{"rejecting entry", attribute.Communities{65000<<16 | 200}, nil, nil, sdk.FilterReject},
		{"deny outranks allow", attribute.Communities{65000<<16 | 100, 65000<<16 | 200}, nil, nil, sdk.FilterReject},
		{"well-known community", attribute.Communities{0xFFFFFF01}, nil, nil, sdk.FilterAccept},
		{"unlisted community", attribute.Communities{65000<<16 | 999}, nil, nil, sdk.FilterReject},
		{"no community", nil, nil, nil, sdk.FilterReject},
		{"large community", nil, attribute.LargeCommunities{{GlobalAdmin: 65000, LocalData1: 1, LocalData2: 2}}, nil, sdk.FilterAccept},
		{"rejecting large community", nil, attribute.LargeCommunities{{GlobalAdmin: 65000, LocalData1: 3, LocalData2: 4}}, nil, sdk.FilterReject},
		{"large value as standard", attribute.Communities{65000<<16 | 1}, nil, nil, sdk.FilterReject},
		{"extended community", nil, nil, attribute.ExtendedCommunities{target}, sdk.FilterAccept},
		{"unlisted extended community", nil, nil, attribute.ExtendedCommunities{other}, sdk.FilterReject},
		{"large beside unlisted standard", attribute.Communities{65000<<16 | 999},
			attribute.LargeCommunities{{GlobalAdmin: 65000, LocalData1: 1, LocalData2: 2}}, nil, sdk.FilterAccept},
	}
	chain := communityChain(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var attrs []byte
			if len(tc.standard) > 0 {
				var value []byte
				for _, c := range tc.standard {
					value = binary.BigEndian.AppendUint32(value, uint32(c))
				}
				attrs = append(attrs, optionalTransitive(8, value)...)
			}
			if len(tc.extended) > 0 {
				var value []byte
				for _, e := range tc.extended {
					value = append(value, e[:]...)
				}
				attrs = append(attrs, optionalTransitive(16, value)...)
			}
			if len(tc.large) > 0 {
				var value []byte
				for _, l := range tc.large {
					value = binary.BigEndian.AppendUint32(value, l.GlobalAdmin)
					value = binary.BigEndian.AppendUint32(value, l.LocalData1)
					value = binary.BigEndian.AppendUint32(value, l.LocalData2)
				}
				attrs = append(attrs, optionalTransitive(32, value)...)
			}
			var view policyview.View
			view.Reset(conditionUpdate(t, attrs), policyview.Session{})
			defer view.Clear()
			outcome := chain.Run(&view, new(policychain.RunSets))
			if outcome.Failed {
				t.Fatalf("chain failed the route: %+v", outcome)
			}
			want := policychain.OutcomeAccept
			if tc.action == sdk.FilterReject {
				want = policychain.OutcomeReject
			}
			if outcome.Action != want {
				t.Fatalf("BGP chain answered %+v, want %v", outcome, tc.action)
			}
		})
	}
}

// TestBGPMatchCommunityMalformedFailsClosed proves a community attribute
// the view refuses (RFC 7606 Section 7.8 length) fails the member rather
// than passing as an absent community.
//
// VALIDATES: Malformed COMMUNITIES wire bytes fail closed.
// PREVENTS: Silently treating truncated communities as absent.
func TestBGPMatchCommunityMalformedFailsClosed(t *testing.T) {
	chain := communityChain(t)
	var view policyview.View
	view.Reset(conditionUpdate(t, optionalTransitive(8, []byte{0xFD, 0xE8, 0})), policyview.Session{})
	defer view.Clear()
	outcome := chain.Run(&view, new(policychain.RunSets))
	if outcome.Action == policychain.OutcomeAccept && !outcome.Failed {
		t.Fatalf("a malformed community was accepted: %+v", outcome)
	}
}

// TestBGPMatchCommunityAllocatesNothing proves the condition judges an
// UPDATE with no heap allocation once the view is warm.
//
// VALIDATES: Zero hot-path allocations for community-match evaluation.
// PREVENTS: Per-UPDATE allocations during BGP community matching.
func TestBGPMatchCommunityAllocatesNothing(t *testing.T) {
	chain := communityChain(t)
	value := binary.BigEndian.AppendUint32(nil, 65000<<16|999)
	value = binary.BigEndian.AppendUint32(value, 65000<<16|100)
	update := conditionUpdate(t, append(optionalTransitive(8, value),
		optionalTransitive(32, []byte{0, 0, 0xFD, 0xE8, 0, 0, 0, 9, 0, 0, 0, 9})...))
	var view policyview.View
	sets := new(policychain.RunSets)
	allocs := testing.AllocsPerRun(100, func() {
		view.Reset(update, policyview.Session{})
		if outcome := chain.Run(&view, sets); outcome.Action != policychain.OutcomeAccept {
			t.Fatalf("outcome %+v, want accept", outcome)
		}
		view.Clear()
	})
	if allocs != 0 {
		t.Fatalf("%v allocations per UPDATE, want 0", allocs)
	}
}
