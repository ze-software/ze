// RFC: standards/rfc/short/rfc4271.md
// Design: docs/architecture/core-design.md — NLRI batch announce/withdraw and wire attribute building
// Overview: reactor_api.go — API command handling core
// Related: reactor_api_forward.go — forwarding and grouped sending
// Related: update_group.go — cross-peer UPDATE grouping index
package reactor

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// announceFacts is every per-peer fact that decides the bytes ONE peer receives
// from an announce. It is the argument set of buildBatchAnnounceUpdate AND the
// key that puts two peers on one build, and those being the same struct is the
// point: a fact the builder reads through this struct is in the key by
// construction.
//
// Every per-peer value that changes the bytes MUST be a field here and MUST NOT
// be a separate builder argument, because this struct is the grouping key and
// an argument is not. The compiler cannot refuse such an argument, so
// TestAnnounceBuildersTakePerPeerInputOnlyAsAnnounceFacts pins the parameter
// lists of the two group builders (buildBatchAnnounceUpdate,
// buildBatchWithdrawUpdate) and fails to build when one changes.
//
// The two used to be separate lists, and the key was kept in step by
// remembering. Every field below arrived in its own commit, and three of them
// arrived as a FIX rather than with the feature they belong to (nextHop,
// addPath, propagatePrefixSID; only rsClient landed with its feature). A fact
// the key had not learned put two peers who differ in it into one group: one
// UPDATE was built and every member was sent it, so one peer received another
// peer's bytes, with Go map iteration order deciding whose. Nothing went red,
// because the UPDATE is well formed and the peer that built first is correct.
// ai/rules/principles.md: "a new feature MUST register itself and be
// discovered; it MUST NOT require an edit to a switch, a case, a factory, a
// field list, or any other central enumeration."
//
// It is comparable and holds no pointer, no slice and no string, so it stays a
// cheap map key on the announce path (ai/rules/performance.md). A per-peer fact
// that could not be a map key could not partition the groups either, so the
// constraint is the rail's rather than this type's.
//
// What is NOT a field here is the other half of the decision. attrBuf, nlriBuf
// and the NLRIBatch stay parameters of the builder because they are PER-BATCH:
// one pooled buffer pair is reused for every build in the fan-out, and every
// peer is offered the same batch, so none of the three can tell two peers apart.
type announceFacts struct {
	// nextHop is what resolveNextHop answered for this peer, and it is the
	// NEXT_HOP or the MP_REACH_NLRI next hop the builder writes.
	nextHop netip.Addr
	// isIBGP partitions the groups: RFC 4271 Section 5.1.2 forbids the AS_PATH
	// prepend toward an internal peer, and Section 5.1.5 owes that peer a
	// LOCAL_PREF an external peer must not be sent.
	isIBGP bool
	// rsClient partitions the groups: RFC 7947 S2.2.2.1 suppresses the AS_PATH
	// prepend for RS-clients, so an RS-client and an ordinary eBGP peer no
	// longer produce identical wire and must not share a built UPDATE.
	rsClient bool
	// propagatePrefixSID partitions the groups: RFC 8669 Section 8 removes the
	// Prefix-SID toward an external peer the operator has not placed inside the
	// SR domain, so two external peers that answer it differently no longer
	// produce identical wire and must not share a built UPDATE. It is the
	// operator's leaf rather than the answer, which is what the four rails in
	// forward_prefix_sid.go carry too. An internal peer keeps the attribute
	// whatever the leaf says, so two internal peers that differ only here build
	// the same bytes twice; the leaf has no meaning on an internal session, and
	// paying one build for that is cheaper than a key field that says something
	// other than what the builder is given.
	propagatePrefixSID bool
	// prepend partitions the groups: RFC 7705 Section 3.3 puts a SECOND AS
	// number in front of a route bound for a peer carrying a local-as override
	// with no "Replace Old AS", so two peers sharing a local AS but differing
	// on that option no longer produce identical wire and must not share a
	// built UPDATE. Keying on the AS number alone let them share it, which is
	// how the announce rail gave every configuration the replace-as bytes.
	prepend localASPrepend
	// addPath partitions the groups: RFC 7911 Section 3 puts a four-octet path
	// identifier in front of every NLRI toward a peer that negotiated ADD-PATH,
	// so the NLRI section itself differs. The send reads it as well, because an
	// NLRI's length on the wire is what the splitter walks.
	addPath bool
	// asn4 partitions the groups: RFC 6793 Section 4.2.2 sends an OLD speaker
	// AS_TRANS in the AS_PATH and the real AS numbers behind it in an AS4_PATH,
	// where a NEW speaker is sent neither.
	asn4 bool
	// extended is the one field the BUILDER is not given a use for, and it is
	// here because a group is one build AND one send. RFC 8654 raises this
	// peer's maximum message size from 4096 to 65535 octets, and
	// sendUpdateWithSplit takes that size as its split point. Two peers
	// differing only here are handed one UPDATE and cut it into a different
	// number of messages, so the bytes each one receives still differ and the
	// group must still be partitioned. It is passed to the builder unread
	// rather than kept beside the key, because a second list beside this one is
	// the defect this type exists to remove.
	extended bool
	// groupUpdates partitions the groups: `behavior { group-updates false }`
	// asks for one UPDATE per NLRI toward this peer, so one batch of several
	// prefixes leaves as several messages where a grouping peer is sent one.
	// The two receive a different number of frames from the same batch, so
	// they must not share a build. nlriUnitLen owns the framing itself, and
	// every rail that sends a batch reads it there.
	groupUpdates bool
	// flowSpecRedirectNextHop partitions the groups: `session flowspec-redirect-next-hop true`
	// carries the 4- or 16-octet redirect target in MP_REACH_NLRI for a 0x0800
	// FlowSpec route (draft-simpson-idr-flowspec-redirect-02 Section 3), where a
	// default peer receives RFC 8955 Section 4's zero-length next hop.
	flowSpecRedirectNextHop bool
}

// announceFactsFor reads one peer's answer to every fact above. It is the only
// construction on this rail, so a new field is populated in one place and
// reaches the builder and the group key together.
//
// isIBGP is passed in rather than read here: the caller already read it for the
// queue branch, and a dynamic peer can resolve its ASN between two reads
// (Peer.IsIBGP is guarded for that reason).
func announceFactsFor(peer *Peer, fam family.Family, nextHop netip.Addr, isIBGP bool, nc *NegotiatedCapabilities) announceFacts {
	settings := peer.Settings()
	return announceFacts{
		nextHop:                 nextHop,
		isIBGP:                  isIBGP,
		rsClient:                settings.RSClient,
		propagatePrefixSID:      settings.PropagateSRv6PrefixSID,
		prepend:                 localASPrependFor(settings),
		addPath:                 peer.addPathFor(fam),
		asn4:                    peer.asn4(),
		extended:                nc.ExtendedMessage,
		groupUpdates:            settings.GroupUpdates,
		flowSpecRedirectNextHop: settings.FlowSpecRedirectNextHop,
	}
}

// heldRouteSkippedReason is the text of errHeldRouteSkipped, the failure of a
// bound adjOutExpected announcement that left one or more keys off the wire
// because the stored receipt was overtaken, absent, zero, or owed to recovery.
// Such an answer counts nothing in Announced, although other keys of the batch
// may have been written.
const heldRouteSkippedReason = "bound replay skipped: route receipt was overtaken, absent, or owed to recovery"

// announceTarget keeps a build's socket identity out of its byte-equivalence
// key: peers may share bytes, but a replacement session cannot inherit them.
type announceTarget struct {
	destinationOwner   uint64
	destinationSession uint64
	peer               *Peer
	session            *Session
	source             *Peer
	sourceGeneration   uint64
	sourceState        PeerState
	sender             plugin.Sender
	// exportGeneration stamps the write with the generation of the chain a caller
	// ran ahead of it (fwdItem.exportGeneration).
	exportGeneration uint64
	// scopeGeneration is Peer.scopeGeneration loaded BEFORE reading next-hop
	// scope or facts for this target (fwdItem.scopeGeneration).
	scopeGeneration uint64
	// checkExportGeneration requires sendBatchUpdatePreFiltered to recheck
	// exportGeneration under writeMu before emitting any wire bytes, returning
	// errExportGenerationChanged on mismatch so the stale rail re-decides
	// outside writeMu (D-5, AC-11).
	checkExportGeneration bool
	// forbidWithdrawals blocks every withdrawal in adjOutWrite.allow for an
	// unowned stale batch (Stale > 0, SentOwnerMessage == 0, InitialReplay == 0),
	// including non-opted peers that clear Stale before running full export policy.
	forbidWithdrawals bool
	// legacyOriginFallback marks a direct-rail target routed around an ordinary
	// owner solely because that owner lacked OriginIntake support.
	legacyOriginFallback bool
	// directOrigin marks a direct-rail write tracked in reactor directOriginTable,
	// so the reactor replays it on peer-up and bgp-rib skips it during peer-up replay.
	directOrigin bool
	// nextHopSelf records whether this target resolved its next hop from
	// next-hop self intent (explicit NextHopSelf or NextHopDefault selecting self).
	nextHopSelf bool
	// atOnce marks a withdrawal that does not join the peer's forward queue
	// (settlesReceipt, withPolicyWithdrawal).
	atOnce bool
	// givesBack marks a queued withdrawal of a refused route (fwdItem.givesBack).
	givesBack bool
	// offer is set where the write offers a recorded version again. The rail then says
	// there what became of it and settles nothing (withdrawRefusedBatch). Nil for a
	// command's own announcement.
	offer *offerOutcome
	// leftAlone accumulates the held keys the writer left off the wire across
	// synchronous writes back into writeDirectAnnounceNLRIBatch.
	leftAlone *keysLeftAlone
	// directOwner is the participant whose routes this target is sent, zero for a
	// batch directOriginTable does not track.
	directOwner plugin.SelectedOwner
	// builds holds what is recorded for each NLRI of the batch of directOwner, and
	// versions the ones recorded for the unit being written (recordAnnounced).
	builds   []*originBuildValue
	versions announcedVersions
	// withheld collects the routes the writer did not send although the write
	// answered nil (fwdItem.withheld), for the target being written. Nil where the
	// writer settles a denial itself.
	withheld *withheldRoutes
	// slots limits which slots the routes may take (fwdItem.slots).
	slots slotLimit
}

// announceTally is what the writes to every target of one command report back.
// Its address escapes with the targets, so it is one struct: one allocation for
// each command.
type announceTally struct {
	leftAlone keysLeftAlone
	withheld  withheldRoutes
}

// nlriUnitLen is how many NLRIs of one batch a single UPDATE carries toward one
// peer, and it is the ONE place `behavior { group-updates <bool> }` becomes
// framing. Every rail that sends a batch reads it here -- the announce, the
// withdraw and the LLGR readvertise -- so none of them can answer the leaf
// differently. Two rails answering one question separately is what let an
// operator-supplied LOCAL_PREF cross an AS boundary until 2026-08-01
// (buildBatchAnnounceUpdate, below), and the leaf had the same shape: the
// config-driven initial sync read it (peer_initial_sync.go) and the API rails
// did not, so `group-updates false` framed a config route one way and an
// API-announced route the other.
//
// A count below one still answers one, so the callers' framing loop runs once: a
// batch carrying no NLRI built and sent one attributes-only UPDATE before the
// loop existed, and that is not a behavior this framing decides.
func nlriUnitLen(count int, groupUpdates bool) int {
	if !groupUpdates {
		return 1
	}
	if count < 1 {
		return 1
	}
	return count
}

// announceBatchToPeers builds this batch and sends it to every peer given, which
// MUST agree on every announceFact: the facts are what the build reads, so one
// build serves all of them.
//
// facts.groupUpdates decides the FRAMING. A peer that groups updates receives one
// UPDATE carrying every NLRI of the batch; a peer whose `group-updates` leaf is
// false receives one UPDATE per NLRI. The builds are still shared across the
// peers of this set, because the leaf is a field of announceFacts and therefore
// of the group key: a peer that groups and a peer that does not cannot arrive
// here together.
//
// The two build buffers are taken once and reused by every unit. INVARIANT:
// sendUpdateWithSplit is synchronous -- it blocks until the bytes are written to
// TCP -- so a unit is on the wire before the next unit overwrites the buffer its
// *message.Update referenced. An asynchronous write would be a use-after-return
// here and in every caller that hands one build to several peers.
//
// Each peer's Adj-RIB-Out decides what it is actually sent. RFC 4271 Section
// 9.2: "A BGP speaker SHOULD NOT advertise a given feasible BGP route from its
// Adj-RIB-Out if it would produce an UPDATE message containing the same BGP
// route as was previously advertised." The final writer makes that decision
// after policy and normalization, under the same lock as ownership admission.
// All peers still share this build; only a writer that suppresses a subset
// materializes a filtered body.
//
// The count returned is ACCEPTANCES: one for each UPDATE written, and one for
// each peer that needed none because it already held the batch. The callers read
// only whether it is zero, and a zero would say "no peer carries this family",
// which is untrue of a peer that has the route already.
func (a *reactorAPIAdapter) announceBatchToPeers(ctx context.Context, targets []announceTarget, batch *bgptypes.NLRIBatch, facts announceFacts, attrs []attribute.Attribute, userASPath *attribute.ASPath) (int, error) {
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, facts.extended))

	attrHandle := getBuildBuf()
	nlriHandle := getBuildBuf()
	defer putBuildBuf(attrHandle)
	defer putBuildBuf(nlriHandle)

	sent := 0
	var lastErr error
	unitLen := nlriUnitLen(len(batch.NLRIs), facts.groupUpdates)

	for off := 0; ; off += unitLen {
		if err := ctx.Err(); err != nil {
			return sent, err
		}
		end := min(off+unitLen, len(batch.NLRIs))
		unit := *batch
		unit.NLRIs = batch.NLRIs[off:end]

		update, skippedPrepend, buildErr := a.buildBatchAnnounceOutcome(attrHandle.Buf, nlriHandle.Buf, unit, facts)
		if skippedPrepend {
			for i := range targets {
				targets[i].peer.recordRefusal(prependSkipped, len(unit.NLRIs), refusalDetail{})
			}
		}
		if update == nil {
			// Build rejected (already logged). Every unit carries the same
			// attributes and the same facts, so the refusal repeats: stop here
			// rather than send part of the batch, and report the builder's own
			// reason instead of a silent drop.
			// The peer can hold an older version of each route: it is withdrawn.
			newest := currentMsgID()
			answer := buildErr
			for i := range targets {
				targets[i].noteAnnounced(batch, batch.NLRIs[off:]) // Decided against.
				targets[i].peer.recordOriginFailure(buildErr, len(batch.NLRIs)-off)
				if err := a.withdrawRefusedBatch(ctx, targets[i], batch, batch.NLRIs[off:], newest, false); err != nil {
					answer = errors.Join(answer, err)
				}
			}
			return sent, retainAnnounceError(lastErr, answer)
		}

		for i := range targets {
			if err := ctx.Err(); err != nil {
				return sent, err
			}
			target := targets[i] // A copy, which takes the versions of this unit alone.
			newest := currentMsgID()
			target.versions = a.r.directOrigins.recordAnnounced(target, unit.NLRIs, off)
			err := target.sendBatchUpdate(ctx, update, maxMsgSize, facts.addPath, &unit)
			withheld := target.withheld.take()
			target.offer.note(withheld.anyCause()) // An offer is of one route.
			target.markUnanswered(&unit, &withheld)
			// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a
			// particular Adj-RIB-Out, the previously advertised route in that
			// Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE
			// message (see 9.2)." The command itself succeeded: policy answered it.
			if denied := withheld.routes(target.peer, &unit, withheldDenied); len(denied) > 0 {
				if withdrawErr := a.withdrawRefusedBatch(ctx, target, &unit, denied, newest, true); withdrawErr != nil {
					lastErr = retainAnnounceError(lastErr, withdrawErr)
				}
			}
			if err != nil {
				err = a.queueRetiredAnnounce(ctx, target, update, unit, facts, attrs, userASPath, err)
				if err != nil {
					ownNextHop := errors.Is(err, errNextHopPeerOwn)
					if !ownNextHop { // The writer counted that refusal itself.
						target.peer.recordOriginRefusal(err, len(unit.NLRIs), routeWriteFailed)
					}
					if !ownNextHop && !isRouteScopedSendError(err) {
						target.restoreUnsent(&a.r.directOrigins, unit.Family, &withheld, newest)
					}
					// The end of ctx replaces the writer's own reason in err, and the
					// writer has still named the routes that it refused.
					ended := ctx.Err() != nil && (withheld.has(withheldRefused) || withheld.has(withheldNextHop))
					if ownNextHop || ended || isRouteScopedSendError(err) {
						routes := withheld.refused(target.peer, &unit)
						if ownNextHop {
							routes = withheld.routes(target.peer, &unit, withheldNextHop)
						}
						if withdrawErr := a.withdrawRefusedBatch(ctx, target, &unit, routes, newest, false); withdrawErr != nil {
							err = errors.Join(err, withdrawErr)
						}
					}
					lastErr = retainAnnounceError(lastErr, err)
					continue
				}
			}
			sent++
		}

		if end >= len(batch.NLRIs) {
			break
		}
	}

	return sent, lastErr
}

// sendBatchUpdate carries explicit local or captured sent-owner authority all
// the way to the final writer; no post-send producer mutates adjOut. A
// sent-owner write also carries the request's SourcePolicyEpoch: the writer
// resolves the received owner from the exact receipt (its entry, or the
// released record of one an invalidation removed) and admits the
// announcement only when the reactor's own record of that owner agrees and
// the epoch is the live one of a source Peer that still exists
// (sentOwnerCurrent). Its withdrawal is never fenced.
// RFC 8212 Section 3 (sentOwnerCurrent).
func (target announceTarget) sendBatchUpdate(ctx context.Context, update *message.Update, maxSize int, addPath bool, batch *bgptypes.NLRIBatch) error {
	if err := target.settleBeforeBatch(ctx, batch); err != nil {
		return err
	}
	if target.queueExpectedBatch(batch) {
		// RFC 8212 Section 3 (sentOwnerCurrent): the queued item
		// carries the request's epoch to the same final writer.
		return target.queueBehindForwards(batch.SentOwnerMessage, batch.SourcePolicyEpoch, batch.Replay, batch.Reconcile, batch.AllowASSet, batch.ReplayFilters)(ctx, update, maxSize, addPath)
	}
	var owner fwdItem
	if err := target.initBatchOwner(ctx, &owner, batch); err != nil {
		return err
	}
	// Only a command has a caller who can change the next hop. A replay restates a
	// route the RIB holds, and the writer settles it alone.
	owner.settlesOwnNextHop = owner.authority == adjOutUnspecified && !batch.Replay.IsReplay()
	owner.withheld = target.withheld
	write := (*Session).writeUpdate
	if row := batch.Report.Row(target.peer.addrString); row != nil {
		write = countedWrite(row)
	}
	err := target.session.sendUpdateOwnedWithSplit(ctx, update, maxSize, addPath, batch.Replay, &owner, write)
	if !owner.settlesOwnNextHop {
		target.withheld.keepRefused() // The writer has settled the others.
	}
	if target.leftAlone != nil {
		target.leftAlone.add(&owner)
	}
	if err != nil {
		if isRouteScopedSendError(err) {
			target.noteAnnounced(batch, batch.NLRIs) // Decided against.
		}
		return err
	}
	target.noteAnnounced(batch, batch.NLRIs)
	if owner.settlesOwnNextHop && owner.ownNextHop {
		return errNextHopPeerOwn
	}
	return nil
}

// countedWrite is writeUpdate that adds to row what the writer accepted. It runs
// under writeMu, as writeUpdate does, so the difference is this write alone.
func countedWrite(row *bgptypes.PeerCommitResult) func(*Session, *message.Update) error {
	return func(s *Session, update *message.Update) error {
		before := s.updateSendTotals
		err := s.writeUpdate(update)
		after := s.updateSendTotals
		row.Wrote(int(after.updates-before.updates), //nolint:gosec // one write's own count
			int(after.announcedRoutes-before.announcedRoutes), //nolint:gosec // one write's own count
			int(after.withdrawnRoutes-before.withdrawnRoutes)) //nolint:gosec // one write's own count
		return err
	}
}

// initBatchOwner preserves the same local or captured receipt authority for
// ordinary and already-filtered batches. Policy completion does not change
// originated ownership or waive initial-replay admission.
func (target announceTarget) initBatchOwner(ctx context.Context, owner *fwdItem, batch *bgptypes.NLRIBatch) error {
	_, retirement := plugin.OriginRetirementFromContext(ctx)
	*owner = fwdItem{peer: target.peer, session: target.session, originated: true, allowASSet: batch.AllowASSet, nextHopSelf: target.nextHopSelf || batch.NextHop.IsSelf(), directOrigin: target.directOrigin, reconcile: batch.Reconcile, exportGeneration: target.exportGeneration, scopeGeneration: target.scopeGeneration, registryRetirement: retirement, legacyOriginFallback: target.legacyOriginFallback, forbidWithdrawals: target.forbidWithdrawals, destinationOwner: target.destinationOwner, destinationSession: target.destinationSession, slots: target.slots, endsParticipant: participantEndFrom(ctx)}
	// The AS boundary reads it for a received route, even when the originate gate
	// judges this batch again: that gate sees the attributes sent before.
	owner.judgedInput = announceExportInput(batch.PrePolicy)
	owner.refresh = refreshAllowance(batch.ReplayFilters)
	if batch.SentOwnerMessage != 0 {
		owner.authority = adjOutExpected
		owner.expectedMessage = batch.SentOwnerMessage
		// RFC 8212 Section 3 (sentOwnerCurrent): the request's
		// admission of a received route, judged by the final writer
		// against the exact receipt's owner. An initial
		// replay below sets its own.
		owner.sourcePolicyEpoch = batch.SourcePolicyEpoch
	}
	if batch.InitialReplay != 0 {
		owner.authority = adjOutInitial
		owner.sourcePolicyEpoch = 0 // A local replay carries none; a received one is set below.
		owner.initialUpdate = true
		owner.initialReplay = batch.InitialReplay
		owner.initialLocal = batch.InitialLocal
		if !batch.InitialLocal {
			if target.source == nil {
				return errAdjOutProvenance
			}
			owner.receivedPeer = target.source
			owner.receivedGeneration = target.sourceGeneration
			owner.sourcePolicyEpoch = batch.SourcePolicyEpoch
			owner.initialSourceState = target.sourceState
			owner.initialSourcePath = batch.InitialSourcePath
			owner.initialSourceAddPath = batch.InitialSourceAddPath
			// The entry this write installs names the received revision it
			// restates, so an election of that revision writes nothing.
			owner.sourceMessageID = batch.InitialSourceMessage
		}
	}
	if batch.Stale > 0 && owner.authority == adjOutUnspecified {
		owner.forbidWithdrawals = true
	}
	return nil
}

