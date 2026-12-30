// Design: docs/architecture/api/architecture.md -- egress filter for originated routes
// Related: reactor_api_forward.go -- forwardUpdateCore runs export filters for FORWARDED routes
// Related: session_write.go -- writeUpdate / SendAnnounce call this gate for originated routes
// Related: forward_next_hop.go -- applyEgressNextHopScope, the shared plain/RD next-hop scope decision
// RFC: standards/rfc/short/rfc4659.md -- the VPN-IPv6 link-local next hop on a common subnet (Section 3.2.1.1)
//
// Forwarded (reflected) routes run their export filter chain in forwardUpdateCore
// before the forward pool writes them via writeRawUpdateBody / writeUpdatePreFiltered.
// A peer-up replay takes that same rail. Its owner (bgp-rs or bgp-rr relaying
// the pages bgp-adj-rib-in answers, or bgp-adj-rib-in replaying for itself)
// calls RelayStoredRoute (reactor_api_relay.go), which reconstructs the received
// wire and gives it to forwardUpdateCore, so the replay is filtered there and
// never reaches this gate.
// Every OTHER outbound route -- API/plugin injection, redistribute, configured
// update{} blocks, static routes -- is written by the session via
// writeUpdate or SendAnnounce, which historically bypassed export filters entirely.
// Peer.egressGate is the single egress gate those session write paths call so a
// peer's export filter applies uniformly to ALL outbound routes, not just reflected
// ones. EORs and the already-filtered forwarded path are excluded by the callers:
// the forward pool must NOT re-enter this gate, or every export filter is applied
// twice -- once by forwardUpdateCore on the original wire and once here on the final
// EBGP-prepended wire (see writeUpdatePreFiltered in session_write.go).

package reactor

