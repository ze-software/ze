// Design: docs/architecture/bgp/structural-forwarding.md -- the treatments a rail applies after the export chain
// RFC: standards/rfc/short/rfc9494.md -- Section 4.6, NO_EXPORT on stale routes
// Related: peer_forward_facts.go -- applyTreatmentCommunities, the helper every rail calls
// Related: filter_library.go -- runFinalJudges, which carries the treatments of the first pass

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// section46Type is a library member that answers what bgp-gr's llgr-egress
// answers toward an internal neighbor without LLGR (gr_filter.go,
// llgrEgressVerdict): the treatment attach-no-export, NO_EXPORT and LOCAL_PREF 0.
// The reactor may not import that filter. The treatment is the one bgp-gr
// registers, which this test binary links.
const (
	section46Type   = "reactor-library-test-section46"
	section46Export = "reactor-library-test export-section46"
)

func init() {
	treatment, ok := policyview.TreatmentNamed("attach-no-export")
	if !ok {
		panic("BUG: bgp-gr did not register attach-no-export")
	}
	fields := []routepolicy.Field{routepolicy.FieldCommunity, routepolicy.FieldLocalPreference}
	sets := append([]routepolicy.Field{treatment.Field()}, fields...)
	routepolicy.MustRegisterAttachment("bgp", section46Export, fields, sets)
	routepolicy.MustRegisterFilterType(section46Type, nil, sets)
	policychain.MustRegisterEvaluator(section46Type, rpc.OnErrorReject, func(string, map[string]any, routepolicy.InstanceResolver) (policychain.Evaluator, error) {
		return func(_ *policyview.View, sets *policychain.Sets) (policychain.Decision, error) {
			sets.SetTreatment(treatment)
			if err := sets.AddCommunity(uint32(attribute.CommunityNoExport)); err != nil {
				return policychain.DecisionPass, err
			}
			return policychain.DecisionPass, sets.LocalPreference(policychain.NumericActionSet, 0)
		}, nil
	})
}

