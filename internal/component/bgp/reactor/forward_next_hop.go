// Design: docs/architecture/core-design.md -- egress route decisions on the forward rails
// RFC: standards/rfc/short/rfc4271.md -- a route is not advertised to a peer using that peer's own address as NEXT_HOP (Section 5.1.3)
// Related: forward_med.go -- the Section 5.1.4 sibling, which shares this once-per-UPDATE / once-per-destination shape
// Related: peer_forward_facts.go -- applyFactsNextHop, which records ze's own next-hop rewrite
// Related: reactor_api_forward.go -- forwardUpdateCore, the general forward rail
// Related: forward_rs.go -- reactorForwardRS, the route-server forward rail
package reactor

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// nextHopValue names every NEXT_HOP address one UPDATE offers a destination.
//
// There are three because one UPDATE can carry more than one. The legacy
// NEXT_HOP attribute (code 3) governs IPv4 unicast; MP_REACH_NLRI (code 14)
// governs every other family and carries a SECOND address in the RFC 2545
// Section 3 two-address form. A single address would have to pick one and would
// then answer about a route the destination is not being sent.
//
// The addresses are held unmapped, so an IPv4-mapped 16-byte form and the
// 4-byte form of the same address compare equal.
type nextHopValue struct {
	legacy netip.Addr // NEXT_HOP attribute, code 3
	mp     netip.Addr // MP_REACH_NLRI global next hop, code 14
	mpLL   netip.Addr // MP_REACH_NLRI link-local next hop, RFC 2545 Section 3

	// classicPresence records parsed classic NLRI independently of code 3.
	// A configured Set can insert code 3 when classic NLRI has no address yet.
	// Unspecified preserves callers that model a classifier without a payload.
	classicPresence nextHopClassicPresence

	// mpFamily is the AFI/SAFI of the MP_REACH_NLRI that carries mp: the pair
	// RFC 8950 Section 4 licenses an IPv6 next hop for. Zero when the UPDATE
	// carries no MP_REACH_NLRI. A next-hop rewrite never changes it.
	mpFamily family.Family

	// mpIPv6 records the wire address family before nextHopAddr unmaps it.
	// The actual profile decodes the received address form. The NLRI AFI
	// cannot supply this fact (RFC 9830 Section 2.1), and every MP rewrite
	// replaces it. False with no MP address means no wire family was read.
	mpIPv6 bool

	// mpWireLen retains the received field's length before address extraction.
	// Ordinary origination must validate it against its NLRI family: decoding
	// a VPN-shaped field into a global address does not license that wire form.
	mpWireLen uint8

	// Canonical RFC 4659 Section 3.2.1.1 absent-global VPN pair: zero RDs,
	// unspecified Global, and a valid Link-Local second address. Permission
	// still depends on the family and this destination's actual peering.
	mpVPNUnspecifiedPair bool

	// A received field that the family forbids must leave on advertisement,
	// but its bytes never identify a forwarding address or a withholding gate.
	mpIgnored bool

	// mpRedirect records a FlowSpec UPDATE whose EXTENDED_COMMUNITIES carry
	// the redirect/mirror-to-IP-next-hop action (0x0800) and whose MP_REACH
	// next hop is a 4- or 16-octet address: the one FlowSpec field that is the
	// route's action target, not an address RFC 8955 Section 4 says to ignore
	// (attribute.FlowSpecRedirectsToNextHop). applyNextHopFamily then keeps,
	// rewrites or strips it per destination. mpIgnored stays set beside it.
	mpRedirect bool

	// mpRedirectAddr is that received redirect address, unmapped, valid only
	// beside mpRedirect. mp stays empty for a FlowSpec route, so the
	// forwarding-address gates never read it; egressNextHopWithheld asks the
	// peer-own question of it alone (redirectNextHopIsPeerOwn).
	mpRedirectAddr netip.Addr

	// mpRedirectRefused records that the selecting RIB refused this UPDATE's
	// redirect action under draft-simpson-idr-flowspec-redirect-02 Section 3's
	// EBGP check for every rule this UPDATE carries
	// (ribevents.FlowSpecRedirectRefused, read per rule by forwardValidationWire,
	// which splits the refused rules into their own UPDATE). Valid only beside
	// mpRedirect.
	mpRedirectRefused bool
}

// nextHopClassicPresence distinguishes a parsed section from a direct address
// classifier. Its zero value has no parsed NLRI presence to assert.
type nextHopClassicPresence uint8

const (
	nextHopClassicUnspecified nextHopClassicPresence = iota
	nextHopClassicPresent
	nextHopClassicAbsent
)

// has reports whether any address this UPDATE offers is addr.
func (n nextHopValue) has(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap().WithZone("")
	return n.legacy == addr || n.mp == addr || n.mpLL == addr
}

// valid reports whether any address was found at all.
func (n nextHopValue) valid() bool {
	return n.legacy.IsValid() || n.mp.IsValid() || n.mpLL.IsValid()
}

// nextHopAddr reads a complete field through its actual family's profile.
// Address identity is unmapped, but wire IPv6 identity is captured first.
// Undecodable fields name no address; the final admission gate owns refusal.
func nextHopAddr(nh []byte, fam family.Family) (netip.Addr, netip.Addr, bool) {
	profile := attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI))
	hops, err := profile.DecodeNextHopField(attribute.AFI(fam.AFI), nh)
	if err != nil {
		return netip.Addr{}, netip.Addr{}, false
	}
	addresses := hops.Slice()
	if len(addresses) == 0 {
		return netip.Addr{}, netip.Addr{}, false
	}
	wireIPv6 := addresses[0].Is6()
	var second netip.Addr
	if len(addresses) == 2 {
		second = addresses[1].Unmap()
	}
	return addresses[0].Unmap(), second, wireIPv6
}

// payloadNextHop reports every NEXT_HOP an UPDATE payload advertises.
//
// It reads the attribute SECTION rather than the payload bytes, so a prefix in
// the NLRI holding the byte 0x03 is not mistaken for the attribute. A malformed
// payload answers nothing: the RFC 7606 handling of a bad payload is not this
// function's decision (validateNextHopAttr and validateMPReachNextHop,
// message/rfc7606.go, own the lengths).
//
// Allocation-free: ParseUpdateSections computes offsets and AttrFind walks the
// attribute headers in place.
func payloadNextHop(payload []byte) nextHopValue {
	var out nextHopValue
	sections, err := wire.ParseUpdateSections(payload)
	if err != nil {
		return out
	}
	out.classicPresence = nextHopClassicAbsent
	if len(sections.NLRI(payload)) != 0 {
		out.classicPresence = nextHopClassicPresent
	}
	attrs := sections.Attrs(payload)
	if attrs == nil {
		return out
	}
	if _, _, value, found := attribute.AttrFind(attrs, attribute.AttrNextHop); found && len(value) == 4 {
		out.legacy = netip.AddrFrom4([4]byte(value))
	}
	if _, _, value, found := attribute.AttrFind(attrs, attribute.AttrMPReachNLRI); found {
		// AFI(2) + SAFI(1) + next-hop length(1) + next hop.
		if len(value) >= 4 {
			out.mpFamily = family.Family{AFI: family.AFI(binary.BigEndian.Uint16(value)), SAFI: family.SAFI(value[2])}
			out.mpWireLen = value[3]
			nhLen := int(value[3])
			if 4+nhLen <= len(value) {
				if out.mpFamily.NeedsNextHop() {
					out.mp, out.mpLL, out.mpIPv6 = nextHopAddr(value[4:4+nhLen], out.mpFamily)
					out.mpVPNUnspecifiedPair = vpnUnspecifiedNextHopPair(value[4 : 4+nhLen])
				} else {
					out.mpIgnored = nhLen != 0
					out.mpRedirect = flowSpecRedirectNextHop(attrs, nhLen)
					if out.mpRedirect {
						out.mpRedirectAddr, _, _ = nextHopAddr(value[4:4+nhLen], out.mpFamily)
					}
				}
			}
		}
	}
	return out
}

// flowSpecRedirectNextHop reports whether a FlowSpec UPDATE's next hop is the
// target of its redirect/mirror-to-IP-next-hop action: the attribute section
// carries the 0x0800 community and the field holds an IPv4 or IPv6 address.
//
// draft-simpson-idr-flowspec-redirect-02 Section 3: "If an MP_REACH_NLRI
// containing one or more flow-spec NLRI does not have a valid IPv4 or IPv6
// address in its next-hop field, or the length of the next-hop is 0, then the
// redirect-to-IP extended community, if present, should be ignored." So any
// other length leaves the RFC 8955 Section 4 zero length in charge.
func flowSpecRedirectNextHop(attrs []byte, nhLen int) bool {
	if nhLen != 4 && nhLen != 16 {
		return false
	}
	_, _, value, found := attribute.AttrFind(attrs, attribute.AttrExtCommunity)
	if !found {
		return false
	}
	return attribute.FlowSpecRedirectsToNextHop(value)
}

