package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The egress/ingress policy chains are guards whose purpose is to reject. Their
// former guard fused two unrelated conditions into one permissive early return:
//
//	if len(exportFilters) == 0 || r.api == nil { return egressStepResult{accept: true} }
//
// len == 0 is a legitimate accept (no export/import policy configured); r.api ==
// nil while filters ARE configured is a guard MISS -- the filter engine that
// enforces the policy is absent. Returning accept: true silently sent the route
// UNFILTERED, the exact fail-open its sibling default-originate
// (peer_initial_sync.go) already rejects loudly. These tests drive the
// reactor's own chain methods (the guard's entry points -- forwardUpdateCore
// calls runEgressPolicyChain at reactor_api_forward.go:500; reactor_notify.go:424
// calls runIngressPolicyChain) and pin each split case.
//
// captureWarnPeers and peerWithExportPolicy live in the sibling test files
// (egress_inject_filter_test.go); testWireUpdate lives in session_prefix_test.go.
//
// Spec: plan/spec-fixit-private-asn-leak-deferred-nil-api-fail-open.md (AC-1, AC-2, AC-4).

// TestRunEgressPolicyChainASN4NilAPIWithExportFiltersFailsClosed drives the
// shared export chain body -- the one BOTH egress paths reach.
//
// VALIDATES: AC-1. runEgressPolicyChainASN4 with export filters + nil api must
// suppress (accept == false) AND Warn, matching filter_chain.go:368-371.
// PREVENTS: a peer with an export policy sending routes UNFILTERED when the API
// server is absent (an RFC 6996 private-ASN / policy leak), silently.
func TestRunEgressPolicyChainASN4NilAPIWithExportFiltersFailsClosed(t *testing.T) {
	rec := captureWarnPeers(t)

	r := &Reactor{} // r.api == nil: the whole subject
	filters := []routepolicy.Ref{{Name: "reject-private-asn"}}

	res := r.runEgressPolicyChainASN4(mustPolicy(t, filters, routepolicy.FinalAccept), "10.0.0.1", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate([]byte{0, 0, 0, 0}), false)

	require.False(t, res.accept,
		"nil API server with export filters configured must suppress the route (fail closed), not accept it unfiltered")
	assert.Nil(t, res.wireOverride, "a suppressed route carries no wire override")
	require.Contains(t, rec.warnedPeers(), "10.0.0.1",
		"the guard miss must be logged at Warn naming the peer, not silently dropped")
}

// TestRunEgressPolicyChainNilAPIWithExportFiltersFailsClosed drives the
// forwarded-route egress entry, which delegates to the shared body.
//
// VALIDATES: AC-1. runEgressPolicyChain must not accept before delegating; nil
// api + export filters suppresses and warns.
// PREVENTS: the forwarded (route-reflected) path leaking unfiltered routes when
// the split fixes only the shared body but leaves the entry permissive.
func TestRunEgressPolicyChainNilAPIWithExportFiltersFailsClosed(t *testing.T) {
	rec := captureWarnPeers(t)

	r := &Reactor{}
	filters := []routepolicy.Ref{{Name: "reject-private-asn"}}

	res := r.runEgressPolicyChain(mustPolicy(t, filters, routepolicy.FinalAccept), "10.0.0.2", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate([]byte{0, 0, 0, 0}))

	require.False(t, res.accept,
		"forwarded egress path: nil API server with export filters must suppress, not accept")
	require.Contains(t, rec.warnedPeers(), "10.0.0.2",
		"the guard miss must be logged at Warn naming the peer")
}

