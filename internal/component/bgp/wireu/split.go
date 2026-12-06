// Design: docs/architecture/wire/messages.md — wire UPDATE lazy parsing
// RFC: standards/rfc/short/rfc7606.md — Section 5.1 NLRI encoding restrictions on the sender
// Related: docs/architecture/wire/mp-nlri-ordering.md — the deliberate MP ordering divergence

package wireu

import (
	"encoding/binary"
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// updateLengthFieldsSize is the fixed overhead in UPDATE body:
// 2 bytes for Withdrawn Routes Length + 2 bytes for Total Path Attribute Length.
const updateLengthFieldsSize = 4

// SplitWireUpdate splits a WireUpdate into multiple RFC-compliant UPDATEs.
// Each output fits within maxBodySize (excludes 19-byte header).
// Returns original in single-element slice if no split needed.
// Returns error if single NLRI > maxSize or baseAttrs alone exceeds maxSize.
//
// The srcCtx provides ADD-PATH state per AFI/SAFI for correct NLRI boundary detection.
// Pass nil if ADD-PATH is not enabled for any family.
//
// When the input contains multiple MP_REACH/MP_UNREACH attributes (uncommon but valid),
// IPv4 withdrawn and NLRI are only included in the first output UPDATE. Subsequent
// UPDATEs contain only MP_* attributes for their respective families.
//
// RFC 4271 Section 4.3 - UPDATE Message Handling.
// RFC 4760 Section 4 - MP_REACH_NLRI and MP_UNREACH_NLRI.
// RFC 7911 Section 3 - ADD-PATH encoding.
func SplitWireUpdate(wu *WireUpdate, maxBodySize int, srcCtx *bgpctx.EncodingContext) ([]*WireUpdate, error) {
	payload := wu.Payload()

	// Fast path: no split needed. Size is not the only reason to split -- an UPDATE
	// carrying more than one NLRI-bearing field must be broken up whatever its size,
	// per the RFC 7606 Section 5.1 quote in buildCombinedUpdates below. The shape
	// verdict is cached on the WireUpdate, so a compliant UPDATE pays one bool read
	// and is returned as the identical pointer, preserving the caller's zero-copy
	// forward (reactor/forward_body.go).
	if len(payload) <= maxBodySize && !wu.MixesNLRIFields() {
		return []*WireUpdate{wu}, nil
	}

	// Parse structure (offsets only, no allocation)
	if len(payload) < updateLengthFieldsSize {
		return nil, fmt.Errorf("split: %w", ErrUpdateTruncated)
	}
	withdrawnLen := int(binary.BigEndian.Uint16(payload[0:2]))
	withdrawnEnd := 2 + withdrawnLen
	if len(payload) < withdrawnEnd+2 {
		return nil, fmt.Errorf("split withdrawn: %w", ErrUpdateTruncated)
	}
	attrLen := int(binary.BigEndian.Uint16(payload[withdrawnEnd : withdrawnEnd+2]))
	attrStart := withdrawnEnd + 2
	attrEnd := attrStart + attrLen
	if len(payload) < attrEnd {
		return nil, fmt.Errorf("split attrs: %w", ErrUpdateTruncated)
	}

	// Extract components as wire slices
	ipv4Withdraws := payload[2:withdrawnEnd]
	attrs := payload[attrStart:attrEnd]
	ipv4NLRI := payload[attrEnd:]

	// Separate MP_REACH/MP_UNREACH from base attributes
	baseAttrs, mpReaches, mpUnreaches, err := separateMPAttributes(attrs)
	if err != nil {
		return nil, fmt.Errorf("parsing attributes: %w", err)
	}

	var results []*WireUpdate

	// Track remaining IPv4
	remIPv4W := ipv4Withdraws
	remIPv4A := ipv4NLRI

	// Process each MP_* combination (or just IPv4 if no MP_*)
	maxIter := max(len(mpReaches), len(mpUnreaches), 1)

	for i := range maxIter {
		var mpReach, mpUnreach []byte
		if i < len(mpReaches) {
			mpReach = mpReaches[i]
		}
		if i < len(mpUnreaches) {
			mpUnreach = mpUnreaches[i]
		}

		// IPv4 withdrawn/NLRI are only included in the first iteration.
		// When multiple MP_* families exist, subsequent iterations handle
		// only their respective MP_REACH/MP_UNREACH attributes.
		var useIPv4W, useIPv4A []byte
		if i == 0 {
			useIPv4W = remIPv4W
			useIPv4A = remIPv4A
		}

		// Build UPDATEs for this combination
		updates, err := buildCombinedUpdates(
			useIPv4W, baseAttrs, mpUnreach, mpReach, useIPv4A,
			maxBodySize, srcCtx, wu.SourceCtxID())
		if err != nil {
			return nil, err
		}
		results = append(results, updates...)
	}

	if len(results) == 0 {
		// Empty UPDATE - return original
		return []*WireUpdate{wu}, nil
	}

	// Copy sourceID to all split chunks (messageID left unset - each chunk is a new message)
	srcID := wu.SourceID()
	for _, chunk := range results {
		chunk.SetSourceID(srcID)
	}

	return results, nil
}

// separateMPAttributes extracts MP_REACH and MP_UNREACH from attributes.
// Returns: baseAttrs (without MP_*), []mpReach, []mpUnreach.
// Each mpReach/mpUnreach is a complete attribute with header.
func separateMPAttributes(attrs []byte) (base []byte, mpReaches, mpUnreaches [][]byte, err error) {
	var baseBuilder []byte
	pos := 0

	for pos < len(attrs) {
		if len(attrs) < pos+2 {
			return nil, nil, nil, fmt.Errorf("separate attrs: %w", ErrUpdateTruncated)
		}

		flags := attrs[pos]
		typeCode := attrs[pos+1]
		headerLen := 3       // flags + type + len(1)
		if flags&0x10 != 0 { // Extended length
			headerLen = 4
		}

		if len(attrs) < pos+headerLen {
			return nil, nil, nil, fmt.Errorf("separate attrs header: %w", ErrUpdateTruncated)
		}

		var attrLen int
		if flags&0x10 == 0 {
			attrLen = int(attrs[pos+2])
		} else {
			attrLen = int(binary.BigEndian.Uint16(attrs[pos+2 : pos+4]))
		}

		totalLen := headerLen + attrLen
		if len(attrs) < pos+totalLen {
			return nil, nil, nil, fmt.Errorf("separate attrs value: %w", ErrUpdateTruncated)
		}

		attrBytes := attrs[pos : pos+totalLen]

		// Partition MP attributes from the unchanged base attribute stream.
		//exhaustive:ignore
		switch attribute.AttributeCode(typeCode) {
		case attribute.AttrMPReachNLRI:
			mpReaches = append(mpReaches, attrBytes)
		case attribute.AttrMPUnreachNLRI:
			mpUnreaches = append(mpUnreaches, attrBytes)
		default:
			baseBuilder = append(baseBuilder, attrBytes...)
		}

		pos += totalLen
	}

	return baseBuilder, mpReaches, mpUnreaches, nil
}

// splitIPv4NLRIs splits IPv4 unicast NLRIs (legacy UPDATE fields).
func splitIPv4NLRIs(data []byte, maxBytes int, ctx *bgpctx.EncodingContext) (fitting, remaining []byte, err error) {
	addPath := ctx.AddPathFor(family.IPv4Unicast)
	return message.SplitMPNLRI(data, family.AFIIPv4, family.SAFIUnicast, addPath, maxBytes)
}

// buildCombinedUpdates builds UPDATEs with mixed components, splitting if needed.
func buildCombinedUpdates(
	ipv4W, baseAttrs, mpUnreach, mpReach, ipv4A []byte,
	maxSize int, srcCtx *bgpctx.EncodingContext, sourceCtxID bgpctx.ContextID,
) ([]*WireUpdate, error) {
	// Fast path: everything fits
	total := updateLengthFieldsSize + len(ipv4W) + len(mpUnreach)
	hasAnnounces := len(mpReach) > 0 || len(ipv4A) > 0
	if hasAnnounces {
		total += len(baseAttrs) + len(mpReach) + len(ipv4A)
	}

	if total == updateLengthFieldsSize && !hasAnnounces && len(ipv4W) == 0 && len(mpUnreach) == 0 {
		return nil, nil // Empty
	}

	// Check if baseAttrs alone exceeds available space (would cause infinite loop)
	minOverhead := updateLengthFieldsSize + len(baseAttrs)
	if hasAnnounces && minOverhead >= maxSize {
		return nil, fmt.Errorf("base attributes (%d bytes) too large for max message size (%d)",
			len(baseAttrs), maxSize)
	}

	// RFC 4271 Section 4.3: "A BGP speaker SHOULD treat an UPDATE message of
	// this form as though the WITHDRAWN ROUTES do not contain the address
	// prefix." Deduplicate any prefix both withdrawn and announced in this
	// UPDATE across legacy IPv4 unicast and MP families so relayed output never
	// flaps withdraw-then-announce.
	ipv4W, mpUnreach = deduplicateSameUpdateWithdrawals(ipv4W, mpUnreach, mpReach, ipv4A, srcCtx)

	// RFC 7606 Section 5.1: "An UPDATE message MUST NOT contain more than one of the
	// following: non-empty Withdrawn Routes field, non-empty Network Layer Reachability
	// Information field, MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute."
	//
	// So each component is emitted into its OWN message rather than combined. The order is
	// load-bearing in two ways: withdrawals precede announcements (a peer must not briefly
	// see a stale route re-announced), and MP_UNREACH precedes MP_REACH, the order Ze
	// composes (docs/architecture/wire/mp-nlri-ordering.md). Each message carries one MP
	// attribute at most, and buildUpdatePayload writes it as the first path attribute, as
	// the Section 5.1 first bullet requires.
	//
	// baseAttrs rides only with the announce-bearing messages, because buildUpdatePayload
	// omits it when there are no announces. (That also matches what IsEndOfRIBAnyFamily
	// looks for, though no End-of-RIB reaches here: SplitWireUpdate returns early for any
	// payload that already fits, and a 3-byte MP_UNREACH value always does.)
	var results []*WireUpdate

	// splitAll drains one component into as many messages as it needs, calling compose to
	// place the fitted chunk in the right argument position.
	splitAll := func(
		rem []byte, withAttrs bool,
		split func([]byte, int, *bgpctx.EncodingContext) ([]byte, []byte, error),
		compose func(fit []byte) []byte,
		what string,
	) error {
		overhead := updateLengthFieldsSize
		if withAttrs {
			overhead += len(baseAttrs)
		}
		available := maxSize - overhead
		if len(rem) > 0 && available <= 0 {
			return fmt.Errorf("no space available after overhead (%d bytes)", overhead)
		}
		for len(rem) > 0 {
			fit, rest, err := split(rem, available, srcCtx)
			if err != nil {
				return fmt.Errorf("split %s: %w", what, err)
			}
			if len(fit) == 0 {
				return fmt.Errorf(
					"cannot make progress: remaining %s does not fit in available space (%d bytes)",
					what, available)
			}
			results = append(results, NewWireUpdate(compose(fit), sourceCtxID))
			rem = rest
		}
		return nil
	}

	if err := splitAll(ipv4W, false, splitIPv4NLRIs, func(fit []byte) []byte {
		return buildUpdatePayload(fit, baseAttrs, nil, nil, nil)
	}, "IPv4 withdraws"); err != nil {
		return nil, err
	}
	// An MP_UNREACH carrying only AFI/SAFI and no withdrawn NLRI withdraws nothing, and
	// alone in a message it is byte-identical to an RFC 4724 Section 2 multiprotocol
	// End-of-RIB marker. It only reaches the split loop glued to other NLRI-bearing fields
	// (a standalone one is not "mixed" and returns via the fast path), so it is never a
	// legitimate EoR here. Emitting it would forge one and end a restarting peer's
	// deferral early (RFC 4724 Section 4.1), so drop it: no withdrawal information is lost.
	if mpUnreachHasNLRI(mpUnreach) {
		if err := splitAll(mpUnreach, false, splitMPUnreach, func(fit []byte) []byte {
			return buildUpdatePayload(nil, baseAttrs, fit, nil, nil)
		}, "MP_UNREACH"); err != nil {
			return nil, err
		}
	}
	if err := splitAll(mpReach, true, splitMPReach, func(fit []byte) []byte {
		return buildUpdatePayload(nil, baseAttrs, nil, fit, nil)
	}, "MP_REACH"); err != nil {
		return nil, err
	}
	if err := splitAll(ipv4A, true, splitIPv4NLRIs, func(fit []byte) []byte {
		return buildUpdatePayload(nil, baseAttrs, nil, nil, fit)
	}, "IPv4 announces"); err != nil {
		return nil, err
	}

	return results, nil
}

// mpUnreachHasNLRI reports whether an MP_UNREACH_NLRI attribute carries at least one
// withdrawn prefix. The value is AFI(2)+SAFI(1)+NLRI (RFC 4760 Section 4), so a value of
// exactly 3 bytes withdraws nothing and is an RFC 4724 End-of-RIB marker. Returns false for
// a nil/absent attribute.
func mpUnreachHasNLRI(attr []byte) bool {
	if len(attr) == 0 {
		return false
	}
	headerLen := 3
	if attr[0]&0x10 != 0 { // Extended length flag
		headerLen = 4
	}
	// AFI(2)+SAFI(1) = 3 value bytes with no NLRI following.
	return len(attr) > headerLen+3
}

// deduplicateSameUpdateWithdrawals removes any withdrawn NLRI that the same
// UPDATE also announces, across both legacy IPv4 unicast and MP families
// (RFC 4271 Section 4.3). Distinct withdrawn prefixes remain intact; if every
// withdrawn prefix of an MP_UNREACH is removed, mpUnreach becomes nil so the
// splitter never emits an empty MP_UNREACH that would forge an End-of-RIB.
func deduplicateSameUpdateWithdrawals(
	ipv4W, mpUnreach, mpReach, ipv4A []byte, srcCtx *bgpctx.EncodingContext,
) ([]byte, []byte) {
	rFam, rNLRI, rOK := parseMPReachSections(mpReach)
	uFlags, uFam, uAfiSafi, uNLRI, uOK := parseMPUnreachSections(mpUnreach)

	if len(ipv4W) > 0 {
		v4AddPath := srcCtx.AddPathFor(family.IPv4Unicast)
		if len(ipv4A) > 0 {
			ipv4W = dedupWithdrawnAgainstAnnounced(family.IPv4Unicast, ipv4W, ipv4A, v4AddPath)
		}
		if len(ipv4W) > 0 && rOK && rFam == family.IPv4Unicast {
			ipv4W = dedupWithdrawnAgainstAnnounced(family.IPv4Unicast, ipv4W, rNLRI, v4AddPath)
		}
	}

	if uOK {
		filtered := uNLRI
		uAddPath := srcCtx.AddPathFor(uFam)
		if rOK && uFam == rFam {
			filtered = dedupWithdrawnAgainstAnnounced(uFam, filtered, rNLRI, uAddPath)
		}
		if len(filtered) > 0 && uFam == family.IPv4Unicast && len(ipv4A) > 0 {
			filtered = dedupWithdrawnAgainstAnnounced(uFam, filtered, ipv4A, uAddPath)
		}
		switch {
		case len(filtered) == 0:
			mpUnreach = nil
		case len(filtered) != len(uNLRI):
			mpUnreach = buildMPAttribute(uFlags, attribute.AttrMPUnreachNLRI, uAfiSafi, filtered)
		}
	}

	return ipv4W, mpUnreach
}

// parseMPUnreachSections extracts header flags, family, AFI/SAFI bytes, and
// withdrawn NLRI bytes from a complete MP_UNREACH_NLRI attribute. Returns
// ok=false if the attribute is absent, truncated, or carries no withdrawn NLRI.
func parseMPUnreachSections(attr []byte) (flags byte, fam family.Family, afiSafi, nlris []byte, ok bool) {
	if len(attr) == 0 {
		return 0, family.Family{}, nil, nil, false
	}
	flags = attr[0]
	headerLen := 3
	if flags&0x10 != 0 {
		headerLen = 4
	}
	if len(attr) <= headerLen+3 {
		return 0, family.Family{}, nil, nil, false
	}
	afi := binary.BigEndian.Uint16(attr[headerLen : headerLen+2])
	safi := attr[headerLen+2]
	return flags, family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, attr[headerLen : headerLen+3], attr[headerLen+3:], true
}

// parseMPReachSections extracts family and announced NLRI bytes from a complete
// MP_REACH_NLRI attribute. Returns ok=false if absent, truncated, or empty.
func parseMPReachSections(attr []byte) (fam family.Family, nlris []byte, ok bool) {
	if len(attr) == 0 {
		return family.Family{}, nil, false
	}
	headerLen := 3
	if attr[0]&0x10 != 0 {
		headerLen = 4
	}
	if len(attr) < headerLen+4 {
		return family.Family{}, nil, false
	}
	afi := binary.BigEndian.Uint16(attr[headerLen : headerLen+2])
	safi := attr[headerLen+2]
	nhLen := int(attr[headerLen+3])
	nlriStart := headerLen + 4 + nhLen + 1
	if len(attr) <= nlriStart {
		return family.Family{}, nil, false
	}
	return family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, attr[nlriStart:], true
}

// dedupWithdrawnAgainstAnnounced drops any withdrawn NLRI whose canonical route
// identity (plus ADD-PATH path ID when addPath is true) appears in announced.
// Returns withdrawn unchanged when there is no overlap or if either section
// cannot be framed cleanly.
func dedupWithdrawnAgainstAnnounced(fam family.Family, withdrawn, announced []byte, addPath bool) []byte {
	if len(withdrawn) == 0 {
		return withdrawn
	}
	if len(announced) == 0 {
		return withdrawn
	}
	annSplit := nlrisplit.Get(fam)
	if annSplit == nil {
		return withdrawn
	}
	wdSplit := nlrisplit.GetWithdraw(fam)
	if wdSplit == nil {
		return withdrawn
	}
	keyFn := nlrisplit.GetPrefixKey(fam)

	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	announcedKeys := make(map[string]struct{})
	_, annErr := annSplit(announced, addPath, func(raw []byte) bool {
		announcedKeys[nlriIdentityKey(keyFn, raw, addPath, false, &scratch)] = struct{}{}
		return true
	})
	if annErr != nil {
		return withdrawn
	}
	if len(announcedKeys) == 0 {
		return withdrawn
	}

	var filtered []byte
	dropped := false
	keptEnd := 0
	_, wdErr := wdSplit(withdrawn, addPath, func(raw []byte) bool {
		if _, overlap := announcedKeys[nlriIdentityKey(keyFn, raw, addPath, true, &scratch)]; overlap {
			if !dropped {
				filtered = make([]byte, 0, len(withdrawn))
				filtered = append(filtered, withdrawn[:keptEnd]...)
				dropped = true
			}
			return true
		}
		if dropped {
			filtered = append(filtered, raw...)
		} else {
			keptEnd += len(raw)
		}
		return true
	})
	if wdErr != nil {
		return withdrawn
	}
	if !dropped {
		return withdrawn
	}
	return filtered
}

// nlriIdentityKey returns the canonical route identity key for one framed NLRI,
// prefixed with its 4-octet ADD-PATH identifier when addPath is enabled.
func nlriIdentityKey(
	keyFn nlrisplit.PrefixKeyFunc, raw []byte, addPath, withdraw bool,
	scratch *[nlrisplit.PrefixKeyScratchSize]byte,
) string {
	if addPath && len(raw) >= 4 {
		key, err := keyFn(raw[4:], scratch[:], withdraw)
		if err != nil {
			return string(raw)
		}
		if len(key) <= nlrisplit.PrefixKeyScratchSize {
			var combined [4 + nlrisplit.PrefixKeyScratchSize]byte
			copy(combined[:4], raw[:4])
			copy(combined[4:], key)
			return string(combined[:4+len(key)])
		}
		combined := make([]byte, 4+len(key))
		copy(combined[:4], raw[:4])
		copy(combined[4:], key)
		return string(combined)
	}
	key, err := keyFn(raw, scratch[:], withdraw)
	if err != nil {
		return string(raw)
	}
	return string(key)
}

// splitMPReach splits MP_REACH_NLRI to fit within maxBytes.
// Returns complete attributes with headers. NextHop preserved in each split.
// Uses srcCtx to determine ADD-PATH state for the attribute's AFI/SAFI.
func splitMPReach(attr []byte, maxBytes int, srcCtx *bgpctx.EncodingContext) (fitting, remaining []byte, err error) {
	if maxBytes <= 0 {
		return nil, nil, fmt.Errorf("invalid maxBytes: %d", maxBytes)
	}

	if len(attr) <= maxBytes {
		return attr, nil, nil
	}

	// Parse MP_REACH structure
	// Header: flags(1) + type(1) + len(1-2)
	flags := attr[0]
	headerLen := 3
	if flags&0x10 != 0 {
		headerLen = 4
	}

	// AFI(2) + SAFI(1) + NH_Len(1) + NextHop(var) + Reserved(1) + NLRIs
	if len(attr) < headerLen+4 {
		return nil, nil, fmt.Errorf("mp_reach: %w", ErrUpdateMalformed)
	}

	afi := binary.BigEndian.Uint16(attr[headerLen : headerLen+2])
	safi := attr[headerLen+2]
	nhLen := int(attr[headerLen+3])
	nlriStart := headerLen + 4 + nhLen + 1 // +1 for reserved byte

	if len(attr) < nlriStart {
		return nil, nil, fmt.Errorf("mp_reach nexthop: %w", ErrUpdateTruncated)
	}

	// Fixed part: AFI/SAFI + NH (must be in every split)
	fixedPart := attr[headerLen:nlriStart]
	nlris := attr[nlriStart:]

	// Available space for NLRIs
	availableForNLRI := maxBytes - len(fixedPart) - headerLen
	if availableForNLRI <= 0 {
		return nil, nil, fmt.Errorf("MP_REACH fixed part (%d) exceeds max (%d)", len(fixedPart)+headerLen, maxBytes)
	}

	// Get ADD-PATH state for this specific AFI/SAFI
	addPath := srcCtx.AddPathFor(family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)})

	fitNLRI, restNLRI, err := message.SplitMPNLRI(nlris, family.AFI(afi), family.SAFI(safi), addPath, availableForNLRI)
	if err != nil {
		return nil, nil, err
	}

	// Build fitting attribute
	fitting = buildMPAttribute(flags, attribute.AttrMPReachNLRI, fixedPart, fitNLRI)

	// Build remaining if any
	if len(restNLRI) > 0 {
		remaining = buildMPAttribute(flags, attribute.AttrMPReachNLRI, fixedPart, restNLRI)
	}

	return fitting, remaining, nil
}