// sendBatchUpdatePreFiltered borrows the UPDATE and any already encoded body
// until return. removals owns already-judged source withdrawals which MUST be
// admitted before the first effective chunk under the same owner and fence.
// An active RIB owner may settle the wire withdrawal or replacement later.
// The caller MUST keep borrowed storage alive, and dispatchOverflow MUST own
// queued bytes before returning.
func (target announceTarget) sendBatchUpdatePreFiltered(ctx context.Context, update *message.Update, body []byte, maxSize int, addPath bool, batch *bgptypes.NLRIBatch, removals [][]byte) error {
	if err := target.settleBeforeBatch(ctx, batch); err != nil {
		return err
	}
	var owner fwdItem
	if err := target.initBatchOwner(ctx, &owner, batch); err != nil {
		return err
	}
	if owner.forbidWithdrawals {
		// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a
		// particular Adj-RIB-Out, the previously advertised route in that
		// Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE
		// message (see 9.2)." An unowned stale batch (SentOwnerMessage == 0)
		// cannot identify which locally originated revision holds the key,
		// so partial policy removals and explicit withdrawals in modified
		// bodies fail closed rather than withdrawing any held route.
		removals = nil
	} else if owner.authority == adjOutUnspecified {
		// An unowned non-stale policy removal cannot name a received source
		// or a RIB-selected local output and MUST spare both.
		owner.ownRouteWithdrawal = true
	}
	if !updateAnnounces(update) {
		owner.denyExpected() // What the stale rail withdraws, export policy or its encoding refused.
	}
	// RFC 4271 Section 9.1.3; RFC 8654 Section 4.
	if err := prepareOriginPolicyRemovals(&owner, removals, maxSize, addPath); err != nil {
		return err
	}
	var sendErr error
	if target.queueExpectedBatch(batch) {
		if target.checkExportGeneration && target.peer != nil {
			if owner.exportGeneration != target.peer.exportGeneration.Load() {
				return errExportGenerationChanged
			}
		}
		if batch.Replay.IsReplay() {
			owner.meta = map[string]any{metaKeyReplay: batch.Replay.MetaValue()}
			if batch.Reconcile {
				owner.meta[bgptypes.ReconcileMeta] = true
			}
		}
		sendErr = target.queueBatchBodyPreFiltered(ctx, update, body, maxSize, addPath, &owner)
	} else {
		if len(owner.policyRemovals) == 0 && !target.checkExportGeneration {
			sendErr = target.session.sendUpdateOwnedWithSplit(ctx, update, maxSize, addPath, batch.Replay, &owner, (*Session).writeUpdatePreFiltered)
		} else {
			write := func(session *Session, chunk *message.Update) error {
				// sendUpdateCounted holds writeMu and has checked the owner's fences.
				// Recheck exportGeneration BEFORE emitting any wire bytes or removals
				// so an obsolete stale-rail decision never reaches the wire (D-5, AC-11).
				if target.checkExportGeneration && target.peer != nil {
					if owner.exportGeneration != target.peer.exportGeneration.Load() {
						return errExportGenerationChanged
					}
				}
				// Claim the group even on a failed partial write: it MUST NOT be
				// offered again by the build-failure cleanup below.
				// RFC 4271 Section 9.1.3.
				if len(owner.policyRemovals) != 0 {
					err := session.writePolicyRemovals(&owner)
					owner.policyRemovals = nil
					if err != nil {
						return err
					}
				}
				return session.writeUpdatePreFiltered(chunk)
			}
			sendErr = target.session.sendUpdateOwnedWithSplit(ctx, update, maxSize, addPath, batch.Replay, &owner, write)
		}
	}
	if target.leftAlone != nil {
		target.leftAlone.add(&owner)
	}
	if sendErr == nil {
		return nil
	}
	if len(owner.policyRemovals) == 0 {
		return sendErr
	}
	if !isRouteScopedSendError(sendErr) {
		return sendErr
	}
	// The splitter can refuse an indivisible survivor before its first
	// callback writes or queues the accepted group. Retire those still-owned
	// source keys through the same sender and fences, retaining the failure.
	// RFC 4271 Section 9.1.3.
	if err := target.sendStalePolicyRemovals(ctx, removals, maxSize, addPath, batch); err != nil {
		return errors.Join(sendErr, err)
	}
	return sendErr
}

// sendStalePolicyRemovals sends only the accepted source retirements when the
// surviving body's normalization or encoding fails. Its last real withdrawal
// is the primary body; earlier bodies keep their order. No EOR is invented.
// The caller MUST keep removals alive through this synchronous send or queue
// transfer, and sendBatchUpdatePreFiltered MUST retain the existing owner fences.
// Failed encoding of that last withdrawal can retire the remaining prefix of
// the group: this recursion is bounded by policyRemovalBodiesMax (two bodies).
// An unowned stale batch (Stale > 0 with SentOwnerMessage == 0 and
// InitialReplay == 0) fails closed and returns nil without emitting withdrawals.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST
// be withdrawn from service by means of an UPDATE message (see 9.2)."
func (target announceTarget) sendStalePolicyRemovals(ctx context.Context, removals [][]byte, maxSize int, addPath bool, batch *bgptypes.NLRIBatch) error {
	if batch != nil && batch.Stale > 0 && batch.SentOwnerMessage == 0 && batch.InitialReplay == 0 {
		// RFC 4271 Section 9.1.3: an unowned stale batch cannot distinguish two
		// locally originated revisions under one prefix key, so fail closed.
		return nil
	}
	if len(removals) > policyRemovalBodiesMax {
		return errPolicyRemovalBodies
	}
	if len(removals) == 0 {
		return nil
	}
	last := len(removals) - 1
	body := removals[last]
	// RFC 4271 Section 4.3.
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return err
	}
	update := message.Update{WithdrawnRoutes: sections.Withdrawn(body),
		PathAttributes: sections.Attrs(body), NLRI: sections.NLRI(body)}
	// RFC 4271 Section 9.1.3.
	return target.sendBatchUpdatePreFiltered(ctx, &update, body, maxSize, addPath, batch, removals[:last])
}

// queueBatchBodyPreFiltered uses the existing rawBodies queue contract. A
// fitting encoded body is borrowed without another encoding. The splitter
// materializes synthesized withdrawals and oversized chunks only after queue
// admission; dispatchOverflow MUST own each borrow before scratch is reused.
func (target announceTarget) queueBatchBodyPreFiltered(ctx context.Context, update *message.Update, body []byte, maxSize int, addPath bool, owner *fwdItem) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key := fwdKeyForSettings(target.peer.settings)
	dispatch := func(payload []byte) error {
		item := *owner
		item.rawBodies = [][]byte{payload}
		if !target.peer.reactor.fwdPool.dispatchOverflow(key, &item) {
			return errForwardPoolStopped
		}
		// The queued first chunk now owns the entire preceding group. Later
		// effective chunks MUST NOT repeat it or share its release ownership.
		owner.policyRemovals = nil
		return nil
	}
	if body != nil && len(body)+message.HeaderLen <= maxSize {
		return dispatch(body)
	}

	packed := getReadBuf(maxSize > message.MaxMsgLen)
	defer returnReadBuffer(packed)
	if len(packed.Buf) < maxSize {
		return errBuildRejected
	}
	splitter := message.GetSplitter()
	defer message.PutSplitter(splitter)
	return splitter.Split(update, maxSize, func(family.Family) bool { return addPath }, func(chunk *message.Update) error {
		n := chunk.WriteTo(packed.Buf, 0, nil)
		return dispatch(packed.Buf[message.HeaderLen:n])
	})
}

