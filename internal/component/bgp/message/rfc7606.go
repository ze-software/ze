// Design: docs/architecture/wire/messages.md — BGP message types
// RFC: rfc/short/rfc7606.md — revised error handling for UPDATE messages
// Related: attr_discard.go — ATTR_TOMBSTONE in-place marker implementation
// Related: rfc9234.go — the OTC length validator in the attrValidators table

package message

import (
	"encoding/binary"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisyntax"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// RFC7606Action represents the error handling action per RFC 7606.
type RFC7606Action int

// RFC 7606 Section 2: action strength ordering (strongest to weakest):
// session-reset > treat-as-withdraw > attribute-discard > none
// Iota values match this ordering so numeric comparison gives strongest action.
const (
	// RFC7606ActionNone - No error detected.
	RFC7606ActionNone RFC7606Action = iota
	// RFC7606ActionAttributeDiscard - Discard malformed attribute, continue (RFC 7606 Section 2).
	RFC7606ActionAttributeDiscard
	// RFC7606ActionTreatAsWithdraw - Treat UPDATE as withdrawal (RFC 7606 Section 2).
	RFC7606ActionTreatAsWithdraw
	// RFC7606ActionSessionReset - Reset session (RFC 4271 behavior).
	RFC7606ActionSessionReset
)

func (a RFC7606Action) String() string {
	switch a {
	case RFC7606ActionNone:
		return "none"
	case RFC7606ActionTreatAsWithdraw:
		return "treat-as-withdraw"
	case RFC7606ActionAttributeDiscard:
		return "attribute-discard"
	case RFC7606ActionSessionReset:
		return "session-reset"
	default:
		panic("BUG: invalid RFC 7606 action")
	}
}

// AttrRange is a byte range [Start, End) within a path-attributes section,
// identifying one whole attribute (flags + type + length + value).
type AttrRange struct {
	Start int
	End   int
}

// RFC7606ValidationResult contains the result of UPDATE validation.
type RFC7606ValidationResult struct {
	Action         RFC7606Action
	AttrCode       uint8          // Attribute code that caused the strongest error (0 if N/A)
	Reason         uint8          // Discard reason code (draft-mangin-idr-attr-tombstone-00 Section 4.4)
	Description    string         // Human-readable error description for the strongest error
	DiscardEntries []DiscardEntry // Attributes to discard with reason codes when Action is AttributeDiscard
	// DiscardDescriptions[i] says why DiscardEntries[i] is discarded. Description names
	// only the first error of the strongest action, so an UPDATE that discards two
	// attributes would otherwise reach the operator as one: RFC 8669 Section 6 asks for
	// an error for each attribute discarded. AddDiscard keeps the two slices in step.
	DiscardDescriptions []string
	// Notification carries the specific RFC 4271 error when session reset
	// requires more than Malformed Attribute List with an empty Data field.
	Notification *Notification
	// DuplicateRanges holds the byte range of every later (keep-first) occurrence
	// of a non-MP attribute code that appeared more than once. RFC 7606 Section 3.g
	// says duplicates other than MP_REACH/MP_UNREACH must be handled by discarding
	// all but the first occurrence; recording the ranges here lets the enforcement
	// layer actually strip those bytes (StripAttrRanges) so every downstream
	// consumer sees a single copy, rather than merely skipping their validation and
	// leaving the duplicate on the wire. Ranges are in ascending order and
	// non-overlapping (one forward parse). Empty when there are no duplicates.
	DuplicateRanges []AttrRange
	// PrefixSIDPresent reports a well-framed Prefix-SID attribute (code 40, RFC 8669) in
	// the attribute section. The EBGP-boundary check of RFC 8669 Section 4
	// (reactor.enforceRFC7606) reads it. That check no longer walks these bytes again.
	//
	// Only the two returns below a completed forward parse set it. Every earlier return
	// abandons the parse and leaves it false. It therefore never reports absence for
	// bytes the walk did not read.
	//
	// That false is safe, not merely cautious. Each of those returns carries
	// treat-as-withdraw or session-reset. Section 4's discard applies only under a weaker
	// action. The one early return that carries RFC7606ActionNone is the empty section,
	// which holds no attribute of any code.
	PrefixSIDPresent bool
	// TunnelEncapPresent gates carrier-aware tunnel validation without another
	// attribute walk on UPDATEs lacking code 23. It is published only after a
	// completed walk; earlier returns already require withdrawal or reset.
	TunnelEncapPresent bool
	// ASPath locates the first AS_PATH value in the original path-attributes
	// section. Start != 0 means present, including an empty value. AS4Present
	// reports either AS4_PATH or AS4_AGGREGATOR for reconstruction decisions.
	// Only completed walks publish these fields; they do not imply validity.
	// Callers MUST consume the offsets before any attribute-section rewrite.
	ASPath     AttrRange
	AS4Present bool
	// HasReachableNLRI preserves original legacy or observed nonempty MP_REACH
	// contents for RFC 7606 Section 5.2 checks after validation. Every outcome
	// weaker than session-reset carries it, including an abandoned walk.
	// It is not a fact about a downstream rewritten body. Callers MUST NOT
	// infer original absence from this field on an immediate session reset.
	HasReachableNLRI bool
	// MPReachNLRI and MPUnreachNLRI locate the NLRI portion of the MP_REACH_NLRI
	// and MP_UNREACH_NLRI attributes, observed on this walk so the RFC 7606
	// Section 5.4 typed-NLRI check (reactor.enforceRFC7606) does not repeat it.
	// Zero-valued (Present false) when the attribute is absent, or when its
	// header is too short to locate the NLRI at all.
	//
	// At most one of each survives validation: Section 3.g session-resets a
	// duplicate MP attribute, so a later occurrence never overwrites an earlier
	// one in a result the caller acts on.
	MPReachNLRI   MPNLRILocation
	MPUnreachNLRI MPNLRILocation
}

// AddDiscard records one more attribute to discard and why, keeping
// DiscardEntries and DiscardDescriptions in step. A caller that raises the
// verdict after the walk (a session policy such as RFC 8669 Section 4's EBGP
// boundary) MUST record through it, never by appending to DiscardEntries alone.
// Not safe for concurrent use.
func (r *RFC7606ValidationResult) AddDiscard(entry DiscardEntry, description string) {
	r.DiscardEntries = append(r.DiscardEntries, entry)
	r.DiscardDescriptions = append(r.DiscardDescriptions, description)
}

// Attribute type codes per RFC 4271.
const (
	attrCodeOrigin         uint8 = 1
	attrCodeASPath         uint8 = 2
	attrCodeNextHop        uint8 = 3
	attrCodeMED            uint8 = 4
	attrCodeLocalPref      uint8 = 5
	attrCodeAtomicAgg      uint8 = 6
	attrCodeAggregator     uint8 = 7
	attrCodeCommunity      uint8 = 8
	attrCodeOriginatorID   uint8 = 9
	attrCodeClusterList    uint8 = 10
	attrCodeMPReachNLRI    uint8 = 14
	attrCodeMPUnreachNLRI  uint8 = 15
	attrCodeExtCommunity   uint8 = 16
	attrCodeLargeCommunity uint8 = 32
	attrCodePrefixSID      uint8 = 40
)

// Attribute flags bits (RFC 4271 Section 4.3).
const (
	attrFlagOptional uint8 = 0x80 // Bit 0: Optional (1) vs Well-known (0)
)

// validateAttributeFlags validates attribute flags per RFC 7606 Section 3.c, for every
// attribute whose own specification fixes a value for the Optional or Transitive bit.
//
// Which values an attribute owes, and the handling its specification mandates for a
// received octet that disagrees, are declared once on the attribute code
// (attribute.AttributeCode.FlagsConflict). Nothing about an attribute is decided here: this
// function maps that verdict onto the RFC 7606 action ze takes, and writes the
// operator-facing description.
//
// Returns nil when the flags raise no conflict, which includes every attribute ze holds no
// specification for. RFC 4271 Section 5 requires an unrecognized optional transitive
// attribute to be passed on unchanged, so an octet ze has no specified values for is never
// judged.
func validateAttributeFlags(code, flags uint8) *RFC7606ValidationResult {
	conflict, mandate := attribute.AttributeCode(code).FlagsConflict(attribute.AttributeFlags(flags))
	if conflict == attribute.FlagsConflictNone {
		return nil
	}

	// FlagsConflictUnspecified says a declaration fixed a value for one of the two bits and
	// mandated no handling for a received octet that disagrees. That is an authoring hole
	// rather than anything the peer did, so there is no section to cite and mandate is empty.
	// Naming it here keeps the description honest and keeps the fall-through below a named
	// branch rather than a zero nobody reads.
	if conflict == attribute.FlagsConflictUnspecified {
		mandate = "no declared handling"
	}

	var b textbuf.Buffer
	description := b.Reset().Str(mandate).Str(": attribute ").Int(int64(code)).
		Str(" flags conflict with its specified optional and transitive values").String()

	if conflict == attribute.FlagsConflictSessionReset {
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionSessionReset,
			AttrCode:    code,
			Description: description,
		}
	}

	if conflict == attribute.FlagsConflictAttributeDiscard {
		// The discard is not silent. recordError turns this verdict into a DiscardEntry, and
		// ApplyAttrDiscard stamps an ATTR_TOMBSTONE carrying the attribute code and the reason
		// below, so a downstream reader tells "this attribute was discarded" from "no such
		// attribute was present" by reading the marker rather than by finding nothing.
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    code,
			Reason:      DiscardReasonMalformedValue,
			Description: description,
		}
	}

	// Treat-as-withdraw is the Section 3.c default, and it is also the answer for a verdict
	// this build does not know: accepting an attribute whose flags conflict is the one thing
	// Section 3.c forbids, so an unknown verdict fails closed.
	return &RFC7606ValidationResult{
		Action:      RFC7606ActionTreatAsWithdraw,
		AttrCode:    code,
		Description: description,
	}
}

