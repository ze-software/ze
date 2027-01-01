// Design: docs/architecture/plugin/rib-storage-design.md — reading the attributes of a stored route
// Related: routeentry.go — the route that holds them
// Related: bundle.go — how they are stored

package storage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// Attributes is what a stored route carries, apart from its AS path. Each
// number comes with its presence, because MED 0 is not "no MED". Each octet
// value is borrowed: it is good while the caller holds a reference to the route,
// the lock of the store the route is in, or a pool.Mark that began before the
// route was read. It MUST NOT be written. A caller asks Has first, because the
// value of an attribute that is absent is an error.
type Attributes struct{ stored Bundle }

// Attributes answers with the attributes of the route, apart from its AS path.
func (e *RouteEntry) Attributes() Attributes {
	return Attributes{stored: e.GetBundle()}
}

// AttributeReferences counts the references held on the attributes of the route,
// apart from its AS path. Routes with equal attributes share them, so it counts
// what those routes and their readers hold too. It is zero for a route that was
// released. It lets a test outside this package prove that every reference taken
// was given back.
func (e *RouteEntry) AttributeReferences() uint32 {
	if !e.hasBundle() {
		return 0
	}
	return Bundles.RefCount(e.Bundle)
}

// storedNumber reads a four-octet number. ok is false when the route carries
// none, and when what it carries is not four octets long.
func storedNumber(p *attrpool.Pool, h attrpool.Handle) (number uint32, ok bool) {
	if !h.IsValid() {
		return 0, false
	}
	data, err := p.Get(h)
	if err != nil {
		return 0, false
	}
	if len(data) != 4 {
		return 0, false
	}
	return binary.BigEndian.Uint32(data), true
}

// Origin is the ORIGIN, and false when the route carries none of one octet.
func (a Attributes) Origin() (attribute.Origin, bool) {
	if !a.stored.HasOrigin() {
		return 0, false
	}
	data, err := pool.Origin.Get(a.stored.Origin)
	if err != nil {
		return 0, false
	}
	if len(data) != 1 {
		return 0, false
	}
	return attribute.Origin(data[0]), true
}

// MED is the MULTI_EXIT_DISC, and false when the route carries none.
func (a Attributes) MED() (uint32, bool) {
	return storedNumber(pool.MED, a.stored.MED)
}

// LocalPref is the LOCAL_PREF, and false when the route carries none.
func (a Attributes) LocalPref() (uint32, bool) {
	return storedNumber(pool.LocalPref, a.stored.LocalPref)
}

// HasOriginatorID reports whether the route carries ORIGINATOR_ID.
func (a Attributes) HasOriginatorID() bool { return a.stored.HasOriginatorID() }

// errOriginatorLength answers for an ORIGINATOR_ID that RFC 4456 Section 8 does
// not allow: "This attribute is 4 bytes long and it will be created by an RR in
// reflecting a route."
var errOriginatorLength = errors.New("the stored ORIGINATOR_ID is not four octets long")

// OriginatorID is the ORIGINATOR_ID.
func (a Attributes) OriginatorID() (netip.Addr, error) {
	data, err := pool.OriginatorID.Get(a.stored.OriginatorID)
	if err != nil {
		return netip.Addr{}, err
	}
	if len(data) != 4 {
		return netip.Addr{}, errOriginatorLength
	}
	return netip.AddrFrom4([4]byte(data)), nil
}

// HasNextHop reports whether the route carries NEXT_HOP (type 3). The next hop
// of a multiprotocol family is in OtherAttrs.
func (a Attributes) HasNextHop() bool { return a.stored.HasNextHop() }

// NextHop borrows the octets of NEXT_HOP.
func (a Attributes) NextHop() ([]byte, error) { return pool.NextHop.Get(a.stored.NextHop) }

// HasCommunities reports whether the route carries COMMUNITIES.
func (a Attributes) HasCommunities() bool { return a.stored.HasCommunities() }

// Communities borrows the octets of COMMUNITIES.
func (a Attributes) Communities() ([]byte, error) {
	return pool.Communities.Get(a.stored.Communities)
}

// HasLargeCommunities reports whether the route carries LARGE_COMMUNITIES.
func (a Attributes) HasLargeCommunities() bool { return a.stored.hasLargeCommunities() }

// LargeCommunities borrows the octets of LARGE_COMMUNITIES.
func (a Attributes) LargeCommunities() ([]byte, error) {
	return pool.LargeCommunities.Get(a.stored.LargeCommunities)
}

// HasExtCommunities reports whether the route carries EXTENDED_COMMUNITIES.
func (a Attributes) HasExtCommunities() bool { return a.stored.hasExtCommunities() }

// ExtCommunities borrows the octets of EXTENDED_COMMUNITIES.
func (a Attributes) ExtCommunities() ([]byte, error) {
	return pool.ExtCommunities.Get(a.stored.ExtCommunities)
}

// HasClusterList reports whether the route carries CLUSTER_LIST.
func (a Attributes) HasClusterList() bool { return a.stored.HasClusterList() }

// ClusterList borrows the octets of CLUSTER_LIST.
func (a Attributes) ClusterList() ([]byte, error) {
	return pool.ClusterList.Get(a.stored.ClusterList)
}

// HasOtherAttrs reports whether the route carries an attribute that no other
// method here names, MP_REACH_NLRI among them.
func (a Attributes) HasOtherAttrs() bool { return a.stored.HasOtherAttrs() }

// OtherAttrs borrows those attributes, each written as
// [type(1)][flags(1)][length(2)][value].
func (a Attributes) OtherAttrs() ([]byte, error) {
	return pool.OtherAttrs.Get(a.stored.OtherAttrs)
}