import (
	"encoding/binary"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// exportGateFailure says why the export gate let no announcement out when no filter
// decided it.
type exportGateFailure uint8

const (
	// exportGateDecided: nothing failed. A suppression is the policy's decision.
	exportGateDecided exportGateFailure = iota
	// exportGateUnanswered: a filter gave no answer, or its state is not resolved yet.
	// Nothing denied the route, so the version the peer holds MUST stay.
	exportGateUnanswered
	// exportGateUnbuilt: the filters answered, and the change they ask for cannot be
	// built. The same route gets the same answer again, so it is refused and the
	// version the peer holds is withdrawn (writeUpdateGated).
	exportGateUnbuilt
)

// errExportRewriteUnbuilt refuses an originated route whose export change could not
// be built. It is scoped to the route, so the rail that sent it goes on. The gate has
// counted the refusal already (recordOriginRefusal).
var errExportRewriteUnbuilt = fmt.Errorf("export policy asks for a change that cannot be built: %w", errBuildRejected)

// exportGateFacts answers the facts one run of the egress gate reads, once, and
// whether they were captured because the session has no forwarding facts yet.
func (p *Peer) exportGateFacts() (*peerForwardFacts, bool) {
	if facts := p.forwardFacts(); facts != nil {
		return facts, false
	}
	captured := new(peerForwardFacts)
	p.captureOriginatedFacts(captured)
	return captured, true
}

// egressGate answers session's export gate. The stamp comes from the facts the gate
// runs and from no second read of them: a refreshForwardFacts Swap can land between
// two reads and put older facts back, and an old chain's write would then read as
// current. session's writers call the gate holding writeMu, which guards the stamp,
// and clear it when the write ends (writeUpdateGated, SendAnnounce).
func (p *Peer) egressGate(session *Session) func(body []byte) (suppress bool, override []byte, follow [][]byte) {
	return func(body []byte) (bool, []byte, [][]byte) {
		scopeGen := p.scopeGeneration.Load()
		facts, pending := p.exportGateFacts()
		session.gateGeneration = facts.exportGeneration
		session.gateScopeGeneration = scopeGen
		var allowance *filterAllowance
		if item := session.sentForward; item != nil {
			allowance = item.refresh
		}
		suppress, failure, override, extraBodies, follow := p.reactor.exportFilterFromFactsGrouped(p, facts, pending, body, allowance)
		session.gateFailed = failure != exportGateDecided
		session.gateUnbuilt = failure == exportGateUnbuilt
		session.gateExtraBodies = extraBodies
		return suppress, override, follow
	}
}

// exportFilterFromFacts runs the destination peer's export filter chain, as facts
// hold it, on the wire body of an outbound (non-forwarded, non-EOR) route UPDATE, by
// delegating to the SAME chain body forwardUpdateCore uses
// (runEgressPolicyChainASN4ForPeer). It then normalizes the effective ordinary IPv6 next
// hop, even with no active filters. Returns suppress=true to drop the route for this
// peer's main body, or override != nil to write a rewritten body instead.
// follow owns source withdrawals that MUST precede the main body or its
// suppression. Unchanged bodies are neither allocated nor copied.
//
// It must not re-implement the chain: this gate used to "mirror"
// forwardUpdateCore and honored only Reject and raw overrides, so every
// FilterModify TEXT delta (which is what remove-private-as, as-path prepend and
// the other text filters return) was silently discarded and the route went out
// unfiltered, leaking a private ASN a configured remove-private-as policy had
// been told to strip.
//
// Called from writeUpdate/SendAnnounce while the session writeMu is held, so the
// (synchronous, in-process) filter RPC runs under that lock. This is acceptable:
// the forward pool skips export-filtered peers (forward_rs.go FastPathSkipped), so
// it never contends for this peer's writeMu; the only serialized writes are this
// peer's own keepalives/routes, which writeMu serializes regardless.
func (r *Reactor) exportFilterFromFacts(peer *Peer, facts *peerForwardFacts, pending bool, body []byte) (suppress bool, override []byte, follow [][]byte) {
	suppress, _, override, follow = r.exportFilterFromFactsDetailed(peer, facts, pending, body, nil)
	return suppress, override, follow
}

// exportFilterFromFactsDetailed evaluates the destination peer's export filter
// chain and says whether suppression came from a failure rather than from a policy
// denial. Callers MUST NOT withdraw the version the peer holds on
// exportGateUnanswered, and refuse the route on exportGateUnbuilt. allowance is that
// of the refresh that offers the route, nil for every other route.
func (r *Reactor) exportFilterFromFactsDetailed(peer *Peer, facts *peerForwardFacts, pending bool, body []byte, allowance *filterAllowance) (suppress bool, failure exportGateFailure, override []byte, follow [][]byte) {
	suppress, failure, override, _, follow = r.exportFilterFromFactsGrouped(peer, facts, pending, body, allowance)
	return suppress, failure, override, follow
}

// exportFilterFromFactsGrouped evaluates the destination peer's export filter
// chain and returns any additional split UPDATE bodies in extraBodies when a
// multi-prefix UPDATE diverges across statement rules. allowance is that of the
// refresh that offers the route, nil for every other route.
func (r *Reactor) exportFilterFromFactsGrouped(peer *Peer, facts *peerForwardFacts, pending bool, body []byte, allowance *filterAllowance) (suppress bool, failure exportGateFailure, override []byte, extraBodies, follow [][]byte) {
	if pending {
		if facts.exportPolicy.RequiresIngress() {
			allowance.noteUnanswered("", nil)
			return true, exportGateUnanswered, nil, nil, nil
		}
		if facts.peerAS == 0 {
			withdrawals := policyWithdrawals(body)
			if withdrawals == nil {
				allowance.noteUnanswered("", nil)
				return true, exportGateUnanswered, nil, nil, nil
			}
			return false, exportGateDecided, withdrawals, nil, nil
		}
	}
	// RFC 8671 Section 5.2: emit pre-policy Adj-RIB-Out candidate before export policy runs.
	nhUnknown := prePolicyNextHopUnknownForFacts(facts)
	if !nhUnknown {
		nhUnknown = prePolicyNextHopUnknownInBody(body)
	}
	r.emitPrePolicyAdjRIBOut(peer, facts, body, facts.sendCtxID, nhUnknown)
	// Final-only decisions run without transport or text formatting. Withdrawals
	// survive rejection so an already advertised route can leave the peer.
	origBody := body
	var egressNH policychain.NextHopIntent
	var egressRawOverride bool
	var egressNextHopAfterRaw bool
	var rawExtraGroups []egressGroupResult
	overrideOwned := false
	if hasActiveFilter(facts.exportPolicy, directionExport) {
		var update wireu.WireUpdate
		wireu.InitWireUpdate(&update, body, facts.sendCtxID)
		// An originated, injected or redistributed route has no source peer.
		session := policyview.ExportSession(facts.filterInfo, filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit)
		res := r.runEgressPolicyChainASN4ForPeer(peer, facts.exportPolicy, facts.addrStr, facts.peerAS, facts.localAS, !facts.isEBGP,
			&session, &update, facts.sendASN4, allowance)
		if res.withdraw {
			wSuppress, wFailed, wOverride, wFollow := egressInjectedWithdrawal(peer, body, facts, res.withdrawMember)
			if wFailed {
				failure = exportGateUnbuilt
			}
			return wSuppress, failure, wOverride, nil, wFollow
		}
		if !res.accept {
			// RFC 8212 Section 3.
			if !res.failed && !facts.exportPolicy.AcceptsExportAtEnd(facts.isEBGP, filterapi.ExportExplicit) {
				withdrawals := policyWithdrawals(body)
				if withdrawals != nil {
					return false, exportGateDecided, withdrawals, nil, nil
				}
			}
			switch {
			case res.unbuilt:
				failure = exportGateUnbuilt
			case res.failed:
				failure = exportGateUnanswered
			}
			return true, failure, nil, nil, nil
		}
		egressNH = res.nextHop
		egressRawOverride = res.rawOverride
		egressNextHopAfterRaw = res.nextHopAfterRaw
		follow = res.removals
		rawExtraGroups = res.extraGroups
		if res.wireOverride != nil {
			override = res.wireOverride.Payload()
			body = override
		}
	} else {
		if !facts.exportPolicy.AcceptsExportAtEnd(facts.isEBGP, filterapi.ExportExplicit) { // RFC 8212 Section 3.
			withdrawals := policyWithdrawals(body)
			return withdrawals == nil, exportGateDecided, withdrawals, nil, nil
		}
		if facts.hasStaticNextHop {
			egressNH = facts.staticNextHop
		}
	}

	if len(rawExtraGroups) > 0 {
		extraBodies = make([][]byte, 0, len(rawExtraGroups))
		for i := range rawExtraGroups {
			eg := &rawExtraGroups[i]
			egBody := origBody
			if eg.wireOverride != nil {
				egBody = eg.wireOverride.Payload()
			}
			egSuppress, egFailed, egOut := r.finalizeOriginatedBody(peer, facts, origBody, egBody, eg.nextHop, egressRawOverride, eg.nextHopAfterRaw, false)
			if egFailed {
				return true, exportGateUnbuilt, nil, nil, follow
			}
			if egSuppress {
				continue
			}
			if egOut == nil {
				copied := make([]byte, len(egBody))
				copy(copied, egBody)
				egOut = copied
			}
			extraBodies = append(extraBodies, egOut)
		}
	}

	pSuppress, pFailed, pOverride := r.finalizeOriginatedBody(peer, facts, origBody, body, egressNH, egressRawOverride, egressNextHopAfterRaw, overrideOwned)
	if pFailed {
		return true, exportGateUnbuilt, nil, nil, follow
	}
	if pSuppress {
		if len(extraBodies) > 0 {
			// Primary group withheld while sibling split groups survived: promote first survivor.
			return false, exportGateDecided, extraBodies[0], extraBodies[1:], follow
		}
		return true, exportGateDecided, nil, nil, follow
	}
	if pOverride != nil {
		return false, exportGateDecided, pOverride, extraBodies, follow
	}
	if override == nil {
		return false, exportGateDecided, nil, extraBodies, follow
	}
	out := make([]byte, len(override))
	copy(out, override)
	return false, exportGateDecided, out, extraBodies, follow
}

// finalizeOriginatedBody applies originated next-hop rewriting and RFC 2545
// common-subnet normalization to one post-policy body. failed means the change could
// not be built (exportGateUnbuilt).
func (r *Reactor) finalizeOriginatedBody(peer *Peer, facts *peerForwardFacts, origBody, body []byte, egressNH policychain.NextHopIntent, egressRawOverride, egressNextHopAfterRaw, overrideOwned bool) (suppress, failed bool, override []byte) {
	if egressRawOverride {
		rewritten, withheld, fail := r.applyOriginatedRawOverrideNextHop(facts, egressNH, egressNextHopAfterRaw, origBody, body)
		if fail.failed() {
			peer.recordForwardModifyFailure(fail, refusalUnits(body, facts.sendCtxID))
		}
		r.recordModifyFailureAddr(fail, modifySiteExportChain, facts.addr)
		if fail.failed() {
			return true, true, nil
		}
		if withheld {
			withdrawals := policyWithdrawals(body)
			return withdrawals == nil, false, withdrawals
		}
		if rewritten != nil {
			override = rewritten
			body = override
			overrideOwned = true
		}
	} else if originatedIntentUsesSelf(facts, egressNH) {
		rewritten, withheld, fail := r.applyOriginatedSelfNextHop(facts, body)
		if fail.failed() {
			peer.recordForwardModifyFailure(fail, refusalUnits(body, facts.sendCtxID))
		}
		r.recordModifyFailureAddr(fail, modifySiteExportChain, facts.addr)
		if fail.failed() {
			return true, true, nil
		}
		if withheld {
			withdrawals := policyWithdrawals(body)
			return withdrawals == nil, false, withdrawals
		}
		if rewritten != nil {
			override = rewritten
			body = override
			overrideOwned = true
		}
	}

	// RFC 2545 Section 3: the common-subnet condition judges the effective
	// post-policy field, including when the destination has no active policy.
	normalized, fail := r.normalizeOrdinaryNextHop(peer, facts, body)
	if fail.failed() {
		peer.recordForwardModifyFailure(fail, refusalUnits(body, facts.sendCtxID))
	}
	r.recordModifyFailureAddr(fail, modifySiteExportChain, facts.addr)
	if fail.failed() {
		return true, true, nil
	}
	if normalized != nil {
		// The nil-pool rebuild owns this result; no second copy is needed.
		return false, false, normalized
	}
	if override == nil {
		return false, false, nil
	}
	if overrideOwned {
		return false, false, override
	}
	out := make([]byte, len(override))
	copy(out, override)
	return false, false, out
}

// originatedIntentUsesSelf reports whether intent demands rewriting an
// originated route's next hop to this speaker's session address. Auto-appended
// trailing next-hop:auto (AutoDefault == true) applies to forwarded routes only
// and preserves the originator-chosen next hop (D-5).
func originatedIntentUsesSelf(f *peerForwardFacts, intent policychain.NextHopIntent) bool {
	if intent.AutoDefault {
		return false
	}
	return intentUsesSelf(f, intent)
}

// applyOriginatedRawOverrideNextHop reconciles an earlier non-default export-
// chain next-hop intent with a later raw full-UPDATE override on an originated
// route (D-3, D-5): fields rewritten by the raw filter keep their raw next hop,
// while untouched fields receive the earlier explicit or self intent.
func (r *Reactor) applyOriginatedRawOverrideNextHop(facts *peerForwardFacts, intent policychain.NextHopIntent, afterRaw bool, srcBody, body []byte) ([]byte, bool, modifyFailure) {
	if intent.Mode == policychain.NextHopModeUnspecified {
		return nil, false, modifyFailureNone
	}
	if intent.AutoDefault {
		return nil, false, modifyFailureNone
	}
	if intent.Mode == policychain.NextHopModeUnchanged {
		return nil, false, modifyFailureNone
	}
	srcNH := payloadNextHop(srcBody)
	baseNH := payloadNextHop(body)
	if !baseNH.valid() && baseNH.classicPresence != nextHopClassicPresent {
		return nil, false, modifyFailureNone
	}
	legacyUntouched, mpUntouched := rawOverrideUntouchedFields(srcNH, baseNH, srcBody, body)
	if afterRaw {
		legacyUntouched = baseNH.legacy.IsValid() || baseNH.classicPresence != nextHopClassicAbsent
		mpUntouched = baseNH.mpFamily != (family.Family{}) && baseNH.mpFamily.NeedsNextHop()
	}
	var mods filterapi.ModAccumulator
	switch {
	case intent.Mode == policychain.NextHopModeExplicit:
		applyExplicitNextHopSections(intent.Addr, baseNH, legacyUntouched, mpUntouched, &mods)
	case originatedIntentUsesSelf(facts, intent):
		if applySelfSections(facts, baseNH, legacyUntouched, mpUntouched, &mods) {
			withholdNextHopSelfAbsent.warn(facts, netip.Addr{}, &mods, baseNH)
			return nil, true, modifyFailureNone
		}
	}
	if mods.Len() == 0 {
		return nil, false, modifyFailureNone
	}
	out, _, fail := buildModifiedPayloadWithLimit(body, &mods, r.attrModHandlers, nil, nil, maxUpdateBody+vpnNextHopPairOctets+1)
	return out, false, fail
}

// applyOriginatedSelfNextHop rewrites the next-hop field(s) of an originated
// UPDATE body to this session's precomputed self address when an explicit
// export-chain action (next-hop:self, modify { set { next-hop self; } }, or
// explicit next-hop:auto on eBGP) selected self. Pure withdrawals pass
// untouched; missing local address withholds announcements (RFC 4271 §5.1.3).
func (r *Reactor) applyOriginatedSelfNextHop(facts *peerForwardFacts, body []byte) ([]byte, bool, modifyFailure) {
	base := payloadNextHop(body)
	if !base.valid() {
		return nil, false, modifyFailureNone
	}
	if facts.selfWithheld {
		var empty filterapi.ModAccumulator
		withholdNextHopSelfAbsent.warn(facts, netip.Addr{}, &empty, base)
		return nil, true, modifyFailureNone
	}
	var mods filterapi.ModAccumulator
	if base.legacy.IsValid() || base.classicPresence == nextHopClassicPresent {
		applySelfLegacyNextHop(facts, facts.selfMode, &mods)
	}
	if base.mpFamily != (family.Family{}) && base.mpFamily.NeedsNextHop() {
		applySelfMPNextHop(facts, facts.selfMode, &mods, base.mpFamily)
	}
	if mods.Len() == 0 {
		return nil, false, modifyFailureNone
	}
	out, _, fail := buildModifiedPayloadWithLimit(body, &mods, r.attrModHandlers, nil, nil, maxUpdateBody+vpnNextHopPairOctets+1)
	return out, false, fail
}

// captureOriginatedFacts fills the pre-publication facts shared by the ordinary
// export gate and already-filtered stale normalization. No callback runs under
// mu; the caller MUST supply its own zero-initialized snapshot.
func (peer *Peer) captureOriginatedFacts(pending *peerForwardFacts) {
	peer.mu.RLock()
	pending.exportPolicy = peer.settings.ExportPolicy
	// Read with exportPolicy under p.mu: the gate stamps its write with it, and a
	// zero would read a decision under the current chain as old (noteExportWrite).
	pending.exportGeneration = peer.exportGeneration.Load()
	pending.peerAS = peer.settings.PeerAS
	pending.localAS = peer.settings.LocalAS
	pending.isEBGP = peer.settings.IsEBGP()
	pending.rsClient = peer.settings.RSClient
	pending.asOverride = peer.settings.ASOverride
	pending.secondaryAS = secondaryPrependAS(peer.settings)
	pending.filterInfo = peer.settings.SessionFacts(peer.settings.PeerAS)
	pending.filterInfo.PeerOwner = peer.sourceOwner
	pending.filterInfo.ConnectionID = connectionIDOf(peer.session)
	pending.addr = peer.settings.Address
	pending.addrStr = peer.addrString
	pending.sendCtxID = peer.sendCtxID
	pending.localAddr = peer.settings.LocalAddress.Unmap()
	pending.connectedLocal = connectedLocalAddress(peer.session)
	if peer.session != nil {
		pending.localScope = &peer.session.nextHopScope
	}
	peer.mu.RUnlock()
	pending.sendASN4 = true
	if ctx := peer.sendCtx.Load(); ctx != nil {
		pending.sendASN4 = ctx.ASN4()
	}
	precomputeNextHop(peer.settings, pending)
	applyLinkLocalNextHop(peer.settings, pending, peer.llScope.Load())
	precomputeVPNNextHop(pending)
}

// normalizeOrdinaryNextHop applies the forwarding rails' shared scope decision
// to an effective plain or RD-framed IPv6 field. Invalid roles/widths, mapped
// and standalone link-local forms remain untouched for final admission.
//
// RFC 2545 Section 3: "The link-local address shall be included in the Next Hop
// field if and only if the BGP speaker shares a common subnet with the entity
// identified by the global IPv6 address carried in the Network Address of Next
// Hop field and the peer the route is being advertised to."
// "In all other cases a BGP speaker shall advertise to its peer in the
// Network Address field only the global IPv6 address of the next hop
// (the value of the Length of Network Address of Next Hop field shall
// be set to 16)."
//
// RFC 4659 Section 3.2.1.1: "The link-local address shall be included in the
// Next Hop field if and only if the advertising BGP speaker shares a common
// subnet with the peer the route is being advertised to [BGP-IPv6]."
// linkLocalConditionFor keeps that peer-only condition distinct from RFC 2545.
//
// MP_REACH value offsets (RFC 4760 Section 3; RFC 2545 Section 3):
//
//	[0:2] AFI | [2] SAFI | [3] NH length | [4:20] Global
//	          | [20:36] optional Link-Local | [4+length] Reserved
//	          | [5+length:] NLRI
//
// RD framing (RFC 4659 Section 3.2.1.1) prefixes each address with RD(8):
// [4:12] RD | [12:28] Global | optional [28:36] RD | [36:52] Link-Local.
// The profile decodes these units; the normalizer does not infer their layout.
//
// RFC 8950 Section 3 extends this plain 16/32-octet layout to IPv4 SAFI 1/2/4:
// "This field is to be constructed as per Section 3 of [RFC2545]."
// MPNextHopProfile marks those forms IPv6Roles as well as ExtendedIPv6; the
// rewrite preserves their IPv6 field form, so final capability admission still
// refuses a recipient that did not negotiate it.
//
// A nil result with no failure means identity, as in buildModifiedPayload. The
// caller MUST suppress on failure and MUST keep the original body on identity.
func (r *Reactor) normalizeOrdinaryNextHop(peer *Peer, facts *peerForwardFacts, body []byte) ([]byte, modifyFailure) {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return nil, modifyFailureNone
	}
	_, _, value, found := attribute.AttrFind(sections.Attrs(body), attribute.AttrMPReachNLRI)
	if !found || len(value) < 5 {
		return nil, modifyFailureNone
	}
	octets := int(value[3])
	// Do not let the rewrite handler drop an attribute missing its reserved
	// octet, thereby hiding a malformed field from the ordinary writer.
	if 5+octets > len(value) {
		return nil, modifyFailureNone
	}
	profile := attribute.MPNextHopProfile(attribute.AFI(binary.BigEndian.Uint16(value)), attribute.SAFI(value[2]))
	if !profile.IPv6Roles {
		if !profile.RDPerAddress {
			return nil, modifyFailureNone
		}
	}
	if !profile.AdmitsNextHopOctets(octets) {
		return nil, modifyFailureNone
	}
	field := value[4 : 4+octets]
	fam := family.Family{AFI: family.AFI(binary.BigEndian.Uint16(value)), SAFI: family.SAFI(value[2])}
	hops, err := profile.DecodeNextHopField(attribute.AFI(fam.AFI), field)
	if err != nil {
		return nil, modifyFailureNone
	}
	addresses := hops.Slice()
	if len(addresses) == 0 {
		return nil, modifyFailureNone
	}
	global := addresses[0].Unmap()
	var suppliedLL netip.Addr
	if len(addresses) == 2 {
		suppliedLL = addresses[1].Unmap()
	}
	if profile.IPv6Roles {
		// RFC 2545 Section 3; RFC 8950 Section 3; RFC 9830 Section 2.1:
		// validate both original slots before trimming could conceal one.
		if message.ValidateMPNextHop(profile, octets, global, suppliedLL) != nil {
			return nil, modifyFailureNone
		}
		// Mapped IPv4 and capability-77 standalone LL keep their forms.
		if !global.Is6() {
			return nil, modifyFailureNone
		}
		if !global.IsGlobalUnicast() {
			return nil, modifyFailureNone
		}
	}
	if (nextHopValue{mp: global, mpLL: suppliedLL}).has(facts.addr) {
		// In particular, stripping a peer-owned LL must not hide the address
		// from the final RFC 4271 Section 5.1.3 refusal.
		return nil, modifyFailureNone
	}

	// Only a real size change reaches the allocator. The existing MP_REACH
	// handler preserves AFI/SAFI, reserved octet and NLRI while recalculating
	// attribute/section lengths, including the extended-length boundary.
	var mods filterapi.ModAccumulator
	// RFC 2545 Section 3; RFC 4659 Section 3.2.1.1.
	applyEgressNextHopScope(peer, facts, &mods, body, fam)
	if len(mods.Ops()) == 0 {
		return nil, modifyFailureNone
	}
	selectedOctets := len(mods.Ops()[0].Buf)
	if selectedOctets == octets {
		return nil, modifyFailureNone
	}
	// RFC 2545 Section 3; RFC 8654 Section 4. This is a logical ordinary body,
	// not a complete wire message: writeOrdinaryUpdateBody MUST split it after
	// final admission. Forward/raw rebuilds keep their complete-message bound.
	// Allow the actual positive field delta plus one extended-length octet.
	growth := max(selectedOctets-octets, 0) + 1
	out, _, fail := buildModifiedPayloadWithLimit(body, &mods, r.attrModHandlers, nil, nil, maxUpdateBody+growth)
	return out, fail
}

