// Design: docs/architecture/plugin/rib-storage-design.md -- show rib bgp Adj-RIB-In and pre-policy views
// Related: rib_commands.go, pre_policy_view.go, query_filters.go, pre_policy_config.go

package adj_rib_in

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_aspath"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community_match"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/seqmap"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// wireAttrsSpec11 builds raw wire path attributes carrying ORIGIN, 4-octet
// AS_PATH, NEXT_HOP (if valid IPv4), optional MED, and optional COMMUNITIES.
func wireAttrsSpec11(origin byte, asns []uint32, nextHop string, med *uint32, comms []uint32) []byte {
	var out []byte
	// ORIGIN (type 1, well-known transitive 0x40)
	out = append(out, 0x40, 1, 1, origin)
	// AS_PATH (type 2, well-known transitive 0x40, 4-octet ASNs)
	if len(asns) == 0 {
		out = append(out, 0x40, 2, 0)
	} else {
		segLen := 2 + 4*len(asns)
		out = append(out, 0x40, 2, byte(segLen), 2, byte(len(asns)))
		for _, asn := range asns {
			out = binary.BigEndian.AppendUint32(out, asn)
		}
	}
	// NEXT_HOP (type 3, well-known transitive 0x40)
	if nextHop != "" {
		addr := netip.MustParseAddr(nextHop).As4()
		out = append(out, 0x40, 3, 4, addr[0], addr[1], addr[2], addr[3])
	}
	// MULTI_EXIT_DISC (type 4, optional non-transitive 0x80)
	if med != nil {
		out = append(out, 0x80, 4, 4)
		out = binary.BigEndian.AppendUint32(out, *med)
	}
	// COMMUNITIES (type 8, optional transitive 0xC0)
	if len(comms) > 0 {
		out = append(out, 0xC0, 8, byte(4*len(comms)))
		for _, c := range comms {
			out = binary.BigEndian.AppendUint32(out, c)
		}
	}
	return out
}

func spec11PolicyRegistry(t *testing.T, data string) *policy.Registry {
	t.Helper()
	reg, err := policy.RegistryFromSection(sdk.ConfigSection{Root: policy.RootName, Data: data})
	require.NoError(t, err)
	return reg
}

func spec11QueryJSON(t *testing.T, r *AdjRIBInManager, cmd string, pipes ...sdk.PipeOperation) map[string]any {
	t.Helper()
	status, data, err := r.handleCommand(cmd, nil, "*", pipes...)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func spec11PrePolicyJSON(t *testing.T, store *prePolicyStore, pipes ...sdk.PipeOperation) map[string]any {
	t.Helper()
	data, err := store.show("*", pipes)
	require.NoError(t, err)
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func spec11RowPrefixes(t *testing.T, doc map[string]any) []string {
	t.Helper()
	rawRows, ok := doc[ribrows.EnvelopeRoutes].([]any)
	require.True(t, ok, "answer must hold routes array: %v", doc)
	prefixes := make([]string, 0, len(rawRows))
	for _, entry := range rawRows {
		row, isMap := entry.(map[string]any)
		require.True(t, isMap)
		pfx, isStr := row[routeKeyPrefix].(string)
		require.True(t, isStr)
		prefixes = append(prefixes, pfx)
	}
	return prefixes
}

// collectAllAdjRIBInFixes triggers every refusal of bgp-adj-rib-in's hidden
// query commands, doctor codes, and replay failures and returns each refusal's
// opererr (or standalone fix string) for AC-1, AC-2, and AC-3 verification.
func collectAllAdjRIBInFixes(t *testing.T) (refusals []struct {
	name string
	err  *opererr.Error
}, extraFixes []struct {
	name string
	fix  string
	text string
}) {
	t.Helper()

	r := asnTestAdjRIBIn(t)
	store := asnPrePolicyStore(t)

	limit := func(args ...string) sdk.PipeOperation {
		return sdk.PipeOperation{Name: pipeOpLimit, Args: args}
	}

	dispatch := func(cmd string, args []string, pipes []sdk.PipeOperation) error {
		if cmd == cmdAdjRIBInQueryPrePolicy {
			_, _, err := queryPrePolicyCommand(store, args, "*", pipes)
			return err
		}
		_, _, err := r.handleCommand(cmd, args, "*", pipes...)
		return err
	}

	adjCases := []struct {
		name  string
		cmd   string
		args  []string
		pipes []sdk.PipeOperation
	}{
		{"pre_policy_positional_args", cmdAdjRIBInQueryPrePolicy, []string{"extra"}, nil},
		{"adj_limit_missing_value", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(routeKeyPeer)}},
		{"adj_unsupported_key", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit("bogus", "1")}},
		{"adj_unknown_family", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(routeKeyFamily, "ipv9/unicast")}},
		{"adj_empty_prefix", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(routeKeyPrefix, "")}},
		{"adj_invalid_longer", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyLonger, "not-a-prefix")}},
		{"adj_invalid_covering", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyCovering, "not-an-ip")}},
		{"adj_invalid_longest_match", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyLongestMatch, "10.0.0.0/24")}},
		{"adj_invalid_next_hop", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyNextHop, "not-an-ip")}},
		{"adj_invalid_path", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyPath, "abc")}},
		{"adj_invalid_regexp", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyRegexp, "[unclosed")}},
		{"adj_invalid_community", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyCommunity, "bad:comm:val")}},
		{"adj_invalid_origin", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyOrigin, "bogus")}},
		{"adj_invalid_rpki", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyRPKI, "maybe")}},
		{"adj_repeated_family", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(routeKeyFamily, "ipv4/unicast"), limit(routeKeyFamily, "ipv6/unicast")}},
		{"adj_second_peer_asn", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(routeKeyPeer, "192.0.2.1"), limit(limitKeyASN, "65001")}},
		{"adj_second_peer_after_asn", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyASN, "65001"), limit(routeKeyPeer, "192.0.2.1")}},
		{"adj_bad_asn", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyASN, "not-an-as")}},
		{"adj_first_bad_arg", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{{Name: pipeOpFirst, Args: []string{"-1"}}}},
		{"adj_last_missing_arg", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{{Name: pipeOpLast}}},
		{"adj_match_missing_arg", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{{Name: pipeOpMatch}}},
		{"adj_stale_refusal", cmdAdjRIBInQueryRoutes, nil, []sdk.PipeOperation{limit(limitKeyStale, "gr")}},
		{"status_route_op_first", cmdAdjRIBInQueryStatus, nil, []sdk.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}, {Name: pipeOpFirst, Args: []string{"1"}}}},
		{"status_route_op_match", cmdAdjRIBInQueryStatus, nil, []sdk.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}, {Name: pipeOpMatch, Args: []string{"x"}}}},
		{"status_route_op_count", cmdAdjRIBInQueryStatus, nil, []sdk.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}, {Name: pipeOpCount}}},
		{"pre_limit_missing_value", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(routeKeyPeer)}},
		{"pre_unsupported_key", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit("bogus", "1")}},
		{"pre_unknown_family", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(routeKeyFamily, "ipv9/unicast")}},
		{"pre_empty_prefix", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(routeKeyPrefix, "")}},
		{"pre_invalid_longer", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyLonger, "not-a-prefix")}},
		{"pre_invalid_exact", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyExact, "not-a-prefix")}},
		{"pre_invalid_covering", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyCovering, "not-an-ip")}},
		{"pre_invalid_longest_match", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyLongestMatch, "10.0.0.0/24")}},
		{"pre_invalid_next_hop", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyNextHop, "not-an-ip")}},
		{"pre_invalid_path", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyPath, "abc")}},
		{"pre_invalid_regexp", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyRegexp, "[unclosed")}},
		{"pre_invalid_community", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyCommunity, "bad:comm:val")}},
		{"pre_invalid_origin", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyOrigin, "bogus")}},
		{"pre_repeated_peer", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(routeKeyPeer, "edge-a"), limit(routeKeyPeer, "*")}},
		{"pre_second_peer_asn", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(routeKeyPeer, "edge-a"), limit(limitKeyASN, "65001")}},
		{"pre_second_peer_after_asn", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyASN, "65001"), limit(routeKeyPeer, "edge-a")}},
		{"pre_bad_asn", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyASN, "not-an-as")}},
		{"pre_first_bad_arg", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{{Name: pipeOpFirst, Args: []string{"-1"}}}},
		{"pre_last_missing_arg", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{{Name: pipeOpLast}}},
		{"pre_match_missing_arg", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{{Name: pipeOpMatch}}},
		{"pre_stale_refusal", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyStale, "gr")}},
		{"pre_rpki_refusal", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(limitKeyRPKI, "valid")}},
		{"pre_no_watched_match", cmdAdjRIBInQueryPrePolicy, nil, []sdk.PipeOperation{limit(routeKeyPeer, "no-such-peer")}},
	}
	for _, tc := range adjCases {
		err := dispatch(tc.cmd, tc.args, tc.pipes)
		require.Error(t, err, "case %s must fail", tc.name)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "case %s must return *opererr.Error, got %T (%v)", tc.name, err, err)
		refusals = append(refusals, struct {
			name string
			err  *opererr.Error
		}{name: tc.name, err: opErr})
	}

	disabledStore := &prePolicyStore{}
	_, err := disabledStore.show("*", nil)
	require.Error(t, err)
	opErr, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "disabled pre-policy store must return *opererr.Error")
	refusals = append(refusals, struct {
		name string
		err  *opererr.Error
	}{name: "pre_disabled", err: opErr})

	extraFixes = append(extraFixes, struct {
		name string
		fix  string
		text string
	}{name: "doctor:fixShowAdjRIBIn", fix: fixShowAdjRIBIn, text: fixShowAdjRIBIn})
	for _, dc := range doctorDiagnosticCodes {
		if strings.Contains(dc.Description, "show rib") || strings.Contains(dc.Description, "show bgp") {
			extraFixes = append(extraFixes, struct {
				name string
				fix  string
				text string
			}{name: "doctor:" + dc.Code, fix: fixShowAdjRIBIn, text: dc.Description})
		}
	}
	for _, decl := range replayRoutesFailureDecls() {
		if strings.Contains(decl.Fix, "show rib") || strings.Contains(decl.Fix, "show bgp") {
			extraFixes = append(extraFixes, struct {
				name string
				fix  string
				text string
			}{name: "replay:" + decl.Message, fix: decl.Fix, text: decl.Why})
		}
	}
	return refusals, extraFixes
}

