// Design: docs/architecture/plugin/rib-storage-design.md — BGP stop-drain wire rewrite
// Overview: verdict.go — drain scope, provenance, destination class, and Judge
// RFC: standards/rfc/short/rfc8326.md — GRACEFUL_SHUTDOWN community (0xFFFF0000) and LOCAL_PREF 0
// RFC: standards/rfc/short/rfc4271.md — Section 9.2 duplicate suppression, Section 4.3 UPDATE layout
// RFC: standards/rfc/short/rfc7606.md — Section 5.1 leading MP_REACH_NLRI / MP_UNREACH_NLRI placement
package drainverdict

import (
	"encoding/binary"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
)

const (
	// attrLenMax16 is the maximum wire length of a 2-octet attribute length or
	// Total Path Attribute Length field (RFC 4271 Section 4.3).
	attrLenMax16 = 0xFFFF
	// attrLenMaxShort is the maximum attribute value length encoded with a
	// 1-octet length field (FlagExtLength clear).
	attrLenMaxShort = 255
	// createdLocalPrefWireLen is 3-octet header (flags + code 5 + len 4) + 4-octet value.
	createdLocalPrefWireLen = 7
	// createdCommWireLen is 3-octet header (flags + code 8 + len 4) + 4-octet value.
	createdCommWireLen = 7
	// communityOctets is the wire size of one RFC 1997 standard community value.
	communityOctets = 4
)

// attrInspection holds the result of one allocation-free walk over a raw path
// attribute section.
type attrInspection struct {
	hasLocalPref    bool
	localPrefIsZero bool
	hasComm         bool
	commHasGShut    bool
	commExtLen      bool
	commValLen      int
}

// inspectAttrs validates attribute framing in attrs and records the LOCAL_PREF
// and COMMUNITIES facts needed by Growth, EvalChange, and RewriteAttrs.
// Returns false on truncated or malformed attribute framing, a LOCAL_PREF
// whose length is not 4, or a COMMUNITIES whose length is not a multiple of 4.
func inspectAttrs(attrs []byte) (attrInspection, bool) {
	var info attrInspection
	it := attribute.NewAttrIterator(attrs)
	for {
		code, flags, value, ok := it.Next()
		if !ok {
			break
		}
		if code == attribute.AttrLocalPref {
			if len(value) != 4 {
				return attrInspection{}, false
			}
			info.hasLocalPref = true
			info.localPrefIsZero = binary.BigEndian.Uint32(value) == 0
		}
		if code == attribute.AttrCommunity {
			if len(value)%communityOctets != 0 {
				return attrInspection{}, false
			}
			info.hasComm = true
			info.commExtLen = flags&attribute.FlagExtLength != 0
			info.commValLen = len(value)
			info.commHasGShut = communitiesContain(value, attribute.CommunityGracefulShutdown)
		}
	}
	if it.Remaining() != 0 {
		return attrInspection{}, false
	}
	return info, true
}

// communitiesContain reports whether value holds target at any 4-octet slot.
func communitiesContain(value []byte, target attribute.Community) bool {
	// Bounded by len(value): steps by 4 octets.
	for i := 0; i+communityOctets <= len(value); i += communityOctets {
		if attribute.Community(binary.BigEndian.Uint32(value[i:])) == target {
			return true
		}
	}
	return false
}

// changeFromInspection computes the Change that action would produce on attrs
// described by info.
func changeFromInspection(info attrInspection, action Action) Change {
	var ch Change
	if action.AddsTag() {
		if !info.hasComm || !info.commHasGShut {
			ch.TagAdded = true
		}
	}
	if action.SetsLocalPref0() {
		if !info.hasLocalPref || !info.localPrefIsZero {
			ch.LocalPrefReplaced = true
		}
	}
	return ch
}