// AnnounceNLRIBatch announces a batch of NLRIs with shared attributes.
// RFC 4271 Section 4.3: UPDATE Message Format.
// RFC 4760: MP_REACH_NLRI for non-IPv4-unicast families.
// RFC 8654: Respects peer's max message size (4096 or 65535).
//
// sender is who makes the announce: an attached process, or the operator. It
// is gated on `send [ update ]`: this rail originates routes, which
// is the permission an operator grants when they write that word.
func (a *reactorAPIAdapter) announceNLRIBatch(ctx context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, sender plugin.Sender, output *rpc.UpdateRouteOutput) error { //nolint:gocritic // hugeParam: the batch is this call's own copy, rewritten below (OriginAdmissionID, and the replay swap of NextHop and Wire); a pointer would hand the rewrite back to the caller.
	if batch.OriginAdmissionID == 0 {
		batch.OriginAdmissionID = plugin.OriginAdmissionID(ctx)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if batch.ReplayControl.Action != bgptypes.ReplayActionNone {
		return a.handleReplayControl(ctx, sel, &batch, sender, output)
	}
	if batch.InitialReplay != 0 && batch.SentOwnerMessage == 0 {
		return errAdjOutProvenance
	}
	// A refresh of a held received route leaves here for the forwarding
	// transformation of its source, the producer that judged its first send,
	// and never reaches the originate gate below (replaysForwardInput).
	if replaysForwardInput(&batch) {
		return a.replayForwardInput(ctx, sel, &batch, sender, output)
	}
	// A replay of a held announce-rail route is built over the export input
	// its first send recorded, so the gate below judges that input once
	// (replaysExportInput). The swap is made here, before anything reads the
	// block: the queued attributes, the next-hop resolution and every build.
	if _, _, err := replayInputMPNextHop(&batch); err != nil {
		return err
	}
	batch.NextHop = replayInputNextHop(&batch)
	batch.Wire = replayInputWire(&batch)
	inst := canonicalInstance(command.InstanceFromContext(ctx))
	a.r.mu.RLock()
	peers, permErr := a.getMatchingPeersSelInInstance(inst, sel, announceOrigin(sender), permissionRoutes{routes: len(batch.NLRIs)})
	if batch.DestinationOwner != 0 {
		peers = slices.DeleteFunc(peers, func(peer *Peer) bool { return peer.sourceOwner != batch.DestinationOwner })
	}
	var initialSource *Peer
	var initialGeneration uint64
	var initialState PeerState
	if batch.InitialReplay != 0 && !batch.InitialLocal && batch.InitialSourceOwner != 0 {
		for _, peer := range a.r.peerMapLocked(inst) {
			if peer.sourceOwner == batch.InitialSourceOwner && peer.addrString == batch.InitialSourcePeer {
				initialSource = peer
				initialGeneration = peer.forwardGeneration.Load()
				initialState = peer.State()
				break
			}
		}
	}
	a.r.mu.RUnlock()
	if permErr != nil {
		return permErr
	}
	if batch.InitialReplay != 0 && !batch.InitialLocal && initialSource == nil {
		return errAdjOutProvenance
	}
	if batch.InitialReplay != 0 && !batch.InitialLocal && batch.InitialSourceMessage == 0 {
		// A forwarded replay that names no received revision would install
		// an entry no election can recognize as the one it holds.
		return errAdjOutProvenance
	}
	if len(peers) == 0 {
		return route.ErrNoPeersMatch
	}
	// An announce that names no next hop can reach no peer: resolveNextHop
	// answers ErrNextHopUnset for every session, and a peer still coming up
	// would queue the route only to fail it at the drain. Refused here, before
	// any peer is tried, so the operator reads the cause instead of the
	// acceptedCount == 0 collapse into "no peers have family negotiated", and a
	// queued peer does not answer done for a route that can never be sent. A
	// maintenance receipt (SentOwnerMessage) names an advertisement already
	// made and keeps its own rail.
	if batch.SentOwnerMessage == 0 && batch.Family.NeedsNextHop() && !namesNextHop(batch.NextHop) {
		refusal := announceNextHopMissing(batch.Family)
		detail := refusalDetail{fix: refusal.Fix()}
		for _, peer := range peers {
			peer.recordRefusal(routeNextHopFailed, len(batch.NLRIs), detail)
		}
		return refusal
	}

	// Build attributes for RIB route (used for queueing non-established peers)
	// Prefer Wire (forwarding) over Attrs (builder) when available
	var attrs []attribute.Attribute
	// The caller's AS_PATH is kept as the whole attribute, every segment intact.
	// It used to be flattened to Segments[0].ASNs, which the queue path then
	// re-encoded as ONE AS_SEQUENCE: an AS_SET (RFC 4271 Section 5.1.2, produced by
	// aggregation) silently became a sequence, and any segment after the first was
	// dropped. The established path copies the block verbatim, so the same route
	// carried a different AS_PATH depending only on whether the destination peer
	// had finished its initial sync -- and a flattened AS_SET misstates path length
	// for best-path selection (Section 9.1.2.2) and loop detection.
	var userASPath *attribute.ASPath

	switch {
	case batch.Wire != nil:
		// Parse attributes from wire format
		var err error
		attrs, err = batch.Wire.All()
		if err != nil {
			for _, peer := range peers {
				peer.recordOriginFailure(err, len(batch.NLRIs))
			}
			return fmt.Errorf("failed to parse batch attributes: %w", err)
		}
		// Extract AS_PATH if present
		if asPathAttr, err := batch.Wire.Get(attribute.AttrASPath); err == nil {
			if asp, ok := asPathAttr.(*attribute.ASPath); ok && len(asp.Segments) > 0 {
				userASPath = asp
			}
		}
	case batch.Attrs != nil:
		// Use Builder for new routes. ToASPath preserves multi-segment paths
		// (including bridge-originated AS_SET segments) as well as flat sequences.
		attrs = batch.Attrs.ToAttributes()
		if asp := batch.Attrs.ToASPath(); asp != nil && len(asp.Segments) > 0 {
			userASPath = asp
		}
	default: // no attributes provided — use defaults
		attrs = append(attrs, attribute.OriginIGP)
	}

	rails, intakeErr := a.offerOriginBatch(ctx, &batch, sender, peers, rpc.OriginIntakeAnnounce, output)
	if intakeErr != nil {
		return intakeErr
	}
	directOwner, trackDirect := directOriginOwner(ctx, &batch, sender)
	var directErr error
	if len(rails.direct) != 0 {
		var directBuilds []*originBuildValue
		if trackDirect {
			directBuilds = captureDirectOriginBuilds(&batch)
		}
		directErr = a.writeDirectAnnounceNLRIBatchWithFallback(ctx, rails.direct, &batch, sender, attrs, userASPath, initialSource, initialGeneration, initialState, output, directOwner, directBuilds, rails.legacyFallback, directResend{})
	}
	if len(rails.pathDirect) == 0 {
		return directErr
	}
	pathErr := a.writePathIDAnnounce(ctx, rails, &batch, sender, attrs, userASPath, initialSource, initialGeneration, initialState, output, directOwner, trackDirect)
	if directErr == nil {
		return pathErr
	}
	if pathErr == nil {
		return directErr
	}
	return errors.Join(directErr, pathErr)
}

func (a *reactorAPIAdapter) writeDirectAnnounceNLRIBatch(
	ctx context.Context,
	peers []*Peer,
	batch *bgptypes.NLRIBatch,
	sender plugin.Sender,
	attrs []attribute.Attribute,
	userASPath *attribute.ASPath,
	initialState PeerState,
	output *rpc.UpdateRouteOutput,
) error {
	return a.writeDirectAnnounceNLRIBatchWithFallback(ctx, peers, batch, sender, attrs, userASPath, nil, 0, initialState, output, plugin.SelectedOwner{}, nil, nil, directResend{})
}

func (a *reactorAPIAdapter) writeDirectAnnounceNLRIBatchWithFallback(
	ctx context.Context,
	peers []*Peer,
	batch *bgptypes.NLRIBatch,
	sender plugin.Sender,
	attrs []attribute.Attribute,
	userASPath *attribute.ASPath,
	initialSource *Peer,
	initialGeneration uint64,
	initialState PeerState,
	output *rpc.UpdateRouteOutput,
	directOwner plugin.SelectedOwner,
	directBuilds []*originBuildValue,
	legacyFallback map[*Peer]struct{},
	rail directResend,
) error {
	directOrigin := rail.outcome != nil
	var lastErr error
	// acceptedCount is what went out: one for each peer whose operations were
	// queued, and one for each UPDATE written to an established peer. A peer
	// carrying `group-updates false` contributes one per NLRI, because that is
	// how many messages the batch becomes for it. Only the zero test at the end
	// reads it.
	var acceptedCount int
	var tally announceTally
	queuedEVPNChecked := false

	// Group-aware path: when update groups are enabled, collect established
	// peers whose announceFacts are equal and build the UPDATE once per group.
	// Falls back to per-peer when disabled or when peers differ.
	type announceBuildGroup struct {
		facts   announceFacts
		targets []announceTarget
	}

	groupsEnabled := a.r.updateGroups != nil && a.r.updateGroups.Enabled()
	var buildGroups map[announceFacts]*announceBuildGroup

	if groupsEnabled {
		buildGroups = make(map[announceFacts]*announceBuildGroup)
	}

	for i := range peers {
		if err := ctx.Err(); err != nil {
			return err
		}
		peer := peers[i]
		// Guarded: this batch-announce path runs on an API/plugin goroutine and may read a
		// dynamic peer still resolving its ASN (sibling PeerAS read at :886 is guarded too).
		isIBGP := peer.IsIBGP()

		queued := peer.shouldQueue() && !pastQueueFrom(ctx)
		if owner, _ := sender.Destination(); owner != 0 {
			queued = false
		}
		if batch.SentOwnerMessage != 0 {
			// A maintenance receipt names an existing session advertisement;
			// it MUST NOT enter the local origination queue for a later session.
			if peer.currentSession() == nil {
				if batch.InitialReplay != 0 {
					return errAdjOutSession
				}
				acceptedCount++
				continue
			}
			queued = false
		}
		_, isLegacyFallback := legacyFallback[peer]
		// peerBatch is what this peer is sent directly: the whole batch, which a
		// queue whose gate opened before it was queued refused whole, or the
		// stale readvertisement rewrite below, which no update group shares.
		peerBatch := *batch
		partial := false
		if queued {
			if !queuedEVPNChecked && batch.Wire == nil &&
				batch.Family == (family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}) {
				if err := validateQueuedEVPNOrigin(batch, attrs); err != nil {
					rail.outcome.note(withheldRefused)
					return err
				}
				queuedEVPNChecked = true
			}
			// Session not established or queue draining: queue to preserve order.
			_, queueErr := a.queueAnnounceForPeerWithFallback(ctx, peer, batch, attrs, userASPath, isIBGP, isLegacyFallback, directOrigin || hasDirectOriginBuild(directBuilds),
				queuedOrigins{table: &a.r.directOrigins, owner: directOwner, builds: directBuilds, slots: rail.slots})
			if err := ctx.Err(); err != nil {
				return err
			}
			if queueErr == nil {
				acceptedCount++ // Queued counts as accepted
				rail.outcome.wait()
				continue
			}
			if !errors.Is(queueErr, errQueueGateOpen) {
				rail.outcome.note(withheldRefused)
				lastErr = retainAnnounceError(lastErr, queueErr)
				continue
			}
			// The initial sync drained the queue and opened the gate after
			// shouldQueue answered: nothing drains an operation appended now.
			// The queue took none of the batch (Peer.queueAnnounceBatch reads
			// the gate once for the whole command), so the whole batch goes out
			// directly, never split between the queue and the direct write.
		}
		target := announceTarget{peer: peer, source: initialSource, sourceGeneration: initialGeneration, sourceState: initialState, sender: sender, legacyOriginFallback: isLegacyFallback, directOrigin: directOrigin || hasDirectOriginBuild(directBuilds), leftAlone: &tally.leftAlone, directOwner: directOwner, builds: directBuilds, withheld: &tally.withheld, slots: rail.slots, offer: rail.outcome}
		target.session = peer.currentSession()
		if err := destinationCurrent(peer, target.session, sender); err != nil {
			return err
		}
		target.destinationOwner, target.destinationSession = sender.Destination()
		target.scopeGeneration = peer.scopeGeneration.Load()
		// Resolve next-hop per peer using RouteNextHop policy. A family that
		// names no forwarding hop is not asked for one: RFC 8955 Section 4 sets
		// the FlowSpec next-hop length to zero, so there is nothing to resolve
		// and a failure to resolve it is not a reason to skip the peer
		// (family.Family.NeedsNextHop). A replay carrying a recorded raw MP
		// next-hop field restates those exact octets into MP_REACH_NLRI before
		// export policy runs, so the command's display address is not resolved.
		var nextHop netip.Addr
		if _, hasRawMP, _ := replayInputMPNextHop(&peerBatch); !hasRawMP {
			var nhErr error
			nextHop, target.nextHopSelf, nhErr = peer.resolveNextHopIntent(target.session, peerBatch.NextHop, peerBatch.Family)
			if nhErr != nil && peerBatch.Family.NeedsNextHop() {
				peer.recordRefusal(routeNextHopFailed, len(peerBatch.NLRIs), refusalDetail{fix: staticNextHopFix})
				routesLogger().Debug("next-hop resolution failed", "peer", peer.Settings().Address, "error", nhErr)
				if err := a.withdrawRefusedBatch(ctx, target, &peerBatch, peerBatch.NLRIs, currentMsgID(), false); err != nil {
					nhErr = errors.Join(nhErr, err)
				}
				lastErr = retainAnnounceError(lastErr, nhErr)
				continue
			}
		}
		// Check family negotiation
		nc := peer.negotiated.Load()
		if nc == nil || !nc.Has(peerBatch.Family) {
			continue // Skip peer that doesn't support this family
		}

		// LLGR stale readvertise (RFC 9494): a peer whose export chain holds a
		// readvertise-opted plugin filter (staleRailToward) takes the stale rail,
		// which runs those filters, and the whole chain ahead of them for a route
		// older than the peer's current policy or a pending denial restoration W
		// (staleChainForBatch). The route is kept and marked for a peer with LLGR and
		// withdrawn from one without, unless that peer is internal and carries
		// `advertise-llgr-stale enable`: it is sent the depreferenced route.
		// When the destination holds no opted-in stale rail, full export policy
		// still runs once over the recorded original pre-policy input (AC-5).
		// Rare (GR-expiry) path; the common Stale==0 path is untouched.
		if peerBatch.Stale > 0 {
			if peerBatch.SentOwnerMessage == 0 && peerBatch.InitialReplay == 0 {
				// RFC 4271 Section 9.1.3: an unowned stale batch cannot
				// identify which local revision holds a key, so block every
				// withdrawal even if a non-opted peer clears Stale below.
				target.forbidWithdrawals = true
			}
			if a.staleRailToward(peer) {
				sent, failErr := a.sendStaleReadvertise(ctx, target, &peerBatch, nextHop, isIBGP, nc)
				acceptedCount += sent
				switch {
				case failErr != nil:
					// The readvertise could not be carried out: a filter crashed,
					// or its modifications could not be built. Either way the peer
					// decided nothing and the family IS negotiated, so
					// ErrNoPeersAcceptedFamily would state a cause that is untrue
					// (ai/rules/cli.md) and would be downgraded to a warning on
					// that basis. failErr names which one it was.
					lastErr = retainAnnounceError(lastErr, failErr)
				case sent == 0:
					lastErr = retainAnnounceError(lastErr, route.ErrNoPeersAcceptedFamily)
				}
				continue
			}
			if peerBatch.PrePolicy.Rail == wireu.PrePolicyRailForward && peerBatch.InitialReplay == 0 {
				sent, failErr := a.sendStaleForwardWithoutOptedRail(ctx, target, &peerBatch, nextHop, isIBGP, nc)
				acceptedCount += sent
				switch {
				case failErr != nil:
					lastErr = retainAnnounceError(lastErr, failErr)
				case sent == 0:
					lastErr = retainAnnounceError(lastErr, route.ErrNoPeersAcceptedFamily)
				}
				continue
			}
			if peerBatch.PrePolicy.Rail == wireu.PrePolicyRailAnnounce {
				// No opted-in stale rail on this destination: run the ordinary
				// full export path once over the recorded pre-policy input.
				// RFC 2918 Section 4.
				peerBatch.Stale = 0
				_, hasRawMP, rawMPErr := replayInputMPNextHop(&peerBatch)
				if rawMPErr != nil {
					lastErr = retainAnnounceError(lastErr, rawMPErr)
					continue
				}
				peerBatch.NextHop = replayInputNextHop(&peerBatch)
				peerBatch.Wire = replayInputWire(&peerBatch)
				if !hasRawMP {
					nh, self, nhErr := peer.resolveNextHopIntent(target.session, peerBatch.NextHop, peerBatch.Family)
					if nhErr != nil && peerBatch.Family.NeedsNextHop() {
						peer.recordRefusal(routeNextHopFailed, len(peerBatch.NLRIs), refusalDetail{fix: staticNextHopFix})
						if err := a.withdrawRefusedBatch(ctx, target, &peerBatch, peerBatch.NLRIs, currentMsgID(), false); err != nil {
							nhErr = errors.Join(nhErr, err)
						}
						lastErr = retainAnnounceError(lastErr, nhErr)
						continue
					}
					nextHop = nh
					target.nextHopSelf = self
				}
				partial = true
			}
		}

		facts := announceFactsFor(peer, peerBatch.Family, nextHop, isIBGP, nc)

		if groupsEnabled && !partial {
			// Collect peer into build group for deferred batch build.
			bg, ok := buildGroups[facts]
			if !ok {
				bg = &announceBuildGroup{facts: facts}
				buildGroups[facts] = bg
			}
			bg.targets = append(bg.targets, target)
		} else {
			// A single stack slot keeps the per-peer path allocation-free
			// while binding resolution and delivery to the same session.
			targets := [1]announceTarget{target}
			n, sendErr := a.announceBatchToPeers(ctx, targets[:], &peerBatch, facts, attrs, userASPath)
			acceptedCount += n
			if sendErr != nil {
				lastErr = retainAnnounceError(lastErr, sendErr)
			}
		}
	}

	// Build once per group, send to all members. The build buffers, the framing
	// and the send invariant are announceBatchToPeers's, so a group of peers and
	// a single peer cannot be framed differently.
	for _, bg := range buildGroups {
		n, sendErr := a.announceBatchToPeers(ctx, bg.targets, batch, bg.facts, attrs, userASPath)
		acceptedCount += n
		if sendErr != nil {
			lastErr = retainAnnounceError(lastErr, sendErr)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Return warning-level error if no peers accepted (all skipped due to family).
	//
	// A rejected build or unusable final next hop must not be downgraded here.
	// ErrNoPeersAcceptedFamily means "every matching peer was SKIPPED because it
	// does not carry this family", and DispatchNLRIGroups turns it into a warning
	// on that basis. For a batch that could not be encoded the family WAS
	// negotiated, so that cause is untrue (ai/rules/cli.md: leg 3 must
	// be TRUE) and the warning downgrade would hide a route that never went out.
	//
	// Deliberately narrow: every OTHER lastErr keeps the previous behavior. Widening
	// it to `lastErr != nil` also promoted long-standing soft cases -- a send error
	// against a peer that was still coming up -- into hard failures, which turned 19
	// functional tests red. That is a real question about how send errors should be
	// reported, but it is a separate one from this guard.
	if batch.InitialReplay != 0 && lastErr != nil {
		return lastErr
	}
	if acceptedCount == 0 {
		// Every cause named here is a failure of THIS speaker, and collapsing
		// one into "no peer carries the family" replaces a true cause with a
		// false one that the caller then downgrades to a warning.
		// errStaleReadvertiseWithheld is the shared wrapper over the LLGR rail's
		// two, so one test covers both and a third would ride in free.
		// ErrNextHopUnset reaches here only on the SentOwnerMessage rail, which
		// the refusal before the peer loop leaves alone, and it answers the
		// same operator error.
		if errors.Is(lastErr, ErrNextHopUnset) {
			return announceNextHopMissing(batch.Family)
		}
		if isHardAnnounceError(lastErr) {
			return lastErr
		}
		return route.ErrNoPeersAcceptedFamily
	}
	if lastErr == nil {
		// Another refusal in the same command outranks a route left alone: it ends
		// the refresh, while this one only keeps it.
		lastErr = tally.leftAlone.err()
	}
	if lastErr == nil {
		output.Announced = uint32(len(batch.NLRIs))
	} //nolint:gosec // bounded parsed native batch
	return lastErr
}

// retainAnnounceError keeps a refused operation visible when a later peer is
// merely not ready. A later hard refusal can replace an earlier one, preserving
// the existing last-error behavior within each error class.
func retainAnnounceError(earlier, later error) error {
	if isHardAnnounceError(earlier) {
		if !isHardAnnounceError(later) {
			return earlier
		}
	}
	return later
}

// isHardAnnounceError names the failures that MUST NOT become a warning about
// family negotiation. Aggregation and the final answer MUST use this same set;
// an ordinary not-ready connection keeps its existing soft handling. A stale
// route Ze could not build or send (staleUnitRefused) is one of them: the peer
// did negotiate the family. So is a held route left alone, or one whose
// provenance is malformed.
func isHardAnnounceError(err error) bool {
	if staleUnitRefused(err) {
		return true
	}
	if leftAlone(err) {
		return true
	}
	if errors.Is(err, errRelayOriginalSource) {
		return true
	}
	switch {
	case errors.Is(err, ErrNextHopUnset),
		errors.Is(err, errAnnounceTooLarge),
		errors.Is(err, ErrOpQueueFull),
		errors.Is(err, errQueueGateOpen),
		errors.Is(err, errAnnounceQueueBoundary),
		errors.Is(err, errAnnounceNextHopUnencodable),
		errors.Is(err, message.ErrUnicastNextHopUnusable),
		errors.Is(err, message.ErrNLRITooLarge),
		errors.Is(err, message.ErrAttributesTooLarge),
		errors.Is(err, message.ErrMPOverheadTooLarge),
		errors.Is(err, errBuildRejected),
		errors.Is(err, ErrNextHopIncompatible),
		errors.Is(err, ErrNextHopSelfNoLocal),
		errors.Is(err, ErrNextHopLinkLocalOnly),
		errors.Is(err, errNextHopPeerOwn),
		errors.Is(err, errWithdrawTooLarge),
		errors.Is(err, errStaleReadvertiseWithheld),
		errors.Is(err, message.ErrEVPNOrigination):
		return true
	}
	return false
}

// withdrawFactsFor reads one peer's answer to every fact that decides the bytes
// it receives from a withdraw. It is the only construction on this rail, so a new
// field is populated in one place and reaches the send and the group key together.
//
// The answer is an announceFacts, and it used to be a withdrawFacts of its own
// carrying three fields. The two types were correct while a withdrawal was a bare
// MP_UNREACH_NLRI, because nothing but the framing could tell two peers apart.
// Now that a withdrawal carries the attributes the caller named
// (buildBatchWithdrawUpdate), every per-peer decision that shapes an announce's
// attribute block shapes a withdrawal's too, and a second fact set beside
// announceFacts would be a second place to forget one -- which is exactly the
// defect announceFacts exists to make unreachable.
//
// The attribute-shaping fields stay ZERO for a UNICAST withdrawal. That
// withdrawal carries no path attributes whatever the peer answers
// (buildBatchWithdrawUpdate), so no per-peer decision reaches its bytes and none
// belongs in the key: leaving them zero keeps two peers that differ only in them
// on ONE build, exactly as this rail grouped them before it carried attributes at
// all (ai/rules/performance.md).
//
// nextHop is the caller's own, not a resolved one. A withdrawal makes nothing
// reachable, so `next-hop self` has nothing to name and an unset next hop is not
// a reason to skip the peer the way an announce's is (Peer.resolveNextHop returns
// ErrNextHopUnset and AnnounceNLRIBatch skips on it). Reading it from the batch
// rather than from the peer also keeps it out of the per-peer partition.
func withdrawFactsFor(peer *Peer, batch *bgptypes.NLRIBatch, isIBGP bool, nc *NegotiatedCapabilities) announceFacts {
	settings := peer.Settings()
	facts := announceFacts{
		addPath:      peer.addPathFor(batch.Family),
		extended:     nc.ExtendedMessage,
		groupUpdates: settings.GroupUpdates,
	}
	if batch.Family.SAFI == family.SAFIUnicast {
		return facts
	}
	if batch.NextHop.Policy == bgptypes.NextHopExplicit {
		facts.nextHop = batch.NextHop.Addr
	}
	facts.isIBGP = isIBGP
	facts.rsClient = settings.RSClient
	facts.propagatePrefixSID = settings.PropagateSRv6PrefixSID
	facts.flowSpecRedirectNextHop = settings.FlowSpecRedirectNextHop
	facts.prepend = localASPrependFor(settings)
	facts.asn4 = peer.asn4()
	return facts
}

// withdrawBatchFromPeers builds this batch's withdrawal and sends it to every
// peer given, which MUST agree on every fact withdrawFactsFor reads. It is the
// withdraw rail's twin of announceBatchToPeers: same pooled buffer pair, same
// framing through nlriUnitLen, same synchronous-send invariant, and the same
// DELIVERIES count.
//
// The withdrawal is what takes a route back OUT of each peer's Adj-RIB-Out, so
// an announce of the same route afterwards is sent again rather than suppressed.
// It is not itself suppressed by that table. The Adj-RIB-Out is this speaker's
// model of what the peer holds, and a withdraw command is the operator saying
// the peer must not hold it: refusing to send one because the model already says
// so would put the model's word above the operator's, and RFC 4271 Section 9.1.2
// has the receiver ignore a withdrawal for a route it does not have.
//
// ONE condition withholds a withdrawal, and it is about the connection rather
// than about the route. RFC 4271 Section 4.3: a withdrawn route "is identified
// by its destination (expressed as an IP prefix), which unambiguously identifies
// the route in the context of the BGP speaker - BGP speaker connection to which
// it has been previously advertised." A connection that has advertised nothing
// has no route for any withdrawal to name, so nothing is written to it and the
// peers it happened to are ANSWERED (route.ErrWithdrawWithheld). The third
// return is those peers, by address, in the order they were met.
func (a *reactorAPIAdapter) withdrawBatchFromPeers(ctx context.Context, peers []*Peer, batch *bgptypes.NLRIBatch, facts announceFacts, sender plugin.Sender) (int, []string, error) {
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, facts.extended))

	attrHandle := getBuildBuf()
	nlriHandle := getBuildBuf()
	defer putBuildBuf(attrHandle)
	defer putBuildBuf(nlriHandle)

	// The guard is asked ONCE for each peer, above the unit loop, because it is
	// a property of the connection rather than of the framing. A peer counts as
	// SERVED: the command did what it asked for, and no route was named to it.
	// An accepted original is always written directly once the gate is open
	// (originBatchEligible admits no maintenance receipt), so its withdrawal
	// takes the same rail: behind the forwards it would reach the wire after a
	// replacement announced later and withdraw that replacement.
	accepted := batch.OriginAdmissionID != 0
	writable, unarmed := splitOnAdvertised(peers, accepted)
	if batch.SentOwnerMessage != 0 {
		writable, unarmed = peers, nil
	}
	withheld := make([]string, 0, len(unarmed))
	var lastErr error

	// A withheld withdrawal writes NOTHING to the peer, whatever its family: the
	// routes are what the withdrawal carries, and RFC 4271 Section 4.3 leaves this
	// connection no route to name. The peer is still answered, through the
	// returned addresses (route.ErrWithdrawWithheld), the log line and the counter.
	for _, peer := range unarmed {
		if err := ctx.Err(); err != nil {
			return 0, withheld, err
		}
		peer.adjOut.recordWithheld(len(batch.NLRIs))
		logWithdrawWithheld(peer, batch)
		withheld = append(withheld, peer.Settings().Address.String())
		batch.Report.Row(peer.addrString).NotOwed(len(batch.NLRIs))
	}

	sent := len(unarmed)
	unitLen := nlriUnitLen(len(batch.NLRIs), facts.groupUpdates)

	for off := 0; ; {
		if err := ctx.Err(); err != nil {
			return sent, withheld, err
		}
		unit := *batch
		unit.NLRIs = batch.NLRIs[off:min(off+unitLen, len(batch.NLRIs))]

		update := a.buildWithdrawRun(attrHandle.Buf, nlriHandle.Buf, &unit, facts)
		if update == nil {
			// Build rejected (already logged): the first withdrawal left does
			// not fit the buffers even alone. Stop here, and charge the peers
			// for every withdrawal that was not sent.
			for _, peer := range writable {
				peer.recordOriginFailure(errWithdrawTooLarge, len(batch.NLRIs)-off)
				batch.Report.Row(peer.addrString).LoseWithdrawals(batch.NLRIs[off:], bgptypes.CommitReasonWithdrawRefused)
			}
			return sent, withheld, errWithdrawTooLarge
		}
		// The build kept the withdrawals that fit, so the next unit starts
		// after them. It keeps at least one, so the loop ends.
		off += len(unit.NLRIs)

		for _, peer := range writable {
			if err := ctx.Err(); err != nil {
				return sent, withheld, err
			}
			target := announceTarget{peer: peer, session: peer.currentSession()}
			if err := destinationCurrent(peer, target.session, sender); err != nil {
				return sent, withheld, err
			}
			target.destinationOwner, target.destinationSession = sender.Destination()
			row := batch.Report.Row(peer.addrString)
			before := row.Written()
			var sendErr error
			behind := false
			if !accepted {
				// RFC 8212 Section 3: the peer loses a denied route at once. In the
				// queue, the withdrawal of a rejecting export policy would also follow
				// the replay of a policy that accepts again.
				target.atOnce = policyWithdrawalFrom(ctx) || target.settlesReceipt(batch, true)
				behind = target.queueExpectedWrite()
			}
			if behind {
				sendErr = target.queueBehindForwards(batch.SentOwnerMessage, batch.SourcePolicyEpoch, batch.Replay, batch.Reconcile, false, nil)(ctx, update, maxMsgSize, facts.addPath)
			} else {
				sendErr = target.sendBatchUpdate(ctx, update, maxMsgSize, facts.addPath, batch)
			}
			if err := sendErr; err != nil {
				peer.recordOriginRefusal(err, len(unit.NLRIs), routeWriteFailed)
				lastErr = err
				// The writer counts a message it buffered, and the flush after it
				// can fail. A route that did leave is safe to withdraw again, so
				// the whole unit is lost and none of it is counted as sent.
				row.Unwrite(before)
				row.LoseWithdrawals(unit.NLRIs, bgptypes.CommitReasonSendFailed)
				continue
			}
			sent++
			if behind {
				row.Wait(len(unit.NLRIs), bgptypes.CommitReasonForwardsPending)
				continue
			}
			row.Sent(len(unit.NLRIs), row.Written().Withdrawn-before.Withdrawn)
		}

		if off >= len(batch.NLRIs) {
			break
		}
	}
	return sent, withheld, lastErr
}

// errForwardPoolStopped reports that an UPDATE bound for a destination's forward
// queue was not queued, because the pool is shutting down.
var errForwardPoolStopped = errors.New("forward pool stopped: update not queued")

// queueBehindForwards returns the send for an announce-rail UPDATE that must take
// its place in the destination's forward queue (Peer.withdrawBehindForwards). It
// has the shape of a split send (context, update, maximum size, ADD-PATH), so
// the caller uses it where it would otherwise call Session.sendUpdateWithSplit.
//
// Each chunk the split emits becomes one overflow item, in order. The chunk
// aliases the splitter's buffer and the caller's build buffers, and
// dispatchOverflow copies it before it returns (ownOverflowBodies), so the next
// chunk may reuse them. The item is live (initialUpdate false), so the replay
// fence holds it behind the changes queued before it, and originated, so the
// worker runs the export chain the direct write would have run.
//
// The write happens later on the worker, which logs a failure: a nil answer
// means queued, as a forwarded UPDATE's does. filters is the state of the refresh that
// offers the routes, nil for none: the worker asks the filters, so the item carries it.
func (target announceTarget) queueBehindForwards(expectedMessage, sourcePolicyEpoch uint64, replay bgptypes.ReplayKind, reconcile, allowASSet bool, filters *bgptypes.ReplayFilters) func(context.Context, *message.Update, int, bool) error {
	return func(ctx context.Context, update *message.Update, maxMsgSize int, addPath bool) error {
		_, retirement := plugin.OriginRetirementFromContext(ctx)
		key := fwdKeyForSettings(target.peer.settings)
		s := message.GetSplitter()
		defer message.PutSplitter(s)
		return s.Split(update, maxMsgSize, func(family.Family) bool { return addPath }, func(chunk *message.Update) error {
			item := fwdItem{updates: []*message.Update{chunk}, peer: target.peer, session: target.session, originated: true, allowASSet: allowASSet, nextHopSelf: target.nextHopSelf, scopeGeneration: target.scopeGeneration, reconcile: reconcile, registryRetirement: retirement, destinationOwner: target.destinationOwner, destinationSession: target.destinationSession}
			item.refresh = refreshAllowance(filters)
			item.givesBack = target.givesBack && !retirement
			item.endsParticipant = participantEndFrom(ctx)
			if expectedMessage != 0 {
				item.authority = adjOutExpected
				item.expectedMessage = expectedMessage
				item.sourcePolicyEpoch = sourcePolicyEpoch
			}
			if replay.IsReplay() {
				item.meta = map[string]any{metaKeyReplay: replay.MetaValue()}
				if reconcile {
					item.meta[bgptypes.ReconcileMeta] = true
				}
			}
			if !target.peer.reactor.fwdPool.dispatchOverflow(key, &item) {
				return errForwardPoolStopped
			}
			return nil
		})
	}
}

// splitOnAdvertised partitions a fan-out into the peers a withdrawal MAY be
// written to and the peers it is withheld from.
//
// RFC 4271 Section 4.3 scopes "previously advertised" to one connection, so the
// question is asked once for each peer rather than once for each unit the batch
// is framed into. The caller's own slice is answered untouched while every peer
// is armed, which is the ordinary case and the one that must not allocate
// (ai/rules/performance.md).
//
// A peer whose withdrawal joins its forward queue (withdrawBehindForwards) is
// writable whatever it has been sent: the question belongs to the moment of the
// write, and the items queued ahead of the withdrawal, a held forward or a
// replayed announce, can advertise the route before it. direct says the
// withdrawal is written now whatever the forward queue holds (an accepted
// original's, withdrawBatchFromPeers), so only what this connection has
// already been sent arms the peer.
func splitOnAdvertised(peers []*Peer, direct bool) (writable, unarmed []*Peer) {
	for i, peer := range peers {
		if peerWithdrawArmed(peer, direct) {
			if unarmed != nil {
				writable = append(writable, peer)
			}
			continue
		}
		if unarmed == nil {
			writable = append(make([]*Peer, 0, len(peers)), peers[:i]...)
		}
		unarmed = append(unarmed, peer)
	}
	if unarmed == nil {
		return peers, nil
	}
	return writable, unarmed
}

// peerWithdrawArmed answers splitOnAdvertised's question for one peer.
func peerWithdrawArmed(peer *Peer, direct bool) bool {
	if peer.hasAdvertised() {
		return true
	}
	if direct {
		return false
	}
	return peer.withdrawBehindForwards()
}

// logWithdrawWithheld says which routes a peer was not withdrawn from, and why.
//
// A withdrawal withheld because the connection advertised nothing and one
// dropped because the send failed are different outcomes, and an operator
// reading a peer that received no UPDATE must be able to tell them apart
// (ai/rules/principles.md). The counter beside it is adjRIBOut.withheldCount.
func logWithdrawWithheld(peer *Peer, unit *bgptypes.NLRIBatch) {
	routesLogger().Info("withdrawal withheld: this session has advertised no route to the peer",
		"peer", peer.Settings().Address,
		"family", unit.Family,
		"routes", len(unit.NLRIs),
		"rfc", "RFC 4271 Section 4.3")
}

// logWithdrawHeldForRIB says which direct withdrawal was held back because the
// RIB's selected route owns the slot on this peer (spec item 15). Kept distinct
// from logWithdrawWithheld and adjRIBOut.withheldCount.
func logWithdrawHeldForRIB(peer *Peer, fam family.Family, item nlri.NLRI) {
	prefix := unknownLabel
	if item != nil {
		prefix = item.String()
	}
	routesLogger().Info("direct withdrawal held back: the RIB's selected route holds this prefix on the peer",
		"peer", peer.Settings().Address,
		"family", fam,
		"prefix", prefix)
}

// directWithdrawHandBack records one direct-held prefix slot whose displaced
// RIB route must be handed back via prefix-restricted refresh-selected.
type directWithdrawHandBack struct {
	item         nlri.NLRI
	key          adjOutKey
	preRevision  uint64
	displacedKey fwdPathKey
	prefixArg    string
}

