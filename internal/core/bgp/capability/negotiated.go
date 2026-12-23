// Design: docs/architecture/wire/capabilities.md — capability negotiation
// RFC: standards/rfc/short/rfc5492.md — capability negotiation logic

package capability

import (
	"maps"
	"sort"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// RFC 5492: Capabilities Advertisement with BGP-4
// This file implements the capability negotiation process described in RFC 5492 Section 4.
// When a BGP speaker receives an OPEN message that contains the Capabilities Optional
// Parameter, the speaker MUST use the capabilities it recognizes to determine the
// features supported by both peers.

// Mismatch represents a capability that was not negotiated.
// RFC 5492 Section 3: When a required capability is not supported by peer,
// the speaker MAY send NOTIFICATION and terminate.
type Mismatch struct {
	// Code is the capability code
	Code Code
	// LocalSupported is true if local advertises this capability
	LocalSupported bool
	// PeerSupported is true if peer advertises this capability
	PeerSupported bool
	// Family is set for Multiprotocol mismatches
	Family *Family
}

// String returns a human-readable description of the mismatch.
func (m Mismatch) String() string {
	var tb textbuf.Buffer
	if m.Family != nil {
		if m.LocalSupported && !m.PeerSupported {
			return tb.Str("local supports AFI=").Int(int64(m.Family.AFI)).Str("/SAFI=").Int(int64(m.Family.SAFI)).Str(", peer does not").String()
		}
		return tb.Str("peer supports AFI=").Int(int64(m.Family.AFI)).Str("/SAFI=").Int(int64(m.Family.SAFI)).Str(", local does not").String()
	}
	if m.LocalSupported && !m.PeerSupported {
		return tb.Str("local supports ").Str(m.Code.String()).Str(", peer does not").String()
	}
	return tb.Str("peer supports ").Str(m.Code.String()).Str(", local does not").String()
}

// Negotiated holds the result of capability negotiation between two BGP peers.
// Each capability's RFC defines whether its advertisements are intersected or
// interpreted separately for the receive and send directions.
//
// This struct uses a composite pattern with sub-components:
//   - Identity: Peer identification (ASNs, Router IDs) - shared with EncodingContexts
//   - Encoding: Wire encoding caps (ASN4, families, ADD-PATH) - shared with EncodingContexts
//   - Session: Session-level caps (Route Refresh, GR) - owned by Negotiated only
type Negotiated struct {
	// Composite sub-components (new structure)
	Identity *PeerIdentity // Shared with EncodingContexts
	Encoding *EncodingCaps // Shared with EncodingContexts
	Session  *SessionCaps  // Owned by Negotiated only

	// identity is what the caller of Negotiate stated about the two speakers. Identity is
	// built from it, so the two never disagree.
	identity PeerIdentity

	// Backward compatibility fields (delegating to sub-components)
	// TODO: Remove these after all consumers migrate to sub-components

	// Peer identification (delegates to Identity)
	LocalASN uint32
	PeerASN  uint32

	// Negotiated features (delegates to Encoding/Session)
	// RFC 6793: BGP Support for Four-Octet Autonomous System (AS) Number Space
	ASN4 bool
	// RFC 8654 Sections 4 and 6: the receiver's advertisement sets the limit.
	ExtendedMessageRecv bool // Local advertisement permits extended receives.
	ExtendedMessageSend bool // Peer advertisement permits extended sends.
	// RFC 2918: Route Refresh Capability for BGP-4
	RouteRefresh bool
	// RFC 7313: Enhanced Route Refresh Capability for BGP
	EnhancedRouteRefresh bool
	// draft-ietf-idr-bgp-bfd-strict-mode Section 3, attribute 20
	// (BfdStrictNegotiated). Section 6: "If both the local and remote BGP
	// speakers include the BFD Strict-Mode Capability, the
	// BfdStrictNegotiated session attribute (Section 3 below) is set to
	// TRUE." Nothing in the FSM waits for BFD unless this is TRUE.
	BFDStrictMode bool
	// draft-ietf-idr-linklocal-capability Section 2: "In this document, all
	// procedures described are applicable only when the capability described
	// herein has been successfully advertised by both BGP speakers; i.e.,
	// negotiated." TRUE is that condition, and it is what every Section 3 to
	// Section 6 procedure is conditioned on.
	LinkLocalNextHop bool
	// RFC 4271 Section 4.2: Hold Time is the minimum of the two Hold Time values
	HoldTime uint16

	// RFC 4724: Graceful Restart Mechanism for BGP
	GracefulRestart *GracefulRestart

	// draft-walton-bgp-hostname-capability: Peer's advertised FQDN (code 73).
	// Display-only troubleshooting metadata; changes no session decision.
	PeerFQDN *FQDN

	// Mismatches contains capabilities that were not negotiated.
	// RFC 5492 Section 3: For logging/reporting purposes.
	Mismatches []Mismatch

	// Internal maps (used by methods, populated from Encoding)
	families        map[Family]bool
	addPath         map[Family]AddPathMode
	extendedNextHop map[Family]AFI
	pathsLimitSend  map[Family]uint16 // Remote's limits (constrains our send)
	pathsLimitRecv  map[Family]uint16 // Our limits (constrains peer's send)

	// peerCodes tracks which capability codes the peer advertised.
	// Used by CheckRefusedCodes to detect refused capabilities in peer's OPEN,
	// which won't appear in the negotiated intersection if we don't advertise them.
	// An instance ze ignores (IsIgnored) adds no entry.
	peerCodes map[Code]bool

	// localCodes tracks which capability codes ze's own OPEN carried, for a rule
	// an RFC scopes to what the speaker itself advertised (LocalAdvertised).
	localCodes map[Code]bool

	// familySlice is the negotiated families in the order the peer's OPEN
	// listed them (Negotiate), which Families answers.
	familySlice []Family
}

// Negotiate performs capability negotiation between local and remote capabilities.
//
// Capability-specific rules determine which advertisements enable a feature.
//
// For each capability type:
//   - RFC 4760: Multiprotocol - use intersection of address families. A side that
//     advertises none is treated as advertising ipv4/unicast, which RFC 4271
//     carries with no capability at all (see the comment at the intersection)
//   - RFC 6793: ASN4 - enabled if both peers advertise
//   - RFC 7911: ADD-PATH - complex mode negotiation per family
//   - RFC 8950: Extended Next Hop - use intersection of the tuples of every instance
//   - RFC 8654: Extended Message - receive from local, send from peer advertisement
//   - RFC 2918: Route Refresh - enabled if both peers advertise
//
// identity is the caller's answer about the two speakers: their AS numbers and whether the
// session is internal. Negotiation does not derive any of it, because none of it is on the
// wire in a form this package can read: a four-octet peer sends AS_TRANS in My Autonomous
// System (RFC 6793 Section 3), and RFC 7705 Section 4.2 makes the internal verdict a
// question about configuration rather than about the two numbers being equal.
func Negotiate(local, remote []Capability, identity PeerIdentity) *Negotiated {
	neg := &Negotiated{
		identity:        identity,
		LocalASN:        identity.LocalASN,
		PeerASN:         identity.PeerASN,
		families:        make(map[Family]bool),
		addPath:         make(map[Family]AddPathMode),
		extendedNextHop: make(map[Family]AFI),
	}

	// Build sets for efficient lookup
	localFamilies := make(map[Family]bool)
	remoteFamilies := make(map[Family]bool)
	// remoteOrder keeps the peer's Multiprotocol capabilities in the order its
	// OPEN carried them, each once: ExaBGP lists the negotiated families in that
	// order, and a migrated script reads that list (Families).
	var remoteOrder []Family
	var localAddPath, remoteAddPath *AddPath
	var localPathsLimit, remotePathsLimit *PathsLimit
	// Each collects the tuples of every Extended Next Hop instance of one OPEN.
	// RFC 5492 Section 4: "BGP speakers MAY include more than one instance of a
	// capability (as identified by the Capability Code) with non-zero Capability
	// Length field, but with different Capability Value and either the same or
	// different Capability Length."
	localExtNH, remoteExtNH := &ExtendedNextHop{}, &ExtendedNextHop{}
	localASN4 := false
	remoteASN4 := false
	localExtMsg := false
	remoteExtMsg := false
	localRR := false
	remoteRR := false
	localERR := false
	remoteERR := false
	localBFDStrict := false
	remoteBFDStrict := false
	localLLNH := false
	remoteLLNH := false

	neg.localCodes = make(map[Code]bool)
	for _, c := range local {
		neg.localCodes[c.Code()] = true
		switch cap := c.(type) {
		case *Multiprotocol:
			localFamilies[Family{AFI: cap.AFI, SAFI: cap.SAFI}] = true
		case *ASN4:
			localASN4 = true
		case *AddPath:
			localAddPath = cap
		case *ExtendedMessage:
			localExtMsg = true
		case *RouteRefresh:
			localRR = true
		case *EnhancedRouteRefresh:
			localERR = true
		case *BFDStrictMode:
			localBFDStrict = true
		case *LinkLocalNextHop:
			localLLNH = true
		case *ExtendedNextHop:
			localExtNH.Families = append(localExtNH.Families, cap.Families...)
		case *PathsLimit:
			// The draft requires one instance. Tolerate extras without allowing
			// them to replace the first instance, including an empty one.
			if localPathsLimit == nil {
				localPathsLimit = cap
			}
		}
	}

	// Track peer's raw capability codes for CheckRefusedCodes.
	neg.peerCodes = make(map[Code]bool)
	for _, c := range remote {
		// RFC 7911 Section 4: "If any other value is received, then the
		// capability SHOULD be treated as not understood and ignored
		// [RFC5492]." An ignored instance advertises nothing, so it neither
		// marks its code nor displaces a valid instance beside it.
		if IsIgnored(c) {
			continue
		}
		neg.peerCodes[c.Code()] = true
		switch cap := c.(type) {
		case *Multiprotocol:
			f := Family{AFI: cap.AFI, SAFI: cap.SAFI}
			if !remoteFamilies[f] {
				remoteOrder = append(remoteOrder, f)
			}
			remoteFamilies[f] = true
		case *ASN4:
			remoteASN4 = true
		case *AddPath:
			remoteAddPath = cap
		case *ExtendedMessage:
			remoteExtMsg = true
		case *RouteRefresh:
			remoteRR = true
		case *EnhancedRouteRefresh:
			remoteERR = true
		case *BFDStrictMode:
			remoteBFDStrict = true
		case *LinkLocalNextHop:
			remoteLLNH = true
		case *GracefulRestart:
			neg.GracefulRestart = cap
		case *FQDN:
			// draft-walton-bgp-hostname-capability Section 4: display-only
			// troubleshooting metadata. Unilateral from peer's OPEN; last
			// instance wins per RFC 5492. Sanitized against invalid UTF-8
			// and control/format characters before display.
			neg.PeerFQDN = sanitizeFQDN(cap)
		case *ExtendedNextHop:
			remoteExtNH.Families = append(remoteExtNH.Families, cap.Families...)
		case *PathsLimit:
			if remotePathsLimit == nil {
				remotePathsLimit = cap
			}
		}
	}

	// RFC 6793 Section 3: ASN4 capability negotiation
	neg.ASN4 = localASN4 && remoteASN4
	// RFC 8654 Section 6: "For all messages except for OPEN and KEEPALIVE
	// messages, if the receiver has advertised the BGP Extended Message
	// Capability, this document raises that limit to 65,535."
	neg.ExtendedMessageRecv = localExtMsg
	// RFC 8654 Section 4: "A BGP speaker MAY send BGP Extended Messages to a
	// peer only if the BGP Extended Message Capability was received from that peer."
	neg.ExtendedMessageSend = remoteExtMsg
	// RFC 2918 Section 3: Route Refresh capability negotiation
	neg.RouteRefresh = localRR && remoteRR
	// RFC 7313 Section 3.1: Enhanced Route Refresh capability negotiation
	neg.EnhancedRouteRefresh = localERR && remoteERR
	// draft-ietf-idr-bgp-bfd-strict-mode Section 6: "If both the local and
	// remote BGP speakers include the BFD Strict-Mode Capability, the
	// BfdStrictNegotiated session attribute (Section 3 below) is set to TRUE."
	neg.BFDStrictMode = localBFDStrict && remoteBFDStrict
	// draft-ietf-idr-linklocal-capability Section 2: "all procedures described
	// are applicable only when the capability described herein has been
	// successfully advertised by both BGP speakers; i.e., negotiated."
	neg.LinkLocalNextHop = localLLNH && remoteLLNH

	// RFC 5492 Section 3: Track mismatches for reporting
	if localASN4 != remoteASN4 {
		neg.Mismatches = append(neg.Mismatches, Mismatch{
			Code:           CodeASN4,
			LocalSupported: localASN4,
			PeerSupported:  remoteASN4,
		})
	}
	if localExtMsg != remoteExtMsg {
		neg.Mismatches = append(neg.Mismatches, Mismatch{
			Code:           CodeExtendedMessage,
			LocalSupported: localExtMsg,
			PeerSupported:  remoteExtMsg,
		})
	}
	if localRR != remoteRR {
		neg.Mismatches = append(neg.Mismatches, Mismatch{
			Code:           CodeRouteRefresh,
			LocalSupported: localRR,
			PeerSupported:  remoteRR,
		})
	}
	if localERR != remoteERR {
		neg.Mismatches = append(neg.Mismatches, Mismatch{
			Code:           CodeEnhancedRouteRefresh,
			LocalSupported: localERR,
			PeerSupported:  remoteERR,
		})
	}
	if localBFDStrict != remoteBFDStrict {
		neg.Mismatches = append(neg.Mismatches, Mismatch{
			Code:           CodeBFDStrictMode,
			LocalSupported: localBFDStrict,
			PeerSupported:  remoteBFDStrict,
		})
	}
	if localLLNH != remoteLLNH {
		neg.Mismatches = append(neg.Mismatches, Mismatch{
			Code:           CodeLinkLocalNextHop,
			LocalSupported: localLLNH,
			PeerSupported:  remoteLLNH,
		})
	}

	// RFC 4271 Section 4.3: the UPDATE message carries Withdrawn Routes and NLRI
	// natively, so IPv4 unicast needs no capability. A speaker that advertises no
	// Multiprotocol capability still exchanges it, and RFC 4760 Section 8 says
	// nothing to the contrary: it governs what the capability declares, not what
	// the base protocol already carries.
	//
	// So a side that advertised NO Multiprotocol capability is treated as having
	// advertised ipv4/unicast, on both sides, before the intersection below.
	// Without this, such a side contributes the empty set, the session negotiates
	// no family at all, and every consumer of the negotiated list acts on that:
	// sendInitialRoutes sends no End-of-RIB marker, which RFC 4724 Section 4
	// requires for each address family once the initial routing update completes.
	//
	// The default is one family, never a wildcard: a side advertising only
	// ipv6/unicast against a silent side still intersects to nothing, which is the
	// correct answer because the two have no family in common.
	if len(localFamilies) == 0 {
		localFamilies[FamilyImplicit] = true
	}
	if len(remoteFamilies) == 0 {
		remoteFamilies[FamilyImplicit] = true
		remoteOrder = append(remoteOrder, FamilyImplicit)
	}

	// RFC 4760 Section 8: Multiprotocol capability negotiation
	// Address families are usable only if both peers advertise support.
	for f := range localFamilies {
		if remoteFamilies[f] {
			neg.families[f] = true
		} else {
			// RFC 5492 Section 3: Track family mismatches
			fCopy := f
			neg.Mismatches = append(neg.Mismatches, Mismatch{
				Code:           CodeMultiprotocol,
				LocalSupported: true,
				PeerSupported:  false,
				Family:         &fCopy,
			})
		}
	}
	// The negotiated families in the peer's OPEN order, the order ExaBGP 5.0.1
	// writes them in (negotiated.py, Negotiated.received: "for family in
	// recv_capa[Capability.CODE.MULTIPROTOCOL]: if family in
	// sent_capa[Capability.CODE.MULTIPROTOCOL]: self.families.append(family)").
	neg.familySlice = make([]Family, 0, len(neg.families))
	for _, f := range remoteOrder {
		if neg.families[f] {
			neg.familySlice = append(neg.familySlice, f)
		}
	}

	// Also track families peer supports but we don't
	for f := range remoteFamilies {
		if !localFamilies[f] {
			fCopy := f
			neg.Mismatches = append(neg.Mismatches, Mismatch{
				Code:           CodeMultiprotocol,
				LocalSupported: false,
				PeerSupported:  true,
				Family:         &fCopy,
			})
		}
	}

	// RFC 7911 Section 4: ADD-PATH Capability Negotiation
	// The negotiation of the ADD-PATH capability is asymmetric:
	// - A BGP speaker can send if it advertises Send/Both AND peer advertises Receive/Both
	// - A BGP speaker can receive if it advertises Receive/Both AND peer advertises Send/Both
	if localAddPath != nil && remoteAddPath != nil {
		localModes := make(map[Family]AddPathMode)
		remoteModes := make(map[Family]AddPathMode)

		for _, f := range localAddPath.Families {
			localModes[Family{AFI: f.AFI, SAFI: f.SAFI}] = f.Mode
		}
		for _, f := range remoteAddPath.Families {
			remoteModes[Family{AFI: f.AFI, SAFI: f.SAFI}] = f.Mode
		}

		// RFC 7911 Section 4: For each family, calculate effective mode
		// based on the intersection of local and remote Send/Receive flags.
		for f := range neg.families {
			lm := localModes[f]
			rm := remoteModes[f]

			var mode AddPathMode
			// RFC 7911 Section 4: I can send if I want to send AND peer can receive
			canSend := (lm == AddPathSend || lm == AddPathBoth) &&
				(rm == AddPathReceive || rm == AddPathBoth)
			// RFC 7911 Section 4: I can receive if I want to receive AND peer can send
			canReceive := (lm == AddPathReceive || lm == AddPathBoth) &&
				(rm == AddPathSend || rm == AddPathBoth)

			switch {
			case canSend && canReceive:
				mode = AddPathBoth
			case canSend:
				mode = AddPathSend
			case canReceive:
				mode = AddPathReceive
			}

			if mode != AddPathNone {
				neg.addPath[f] = mode
			}
		}
	}

	// RFC 8950 Section 4: Extended Next Hop Encoding capability negotiation.
	// A tuple is negotiated only if both peers advertise the same (NLRI AFI, NLRI SAFI, NH AFI).
	neg.negotiateExtendedNextHop(localExtNH, remoteExtNH)

	// draft-abraitis-idr-addpath-paths-limit: PATHS-LIMIT negotiation.
	// PATHS-LIMIT is only meaningful for families where ADD-PATH is also negotiated.
	// Remote's PathsLimit constrains our send; local's PathsLimit constrains peer's send.
	neg.negotiatePathsLimit(localPathsLimit, remotePathsLimit)

	// Build composite sub-components
	neg.buildSubComponents()

	return neg
}

// negotiateExtendedNextHop records each next-hop AFI both speakers advertised
// for a family. local and remote hold the tuples of every Extended Next Hop
// instance of the two OPENs, and a tuple repeated between instances counts once.
//
// RFC 8950 Section 4: "A BGP speaker MUST only advertise the IPv4 or VPN-IPv4
// NLRI with an IPv6 next hop to a BGP peer if the BGP speaker has first
// ascertained via the BGP Capability Advertisement that the BGP peer supports the
// Extended Next Hop Encoding capability for the relevant AFI/SAFI pair."
func (n *Negotiated) negotiateExtendedNextHop(local, remote *ExtendedNextHop) {
	advertised := make(map[ExtendedNextHopFamily]bool, len(local.Families))
	for _, tuple := range local.Families {
		advertised[tuple] = true
	}
	for _, tuple := range remote.Families {
		if !advertised[tuple] {
			continue
		}
		f := Family{AFI: tuple.NLRIAFI, SAFI: tuple.NLRISAFI}
		// One next-hop AFI is held for each family. A tuple naming the family's
		// own AFI extends nothing, so it never displaces one that does.
		if _, held := n.extendedNextHop[f]; held && tuple.NextHopAFI == tuple.NLRIAFI {
			continue
		}
		n.extendedNextHop[f] = tuple.NextHopAFI
	}
}

// negotiatePathsLimit processes PATHS-LIMIT capabilities after ADD-PATH negotiation.
// draft-abraitis-idr-addpath-paths-limit Section 3: PATHS-LIMIT is only meaningful
// for families where ADD-PATH is also negotiated.
func (n *Negotiated) negotiatePathsLimit(local, remote *PathsLimit) {
	if local == nil && remote == nil {
		return
	}

	n.pathsLimitSend = make(map[Family]uint16)
	n.pathsLimitRecv = make(map[Family]uint16)

	// The direction matters: only a receiver's limit constrains a sender.
	n.negotiatePathsLimitDirection(remote, AddPathSend, n.pathsLimitSend)
	n.negotiatePathsLimitDirection(local, AddPathReceive, n.pathsLimitRecv)
}

func (n *Negotiated) negotiatePathsLimitDirection(cap *PathsLimit, direction AddPathMode, limits map[Family]uint16) {
	if cap == nil {
		return
	}
	seen := make(map[Family]bool, len(cap.Entries))
	for _, e := range cap.Entries {
		f := Family{AFI: e.AFI, SAFI: e.SAFI}
		// draft-abraitis-idr-addpath-paths-limit-04 Section 3:
		// "All others MUST be ignored." This also applies to capabilities
		// supplied directly by configuration instead of the wire parser.
		if seen[f] {
			continue
		}
		seen[f] = true
		if e.Limit == 0 {
			continue
		}
		// A negotiated direction proves both peers advertised ADD-PATH for
		// this AFI/SAFI, as required by the draft's Section 3.
		if n.addPath[f]&direction == 0 {
			continue
		}
		limits[f] = e.Limit
	}
}

// buildSubComponents creates Identity, Encoding, and Session from negotiated data.
func (n *Negotiated) buildSubComponents() {
	// Build sorted family slice for Encoding
	families := make([]Family, 0, len(n.families))
	for f := range n.families {
		families = append(families, f)
	}
	sort.Slice(families, func(i, j int) bool {
		if families[i].AFI != families[j].AFI {
			return families[i].AFI < families[j].AFI
		}
		return families[i].SAFI < families[j].SAFI
	})

	// Create Identity from what the caller stated. Router IDs are set separately when
	// available.
	id := n.identity
	n.Identity = &id

	// Create Encoding (copy maps to avoid aliasing)
	addPathCopy := make(map[Family]AddPathMode, len(n.addPath))
	maps.Copy(addPathCopy, n.addPath)
	extNHCopy := make(map[Family]AFI, len(n.extendedNextHop))
	maps.Copy(extNHCopy, n.extendedNextHop)
	plSendCopy := make(map[Family]uint16, len(n.pathsLimitSend))
	maps.Copy(plSendCopy, n.pathsLimitSend)
	plRecvCopy := make(map[Family]uint16, len(n.pathsLimitRecv))
	maps.Copy(plRecvCopy, n.pathsLimitRecv)
	n.Encoding = &EncodingCaps{
		ASN4:                n.ASN4,
		ExtendedMessageRecv: n.ExtendedMessageRecv,
		ExtendedMessageSend: n.ExtendedMessageSend,
		Families:            families,
		AddPathMode:         addPathCopy,
		ExtendedNextHop:     extNHCopy,
		PathsLimitSend:      plSendCopy,
		PathsLimitRecv:      plRecvCopy,
	}

	// Create Session
	n.Session = &SessionCaps{
		RouteRefresh:         n.RouteRefresh,
		EnhancedRouteRefresh: n.EnhancedRouteRefresh,
		BFDStrictMode:        n.BFDStrictMode,
		LinkLocalNextHop:     n.LinkLocalNextHop,
		HoldTime:             n.HoldTime,
		GracefulRestart:      n.GracefulRestart,
		PeerFQDN:             n.PeerFQDN,
		Mismatches:           n.Mismatches,
	}
}

// sanitizeFQDN validates and copies a received FQDN capability for display.
//
// draft-walton-bgp-hostname-capability Section 3 encodes both fields as UTF-8
// and Section 4 restricts the capability to operator troubleshooting display.
// Rejecting invalid UTF-8 and Unicode control/format runes prevents a remote
// BGP speaker from injecting terminal escapes, line breaks, or BiDi overrides
// into operator displays. Returns nil when neither field is usable.
func sanitizeFQDN(cap *FQDN) *FQDN {
	if cap == nil {
		return nil
	}
	host := sanitizeFQDNString(cap.Hostname)
	domain := sanitizeFQDNString(cap.DomainName)
	if host == "" && domain == "" {
		return nil
	}
	return &FQDN{
		Hostname:   host,
		DomainName: domain,
	}
}

// sanitizeFQDNString returns s unchanged when it is non-empty valid UTF-8
// containing no control (Cc), format (Cf), or Unicode line/paragraph separator
// (Zl, Zp) runes, and "" otherwise.
func sanitizeFQDNString(s string) string {
	if s == "" {
		return ""
	}
	if !utf8.ValidString(s) {
		return ""
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return ""
		}
		if unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ""
		}
	}
	return s
}