// applyEgressNextHopIntent records the destination's next-hop rewrite on mods
// from the resolved export-chain intent, and returns true when next-hop self
// was required and the session holds no usable local address (selfWithheld).
//
// When f.hasStaticNextHop is true, this delegates straight to the precomputed
// zero-allocation static fast path (applyNextHopWireForBase). For dynamic
// export chains:
//   - Explicit IPv4/IPv6 addresses (NextHopModeExplicit) were already written
//     onto the chain's wire override by policychain.Apply and MUST NOT be
//     overwritten with self. When an explicit address is cross-family for a
//     section (for example an IPv6 address on a classic IPv4 route) and the
//     chain carries trailing auto-default next-hop:auto on ordinary eBGP,
//     trailing auto still applies to the untouched section so a third-party
//     next hop is never leaked.
//   - NextHopModeSelf and NextHopModeAuto (on ordinary eBGP) reuse f's
//     precomputed self wire buffers without allocating.
//   - Whole-UPDATE raw overrides (rawOverride) follow D-3 provenance checking
//     (matching forward_med.go): a later raw override that deliberately rewrote
//     a field's next-hop bytes wins; an earlier intent or trailing auto applies
//     only to fields left unchanged (or cleared code 3 with classic NLRI).
func applyEgressNextHopIntent(
	f *peerForwardFacts,
	intent policychain.NextHopIntent,
	rawOverride, afterRaw, hasAutoDefault bool,
	srcNextHop, baseNextHop nextHopValue,
	srcPayload, basePayload []byte,
	mods *filterapi.ModAccumulator,
) bool {
	if f.hasStaticNextHop {
		applyNextHopWireForBase(f, f.nhMode, baseNextHop, mods)
		return f.nhSelfWithheld
	}
	if rawOverride {
		return applyRawOverrideNextHopIntent(f, intent, afterRaw, hasAutoDefault, srcNextHop, baseNextHop, srcPayload, basePayload, mods)
	}
	if intent.Mode == policychain.NextHopModeExplicit && hasAutoDefault && f.isEBGP && !f.rsClient {
		return applyCrossFamilyFallbackAuto(f, intent.Addr, baseNextHop, mods)
	}
	if intentUsesSelf(f, intent) {
		if f.selfWithheld {
			return true
		}
		applyNextHopWireForBase(f, f.selfMode, baseNextHop, mods)
		return false
	}
	return false
}

// applyCrossFamilyFallbackAuto applies trailing next-hop:auto (self on eBGP)
// to any section of baseNextHop that an explicit export-chain next-hop address
// could not rewrite (e.g. an explicit IPv6 address on a classic IPv4 route).
func applyCrossFamilyFallbackAuto(f *peerForwardFacts, addr netip.Addr, baseNextHop nextHopValue, mods *filterapi.ModAccumulator) bool {
	withheld := false
	hasLegacy := baseNextHop.legacy.IsValid() || baseNextHop.classicPresence == nextHopClassicPresent
	if hasLegacy && !addr.Is4() {
		if f.selfWithheld {
			withheld = true
		} else {
			applySelfLegacyNextHop(f, f.selfMode, mods)
		}
	}
	if baseNextHop.mpFamily != (family.Family{}) && baseNextHop.mpFamily.NeedsNextHop() &&
		!explicitMPNextHopApplies(addr, baseNextHop.mpFamily) {
		if f.selfWithheld {
			withheld = true
		} else {
			applySelfMPNextHop(f, f.selfMode, mods, baseNextHop.mpFamily)
		}
	}
	return withheld
}

// explicitMPNextHopApplies reports whether addr can be encoded as an MP_REACH
// next hop for mpFamily under its NextHopProfile.
func explicitMPNextHopApplies(addr netip.Addr, mpFamily family.Family) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	profile := attribute.MPNextHopProfile(attribute.AFI(mpFamily.AFI), attribute.SAFI(mpFamily.SAFI))
	selected := addr
	if addr.Is4() {
		mapV4 := false
		if len(profile.Lengths) != 0 {
			mapV4 = !slices.Contains(profile.Lengths, profile.NextHopOctets(addr))
		}
		if mapV4 && !profile.MappedIPv4 {
			return false
		}
		selected = profile.SelectAddress(addr, mapV4)
	}
	size := profile.NextHopLen(selected, netip.Addr{})
	return size > 0 && profile.AdmitsNextHopOctets(size)
}

// rawOverrideUntouchedFields reports which next-hop sections of baseNextHop
// were NOT rewritten to a new address by a raw full-UPDATE override compared
// against srcNextHop/srcPayload. A raw override that stripped code 3 while
// keeping classic NLRI counts as untouched for legacy so an earlier explicit
// or self intent can supply the required NEXT_HOP.
func rawOverrideUntouchedFields(srcNextHop, baseNextHop nextHopValue, srcPayload, basePayload []byte) (legacyUntouched, mpUntouched bool) {
	if baseNextHop.legacy.IsValid() {
		legacyUntouched = baseNextHop.legacy == srcNextHop.legacy
	} else if baseNextHop.classicPresence == nextHopClassicPresent {
		legacyUntouched = true
	}
	if baseNextHop.mpFamily != (family.Family{}) && baseNextHop.mpFamily.NeedsNextHop() {
		mpUntouched = baseNextHop.mpFamily == srcNextHop.mpFamily &&
			bytes.Equal(payloadMPNextHopField(basePayload), payloadMPNextHopField(srcPayload))
	}
	return legacyUntouched, mpUntouched
}

// applyRawOverrideNextHopIntent applies D-3 next-hop provenance checking after
// a whole-UPDATE raw override ended the export chain early. A later raw
// override that deliberately changed a field's next-hop bytes wins (last-write-
// wins); an earlier explicit/self intent or trailing next-hop:auto applies
// only to fields left unchanged by the raw override.
func applyRawOverrideNextHopIntent(
	f *peerForwardFacts,
	intent policychain.NextHopIntent,
	afterRaw, hasAutoDefault bool,
	srcNextHop, baseNextHop nextHopValue,
	srcPayload, basePayload []byte,
	mods *filterapi.ModAccumulator,
) bool {
	legacyUntouched, mpUntouched := rawOverrideUntouchedFields(srcNextHop, baseNextHop, srcPayload, basePayload)
	if afterRaw {
		legacyUntouched = baseNextHop.legacy.IsValid() || baseNextHop.classicPresence != nextHopClassicAbsent
		mpUntouched = baseNextHop.mpFamily != (family.Family{}) && baseNextHop.mpFamily.NeedsNextHop()
	}
	if intent.Mode != policychain.NextHopModeUnspecified && !intent.AutoDefault {
		if intent.Mode == policychain.NextHopModeUnchanged {
			return false
		}
		if intent.Mode == policychain.NextHopModeExplicit {
			applyExplicitNextHopSections(intent.Addr, baseNextHop, legacyUntouched, mpUntouched, mods)
			return false
		}
		if intentUsesSelf(f, intent) {
			return applySelfSections(f, baseNextHop, legacyUntouched, mpUntouched, mods)
		}
		return false
	}
	if !hasAutoDefault {
		return false
	}
	if !f.isEBGP {
		return false
	}
	if f.rsClient {
		return false
	}
	return applySelfSections(f, baseNextHop, legacyUntouched, mpUntouched, mods)
}

func applySelfSections(f *peerForwardFacts, baseNextHop nextHopValue, applyLegacy, applyMP bool, mods *filterapi.ModAccumulator) bool {
	withheld := false
	if applyLegacy {
		if f.selfWithheld {
			withheld = true
		} else {
			applySelfLegacyNextHop(f, f.selfMode, mods)
		}
	}
	if applyMP {
		if f.selfWithheld {
			withheld = true
		} else {
			applySelfMPNextHop(f, f.selfMode, mods, baseNextHop.mpFamily)
		}
	}
	return withheld
}

// rawOverrideSelfWithheldForSection reports whether next-hop-self withholding
// applies specifically to sectionBase when a mixed UPDATE is partitioned after
// a raw override, so a sibling whose next hop was rewritten by the raw filter
// is not wrongly withheld by another sibling's missing local address.
func rawOverrideSelfWithheldForSection(
	f *peerForwardFacts,
	intent policychain.NextHopIntent,
	afterRaw, hasAutoDefault bool,
	srcNextHop, sectionBase nextHopValue,
	srcPayload, sectionPayload []byte,
) bool {
	if !f.selfWithheld {
		return false
	}
	legacyUntouched, mpUntouched := rawOverrideUntouchedFields(srcNextHop, sectionBase, srcPayload, sectionPayload)
	if afterRaw {
		legacyUntouched = sectionBase.legacy.IsValid() || sectionBase.classicPresence != nextHopClassicAbsent
		mpUntouched = sectionBase.mpFamily != (family.Family{}) && sectionBase.mpFamily.NeedsNextHop()
	}
	if !legacyUntouched && !mpUntouched {
		return false
	}
	if intent.Mode != policychain.NextHopModeUnspecified && !intent.AutoDefault {
		return intentUsesSelf(f, intent)
	}
	return hasAutoDefault && f.isEBGP && !f.rsClient
}

