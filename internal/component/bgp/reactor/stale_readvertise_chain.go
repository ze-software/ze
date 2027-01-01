// Design: docs/architecture/core-design.md -- the stale readvertise rail
// Overview: reactor_api_batch.go -- sendStaleReadvertise, decideStaleReadvertise
//
// The plugin-filter half of the stale readvertise rail: the destination's
// export chain, run with only the members whose filter declares readvertise
// (rpc.FilterDecl.Readvertise), or whole for a route older than the destination's
// current export policy.

package reactor

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// metaStaleKey is the established GR/LLGR metadata field shared by retained
// re-advertisement and selected-output reconstruction.
const metaStaleKey = "stale"

// staleExportRetryMax bounds pre-write re-decision attempts on the stale
// readvertise rail when concurrent export policy reloads advance
// Peer.exportGeneration before writeMu admission (D-5, AC-11).
const staleExportRetryMax = 8

var (
	// errExportGenerationChanged reports that Peer.exportGeneration advanced
	// between a stale-rail policy decision and final write admission under writeMu.
	errExportGenerationChanged = errors.New("stale re-advertise: export policy generation changed before write admission")

	// errStaleReadvertiseRetryExhausted reports that export policy reloads
	// superseded every allowed retry attempt on the stale readvertise rail.
	errStaleReadvertiseRetryExhausted = fmt.Errorf("%w: export policy changed across %d retry attempts", errStaleReadvertiseWithheld, staleExportRetryMax)

	// errStaleBatchDivided reports that the export policy told the routes of one
	// stale unit apart. Nothing was written for the unit, and the batch loop judges
	// it again one route at a time, so no caller of the rail sees this error.
	errStaleBatchDivided = errors.New("stale re-advertise: the export policy treats the routes of the batch differently")
)

// staleChain is the destination's export chain as the stale readvertise rail
// runs it: the policy, and the encoding of the body the rail built for the
// destination. The zero value holds no chain.
type staleChain struct {
	owner  *Peer
	policy filterapi.Policy
	// ctxID and asn4 describe the body: it is built in the destination's
	// send context, so its AS_PATH is 2- or 4-octet by the destination's ASN4.
	ctxID bgpctx.ContextID
	asn4  bool
	// judgeAll runs the whole chain and its final: the route was sent before the
	// destination's export policy last changed (exportPolicyNewerThan), or it is
	// a pending denial restoration W that carries no prior passing judgment.
	judgeAll bool
	// pendingRestore reports that the batch reoffers an absent policy-withdrawn
	// route W (ReplayControl.DenialReceipt != ""). W has no prior passing
	// judgment so judgeAll is forced true even at unchanged generation, and a
	// continued denial emits no withdrawal.
	pendingRestore bool
	// generation is the export generation read together with policy: the write
	// this decision produces carries it (Session.noteExportWrite) and rechecks
	// it under writeMu before emitting bytes.
	generation uint64
	// unowned says the route names no sent receipt (SentOwnerMessage == 0).
	// On policy denial or partial policy removal, an unowned stale batch fails
	// closed without emitting a wire withdrawal (sendStaleWithdrawal,
	// applyStaleOutcome) so two locally originated routes under one prefix key
	// cannot collide.
	unowned bool
	// routes is how many routes the judged body names, zero where the caller
	// judges one route at a time (the replay transition). Only a body of several
	// can be divided (staleLossOf).
	routes int
	// allowance bounds what the filters of a refresh offer may cost, nil when the
	// batch is not one (refreshAllowance).
	allowance *filterAllowance
}

// staleChainFor answers the stale readvertise chain toward peer for a route whose
// sent receipt is message, zero when the receipt is unknown. The policy, its
// generation and its watermark are read under one p.mu hold, so a run of the new
// chain also sees the watermark that was raised with it.
func staleChainFor(peer *Peer, message uint64) staleChain {
	peer.mu.RLock()
	chain := staleChain{owner: peer, policy: peer.settings.ExportPolicy, ctxID: peer.sendCtxID, asn4: true,
		generation: peer.exportGeneration.Load(), judgeAll: peer.exportPolicyNewerThan(message), unowned: message == 0}
	peer.mu.RUnlock()
	if ctx := peer.sendCtx.Load(); ctx != nil {
		chain.asn4 = ctx.ASN4()
	}
	return chain
}

// staleChainForBatch answers staleChainFor for batch and forces a whole-chain
// evaluation when batch reoffers an absent policy-withdrawn route W
// (ReplayControl.DenialReceipt != ""), even when exportPolicyFrom is zero or
// exportGeneration has not moved.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
// outbound route filtering policy."
func staleChainForBatch(peer *Peer, batch *bgptypes.NLRIBatch) staleChain {
	chain := staleChainFor(peer, batch.SentOwnerMessage)
	chain.routes = len(batch.NLRIs)
	chain.allowance = refreshAllowance(batch.ReplayFilters)
	if batch.ReplayControl.DenialReceipt != "" {
		chain.judgeAll = true
		chain.pendingRestore = true
	}
	return chain
}

// staleLoss is what an accepting whole-chain judgment left out of its one body.
type staleLoss uint8

const (
	staleLossNone staleLoss = iota // the body answers for every route
	staleLossSome                  // some routes need an answer of their own
	staleLossAll                   // the policy accepted and left no route
)

// staleBody is an UPDATE body and the context its routes are framed in.
type staleBody struct {
	bytes []byte
	ctxID bgpctx.ContextID
}