// egressInjectedWithdrawal answers an export member's withdraw verdict on an
// originated, injected or redistributed route: the body's announcements are
// rewritten as withdrawals and sent instead, so a version the destination
// holds leaves it, where a reject sends only the body's own withdrawals. A
// body whose MP_REACH_NLRI and MP_UNREACH_NLRI name two families is withdrawn
// as two UPDATEs (buildWithdrawalPayloads): override, then follow. The body is
// encoded for the destination, so its send context frames the conversion. A
// body the conversion refuses (malformed) is suppressed, and the refusal is
// logged at WARN, because the withdraw then could not be honored. The results
// are owned, as the caller's override contract asks.
func egressInjectedWithdrawal(peer *Peer, body []byte, facts *peerForwardFacts, member string) (suppress, failed bool, override []byte, follow [][]byte) {
	// One allocation for both halves: each MUST hold len(body)+4 octets.
	buf := make([]byte, 2*(len(body)+4))
	first, second := buf[:len(body)+4], buf[len(body)+4:]
	firstN, secondN := buildWithdrawalPayloads(body, first, second, bgpctx.Registry.Get(facts.sendCtxID))
	if firstN == 0 {
		count := refusalUnits(body, facts.sendCtxID)
		peer.recordRefusal(routeBuildFailed, count, refusalDetail{fix: staticRouteFix})
		peer.recordExportWithdrawalFailure(member, count)
		fwdLogger().Warn("export filter: a withdraw verdict cannot be applied to this UPDATE -- route suppressed",
			"code", codeDoctorBGPRouteNotSent,
			"peer", facts.addrStr)
		return true, true, nil, nil
	}
	if secondN > 0 {
		follow = [][]byte{second[:secondN]}
	}
	return false, false, first[:firstN], follow
}