// applyExplicitNextHopSections records an earlier chain member's explicit
// next-hop address onto mods for each untouched section after a whole-UPDATE
// raw override ended the chain early (D-3), honoring NextHopProfile width and
// MappedIPv4 rules.
func applyExplicitNextHopSections(addr netip.Addr, baseNextHop nextHopValue, applyLegacy, applyMP bool, mods *filterapi.ModAccumulator) {
	if !addr.IsValid() {
		return
	}
	addr = addr.Unmap()
	if applyLegacy && addr.Is4() {
		v4 := addr.As4()
		mods.OpCopy(3, filterapi.AttrModSet, v4[:])
	}
	if applyMP && baseNextHop.mpFamily != (family.Family{}) && baseNextHop.mpFamily.NeedsNextHop() {
		profile := attribute.MPNextHopProfile(attribute.AFI(baseNextHop.mpFamily.AFI), attribute.SAFI(baseNextHop.mpFamily.SAFI))
		selected := addr
		if addr.Is4() {
			mapV4 := false
			if len(profile.Lengths) != 0 {
				mapV4 = !slices.Contains(profile.Lengths, profile.NextHopOctets(addr))
			}
			if mapV4 && !profile.MappedIPv4 {
				return
			}
			selected = profile.SelectAddress(addr, mapV4)
		}
		size := profile.NextHopLen(selected, netip.Addr{})
		if size == 0 {
			return
		}
		if !profile.AdmitsNextHopOctets(size) {
			return
		}
		var buf [vpnNextHopPairOctets]byte
		n := profile.WriteNextHops(buf[:], 0, selected, netip.Addr{})
		if n > 0 {
			mods.OpCopy(14, filterapi.AttrModSet, buf[:n])
		}
	}
}

// resolveRedirectNextHop chooses the FlowSpec 0x0800 redirect-to-IP next-hop
// decision for one destination from either its precomputed static facts or the
// export chain's resolved next-hop intent (with D-3 raw-override provenance).
func resolveRedirectNextHop(
	f *peerForwardFacts,
	intent policychain.NextHopIntent,
	rawOverride, hasAutoDefault bool,
	srcNextHop, baseNextHop nextHopValue,
	srcPayload, basePayload []byte,
) redirectNextHop {
	if f.hasStaticNextHop {
		return f.redirect
	}
	if !f.redirectEnabled {
		return redirectNextHop{action: redirectStrip}
	}
	if rawOverride {
		if intent.Mode != policychain.NextHopModeUnspecified && !intent.AutoDefault {
			return redirectForIntent(f, intent)
		}
		if hasAutoDefault && baseNextHop.mpRedirect &&
			baseNextHop.mpFamily == srcNextHop.mpFamily &&
			bytes.Equal(payloadMPNextHopField(basePayload), payloadMPNextHopField(srcPayload)) {
			return redirectForIntent(f, policychain.NextHopIntent{Mode: policychain.NextHopModeAuto, AutoDefault: true})
		}
		return redirectNextHop{action: redirectKeep}
	}
	return redirectForIntent(f, intent)
}

// applyNextHopFamily enforces the same family contract as origination before
// any egress next-hop decision. RFC 8955 Section 4: "When advertising Flow
// Specifications, the Length of the Next-Hop Network Address MUST be set to 0.
// The Network Address of the Next-Hop field MUST be ignored."
//
// The exception is a FlowSpec route whose action is redirect-to-IP-next-hop
// (base.mpRedirect): its next hop is the redirect target, so the destination's
// precomputed decision (f.redirect, precomputeRedirectNextHop) keeps, rewrites
// or strips it. payload is the one base was read from; it is read again only
// when an operation names EXTENDED_COMMUNITIES.
//
// Clear only MP operations, retaining a genuine legacy sibling's NEXT_HOP.
// Reuse existing operation slots rather than growing the accumulator. Received
// bytes remain immutable; the registered handler materializes the field in the
// destination-owned output. An already empty, unchanged field costs no edit
// and keeps the forwarding identity path. MUST be called after every egress
// step and applyFactsSendCommunity, whose operations it reads.
func applyNextHopFamily(f *peerForwardFacts, mods *filterapi.ModAccumulator, base nextHopValue, payload []byte) {
	applyNextHopFamilyRedirect(&f.redirect, mods, base, payload)
}

// applyNextHopFamilyRedirect is applyNextHopFamily against an already-resolved
// FlowSpec redirect decision (static or dynamic export-chain intent).
func applyNextHopFamilyRedirect(redirect *redirectNextHop, mods *filterapi.ModAccumulator, base nextHopValue, payload []byte) {
	if base.mpFamily.NeedsNextHop() {
		return
	}
	if base.mpRedirect && base.mpRedirectRefused {
		discardRedirectAction(mods, payload)
		return
	}
	if base.mpRedirect {
		applyRedirectNextHop(redirect, mods, base.mpFamily.AFI, payload)
		return
	}
	setMPNextHop(mods, nil, base.mpIgnored)
}

// applyRedirectNextHop writes this destination's redirect-to-IP next hop.
// Keep records nothing, so the received address leaves unchanged; rewrite
// replaces every MP next-hop operation with the precomputed address of the
// rule's family; strip falls back to the RFC 8955 Section 4 zero length.
//
// Keep and rewrite also fall back to the zero length when this destination's
// operations take the 0x0800 community off the route (an egress community
// strip, a replacement or a suppression): RFC 8955 Section 4, "When
// advertising Flow Specifications, the Length of the Next-Hop Network Address
// MUST be set to 0", holds for every route that leaves without the action, and
// a next hop sent without it is an address no action names.
func applyRedirectNextHop(redirect *redirectNextHop, mods *filterapi.ModAccumulator, afi family.AFI, payload []byte) {
	var hop []byte
	switch redirect.action {
	case redirectKeep:
		if redirectActionLeaves(mods, payload) {
			return
		}
	case redirectRewrite:
		hop = redirect.hop(afi)
		if hop != nil && !redirectActionLeaves(mods, payload) {
			hop = nil
		}
	case redirectStrip, redirectUnspecified:
		// Unspecified is a facts snapshot precomputeRedirectNextHop never saw:
		// the zero length is the RFC 8955 Section 4 answer that cannot leak an
		// address this destination was not meant to receive.
	}
	setMPNextHop(mods, hop, true)
}

// discardRedirectAction takes every received redirect-to-IP community off a
// route whose action the EBGP check refused, and sends the RFC 8955 Section 4
// zero next-hop length the route now owes, since no action names its address.
// The Remove operations reference the received bytes in place: no allocation.
//
// draft-simpson-idr-flowspec-redirect-02 Section 3: "the BGP speaker SHOULD
// discard the redirect-to-ip extended community (and not propagate it further
// with the flow-spec route)".
func discardRedirectAction(mods *filterapi.ModAccumulator, payload []byte) {
	value := payloadExtCommunities(payload)
	for off := 0; off+8 <= len(value); off += 8 {
		ec := value[off : off+8 : off+8]
		if attribute.FlowSpecRedirectsToNextHop(ec) {
			mods.Op(uint8(attribute.AttrExtCommunity), filterapi.AttrModRemove, ec)
		}
	}
	setMPNextHop(mods, nil, true)
}

// redirectActionLeaves reports whether the destination's UPDATE still carries a
// redirect-to-IP community once its EXTENDED_COMMUNITIES operations apply. It
// follows the community handler's order (filter_community genericCommunityHandler):
// the last Set or Suppress overrides every Remove and Add, a Suppress or an
// empty Set drops the attribute, and otherwise an added redirect community
// leaves, and each received one survives unless a Remove names it whole. A destination with no such operation costs
// one scan of the operation list and no attribute walk.
//
// Allocation-free: the operation list and the attribute section are read in
// place.
func redirectActionLeaves(mods *filterapi.ModAccumulator, payload []byte) bool {
	ops := mods.Ops()
	last := -1
	touched := false
	for i := range ops {
		if ops[i].Code != uint8(attribute.AttrExtCommunity) {
			continue
		}
		touched = true
		if ops[i].Action == filterapi.AttrModSet || ops[i].Action == filterapi.AttrModSuppress {
			last = i
		}
	}
	if !touched {
		return true
	}
	if last >= 0 {
		if ops[last].Action == filterapi.AttrModSuppress {
			return false
		}
		return attribute.FlowSpecRedirectsToNextHop(ops[last].Buf)
	}
	for i := range ops {
		if ops[i].Code == uint8(attribute.AttrExtCommunity) && ops[i].Action == filterapi.AttrModAdd &&
			attribute.FlowSpecRedirectsToNextHop(ops[i].Buf) {
			return true // an egress tag adds the action back
		}
	}
	value := payloadExtCommunities(payload)
	for off := 0; off+8 <= len(value); off += 8 {
		ec := value[off : off+8]
		if !attribute.FlowSpecRedirectsToNextHop(ec) {
			continue
		}
		if !extCommunityRemoved(ops, ec) {
			return true
		}
	}
	return false
}