// TestRunEgressPolicyChainAbsentExportFollowsRFC8212Default pins the legitimate accept, and
// the RFC 8212 default that an absent export policy gives an EBGP destination.
//
// VALIDATES: AC-2. A policy with no export filters is not a guard miss: an
// explicit accepting final accepts with no warn, even with a nil api, and so
// does an absent policy toward an internal destination. An absent policy toward
// an EBGP destination is a policy outcome, not a failure: it rejects, unfailed,
// with no warn. RFC 8212 Section 3: "Routes SHALL NOT be added to an
// Adj-RIB-Out associated with an EBGP peer if no explicit Export Policy has
// been applied."
// PREVENTS: the fail-closed split over-firing and denying peers that simply have
// no export filters, and an absent policy advertising to an EBGP peer.
func TestRunEgressPolicyChainAbsentExportFollowsRFC8212Default(t *testing.T) {
	rec := captureWarnPeers(t)

	r := &Reactor{}

	res := r.runEgressPolicyChain(mustPolicy(t, nil, routepolicy.FinalAccept), "10.0.0.3", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate([]byte{0, 0, 0, 0}))

	require.True(t, res.accept,
		"an accepting export policy with no filters is a legitimate accept, not a guard miss")

	res = r.runEgressPolicyChain(filterapi.Policy{}, "10.0.0.6", 65000, 65000, true, explicitExportTestSession(false), testWireUpdate([]byte{0, 0, 0, 0}))

	require.True(t, res.accept,
		"no export policy configured toward an internal destination is a legitimate accept")

	res = r.runEgressPolicyChain(filterapi.Policy{}, "10.0.0.7", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate([]byte{0, 0, 0, 0}))

	require.False(t, res.accept,
		"RFC 8212 Section 3: no export policy toward an EBGP destination rejects")
	require.False(t, res.failed,
		"the RFC 8212 default is a policy outcome, not a step that could not run")
	for _, addr := range []string{"10.0.0.3", "10.0.0.6", "10.0.0.7"} {
		assert.NotContains(t, rec.warnedPeers(), addr,
			"no filters is not a miss -- it must not warn")
	}
}

// TestRunIngressPolicyChainNilAPIWithImportFiltersFailsClosed gives the ingress
// chain the same fail-closed treatment (AC-4: same, not different).
//
// VALIDATES: AC-4. An import filter is equally a guard; nil api + import filters
// drops the route (accept == false) AND warns.
// PREVENTS: accepting unfiltered INBOUND routes (bypassing a security/ACL import
// policy) when the filter engine is absent.
func TestRunIngressPolicyChainNilAPIWithImportFiltersFailsClosed(t *testing.T) {
	rec := captureWarnPeers(t)

	r := &Reactor{}
	addr := netip.MustParseAddr("10.0.0.4")
	peer := NewPeer(&PeerSettings{
		Address:      addr,
		LocalAS:      65000,
		PeerAS:       65001,
		ImportPolicy: mustPolicy(t, []routepolicy.Ref{{Name: "block-bogons"}}, routepolicy.FinalAccept),
	})

	res := r.runIngressPolicyChain(peer, addr, nil, testWireUpdate([]byte{0, 0, 0, 0}), []byte{0, 0, 0, 0})

	require.False(t, res.accept,
		"ingress: nil API server with import filters must drop the route (fail closed), not accept unfiltered")
	require.Contains(t, rec.warnedPeers(), "10.0.0.4",
		"the ingress guard miss must be logged at Warn naming the peer")
}

// TestRunIngressPolicyChainNoImportFiltersAccepts pins the ingress accept.
//
// VALIDATES: AC-2 (ingress side). No import policy configured is a legitimate
// accept: accept, no warn, even with a nil api.
// PREVENTS: the ingress split denying peers that simply have no import policy.
func TestRunIngressPolicyChainNoImportFiltersAccepts(t *testing.T) {
	rec := captureWarnPeers(t)

	r := &Reactor{}
	addr := netip.MustParseAddr("10.0.0.5")
	peer := NewPeer(&PeerSettings{
		Address: addr,
		LocalAS: 65000,
		PeerAS:  65001,
	})

	res := r.runIngressPolicyChain(peer, addr, nil, testWireUpdate([]byte{0, 0, 0, 0}), []byte{0, 0, 0, 0})

	require.True(t, res.accept,
		"no import policy configured is a legitimate accept, not a guard miss")
	assert.NotContains(t, rec.warnedPeers(), "10.0.0.5",
		"no filters is not a miss -- it must not warn")
}