// staleLossOf reports which routes of input an accepting run does not answer
// for. judged is the body the run left, with nil bytes when it rewrote nothing,
// which costs nothing here. A route goes missing from judged when its edits put
// it in another group (extraGroups), or when the chain rejected it alone. The
// prefiltered writer withdraws only what its caller names, so nothing behind this
// rail settles either. A route that judged or removals withdraws is answered for.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
func staleLossOf(chain *staleChain, input, judged staleBody, extraGroups []libraryGroupResult, removals [][]byte) staleLoss {
	if !chain.judgeAll {
		return staleLossNone
	}
	several := chain.routes > 1
	if several && len(extraGroups) != 0 {
		return staleLossSome
	}
	if judged.bytes == nil {
		return staleLossNone
	}
	offered, _, err := input.routes()
	if err != nil {
		return staleLossNone
	}
	kept, withdrawn, err := judged.routes()
	if err != nil {
		// The writer's own parse refuses this body, and that refusal withdraws the
		// held routes (applyStaleOutcome).
		return staleLossNone
	}
	if kept >= offered {
		return staleLossNone
	}
	// A filter that answered a whole UPDATE can withdraw a route in it.
	answered := kept + withdrawn
	if answered == 0 {
		return staleLossAll
	}
	if !several {
		return staleLossNone
	}
	for _, removal := range removals {
		_, withdrawn, err = staleBody{bytes: removal, ctxID: input.ctxID}.routes()
		if err != nil {
			continue // it answers for no route
		}
		answered += withdrawn
	}
	if answered < offered {
		return staleLossSome
	}
	return staleLossNone
}

// routes counts the routes b announces and the routes it withdraws.
func (b staleBody) routes() (announced, withdrawn int, err error) {
	ctx := bgpctx.Registry.Get(b.ctxID)
	err = fwdBodySections(b.bytes, func(raw []byte, fam family.Family, withdraw, _ bool) error {
		count := countPrefixEntries(familyKey(fam), raw, ctx.AddPath(fam), withdraw)
		if withdraw {
			withdrawn += count
		} else {
			announced += count
		}
		return nil
	})
	return announced, withdrawn, err
}

// settleStaleLoss answers the result that stands in for res when res does not
// answer for every route of input (staleLossOf), and settled false when it does.
// Where no route is left, all of them are withdrawn.
func settleStaleLoss(chain *staleChain, res *libraryResult, input []byte) (instead libraryResult, settled bool) {
	if res.failed {
		return libraryResult{}, false
	}
	if res.outcome.Action != policychain.OutcomeAccept {
		return libraryResult{}, false
	}
	before := staleBody{bytes: input, ctxID: chain.ctxID}
	after := staleBody{bytes: res.modifiedPayload, ctxID: chain.ctxID}
	switch staleLossOf(chain, before, after, res.extraGroups, res.removals) {
	case staleLossSome:
		return libraryResult{outcome: res.outcome, divided: true}, true
	case staleLossAll:
		return libraryResult{outcome: policychain.Outcome{Action: policychain.OutcomeWithdraw}}, true
	case staleLossNone:
	}
	return libraryResult{}, false
}

// staleForwardLoss maps staleLossOf to the outcome of a whole-chain stale
// forward step, done false when judged answers for every route. It credits no
// removal: those of the first pass are framed for the source, and a later pass
// replaces them, so a batch of several that lost a route is always divided.
func staleForwardLoss(chain *staleChain, input, judged staleBody, extraGroups []libraryGroupResult) (outcome staleOutcome, done bool) {
	switch staleLossOf(chain, input, judged, extraGroups, nil) {
	case staleLossSome:
		return staleDivided, true
	case staleLossAll:
		return staleWithdraw, true
	case staleLossNone:
	}
	return staleKeep, false
}

// exportPolicyNewerThan reports whether the decision a sent receipt records may
// have read an older export policy than the current one. A zero receipt is one of
// unknown provenance, so it is older than any watermark. Safe for concurrent use.
func (p *Peer) exportPolicyNewerThan(message uint64) bool {
	from := p.exportPolicyFrom.Load()
	return from != 0 && message < from
}

// raiseExportPolicyFrom moves the watermark up to from, never down. Safe for
// concurrent use.
func (p *Peer) raiseExportPolicyFrom(from uint64) {
	for {
		current := p.exportPolicyFrom.Load()
		if current >= from || p.exportPolicyFrom.CompareAndSwap(current, from) {
			return
		}
	}
}

// noteExportPolicyChangeLocked records a change of the export policy being
// published in the same p.mu hold. The caller MUST hold p.mu for writing. The
// generation rises before the id is taken: a writer takes its receipt before it
// reads the generation (noteExportWrite), so a writer that saw the old generation
// holds a receipt below this watermark, and one that sees the new generation
// compares its decision's stamp against it.
func (p *Peer) noteExportPolicyChangeLocked() {
	p.exportGeneration.Add(1)
	p.raiseExportPolicyFrom(nextMsgID())
}

// noteExportWrite keeps an old decision from reading as current. A decision reads
// its chain and generation together (fwdItem.exportGeneration, or Session.gateGeneration
// from the facts the gate ran, Peer.egressGate) and reaches the writer later, with no
// lock across, so a reload can land between them and no join can tell: an item can sit
// in a source goroutine that has yet to dispatch it. The receipt taken here is newer
// than that reload, so a write whose stamp is older raises the watermark past its
// own receipt. Every sent event of a managed write follows this call, so a stale pass
// that holds the receipt also sees the rise. A decision that read the current
// generation needs nothing: a later change raises the watermark past this receipt
// itself (noteExportPolicyChangeLocked). A managed write no export chain judged
// carries no stamp and reads as generation zero, which only re-judges. An explicit
// raw injection never calls this (writeUpdateBody): it holds no decision a reload can
// supersede. A write with nothing reachable leaves no route to re-judge. The caller
// MUST hold writeMu and MUST have taken receipt just now.
func (s *Session) noteExportWrite(receipt uint64, body []byte) {
	peer := s.aigpPeer
	if peer == nil {
		return
	}
	decided := s.gateGeneration
	if s.sentForward != nil && s.sentForward.exportGeneration > decided {
		decided = s.sentForward.exportGeneration
	}
	if decided == peer.exportGeneration.Load() {
		return
	}
	if !bodyIsReachable(body) {
		return
	}
	peer.raiseExportPolicyFrom(receipt + 1)
}