// extCommunityRemoved reports whether a Remove operation on
// EXTENDED_COMMUNITIES names the 8-octet community ec, reading each operation's
// buffer in whole communities as the community handler does.
func extCommunityRemoved(ops []filterapi.AttrOp, ec []byte) bool {
	for i := range ops {
		if ops[i].Code != uint8(attribute.AttrExtCommunity) {
			continue
		}
		if ops[i].Action != filterapi.AttrModRemove {
			continue
		}
		buf := ops[i].Buf
		for off := 0; off+8 <= len(buf); off += 8 {
			if bytes.Equal(buf[off:off+8], ec) {
				return true
			}
		}
	}
	return false
}

// payloadExtCommunities returns the EXTENDED_COMMUNITIES value of an UPDATE
// payload, or nil when it carries none or does not parse.
func payloadExtCommunities(payload []byte) []byte {
	sections, err := wire.ParseUpdateSections(payload)
	if err != nil {
		return nil
	}
	attrs := sections.Attrs(payload)
	if attrs == nil {
		return nil
	}
	_, _, value, found := attribute.AttrFind(attrs, attribute.AttrExtCommunity)
	if !found {
		return nil
	}
	return value
}

// setMPNextHop points every MP_REACH_NLRI Set operation at hop, and records
// one when none exists and add is true. A nil hop is the empty field.
func setMPNextHop(mods *filterapi.ModAccumulator, hop []byte, add bool) {
	found := false
	ops := mods.Ops()
	for i := range ops {
		if ops[i].Code == uint8(attribute.AttrMPReachNLRI) && ops[i].Action == filterapi.AttrModSet {
			ops[i] = filterapi.AttrOp{Code: uint8(attribute.AttrMPReachNLRI), Action: filterapi.AttrModSet, Buf: hop}
			found = true
		}
	}
	if add && !found {
		mods.Op(uint8(attribute.AttrMPReachNLRI), filterapi.AttrModSet, hop)
	}
}

// modsNextHop reports the NEXT_HOP this destination's accumulated operations
// write, and whether any operation writes one at all.
//
// Both writers of a next hop on the egress rails record an AttrModSet here:
// applyFactsNextHop (peer_forward_facts.go) for a configured next-hop mode, and
// an egress filter for a policy rewrite. Later Sets win, which is what
// genericAttrSetHandler and mpReachNextHopHandler (filter_delta_handlers.go)
// both do with the operation list. MP selects the last nonempty Set before
// checking its width. An unsupported final Set keeps the received field, not
// an earlier valid replacement. Empty Sets are ignored for forwarding families.
//
// Codes 3 and 14 are collected independently because one destination can carry
// both: applyFactsNextHop records the legacy address and the family-permitted
// MP_REACH form together for an IPv4 next-hop mode.
func modsNextHop(mods *filterapi.ModAccumulator, fam family.Family) (nextHopValue, bool) {
	var out nextHopValue
	set := false
	var selected []byte
	for _, op := range mods.Ops() {
		if op.Action != filterapi.AttrModSet {
			continue
		}
		switch op.Code {
		case uint8(attribute.AttrNextHop):
			if len(op.Buf) == 4 {
				out.legacy = netip.AddrFrom4([4]byte(op.Buf))
				set = true
			}
		case uint8(attribute.AttrMPReachNLRI):
			if len(op.Buf) == 0 {
				if fam.NeedsNextHop() {
					continue
				}
			}
			selected = op.Buf
		}
	}
	profile := attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI))
	if !profile.AdmitsNextHopOctets(len(selected)) {
		return out, set
	}
	out.mp, out.mpLL, out.mpIPv6 = nextHopAddr(selected, fam)
	out.mpWireLen = uint8(len(selected)) // AdmitsNextHopOctets bounds this at 48.
	out.mpVPNUnspecifiedPair = vpnUnspecifiedNextHopPair(selected)
	return out, true
}

// effectiveNextHop merges replacements into the fields this destination's
// section carries. An MP operation cannot create MP_REACH_NLRI without its
// source NLRI (mpReachNextHopHandler), and a native-only section has no legacy
// route to govern. Parsed classic NLRI can acquire code 3 through a Set even
// when the source had no code 3. An unparsed classifier with no MP family can
// inspect a configured Set before its source has been modeled.
// Replacing either field MUST retain the untouched sibling's identity.
func effectiveNextHop(mods *filterapi.ModAccumulator, base nextHopValue) nextHopValue {
	var legacyActive bool
	switch base.classicPresence {
	case nextHopClassicUnspecified:
		legacyActive = base.legacy.IsValid()
		if base.mpFamily == (family.Family{}) {
			legacyActive = true
		}
	case nextHopClassicPresent:
		legacyActive = true
	case nextHopClassicAbsent:
		base.legacy = netip.Addr{}
	}
	written, set := modsNextHop(mods, base.mpFamily)
	if !set {
		return base
	}
	if legacyActive {
		if written.legacy.IsValid() {
			base.legacy = written.legacy
		}
	}
	if base.mpFamily == (family.Family{}) {
		return base
	}
	if written.mpWireLen == 0 {
		return base
	}
	if !base.mpFamily.NeedsNextHop() {
		// FlowSpec's address is a redirect target, not a forwarding next hop.
		// redirectNextHopIsPeerOwn judges its selected value separately.
		return base
	}
	base.mp, base.mpLL = written.mp, written.mpLL
	base.mpWireLen = written.mpWireLen
	base.mpIPv6 = written.mpIPv6
	base.mpVPNUnspecifiedPair = written.mpVPNUnspecifiedPair
	return base
}

// egressNextHopIsPeerOwn answers, for ONE destination, whether the NEXT_HOP it
// is about to be sent is that destination's OWN address.
//
// RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL NOT be
// advertised to a peer using an address of that peer as NEXT_HOP."
//
// Telling a peer to reach a destination through itself is a blackhole: the peer
// resolves the next hop to one of its own interfaces and the traffic never
// leaves it. The hazard has one shape and three producers, so the question is
// asked about the ADDRESS that will be on the wire rather than about any one
// producer:
//
//   - a configured next-hop mode, recorded by applyFactsNextHop. This is the
//     operator pointing every route at a fixed address, so it hits every route
//     to that destination rather than one.
//   - an egress filter's next-hop rewrite, which reaches the rails as the same
//     operation and is read the same way. A policy may not grant what the RFC
//     refuses, and this is why the question is asked AFTER the filter pass.
//   - the received NEXT_HOP carried through unchanged, which is the third-party
//     next hop Section 5.1.3 case 2 permits. A route server relaying one client's
//     third-party next hop to the client that OWNS that address is the everyday
//     way this arises, and it is why the check is on both rails.
//
// A Set replaces its own field, leaving the sibling intact. base is the
// payload the rebuild runs over, read once per UPDATE by the caller and re-read
// only for a destination whose base differs (the shape applyFactsMED uses).
//
// Allocation-free: netip.Addr comparisons over a fixed-size operation list.
func egressNextHopIsPeerOwn(f *peerForwardFacts, mods *filterapi.ModAccumulator, base nextHopValue) bool {
	if !f.addr.IsValid() {
		return false
	}
	if effectiveNextHop(mods, base).has(f.addr) {
		return true
	}
	if base.mpRedirect {
		return redirectNextHopIsPeerOwn(f, mods, base)
	}
	return false
}

// redirectNextHopIsPeerOwn is egressNextHopIsPeerOwn for a FlowSpec
// redirect-to-IP route. Its last MP_REACH_NLRI Set selects the target, or the
// received base.mpRedirectAddr remains. An empty Set strips it.
// draft-simpson-idr-flowspec-redirect-02 Section 3 sends matching
// packets "towards" that address, and one that is the destination's own sends
// them back into it.
func redirectNextHopIsPeerOwn(f *peerForwardFacts, mods *filterapi.ModAccumulator, base nextHopValue) bool {
	if !f.addr.IsValid() {
		return false
	}
	address := base.mpRedirectAddr
	for _, op := range mods.Ops() {
		if op.Code == uint8(attribute.AttrMPReachNLRI) && op.Action == filterapi.AttrModSet {
			// The materializer strips every other redirect-field width.
			address = netip.Addr{}
			switch len(op.Buf) {
			case 4, 16:
				address, _, _ = nextHopAddr(op.Buf, base.mpFamily)
			}
		}
	}
	if !address.IsValid() {
		return false
	}
	return address == f.addr.Unmap().WithZone("")
}