// The modify-failure guard, driven from its own entry point.
//
// T1-1 made five call sites fail closed when buildModifiedPayload reports that
// it could not apply the modifications it was given. Four of the five were
// tested; the two in this file were not. Every test that touched the branch
// called buildModifiedPayload DIRECTLY, which proves the helper reports the
// failure and says nothing about whether these two callers act on it
// (ai/rules/evidence.md: drive the guard from its entry point, never
// the helper alone).
//
// The ingress one is the sharper of the two. It converts an import-modify
// failure from accept-unmodified into a DROP on the receive path, so an
// unexercised guard here is silent route loss rather than a leak.
//
// Reaching the branch needs the policy chain to return a set, which needs a
// filter answer. A plugin's answer comes off a live plugin socket, so these
// tests set r.filterTransportSeam to an answerTransport and leave EVERYTHING
// else on the real path: the real library chain runs, the real Chain.Apply
// writes the operation, and the real buildModifiedPayload refuses.
//
// The refusal is induced the way a deployment would meet it: attrModHandlers has
// no entry for the code the filter asked to change, so the operation is never
// applied and the build reports modifyFailureNoHandler. Forwarding then would
// send a route the policy had not changed.

// policyChainAdvertisingBody is the minimal ADVERTISING UPDATE body the
// modifying chain tests drive: withdrawn-len 0, attr-len 0, one NLRI prefix
// 10.0.0.0/24.
//
// It was `{0, 0, 0, 0}` before 2026-08-04, which is a legacy RFC 4724 Section 2
// End-of-RIB marker. buildModifiedPayload refuses to CREATE a path attribute on
// a body that advertises nothing (advertiseGate, forward_build.go), so on that
// body the filter's LOCAL_PREF Set was dropped before the guard these tests
// exist to drive was ever reached. The raw-override tests below keep the 4-byte
// body on purpose: it is the decode boundary they pin.
func policyChainAdvertisingBody() []byte { return []byte{0, 0, 0, 0, 24, 10, 0, 0} }

// setLocalPrefPolicy is a policy of the one plugin filter set-local-pref,
// which localPref200Transport answers with a typed set of local-preference
// 200; Chain.Apply turns it into one AttrModSet operation on code 5.
func setLocalPrefPolicy(t *testing.T) filterapi.Policy {
	t.Helper()
	return answerPolicy(t, routepolicy.FinalAccept, "set-local-pref")
}

// VALIDATES: AC-12. runIngressPolicyChain drops the route (accept == false) when
// the import chain asked for a modification that could not be applied.
// PREVENTS: installing a route the import policy rejected. An import filter can
// be security or ACL policy, so accepting the unmodified route puts exactly what
// the policy exists to strip into the RIB.
func TestRunIngressPolicyChainModifyFailureFailsClosed(t *testing.T) {
	addr := netip.MustParseAddr("10.0.0.6")
	peer := NewPeer(&PeerSettings{
		Address:      addr,
		LocalAS:      65000,
		PeerAS:       65001,
		ImportPolicy: setLocalPrefPolicy(t),
	})

	r := &Reactor{
		filterTransportSeam: localPref200Transport(),
		// No handler for LOCAL_PREF, so the operation the filter asked for is
		// never applied and the build reports it.
		attrModHandlers: map[uint8]filterapi.AttrModHandler{},
	}

	body := policyChainAdvertisingBody()
	res := r.runIngressPolicyChain(peer, addr, nil, testWireUpdate(body), body)

	require.False(t, res.accept,
		"an import modification that could not be applied must DROP the route, never accept it unmodified")
	assert.Nil(t, res.modifiedPayload, "a dropped route carries no payload")
	assert.False(t, res.teardown, "a modify failure is not a session-teardown request")
}

// VALIDATES: AC-12. runEgressPolicyChainASN4 suppresses the route for this peer
// (accept == false) AND marks failed, when the export chain asked for a
// modification that could not be applied.
// PREVENTS: sending the route UNFILTERED, which leaks whatever the export policy
// was stripping (RFC 6996 private ASNs, RFC 7947 control communities). failed
// also keeps the stored-route relay's completeness check from recording a step
// that could not run as "policy said no".
func TestRunEgressPolicyChainASN4ModifyFailureFailsClosed(t *testing.T) {
	r := &Reactor{
		filterTransportSeam: localPref200Transport(),
		attrModHandlers:     map[uint8]filterapi.AttrModHandler{},
	}

	body := policyChainAdvertisingBody()
	res := r.runEgressPolicyChainASN4(setLocalPrefPolicy(t), "10.0.0.7", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body), false)

	require.False(t, res.accept,
		"an export modification that could not be applied must suppress the route, never send it unmodified")
	require.True(t, res.failed,
		"the chain COULD NOT RUN to completion; that is not a policy decision (egressStepResult.failed)")
	assert.Nil(t, res.wireOverride, "a suppressed route carries no wire override")
}