// noteLinkScopeWrite checks whether a reachable body was built against an
// older link-scope generation than the peer's current one. A body built before
// a link-scope publication and written after it still goes onto the wire, and
// signaling the peer's readvertise worker schedules one more pass across all
// IPv6-capable candidate families so the peer ends holding the current form.
//
// Zero means unstamped (the body took no next hop from the link scope), so a
// zero stamp signals nothing. Withdrawals carry no next hop and signal nothing.
// The caller MUST hold writeMu.
func (s *Session) noteLinkScopeWrite(body []byte) {
	peer := s.aigpPeer
	if peer == nil {
		peer = s.egressGatePeer
	}
	if peer == nil {
		peer = s.doctorPeer
	}
	if peer == nil && s.sentForward != nil {
		peer = s.sentForward.peer
	}
	if peer == nil {
		return
	}
	stamp := s.sentScopeGeneration
	if s.sentForward != nil && s.sentForward.scopeGeneration != 0 {
		if stamp == 0 || s.sentForward.scopeGeneration < stamp {
			stamp = s.sentForward.scopeGeneration
		}
	}
	if s.gateScopeGeneration != 0 {
		if stamp == 0 || s.gateScopeGeneration < stamp {
			stamp = s.gateScopeGeneration
		}
	}
	if stamp == 0 {
		return
	}
	if stamp >= peer.scopeGeneration.Load() {
		return
	}
	if !bodyIsReachable(body) {
		return
	}
	peer.scheduleReadvertise(s, true)
}

// readvertises reports whether the rail has a plugin filter to run toward the
// destination: its export chain holds a member whose filter opts in, or one
// whose declaration cannot be read (policychain.Chain.Readvertises).
func (r *Reactor) readvertises(chain staleChain) bool {
	library, ok := chain.policy.Library().(*policychain.Chain)
	if !ok || library == nil {
		return false
	}
	api := r.filterAPI()
	if api == nil {
		// A chain whose members cannot be reached: the run fails closed
		// (judgeExternal), so the rail is taken.
		return library.Readvertises(nil)
	}
	return library.Readvertises(libraryCaller{api: api})
}

// staleExportMetadata merges registered pre-policy metadata with stale level
// and optional rebuilt marker. Unknown keys or mismatched value types fail
// closed with errReplayMetadata.
func staleExportMetadata(recorded map[string]any, stale uint8, rebuilt bool) (map[string]any, error) {
	extra := 0
	if rebuilt {
		extra++
	}
	if stale > 0 {
		extra++
	}
	meta := make(map[string]any, len(recorded)+extra)
	for name, value := range recorded {
		field, registered := policyview.MetadataNamed(name)
		if !registered {
			return nil, errReplayMetadata
		}
		typed, ok := replayMetadataValue(field.Kind(), value)
		if !ok {
			return nil, errReplayMetadata
		}
		meta[name] = typed
	}
	if rebuilt {
		meta[filterapi.MetaKeyRebuilt] = true
	}
	if stale > 0 {
		meta[metaStaleKey] = stale
	}
	return meta, nil
}

// runStaleChain runs the destination's export chain over the stale body with only
// its readvertise-opted members, the route's "stale" metadata level readable by
// them. When chain.judgeAll says the policy changed since the route was sent (or
// a pending denial restoration W carries no prior passing judgment), it runs every
// other member and the final first, then the opted members over that result: a
// later member could otherwise undo the NO_EXPORT and LOCAL_PREF zero an opted
// member owes (RFC 9494 Section 4.6). A body either run rewrote then takes the
// final judges' pass (runFinalJudges), unless the rail's one member is the chain's
// only judge (railEndsOnFinalJudge). A destination whose chain holds no opted member
// and that owes no whole run answers ran false and the body untouched.
//
// RFC 9494 Section 4.3.
func (r *Reactor) runStaleChain(chain staleChain, dest filterapi.PeerFilterInfo, body []byte, stale uint8) (res libraryResult, ran bool) {
	return r.runStaleChainWithMeta(chain, dest, body, map[string]any{metaStaleKey: stale})
}