// splitMPUnreach splits MP_UNREACH_NLRI to fit within maxBytes.
// Uses srcCtx to determine ADD-PATH state for the attribute's AFI/SAFI.
func splitMPUnreach(attr []byte, maxBytes int, srcCtx *bgpctx.EncodingContext) (fitting, remaining []byte, err error) {
	if maxBytes <= 0 {
		return nil, nil, fmt.Errorf("invalid maxBytes: %d", maxBytes)
	}

	if len(attr) <= maxBytes {
		return attr, nil, nil
	}

	// Parse MP_UNREACH structure
	// Header: flags(1) + type(1) + len(1-2)
	flags := attr[0]
	headerLen := 3
	if flags&0x10 != 0 {
		headerLen = 4
	}

	// AFI(2) + SAFI(1) + NLRIs
	if len(attr) < headerLen+3 {
		return nil, nil, fmt.Errorf("mp_unreach: %w", ErrUpdateMalformed)
	}

	afi := binary.BigEndian.Uint16(attr[headerLen : headerLen+2])
	safi := attr[headerLen+2]
	nlriStart := headerLen + 3

	fixedPart := attr[headerLen:nlriStart]
	nlris := attr[nlriStart:]

	availableForNLRI := maxBytes - len(fixedPart) - headerLen
	if availableForNLRI <= 0 {
		return nil, nil, fmt.Errorf("MP_UNREACH fixed part (%d) exceeds max (%d)", len(fixedPart)+headerLen, maxBytes)
	}

	// Get ADD-PATH state for this specific AFI/SAFI
	addPath := srcCtx.AddPathFor(family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)})

	fitNLRI, restNLRI, err := message.SplitMPNLRI(nlris, family.AFI(afi), family.SAFI(safi), addPath, availableForNLRI)
	if err != nil {
		return nil, nil, err
	}

	fitting = buildMPAttribute(flags, attribute.AttrMPUnreachNLRI, fixedPart, fitNLRI)

	if len(restNLRI) > 0 {
		remaining = buildMPAttribute(flags, attribute.AttrMPUnreachNLRI, fixedPart, restNLRI)
	}

	return fitting, remaining, nil
}