// section46Policy compiles an export chain of the section46Type member, then the
// plugin filters external names.
func section46Policy(t *testing.T, external ...string) filterapi.Policy {
	t.Helper()
	reg, err := routepolicy.NewRegistry(routepolicy.Instance{Name: "stale46", Type: section46Type})
	require.NoError(t, err)
	members := []policychain.Member{{Name: "stale46"}}
	refs := []routepolicy.Ref{{Name: "stale46"}}
	for _, name := range external {
		members = append(members, policychain.Member{Name: name, Plugin: answerPlugin})
		refs = append(refs, routepolicy.Ref{Name: answerPlugin + ":" + name})
	}
	chain, err := policychain.Compile(section46Export, reg, members, routepolicy.FinalAccept, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	return mustPolicy(t, refs, routepolicy.FinalAccept).WithLibrary(chain)
}

// section46Attrs carries LLGR_STALE and 65000:200.
const section46Attrs = "40010100" + "40020602010000fde9" + "400304c0000201" + "40050400000064" + "c00808ffff0006fde800c8"

// TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone forwards one
// stale route on the live rail and on the route-server rail to two internal
// neighbors, and reads what each socket received. The export chain of the first
// answers as llgr-egress does under RFC 9494 Section 4.6. The chain of the second
// sets nothing. Both share the forwarding caches, so an attach that leaked across
// destinations would show.
//
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-5, live and
// route-server rails.
// PREVENTS: the neighbor's send-community, applied after the export chain, taking
// NO_EXPORT off the route.
//
// RFC requirement: RFC9494-4.6-2 positive -- on both forward rails, a neighbor whose export chain set attach-no-export receives the stale route with NO_EXPORT when its send-community is none, and with NO_EXPORT once when standard communities are sent.
// RFC requirement: RFC9494-4.6-2 negative -- on both forward rails, a neighbor whose export chain did not set the treatment receives the same route without NO_EXPORT.
func TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone(t *testing.T) {
	requireLLGRStaleRegistered(t)
	for name, tc := range map[string]struct {
		send             []string
		treated, control string // COMMUNITIES each neighbor receives
	}{
		"send none": {send: []string{"none"}, treated: "ffff0006" + "ffffff01", control: "ffff0006"},
		"send all":  {treated: "ffff0006" + "fde800c8" + "ffffff01", control: "ffff0006" + "fde800c8"},
	} {
		for _, fast := range []bool{false, true} {
			rail := "/live"
			if fast {
				rail = "/route server"
			}
			t.Run(name+rail, func(t *testing.T) {
				f := newAIGPReplayFixture(t, nil)
				other, otherConn := newAnnouncePeer(t, "198.18.232.3")
				f.r.peers[other.Settings().PeerKey()] = other
				f.r.fwdPool.registerOutgoingPool(fwdKey{peerAddr: other.Settings().PeerKey()}, 4096)
				f.r.updateGroups = newUpdateGroupIndex(true)
				f.destination.settings.ExportPolicy = section46Policy(t)
				other.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
				for _, peer := range []*Peer{f.destination, other} {
					peer.settings.GlobalLocalAS = 65000
					peer.settings.PeerAS = 65000 // internal
					peer.settings.SendCommunity = tc.send
					peer.settings.Bus = f.source.settings.Bus.Clone()
					peer.reactor = f.r
					peer.sendCtx.Store(f.source.sendCtx.Load())
					peer.sendCtxID, peer.recvCtxID = f.ctxID, f.ctxID
					peer.negotiated.Store(f.source.negotiated.Load())
					peer.session.sendCtxID = f.ctxID
					peer.session.negotiated = f.source.session.negotiated
				}
				publishTestBusGraph(t, f.r)
				f.destination.refreshForwardFacts()
				other.refreshForwardFacts()
				f.r.orderedEgressSteps = buildOrderedEgressSteps()

				id := f.receive(t, buildUpdatePayload(nlriHex(t, section46Attrs), []byte{24, 203, 0, 115}))
				if fast {
					update, ok := f.r.recentUpdates.Get(id)
					require.True(t, ok, "received UPDATE missing")
					skipped, sent := reactorForwardRS(f.r, update, id, f.source.Settings().Address, f.source)
					require.Empty(t, skipped)
					require.Equal(t, 2, sent)
					f.source.session.flushFwdDirty()
				} else {
					require.NoError(t, (&reactorAPIAdapter{r: f.r}).ForwardUpdate(selector.All(), id, "aigp-forwarder", plugin.SenderOf("aigp-forwarder")))
				}
				forwardSocketBarrier(t, f.r)

				treated := aigpSocketBodies(t, f.conn)
				require.Len(t, treated, 1)
				require.Equal(t, nlriHex(t, tc.treated), attributeValue(t, treated[0], attribute.AttrCommunity))
				require.Equal(t, []byte{0, 0, 0, 0}, attributeValue(t, treated[0], attribute.AttrLocalPref))
				control := aigpSocketBodies(t, otherConn)
				require.Len(t, control, 1)
				require.Equal(t, nlriHex(t, tc.control), attributeValue(t, control[0], attribute.AttrCommunity))
			})
		}
	}
}

// TestStaleReadvertisePreservesSection46NoExportUnderSendCommunityNone runs the
// stale readvertise rail over the recorded input of a received route, toward an
// internal neighbor that is sent no communities, and reads the body it hands to
// the writer. A member of the chain's first pass sets attach-no-export, and
// send-community is applied after that pass.
//
// It proves the helper's call on this rail, with and without the second pass of
// the opted-in members. It does not run llgr-egress itself: with that pass the
// opted-in filter answers after send-community, so its NO_EXPORT stays on the route
// by its own Add and this treatment is not what keeps it. No RFC tag for that reason.
//
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress R-7: no rail that
// applies send-community after the chain leaves a treatment out.
func TestStaleReadvertisePreservesSection46NoExportUnderSendCommunityNone(t *testing.T) {
	requireLLGRStaleRegistered(t)
	for name, runOpted := range map[string]bool{"with the opted-in pass": true, "without it": false} {
		t.Run(name, func(t *testing.T) {
			f := newStaleChangeFixture(t, true, "community", "local-preference")
			target := staleRefusedReceived(t, f)
			f.peer.settings.PeerAS = 65000 // internal
			f.peer.settings.SendCommunity = []string{"none"}
			f.peer.settings.ExportPolicy = section46Policy(t)
			f.peer.refreshForwardFacts()
			f.batch.PrePolicy = wireu.PrePolicyInput{
				Rail:               wireu.PrePolicyRailForward,
				ASN4:               true,
				AttributesDistinct: true,
				Attributes:         nlriHex(t, section46Attrs),
			}
			f.batch.Stale = 2

			chain := staleChainForBatch(f.peer, &f.batch)
			chain.judgeAll = true
			outcome, body, _, err := f.a.evaluateStaleForwardWholeChain(f.peer, chain, &f.batch, target.sender, f.batch.Stale, runOpted)
			require.NoError(t, err)
			require.Equal(t, staleModify, outcome)
			require.Equal(t, nlriHex(t, "ffff0006"+"ffffff01"), attributeValue(t, body, attribute.AttrCommunity))
			require.Equal(t, []byte{0, 0, 0, 0}, attributeValue(t, body, attribute.AttrLocalPref))
		})
	}
}

// TestLLGREgressTreatmentSurvivesFinalJudge proves that a treatment set in the
// chain's first run is still in its result after the pass that runs the
// judges-final members again over the rewritten body. Method: a member sets the
// treatment, another rewrites the body, and the judge answers accept with no sets.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress A-5, runFinalJudges.
// PREVENTS: the second pass replacing the treatments of the first with its own.
func TestLLGREgressTreatmentSurvivesFinalJudge(t *testing.T) {
	treatment, ok := policyview.TreatmentNamed("attach-no-export")
	require.True(t, ok)
	f := newStaleChangeFixture(t, true, "community", "local-preference")
	f.answers = map[string]rpc.FilterUpdateOutput{
		"stale": {Action: rpc.FilterAccept},
		"other": stripLLGRStale,
	}
	f.peer.settings.ExportPolicy = section46Policy(t, "stale", "other")
	res := runForwardChain(f, staleChainFor(f.peer, 1), nlriHex(t, llgrStaleBody))
	require.True(t, res.accept)
	f.callMu.Lock()
	defer f.callMu.Unlock()
	require.Equal(t, []string{"stale", "other", "stale"}, f.calls, "the judge ran again")
	require.Equal(t, treatment.Bit(), res.treatments)
}