// runStaleChainWithMeta is the shared body of runStaleChain that accepts
// merged export metadata (registered pre-policy metadata plus meta["stale"]).
// A whole-chain run that treats the routes of the body differently answers
// res.divided and no body, and the caller MUST judge them one at a time. The first
// pass is checked before anything reads its body, because the passes behind it
// see one group alone. The last result is checked too, because those passes can
// leave routes out.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised"
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to
// the stale routes."
// RFC 9494 Section 4.6: "The stale routes MUST have their LOCAL_PREF set to zero."
func (r *Reactor) runStaleChainWithMeta(chain staleChain, dest filterapi.PeerFilterInfo, body []byte, meta map[string]any) (res libraryResult, ran bool) {
	if !chain.judgeAll && !r.readvertises(chain) {
		return libraryResult{}, false
	}
	library := chain.policy.Library()
	if library == nil {
		// Only a reload that removed the chain after the rail was chosen reaches
		// this. The route owes a judgement nothing can give, so it is withheld.
		chain.allowance.noteUnanswered("", nil)
		return libraryResult{outcome: policychain.Outcome{Action: policychain.OutcomeReject, Failed: true}}, true
	}
	// A locally originated stale re-advertisement carries no source peer.
	session := policyview.ExportSession(dest, filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit).
		WithExportMetadata(meta)
	intent := libraryIntentContext{owner: chain.owner, asn4: chain.asn4, localAS: dest.LocalAS, peerAS: dest.PeerAS,
		asPathEditable: !dest.IsIBGP, allowance: chain.allowance}
	address := dest.Address.String()
	run := func(payload []byte) libraryResult {
		var update wireu.WireUpdate
		wireu.InitWireUpdate(&update, payload, chain.ctxID)
		return r.runLibraryChain(library, &update, payload, &session, intent,
			directionExport, modifySiteStaleReadvertise, address, nil)
	}

	// By analogy, and only that: RFC 2918 Section 4 governs a received ROUTE-REFRESH,
	// which a stale pass is not, and RFC 9494 is silent on a policy that changed while
	// the route was held. Its rule is the nearest statement of what a re-advertisement
	// is judged by: "Otherwise, the BGP speaker shall re-advertise to that peer the
	// Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound
	// route filtering policy."
	rpkiExport := chain.judgeAll && r.holdsRPKIValidation(library)
	intent.skipReadvertise, intent.readvertise = chain.judgeAll, !chain.judgeAll
	intent.skipRPKIValidation = rpkiExport
	res = run(body)
	if instead, settled := settleStaleLoss(&chain, &res, body); settled {
		return instead, true
	}
	if chain.judgeAll && res.outcome.Action == policychain.OutcomeAccept && !res.failed {
		judged := body
		if res.modifiedPayload != nil {
			judged = res.modifiedPayload
		}
		if chain.owner != nil {
			rewritten, withheld, nhFailed := r.applyStaleOriginatedNextHop(chain.owner, res, body, judged)
			if nhFailed {
				return libraryResult{outcome: res.outcome, failed: true}, true
			}
			if withheld {
				return libraryResult{outcome: policychain.Outcome{Action: policychain.OutcomeWithdraw}}, true
			}
			if rewritten != nil {
				judged = rewritten
				res.modifiedPayload = rewritten
			}
		}
		intent.skipReadvertise, intent.readvertise = false, true
		intent.skipRPKIValidation = false
		intent.chainInput = body
		last := run(judged)
		if last.modifiedPayload == nil && last.outcome.Action == policychain.OutcomeAccept && !last.failed {
			last.modifiedPayload = res.modifiedPayload
			last.removals = res.removals
		}
		res = last
	}
	if !r.railEndsOnFinalJudge(library) {
		// A pass runs only what this rail may run: the opted members, or after a policy
		// change every member that declares judges-final.
		intent.readvertise = !chain.judgeAll
		// RFC 9494 Section 4.3
		res = r.runFinalJudges(library, res, body, chain.ctxID, &session, intent,
			modifySiteStaleReadvertise, address, nil)
	}
	if rpkiExport {
		// RFC 8893 Section 1: run rpki-validation-state after all non-validating
		// egress policy and final judges over the effective outgoing body.
		res = r.runPostEgressRPKIValidation(library, res, body, chain.ctxID, &session, intent,
			modifySiteStaleReadvertise, address, nil)
	}
	if instead, settled := settleStaleLoss(&chain, &res, body); settled {
		return instead, true
	}
	return res, true
}

// applyStaleOriginatedNextHop reconciles explicit export-chain next-hop actions
// (and raw-override next-hop provenance) on a locally originated whole-chain
// stale pass while preserving trailing next-hop:auto as a no-op for originated
// routes, matching exportFilterFromFacts.
func (r *Reactor) applyStaleOriginatedNextHop(peer *Peer, res libraryResult, origBody, judged []byte) (rewritten []byte, withheld, failed bool) {
	if !res.rawOverride && res.nextHop.Mode == policychain.NextHopModeUnspecified {
		return nil, false, false
	}
	facts, _ := peer.exportGateFacts()
	var fail modifyFailure
	if res.rawOverride {
		rewritten, withheld, fail = r.applyOriginatedRawOverrideNextHop(facts, res.nextHop, res.nextHopAfterRaw, origBody, judged)
	} else if originatedIntentUsesSelf(facts, res.nextHop) {
		rewritten, withheld, fail = r.applyOriginatedSelfNextHop(facts, judged)
	}
	if fail.failed() {
		peer.recordForwardModifyFailure(fail, refusalUnits(judged, facts.sendCtxID))
	}
	r.recordModifyFailureAddr(fail, modifySiteExportChain, facts.addr)
	return rewritten, withheld, fail.failed()
}

// buildStaleOriginatedPrePolicy rebuilds a locally originated batch from its
// recorded pre-policy input (attributes, AS_PATH width, legacy NEXT_HOP or
// exact raw MP_REACH_NLRI next-hop octets) for a whole-chain stale pass.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
// outbound route filtering policy."
func (a *reactorAPIAdapter) buildStaleOriginatedPrePolicy(
	peer *Peer,
	session *Session,
	batch *bgptypes.NLRIBatch,
	facts announceFacts,
	attrBuf, nlriBuf []byte,
) (*message.Update, bool, error) {
	preBatch := *batch
	// Clear Stale on the working copy so replayInput* read PrePolicy fields
	// while the caller retains batch.Stale for stale metadata and chain runs.
	preBatch.Stale = 0
	_, hasRawMP, rawMPErr := replayInputMPNextHop(&preBatch)
	if rawMPErr != nil {
		return nil, false, rawMPErr
	}
	preBatch.NextHop = replayInputNextHop(&preBatch)
	preBatch.Wire = replayInputWire(&preBatch)
	if !hasRawMP {
		nh, nhErr := peer.resolveNextHop(session, preBatch.NextHop, preBatch.Family)
		if nhErr != nil && preBatch.Family.NeedsNextHop() {
			return nil, false, nhErr
		}
		facts.nextHop = nh
	}
	return a.buildBatchAnnounceOutcome(attrBuf, nlriBuf, preBatch, facts)
}

