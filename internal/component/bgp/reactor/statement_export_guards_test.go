// Design: docs/architecture/core-design.md -- post-policy egress invariants after immediate statement accept
// Related: filter_library.go -- runLibraryChain, runFinalJudges, runPostEgressRPKIValidation
// Related: forward_next_hop.go -- applyEgressNextHopIntent
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.3 NEXT_HOP rewrite and Section 5.1.5 LOCAL_PREF strip on eBGP
// RFC: standards/rfc/short/rfc1997.md -- NO_EXPORT suppression on eBGP
// RFC: standards/rfc/short/rfc8893.md -- Section 1 post-policy RPKI origin validation on egress
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3 LLGR_STALE preservation via JudgesFinal

package reactor

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	stmtGuardPlugin = "llgrguard"
	stmtGuardFilter = "llgr-egress"
)

type llgrFinalGuardTransport struct {
	calls int
}

func (g *llgrFinalGuardTransport) FilterReads(_, _ string) []string {
	return []string{"community"}
}

func (g *llgrFinalGuardTransport) FilterDeclaration(pluginName, filterName string) ([]string, []string, rpc.OnErrorPolicy, bool) {
	if pluginName == stmtGuardPlugin && filterName == stmtGuardFilter {
		return []string{"community"}, []string{"community"}, rpc.OnErrorReject, true
	}
	return nil, nil, rpc.OnErrorReject, false
}

func (g *llgrFinalGuardTransport) FilterReadvertise(pluginName, filterName string) (bool, bool) {
	return false, pluginName == stmtGuardPlugin && filterName == stmtGuardFilter
}

func (g *llgrFinalGuardTransport) FilterJudgesFinal(pluginName, filterName string) (bool, bool) {
	return true, pluginName == stmtGuardPlugin && filterName == stmtGuardFilter
}

func (g *llgrFinalGuardTransport) FilterOnError(_, _ string) rpc.OnErrorPolicy {
	return rpc.OnErrorReject
}

func (g *llgrFinalGuardTransport) CallFilterUpdate(_ context.Context, _ string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	g.calls++
	input, err := route.Input()
	if err != nil {
		return nil, err
	}
	var fields map[string][]string
	if len(input.Fields) > 0 {
		if err := json.Unmarshal(input.Fields, &fields); err != nil {
			return nil, err
		}
	}
	for _, c := range fields["community"] {
		if c == "65535:6" || c == "llgr-stale" {
			return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
		}
	}
	// Restore LLGR_STALE if an operator statement stripped it (RFC 9494 Section 4.3).
	return &rpc.FilterUpdateOutput{
		Action: rpc.FilterModify,
		Sets: []rpc.FilterSet{{
			Field:  "community",
			Action: rpc.FilterSetActionAdd,
			Value:  json.RawMessage(`"65535:6"`),
		}},
	}, nil
}

