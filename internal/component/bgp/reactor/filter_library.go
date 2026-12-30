// Design: docs/architecture/core-design.md -- the in-process BGP chain
// Related: filter_ordered.go -- runIngressPolicyChainMeta, runEgressPolicyChainASN4ForPeer
// Related: forward_build.go -- buildModifiedPayload
// Related: filter_raw_preserve.go -- restorePreservedCommunities, over a raw answer
// Related: aspath_edit.go -- prependASPathOps, removePrivateASOps (the AS-path intents)
// Related: filter_nlri_delta.go -- nlriSectionOf, dropNLRI, recordNLRIRewrite (the NLRI intents)
// RFC: standards/rfc/short/rfc4271.md -- AS_PATH toward an internal peer (Section 5.1.2)

package reactor

import (
	"bytes"
	"context"
	"net/netip"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// libraryRun is the scratch one library chain run owns: the route view, folded
// sets and modification accumulator. Both policy steps run on many goroutines
// (session readers, forward workers), so each run borrows its own scratch.
// The view MUST be Cleared and the accumulator Reset before returning it.
type libraryRun struct {
	view policyview.View
	sets policychain.RunSets
	mods filterapi.ModAccumulator
}

var libraryRuns = sync.Pool{New: func() any { return new(libraryRun) }}

// libraryIntentContext is the reactor-side state the named intents resolve
// against, which no chain member can know (D-5).
type libraryIntentContext struct {
	owner *Peer // the live neighbor whose policy is running; display-only runs have no owner
	// asn4 is the AS number width of the payload's AS_PATH, which each call
	// site derives from the session the payload was encoded for.
	asn4 bool
	// localAS is the AS a prepend writes; peerAS the AS remove-private's
	// peer-as mode writes.
	localAS, peerAS uint32
	// asPathEditable is false toward an internal peer on export.
	//
	// RFC 4271 Section 5.1.2: "When a given BGP speaker advertises the route to an internal
	// peer, the advertising speaker SHALL NOT modify the AS_PATH attribute
	// associated with the route."
	asPathEditable bool
	// readvertise marks the stale readvertise rail's run: only the members
	// whose filter opts in run (policychain.ExternalRoute.Readvertise).
	readvertise bool
	// skipReadvertise passes over those members
	// (policychain.ExternalRoute.SkipReadvertise).
	skipReadvertise bool
	// judgeFinal marks a pass over a body the chain already rewrote: only the
	// members that declare it run (policychain.ExternalRoute.JudgeFinal).
	judgeFinal bool
	// skipRPKIValidation defers rpki-validation-state members until after all
	// non-validating egress policy has run (RFC 8893 Section 1).
	skipRPKIValidation bool
	// judgeRPKIValidation runs only rpki-validation-state members over the
	// post-policy body and applies the chain's final (RFC 8893 Section 1).
	judgeRPKIValidation bool
	// priorAccept preserves an immediate DecisionAccept from the non-RPKI
	// egress pass when judgeRPKIValidation runs and no RPKI member rejects.
	priorAccept bool
	// chainInput is the route as the chain received it, what a member reads as
	// raw on a pass over a body the chain already rewrote (runFinalJudges).
	// Nil on a chain's first pass, whose payload is that route.
	chainInput []byte
	// extractDenied asks rewriteLibrary to extract any policy-dropped
	// announcement subset into deniedPayload with original pre-policy
	// attributes. Set on every import run (runIngressPolicyChainMeta): the
	// refused routes are withdrawn for every source peer (RFC 4271 Section 9)
	// and retained in a route server's Adj-RIB-In (RFC 7947 Section 2.1).
	extractDenied bool
	// allowance bounds what the election or the refresh that offers this route
	// still waits for filters that do not answer. Nil on every other run.
	allowance *filterAllowance
}

// libraryGroupResult is one additional rewritten UPDATE group beyond the
// primary modifiedPayload when a multi-prefix UPDATE splits across statement
// rules with distinct attribute deltas.
type libraryGroupResult struct {
	modifiedPayload []byte
	treatments      uint8
	nextHop         policychain.NextHopIntent
	nextHopAfterRaw bool
	wireChanges     []string
	prefixes        []string
}

// libraryResult is one library chain run, as the policy steps map it.
type libraryResult struct {
	outcome policychain.Outcome
	// failed is set when the chain accepted and its sets could not be applied:
	// a guard miss, never a policy decision.
	failed bool
	// divided is set by the stale rail alone (runStaleChainWithMeta): the policy
	// told the routes of the batch apart, so no one body answers for all of them
	// and the caller judges the batch again one route at a time.
	divided bool
	// modifiedPayload is the rewritten body, nil when the sets change nothing.
	modifiedPayload []byte
	// extraGroups holds rewritten UPDATE groups beyond index 0 when a
	// multi-prefix UPDATE splits across rules with distinct attribute deltas.
	// Nil on every single-outcome run so the common path pays zero overhead.
	extraGroups []libraryGroupResult
	// primaryPrefixes holds the accepted prefixes of group 0 during a
	// display-only dry-run of a multi-prefix UPDATE split.
	primaryPrefixes []string
	// deniedPrefixes holds the denied prefixes during a display-only dry-run
	// of a multi-prefix UPDATE split.
	deniedPrefixes []string
	// deniedPayload owns a pre-policy UPDATE carrying only the announcement
	// entries stripped by a partial-accept policy rewrite, which the import
	// path withdraws (and, for a route-server client, retains). Nil when no
	// announcements were dropped or extractDenied was false.
	deniedPayload []byte
	// removals owns source-key withdrawals omitted by an accepted marked subset.
	// Callers MUST apply them before the effective output, without running policy again.
	removals [][]byte
	// treatments is the mask of the forwarding treatments the accepting
	// run's members set (policychain.Sets.Treatments), zero otherwise.
	treatments uint8
	// nextHop is the folded next-hop intent resolved by the accepting chain.
	nextHop policychain.NextHopIntent
	// rawOverride is true when a member ended the chain early with a whole-UPDATE
	// raw override payload (D-3 next-hop provenance).
	rawOverride bool
	// nextHopAfterRaw is true when an explicit built-in next-hop:* step sat
	// after the raw override in the export chain (D-3 last-write-wins).
	nextHopAfterRaw bool
	// hasAutoDefaultNextHop is true when the chain carries an auto-appended
	// trailing next-hop:auto step (D-3 raw-override fallback).
	hasAutoDefaultNextHop bool
	// wireChanges names the attribute operations the rewrite applied
	// (describeWireOps), filled by a display-only run alone.
	wireChanges []string
}

// runLibraryChain runs a policy's library chain over one route and turns the
// folded sets into the modified body through buildModifiedPayload. The view
// never leaves this call: it is
// Cleared before its scratch returns to the pool. site and peer name the
// modify-failure counter's labels.
//
// direction ("import" or "export") and peer are what an external member's
// filter-update names; payload is the raw body a member that declared raw is
// sent, borrowed for the run only.
//
// session holds the facts the chain's session fields read. It MUST NOT be nil: the
// view copies what it points at, and the pointer is not kept past the call.
//
// record, when not nil, makes the run display only (show policy test): the
// chain hands it each member's step (policychain.Chain.Trace), and neither the
// chain nor this function counts or logs a failure, because no route is
// refused. A live run passes nil.
func (r *Reactor) runLibraryChain(library filterapi.LibraryChain, wireUpdate *wireu.WireUpdate, payload []byte, session *policyview.Session, intent libraryIntentContext, direction, site, peer string, record func(policychain.MemberTrace)) libraryResult {
	res := r.evaluateLibraryChain(library, wireUpdate, payload, session, intent, direction, site, peer, record)
	if res.outcome.Action != policychain.OutcomeAccept {
		return res
	}
	if res.failed {
		return res
	}
	if res.modifiedPayload == nil && len(res.extraGroups) == 0 {
		return res
	}
	input := payload
	if intent.chainInput != nil {
		input = intent.chainInput
	}
	// RFC 4271 Section 5.1.6. The original chain input decides the condition,
	// including on final-judge and stale passes over already rewritten bytes.
	if len(res.extraGroups) == 0 {
		allowed, err := atomicAggregatePolicyAllowed(input, res.modifiedPayload, wireUpdate.SourceCtxID())
		if err == nil && allowed {
			// RFC 4271 Section 9.1.3: excluding a source route must retire its
			// prior advertisement while preserving the accepted subset.
			res.removals, err = atomicAggregatePolicyRemovals(input, res.modifiedPayload, wireUpdate.SourceCtxID())
			if err == nil {
				return res
			}
		}
		if record == nil {
			reportAtomicAggregatePolicyRefusal(peer, direction, err)
		}
		outcome := res.outcome
		outcome.Action = policychain.OutcomeWithdraw
		return libraryResult{outcome: outcome}
	}

	outputs := make([][]byte, 0, 1+len(res.extraGroups))
	if res.modifiedPayload != nil {
		outputs = append(outputs, res.modifiedPayload)
	} else {
		outputs = append(outputs, payload)
	}
	for i := range res.extraGroups {
		if res.extraGroups[i].modifiedPayload != nil {
			outputs = append(outputs, res.extraGroups[i].modifiedPayload)
		} else {
			outputs = append(outputs, payload)
		}
	}
	var atomicErr error
	allAllowed := true
	for _, out := range outputs {
		allowed, err := atomicAggregatePolicyAllowed(input, out, wireUpdate.SourceCtxID())
		if err != nil {
			atomicErr = err
			allAllowed = false
			break
		}
		if !allowed {
			allAllowed = false
			break
		}
	}
	if allAllowed {
		res.removals, atomicErr = atomicAggregatePolicyRemovalsMulti(input, outputs, wireUpdate.SourceCtxID())
		if atomicErr == nil {
			return res
		}
	}
	if record == nil {
		reportAtomicAggregatePolicyRefusal(peer, direction, atomicErr)
	}
	// Import's ordinary reject may retain an older route under final accept.
	// Withdraw explicitly, using the original source identities on both rails.
	outcome := res.outcome
	outcome.Action = policychain.OutcomeWithdraw
	return libraryResult{outcome: outcome}
}

// recordUnappliedFilter runs only when building or withdrawing a policy
// result fails. The configured members are immutable through this call.
func (p *Peer) recordUnappliedFilter(chain *policychain.Chain, folded *policychain.Sets, wire *wireu.WireUpdate, direction, member string) {
	detail := refusalDetail{direction: direction, subject: member, outcome: refusalOutcomeReject}
	if member == "" {
		names := chain.PossibleEditMembers(folded)
		detail.subject = strings.Join(names, ", ")
		detail.wholeChain = len(names) != 1
	}
	p.recordRefusal(filterChangeFailed, refusalUnits(wire.Payload(), wire.SourceCtxID()), detail)
}

// evaluateLibraryChain materializes one run's raw or folded typed answer.
// The caller MUST pass its accepting result through marked-route admission
// before publishing or forwarding it; runLibraryChain owns that boundary.
// session MUST NOT be nil, as on runLibraryChain.
func (r *Reactor) evaluateLibraryChain(library filterapi.LibraryChain, wireUpdate *wireu.WireUpdate, payload []byte, session *policyview.Session, intent libraryIntentContext, direction, site, peer string, record func(policychain.MemberTrace)) libraryResult {
	chain, ok := library.(*policychain.Chain)
	if !ok {
		panic("BUG: reactor: a policy's library chain is not a *policychain.Chain")
	}
	run, ok := libraryRuns.Get().(*libraryRun)
	if !ok {
		panic("BUG: reactor: the library run pool holds a foreign value")
	}
	defer libraryRuns.Put(run)
	defer run.mods.Reset()

	run.view.Reset(wireUpdate, *session)
	defer run.view.Clear()

	raw := payload
	if intent.chainInput != nil {
		raw = intent.chainInput
	}
	// The instance of the peer the run judges for: a plugin that keeps its state
	// per network instance answers from the default one's when it is not named.
	route := policychain.ExternalRoute{NetworkInstance: session.Peer.NetworkInstance,
		Direction: direction, Peer: peer, PeerAS: intent.peerAS, Raw: raw,
		Readvertise: intent.readvertise, SkipReadvertise: intent.skipReadvertise, JudgeFinal: intent.judgeFinal,
		SkipRPKIValidation: intent.skipRPKIValidation, JudgeRPKIValidation: intent.judgeRPKIValidation,
		PriorAccept:   intent.priorAccept,
		BodyRewritten: intent.chainInput != nil && !bytes.Equal(intent.chainInput, payload)}
	if api := r.filterAPI(); api != nil {
		route.Caller = libraryCaller{api: api, allowance: intent.allowance}
	}
	run.sets.SetRoute(route)
	defer run.sets.SetRoute(policychain.ExternalRoute{})

	if chain.NeedsPrefixSplit(&run.view, &run.sets) {
		if record != nil {
			intent.owner = nil
		}
		if grouped, ok := chain.RunGrouped(&run.view, &run.sets, record); ok {
			return r.materializeGroupedLibraryChain(chain, run, &grouped, wireUpdate, payload, intent, direction, site, peer, record)
		}
	}

	var outcome policychain.Outcome
	if record != nil {
		intent.owner = nil
		outcome = chain.Trace(&run.view, &run.sets, record)
	} else {
		outcome = chain.Run(&run.view, &run.sets)
		failures := run.sets.Failures()
		if intent.owner != nil {
			for _, failure := range failures {
				intent.owner.recordRefusal(filterMemberFailed, failedFilterUnits(direction, payload, wireUpdate.SourceCtxID()), refusalDetail{subject: failure.Filter, direction: direction,
					outcome: failure.OnError.String(), fix: "show policy test"})
			}
		}
		logMemberFailures(failures, peer, site)
		if outcome.Failed {
			intent.allowance.noteUnanswered(outcome.Member, failures)
		}
	}
	if outcome.Action != policychain.OutcomeAccept {
		return libraryResult{outcome: outcome}
	}
	treatments := run.sets.Folded().Treatments()
	nextHopIntent := run.sets.Folded().NextHopIntent()
	nextHopAfterRaw := run.sets.Folded().NextHopAfterRaw()
	hasAutoDefault := chain.HasAutoDefaultNextHop()
	if override := run.sets.Raw(); override != nil {
		// libraryCaller checked and normalized this body before the member
		// could end the chain. A refusal therefore used that member's
		// on-error, rather than becoming a late unconditional route drop.
		//
		// RFC 9494 Section 4.3
		body, modFail := r.restorePreservedCommunities(payload, override, &run.mods)
		if record == nil {
			if modFail.failed() && intent.owner != nil {
				intent.owner.recordUnappliedFilter(chain, run.sets.Folded(), wireUpdate, direction, outcome.Member)
				if direction == directionExport {
					intent.owner.recordForwardModifyFailure(modFail, refusalUnits(payload, wireUpdate.SourceCtxID()))
				}
			}
			r.recordModifyFailure(modFail, site, peer)
		}
		if modFail.failed() {
			return libraryResult{outcome: outcome, failed: true}
		}
		var wireChanges []string
		if record != nil {
			wireChanges = describeWireOps(&run.mods)
		}
		return libraryResult{
			outcome:               outcome,
			modifiedPayload:       body,
			wireChanges:           wireChanges,
			treatments:            treatments,
			nextHop:               nextHopIntent,
			rawOverride:           true,
			nextHopAfterRaw:       nextHopAfterRaw,
			hasAutoDefaultNextHop: hasAutoDefault,
		}
	}
	if err := chain.Apply(&run.view, &run.sets, &run.mods); err != nil {
		if record != nil {
			return libraryResult{outcome: outcome, failed: true}
		}
		if intent.owner != nil {
			intent.owner.recordUnappliedFilter(chain, run.sets.Folded(), wireUpdate, direction, outcome.Member)
		}
		fwdLogger().Warn("policy filter: the chain's changes cannot be applied -- route dropped",
			"code", codeDoctorBGPFilterFailing, "fix", peerShowFix(peer),
			"peer", peer, "site", site, "error", err)
		return libraryResult{outcome: outcome, failed: true}
	}
	rewrite := r.rewriteLibrary(&run.mods, run.sets.Folded(), wireUpdate, payload, intent)
	if rewrite.nlriRefused {
		if record != nil {
			return libraryResult{outcome: outcome, failed: true}
		}
		if intent.owner != nil {
			intent.owner.recordUnappliedFilter(chain, run.sets.Folded(), wireUpdate, direction, outcome.Member)
		}
		fwdLogger().Warn("policy filter: the chain's NLRI changes cannot be applied -- route dropped",
			"code", codeDoctorBGPFilterFailing, "fix", peerShowFix(peer),
			"peer", peer, "site", site, "family", rewrite.refusal.family, "reason", rewrite.refusal.reason)
		return libraryResult{outcome: outcome, failed: true}
	}
	// recordModifyFailure counts and logs, rate limited, so this site adds no
	// line of its own; a display-only run counts nothing.
	if record == nil {
		if rewrite.modFail.failed() && intent.owner != nil {
			intent.owner.recordUnappliedFilter(chain, run.sets.Folded(), wireUpdate, direction, outcome.Member)
			if direction == directionExport {
				intent.owner.recordForwardModifyFailure(rewrite.modFail, refusalUnits(payload, wireUpdate.SourceCtxID()))
			}
		}
		r.recordModifyFailure(rewrite.modFail, site, peer)
	}
	if rewrite.modFail.failed() {
		return libraryResult{outcome: outcome, failed: true}
	}
	if rewrite.deniedFail.failed() {
		// The refused routes cannot be withdrawn on their own, so the run
		// fails closed: notifyOneMessage withdraws every route of the UPDATE,
		// the accepted ones with them, rather than keep a refused route's
		// earlier version. Only a live import sets extractDenied.
		if record == nil {
			if intent.owner != nil {
				intent.owner.recordUnappliedFilter(chain, run.sets.Folded(), wireUpdate, direction, outcome.Member)
			}
			reportIngressDeniedSubset(peer, site, rewrite.deniedFail)
		}
		return libraryResult{outcome: outcome, failed: true}
	}
	if record != nil {
		return libraryResult{
			outcome:               outcome,
			modifiedPayload:       rewrite.payload,
			deniedPayload:         rewrite.deniedPayload,
			wireChanges:           describeWireOps(&run.mods),
			treatments:            treatments,
			nextHop:               nextHopIntent,
			hasAutoDefaultNextHop: hasAutoDefault,
		}
	}
	return libraryResult{
		outcome:               outcome,
		modifiedPayload:       rewrite.payload,
		deniedPayload:         rewrite.deniedPayload,
		treatments:            treatments,
		nextHop:               nextHopIntent,
		hasAutoDefaultNextHop: hasAutoDefault,
	}
}

// materializeGroupedLibraryChain turns a chain.RunGrouped outcome into one
// rewritten UPDATE per distinct folded attribute group plus at most one
// deniedPayload on import.
func (r *Reactor) materializeGroupedLibraryChain(chain *policychain.Chain, run *libraryRun, grouped *policychain.GroupedOutcome, wireUpdate *wireu.WireUpdate, payload []byte, intent libraryIntentContext, direction, site, peer string, record func(policychain.MemberTrace)) libraryResult {
	if record == nil {
		failures := run.sets.Failures()
		if intent.owner != nil {
			for _, failure := range failures {
				intent.owner.recordRefusal(filterMemberFailed, failedFilterUnits(direction, payload, wireUpdate.SourceCtxID()), refusalDetail{subject: failure.Filter, direction: direction,
					outcome: failure.OnError.String(), fix: "show policy test"})
			}
		}
		logMemberFailures(failures, peer, site)
		if grouped.Outcome.Failed {
			intent.allowance.noteUnanswered(grouped.Outcome.Member, failures)
		}
	}
	if grouped.Outcome.Action != policychain.OutcomeAccept {
		return libraryResult{outcome: grouped.Outcome}
	}
	hasAutoDefault := chain.HasAutoDefaultNextHop()

	var result libraryResult
	result.outcome = grouped.Outcome
	result.hasAutoDefaultNextHop = hasAutoDefault
	if len(grouped.Groups) > 1 {
		result.extraGroups = make([]libraryGroupResult, 0, len(grouped.Groups)-1)
	}
	groupIntent := intent
	groupIntent.extractDenied = false

	for g := range grouped.Groups {
		grp := &grouped.Groups[g]
		run.mods.Reset()
		if err := chain.ApplySets(&run.view, &grp.Sets, &run.mods); err != nil {
			if record != nil {
				return libraryResult{outcome: grouped.Outcome, failed: true}
			}
			if intent.owner != nil {
				intent.owner.recordUnappliedFilter(chain, &grp.Sets, wireUpdate, direction, grp.Outcome.Member)
			}
			fwdLogger().Warn("policy filter: the chain's changes cannot be applied -- route dropped",
				"code", codeDoctorBGPFilterFailing, "fix", peerShowFix(peer),
				"peer", peer, "site", site, "error", err)
			return libraryResult{outcome: grouped.Outcome, failed: true}
		}
		rewrite := r.rewriteLibraryWithOptions(&run.mods, &grp.Sets, wireUpdate, payload, groupIntent, g > 0)
		if rewrite.nlriRefused {
			if record != nil {
				return libraryResult{outcome: grouped.Outcome, failed: true}
			}
			if intent.owner != nil {
				intent.owner.recordUnappliedFilter(chain, &grp.Sets, wireUpdate, direction, grp.Outcome.Member)
			}
			fwdLogger().Warn("policy filter: the chain's NLRI changes cannot be applied -- route dropped",
				"code", codeDoctorBGPFilterFailing, "fix", peerShowFix(peer),
				"peer", peer, "site", site, "family", rewrite.refusal.family, "reason", rewrite.refusal.reason)
			return libraryResult{outcome: grouped.Outcome, failed: true}
		}
		if record == nil {
			if rewrite.modFail.failed() && intent.owner != nil {
				intent.owner.recordUnappliedFilter(chain, &grp.Sets, wireUpdate, direction, grp.Outcome.Member)
				if direction == directionExport {
					intent.owner.recordForwardModifyFailure(rewrite.modFail, refusalUnits(payload, wireUpdate.SourceCtxID()))
				}
			}
			r.recordModifyFailure(rewrite.modFail, site, peer)
		}
		if rewrite.modFail.failed() {
			return libraryResult{outcome: grouped.Outcome, failed: true}
		}
		var wireChanges []string
		var prefixes []string
		if record != nil {
			wireChanges = describeWireOps(&run.mods)
			prefixes = formatPrefixList(grp.Prefixes)
		}
		if g == 0 {
			result.modifiedPayload = rewrite.payload
			result.treatments = grp.Treatments
			result.nextHop = grp.NextHop
			result.nextHopAfterRaw = grp.NextHopAfterRaw
			result.wireChanges = wireChanges
			result.primaryPrefixes = prefixes
			continue
		}
		result.extraGroups = append(result.extraGroups, libraryGroupResult{
			modifiedPayload: rewrite.payload,
			treatments:      grp.Treatments,
			nextHop:         grp.NextHop,
			nextHopAfterRaw: grp.NextHopAfterRaw,
			wireChanges:     wireChanges,
			prefixes:        prefixes,
		})
	}

	if record != nil && grouped.HasDenied {
		result.deniedPrefixes = formatPrefixList(grouped.DeniedPrefixes)
	}
	if intent.extractDenied && grouped.HasDenied {
		values := acquireValueScratch()
		deniedPayload, deniedFail := r.buildDeniedAnnouncementPayload(values, &grouped.DeniedSets, wireUpdate, payload)
		releaseValueScratch(values)
		if deniedFail.failed() {
			if record == nil {
				if intent.owner != nil {
					intent.owner.recordUnappliedFilter(chain, &grouped.DeniedSets, wireUpdate, direction, grouped.Outcome.Member)
				}
				reportIngressDeniedSubset(peer, site, deniedFail)
			}
			return libraryResult{outcome: grouped.Outcome, failed: true}
		}
		result.deniedPayload = deniedPayload
	}
	return result
}

func formatPrefixList(prefixes []netip.Prefix) []string {
	if len(prefixes) == 0 {
		return nil
	}
	out := make([]string, len(prefixes))
	for i, p := range prefixes {
		out[i] = p.String()
	}
	return out
}

// rewrote reports whether an accepting run changed the route's body.
func (res *libraryResult) rewrote() bool {
	return res.outcome.Action == policychain.OutcomeAccept && !res.failed && (res.modifiedPayload != nil || len(res.extraGroups) > 0)
}

// runFinalJudges runs the members that declare judges-final again over a body the
// export chain rewrote, so a member outside that set cannot undo what they owe,
// whether it did so by a set or a raw rewrite. A judge has no such protection from
// another judge behind it: the pass runs them in chain order, so the last one's
// answer stands. A filter declares it knowing its answer repeats on bytes it judged.
// They read as raw the route as the chain received it (input) and each field from
// the rewritten body, which is how a member tells what the chain took off. An
// unchanged body, or a chain with no judge, needs no pass. The pass's verdict is the
// chain's. Nothing here names a filter or a field: which members run comes from
// their declarations.
//
// record, when not nil, makes the pass display only, as on runLibraryChain.
// session MUST NOT be nil, as on runLibraryChain.
func (r *Reactor) runFinalJudges(library filterapi.LibraryChain, res libraryResult, input []byte, ctxID bgpctx.ContextID, session *policyview.Session, intent libraryIntentContext, site, peer string, record func(policychain.MemberTrace)) libraryResult {
	if !res.rewrote() || !r.holdsFinalJudge(library) {
		return res
	}
	if len(res.extraGroups) > 0 {
		return r.runPostPassAcrossGroups(library, res, input, ctxID, session, intent, site, peer, record, false)
	}
	var update wireu.WireUpdate
	wireu.InitWireUpdate(&update, res.modifiedPayload, ctxID)
	intent.judgeFinal, intent.skipReadvertise, intent.chainInput = true, false, input
	last := r.runLibraryChain(library, &update, res.modifiedPayload, session, intent, directionExport, site, peer, record)
	if last.outcome.Action == policychain.OutcomeAccept && !last.failed && last.modifiedPayload == nil {
		last.modifiedPayload = res.modifiedPayload
		last.removals = res.removals
	}
	last.treatments |= res.treatments
	if last.nextHop.Mode == policychain.NextHopModeUnspecified {
		last.nextHop = res.nextHop
	}
	last.rawOverride = last.rawOverride || res.rawOverride
	last.nextHopAfterRaw = last.nextHopAfterRaw || res.nextHopAfterRaw
	last.hasAutoDefaultNextHop = last.hasAutoDefaultNextHop || res.hasAutoDefaultNextHop
	last.wireChanges = append(res.wireChanges, last.wireChanges...)
	return last
}

// holdsFinalJudge reports whether library holds a member a pass over a rewritten
// body would run, counting each whose declaration cannot be read
// (policychain.Chain.HoldsFinalJudge).
func (r *Reactor) holdsFinalJudge(library filterapi.LibraryChain) bool {
	chain, ok := library.(*policychain.Chain)
	if !ok || chain == nil {
		return false
	}
	return chain.HoldsFinalJudge(r.libraryDeclarations())
}

// holdsRPKIValidation reports whether library holds any rpki-validation-state
// policy member that must run after non-validating egress policy (RFC 8893 Section 1).
func (r *Reactor) holdsRPKIValidation(library filterapi.LibraryChain) bool {
	chain, ok := library.(*policychain.Chain)
	if !ok {
		return false
	}
	if chain == nil {
		return false
	}
	return chain.HoldsRPKIValidation()
}

// runPostEgressRPKIValidation runs the export chain's rpki-validation-state
// members AFTER all non-validating egress policy (such as remove-private-as and
// AS_PATH edits) and egress configuration (such as as-override and RFC 7705
// local-as) have been applied, then applies the chain's final.
//
// RFC 8893 Section 1: "A validating BGP speaker MUST apply Route Origin
// Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of
// [RFC8481]) after applying any egress configuration and policy."
//
// session MUST NOT be nil, as on runLibraryChain.
func (r *Reactor) runPostEgressRPKIValidation(library filterapi.LibraryChain, res libraryResult, input []byte, ctxID bgpctx.ContextID, session *policyview.Session, intent libraryIntentContext, site, peer string, record func(policychain.MemberTrace)) libraryResult {
	if res.outcome.Action != policychain.OutcomeAccept {
		return res
	}
	if res.failed {
		return res
	}
	if len(res.extraGroups) > 0 {
		return r.runPostPassAcrossGroups(library, res, input, ctxID, session, intent, site, peer, record, true)
	}
	body := input
	if res.modifiedPayload != nil {
		body = res.modifiedPayload
	}
	var update wireu.WireUpdate
	wireu.InitWireUpdate(&update, body, ctxID)
	intent.skipRPKIValidation = false
	intent.judgeRPKIValidation = true
	intent.priorAccept = res.outcome.Member != ""
	intent.judgeFinal = false
	intent.readvertise = false
	intent.skipReadvertise = false
	intent.chainInput = input
	last := r.runLibraryChain(library, &update, body, session, intent, directionExport, site, peer, record)
	if last.outcome.Action == policychain.OutcomeAccept && !last.failed {
		if last.modifiedPayload == nil {
			last.modifiedPayload = res.modifiedPayload
		}
		if len(res.removals) > 0 {
			last.removals = append(res.removals, last.removals...)
		}
	}
	last.treatments |= res.treatments
	if last.nextHop.Mode == policychain.NextHopModeUnspecified {
		last.nextHop = res.nextHop
	}
	last.rawOverride = last.rawOverride || res.rawOverride
	last.nextHopAfterRaw = last.nextHopAfterRaw || res.nextHopAfterRaw
	last.hasAutoDefaultNextHop = last.hasAutoDefaultNextHop || res.hasAutoDefaultNextHop
	last.wireChanges = append(res.wireChanges, last.wireChanges...)
	return last
}

// runPostPassAcrossGroups applies either runFinalJudges (rpki == false) or
// runPostEgressRPKIValidation (rpki == true) independently to each split group
// of res, retaining only the groups that pass and preserving all group metadata.
// A group that a member rejects is left out. A group whose member failed, or whose
// change cannot be built, fails the whole UPDATE, as in policychain.Chain.RunGrouped.
func (r *Reactor) runPostPassAcrossGroups(library filterapi.LibraryChain, res libraryResult, input []byte, ctxID bgpctx.ContextID, session *policyview.Session, intent libraryIntentContext, site, peer string, record func(policychain.MemberTrace), rpki bool) libraryResult {
	all := make([]libraryGroupResult, 0, 1+len(res.extraGroups))
	all = append(all, libraryGroupResult{
		modifiedPayload: res.modifiedPayload,
		treatments:      res.treatments,
		nextHop:         res.nextHop,
		nextHopAfterRaw: res.nextHopAfterRaw,
		wireChanges:     res.wireChanges,
		prefixes:        res.primaryPrefixes,
	})
	all = append(all, res.extraGroups...)

	surviving := make([]libraryGroupResult, 0, len(all))
	var combinedRemovals [][]byte
	if len(res.removals) > 0 {
		combinedRemovals = append(combinedRemovals, res.removals...)
	}
	deniedPrefixes := append([]string(nil), res.deniedPrefixes...)
	var lastNonAccept libraryResult

	for i := range all {
		grp := all[i]
		single := libraryResult{
			outcome:               res.outcome,
			modifiedPayload:       grp.modifiedPayload,
			treatments:            grp.treatments,
			nextHop:               grp.nextHop,
			rawOverride:           res.rawOverride,
			nextHopAfterRaw:       grp.nextHopAfterRaw,
			hasAutoDefaultNextHop: res.hasAutoDefaultNextHop,
			wireChanges:           grp.wireChanges,
		}
		var checked libraryResult
		if rpki {
			checked = r.runPostEgressRPKIValidation(library, single, input, ctxID, session, intent, site, peer, record)
		} else {
			checked = r.runFinalJudges(library, single, input, ctxID, session, intent, site, peer, record)
		}
		// Neither failure denies the group. Left out beside the groups that pass, its
		// routes would be withdrawn as denied ones (Session.withheldFrom).
		if checked.outcome.Failed {
			return checked
		}
		if checked.failed {
			return checked
		}
		if checked.outcome.Action != policychain.OutcomeAccept {
			lastNonAccept = checked
			deniedPrefixes = append(deniedPrefixes, grp.prefixes...)
			continue
		}
		if len(checked.removals) > 0 {
			combinedRemovals = append(combinedRemovals, checked.removals...)
		}
		surviving = append(surviving, libraryGroupResult{
			modifiedPayload: checked.modifiedPayload,
			treatments:      checked.treatments,
			nextHop:         checked.nextHop,
			nextHopAfterRaw: checked.nextHopAfterRaw,
			wireChanges:     checked.wireChanges,
			prefixes:        grp.prefixes,
		})
	}
	if len(surviving) == 0 {
		return lastNonAccept
	}
	out := libraryResult{
		outcome:               res.outcome,
		modifiedPayload:       surviving[0].modifiedPayload,
		treatments:            surviving[0].treatments,
		nextHop:               surviving[0].nextHop,
		rawOverride:           res.rawOverride,
		nextHopAfterRaw:       surviving[0].nextHopAfterRaw,
		hasAutoDefaultNextHop: res.hasAutoDefaultNextHop,
		wireChanges:           surviving[0].wireChanges,
		primaryPrefixes:       surviving[0].prefixes,
		deniedPrefixes:        deniedPrefixes,
		removals:              combinedRemovals,
	}
	if len(surviving) > 1 {
		out.extraGroups = surviving[1:]
	}
	return out
}

// railEndsOnFinalJudge reports whether a stale rail run over library owes no pass
// (policychain.Chain.RailEndsOnFinalJudge).
func (r *Reactor) railEndsOnFinalJudge(library filterapi.LibraryChain) bool {
	chain, ok := library.(*policychain.Chain)
	if !ok || chain == nil {
		return false
	}
	return chain.RailEndsOnFinalJudge(r.libraryDeclarations())
}

// libraryDeclarations answers what reads the members' declarations. Nil when no
// transport exists: the members cannot be reached and their run fails closed
// (judgeExternal), so the chain counts each of them.
func (r *Reactor) libraryDeclarations() policychain.ExternalCaller {
	api := r.filterAPI()
	if api == nil {
		return nil
	}
	return libraryCaller{api: api}
}

// logMemberFailures logs, at Warn and naming the peer, each member failure a
// live chain run met. The chain counts them and logs none, because it does
// not know whose route it judged (policychain.RunSets.Failures), so this is
// the one line each failure gets.
func logMemberFailures(failures []policychain.MemberFailure, peer, site string) {
	for i := range failures {
		failure := &failures[i]
		route := "route dropped"
		if failure.OnError == rpc.OnErrorAccept {
			route = "route passed without this filter's changes"
		}
		fwdLogger().Warn("policy filter failed on a route for this peer, and its on-error setting decided the route ("+route+"); "+
			"fix the filter or the plugin that serves it, then check with: show policy test",
			"code", codeDoctorBGPFilterFailing, "fix", peerShowFix(peer),
			"peer", peer, "site", site, "attachment", failure.Attachment, "filter", failure.Filter,
			"type", failure.Type, "on-error", failure.OnError.String(), "error", failure.Err)
	}
}

// libraryRewrite is the body a chain's folded sets rewrite a route to.
type libraryRewrite struct {
	// payload is the rewritten body, nil when the sets change nothing or
	// cannot be applied.
	payload []byte
	// deniedPayload is the pre-policy announcement subset stripped by folded
	// NLRI drops or family strips when intent.extractDenied is set
	// (RFC 4271 Section 9, RFC 7947 Section 2.1).
	deniedPayload []byte
	// nlriRefused is set when an NLRI intent cannot be applied (refusal says
	// why); modFail when buildModifiedPayload could not apply the operations;
	// deniedFail when the refused subset could not be extracted, payload then
	// being nil.
	nlriRefused bool
	refusal     nlriRefusal
	modFail     modifyFailure
	deniedFail  modifyFailure
}

// rewriteLibrary turns folded sets, whose attribute operations Chain.Apply
// already wrote into mods, into the rewritten body through
// buildModifiedPayload: the AS-path intents, then the NLRI intents.
// runLibraryChain calls it once per route;
// show policy test once per member, for the entry's text-after
// (libraryTraceEntryText). The payload it answers is buildModifiedPayload's
// own copy.
func (r *Reactor) rewriteLibrary(mods *filterapi.ModAccumulator, folded *policychain.Sets, wireUpdate *wireu.WireUpdate, payload []byte, intent libraryIntentContext) libraryRewrite {
	return r.rewriteLibraryWithOptions(mods, folded, wireUpdate, payload, intent, false)
}

func (r *Reactor) rewriteLibraryWithOptions(mods *filterapi.ModAccumulator, folded *policychain.Sets, wireUpdate *wireu.WireUpdate, payload []byte, intent libraryIntentContext, stripWithdrawals bool) libraryRewrite {
	// The intents' values are carved from one arena, released once
	// buildModifiedPayload has copied them into the payload it returns.
	values := acquireValueScratch()
	defer releaseValueScratch(values)

	if folded.RemovePrivate() != policychain.RemovePrivateUnspecified || folded.ASPathPrepend() > 0 {
		attrs, _ := wireUpdate.Attrs() //nolint:errcheck // a nil section is what both AS-path cores refuse to edit
		libraryASPathOps(values, folded, attrs, wireUpdate, intent, mods)
	}
	override, refusal, ok := libraryNLRIOps(values, folded, wireUpdate, mods)
	if !ok {
		return libraryRewrite{nlriRefused: true, refusal: refusal}
	}
	if stripWithdrawals {
		ctx := bgpctx.Registry.Get(wireUpdate.SourceCtxID())
		if withdrawn, err := wireUpdate.Withdrawn(); err == nil && len(withdrawn) > 0 {
			mods.SetWithdrawnRewrite(noNLRI)
		}
		if mpUnreach, err := nlriSectionOf(wireUpdate, ctx, sectionMPUnreach); err == nil && mpUnreach.present {
			mods.Op(uint8(attribute.AttrMPUnreachNLRI), filterapi.AttrModReplaceNLRI, noNLRI)
		}
	}
	if mods.Len() == 0 && override == nil && mods.WithdrawnRewrite() == nil {
		return libraryRewrite{}
	}
	modPayload, _, modFail := buildModifiedPayload(payload, mods, r.attrModHandlers, nil, override)
	if modFail.failed() {
		return libraryRewrite{payload: modPayload, modFail: modFail}
	}
	var deniedPayload []byte
	if intent.extractDenied {
		// Only an NLRI drop or a family strip refuses a route; a run that
		// set attributes alone extracts nothing and pays no section walk.
		if dropsAnnouncements(folded) {
			var deniedFail modifyFailure
			deniedPayload, deniedFail = r.buildDeniedAnnouncementPayload(values, folded, wireUpdate, payload)
			if deniedFail.failed() {
				return libraryRewrite{deniedFail: deniedFail}
			}
		}
	}
	return libraryRewrite{payload: modPayload, deniedPayload: deniedPayload, modFail: modFail}
}

// dropsAnnouncements reports whether folded refuses announced routes: an NLRI
// drop from the legacy NLRI or from MP_REACH_NLRI, or a family strip.
func dropsAnnouncements(folded *policychain.Sets) bool {
	if refusesFrom(folded, policychain.NLRISectionAnnounce) {
		return true
	}
	return len(folded.NLRIDrops(policychain.NLRISectionMPReach)) > 0
}

// refusesFrom reports whether folded refuses routes of section: an NLRI drop
// from it, or a family strip, which can name the section's family.
func refusesFrom(folded *policychain.Sets, section policychain.NLRISection) bool {
	if folded.StripsAnyFamily() {
		return true
	}
	return len(folded.NLRIDrops(section)) > 0
}

// buildDeniedAnnouncementPayload extracts the denied announcement subset of an
// accepted partial-rewrite UPDATE, which the import path withdraws for every
// source peer (RFC 4271 Section 9) and retains in a route server's Adj-RIB-In
// (RFC 7947 Section 2.1). It preserves the original pre-policy path attributes
// from payload, strips explicit withdrawals (which travel on the accepted rail),
// and carries only the legacy NLRI and/or MP_REACH_NLRI entries that folded
// dropped or stripped. Returns nil when folded dropped no announcement entries.
func (r *Reactor) buildDeniedAnnouncementPayload(scratch *valueScratch, folded *policychain.Sets, wireUpdate *wireu.WireUpdate, payload []byte) ([]byte, modifyFailure) {
	ctx := bgpctx.Registry.Get(wireUpdate.SourceCtxID())
	var deniedMods filterapi.ModAccumulator
	deniedOverride := noNLRI
	hasDenied := false

	// A section that cannot be read while the sets drop from it, or strip a
	// family, is a refusal, never "nothing denied": the caller withdraws what
	// this answers, so a silent nil would keep a refused route's earlier
	// version. libraryNLRIOps read the same sections first, so this is a
	// guard, not an expected path.
	annSource, err := nlriSectionOf(wireUpdate, ctx, sectionAnnounce)
	if err != nil {
		if refusesFrom(folded, policychain.NLRISectionAnnounce) {
			return nil, modifyFailureMalformed
		}
	} else {
		if annSource.present {
			if len(annSource.raw) > 0 {
				annDrops := folded.NLRIDrops(policychain.NLRISectionAnnounce)
				if folded.StripsFamily(annSource.fam) {
					deniedOverride = annSource.raw
					hasDenied = true
				} else if len(annDrops) > 0 {
					kept, ok := keepNLRI(scratch, annSource, annDrops)
					if !ok {
						return nil, modifyFailureMalformed
					}
					if len(kept) > 0 {
						deniedOverride = kept
						hasDenied = true
					}
				}
			}
		}
	}

	mpSource, err := nlriSectionOf(wireUpdate, ctx, sectionMPReach)
	if err != nil {
		if refusesFrom(folded, policychain.NLRISectionMPReach) {
			return nil, modifyFailureMalformed
		}
	} else {
		if mpSource.present {
			mpDrops := folded.NLRIDrops(policychain.NLRISectionMPReach)
			keepMP := false
			if len(mpSource.raw) > 0 {
				if folded.StripsFamily(mpSource.fam) {
					keepMP = true
					hasDenied = true
				} else if len(mpDrops) > 0 {
					kept, ok := keepNLRI(scratch, mpSource, mpDrops)
					if !ok {
						return nil, modifyFailureMalformed
					}
					if len(kept) > 0 {
						deniedMods.Op(uint8(attribute.AttrMPReachNLRI), filterapi.AttrModReplaceNLRI, kept)
						keepMP = true
						hasDenied = true
					}
				}
			}
			if !keepMP {
				deniedMods.Op(uint8(attribute.AttrMPReachNLRI), filterapi.AttrModReplaceNLRI, noNLRI)
			}
		}
	}

	if !hasDenied {
		return nil, modifyFailureNone
	}

	// Explicit withdrawals travel on the accepted update rail, never as filtered announcements.
	deniedMods.SetWithdrawnRewrite(noNLRI)
	mpUnreach, unreachErr := nlriSectionOf(wireUpdate, ctx, sectionMPUnreach)
	if unreachErr == nil {
		if mpUnreach.present {
			deniedMods.Op(uint8(attribute.AttrMPUnreachNLRI), filterapi.AttrModReplaceNLRI, noNLRI)
		}
	}

	deniedBody, _, modFail := buildModifiedPayload(payload, &deniedMods, r.attrModHandlers, nil, deniedOverride)
	return deniedBody, modFail
}

// libraryCaller reaches an external member's plugin through the plugin
// server's filter transport. A nil transport leaves the route's Caller nil,
// and the member then fails under its on-error (fail-closed by default).
type libraryCaller struct {
	api filterTransport
	// allowance is that of the run (libraryIntentContext.allowance), nil for none.
	allowance *filterAllowance
}

func (c libraryCaller) FilterDeclaration(plugin, filter string) (policychain.ExternalDeclaration, bool) {
	reads, sets, onError, ok := c.api.FilterDeclaration(plugin, filter)
	if !ok {
		return policychain.ExternalDeclaration{}, false
	}
	readvertise, ok := c.api.FilterReadvertise(plugin, filter)
	if !ok {
		return policychain.ExternalDeclaration{}, false
	}
	judgesFinal, ok := c.api.FilterJudgesFinal(plugin, filter)
	return policychain.ExternalDeclaration{Reads: reads, Sets: sets, OnError: onError,
		Readvertise: readvertise, JudgesFinal: judgesFinal}, ok
}

// CallFilter judges the route through the plugin's typed filter slot when the
// plugin runs internal, and in its next filter-update batch when it runs
// forked (the transport's CallFilterUpdate, D-12). The transport creates the
// queue-admission deadline only on the encoded path; its batch worker bounds
// each exchange. The typed slot runs on this goroutine under the fast-path
// contract, without an unused route timer. A closed slot answers an
// "unavailable" error, and the member applies its on-error (FR-11).
// Raw replies pass the canonical decoder here, before judgeExternal can make
// them terminal: a framing or mandatory tunnel failure is that member's
// failure, and normalization reaches the live body and the display trace.
//
// An election or a refresh stops asking once its allowance is spent, whichever
// filter, route or prefix used it. The member then fails at once under its
// on-error.
func (c libraryCaller) CallFilter(plugin string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	if c.allowance.exhausted() {
		return nil, c.allowance.skipped()
	}
	started := c.allowance.started()
	out, err := c.api.CallFilterUpdate(context.Background(), plugin, route)
	if err != nil {
		c.allowance.charge(started, err)
		return out, err
	}
	if out != nil {
		if out.Action == rpc.FilterModify {
			if len(out.Raw) > 0 {
				override, rawErr := decodeFilterRawOverride(out.Raw)
				if rawErr != nil {
					c.allowance.charge(started, rawErr)
					return nil, rawErr
				}
				// Canonical decoding of a nonempty body succeeds only with
				// at least four octets. Unchanged bytes retain the verdict;
				// normalization owns its replacement and copies only the
				// header, preserving the plugin's answer shape.
				if &override[0] != &out.Raw[0] {
					normalized := *out
					normalized.Raw = override
					return &normalized, nil
				}
			}
		}
	}
	return out, nil
}

// libraryASPathOps resolves the AS-path intents through the wire cores in
// aspath_edit.go, remove-private first, because the
// prepend's AS4_PATH derivation reads the AS_PATH remove-private recorded.
func libraryASPathOps(scratch *valueScratch, folded *policychain.Sets, attrs *attribute.AttributesWire, wire *wireu.WireUpdate, intent libraryIntentContext, mods *filterapi.ModAccumulator) {
	if !intent.asPathEditable {
		// RFC 4271 Section 5.1.2
		fwdLogger().Debug("export AS_PATH intents not applied toward an internal peer (RFC 4271 Section 5.1.2)")
		return
	}
	if mode := folded.RemovePrivate(); mode != policychain.RemovePrivateUnspecified {
		// RFC 6996 Section 4
		if skipped := removePrivateASOps(scratch, attrs, intent.asn4, mode, intent.peerAS, mods); skipped && intent.owner != nil {
			intent.owner.recordRefusal(removePrivateSkipped, refusalUnits(wire.Payload(), wire.SourceCtxID()), refusalDetail{})
		}
	}
	if count := folded.ASPathPrepend(); count > 0 {
		// RFC 4271 Section 5.1.2
		if skipped := prependASPathOps(scratch, attrs, intent.asn4, intent.localAS, count, mods); skipped && intent.owner != nil {
			intent.owner.recordRefusal(prependSkipped, refusalUnits(wire.Payload(), wire.SourceCtxID()), refusalDetail{})
		}
	}
}

// noNLRI is the kept subset of a stripped section: empty, and non-nil,
// because a nil rewrite means "keep the source".
var noNLRI = []byte{}

// libraryNLRIOps resolves the family-strip and NLRI-drop intents over the four
// NLRI sections nlriSectionOf reads, recording each rewrite through
// recordNLRIRewrite. It answers the legacy NLRI
// override. ok == false when a drop names a section the UPDATE does not carry,
// an offset that starts no entry, or a family whose NLRI is not a CIDR prefix:
// the route is then dropped, because sending it would advertise what the
// chain refused.
func libraryNLRIOps(scratch *valueScratch, folded *policychain.Sets, wireUpdate *wireu.WireUpdate, mods *filterapi.ModAccumulator) ([]byte, nlriRefusal, bool) {
	if folded.Empty() {
		return nil, nlriRefusal{}, true
	}
	ctx := bgpctx.Registry.Get(wireUpdate.SourceCtxID())
	var override []byte
	for section := range sectionCount {
		drops := folded.NLRIDrops(policySection(section))
		source, err := nlriSectionOf(wireUpdate, ctx, section)
		if err != nil {
			if sectionTouched(folded, source, drops) {
				return nil, nlriRefusal{family: source.familyName(), reason: refuseMalformed}, false
			}
			continue
		}
		if !source.present {
			if len(drops) > 0 {
				return nil, nlriRefusal{reason: refuseNoSection}, false
			}
			continue
		}
		if folded.StripsFamily(source.fam) {
			// RFC 4760 Section 2: the family leaves the UPDATE with its section.
			if len(source.raw) > 0 || source.section.multiprotocol() {
				recordNLRIRewrite(section, noNLRI, &override, mods)
			}
			continue
		}
		if len(drops) == 0 {
			continue
		}
		if refusal, ok := nlriSubsetRefusal(source, source.fam.String()); !ok {
			return nil, refusal, false
		}
		kept, ok := dropNLRI(scratch, source, drops)
		if !ok {
			return nil, nlriRefusal{family: source.fam.String(), reason: refuseNotSubset}, false
		}
		recordNLRIRewrite(section, kept, &override, mods)
	}
	return override, nlriRefusal{}, true
}

// sectionTouched reports whether the folded intents act on a section that did
// not parse: a drop from it, or a strip of its family. An MP section that did
// not parse names no family, so any strip may name it and touches it.
func sectionTouched(folded *policychain.Sets, source nlriSource, drops []uint16) bool {
	if len(drops) > 0 {
		return true
	}
	if source.section.multiprotocol() {
		return folded.StripsAnyFamily()
	}
	return folded.StripsFamily(source.fam)
}

// policySection names a reactor NLRI section in the chain's vocabulary.
func policySection(section nlriSection) policychain.NLRISection {
	switch section {
	case sectionAnnounce:
		return policychain.NLRISectionAnnounce
	case sectionWithdrawn:
		return policychain.NLRISectionWithdrawn
	case sectionMPReach:
		return policychain.NLRISectionMPReach
	case sectionMPUnreach:
		return policychain.NLRISectionMPUnreach
	case sectionCount:
	}
	return policychain.NLRISectionUnspecified
}
