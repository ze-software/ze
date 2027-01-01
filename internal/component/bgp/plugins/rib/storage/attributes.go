// Design: docs/architecture/plugin/rib-storage-design.md — reading the attributes of a stored route
// Related: routeentry.go — the route that holds them
// Related: bundle.go — the list that holds them
// Related: attrparse.go — how they are stored

package storage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// storageLog is the logger of the attribute tables, under the name and the text
// that the package attrtable registers.
var storageLog = slogutil.LazyLoggerWithDesc("bgp.attributes", "BGP storage of received and sent route attributes")

// listUnread says that one unreadable attribute list is in the log. One is
// enough: the reader that met it is wrong for every route.
var listUnread atomic.Bool

// pathRooms holds the buffers of EachAttribute, so that a walk over a whole table
// makes none for each route. A longer AS path makes that one call allocate.
var pathRooms = sync.Pool{New: func() any { return new([ASPathRoom]byte) }}

// Attributes is what a stored route carries, apart from its AS path. Each
// number comes with its presence, because MED 0 is not "no MED". Each octet
// value is borrowed: it is good while the caller holds a reference to the route,
// the lock of the store the route is in, or a pool.Mark that began before the
// route was read. It MUST NOT be written. A caller asks Has first, because the
// value of an attribute that is absent is an error.
//
// When the attributes of the route cannot be read, each Has of an octet value
// answers true and the value is an error, so that no caller takes "cannot read"
// for "carries none". A number is then absent, because its method has no error.
type Attributes struct {
	stored attributeList
	unread bool
}

// errAttributesUnread answers for a value of a route whose attributes are gone.
var errAttributesUnread = errors.New("the attributes of the route cannot be read")

// octetsOf borrows one value of the route.
func octetsOf[K any](a Attributes, table *attrtable.Values[K], ref attrtable.ValueRef[K]) ([]byte, error) {
	if a.unread {
		return nil, errAttributesUnread
	}
	return table.Value(ref)
}

// carriesOctets reports whether ref names a value of a, or cannot be known.
func carriesOctets[K any](a Attributes, ref attrtable.ValueRef[K]) bool {
	return a.unread || !ref.IsNone()
}

// Attributes answers with the attributes of the route, apart from its AS path. A
// route that was released carries none.
func (e *RouteEntry) Attributes() Attributes {
	list, err := e.storedList()
	if err != nil {
		if listUnread.CompareAndSwap(false, true) {
			storageLog().Error("bgp-rib read a route after its attributes were freed, and cannot use or show them. "+
				"This is a defect in Ze: report it with this line",
				"code", diagnostic.CodeDoctorInternalDefect, "error", err)
		}
		return Attributes{unread: true}
	}
	return Attributes{stored: list}
}

// storedList is a copy of the list of the route, an empty one for a route that
// has none.
func (e *RouteEntry) storedList() (attributeList, error) {
	if e.list.IsNone() {
		return attributeList{}, nil
	}
	return lists.List(e.list)
}

// AttributeReferencesForTest counts the references held on the attributes of the route,
// apart from its AS path. Routes with equal attributes share them, so it counts
// what those routes and their readers hold too. It is zero for a route that was
// released. It lets a test outside this package prove that every reference taken
// was given back.
func (e *RouteEntry) AttributeReferencesForTest() uint32 { return lists.ReferencesForTest(e.list) }

// Origin is the ORIGIN, and false when the route carries none of one octet.
func (a Attributes) Origin() (attribute.Origin, bool) {
	return attribute.Origin(a.stored.origin), a.stored.carries(carriesOrigin)
}

// MED is the MULTI_EXIT_DISC, and false when the route carries none of four
// octets.
func (a Attributes) MED() (uint32, bool) { return a.stored.med, a.stored.carries(carriesMED) }

// LocalPref is the LOCAL_PREF, and false when the route carries none of four
// octets.
func (a Attributes) LocalPref() (uint32, bool) {
	return a.stored.localPref, a.stored.carries(carriesLocalPref)
}

// HasOriginatorID reports whether the route carries an ORIGINATOR_ID of four
// octets. RFC 4456 Section 8 allows no other: "This attribute is 4 bytes long
// and it will be created by an RR in reflecting a route."
func (a Attributes) HasOriginatorID() bool {
	return a.unread || a.stored.carries(carriesOriginatorID)
}

// errNoOriginatorID answers for a route that carries none.
var errNoOriginatorID = errors.New("the route carries no ORIGINATOR_ID of four octets")

// OriginatorID is the ORIGINATOR_ID.
func (a Attributes) OriginatorID() (netip.Addr, error) {
	if a.unread {
		return netip.Addr{}, errAttributesUnread
	}
	if !a.HasOriginatorID() {
		return netip.Addr{}, errNoOriginatorID
	}
	var octets [4]byte
	binary.BigEndian.PutUint32(octets[:], a.stored.originatorID)
	return netip.AddrFrom4(octets), nil
}