// ValidateUpdateRFC7606 validates an UPDATE message per RFC 7606.
//
// RFC 7606 revises error handling for UPDATE messages to minimize session resets.
// This function checks ALL path attributes for malformations and returns the
// strongest error handling action per RFC 7606 Section 3.h.
//
// Parameters:
//   - pathAttrs: Raw path attributes bytes from UPDATE message
//   - hasNLRI: Whether the UPDATE has traditional IPv4 NLRI field
//   - isIBGP: Whether this is an IBGP session (affects LOCAL_PREF, ORIGINATOR_ID, CLUSTER_LIST)
//   - asn4: Whether 4-octet AS capability is negotiated (affects AS_PATH, AGGREGATOR length)
//
// Returns:
//   - ValidationResult with strongest action, error details, and attribute codes to discard
func ValidateUpdateRFC7606(pathAttrs []byte, hasNLRI, isIBGP, asn4 bool) *RFC7606ValidationResult {
	return ValidateUpdateRFC7606Peer(pathAttrs, hasNLRI, isIBGP, asn4, nil, false, false)
}

// ValidateUpdateRFC7606Peer is ValidateUpdateRFC7606 with the session's negotiated state
// and the peer's operator configuration.
//
// addPathFor reports whether RFC 7911 ADD-PATH is negotiated for an (AFI, SAFI); it is
// consulted only for the Section 5.3 NLRI-syntax check inside MP attributes, so that a valid
// ADD-PATH UPDATE (whose NLRI carry a 4-byte path identifier) is not misread as malformed.
// A nil addPathFor means "no ADD-PATH", which is the correct default for callers that do not
// have negotiated state (the plain ValidateUpdateRFC7606, and unit tests).
//
// linkLocalNextHop reports whether the session negotiated the Link-Local Next Hop
// capability (code 77). draft-ietf-idr-linklocal-capability Section 6 applies "only when
// the Link-Local Next Hop Capability has been negotiated", and then makes a 32-octet
// MP_REACH_NLRI Next Hop that is not a Global followed by a Link-Local treat-as-withdraw
// (validateLinkLocalNextHopPair). False is the answer for a session that did not
// negotiate it, which is also the plain ValidateUpdateRFC7606's.
//
// acceptASSet is the peer's `session as-set accept`: an AS_SET or AS_CONFED_SET in
// AS_PATH or AS4_PATH is then kept instead of treated as withdrawn. RFC 9774 Section 3
// binds BGP speakers "Unless explicitly configured by a network operator to do otherwise
// (e.g., during a transition phase)": the operator sets the leaf, and `ze exabgp migrate`
// writes it for a neighbor ExaBGP configured with `as-set accept`. False is RFC 9774's
// own behavior.
func ValidateUpdateRFC7606Peer(
	pathAttrs []byte, hasNLRI, isIBGP, asn4 bool, addPathFor func(afi uint16, safi uint8) bool,
	linkLocalNextHop, acceptASSet bool,
) *RFC7606ValidationResult {
	if len(pathAttrs) == 0 {
		// Empty path attributes with NLRI = missing mandatory attributes
		if hasNLRI {
			return &RFC7606ValidationResult{
				Action:           RFC7606ActionTreatAsWithdraw,
				Description:      "RFC 7606 Section 3.d: missing well-known mandatory attributes",
				HasReachableNLRI: true,
			}
		}
		return &RFC7606ValidationResult{Action: RFC7606ActionNone}
	}

	// Track which mandatory attributes are present
	var hasOrigin, hasASPath, hasNextHop bool
	var mpReachCount, mpUnreachCount int
	hasReachableNLRI := hasNLRI

	// RFC 7606 Section 5.2: "if an UPDATE message is encountered that does contain path
	// attributes other than MP_UNREACH_NLRI and doesn't encode any reachable NLRI". The
	// escalation below binds only that population, so the walk records whether any
	// attribute other than MP_UNREACH_NLRI was framed. An UPDATE carrying MP_UNREACH_NLRI
	// alone is a withdrawal, and its errors keep their own verdict.
	var hasAttrOtherThanMPUnreach bool

	// RFC 7606 Section 3.g: Track seen attribute codes to detect duplicates
	var seenCodes [256]bool

	// RFC 7606 Section 3.h: "If multiple errors are found, use the strongest action."
	// Collect all errors to determine the strongest action.
	strongest := RFC7606ActionNone
	var strongestCode uint8
	var strongestDesc string
	// strongestMPAttr is the whole MP_REACH_NLRI or MP_UNREACH_NLRI attribute whose NLRI
	// produced the strongest verdict, nil when another attribute did. It is the Data of the
	// NOTIFICATION if RFC 7606 Section 5.2 escalates that verdict to a session reset.
	var strongestMPAttr []byte
	var discardEntries []DiscardEntry
	var discardDescriptions []string

	// RFC 7606 Section 3.g: byte ranges of later (keep-first) occurrences of a
	// duplicated non-MP attribute, recorded so the enforcement layer can strip them.
	var duplicateRanges []AttrRange

	// RFC 8669 Section 4: presence of the Prefix-SID attribute, observed on this walk so
	// the EBGP-boundary check does not repeat it. Reported only if the loop below runs to
	// completion (see PrefixSIDPresent).
	var sawPrefixSID bool

	// RFC 7606 Section 7.2: retain the first AS_PATH value for the Session's
	// eBGP first-AS check, without repeating this attribute walk.
	var asPath AttrRange

	// RFC 8669 Section 6 and RFC 9252 Section 7: the first Prefix-SID value whose
	// flags are sound, judged after the walk with its route family (see below).
	var prefixSID AttrRange

	// RFC 7606 Section 5.4: where the MP attributes' NLRI bytes live, observed on this
	// walk so the typed-NLRI check does not repeat it (see MPReachNLRI).
	//
	// EVERY exit below carries these, including the four Section 4 structural returns that
	// abandon the walk. Dropping them there was a way to bypass the Section 5.4 MUST with
	// one octet: put MP_REACH first so this walk records it, then append an attribute whose
	// declared length overruns the section. The walk returns treat-as-withdraw with a zero
	// location, Session.typedNLRIEdit finds !loc.Present and filters nothing, and
	// mpUnreachAttrList (rfc7606_withdraw.go) rescans the attributes with its own iterator
	// and converts the untouched MP_REACH into an MP_UNREACH carrying the same unrecognized
	// NLRI, which is then dispatched to every peer that negotiated the family. The location
	// is a fact about bytes already read; a later attribute's framing error does not unmake it.
	var mpReachNLRI, mpUnreachNLRI MPNLRILocation

	// structuralError builds the verdict for an RFC 7606 Section 4 framing error, the one
	// class that ABANDONS the walk below instead of collecting and continuing.
	//
	// It exists because an abandoned walk still owes everything the completed walk owes, and
	// four separate `return &RFC7606ValidationResult{...}` literals owed it separately and
	// paid it nowhere. Two obligations were being skipped, both wire-visible:
	//
	//   - Section 5.4. The MP NLRI locations this walk had ALREADY recorded were dropped, so
	//     the typed-NLRI filter downstream saw no MP attribute and discarded nothing. See the
	//     comment on mpReachNLRI above for the full route back out to a peer.
	//   - Section 5.2. "An UPDATE message with only path attributes and no associated NLRI"
	//     whose error action is stronger than attribute-discard MUST be a session reset. The
	//     completed walk escalates that below; these returns handed back treat-as-withdraw,
	//     which synthesizes no withdrawal at all for such a body, so the peer got silence
	//     where the RFC requires a NOTIFICATION.
	//
	// The Section 5.2 exemption for an UPDATE whose only attribute is MP_UNREACH_NLRI is
	// not applied here. An abandoned walk has not read the rest of the attribute section,
	// so it cannot know the UPDATE carries no other attribute.
	//
	// One helper rather than four literals is the point: the next exit added to this loop
	// inherits both obligations instead of re-owing them.
	structuralError := func(attrCode uint8, description string) *RFC7606ValidationResult {
		if !hasReachableNLRI {
			var sb textbuf.Buffer
			return &RFC7606ValidationResult{
				Action:   RFC7606ActionSessionReset,
				AttrCode: attrCode,
				Description: sb.Str("RFC 7606 Section 5.2: ").Str(description).
					Str(" (escalated -- attrs with no NLRI)").String(),
			}
		}
		return &RFC7606ValidationResult{
			Action:           RFC7606ActionTreatAsWithdraw,
			AttrCode:         attrCode,
			Description:      description,
			MPReachNLRI:      mpReachNLRI,
			MPUnreachNLRI:    mpUnreachNLRI,
			HasReachableNLRI: hasReachableNLRI,
		}
	}

	// recordError updates the strongest action and tracks discard entries.
	recordError := func(r *RFC7606ValidationResult) {
		if r.Action == RFC7606ActionAttributeDiscard {
			discardEntries = append(discardEntries, DiscardEntry{Code: r.AttrCode, Reason: r.Reason})
			discardDescriptions = append(discardDescriptions, r.Description)
		}
		if r.Action > strongest {
			strongest = r.Action
			strongestCode = r.AttrCode
			strongestDesc = r.Description
			// A stronger verdict replaces the MP attribute that held the strongest one; the
			// MP NLRI branch below sets it again when that verdict is its own.
			strongestMPAttr = nil
		}
	}

	// Parse attributes
	pos := 0
	for pos < len(pathAttrs) {
		attrStart := pos // start of this attribute (flags byte); used for duplicate stripping
		// Need at least flags + type code
		if pos+2 > len(pathAttrs) {
			// RFC 7606 Section 4: "If the remaining number of octets ... is less than three
			// (or less than four if the Attribute Flags field has the Extended Length bit set)"
			// MUST use treat-as-withdraw — structural error, can't continue parsing.
			return structuralError(strongestCode, "RFC 7606 Section 4: insufficient data for attribute header")
		}

		flags := pathAttrs[pos]
		attrCode := pathAttrs[pos+1]
		pos += 2

		// Determine attribute length
		var attrLen int
		if flags&0x10 == 0 {
			if pos+1 > len(pathAttrs) {
				return structuralError(attrCode, "RFC 7606 Section 4: insufficient data for length")
			}
			attrLen = int(pathAttrs[pos])
			pos++
		} else { // Extended length
			if pos+2 > len(pathAttrs) {
				return structuralError(attrCode, "RFC 7606 Section 4: insufficient data for extended length")
			}
			attrLen = int(binary.BigEndian.Uint16(pathAttrs[pos : pos+2]))
			pos += 2
		}

		// Check attribute data bounds
		if pos+attrLen > len(pathAttrs) {
			// RFC 7606 Section 4: "attribute length ... exceeds the amount of data"
			// Structural error — can't continue parsing remaining attributes.
			var b textbuf.Buffer
			return structuralError(attrCode, b.Reset().Str("RFC 7606 Section 4: attribute ").
				Int(int64(attrCode)).Str(" length ").Int(int64(attrLen)).Str(" exceeds remaining data").String())
		}

		attrData := pathAttrs[pos : pos+attrLen]
		pos += attrLen

		// RFC 7606 Section 5.2: counted after the bounds check and before every branch that
		// can skip the iteration, so a flags conflict or a duplicate still counts as an
		// attribute the UPDATE contains.
		if attrCode != attrCodeMPUnreachNLRI {
			hasAttrOtherThanMPUnreach = true
		}

		// RFC 4271 Section 6.3: "The Data field MUST contain the
		// unrecognized attribute (type, length, and value)."
		// RFC 7606 does not replace unrecognized well-known error handling.
		if flags&attrFlagOptional == 0 {
			if !attribute.AttributeCode(attrCode).Recognized() {
				return &RFC7606ValidationResult{
					Action:      RFC7606ActionSessionReset,
					AttrCode:    attrCode,
					Description: "RFC 4271 Section 6.3: unrecognized well-known attribute",
					Notification: &Notification{
						ErrorCode:    NotifyUpdateMessage,
						ErrorSubcode: NotifyUpdateUnrecognizedAttr,
						Data:         pathAttrs[attrStart:pos],
					},
				}
			}
		}

		// RFC 8669 Section 4: note the Prefix-SID attribute here. This point is after the
		// bounds check and before every branch that can skip the iteration. Earlier would
		// count an attribute whose declared length overruns the section. Later would miss
		// the first occurrence, because the flags-error and duplicate paths below both
		// continue.
		if attrCode == attrCodePrefixSID {
			sawPrefixSID = true
		}

		// RFC 7606 Section 3.c: Validate attribute flags
		if flagsResult := validateAttributeFlags(attrCode, flags); flagsResult != nil {
			// RFC 7606 Section 3.h: session-reset is immediate -- no point collecting
			// more. Only a Section 5.3 MP-attribute flag conflict lands here: the MP
			// attributes are the only ones declared FlagsConflictSessionReset, and
			// attribute.FlagsSpec gives a plugin's attribute no way to declare it.
			if flagsResult.Action == RFC7606ActionSessionReset {
				// RFC 4760 Section 7: the attribute is incorrect, so the reset names it.
				flagsResult.Notification = MPAttributeErrorNotification(pathAttrs[attrStart:pos])
				return incorrectMPAttributeReset(pathAttrs, flagsResult)
			}
			recordError(flagsResult)
			continue // Collect more errors
		}

		// RFC 7606 Section 3.g: Handle duplicate attributes
		// MP_REACH/MP_UNREACH duplicates are handled below with session-reset.
		// Other duplicates: "Discard all but first occurrence." Record the byte
		// range of this later occurrence so the enforcement layer strips it
		// keep-first; skipping validation alone would leave the duplicate bytes on
		// the wire, which the attribute index later rejects as malformed.
		if seenCodes[attrCode] && attrCode != attrCodeMPReachNLRI && attrCode != attrCodeMPUnreachNLRI {
			duplicateRanges = append(duplicateRanges, AttrRange{Start: attrStart, End: pos})
			continue
		}
		seenCodes[attrCode] = true
		if attrCode == attrCodeASPath {
			asPath = AttrRange{Start: pos - attrLen, End: pos}
		}
		if attrCode == attrCodePrefixSID {
			prefixSID = AttrRange{Start: pos - attrLen, End: pos}
		}

		// RFC 7606 Section 5.3: an MP attribute too short to hold its fixed header. Judged
		// here rather than in the attrValidators table because the reset's NOTIFICATION
		// carries the whole attribute, which the table's signature does not see.
		// Each reset below yields to RFC 7606 Section 3 (g) when an MP attribute repeats.
		if r := validateMPAttrLength(attrCode, pathAttrs[attrStart:pos], attrLen); r != nil {
			return incorrectMPAttributeReset(pathAttrs, r)
		}
		// RFC 7606 Section 7.11: the next-hop length, judged here for the same reason.
		if attrCode == attrCodeMPReachNLRI {
			if r := validateMPReachNextHop(pathAttrs[attrStart:pos], attrData); r != nil {
				return incorrectMPAttributeReset(pathAttrs, r)
			}
		}

		// Validate specific attributes per RFC 7606 Section 7. The peer's policy rides
		// along so the AS_PATH and AS4_PATH validators apply RFC 9774 Section 3.
		result := validateAttribute(attrCode, attrLen, attrData, isIBGP, asn4, receivePolicy{acceptASSet: acceptASSet})
		if result != nil && result.Action != RFC7606ActionNone {
			// RFC 7606 Section 3.h: session-reset is immediate — no point collecting more
			if result.Action == RFC7606ActionSessionReset {
				return result
			}
			recordError(result)
			// Don't return — continue to collect all errors
		}

		// RFC 4760 Section 3, of a message with no NLRI beside MP_REACH_NLRI's: "If such
		// a message contains the NEXT_HOP attribute, the BGP speaker that receives the
		// message SHOULD ignore this attribute." So the address is judged only when the
		// legacy NLRI field holds routes that use it. The length above is judged always:
		// RFC 7606 Section 7.3 makes no such exception. Judged here rather than in the
		// attrValidators table, whose signature does not say whether that field is empty.
		if attrCode == attrCodeNextHop && hasNLRI {
			if r := validateNextHopValue(attrData); r != nil {
				recordError(r)
			}
		}

		// RFC 7606 Section 5.3: NLRI syntax inside MP attributes, ADD-PATH aware. Done here
		// rather than in the attrValidators table because it needs the per-family ADD-PATH
		// state to skip the RFC 7911 path identifier. The MP attribute has already passed its
		// minimum-length (validateMPAttrLength) and, for MP_REACH, next-hop checks above.
		if attrCode == attrCodeMPReachNLRI || attrCode == attrCodeMPUnreachNLRI {
			if r := validateMPNLRIField(attrCode, pathAttrs[attrStart:pos], attrData, addPathFor); r != nil {
				if r.Action == RFC7606ActionSessionReset {
					// RFC 7606 Section 3 (g) when an MP attribute repeats.
					return incorrectMPAttributeReset(pathAttrs, r)
				}
				previous := strongest
				recordError(r)
				// The NLRI section walked, so this verdict is not a reset on its own, but
				// RFC 7606 Section 5.2 escalates it below when the UPDATE carries no
				// reachable NLRI, and the escalated reset is about this attribute.
				if strongest > previous {
					strongestMPAttr = pathAttrs[attrStart:pos]
				}
			}
		}

		// draft-ietf-idr-linklocal-capability Section 6. After validateMPNLRIField, whose
		// session reset for a Next Hop overrunning the attribute has already returned, so the
		// 32-octet field is whole when this reads it.
		if attrCode == attrCodeMPReachNLRI && linkLocalNextHop {
			if r := validateLinkLocalNextHopPair(attrData); r != nil {
				recordError(r)
			}
		}

		// Track mandatory attributes and MP attribute counts
		switch attrCode {
		case attrCodeOrigin:
			hasOrigin = true
		case attrCodeASPath:
			hasASPath = true
		case attrCodeNextHop:
			hasNextHop = true
		case attrCodeMPReachNLRI:
			mpReachCount++
			mpReachNLRI = locateMPNLRI(attrCode, attrData)
			// RFC 7606 Section 5.2 asks whether the message "doesn't encode any
			// reachable NLRI", not whether an MP_REACH attribute is present.
			// RFC 4760 Section 3 value offsets: AFI(0..1), SAFI(2),
			// next-hop length(3), next hop(4..), reserved, then NLRI.
			if start, ok := MPNLRIStart(attrCode, attrData); ok && start < len(attrData) {
				hasReachableNLRI = true
			}
		case attrCodeMPUnreachNLRI:
			mpUnreachCount++
			mpUnreachNLRI = locateMPNLRI(attrCode, attrData)
		}

		// RFC 7606 Section 3 (g): "If the MP_REACH_NLRI attribute or the MP_UNREACH_NLRI
		// [RFC4760] attribute appears more than once in the UPDATE message, then a
		// NOTIFICATION message MUST be sent with the Error Subcode "Malformed Attribute
		// List"."
		//
		// Judged HERE, the moment the second one is seen, not after the loop. Section 3.h
		// already makes session reset immediate, and every other session-reset verdict in
		// this loop returns on the spot. Deciding it after the loop made the MUST skippable
		// by anything that abandons the walk: append one attribute whose declared length
		// overruns the section and the duplicate was never reported.
		//
		// That was not only a missed NOTIFICATION. mpReachNLRI holds the LAST MP_REACH seen
		// while attribute.AttrFind returns the FIRST, so a skipped duplicate handed
		// Session.typedNLRIEdit a location describing one attribute and bytes belonging to
		// another -- the Section 5.4 recognizer for one family applied to another family's
		// NLRI. Reporting the duplicate when it is seen removes the whole class: no exit
		// added to this loop later can outrun it. An exit that resets over an incorrect MP
		// attribute before the second one is read asks incorrectMPAttributeReset instead.
		if mpReachCount > 1 || mpUnreachCount > 1 {
			return duplicateMPAttributeReset()
		}
	}

	// RFC 7606 Section 3.d: Missing well-known mandatory attributes
	// Legacy NLRI requires its own NEXT_HOP even when MP_REACH is present.
	if hasNLRI {
		if !hasOrigin {
			recordError(&RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeOrigin,
				Description: "RFC 7606 Section 3.d: missing ORIGIN attribute",
			})
		}
		if !hasASPath {
			recordError(&RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeASPath,
				Description: "RFC 7606 Section 3.d: missing AS_PATH attribute",
			})
		}
		if !hasNextHop {
			recordError(&RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeNextHop,
				Description: "RFC 7606 Section 3.d: missing NEXT_HOP attribute",
			})
		}
	}

	// For MP_REACH_NLRI UPDATE: ORIGIN and AS_PATH are mandatory
	if mpReachCount > 0 {
		if !hasOrigin {
			recordError(&RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeOrigin,
				Description: "RFC 7606 Section 3.d: missing ORIGIN attribute",
			})
		}
		if !hasASPath {
			recordError(&RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeASPath,
				Description: "RFC 7606 Section 3.d: missing AS_PATH attribute",
			})
		}
	}

	// RFC 8669 Section 6, RFC 9252 Section 7: the Prefix-SID verdict depends on the
	// family of the routes the attribute is attached to, and MP_REACH_NLRI may follow
	// code 40 in the attribute order, so it is judged here, after the walk has read
	// every attribute. A code 40 whose flags conflict was recorded by the walk and never
	// set prefixSID, so its verdict is not recorded twice.
	if prefixSID.Start != 0 {
		if r := validatePrefixSIDForRoutes(pathAttrs, pathAttrs[prefixSID.Start:prefixSID.End]); r != nil {
			recordError(r)
		}
	}

	// RFC 7606 Section 5.2: "For this reason, if any path attribute errors are
	// encountered in such an UPDATE message and if any encountered error specifies
	// an error-handling approach other than 'attribute discard', then the 'session
	// reset' approach MUST be used."
	// An empty MP_REACH has no reachable NLRI, just like an empty legacy field. "Such an
	// UPDATE message" is one that "does contain path attributes other than MP_UNREACH_NLRI",
	// so an UPDATE whose only attribute is MP_UNREACH_NLRI is not escalated: a walkable
	// malformed NLRI in it stays treat-as-withdraw (RFC 9830 Section 5).
	if !hasReachableNLRI && hasAttrOtherThanMPUnreach && strongest > RFC7606ActionAttributeDiscard {
		escalated := &RFC7606ValidationResult{
			Action:      RFC7606ActionSessionReset,
			AttrCode:    strongestCode,
			Description: "RFC 7606 Section 5.2: " + strongestDesc + " (escalated — attrs with no NLRI)",
		}
		// An MP attribute's malformed NLRI makes that attribute incorrect, so the reset is
		// the RFC 4760 Section 7 one. Any other escalated error keeps Malformed Attribute
		// List (the reactor's default).
		if strongestMPAttr != nil {
			// RFC 4760 Section 7.
			escalated.Notification = MPAttributeErrorNotification(strongestMPAttr)
		}
		return escalated
	}

	if strongest == RFC7606ActionNone {
		return &RFC7606ValidationResult{
			Action:             RFC7606ActionNone,
			DuplicateRanges:    duplicateRanges,
			PrefixSIDPresent:   sawPrefixSID,
			TunnelEncapPresent: seenCodes[attribute.AttrTunnelEncap],
			ASPath:             asPath,
			AS4Present:         seenCodes[attribute.AttrAS4Path] || seenCodes[attribute.AttrAS4Aggregator],
			MPReachNLRI:        mpReachNLRI,
			MPUnreachNLRI:      mpUnreachNLRI,
			HasReachableNLRI:   hasReachableNLRI,
		}
	}

	return &RFC7606ValidationResult{
		Action:              strongest,
		AttrCode:            strongestCode,
		Description:         strongestDesc,
		DiscardEntries:      discardEntries,
		DiscardDescriptions: discardDescriptions,
		DuplicateRanges:     duplicateRanges,
		PrefixSIDPresent:    sawPrefixSID,
		TunnelEncapPresent:  seenCodes[attribute.AttrTunnelEncap],
		ASPath:              asPath,
		AS4Present:          seenCodes[attribute.AttrAS4Path] || seenCodes[attribute.AttrAS4Aggregator],
		MPReachNLRI:         mpReachNLRI,
		MPUnreachNLRI:       mpUnreachNLRI,
		HasReachableNLRI:    hasReachableNLRI,
	}
}