// assertLimitBeforeView checks that every `| limit` stage in fix appears before
// any view (`| adj-rib-in`, `| pre-policy`, `| received`, `| status`).
func assertLimitBeforeView(t *testing.T, name, fix string) {
	t.Helper()
	lastLimit := strings.LastIndex(fix, "| limit ")
	if lastLimit < 0 {
		return
	}
	for _, view := range []string{"| adj-rib-in", "| pre-policy", "| received", "| status"} {
		if idx := strings.Index(fix, view); idx >= 0 {
			assert.Less(t, lastLimit, idx, "%s: every | limit must appear before %s in fix %q", name, view, fix)
		}
	}
}

// TestAdjRIBInFixesNameShowRib proves every refusal of bgp-adj-rib-in's hidden
// query commands, doctor codes, and replay failure declarations carries a
// problem, a why, and a fix naming `ze show rib bgp` with every `| limit`
// before the view and zero occurrences of the retired spelling.
//
// VALIDATES: Spec 11 AC-1 and AC-2.
// PREVENTS: stale fixes, bare errors missing why/fix, or
// `| limit` stages emitted after the view.
func TestAdjRIBInFixesNameShowRib(t *testing.T) {
	refusals, extraFixes := collectAllAdjRIBInFixes(t)
	require.NotEmpty(t, refusals)
	require.NotEmpty(t, extraFixes)
	retiredCmd := "show " + "bgp rib"

	for _, r := range refusals {
		assert.NotEmpty(t, r.err.Problem(), "%s: missing problem", r.name)
		assert.NotEmpty(t, r.err.Why(), "%s: missing why", r.name)
		assert.NotEmpty(t, r.err.Fix(), "%s: missing fix", r.name)
		assert.NotContains(t, r.err.Error(), retiredCmd, "%s: must not name retired command", r.name)
		assert.True(t, strings.HasPrefix(r.err.Fix(), showRIBBGPCmd),
			"%s: fix %q must start with %q", r.name, r.err.Fix(), showRIBBGPCmd)
		assertLimitBeforeView(t, r.name, r.err.Fix())
	}
	for _, ef := range extraFixes {
		assert.NotContains(t, ef.fix, retiredCmd, "%s: fix must not name retired command", ef.name)
		assert.NotContains(t, ef.text, retiredCmd, "%s: prose must not name retired command", ef.name)
		assert.True(t, strings.HasPrefix(ef.fix, showRIBBGPCmd),
			"%s: fix %q must start with %q", ef.name, ef.fix, showRIBBGPCmd)
		assertLimitBeforeView(t, ef.name, ef.fix)
	}
}

// TestAdjRIBInFixesParse proves every fix from AC-1 and AC-2, with placeholders
// filled, parses through the `show rib` declaration with zero residual refusal
// and routes its declared operations to the named BGP view.
//
// VALIDATES: Spec 11 AC-3 (umbrella I-6).
// PREVENTS: a refusal fix that is itself refused by the command dispatcher.
func TestAdjRIBInFixesParse(t *testing.T) {
	refusals, extraFixes := collectAllAdjRIBInFixes(t)

	fillPlaceholders := func(fix string) string {
		line := strings.TrimPrefix(fix, "ze ")
		line = strings.ReplaceAll(line, "<peer>", "edge1")
		line = strings.ReplaceAll(line, "<afi/safi>", "ipv4/unicast")
		return line
	}

	seen := make(map[string]struct{})
	checkFix := func(name, fix string) {
		if _, done := seen[fix]; done {
			return
		}
		seen[fix] = struct{}{}
		cmdLine := fillPlaceholders(fix)
		parsed, err := command.ReadDispatchLineWith(cmdLine, showRIBTestResolver)
		require.NoError(t, err, "%s: fix %q failed to parse", name, cmdLine)
		require.NoError(t, parsed.ResidualRefusal(), "%s: fix %q was refused", name, cmdLine)

		ops := parsed.DeclaredOperations()
		require.NotEmpty(t, ops, "%s: fix %q must produce declared operations", name, cmdLine)
		assert.Equal(t, pipeOpLimit, ops[0].Name, "%s: first op selects protocol bgp", name)
		assert.Equal(t, []string{ribrows.KeyProtocol, protocolNameBGP}, ops[0].Args, "%s: must select bgp provider", name)

		var viewFound bool
		for _, op := range ops {
			switch op.Name {
			case pipeOpAdjRIBIn, pipeOpPrePolicy, pipeOpReceived, pipeOpStatus:
				viewFound = true
			}
		}
		assert.True(t, viewFound, "%s: fix %q must reach its view (ops=%v)", name, cmdLine, ops)
	}

	for _, r := range refusals {
		checkFix(r.name, r.err.Fix())
	}
	for _, ef := range extraFixes {
		checkFix(ef.name, ef.fix)
	}
}

// TestAdjRIBInLimitTable proves `| limit table default` keeps all rows and
// counts on `| adj-rib-in`, `| pre-policy`, and `| adj-rib-in | status`, while
// any other table name answers empty routes and zero counts.
//
// VALIDATES: Spec 11 AC-5 and C-1.
// PREVENTS: `| limit table` being refused by either view or returning BGP rows
// for a non-default routing table.
func TestAdjRIBInLimitTable(t *testing.T) {
	r := asnTestAdjRIBIn(t)
	store := asnPrePolicyStore(t)

	limitTable := func(name string) sdk.PipeOperation {
		return sdk.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyTable, name}}
	}

	// | adj-rib-in
	allAdj := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	defAdj := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, limitTable(rowTableDefault), sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	assert.Equal(t, spec11RowPrefixes(t, allAdj), spec11RowPrefixes(t, defAdj))

	otherAdj := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, limitTable("blue"), sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	assert.Empty(t, spec11RowPrefixes(t, otherAdj))
	assert.Equal(t, float64(0), otherAdj[ribrows.EnvelopeRoutesTotal])
	assert.Equal(t, float64(0), otherAdj[ribrows.EnvelopePrefixesTotal])
	assert.Equal(t, float64(0), otherAdj[ribrows.EnvelopeRoutesSelected])

	otherAdjCount := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, limitTable("blue"), sdk.PipeOperation{Name: pipeOpAdjRIBIn}, sdk.PipeOperation{Name: pipeOpCount})
	assert.Equal(t, float64(0), otherAdjCount[pipeOpCount])

	// | adj-rib-in | status
	defStatus := spec11QueryJSON(t, r, cmdAdjRIBInQueryStatus, limitTable(rowTableDefault), sdk.PipeOperation{Name: pipeOpAdjRIBIn}, sdk.PipeOperation{Name: pipeOpStatus})
	assert.Equal(t, float64(3), defStatus["total-routes"])
	otherStatus := spec11QueryJSON(t, r, cmdAdjRIBInQueryStatus, limitTable("blue"), sdk.PipeOperation{Name: pipeOpAdjRIBIn}, sdk.PipeOperation{Name: pipeOpStatus})
	assert.Equal(t, float64(0), otherStatus["total-routes"])

	// | pre-policy
	allPre := spec11PrePolicyJSON(t, store, sdk.PipeOperation{Name: pipeOpPrePolicy})
	defPre := spec11PrePolicyJSON(t, store, limitTable(rowTableDefault), sdk.PipeOperation{Name: pipeOpPrePolicy})
	assert.Equal(t, spec11RowPrefixes(t, allPre), spec11RowPrefixes(t, defPre))

	otherPre := spec11PrePolicyJSON(t, store, limitTable("blue"), sdk.PipeOperation{Name: pipeOpPrePolicy})
	assert.Empty(t, spec11RowPrefixes(t, otherPre))
	assert.Equal(t, float64(0), otherPre[ribrows.EnvelopeRoutesTotal])
	assert.Equal(t, float64(0), otherPre[ribrows.EnvelopePrefixesTotal])
	assert.Nil(t, otherPre[ribrows.EnvelopeRoutesSelected])

	otherPreCount := spec11PrePolicyJSON(t, store, limitTable("blue"), sdk.PipeOperation{Name: pipeOpPrePolicy}, sdk.PipeOperation{Name: pipeOpCount})
	assert.Equal(t, float64(0), otherPreCount[pipeOpCount])
}