func compileStatementExportPolicy(
	t testing.TB,
	instances []routepolicy.Instance,
	members []policychain.Member,
	final routepolicy.Final,
) filterapi.Policy {
	t.Helper()
	reg, err := routepolicy.NewRegistry(instances...)
	require.NoError(t, err)
	chain, err := policychain.Compile(exportNHAttachment, reg, members, final, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	refs := make([]routepolicy.Ref, len(members))
	for i, m := range members {
		if m.Plugin == "" {
			refs[i] = routepolicy.Ref{Name: m.Name}
		} else {
			refs[i] = routepolicy.Ref{Name: m.Plugin + ":" + m.Name}
		}
	}
	return mustPolicy(t, refs, final).WithLibrary(chain)
}

func stmtTestAttr(flags byte, code attribute.AttributeCode, value []byte) []byte {
	return append([]byte{flags, byte(code), byte(len(value))}, value...)
}

func stmtTestCommAttr(values ...attribute.Community) []byte {
	raw := make([]byte, 0, 4*len(values))
	for _, v := range values {
		raw = binary.BigEndian.AppendUint32(raw, uint32(v))
	}
	return stmtTestAttr(0xc0, attribute.AttrCommunity, raw)
}

func stmtTestLocalPrefAttr(lp uint32) []byte {
	var raw [4]byte
	binary.BigEndian.PutUint32(raw[:], lp)
	return stmtTestAttr(0x40, attribute.AttrLocalPref, raw[:])
}

func stmtTestIPv4Body(prefix []byte, nextHop netip.Addr, originAS uint32, extraAttrs ...[]byte) []byte {
	nh := nextHop.As4()
	asPath := []byte{0x02, 0x01, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(asPath[2:], originAS)
	attrs := make([]byte, 0, 64)
	attrs = append(attrs, stmtTestAttr(0x40, attribute.AttrOrigin, []byte{0x00})...)
	attrs = append(attrs, stmtTestAttr(0x40, attribute.AttrASPath, asPath)...)
	attrs = append(attrs, stmtTestAttr(0x40, attribute.AttrNextHop, nh[:])...)
	for _, extra := range extraAttrs {
		attrs = append(attrs, extra...)
	}
	return makeUpdateBody(nil, attrs, prefix)
}

// TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards proves Assumption
// A-3 and AC-8: when an eBGP export policy statement matches a route and
// terminates immediately with `action accept` (with no `set { next-hop ... }`),
// all post-policy egress steps still execute:
//  1. Trailing auto-default `next-hop:auto` rewrites NEXT_HOP to Ze's session IP (RFC 4271 §5.1.3).
//  2. LOCAL_PREF is still stripped on eBGP (RFC 4271 §5.1.5).
//  3. NO_EXPORT still suppresses the route on eBGP (RFC 1997).
//  4. JudgesFinal (`llgr-egress`) still runs after immediate accept and preserves LLGR_STALE (RFC 9494 §4.3).
//  5. Post-policy RPKI validation (RFC 8893 §1) still drops invalid routes while keeping valid routes accepted under `final reject`.
//
// VALIDATES: AC-8 and Assumption A-3.
// PREVENTS: Immediate `action accept` bypassing trailing next-hop:auto or any
// post-policy RFC egress guard.
func TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards(t *testing.T) {
	family.RegisterTestFamilies()
	v4 := nextHopAutoFamilies()[0]

	allowLAN := routepolicy.Instance{
		Name: "ALLOW-LAN",
		Type: routepolicy.StatementFilterType,
		Config: map[string]any{
			"rule": map[string]any{
				"accept-lan": map[string]any{
					"when": map[string]any{
						"prefix": map[string]any{"10.88.0.0/24": map[string]any{}},
					},
					"set": map[string]any{
						"local-preference": "250",
					},
					"action": "accept",
				},
			},
			"default": "deny",
		},
	}

	t.Run("trailing_next_hop_auto_and_ebgp_local_pref_strip", func(t *testing.T) {
		f := nextHopAutoFixture(t, v4, true)
		f.r.orderedEgressSteps = buildOrderedEgressSteps()
		f.destination.settings.ExportPolicy = compileStatementExportPolicy(
			t,
			[]routepolicy.Instance{allowLAN},
			[]policychain.Member{
				{Name: "ALLOW-LAN"},
				{Name: policychain.BuiltinNextHopAuto, AutoDefault: true},
			},
			routepolicy.FinalReject,
		)
		f.destination.fwdFacts.Store(f.destination.buildForwardFacts())

		body := stmtTestIPv4Body(v4.prefix, v4.received, 65001, stmtTestLocalPrefAttr(200))
		rfc4271ProofRelay(t, f, body, false)
		updates := nextHopAutoUpdates(t, f)
		require.Len(t, updates, 1)

		hop, announced, withdrawn := nextHopAutoFields(t, v4, updates[0])
		require.Equal(t, v4.self.AsSlice(), hop, "trailing next-hop:auto must rewrite NEXT_HOP to self on eBGP after immediate action accept")
		require.Equal(t, v4.prefix, announced)
		require.Empty(t, withdrawn)

		_, _, _, hasLP := attribute.AttrFind(updates[0].PathAttributes, attribute.AttrLocalPref)
		require.False(t, hasLP, "RFC 4271 Section 5.1.5: LOCAL_PREF must still be stripped toward eBGP after immediate action accept")
	})

	t.Run("rfc1997_no_export_still_suppressed_on_ebgp", func(t *testing.T) {
		f := nextHopAutoFixture(t, v4, true)
		f.r.orderedEgressSteps = buildOrderedEgressSteps()
		f.destination.settings.ExportPolicy = compileStatementExportPolicy(
			t,
			[]routepolicy.Instance{allowLAN},
			[]policychain.Member{
				{Name: "ALLOW-LAN"},
				{Name: policychain.BuiltinNextHopAuto, AutoDefault: true},
			},
			routepolicy.FinalReject,
		)
		f.destination.fwdFacts.Store(f.destination.buildForwardFacts())

		body := stmtTestIPv4Body(v4.prefix, v4.received, 65001, stmtTestCommAttr(attribute.CommunityNoExport))
		rfc4271ProofRelay(t, f, body, false)
		updates := nextHopAutoUpdates(t, f)
		for _, u := range updates {
			require.Empty(t, u.NLRI, "RFC 1997: NO_EXPORT route must still be suppressed toward eBGP after immediate action accept")
		}
	})

	t.Run("rfc9494_llgr_stale_preserved_by_final_judge_after_immediate_accept", func(t *testing.T) {
		stripLLGR := routepolicy.Instance{
			Name: "STRIP-AND-ACCEPT",
			Type: routepolicy.StatementFilterType,
			Config: map[string]any{
				"rule": map[string]any{
					"strip-llgr": map[string]any{
						"set": map[string]any{
							"community-remove": []any{"65535:6"},
						},
						"action": "accept",
					},
				},
			},
		}

		f := nextHopAutoFixture(t, v4, true)
		guard := &llgrFinalGuardTransport{}
		f.r.orderedEgressSteps = buildOrderedEgressSteps()
		f.r.filterTransportSeam = guard
		f.destination.settings.ExportPolicy = compileStatementExportPolicy(
			t,
			[]routepolicy.Instance{stripLLGR},
			[]policychain.Member{
				{Name: stmtGuardFilter, Plugin: stmtGuardPlugin},
				{Name: "STRIP-AND-ACCEPT"},
				{Name: policychain.BuiltinNextHopAuto, AutoDefault: true},
			},
			routepolicy.FinalReject,
		)
		f.destination.fwdFacts.Store(f.destination.buildForwardFacts())

		body := stmtTestIPv4Body(v4.prefix, v4.received, 65001, stmtTestCommAttr(attribute.CommunityLLGRStale))
		rfc4271ProofRelay(t, f, body, false)
		updates := nextHopAutoUpdates(t, f)
		require.Len(t, updates, 1)
		require.GreaterOrEqual(t, guard.calls, 2, "JudgesFinal guard must run again after operator statement rewrote body and returned immediate accept")

		_, _, commBytes, hasComm := attribute.AttrFind(updates[0].PathAttributes, attribute.AttrCommunity)
		require.True(t, hasComm, "COMMUNITIES must carry restored LLGR_STALE")
		foundLLGR := false
		for off := 0; off+4 <= len(commBytes); off += 4 {
			if attribute.Community(binary.BigEndian.Uint32(commBytes[off:off+4])) == attribute.CommunityLLGRStale {
				foundLLGR = true
			}
		}
		require.True(t, foundLLGR, "RFC 9494 Section 4.3: LLGR_STALE must be preserved after immediate action accept")
		hop, _, _ := nextHopAutoFields(t, v4, updates[0])
		require.Equal(t, v4.self.AsSlice(), hop, "trailing next-hop:auto must still rewrite NEXT_HOP after JudgesFinal pass")
	})

	t.Run("rfc8893_post_policy_rpki_guard_runs_after_immediate_accept", func(t *testing.T) {
		validPrefix := netip.MustParsePrefix("10.88.0.0/24")
		ribpolicy.SetOriginValidator(func(p netip.Prefix, originAS uint32) ribpolicy.ValidationState {
			if p == validPrefix && originAS == 65001 {
				return ribpolicy.ValidationValid
			}
			return ribpolicy.ValidationInvalid
		})
		t.Cleanup(func() { ribpolicy.SetOriginValidator(nil) })

		rpkiGuard := routepolicy.Instance{
			Name: "RPKI-DROP",
			Type: routepolicy.StatementFilterType,
			Config: map[string]any{
				"rule": map[string]any{
					"drop-invalid": map[string]any{
						"when": map[string]any{
							"rpki-validation-state": []any{"invalid"},
						},
						"action": "deny",
					},
				},
				"default": "continue",
			},
		}

		f := nextHopAutoFixture(t, v4, true)
		f.r.orderedEgressSteps = buildOrderedEgressSteps()
		f.destination.settings.ExportPolicy = compileStatementExportPolicy(
			t,
			[]routepolicy.Instance{allowLAN, rpkiGuard},
			[]policychain.Member{
				{Name: "ALLOW-LAN"},
				{Name: "RPKI-DROP"},
				{Name: policychain.BuiltinNextHopAuto, AutoDefault: true},
			},
			routepolicy.FinalReject,
		)
		f.destination.fwdFacts.Store(f.destination.buildForwardFacts())

		// Valid origin AS 65001: accepted by ALLOW-LAN, passes RPKI-DROP, survives final reject.
		validBody := stmtTestIPv4Body(v4.prefix, v4.received, 65001)
		rfc4271ProofRelay(t, f, validBody, false)
		updates := nextHopAutoUpdates(t, f)
		require.Len(t, updates, 1, "valid route accepted by immediate accept must survive RPKI pass under final reject")
		hop, announced, _ := nextHopAutoFields(t, v4, updates[0])
		require.Equal(t, v4.self.AsSlice(), hop)
		require.Equal(t, v4.prefix, announced)

		// Invalid origin AS 65999: accepted by ALLOW-LAN in pass 1, dropped by RPKI-DROP in pass 2.
		f.conn.reset()
		invalidBody := stmtTestIPv4Body(v4.prefix, v4.received, 65999)
		rfc4271ProofRelay(t, f, invalidBody, false)
		updates = nextHopAutoUpdates(t, f)
		for _, u := range updates {
			require.Empty(t, u.NLRI, "RFC 8893 Section 1: invalid route must still be dropped by post-policy RPKI check after immediate accept")
		}
	})
}