// attrValidatorFn checks a single attribute and returns a validation result, or nil if valid.
// policy is the receiving peer's operator configuration (receivePolicy); a validator that
// no configuration changes ignores it.
type attrValidatorFn func(code uint8, length int, data []byte, isIBGP, asn4 bool, policy receivePolicy) *RFC7606ValidationResult

// attrValidators maps attribute type codes to per-attribute RFC 7606 validators.
// nil entries mean no specific validation for that code.
var attrValidators [256]attrValidatorFn

func init() {
	attrValidators[attrCodeOrigin] = validateOriginAttr
	attrValidators[attrCodeASPath] = validateASPathAttr
	attrValidators[attrCodeNextHop] = validateNextHopAttr
	attrValidators[attrCodeMED] = validateMEDAttr
	attrValidators[attrCodeLocalPref] = validateLocalPrefAttr
	attrValidators[attrCodeAtomicAgg] = validateAtomicAggAttr
	attrValidators[attrCodeAggregator] = validateAggregatorAttr
	attrValidators[attrCodeCommunity] = validateCommunityAttr
	attrValidators[attrCodeOriginatorID] = validateOriginatorIDAttr
	attrValidators[attrCodeClusterList] = validateClusterListAttr
	attrValidators[attrCodeExtCommunity] = validateExtCommunityAttr
	attrValidators[attrCodeLargeCommunity] = validateLargeCommunityAttr
	attrValidators[attribute.AttrAIGP] = validateAIGPAttr
	attrValidators[attrCodeOTC] = validateOTCAttr // RFC 9234 Section 5
}

