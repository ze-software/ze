// Design: docs/architecture/route-selection.md -- received multicast prefix
// RFC: standards/rfc/short/rfc4271.md -- Section 6.3 NLRI semantic check
// Related: session_next_hop.go -- nextHopLog, the peer's log windows, and the sibling Section 6.3 check
// Related: session_validation_nlritype.go -- rewriteMPNLRISections, the shared MP attribute rewrite
// Related: session_paths_limit_recv.go -- the receive ceiling, which removes single NLRIs the same way
package reactor

import (
	"encoding/binary"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// ignoreMulticastPrefixes takes every multicast prefix out of the unicast routes
// an UPDATE announces. It answers the UPDATE to deliver, and false when none is
// left to deliver.
//
// RFC 4271 Section 6.3: "If a prefix in the NLRI field is semantically incorrect (e.g., an unexpected multicast IP address), an error SHOULD be logged locally, and the prefix SHOULD be ignored."
//
// That sentence covers the NLRI field. Ze judges IPv4 and IPv6 unicast in
// MP_REACH_NLRI by the same rule, so the field that carries a route does not
// decide whether Ze accepts it. Withdrawals are not judged. Ze never held an
// ignored prefix, so none is withdrawn in its place.
//
// An UPDATE with no such prefix is answered as it arrived, with no copy and no
// allocation. The rewrite is one fresh body in the same ContextID, because the
// bytes keep their encoding. When no prefix is left in any field the UPDATE is
// consumed: an empty MP_UNREACH_NLRI beside the removed routes would otherwise
// read as an End-of-RIB marker the peer did not send.
func (s *Session) ignoreMulticastPrefixes(update *wireu.WireUpdate) (*wireu.WireUpdate, bool) {
	body := update.Payload()
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return update, true // RFC 7606 enforcement ruled on the framing before this.
	}

	legacy := sections.NLRI(body)
	legacyAddPath := len(legacy) != 0 && s.mpAddPathReceive(family.IPv4Unicast)
	legacyFirst, legacyCount := findMulticastPrefixes(legacy, family.IPv4Unicast, legacyAddPath)

	reach, reachFamily := unicastReachNLRI(update)
	reachAddPath := len(reach) != 0 && s.mpAddPathReceive(reachFamily)
	reachFirst, reachCount := findMulticastPrefixes(reach, reachFamily, reachAddPath)

	if legacyCount+reachCount == 0 {
		return update, true
	}
	switch {
	case legacyCount == 0:
		s.logIgnoredPrefix(reachFirst, reachFamily, reachCount)
	case reachFamily == family.IPv4Unicast:
		s.logIgnoredPrefix(legacyFirst, family.IPv4Unicast, legacyCount+reachCount)
	default: // The two fields hold different families, and the record names one.
		s.logIgnoredPrefix(legacyFirst, family.IPv4Unicast, legacyCount)
	}
	if s.doctorPeer != nil {
		s.doctorPeer.recordRefusal(receivedMulticastPrefix, legacyCount+reachCount, refusalDetail{})
	}

	withdrawn := sections.Withdrawn(body)
	attrs := sections.Attrs(body)
	if legacyCount != 0 {
		legacy = withoutMulticastPrefixes(legacy, family.IPv4Unicast, legacyAddPath)
	}
	if reachCount != 0 {
		attrs = rewriteMPNLRISections(attrs, []mpNLRIEdit{{
			code: uint8(attribute.AttrMPReachNLRI),
			nlri: withoutMulticastPrefixes(reach, reachFamily, reachAddPath),
		}})
	}
	if len(withdrawn) == 0 && len(legacy) == 0 && !carriesMPNLRI(attrs) {
		return nil, false
	}

	kept := make([]byte, 0, len(body))
	kept = append(kept, body[:2+len(withdrawn)]...)
	kept = binary.BigEndian.AppendUint16(kept, uint16(len(attrs)))
	kept = append(kept, attrs...)
	kept = append(kept, legacy...)
	rewritten := wireu.NewWireUpdate(kept, update.SourceCtxID())
	rewritten.SetSourceID(update.SourceID())
	return rewritten, true
}