// growthFromInspection returns the exact wire byte growth that RewriteAttrs
// will add to attrs described by info for action. Returns (0, false) if adding
// a community would overflow the 16-bit attribute length field.
func growthFromInspection(info attrInspection, action Action) (int, bool) {
	growth := 0
	if action.AddsTag() {
		if !info.hasComm {
			growth += createdCommWireLen
		} else if !info.commHasGShut {
			newLen := info.commValLen + communityOctets
			if newLen > attrLenMax16 {
				return 0, false
			}
			growth += communityOctets
			if !info.commExtLen && newLen > attrLenMaxShort {
				growth++
			}
		}
	}
	if action.SetsLocalPref0() {
		if !info.hasLocalPref {
			growth += createdLocalPrefWireLen
		}
	}
	return growth, true
}

// HasReachableNLRI reports whether UPDATE body src carries at least one
// announced NLRI (in the IPv4 NLRI field or in a non-empty MP_REACH_NLRI
// attribute). A withdrawal-only or End-of-RIB body returns (false, true); a
// malformed body returns (false, false).
func HasReachableNLRI(src []byte) (reachable, ok bool) {
	sections, err := wire.ParseUpdateSections(src)
	if err != nil {
		return false, false
	}
	if sections.NLRILen(src) > 0 {
		return true, true
	}
	attrs := sections.Attrs(src)
	if len(attrs) == 0 {
		return false, true
	}
	_, _, mpReach, found := attribute.AttrFind(attrs, attribute.AttrMPReachNLRI)
	// refuse-by-default: guards Rewrite -- withdrawal-only UPDATE without MP_REACH_NLRI validly carries no reachable NLRI
	if !found {
		return false, true
	}
	// RFC 4760 Section 3: AFI(2) + SAFI(1) + NextHopLen(1) + NextHop(nhLen) + Reserved(1) + NLRI.
	if len(mpReach) < 5 {
		return false, false
	}
	nhLen := int(mpReach[3])
	nlriStart := 4 + nhLen + 1
	if nlriStart > len(mpReach) {
		return false, false
	}
	return nlriStart < len(mpReach), true
}

// Growth returns the exact byte growth g that Rewrite(dst, srcBody, action)
// adds to undrained UPDATE body srcBody:
//   - 0 for ActionUntouched, for a tag when 65535:0 is already present, and for
//     LOCAL_PREF when already present (replaced in place);
//   - 4 for adding 65535:0 to an existing COMMUNITIES that stays short or is
//     already extended-length;
//   - 5 when adding 65535:0 pushes COMMUNITIES across 255 octets to extended-length;
//   - 7 for creating COMMUNITIES (3-octet header + 4-octet value);
//   - 7 for creating LOCAL_PREF (3-octet header + 4-octet value).
//
// The maximum possible growth is 14 octets. Returns (0, false) if srcBody is
// malformed or the resulting attribute block would exceed 65535 octets.
func Growth(srcBody []byte, action Action) (int, bool) {
	sections, err := wire.ParseUpdateSections(srcBody)
	if err != nil {
		return 0, false
	}
	if action == ActionUntouched {
		return 0, true
	}
	attrs := sections.Attrs(srcBody)
	info, ok := inspectAttrs(attrs)
	if !ok {
		return 0, false
	}
	growth, ok := growthFromInspection(info, action)
	if !ok {
		return 0, false
	}
	if len(attrs)+growth > attrLenMax16 {
		return 0, false
	}
	return growth, true
}

// EvalChange reports what Rewrite(dst, srcBody, action) would change in
// undrained UPDATE body srcBody without writing or allocating. Returns
// (Change{}, false) if srcBody is malformed.
func EvalChange(srcBody []byte, action Action) (Change, bool) {
	sections, err := wire.ParseUpdateSections(srcBody)
	if err != nil {
		return Change{}, false
	}
	if action == ActionUntouched {
		return Change{}, true
	}
	info, ok := inspectAttrs(sections.Attrs(srcBody))
	if !ok {
		return Change{}, false
	}
	return changeFromInspection(info, action), true
}

