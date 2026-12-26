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
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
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
		{name: "empty deny", policy: &plugin.PolicyInfo{Final: "deny"}, want: `{"filters":null,"final":"deny"}`},
		{name: "automatic", policy: &plugin.PolicyInfo{Filters: []string{"rfc:no-self-as"}}, want: `{"filters":[{"name":"no-self-as","canonical":"rfc:no-self-as"}]}`},
		{name: "inactive", policy: &plugin.PolicyInfo{Filters: []string{"inactive:plug:SKIP"}, Final: "deny"}, want: `{"filters":[{"name":"inactive:SKIP","canonical":"inactive:plug:SKIP"}],"final":"deny"}`},
		{name: "rfc8212 default", policy: &plugin.PolicyInfo{Final: "deny", FinalSource: "rfc8212"}, want: `{"filters":null,"final":"deny","final-source":"rfc8212"}`},
		{name: "automatic rfc8212 default", policy: &plugin.PolicyInfo{Filters: []string{"rfc:no-self-as"}, Final: "deny", FinalSource: "rfc8212"}, want: `{"filters":[{"name":"no-self-as","canonical":"rfc:no-self-as"}],"final":"deny","final-source":"rfc8212"}`},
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
		Final:   "deny",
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

type policyDryRunCall struct {
	peerOwner      uint64
	direction      string
	filterOverride string
	updatePayload  []byte
	asn4           bool
	simulatedKind  string
}

type policyMockReactor struct {
	plugin.ReactorLifecycle
	peers []plugin.PeerInfo
	calls []policyDryRunCall
}

func (m *policyMockReactor) Peers() []plugin.PeerInfo {
	return m.peers
}

func (m *policyMockReactor) GetConfigTree() map[string]any {
	return nil
}

func (m *policyMockReactor) PolicyDryRun(peerOwner uint64, direction, filterOverride string, updatePayload []byte, asn4 bool, simulatedKind string) (*plugin.PolicyDryRunResult, error) {
	m.calls = append(m.calls, policyDryRunCall{
		peerOwner:      peerOwner,
		direction:      direction,
		filterOverride: filterOverride,
		updatePayload:  slices.Clone(updatePayload),
		asn4:           asn4,
		simulatedKind:  simulatedKind,
	})
	return &plugin.PolicyDryRunResult{
		Direction: direction,
		Action:    "accept",
	}, nil
}

