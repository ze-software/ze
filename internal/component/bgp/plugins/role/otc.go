// Design: docs/architecture/core-design.md -- BGP role plugin OTC processing
// RFC: standards/rfc/short/rfc9234.md
// Overview: role.go -- role plugin entry point

package role

import (
	"encoding/binary"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// updateFamilies says which NLRI sections of one UPDATE name routes. An UPDATE has
// up to four: the native Withdrawn Routes and NLRI fields (RFC 4271 Section 4.3,
// IPv4 unicast), MP_REACH_NLRI and MP_UNREACH_NLRI (RFC 4760 Sections 3 and 4). A
// neighbor can combine them, so one UPDATE can hold routes of several families.
type updateFamilies struct {
	nativeNLRI      bool
	nativeWithdrawn bool
	// reach is the family of MP_REACH_NLRI when hasReach is set. reachTruncated is
	// set when the attribute is too short to name one.
	reach          family.Family
	hasReach       bool
	reachTruncated bool
	// unreach is the family of MP_UNREACH_NLRI when hasUnreach is set.
	unreach    family.Family
	hasUnreach bool
}

// readUpdateFamilies reads the sections of an UPDATE body in one walk of its
// attributes, in whatever order they come. framed is false when the section lengths
// do not fit the body.
func readUpdateFamilies(payload []byte) (families updateFamilies, framed bool) {
	attrs := extractAttrsFromPayload(payload)
	if attrs == nil {
		return updateFamilies{}, false
	}
	// RFC 4271 Section 4.3: withdrawnLen(2) + withdrawn + attrLen(2) + attrs + NLRI.
	withdrawnLen := int(binary.BigEndian.Uint16(payload[0:2]))
	families.nativeWithdrawn = withdrawnLen > 0
	families.nativeNLRI = len(payload) > 2+withdrawnLen+2+len(attrs)

	off := 0
	for off < len(attrs) {
		code, valStart, hdrLen, attrLen, ok := attrHeaderAt(attrs, off)
		if !ok {
			break
		}
		switch code {
		case mpReachAttrCode:
			if !families.hasReach {
				families.hasReach = true
				families.reach, ok = mpFamilyOf(attrs[valStart : valStart+attrLen])
				families.reachTruncated = !ok
			}
		case mpUnreachAttrCode:
			if !families.hasUnreach {
				families.unreach, families.hasUnreach = mpFamilyOf(attrs[valStart : valStart+attrLen])
			}
		}
		off += hdrLen + attrLen
	}
	return families, true
}

// mpFamilyOf reads the family that opens the value of MP_REACH_NLRI and of
// MP_UNREACH_NLRI: AFI(2) + SAFI(1). named is false when the value is shorter.
func mpFamilyOf(value []byte) (fam family.Family, named bool) {
	if len(value) < 3 {
		return family.Family{}, false
	}
	return family.Family{AFI: family.AFI(binary.BigEndian.Uint16(value[0:2])), SAFI: family.SAFI(value[2])}, true
}

// inOTCScope reports whether the OTC procedures apply to routes of fam.
//
// RFC 9234 Section 5: "The described ingress and egress procedures are applicable only for
// the address families AFI 1 (IPv4) and AFI 2 (IPv6) with SAFI 1
// (unicast) in both cases and MUST NOT be applied to other address
// families by default."
func inOTCScope(fam family.Family) bool {
	if fam.SAFI != family.SAFIUnicast {
		return false
	}
	return fam.AFI == family.AFIIPv4 || fam.AFI == family.AFIIPv6
}

// announcesBesideOTCScope reports whether the UPDATE announces native IPv4 unicast
// routes and, in MP_REACH_NLRI, routes of a family the OTC procedures MUST NOT be
// applied to. It is the one shape where a verdict for the whole UPDATE reaches
// announced routes outside the scope: MP_REACH_NLRI holds one family.
func (f *updateFamilies) announcesBesideOTCScope() bool {
	if !f.nativeNLRI {
		return false
	}
	if !f.hasReach {
		return false
	}
	return !f.reachTruncated && !inOTCScope(f.reach)
}

// withdrawsIPv4Unicast reports whether the UPDATE also withdraws IPv4 unicast
// routes, in either encoding.
func (f *updateFamilies) withdrawsIPv4Unicast() bool {
	if f.nativeWithdrawn {
		return true
	}
	return f.hasUnreach && f.unreach == family.IPv4Unicast
}

// OTC attribute constants.
// RFC 9234 Section 5: OTC is type 35, Optional Transitive (flags 0xC0), 4-byte ASN value.
const (
	otcAttrCode  = byte(35)       // RFC 9234: Only to Customer
	otcAttrFlags = byte(0xC0)     // Optional + Transitive
	otcAttrLen   = 4              // 4-byte ASN
	otcWireLen   = 3 + otcAttrLen // flags(1) + type(1) + len(1) + value(4) = 7
)

// findOTC scans raw path attributes for OTC (type 35).
// Returns the 4-byte ASN value and true if found.
// Returns 0, false if not present or malformed.
//
// RFC 9234 Section 5: malformed OTC (length != 4) uses treat-as-withdraw.
func findOTC(attrs []byte) (asn uint32, found, malformed bool) {
	off := 0
	for off < len(attrs) {
		if off+3 > len(attrs) {
			break
		}

		flags := attribute.AttributeFlags(attrs[off])
		code := attrs[off+1]
		var attrLen uint16
		var hdrLen int

		if flags.IsExtLength() {
			if off+4 > len(attrs) {
				break
			}
			attrLen = binary.BigEndian.Uint16(attrs[off+2 : off+4])
			hdrLen = 4
		} else {
			attrLen = uint16(attrs[off+2])
			hdrLen = 3
		}

		if off+hdrLen+int(attrLen) > len(attrs) {
			break
		}

		if code == otcAttrCode {
			// RFC 9234: OTC length MUST be 4.
			if attrLen != otcAttrLen {
				return 0, false, true
			}
			val := binary.BigEndian.Uint32(attrs[off+hdrLen : off+hdrLen+otcAttrLen])
			return val, true, false
		}

		off += hdrLen + int(attrLen)
	}

	return 0, false, false
}

// buildOTCAttr returns the 7-byte wire encoding of an OTC attribute.
// RFC 9234: flags=0xC0 (Optional Transitive), type=35, length=4, value=ASN.
func buildOTCAttr(asn uint32) [otcWireLen]byte {
	var buf [otcWireLen]byte
	buf[0] = otcAttrFlags
	buf[1] = otcAttrCode
	buf[2] = otcAttrLen
	binary.BigEndian.PutUint32(buf[3:], asn)
	return buf
}

// appendOTCToAttrs creates a new attribute byte slice with OTC appended.
// Used for ingress stamping: the original attributes plus the new OTC attribute.
func appendOTCToAttrs(attrs []byte, asn uint32) []byte {
	otc := buildOTCAttr(asn)
	result := make([]byte, len(attrs)+otcWireLen)
	copy(result, attrs)
	copy(result[len(attrs):], otc[:])
	return result
}

// Multiprotocol NLRI attribute type codes (RFC 4760 Sections 3 and 4).
const (
	mpReachAttrCode   = byte(14)
	mpUnreachAttrCode = byte(15)
)

// attrHeaderAt decodes one attribute header at off. Returns ok=false when the
// header (or the value it declares) does not fit inside attrs.
func attrHeaderAt(attrs []byte, off int) (code byte, valStart, hdrLen, attrLen int, ok bool) {
	if off+3 > len(attrs) {
		return 0, 0, 0, 0, false
	}
	flags := attribute.AttributeFlags(attrs[off])
	code = attrs[off+1]
	if flags.IsExtLength() {
		if off+4 > len(attrs) {
			return 0, 0, 0, 0, false
		}
		attrLen = int(binary.BigEndian.Uint16(attrs[off+2 : off+4]))
		hdrLen = 4
	} else {
		attrLen = int(attrs[off+2])
		hdrLen = 3
	}
	if off+hdrLen+attrLen > len(attrs) {
		return 0, 0, 0, 0, false
	}
	return code, off + hdrLen, hdrLen, attrLen, true
}

// isPayloadUnicast reports whether an UPDATE payload is in scope for the OTC
// procedures.
//
// RFC 9234 Section 5: the procedures "are applicable only for the address
// families AFI 1 (IPv4) and AFI 2 (IPv6) with SAFI 1 (unicast) in both cases
// and MUST NOT be applied to other address families by default."
//
// The procedures act on the routes an UPDATE announces, so the announcements
// decide, in this order:
//
//  1. Native NLRI (RFC 4271 Section 4.3) is IPv4 unicast, so the UPDATE is in
//     scope, whatever family an MP attribute beside it names. Without this a
//     neighbor hides a leaked IPv4 route behind one VPN route or withdrawal.
//  2. Else MP_REACH_NLRI (RFC 4760 Section 3) names the family.
//  3. Else the UPDATE only withdraws, and MP_UNREACH_NLRI (Section 4) names it.
//
// An UPDATE in scope can also announce a family out of scope, and
// announcesBesideOTCScope tells that shape apart. An UPDATE out of scope can still
// withdraw unicast routes. That leaks nothing: a withdrawal carries no route.
//
// Reading MP_UNREACH is not cosmetic. Inspecting only code 14 meant EVERY
// MP_UNREACH-only UPDATE -- a VPNv4, EVPN, flowspec or multicast withdrawal --
// fell through to the "no MP_REACH" branch and was classified IPv4 unicast, so
// RFC 9234 Section 5 procedures ran on address families the same sentence
// forbids them for. That is the MUST NOT above, not merely a scoping nicety.
//
// An UPDATE carrying neither attribute is RFC 4271 native encoding, whose
// NLRI and Withdrawn Routes fields are IPv4 unicast by definition. Returning
// true there is a positive family determination, not an absence-of-evidence
// default (ai/rules/evidence.md).
func isPayloadUnicast(payload []byte) bool {
	families, framed := readUpdateFamilies(payload)
	// refuse-by-default: guards decideOTCIngress and OTCEgressFilter -- true runs the leak checks, so a body that does not frame is never exempt from them
	if !framed {
		return true
	}
	// RFC 4271 Section 4.3: the NLRI field holds IPv4 unicast, whatever the MP
	// attributes beside it name.
	if families.nativeNLRI {
		return true
	}
	if families.hasReach {
		// An MP_REACH_NLRI too short to name a family: the procedures run.
		return families.reachTruncated || inOTCScope(families.reach)
	}
	if families.hasUnreach {
		return inOTCScope(families.unreach)
	}

	// Neither MP attribute: RFC 4271 native encoding, IPv4 unicast.
	return true
}

// payloadAdvertisesNLRI reports whether an UPDATE advertises reachable NLRI:
// a non-empty Network Layer Reachability Information field (RFC 4271
// Section 4.3, IPv4 unicast) or an MP_REACH_NLRI attribute (RFC 4760
// Section 3). It is the gate on BOTH OTC stamping rules.
//
// DO NOT LOOSEN THIS. Both RFC 9234 Section 5 stamping rules are conditioned on
// a route being carried. The egress rule says "If a route is to be advertised
// ... then when advertising the route, an OTC Attribute MUST be added"; the
// ingress rule says "If a route is received ... then it MUST be added". "Is to
// be advertised" is the rule's first clause and it is a CONDITION, not
// scene-setting. An UPDATE that advertises nothing carries no route for either
// rule to act on, so the obligation never arises.
//
// Stamping one anyway is not inert, it is wire-visible damage, in three ways:
//
//  1. RFC 4271 Section 4.3: an UPDATE that only withdraws "will not include
//     path attributes or Network Layer Reachability Information". A stamped
//     withdrawal is a message the base spec says cannot exist.
//
//  2. RFC 7606 Section 5.2: an UPDATE that "does contain path attributes other
//     than MP_UNREACH_NLRI and doesn't encode any reachable NLRI" leaves a
//     conforming receiver unable to trust that the NLRI parsed, so any later
//     attribute error in it escalates from its own handling to "session
//     reset". A peer withdrawing prefixes could therefore drop the session.
//
//  3. THE END-OF-RIB MARKER. RFC 7606 Section 5.2 names the two RFC 4724 EoR
//     encodings explicitly: an UPDATE carrying only MP_UNREACH_NLRI with no
//     NLRI, and "a completely empty UPDATE message in the case of the legacy
//     encoding". Adding any attribute to either one stops it being an
//     End-of-RIB marker at all, breaking graceful-restart convergence for the
//     receiving peer. This is reachable, not theoretical: the route-server
//     fast path (internal/component/bgp/reactor/reactor_notify.go:576) admits
//     a received UPDATE to the forward rails on `msgType == TypeUPDATE` alone,
//     and an EoR is an UPDATE. (Locally ORIGINATED EoRs are safe by a
//     different route -- AnnounceEOR calls peer.SendUpdate directly at
//     reactor_api_forward.go:137, bypassing egress filters -- so this gate is
//     the only thing protecting a RELAYED one.)
//
// Both shapes therefore return false here and are forwarded untouched. The
// guard fires on positive evidence that a route IS carried, so an unreadable
// or unrecognized payload is never stamped by default
// (ai/rules/evidence.md).
//
// The wire-shape walk itself lives in wireu.PayloadAdvertisesNLRI, because the
// forward rail asks the same question before it prepends AS_PATH (RFC 4271
// Section 5.1.2 b, wireu/aspath_slot.go). One definition, so the two rails cannot
// drift into two notions of "advertises".
func payloadAdvertisesNLRI(payload []byte) bool {
	return wireu.PayloadAdvertisesNLRI(payload)
}

// OTC ingress filter result.
const (
	otcAccept        = 0 // Route accepted (possibly with OTC stamped)
	otcRejectLeak    = 1 // Route rejected: leak detection
	otcTreatWithdraw = 2 // Route rejected: malformed OTC (treat-as-withdraw)
	// otcRejectLeakNative is otcRejectLeak for the native IPv4 unicast routes
	// alone: the UPDATE also announces a family outside the OTC scope, which stays.
	otcRejectLeakNative = 3
)

// checkOTCIngress applies RFC 9234 Section 5 ingress rules.
// remoteRole is the peer's declared role (from their OPEN capability code 9).
// remoteASN is the peer's AS number.
// attrs is the raw path attributes from the UPDATE.
//
// Returns:
//   - result: otcAccept, otcRejectLeak, or otcTreatWithdraw
//   - stampASN: if non-zero, OTC should be stamped with this ASN
//
// RFC 9234 Section 5: ingress rules are non-overridable by the operator.
func checkOTCIngress(remoteRole string, remoteASN uint32, attrs []byte) (result int, stampASN uint32) {
	otcASN, hasOTC, isMalformed := findOTC(attrs)

	// RFC 9234 Section 5: malformed OTC -> treat-as-withdraw.
	if isMalformed {
		return otcTreatWithdraw, 0
	}

	if hasOTC {
		// RFC 9234 Section 5: "If a route with the OTC Attribute is received
		// from a Customer or an RS-Client, then it is a route leak and MUST
		// be considered ineligible."
		if remoteRole == roleCustomer || remoteRole == roleRSClient {
			return otcRejectLeak, 0
		}

		// RFC 9234 Section 5: "If a route with the OTC Attribute is received
		// from a Peer and the OTC Attribute does not have a value equal to the
		// Peer's AS number, then it is a route leak and MUST be considered
		// ineligible."
		if remoteRole == rolePeer && otcASN != remoteASN {
			return otcRejectLeak, 0
		}
	} else if remoteRole == roleProvider || remoteRole == rolePeer || remoteRole == roleRS {
		// RFC 9234 Section 5: "If a route without the OTC Attribute is
		// received from a Provider, a Peer, or an RS, then it MUST
		// be added with a value equal to the AS number of the remote peer."
		return otcAccept, remoteASN
	}

	return otcAccept, 0
}

// checkOTCEgress applies RFC 9234 Section 5 egress rules.
// Returns true if the route should be suppressed (not sent to this destination peer).
//
// RFC 9234 Section 5: routes with OTC must not propagate to Provider/Peer/RS.
func checkOTCEgress(destRemoteRole string, attrs []byte) bool {
	_, hasOTC, _ := findOTC(attrs)

	// RFC 9234 Section 5: suppress routes with OTC to Provider, Peer, or RS.
	return hasOTC && (destRemoteRole == roleProvider || destRemoteRole == rolePeer || destRemoteRole == roleRS)
}

// extractAttrsFromPayload extracts path attributes from an UPDATE payload.
// RFC 4271: payload = withdrawnLen(2) + withdrawn + attrLen(2) + attrs + nlri.
func extractAttrsFromPayload(payload []byte) []byte {
	if len(payload) < 4 {
		return nil
	}
	withdrawnLen := int(binary.BigEndian.Uint16(payload[0:2]))
	attrOffset := 2 + withdrawnLen
	if len(payload) < attrOffset+2 {
		return nil
	}
	attrLen := int(binary.BigEndian.Uint16(payload[attrOffset : attrOffset+2]))
	attrStart := attrOffset + 2
	if len(payload) < attrStart+attrLen {
		return nil
	}
	return payload[attrStart : attrStart+attrLen]
}

// otcIngressDecision is what RFC 9234 Section 5 decides for one received
// UPDATE: the verdict, the OTC value to add (0 adds none), and the two role
// metadata values (empty writes no key).
type otcIngressDecision struct {
	result   int
	stampASN uint32
	srcRole  string
	peerRole string
}

// decideOTCIngress applies the RFC 9234 Section 5 ingress procedures to one
// UPDATE received from src. It is the one decision both readers act on: the
// bgp-role:otc-ingress filter (otc_filter.go) answers it as a verdict and
// sets, the one reader. It changes nothing but the drop counters. Safe for
// concurrent use.
func (r *roleRun) decideOTCIngress(src filterapi.PeerFilterInfo, payload []byte) otcIngressDecision {
	inst := normalizeRoleInstance(src.NetworkInstance)
	cfg, capRole := r.getFilterConfigInInstance(inst, src.Address.String(), src.Name, src.GroupName)

	var decision otcIngressDecision
	// The source peer's role from our configuration, recorded for every route.
	if cfg != nil {
		decision.srcRole = cfg.role
	}

	// What the source peer IS to us. Falls back to the config complement when
	// the peer sent no Role capability: RFC 9234 Section 4.2 says "The locally
	// configured BGP Role is used for the procedures described in Section 5",
	// and Section 8 names the non-compliant remote as the case the local AS
	// must still stamp for. Taking capRole alone here skipped ALL THREE ingress
	// MUSTs for such a peer -- leak detection from a Customer/RS-Client, the
	// Peer ASN mismatch check, and the stamp that lets a leak be caught hops
	// away -- because remoteRole was "" and the guard below returned early.
	remoteRole := r.resolvePeerRole(capRole, cfg)

	// The resolved peer role is published BEFORE the OTC early return below.
	// The return means "this plugin has no OTC work for this peer", which is a
	// different question from "what is this peer to us": a peer that announced
	// a Role capability but has no local role config resolves here and is
	// skipped there, and its role is still the answer another filter needs. An
	// unresolvable peer leaves the key ABSENT rather than present and empty, so
	// a reader cannot mistake "we could not tell" for a role.
	decision.peerRole = remoteRole

	// No role config or no resolvable peer role: no OTC filtering.
	if cfg == nil || remoteRole == "" {
		return decision
	}

	// RFC 9234 Section 5: OTC MUST NOT be applied to other address families by default.
	if !isPayloadUnicast(payload) {
		return decision
	}

	attrs := extractAttrsFromPayload(payload)
	if attrs == nil {
		return decision
	}

	result, stampASN := checkOTCIngress(remoteRole, src.PeerAS, attrs)
	decision.result = result

	switch result {
	case otcRejectLeak:
		r.recordDropInInstance(dropLeak, inst, src.Address, remoteRole)
		r.log.Debug("OTC ingress reject: route leak",
			"network-instance", inst, "peer", src.Address, "remote-role", remoteRole)
		if leakSparesOtherFamily(payload) {
			decision.result = otcRejectLeakNative
		}
		return decision
	case otcTreatWithdraw:
		r.recordDropInInstance(dropMalformedOTC, inst, src.Address, remoteRole)
		r.log.Info("OTC treat-as-withdraw: malformed OTC",
			"network-instance", inst, "peer", src.Address)
		return decision
	}

	// RFC 9234 Section 5 ingress rule 3 acts on "a route ... received". A
	// payload that advertises nothing carries none, and adding OTC would turn
	// a withdraw-only UPDATE (or an End-of-RIB marker) into one with a path
	// attribute and no NLRI -- the shape RFC 4271 Section 4.3 says such a
	// message must not have (see payloadAdvertisesNLRI).
	if stampASN > 0 && payloadAdvertisesNLRI(payload) {
		r.log.Debug("OTC ingress stamp",
			"peer", src.Address, "remote-role", remoteRole, "otc-asn", stampASN)
		decision.stampASN = stampASN
	}
	return decision
}

// leakSparesOtherFamily reports whether a leak found on ingress can be answered by
// removing the native IPv4 unicast routes alone, so that the routes MP_REACH_NLRI
// announces for a family outside the OTC scope stay.
//
// The removal is a family remove of ipv4/unicast. The import step withdraws the
// announced routes that it removes, but it drops the withdrawals of that family
// with them. So an UPDATE that also withdraws IPv4 unicast routes is withdrawn
// whole: a lost withdrawal keeps a dead route in the RIB for as long as the session
// lasts.
func leakSparesOtherFamily(payload []byte) bool {
	families, framed := readUpdateFamilies(payload)
	if !framed {
		return false
	}
	return families.announcesBesideOTCScope() && !families.withdrawsIPv4Unicast()
}

// resolveSrcRole returns OUR configured role toward the source peer, which is
// what the Gao-Rexford egress check keys on.
//
// meta["src-role"] is written by the ingress member (decideOTCIngress) from
// getFilterConfig(src).role. It is therefore a CACHE of config, not an
// independent input, which is why config is a sound fallback and not a guess:
// both sides read the same field of the same peer's config.
//
// Precisely: they are the same VALUE only at a single instant. meta is captured
// when the route is RECEIVED; this fallback reads config when the route is
// FORWARDED. An operator changing the peer's import role between the two makes
// them differ. That is not a defect here -- the relay-time role is the one that
// describes the relationship the route is being forwarded under, and is the
// safer of the two to gate a leak check on -- but it is not the identity a
// reader might assume from "recovered from the same field".
//
// The fallback exists because not every egress caller has been through the
// ingress filter. RelayStoredRoute replays out of the Adj-RIB-In with no
// ingress metadata, and treating a missing key as "no restriction" silently
// skipped an RFC 9234 Section 5 leak guard on that path -- the zero-value trap
// in ai/rules/evidence.md, where the absent value selects the
// permissive branch. A relay path is not the only caller that can lack meta,
// so the fix is at the read, not at the one caller.
//
// An unusable value (present but not a string) takes the fallback too: a
// malformed input must never be MORE permissive than a missing one. When the
// source has no role config at all there is genuinely nothing to recover, and
// "" correctly means the peer is unconfigured rather than unrestricted.
func (r *roleRun) resolveSrcRole(meta map[string]any, srcCfg *peerRoleConfig) string {
	if raw, present := meta["src-role"]; present {
		if role, ok := raw.(string); ok && role != "" {
			return role
		}
		// Fail closed AND say so (ai/rules/evidence.md). The fallback
		// below already denies correctly; without this line a producer bug is
		// unobservable. The risk is real, not theoretical: ingressMeta is one
		// map shared by every in-process ingress filter
		// (reactor_notify.go:450-453), so any filter can clobber the key.
		reportErr := r.raiseRoleInternalDefect("otc/src-role", "bgp-role: OTC src-role metadata present but unusable, falling back to config")
		r.log.Warn("OTC src-role present but unusable, falling back to config",
			"code", diagnostic.CodeDoctorInternalDefect,
			"value", raw,
			issuequeue.Outcome(reportErr))
	}
	if srcCfg != nil {
		return srcCfg.role
	}
	return ""
}

// peerRoleComplement maps OUR configured local role toward a peer to what that
// peer IS to us. It is the value form of RFC 9234 Section 4.2 Table 2 pair
// table in validate.go (validRolePairs), which is keyed by wire code.
var peerRoleComplement = map[string]string{
	roleCustomer: roleProvider,
	roleProvider: roleCustomer,
	roleRSClient: roleRS,
	roleRS:       roleRSClient,
	rolePeer:     rolePeer,
}

// resolvePeerRole returns what a peer IS to us, for RFC 9234 Section 5
// procedures. It serves BOTH directions: the source peer on ingress and the
// destination peer on egress.
//
// capRole is the role the peer announced in its OPEN Role capability.
// applyValidateOpen (role.go) records it through recordLearnedRole, which
// writes the empty string when the OPEN carried no usable Role capability and
// is the only writer of filterRemoteRoles, so
// capRole is empty for any peer that did not send the capability -- a case
// validateOpenRolePair deliberately ACCEPTS when strict is unset, quoting RFC
// 9234 Section 4.2's SHOULD-ignore (validate.go:88-94).
//
// Empty then selected the permissive branch of every Section 5 gate. That is
// the zero-value trap of ai/rules/evidence.md, and it was present at
// all THREE readers of getFilterConfig, not just the two that sit two lines
// apart. RFC 9234 Section 4.2 settles which value the procedures take: "The
// locally configured BGP Role is used for the procedures described in Section
// 5." So config is the prescribed input, not a consolation prize -- the RFC
// names the capability-less peer as the expected early-adopter case.
//
// Scope, deliberately narrow: this feeds the RFC MUST gates (ingress leak and
// stamp rules, egress leak suppression and stamping), NOT the export-set match.
// Export filtering treats a capability-less peer as roleUnknown, and "unknown"
// is a documented operator token meaning "also send to peers with no role
// configured" (config.go:36). Reclassifying it there would silently retarget
// that knob, which is policy, not conformance.
func (r *roleRun) resolvePeerRole(capRole string, cfg *peerRoleConfig) string {
	if capRole != "" {
		return capRole
	}
	if cfg == nil {
		return ""
	}
	role, ok := peerRoleComplement[cfg.role]
	if !ok && cfg.role != "" {
		// Fail closed AND say so (ai/rules/evidence.md). Unreachable
		// while parseRoleContainer rejects any name outside roleValues
		// (config.go:72), so this fires only if that validation and this table
		// drift apart -- exactly the case a silent "" would hide.
		reportErr := r.raiseRoleInternalDefect("otc/peer-role-complement",
			"bgp-role: role "+cfg.role+" has no peer-role complement, RFC 9234 gates cannot resolve this peer")
		r.log.Warn("role has no peer-role complement, RFC 9234 gates cannot resolve this peer",
			"code", diagnostic.CodeDoctorInternalDefect,
			"configured-role", cfg.role,
			issuequeue.Outcome(reportErr))
	}
	return role
}

// sourceRoleSuppressed reports whether the source peer's relationship to us keeps
// each of its routes from a destination that IS destRemoteRole to us, and answers
// our role toward that source.
//
// meta["src-role"] stores our LOCAL role for the source peer (from config "import" keyword).
// Our local role maps to the source peer's type:
//
//	customer  → source IS Provider    peer     → source IS Peer
//	rs-client → source IS RS          rs       → source IS RS-Client
//	provider  → source IS Customer (the only source allowed to transit)
//
// RFC 9234 Section 3.1: "Customer: MAY propagate any route learned from a
// Customer, or that is locally originated, to a Provider. All other routes
// MUST NOT be propagated." The RS-Client and Peer roles carry the same
// sentence towards an RS and a Peer. An RS-Client is not a Customer, and
// Section 5 ingress rule 3 adds no OTC to a route received from one, so this
// source-role check is the only thing that stops it.
func (r *roleRun) sourceRoleSuppressed(destRemoteRole string, meta map[string]any, srcCfg *peerRoleConfig) (srcRole string, suppressed bool) {
	if destRemoteRole != roleProvider && destRemoteRole != rolePeer && destRemoteRole != roleRS {
		return "", false
	}
	srcRole = r.resolveSrcRole(meta, srcCfg)
	return srcRole, srcRole == roleCustomer || srcRole == rolePeer || srcRole == roleRSClient || srcRole == roleRS
}

// exportSetExcludes reports whether the operator's export set of the source leaves
// out a destination whose OPEN announced destCapRole, and answers the role name the
// set was compared with. A source that states no set excludes nothing.
//
// Capability-only on purpose: "unknown" is an operator-selected export
// target for peers whose role we do not know (config.go), not an
// unanswered question. That covers a peer that announced no role AND a
// peer whose OPEN was never recorded -- Thomas ruled the second one in on
// 2026-08-03, see the suppression block in OTCEgressFilter. See
// resolvePeerRole's scope note.
func exportSetExcludes(srcCfg *peerRoleConfig, destCapRole string) (destRole string, excluded bool) {
	destRole = destCapRole
	if destRole == "" {
		destRole = roleUnknown
	}
	if srcCfg == nil {
		return destRole, false
	}
	if len(srcCfg.resolvedExport) == 0 {
		return destRole, false
	}
	return destRole, !slices.Contains(srcCfg.resolvedExport, destRole)
}

// refusalSparesOtherFamily reports whether a refusal OTCEgressFilter answered can be
// limited to the native IPv4 unicast routes, so that the routes MP_REACH_NLRI
// announces for a family outside the OTC scope are still sent.
//
// It is so only when the refusal comes from the two peers and not from the route:
// the source-role check or the export set. Then no IPv4 unicast route of this source
// was sent to this destination under this configuration, and removing the family from
// the UPDATE leaves nothing behind there. A reload that changes the role or the export
// set makes the reactor judge what it sent again (changedRoleExports).
//
// A refusal that reads the OTC value is different. The
// destination can hold an earlier version that carried no OTC, the export step does
// not withdraw what a family remove drops, and that version would stay: the leak the
// check exists to stop. A reject withdraws it, with every route of the UPDATE.
func (r *roleRun) refusalSparesOtherFamily(src, dest filterapi.PeerFilterInfo, payload []byte, meta map[string]any) bool {
	families, framed := readUpdateFamilies(payload)
	if !framed {
		return false
	}
	if !families.announcesBesideOTCScope() {
		return false
	}
	inst := normalizeRoleInstance(dest.NetworkInstance)
	if inst == "" {
		inst = normalizeRoleInstance(src.NetworkInstance)
	}
	srcCfg, _ := r.getFilterConfigInInstance(inst, src.Address.String(), src.Name, src.GroupName)
	destCfg, destCapRole := r.getFilterConfigInInstance(inst, dest.Address.String(), dest.Name, dest.GroupName)
	if destCfg != nil {
		if _, suppressed := r.sourceRoleSuppressed(r.resolvePeerRole(destCapRole, destCfg), meta, srcCfg); suppressed {
			return true
		}
	}
	_, excluded := exportSetExcludes(srcCfg, destCapRole)
	return excluded
}

// OTCEgressFilter decides one UPDATE toward one destination peer. The filter
// the loader inserts on export (bgp-role:otc-egress, otc_filter.go) calls it
// with the session facts it reads, and answers false as a reject and a queued
// OTC set as a set of the otc route field.
// Checks both export role filtering and OTC egress suppression per RFC 9234 Section 5.
//
// Two independent egress checks:
//  1. Wire-bytes OTC check (unconditional): if route has OTC, MUST NOT propagate to Provider/Peer/RS.
//  2. Meta-based Gao-Rexford check: if the source peer is a Provider, Peer, RS or RS-Client
//     (anything but a Customer), suppress to Provider/Peer/RS (RFC 9234 Section 3.1).
func (r *roleRun) OTCEgressFilter(src, dest filterapi.PeerFilterInfo, payload []byte, meta map[string]any, mods *filterapi.ModAccumulator) bool {
	// RFC 9234 Section 5: OTC MUST NOT be applied to other address families by default.
	if !isPayloadUnicast(payload) {
		return true
	}
	inst := normalizeRoleInstance(dest.NetworkInstance)
	if inst == "" {
		inst = normalizeRoleInstance(src.NetworkInstance)
	}
	if privateOTCLeavesPublicAS(dest, payload) {
		r.recordDropInInstance(dropPrivateOTC, inst, dest.Address, "")
		return false
	}

	srcCfg, _ := r.getFilterConfigInInstance(inst, src.Address.String(), src.Name, src.GroupName)
	destCfg, destCapRole := r.getFilterConfigInInstance(inst, dest.Address.String(), dest.Name, dest.GroupName)

	// An advertised role is an operator export-set input even on a roleless
	// destination. It does not activate the RFC procedures there: RFC 9234
	// Section 4.2 says "The locally configured BGP Role is used for the
	// procedures described in Section 5." Only a configured destination
	// resolves its RFC gate role, falling back to the configured complement.
	destRemoteRole := ""
	if destCfg != nil {
		destRemoteRole = r.resolvePeerRole(destCapRole, destCfg)
	}

	// RFC 9234 Section 5 egress rule 2 (unconditional, wire-bytes):
	// "If a route already contains the OTC Attribute, it MUST NOT be
	// propagated to Providers, Peers, or RSes."
	// This check does not depend on source peer configuration.
	if checkOTCEgress(destRemoteRole, extractAttrsFromPayload(payload)) {
		r.recordDropInInstance(dropOTCPresent, inst, dest.Address, destRemoteRole)
		r.log.Debug("OTC egress suppress (wire-bytes)",
			"network-instance", inst, "src", src.Address, "dest", dest.Address, "dest-role", destRemoteRole)
		return false
	}

	// Gao-Rexford leak prevention (meta-based safety net):
	// Routes from a Provider/Peer/RS/RS-Client source must not be sent to a
	// Provider/Peer/RS destination.
	// RFC 9234 Section 3.1 (quoted on sourceRoleSuppressed).
	if srcRole, suppressed := r.sourceRoleSuppressed(destRemoteRole, meta, srcCfg); suppressed {
		r.recordDropInInstance(dropSourceRole, inst, dest.Address, destRemoteRole)
		r.log.Debug("OTC egress suppress (src-role)",
			"network-instance", inst, "src", src.Address, "src-role", srcRole, "dest", dest.Address, "dest-role", destRemoteRole)
		return false
	}

	// Export role filtering: check if destination role is in the allowed set.
	// Uses pre-computed resolvedExport (resolved at config time, not per-UPDATE).
	//
	// A source with no role config gets no export filtering, but MUST still fall
	// through to the stamping rule below. This used to be an early
	// `if srcCfg == nil { return true }`, which also skipped the RFC MUST --
	// and the RFC does not condition that rule on the source at all. It made
	// every route from a config-less source (iBGP, an RR client, a locally
	// originated or API-injected route) reach a Customer WITHOUT OTC, so the
	// customer could leak it upward with nothing for a compliant neighbor to
	// catch, which is the entire purpose of the attribute.
	if destRole, excluded := exportSetExcludes(srcCfg, destCapRole); excluded {
		// Operator policy, not an RFC gate -- but just as invisible when it
		// fires, and a mistyped export set is exactly how a peer's routes
		// disappear. Counted under its own reason so it is distinguishable
		// from the RFC suppressions above.
		//
		// OWNER RULING, 2026-08-03 (R6-1 / Q-1 in
		// plan/spec-fixit-stored-route-relay-hardening.md). Thomas decided
		// that a destination whose role was NEVER RECORDED still matches an
		// explicit `export { unknown }`: "KEEP MATCHING. Pin it as intended."
		// `unknown` is the operator's own word for "this peer's role is not
		// known to us", and an unrecorded peer is in exactly that state, so
		// honoring the token literally changes no working config. The
		// accepted cost is stated in the spec: during a validate-open RPC
		// failure or a plugin respawn, ze advertises to a peer whose role is
		// genuinely unknown.
		//
		// So roleUnknown in exportSetExcludes is a TOTAL answer over the
		// destination-role state, the membership test always evaluates a
		// defined input, and reaching this branch is a policy DECISION --
		// which is what forwardUpdateCore counts it as, and what the
		// stored-route relay reports as a handled route.
		// TestExportSetUnrecordedStillMatchesExplicitUnknown
		// (role_recorded_test.go) is the test of that decision; do not
		// re-open it without a fresh owner ruling.
		//
		// The recorded/unrecorded split below is therefore a DIAGNOSIS for
		// the operator, not a second decision. A recorded empty role means
		// this peer's OPEN declared none. An UNRECORDED role means no OPEN
		// was ever seen for this peer, which broadcastValidateOpen
		// (internal/component/bgp/server/validate.go) reaches whenever it
		// skips the plugin and lets the session establish anyway. Both
		// suppress here, identically, and always have. What the second one
		// now does is SAY SO (ai/rules/evidence.md): its own counter, and
		// recordDrop's first-occurrence WARN. It used to be reported as an
		// export-set decision against role "unknown", which sent an operator
		// to check a policy when the thing to check was validate-open.
		//
		// The recorded lookup is taken HERE, on the cold suppression path,
		// rather than beside the config read above: the accepting path never
		// needs it and must not pay a second lock (ai/rules/performance.md).
		recorded := r.remoteRoleRecordedInInstance(inst, dest.Address.String(), dest.Name)
		reason := dropExportSet
		if !recorded {
			reason = dropRoleUnrecorded
		}
		r.recordDropInInstance(reason, inst, dest.Address, destRole)
		r.log.Debug("OTC egress suppress (export set)",
			"network-instance", inst, "src", src.Address, "dest", dest.Address, "dest-role", destRole,
			"role-recorded", recorded,
			"export", srcCfg.resolvedExport)
		return false // Destination role not in export set.
	}

	// RFC 9234 Section 5: "If a route is to be advertised to a Customer, a Peer,
	// or an RS-Client [...] and the OTC Attribute is not present, then [...]
	// an OTC Attribute MUST be added with a value equal to the AS number of the local AS."
	//
	// "is to be advertised" is the first clause of the rule, and it is a
	// condition, not scene-setting. Without payloadAdvertisesNLRI this block
	// queued an OTC mod for a pure withdrawal, for an MP_UNREACH-only UPDATE
	// and for an End-of-RIB marker, and the reactor wrote the 7 bytes onto the
	// wire. See payloadAdvertisesNLRI for why that output is interop-fatal
	// rather than merely useless.
	//
	// The reactor now declines that fabrication too: planAttr (forward_build.go)
	// refuses any operation whose source attribute is absent when advertiseGate
	// says the body being written carries no reachable NLRI. This gate stays,
	// because the two answer different questions -- planAttr refuses to WRITE an
	// attribute nobody may create, while this condition is RFC 9234 Section 5's
	// own "is to be advertised" clause deciding whether the obligation to add
	// one arises at all.
	if mods != nil && payloadAdvertisesNLRI(payload) &&
		(destRemoteRole == roleCustomer || destRemoteRole == rolePeer || destRemoteRole == roleRSClient) {
		attrs := extractAttrsFromPayload(payload)
		_, hasOTC, _ := findOTC(attrs)
		if !hasOTC {
			// RFC 9234 R008: stamp OTC with our local AS for this session. The
			// reactor hands the effective per-peer local AS in dest.LocalAS
			// (peer_forward_facts.go); it is never re-parsed from raw config here.
			localASN := dest.LocalAS
			if localASN > 0 {
				var asnBuf [otcAttrLen]byte
				binary.BigEndian.PutUint32(asnBuf[:], localASN)
				mods.Op(otcAttrCode, filterapi.AttrModSet, asnBuf[:]) // value bytes only (4-byte ASN)
				r.log.Debug("OTC egress stamp mod",
					"src", src.Address, "dest", dest.Address, "dest-role", destRemoteRole, "otc-asn", localASN)
			} else {
				// Fail closed and say so (ai/rules/evidence.md): a peer
				// with no local AS cannot be established (config parsing rejects
				// it), so a zero here signals a wiring gap, not a valid answer.
				reportErr := r.raiseRoleInternalDefect("otc/local-as/"+dest.Address.String(),
					"bgp-role: OTC egress stamp skipped because destination peer "+dest.Address.String()+" has no local AS")
				r.log.Warn("OTC egress stamp skipped: no local AS for destination peer",
					"code", diagnostic.CodeDoctorInternalDefect,
					"src", src.Address, "dest", dest.Address, "dest-role", destRemoteRole,
					issuequeue.Outcome(reportErr))
			}
		}
	}

	return true
}

// privateOTCLeavesPublicAS identifies the Internet-facing boundary from the
// session's typed facts and a Private Use OTC. It does not infer session kind
// from ASN equality: a local-AS migration can remain an internal session.
// RFC 9234 Section 5: "On egress from the Internet-facing AS, the OTC
// Attribute MUST NOT contain a value other than the Internet-facing ASN."
// Refusing the route, rather than changing OTC, also preserves Section 5's
// "Once the OTC Attribute has been set, it MUST be preserved unchanged
// (this also applies to an AS Confederation)."
func privateOTCLeavesPublicAS(dest filterapi.PeerFilterInfo, payload []byte) bool {
	if dest.IsIBGP {
		return false
	}
	if dest.LocalAS == 0 {
		return false
	}
	if dest.PeerAS == 0 {
		return false
	}
	if otcPrivateASN(dest.LocalAS) {
		return false
	}
	if otcPrivateASN(dest.PeerAS) {
		return false
	}
	if !payloadAdvertisesNLRI(payload) {
		return false
	}
	value, present, malformed := findOTC(extractAttrsFromPayload(payload))
	if !present {
		return false
	}
	if malformed {
		return false
	}
	return otcPrivateASN(value)
}

// otcPrivateASN tests RFC 6996 Section 5's two inclusive Private Use ranges:
// 64512 through 65534 and 4200000000 through 4294967294.
func otcPrivateASN(value uint32) bool {
	if value >= 64512 {
		if value <= 65534 {
			return true
		}
	}
	if value >= 4200000000 {
		return value <= 4294967294
	}
	return false
}

// otcAttrModHandler is the AttrModHandler for OTC (type 35).
//
// It PLANS the attribute rather than writing it: the plan carries the exact
// output size, so the buffer the rebuild acquires already has room and the old
// "buffer overflow, skipping stamp" branch cannot occur. That branch was
// fail-open — it silently emitted a route missing the marker RFC 9234 requires.
//
// RFC 9234 Section 5: "Once the OTC Attribute has been set, it MUST be preserved unchanged."
// If the source already has OTC it is kept unchanged and the set op is ignored.
//
// The reactor calls it, and init registers it once for the process, so it holds
// no state and no run is in hand here. Its one report goes straight to the
// report bus: the reactor's process owns that bus, also when the plugin runs
// forked and its issue queue is in another process.
func otcAttrModHandler(p *filterapi.AttrPlan) {
	_, suppress := filterapi.LastSetOrSuppress(p.Ops())

	// OTC already present in source: preserve unchanged.
	//
	// A Suppress operation is REFUSED here rather than honored, and that is a
	// deliberate asymmetry with every other handler. RFC 9234 Section 5:
	// "Once the OTC Attribute has been set, it MUST be preserved unchanged."
	// Removing the attribute is a change, so honoring the suppression would
	// break a gated MUST (RFC9234-5-6).
	//
	// But it is refused OUT LOUD. Reading Set alone, as this handler used to,
	// discarded a Suppress operation in exactly the silence that let the same
	// blind spot in the community handler ship a fail-open: the operation was
	// consumed, the attribute re-emitted, and nothing said so. A guard that
	// neither denies nor speaks does not exist (ai/rules/evidence.md).
	//
	// No production producer emits Suppress for code 35 today, so this branch is
	// latent. It exists so the producer that eventually does gets a line naming
	// the refusal instead of rediscovering the silence.
	if p.Source() != nil {
		if suppress {
			report.RaiseErrorFixOnce(rolePluginName, diagnostic.CodeDoctorInternalDefect, "otc/suppress",
				"bgp-role: OTC suppression refused because RFC 9234 Section 5 requires a set OTC attribute to be preserved unchanged",
				fixShowErrors, rpc.ReportRaiseWindow)
			logger().Warn("OTC suppression refused: RFC 9234 Section 5 requires a set OTC attribute to be preserved unchanged",
				"code", diagnostic.CodeDoctorInternalDefect,
				"attribute-code", otcAttrCode)
		}
		p.KeepAll()
		return
	}

	// OTC absent. A Suppress means the attribute must not be created, so it
	// overrides any Set that came before it -- the ordinary last-wins rule,
	// which the RFC preservation clause above does not reach because there is
	// nothing yet to preserve.
	if suppress {
		p.Drop()
		return
	}

	// OTC absent: create from the first set op's value bytes.
	for i, op := range p.Ops() {
		if op.Action != filterapi.AttrModSet || len(op.Buf) != otcAttrLen {
			continue
		}
		p.Op(i)
		p.Emit(otcAttrFlags, otcAttrCode)
		return
	}
	p.Drop()
}