// WithholdReplay reports whether a drain-marked replay ("replay": "drain") of
// undrained UPDATE body srcBody should be withheld because f's change under
// scope equals its change under scope.Replaced.
//
// When scope.EqualsReplaced() is true (initial epoch 0 before any scope
// change), the replay is demoted to a refresh and never withheld (false, true).
//
// RFC 4271 Section 9.2: "A BGP speaker SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out if it would produce an UPDATE message containing the same BGP route as was previously advertised."
func WithholdReplay(srcBody []byte, provenance Provenance, destClass DestClass, suppressStdComm bool, scope Scope) (withhold, ok bool) {
	if scope.EqualsReplaced() {
		return false, true
	}
	currentAction := Judge(provenance, destClass, suppressStdComm, scope)
	replacedAction := Judge(provenance, destClass, suppressStdComm, scope.ReplacedScope())
	currentChange, ok := EvalChange(srcBody, currentAction)
	if !ok {
		return false, false
	}
	replacedChange, ok := EvalChange(srcBody, replacedAction)
	if !ok {
		return false, false
	}
	return currentChange == replacedChange, true
}

// Rewrite applies action to undrained UPDATE body src (without the 19-octet
// BGP message header) and writes the resulting UPDATE body into dst.
//
// The caller MUST provide at least len(src)+g writable bytes in dst, where g
// is returned by Growth(src, action). src and dst MUST NOT alias. Returns
// (writtenLen, change, ok); ok is false when src is malformed or dst is too
// small.
func Rewrite(dst, src []byte, action Action) (written int, change Change, ok bool) {
	sections, err := wire.ParseUpdateSections(src)
	if err != nil {
		return 0, Change{}, false
	}
	if action == ActionUntouched {
		if len(dst) < len(src) {
			return 0, Change{}, false
		}
		return copy(dst, src), Change{}, true
	}

	attrs := sections.Attrs(src)
	attrStart := 4 + sections.WithdrawnLen()
	nlri := sections.NLRI(src)

	info, ok := inspectAttrs(attrs)
	if !ok {
		return 0, Change{}, false
	}
	growth, ok := growthFromInspection(info, action)
	if !ok {
		return 0, Change{}, false
	}
	newAttrLen := len(attrs) + growth
	if newAttrLen > attrLenMax16 {
		return 0, Change{}, false
	}
	totalLen := len(src) + growth
	if len(dst) < totalLen {
		return 0, Change{}, false
	}

	copy(dst, src[:attrStart])
	attrWritten, ch, ok := rewriteAttrsInspected(dst[attrStart:], attrs, action, info)
	if !ok {
		return 0, Change{}, false
	}
	binary.BigEndian.PutUint16(dst[attrStart-2:attrStart], uint16(attrWritten)) //nolint:gosec // newAttrLen <= attrLenMax16 verified above
	written = attrStart + attrWritten
	written += copy(dst[written:], nlri)
	return written, ch, true
}

// RewriteAttrs applies action to raw path attribute bytes attrs and writes the
// resulting attribute block into dst. The caller MUST provide enough writable
// bytes in dst; dst and attrs MUST NOT alias.
func RewriteAttrs(dst, attrs []byte, action Action) (written int, change Change, ok bool) {
	if action == ActionUntouched {
		if len(dst) < len(attrs) {
			return 0, Change{}, false
		}
		return copy(dst, attrs), Change{}, true
	}
	info, ok := inspectAttrs(attrs)
	if !ok {
		return 0, Change{}, false
	}
	growth, ok := growthFromInspection(info, action)
	if !ok {
		return 0, Change{}, false
	}
	if len(attrs)+growth > attrLenMax16 {
		return 0, Change{}, false
	}
	if len(dst) < len(attrs)+growth {
		return 0, Change{}, false
	}
	return rewriteAttrsInspected(dst, attrs, action, info)
}