// unicastReachNLRI returns the NLRI of an UPDATE's MP_REACH_NLRI and its family
// when that family is IPv4 or IPv6 unicast, and no NLRI otherwise. The NLRI is a
// view into the UPDATE.
func unicastReachNLRI(update *wireu.WireUpdate) ([]byte, family.Family) {
	reach, err := update.MPReach()
	if err != nil {
		return nil, family.Family{} // RFC 7606 enforcement ruled on it before this.
	}
	if reach == nil {
		return nil, family.Family{}
	}
	fam := reach.Family()
	if fam != family.IPv4Unicast && fam != family.IPv6Unicast {
		return nil, family.Family{}
	}
	start, ok := message.MPNLRIStart(uint8(attribute.AttrMPReachNLRI), reach)
	if !ok {
		return nil, family.Family{}
	}
	return reach[start:], fam
}

// isMulticastPrefix reports whether every address of a unicast NLRI is multicast.
// entry is the length octet and the prefix octets, without a Path Identifier.
//
// RFC 4291 Section 2.7 gives IPv6 multicast ff00::/8. IPv4 multicast is
// 224.0.0.0/4. A shorter prefix also covers unicast addresses, so it is not one.
// The default route has no prefix octet to read.
func isMulticastPrefix(entry []byte, fam family.Family) bool {
	if len(entry) < 2 {
		return false
	}
	if fam.AFI == family.AFIIPv6 {
		return entry[0] >= 8 && entry[1] == 0xff
	}
	return entry[0] >= 4 && entry[1]&0xf0 == 0xe0
}

// findMulticastPrefixes counts the multicast prefixes of one NLRI section and
// returns the first, a view into it. It allocates nothing.
func findMulticastPrefixes(section []byte, fam family.Family, addPath bool) (first []byte, count int) {
	iter := nlri.NewNLRIIterator(section, addPath)
	for entry, _, ok := iter.Next(); ok; entry, _, ok = iter.Next() {
		if !isMulticastPrefix(entry, fam) {
			continue
		}
		if count == 0 {
			first = entry
		}
		count++
	}
	return first, count
}

// withoutMulticastPrefixes returns a copy of one NLRI section with each multicast
// prefix and its Path Identifier removed.
func withoutMulticastPrefixes(section []byte, fam family.Family, addPath bool) []byte {
	kept := make([]byte, 0, len(section))
	start := 0
	iter := nlri.NewNLRIIterator(section, addPath)
	for entry, _, ok := iter.Next(); ok; entry, _, ok = iter.Next() {
		end := iter.Offset()
		if !isMulticastPrefix(entry, fam) {
			kept = append(kept, section[start:end]...)
		}
		start = end
	}
	return append(kept, section[start:]...)
}

// carriesMPNLRI reports whether an MP attribute of the section names a route. An
// attribute with an empty NLRI field does not.
func carriesMPNLRI(attrs []byte) bool {
	iter := attribute.NewAttrIterator(attrs)
	for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
		if code != attribute.AttrMPReachNLRI && code != attribute.AttrMPUnreachNLRI {
			continue
		}
		if start, framed := message.MPNLRIStart(uint8(code), value); framed && len(value) > start {
			return true
		}
	}
	return false
}

// logIgnoredPrefix writes the operator's record of the prefixes ignored in one
// UPDATE. It logs at Warn because that is the default level, like its sibling for
// a semantically incorrect NEXT_HOP (logIgnoredNextHopRoute), and it shares that
// record's interval. The peer decides how often it sends such a prefix, so it gets
// one record in each interval, and "suppressed" counts the UPDATEs that wrote none.
//
// ignored counts the prefixes of fam only. When one UPDATE holds multicast prefixes
// of both unicast families, the record names IPv4, and the peer's refusal count
// (receivedMulticastPrefix) holds the prefixes of both. The code is the one for
// well-formed routes that Ze does not use, because such an UPDATE is not malformed.
func (s *Session) logIgnoredPrefix(first []byte, fam family.Family, ignored int) {
	emit, suppressed := s.nextHopLog.ignoredPrefix.allow(s.nowUnixNano(), nextHopLogInterval)
	if !emit {
		return
	}
	prefix, _ := nlri.WirePrefixToKey(first, fam)
	sessionLogger().Warn("prefix ignored: multicast address announced as a unicast route",
		"code", codeDoctorBGPReceivedRouteRefused, "fix", peerShowFix(s.settings.Address.String()),
		"peer", s.settings.Address,
		"family", fam.String(),
		"prefix", prefix.Masked(),
		"ignored", ignored,
		"suppressed", suppressed,
		"effect", "Ze does not store or relay the prefix, and keeps the other routes of the UPDATE",
		"next-step", "stop the peer from announcing 224.0.0.0/4 or ff00::/8 addresses as unicast routes")
}