// VALIDATES: AC-12. runEgressPolicyChain, the forwarded-route entry, reaches the
// same guard through the shared body rather than accepting first.
// PREVENTS: the forwarded (route-reflected) rail leaking when a fix lands only on
// the shared body. This is the same split the nil-api tests above pin.
func TestRunEgressPolicyChainModifyFailureFailsClosed(t *testing.T) {
	r := &Reactor{
		filterTransportSeam: localPref200Transport(),
		attrModHandlers:     map[uint8]filterapi.AttrModHandler{},
	}

	body := policyChainAdvertisingBody()
	res := r.runEgressPolicyChain(setLocalPrefPolicy(t), "10.0.0.8", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body))

	require.False(t, res.accept, "forwarded egress path must suppress on a modify failure")
	require.True(t, res.failed, "a step that could not run is not a policy decision")
}

// The raw-override guard, driven from its own entry points.
//
// A filter that reads raw answers with a full UPDATE-body replacement rather
// than a set, for surgery a set cannot express. decodeFilterRawOverride
// (filter_chain.go) refuses anything shorter than four bytes, which is the
// shortest possible body (withdrawn-len(2) + attr-len(2)). Nil once had ONE
// meaning at both call sites: "no raw override", so a filter that asked for a
// replacement it could not encode was indistinguishable from a filter that never
// asked, and the route went out UNMODIFIED carrying exactly what the raw filter
// was rewriting.
//
// The library chain makes a raw answer terminal (runLibraryChain), so no set
// below the raw check runs either: there is no second chance to notice.
//
// Spec: plan/spec-fixit-stored-route-relay-hardening.md (AC-9).

// shortRawTransport answers every raw-reading filter with a modify whose raw
// override is too short to be an UPDATE body. Three bytes: one below the
// four-byte minimum, which is the boundary the guard turns on.
func shortRawTransport() *answerTransport { return rawAnswerTransport([]byte{0x00, 0x00, 0x00}) }

// VALIDATES: AC-9. runEgressPolicyChainASN4 suppresses (accept == false) AND
// marks failed when a raw filter's override cannot be decoded.
// PREVENTS: forwarding the ORIGINAL body after a filter asked for it to be
// replaced -- the RFC 6996 private-ASN leak class this file exists to stop, and
// silently, because the discarded nil looked exactly like "no override".
func TestRunEgressPolicyChainASN4ShortRawOverrideFailsClosed(t *testing.T) {
	rec := captureFwdWarnPeers(t)

	r := &Reactor{
		filterTransportSeam: shortRawTransport(),
		attrModHandlers:     map[uint8]filterapi.AttrModHandler{},
	}

	body := []byte{0, 0, 0, 0}
	res := r.runEgressPolicyChainASN4(answerPolicy(t, routepolicy.FinalAccept, "mp-reach-surgery"), "10.0.0.11", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body), false)

	require.False(t, res.accept,
		"a raw override that cannot be decoded must suppress the route, never send the original unmodified")
	require.True(t, res.failed,
		"the filter asked for a replacement ze could not apply; that is not a policy decision (egressStepResult.failed)")
	assert.Nil(t, res.wireOverride, "a suppressed route carries no wire override")
	require.Contains(t, rec.warnedPeers(), "10.0.0.11",
		"the guard miss must be logged at Warn naming the peer, not silently discarded")
}