// SupportsFamily returns true if the given family was negotiated.
// RFC 4760 Section 8: A family is supported only if both peers advertise it.
// A side that advertises no Multiprotocol capability counts as advertising
// ipv4/unicast, because RFC 4271 carries that family with no capability
// (Negotiate).
func (n *Negotiated) SupportsFamily(f Family) bool {
	return n.families[f]
}

// AddPathMode returns the negotiated ADD-PATH mode for a family.
// RFC 7911 Section 4: Returns the effective mode after asymmetric negotiation.
func (n *Negotiated) AddPathMode(f Family) AddPathMode {
	return n.addPath[f]
}

// ExtendedNextHopAFI returns the negotiated next-hop AFI for a family.
// RFC 8950 Section 4: Returns the next-hop AFI if extended next-hop is negotiated.
// Returns 0 if extended next-hop is not negotiated for this family.
// When non-zero, the family can use next-hops of the returned AFI via MP_REACH_NLRI.
func (n *Negotiated) ExtendedNextHopAFI(f Family) AFI {
	return n.extendedNextHop[f]
}

// Families returns the negotiated families, in the order the peer's OPEN
// listed them.
// RFC 4760: Returns the intersection of local and remote multiprotocol
// capabilities, where a side that advertised none counts as having advertised
// ipv4/unicast (Negotiate). The order is stable for the session and is the one
// ExaBGP gives a script, so the negotiated event, its ADD-PATH lists and the
// ExaBGP bridge all carry it unchanged. The caller MUST NOT modify the slice.
func (n *Negotiated) Families() []Family {
	return n.familySlice
}