// rewriteAttrsInspected rewrites attrs into dst using pre-validated info.
// Caller MUST verify dst holds at least len(attrs)+growth bytes.
func rewriteAttrsInspected(dst, attrs []byte, action Action, info attrInspection) (int, Change, bool) {
	wantTag := action.AddsTag()
	wantLocalPref := action.SetsLocalPref0()
	needCreateLP := wantLocalPref && !info.hasLocalPref
	needCreateComm := wantTag && !info.hasComm

	var ch Change
	written := 0
	off := 0
	seenNonMP := false
	it := attribute.NewAttrIterator(attrs)
	// Bounded by len(attrs): every iteration advances off by one complete attribute.
	for {
		code, flags, value, ok := it.Next()
		if !ok {
			break
		}
		header := 3
		if flags&attribute.FlagExtLength != 0 {
			header = 4
		}
		n := header + len(value)

		// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if present) SHALL be encoded as the very first path attribute in an UPDATE message."
		// Keep leading MP attributes at the front when inserting missing LOCAL_PREF or COMMUNITIES in type-code order.
		isMP := code == attribute.AttrMPReachNLRI || code == attribute.AttrMPUnreachNLRI
		if !isMP {
			seenNonMP = true
		}
		if seenNonMP {
			if needCreateLP && code > attribute.AttrLocalPref {
				written += writeCreatedLocalPref0(dst[written:])
				needCreateLP = false
				ch.LocalPrefReplaced = true
			}
			if needCreateComm && code > attribute.AttrCommunity {
				written += writeCreatedGracefulShutdownComm(dst[written:])
				needCreateComm = false
				ch.TagAdded = true
			}
		}

		switch {
		case code == attribute.AttrLocalPref && wantLocalPref:
			// Copy existing header flags/encoding; replace value with 0 in place.
			written += copy(dst[written:], attrs[off:off+header])
			dst[written] = 0
			dst[written+1] = 0
			dst[written+2] = 0
			dst[written+3] = 0
			written += 4
			if !info.localPrefIsZero {
				ch.LocalPrefReplaced = true
			}

		case code == attribute.AttrCommunity && wantTag && !info.commHasGShut:
			newValLen := len(value) + communityOctets
			outFlags := flags
			if newValLen > attrLenMaxShort {
				outFlags |= attribute.FlagExtLength
			}
			dst[written] = byte(outFlags)
			dst[written+1] = byte(attribute.AttrCommunity)
			if outFlags&attribute.FlagExtLength == 0 {
				dst[written+2] = byte(newValLen)
				written += 3
			} else {
				binary.BigEndian.PutUint16(dst[written+2:], uint16(newValLen)) //nolint:gosec // newValLen <= attrLenMax16 verified by caller
				written += 4
			}
			written += copy(dst[written:], value)
			binary.BigEndian.PutUint32(dst[written:], uint32(attribute.CommunityGracefulShutdown))
			written += communityOctets
			ch.TagAdded = true

		default:
			written += copy(dst[written:], attrs[off:off+n])
		}
		off += n
	}

	if needCreateLP {
		written += writeCreatedLocalPref0(dst[written:])
		ch.LocalPrefReplaced = true
	}
	if needCreateComm {
		written += writeCreatedGracefulShutdownComm(dst[written:])
		ch.TagAdded = true
	}
	return written, ch, true
}

// writeCreatedLocalPref0 writes a new LOCAL_PREF (code 5) attribute with value 0.
func writeCreatedLocalPref0(dst []byte) int {
	dst[0] = byte(attribute.FlagTransitive)
	dst[1] = byte(attribute.AttrLocalPref)
	dst[2] = 4
	dst[3] = 0
	dst[4] = 0
	dst[5] = 0
	dst[6] = 0
	return createdLocalPrefWireLen
}

// writeCreatedGracefulShutdownComm writes a new COMMUNITIES (code 8) attribute
// carrying GRACEFUL_SHUTDOWN (0xFFFF0000).
func writeCreatedGracefulShutdownComm(dst []byte) int {
	dst[0] = byte(attribute.FlagOptional | attribute.FlagTransitive)
	dst[1] = byte(attribute.AttrCommunity)
	dst[2] = communityOctets
	binary.BigEndian.PutUint32(dst[3:], uint32(attribute.CommunityGracefulShutdown))
	return createdCommWireLen
}