// HasNextHop reports whether the route carries NEXT_HOP (type 3). The next hop
// of a multiprotocol family is in OtherAttrs.
func (a Attributes) HasNextHop() bool { return carriesOctets(a, a.stored.nextHop) }

// NextHop borrows the octets of NEXT_HOP.
func (a Attributes) NextHop() ([]byte, error) { return octetsOf(a, pool.NextHop, a.stored.nextHop) }

// HasCommunities reports whether the route carries COMMUNITIES.
func (a Attributes) HasCommunities() bool { return carriesOctets(a, a.stored.communities) }

// Communities borrows the octets of COMMUNITIES.
func (a Attributes) Communities() ([]byte, error) {
	return octetsOf(a, pool.Communities, a.stored.communities)
}

// HasLargeCommunities reports whether the route carries LARGE_COMMUNITIES.
func (a Attributes) HasLargeCommunities() bool { return carriesOctets(a, a.stored.largeCommunities) }

// LargeCommunities borrows the octets of LARGE_COMMUNITIES.
func (a Attributes) LargeCommunities() ([]byte, error) {
	return octetsOf(a, pool.LargeCommunities, a.stored.largeCommunities)
}

// HasExtCommunities reports whether the route carries EXTENDED_COMMUNITIES.
func (a Attributes) HasExtCommunities() bool { return carriesOctets(a, a.stored.extCommunities) }

// ExtCommunities borrows the octets of EXTENDED_COMMUNITIES.
func (a Attributes) ExtCommunities() ([]byte, error) {
	return octetsOf(a, pool.ExtCommunities, a.stored.extCommunities)
}

// HasClusterList reports whether the route carries CLUSTER_LIST.
func (a Attributes) HasClusterList() bool { return carriesOctets(a, a.stored.clusterList) }

// ClusterList borrows the octets of CLUSTER_LIST.
func (a Attributes) ClusterList() ([]byte, error) {
	return octetsOf(a, pool.ClusterList, a.stored.clusterList)
}

// HasOtherAttrs reports whether the route carries an attribute that no other
// method here names, MP_REACH_NLRI among them.
func (a Attributes) HasOtherAttrs() bool { return carriesOctets(a, a.stored.otherAttrs) }

// OtherAttrs borrows those attributes, each written as
// [type(1)][flags(1)][length(2)][value]. MP_REACH_NLRI is there without the
// prefixes it was received with (withoutPrefixes).
func (a Attributes) OtherAttrs() ([]byte, error) {
	return octetsOf(a, pool.OtherAttrs, a.stored.otherAttrs)
}

// ASPathRoom is enough room for nearly every AS path, for a buffer on the stack
// of a caller of AppendASPath. A longer path makes that call allocate.
const ASPathRoom = 256

// ASPathRef names a stored AS path. The zero value names none. Two references
// are equal when the paths are, for as long as both routes are held.
type ASPathRef = attrtable.PathRef

// ASPathRef names the AS path of the route, to compare it with that of another.
func (e *RouteEntry) ASPathRef() ASPathRef { return e.path }

// errNoASPath answers for a route that carries no AS_PATH.
var errNoASPath = errors.New("the route carries no AS_PATH")

// AppendASPath writes the value of AS_PATH behind dst, with AS numbers of four
// octets. What it wrote belongs to the caller. It is an error when the route
// carries no AS_PATH (HasASPath).
func (e *RouteEntry) AppendASPath(dst []byte) ([]byte, error) {
	if e.path.IsNone() {
		return dst, errNoASPath
	}
	return paths.Append(dst, e.path)
}

// ASPathFacts answers what best path asks of an AS_PATH. It is an error when the
// route carries none. Both facts are in the route itself, but for the length of
// a path that is longer than the route can say.
func (e *RouteEntry) ASPathFacts() (attrtable.PathFacts, error) {
	if e.path.IsNone() {
		return attrtable.PathFacts{}, errNoASPath
	}
	if e.pathLength == pathLengthInTable {
		return paths.Facts(e.path)
	}
	return attrtable.PathFacts{Length: int(e.pathLength), FirstAS: e.firstAS}, nil
}