// VALIDATES: AC-9 (ingress side). runIngressPolicyChain drops the route when a
// raw filter's override cannot be decoded.
// PREVENTS: caching and dispatching the unmodified route on the RECEIVE path,
// which is route content the import policy had rewritten reaching the RIB.
func TestRunIngressPolicyChainShortRawOverrideFailsClosed(t *testing.T) {
	rec := captureFwdWarnPeers(t)

	addr := netip.MustParseAddr("10.0.0.12")
	peer := NewPeer(&PeerSettings{
		Address:      addr,
		LocalAS:      65000,
		PeerAS:       65001,
		ImportPolicy: answerPolicy(t, routepolicy.FinalAccept, "mp-reach-surgery"),
	})
	r := &Reactor{
		filterTransportSeam: shortRawTransport(),
		attrModHandlers:     map[uint8]filterapi.AttrModHandler{},
	}

	body := []byte{0, 0, 0, 0}
	res := r.runIngressPolicyChain(peer, addr, nil, testWireUpdate(body), body)

	require.False(t, res.accept,
		"an import raw override that cannot be decoded must DROP the route, never accept it unmodified")
	assert.Nil(t, res.modifiedPayload, "a dropped route carries no payload")
	assert.False(t, res.teardown, "an undecodable raw override is not a session-teardown request")
	require.Contains(t, rec.warnedPeers(), "10.0.0.12",
		"the ingress guard miss must be logged at Warn naming the peer")
}

// VALIDATES: AC-9 (the no-over-fire half). An EMPTY raw stays the ordinary "no
// override" case, and a four-byte raw -- the shortest legal body, the exact
// boundary -- is still applied.
// PREVENTS: the new guard turning every text-delta filter into a refusal, and
// pins the boundary at one-below/at rather than only at an extreme, which is the
// fixture trap in ai/rules/interop-and-goal-validation.md.
func TestPolicyChainRawOverrideBoundary(t *testing.T) {
	body := []byte{0, 0, 0, 0}

	t.Run("empty raw is not an override", func(t *testing.T) {
		rec := captureFwdWarnPeers(t)
		accepting := &answerTransport{reads: []string{rpc.FilterFieldRaw},
			answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
			}}
		r := &Reactor{
			filterTransportSeam: accepting,
			attrModHandlers:     map[uint8]filterapi.AttrModHandler{},
		}

		res := r.runEgressPolicyChainASN4(answerPolicy(t, routepolicy.FinalAccept, "plain"), "10.0.0.13", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body), false)

		require.Equal(t, 1, accepting.calls(), "the raw-reading filter was asked")
		require.True(t, res.accept, "a filter that asked for no raw override must still accept")
		assert.False(t, res.failed, "no override requested is not a failure")
		assert.NotContains(t, rec.warnedPeers(), "10.0.0.13",
			"an absent override is not a guard miss -- it must not warn")
	})

	t.Run("four-byte raw is applied", func(t *testing.T) {
		r := &Reactor{
			filterTransportSeam: rawAnswerTransport([]byte{0, 0, 0, 0}),
			attrModHandlers:     map[uint8]filterapi.AttrModHandler{},
		}

		res := r.runEgressPolicyChainASN4(answerPolicy(t, routepolicy.FinalAccept, "mp-reach-surgery"), "10.0.0.14", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body), false)

		require.True(t, res.accept, "a decodable raw override must be accepted, not refused")
		assert.False(t, res.failed, "an applied override is not a failure")
		require.NotNil(t, res.wireOverride, "the raw override must reach the caller")
	})
}

// VALIDATES: AC-12 (the no-over-fire half). A filter modification that CAN be
// applied still modifies the route on both chains, so the guard has not been
// turned into a blanket refusal of every modification.
// PREVENTS: the fail-closed branch swallowing the working path. A guard that
// denies everything passes every negative test above and is useless.
func TestPolicyChainAppliedModificationStillModifies(t *testing.T) {
	handlers := attrModHandlersWithDefaults()
	body := policyChainAdvertisingBody()

	t.Run("ingress", func(t *testing.T) {
		addr := netip.MustParseAddr("10.0.0.9")
		peer := NewPeer(&PeerSettings{
			Address:      addr,
			LocalAS:      65000,
			PeerAS:       65001,
			ImportPolicy: setLocalPrefPolicy(t),
		})
		r := &Reactor{
			filterTransportSeam: localPref200Transport(),
			attrModHandlers:     handlers,
		}

		res := r.runIngressPolicyChain(peer, addr, nil, testWireUpdate(body), body)

		require.True(t, res.accept, "an applicable modification must not be refused")
		require.NotNil(t, res.modifiedPayload, "the modified payload must reach the caller")
		assert.NotEqual(t, body, res.modifiedPayload, "the payload must actually differ")
	})

	t.Run("egress", func(t *testing.T) {
		r := &Reactor{
			filterTransportSeam: localPref200Transport(),
			attrModHandlers:     handlers,
		}

		res := r.runEgressPolicyChainASN4(setLocalPrefPolicy(t), "10.0.0.10", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body), false)

		require.True(t, res.accept, "an applicable modification must not be refused")
		assert.False(t, res.failed, "an applied modification is not a failure")
		require.NotNil(t, res.wireOverride, "the wire override must reach the caller")
	})
}