// originatedNextHopIsPeerOwn checks the direct single-route announce writer.
// RFC 4271 Section 5.1.3 states:
//
//	"A route originated by a BGP speaker SHALL NOT be advertised to a peer
//	 using an address of that peer as NEXT_HOP."
//
// egressNextHopIsPeerOwn checks relayed routes. This helper serves only the
// direct single-announcement writer. The general typed and raw origination
// writers call nextHopValue.has in their own final admission guards.
// All compare the address offered to the destination with that peer's address.
//
// This helper reads the built body after the direct announcement writer's
// export chain, rather than trusting its RouteSpec's next hop. Static routes,
// default-originate, RIB drains, announce batches and stale re-advertise use
// writeUpdateGated's typed admission. Raw body and full-packet commands use
// writeOriginatedRawUpdate, which preserves permitted withdrawals and family
// siblings when it withholds a peer-own announcement. These paths share
// nextHopValue.has to compare wire-address identity, while retaining their
// own encoding, policy and buffer-ownership boundaries.
//
// A withdrawal and an End-of-RIB marker reach this with no NEXT_HOP and no
// MP_REACH_NLRI, so they answer false without a special case.
//
// NO EXEMPTION FOR AN ADDRESS THAT IS ALSO ZE'S OWN, and the temptation is real.
// `next-hop self` resolves to Ze's local address on the session
// (precomputeNextHop, peer_forward_facts.go), so on a fixture whose two ends
// carry ONE address every originated route is withheld here and the fixture goes
// red. That reads like a false positive and is not one. Section 5.1.3's
// prohibition is SHALL NOT and its "use its own IP address" is only SHOULD, so
// the prohibition governs wherever the two name one value. BIRD lands the same
// way: bgp_update_next_hop_ip (proto/bgp/packets.c) tests the final next hop
// against remote_ip AFTER its own next-hop-self substitution and withdraws the
// route. FRR compares nothing on that path and emits the violating address. A
// session whose two ends hold one address is a topology no hardware reaches, and
// a fixture that reaches it is the thing to fix. Owner decision, 2026-08-15.
//
// Allocation-free: payloadNextHop walks the attribute headers in place.
func originatedNextHopIsPeerOwn(body []byte, peer netip.Addr) bool {
	if !peer.IsValid() {
		return false
	}
	return payloadNextHop(body).has(peer)
}

// linkLocalOnly reports whether the MP_REACH next hop this UPDATE offers is a
// Link-Local-only Next Hop, the 16-octet form of
// draft-ietf-idr-linklocal-capability Section 3.
//
// The complete field width distinguishes the plain single address from an
// RD-framed single. An absent second address alone cannot distinguish them.
func (n nextHopValue) linkLocalOnly() bool {
	// draft-ietf-idr-linklocal-capability Section 3: "If an implementation
	// intends to send a single IPv6 Link-Local forwarding address in the Next
	// Hop field of the MP_REACH_NLRI, it MUST set the length of the Next Hop
	// field to 16 and include only the IPv6 Link-Local address in the Next Hop
	// field."
	if n.mpWireLen != 16 {
		return false
	}
	if n.mpLL.IsValid() {
		return false
	}
	return n.mp.Is6() && n.mp.IsLinkLocalUnicast()
}

// egressNextHopIsLinkLocalOnly answers, for ONE destination, whether the
// MP_REACH next hop it is about to be sent is a Link-Local-only Next Hop.
//
// It resolves the address the same way egressNextHopIsPeerOwn does, and for the
// same reason: a next-hop rewrite recorded in mods replaces the payload's
// address, so the question is asked about the bytes the rebuild will emit. That
// is what lets ONE test answer both halves of the route-reflector rule
// (reactor_api_forward.go): a client the operator configured next-hop-self for
// carries ze's own address here and is no longer link-local-only, which is the
// rewrite Section 4 offers as the first of its two answers.
func egressNextHopIsLinkLocalOnly(mods *filterapi.ModAccumulator, base nextHopValue) bool {
	return effectiveNextHop(mods, base).linkLocalOnly()
}

// egressNextHopLinkLocalOnlyRefused answers, for ONE destination, whether the
// MP_REACH_NLRI next hop it is about to be sent is a Link-Local-only Next Hop
// the destination's session may not carry.
//
// draft-ietf-idr-linklocal-capability Section 2: "When the capability has not
// been negotiated, the procedures in this document do not apply." Section 5
// adds the Extended Next Hop half for IPv4 NLRI. Peer.linkLocalOnlyNextHopRefused
// (peer.go) holds both, and the announce rail (Peer.resolveNextHop) asks the same
// method, so the rails cannot disagree.
//
// The address asked is the one the rebuild will emit, whoever chose it: one
// recorded in mods by a configured next-hop mode or a filter, or the received
// one relayed unchanged. Next hop self is built from the session's connected
// endpoint (precomputeNextHop, peer_forward_facts.go), and on a session that
// runs over a link-local address that endpoint is link-local. A received
// Link-Local-only next hop is refused too, because RFC 2545 Section 3 makes the
// Global address mandatory in the field: "A BGP speaker shall advertise to its
// peer in the Network Address of Next Hop field the global IPv6 address of the
// next hop, potentially followed by the link-local IPv6 address of the next
// hop." The draft's Section 3 says the Link-Local-only form "received without
// the Link-Local Next Hop Capability having been negotiated is not conformant
// with [RFC2545]".
//
// A destination base with no MP_REACH_NLRI carries no field to write the
// address into, so it answers false.
func egressNextHopLinkLocalOnlyRefused(dest *Peer, mods *filterapi.ModAccumulator, base nextHopValue) bool {
	if base.mpFamily == (family.Family{}) {
		return false
	}
	emitted := effectiveNextHop(mods, base)
	// A valid second address is the 32-octet RFC 2545 Section 3 pair, whose
	// first address is the Global one: never the Link-Local-only form.
	if !emitted.linkLocalOnly() {
		return false
	}
	return dest.linkLocalOnlyNextHopRefused(emitted.mp, base.mpFamily)
}

