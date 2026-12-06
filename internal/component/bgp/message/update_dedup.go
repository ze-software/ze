// Design: docs/architecture/wire/messages.md -- RFC 4271 Section 4.3 combined withdraw+announce deduplication.
// RFC: standards/rfc/short/rfc4271.md -- Section 4.3 UPDATE Message Handling (same-prefix withdraw+announce).
// Related: update_split.go -- Splitter.SplitCompliant uses DedupWithdrawnAgainstAnnounced.
// Related: ../wireu/split.go -- buildCombinedUpdates uses DeduplicateSameUpdateWithdrawals.

package message

import (
	"encoding/binary"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// DeduplicateSameUpdateWithdrawals removes any withdrawn NLRI that the same
// UPDATE also announces, across both legacy IPv4 unicast and MP families
// (RFC 4271 Section 4.3). Distinct withdrawn prefixes remain intact; if every
// withdrawn prefix of an MP_UNREACH is removed, mpUnreach becomes nil so the
// splitter never emits an empty MP_UNREACH that would forge an End-of-RIB.
func DeduplicateSameUpdateWithdrawals(
	ipv4W, mpUnreach, mpReach, ipv4A []byte, addPathFor func(family.Family) bool,
) ([]byte, []byte) {
	rFam, rNLRI, rOK := parseMPReachSections(mpReach)
	uFlags, uFam, uAfiSafi, uNLRI, uOK := parseMPUnreachSections(mpUnreach)

	if len(ipv4W) > 0 {
		v4AddPath := addPathFor != nil && addPathFor(family.IPv4Unicast)
		if len(ipv4A) > 0 {
			ipv4W = DedupWithdrawnAgainstAnnounced(family.IPv4Unicast, ipv4W, ipv4A, v4AddPath)
		}
		if len(ipv4W) > 0 && rOK && rFam == family.IPv4Unicast {
			ipv4W = DedupWithdrawnAgainstAnnounced(family.IPv4Unicast, ipv4W, rNLRI, v4AddPath)
		}
	}

	if uOK {
		filtered := uNLRI
		uAddPath := addPathFor != nil && addPathFor(uFam)
		if rOK && uFam == rFam {
			filtered = DedupWithdrawnAgainstAnnounced(uFam, filtered, rNLRI, uAddPath)
		}
		if len(filtered) > 0 && uFam == family.IPv4Unicast && len(ipv4A) > 0 {
			filtered = DedupWithdrawnAgainstAnnounced(uFam, filtered, ipv4A, uAddPath)
		}
		switch {
		case len(filtered) == 0:
			mpUnreach = nil
		case len(filtered) != len(uNLRI):
			mpUnreach = buildMPAttrRaw(uFlags, attribute.AttrMPUnreachNLRI, uAfiSafi, filtered)
		}
	}

	return ipv4W, mpUnreach
}

// DedupWithdrawnAgainstAnnounced drops any withdrawn NLRI whose canonical route
// identity (plus ADD-PATH path ID when addPath is true) appears in announced.
// Returns withdrawn unchanged when there is no overlap or if either section
// cannot be framed cleanly.
func DedupWithdrawnAgainstAnnounced(fam family.Family, withdrawn, announced []byte, addPath bool) []byte {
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

func buildMPAttrRaw(flags byte, code attribute.AttributeCode, prefix, nlri []byte) []byte {
	valLen := len(prefix) + len(nlri)
	if valLen > 255 {
		flags |= byte(attribute.FlagExtLength)
		out := make([]byte, 4+valLen)
		out[0] = flags
		out[1] = byte(code)
		binary.BigEndian.PutUint16(out[2:4], uint16(valLen))
		copy(out[4:], prefix)
		copy(out[4+len(prefix):], nlri)
		return out
	}
	flags &^= byte(attribute.FlagExtLength)
	out := make([]byte, 3+valLen)
	out[0] = flags
	out[1] = byte(code)
	out[2] = byte(valLen)
	copy(out[3:], prefix)
	copy(out[3+len(prefix):], nlri)
	return out
}