// TestAdjRIBInLimitOtherTableID proves `| limit table-id 1001` answers no
// received route on `| adj-rib-in`, its `| status` and `| pre-policy`, whose
// routes are all in the main table.
//
// VALIDATES: spec-vrf-2 AC-18 for the received routes.
// PREVENTS: either view listing or counting main-table routes under the number
// of an instance table.
// MUTATION: under `case limitKeyTableID` in rib_commands.go, drop the line that
// sets emptyTable; the adj-rib-in rows, count and status are those of every route.
// MUTATION: drop the same line in pre_policy_view.go; the pre-policy ones are.
func TestAdjRIBInLimitOtherTableID(t *testing.T) {
	r := asnTestAdjRIBIn(t)
	store := asnPrePolicyStore(t)
	other := asnLimit(limitKeyTableID, "1001")
	adj := sdk.PipeOperation{Name: pipeOpAdjRIBIn}
	pre := sdk.PipeOperation{Name: pipeOpPrePolicy}
	count := sdk.PipeOperation{Name: pipeOpCount}
	status := sdk.PipeOperation{Name: pipeOpStatus}

	// The control: with no limit each view holds routes, so an empty answer
	// below comes from the limit.
	require.NotEmpty(t, spec11RowPrefixes(t, spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, adj)))
	require.Equal(t, float64(3), spec11QueryJSON(t, r, cmdAdjRIBInQueryStatus, adj, status)["total-routes"])
	require.NotEmpty(t, spec11RowPrefixes(t, spec11PrePolicyJSON(t, store, pre)))

	otherAdj := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, other, adj)
	assert.Empty(t, spec11RowPrefixes(t, otherAdj))
	assert.Equal(t, float64(0), otherAdj[ribrows.EnvelopeRoutesTotal])
	assert.Equal(t, float64(0), otherAdj[ribrows.EnvelopePrefixesTotal])
	assert.Equal(t, float64(0), otherAdj[ribrows.EnvelopeRoutesSelected])
	assert.Equal(t, float64(0), spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, other, adj, count)[pipeOpCount])
	assert.Equal(t, float64(0), spec11QueryJSON(t, r, cmdAdjRIBInQueryStatus, other, adj, status)["total-routes"])

	otherPre := spec11PrePolicyJSON(t, store, other, pre)
	assert.Empty(t, spec11RowPrefixes(t, otherPre))
	assert.Equal(t, float64(0), otherPre[ribrows.EnvelopeRoutesTotal])
	assert.Equal(t, float64(0), otherPre[ribrows.EnvelopePrefixesTotal])
	assert.Nil(t, otherPre[ribrows.EnvelopeRoutesSelected])
	assert.Equal(t, float64(0), spec11PrePolicyJSON(t, store, other, pre, count)[pipeOpCount])
}

// TestAdjRIBInUnknownLimitKeyListsTableID proves the refusal of an unknown
// `| limit` key names table-id among the keys each view takes. The dispatcher
// refuses such a key first, so only an internal caller meets this text.
//
// VALIDATES: spec-vrf-2 AC-18: both key lists name table-id.
// PREVENTS: a list that leaves out a key the view accepts.
// MUTATION: remove table-id from either list in parseAttrLimit's default case.
func TestAdjRIBInUnknownLimitKeyListsTableID(t *testing.T) {
	unknown := asnLimit("no-such-key", "1")
	_, _, adjErr := asnTestAdjRIBIn(t).handleCommand(cmdAdjRIBInQueryRoutes, nil, "*",
		unknown, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	_, preErr := asnPrePolicyStore(t).show("*", []sdk.PipeOperation{unknown, {Name: pipeOpPrePolicy}})
	for view, err := range map[string]error{pipeOpAdjRIBIn: adjErr, pipeOpPrePolicy: preErr} {
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal, view)
		assert.Contains(t, refusal.Why(), "table, table-id,", view)
	}
}

// TestAdjRIBInSharedKeys proves every shared `show rib` `| limit` key
// (`family`, `longest-match`, `covering`, `longer`, `exact`, `prefix`,
// `next-hop`, `table`) works on both `| adj-rib-in` and `| pre-policy`.
//
// VALIDATES: Spec 11 AC-15 and C-1.
// PREVENTS: either Adj-RIB-In view refusing a shared `show rib` limit key or
// diverging on prefix/next-hop/longest-match filtering.
func TestAdjRIBInSharedKeys(t *testing.T) {
	r := newTestManager(t)
	nh1 := wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", nil, nil)
	nh2 := wireAttrsSpec11(0, []uint32{65002}, "192.0.2.2", nil, nil)

	peer1 := receivedPeer{address: netip.MustParseAddr("192.0.2.1"), owner: 1}
	peer2 := receivedPeer{address: netip.MustParseAddr("192.0.2.2"), owner: 2}
	r.ribIn[peer1] = seqmap.New[compactRouteKey, *RawRoute]()
	r.ribIn[peer2] = seqmap.New[compactRouteKey, *RawRoute]()
	r.ribIn[peer1].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.0.0/16", 0), 1, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(nh1), NHopHex: "c0000201", NLRIHex: "100a00",
	})
	r.ribIn[peer1].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.1.0/24", 0), 2, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(nh1), NHopHex: "c0000201", NLRIHex: "180a0001",
	})
	r.ribIn[peer2].Put(routeKeyFromStrings(family.IPv4Unicast, "203.0.113.0/24", 0), 3, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(nh2), NHopHex: "c0000202", NLRIHex: "18cb0071",
	})

	store := &prePolicyStore{}
	ipv4 := map[family.Family]bool{family.IPv4Unicast: true}
	store.installConfig(prePolicyConfig{
		peers:    map[string]map[family.Family]bool{"edge1": ipv4, "edge2": ipv4},
		maxPaths: 16,
		maxBytes: 8192,
	})
	sess1 := importobserve.Session{Address: netip.MustParseAddr("192.0.2.1"), Name: "edge1", Owner: 1, Connection: 1}
	sess2 := importobserve.Session{Address: netip.MustParseAddr("192.0.2.2"), Name: "edge2", Owner: 2, Connection: 2}
	store.observe(prePolicyUpdate(t, sess1, prePolicyIPv4Body(nil, []byte{16, 10, 0, 24, 10, 0, 1}, nh1)))
	store.observe(prePolicyUpdate(t, sess2, prePolicyIPv4Body(nil, []byte{24, 203, 0, 113}, nh2)))

	cases := []struct {
		name  string
		limit sdk.PipeOperation
		want  []string
	}{
		{"longer_10_8", asnLimit(limitKeyLonger, "10.0.0.0/8"), []string{"10.0.0.0/16", "10.0.1.0/24"}},
		{"longer_exact", asnLimit(limitKeyLonger, "10.0.1.0/24"), []string{"10.0.1.0/24"}},
		{"next_hop_1", asnLimit(limitKeyNextHop, "192.0.2.1"), []string{"10.0.0.0/16", "10.0.1.0/24"}},
		{"next_hop_2", asnLimit(limitKeyNextHop, "192.0.2.2"), []string{"203.0.113.0/24"}},
		{"longest_match", asnLimit(limitKeyLongestMatch, "10.0.1.9"), []string{"10.0.1.0/24"}},
		{"covering", asnLimit(limitKeyCovering, "10.0.1.9"), []string{"10.0.0.0/16", "10.0.1.0/24"}},
		{"exact", asnLimit(limitKeyExact, "10.0.0.0/16"), []string{"10.0.0.0/16"}},
		{"prefix_cidr", asnLimit(routeKeyPrefix, "10.0.0.0/16"), []string{"10.0.0.0/16", "10.0.1.0/24"}},
		{"prefix_fragment", asnLimit(routeKeyPrefix, "203.0."), []string{"203.0.113.0/24"}},
		{"family", asnLimit(routeKeyFamily, "ipv4/unicast"), []string{"10.0.0.0/16", "10.0.1.0/24", "203.0.113.0/24"}},
		{"table_default", asnLimit(limitKeyTable, rowTableDefault), []string{"10.0.0.0/16", "10.0.1.0/24", "203.0.113.0/24"}},
		{"table_id_main", asnLimit(limitKeyTableID, "254"), []string{"10.0.0.0/16", "10.0.1.0/24", "203.0.113.0/24"}},
	}
	for _, tc := range cases {
		t.Run("adj-rib-in/"+tc.name, func(t *testing.T) {
			doc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, tc.limit, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
			assert.ElementsMatch(t, tc.want, spec11RowPrefixes(t, doc))
		})
		t.Run("pre-policy/"+tc.name, func(t *testing.T) {
			doc := spec11PrePolicyJSON(t, store, tc.limit, sdk.PipeOperation{Name: pipeOpPrePolicy})
			assert.ElementsMatch(t, tc.want, spec11RowPrefixes(t, doc))
		})
	}
}