// VALIDATES: the advertise gate is driven from the POLICY-CHAIN entry point, not
// only from buildModifiedPayload. A filter set that would CREATE LOCAL_PREF on
// a relayed withdrawal creates nothing, and the route is still forwarded.
//
// PREVENTS: a coverage hole an independent review found on 2026-08-04. Producer 4
// of the spec's Follow-On 2 table -- a policy chain's sets landing on
// genericAttrSetHandler -- reaches buildModifiedPayload through
// runIngressPolicyChainMeta / runEgressPolicyChain, and every other test in this file
// now passes an ADVERTISING body, so no test sent a withdraw-only body down this
// rail (ai/rules/evidence.md: drive the guard from its entry point, never the
// helper alone).
//
// RFC 4271 Section 4.3: a message that withdraws only "will not include path
// attributes". Section 6.3 makes one stamped attribute a Missing Well-known
// Attribute error at the receiver.
func TestPolicyChainCreatesNoAttributeOnAWithdrawal(t *testing.T) {
	// withdrawn-len 4, prefix 10.0.0.0/24, attr-len 0. No attributes at all.
	withdrawal := []byte{0, 4, 24, 10, 0, 0, 0, 0}

	// The filter is asked on every rail below, so the advertise gate, not a
	// chain that skipped the member, is what leaves the withdrawal alone.
	newReactor := func(t *testing.T) *Reactor {
		transport := localPref200Transport()
		t.Cleanup(func() {
			if transport.calls() == 0 {
				t.Error("the set-local-pref filter was never asked, so the advertise gate was not reached")
			}
		})
		return &Reactor{
			filterTransportSeam: transport,
			attrModHandlers:     attrModHandlersWithDefaults(),
		}
	}

	t.Run("ingress", func(t *testing.T) {
		addr := netip.MustParseAddr("10.0.0.20")
		peer := NewPeer(&PeerSettings{
			Address:      addr,
			LocalAS:      65000,
			PeerAS:       65001,
			ImportPolicy: setLocalPrefPolicy(t),
		})

		res := newReactor(t).runIngressPolicyChain(peer, addr, nil, testWireUpdate(withdrawal), withdrawal)

		require.True(t, res.accept, "a withdrawal the chain cannot decorate is still accepted")
		assert.Nil(t, res.modifiedPayload,
			"nothing landed, so the withdrawal keeps its own bytes")
	})

	t.Run("egress", func(t *testing.T) {
		res := newReactor(t).runEgressPolicyChainASN4(setLocalPrefPolicy(t), "10.0.0.21", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(withdrawal), false)

		require.True(t, res.accept, "a withdrawal the chain cannot decorate is still forwarded")
		assert.False(t, res.failed, "refusing to create is not a step that could not run")
		assert.Nil(t, res.wireOverride,
			"no override, so the relay forwards the source withdrawal unchanged")
	})

	// The control on the same rail: an ADVERTISING body still gets LOCAL_PREF, so
	// a gate stuck closed reddens here rather than passing both halves above.
	t.Run("advertising-body-still-modified", func(t *testing.T) {
		body := policyChainAdvertisingBody()
		res := newReactor(t).runEgressPolicyChainASN4(setLocalPrefPolicy(t), "10.0.0.22", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body), false)

		require.True(t, res.accept)
		require.NotNil(t, res.wireOverride, "an advertisement is still decorated")
		assert.Contains(t, rebuiltAttrs(t, res.wireOverride.Payload()), byte(5),
			"the filter's LOCAL_PREF (code 5) reaches a body that advertises something")
	})
}