// resolveStaleForwardSource resolves and authenticates the original received
// source session for a received-rail whole-chain stale pass. It requires a
// retained source receipt matching owner, address, connection ID, and current
// source import policy epoch, and binds authenticated sender authority for
// exportKind derivation.
func resolveStaleForwardSource(batch *bgptypes.NLRIBatch, sender plugin.Sender) (relaySource, error) {
	if !batch.ReplaySource.Named() {
		return relaySource{}, errRelayOriginalSource
	}
	srcAddr, parseErr := netip.ParseAddr(batch.ReplaySource.Peer)
	if parseErr != nil {
		return relaySource{}, errRelayOriginalSource
	}
	receipt, err := sourceReceipts.originalReceipt(batch.ReplaySource.Owner, batch.ReplaySource.ConnectionID)
	if err != nil {
		return relaySource{}, err
	}
	src := sourceReceipts.recoverySource(receipt, batch.ReplaySource.Owner)
	if !src.ok {
		return relaySource{}, errRelayOriginalSource
	}
	if src.info.peer == nil {
		return relaySource{}, errRelayOriginalSource
	}
	if src.addr != srcAddr {
		return relaySource{}, errRelayOriginalSource
	}
	if src.info.filterInfo.ConnectionID != batch.ReplaySource.ConnectionID {
		return relaySource{}, errRelayOriginalSource
	}
	if !sourcePolicyCurrent(src.info.peer, batch.SourcePolicyEpoch) {
		return relaySource{}, errAdjOutPolicy
	}
	src.info.sender = sender
	return src, nil
}

// buildStaleForwardSourcePayload reconstructs the received-shape UPDATE body
// from batch.PrePolicy and batch.NLRIs in the source session's encoding context
// labeled with batch.PrePolicy.ASN4, matching buildRelayUpdate's wire framing.
func buildStaleForwardSourcePayload(batch *bgptypes.NLRIBatch, src *relaySource) ([]byte, bgpctx.ContextID, error) {
	input := &batch.PrePolicy
	if !input.AttributesDistinct {
		return nil, 0, errReplayInputBlock
	}
	nextHop, err := replayRawNextHop(input, batch.Family)
	if err != nil {
		return nil, 0, err
	}
	fam := batch.Family
	srcCtxID := fwdContextIDWithASN4(src.ctxID, input.ASN4)
	srcCtx := bgpctx.Registry.Get(srcCtxID)
	srcAddPath := srcCtx != nil && srcCtx.AddPath(fam)
	if srcAddPath && !batch.ReplaySource.AddPath {
		return nil, 0, errRelayNLRIFraming
	}
	if len(batch.NLRIs) == 0 {
		return nil, 0, errRelayIncompleteRoute
	}

	attrsCopy := bytes.Clone(input.Attributes)
	var spansBuf [16]relayAttrSpan
	scanned, ok := scanAttrBlock(spansBuf[:0], attrsCopy)
	if !ok {
		return nil, 0, errRelayAttrs
	}
	needNextHop := relayNeedsNextHopAttr(scanned, fam)
	if fam == family.IPv4Unicast {
		switch len(nextHop) {
		case 4:
			if _, _, value, found := attribute.AttrFind(attrsCopy, attribute.AttrNextHop); found {
				if len(value) != 4 {
					return nil, 0, errRelayNextHopLen
				}
				copy(value, nextHop)
			}
		case 16, 32:
			if srcCtx == nil {
				return nil, 0, errRelayNextHopLen
			}
			if srcCtx.ExtendedNextHopFor(fam) != family.AFIIPv6 {
				return nil, 0, errRelayNextHopLen
			}
		default:
			return nil, 0, errRelayNextHopLen
		}
	}

	legacyIPv4 := fam == family.IPv4Unicast && len(nextHop) == 4
	keptAttrLen := 0
	for idx := range scanned {
		s := scanned[idx]
		if isRelayStrippedAttr(s.code, legacyIPv4) {
			scanned[idx] = relayAttrSpan{code: s.code, start: keptAttrLen, end: keptAttrLen}
			continue
		}
		n := s.end - s.start
		if keptAttrLen != s.start {
			copy(attrsCopy[keptAttrLen:keptAttrLen+n], attrsCopy[s.start:s.end])
		}
		scanned[idx] = relayAttrSpan{code: s.code, start: keptAttrLen, end: keptAttrLen + n}
		keptAttrLen += n
	}
	attrs := attrsCopy[:keptAttrLen]

	nlriLen := 0
	for _, item := range batch.NLRIs {
		if item == nil {
			return nil, 0, errRelayIncompleteRoute
		}
		if srcAddPath {
			nlriLen += relayPathIDLen
		}
		nlriLen += item.Len()
	}
	nlriBytes := make([]byte, nlriLen)
	off := 0
	for _, item := range batch.NLRIs {
		if srcAddPath {
			binary.BigEndian.PutUint32(nlriBytes[off:off+relayPathIDLen], batch.ReplaySource.Path)
			off += relayPathIDLen
		}
		off += item.WriteTo(nlriBytes, off)
	}
	nlriBytes = nlriBytes[:off]

	size, fits := relayPayloadLen(scanned, nextHop, nlriBytes, fam, needNextHop)
	if !fits {
		return nil, 0, errRelayTooLarge
	}
	payload := make([]byte, size)
	n := writeRelayPayload(payload, 0, scanned, attrs, nextHop, nlriBytes, fam, needNextHop)
	return payload[:n], srcCtxID, nil
}