// applyEgressNextHopScope normalizes the effective MP next-hop field for ONE
// destination, after policy and the configured next-hop rewrite.
//
// draft-ietf-idr-linklocal-capability Section 4: "When sending a message to an
// external peer X, and the peer is multiple IP hops away from the speaker (aka
// "multihop EBGP"): * Link-Local IPv6 next hops MUST NOT be included." The same
// Section says it of an internal peer: "If the internal peer is more than one
// IP hop away, the BGP speaker MUST NOT include a Link-Local IPv6 next hop."
// RFC 2545 Section 3 binds every session, negotiated or not: "The link-local
// address shall be included in the Next Hop field if and only if the BGP
// speaker shares a common subnet with the entity identified by the global IPv6
// address carried in the Network Address of Next Hop field and the peer the
// route is being advertised to."
//
// Under next hop unchanged or auto, applyFactsNextHop records nothing. A
// speaker-owned global introduced by policy still needs the configured own
// Link-Local on a common subnet, and a received pair must lose its Link-Local
// outside that subnet. The last nonempty MP_REACH_NLRI Set wins only when its
// width can be materialized; an unsupported final Set retains basePayload.
//
// For the plain forms the destination and effective Global must belong to ONE
// connected prefix (RFC 2545 Section 3). For VPN-IPv6 the destination alone must
// share a connected prefix with the speaker, wherever the Global is (RFC 4659
// Section 3.2.1.1; linkLocalConditionFor): "The link-local address shall be
// included in the Next Hop field if and only if the advertising BGP speaker
// shares a common subnet with the peer the route is being advertised to
// [BGP-IPv6]." Source-peer membership cannot
// substitute for either. A nil scope has read no interface table and proves no
// common subnet, so the Link-Local is removed.
//
// A pair with an invalid address in either slot MUST remain intact here:
// trimming it would hide the pair's invalid form from egressNextHopWithheld,
// which MUST refuse it through the existing per-section withdrawal path.
// A selected pair naming the recipient in either slot MUST also remain intact
// for that gate; only a legitimate replacement can supersede its identity.
//
// Plain IPv6 next-hop bytes (RFC 2545 Section 3; MP_REACH value offset +4):
//
//	+0                    +16                    +32
//	| Global IPv6 (16 B)  | Link-Local IPv6 (16 B) |
//
// The single-address form ends at +16; the paired form ends at +32.
//
// VPN-IPv6 next-hop bytes (RFC 4659 Section 3.2.1.1), a zero RD before each
// address. The 24-octet form is raised and the 48-octet form trimmed as the
// plain forms are, on the VPN-IPv6 condition above:
//
//	+0      +8                    +24     +32                   +48
//	| RD=0  | Global IPv6 (16 B)  | RD=0  | Link-Local IPv6 (16 B) |
//
// A trimmed field aliases its original operation or payload. A newly constructed
// pair is copied into mods' owned storage; no stack-backed slice is retained.
func applyEgressNextHopScope(dest *Peer, facts *peerForwardFacts, mods *filterapi.ModAccumulator, basePayload []byte, baseFamily family.Family) {
	if baseFamily == (family.Family{}) {
		return
	}
	// RFC 8955 Section 4: "The Network Address of the Next-Hop field
	// MUST be ignored." applyNextHopFamily owns the redirect exception too.
	if !baseFamily.NeedsNextHop() {
		return
	}
	field := payloadMPNextHopField(basePayload)
	var selected []byte
	for _, op := range mods.Ops() {
		if op.Code != uint8(attribute.AttrMPReachNLRI) {
			continue
		}
		if op.Action == filterapi.AttrModSet {
			if len(op.Buf) != 0 {
				selected = op.Buf
			}
		}
	}
	profile := attribute.MPNextHopProfile(attribute.AFI(baseFamily.AFI), attribute.SAFI(baseFamily.SAFI))
	// Match mpReachNextHopHandler: an unsupported last nonempty Set keeps
	// the received field, rather than reviving an earlier valid replacement.
	if profile.AdmitsNextHopOctets(len(selected)) {
		field = selected
	}
	if profile.IPv6Roles {
		if !profile.AdmitsNextHopOctets(len(field)) {
			// RFC 2545 Section 3; RFC 8950 Section 3; RFC 9830 Section 2.1.
			// Preserve a wrong-width field instead of hiding it by RD stripping.
			return
		}
	}
	hops, err := profile.DecodeNextHopField(attribute.AFI(baseFamily.AFI), field)
	if err != nil {
		return
	}
	addresses := hops.Slice()
	if len(addresses) == 0 {
		return
	}
	condition := linkLocalConditionFor(baseFamily)
	global := addresses[0].Unmap()
	if len(addresses) == 1 {
		if !profile.IPv6Roles {
			if !profile.RDPerAddress {
				return
			}
		}
		// Codec-only unprefixed compatibility is not permission to add an RD
		// or reinterpret a received field when constructing its second unit.
		if len(field) != profile.NextHopOctets(addresses[0]) {
			return
		}
		if profile.RDPerAddress {
			if [attribute.RDSize]byte(field[:attribute.RDSize]) != ([attribute.RDSize]byte{}) {
				return
			}
		}
		// RFC 2545 Section 3; RFC 4659 Section 3.2.1.1: use the family's
		// common-subnet condition and the next-hop entity's own Link-Local.
		ll := egressLinkLocal(dest, facts, global, condition)
		if !ll.IsValid() {
			return
		}
		pairOctets := profile.NextHopLen(addresses[0], ll)
		if !profile.AdmitsNextHopOctets(pairOctets) {
			return
		}
		var pair [vpnNextHopPairOctets]byte
		copy(pair[:], field)
		// RFC 2545 Section 3; RFC 4659 Section 3.2.1.1. Retain the raw first
		// unit and let the profile write only the added address and its RD.
		profile.WriteNextHops(pair[:], len(field), ll, netip.Addr{})
		mods.OpCopy(uint8(attribute.AttrMPReachNLRI), filterapi.AttrModSet, pair[:pairOctets])
		return
	}
	// Complete-field decoding has exactly two equally framed IPv6 units.
	// Trim by raw unit count so received RDs and generic fallback framing stay
	// byte-identical, including codec-only unprefixed VPN fields.
	globalOctets := len(field) / len(addresses)
	second := addresses[1].Unmap()
	if !second.Is6() || !second.IsLinkLocalUnicast() {
		return
	}
	if (nextHopValue{mp: global, mpLL: second}).has(facts.addr) {
		return
	}
	vpnPair := false
	if !global.Is6() || !global.IsGlobalUnicast() {
		vpnPair = vpnUnspecifiedNextHopPair(field)
		if !vpnPair {
			return
		}
	}
	if scope := dest.llScope.Load(); scope != nil {
		if scope.peerOnLink {
			// RFC 4659 Section 3.2.1.1 explicitly uses an unspecified Global
			// for VPN-IPv6 speakers peering only over link-local addresses.
			if vpnPair {
				if vpnIPv6LinkLocalPeering(facts, baseFamily) {
					return
				}
			}
			// RFC 2545 Section 3's joint condition, or RFC 4659 Section
			// 3.2.1.1's peer-only one for VPN-IPv6.
			if scope.holdsCommonSubnet(global, condition) {
				return
			}
		}
	}
	mods.Op(uint8(attribute.AttrMPReachNLRI), filterapi.AttrModSet, field[:globalOctets])
}

// vpnNextHopPairOctets is the RFC 4659 Section 3.2.1.1 VPN-IPv6 pair:
// RD(8) + Global(16), RD(8) + Link-Local(16).
const vpnNextHopPairOctets = 48

// egressLinkLocal returns the Link-Local to follow global toward dest: the
// configured speaker Link-Local when global is the speaker's, the neighbor
// table's Link-Local of the router holding global otherwise, or the zero Addr
// when the family's common-subnet condition does not hold for this destination
// (linkScope.linkLocalNextHop decides; linkLocalConditionFor names the
// condition).
//
// Only an IPv6 global unicast address is raised: an unspecified, loopback or
// multicast first address is judged by the egress gates, never paired here.
func egressLinkLocal(dest *Peer, facts *peerForwardFacts, global netip.Addr, condition linkLocalCondition) netip.Addr {
	if !global.Is6() {
		return netip.Addr{}
	}
	if !global.IsGlobalUnicast() {
		return netip.Addr{}
	}
	configured := dest.settings.LinkLocal.Unmap()
	scope := dest.llScope.Load()
	if scope == nil {
		return netip.Addr{}
	}
	if !scope.peerOnLink {
		return netip.Addr{}
	}
	owners := facts.nextHopOwners()
	return scope.linkLocalNextHop(configured, global, owners.classify(global), condition)
}

// vpnUnspecifiedNextHopPair recognizes the exact 48-octet RFC 4659
// Section 3.2.1.1 form. The first 32 octets hold the zero RD, unspecified
// Global, and the second zero RD. A single unspecified address is not this form.
func vpnUnspecifiedNextHopPair(field []byte) bool {
	if len(field) != 48 {
		return false
	}
	if [32]byte(field[:32]) != ([32]byte{}) {
		return false
	}
	return netip.AddrFrom16([16]byte(field[32:])).IsLinkLocalUnicast()
}

// vpnIPv6LinkLocalPeering identifies RFC 4659 Section 3.2.1.1's peering
// exception using the established session's captured local endpoint. Configured
// LocalAddress cannot substitute for the address the peer actually connects to.
func vpnIPv6LinkLocalPeering(f *peerForwardFacts, fam family.Family) bool {
	if fam != (family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}) {
		return false
	}
	if f == nil {
		return false
	}
	if !f.connectedLocal.Is6() {
		return false
	}
	if !f.connectedLocal.IsLinkLocalUnicast() {
		return false
	}
	return f.addr.Is6() && f.addr.IsLinkLocalUnicast()
}

// destOnLink reports whether dest is one IP hop away: a connected subnet of
// this speaker holds its address (Peer.llScope, linkScope.peerOnLink).
//
// A nil scope has read no interface table and proves no shared subnet, so it
// answers false, for the reason linkScope.linkLocalNextHop gives. Pair trimming
// reads the same snapshot's peerOnLink field before checking the Global entity.
func destOnLink(dest *Peer) bool {
	scope := dest.llScope.Load()
	if scope == nil {
		return false
	}
	return scope.peerOnLink
}

