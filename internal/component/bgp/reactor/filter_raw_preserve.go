// Design: docs/architecture/core-design.md -- what a raw answer keeps of the route it replaces
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, a community no edit may remove
// Related: filter_library.go -- evaluateLibraryChain, the one caller
// Related: forward_build.go -- buildModifiedPayload

package reactor

import (
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
)

// restorePreservedCommunities answers the body a chain leaves when a member
// replaced the whole UPDATE: override, with each standard community that input,
// the body the chain judged, carries and that no edit may remove
// (filterapi.IsPreservedCommunity) put back where override dropped it.
//
// It answers override itself, without a copy, when input carries no such
// community, when override kept every one, and when override announces no
// route: COMMUNITIES on a withdrawal would be an attribute of no route, and an
// End-of-RIB that carries one is no longer an End-of-RIB.
//
// mods MUST be empty, and the caller MUST NOT reset it or change input before
// this returns: the operations borrow input. A failed second result means the
// restore could not be written, and the caller MUST refuse the route.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the route is further advertised."
func (r *Reactor) restorePreservedCommunities(input, override []byte, mods *filterapi.ModAccumulator) ([]byte, modifyFailure) {
	if !filterapi.HasPreservedCommunities() {
		return override, modifyFailureNone
	}
	receivedAt, received, found := findCommunities(input)
	if !found {
		return override, modifyFailureNone
	}
	_, kept, keptFound := findCommunities(override)

	// judged holds each preserved value once, so a peer that repeats one value
	// through a whole COMMUNITIES costs one scan of the override, not one per
	// repeat. Plugins register the values, so it stays as short as their list.
	judged := make([][4]byte, 0, 4)
	for off := 0; off+4 <= len(received); off += 4 {
		community := [4]byte(received[off : off+4])
		if !filterapi.IsPreservedCommunity(community) {
			continue
		}
		if slices.Contains(judged, community) {
			continue
		}
		judged = append(judged, community)
		if holdsCommunity(kept, community) {
			continue
		}
		mods.Op(uint8(attribute.AttrCommunity), filterapi.AttrModAdd, received[off:off+4])
	}
	if mods.Len() == 0 {
		return override, modifyFailureNone
	}
	if !wireu.PayloadAdvertisesNLRI(override) {
		mods.Reset()
		return override, modifyFailureNone
	}

	restored, _, modFail := buildModifiedPayload(override, mods, r.attrModHandlers, nil, nil)
	if modFail.failed() {
		return nil, modFail
	}
	if restored == nil {
		// The builder found no route to attach the community to, although the
		// override announces one. Nil would read as "the chain changed nothing".
		return nil, modifyFailureMalformed
	}
	if keptFound {
		return restored, modifyFailureNone
	}
	// The override carried no COMMUNITIES, so the one just written is the
	// received attribute passed along, and it keeps the received Partial bit.
	//
	// RFC 4271 Section 5: "If a path with a recognized, transitive optional attribute
	// is accepted and passed along to other BGP peers and the Partial bit in the
	// Attribute Flags octet is set to 1 by some previous AS, it MUST NOT be set back
	// to 0 by the current AS."
	if restoredAt, _, written := findCommunities(restored); written {
		restored[restoredAt] |= input[receivedAt] & byte(attribute.FlagPartial)
	}
	return restored, modifyFailureNone
}

// findCommunities answers the COMMUNITIES attribute (code 8) of an UPDATE body:
// the index of its flags octet in body, and its value, borrowed from body. A
// body whose sections do not parse carries none. Allocation-free.
func findCommunities(body []byte) (flagsAt int, value []byte, found bool) {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return 0, nil, false
	}
	at, _, value, found := attribute.AttrFind(sections.Attrs(body), attribute.AttrCommunity)
	if !found {
		return 0, nil, false
	}
	// RFC 4271 Section 4.3: the attributes follow the withdrawn routes and the
	// two 2-octet length fields.
	return 2 + sections.WithdrawnLen() + 2 + at, value, true
}

// holdsCommunity reports whether value, a COMMUNITIES value, holds community. A
// trailing partial value names no community and is not read.
func holdsCommunity(value []byte, community [4]byte) bool {
	for off := 0; off+4 <= len(value); off += 4 {
		if [4]byte(value[off:off+4]) == community {
			return true
		}
	}
	return false
}