// TestAdjRIBInBGPKeys proves both `| adj-rib-in` and `| pre-policy` evaluate
// BGP's `| limit` keys (`peer`, `asn`, `path`, `regexp`, `community`,
// `origin`, `community-list`, `as-path-list`) through the shared core leaves
// and `ribinspect`, and `| adj-rib-in` evaluates `rpki`.
//
// VALIDATES: Spec 11 AC-16, AC-18, and C-4.
// PREVENTS: BGP limit keys refused on Adj-RIB-In views or misreading stored
// wire attributes and validation state.
func TestAdjRIBInBGPKeys(t *testing.T) {
	reg := spec11PolicyRegistry(t, `{
		"as-path-list": {
			"al1": {"entry": [{"regex": "^65001"}]}
		},
		"community-match": {
			"cl1": {"entry": [{"community": "65000:100"}]}
		}
	}`)

	attrs1 := wireAttrsSpec11(0, []uint32{65001, 65010}, "192.0.2.1", new(uint32(10)), []uint32{65000<<16 | 100})
	attrs2 := wireAttrsSpec11(2, []uint32{65002, 65020}, "192.0.2.2", new(uint32(20)), []uint32{65000<<16 | 200})

	r := newTestManager(t)
	r.inspectionPolicy.Store(reg)

	p1 := receivedPeer{address: netip.MustParseAddr("192.0.2.1"), owner: 1}
	p2 := receivedPeer{address: netip.MustParseAddr("192.0.2.2"), owner: 2}
	r.validationPeers = map[validationPeerKey]validationPeer{
		{source: p1, connection: 0}: {Name: "edge1", ASN: rpc.RemoteASOf(65001)},
		{source: p2, connection: 0}: {Name: "edge2", ASN: rpc.RemoteASOf(65002)},
	}
	r.ribIn[p1] = seqmap.New[compactRouteKey, *RawRoute]()
	r.ribIn[p2] = seqmap.New[compactRouteKey, *RawRoute]()
	r.ribIn[p1].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.1.0/24", 0), 1, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(attrs1), NHopHex: "c0000201", NLRIHex: "180a0001",
		ValidationState: ValidationValid, SourceOwner: 1,
	})
	r.ribIn[p2].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.2.0/24", 0), 2, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(attrs2), NHopHex: "c0000202", NLRIHex: "180a0002",
		ValidationState: ValidationInvalid, SourceOwner: 2,
	})

	store := &prePolicyStore{}
	store.inspectionPolicy.Store(reg)
	ipv4 := map[family.Family]bool{family.IPv4Unicast: true}
	store.installConfig(prePolicyConfig{
		peers:    map[string]map[family.Family]bool{"edge1": ipv4, "edge2": ipv4},
		maxPaths: 16,
		maxBytes: 8192,
	})
	s1 := importobserve.Session{Address: netip.MustParseAddr("192.0.2.1"), Name: "edge1", Owner: 1, Connection: 1, AS: rpc.RemoteASOf(65001)}
	s2 := importobserve.Session{Address: netip.MustParseAddr("192.0.2.2"), Name: "edge2", Owner: 2, Connection: 2, AS: rpc.RemoteASOf(65002)}
	store.observe(prePolicyUpdate(t, s1, prePolicyIPv4Body(nil, []byte{24, 10, 0, 1}, attrs1)))
	store.observe(prePolicyUpdate(t, s2, prePolicyIPv4Body(nil, []byte{24, 10, 0, 2}, attrs2)))

	cases := []struct {
		name  string
		limit sdk.PipeOperation
		want  []string
	}{
		{"peer", asnLimit(routeKeyPeer, "edge1"), []string{"10.0.1.0/24"}},
		{"asn", asnLimit(limitKeyASN, "65002"), []string{"10.0.2.0/24"}},
		{"path", asnLimit(limitKeyPath, "^65001"), []string{"10.0.1.0/24"}},
		{"regexp", asnLimit(limitKeyRegexp, "_65020$"), []string{"10.0.2.0/24"}},
		{"community", asnLimit(limitKeyCommunity, "65000:100"), []string{"10.0.1.0/24"}},
		{"origin_igp", asnLimit(limitKeyOrigin, "igp"), []string{"10.0.1.0/24"}},
		{"origin_incomplete", asnLimit(limitKeyOrigin, "incomplete"), []string{"10.0.2.0/24"}},
		{"community_list", asnLimit(limitKeyCommunityList, "cl1"), []string{"10.0.1.0/24"}},
		{"as_path_list", asnLimit(limitKeyASPathList, "al1"), []string{"10.0.1.0/24"}},
	}
	for _, tc := range cases {
		t.Run("adj-rib-in/"+tc.name, func(t *testing.T) {
			doc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, tc.limit, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
			assert.Equal(t, tc.want, spec11RowPrefixes(t, doc))
		})
		t.Run("pre-policy/"+tc.name, func(t *testing.T) {
			doc := spec11PrePolicyJSON(t, store, tc.limit, sdk.PipeOperation{Name: pipeOpPrePolicy})
			assert.Equal(t, tc.want, spec11RowPrefixes(t, doc))
		})
	}

	// | limit rpki on | adj-rib-in requires origin validation to be enabled.
	r.validationEnabled = true
	validDoc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, asnLimit(limitKeyRPKI, "valid"), sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	assert.Equal(t, []string{"10.0.1.0/24"}, spec11RowPrefixes(t, validDoc))
	invalidDoc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, asnLimit(limitKeyRPKI, "invalid"), sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	assert.Equal(t, []string{"10.0.2.0/24"}, spec11RowPrefixes(t, invalidDoc))

	// Unknown list name refused naming the held list on both views.
	_, _, adjErr := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", asnLimit(limitKeyCommunityList, "missing"), sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	require.Error(t, adjErr)
	assert.Contains(t, adjErr.Error(), "cl1")

	_, preErr := store.show("*", []sdk.PipeOperation{asnLimit(limitKeyASPathList, "missing"), {Name: pipeOpPrePolicy}})
	require.Error(t, preErr)
	assert.Contains(t, preErr.Error(), "al1")
}

// TestAdjRIBInStaleAndPrePolicyRPKIRefusal proves `| limit stale` on both
// Adj-RIB-In views and `| limit rpki` on `| pre-policy` are refused with a
// problem naming the key and view, a why naming the missing fact and
// `| received`, and the living fix on `| received` keeping all other limits.
//
// VALIDATES: Spec 11 AC-16 and C-1.
// PREVENTS: silently dropping `stale` or `rpki` where the store lacks the fact
// or emitting an unparseable fix.
func TestAdjRIBInStaleAndPrePolicyRPKIRefusal(t *testing.T) {
	r := asnTestAdjRIBIn(t)
	store := asnPrePolicyStore(t)

	cases := []struct {
		name     string
		cmd      string
		pipes    []sdk.PipeOperation
		wantKey  string
		wantView string
		wantFix  string
	}{
		{
			name:     "adj_rib_in_stale",
			cmd:      cmdAdjRIBInQueryRoutes,
			pipes:    []sdk.PipeOperation{asnLimit(routeKeyPeer, "edge1"), asnLimit(limitKeyStale, "gr"), {Name: pipeOpAdjRIBIn}},
			wantKey:  limitKeyStale,
			wantView: pipeOpAdjRIBIn,
			wantFix:  "ze show rib bgp | limit peer edge1 | limit stale gr | received",
		},
		{
			name:     "pre_policy_stale",
			cmd:      cmdAdjRIBInQueryPrePolicy,
			pipes:    []sdk.PipeOperation{asnLimit(limitKeyStale, "llgr"), {Name: pipeOpPrePolicy}},
			wantKey:  limitKeyStale,
			wantView: pipeOpPrePolicy,
			wantFix:  "ze show rib bgp | limit stale llgr | received",
		},
		{
			name:     "pre_policy_rpki",
			cmd:      cmdAdjRIBInQueryPrePolicy,
			pipes:    []sdk.PipeOperation{asnLimit(routeKeyFamily, "ipv4/unicast"), asnLimit(limitKeyRPKI, "valid"), {Name: pipeOpPrePolicy}},
			wantKey:  limitKeyRPKI,
			wantView: pipeOpPrePolicy,
			wantFix:  "ze show rib bgp | limit family ipv4/unicast | limit rpki valid | received",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			if tc.cmd == cmdAdjRIBInQueryPrePolicy {
				_, _, err = queryPrePolicyCommand(store, nil, "*", tc.pipes)
			} else {
				_, _, err = r.handleCommand(tc.cmd, nil, "*", tc.pipes...)
			}
			require.Error(t, err)
			opErr, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "must return *opererr.Error")
			assert.Contains(t, opErr.Problem(), tc.wantKey)
			assert.Contains(t, opErr.Problem(), tc.wantView)
			assert.Contains(t, opErr.Why(), "| received")
			assert.Equal(t, tc.wantFix, opErr.Fix())

			// The fix parses cleanly through `show rib`.
			cmdLine := strings.TrimPrefix(opErr.Fix(), "ze ")
			line, parseErr := command.ReadDispatchLineWith(cmdLine, showRIBTestResolver)
			require.NoError(t, parseErr, "fix %q must parse", cmdLine)
			require.NoError(t, line.ResidualRefusal(), "fix %q must have no residual refusal", cmdLine)
		})
	}
}

// TestAdjRIBInFormerFilterOperationRefused proves bare former filter pipe
// operations (`peer`, `family`, `prefix`, `exact`, `covering`) receive the
// generic undeclared-operation refusal with no `"| limit"` hint and no `"moved"`
// text on both `| adj-rib-in` and `| pre-policy`.
//
// VALIDATES: Spec 11 AC-6 and C-2 (no backward-compatibility recognisers).
// PREVENTS: keeping "moved under | limit" branches that recognize retired
// command spellings.
func TestAdjRIBInFormerFilterOperationRefused(t *testing.T) {
	r := asnTestAdjRIBIn(t)
	store := asnPrePolicyStore(t)

	formerOps := []string{routeKeyPeer, routeKeyFamily, routeKeyPrefix, limitKeyExact, limitKeyCovering}
	for _, opName := range formerOps {
		wantWhy := "show rib declares no pipe operation named " + opName + ", and no generic pipe operation has that name"
		const wantFix = `show command help "show rib"`

		for _, cmd := range []string{cmdAdjRIBInQueryRoutes, cmdAdjRIBInQueryPrePolicy} {
			t.Run(cmd+"/"+opName, func(t *testing.T) {
				op := sdk.PipeOperation{Name: opName, Args: []string{"value"}}
				var err error
				if cmd == cmdAdjRIBInQueryPrePolicy {
					_, _, err = queryPrePolicyCommand(store, nil, "*", []sdk.PipeOperation{op})
				} else {
					_, _, err = r.handleCommand(cmd, nil, "*", op)
				}
				require.Error(t, err)
				opErr, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "must return *opererr.Error")
				assert.Equal(t, wantWhy, opErr.Why())
				assert.Equal(t, wantFix, opErr.Fix())
				assert.NotContains(t, strings.ToLower(opErr.Error()), "moved")
				assert.NotContains(t, opErr.Fix(), "| limit")
			})
		}
	}
}