// validateAttribute checks a single attribute per RFC 7606 Section 7.
func validateAttribute(code uint8, length int, attrData []byte, isIBGP, asn4 bool, policy receivePolicy) *RFC7606ValidationResult {
	if fn := attrValidators[code]; fn != nil {
		return fn(code, length, attrData, isIBGP, asn4, policy)
	}
	return nil
}

// aigpMetricMax is the maximum AIGP metric, 0xffffffffffffffff.
const aigpMetricMax = ^uint64(0)

// validateAIGPAttr discards a malformed AIGP and leaves the route usable.
//
// RFC 7311 Section 3.2: "When receiving a BGP Update message containing a
// malformed AIGP attribute, the attribute MUST be treated exactly as if it
// were an unrecognized non-transitive attribute."
//
// The maximum is refused here and not in attribute.AIGPMetricOffset, because
// the senders share that function and may send a sum RFC 7311 Section 3.4.3 caps.
func validateAIGPAttr(code uint8, _ int, data []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	offset, err := attribute.AIGPMetricOffset(data)
	if err != nil {
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    code,
			Reason:      DiscardReasonMalformedValue,
			Description: "RFC 7311 Section 3.2: malformed AIGP TLV sequence",
		}
	}
	// A negative offset is a valid attribute that holds no AIGP TLV.
	if offset >= 0 {
		// RFC 7311 Section 3.2: "If an AIGP attribute is received and its first
		// AIGP TLV contains the maximum value 0xffffffffffffffff, the attribute
		// SHOULD be considered to be malformed and SHOULD be discarded as
		// specified in this section."
		if binary.BigEndian.Uint64(data[offset:]) == aigpMetricMax {
			return &RFC7606ValidationResult{
				Action:      RFC7606ActionAttributeDiscard,
				AttrCode:    code,
				Reason:      DiscardReasonMalformedValue,
				Description: "RFC 7311 Section 3.2: the first AIGP TLV holds the maximum metric",
			}
		}
	}
	return nil
}