// egressNextHopLinkLocalOnlyOffLink answers, for ONE destination, whether the
// MP_REACH_NLRI next hop it is about to be sent is Link-Local-only while the
// destination is more than one IP hop away.
//
// draft-ietf-idr-linklocal-capability Section 4: "If the internal peer is more
// than one IP hop away, the BGP speaker MUST NOT include a Link-Local IPv6 next
// hop." Of a multihop external peer: "Link-Local IPv6 next hops MUST NOT be
// included." Removing the only address leaves none, and Section 4 then says:
// "If, after completing these procedures, there are no IPv6 next hop addresses
// included in the next hop, the BGP route MUST not be advertised to its peer.
// Instead, treat-as-withdraw (Section 2 of [RFC7606]) is used." Of the external
// peer it adds: "If a Global IPv6 next hop is not included, the route MUST NOT
// be advertised to the external peer (treat-as-withdraw)."
// RFC 2545 Section 3 binds every session the same way: "The link-local address
// shall be included in the Next Hop field if and only if the BGP speaker shares
// a common subnet with the entity identified by the global IPv6 address carried
// in the Network Address of Next Hop field and the peer the route is being
// advertised to."
//
// applyEgressNextHopScope removes the Link-Local half of a pair, which leaves a
// Global. This is the case with no Global to leave: a received 16-octet
// Link-Local-only field relayed under next hop unchanged or auto. RD-framed
// standalone fields instead fail the usable-Global gate, even on-link.
// The question is mode-independent, because
// it is asked of the address about to be written: a next-hop rewrite recorded
// in mods replaces the received one and this answers false. An on-link
// destination keeps the received Link-Local ("the speaker can use the received
// Link-Local IPv6 address, provided that peer X is directly attached").
//
// Unspecified and multicast Global addresses are refused independently by
// egressNextHopWithheld, regardless of the destination's subnet.
func egressNextHopLinkLocalOnlyOffLink(dest *Peer, mods *filterapi.ModAccumulator, base nextHopValue) bool {
	if destOnLink(dest) {
		return false
	}
	return effectiveNextHop(mods, base).linkLocalOnly()
}

// egressNextHopRelayedLinkLocalDifferentSegment reports whether a relayed
// 16-octet Link-Local-only next hop is about to cross from the receiving peer's
// connected subnet onto a different connected subnet of this speaker.
//
// draft-ietf-idr-linklocal-capability Section 4 permits relaying a received
// Link-Local next hop to an internal peer only when "the route was received
// from a peer on the same interface as the peer the route is being announced
// to". Checking destOnLink alone accepts any connected subnet of this speaker
// and relays an unreachable Link-Local across interfaces. Asking both
// advertiser and destination together (linkScope.sharesReceivingSegment)
// restricts a relayed Link-Local-only next hop to peers sharing one connected
// subnet.
//
// An MP_REACH_NLRI next-hop rewrite recorded in mods (for example next-hop-self
// or an explicit export policy replacement) is not the received Link-Local and
// is governed by destOnLink instead. A zero advertiser carries no receiving
// peer identity to compare. For external destinations receiving IPv6 routes
// over an IPv4 transport peer (RFC 2545 Section 4), only IPv6-to-IPv6 relays
// share a comparable IPv6 subnet table.
func egressNextHopRelayedLinkLocalDifferentSegment(dest *Peer, f *peerForwardFacts, mods *filterapi.ModAccumulator, base nextHopValue, advertiser netip.Addr) bool {
	if !effectiveNextHop(mods, base).linkLocalOnly() {
		return false
	}
	if written, set := modsNextHop(mods, base.mpFamily); set && written.mpWireLen > 0 {
		return false
	}
	if !advertiser.IsValid() {
		return false
	}
	if f.isEBGP && (!advertiser.Unmap().Is6() || !f.addr.Unmap().Is6()) {
		return false
	}
	return !dest.llScope.Load().sharesReceivingSegment(advertiser)
}

// withholdGate names the egress next-hop gate that refused ONE destination the
// announcement (egressNextHopWithheld). The zero value is never returned.
type withholdGate uint8

const (
	withholdUnspecified                   withholdGate = iota
	withholdNone                                       // no gate refused the announcement
	withholdNextHopSelfAbsent                          // next-hop self with no local address
	withholdPeerOwn                                    // the next hop is the destination's own address
	withholdReflectedLinkLocalOnly                     // RR: Link-Local-only, client off the advertiser's segment
	withholdLinkLocalOnlyOffLink                       // Link-Local-only, destination more than one hop away
	withholdLinkLocalOnlyDifferentSegment              // Link-Local-only relayed across different connected subnets
	withholdNoExtendedNextHop                          // IPv6 next hop for IPv4 NLRI without RFC 8950
	withholdLinkLocalOnlyRefused                       // Link-Local-only to a session that may not carry it
	withholdUnusableGlobal                             // unusable address in the IPv6 Global slot
	withholdInvalidPair                                // second address is not IPv6 link-local unicast
	withholdInvalidWidth                               // wire field length is not valid for IPv6 unicast
)

// rfc2545Section3 names the section a withheld IPv6 next hop violates.
const rfc2545Section3 = "RFC 2545 Section 3"

// draftLinkLocalSection4 names the section a withheld link-local-only next hop violates.
const draftLinkLocalSection4 = "draft-ietf-idr-linklocal-capability Section 4"

// withholdGateText is the operator log line and the governing document of each
// gate, indexed by the gate.
var withholdGateText = [...]struct{ message, rfc string }{
	withholdNextHopSelfAbsent:             {"withholding route: next-hop self is configured and the session has no local address", "RFC 4271 Section 5.1.3"},
	withholdPeerOwn:                       {"withholding route: its next hop is this peer's own address", "RFC 4271 Section 5.1.3"},
	withholdReflectedLinkLocalOnly:        {"withholding route: its next hop is link-local-only and this client is not on the advertiser's link-layer segment", draftLinkLocalSection4},
	withholdLinkLocalOnlyOffLink:          {"withholding route: its next hop is link-local-only and this peer is more than one IP hop away", draftLinkLocalSection4},
	withholdLinkLocalOnlyDifferentSegment: {"withholding route: its relayed link-local-only next hop was received from a peer on a different subnet", draftLinkLocalSection4},
	withholdNoExtendedNextHop:             {"withholding route: its IPv6 next hop for IPv4 NLRI needs the Extended Next Hop capability this peer did not negotiate", "RFC 8950 Section 4"},
	withholdLinkLocalOnlyRefused:          {"withholding route: its next hop is link-local-only and this peer did not negotiate the Link-Local Next Hop capability", "draft-ietf-idr-linklocal-capability Section 2"},
	withholdUnusableGlobal:                {"withholding route: its IPv6 global next-hop slot has no usable global address", rfc2545Section3},
	withholdInvalidPair:                   {"withholding route: its IPv6 next-hop pair has a non-link-local second address", rfc2545Section3},
	withholdInvalidWidth:                  {"withholding route: its next-hop wire length is invalid for IPv6 unicast", rfc2545Section3},
}

// warn logs the suppression. draft-ietf-idr-linklocal-capability Section 4 asks
// for it: "implementations SHOULD log this suppression, or otherwise expose it
// through operator notification ... so that unexpected reachability gaps can be
// detected." The other gates log for the same reason.
//
// The next hop logged is the one the gate judged: the last rewrite recorded in
// mods, else the received one. Its family is the MP_REACH_NLRI's, or IPv4
// unicast for the legacy NEXT_HOP of an UPDATE that carries no MP_REACH_NLRI
// (RFC 4271 Section 5.1.3).
func (g withholdGate) warn(f *peerForwardFacts, advertiser netip.Addr, mods *filterapi.ModAccumulator, base nextHopValue) {
	text := withholdGateText[g]
	judged := effectiveNextHop(mods, base)
	nextHop := judged.mp
	fam := base.mpFamily
	if fam == (family.Family{}) {
		nextHop = judged.legacy
		fam = family.IPv4Unicast
	}
	fwdLogger().Warn(text.message,
		"code", codeDoctorBGPForwardSuppressed,
		"peer", f.addrStr, "advertiser", advertiser, "next-hop", nextHop, "family", fam,
		"rfc", text.rfc,
		"action", "announcement not sent to this peer; it is sent a withdrawal of the routes instead")
}