// TestAdjRIBInRowsCarryCoreKeys proves `| adj-rib-in` emits one flat row per
// stored path (eligible, validation-ineligible, RFC 7947 import-filtered,
// ADD-PATH with two path IDs, and VPN), each carrying the exact 14 core keys,
// store fields under `attributes`, and E-5 envelope counters.
//
// VALIDATES: Spec 11 AC-12 and the Adj-RIB-In row contract.
// PREVENTS: missing core keys, store fields leaking to row top level, or
// wrong hidden/hidden-reason values.
func TestAdjRIBInRowsCarryCoreKeys(t *testing.T) {
	r := newTestManager(t)
	peerAddr := netip.MustParseAddr("192.0.2.1")
	p := receivedPeer{address: peerAddr, owner: 1}
	r.validationPeers = map[validationPeerKey]validationPeer{
		{source: p, connection: 11}: {Name: "edge1", ASN: rpc.RemoteASOf(65001)},
	}
	m := seqmap.New[compactRouteKey, *RawRoute]()
	r.ribIn[p] = m

	attrs := hex.EncodeToString(wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", new(uint32(42)), nil))

	// 1. Eligible IPv4 unicast path (selected by bgp-rib).
	m.Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.1.0/24", 0), 1, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: attrs, NHopHex: "c0000201", NLRIHex: "180a0001",
		SourceOwner: 1, ConnectionID: 11, ValidationState: ValidationValid,
	})
	// 2. Validation-ineligible path.
	m.Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.2.0/24", 0), 2, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: attrs, NHopHex: "c0000201", NLRIHex: "180a0002",
		SourceOwner: 1, ConnectionID: 11, ValidationState: ValidationInvalid, Ineligible: true,
	})
	// 3. RFC 7947 import-filtered path.
	m.Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.3.0/24", 0), 3, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: attrs, NHopHex: "c0000201", NLRIHex: "180a0003",
		SourceOwner: 1, ConnectionID: 11, ImportFiltered: true, FilterStep: "policy-deny",
	})
	// 4. ADD-PATH prefix with two paths (path-id 1 and 2).
	m.Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.4.0/24", 1), 4, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: attrs, NHopHex: "c0000201", NLRIHex: "180a0004",
		SourceOwner: 1, ConnectionID: 11, HasPathID: true, PathID: 1,
	})
	m.Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.4.0/24", 2), 5, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: attrs, NHopHex: "c0000201", NLRIHex: "180a0004",
		SourceOwner: 1, ConnectionID: 11, HasPathID: true, PathID: 2,
	})
	// 5. VPN route.
	vpnNLRIHex := "580000fde9000000010a0005"
	vpnNLRIBytes, err := hex.DecodeString(vpnNLRIHex)
	require.NoError(t, err)
	vpnKey, err := r.routeKeyFromNLRI(ipv4VPN, vpnNLRIBytes, 0, false)
	require.NoError(t, err)
	m.Put(vpnKey, 6, &RawRoute{
		Family: ipv4VPN, AttrHex: attrs, NHopHex: "0000000000000000c0000201", NLRIHex: vpnNLRIHex,
		SourceOwner: 1, ConnectionID: 11,
	})

	r.querySelectedDispatch = staticSelectionDispatch(func(q ribinspect.SelectionQuery) bool {
		return q.Prefix == netip.MustParsePrefix("10.0.1.0/24") || (q.Prefix == netip.MustParsePrefix("10.0.4.0/24") && q.PathID == 1)
	})

	doc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	assert.Equal(t, float64(6), doc[ribrows.EnvelopeRoutesTotal])
	assert.Equal(t, float64(5), doc[ribrows.EnvelopePrefixesTotal])
	assert.Equal(t, float64(2), doc[ribrows.EnvelopeRoutesSelected])

	rawRows, ok := doc[ribrows.EnvelopeRoutes].([]any)
	require.True(t, ok)
	require.Len(t, rawRows, 6)

	wantTopKeys := append(slices.Clone(ribrows.CoreColumns()), routeKeyAttributes)
	byKey := make(map[string]map[string]any, len(rawRows))
	for _, entry := range rawRows {
		row, isMap := entry.(map[string]any)
		require.True(t, isMap)
		topKeys := make([]string, 0, len(row))
		for k := range row {
			topKeys = append(topKeys, k)
		}
		assert.ElementsMatch(t, wantTopKeys, topKeys, "row must carry exact 14 core keys + attributes")
		assert.Equal(t, protocolNameBGP, row[rowKeyProtocol])
		assert.Equal(t, rowTableDefault, row[rowKeyTable])
		assert.Nil(t, row[rowKeyAge])
		assert.Nil(t, row[rowKeyDistance])
		assert.Nil(t, row[rowKeyECMPPaths])
		assert.Nil(t, row[rowKeyInterface])
		assert.Nil(t, row[rowKeyRouteType])
		assert.Equal(t, float64(42), row[rowKeyMetric])

		rowAttrs, hasAttrs := row[routeKeyAttributes].(map[string]any)
		require.True(t, hasAttrs)
		assert.Equal(t, "192.0.2.1", rowAttrs[routeKeyAddress])
		assert.Equal(t, "edge1", rowAttrs[routeKeyPeer])
		assert.Contains(t, rowAttrs, routeKeyAttrHex)
		assert.Contains(t, rowAttrs, routeKeyNLRIHex)
		assert.Contains(t, rowAttrs, routeKeyValidationState)
		assert.NotContains(t, rowAttrs, routeKeyNextHop, "next-hop must be lifted to core row key")
		keyStr, _ := rowAttrs["key"].(string)
		byKey[keyStr] = row
	}

	// Eligible path
	elig := byKey["ipv4/unicast:10.0.1.0/24"]
	require.NotNil(t, elig)
	assert.Equal(t, true, elig[rowKeySelected])
	assert.Equal(t, false, elig[rowKeyHidden])
	assert.Nil(t, elig[rowKeyHiddenReason])
	assert.Equal(t, "192.0.2.1", elig[routeKeyNextHop])

	// Validation-ineligible path
	inelig := byKey["ipv4/unicast:10.0.2.0/24"]
	require.NotNil(t, inelig)
	assert.Equal(t, false, inelig[rowKeySelected])
	assert.Equal(t, true, inelig[rowKeyHidden])
	assert.Equal(t, hiddenReasonValidationIneligible, inelig[rowKeyHiddenReason])

	// Import-filtered path
	filt := byKey["ipv4/unicast:10.0.3.0/24"]
	require.NotNil(t, filt)
	assert.Equal(t, false, filt[rowKeySelected])
	assert.Equal(t, true, filt[rowKeyHidden])
	assert.Equal(t, hiddenReasonImportPolicyDenied, filt[rowKeyHiddenReason])
	filtAttrs, ok := filt[routeKeyAttributes].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, filtAttrs[routeKeyFiltered])
	assert.Equal(t, "policy-deny", filtAttrs[routeKeyFilterStep])

	// ADD-PATH paths
	ap1 := byKey["ipv4/unicast:10.0.4.0/24:1"]
	ap2 := byKey["ipv4/unicast:10.0.4.0/24:2"]
	require.NotNil(t, ap1)
	require.NotNil(t, ap2)
	assert.Equal(t, true, ap1[rowKeySelected])
	assert.Equal(t, false, ap2[rowKeySelected])

	// VPN route
	vpn := byKey[ipv4VPN.String()+":"+vpnKey.routeName()]
	require.NotNil(t, vpn)
	assert.Equal(t, ipv4VPN.String(), vpn[routeKeyFamily])
	assert.Equal(t, "192.0.2.1", vpn[routeKeyNextHop])
}