// TestPolicyLimitPeerNarrowsChainAndDryRun verifies that `show policy chain`
// and `show policy test` declare `| limit peer <sel>`, narrow peers through the
// pipe operation, preserve all dry-run arguments (`direction`, `filter`,
// `update`, `route-kind`, `source-asn4`), and refuse missing or ambiguous peer
// selectors cleanly.
//
// VALIDATES: Class S pipe narrowing on `show policy chain` and `show policy test`.
// PREVENTS: lost peer narrowing or broken dry-run keywords after removing `container peer`.
func TestPolicyLimitPeerNarrowsChainAndDryRun(t *testing.T) {
	// 1. Both commands declare `limit` with key `peer` in the pipe-filter registry.
	for _, cmdPath := range []string{"show policy chain", "show policy test"} {
		filters := command.PipeFiltersForCommand(cmdPath)
		var limitFilter *command.PipeFilter
		for i := range filters {
			if filters[i].Name == pipeOpLimit {
				limitFilter = &filters[i]
				break
			}
		}
		require.NotNil(t, limitFilter, "%s must declare pipe filter %q", cmdPath, pipeOpLimit)
		assert.Equal(t, []string{limitKeyPeer}, limitFilter.Keys, "%s limit keys", cmdPath)
	}

	reactor := &policyMockReactor{
		peers: []plugin.PeerInfo{
			{
				PeerOwner:    11,
				Address:      netip.MustParseAddr("192.0.2.1"),
				Name:         "edge-1",
				PeerAS:       rpc.RemoteASOf(65001),
				ImportPolicy: &plugin.PolicyInfo{Filters: []string{"community:in-1"}, Final: "accept"},
				ExportPolicy: &plugin.PolicyInfo{Filters: []string{"community:out-1"}, Final: "deny"},
			},
			{
				PeerOwner:    22,
				Address:      netip.MustParseAddr("192.0.2.2"),
				Name:         "edge-2",
				PeerAS:       rpc.RemoteASOf(65001),
				ImportPolicy: &plugin.PolicyInfo{Filters: []string{"community:in-2"}, Final: "deny"},
			},
			{
				PeerOwner:    33,
				Address:      netip.MustParseAddr("198.51.100.3"),
				Name:         "core-3",
				PeerAS:       rpc.RemoteASOf(65002),
				ExportPolicy: &plugin.PolicyInfo{Filters: []string{"community:out-3"}, Final: "accept"},
			},
		},
	}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	ctx := &plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}

	limitOp := func(sel string) command.PipeOperation {
		return command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyPeer, sel}}
	}

	// 2. Bare `show policy chain` answers every peer; `| limit peer` narrows by IP, name, and ASN.
	bareResp, err := handleShowPolicyChain(ctx, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, bareResp.Status)
	raw, err := json.Marshal(bareResp.Data)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "192.0.2.1")
	assert.Contains(t, string(raw), "192.0.2.2")
	assert.Contains(t, string(raw), "198.51.100.3")

	// The direction reaches the handler bound to the `direction` leaf of the
	// model's choice group, as the model route binds it: the definitions and
	// the groups are the shipped YANG's, not ones this test declares.
	importArgs, err := command.ValidateModelArgs(cmdShowPolicyChain, []string{policyDirImport}, nil)
	require.NoError(t, err)
	narrowResp, err := handleShowPolicyChain(ctx, importArgs.WithPipeOperations([]command.PipeOperation{limitOp("edge-1")}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, narrowResp.Status)
	raw, err = json.Marshal(narrowResp.Data)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "192.0.2.1")
	assert.Contains(t, string(raw), "in-1")
	assert.NotContains(t, string(raw), "out-1", "import direction must omit export chain")
	assert.NotContains(t, string(raw), "192.0.2.2")

	asnResp, err := handleShowPolicyChain(ctx, commandtest.Args().WithPipeOperations([]command.PipeOperation{limitOp("as65001")}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, asnResp.Status)
	raw, err = json.Marshal(asnResp.Data)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "192.0.2.1")
	assert.Contains(t, string(raw), "192.0.2.2")
	assert.NotContains(t, string(raw), "198.51.100.3")

	// An unknown peer is refused. Words left after the direction (`show policy
	// chain peer edge-1`) never reach the handler: the dispatcher refuses them
	// (test/ui/limit-old-form-is-refused.ci, seq 7).
	missingResp, err := handleShowPolicyChain(ctx, commandtest.Args().WithPipeOperations([]command.PipeOperation{limitOp("nosuch")}))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, missingResp.Status)

	// 3. `show policy test` preserves direction, filter, update, route-kind, source-asn4 and narrows via `| limit peer`.
	// Minimal valid 23-byte BGP UPDATE (16x 0xFF marker, length 23 = 0x0017, type 2, 0 withdrawn, 0 path attrs).
	validUpdateHex := "ffffffffffffffffffffffffffffffff00170200000000"
	testArgs := commandtest.Args(
		"export", "filter", "my-filter", "route-kind", "local", "update", "hex", validUpdateHex, "source-asn4", "false",
	).WithPipeOperations([]command.PipeOperation{limitOp("core-3")})

	dryResp, err := handleShowPolicyTest(ctx, testArgs)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, dryResp.Status)
	require.Len(t, reactor.calls, 1)
	call := reactor.calls[0]
	assert.Equal(t, uint64(33), call.peerOwner)
	assert.Equal(t, "export", call.direction)
	assert.Equal(t, "my-filter", call.filterOverride)
	assert.Equal(t, "local", call.simulatedKind)
	assert.False(t, call.asn4)
	assert.Equal(t, []byte{0, 0, 0, 0}, call.updatePayload)

	// Missing `| limit peer` and multi-peer `| limit peer` are refused with actionable fix.
	noPeerResp, err := handleShowPolicyTest(ctx, commandtest.Args("import", "update", "hex", validUpdateHex))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, noPeerResp.Status)
	assert.Contains(t, noPeerResp.Error, "| limit peer <peer>")

	multiPeerResp, err := handleShowPolicyTest(ctx, commandtest.Args("import", "update", "hex", validUpdateHex).WithPipeOperations([]command.PipeOperation{limitOp("as65001")}))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, multiPeerResp.Status)
	assert.Contains(t, multiPeerResp.Error, "| limit peer <peer>")
}