// evaluateStaleForwardWholeChain evaluates a received-rail (PrePolicyRailForward)
// route through the shared general/route-server forwarding transformation over
// its original pre-policy input, running ordinary export members once with
// genuine source identity, original MED/LOCAL_PREF/next-hop baselines,
// raw-override baseline comparison, trailing next-hop:auto, and AS_PATH intent,
// then running opted-in readvertise members last (when runOpted is true) with
// existing stale final-judge and post-egress RPKI safeguards. A run that treats
// the routes of the batch differently answers staleDivided and no body, checked
// at the two places runStaleChainWithMeta checks.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
// outbound route filtering policy."
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised"
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to
// the stale routes."
func (a *reactorAPIAdapter) evaluateStaleForwardWholeChain(
	peer *Peer,
	chain staleChain,
	batch *bgptypes.NLRIBatch,
	sender plugin.Sender,
	stale uint8,
	runOpted bool,
) (staleOutcome, []byte, [][]byte, error) {
	src, err := resolveStaleForwardSource(batch, sender)
	if err != nil {
		return staleFilterFailed, nil, nil, err
	}
	sourcePayload, srcCtxID, err := buildStaleForwardSourcePayload(batch, &src)
	if err != nil {
		return staleBuildFailed, nil, nil, err
	}
	exportMeta, err := staleExportMetadata(batch.PrePolicyMeta, stale, true)
	if err != nil {
		return staleFilterFailed, nil, nil, err
	}
	destFacts := peer.forwardFacts()
	if destFacts == nil {
		destFacts = peer.buildForwardFacts()
	}
	exportKind := src.info.exportKind()
	library := chain.policy.Library()
	if library == nil {
		if runOpted {
			chain.allowance.noteUnanswered("", nil)
			return staleFilterFailed, nil, nil, nil
		}
		if hasActiveFilter(chain.policy, directionExport) {
			chain.allowance.noteUnanswered("", nil)
			return staleFilterFailed, nil, nil, nil
		}
		// RFC 8212 Section 3: classify the destination when no library chain is compiled.
		if !chain.policy.AcceptsExportAtEnd(destFacts.isEBGP, exportKind) {
			return staleWithdraw, nil, nil, nil
		}
	}

	// Pre-policy source scans identical to forwardUpdateSection / reactorForwardRSSection.
	srcHasLocalPref := payloadHasLocalPref(sourcePayload)
	srcHasPrefixSID := payloadHasAttr(sourcePayload, attribute.AttrPrefixSID)
	srcMED := payloadMED(sourcePayload)
	srcNextHop := payloadNextHop(sourcePayload)
	srcAIGP := payloadAIGP(sourcePayload)
	srcAIGPNextHop := srcNextHop
	var srcAIGPLinkMetric uint64
	if len(srcAIGP) != 0 {
		srcAIGPLinkMetric = sourceAIGPLinkMetric(src.info.peer)
		srcAIGPNextHop = aigpNextHop(sourcePayload)
	}
	srcWellKnown := a.r.scanWellKnownEgress(sourcePayload, src.addr)
	if !a.r.wellKnownAllowsEgress(srcWellKnown, !destFacts.isEBGP) {
		return staleWithdraw, nil, nil, nil
	}

	var communityPolicy *wireu.CommunityPolicy
	var communityStripBytes []byte
	var largeCommunityStripBytes []byte
	rsLocalAS := src.info.globalLocalAS
	if rsLocalAS != 0 && destFacts.rsClient && destFacts.peerAS != 0 {
		cp := wireu.ParseCommunityPolicy(sourcePayload, rsLocalAS)
		communityPolicy = &cp
		communityStripBytes = wireu.StripControlCommunities(sourcePayload, rsLocalAS)
		largeCommunityStripBytes = wireu.StripLargeControlCommunities(sourcePayload, rsLocalAS)
		if !communityPolicy.ShouldForwardTo(destFacts.peerAS) {
			return staleWithdraw, nil, nil, nil
		}
	}

	isReflected := src.info.isIBGP && !destFacts.isEBGP
	if isReflected {
		if !src.info.isRRClient && !destFacts.rrClient {
			return staleWithdraw, nil, nil, nil
		}
	}

	// Pass 1: ordinary export members and effective final over received pre-policy input.
	var (
		treatments            uint8
		exportRemovals        [][]byte
		egressNextHop         policychain.NextHopIntent
		egressRawOverride     bool
		egressNextHopAfterRaw bool
		egressHasAutoDefault  bool
		pass1Rewrote          bool
	)
	if destFacts.hasStaticNextHop && library == nil {
		egressNextHop = destFacts.staticNextHop
	}
	peerBasePayload := sourcePayload
	peerBaseCtxID := srcCtxID
	peerBaseSrcASN4 := batch.PrePolicy.ASN4
	destFilter := destFacts.filterInfo
	policySession := policyview.ExportSession(destFilter, src.info.filterInfo, src.info.resolved, exportKind).
		WithExportMetadata(exportMeta)
	rpkiExport := library != nil && a.r.holdsRPKIValidation(library)
	address := destFacts.addrStr
	if library != nil {
		var sourceWire wireu.WireUpdate
		wireu.InitWireUpdate(&sourceWire, sourcePayload, srcCtxID)
		sourceWire.SetSourceID(src.srcID)
		pass1Intent := libraryIntentContext{
			owner:              chain.owner,
			asn4:               batch.PrePolicy.ASN4,
			localAS:            destFilter.LocalAS,
			peerAS:             destFilter.PeerAS,
			asPathEditable:     !destFilter.IsIBGP,
			skipReadvertise:    runOpted,
			skipRPKIValidation: rpkiExport,
			allowance:          chain.allowance,
		}
		res := a.r.runLibraryChain(library, &sourceWire, sourcePayload, &policySession, pass1Intent,
			directionExport, modifySiteStaleReadvertise, address, nil)
		if outcome, done := staleForwardStepOutcome(res); done {
			return outcome, nil, nil, nil
		}
		if outcome, done := staleForwardLoss(&chain, staleBody{bytes: sourcePayload, ctxID: srcCtxID},
			staleBody{bytes: res.modifiedPayload, ctxID: srcCtxID}, res.extraGroups); done {
			return outcome, nil, nil, nil
		}
		treatments = res.treatments
		exportRemovals = res.removals
		egressNextHop = res.nextHop
		egressRawOverride = res.rawOverride
		egressNextHopAfterRaw = res.nextHopAfterRaw
		egressHasAutoDefault = res.hasAutoDefaultNextHop
		if res.modifiedPayload != nil {
			peerBasePayload = res.modifiedPayload
			pass1Rewrote = true
		}
	}

	// Shared forwarding attribute transformation (identical to forwardUpdateSection / reactorForwardRSSection).
	var mods filterapi.ModAccumulator
	if destFacts.rsClient && len(communityStripBytes) > 0 {
		mods.Op(8, filterapi.AttrModRemove, communityStripBytes)
	}
	if destFacts.rsClient && len(largeCommunityStripBytes) > 0 {
		mods.Op(32, filterapi.AttrModRemove, largeCommunityStripBytes)
	}
	if isReflected {
		var origBuf [4]byte
		binary.BigEndian.PutUint32(origBuf[:], src.info.remoteRouterID)
		mods.Op(9, filterapi.AttrModSet, origBuf[:])
		mods.Op(10, filterapi.AttrModPrepend, destFacts.clusterIDBytes[:])
	}

	preserveOpaque := treatments&policyview.TreatmentPreserveOpaqueAttributes.Bit() != 0
	baseNextHop := srcNextHop
	if pass1Rewrote {
		baseNextHop = payloadNextHop(peerBasePayload)
	}
	selfWithheld := applyEgressNextHopIntent(destFacts, egressNextHop, egressRawOverride, egressNextHopAfterRaw, egressHasAutoDefault,
		srcNextHop, baseNextHop, sourcePayload, peerBasePayload, &mods)
	applyFactsSendCommunity(destFacts, &mods)
	applyTreatmentCommunities(treatments, &mods) // RFC 9494 Section 4.6
	redirect := resolveRedirectNextHop(destFacts, egressNextHop, egressRawOverride, egressHasAutoDefault,
		srcNextHop, baseNextHop, sourcePayload, peerBasePayload)
	applyNextHopFamilyRedirect(&redirect, &mods, baseNextHop, peerBasePayload)
	if len(srcAIGP) != 0 {
		if applyFactsAIGP(destFacts, srcAIGP, srcAIGPNextHop, peerBasePayload, src.addr, srcAIGPLinkMetric, &mods) {
			return staleWithdraw, nil, nil, nil
		}
	}
	applyEgressNextHopScope(peer, destFacts, &mods, peerBasePayload, baseNextHop.mpFamily)
	if gate := egressNextHopWithheldWithSelf(peer, destFacts, &mods, baseNextHop, isReflected, src.addr, selfWithheld); gate != withholdNone {
		gate.warn(destFacts, src.addr, &mods, baseNextHop)
		return staleWithdraw, nil, nil, nil
	}

	baseHasLocalPref := srcHasLocalPref
	baseHasPrefixSID := srcHasPrefixSID
	baseMED := srcMED
	if pass1Rewrote {
		baseHasLocalPref = payloadHasLocalPref(peerBasePayload)
		baseHasPrefixSID = payloadHasAttr(peerBasePayload, attribute.AttrPrefixSID)
		baseMED = payloadMED(peerBasePayload)
	}
	// RFC 4271 Section 5.1.5: LOCAL_PREF never crosses to an external peer.
	applyFactsLocalPref(destFacts, baseHasLocalPref, &mods)
	// RFC 8669 Section 8 & RFC 9252 Section 2: Prefix-SID propagation rules.
	applyFactsPrefixSID(destFacts, baseHasPrefixSID, &mods)
	applyEgressPrefixSIDNextHop(destFacts, &mods, srcNextHop, baseNextHop, baseHasPrefixSID)
	// RFC 4271 Section 5.1.4 & Section 9.1.2.2 & RFC 7947 Section 2.2.3: MED provenance.
	applyFactsMED(destFacts, srcMED, baseMED, peerBasePayload, &mods)

	aspathWidthChanged := false
	if destFacts.isEBGP {
		var aspathEdit wireu.ASPathEdit
		var prependBuf [3]uint32
		intent := wireu.ASPathIntent{SrcASN4: peerBaseSrcASN4, DstASN4: destFacts.sendASN4}
		if destFacts.asOverride {
			intent.OverridePeerAS, intent.OverrideLocalAS = destFacts.peerAS, destFacts.localAS
		}
		if !destFacts.rsClient {
			if destFacts.secondaryAS == 0 {
				prependBuf[0] = destFacts.localAS
				intent.Prepend = prependBuf[:1]
			} else {
				prependBuf[0] = destFacts.secondaryAS
				prependBuf[1] = destFacts.localAS
				intent.Prepend = prependBuf[:2]
			}
		}
		if destFacts.rsClient && communityPolicy != nil {
			intent.Prepend = communityPolicy.RSPrepend(prependBuf[:0], destFacts.peerAS, rsLocalAS)
		}
		changed, aspErr := aspathEdit.Record(&mods, peerBasePayload, intent)
		if aspErr != nil {
			return staleBuildFailed, nil, nil, fmt.Errorf("%w: %w", errStaleReadvertiseBuildFailed, aspErr)
		}
		aspathWidthChanged = changed && peerBaseSrcASN4 != destFacts.sendASN4
	}

	forwardedBody := peerBasePayload
	if mods.HasModifications() {
		modified, _, modFail := buildForwardPayload(peerBasePayload, &mods, a.r.attrModHandlers, nil, preserveOpaque)
		if modFail.failed() {
			peer.recordForwardModifyFailure(modFail, refusalUnits(peerBasePayload, peerBaseCtxID))
		}
		a.r.recordModifyFailureAddr(modFail, modifySiteEgressForward, destFacts.addr)
		if modFail.failed() {
			return staleBuildFailed, nil, nil, nil
		}
		if modified != nil {
			forwardedBody = modified
			if aspathWidthChanged {
				peerBaseCtxID = fwdContextIDWithASN4(peerBaseCtxID, destFacts.sendASN4)
			}
		}
	} else if !preserveOpaque {
		effective, handle, opErr := forwardOpaquePayload(peerBasePayload, false)
		if handle.Buf != nil {
			defer returnReadBuffer(handle)
		}
		if opErr != nil {
			return staleBuildFailed, nil, nil, fmt.Errorf("%w: %w", errStaleReadvertiseBuildFailed, opErr)
		}
		if effective != nil {
			forwardedBody = bytes.Clone(effective)
		}
	}

	// Transcode ASN4 (e.g. iBGP width mismatch) and re-encode ADD-PATH NLRIs
	// into the destination's send context before opted readvertise members run.
	if peerBaseCtxID != 0 && chain.ctxID != 0 && peerBaseCtxID != chain.ctxID {
		sections, parseErr := wire.ParseUpdateSections(forwardedBody)
		if parseErr != nil {
			return staleBuildFailed, nil, nil, fmt.Errorf("%w: %w", errStaleReadvertiseBuildFailed, parseErr)
		}
		upd := &message.Update{
			WithdrawnRoutes: sections.Withdrawn(forwardedBody),
			PathAttributes:  sections.Attrs(forwardedBody),
			NLRI:            sections.NLRI(forwardedBody),
		}
		origin := fwdPathOrigin{
			source:       fwdPathSource{sourceID: src.srcID, peerOwner: src.info.peer.sourceOwner},
			instance:     src.info.peer.networkInstance(),
			connectionID: batch.ReplaySource.ConnectionID,
			messageID:    batch.ReplaySource.Message,
		}
		destUpd, transcodeBuf, transErr := fwdUpdateForDestination(upd, peerBaseCtxID, chain.ctxID, origin)
		if transcodeBuf.Buf != nil {
			defer returnReadBuffer(transcodeBuf)
		}
		if transErr != nil {
			return staleBuildFailed, nil, nil, fmt.Errorf("%w: %w", errStaleReadvertiseBuildFailed, transErr)
		}
		forwardedBody = fwdPackUpdateBody(destUpd)
	}

	if library == nil {
		return staleModify, forwardedBody, exportRemovals, nil
	}

	// Pass 2: opted-in readvertise members LAST, then final judges and RPKI.
	// RFC 9494 Section 4.6: opted members run last so earlier members cannot
	// undo NO_EXPORT or LOCAL_PREF zero.
	finalIntent := libraryIntentContext{
		owner:          chain.owner,
		asn4:           chain.asn4,
		localAS:        destFilter.LocalAS,
		peerAS:         destFilter.PeerAS,
		asPathEditable: !destFilter.IsIBGP,
		chainInput:     forwardedBody,
		allowance:      chain.allowance,
	}
	rewrote := pass1Rewrote || mods.HasModifications()
	res := libraryResult{
		outcome:  policychain.Outcome{Action: policychain.OutcomeAccept},
		removals: exportRemovals,
	}
	if rewrote {
		res.modifiedPayload = forwardedBody
	}
	if runOpted {
		var dstWire wireu.WireUpdate
		wireu.InitWireUpdate(&dstWire, forwardedBody, chain.ctxID)
		finalIntent.readvertise = true
		last := a.r.runLibraryChain(library, &dstWire, forwardedBody, &policySession, finalIntent,
			directionExport, modifySiteStaleReadvertise, address, nil)
		if outcome, done := staleForwardStepOutcome(last); done {
			return outcome, nil, nil, nil
		}
		if last.modifiedPayload != nil {
			forwardedBody = last.modifiedPayload
			res.modifiedPayload = last.modifiedPayload
			res.removals = last.removals
		}
		finalIntent.readvertise = false
	}
	if !a.r.railEndsOnFinalJudge(library) {
		// RFC 9494 Section 4.3
		res = a.r.runFinalJudges(library, res, forwardedBody, chain.ctxID, &policySession, finalIntent,
			modifySiteStaleReadvertise, address, nil)
		if outcome, done := staleForwardStepOutcome(res); done {
			return outcome, nil, nil, nil
		}
	}
	if rpkiExport {
		// RFC 8893 Section 1
		res = a.r.runPostEgressRPKIValidation(library, res, forwardedBody, chain.ctxID, &policySession, finalIntent,
			modifySiteStaleReadvertise, address, nil)
		if outcome, done := staleForwardStepOutcome(res); done {
			return outcome, nil, nil, nil
		}
	}
	if outcome, done := staleForwardLoss(&chain, staleBody{bytes: sourcePayload, ctxID: srcCtxID},
		staleBody{bytes: res.modifiedPayload, ctxID: chain.ctxID}, res.extraGroups); done {
		return outcome, nil, nil, nil
	}
	if res.modifiedPayload != nil {
		forwardedBody = res.modifiedPayload
	}
	return staleModify, forwardedBody, res.removals, nil
}

// staleForwardStepOutcome maps a non-accepting or failed libraryResult from a
// whole-chain stale forward step to its staleOutcome.
func staleForwardStepOutcome(res libraryResult) (staleOutcome, bool) {
	if res.outcome.Action == policychain.OutcomeWithdraw {
		return staleWithdraw, true
	}
	if res.outcome.Action != policychain.OutcomeAccept {
		if res.outcome.Failed {
			return staleFilterFailed, true
		}
		return staleWithdraw, true
	}
	if res.failed {
		return staleBuildFailed, true
	}
	return staleKeep, false
}

// staleRailToward reports whether a stale batch toward peer takes the
// readvertise rail: peer's export chain holds a plugin filter that opts in.
func (a *reactorAPIAdapter) staleRailToward(peer *Peer) bool {
	return a.r.readvertises(staleChainFor(peer, 0))
}
