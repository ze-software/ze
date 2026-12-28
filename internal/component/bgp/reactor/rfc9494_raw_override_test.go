// Design: docs/architecture/core-design.md -- what a raw answer keeps of the route it replaces
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, LLGR_STALE stays on a route advertised further
// Related: filter_raw_preserve.go -- restorePreservedCommunities, the restore under test
// Related: filter_library.go -- evaluateLibraryChain, the raw answer's branch

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// Attributes of the bodies below. The chain writes COMMUNITIES with an Extended
// Length header, so the bodies carry that form and compare byte for byte.
const (
	rawOriginIGP        = "40010100"
	rawOriginIncomplete = "40010102" // what the override changed beside COMMUNITIES
	rawEmptyASPath      = "400200"
	rawPrefix           = "080a"                  // 10.0.0.0/8
	rawStaleOnly        = "d0080004" + "ffff0006" // LLGR_STALE
	rawOrdinaryOnly     = "d0080004" + "00640002" // 100:2
	rawStaleAndOrdinary = "d0080008" + "ffff00060064" + "0001"
	rawMPReachIPv6      = "800e1a" + "000201" + "10" + "20010db8000000000000000000000001" + "00" + "2020010db8"
)

// rawBody builds an UPDATE body from its attributes and its NLRI field.
func rawBody(t *testing.T, attrs, nlri string) []byte {
	t.Helper()
	return buildModTestPayload(nlriHex(t, attrs), nlriHex(t, nlri))
}

// rawStaleInput is a route that carries LLGR_STALE and 100:1.
func rawStaleInput(t *testing.T) []byte {
	t.Helper()
	return rawBody(t, rawOriginIGP+rawEmptyASPath+rawStaleAndOrdinary, rawPrefix)
}

// requireLLGRStaleRegistered proves the precondition of each test below: the
// test binary links bgp-gr, whose init() registers LLGR_STALE.
func requireLLGRStaleRegistered(t *testing.T) {
	t.Helper()
	require.True(t, filterapi.IsPreservedCommunity([4]byte{0xff, 0xff, 0x00, 0x06}), "bgp-gr registered LLGR_STALE")
}

// importRawOverride runs input through the import chain of one filter that
// answers override, and returns the body the step hands on.
func importRawOverride(t *testing.T, r *Reactor, input []byte) ingressStepResult {
	t.Helper()
	addr := netip.MustParseAddr("10.0.0.41")
	peer := NewPeer(&PeerSettings{Address: addr, LocalAS: 65000, PeerAS: 65001,
		ImportPolicy: answerPolicy(t, routepolicy.FinalAccept, "raw-override")})
	return r.runIngressPolicyChain(peer, addr, nil, testWireUpdate(input), input)
}

// exportRawOverride is importRawOverride for the export chain.
func exportRawOverride(t *testing.T, r *Reactor, input []byte) egressStepResult {
	t.Helper()
	return r.runEgressPolicyChainASN4(answerPolicy(t, routepolicy.FinalAccept, "raw-override"),
		"10.0.0.42", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(input), false)
}

// rawOverrideReactor is a reactor with Ze's attribute handlers whose only filter
// answers with override.
func rawOverrideReactor(override []byte) *Reactor {
	return &Reactor{filterTransportSeam: rawAnswerTransport(override), attrModHandlers: attrModHandlersWithDefaults()}
}

// rawOverrideCase is a route, the body a filter replaces it with, and the body
// the chain must hand on.
type rawOverrideCase struct{ input, override, want []byte }