// prependTwicePolicy is a library policy at attachment whose one member asks
// the chain to prepend the local AS twice (Sets.PrependASPath), which reaches
// libraryASPathOps with the width the entry point hands the chain. It sets
// libraryIntentEval for the test and clears it after.
func prependTwicePolicy(t *testing.T, attachment string) filterapi.Policy {
	t.Helper()
	libraryIntentEval = func(_ *policyview.View, s *policychain.Sets) error { return s.PrependASPath(2) }
	t.Cleanup(func() { libraryIntentEval = nil })
	return libraryPolicy(t, attachment, libraryTypeIntents, routepolicy.FinalAccept)
}

// asPathBodyAtWidth answers an UPDATE body whose AS_PATH is encoded at the given
// width, holding AS 64496.
func asPathBodyAtWidth(asn4 bool) []byte {
	value := []byte{byte(attribute.ASSequence), 1, 0xFB, 0xF0}
	if asn4 {
		value = []byte{byte(attribute.ASSequence), 1, 0, 0, 0xFB, 0xF0}
	}
	_, payload := prependFixture(value, nil)
	return payload
}

// widthName names a subtest after the width it drives, so a failure says which
// polarity broke.
func widthName(asn4 bool) string {
	if asn4 {
		return "four_octet_session"
	}
	return "two_octet_session"
}

// TestImportChainPassesTheSourceContextWidthToThePrepend drives the ingress
// entry point rather than the extractor, so the width the extractor receives is
// the one runIngressPolicyChain reads from the source encoding context instead
// of one the test supplies.
//
// VALIDATES: the Wiring Test row for the import chain. A literal width at that
// call site leaves the rebuilt AS_PATH undecodable at the session's own width.
// PREVENTS: a stored route whose AS_PATH does not decode at its own context's
// width.
func TestImportChainPassesTheSourceContextWidthToThePrepend(t *testing.T) {
	for _, asn4 := range []bool{false, true} {
		t.Run(widthName(asn4), func(t *testing.T) {
			ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(asn4))
			require.NoError(t, err, "the source session negotiated a width")

			addr := netip.MustParseAddr("10.0.0.20")
			peer := NewPeer(&PeerSettings{
				Address:      addr,
				LocalAS:      65000,
				PeerAS:       65001,
				ImportPolicy: prependTwicePolicy(t, libraryIntentImport),
			})
			r := &Reactor{attrModHandlers: attrModHandlersWithDefaults()}

			body := asPathBodyAtWidth(asn4)
			res := r.runIngressPolicyChain(peer, addr, nil, wireu.NewWireUpdate(body, ctxID), body)

			require.True(t, res.accept, "the import chain accepted the modified route")
			require.NotNil(t, res.modifiedPayload, "the import chain rebuilt the payload")

			value, found := attrValueFromPayload(t, res.modifiedPayload, attribute.AttrASPath)
			require.True(t, found, "the rebuilt payload carries an AS_PATH")
			path, err := attribute.ParseASPath(value, asn4)
			require.NoError(t, err, "the rebuilt AS_PATH decodes at the source session's width")
			assert.Equal(t, []uint32{65000, 65000, 64496}, flatASNs(path),
				"the local AS leads the path twice, at the session's width")
		})
	}
}

// TestExportChainPassesItsWidthToThePrepend is the egress twin. The width is
// the chain's own asn4 argument, which Peer.egressGate fills with the
// destination's send context and runEgressPolicyChain with the source's.
//
// VALIDATES: the Wiring Test row for the export chain.
// PREVENTS: an UPDATE a two-octet peer answers with a NOTIFICATION.
func TestExportChainPassesItsWidthToThePrepend(t *testing.T) {
	for _, asn4 := range []bool{false, true} {
		t.Run(widthName(asn4), func(t *testing.T) {
			ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(asn4))
			require.NoError(t, err, "the destination session negotiated a width")

			r := &Reactor{attrModHandlers: attrModHandlersWithDefaults()}

			body := asPathBodyAtWidth(asn4)
			res := r.runEgressPolicyChainASN4(prependTwicePolicy(t, libraryIntentExport), "10.0.0.21", 65001, 65000, false, explicitExportTestSession(true),
				wireu.NewWireUpdate(body, ctxID), asn4)

			require.True(t, res.accept, "the export chain accepted the modified route")
			require.NotNil(t, res.wireOverride, "the export chain produced a wire override")

			value, found := attrValueFromPayload(t, res.wireOverride.Payload(), attribute.AttrASPath)
			require.True(t, found, "the override carries an AS_PATH")
			path, err := attribute.ParseASPath(value, asn4)
			require.NoError(t, err, "the override's AS_PATH decodes at the destination's width")
			assert.Equal(t, []uint32{65000, 65000, 64496}, flatASNs(path),
				"the local AS leads the path twice, at the session's width")
		})
	}
}