// partitionDirectWithdrawals inspects peer.adjOut under mu for a direct
// withdrawal on session:
//   - Case B (directHeld && displacedRIB): clears directHeld/displacedRIB and
//     moves the NLRI to handBacks so the RIB can re-announce its winner.
//   - Case D (!directHeld && hasSelection): holds the withdrawal back so it
//     cannot remove the RIB's route (ErrWithdrawHeldForRIB).
//   - Cases C & E (directHeld && !displacedRIB, or empty/non-selected slot):
//     keeps the NLRI in immediateWithdraw.
//
// slots says which routes the withdrawal may replace. A slot it stops at stays as it
// is, and its NLRI in immediate, where the final writer spares the route.
func partitionDirectWithdrawals(peer *Peer, session *Session, fam family.Family, nlris []nlri.NLRI, slots slotLimit) (immediate []nlri.NLRI, handBacks []directWithdrawHandBack, held []nlri.NLRI) {
	peer.adjOut.mu.Lock()
	defer peer.adjOut.mu.Unlock()
	if peer.adjOut.session != session {
		return nlris, nil, nil
	}
	changed := false
	for i, n := range nlris {
		slotKey, ok := directWithdrawKeyFor(peer, fam, n)
		if !ok {
			if changed {
				immediate = append(immediate, n)
			}
			continue
		}
		entry := peer.adjOut.routes[slotKey]
		if slots.stops(entry) {
			if changed {
				immediate = append(immediate, n)
			}
			continue
		}
		if entry != nil && entry.directHeld {
			if d, hasDisplaced := peer.adjOut.displacedEntry(slotKey); hasDisplaced {
				if !changed {
					immediate = append(make([]nlri.NLRI, 0, len(nlris)), nlris[:i]...)
					changed = true
				}
				handBacks = append(handBacks, directWithdrawHandBack{
					item:         n,
					key:          slotKey,
					preRevision:  entry.revision,
					displacedKey: d.key,
					prefixArg:    refreshSelectedPrefixArg(fam, n),
				})
				entry.directHeld = false
				peer.adjOut.clearDisplacedRIBLocked(slotKey)
				peer.adjOut.outputCut++
				continue
			}
		}
		if entry != nil && !entry.directHeld && entry.hasSelection() {
			if !changed {
				immediate = append(make([]nlri.NLRI, 0, len(nlris)), nlris[:i]...)
				changed = true
			}
			held = append(held, n)
			continue
		}
		if changed {
			immediate = append(immediate, n)
		}
	}
	if !changed {
		return nlris, nil, nil
	}
	return immediate, handBacks, held
}

// handBackDisplacedPrefixes asks the peer's ordinary selecting owner to
// re-offer only the handed-back prefixes via prefix-restricted refresh-selected
// (C-15), then checks peer.adjOut to verify whether a replacement selected
// announce actually wrote to each slot. Any prefix whose RPC failed OR
// completed without writing a replacement route is returned so the caller
// immediately emits the held-back withdrawal. MUST be called without writer or
// adjOut locks held.
func (a *reactorAPIAdapter) handBackDisplacedPrefixes(ctx context.Context, peer *Peer, session *Session, fam family.Family, handBacks []directWithdrawHandBack) []nlri.NLRI {
	if len(handBacks) == 0 {
		return nil
	}
	extraArgs := make([]string, 0, 1+len(handBacks))
	extraArgs = append(extraArgs, ribevents.RefreshSelectedPrefixArgument)
	for i := range handBacks {
		extraArgs = append(extraArgs, handBacks[i].prefixArg)
	}
	destOwner := peer.sourceOwner
	destSession := session.initialReplay.Load()
	var rpcErr error
	if peer.reactor == nil || peer.reactor.api == nil {
		rpcErr = errors.New("plugin API unavailable for direct withdrawal hand-back")
	} else {
		rpcErr = peer.dispatchBoundFamilyCommand(ctx, session, ribevents.RefreshSelectedCommand,
			textbuf.StringUint(destOwner), textbuf.StringUint(destSession), fam, extraArgs...)
	}
	if rpcErr != nil {
		if !errors.Is(rpcErr, errRecoveryDestinationClosed) && peer.currentSession() == session && ctx.Err() == nil {
			peer.raiseReadvertiseWarning("direct withdrawal hand-back failed for "+fam.String()+": "+rpcErr.Error(), defaultReadvertiseDiagFix)
		}
	}
	peer.adjOut.mu.Lock()
	defer peer.adjOut.mu.Unlock()
	if peer.adjOut.session != session {
		return nil
	}
	var unreplaced []nlri.NLRI
	for i := range handBacks {
		hb := &handBacks[i]
		replaced := false
		cur := peer.adjOut.routes[hb.key]
		switch {
		case cur != nil && cur.directHeld:
			// A concurrent direct announce retook the slot during hand-back;
			// never withdraw that live direct route.
			replaced = true
		case cur != nil && cur.hasSelection() && cur.revision != hb.preRevision:
			replaced = true
		case hb.key.addPath && peer.adjOut.hasSelectedPathLocked(hb.displacedKey):
			replaced = true
		}
		if !replaced {
			unreplaced = append(unreplaced, hb.item)
		}
	}
	return unreplaced
}

// queueAnnounceForPeer queues batch's NLRIs on peer's opQueue, in order, all
// under one p.mu hold (Peer.queueAnnounceBatch). It answers the error that
// stopped it and how many NLRIs it queued. errQueueGateOpen queues none, so a
// caller told it sends batch.NLRIs[queued:], the whole batch, directly.
//
// A queued route keeps its policy and is resolved against the session that
// drains it (resolveQueuedNextHop): only that session's negotiated capabilities
// can license an explicit IPv6 next hop for IPv4 NLRI. AS_PATH is built here
// for the same reason (iBGP vs eBGP); the established path builds it inside the
// UPDATE wire bytes directly.
//
// Every NLRI of one call carries the same batch number (peerOp.Batch), and no
// drain can run between two of them, so the drain frames them as the direct
// write would have: one UPDATE for a peer that groups updates, split only at
// the session's maximum message size, and one per NLRI for a peer that does
// not (queuedAnnounceRunLocked). The command decides the framing, never
// whether it arrived before or after the session's initial sync ended.
//
// A queue that is full DROPS the route rather than delaying it, and the caller
// is told: past the cap this route never reaches the peer, so counting it as
// accepted would report success for a RIB the peer will never receive. The
// startup convergence hold is what made this reachable in normal operation,
// because it keeps the queueing gate closed for up to `max-delay`
// (update_delay.go).
func (a *reactorAPIAdapter) queueAnnounceForPeer(ctx context.Context, peer *Peer, batch *bgptypes.NLRIBatch, attrs []attribute.Attribute, userASPath *attribute.ASPath, isIBGP bool) (queued int, err error) {
	return a.queueAnnounceForPeerWithFallback(ctx, peer, batch, attrs, userASPath, isIBGP, false, false, queuedOrigins{})
}

// queueAnnounceForPeerWithFallback is queueAnnounceForPeer that also records the
// queued routes of a tracked participant as origins says.
func (a *reactorAPIAdapter) queueAnnounceForPeerWithFallback(ctx context.Context, peer *Peer, batch *bgptypes.NLRIBatch, attrs []attribute.Attribute, userASPath *attribute.ASPath, isIBGP, legacyOriginFallback, directOrigin bool, origins queuedOrigins) (queued int, err error) {
	var nextHop netip.Addr
	if !batch.NextHop.IsSelf() {
		nextHop = batch.NextHop.Addr
	}
	asPath := a.buildBatchASPathAttr(userASPath, batch.OriginAS, isIBGP, peer.Settings().RSClient, localASPrependFor(peer.Settings()))
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return peer.queueAnnounceBatch(&queuedAnnounceBatch{
		nlris: batch.NLRIs, nextHop: nextHop, attrs: attrs, asPath: asPath,
		nextHopPolicy: batch.NextHop.Policy, replay: batch.Replay,
		// The accepted ID travels with the queued original, so its queued
		// withdrawal can retire it (Peer.retireQueuedAcceptedLocked).
		admission:  batch.OriginAdmissionID,
		allowASSet: batch.AllowASSet, legacyOriginFallback: legacyOriginFallback, directOrigin: directOrigin,
		origins: origins,
	})
}

// queueWithdrawForPeer queues batch's NLRIs on peer's opQueue as one command,
// in order, all under one p.mu hold (Peer.queueWithdrawBatch), and answers how
// many it queued and the error that stopped it. errQueueGateOpen queues none,
// so a caller told it sends the whole batch directly. The drain frames the
// command as the direct write would have (queuedWithdrawalRunLocked).
//
// The context is read once, before the queue is touched: a command is queued
// whole or not at all.
func (a *reactorAPIAdapter) queueWithdrawForPeer(ctx context.Context, peer *Peer, batch *bgptypes.NLRIBatch) (int, error) {
	// One shape for every NLRI of the command: its attributes frame them all,
	// and each queue entry names its own NLRI by position (peerOp.Index).
	_, retirement := plugin.OriginRetirementFromContext(ctx)
	shape := &queuedWithdrawal{adapter: a, batch: *batch, registryRetirement: retirement, endsParticipant: participantEndFrom(ctx)}
	// The queue outlives this call, and the drain reads the command's NLRIs
	// from the shape, so the shape owns its slice: the caller's backing array
	// may be reused once the call returns. The NLRI values are the same ones a
	// per-NLRI queue entry held before the command was queued whole.
	shape.batch.NLRIs = slices.Clone(batch.NLRIs)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return peer.queueWithdrawBatch(shape)
}

