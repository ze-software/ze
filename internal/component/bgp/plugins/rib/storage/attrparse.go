// Design: docs/architecture/plugin/rib-storage-design.md — RIB storage internals
// RFC: standards/rfc/short/rfc4760.md — Section 3, MP_REACH_NLRI
// Related: bundle.go — the list that the attributes go into

package storage

import (
	"encoding/binary"
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// ParseAttributes parses raw attribute wire bytes into a RouteEntry. AS_PATH
// goes into the table of paths. Everything else goes into one attribute list,
// which holds the numbers itself and a reference to each other value. An
// attribute of a fixed size that has another size is no number, so it goes with
// the attributes that have no field of their own, as it was received.
//
// The attribute bytes are already canonical: every received UPDATE has its
// AS-path family reconciled to four-octet truth at ingest
// (attribute.ReconcileASPathFamily, reached from the session read path), and
// every other caller injects attributes it encoded itself. So AS_PATH and
// AGGREGATOR are stored as they arrive, and RFC 6793 Section 4.1 leaves no
// AS4_PATH or AS4_AGGREGATOR for this function to reconcile.
//
// RFC 4271 Section 5: "If a path with a recognized, transitive optional attribute
// is accepted and passed along to other BGP peers and the Partial bit in the
// Attribute Flags octet is set to 1 by some previous AS, it MUST NOT be set back
// to 0 by the current AS." Dedicated value tables therefore keep that received
// fact on the route; sharing values must not share another path's flags.
//
// An error that is an attrtable.ErrFull says that a table had no room. Nothing
// is stored after an error.
//
// Caller MUST call Release() on the returned RouteEntry when done.
func ParseAttributes(raw []byte) (RouteEntry, error) {
	var entry RouteEntry
	var list attributeList
	err := readAttributes(raw, &entry, &list)
	if err != nil {
		giveBackList(list)
		entry.Release()
		return RouteEntry{}, err
	}
	// Store takes over the references in list, also when it refuses it.
	entry.list, err = lists.Store(list)
	if err != nil {
		entry.Release()
		return RouteEntry{}, fmt.Errorf("store the attributes: %w", err)
	}
	return entry, nil
}

// readAttributes stores the values of raw and writes their references into entry
// and list. After an error, the caller gives back what both hold.
func readAttributes(raw []byte, entry *RouteEntry, list *attributeList) error {
	if len(raw) == 0 {
		return nil
	}
	var otherAttrs []byte
	var seen [256]bool

	iter := attribute.NewAttrIterator(raw)
	for typeCode, flags, value, ok := iter.Next(); ok; typeCode, flags, value, ok = iter.Next() {
		if seen[typeCode] {
			return fmt.Errorf("duplicate attribute %s", typeCode)
		}
		seen[typeCode] = true

		if list.takeNumber(typeCode, value) {
			continue
		}
		var err error
		var partial uint8
		// Attributes with a field of their own; every other one goes into otherAttrs.
		//exhaustive:ignore
		switch typeCode {
		case attribute.AttrASPath:
			err = entry.storePath(value)
		case attribute.AttrNextHop:
			list.nextHop, err = pool.NextHop.Store(value)
		case attribute.AttrAggregator:
			partial = partialAggregator
			list.aggregator, err = pool.Aggregator.Store(value)
		case attribute.AttrCommunity:
			partial = partialCommunity
			list.communities, err = pool.Communities.Store(value)
		case attribute.AttrLargeCommunity:
			partial = partialLargeCommunity
			list.largeCommunities, err = pool.LargeCommunities.Store(value)
		case attribute.AttrExtCommunity:
			partial = partialExtCommunity
			list.extCommunities, err = pool.ExtCommunities.Store(value)
		case attribute.AttrClusterList:
			list.clusterList, err = pool.ClusterList.Store(value)
		case attribute.AttrMPReachNLRI:
			otherAttrs = appendOtherAttr(otherAttrs, flags&^attribute.FlagExtLength, typeCode, withoutPrefixes(value))
		case attribute.AttrMPUnreachNLRI:
			// The prefixes that the same UPDATE withdraws say nothing of this route.
		default:
			otherAttrs = appendOtherAttr(otherAttrs, flags, typeCode, value)
		}
		if err != nil {
			return fmt.Errorf("store %s: %w", typeCode, err)
		}
		if flags&attribute.FlagPartial != 0 {
			entry.partial |= partial
		}
	}
	if iter.Remaining() != 0 {
		return fmt.Errorf("malformed attribute list at offset %d", iter.Offset())
	}
	if len(otherAttrs) == 0 {
		return nil
	}
	var err error
	list.otherAttrs, err = pool.OtherAttrs.Store(otherAttrs)
	if err != nil {
		return fmt.Errorf("store the other attributes: %w", err)
	}
	return nil
}

// takeNumber keeps an attribute that is a number, or only a presence, in the
// list itself. It answers false for any other attribute, and for one that does
// not have the size that RFC 4271 Section 4.3 or RFC 4456 Section 8 gives it.
func (l *attributeList) takeNumber(code attribute.AttributeCode, value []byte) bool {
	// Attributes of a fixed size that fits a field of the list.
	//exhaustive:ignore
	switch code {
	case attribute.AttrOrigin:
		if len(value) != 1 {
			return false
		}
		l.origin = value[0]
		l.present |= carriesOrigin
	case attribute.AttrMED:
		if len(value) != 4 {
			return false
		}
		l.med = binary.BigEndian.Uint32(value)
		l.present |= carriesMED
	case attribute.AttrLocalPref:
		if len(value) != 4 {
			return false
		}
		l.localPref = binary.BigEndian.Uint32(value)
		l.present |= carriesLocalPref
	case attribute.AttrOriginatorID:
		if len(value) != 4 {
			return false
		}
		l.originatorID = binary.BigEndian.Uint32(value)
		l.present |= carriesOriginatorID
	case attribute.AttrAtomicAggregate:
		if len(value) != 0 {
			return false
		}
		l.present |= carriesAtomicAggregate
	default:
		return false
	}
	return true
}

// storePath stores an AS_PATH, with what best path asks of it.
func (e *RouteEntry) storePath(value []byte) error {
	ref, err := paths.Store(value)
	if err != nil {
		return err
	}
	facts := JudgeASPath(value)
	e.path = ref
	e.firstAS = facts.FirstAS
	e.pathLength = uint8(min(facts.Length, pathLengthInTable)) //nolint:gosec // at most 255
	return nil
}

// withoutPrefixes is the part of an MP_REACH_NLRI value that says something of
// every route of its UPDATE. Without the prefixes, two UPDATEs for other prefixes
// share one stored value. A value too short for its own framing is kept whole.
//
//	+0 AFI (2)   +2 SAFI (1)   +3 length of the next hop (1)   +4 next hop
//	+4+length Reserved (1)     +5+length NLRI
//
// RFC 4760 Section 3.
func withoutPrefixes(value []byte) []byte {
	if len(value) < 4 {
		return value
	}
	end := 4 + int(value[3]) + 1
	if len(value) < end {
		return value
	}
	return value[:end]
}

// ParseRouteEntry parses raw attribute wire bytes once and returns a RouteEntry
// with its fingerprint and attribute length. Callers inserting multiple NLRIs
// from the same UPDATE should parse once and call FamilyRIB.InsertEntry per
// prefix instead of FamilyRIB.Insert (which re-parses per call).
//
// The returned RouteEntry owns one reference. Each InsertEntry call takes its
// own reference via AddRef. The caller MUST call Release on the returned entry
// after all inserts are done.
func ParseRouteEntry(attrBytes []byte) (RouteEntry, uint64, uint32, error) {
	fp := attrFingerprint(attrBytes)
	attrLen := uint32(len(attrBytes))
	entry, err := ParseAttributes(attrBytes)
	if err != nil {
		return RouteEntry{}, 0, 0, err
	}
	entry.AttrFingerprint = fp
	entry.AttrLen = attrLen
	return entry, fp, attrLen, nil
}

// appendOtherAttr appends an attribute in wire format for OtherAttrs storage.
// Format: [type_code(1)][flags(1)][length(2)][value(n)]
// The type_code prefix enables sorted reconstruction by attribute type.
func appendOtherAttr(dst []byte, flags attribute.AttributeFlags, code attribute.AttributeCode, value []byte) []byte {
	// Prefix with type code for sorting, store flags (preserve original including Partial bit),
	// and store length as 2 bytes (simplifies parsing).
	dst = append(dst, byte(code), byte(flags), byte(len(value)>>8), byte(len(value)))
	// Store value.
	return append(dst, value...)
}