// EachAttribute hands visit each attribute of the route but those of OtherAttrs,
// in the order of their type codes, with the flags the route keeps for it. value
// is good until visit returns. An attribute that cannot be read is left out, and
// named in the error. The caller MUST hold the route for the whole call.
func (e *RouteEntry) EachAttribute(visit func(code attribute.AttributeCode, flags byte, value []byte)) error {
	list, err := e.storedList()
	if err != nil {
		return fmt.Errorf("stored attributes: %w", err)
	}
	a := Attributes{stored: list}
	var unread error
	// room is where the path and each number are written out, one after the other.
	// It is from a pool and not on the stack, because visit can keep any slice.
	pathRoom, ok := pathRooms.Get().(*[ASPathRoom]byte)
	if !ok {
		panic("BUG: the pool of AS path buffers holds another type")
	}
	defer pathRooms.Put(pathRoom)
	room := pathRoom[:0]
	number := func(code attribute.AttributeCode, flags byte, bit uint8, value uint32) {
		if list.carries(bit) {
			visit(code, flags, binary.BigEndian.AppendUint32(room, value))
		}
	}
	octets := func(code attribute.AttributeCode, flags byte, carried bool, read func() ([]byte, error)) {
		if !carried {
			return
		}
		value, err := read()
		if err != nil {
			unread = fmt.Errorf("stored %s: %w", code, err)
			return
		}
		visit(code, flags, value)
	}
	if list.carries(carriesOrigin) {
		visit(attribute.AttrOrigin, 0x40, append(room, list.origin))
	}
	octets(attribute.AttrASPath, 0x40, e.HasASPath(), func() ([]byte, error) { return e.AppendASPath(room) })
	octets(attribute.AttrNextHop, 0x40, a.HasNextHop(), a.NextHop)
	number(attribute.AttrMED, 0x80, carriesMED, list.med)
	number(attribute.AttrLocalPref, 0x40, carriesLocalPref, list.localPref)
	if list.carries(carriesAtomicAggregate) {
		visit(attribute.AttrAtomicAggregate, 0x40, room)
	}
	octets(attribute.AttrAggregator, e.AggregatorFlags(), !list.aggregator.IsNone(),
		func() ([]byte, error) { return pool.Aggregator.Value(list.aggregator) })
	octets(attribute.AttrCommunity, e.CommunityFlags(), a.HasCommunities(), a.Communities)
	number(attribute.AttrOriginatorID, 0x80, carriesOriginatorID, list.originatorID)
	octets(attribute.AttrClusterList, 0x80, a.HasClusterList(), a.ClusterList)
	octets(attribute.AttrExtCommunity, e.ExtCommunityFlags(), a.HasExtCommunities(), a.ExtCommunities)
	octets(attribute.AttrLargeCommunity, e.LargeCommunityFlags(), a.HasLargeCommunities(), a.LargeCommunities)
	return unread
}

// ReplaceMED gives the route this MULTI_EXIT_DISC. Everything else stays shared
// with the routes it was shared with. On an error the route is as it was.
func (e *RouteEntry) ReplaceMED(med uint32) error {
	list, err := e.retainedList()
	if err != nil {
		return err
	}
	list.med = med
	list.present |= carriesMED
	return e.storeList(list)
}

// ReplaceCommunities gives the route these COMMUNITIES, as ReplaceMED does.
// value is copied. An empty one leaves the route without the attribute.
func (e *RouteEntry) ReplaceCommunities(value []byte) error {
	return replaceValue(e, pool.Communities, value,
		func(l *attributeList) *pool.CommunitiesRef { return &l.communities })
}

// ReplaceExtCommunities gives the route these EXTENDED_COMMUNITIES, as
// ReplaceMED does. value is copied. An empty one leaves the route without the
// attribute.
func (e *RouteEntry) ReplaceExtCommunities(value []byte) error {
	return replaceValue(e, pool.ExtCommunities, value,
		func(l *attributeList) *pool.ExtCommunitiesRef { return &l.extCommunities })
}

// replaceValue stores the new value before it gives the old one back, so the old
// one can be what value was read from.
func replaceValue[K any](e *RouteEntry, table *attrtable.Values[K], value []byte, field func(*attributeList) *attrtable.ValueRef[K]) error {
	var changed attrtable.ValueRef[K]
	if len(value) > 0 {
		stored, err := table.Store(value)
		if err != nil {
			return err
		}
		changed = stored
	}
	list, err := e.retainedList()
	if err != nil {
		table.GiveBack(changed)
		return err
	}
	at := field(&list)
	table.GiveBack(*at)
	*at = changed
	return e.storeList(list)
}

// retainedList is a copy of the list of the route that holds references of its
// own. They go to storeList.
func (e *RouteEntry) retainedList() (attributeList, error) {
	list, err := e.storedList()
	if err != nil {
		return attributeList{}, err
	}
	if err := retainList(&list); err != nil {
		return attributeList{}, err
	}
	return list, nil
}

// storeList makes list the one of the route, and takes over its references. On
// an error the route keeps the one it has.
func (e *RouteEntry) storeList(list attributeList) error {
	stored, err := lists.Store(list)
	if err != nil {
		return err
	}
	e.releaseList()
	e.list = stored
	return nil
}