// WithdrawNLRIBatch withdraws a batch of NLRIs.
// RFC 4271 Section 4.3: Withdrawn Routes field.
// RFC 4760: MP_UNREACH_NLRI for non-IPv4-unicast families.
//
// sender is who makes the withdrawal: an attached process, or the operator. It
// is gated on `send [ update ]`, the same permission the announce
// takes: a withdrawal is an UPDATE, and a program allowed to put a route into a
// peer must be allowed to take it out again.
func (a *reactorAPIAdapter) withdrawNLRIBatch(ctx context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, sender plugin.Sender, output *rpc.UpdateRouteOutput) error { //nolint:gocritic // hugeParam: the batch is this call's own copy, rewritten below (OriginAdmissionID); a pointer would hand the rewrite back to the caller.
	if batch.OriginAdmissionID == 0 {
		batch.OriginAdmissionID = plugin.OriginAdmissionID(ctx)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	inst := canonicalInstance(command.InstanceFromContext(ctx))
	a.r.mu.RLock()
	peers, permErr := a.getMatchingPeersSelInInstance(inst, sel, announceOrigin(sender), permissionRoutes{routes: len(batch.NLRIs)})
	if batch.DestinationOwner != 0 {
		peers = slices.DeleteFunc(peers, func(peer *Peer) bool { return peer.sourceOwner != batch.DestinationOwner })
	}
	a.r.mu.RUnlock()
	if permErr != nil {
		return permErr
	}
	if len(peers) == 0 {
		return route.ErrNoPeersMatch
	}
	if batch.Report != nil {
		for _, peer := range peers {
			batch.Report.Offer(peer.addrString, peer.Settings().Name, peer.State().String(), len(batch.NLRIs))
		}
	}
	if batch.RecoverySource.IsValid() {
		// RFC 4271 Section 6: select a survivor before admitting a withdrawal.
		err := a.recoverNLRIBatch(ctx, &batch, peers, sender)
		if err == nil || errors.Is(err, route.ErrWithdrawStillOwed) {
			output.Withdrawn = uint32(len(batch.NLRIs))
		} //nolint:gosec // command count, with the routes that the engine still owes
		return err
	}

	offered := batch
	if batch.RestoreConfigured {
		offered.RestoreConfigured = false
	}
	originalPeers := peers
	rails, intakeErr := a.offerOriginBatch(ctx, &offered, sender, peers, rpc.OriginIntakeWithdraw, output)
	if intakeErr != nil {
		return intakeErr
	}
	if batch.RestoreConfigured {
		for _, peer := range originalPeers {
			if slices.Contains(rails.direct, peer) {
				continue
			}
			restored := batch.NLRIs
			if slices.Contains(rails.pathDirect, peer) {
				// The direct rail withdraws, and restores, the part that
				// carries a Path Identifier (writePathIDWithdraw).
				restored = nlrisWithoutPathID(batch.NLRIs)
			}
			if len(restored) == 0 {
				continue
			}
			// The deciding plugin already joined this origin's removal. Give
			// back the configured route through its existing original builder;
			// do not send a second unowned withdrawal after that restoration.
			peer.restoreConfigured(restored)
		}
	}
	var directErr error
	if len(rails.direct) != 0 {
		directErr = a.withdrawDirectWithOwnership(ctx, rails.direct, &batch, sender, output)
	}
	if len(rails.pathDirect) == 0 {
		return directErr
	}
	pathErr := a.writePathIDWithdraw(ctx, rails, &batch, sender, output)
	if directErr == nil {
		return pathErr
	}
	if pathErr == nil {
		return directErr
	}
	return errors.Join(directErr, pathErr)
}

// writeWithdrawNLRIBatch writes output withdrawals after source admission.
// The caller MUST authorize this peer set and preserve its destination binding.
func (a *reactorAPIAdapter) writeWithdrawNLRIBatch(ctx context.Context, peers []*Peer, batch *bgptypes.NLRIBatch, sender plugin.Sender, output *rpc.UpdateRouteOutput) error {
	destinationOwner, _ := sender.Destination()
	var lastErr error
	// acceptedCount is what went out: one for each peer whose operations were
	// queued, and one for each UPDATE written to an established peer, exactly as
	// on the announce rail. Only the zero test at the end reads it.
	var acceptedCount int
	// withheld names the peers this connection had advertised nothing to, so the
	// answer can carry them (RFC 4271 Section 4.3, withdrawBatchFromPeers).
	var withheld []string
	// heldForRIB names direct withdrawals held back because the RIB's selected
	// route owns the prefix slot (spec item 15), kept distinct from withheld.
	var heldForRIB []string

	// Group-aware path for withdraw: peers whose facts are equal produce
	// identical withdraw UPDATEs and share one build.
	type withdrawBuildGroup struct {
		facts announceFacts
		peers []*Peer
	}

	groupsEnabled := a.r.updateGroups != nil && a.r.updateGroups.Enabled()
	var wdGroups map[announceFacts]*withdrawBuildGroup

	if groupsEnabled {
		wdGroups = make(map[announceFacts]*withdrawBuildGroup)
	}

	for i := range peers {
		if err := ctx.Err(); err != nil {
			return err
		}
		peer := peers[i]
		// A peer still in its initial sync would queue this withdrawal on its
		// opQueue, which drains when the sync ends, before a replay the fence
		// still holds. withdrawBehindForwards sends it to the forward queue
		// instead, behind the replay (withdrawBatchFromPeers). An accepted
		// redistribution withdrawal is the exception: its original was queued
		// on the opQueue, so it follows there (destinationBatchQueues).
		// peerBatch is what this peer is sent directly: the whole batch, which a
		// queue whose gate opened before it was queued refused whole, or the
		// part the direct-withdrawal partition or a restored configured route
		// left, which no update group shares.
		peerBatch := *batch
		partial := false
		row := batch.Report.Row(peer.addrString)
		queued := destinationBatchQueues(peer, destinationOwner, batch.SentOwnerMessage, batch.OriginAdmissionID)
		if !queued && batch.SentOwnerMessage == 0 && batch.InitialReplay == 0 && !batch.RecoverySource.IsValid() {
			if session := peer.currentSession(); session != nil {
				_, retirement := plugin.OriginRetirementFromContext(ctx)
				immediate, handBacks, peerHeld := partitionDirectWithdrawals(peer, session, peerBatch.Family, peerBatch.NLRIs, participantEndSlots(ctx))
				for _, n := range peerHeld {
					if !retirement {
						peer.adjOut.recordHeldForRIB(1)
						logWithdrawHeldForRIB(peer, peerBatch.Family, n)
						var tb textbuf.Buffer
						tb.Str(peer.addrString).Byte(' ').Str(n.String())
						heldForRIB = append(heldForRIB, tb.String())
					}
					acceptedCount++
				}
				row.Keep(len(peerHeld))
				if len(handBacks) > 0 {
					unreplaced := a.handBackDisplacedPrefixes(ctx, peer, session, peerBatch.Family, handBacks)
					acceptedCount += len(handBacks) - len(unreplaced)
					row.Keep(len(handBacks) - len(unreplaced))
					if len(unreplaced) > 0 {
						immediate = append(immediate, unreplaced...)
					}
				}
				if len(handBacks) > 0 || len(peerHeld) > 0 {
					if len(immediate) == 0 {
						continue
					}
					peerBatch.NLRIs = immediate
					partial = true
				}
			}
		}
		if batch.RestoreConfigured {
			// A withdrawn NLRI this peer's config also announces gives the
			// configured route back instead (restoreConfigured).
			rest := peer.restoreConfiguredWhere(peerBatch.NLRIs, participantEndSlots(ctx))
			if len(rest) != len(peerBatch.NLRIs) {
				acceptedCount++ // The routes given back count as accepted.
				row.Skip(len(peerBatch.NLRIs)-len(rest), bgptypes.CommitReasonRouteKept)
				if len(rest) == 0 {
					continue
				}
				peerBatch.NLRIs = rest
				partial = true
			}
		}
		if queued {
			// Session not established or queue draining: queue to preserve order
			// A dropped withdrawal is worse than a dropped announce: the peer
			// keeps forwarding to a prefix this speaker has taken back. Same
			// contract as the announce rail above.
			// The queue outlives the caller's report, so it is handed none.
			peerBatch.Report = nil
			taken, queueErr := a.queueWithdrawForPeer(ctx, peer, &peerBatch)
			peerBatch.Report = batch.Report
			waitsFor := bgptypes.CommitReasonNotEstablished
			if peer.State() == PeerStateEstablished {
				waitsFor = bgptypes.CommitReasonInitialSync
			}
			row.Wait(taken, waitsFor)
			if err := ctx.Err(); err != nil {
				return err
			}
			if queueErr == nil {
				acceptedCount++ // Queued counts as accepted
				continue
			}
			if !errors.Is(queueErr, errQueueGateOpen) {
				lastErr = queueErr
				row.LoseWithdrawals(peerBatch.NLRIs[taken:], bgptypes.CommitReasonQueueFull)
				continue
			}
			// The initial sync drained the queue and opened the gate after
			// shouldQueue answered: nothing drains an operation appended now.
			// The queue took none of the batch (Peer.queueWithdrawBatch reads
			// the gate once for the whole command), so the whole batch goes out
			// directly, never split between the queue and the direct write, as
			// on the announce rail.
		}
		// Check family negotiation
		nc := peer.negotiated.Load()
		if nc == nil {
			// The session ended after the queue was asked, so nothing holds
			// the withdrawal.
			row.LoseWithdrawals(peerBatch.NLRIs, bgptypes.CommitReasonNotEstablished)
			continue
		}
		if !nc.Has(peerBatch.Family) {
			row.Skip(len(peerBatch.NLRIs), bgptypes.CommitReasonFamilyNotNegotiated)
			continue // Skip peer that doesn't support this family
		}

		// Guarded: this batch-withdraw path runs on an API/plugin goroutine and
		// may read a dynamic peer still resolving its ASN, exactly as the
		// announce rail's read does.
		facts := withdrawFactsFor(peer, &peerBatch, peer.IsIBGP(), nc)

		if groupsEnabled && !partial {
			wg, ok := wdGroups[facts]
			if !ok {
				wg = &withdrawBuildGroup{facts: facts}
				wdGroups[facts] = wg
			}
			wg.peers = append(wg.peers, peer)
		} else {
			// Per-peer path (update groups disabled). peers[i:i+1] is a view
			// of the slice already in hand, so the one-peer set costs no
			// allocation on the fan-out (ai/rules/performance.md).
			n, peerWithheld, sendErr := a.withdrawBatchFromPeers(ctx, peers[i:i+1], &peerBatch, facts, sender)
			acceptedCount += n
			withheld = append(withheld, peerWithheld...)
			if sendErr != nil {
				lastErr = sendErr
			}
		}
	}

	// Build once per group, send to all members. The build buffers, the framing
	// and the send invariant are withdrawBatchFromPeers's, so a group of peers
	// and a single peer cannot be framed differently.
	for _, wg := range wdGroups {
		n, groupWithheld, sendErr := a.withdrawBatchFromPeers(ctx, wg.peers, batch, wg.facts, sender)
		acceptedCount += n
		withheld = append(withheld, groupWithheld...)
		if sendErr != nil {
			lastErr = sendErr
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Return warning-level error if no peers accepted (all skipped due to family).
	// A rejected BUILD is reported as itself rather than downgraded to the
	// "no peer carries this family" warning, for the reason spelled out in
	// AnnounceNLRIBatch: that cause would not be true, and the downgrade would hide
	// a withdrawal that never went out.
	if acceptedCount == 0 {
		if errors.Is(lastErr, errWithdrawTooLarge) {
			return lastErr
		}
		return route.ErrNoPeersAcceptedFamily
	}
	// A withheld withdrawal is REPORTED, never swallowed: the caller turns it
	// into a warning on the command's answer and still answers `done`
	// (ai/rules/principles.md). A real send failure outranks it, because that
	// one condemns the routes rather than explaining why none were owed.
	if lastErr == nil {
		output.Withdrawn = uint32(len(batch.NLRIs))
	} //nolint:gosec // completed command count includes withheld withdrawals
	if lastErr == nil {
		var warnErrs []error
		if len(withheld) > 0 {
			warnErrs = append(warnErrs, fmt.Errorf("%w: %s, peers %s", route.ErrWithdrawWithheld,
				batch.Family, textbuf.Join(withheld, ", ")))
		}
		if len(heldForRIB) > 0 {
			warnErrs = append(warnErrs, fmt.Errorf("%w: %s held by the RIB's selected route (%s)", route.ErrWithdrawHeldForRIB,
				batch.Family, textbuf.Join(heldForRIB, ", ")))
		}
		if len(warnErrs) == 1 {
			return warnErrs[0]
		}
		if len(warnErrs) > 1 {
			return errors.Join(warnErrs...)
		}
	}
	return lastErr
}

// buildBatchASPathAttr builds the AS_PATH stored on a QUEUED route, preserving
// every segment of a caller-supplied path instead of flattening it.
//
// It is the queue-side twin of announceASPathRewrite, which does the same job
// on the established rail, and it deliberately reuses that function's two
// decisions: aspathLeadsWith for "our AS is already there" (which requires the
// LEADING segment to be an AS_SEQUENCE -- RFC 4271 Section 5.1.2 case 2 prepends a
// NEW sequence in front of an AS_SET, so an AS buried in a leading AS_SET does not
// count), and ASPath.Prepend for the insert itself. The two rails therefore reach
// the same AS_PATH by construction rather than by coincidence.
//
// With no caller-supplied path it delegates to buildBatchASPath, which owns the
// synthesized shapes (origin-as, plain iBGP/eBGP export).
func (a *reactorAPIAdapter) buildBatchASPathAttr(userASPath *attribute.ASPath, originAS uint32, isIBGP, rsClient bool, prepend localASPrepend) *attribute.ASPath {
	if userASPath == nil || len(userASPath.Segments) == 0 {
		return a.buildBatchASPath(nil, originAS, isIBGP, rsClient, prepend)
	}
	// RFC 7947 Section 2.2.2.1 exempts RS-clients; Section 5.1.2 forbids touching
	// the path toward an internal peer; with no local AS there is nothing to add.
	//
	// aspathLeadsWith reads the OUTERMOST AS number alone. An operator who spelled
	// the local AS at the front of the path they supplied gets it left alone,
	// exactly as before, and a local-as peer's second AS number is not inserted
	// behind a path the operator wrote out in full.
	if isIBGP || rsClient || !prepend.owed() || aspathLeadsWith(userASPath, prepend.primary) {
		return userASPath
	}
	// Deep copy: userASPath belongs to the caller's decoded attributes and is
	// shared with every other peer in this batch, so the prepend must not mutate it.
	prepended := &attribute.ASPath{Segments: make([]attribute.ASPathSegment, len(userASPath.Segments))}
	for k, seg := range userASPath.Segments {
		asns := make([]uint32, len(seg.ASNs))
		copy(asns, seg.ASNs)
		prepended.Segments[k] = attribute.ASPathSegment{Type: seg.Type, ASNs: asns}
	}
	prepend.prependTo(prepended)
	return prepended
}

// buildBatchASPath builds AS_PATH for batch operations.
// RFC 4271 §5.1.2: iBGP SHALL NOT modify AS_PATH; eBGP prepends local AS.
// RFC 7947 §2.2.2: a route server does NOT prepend, for RS-client peers only.
func (a *reactorAPIAdapter) buildBatchASPath(userASPath []uint32, originAS uint32, isIBGP, rsClient bool, prepend localASPrepend) *attribute.ASPath {
	switch {
	case len(userASPath) > 0:
		// An operator-supplied as-path used to be emitted verbatim to EVERY peer,
		// justified as route-server transparency. RFC 7947 Section 2.2.2.1 grants
		// that transparency to RS-CLIENTS; it says nothing about ordinary peers.
		// It is a SHOULD NOT, and the RFC says so explicitly ("a recommendation
		// rather than a requirement"), deviating from RFC 4271 Section 5.1.2 only
		// for clients that cannot accept a non-adjacent leftmost AS (Section
		// 2.2.2.2). Ze takes the recommendation for RS-clients and the RFC 4271
		// requirement for everyone else.
		// For a plain eBGP peer RFC 4271 Section 5.1.2 still applies -- "the local
		// system prepends its own AS number as the last element of the sequence"
		// -- so a path that omitted our AS put a non-conformant UPDATE on the
		// wire, invisible to the receiver's loop detection.
		//
		// Prepend only when our AS is not already leading, so an operator who
		// spelled out the full path (the common case when scripting a specific
		// AS_PATH) is not double-prepended. userASPath is the caller's slice and
		// is never mutated.
		asns := userASPath
		if !isIBGP && !rsClient && asns[0] != prepend.primary {
			prefixed := make([]uint32, 0, len(asns)+2)
			prefixed = prepend.asns(prefixed)
			asns = append(prefixed, asns...)
		}
		return &attribute.ASPath{
			Segments: []attribute.ASPathSegment{
				{Type: attribute.ASSequence, ASNs: asns},
			},
		}
	case originAS != 0:
		// Virtual-router origin: [originAS] on iBGP, and the local prepend in front
		// of it on eBGP -- one AS number, or two toward a local-as peer.
		asns := []uint32{originAS}
		if !isIBGP {
			asns = append(prepend.asns(make([]uint32, 0, 3)), originAS)
		}
		return &attribute.ASPath{
			Segments: []attribute.ASPathSegment{
				{Type: attribute.ASSequence, ASNs: asns},
			},
		}
	case isIBGP:
		return &attribute.ASPath{Segments: nil}
	default: // eBGP: prepend the local AS, and the globally configured one behind it
		return &attribute.ASPath{
			Segments: []attribute.ASPathSegment{
				{Type: attribute.ASSequence, ASNs: prepend.asns(make([]uint32, 0, 2))},
			},
		}
	}
}

// aspathLeadsWith reports whether p already begins with asn in a leading
// AS_SEQUENCE. Only that shape counts: RFC 4271 Section 5.1.2 case 2 prepends a
// NEW AS_SEQUENCE when the first segment is an AS_SET, so an asn buried inside a
// leading AS_SET does not satisfy the requirement.
func aspathLeadsWith(p *attribute.ASPath, asn uint32) bool {
	if p == nil || len(p.Segments) == 0 {
		return false
	}
	seg := p.Segments[0]
	return seg.Type == attribute.ASSequence && len(seg.ASNs) > 0 && seg.ASNs[0] == asn
}

// announceASPathRewrite returns the AS_PATH this announce must emit in place of
// the one already in the caller's block, or nil when the caller's own AS_PATH
// stands.
//
// RFC 4271 Section 5.1.2: an AS_PATH that arrived complete still has to carry OUR
// AS toward an external peer. Emitting an operator-supplied as-path unchanged ships
// a path the receiver's loop detection cannot see itself behind. RFC 7947
// Section 2.2.2.1 excuses RS-clients and Section 5.1.2 forbids touching the path
// toward an internal peer, which is what buildBatchASPathAttr already decides for
// the queued rail -- so both rails reach the same AS_PATH by construction rather
// than by coincidence.
//
// A nil return ALSO covers "the source ASN encoding is unknown". The 2- versus
// 4-octet encoding of the EXISTING path cannot be guessed: read it wrong and the
// rewrite silently corrupts AS_PATH, which is worse than the violation being fixed.
// AttributesWire.Get is not usable here -- it decodes via a REGISTERED source
// context and a builder-built block carries context 0 -- so the caller, which knows
// which mode produced the bytes, passes the answer in.
func (a *reactorAPIAdapter) announceASPathRewrite(existing *attribute.ASPath, isIBGP, rsClient, srcKnown bool, prepend localASPrepend) *attribute.ASPath {
	if existing == nil || !a.prependApplies(isIBGP, rsClient, true, prepend.primary) {
		return nil
	}
	if !srcKnown {
		routesLogger().Warn("as-path prepend skipped: source ASN encoding unknown; sending an explicit as-path unchanged violates RFC 4271 S5.1.2 toward an external peer",
			"code", codeDoctorBGPASPathEditSkipped,
			"localAS", prepend.primary)
		return nil
	}
	rewritten := a.buildBatchASPathAttr(existing, 0, isIBGP, rsClient, prepend)
	if rewritten == existing {
		return nil // already conformant; leave the operator's path alone
	}
	return rewritten
}

// prependApplies reports whether RFC 4271 Section 5.1.2 could owe a prepend at all,
// without decoding anything. It is the cheap half of announceASPathRewrite, split
// out so the announce path can skip the decode entirely on every route whose path
// it is going to keep verbatim.
func (a *reactorAPIAdapter) prependApplies(isIBGP, rsClient, srcKnown bool, localAS uint32) bool {
	return !isIBGP && !rsClient && srcKnown && localAS != 0
}

// baseASPath decodes the AS_PATH already present in a caller-supplied attribute
// block, or returns nil when there is none (or it does not decode).
func baseASPath(base []byte, srcASN4 bool) *attribute.ASPath {
	_, _, value, found := attribute.AttrFind(base, attribute.AttrASPath)
	if !found {
		return nil
	}
	existing, err := attribute.ParseASPath(value, srcASN4)
	if err != nil {
		routesLogger().Warn("as-path prepend skipped: AS_PATH did not decode",
			"code", codeDoctorBGPASPathEditSkipped,
			"srcASN4", srcASN4, "error", err)
		return nil
	}
	return existing
}

// buildBatchAnnounceUpdate builds an UPDATE message for a batch of NLRIs.
//
// The caller's attribute block is the BASE, and everything this rail contributes
// -- the mandatory attributes it must add, the authoritative NEXT_HOP or
// MP_REACH_NLRI, an iBGP LOCAL_PREF, the RFC 6793 AS4_PATH -- is an edit over it.
// announceAttrs materializes both with the same one-pass merge writer the forward
// path uses (announce_build.go), so ascending type-code order (RFC 4271 Section 5)
// and the exact output size are properties of that writer rather than of this
// function.
//
// It replaces a strip-then-merge-insert scheme local to this rail
// (findAttrInsertPosition + insertAttrOrdered, a memmove per inserted attribute
// into the caller's pooled slot) and the verbatim-copy-with-prepends that fed it
// (writeMandatoryAttrs). Both existed because this was the rail that diverged; the
// queued rail happened to be right and had neither.
//
// facts carries every PER-PEER decision (announceFacts, above). attrBuf, nlriBuf
// and batch are the per-batch half: one pooled buffer pair serves every build in
// a fan-out, and every peer is offered the same batch. Taking the per-peer half
// as ONE struct is what stops the caller's grouping key from omitting a fact
// this function reads, which is how four separate defects reached the wire.
// A new per-peer value that changes the bytes MUST become an announceFacts
// field, never a new parameter here: the struct is the grouping key, and a
// parameter fed from targets[i].peer would bypass it.
// TestAnnounceBuildersTakePerPeerInputOnlyAsAnnounceFacts pins this signature.
//
// attrBuf and nlriBuf are caller-provided buffers (from getBuildBuf, session.go).
// RFC 4271 Section 4.3: UPDATE Message Format.
// RFC 4760: MP_REACH_NLRI for non-IPv4-unicast families.
//
// Returns a nil update and the reason when the batch cannot be encoded or
// violates local origination requirements. Caller-owned scratch may have been
// written, but no partial UPDATE is returned for dispatch. The reason tells the
// caller whether to reduce the batch size, supply an encodable next hop, or
// correct the locally originated route.
func (a *reactorAPIAdapter) buildBatchAnnounceUpdate(attrBuf, nlriBuf []byte, batch *bgptypes.NLRIBatch, facts announceFacts) (*message.Update, error) {
	update, _, err := a.buildBatchAnnounceOutcome(attrBuf, nlriBuf, *batch, facts)
	return update, err
}

// buildBatchAnnounceOutcome also reports whether the shared build could not
// apply its AS_PATH prepend. Only the caller knows which peers share the build.
func (a *reactorAPIAdapter) buildBatchAnnounceOutcome(attrBuf, nlriBuf []byte, batch bgptypes.NLRIBatch, facts announceFacts) (*message.Update, bool, error) { //nolint:gocritic // hugeParam: the batch is this call's own copy, rewritten below (the replay swap of Wire); a pointer would hand the rewrite back to the caller.
	// The base of a replay is the export input, whichever caller built the
	// batch: this is the one producer of the bytes the originate gate judges.
	// announceNLRIBatch has already made the same swap, which this repeats over
	// the same bytes.
	rawMP, hasRawMP, rawMPErr := replayInputMPNextHop(&batch)
	if rawMPErr != nil {
		return nil, false, rawMPErr
	}
	batch.Wire = replayInputWire(&batch)

	// Write NLRIs into caller-provided buffer
	nlriOff := writeBatchNLRI(nlriBuf, batch.NLRIs, facts.addPath)
	if nlriOff < 0 {
		logAnnounceTooLarge(&batch, len(nlriBuf), "nlri")
		return nil, false, errAnnounceTooLarge
	}
	nlriBytes := nlriBuf[:nlriOff]

	plan := getAnnouncePlan()
	defer putAnnouncePlan(plan)

	base, skippedPrepend := a.planBatchAttrs(plan, &batch, facts)

	inline := !hasRawMP && inlineIPv4Unicast(batch.Family, facts.nextHop)
	if !inline {
		if hasRawMP {
			// RFC 4760 Section 3: restate the exact recorded pre-policy MP
			// next-hop octets (16/32-octet IPv6, VPN RD+IP, valid zero-length
			// FlowSpec) rather than reconstructing from one displayed IP.
			plan.add(rawMPReachNLRI{field: rawMP, nlri: nlriBytes}, nil)
		} else {
			// RFC 2545 Section 3; RFC 8950 Section 3; RFC 9830 Section 2.1:
			// validate the MP field, not an unused hint in the legacy inline branch.
			if err := message.ValidateFamilyNextHop(batch.Family, facts.nextHop, netip.Addr{}); err != nil {
				logAnnounceNextHopUnencodable(&batch, facts.nextHop, err)
				return nil, skippedPrepend, errAnnounceNextHopUnencodable
			}
			// RFC 4760 Section 3: every other family carries its next-hop and NLRI inside
			// MP_REACH_NLRI, and so does IPv4 unicast with an IPv6 next hop
			// (inlineIPv4Unicast). A relayed/replayed block may already carry one; the
			// contribution replaces it.
			//
			// The same validity question the IPv4 NEXT_HOP branch answers in
			// planBatchAttrs, with the same cause: resolveNextHop (peer.go) hands an
			// explicit next-hop back unvalidated, the zero Addr included. What differs is
			// the remedy. The IPv4 branch can leave the base's own NEXT_HOP alone because
			// the NLRI travels in the UPDATE's own field, so the batch's prefixes still go
			// out. Here the NLRI is INSIDE the attribute, and skipping the contribution
			// would announce the BASE's prefixes in place of this batch's. So the whole
			// UPDATE is refused instead.
			// A family that names no forwarding hop carries NONE, and carrying none
			// is what makes the length octet zero. RFC 8955 Section 4: "When
			// advertising Flow Specifications, the Length of the Next-Hop Network
			// Address MUST be set to 0.  The Network Address of the Next-Hop field
			// MUST be ignored." Offering the unresolved address instead made the
			// validator below refuse every FlowSpec announce ze was asked to send.
			// The one FlowSpec extension, shared by every rail, is the
			// redirect-to-IP-next-hop action when the peer explicitly opted in
			// (`session flowspec-redirect-next-hop true`, message.MPReachCarriesNextHop).
			var nextHops []netip.Addr
			if message.MPReachCarriesNextHop(batch.Family, facts.flowSpecRedirectNextHop && batchRedirectsToNextHop(&batch, facts.nextHop)) {
				nextHops = []netip.Addr{facts.nextHop}
			}
			mpReach := attribute.NewMPReachNLRI(attribute.AFI(batch.Family.AFI), attribute.SAFI(batch.Family.SAFI),
				nextHops, nlriBytes)
			if err := mpReach.ValidateNextHops(); err != nil {
				logAnnounceNextHopUnencodable(&batch, facts.nextHop, err)
				return nil, skippedPrepend, errAnnounceNextHopUnencodable
			}
			plan.add(mpReach, nil)
		}
	}

	n, ok := plan.emit(base, attrBuf)
	if !ok {
		// The plan's own refusals do not all mean oversize. announceAttrs.add is the
		// backstop for an attribute with no wire form, and it reaches this rail for a
		// contribution the branches above did not pre-check -- a filter's or a future
		// contributor's. Reporting that as errAnnounceTooLarge asked the operator to
		// send fewer prefixes on a batch whose size was never the problem
		// (ai/rules/cli.md).
		if cause := plan.refusalCause(); errors.Is(cause, attribute.ErrUnencodableNextHop) {
			logAnnounceNextHopUnencodable(&batch, facts.nextHop, cause)
			return nil, skippedPrepend, errAnnounceNextHopUnencodable
		}
		logAnnounceTooLarge(&batch, len(attrBuf), "attributes")
		return nil, skippedPrepend, errAnnounceTooLarge
	}
	if batch.Wire == nil && batch.Family == (family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}) {
		// Builder-backed batches originate routes; wire-backed batches also
		// carry received routes on replay and must retain receive semantics.
		_, _, extCommunities, _ := attribute.AttrFind(attrBuf[:n], attribute.AttrExtCommunity)
		if err := message.ValidateEVPNOrigination(nlriBytes, extCommunities, facts.addPath); err != nil {
			routesLogger().Warn("announce rejected: invalid EVPN origination", "code", codeDoctorBGPRouteNotSent, "error", err)
			return nil, skippedPrepend, err
		}
	}

	update := &message.Update{PathAttributes: attrBuf[:n]}
	if inline {
		update.NLRI = nlriBytes
	}
	return update, skippedPrepend, nil
}

// inlineIPv4Unicast reports whether an announce carries its NLRI in the UPDATE's
// own NLRI field with a NEXT_HOP attribute (RFC 4271 Section 4.3), rather than
// inside MP_REACH_NLRI. Only IPv4 unicast with a next hop that is not IPv6 does.
//
// RFC 8950 Section 3: "this document allows advertising the MP_REACH_NLRI
// attribute [RFC4760] with this content: AFI = 1, SAFI = 1, 2, or 4, Length of
// Next Hop Address = 16 or 32, Next Hop Address = IPv6 address of a next hop".
// The NEXT_HOP attribute holds an IPv4 address only (RFC 4271 Section 5.1.3), so
// an IPv6 next hop for IPv4 unicast has no other encoding. Peer.resolveNextHop
// has already refused that next hop toward a peer lacking the <1/1, IPv6>
// Extended Next Hop pair (RFC 8950 Section 4), so only the licensed case gets
// here. buildBatchAnnounceUpdate and planBatchAttrs both ask this function, so
// the NLRI field and the NEXT_HOP attribute cannot disagree about the encoding.
func inlineIPv4Unicast(fam family.Family, nextHop netip.Addr) bool {
	return fam == family.IPv4Unicast && !nextHop.Is6()
}

// planBatchAttrs plans every path attribute a batch carries EXCEPT the one that
// says which direction it travels in, and returns the caller's verbatim block for
// plan.emit to merge the plan over.
//
// The two API rails differ in exactly one attribute. An announce adds
// MP_REACH_NLRI and a withdraw adds MP_UNREACH_NLRI, and RFC 4271 Section 4.3
// gives both UPDATEs the same Path Attributes field otherwise. So the mandatory
// synthesis, the AS_PATH prepend, the LOCAL_PREF obligation and prohibition, the
// legacy NEXT_HOP and the Prefix-SID strip are planned HERE, once, and neither
// rail can answer one of those questions differently from the other. Answering
// them separately is what let an operator's LOCAL_PREF cross an AS boundary until
// 2026-08-01, and what left the withdraw rail emitting a bare MP_UNREACH_NLRI for
// a command that named attributes until 2026-09-06.
//
// facts carries every PER-PEER decision (announceFacts, above), so a fact this
// function reads is a fact the caller's grouping key holds.
func (a *reactorAPIAdapter) planBatchAttrs(plan *announceAttrs, batch *bgptypes.NLRIBatch, facts announceFacts) ([]byte, bool) {
	var skippedPrepend bool
	dstCtx := announceDstCtx(facts.asn4)

	// The BASE is the caller's verbatim attribute block. A Builder without the
	// raw-wire escape hatch has no block at all: its attributes are contributions
	// over an EMPTY base, which is the whole point of retiring the Builder's own
	// encoder.
	var base []byte
	var builderAttrs []attribute.Attribute
	var builderScratch [attribute.BuilderInlineAttrs]attribute.Attribute
	srcASN4, srcKnown := true, true

	switch {
	case batch.Wire != nil:
		base = batch.Wire.Packed()
		srcASN4, srcKnown = false, false
		if ctx := bgpctx.Registry.Get(batch.Wire.SourceContext()); ctx != nil {
			srcASN4, srcKnown = ctx.ASN4(), true
		}
	case batch.Attrs != nil:
		base = batch.Attrs.RawWire()
		if base == nil {
			builderAttrs = batch.Attrs.AppendAttributes(builderScratch[:0])
		}
		// A Builder writes 4-octet ASNs.
	}

	hasCode := func(code attribute.AttributeCode) bool {
		if plan.planned(uint8(code)) {
			return true
		}
		if _, _, _, found := attribute.AttrFind(base, code); found {
			return true
		}
		for _, attr := range builderAttrs {
			if attr.Code() == code {
				return true
			}
		}
		return false
	}

	// The AS_PATH the announce emits. A caller-supplied one is copied as it stands
	// while it is already what the destination must read. It is decoded and
	// re-encoded toward the destination in two cases: RFC 4271 Section 5.1.2 owes
	// a prepend, or the block's AS number width is not the destination's.
	//
	// RFC 6793 Section 4.2.2: "When communicating with an OLD BGP speaker, a
	// NEW BGP speaker MUST send the AS path information in the AS_PATH
	// attribute encoded with two-octet AS numbers." A block can be wider or
	// narrower than its destination: `update hex` labels every block four-octet,
	// and the export input of a replay keeps the width of the session it was
	// first sent on, which a peer-up replay restates on a session that may have
	// negotiated the other one.
	//
	// Presence is answered without decoding. prependApplies settles every reason a
	// prepend cannot apply first: parsing on a route that will keep its path
	// verbatim -- every internal peer and every RS-client of the block's own
	// width -- is an allocation per route for an answer nobody reads.
	_, _, _, hadASPath := attribute.AttrFind(base, attribute.AttrASPath)
	if !hadASPath && batch.Attrs != nil {
		hadASPath = batch.Attrs.ToASPath() != nil
	}
	// A two-octet base is read as the four-octet truth it stands for
	// (twoOctetBaseTruth), so what is re-encoded below is the real path and the
	// real aggregating node, never their AS_TRANS placeholders.
	twoOctetBase := srcKnown && !srcASN4
	var basePath *attribute.ASPath
	var baseAggregator *attribute.Aggregator
	if twoOctetBase {
		basePath, baseAggregator = twoOctetBaseTruth(base)
	}
	widthDiffers := srcKnown && srcASN4 != facts.asn4
	var emittedASPath *attribute.ASPath
	if hadASPath {
		prependOwed := a.prependApplies(facts.isIBGP, facts.rsClient, srcKnown, facts.prepend.primary)
		existingASPath := basePath
		decodeOwed := prependOwed || widthDiffers
		if decodeOwed && !twoOctetBase {
			existingASPath = baseASPath(base, srcASN4)
		}
		if existingASPath == nil && batch.Attrs != nil {
			existingASPath = batch.Attrs.ToASPath()
		}
		if !facts.isIBGP && !facts.rsClient && facts.prepend.primary != 0 && (!srcKnown || existingASPath == nil) {
			skippedPrepend = true
		}
		if prependOwed {
			emittedASPath = a.announceASPathRewrite(existingASPath, facts.isIBGP, facts.rsClient, srcKnown, facts.prepend)
		}
		if emittedASPath == nil && widthDiffers {
			emittedASPath = existingASPath
			if emittedASPath == nil {
				// The block's AS_PATH does not read at its own width, so no
				// encoding of it for this destination exists. Copying it would
				// hand the peer a path framed for another session.
				plan.fail("AS_PATH cannot be re-encoded for the destination's AS number width", nil)
			}
		}
	}

	// RFC 4271 Section 5.1.5, the prohibition half. localPrefAllowedTo
	// (forward_local_pref.go) owns the answer and the confederation exception, so
	// this rail and the two forward rails cannot disagree about it -- which they
	// did until 2026-08-04, when only this one stripped.
	localPrefAllowed := localPrefAllowedTo(facts.isIBGP)

	// The Builder's attributes, in the ascending order AppendAttributes declares.
	for _, attr := range builderAttrs {
		if attr.Code() == attribute.AttrASPath && emittedASPath != nil {
			continue // the re-encoded path replaces it below, under the destination context
		}
		if attr.Code() == attribute.AttrLocalPref && !localPrefAllowed {
			continue // Section 5.1.5, above
		}
		if attr.Code() == attribute.AttrAggregator {
			// RFC 4271 Section 5.1.7; RFC 6793 Section 4.2.2: encode AGGREGATOR in
			// the destination peer's AS width (6 octets for 2-octet peers, 8 octets
			// for 4-octet peers) and emit AS4_AGGREGATOR when a 4-octet ASN exceeds
			// 65535 toward a 2-octet peer.
			plan.add(attr, dstCtx)
			if !facts.asn4 {
				if agg, ok := attr.(*attribute.Aggregator); ok && agg.ASN > 65535 {
					plan.add(&attribute.AS4Aggregator{ASN: agg.ASN, Address: agg.Address}, nil)
				}
			}
			continue
		}
		plan.add(attr, nil)
	}
	if srcASN4 && !facts.asn4 {
		// RFC 4271 Section 5.1.7; RFC 6793 Section 4.2.2: wire-backed batches
		// (including `update text` via ParseUpdateText -> DispatchNLRIGroups)
		// carry 4-octet AGGREGATOR in base. Transcode to 6-octet AGGREGATOR
		// (with AS_TRANS + AS4_AGGREGATOR when ASN > 65535) for 2-octet peers.
		if _, _, aggRaw, found := attribute.AttrFind(base, attribute.AttrAggregator); found && len(aggRaw) == 8 {
			if agg, err := attribute.ParseAggregator(aggRaw, true); err == nil {
				plan.add(agg, dstCtx)
				if agg.ASN > 65535 {
					plan.add(&attribute.AS4Aggregator{ASN: agg.ASN, Address: agg.Address}, nil)
				}
			}
		}
	}
	if twoOctetBase && facts.asn4 {
		// RFC 6793 Section 4.1: "The new attributes, AS4_PATH and
		// AS4_AGGREGATOR, MUST NOT be carried in an UPDATE message between NEW
		// BGP speakers." The aggregating node a two-octet base states across
		// AGGREGATOR and AS4_AGGREGATOR is sent as one four-octet AGGREGATOR.
		if baseAggregator != nil {
			plan.add(baseAggregator, dstCtx)
		}
		if _, _, _, found := attribute.AttrFind(base, attribute.AttrAS4Aggregator); found {
			plan.drop(uint8(attribute.AttrAS4Aggregator))
		}
	}
	if emittedASPath != nil {
		// A caller's own AS4_PATH beside a four-octet block: checked before the
		// AS_PATH is planned, and after the Builder's attributes were.
		callerAS4Path := srcASN4 && hasCode(attribute.AttrAS4Path)
		plan.add(emittedASPath, dstCtx)
		planASPathWidth(plan, emittedASPath, base, facts.asn4, srcASN4, callerAS4Path)
	}

	// RFC 4271 Section 5.1.1 and Section 5.1.2: ORIGIN and AS_PATH are well-known
	// mandatory. Synthesize whichever the caller did not supply.
	if !hasCode(attribute.AttrOrigin) {
		plan.add(attribute.OriginIGP, nil)
	}
	if !hadASPath {
		// Three AS numbers at most: the local-as prepend contributes two toward a
		// migrating peer, and an origin-as adds one behind them.
		var scratch [3]uint32
		asns := announceASPathASNs(scratch[:0], facts.isIBGP, facts.prepend, batch.OriginAS)
		synth := plan.asPathFor(asns)
		plan.add(synth, dstCtx)

		// RFC 6793 Section 4.2.2: a NEW speaker whose two-octet AS_PATH had to carry
		// AS_TRANS MUST also send the four-octet AS4_PATH. Derived from the SAME
		// announceASPathASNs sequence the AS_PATH above encoded, so the two cannot
		// disagree. Only when this rail synthesized the path: a verbatim AS_PATH owns
		// its own encoding.
		if !facts.asn4 && anyNonMappableAS(asns) {
			plan.add(plan.as4PathFor(synth.Segments), nil)
		}
	}

	_, hasRawMP, _ := replayInputMPNextHop(batch)
	switch {
	case batch.Family == family.IPv4Unicast && (hasRawMP || !inlineIPv4Unicast(batch.Family, facts.nextHop)):
		// RFC 8950 Section 3: the IPv6 next hop (or recorded MP next-hop field)
		// travels in MP_REACH_NLRI, which buildBatchAnnounceUpdate contributes.
		// RFC 4760 Section 3: "An UPDATE message that carries no NLRI, other
		// than the one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry
		// the NEXT_HOP attribute." A relayed/replayed base can carry one, so it
		// is dropped.
		if _, _, _, found := attribute.AttrFind(base, attribute.AttrNextHop); found {
			plan.drop(uint8(attribute.AttrNextHop))
		}
	case batch.Family == family.IPv4Unicast:
		// Write exactly one NEXT_HOP, the authoritative resolved address. The base may
		// already carry one -- a relayed/replayed route stores the full received block,
		// NEXT_HOP included -- and a contribution REPLACES it rather than adding a
		// second, which FRR and others treat as a withdraw (RFC 7606 Section 3(g)).
		//
		// Guard on validity and fail closed. resolveNextHop (peer.go) checks only an
		// explicit next-hop's family against the negotiated Extended Next Hop pairs --
		// it deliberately returns an invalid Addr as configured
		// (see TestResolveNextHop_ExplicitInvalid) -- and an invalid
		// Addr encodes as a zero-LENGTH NEXT_HOP value (attribute/simple.go). If
		// the next hop is invalid, leave the base's own NEXT_HOP alone rather than replace a
		// good address with a malformed one.
		if facts.nextHop.IsValid() {
			plan.add(plan.nextHopFor(facts.nextHop), nil)
		}
	default:
		// Every other family carries its routes, and its next hop, in MP_REACH_NLRI
		// alone. RFC 4760 Section 3: "An UPDATE message that carries no NLRI, other
		// than the one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the
		// NEXT_HOP attribute." ExaBGP 6.0 sends none, and neither does the config
		// rail (message builders, nlri/mvpn, nlri/mup).
	}

	// RFC 4271 Section 5.1.5, the obligation half: LOCAL_PREF SHALL be included in
	// every UPDATE toward an internal peer, so one is synthesized when the caller
	// supplied none. A caller-supplied value wins.
	//
	// The prohibition half is the strip. Until 2026-08-01 this rail only ever ADDED
	// the attribute: the caller's block was copied verbatim, so an operator-supplied
	// local-preference crossed the AS boundary on every announce to an external peer
	// that had finished its initial sync. The queued rail writes LOCAL_PREF only
	// under `if isIBGP` and was right; this makes the two agree by construction
	// rather than leaving the answer to Peer.shouldQueue.
	switch {
	case localPrefAllowed:
		if !hasCode(attribute.AttrLocalPref) {
			plan.add(attribute.LocalPref(100), nil)
		}
	default:
		if _, _, _, found := attribute.AttrFind(base, attribute.AttrLocalPref); found {
			plan.drop(uint8(attribute.AttrLocalPref))
		}
	}

	// RFC 8669 Section 8: "The propagation to other ASes MUST be explicitly
	// configured." prefixSIDAllowedTo (forward_prefix_sid.go) owns the answer, and
	// asking it here is what stops this rail from disagreeing with the four that
	// already asked -- the disagreement LOCAL_PREF above cost this same function in
	// August. propagatePrefixSID is the operator's leaf, so an internal destination
	// keeps the attribute whatever the leaf says, by construction rather than by
	// the caller getting it right.
	//
	// Only the BASE can carry a Prefix-SID on this rail: nothing above contributes
	// code 40, and a Builder has no setter for it, so a Builder's Prefix-SID can
	// only arrive as pre-encoded wire in RawWire, which IS the base
	// (attribute.Builder.AppendAttributes). The presence test keeps a destination
	// that was never sent one off the plan, exactly as the LOCAL_PREF strip does.
	if !prefixSIDAllowedTo(facts.isIBGP, facts.propagatePrefixSID) {
		if _, _, _, found := attribute.AttrFind(base, attribute.AttrPrefixSID); found {
			plan.drop(uint8(attribute.AttrPrefixSID))
		}
	}

	return base, skippedPrepend
}

// writeBatchNLRI writes every NLRI of a batch into nlriBuf, in order, and returns
// the bytes written -- or -1, having written nothing past the last whole NLRI,
// when they do not all fit.
//
// The bound is the other half of the announce writer's region bound. Both build buffers come
// from getBuildBuf, so both are backing[off:off+4096] out of a 128-slot slab whose
// CAP runs into the next peer's buffer (session.go); but where an oversize
// ATTRIBUTE block silently walked into the neighbor, an oversize NLRI block took
// the daemon down: nlri.WriteNLRI ends in an index expression (INET.WriteTo writes
// buf[pos] directly, and WriteNLRI's ADD-PATH path-id is a PutUint32), so it
// panics at len rather than clamping at cap. 250 IPv6 /128s or 820 IPv4 /32s in
// one `update ... nlri add` is enough, and nothing upstream caps the count --
// parseWireAttrSection (plugins/cmd/update/update_wire.go) bounds neither the
// token count nor the hex length.
//
// LenWithContext is the size WriteNLRI writes: for INET it is the same
// 1+PrefixBytes(bits) (+4 with ADD-PATH), and for WireNLRI it is len(data) either
// way. TestNLRILenMatchesWriteNLRI pins that identity, because a Len() that
// under-reports what WriteTo writes would re-open the panic through this guard.
func writeBatchNLRI(nlriBuf []byte, nlris []nlri.NLRI, addPath bool) int {
	off := 0
	for _, n := range nlris {
		need := nlri.LenWithContext(n, addPath)
		if need < 0 || off+need > len(nlriBuf) {
			return -1
		}
		off += nlri.WriteNLRI(n, nlriBuf, off, addPath)
	}
	return off
}

// errAnnounceTooLarge is what a caller reports when buildBatchAnnounceUpdate could
// not encode the batch into its pooled build buffer.
var errAnnounceTooLarge = errors.New("announce attributes exceed the build buffer; split the batch into smaller announcements")

// errAnnounceNextHopUnencodable reports an absent required next hop or an
// unusable IPv6-unicast address role. Neither can carry this batch's prefixes.
//
// Separate from errAnnounceTooLarge because the operator action differs: nothing
// about the batch size would help, and the next hop is what must change
// (ai/rules/cli.md).
//
// Ordinary IPv6 unicast checks address roles as well as presence. Other
// families retain their own next-hop contracts.
var errAnnounceNextHopUnencodable = errors.New("announce next-hop is absent or unusable; set a usable next-hop for this announcement")

// errStaleReadvertiseWithheld is the shared cause of an LLGR stale re-advertise
// (RFC 9494) that this speaker could not carry out for a destination peer. The
// route is withheld fail-closed: what the readvertise decision turns on is the
// destination's LLGR capability, and nothing may be advertised on a guess at it.
//
// Separate from route.ErrNoPeersAcceptedFamily because that cause is untrue here
// -- the family IS negotiated -- and callers downgrade it to a warning on the
// strength of it (ai/rules/cli.md, and ai/rules/evidence.md: a guard that cannot
// deny must speak).
//
// Never returned bare. The two wrapped errors below name what actually happened,
// because the operator action differs, and one errors.Is on this sentinel still
// catches the pair.
var errStaleReadvertiseWithheld = errors.New("stale re-advertise withheld the route")

// errStaleReadvertiseFilterFailed: a readvertise filter of the peer's export
// chain could not answer (its plugin's call failed, or the plugin is gone),
// so nothing was decided for this peer. A plugin fault.
var errStaleReadvertiseFilterFailed = fmt.Errorf("%w: a readvertise filter could not answer", errStaleReadvertiseWithheld)

// errStaleReadvertiseBuildFailed: a filter decided, and buildModifiedPayload
// could not encode the modifications it asked for. Not a filter failure -- the
// depreferenced UPDATE body is what could not be produced. The build's own named
// reason is counted and logged at its producer (recordModifyFailureAddr); this
// error is the caller-facing half.
var errStaleReadvertiseBuildFailed = fmt.Errorf("%w: the modified UPDATE body could not be built", errStaleReadvertiseWithheld)

// errWithdrawTooLarge is the withdraw-rail sibling: buildBatchWithdrawUpdate could
// not encode the batch's NLRIs (or the MP_UNREACH_NLRI carrying them) into its
// pooled build buffer. Separate from errAnnounceTooLarge so the operator-facing
// cause names the operation that actually failed (ai/rules/cli.md).
var errWithdrawTooLarge = errors.New("withdraw NLRIs exceed the build buffer; split the batch into smaller withdrawals")

// logAnnounceTooLarge records a rejected announce. This is the "or say something"
// half of the announce writer's fail-closed guard: the build is abandoned
// rather than truncated, so without this line an operator would see routes simply
// not arrive. The plugin that issued the command also sees it -- AnnounceNLRIBatch
// returns errAnnounceTooLarge, which DispatchNLRIGroups turns into a StatusError
// response -- so the failure is observable from both ends
// (ai/rules/evidence.md, ai/rules/cli.md).
func logAnnounceTooLarge(batch *bgptypes.NLRIBatch, bufLen int, stage string) {
	// Counted as well as logged. The route not arriving is the whole symptom, and
	// a Warn line is not something an operator can alert on
	// (announce_metrics.go).
	recordAnnounceDroppedOversize(announceRailBatch, stage)
	routesLogger().Warn("announce rejected: attributes do not fit the build buffer",
		"code", codeDoctorBGPRouteNotSent,
		"family", batch.Family, "nlri-count", len(batch.NLRIs),
		"buffer-bytes", bufLen, "stage", stage,
		"action", "route not sent to this peer; send fewer prefixes per announce")
}

// logAnnounceNextHopUnencodable records an announce refused because its next hop
// has no MP_REACH_NLRI wire form.
//
// This is the "or say something" half of the second fail-closed guard on the
// batch rail. The build is abandoned before a single octet is written, so no
// desynchronised attribute leaves this speaker; without this line the route would
// simply not arrive. The plugin that issued the command sees it too, because
// AnnounceNLRIBatch returns errAnnounceNextHopUnencodable and DispatchNLRIGroups
// turns that into a StatusError response (ai/rules/evidence.md, ai/rules/cli.md).
func logAnnounceNextHopUnencodable(batch *bgptypes.NLRIBatch, nextHop netip.Addr, cause error) {
	routesLogger().Warn("announce rejected: next-hop is absent or unusable",
		"code", codeDoctorBGPRouteNotSent,
		"family", batch.Family, "nlri-count", len(batch.NLRIs),
		"next-hop", nextHop, "error", cause,
		"action", "route not sent to this peer; set a usable next-hop for this announcement")
}

// announceASPathASNs appends to dst, and returns, the AS_PATH ASN sequence this
// builder synthesizes for an announce that does not carry a verbatim AS_PATH:
//
//   - origin-as (originAS != 0): [originAS] for iBGP, the local prepend then
//     originAS for eBGP -- the normal export rule, so a real eBGP peer sees a
//     well-formed first AS (enforce-first-as).
//   - plain export (originAS == 0): empty for iBGP, the local prepend for eBGP.
//
// The local prepend is ONE AS number for an ordinary peer and TWO toward a peer
// carrying a local-as override with no "Replace Old AS", which is RFC 7705
// Section 3.3: the speaker "SHOULD first append the globally configured ASN to
// the AS_PATH immediately followed by the 'Local AS' value". A route ze
// ORIGINATES is the case this rail owns, and until 2026-09-05 it prepended the
// override alone, so `local-as` behaved as `replace-as` here and the two options
// were indistinguishable on this rail exactly as they had been on the forward
// one.
//
// dst is normally a stack-allocated scratch array (the sequence is at most three
// ASNs) so the announce path stays allocation-free. This is the single source of
// the synthesized AS_PATH shape, shared by writeASPath (which two-octet-encodes
// it, mapping a non-mappable AS to AS_TRANS) and writeAnnounceAS4Path (which
// four-octet-encodes the same sequence into an AS4_PATH when that mapping happens
// toward an OLD peer), so the AS_PATH and AS4_PATH can never disagree.
func announceASPathASNs(dst []uint32, isIBGP bool, prepend localASPrepend, originAS uint32) []uint32 {
	if originAS != 0 {
		if !isIBGP {
			dst = prepend.asns(dst)
		}
		return append(dst, originAS)
	}
	if isIBGP {
		return dst // empty AS_PATH
	}
	return prepend.asns(dst)
}

// buildBatchWithdrawUpdate builds an UPDATE message for withdrawing a batch of NLRIs.
// attrBuf and nlriBuf are caller-provided buffers (from getBuildBuf, session.go).
// RFC 4271 Section 4.3: Withdrawn Routes field.
// RFC 4760: MP_UNREACH_NLRI for non-IPv4-unicast families.
//
// The withdrawal carries the attributes the CALLER named, and UNICAST carries
// none. RFC 4760 Section 4: "An UPDATE message that contains the MP_UNREACH_NLRI
// is not required to carry any other path attributes", so both shapes are
// conformant and the family decides which one this speaker sends.
//
// Until 2026-09-06 every withdrawal took the bare shape, so
// `send bgp <selector> update text <attributes> mp <family> del <nlri>` (then
// spelled `nlri <family> del`) acknowledged attributes that never reached the
// wire, and an operator could not tell that from having asked for none
// (ai/rules/principles.md).
//
// Unicast is bare because RFC 4271 Section 4.3 gives the Withdrawn Routes field
// no attributes, and the IPv6 unicast withdrawal is the SAME withdrawal in the
// RFC 4760 encoding. Sending the two different blocks would make the AFI decide
// what an operator's `withdraw <prefix> next-hop X local-preference 200` means.
// ExaBGP splits them at the same seam, and the ported fixtures pin both halves:
// api-ipv6.ci withdraws an IPv6 unicast prefix that named a next hop and a
// local-preference and carries nothing, while api-flow.ci withdraws a FlowSpec
// rule that named neither and carries ORIGIN, AS_PATH and LOCAL_PREF.
//
// What every other family carries is planBatchAttrs's answer, which is the
// announce rail's answer: the caller's block, plus the RFC 4271 Section 4.3
// well-known mandatory ORIGIN and AS_PATH, plus the Section 5.1.5 LOCAL_PREF
// toward an internal peer, plus the legacy NEXT_HOP where the family carries one.
//
// Returns nil when the batch does not fit its pooled build buffers, exactly as
// buildBatchAnnounceUpdate does. The withdraw rail carried the SAME two unbounded
// writes the announce rail did: an NLRI loop that panics past len (WriteNLRI ends
// in an index expression), and an MP_UNREACH_NLRI whose declared length comes from
// Len() while its value copy clamps, so an oversize batch produced an attribute
// claiming more octets than it contained. A short withdraw is not a lesser failure
// than a short announce -- the peer keeps forwarding to prefixes it was never told
// about.
//
// facts is this rail's grouping key as well, so the announce builder's rule
// holds here: a per-peer value that changes the bytes is an announceFacts field,
// never a new parameter. TestAnnounceBuildersTakePerPeerInputOnlyAsAnnounceFacts
// pins this signature too.
func (a *reactorAPIAdapter) buildBatchWithdrawUpdate(attrBuf, nlriBuf []byte, batch *bgptypes.NLRIBatch, facts announceFacts) *message.Update {
	update, stage := a.writeBatchWithdrawUpdate(attrBuf, nlriBuf, batch, facts)
	if update == nil {
		logWithdrawRefusal(batch, stage, len(attrBuf), len(nlriBuf))
	}
	return update
}

// The buffer a withdrawal build did not fit, as writeBatchWithdrawUpdate
// answers it and logWithdrawTooLarge names it: the NLRI buffer, or the
// attribute buffer holding an IPv6 unicast MP_UNREACH_NLRI or another family's
// planned attributes.
const (
	withdrawStageNLRI       = "nlri"
	withdrawStageMPUnreach  = "mp-unreach"
	withdrawStageAttributes = "attributes"
)

// logWithdrawRefusal logs the refusal writeBatchWithdrawUpdate answered with
// stage, naming the size of the buffer that stage filled.
func logWithdrawRefusal(batch *bgptypes.NLRIBatch, stage string, attrOctets, nlriOctets int) {
	if stage == withdrawStageNLRI {
		logWithdrawTooLarge(batch, nlriOctets, stage)
		return
	}
	logWithdrawTooLarge(batch, attrOctets, stage)
}

// writeBatchWithdrawUpdate is buildBatchWithdrawUpdate without the log line: it
// answers a nil update and the stage whose buffer the batch did not fit, and
// the caller logs the build it keeps (logWithdrawRefusal). A caller that tries
// a larger build first (Peer.sendQueuedWithdrawalRun) then logs once. A non-nil
// update answers an empty stage.
func (a *reactorAPIAdapter) writeBatchWithdrawUpdate(attrBuf, nlriBuf []byte, batch *bgptypes.NLRIBatch, facts announceFacts) (*message.Update, string) {
	// Write NLRIs into caller-provided buffer
	nlriOff := writeBatchNLRI(nlriBuf, batch.NLRIs, facts.addPath)
	if nlriOff < 0 {
		return nil, withdrawStageNLRI
	}
	nlriBytes := nlriBuf[:nlriOff]

	if batch.Family == (family.IPv4Unicast) {
		// IPv4 unicast: Use WithdrawnRoutes field, which RFC 4271 Section 4.3 gives
		// no attributes of its own. api-healthcheck-withdraw.ci pins the empty block
		// for a withdrawal that named `next-hop self`.
		return &message.Update{
			WithdrawnRoutes: nlriBytes,
		}, ""
	}

	// Non-IPv4 unicast: Use MP_UNREACH_NLRI (RFC 4760)
	mpUnreach := &attribute.MPUnreachNLRI{
		AFI:  attribute.AFI(batch.Family.AFI),
		SAFI: attribute.SAFI(batch.Family.SAFI),
		NLRI: nlriBytes,
	}

	if batch.Family.SAFI == family.SAFIUnicast {
		// IPv6 unicast: the same withdrawal the IPv4 branch above writes into the
		// Withdrawn Routes field, so it carries the same attributes -- none. This is
		// also the cheapest shape, and it is the one every large withdrawal takes
		// (ai/rules/performance.md).
		if attribute.AttrWireLen(mpUnreach) > len(attrBuf) {
			return nil, withdrawStageMPUnreach
		}
		attrLen := attribute.WriteAttrTo(mpUnreach, attrBuf, 0)
		return &message.Update{
			PathAttributes: attrBuf[:attrLen],
		}, ""
	}

	plan := getAnnouncePlan()
	defer putAnnouncePlan(plan)

	base, _ := a.planBatchAttrs(plan, batch, facts)
	plan.add(mpUnreach, nil)

	n, ok := plan.emit(base, attrBuf)
	// refuse-by-default: guards sendStaleWithdrawal -- returns nil and the refused stage, which buildBatchWithdrawUpdate logs, so callers report errWithdrawTooLarge
	if !ok {
		// Every refusal reachable here is a size refusal. The one cause that is not,
		// an attribute with no wire form, would belong to a NEXT_HOP, and
		// planBatchAttrs contributes none for a family carried in MP_UNREACH_NLRI
		// (buildBatchAnnounceUpdate carries the same reasoning for MP_REACH_NLRI,
		// where the address is the operator's to fix).
		return nil, withdrawStageAttributes
	}
	return &message.Update{
		PathAttributes: attrBuf[:n],
	}, ""
}

// errQueuedWithdrawalShape refuses a withdrawal queued with no command to frame
// it from: the drain would have to invent its attributes.
var errQueuedWithdrawalShape = errors.New("BUG: a queued withdrawal names no command to frame it from")

// queuedWithdrawal is the command a withdrawal waiting on a peer's opQueue came
// from. Peer.shouldQueue sends the API rail's withdrawal to the queue while the
// peer's initial sync runs, and the drain sends it once that sync is done.
//
// It exists so the queued withdrawal and the direct one are the SAME UPDATE.
// Until 2026-10-25 the queue held the NLRI alone and the drain framed a bare
// MP_UNREACH_NLRI (buildWithdrawNLRI), while the direct write carried what
// buildBatchWithdrawUpdate plans. One command then reached the wire in two
// shapes, chosen by whether it arrived before or after the initial sync ended:
// test/plugin/update-text-sr-policy-addpath.ci saw the bare one on a loaded CI
// host. RFC 4760 Section 4: "An UPDATE message that contains the MP_UNREACH_NLRI
// is not required to carry any other path attributes", so both shapes conform,
// and the command, not the timing, decides which one is sent.
//
// batch is the whole command: its family, its attributes and its NLRIs, in
// order. One value serves every NLRI the call queued, and each queue entry
// names its own NLRI by position (peerOp.Index), so a drain frames a run of the
// command's entries from a slice of batch.NLRIs with no copy
// (Peer.sendQueuedWithdrawalRun). The facts are taken at drain time, from the
// session that sends it, as a queued announce resolves its next hop
// (queueAnnounceForPeer). Immutable once queued.
type queuedWithdrawal struct {
	adapter *reactorAPIAdapter
	batch   bgptypes.NLRIBatch
	// registryRetirement is the same private restriction carried by direct
	// sends, captured only from the accepted-entry context before queueing.
	// The shared shape is immutable; each drained NLRI keeps this restriction.
	registryRetirement bool
	// endsParticipant is fwdItem.endsParticipant, kept for the drain.
	endsParticipant bool
}

// errQueuedWithdrawalNoSession reports a drain that found no negotiated
// capabilities to frame a queued withdrawal against.
var errQueuedWithdrawalNoSession = errors.New("queued withdrawal not sent: the peer has no negotiated session to frame it for")

// logWithdrawTooLarge records a rejected withdraw: the "or say something" half of
// buildBatchWithdrawUpdate's guard. WithdrawNLRIBatch also returns
// errWithdrawTooLarge to the issuing plugin, so a withdrawal that never reached
// the wire is visible from both ends (ai/rules/evidence.md).
func logWithdrawTooLarge(batch *bgptypes.NLRIBatch, bufLen int, stage string) {
	routesLogger().Warn("withdraw rejected: NLRIs do not fit the build buffer",
		"code", codeDoctorBGPRouteNotSent,
		"family", batch.Family, "nlri-count", len(batch.NLRIs),
		"buffer-bytes", bufLen, "stage", stage,
		"action", "routes not withdrawn from this peer; send fewer prefixes per withdrawal")
}

// SendRoutes sends routes directly to matching peers using CommitService.
// It is used for named commits, and it builds and sends inside this call: the
// engine holds no Adj-RIB-Out to queue into.
//
// sender is who commits: an attached process, or the operator. It is gated on
// `send [ update ]`: a named commit announces routes, withdraws
// them and can close with an End-of-RIB marker, and all three are UPDATEs.
//
// Every count in the result is DERIVED from the loop below: one row per matched
// peer holding what that peer's own sends returned, and the totals summed from
// the rows. Nothing is assigned from a queue length, because three outcomes in
// this loop -- a peer that is not established, a commit that stops part way, and
// a family the build buffer refuses -- each leave a peer short of the queue
// while the queue length says otherwise (ai/rules/principles.md).
func (a *reactorAPIAdapter) SendRoutes(sel *selector.Selector, routes []*rib.Route, withdrawals []nlri.NLRI, sendEOR bool, sender plugin.Sender) (bgptypes.TransactionResult, error) {
	a.r.mu.RLock()
	peers, permErr := a.getMatchingPeersSel(sel, announceOrigin(sender), permissionRoutes{routes: len(routes) + len(withdrawals)})
	a.r.mu.RUnlock()
	if permErr != nil {
		return bgptypes.TransactionResult{}, permErr
	}
	if len(peers) == 0 {
		return bgptypes.TransactionResult{}, errors.New("no peers match selector")
	}

	// Collect families for EOR (from both routes and withdrawals)
	seen := make(map[family.Family]bool)
	for _, r := range routes {
		seen[r.NLRI().Family()] = true
	}
	for _, n := range withdrawals {
		seen[n.Family()] = true
	}
	families := make([]family.Family, 0, len(seen))
	for f := range seen {
		families = append(families, f)
	}

	result := bgptypes.TransactionResult{
		RoutesQueued:      len(routes),
		WithdrawalsQueued: len(withdrawals),
		EORRequested:      sendEOR,
		Peers:             make([]bgptypes.PeerCommitResult, 0, len(peers)),
	}

	for _, peer := range peers {
		row := a.commitToPeer(peer, routes, withdrawals, families, sendEOR)
		result.RoutesAnnounced += row.RoutesAnnounced
		result.RoutesWithdrawn += row.RoutesWithdrawn
		result.UpdatesSent += row.UpdatesSent
		result.EORSent += row.EORSent
		result.Peers = append(result.Peers, row)
	}

	// Build family strings for result
	familyStrs := make([]string, len(families))
	for i, f := range families {
		familyStrs[i] = f.String()
	}
	result.Families = familyStrs

	return result, nil
}

// commitToPeer runs one matched peer's half of a named commit and states what
// that peer took.
//
// Build refusals remain family-scoped and leave a reason on the row. Final
// policy output can split or change direction, so accepted messages and routes
// remain counted even beside a later send error. Each input half judges its
// own shortfall; output from the other half cannot hide a refusal.
func (a *reactorAPIAdapter) commitToPeer(peer *Peer, routes []*rib.Route, withdrawals []nlri.NLRI, families []family.Family, sendEOR bool) bgptypes.PeerCommitResult {
	settings := peer.Settings()
	row := bgptypes.PeerCommitResult{
		Name:    settings.Name,
		Address: peer.addrString,
		State:   peer.State().String(),
	}

	// The encoding context is stored at Established and nowhere else
	// (setEncodingContexts, peer.go), so a nil one IS the not-established case.
	ctx := peer.sendContext()
	if ctx == nil {
		row.Reasons = append(row.Reasons, bgptypes.CommitReasonNotEstablished)
		return row
	}

	if len(withdrawals) > 0 {
		outcome := a.sendWithdrawals(peer, withdrawals)
		row.UpdatesSent += int(outcome.counts.updates)
		row.RoutesAnnounced += int(outcome.counts.announcedRoutes)
		row.RoutesWithdrawn += int(outcome.counts.withdrawnRoutes)
		if outcome.refused > 0 {
			row.Reasons = append(row.Reasons, bgptypes.CommitReasonWithdrawRefused)
		}
		if outcome.failed > 0 {
			row.Reasons = append(row.Reasons, bgptypes.CommitReasonSendFailed)
		}
	}
	if len(routes) > 0 {
		// Two-level grouping precedes final policy growth and wire splitting.
		sender := commitUpdateSender{peer: peer}
		cs := rib.NewCommitService(&sender, ctx, true)

		// Final output can split, suppress or change direction after the input
		// groups were built. Retain the writer's actual counts beside an error;
		// CommitService's successful-input totals cannot describe that output.
		_, err := cs.Commit(routes, rib.CommitOptions{SendEOR: false})
		row.UpdatesSent += int(sender.counts.updates)
		row.RoutesAnnounced += int(sender.counts.announcedRoutes)
		row.RoutesWithdrawn += int(sender.counts.withdrawnRoutes)
		switch {
		case err != nil:
			row.Reasons = append(row.Reasons, bgptypes.CommitReasonAnnounceRefused)
		case int(sender.counts.announcedRoutes) < len(routes):
			// The session can withhold routes across commits as well as within
			// one batch. Report only paths actually accepted by its writer.
			row.Reasons = append(row.Reasons, bgptypes.CommitReasonRoutesDropped)
		}
	}

	if sendEOR {
		for _, f := range families {
			eor := message.BuildEOR(f)
			session := peer.currentSession()
			if session == nil {
				continue
			}
			if session.SendUpdate(eor) != nil {
				continue
			}
			peer.noteMarkerReadiness(session)
			peer.incrEORSent()
			row.UpdatesSent++
			row.EORSent++
		}
		if row.EORSent < len(families) {
			row.Reasons = append(row.Reasons, bgptypes.CommitReasonEORRefused)
		}
	}

	return row
}

// withdrawOutcome retains final accepted output independently of build and send
// refusals. Its zero value means no output and no refusals.
type withdrawOutcome struct {
	counts  updateSendCounts
	refused int // Families whose NLRIs or MP_UNREACH_NLRI did not fit the build buffer.
	failed  int // Families whose send returned an error, possibly after partial output.
}

// sendWithdrawals sends withdrawal UPDATE messages for the given NLRIs.
// Groups by family for efficient packing.
// RFC 7911: Uses WriteNLRI for ADD-PATH aware encoding.
//
// Building a family remains all-or-nothing. Sending its built UPDATE may produce
// multiple final messages or different route directions after export policy.
// The counted sender retains every accepted chunk, including those before an
// error; build refusals and send errors stay separate for the caller's reasons.
func (a *reactorAPIAdapter) sendWithdrawals(peer *Peer, withdrawals []nlri.NLRI) withdrawOutcome {
	var outcome withdrawOutcome
	if len(withdrawals) == 0 {
		return outcome
	}
	sender := commitUpdateSender{peer: peer}

	// Group withdrawals by family
	byFamily := make(map[family.Family][]nlri.NLRI)
	for _, n := range withdrawals {
		f := n.Family()
		byFamily[f] = append(byFamily[f], n)
	}

	ipv4Unicast := family.IPv4Unicast

	for fam, nlris := range byFamily {
		// RFC 7911: Get ADD-PATH encoding setting
		addPath := peer.addPathFor(fam)
		var update *message.Update

		// Write NLRIs into pooled buffer. Bounded for the same reason the batch
		// rails are: WriteNLRI panics past len(buf), and this loop is driven by a
		// caller-supplied withdrawal list of unbounded length.
		nlriHandle := getBuildBuf()
		off := writeBatchNLRI(nlriHandle.Buf, nlris, addPath)
		if off < 0 {
			// Logged AND counted. The Warn line is not something an operator
			// can act on mid-command, so the refusal also reaches the answer
			// through outcome.refused (commitToPeer).
			routesLogger().Warn("withdraw rejected: NLRIs do not fit the build buffer",
				"code", codeDoctorBGPRouteNotSent,
				"family", fam, "nlri-count", len(nlris), "buffer-bytes", len(nlriHandle.Buf),
				"stage", "send-routes",
				"action", "routes not withdrawn from this peer; send fewer prefixes per commit")
			putBuildBuf(nlriHandle)
			peer.recordOriginFailure(errWithdrawTooLarge, len(nlris))
			outcome.refused++
			continue
		}
		nlriBytes := nlriHandle.Buf[:off]

		if fam != ipv4Unicast {
			// Other families: use MP_UNREACH_NLRI attribute
			mpUnreach := &attribute.MPUnreachNLRI{
				AFI:  attribute.AFI(fam.AFI),
				SAFI: attribute.SAFI(fam.SAFI),
				NLRI: nlriBytes,
			}
			attrHandle := getBuildBuf()
			if attribute.AttrWireLen(mpUnreach) > len(attrHandle.Buf) {
				// The NLRI fitted its own slot but the attribute wrapping it does
				// not fit this one: WriteAttrTo would write a header declaring
				// more octets than the clamped value copy carries.
				routesLogger().Warn("withdraw rejected: MP_UNREACH_NLRI does not fit the build buffer",
					"code", codeDoctorBGPRouteNotSent,
					"family", fam, "nlri-count", len(nlris), "buffer-bytes", len(attrHandle.Buf),
					"stage", "send-routes",
					"action", "routes not withdrawn from this peer; send fewer prefixes per commit")
				putBuildBuf(attrHandle)
				putBuildBuf(nlriHandle)
				peer.recordOriginFailure(errWithdrawTooLarge, len(nlris))
				outcome.refused++
				continue
			}
			attrLen := attribute.WriteAttrTo(mpUnreach, attrHandle.Buf, 0)
			update = &message.Update{
				PathAttributes: attrHandle.Buf[:attrLen],
			}
			// Send then return attr buffer (nlri already copied into attrBuf by WriteAttrTo)
			if err := sender.SendUpdate(update); err != nil {
				peer.recordOriginRefusal(err, len(nlris)-sender.acceptedBeforeError, routeWriteFailed)
				outcome.failed++
			}
			putBuildBuf(attrHandle)
			putBuildBuf(nlriHandle)
			continue
		}

		// IPv4 unicast: use WithdrawnRoutes field
		update = &message.Update{
			WithdrawnRoutes: nlriBytes,
		}

		if err := sender.SendUpdate(update); err != nil {
			peer.recordOriginRefusal(err, len(nlris)-sender.acceptedBeforeError, routeWriteFailed)
			outcome.failed++
		}
		putBuildBuf(nlriHandle)
	}

	outcome.counts = sender.counts
	return outcome
}

// staleRouteRefused marks the failure of one stale unit that says nothing about
// the units behind it: Ze could not build that route or fit it in a message, and
// the withdrawal owed for it did not fail with the session or the export policy
// generation. The batch goes on after it (staleUnitRefused). Every other error
// stops the batch.
type staleRouteRefused struct {
	cause error
}

func (e *staleRouteRefused) Error() string { return e.cause.Error() }

func (e *staleRouteRefused) Unwrap() error { return e.cause }

// staleBatchRefusals keeps what a stale batch reports of the units it did not
// send, in constant space: a peer that takes one route per UPDATE can be refused
// every route of a large batch.
type staleBatchRefusals struct {
	first   error
	more    int
	stopped error
}

func (r *staleBatchRefusals) add(err error) {
	if r.first == nil {
		r.first = err
		return
	}
	r.more++
}

// err answers nil when every unit was sent. errors.Is finds the first refusal
// and the error that stopped the batch in it.
func (r *staleBatchRefusals) err() error {
	first := r.first
	if r.more > 0 {
		first = &staleRouteRefused{cause: fmt.Errorf("%w (and %d more refused)", r.first, r.more)}
	}
	return errors.Join(first, r.stopped)
}

// staleUnitRefused reports whether err refused one stale unit alone.
func staleUnitRefused(err error) bool {
	var refused *staleRouteRefused
	return errors.As(err, &refused)
}

// staleStopsBatch reports whether err, from one unit of batch, ends the batch. The
// routes behind a unit that a filter did not judge would normally meet the same
// filter. A refresh offers them all the same: some need no plugin, and it waits for a
// filter that hangs once (ReplayFilters).
func staleStopsBatch(batch *bgptypes.NLRIBatch, err error) bool {
	if staleUnitRefused(err) {
		return false
	}
	if batch.ReplayFilters == nil {
		return true
	}
	return !errors.Is(err, errStaleReadvertiseFilterFailed)
}

// refuseStaleRoute returns cause, the refusal of one stale unit, joined with
// owedErr, the failure of the withdrawal owed for it (nil when none failed). The
// answer is a staleRouteRefused unless owedErr failed with the session or the
// export policy generation.
func refuseStaleRoute(cause, owedErr error) error {
	if owedErr == nil {
		return &staleRouteRefused{cause: cause}
	}
	joined := errors.Join(cause, owedErr)
	if staleWithdrawalUnencodable(owedErr) {
		return &staleRouteRefused{cause: joined}
	}
	return joined
}

// staleWithdrawalUnencodable reports whether err, from sendStaleWithdrawal or
// sendStalePolicyRemovals, is about the bytes of that withdrawal alone.
func staleWithdrawalUnencodable(err error) bool {
	if errors.Is(err, errWithdrawTooLarge) {
		return true
	}
	return isRouteScopedSendError(err)
}

// sendStaleReadvertise handles one destination peer on a stale (LLGR) announce
// batch. It frames the batch as the announce rail frames it, and for each unit
// builds the announce, runs the registered readvertise egress filters (RFC 9494
// LLGR) with meta["stale"] and the peer as destination, then realizes
// the per-peer decision: withdrawal for a non-LLGR peer (mods.IsWithdraw), a
// depreferenced announce for a non-LLGR iBGP peer with `advertise-llgr-stale
// enable` (attribute mods), or the unchanged announce for an LLGR-capable peer.
// The filter chain here is ONLY the
// Readvertise-opted filters while the destination's export policy is the one that
// judged the original announce, so a readvertise does not re-apply OTC/community/
// policy that already ran. A route sent before that policy changed runs the whole
// chain (staleChainFor), since the policy that passed it is no longer the one in force.
//
// A whole-chain judgment that treats the routes of a unit differently has no one
// body to send (errStaleBatchDivided). It wrote nothing, so the loop judges the
// batch again from there one NLRI at a time, the framing of `group-updates false`.
//
// Returns (sent, failErr). sent counts the messages accepted for sending, which
// is one for a peer that groups updates, and one per NLRI for a peer carrying
// `group-updates false` or a batch the policy divided. failErr joins the error of
// every message that could not be carried out. A refusal of one route alone (staleRouteRefused) does not stop
// the batch, so sent can count messages beside a failErr. Any other failure stops
// it: the session, the export policy generation, or a filter that could not
// answer. A refresh goes on past the last one (staleStopsBatch). failErr exists so the caller does not report a defect in Ze as a peer
// that declined the family. A policy suppression yields (0, nil): that IS a
// decision.
func (a *reactorAPIAdapter) sendStaleReadvertise(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, nextHop netip.Addr, isIBGP bool, nc *NegotiatedCapabilities) (sent int, failErr error) {
	peer := target.peer
	facts := announceFactsFor(peer, batch.Family, nextHop, isIBGP, nc)
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, facts.extended))

	attrHandle := getBuildBuf()
	nlriHandle := getBuildBuf()
	defer putBuildBuf(attrHandle)
	defer putBuildBuf(nlriHandle)

	// The framing is the announce rail's, through the same nlriUnitLen: a peer
	// carrying `group-updates false` is re-advertised one prefix per UPDATE, and
	// the filter decides once for each of them.
	unitLen := nlriUnitLen(len(batch.NLRIs), facts.groupUpdates)

	// refused holds the first refusal, a count of the others, and the error that
	// stopped the batch. A refused route says nothing about the routes behind it,
	// which the peer still holds without the LLGR_STALE community, so the batch goes
	// on (staleRouteRefused).
	var refused staleBatchRefusals
	for off := 0; ; {
		if err := ctx.Err(); err != nil {
			refused.stopped = err
			break
		}
		end := min(off+unitLen, len(batch.NLRIs))
		unit := *batch
		unit.NLRIs = batch.NLRIs[off:end]

		unitSent, unitErr := a.sendStaleReadvertiseUnit(ctx, target, &unit, facts, maxMsgSize, attrHandle.Buf, nlriHandle.Buf)
		if errors.Is(unitErr, errStaleBatchDivided) {
			unitLen = 1 // a unit of one route is never divided (staleLossOf)
			continue
		}
		if unitErr != nil {
			if staleStopsBatch(batch, unitErr) {
				refused.stopped = unitErr
				break
			}
			refused.add(unitErr)
		}
		if unitSent {
			sent++
		}

		if end >= len(batch.NLRIs) {
			break
		}
		off = end
	}
	return sent, refused.err()
}