// RFC 7606 Section 7.1: ORIGIN must be length 1, value 0-2.
func validateOriginAttr(code uint8, length int, attrData []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if length != 1 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.1: ORIGIN length ").Int(int64(length)).Str(" != 1").String(),
		}
	}
	if len(attrData) > 0 && attrData[0] > 2 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.1: ORIGIN undefined value ").Int(int64(attrData[0])).String(),
		}
	}
	return nil
}

// RFC 7606 Section 7.2: Validate AS_PATH segment structure.
// The peer's policy decides the set scan: RFC 9774 Section 3.
func validateASPathAttr(_ uint8, _ int, attrData []byte, _, asn4 bool, policy receivePolicy) *RFC7606ValidationResult {
	return validateASPathPolicy(attrData, asn4, policy.acceptASSet)
}

// RFC 7606 Section 7.3: NEXT_HOP must be length 4, whether or not the UPDATE has
// a route that uses it. The address itself is validateNextHopValue's.
func validateNextHopAttr(code uint8, length int, _ []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if length != 4 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.3: NEXT_HOP length ").Int(int64(length)).Str(" != 4").String(),
		}
	}
	return nil
}

// validateNextHopValue judges the address in a NEXT_HOP attribute, and answers
// nil for a unicast host address. A value that is not four octets is
// validateNextHopAttr's verdict, so it answers nil for that too.
//
// RFC 4271 Section 6.3: "Syntactic correctness means that the
// NEXT_HOP attribute represents a valid IP host address."
// RFC 7606 Section 3(e) replaces the reset with treat-as-withdraw.
//
// The caller asks only for an UPDATE whose legacy NLRI field holds routes: no
// other route uses the attribute, and RFC 4760 Section 3 has it ignored then.
func validateNextHopValue(data []byte) *RFC7606ValidationResult {
	if len(data) != 4 {
		return nil
	}
	// Value offsets 0..3 encode the IPv4 address in network byte order.
	unicastHost := data[0] != 0 && data[0] != 127 && data[0] < 224
	if unicastHost {
		return nil
	}
	return &RFC7606ValidationResult{
		Action:      RFC7606ActionTreatAsWithdraw,
		AttrCode:    attrCodeNextHop,
		Description: "RFC 4271 Section 6.3: NEXT_HOP is not a unicast host address",
	}
}

// RFC 7606 Section 7.4: MED must be length 4.
func validateMEDAttr(code uint8, length int, _ []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if length != 4 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.4: MED length ").Int(int64(length)).Str(" != 4").String(),
		}
	}
	return nil
}

// RFC 7606 Section 7.5: LOCAL_PREF from EBGP discarded; must be length 4.
func validateLocalPrefAttr(code uint8, length int, _ []byte, isIBGP, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if !isIBGP {
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    code,
			Reason:      DiscardReasonEBGPInvalid,
			Description: "RFC 7606 Section 7.5: LOCAL_PREF from external neighbor must be discarded",
		}
	}
	if length != 4 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.5: LOCAL_PREF length ").Int(int64(length)).Str(" != 4").String(),
		}
	}
	return nil
}

// RFC 7606 Section 7.6: ATOMIC_AGGREGATE must be length 0 (attribute-discard).
func validateAtomicAggAttr(code uint8, length int, _ []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if length != 0 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    code,
			Reason:      DiscardReasonInvalidLength,
			Description: b.Reset().Str("RFC 7606 Section 7.6: ATOMIC_AGGREGATE length ").Int(int64(length)).Str(" != 0").String(),
		}
	}
	return nil
}

// RFC 7606 Section 7.7: AGGREGATOR length depends on 4-octet AS capability (attribute-discard).
//
// RFC 7607 Section 2 adds a second malformed condition over the same attribute: an AS of
// zero. Both land on the RFC 7606 Section 7.7 procedure, attribute discard, and the
// Reason column tells the two apart for an operator reading the discard.
func validateAggregatorAttr(code uint8, length int, attrData []byte, _, asn4 bool, _ receivePolicy) *RFC7606ValidationResult {
	expectedLen := 6
	asOctets := 2
	if asn4 {
		expectedLen = 8
		asOctets = 4
	}
	if length != expectedLen {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    code,
			Reason:      DiscardReasonInvalidLength,
			Description: b.Reset().Str("RFC 7606 Section 7.7: AGGREGATOR length ").Int(int64(length)).Str(", expected ").Int(int64(expectedLen)).Str(" (asn4=").Bool(asn4).Byte(')').String(),
		}
	}

	// RFC 7607 Section 2: "An UPDATE message that contains the AS number of zero in the
	// AS_PATH or AGGREGATOR attribute MUST be considered as malformed and be handled by
	// the procedures specified in [RFC7606]."
	//
	// The AS field leads the attribute, two octets wide without the four-octet AS
	// capability and four with it (RFC 6793 Section 3). The bound is read off attrData
	// rather than off length, so a caller whose two arguments disagree cannot make this
	// read past the slice it was given.
	if len(attrData) < asOctets {
		return nil
	}
	if !asnIsZero(attrData[:asOctets]) {
		return nil
	}
	var b textbuf.Buffer
	return &RFC7606ValidationResult{
		Action:      RFC7606ActionAttributeDiscard,
		AttrCode:    code,
		Reason:      DiscardReasonMalformedValue,
		Description: b.Reset().Str("RFC 7607 Section 2: AS 0 in AGGREGATOR").String(),
	}
}

// RFC 7606 Section 7.8: Community must be non-zero multiple of 4.
func validateCommunityAttr(code uint8, length int, _ []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	// RFC 7606 Section 7.8: the COMMUNITIES attribute is malformed if its length is zero or
	// not a non-zero multiple of 4. Name which clause fired so the two are distinguishable.
	if length == 0 || length%4 != 0 {
		reason := " not a multiple of 4"
		if length == 0 {
			reason = " is zero"
		}
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.8: Community length ").Int(int64(length)).Str(reason).String(),
		}
	}
	return nil
}

// RFC 7606 Section 7.9: ORIGINATOR_ID from EBGP discarded; must be length 4.
func validateOriginatorIDAttr(code uint8, length int, _ []byte, isIBGP, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if !isIBGP {
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    code,
			Reason:      DiscardReasonEBGPInvalid,
			Description: "RFC 7606 Section 7.9: ORIGINATOR_ID from external neighbor must be discarded",
		}
	}
	if length != 4 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.9: ORIGINATOR_ID length ").Int(int64(length)).Str(" != 4").String(),
		}
	}
	return nil
}

// RFC 7606 Section 7.10: CLUSTER_LIST from EBGP discarded; must be non-zero multiple of 4.
func validateClusterListAttr(code uint8, length int, _ []byte, isIBGP, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if !isIBGP {
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    code,
			Reason:      DiscardReasonEBGPInvalid,
			Description: "RFC 7606 Section 7.10: CLUSTER_LIST from external neighbor must be discarded",
		}
	}
	if length == 0 || length%4 != 0 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.10: CLUSTER_LIST length ").Int(int64(length)).Str(" not multiple of 4").String(),
		}
	}
	return nil
}