// CheckRequiredCodes returns required non-family capabilities that are not usable.
// Returns nil if every required code satisfies its capability-specific rules.
// Extended Message requires the peer's receive permission, not our advertisement:
// RFC 8654 Section 4: "A BGP speaker MAY send BGP Extended Messages to a peer only
// if the BGP Extended Message Capability was received from that peer.".
func (n *Negotiated) CheckRequiredCodes(required []Code) []Code {
	if len(required) == 0 {
		return nil
	}

	// Map negotiated boolean flags to capability codes.
	// Maintenance: when adding a new negotiated capability, add an entry here.
	// Codes absent from this map default to false (fail-closed: reported as missing).
	negotiated := map[Code]bool{
		CodeASN4:             n.ASN4,
		CodeExtendedMessage:  n.ExtendedMessageSend,
		CodeRouteRefresh:     n.RouteRefresh,
		CodeBFDStrictMode:    n.BFDStrictMode,
		CodeLinkLocalNextHop: n.LinkLocalNextHop,
		CodeAddPath:          len(n.addPath) > 0,
		CodeExtendedNextHop:  len(n.extendedNextHop) > 0,
		CodeGracefulRestart:  n.GracefulRestart != nil,
		CodeFQDN:             n.PeerAdvertised(CodeFQDN),
		CodePathsLimit:       len(n.pathsLimitSend) > 0 || len(n.pathsLimitRecv) > 0,
	}

	var missing []Code
	for _, code := range required {
		if !negotiated[code] {
			missing = append(missing, code)
		}
	}
	return missing
}