// sendStaleForwardWithoutOptedRail evaluates a received-rail stale batch on a
// destination that carries no readvertise-opted plugin filter, running the
// ordinary full forwarding transformation once over the recorded pre-policy
// input with the same pre-write exportGeneration check and bounded retry cap.
// A refused route does not stop the batch, and a batch the policy divides is judged
// again one route at a time, as in sendStaleReadvertise.
func (a *reactorAPIAdapter) sendStaleForwardWithoutOptedRail(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, nextHop netip.Addr, isIBGP bool, nc *NegotiatedCapabilities) (sent int, failErr error) {
	peer := target.peer
	facts := announceFactsFor(peer, batch.Family, nextHop, isIBGP, nc)
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, facts.extended))
	unitLen := nlriUnitLen(len(batch.NLRIs), facts.groupUpdates)

	// refused holds the first refusal, a count of the others, and the error that
	// stopped the batch. A refused route says nothing about the routes behind it,
	// which the peer still holds without the LLGR_STALE community, so the batch goes
	// on (staleRouteRefused).
	var refused staleBatchRefusals
	for off := 0; ; {
		if err := ctx.Err(); err != nil {
			refused.stopped = err
			break
		}
		end := min(off+unitLen, len(batch.NLRIs))
		unit := *batch
		unit.NLRIs = batch.NLRIs[off:end]

		unitSent, unitErr := a.sendStaleForwardUnitWithoutOpted(ctx, target, &unit, facts, maxMsgSize)
		if errors.Is(unitErr, errStaleBatchDivided) {
			unitLen = 1 // a unit of one route is never divided (staleLossOf)
			continue
		}
		if unitErr != nil {
			if staleStopsBatch(batch, unitErr) {
				refused.stopped = unitErr
				break
			}
			refused.add(unitErr)
		}
		if unitSent {
			sent++
		}
		if end >= len(batch.NLRIs) {
			break
		}
		off = end
	}
	return sent, refused.err()
}

