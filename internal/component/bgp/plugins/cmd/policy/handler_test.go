// VALIDATES: the policy command's pure argument/selector helpers —
// isPolicyTestKeyword, parsePolicyTestArgs (direction/filter/hex/source-asn4 with
// every error branch), filterPeersByPolicySelector (wildcard/IP/name/asN), and
// toFilterRefs (inactive: and type:name canonical parsing).
// PREVENTS: a mis-parsed policy-test invocation, a selector matching the wrong
// peers, or a filter reference losing its inactive marker.

package policy

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestIsPolicyTestKeyword(t *testing.T) {
	for _, kw := range []string{"import", "export", "filter", "update", "source-asn4", "IMPORT", "Export"} {
		if !isPolicyTestKeyword(kw) {
			t.Errorf("isPolicyTestKeyword(%q) = false, want true", kw)
		}
	}
	for _, kw := range []string{"", "peer1", "10.0.0.1", "as65001", "importer"} {
		if isPolicyTestKeyword(kw) {
			t.Errorf("isPolicyTestKeyword(%q) = true, want false", kw)
		}
	}
}

func TestParsePolicyTestArgs(t *testing.T) {
	got, err := parsePolicyTestArgs([]string{"import", "update", "DEADBEEF"})
	if err != nil || got.direction != "import" || got.filter != "" || got.hexPayload != "DEADBEEF" || !got.asn4 {
		t.Errorf("happy path = (%q,%q,%q,%v,%v), want (import,,DEADBEEF,true,nil)", got.direction, got.filter, got.hexPayload, got.asn4, err)
	}

	got, err = parsePolicyTestArgs([]string{"export", "filter", "myf", "update", "hex", "CAFE"})
	if err != nil || got.filter != "myf" || got.hexPayload != "CAFE" {
		t.Errorf("filter+update-hex = (%q,%q,%v), want (myf,CAFE,nil)", got.filter, got.hexPayload, err)
	}

	got, err = parsePolicyTestArgs([]string{"import", "update", "AA", "source-asn4", "false"})
	if err != nil || got.asn4 {
		t.Errorf("source-asn4 false = (%v,%v), want (false,nil)", got.asn4, err)
	}

	for _, tc := range []struct {
		name string
		args []string
		want error
	}{
		{"missing direction", []string{"update", "AA"}, errMissingDirection},
		{"missing update hex", []string{"import"}, errMissingUpdateHex},
		{"missing filter name", []string{"import", "filter"}, errMissingFilterName},
		{"missing asn4 value", []string{"import", "update", "AA", "source-asn4"}, errMissingASN4Value},
		{"invalid asn4 value", []string{"import", "update", "AA", "source-asn4", "maybe"}, errInvalidASN4Value},
	} {
		if _, err := parsePolicyTestArgs(tc.args); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}

	// An unexpected token yields a descriptive (non-sentinel) error.
	if _, err := parsePolicyTestArgs([]string{"import", "bogus"}); err == nil || !strings.Contains(err.Error(), "unexpected token") {
		t.Errorf("unexpected token err = %v, want contains 'unexpected token'", err)
	}
}

func TestFilterPeersByPolicySelector(t *testing.T) {
	peers := []plugin.PeerInfo{
		{Address: netip.MustParseAddr("10.0.0.1"), Name: "alpha", PeerAS: rpc.RemoteASOf(65001)},
		{Address: netip.MustParseAddr("10.0.0.2"), Name: "beta", PeerAS: rpc.RemoteASOf(65002)},
		{Address: netip.MustParseAddr("10.0.0.3"), Name: "gamma", PeerAS: rpc.RemoteASOf(65001)},
	}

	if got := filterPeersByPolicySelector(peers, "*"); len(got) != 3 {
		t.Errorf("wildcard returned %d peers, want 3", len(got))
	}
	if got := filterPeersByPolicySelector(peers, "10.0.0.2"); len(got) != 1 || got[0].Name != "beta" {
		t.Errorf("IP selector = %v, want [beta]", got)
	}
	if got := filterPeersByPolicySelector(peers, "gamma"); len(got) != 1 || got[0].Name != "gamma" {
		t.Errorf("name selector = %v, want [gamma]", got)
	}
	if got := filterPeersByPolicySelector(peers, "as65001"); len(got) != 2 {
		t.Errorf("asN selector matched %d peers, want 2", len(got))
	}
	if got := filterPeersByPolicySelector(peers, "nope"); got != nil {
		t.Errorf("unknown selector = %v, want nil", got)
	}
}