// restoredCases are overrides that dropped LLGR_STALE from a route they still
// announce. Each want is the override with LLGR_STALE and no other change.
func restoredCases(t *testing.T) map[string]rawOverrideCase {
	t.Helper()
	edited := rawOriginIncomplete + rawEmptyASPath
	partial := rawBody(t, rawOriginIGP+rawEmptyASPath+"f0080004ffff0006", rawPrefix)
	return map[string]rawOverrideCase{
		"no communities left": {
			input:    rawStaleInput(t),
			override: rawBody(t, edited, rawPrefix),
			want:     rawBody(t, edited+rawStaleOnly, rawPrefix),
		},
		"other communities left": {
			input:    rawStaleInput(t),
			override: rawBody(t, edited+rawOrdinaryOnly, rawPrefix),
			want:     rawBody(t, edited+"d0080008"+"00640002"+"ffff0006", rawPrefix),
		},
		"route in MP_REACH_NLRI": {
			input:    rawStaleInput(t),
			override: rawBody(t, rawMPReachIPv6+edited, ""),
			want:     rawBody(t, rawMPReachIPv6+edited+rawStaleOnly, ""),
		},
		"received Partial bit": {
			input:    partial,
			override: rawBody(t, edited, rawPrefix),
			want:     rawBody(t, edited+"f0080004"+"ffff0006", rawPrefix),
		},
	}
}

// untouchedCases are overrides that owe the route no community: the route never
// carried LLGR_STALE, or the override kept it.
func untouchedCases(t *testing.T) map[string]rawOverrideCase {
	t.Helper()
	dropped := rawBody(t, rawOriginIncomplete+rawEmptyASPath, rawPrefix)
	kept := rawBody(t, rawOriginIncomplete+rawEmptyASPath+"c00804ffff0006", rawPrefix)
	return map[string]rawOverrideCase{
		"input without LLGR_STALE": {
			input:    rawBody(t, rawOriginIGP+rawEmptyASPath+rawOrdinaryOnly, rawPrefix),
			override: dropped,
			want:     dropped,
		},
		"input without communities": {
			input:    rawBody(t, rawOriginIGP+rawEmptyASPath, rawPrefix),
			override: dropped,
			want:     dropped,
		},
		"override kept it": {input: rawStaleInput(t), override: kept, want: kept},
	}
}

// TestIngressRawOverrideRestoresPreservedCommunity proves that an import filter
// which replaces the whole UPDATE cannot take LLGR_STALE off a route. Method:
// the filter answers a body without the community, and the test compares the
// body the import step hands to the RIB with the override plus that community.
// With nothing registered the override stands, so the community comes from the
// registry and from no constant of the engine's. An engine that cannot write the
// community refuses the route.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the route is further advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-4, import.
// PREVENTS: a route stored without the mark, which every later advertisement
// then sends as a fresh route.
//
// RFC requirement: RFC9494-4.3-2 positive -- a raw import answer that dropped LLGR_STALE is stored with LLGR_STALE put back and every other edit of the answer kept.
// RFC requirement: RFC9494-4.3-2 negative -- a raw import answer for a route without LLGR_STALE, or one that kept it, is stored byte for byte.
func TestIngressRawOverrideRestoresPreservedCommunity(t *testing.T) {
	requireLLGRStaleRegistered(t)
	for name, tc := range restoredCases(t) {
		t.Run(name, func(t *testing.T) {
			res := importRawOverride(t, rawOverrideReactor(tc.override), tc.input)
			require.True(t, res.accept)
			require.Equal(t, tc.want, res.modifiedPayload)
		})
	}
	for name, tc := range untouchedCases(t) {
		t.Run(name, func(t *testing.T) {
			res := importRawOverride(t, rawOverrideReactor(tc.override), tc.input)
			require.True(t, res.accept)
			require.Equal(t, tc.want, res.modifiedPayload)
		})
	}
	dropped := rawBody(t, rawOriginIncomplete+rawEmptyASPath, rawPrefix)
	t.Run("nothing registered", func(t *testing.T) {
		r := rawOverrideReactor(dropped)
		snap := filterapi.Snapshot()
		t.Cleanup(func() { filterapi.Restore(snap) })
		filterapi.ResetForTest()
		res := importRawOverride(t, r, rawStaleInput(t))
		require.True(t, res.accept)
		require.Equal(t, dropped, res.modifiedPayload)
	})
	t.Run("no COMMUNITIES handler", func(t *testing.T) {
		r := rawOverrideReactor(dropped)
		delete(r.attrModHandlers, uint8(attribute.AttrCommunity))
		require.False(t, importRawOverride(t, r, rawStaleInput(t)).accept)
	})
}