// TestPrePolicyRowsCarryCoreKeys proves `| pre-policy` rows carry all 14 core
// keys with `selected`, `hidden`, `hidden-reason`, and envelope
// `routes-selected` JSON null (never false), while keeping `coverage` and
// `selection-totals` objects beside `routes`.
//
// VALIDATES: Spec 11 AC-13 and C-3 (child 3 E-1/E-2 exception).
// PREVENTS: writing `false` for selection or hidden status on pre-policy paths
// or dropping `coverage` / `selection-totals`.
func TestPrePolicyRowsCarryCoreKeys(t *testing.T) {
	store := prePolicyTestStore()
	attrsAccept := wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", new(uint32(7)), nil)
	attrsDeny := wireAttrsSpec11(0, []uint32{65099}, "192.0.2.1", nil, nil)
	store.observe(prePolicyUpdate(t, prePolicyTestPeer, prePolicyIPv4Body(nil, []byte{24, 203, 0, 113}, attrsAccept)))
	store.observe(prePolicyUpdate(t, prePolicyTestPeer, prePolicyIPv4Body(nil, []byte{24, 198, 51, 100}, attrsDeny)))

	doc := spec11PrePolicyJSON(t, store, asnLimit(routeKeyPeer, "edge"), sdk.PipeOperation{Name: pipeOpPrePolicy})

	assert.Equal(t, float64(2), doc[ribrows.EnvelopeRoutesTotal])
	assert.Equal(t, float64(2), doc[ribrows.EnvelopePrefixesTotal])
	_, hasRoutesSelected := doc[ribrows.EnvelopeRoutesSelected]
	assert.True(t, hasRoutesSelected, "envelope must carry routes-selected key")
	assert.Nil(t, doc[ribrows.EnvelopeRoutesSelected], "pre-policy routes-selected must be JSON null")
	assert.IsType(t, map[string]any{}, doc["coverage"])
	assert.IsType(t, map[string]any{}, doc["selection-totals"])

	rawRows, ok := doc[ribrows.EnvelopeRoutes].([]any)
	require.True(t, ok)
	require.Len(t, rawRows, 2)

	wantTopKeys := append(slices.Clone(ribrows.CoreColumns()), routeKeyAttributes)
	for _, entry := range rawRows {
		row, isMap := entry.(map[string]any)
		require.True(t, isMap)
		topKeys := make([]string, 0, len(row))
		for k := range row {
			topKeys = append(topKeys, k)
		}
		assert.ElementsMatch(t, wantTopKeys, topKeys)
		assert.Equal(t, protocolNameBGP, row[rowKeyProtocol])
		assert.Equal(t, rowTableDefault, row[rowKeyTable])
		assert.Nil(t, row[rowKeySelected], "pre-policy selected must be JSON null, never false")
		assert.Nil(t, row[rowKeyHidden], "pre-policy hidden must be JSON null, never false")
		assert.Nil(t, row[rowKeyHiddenReason], "pre-policy hidden-reason must be JSON null")
		assert.Equal(t, "192.0.2.1", row[routeKeyNextHop])
		rowAttrs, hasAttrs := row[routeKeyAttributes].(map[string]any)
		require.True(t, hasAttrs)
		assert.Equal(t, "192.0.2.1", rowAttrs[routeKeyAddress])
		assert.Equal(t, "edge", rowAttrs[routeKeyPeer])
		assert.NotContains(t, rowAttrs, routeKeyNextHop)
	}
}

// TestAdjRIBInSelectedFromBGPRib proves `| adj-rib-in` reads `selected` from
// `request bgp rib query-selected` in batches of at most SelectionBatchMax
// after walking the store, marks winner and multipath sibling true and
// unselected/unknown false, and skips the query for `| count` and `| status`.
//
// VALIDATES: Spec 11 AC-17 and C-3.
// PREVENTS: querying per row, sending unbounded batches, or querying bgp-rib
// on `| count` or `| status`.
func TestAdjRIBInSelectedFromBGPRib(t *testing.T) {
	t.Run("winner multipath sibling unselected unknown and count/status skip", func(t *testing.T) {
		r := newTestManager(t)
		attrs := hex.EncodeToString(wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", nil, nil))
		peers := []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4"}
		for i, addr := range peers {
			p := receivedPeer{address: netip.MustParseAddr(addr), owner: uint64(i + 1)}
			m := seqmap.New[compactRouteKey, *RawRoute]()
			m.Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.0.0/24", 0), uint64(i+1), &RawRoute{
				Family: family.IPv4Unicast, AttrHex: attrs, NHopHex: "c0000201", NLRIHex: "180a0000", SourceOwner: uint64(i + 1),
			})
			r.ribIn[p] = m
		}

		calls := 0
		r.querySelectedDispatch = func(ctx context.Context, cmd string, args ...string) (string, json.RawMessage, error) {
			calls++
			return staticSelectionDispatch(func(q ribinspect.SelectionQuery) bool {
				return q.Peer == netip.MustParseAddr("192.0.2.1") || q.Peer == netip.MustParseAddr("192.0.2.2")
			})(ctx, cmd, args...)
		}

		doc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
		assert.Equal(t, 1, calls, "4 rows must use a single batch dispatch")
		assert.Equal(t, float64(4), doc[ribrows.EnvelopeRoutesTotal])
		assert.Equal(t, float64(1), doc[ribrows.EnvelopePrefixesTotal])
		assert.Equal(t, float64(2), doc[ribrows.EnvelopeRoutesSelected])

		rawRows, ok := doc[ribrows.EnvelopeRoutes].([]any)
		require.True(t, ok)
		require.Len(t, rawRows, 4)
		gotByPeer := make(map[string]bool, 4)
		for _, entry := range rawRows {
			row, rowOK := entry.(map[string]any)
			require.True(t, rowOK)
			rowAttrs, attrsOK := row[routeKeyAttributes].(map[string]any)
			require.True(t, attrsOK)
			addr, addrOK := rowAttrs[routeKeyAddress].(string)
			require.True(t, addrOK)
			sel, selOK := row[rowKeySelected].(bool)
			require.True(t, selOK)
			gotByPeer[addr] = sel
		}
		assert.Equal(t, map[string]bool{
			"192.0.2.1": true,
			"192.0.2.2": true,
			"192.0.2.3": false,
			"192.0.2.4": false,
		}, gotByPeer)

		// | count and | status MUST NOT ask bgp-rib.
		calls = 0
		_ = spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, sdk.PipeOperation{Name: pipeOpAdjRIBIn}, sdk.PipeOperation{Name: pipeOpCount})
		_ = spec11QueryJSON(t, r, cmdAdjRIBInQueryStatus, sdk.PipeOperation{Name: pipeOpAdjRIBIn}, sdk.PipeOperation{Name: pipeOpStatus})
		assert.Equal(t, 0, calls, "| count and | status must not call query-selected")
	})

	t.Run("chunks over SelectionBatchMax", func(t *testing.T) {
		r := newTestManager(t)
		p := receivedPeer{address: netip.MustParseAddr("192.0.2.1"), owner: 1}
		m := seqmap.New[compactRouteKey, *RawRoute]()
		total := ribinspect.SelectionBatchMax + 5
		for i := range total {
			b2 := byte(i >> 8)
			b3 := byte(i & 0xff)
			pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, b2, b3, 0}), 24)
			m.Put(compactRouteKey{Fam: family.IPv4Unicast, Prefix: pfx}, uint64(i+1), &RawRoute{
				Family: family.IPv4Unicast, AttrHex: "40010100", NHopHex: "c0000201", NLRIHex: "180a0000", SourceOwner: 1,
			})
		}
		r.ribIn[p] = m

		var chunkSizes []int
		r.querySelectedDispatch = func(ctx context.Context, cmd string, args ...string) (string, json.RawMessage, error) {
			var req struct {
				Queries []ribinspect.SelectionQuery `json:"queries"`
			}
			require.NoError(t, json.Unmarshal([]byte(args[0]), &req))
			chunkSizes = append(chunkSizes, len(req.Queries))
			return staticSelectionDispatch(func(ribinspect.SelectionQuery) bool { return false })(ctx, cmd, args...)
		}

		doc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
		assert.Equal(t, float64(total), doc[ribrows.EnvelopeRoutesTotal])
		assert.Equal(t, []int{ribinspect.SelectionBatchMax, 5}, chunkSizes)
	})
}

// TestAdjRIBInSelectionUnavailableRefused proves any failure reading BGP
// selection (bgp-rib stopped, timeout, wrong status, unreadable JSON, short
// answer) refuses the whole `| adj-rib-in` answer with problem, why naming
// `bgp-rib`, and the cause's fix — never writing `selected: false`.
//
// VALIDATES: Spec 11 AC-17 and C-3 ("Errors, never defaults").
// PREVENTS: defaulting `selected` to `false` when `bgp-rib` cannot answer.
func TestAdjRIBInSelectionUnavailableRefused(t *testing.T) {
	cases := []struct {
		name     string
		dispatch ribinspect.DispatchArgs
		wantFix  string
	}{
		{
			name:     "bgp_rib_stopped_nil_dispatcher",
			dispatch: nil,
			wantFix:  "ze doctor",
		},
		{
			name: "bgp_rib_stopped_dispatch_error",
			dispatch: func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				return "", nil, errors.New("plugin bgp-rib is not running")
			},
			wantFix: "ze doctor",
		},
		{
			name: "timeout",
			dispatch: func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				return "", nil, context.DeadlineExceeded
			},
			wantFix: "ze show rib bgp | limit family ipv4/unicast | adj-rib-in",
		},
		{
			name: "wrong_status",
			dispatch: func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				return statusError, json.RawMessage(`{"selected":[true]}`), nil
			},
			wantFix: "ze doctor",
		},
		{
			name: "unreadable_json",
			dispatch: func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				return statusDone, json.RawMessage(`{not-json`), nil
			},
			wantFix: "ze doctor",
		},
		{
			name: "short_answer",
			dispatch: func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				return statusDone, json.RawMessage(`{"selected":[]}`), nil
			},
			wantFix: "ze doctor",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := populatedManager(t)
			r.querySelectedDispatch = tc.dispatch

			status, data, err := r.handleCommand(
				cmdAdjRIBInQueryRoutes,
				nil,
				"*",
				asnLimit(routeKeyFamily, "ipv4/unicast"),
				sdk.PipeOperation{Name: pipeOpAdjRIBIn},
			)
			require.Error(t, err)
			assert.Equal(t, statusError, status)
			assert.Nil(t, data, "no row may be returned when selection cannot be read")

			opErr, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "must return *opererr.Error")
			assert.Contains(t, opErr.Problem(), "BGP selection")
			assert.Contains(t, opErr.Why(), "bgp-rib")
			assert.Equal(t, tc.wantFix, opErr.Fix())
		})
	}
}