func TestToFilterRefs(t *testing.T) {
	if got := toFilterRefs(nil); got != nil {
		t.Errorf("empty = %v, want nil", got)
	}
	refs := toFilterRefs([]string{"community:in-filter", "inactive:aspath:out-filter"})
	if len(refs) != 2 {
		t.Fatalf("len = %d, want 2", len(refs))
	}
	// "type:name" keeps the name after the colon; canonical is preserved.
	if refs[0].Name != "in-filter" || refs[0].Canonical != "community:in-filter" {
		t.Errorf("ref0 = %+v, want {in-filter, community:in-filter}", refs[0])
	}
	// "inactive:type:name" keeps the inactive marker in the display name.
	if refs[1].Name != "inactive:out-filter" || refs[1].Canonical != "inactive:aspath:out-filter" {
		t.Errorf("ref1 = %+v, want {inactive:out-filter, inactive:aspath:out-filter}", refs[1])
	}
}

// TestPolicySelectorReadsEveryNotation proves the `AS<n>` peer selector takes
// the AS number in any RFC 5396 spelling.
//
// VALIDATES: filterPeersByPolicySelector reads asplain, asdot and asdot+.
// PREVENTS: `show bgp policy AS1.10` selecting no peer while `AS65546`
// selects two.
func TestPolicySelectorReadsEveryNotation(t *testing.T) {
	peers := []plugin.PeerInfo{
		{Address: netip.MustParseAddr("10.0.0.1"), Name: "alpha", PeerAS: rpc.RemoteASOf(65546)},
		{Address: netip.MustParseAddr("10.0.0.2"), Name: "beta", PeerAS: rpc.RemoteASOf(65002)},
		{Address: netip.MustParseAddr("10.0.0.3"), Name: "gamma", PeerAS: rpc.RemoteASOf(65546)},
	}
	for _, selector := range []string{"AS65546", "as65546", "AS1.10", "as1.10"} {
		got := filterPeersByPolicySelector(peers, selector)
		if len(got) != 2 {
			t.Errorf("selector %q returned %d peers (%v), want 2", selector, len(got), got)
		}
	}
	// A token that names no AS number selects nothing rather than everything.
	if got := filterPeersByPolicySelector(peers, "AS1.99999"); len(got) != 0 {
		t.Errorf("selector AS1.99999 returned %v, want none", got)
	}
}