// ASPathRoom is enough room for nearly every AS path, for a buffer on the stack
// of a caller of AppendASPath. A longer path makes that call allocate.
const ASPathRoom = 256

// ASPathRef names a stored AS path. The zero value names none. Two references
// are equal when the paths are, for as long as both routes are held.
type ASPathRef struct {
	// bits is the complement of the handle, so that zero is InvalidHandle.
	bits uint32
}

// IsNone reports whether the reference names no path.
func (r ASPathRef) IsNone() bool { return r.bits == 0 }

// ASPathRef names the AS path of the route, to compare it with that of another.
func (e *RouteEntry) ASPathRef() ASPathRef { return ASPathRef{bits: ^uint32(e.ASPath)} }

// AppendASPath writes the value of AS_PATH behind dst, with AS numbers of four
// octets. What it wrote belongs to the caller. It is an error when the route
// carries no AS_PATH (HasASPath).
func (e *RouteEntry) AppendASPath(dst []byte) ([]byte, error) {
	path, err := pool.ASPath.Get(e.ASPath)
	if err != nil {
		return dst, err
	}
	return append(dst, path...), nil
}

// ASPathFacts answers what best path asks of an AS_PATH. It is an error when the
// route carries none.
func (e *RouteEntry) ASPathFacts() (attrtable.PathFacts, error) {
	path, err := pool.ASPath.Get(e.ASPath)
	if err != nil {
		return attrtable.PathFacts{}, err
	}
	return JudgeASPath(path), nil
}

// EachAttribute hands visit each attribute of the route but those of OtherAttrs,
// in the order of their type codes, with the flags the route keeps for it. value
// is good until visit returns. An attribute that cannot be read is left out, and
// named in the error. The caller MUST hold the route for the whole call.
func (e *RouteEntry) EachAttribute(visit func(code attribute.AttributeCode, flags byte, value []byte)) error {
	b := e.GetBundle()
	var unread error
	one := func(code attribute.AttributeCode, flags byte, p *attrpool.Pool, h attrpool.Handle) {
		if !h.IsValid() {
			return
		}
		value, err := p.Get(h)
		if err != nil {
			unread = fmt.Errorf("stored %s: %w", code, err)
			return
		}
		visit(code, flags, value)
	}
	one(attribute.AttrOrigin, 0x40, pool.Origin, b.Origin)
	one(attribute.AttrASPath, 0x40, pool.ASPath, e.ASPath)
	one(attribute.AttrNextHop, 0x40, pool.NextHop, b.NextHop)
	one(attribute.AttrMED, 0x80, pool.MED, b.MED)
	one(attribute.AttrLocalPref, 0x40, pool.LocalPref, b.LocalPref)
	one(attribute.AttrAtomicAggregate, 0x40, pool.AtomicAggregate, b.AtomicAggregate)
	one(attribute.AttrAggregator, e.AggregatorFlags(), pool.Aggregator, b.Aggregator)
	one(attribute.AttrCommunity, e.CommunityFlags(), pool.Communities, b.Communities)
	one(attribute.AttrOriginatorID, 0x80, pool.OriginatorID, b.OriginatorID)
	one(attribute.AttrClusterList, 0x80, pool.ClusterList, b.ClusterList)
	one(attribute.AttrExtCommunity, e.ExtCommunityFlags(), pool.ExtCommunities, b.ExtCommunities)
	one(attribute.AttrLargeCommunity, e.LargeCommunityFlags(), pool.LargeCommunities, b.LargeCommunities)
	return unread
}

// ReplaceMED gives the route this MULTI_EXIT_DISC. Everything else stays shared
// with the routes it was shared with. On an error the route is as it was.
func (e *RouteEntry) ReplaceMED(med uint32) error {
	value := binary.BigEndian.AppendUint32(nil, med)
	return e.replaceStored(pool.MED, value, func(b *Bundle) *attrpool.Handle { return &b.MED })
}

// ReplaceCommunities gives the route these COMMUNITIES, as ReplaceMED does.
// value is copied. An empty one leaves the route without the attribute.
func (e *RouteEntry) ReplaceCommunities(value []byte) error {
	return e.replaceStored(pool.Communities, value, func(b *Bundle) *attrpool.Handle { return &b.Communities })
}

// ReplaceExtCommunities gives the route these EXTENDED_COMMUNITIES, as
// ReplaceMED does. value is copied. An empty one leaves the route without the
// attribute.
func (e *RouteEntry) ReplaceExtCommunities(value []byte) error {
	return e.replaceStored(pool.ExtCommunities, value, func(b *Bundle) *attrpool.Handle { return &b.ExtCommunities })
}

// replaceStored stores the new value before it releases the old one, so the old
// one can be what value was read from.
func (e *RouteEntry) replaceStored(p *attrpool.Pool, value []byte, field func(*Bundle) *attrpool.Handle) error {
	changed := attrpool.InvalidHandle
	if len(value) > 0 {
		h, err := p.Intern(value)
		if err != nil {
			return err
		}
		changed = h
	}
	b := e.GetBundle()
	if err := b.AddRefInnerHandles(); err != nil {
		if changed.IsValid() {
			_ = p.Release(changed)
		}
		return err
	}
	at := field(&b)
	if at.IsValid() {
		_ = p.Release(*at)
	}
	*at = changed
	stored := Bundles.Intern(b)
	if e.Bundle.IsValid() {
		Bundles.Release(e.Bundle)
	}
	e.Bundle = stored
	return nil
}