// TestAdjRIBInReadsPolicyLists proves bgp-adj-rib-in declares `policy` in its
// registry `ConfigReads` (never `ConfigRoots`), receives the `policy` root in
// its config transaction, evaluates configured lists on both views, and
// applies live reloads adding and removing lists without wiping pre-policy
// routes.
//
// VALIDATES: Spec 11 AC-19 and C-4.
// PREVENTS: a `policy`-only config loading bgp-adj-rib-in, stale policy lists
// across reloads, or a policy-only reload wiping retained pre-policy routes.
func TestAdjRIBInReadsPolicyLists(t *testing.T) {
	reg := registry.Lookup("bgp-adj-rib-in")
	require.NotNil(t, reg, "bgp-adj-rib-in must be registered")
	assert.Contains(t, reg.ConfigReads, policy.RootName)
	assert.NotContains(t, reg.ConfigRoots, policy.RootName, "a policy-only config must not load bgp-adj-rib-in")

	r := newTestManager(t)
	inputs := &prePolicyRuntime{stop: func() {}}
	tx := newAdjRIBInConfigTx(r, inputs)

	prePolSection := sdk.ConfigSection{
		Root: prePolicyConfigRoot,
		Data: `{"bgp":{"pre-policy-rib":{"peer":{"edge":{"family":["ipv4/unicast"]}}}}}`,
	}
	policyInitial := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{
			"as-path-list": {"al1": {"entry": [{"regex": "^65001"}]}},
			"community-match": {"cl1": {"entry": [{"community": "65000:100"}]}}
		}`,
	}
	require.NoError(t, tx.Configure([]sdk.ConfigSection{prePolSection, policyInitial}))

	attrs1 := wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", nil, []uint32{65000<<16 | 100})
	attrs2 := wireAttrsSpec11(0, []uint32{65002}, "192.0.2.1", nil, []uint32{65000<<16 | 200})

	p := receivedPeer{address: netip.MustParseAddr("192.0.2.1"), owner: 1}
	r.ribIn[p] = seqmap.New[compactRouteKey, *RawRoute]()
	r.ribIn[p].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.1.0/24", 0), 1, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(attrs1), NHopHex: "c0000201", NLRIHex: "180a0001", SourceOwner: 1,
	})
	r.ribIn[p].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.2.0/24", 0), 2, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(attrs2), NHopHex: "c0000201", NLRIHex: "180a0002", SourceOwner: 1,
	})
	inputs.store.observe(prePolicyUpdate(t, prePolicyTestPeer, prePolicyIPv4Body(nil, []byte{24, 10, 0, 1}, attrs1)))
	inputs.store.observe(prePolicyUpdate(t, prePolicyTestPeer, prePolicyIPv4Body(nil, []byte{24, 10, 0, 2}, attrs2)))

	// Initial lists match on both views.
	assert.Equal(t, []string{"10.0.1.0/24"}, spec11RowPrefixes(t, spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, asnLimit(limitKeyCommunityList, "cl1"), sdk.PipeOperation{Name: pipeOpAdjRIBIn})))
	assert.Equal(t, []string{"10.0.1.0/24"}, spec11RowPrefixes(t, spec11PrePolicyJSON(t, &inputs.store, asnLimit(limitKeyASPathList, "al1"), sdk.PipeOperation{Name: pipeOpPrePolicy})))

	// Reload 1: add cl2 while keeping pre-policy config unchanged — retained pre-policy paths stay intact.
	policyWithCL2 := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{
			"as-path-list": {"al1": {"entry": [{"regex": "^65001"}]}},
			"community-match": {
				"cl1": {"entry": [{"community": "65000:100"}]},
				"cl2": {"entry": [{"community": "65000:200"}]}
			}
		}`,
	}
	require.NoError(t, tx.Verify([]sdk.ConfigSection{prePolSection, policyWithCL2}))
	require.NoError(t, tx.Apply())
	assert.Equal(t, []string{"10.0.2.0/24"}, spec11RowPrefixes(t, spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, asnLimit(limitKeyCommunityList, "cl2"), sdk.PipeOperation{Name: pipeOpAdjRIBIn})))
	assert.Equal(t, []string{"10.0.2.0/24"}, spec11RowPrefixes(t, spec11PrePolicyJSON(t, &inputs.store, asnLimit(limitKeyCommunityList, "cl2"), sdk.PipeOperation{Name: pipeOpPrePolicy})))

	// Reload 2: remove cl1 -> cl1 is refused naming cl2 on both views.
	policyOnlyCL2 := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{
			"community-match": {
				"cl2": {"entry": [{"community": "65000:200"}]}
			}
		}`,
	}
	require.NoError(t, tx.Verify([]sdk.ConfigSection{prePolSection, policyOnlyCL2}))
	require.NoError(t, tx.Apply())

	_, _, adjErr := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", asnLimit(limitKeyCommunityList, "cl1"), sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	require.Error(t, adjErr)
	assert.Contains(t, adjErr.Error(), "cl2")

	_, preErr := inputs.store.show("*", []sdk.PipeOperation{asnLimit(limitKeyCommunityList, "cl1"), {Name: pipeOpPrePolicy}})
	require.Error(t, preErr)
	assert.Contains(t, preErr.Error(), "cl2")
}

// TestAdjRIBInSharedViewRefusal proves `show rib`'s shared views (`hidden`,
// `best`, `ecmp`, `totals`, `histogram`) on `| adj-rib-in` and `| pre-policy`
// are refused with an accurate opererr stating the view does not support the
// shared view and offering the living `ze show rib bgp | <op>` fix line
// (preserving any `| limit` stages), instead of falsely claiming `show rib`
// declares no such operation.
//
// VALIDATES: Review Gate code-3 shared-view refusal accuracy.
// PREVENTS: falling through to undeclaredShowRIBOperationRefusal for declared
// `show rib` views.
func TestAdjRIBInSharedViewRefusal(t *testing.T) {
	r := asnTestAdjRIBIn(t)
	store := asnPrePolicyStore(t)

	sharedViews := []string{
		ribrows.ViewHidden,
		ribrows.ViewBest,
		ribrows.ViewECMP,
		ribrows.ViewTotals,
		ribrows.ViewHistogram,
	}
	for _, opName := range sharedViews {
		for _, tc := range []struct {
			cmd  string
			view string
		}{
			{cmdAdjRIBInQueryRoutes, pipeOpAdjRIBIn},
			{cmdAdjRIBInQueryPrePolicy, pipeOpPrePolicy},
		} {
			t.Run(tc.view+"/"+opName, func(t *testing.T) {
				pipes := []sdk.PipeOperation{
					asnLimit(routeKeyFamily, "ipv4/unicast"),
					{Name: tc.view},
					{Name: opName},
				}
				var err error
				if tc.cmd == cmdAdjRIBInQueryPrePolicy {
					_, _, err = queryPrePolicyCommand(store, nil, "*", pipes)
				} else {
					_, _, err = r.handleCommand(tc.cmd, nil, "*", pipes...)
				}
				require.Error(t, err)
				opErr, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "must return *opererr.Error, got %T (%v)", err, err)
				assert.Equal(t, "show rib bgp | "+tc.view+" does not support | "+opName, opErr.Problem())
				assert.NotContains(t, opErr.Why(), "declares no pipe operation named")
				wantFix := "ze show rib bgp | limit family ipv4/unicast | " + opName
				assert.Equal(t, wantFix, opErr.Fix())

				cmdLine := strings.TrimPrefix(opErr.Fix(), "ze ")
				line, parseErr := command.ReadDispatchLineWith(cmdLine, showRIBTestResolver)
				require.NoError(t, parseErr, "fix %q must parse", cmdLine)
				require.NoError(t, line.ResidualRefusal(), "fix %q must have no residual refusal", cmdLine)
			})
		}
	}
}

// TestAdjRIBInPipePostProcessAndFilterEdgeCases covers the six Review Gate
// code-5 regressions on both `| adj-rib-in` and `| pre-policy`:
//  1. Left-to-right post-processing order (`| first 1 | match X` slices first).
//  2. `selection-totals.prefix-count` matches post-processed rows on `| pre-policy`.
//  3. Multi-word `| match` arguments joined with spaces.
//  4. Repeatable `| limit community`, `community-list`, and `as-path-list` ops.
//  5. `| limit rpki` refused with actionable opererr when validation is disabled.
//  6. `| first 0` / `| last 0` refused, and `rebuildShowRIBLine` quotes values
//     containing whitespace.
//
// VALIDATES: Review Gate code-5 regressions.
// PREVENTS: post-op reordering, stale pre-policy prefix counts, rejecting
// multi-word match or repeatable list/community limits, silent empty answers
// for disabled RPKI, accepting zero counts, or unquoted whitespace in fixes.
func TestAdjRIBInPipePostProcessAndFilterEdgeCases(t *testing.T) {
	reg := spec11PolicyRegistry(t, `{
		"as-path-list": {
			"al1": {"entry": [{"regex": "^65001"}]},
			"al2": {"entry": [{"regex": "65010$"}]}
		},
		"community-match": {
			"cl1": {"entry": [{"community": "65000:100"}]},
			"cl2": {"entry": [{"community": "65000:200"}]}
		}
	}`)

	attrsBoth := wireAttrsSpec11(0, []uint32{65001, 65010}, "192.0.2.1", nil, []uint32{65000<<16 | 100, 65000<<16 | 200})
	attrsOnly1 := wireAttrsSpec11(0, []uint32{65001, 65099}, "192.0.2.1", nil, []uint32{65000<<16 | 100})

	r := newTestManager(t)
	r.inspectionPolicy.Store(reg)
	p := receivedPeer{address: netip.MustParseAddr("192.0.2.1"), owner: 1}
	r.ribIn[p] = seqmap.New[compactRouteKey, *RawRoute]()
	r.ribIn[p].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.1.0/24", 0), 1, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(attrsBoth), NHopHex: "c0000201", NLRIHex: "180a0001", SourceOwner: 1,
	})
	r.ribIn[p].Put(routeKeyFromStrings(family.IPv4Unicast, "10.0.2.0/24", 0), 2, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: hex.EncodeToString(attrsOnly1), NHopHex: "c0000201", NLRIHex: "180a0002", SourceOwner: 1,
	})

	store := &prePolicyStore{}
	store.inspectionPolicy.Store(reg)
	ipv4 := map[family.Family]bool{family.IPv4Unicast: true}
	store.installConfig(prePolicyConfig{
		peers:    map[string]map[family.Family]bool{"edge1": ipv4},
		maxPaths: 16,
		maxBytes: 8192,
	})
	s1 := importobserve.Session{Address: netip.MustParseAddr("192.0.2.1"), Name: "edge1", Owner: 1, Connection: 1}
	store.observe(prePolicyUpdate(t, s1, prePolicyIPv4Body(nil, []byte{24, 10, 0, 1}, attrsBoth)))
	store.observe(prePolicyUpdate(t, s1, prePolicyIPv4Body(nil, []byte{24, 10, 0, 2}, attrsOnly1)))

	t.Run("chain order applies first/last/match strictly left-to-right", func(t *testing.T) {
		// Rows sorted by prefix: [10.0.1.0/24, 10.0.2.0/24].
		// `| first 1 | match 10.0.2.0/24` must slice to [10.0.1.0/24] first, then match -> empty.
		adjSliceThenMatch := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes,
			sdk.PipeOperation{Name: pipeOpAdjRIBIn},
			sdk.PipeOperation{Name: pipeOpFirst, Args: []string{"1"}},
			sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"10.0.2.0/24"}},
		)
		assert.Empty(t, spec11RowPrefixes(t, adjSliceThenMatch))

		// `| match 10.0.2.0/24 | first 1` must match first, then slice -> [10.0.2.0/24].
		adjMatchThenSlice := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes,
			sdk.PipeOperation{Name: pipeOpAdjRIBIn},
			sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"10.0.2.0/24"}},
			sdk.PipeOperation{Name: pipeOpFirst, Args: []string{"1"}},
		)
		assert.Equal(t, []string{"10.0.2.0/24"}, spec11RowPrefixes(t, adjMatchThenSlice))

		// Same left-to-right order on `| pre-policy`, plus `| last 1 | match 10.0.1.0/24` -> empty.
		preSliceThenMatch := spec11PrePolicyJSON(t, store,
			sdk.PipeOperation{Name: pipeOpPrePolicy},
			sdk.PipeOperation{Name: pipeOpFirst, Args: []string{"1"}},
			sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"10.0.2.0/24"}},
		)
		assert.Empty(t, spec11RowPrefixes(t, preSliceThenMatch))

		preLastThenMatch := spec11PrePolicyJSON(t, store,
			sdk.PipeOperation{Name: pipeOpPrePolicy},
			sdk.PipeOperation{Name: pipeOpLast, Args: []string{"1"}},
			sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"10.0.1.0/24"}},
		)
		assert.Empty(t, spec11RowPrefixes(t, preLastThenMatch))

		preMatchThenSlice := spec11PrePolicyJSON(t, store,
			sdk.PipeOperation{Name: pipeOpPrePolicy},
			sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"10.0.2.0/24"}},
			sdk.PipeOperation{Name: pipeOpFirst, Args: []string{"1"}},
		)
		assert.Equal(t, []string{"10.0.2.0/24"}, spec11RowPrefixes(t, preMatchThenSlice))
	})

	t.Run("pre-policy selection-totals prefix-count agrees with post-processed rows", func(t *testing.T) {
		doc := spec11PrePolicyJSON(t, store,
			sdk.PipeOperation{Name: pipeOpPrePolicy},
			sdk.PipeOperation{Name: pipeOpFirst, Args: []string{"1"}},
		)
		assert.Equal(t, []string{"10.0.1.0/24"}, spec11RowPrefixes(t, doc))
		assert.Equal(t, float64(1), doc[ribrows.EnvelopeRoutesTotal])
		assert.Equal(t, float64(1), doc[ribrows.EnvelopePrefixesTotal])
		totals, ok := doc["selection-totals"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, float64(1), totals["prefix-count"])
		assert.Equal(t, float64(1), totals["path-count"])
	})

	t.Run("multi-word match args joined with spaces", func(t *testing.T) {
		// In sorted key order, `prefix` ("10.0.1.0/24") is immediately followed by `protocol` ("bgp").
		adjDoc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes,
			sdk.PipeOperation{Name: pipeOpAdjRIBIn},
			sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"10.0.1.0/24", "bgp"}},
		)
		assert.Equal(t, []string{"10.0.1.0/24"}, spec11RowPrefixes(t, adjDoc))

		preDoc := spec11PrePolicyJSON(t, store,
			sdk.PipeOperation{Name: pipeOpPrePolicy},
			sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"10.0.2.0/24", "bgp"}},
		)
		assert.Equal(t, []string{"10.0.2.0/24"}, spec11RowPrefixes(t, preDoc))
	})

	t.Run("repeatable community, community-list, and as-path-list limits", func(t *testing.T) {
		cases := []struct {
			name   string
			limits []sdk.PipeOperation
			want   []string
		}{
			{
				name:   "two_communities",
				limits: []sdk.PipeOperation{asnLimit(limitKeyCommunity, "65000:100"), asnLimit(limitKeyCommunity, "65000:200")},
				want:   []string{"10.0.1.0/24"},
			},
			{
				name:   "two_community_lists",
				limits: []sdk.PipeOperation{asnLimit(limitKeyCommunityList, "cl1"), asnLimit(limitKeyCommunityList, "cl2")},
				want:   []string{"10.0.1.0/24"},
			},
			{
				name:   "two_as_path_lists",
				limits: []sdk.PipeOperation{asnLimit(limitKeyASPathList, "al1"), asnLimit(limitKeyASPathList, "al2")},
				want:   []string{"10.0.1.0/24"},
			},
		}
		for _, tc := range cases {
			t.Run("adj-rib-in/"+tc.name, func(t *testing.T) {
				pipes := append(slices.Clone(tc.limits), sdk.PipeOperation{Name: pipeOpAdjRIBIn})
				doc := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, pipes...)
				assert.Equal(t, tc.want, spec11RowPrefixes(t, doc))
			})
			t.Run("pre-policy/"+tc.name, func(t *testing.T) {
				pipes := append(slices.Clone(tc.limits), sdk.PipeOperation{Name: pipeOpPrePolicy})
				doc := spec11PrePolicyJSON(t, store, pipes...)
				assert.Equal(t, tc.want, spec11RowPrefixes(t, doc))
			})
		}
	})

	t.Run("limit rpki refused when origin validation is disabled", func(t *testing.T) {
		disabled := newTestManager(t)
		require.False(t, disabled.validationEnabled)

		for _, tc := range []struct {
			name  string
			cmd   string
			pipes []sdk.PipeOperation
		}{
			{
				name:  "query_routes_empty_table",
				cmd:   cmdAdjRIBInQueryRoutes,
				pipes: []sdk.PipeOperation{asnLimit(limitKeyRPKI, "valid"), {Name: pipeOpAdjRIBIn}},
			},
			{
				name:  "query_status_empty_table",
				cmd:   cmdAdjRIBInQueryStatus,
				pipes: []sdk.PipeOperation{asnLimit(limitKeyRPKI, "valid"), {Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := disabled.handleCommand(tc.cmd, nil, "*", tc.pipes...)
				require.Error(t, err)
				opErr, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "must return *opererr.Error, got %T (%v)", err, err)
				assert.Contains(t, opErr.Problem(), "RFC 6811")
				assert.Contains(t, opErr.Why(), "not enabled")
				assert.NotEmpty(t, opErr.Fix())
			})
		}
	})

	t.Run("first 0 and last 0 refused on both views", func(t *testing.T) {
		for _, opName := range []string{pipeOpFirst, pipeOpLast} {
			_, _, adjErr := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*",
				sdk.PipeOperation{Name: pipeOpAdjRIBIn},
				sdk.PipeOperation{Name: opName, Args: []string{"0"}},
			)
			require.Error(t, adjErr, "adj-rib-in | %s 0 must be refused", opName)
			_, isOp := errors.AsType[*opererr.Error](adjErr)
			assert.True(t, isOp)

			_, _, preErr := queryPrePolicyCommand(store, nil, "*", []sdk.PipeOperation{
				{Name: pipeOpPrePolicy},
				{Name: opName, Args: []string{"0"}},
			})
			require.Error(t, preErr, "pre-policy | %s 0 must be refused", opName)
			_, isOp = errors.AsType[*opererr.Error](preErr)
			assert.True(t, isOp)
		}
	})

	t.Run("rebuildShowRIBLine quotes values containing spaces", func(t *testing.T) {
		rebuilt := rebuildShowRIBLine([]sdk.PipeOperation{
			asnLimit(limitKeyRegexp, "65001 65002"),
			{Name: pipeOpMatch, Args: []string{"10.0.1.0/24", "bgp"}},
		}, pipeOpAdjRIBIn, true)
		assert.Equal(t, `ze show rib bgp | limit regexp "65001 65002" | adj-rib-in | match "10.0.1.0/24 bgp"`, rebuilt)

		cmdLine := strings.TrimPrefix(rebuilt, "ze ")
		line, parseErr := command.ReadDispatchLineWith(cmdLine, showRIBTestResolver)
		require.NoError(t, parseErr, "rebuilt line %q must parse", cmdLine)
		require.NoError(t, line.ResidualRefusal(), "rebuilt line %q must have no residual refusal", cmdLine)
	})
}