// RFC 7606 Section 7.14: Extended Community must be non-zero multiple of 8.
func validateExtCommunityAttr(code uint8, length int, _ []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if length == 0 || length%8 != 0 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 7606 Section 7.14: Extended Community length ").Int(int64(length)).Str(" not multiple of 8").String(),
		}
	}
	return nil
}

// RFC 8092 Section 6: "A BGP Large Communities attribute SHALL be considered
// malformed if the length ... is not a non-zero multiple of 12.".
func validateLargeCommunityAttr(code uint8, length int, _ []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if length == 0 || length%12 != 0 {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    code,
			Description: b.Reset().Str("RFC 8092 Section 6: Large Community length ").Int(int64(length)).Str(" not multiple of 12").String(),
		}
	}
	return nil
}

// validateMPAttrLength refuses an MP_REACH_NLRI or MP_UNREACH_NLRI attribute too short to
// hold its fixed header, and answers nil for every other attribute code. attr is the whole
// attribute as received (flags, type code, length and value), the NOTIFICATION Data of the
// reset; length is its value length.
//
// RFC 7606 Section 5.3: "Similarly, the MP_REACH_NLRI or MP_UNREACH_NLRI attribute of an
// update SHALL be considered to be incorrect if any of the following are true:" ... "The
// length of the MP_UNREACH_NLRI attribute is less than 3, or the length of the
// MP_REACH_NLRI attribute is less than 5."
//
// RFC 4760 Section 7 then names the reset for an incorrect MP attribute; see
// MPAttributeErrorNotification.
func validateMPAttrLength(code uint8, attr []byte, length int) *RFC7606ValidationResult {
	var b textbuf.Buffer
	switch code {
	case attrCodeMPReachNLRI:
		if length >= 5 {
			return nil
		}
		b.Reset().Str("RFC 7606 Section 5.3: MP_REACH_NLRI length ").Int(int64(length)).Str(" < 5")
	case attrCodeMPUnreachNLRI:
		if length >= 3 {
			return nil
		}
		b.Reset().Str("RFC 7606 Section 5.3: MP_UNREACH_NLRI length ").Int(int64(length)).Str(" < 3")
	default:
		// Every other attribute has no MP header to measure.
		return nil
	}
	// RFC 4760 Section 7.
	return &RFC7606ValidationResult{
		Action:       RFC7606ActionSessionReset,
		AttrCode:     code,
		Description:  b.String(),
		Notification: MPAttributeErrorNotification(attr),
	}
}

// validateMPNLRIField runs the RFC 7606 Section 5.3 NLRI checks on the NLRI carried inside
// an MP attribute. It lives outside the attrValidators table (it is called from the main
// loop) because it needs the per-family ADD-PATH state, which validateAttribute's fixed
// signature cannot carry. The attribute has already passed its minimum-length check
// (validateMPAttrLength) and, for MP_REACH, its next-hop check, so the
// AFI/SAFI/NH_LEN bytes are present. attr is the whole attribute as received (flags, type
// code, length and value), the NOTIFICATION Data of an NLRI session reset; attrData is its
// value.
func validateMPNLRIField(code uint8, attr, attrData []byte, addPathFor func(afi uint16, safi uint8) bool) *RFC7606ValidationResult {
	afi := attribute.AFI(binary.BigEndian.Uint16(attrData[0:2]))
	safi := attribute.SAFI(attrData[2])
	// MPNLRIStart owns the header arithmetic for both codes, so this walk and the
	// Section 5.4 typed-NLRI check locate the NLRI identically.
	start, ok := MPNLRIStart(code, attrData)
	if !ok {
		// Only MP_REACH reaches here: validateMPAttrLength already refused an MP_REACH
		// length < 5 and an MP_UNREACH length < 3, and both refusals return session-reset before
		// this call. So the failure is always a next-hop length running past the value.
		// The length byte is read under its own bound rather than on that reasoning, so a
		// future reordering of the walk degrades the message instead of panicking.
		var b textbuf.Buffer
		b.Reset().Str("RFC 7606 Section 5.3: MP_REACH_NLRI next-hop length ")
		if len(attrData) > 3 {
			b.Int(int64(attrData[3]))
		} else {
			b.Str("field")
		}
		// RFC 4760 Section 7: the attribute cannot be parsed, so it is incorrect.
		return &RFC7606ValidationResult{
			Action:       RFC7606ActionSessionReset,
			AttrCode:     code,
			Description:  b.Str(" overruns the attribute").String(),
			Notification: MPAttributeErrorNotification(attr),
		}
	}
	nlri := attrData[start:]
	addPath := addPathFor != nil && addPathFor(uint16(afi), uint8(safi))
	return validateMPNLRISyntax(code, attr, afi, safi, nlri, addPath)
}

// validateMPNLRISyntax runs the RFC 7606 Section 5.3 NLRI checks -- length inconsistent
// with the AFI/SAFI, and a last NLRI that overruns the attribute -- on the NLRI portion of
// an MP attribute. Both criteria route via Section 3(j) to session reset, because an NLRI
// field that cannot be parsed cannot be treated-as-withdraw.
//
// The checks apply only to the address families whose NLRI is a plain list of
// length-prefixed prefixes: IPv4/IPv6 unicast and multicast. Labeled, VPN, EVPN and other
// typed NLRI encode a label stack, route distinguisher, or type before the prefix, so a
// plain prefix walk would misread them; for those this returns nil (permissive), matching
// validateMPReachNextHop, which is permissive for AFI/SAFI whose next-hop length it does
// not know. `addPath` reflects RFC 7911 negotiation for the family so the walk skips the
// 4-byte path identifier.
//
// Permissive here does NOT mean unchecked everywhere. A typed family that registers an
// RFC 7606 Section 5.4 recognizer is walked by its own splitter at the Section 5.4 pass
// (reactor.typedNLRIEdit), which reaches the same Section 3(j) session reset on the same
// "last NLRI overruns the attribute" condition. Nothing here may assume it ran first: the
// Section 5.4 pass runs after this one.
//
// A typed family whose own specification states a syntax rule for its NLRI registers it in
// the nlrisyntax registry, and its Judge answers here: RFC 9552 Section 8.2.2 for BGP-LS, RFC
// 9830 Section 5 for SR Policy. Its per-NLRI Retain answer runs at the same pass
// reactor.typedNLRIEdit runs. This function names no family; it maps the Judge's verdict.
//
// Every session reset it returns carries the RFC 4760 Section 7 NOTIFICATION built by
// MPAttributeErrorNotification from attr, the whole MP attribute as received.
func validateMPNLRISyntax(code uint8, attr []byte, afi attribute.AFI, safi attribute.SAFI, nlri []byte, addPath bool) *RFC7606ValidationResult {
	if rule, ruled := nlrisyntax.Get(family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}); ruled && rule.Judge != nil {
		return mpNLRIJudgementResult(code, attr, rule.Judge(nlri, addPath))
	}
	if (afi != attribute.AFIIPv4 && afi != attribute.AFIIPv6) ||
		(safi != attribute.SAFIUnicast && safi != attribute.SAFIMulticast) {
		return nil
	}
	// ValidateNLRISyntaxAddPath answers nil or a session reset, never a weaker action.
	if r := ValidateNLRISyntaxAddPath(nlri, afi == attribute.AFIIPv6, addPath); r != nil {
		r.AttrCode = code
		// RFC 4760 Section 7.
		r.Notification = MPAttributeErrorNotification(attr)
		return r
	}
	return nil
}

// mpNLRIJudgementResult maps a registered family rule's verdict on an MP NLRI section to the
// RFC 7606 result. A session reset carries the RFC 4760 Section 7 NOTIFICATION, Optional
// Attribute Error with attr as its Data, for every family: the NLRI is part of the MP
// attribute, so the attribute is what is incorrect. Invalid Network Field (RFC 4271 Section
// 6.3) belongs to the legacy NLRI field only.
func mpNLRIJudgementResult(code uint8, attr []byte, judged nlrisyntax.Judgement) *RFC7606ValidationResult {
	switch judged.Action {
	case nlrisyntax.ActionWellFormed:
		return nil
	case nlrisyntax.ActionTreatAsWithdraw:
		return &RFC7606ValidationResult{Action: RFC7606ActionTreatAsWithdraw, AttrCode: code, Description: judged.Reason}
	case nlrisyntax.ActionSessionReset:
		// RFC 4760 Section 7.
		return &RFC7606ValidationResult{
			Action:       RFC7606ActionSessionReset,
			AttrCode:     code,
			Description:  judged.Reason,
			Notification: MPAttributeErrorNotification(attr),
		}
	case nlrisyntax.ActionUnspecified:
	}
	// A rule that answered no verdict is a Ze defect. Nothing it judged can be trusted, so the
	// section is handled as unwalkable rather than passed as well-formed.
	return &RFC7606ValidationResult{
		Action:       RFC7606ActionSessionReset,
		AttrCode:     code,
		Description:  "NLRI syntax rule answered no verdict",
		Notification: MPAttributeErrorNotification(attr),
	}
}