// TestEgressRawOverrideRestoresPreservedCommunity proves on the export chain what
// TestIngressRawOverrideRestoresPreservedCommunity proves on import. Method: the
// same answers, read from the wire override the step hands to the session write.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the route is further advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-4, export.
// PREVENTS: a route sent on without the mark when no judges-final member stands
// in the chain to put it back.
//
// RFC requirement: RFC9494-4.3-2 positive -- a raw export answer that dropped LLGR_STALE leaves the export chain with LLGR_STALE put back and every other edit of the answer kept.
// RFC requirement: RFC9494-4.3-2 negative -- a raw export answer for a route without LLGR_STALE, or one that kept it, leaves the export chain byte for byte.
func TestEgressRawOverrideRestoresPreservedCommunity(t *testing.T) {
	requireLLGRStaleRegistered(t)
	for name, tc := range restoredCases(t) {
		t.Run(name, func(t *testing.T) {
			res := exportRawOverride(t, rawOverrideReactor(tc.override), tc.input)
			require.True(t, res.accept)
			require.NotNil(t, res.wireOverride)
			require.Equal(t, tc.want, res.wireOverride.Payload())
		})
	}
	for name, tc := range untouchedCases(t) {
		t.Run(name, func(t *testing.T) {
			res := exportRawOverride(t, rawOverrideReactor(tc.override), tc.input)
			require.True(t, res.accept)
			require.NotNil(t, res.wireOverride)
			require.Equal(t, tc.want, res.wireOverride.Payload())
		})
	}
	t.Run("no COMMUNITIES handler", func(t *testing.T) {
		r := rawOverrideReactor(rawBody(t, rawOriginIncomplete+rawEmptyASPath, rawPrefix))
		delete(r.attrModHandlers, uint8(attribute.AttrCommunity))
		res := exportRawOverride(t, r, rawStaleInput(t))
		require.False(t, res.accept)
		require.True(t, res.failed, "a community the engine cannot write is a guard miss, not a policy decision")
	})
}

// TestRawOverrideRestoreLeavesWithdrawalAndEndOfRIBUntouched proves the restore
// adds nothing to a body that announces no route. Method: a filter answers a
// route that carries LLGR_STALE with a withdrawal or an End-of-RIB marker, on
// import and on export, and the body must leave the chain byte for byte.
//
// RFC 4724 Section 2 defines the marker by what it does not hold, so one with
// COMMUNITIES is no End-of-RIB.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-4, negative.
// PREVENTS: a withdrawal the peer answers with "missing well-known attribute",
// and an End-of-RIB the peer does not recognize.
func TestRawOverrideRestoreLeavesWithdrawalAndEndOfRIBUntouched(t *testing.T) {
	requireLLGRStaleRegistered(t)
	overrides := map[string][]byte{
		"IPv4 withdrawal":               nlriHex(t, "0002"+rawPrefix+"0000"),
		"MP_UNREACH_NLRI withdrawal":    rawBody(t, "800f08"+"000201"+"2020010db8", ""),
		"IPv4 unicast End-of-RIB":       nlriHex(t, "00000000"),
		"End-of-RIB of another family":  rawBody(t, "800f03"+"000201", ""),
		"withdrawal with an attribute":  rawBody(t, "800f08"+"000201"+"2020010db8"+rawOriginIGP, ""),
		"withdrawal with a community":   rawBody(t, "800f08"+"000201"+"2020010db8"+rawOrdinaryOnly, ""),
		"IPv4 withdrawal and attribute": nlriHex(t, "0002"+rawPrefix+"0004"+rawOriginIGP),
	}
	for name, override := range overrides {
		t.Run(name, func(t *testing.T) {
			input := rawStaleInput(t)
			imported := importRawOverride(t, rawOverrideReactor(override), input)
			require.True(t, imported.accept)
			require.Equal(t, override, imported.modifiedPayload)

			exported := exportRawOverride(t, rawOverrideReactor(override), input)
			require.True(t, exported.accept)
			require.NotNil(t, exported.wireOverride)
			require.Equal(t, override, exported.wireOverride.Payload())
		})
	}
}