// TestForwardedExportChainPassesTheSourceContextWidthToThePrepend drives
// runEgressPolicyChain, the FORWARDED egress entry, whose width is not an
// argument: it reads the source encoding context, because a forwarded wire is
// still in the sending peer's encoding.
//
// The chain test above enters one layer lower, at runEgressPolicyChainASN4, so
// it proves the shared body forwards the width it is given and says nothing
// about where that width comes from. This is the other producer.
//
// VALIDATES: the Wiring Test row for the export chain, on the forwarded rail.
// PREVENTS: a relayed route prepended at the destination's width when the bytes
// are still in the source's.
func TestForwardedExportChainPassesTheSourceContextWidthToThePrepend(t *testing.T) {
	for _, asn4 := range []bool{false, true} {
		t.Run(widthName(asn4), func(t *testing.T) {
			ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(asn4))
			require.NoError(t, err, "the source session negotiated a width")

			r := &Reactor{attrModHandlers: attrModHandlersWithDefaults()}

			body := asPathBodyAtWidth(asn4)
			res := r.runEgressPolicyChain(prependTwicePolicy(t, libraryIntentExport), "10.0.0.22", 65001, 65000, false, explicitExportTestSession(true),
				wireu.NewWireUpdate(body, ctxID))

			require.True(t, res.accept, "the forwarded export chain accepted the modified route")
			require.NotNil(t, res.wireOverride, "the forwarded export chain produced a wire override")

			value, found := attrValueFromPayload(t, res.wireOverride.Payload(), attribute.AttrASPath)
			require.True(t, found, "the override carries an AS_PATH")
			path, err := attribute.ParseASPath(value, asn4)
			require.NoError(t, err, "the override's AS_PATH decodes at the source session's width")
			assert.Equal(t, []uint32{65000, 65000, 64496}, flatASNs(path),
				"the local AS leads the path twice, at the source session's width")
		})
	}
}

// TestOrderedEgressStepsHoldNoDrainStep verifies that the drain rewrite lives
// solely at Session.writeUpdateBody and never as a step in orderedEgressSteps,
// and that an export policy rejection during an active drain leaves the route
// rejected and never produces a tagged wire override.
//
// VALIDATES: redesign 2026-10-14: orderedEgressSteps contains only the peer
// export policy chain (no drain step), so policy-rejected routes are never
// tagged or emitted during a drain.
// PREVENTS: re-introducing a second drain step in orderedEgressSteps that tags
// routes outside Session.writeUpdateBody or leaks across policy rejection.
func TestOrderedEgressStepsHoldNoDrainStep(t *testing.T) {
	r := New(&Config{LocalAS: 65000})
	r.setDrainScope(drainverdict.Scope{
		Router: true,
		Epoch:  drainverdict.Epoch{Counter: 1},
	})

	steps := buildOrderedEgressSteps()
	require.Len(t, steps, 1, "orderedEgressSteps must hold only the peer policy chain step")
	assert.Equal(t, policyChainStepName, steps[0].name,
		"no drain step may appear in orderedEgressSteps")

	// Export policy that rejects every route (FinalReject, no members).
	rejectPolicy := mustPolicy(t, nil, routepolicy.FinalReject)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	body := asPathBodyAtWidth(true)
	res := r.runEgressPolicyChain(rejectPolicy, "10.0.0.22", 65001, 65000, false, explicitExportTestSession(true),
		wireu.NewWireUpdate(body, ctxID))
	assert.False(t, res.accept, "an export policy reject must still drop the route during drain")
	assert.Nil(t, res.wireOverride, "a rejected route must carry no drain wire override")
}