// MPAttributeErrorNotification builds the NOTIFICATION that resets a session over an
// MP_REACH_NLRI or MP_UNREACH_NLRI attribute whose NLRI cannot be parsed. attr is the whole
// attribute as received: flags, type code, length and value. The Notification borrows attr
// and MUST be sent before the buffer holding it is reused.
//
// RFC 7606 Section 3 (j) leaves that reset to RFC 4760: "If this is not possible, the
// procedures of [RFC4271] and/or [RFC4760] continue to apply, meaning that the "session
// reset" approach (or the "AFI/SAFI disable" approach) MUST be followed."
//
// RFC 4760 Section 7: "The session SHOULD be terminated with the Notification message
// code/subcode indicating "UPDATE Message Error"/"Optional Attribute Error"."
//
// RFC 4271 Section 6.3: "If an error is detected, the attribute MUST be discarded, and the
// Error Subcode MUST be set to Optional Attribute Error.  The Data field MUST contain the
// attribute (type, length, and value)."
func MPAttributeErrorNotification(attr []byte) *Notification {
	return &Notification{
		ErrorCode:    NotifyUpdateMessage,
		ErrorSubcode: NotifyUpdateOptionalAttr,
		Data:         attr,
	}
}

// duplicateMPAttributeReset is the verdict for an UPDATE that repeats
// MP_REACH_NLRI or MP_UNREACH_NLRI.
//
// RFC 7606 Section 3 (g): "If the MP_REACH_NLRI attribute or the MP_UNREACH_NLRI
// [RFC4760] attribute appears more than once in the UPDATE message, then a
// NOTIFICATION message MUST be sent with the Error Subcode "Malformed Attribute
// List"."
//
// The duplicate is a fault of the attribute list, not of either attribute, so this
// reset keeps Malformed Attribute List rather than RFC 4760 Section 7's Optional
// Attribute Error (MPAttributeErrorNotification): RFC 7606 Section 3 (g) names the
// subcode and outranks RFC 4760 for this case. Notification stays nil, and the
// reactor's default reset sends 3/1 with empty Data.
func duplicateMPAttributeReset() *RFC7606ValidationResult {
	return &RFC7606ValidationResult{
		Action:      RFC7606ActionSessionReset,
		Description: "RFC 7606 Section 3.g: multiple MP_REACH_NLRI or MP_UNREACH_NLRI attributes",
	}
}

// incorrectMPAttributeReset returns the session reset the walk owes when it stops
// at an incorrect MP_REACH_NLRI or MP_UNREACH_NLRI attribute. That is reset, the
// verdict on the attribute, unless pathAttrs repeats either attribute: RFC 7606
// Section 3 (g) then fixes the subcode with a MUST, where the RFC 4760 Section 7
// subcode that reset carries is a SHOULD. The walk stops at the first incorrect
// attribute and has not counted the ones after it, so this reads them. It runs
// only on the way to a reset.
func incorrectMPAttributeReset(pathAttrs []byte, reset *RFC7606ValidationResult) *RFC7606ValidationResult {
	var reach, unreach int
	attrs := attribute.NewAttrIterator(pathAttrs)
	for code, _, _, ok := attrs.Next(); ok; code, _, _, ok = attrs.Next() {
		if code == attribute.AttrMPReachNLRI {
			reach++
		}
		if code == attribute.AttrMPUnreachNLRI {
			unreach++
		}
	}
	repeated := reach > 1 || unreach > 1
	if repeated {
		// RFC 7606 Section 3 (g).
		return duplicateMPAttributeReset()
	}
	return reset
}

// AS_PATH segment type constants (RFC 4271 Section 4.3).
const (
	asPathTypeASSet      = 1 // AS_SET: unordered set of ASes
	asPathTypeASSequence = 2 // AS_SEQUENCE: ordered set of ASes
	asPathTypeConfedSeq  = 3 // AS_CONFED_SEQUENCE (RFC 5065)
	asPathTypeConfedSet  = 4 // AS_CONFED_SET (RFC 5065)
)

// validateASPathPolicy validates AS_PATH segment structure per RFC 7606 Section 7.2.
//
// An AS_PATH is considered malformed if:
// - Unrecognized segment type is encountered
// - Segment overrun: segment length exceeds remaining data
// - Segment underrun: only 1 byte remaining after last segment
// - Zero segment length
//
// A well-framed AS_PATH holding AS 0 (RFC 7607) or an AS_SET or AS_CONFED_SET segment
// (RFC 9774) is treat-as-withdraw too, judged after the structure walk.
//
// Parameters:
//   - data: Raw AS_PATH attribute value bytes
//   - asn4: True if ASNs are 4 bytes, false for 2 bytes
//   - acceptASSet: the peer's RFC 9774 Section 3 operator configuration; true keeps a
//     set segment, and every other check still runs
//
// Returns nil if valid, or RFC7606ValidationResult with treat-as-withdraw action.
//
// RFC 9774 Section 3: "Unless explicitly configured by a network operator to do otherwise
// (e.g., during a transition phase), BGP speakers:" ... "MUST use the "treat-as-withdraw"
// error handling behavior per [RFC7606] upon reception of BGP UPDATE messages containing
// AS_SETs or AS_CONFED_SETs in the AS_PATH or AS4_PATH [RFC6793]."
func validateASPathPolicy(data []byte, asn4, acceptASSet bool) *RFC7606ValidationResult {
	// Empty AS_PATH is valid per RFC 7606 Section 5 (AS_PATH may have length zero)
	if len(data) == 0 {
		return nil
	}

	asSize := 2
	if asn4 {
		asSize = 4
	}

	pos := 0
	for pos < len(data) {
		// Need at least 2 bytes for segment header (type + length)
		if pos+2 > len(data) {
			// RFC 7606 Section 7.2: underrun - not enough for segment header
			return &RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeASPath,
				Description: "RFC 7606 Section 7.2: AS_PATH segment underrun (incomplete header)",
			}
		}

		segType := data[pos]
		segLen := int(data[pos+1])
		pos += 2

		// RFC 7606 Section 7.2: Validate segment type (1-4 are valid)
		if segType < asPathTypeASSet || segType > asPathTypeConfedSet {
			var b textbuf.Buffer
			return &RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeASPath,
				Description: b.Reset().Str("RFC 7606 Section 7.2: unrecognized AS_PATH segment type ").Int(int64(segType)).String(),
			}
		}

		// RFC 7606 Section 7.2: Zero segment length is malformed
		if segLen == 0 {
			return &RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeASPath,
				Description: "RFC 7606 Section 7.2: AS_PATH segment with zero length",
			}
		}

		// RFC 7606 Section 7.2: Check for overrun
		segDataLen := segLen * asSize
		if pos+segDataLen > len(data) {
			var b textbuf.Buffer
			return &RFC7606ValidationResult{
				Action:      RFC7606ActionTreatAsWithdraw,
				AttrCode:    attrCodeASPath,
				Description: b.Reset().Str("RFC 7606 Section 7.2: AS_PATH segment overrun (need ").Int(int64(segDataLen)).Str(" bytes, have ").Int(int64(len(data) - pos)).Str(")").String(),
			}
		}
		pos += segDataLen
	}

	// RFC 7606 Section 7.2: Check for underrun (trailing partial data)
	// This is already handled above - if we exit the loop with pos < len(data),
	// the next iteration would catch it. But if pos == len(data) exactly, we're good.

	// RFC 7607 Section 2: "An UPDATE message that contains the AS number of zero in the
	// AS_PATH or AGGREGATOR attribute MUST be considered as malformed and be handled by
	// the procedures specified in [RFC7606]." Section 7.2 above names that procedure for
	// AS_PATH, so an AS 0 lands on treat-as-withdraw beside the structural faults.
	//
	// The scan runs after the structure walk rather than inside it: every segment header
	// is sound at this point, so the scan reads exactly the AS numbers the sender
	// declared and never a length field it mistook for one. asPathHoldsASZero is in
	// rfc7607.go, shared with the AS4_PATH validator so the two cannot disagree.
	if asPathHoldsASZero(data, asSize) {
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    attrCodeASPath,
			Description: "RFC 7607 Section 2: AS 0 in AS_PATH",
		}
	}

	// RFC 9774 Section 3: the operator configuration keeps the set.
	if acceptASSet {
		return nil
	}
	// RFC 9774 Section 3. Like the AS 0 scan, the set scan runs after the structure
	// walk, so a structural fault keeps its RFC 7606 Section 7.2 description.
	if segType, found := ASPathSetSegment(data, asSize); found {
		return asPathSetVerdict(attrCodeASPath, "AS_PATH", segType)
	}

	return nil
}

