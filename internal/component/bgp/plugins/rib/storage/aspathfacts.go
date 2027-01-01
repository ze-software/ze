// Design: docs/architecture/route-selection.md — what best path asks of an AS_PATH
// Related: attributes.go — ASPathFacts, which answers for a stored route

package storage

import (
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// JudgeASPath answers what best path asks of an AS_PATH value with AS numbers of
// four octets.
func JudgeASPath(path []byte) attrtable.PathFacts {
	return attrtable.PathFacts{Length: asPathLength(path), FirstAS: firstASInPath(path)}
}

// asPathLength counts the number of ASes in an AS_PATH attribute value.
// RFC 4271 §9.1.2.2(a): AS_SET counts as 1 regardless of how many ASes it contains.
// Assumes 4-byte ASNs (ASN4 capability negotiated).
func asPathLength(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	length := 0
	offset := 0
	for offset+2 <= len(data) {
		segType := data[offset]
		count := int(data[offset+1])
		offset += 2
		if segType == 1 {
			// AS_SET: entire set counts as 1.
			length++
		} else {
			// AS_SEQUENCE (type 2) or other: each AS counts.
			length += count
		}
		offset += count * 4 // skip AS values (4 bytes each)
	}
	return length
}

// firstASInPath extracts the first AS number from an AS_PATH attribute value.
// Used for MED comparison: MED is only compared between routes from the same neighbor AS.
// Returns 0 if the path is empty or truncated, or begins with an AS_SET.
func firstASInPath(data []byte) uint32 {
	// Minimum: type(1) + count(1) + one 4-byte ASN = 6 bytes.
	if len(data) < 6 {
		return 0
	}
	// RFC 4271 Section 9.1.2.2 (c): "If the route is learned via IBGP, and the
	// other IBGP speaker ... (b) created the route by aggregation and the
	// AS_PATH attribute of the aggregate route is either empty or begins with
	// an AS_SET, it is the local AS." An AS_SET is unordered, so its first
	// member names no neighbor AS: answer 0, which neighborAS turns into the
	// local AS for an IBGP route and into "no neighbor AS" (no MED comparison)
	// for an EBGP one.
	if attribute.ASPathSegmentType(data[0]) == attribute.ASSet {
		return 0
	}
	count := data[1]
	if count == 0 {
		return 0
	}
	return uint32(data[2])<<24 | uint32(data[3])<<16 | uint32(data[4])<<8 | uint32(data[5])
}