// TestPolicyChainFinalDisplay preserves configured empty directions in JSON
// while distinguishing absent policy and automatic-only references.
func TestPolicyChainFinalDisplay(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy *plugin.PolicyInfo
		want   string
	}{
		{name: "absent", want: "null"},
		{name: "empty accept", policy: &plugin.PolicyInfo{Final: "accept"}, want: `{"filters":null,"final":"accept"}`},
		{name: "empty reject", policy: &plugin.PolicyInfo{Final: "reject"}, want: `{"filters":null,"final":"reject"}`},
		{name: "automatic", policy: &plugin.PolicyInfo{Filters: []string{"rfc:no-self-as"}}, want: `{"filters":[{"name":"no-self-as","canonical":"rfc:no-self-as"}]}`},
		{name: "inactive", policy: &plugin.PolicyInfo{Filters: []string{"inactive:plug:SKIP"}, Final: "reject"}, want: `{"filters":[{"name":"inactive:SKIP","canonical":"inactive:plug:SKIP"}],"final":"reject"}`},
		{name: "rfc8212 default", policy: &plugin.PolicyInfo{Final: "reject", FinalSource: "rfc8212"}, want: `{"filters":null,"final":"reject","final-source":"rfc8212"}`},
		{name: "automatic rfc8212 default", policy: &plugin.PolicyInfo{Filters: []string{"rfc:no-self-as"}, Final: "reject", FinalSource: "rfc8212"}, want: `{"filters":[{"name":"no-self-as","canonical":"rfc:no-self-as"}],"final":"reject","final-source":"rfc8212"}`},
		{name: "undetermined", policy: &plugin.PolicyInfo{Final: "undetermined"}, want: `{"filters":null,"final":"undetermined"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(toPolicyChain(tc.policy))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("policy JSON = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestPolicyChainAnnotatesStatements proves `show policy chain` tags configured
// statement members with `type: "statement"` while leaving built-in and
// external filter refs clean.
//
// VALIDATES: spec-policy-composable-statement-rules AC-11 (`show policy chain`).
// PREVENTS: Statement chain members missing their type annotation in `show policy chain`.
func TestPolicyChainAnnotatesStatements(t *testing.T) {
	cfgTree := map[string]any{
		"policy": map[string]any{
			"statement": map[string]any{
				"SAFETY-IN": map[string]any{},
				"ISP1-IN":   map[string]any{},
			},
		},
	}
	names := configuredStatementNames(cfgTree)
	chain := annotateStatementChain(toPolicyChain(&plugin.PolicyInfo{
		Filters: []string{"SAFETY-IN", "statement:ISP1-IN", "next-hop:auto"},
		Final:   "reject",
	}), names)
	if len(chain.Filters) != 3 {
		t.Fatalf("len(Filters) = %d, want 3", len(chain.Filters))
	}
	if chain.Filters[0].Type != "statement" || chain.Filters[1].Type != "statement" {
		t.Fatalf("expected statement types on first two filters, got %+v", chain.Filters)
	}
	if chain.Filters[2].Type != "" {
		t.Fatalf("built-in next-hop:auto must not be annotated as statement: %+v", chain.Filters[2])
	}
}

// TestPolicyDryRunStatementTraceAndGroupsJSON proves PolicyDryRunResult
// marshals per-rule traces and split groups with the expected JSON keys.
//
// VALIDATES: spec-policy-composable-statement-rules AC-11 (`show policy test`).
// PREVENTS: Regression in JSON key names for per-rule trace entries and split groups.
func TestPolicyDryRunStatementTraceAndGroupsJSON(t *testing.T) {
	res := &plugin.PolicyDryRunResult{
		Direction: "import",
		Peer:      "192.0.2.2",
		Action:    "modify",
		Trace: []plugin.PolicyTraceEntry{{
			Filter:    "ISP1-IN",
			Canonical: "ISP1-IN",
			Action:    "modify",
			Rules: []plugin.PolicyRuleTrace{{
				Statement: "ISP1-IN",
				Rule:      "default-route",
				Matched:   true,
				Action:    "accept",
				Delta:     "local-preference 200",
				Prefix:    "0.0.0.0/0",
			}},
		}},
		Groups: []plugin.PolicyDryRunGroup{
			{Prefixes: []string{"0.0.0.0/0"}, Verdict: "modify", WireChanges: []string{"LOCAL_PREF set"}},
			{Prefixes: []string{"203.0.113.0/24"}, Verdict: "deny"},
		},
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		`"rules":[`,
		`"statement":"ISP1-IN"`,
		`"rule":"default-route"`,
		`"matched":true`,
		`"action":"accept"`,
		`"delta":"local-preference 200"`,
		`"groups":[`,
		`"verdict":"modify"`,
		`"verdict":"deny"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("JSON missing %s in %s", want, text)
		}
	}
}