// validateMPReachNextHop validates MP_REACH_NLRI next-hop length per RFC 7606 Section 7.11.
//
// The next-hop length must be consistent with the AFI/SAFI. Invalid lengths make it
// impossible to reliably locate the NLRI, so session-reset is required.
//
// Valid lengths are defined by attribute.ValidNextHopLens -- the single source of truth
// shared between encode (MPReachNLRI.WriteTo) and decode (this validator).
//
// attr is the whole attribute as received (flags, type code, length and value) and data its
// value. The attribute is then incorrect, so the reset carries the RFC 4760 Section 7
// NOTIFICATION built by MPAttributeErrorNotification from attr.
func validateMPReachNextHop(attr, data []byte) *RFC7606ValidationResult {
	// Need at least AFI (2) + SAFI (1) + NH_LEN (1) = 4 bytes
	if len(data) < 4 {
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionSessionReset,
			AttrCode:    attrCodeMPReachNLRI,
			Description: "RFC 7606 Section 7.11: MP_REACH_NLRI too short to parse next-hop",
			// RFC 4760 Section 7.
			Notification: MPAttributeErrorNotification(attr),
		}
	}

	afi := binary.BigEndian.Uint16(data[0:2])
	safi := data[2]
	nhLen := int(data[3])

	// Use the shared valid-length table. nil means unknown AFI/SAFI -- be permissive.
	validLens := attribute.ValidNextHopLens(attribute.AFI(afi), attribute.SAFI(safi))
	if validLens != nil && !slices.Contains(validLens, nhLen) {
		var b textbuf.Buffer
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionSessionReset,
			AttrCode:    attrCodeMPReachNLRI,
			Description: b.Reset().Str("RFC 7606 Section 7.11: invalid next-hop length ").Int(int64(nhLen)).Str(" for AFI=").Int(int64(afi)).Str(" SAFI=").Int(int64(safi)).String(),
			// RFC 4760 Section 7.
			Notification: MPAttributeErrorNotification(attr),
		}
	}

	return nil
}

// validatePrefixSIDForRoutes judges the Prefix-SID value of an UPDATE whose
// attribute section is pathAttrs, with the family attribute.PrefixSIDRouteFamily
// reads for its routes.
func validatePrefixSIDForRoutes(pathAttrs, value []byte) *RFC7606ValidationResult {
	afi, safi, ok := attribute.PrefixSIDRouteFamily(pathAttrs)
	if !ok {
		// An MP_REACH_NLRI too short to name its family is a session reset in the
		// walk (validateMPAttrLength), so this is not reached from a received
		// UPDATE. Without a family no verdict can be read, so the routes are
		// withdrawn rather than judged as some family they may not be.
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    attrCodePrefixSID,
			Description: "RFC 8669 Section 6: Prefix-SID route family unreadable (MP_REACH_NLRI shorter than AFI and SAFI)",
		}
	}
	return validatePrefixSIDValue(value, afi, safi)
}

// validatePrefixSIDValue maps the family-aware Prefix-SID verdict to its RFC 7606
// action.
//
// RFC 8669 Section 6: "When a BGP speaker receives a BGP UPDATE message
// containing a malformed or invalid BGP Prefix-SID attribute attached to an
// IPv4/ IPv6 Labeled Unicast prefix ([RFC8277]), it MUST ignore the received BGP
// Prefix-SID attribute and not advertise it to other BGP peers." That is
// attribute-discard.
//
// RFC 9252 Section 7: "The treat-as-withdraw action [RFC7606] MUST be performed
// when at least one malformed SRv6 Service TLV is present in the BGP Prefix-SID
// attribute." That is treat-as-withdraw, whatever the family.
func validatePrefixSIDValue(value []byte, afi attribute.AFI, safi attribute.SAFI) *RFC7606ValidationResult {
	verdict, err := attribute.ClassifyPrefixSID(value, afi, safi)
	switch verdict {
	case attribute.PrefixSIDWellFormed:
		return nil
	case attribute.PrefixSIDMalformedAttribute:
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    attrCodePrefixSID,
			Reason:      DiscardReasonInvalidLength,
			Description: err.Error(),
		}
	case attribute.PrefixSIDInvalidAttribute:
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionAttributeDiscard,
			AttrCode:    attrCodePrefixSID,
			Reason:      DiscardReasonMalformedValue,
			Description: err.Error(),
		}
	case attribute.PrefixSIDMalformedServiceTLV:
		return &RFC7606ValidationResult{
			Action:      RFC7606ActionTreatAsWithdraw,
			AttrCode:    attrCodePrefixSID,
			Description: err.Error(),
		}
	case attribute.PrefixSIDVerdictUnspecified:
		panic("BUG: ClassifyPrefixSID returned no verdict")
	}
	panic("BUG: ClassifyPrefixSID returned an undeclared verdict")
}

// ValidateNLRISyntax validates NLRI field structure per RFC 7606 Section 5.3, for a field
// whose NLRI are NOT ADD-PATH encoded (no 4-byte Path Identifier).
//
// An NLRI field is considered syntactically incorrect if:
// - Any prefix length exceeds the maximum for the address family (32 for IPv4, 128 for IPv6)
// - Any prefix's byte count exceeds the remaining data in the field (overrun)
//
// Returns nil if valid, or RFC7606ValidationResult with session-reset action.
func ValidateNLRISyntax(nlri []byte, isIPv6 bool) *RFC7606ValidationResult {
	return ValidateNLRISyntaxAddPath(nlri, isIPv6, false)
}

// ValidateNLRISyntaxAddPath is ValidateNLRISyntax for a field whose NLRI may carry the RFC
// 7911 4-byte Path Identifier. When addPath is true (ADD-PATH negotiated for this family),
// each NLRI is skipped past its path identifier before the prefix length is read -- without
// this a path-id byte would be misread as a prefix length and session-reset a VALID UPDATE.
func ValidateNLRISyntaxAddPath(nlri []byte, isIPv6, addPath bool) *RFC7606ValidationResult {
	if len(nlri) == 0 {
		return nil
	}

	maxLen := 32
	if isIPv6 {
		maxLen = 128
	}

	pos := 0
	for pos < len(nlri) {
		// RFC 7911 Section 3: an ADD-PATH NLRI is prefixed with a 4-byte Path Identifier.
		// Skip it before reading the prefix length. A path id that runs off the end, or one
		// with no prefix following, means the field cannot be parsed -> session reset (3(j)).
		if addPath {
			if pos+4 > len(nlri) {
				var b textbuf.Buffer
				return &RFC7606ValidationResult{
					Action:      RFC7606ActionSessionReset,
					Description: b.Reset().Str("RFC 7606 Section 5.3/3(j): ADD-PATH identifier overruns the NLRI field").String(),
				}
			}
			pos += 4
			if pos >= len(nlri) {
				var b textbuf.Buffer
				return &RFC7606ValidationResult{
					Action:      RFC7606ActionSessionReset,
					Description: b.Reset().Str("RFC 7606 Section 5.3/3(j): ADD-PATH NLRI has a path identifier but no prefix").String(),
				}
			}
		}

		// Each NLRI starts with 1-byte prefix length
		prefixLen := int(nlri[pos]) //nolint:gosec // pos < len(nlri) guaranteed above
		pos++

		// RFC 7606 Section 5.3: the field is "syntactically incorrect" if "the length of
		// any of the included NLRI is greater than 32" (128 for IPv6).
		//
		// Section 3 (j) then mandates session reset, not treat-as-withdraw: treat-as-
		// withdraw requires that "the entire NLRI field ... need[s] to be successfully
		// parsed -- ... If this is not possible ... the 'session reset' approach (or the
		// 'AFI/SAFI disable' approach) MUST be followed." A prefix length past the family
		// maximum means the remaining NLRI boundaries cannot be trusted, so the field has
		// not been successfully parsed.
		if prefixLen > maxLen {
			var b textbuf.Buffer
			return &RFC7606ValidationResult{
				Action:      RFC7606ActionSessionReset,
				Description: b.Reset().Str("RFC 7606 Section 5.3/3(j): prefix length ").Int(int64(prefixLen)).Str(" > ").Int(int64(maxLen)).String(),
			}
		}

		// Bytes needed for this prefix: ceiling(prefixLen / 8).
		prefixBytes := (prefixLen + 7) / 8

		// RFC 7606 Section 3(j): treat-as-withdraw needs the entire NLRI field parsed; if not
		// possible the session-reset approach MUST be followed. Overrun = unparseable.
		if pos+prefixBytes > len(nlri) {
			var b textbuf.Buffer
			return &RFC7606ValidationResult{
				Action:      RFC7606ActionSessionReset,
				Description: b.Reset().Str("RFC 7606 Section 5.3/3(j): NLRI overrun (need ").Int(int64(prefixBytes)).Str(" bytes, have ").Int(int64(len(nlri) - pos)).Str(")").String(),
			}
		}

		pos += prefixBytes
	}

	return nil
}