// egressNextHopWithheld runs, for ONE destination, every egress gate that
// refuses an announcement because of the next hop about to be written, and
// returns the first that refuses, or withholdNone. Both forward rails
// (forwardUpdateCore, reactorForwardRS) call it after every next-hop rewrite is
// recorded in mods, so a policy may not grant what the RFC refuses, and the two
// rails cannot answer differently. A refused destination is sent a withdrawal
// of the routes (mods.SetWithdraw, buildWithdrawalPayload), because it may hold
// the previous generation of the route.
//
// The order only decides which reason is logged: every gate refuses alike.
//
//   - RFC 4271 Section 5.1.3: "A BGP speaker MUST be able to support the
//     disabling advertisement of third party NEXT_HOP attributes in order to
//     handle imperfectly bridged media." Next-hop self with no address of this
//     speaker to write (precomputeNextHop set nhSelfWithheld) would pass the
//     third-party next hop the operator disabled.
//   - RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL NOT be
//     advertised to a peer using an address of that peer as NEXT_HOP."
//     (egressNextHopIsPeerOwn). Withheld rather than rewritten, which keeps the
//     transparency RFC 7947 Section 2.2.2 requires of a route server.
//   - draft-ietf-idr-linklocal-capability Section 4: "A Route Reflector (RR)
//     reflecting a route with a link-local-only next hop MUST NOT advertise that
//     route to a client unless the client shares the same link-layer segment as
//     the original advertiser." A client the operator configured a next-hop
//     mode for carries this speaker's address in mods and passes. Asked only
//     when reflected says the destination receives the route by reflection.
//   - draft-ietf-idr-linklocal-capability Section 4, the Link-Local-only next
//     hop towards a peer more than one hop away
//     (egressNextHopLinkLocalOnlyOffLink). It is a different question from the
//     reflection gate, which judges the client against the ADVERTISER's
//     segment, so neither subsumes the other.
//   - RFC 8950 Section 4: "A BGP speaker MUST only advertise the IPv4 or
//     VPN-IPv4 NLRI with an IPv6 next hop to a BGP peer if the BGP speaker has
//     first ascertained via the BGP Capability Advertisement that the BGP peer
//     supports the Extended Next Hop Encoding capability for the relevant
//     AFI/SAFI pair." (egressNextHopLacksExtendedNextHop).
//   - draft-ietf-idr-linklocal-capability Section 2: "When the capability has
//     not been negotiated, the procedures in this document do not apply."
//     (egressNextHopLinkLocalOnlyRefused).
//
//nolint:unparam // convenience wrapper for direct unit tests; reflected is exercised via egressNextHopWithheldWithSelf
func egressNextHopWithheld(dest *Peer, f *peerForwardFacts, mods *filterapi.ModAccumulator, base nextHopValue, reflected bool, advertiser netip.Addr) withholdGate {
	return egressNextHopWithheldWithSelf(dest, f, mods, base, reflected, advertiser, f.nhSelfWithheld)
}

// egressNextHopWithheldWithSelf is egressNextHopWithheld taking the resolved
// selfWithheld outcome for this route (from either the static fast path or a
// dynamic export-chain next-hop self / auto intent).
func egressNextHopWithheldWithSelf(dest *Peer, f *peerForwardFacts, mods *filterapi.ModAccumulator, base nextHopValue, reflected bool, advertiser netip.Addr, selfWithheld bool) withholdGate {
	// RFC 2545 Section 3 requires a global IPv6 next-hop entity. RFC 4659
	// Section 3.2.1.1 permits the canonical absent-global VPN pair only for
	// link-local peering. This is separate from capability 77's single-address
	// form. Judge the field after every policy rewrite and trim.
	emitted := effectiveNextHop(mods, base)
	// RFC 2545 Section 3; RFC 8950 Section 3; RFC 9830 Section 2.1.
	// The effective replacement wins over obsolete input, before normalization.
	profile := attribute.MPNextHopProfile(attribute.AFI(base.mpFamily.AFI), attribute.SAFI(base.mpFamily.SAFI))
	if profile.IPv6Roles && !slices.Contains(profile.Lengths, int(emitted.mpWireLen)) {
		return withholdInvalidWidth
	}
	// An addressless MP_REACH is still an announcement: its family-specific
	// width must be checked before the no-address exit. A later policy repair
	// must also reach the self, role, identity, capability and scope gates.
	// Withdrawals and FlowSpec still have no effective forwarding address;
	// applyNextHopFamily clears the latter's ignored MP rewrites.
	if !emitted.valid() {
		// RFC 4271 Section 5.1.3, the peer-own gate below, asked of the one
		// address a FlowSpec route can carry: the selected redirect target,
		// whose empty replacement also removes its received identity.
		if base.mpRedirect && redirectNextHopIsPeerOwn(f, mods, base) {
			return withholdPeerOwn
		}
		return withholdNone
	}
	if selfWithheld {
		return withholdNextHopSelfAbsent
	}
	// RFC 2545 Section 3: "A BGP speaker shall advertise to its peer in the
	// Network Address of Next Hop field the global IPv6 address of the next
	// hop, potentially followed by the link-local IPv6 address of the next hop."
	// The trimming boundary keeps an invalid pair intact so this gate sees
	// both slots even when either prefix-membership predicate fails.
	// Capability 77 licenses a single address, never a malformed pair.
	if emitted.mpLL.IsValid() && (!emitted.mpLL.Is6() || !emitted.mpLL.IsLinkLocalUnicast()) {
		return withholdInvalidPair
	}
	// RFC 9830 Section 2.1: "The Length field of the next-hop address specifies
	// the next-hop address family."
	// The next-hop length determines its wire family independently of NLRI
	// AFI. Keep that fact after unmapping so a mapped IPv6 wire address cannot
	// pass as native IPv4. A real single link-local is decided by the
	// capability and scope gates below; a paired first address is not exempt.
	// RFC 4798 Section 2 and RFC 4659 Section 3.2.1.2 define single mapped
	// fields for IPv6 labeled and VPN NLRI. They do not license a mapped
	// global in ordinary plain IPv6 or SR Policy, or a mapped/global pair.
	mapped := profile.MappedIPv4 && emitted.mp.Is4() && emitted.mpIPv6 &&
		!emitted.mpLL.IsValid() && slices.Contains(profile.Lengths, int(emitted.mpWireLen))
	if emitted.mp.IsValid() && emitted.mpIPv6 && !emitted.linkLocalOnly() && !mapped {
		if !emitted.mp.Is6() || !emitted.mp.IsGlobalUnicast() {
			if !emitted.mpVPNUnspecifiedPair || !destOnLink(dest) || !vpnIPv6LinkLocalPeering(f, base.mpFamily) {
				return withholdUnusableGlobal
			}
		}
	}
	if egressNextHopIsPeerOwn(f, mods, base) {
		return withholdPeerOwn
	}
	if reflected && egressNextHopIsLinkLocalOnly(mods, base) &&
		!sameLinkLayerSegment(dest.llScope.Load().connectedPrefixes(), advertiser, f.addr) {
		return withholdReflectedLinkLocalOnly
	}
	if egressNextHopLinkLocalOnlyOffLink(dest, mods, base) {
		return withholdLinkLocalOnlyOffLink
	}
	if egressNextHopRelayedLinkLocalDifferentSegment(dest, f, mods, base, advertiser) {
		return withholdLinkLocalOnlyDifferentSegment
	}
	if egressNextHopLacksExtendedNextHop(dest, mods, base) {
		return withholdNoExtendedNextHop
	}
	if egressNextHopLinkLocalOnlyRefused(dest, mods, base) {
		return withholdLinkLocalOnlyRefused
	}
	return withholdNone
}

// payloadMPNextHopField returns the Network Address of Next Hop field of an
// UPDATE payload's MP_REACH_NLRI, or nil when it carries none or the field
// runs past the attribute. It reads the attribute section the way
// payloadNextHop does. Allocation-free.
func payloadMPNextHopField(payload []byte) []byte {
	sections, err := wire.ParseUpdateSections(payload)
	if err != nil {
		return nil
	}
	attrs := sections.Attrs(payload)
	if attrs == nil {
		return nil
	}
	_, _, value, found := attribute.AttrFind(attrs, attribute.AttrMPReachNLRI)
	if !found {
		return nil
	}
	// AFI(2) + SAFI(1) + next-hop length(1) + next hop.
	if len(value) < 4 {
		return nil
	}
	end := 4 + int(value[3])
	if end > len(value) {
		return nil
	}
	return value[4:end]
}

// egressNextHopLacksExtendedNextHop answers, for ONE destination, whether the
// MP_REACH_NLRI it is about to be sent carries IPv4 NLRI with an IPv6 next hop
// that the destination never licensed.
//
// RFC 8950 Section 4: "A BGP speaker MUST only advertise the IPv4 or VPN-IPv4
// NLRI with an IPv6 next hop to a BGP peer if the BGP speaker has first
// ascertained via the BGP Capability Advertisement that the BGP peer supports
// the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair."
//
// The address is resolved the way egressNextHopIsPeerOwn resolves it: an
// MP_REACH_NLRI next hop recorded in mods (a configured next-hop mode or a
// filter rewrite) replaces the payload's, so the question is asked about the
// bytes the rebuild will emit. A received IPv6 next hop passed along unchanged
// and an explicit IPv6 next hop are refused alike. The pair is judged by
// Peer.canUseNextHopFor against the destination's own send context, the same
// producer the announce rails ask (Peer.resolveNextHop), so the rails cannot
// disagree about which pair licenses what.
//
// nextHopAddr unmaps an IPv4-mapped address, so such an address is not IPv6 here.
func egressNextHopLacksExtendedNextHop(dest *Peer, mods *filterapi.ModAccumulator, base nextHopValue) bool {
	// RFC 8950 Section 3: only the families it extends are gated.
	if !rfc8950Family(base.mpFamily) {
		return false
	}
	nextHop := effectiveNextHop(mods, base).mp
	if !nextHop.Is6() {
		return false
	}
	return !dest.canUseNextHopFor(nextHop, base.mpFamily)
}