// PeerAdvertised reports whether the peer's OPEN carried this capability code,
// in an instance ze did not have to ignore (IsIgnored).
//
// This is a different question from the negotiated fields, and an RFC that scopes
// a rule to "a BGP speaker that has received the capability from a peer" asks this
// one. RFC 7313 Sections 4 and 5 are both written that way. A negotiated field
// answers "both sides advertised it", which is a narrower set.
//
// Safe for concurrent use: the map is written only while Negotiate builds it.
func (n *Negotiated) PeerAdvertised(code Code) bool {
	return n.peerCodes[code]
}

// LocalAdvertised reports whether ze's own OPEN carried this capability code.
//
// It is PeerAdvertised for the other direction. RFC 2918 Section 4 obliges a
// speaker to answer a ROUTE-REFRESH on what that speaker advertised, and says
// nothing about what the peer did, so RouteRefresh is too narrow an answer
// there.
//
// Safe for concurrent use: the map is written only while Negotiate builds it.
func (n *Negotiated) LocalAdvertised(code Code) bool {
	return n.localCodes[code]
}

// CheckRefusedCodes returns capability codes that were refused but present in peer's OPEN.
// A code whose every instance was ignored (IsIgnored) is not present.
// Unlike CheckRequiredCodes, this checks against the peer's raw advertised capabilities,
// not the negotiated intersection — because if we refuse and don't advertise, the
// intersection won't contain it even when the peer has it.
// Returns nil if no refused codes were found in peer's capabilities.
func (n *Negotiated) CheckRefusedCodes(refused []Code) []Code {
	if len(refused) == 0 {
		return nil
	}

	var present []Code
	for _, code := range refused {
		if n.peerCodes[code] {
			present = append(present, code)
		}
	}
	return present
}

// CheckRequired returns families that were required but not negotiated.
// Returns nil if all required families were successfully negotiated.
func (n *Negotiated) CheckRequired(required []Family) []Family {
	if len(required) == 0 {
		return nil
	}

	var missing []Family
	for _, f := range required {
		if !n.families[f] {
			missing = append(missing, f)
		}
	}
	return missing
}