// sendStaleForwardUnitWithoutOpted runs one received-rail stale unit through
// full ordinary forwarding policy (without an opted stale pass) under the
// bounded pre-write generation retry loop.
func (a *reactorAPIAdapter) sendStaleForwardUnitWithoutOpted(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, facts announceFacts, maxMsgSize int) (bool, error) {
	peer := target.peer
	for range staleExportRetryMax {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		chain := staleChainForBatch(peer, batch)
		chain.judgeAll = true
		target.exportGeneration = chain.generation
		target.scopeGeneration = peer.scopeGeneration.Load()
		target.checkExportGeneration = true
		outcome, finalBody, removals, err := a.evaluateStaleForwardWholeChain(peer, chain, batch, target.sender, batch.Stale, false)
		if err != nil {
			if outcome == staleBuildFailed {
				err = a.withdrawRefusedStale(ctx, target, batch, facts, maxMsgSize, chain, err)
			}
			if errors.Is(err, errExportGenerationChanged) {
				continue
			}
			return false, err
		}
		sent, err := a.applyStaleOutcome(ctx, target, batch, facts, maxMsgSize, chain, outcome, finalBody, removals, false)
		if errors.Is(err, errExportGenerationChanged) {
			continue
		}
		return sent, err
	}
	routesLogger().Warn("stale re-advertise withheld: export policy changed repeatedly before write admission",
		"code", codeDoctorBGPRouteNotSent,
		"fix", peerShowFix(peer.Settings().Address.String()),
		"peer", peer.Settings().Address,
		"attempts", staleExportRetryMax,
		"action", "route withheld fail-closed; retry refresh once policy reloads settle")
	return false, errStaleReadvertiseRetryExhausted
}