// buildMPAttribute constructs MP_REACH or MP_UNREACH with correct length/flags.
func buildMPAttribute(origFlags byte, typeCode attribute.AttributeCode, afiSafiNH, nlris []byte) []byte {
	valueLen := len(afiSafiNH) + len(nlris)

	// Determine if extended length needed
	useExtended := valueLen > 255

	headerLen := 3
	if useExtended {
		headerLen = 4
	}

	buf := make([]byte, headerLen+valueLen)

	// Flags: preserve Optional/Transitive/Partial, set Extended if needed
	flags := origFlags & 0xE0 // Keep O/T/P bits
	if useExtended {
		flags |= 0x10
	}
	buf[0] = flags
	buf[1] = byte(typeCode)

	if useExtended {
		binary.BigEndian.PutUint16(buf[2:4], uint16(valueLen)) //nolint:gosec // G115: valueLen bounded by BGP max attr size
	} else {
		buf[2] = byte(valueLen)
	}

	copy(buf[headerLen:], afiSafiNH)
	copy(buf[headerLen+len(afiSafiNH):], nlris)

	return buf
}

// buildUpdatePayload builds UPDATE body with any combination of components.
// Includes baseAttrs only if announces present (MP_REACH or IPv4 NLRI).
//
// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if
// present) SHALL be encoded as the very first path attribute in an UPDATE
// message." The MP attributes therefore precede baseAttrs:
//
//	+--------------------------+----------------------------------------+
//	| Withdrawn Routes Len (2) | Withdrawn Routes (ipv4Withdraws)       |
//	| Path Attribute Len (2)   | MP_UNREACH | MP_REACH | baseAttrs      |
//	| NLRI (ipv4NLRI)          |                                        |
//	+--------------------------+----------------------------------------+
func buildUpdatePayload(ipv4Withdraws, baseAttrs, mpUnreach, mpReach, ipv4NLRI []byte) []byte {
	wLen := len(ipv4Withdraws)
	hasAnnounces := len(mpReach) > 0 || len(ipv4NLRI) > 0

	// Attrs: baseAttrs only if announces present
	var aLen int
	if hasAnnounces {
		aLen = len(baseAttrs) + len(mpUnreach) + len(mpReach)
	} else {
		aLen = len(mpUnreach)
	}

	buf := make([]byte, 2+wLen+2+aLen+len(ipv4NLRI))

	// Withdrawn routes
	binary.BigEndian.PutUint16(buf[0:], uint16(wLen)) //nolint:gosec // G115: wLen bounded by BGP max message size
	copy(buf[2:], ipv4Withdraws)

	// Attributes
	pos := 2 + wLen
	binary.BigEndian.PutUint16(buf[pos:], uint16(aLen)) //nolint:gosec // G115: aLen bounded by BGP max message size
	pos += 2

	// RFC 7606 Section 5.1: the MP attribute is the very first path attribute.
	copy(buf[pos:], mpUnreach)
	pos += len(mpUnreach)
	copy(buf[pos:], mpReach)
	pos += len(mpReach)
	if hasAnnounces {
		copy(buf[pos:], baseAttrs)
		pos += len(baseAttrs)
	}

	// NLRI
	copy(buf[pos:], ipv4NLRI)

	return buf
}