// sendStaleReadvertiseUnit runs the readvertise egress filters over ONE unit
// and carries out what they decided. attrBuf and nlriBuf are the caller's
// pooled build buffers, reused by every unit of the batch. When a concurrent
// export policy reload advances Peer.exportGeneration before writeMu admission
// (errExportGenerationChanged), the unit re-reads staleChainForBatch and
// re-decides outside writeMu up to staleExportRetryMax attempts before failing
// closed (D-5, AC-11).
func (a *reactorAPIAdapter) sendStaleReadvertiseUnit(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, facts announceFacts, maxMsgSize int, attrBuf, nlriBuf []byte) (sent bool, failErr error) {
	peer := target.peer
	for range staleExportRetryMax {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		unitSent, unitErr := a.sendStaleReadvertiseAttempt(ctx, target, batch, facts, maxMsgSize, attrBuf, nlriBuf)
		if errors.Is(unitErr, errExportGenerationChanged) {
			continue
		}
		return unitSent, unitErr
	}
	routesLogger().Warn("stale re-advertise withheld: export policy changed repeatedly before write admission",
		"code", codeDoctorBGPRouteNotSent,
		"fix", peerShowFix(peer.Settings().Address.String()),
		"peer", peer.Settings().Address,
		"attempts", staleExportRetryMax,
		"action", "route withheld fail-closed; retry refresh once policy reloads settle")
	return false, errStaleReadvertiseRetryExhausted
}

// sendStaleReadvertiseAttempt executes one decision-and-write attempt for a
// stale readvertise unit. Policy evaluation runs outside writeMu; the final
// prefiltered writer rechecks target.exportGeneration under writeMu and returns
// errExportGenerationChanged without emitting bytes when superseded (D-5, AC-11).
func (a *reactorAPIAdapter) sendStaleReadvertiseAttempt(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, facts announceFacts, maxMsgSize int, attrBuf, nlriBuf []byte) (bool, error) {
	peer := target.peer
	// By analogy with RFC 2918 Section 4 (runStaleChain): whole-chain stale
	// evaluation reads the producer's original pre-policy input, and a pending
	// denial restoration W always forces judgeAll even at unchanged generation.
	chain := staleChainForBatch(peer, batch)
	target.exportGeneration = chain.generation
	target.scopeGeneration = peer.scopeGeneration.Load()
	target.checkExportGeneration = true

	if chain.judgeAll && batch.PrePolicy.Rail == wireu.PrePolicyRailForward {
		outcome, finalBody, removals, err := a.evaluateStaleForwardWholeChain(peer, chain, batch, target.sender, batch.Stale, true)
		if err != nil {
			if outcome == staleBuildFailed {
				err = a.withdrawRefusedStale(ctx, target, batch, facts, maxMsgSize, chain, err)
			}
			return false, err
		}
		return a.applyStaleOutcome(ctx, target, batch, facts, maxMsgSize, chain, outcome, finalBody, removals, false)
	}

	var (
		update         *message.Update
		skippedPrepend bool
		buildErr       error
	)
	if chain.judgeAll && batch.PrePolicy.Rail == wireu.PrePolicyRailAnnounce {
		update, skippedPrepend, buildErr = a.buildStaleOriginatedPrePolicy(peer, target.session, batch, facts, attrBuf, nlriBuf)
	} else {
		update, skippedPrepend, buildErr = a.buildBatchAnnounceOutcome(attrBuf, nlriBuf, *batch, facts)
	}
	if skippedPrepend {
		peer.recordRefusal(prependSkipped, len(batch.NLRIs), refusalDetail{})
	}
	if update == nil {
		// The announce itself could not be encoded (already logged). Report the
		// builder's own cause rather than a family mismatch: the family IS
		// negotiated, and this rail sits beside one that reports the same reason.
		// The version the peer holds goes (RFC 4271 Section 9.1.3).
		return false, a.withdrawRefusedStale(ctx, target, batch, facts, maxMsgSize, chain, buildErr)
	}

	// Run the readvertise egress filters. LLGREgressFilter keys off meta["stale"]
	// and the destination peer's LLGR capability; it writes into mods.
	body := fwdPackUpdateBody(update)
	dest := filterapi.PeerFilterInfo{
		NetworkInstance: canonicalInstance(peer.Settings().NetworkInstance),
		PeerOwner:       peer.sourceOwner,
		ConnectionID:    connectionIDOf(target.session),
		Address:         peer.Settings().Address,
		PeerAS:          peer.PeerAS(), // guarded: dest may be a dynamic peer still resolving its ASN
		LocalAS:         facts.prepend.primary,
		// Name/GroupName complete the destination identity. The other six
		// PeerFilterInfo fills in this package carry them
		// (reactor_api_forward.go, reactor_api_forward_batch.go,
		// reactor_api_relay.go, peer_forward_facts.go, forward_rs.go,
		// reactor_notify.go); this readvertise rail was the one that did not,
		// so a filter that looks a peer up by name read a silent empty string
		// from here alone -- the zero-value trap of
		// ai/rules/evidence.md, and the same shape that let the OTC
		// gates go permissive on an unresolved lookup. Both are immutable
		// after peer construction (see forward_rs.go), so no lock is needed.
		Name:      peer.Settings().Name,
		GroupName: peer.Settings().GroupName,
		// RSClient and IsIBGP complete the session facts buildForwardFacts fills,
		// so a filter that opts into readvertise never reads a silent false here.
		RSClient: peer.Settings().RSClient,
		IsIBGP:   peer.IsIBGP(),
	}
	var meta map[string]any
	if chain.judgeAll && len(batch.PrePolicyMeta) != 0 {
		var metaErr error
		meta, metaErr = staleExportMetadata(batch.PrePolicyMeta, batch.Stale, false)
		if metaErr != nil {
			return false, metaErr
		}
	} else {
		meta = map[string]any{metaStaleKey: batch.Stale}
	}
	outcome, modified, removals := a.decideStaleReadvertiseWithMeta(dest, chain, body, meta)
	if modified != nil {
		body = modified
	}
	return a.applyStaleOutcome(ctx, target, batch, facts, maxMsgSize, chain, outcome, body, removals, true)
}

// withdrawRefusedStale withdraws the routes of a stale batch whose re-advertised
// form could not be built or does not fit the peer's maximum message size, and
// returns cause, joined with the withdrawal's own failure (refuseStaleRoute). The
// version the peer holds is the one the re-advertisement replaces, so it stays
// there without the LLGR_STALE community unless it is withdrawn.
//
// It sends nothing where sendStaleWithdrawal refuses the batch for having no sent
// receipt, nor for a pending restore, whose route the peer does not hold. An
// errExportGenerationChanged in the answer makes the caller decide again.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
func (a *reactorAPIAdapter) withdrawRefusedStale(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, facts announceFacts, maxMsgSize int, chain staleChain, cause error) error {
	if chain.pendingRestore {
		return refuseStaleRoute(cause, nil)
	}
	_, err := a.sendStaleWithdrawal(ctx, target, batch, facts, maxMsgSize, chain)
	return refuseStaleRoute(cause, err)
}

// withdrawDeniedStale withdraws the routes of a stale batch that export policy
// denied. sent counts a withdrawal accepted for sending. A pending restore names a
// route the peer does not hold, so its denial writes nothing.
func (a *reactorAPIAdapter) withdrawDeniedStale(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, facts announceFacts, maxMsgSize int, chain staleChain) (sent bool, err error) {
	if chain.pendingRestore {
		return false, nil
	}
	sent, err = a.sendStaleWithdrawal(ctx, target, batch, facts, maxMsgSize, chain)
	if staleWithdrawalUnencodable(err) {
		err = refuseStaleRoute(err, nil)
	}
	return sent, err
}

// applyStaleOutcome realizes one stale readvertise decision through the
// prefiltered writer, preserving the generation fence, pending-W no-withdrawal
// rule, and next-hop scope normalization.
func (a *reactorAPIAdapter) applyStaleOutcome(
	ctx context.Context,
	target announceTarget,
	batch *bgptypes.NLRIBatch,
	facts announceFacts,
	maxMsgSize int,
	chain staleChain,
	outcome staleOutcome,
	body []byte,
	removals [][]byte,
	normalizeNextHop bool,
) (bool, error) {
	peer := target.peer
	switch outcome {
	case staleFilterFailed:
		// A filter could not answer, so no decision exists for this peer.
		// Withheld fail-closed like a suppression, reported apart from one.
		return false, errStaleReadvertiseFilterFailed
	case staleBuildFailed:
		// The filter DID decide; realizing its decision failed. The version the
		// peer holds is therefore replaced and goes (RFC 4271 Section 9.1.3). It is
		// reported under its own cause, because the operator action differs: a
		// filter that cannot answer is a plugin fault, an unbuildable body is a
		// payload this speaker could not encode.
		return false, a.withdrawRefusedStale(ctx, target, batch, facts, maxMsgSize, chain, errStaleReadvertiseBuildFailed)
	case staleSuppress:
		if batch.ReplayFilters == nil {
			return false, nil // filter suppressed the route for this peer
		}
		// A refresh sends its EoRR next, and the peer then drops a route that did not
		// come again. So the rejection is written as the denial it is, as
		// handleReplayOffer reads it.
		return a.withdrawDeniedStale(ctx, target, batch, facts, maxMsgSize, chain)
	case staleDivided:
		return false, errStaleBatchDivided // the batch loop judges its routes one at a time
	case staleWithdraw:
		return a.withdrawDeniedStale(ctx, target, batch, facts, maxMsgSize, chain)
	case staleModify, staleKeep:
		if chain.unowned {
			// RFC 4271 Section 9.1.3: an unowned stale batch (SentOwnerMessage == 0)
			// cannot identify which locally originated revision holds an excluded
			// key, so partial policy removals fail closed on both normal emission
			// and normalization/parse-failure cleanup.
			removals = nil
		}
		if normalizeNextHop {
			// Policy has decided. Retain the ordinary export gate's non-policy
			// next-hop normalization without calling any export member again.
			scopeGen := peer.scopeGeneration.Load()
			if target.scopeGeneration == 0 || (scopeGen != 0 && scopeGen < target.scopeGeneration) {
				target.scopeGeneration = scopeGen
			}
			exportFacts := peer.forwardFacts()
			var pending peerForwardFacts
			if exportFacts == nil {
				peer.captureOriginatedFacts(&pending)
				exportFacts = &pending
			}
			normalized, fail := a.r.normalizeOrdinaryNextHop(peer, exportFacts, body)
			if fail.failed() {
				target.peer.recordForwardModifyFailure(fail, len(batch.NLRIs))
			}
			a.r.recordModifyFailureAddr(fail, modifySiteExportChain, exportFacts.addr)
			if fail.failed() {
				// RFC 4271 Section 9.1.3: the failed surviving body cannot keep
				// source keys that the accepted policy result already excluded.
				if err := target.sendStalePolicyRemovals(ctx, removals, maxMsgSize, facts.addPath, batch); err != nil {
					return false, refuseStaleRoute(errStaleReadvertiseBuildFailed, err)
				}
				// Nor can the peer keep the earlier version of the survivors.
				return false, a.withdrawRefusedStale(ctx, target, batch, facts, maxMsgSize, chain, errStaleReadvertiseBuildFailed)
			}
			if normalized != nil {
				body = normalized
			}
		}
		sections, parseErr := wire.ParseUpdateSections(body)
		if parseErr != nil {
			// RFC 4271 Section 9.1.3.
			if err := target.sendStalePolicyRemovals(ctx, removals, maxMsgSize, facts.addPath, batch); err != nil {
				return false, refuseStaleRoute(parseErr, err)
			}
			// Nor can the peer keep the earlier version of the survivors.
			return false, a.withdrawRefusedStale(ctx, target, batch, facts, maxMsgSize, chain, parseErr)
		}
		upd := message.Update{WithdrawnRoutes: sections.Withdrawn(body),
			PathAttributes: sections.Attrs(body), NLRI: sections.NLRI(body)}
		err := target.sendBatchUpdatePreFiltered(ctx, &upd, body, maxMsgSize, facts.addPath, batch, removals)
		if err == nil {
			return true, nil
		}
		if !isRouteScopedSendError(err) {
			// The session or the policy generation failed, not this route.
			return false, err
		}
		// RFC 8654 Section 4: "If the message is still too big, then it must not
		// be sent to the neighbor ([RFC4271], Section 9.2). Additionally, if the
		// NLRI was previously advertised to that peer, it must be withdrawn from
		// service ([RFC4271], Section 9.1.3)."
		return false, a.withdrawRefusedStale(ctx, target, batch, facts, maxMsgSize, chain, err)
	default:
		panic("BUG: invalid stale readvertise outcome")
	}
}

// sendStaleWithdrawal builds and writes a bare withdrawal for a stale route
// excluded by policy or non-LLGR rules under the caller's ownership and
// exportGeneration fences. An unowned stale batch (SentOwnerMessage == 0)
// fails closed without building or sending a withdrawal.
func (a *reactorAPIAdapter) sendStaleWithdrawal(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, facts announceFacts, maxMsgSize int, chain staleChain) (bool, error) {
	if chain.unowned {
		// RFC 4271 Section 4.3: "An UPDATE message is used to advertise feasible
		// routes that share common path attributes to a peer, or to withdraw
		// multiple unfeasible routes from service (see 3.1)."
		// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a
		// particular Adj-RIB-Out, the previously advertised route in that
		// Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE
		// message (see 9.2)."
		// Without a sent receipt (SentOwnerMessage == 0), an unowned stale batch
		// cannot distinguish two locally originated routes under one prefix key,
		// so fail closed and spare every held route.
		return false, nil
	}
	// A peer without LLGR, external or internal, or a policy that rejects what
	// the peer already holds: send a withdrawal for the same NLRIs.
	wdAttr := getBuildBuf()
	wdNlri := getBuildBuf()
	defer putBuildBuf(wdAttr)
	defer putBuildBuf(wdNlri)

	// The withdrawal is THIS speaker's, not the operator's, so it names no
	// attributes: RFC 9494 asks Ze to remove a stale route from a peer that
	// cannot hold one, and the route's own attribute block describes the route
	// this UPDATE is taking away. Clearing it here is what keeps
	// buildBatchWithdrawUpdate's rule -- carry what the caller named -- true for
	// a caller that named nothing (ai/rules/principles.md). A non-unicast family
	// still gets the mandatory ORIGIN and AS_PATH that rail owes every
	// withdrawal of its own.
	bare := *batch
	bare.Wire = nil
	bare.Attrs = nil
	bare.NextHop = bgptypes.RouteNextHop{}
	wd := a.buildBatchWithdrawUpdate(wdAttr.Buf, wdNlri.Buf, &bare, announceFacts{addPath: facts.addPath})
	if wd == nil {
		// Same reasoning as the announce build above, under the withdraw
		// rail's own cause (already logged); nothing was sent.
		return false, errWithdrawTooLarge
	}
	err := target.sendBatchUpdatePreFiltered(ctx, wd, nil, maxMsgSize, facts.addPath, batch, nil)
	return err == nil, err
}

// staleOutcome is the per-peer decision of the readvertise egress filters.
type staleOutcome int

// Exactly one of these is a policy decision. staleSuppress is the filter saying
// no; the two failure outcomes are this speaker saying "I could not". All three
// withhold the route, and telling them apart is what stops a defect in Ze being
// reported to the operator as a peer's policy. staleDivided decides nothing yet:
// the routes of the unit need one decision each.
const (
	staleKeep         staleOutcome = iota // send the stale route unchanged (LLGR-capable peer)
	staleModify                           // send with attribute mods (non-LLGR iBGP with advertise-llgr-stale)
	staleWithdraw                         // send a withdrawal (non-LLGR peer, or a re-judged route the policy rejects)
	staleSuppress                         // a filter rejected the route for this peer
	staleFilterFailed                     // a filter could not run: nothing was decided for this peer
	staleBuildFailed                      // a filter decided, but its modifications could not be built
	staleDivided                          // the policy treats the routes of the unit differently: judge them one at a time
)

// decideStaleReadvertise runs the readvertise filters for one destination peer
// over the packed announce body and returns the outcome plus, for staleModify,
// the modified UPDATE body, plus source withdrawals that MUST be admitted
// before accepted output. An active RIB owner may settle their wire decision
// later. The filters are the members of the destination's
// export chain whose filter declares readvertise (runStaleChain): bgp-gr's
// llgr-egress (RFC 9494) today, which reads the destination's facts and
// meta["stale"]; chain.judgeAll runs every member. It is the pure decision half of
// sendStaleReadvertise, split out so the filter->outcome mapping is unit-testable
// without a live session. A staleWithdraw for a batch with no receipt
// (SentOwnerMessage == 0) fails closed in sendStaleWithdrawal without emitting a
// wire withdrawal.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST
// be withdrawn from service by means of an UPDATE message (see 9.2)."
func (a *reactorAPIAdapter) decideStaleReadvertise(dest filterapi.PeerFilterInfo, chain staleChain, body []byte, stale uint8) (staleOutcome, []byte, [][]byte) {
	return a.decideStaleReadvertiseWithMeta(dest, chain, body, map[string]any{metaStaleKey: stale})
}

// decideStaleReadvertiseWithMeta is the shared body of decideStaleReadvertise
// taking pre-validated export metadata (pre-policy metadata merged with stale).
func (a *reactorAPIAdapter) decideStaleReadvertiseWithMeta(dest filterapi.PeerFilterInfo, chain staleChain, body []byte, meta map[string]any) (staleOutcome, []byte, [][]byte) {
	// RFC 9494 Section 4.3
	res, ran := a.r.runStaleChainWithMeta(chain, dest, body, meta)
	if !ran {
		return staleKeep, nil, nil
	}
	switch {
	case res.outcome.Action == policychain.OutcomeWithdraw:
		return staleWithdraw, nil, nil
	case res.outcome.Action != policychain.OutcomeAccept && res.outcome.Failed:
		// Withheld, and it must be: the fact the member could not read is
		// the destination's LLGR capability, so RFC 9494 Section 4.3 ("SHOULD
		// NOT be advertised to peers that have not advertised the LLGR
		// capability") and Section 4.6's NO_EXPORT + LOCAL_PREF=0
		// obligations cannot be applied on a guess. staleFilterFailed is no
		// decision at all, never the filter's staleSuppress.
		return staleFilterFailed, nil, nil
	case res.outcome.Action != policychain.OutcomeAccept && chain.judgeAll:
		// The current policy rejects a route the peer holds, so holding back the
		// stale readvertisement would leave it there, unmarked, until the purge.
		// RFC 9494 Section 4.2: "The helper router MUST attach the LLGR_STALE
		// community to the stale routes being retained.  Note that this requirement
		// implies that the routes would need to be readvertised in order to
		// disseminate the modified community."
		// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when
		// the route is further advertised."
		// The route cannot go out and cannot stay as it was, so it is withdrawn.
		return staleWithdraw, nil, nil
	case res.outcome.Action != policychain.OutcomeAccept:
		return staleSuppress, nil, nil
	case res.failed:
		// The member decided and its sets could not be applied: NOT
		// staleSuppress, the filter asked for the Section 4.6 depreference
		// and what failed is realizing it.
		return staleBuildFailed, nil, nil
	case res.divided:
		return staleDivided, nil, nil
	case res.modifiedPayload != nil:
		return staleModify, res.modifiedPayload, res.removals
	default:
		return staleKeep, nil, res.removals
	}
}

// batchRedirectsToNextHop is ribRouteRedirectsToNextHop for an API batch: it
// reads the extended communities from whichever form the caller named (the
// verbatim block, a Builder's raw wire, or a Builder's attributes), as
// planBatchAttrs does.
func batchRedirectsToNextHop(batch *bgptypes.NLRIBatch, nextHop netip.Addr) bool {
	if !nextHop.IsValid() {
		return false
	}
	var block []byte
	switch {
	case batch.Wire != nil:
		block = batch.Wire.Packed()
	case batch.Attrs != nil:
		block = batch.Attrs.RawWire()
		if block == nil {
			var scratch [attribute.BuilderInlineAttrs]attribute.Attribute
			for _, attr := range batch.Attrs.AppendAttributes(scratch[:0]) {
				if ecs, ok := attribute.Unwrap(attr).(attribute.ExtendedCommunities); ok {
					return ecs.RedirectsToNextHop()
				}
			}
			return false
		}
	}
	_, _, value, found := attribute.AttrFind(block, attribute.AttrExtCommunity)
	if !found {
		return false
	}
	return attribute.FlowSpecRedirectsToNextHop(value)
}

// Bound maintenance writes synchronously, after the forwards it must follow
// (settleBeforeBatch).
// Only legacy unbound maintenance may enter the existing future-write queue.
func (target announceTarget) queueExpectedBatch(batch *bgptypes.NLRIBatch) bool {
	if batch.InitialReplay != 0 {
		return false
	}
	if batch.SentOwnerMessage == 0 {
		return false
	}
	if target.settlesReceipt(batch, false) {
		return false
	}
	return target.queueExpectedWrite()
}

// settlesReceipt answers whether batch settles a sent copy for a change of an import
// policy that is open now, so that it does not wait behind the peer's live changes
// (sourcePolicyCoordinator.decidesReceipt).
func (target announceTarget) settlesReceipt(batch *bgptypes.NLRIBatch, withdraw bool) bool {
	if target.peer.reactor == nil {
		return false
	}
	return target.peer.reactor.sourcePolicy.decidesReceipt(batch.SentOwnerMessage, batch.SourcePolicyEpoch, withdraw)
}

func (target announceTarget) queueExpectedWrite() bool {
	if target.atOnce {
		return false
	}
	if target.destinationOwner != 0 {
		return false
	}
	return target.peer.withdrawBehindForwards()
}

// destinationBatchQueues reports whether a withdrawal for peer joins its
// opQueue. admission is the batch's accepted redistribution ID, zero for every
// other withdrawal.
func destinationBatchQueues(peer *Peer, owner, receipt, admission uint64) bool {
	if owner != 0 || receipt != 0 {
		return false
	}
	if !peer.shouldQueue() {
		return false
	}
	// An accepted original is never forwarded: while the gate is closed its
	// announce waits on this opQueue (announceNLRIBatch), so its withdrawal
	// joins the same FIFO behind it and retires it there
	// (Peer.retireQueuedAcceptedLocked). The forward queue is released only
	// after the drain, so a replacement announced after this withdrawal would
	// reach the wire first and then be withdrawn by it.
	if admission != 0 {
		return true
	}
	return !peer.withdrawBehindForwards()
}
