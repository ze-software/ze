// Related: compact_records.go -- recordChunk.holds, the comparison these force
// Related: compact_store_test.go -- hostRoute and namedRoute

package adj_rib_in

import (
	"encoding/binary"
	"net/netip"
	"strings"
	"testing"
	"unique"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/core/family"
)

// collidingRoutes describes how to find two routes that differ in one part of
// their key and collide. route answers member m of group g: the members of one
// group differ in that part only.
//
// keySeed differs in every process, and for some seeds one fixed difference
// between two keys never gives one slot and tag, however many keys have it. So
// no search may rest on one difference:
//
//   - A part with more values than there are slots and tags needs one group:
//     2049 members cannot all have another of the 2048, whatever the seed.
//   - A prefix length has 129 values, so each group compares 8256 pairs, with
//     every difference between two lengths, and the groups vary the address.
//   - An anchored search needs member 0 itself. The other member varies through
//     thousands of values, and the groups vary what both share.
type collidingRoutes struct {
	groups   uint32
	members  uint32
	anchored bool
	classes  [2]recordClass
	route    func(group, member uint32) namedRoute
}

// collidingKeyPlaces is how many pairs of slot and tag an index has at its
// first size.
const collidingKeyPlaces = attrtable.IndexSlotsMin << 8

// pair returns two routes of one group with one tag and one home slot, so
// finding the one stored second has to compare the record of the other. It
// fails the test when there are none, so the test never passes on nothing.
func (c *collidingRoutes) pair(t *testing.T) [2]namedRoute {
	t.Helper()
	segment := attrtable.SegmentForTest[recordRef]{Refs: make([]recordRef, attrtable.IndexSlotsMin)}
	for group := range c.groups {
		first := make(map[int]namedRoute)
		for member := range c.members {
			route := c.route(group, member)
			hash := hashRouteKey(&route.key, identityOf(&route.key))
			place := segment.HomeForTest(hash)<<8 | int(uint8(hash))
			if other, taken := first[place]; taken {
				return [2]namedRoute{other, route}
			}
			if c.anchored && member != 0 {
				continue
			}
			first[place] = route
		}
	}
	require.FailNow(t, "no colliding pair found")
	return [2]namedRoute{}
}

// TestCompactStoreColludingKeysStayApart stores two routes that differ in one
// part of their key and share a probe run and a tag, in both orders.
//
// VALIDATES: each part of the key keeps two routes apart when their hashes do
// not: each is found, replaced and removed without touching the other.
// PREVENTS: one path of a large ADD-PATH table answering for, overwriting or
// withdrawing another, which random keys almost never provoke.
func TestCompactStoreColludingKeysStayApart(t *testing.T) {
	vpn := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	linkState := family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}
	foreign := []byte{0xff} // an NLRI no inline class takes

	// network is an IPv6 route of 2001:db8:<group>:a500:: with length bits.
	network := func(group uint32, bits int) namedRoute {
		address := [16]byte{0x20, 1, 0xd, 0xb8, byte(group >> 8), byte(group), 0xa5}
		return namedRoute{
			routeKeyFromWire(family.IPv6Unicast, netip.PrefixFrom(netip.AddrFrom16(address), bits), 0),
			append([]byte{byte(bits)}, address[:(bits+7)/8]...),
		}
	}
	// native is a route keyed by identity. Its NLRI is the identity itself,
	// which the record then shares whole, or foreign, which shares nothing.
	native := func(identity string, pathID uint32, shared bool) namedRoute {
		route := namedRoute{compactRouteKey{Fam: linkState, NLRI: unique.Make(identity), PathID: pathID}, foreign}
		if shared {
			route.nlri = []byte(identity)
		}
		return route
	}
	// numbered ends in an octet foreign does not, so they share no end.
	numbered := func(member uint32) string {
		return string(append(binary.BigEndian.AppendUint32(nil, member), 'x'))
	}

	const every = collidingKeyPlaces + 1 // one more than can all differ
	for name, row := range map[string]collidingRoutes{
		"family": {1, every, false, [2]recordClass{recordIPv4, recordIPv4}, func(_, m uint32) namedRoute {
			route := hostRoute(0)
			route.key.Fam.AFI = family.AFI(m)
			return route
		}},
		"path ID": {1, every, false, [2]recordClass{recordIPv4Path, recordIPv4Path}, func(_, m uint32) namedRoute {
			route := hostRoute(0)
			route.key.PathID = m + 1
			return route
		}},
		"path ID zero": {64, 4096, true, [2]recordClass{recordIPv4, recordIPv4Path}, func(g, m uint32) namedRoute {
			route := hostRoute(g)
			route.key.PathID = m
			return route
		}},
		"prefix address": {1, every, false, [2]recordClass{recordIPv4, recordIPv4}, func(_, m uint32) namedRoute {
			return hostRoute(m)
		}},
		"prefix length": {4096, 129, false, [2]recordClass{recordIPv6, recordIPv6}, func(g, m uint32) namedRoute {
			return network(g, int(m))
		}},
		"opaque prefix address": {1, every, false, [2]recordClass{recordOpaque, recordOpaque}, func(_, m uint32) namedRoute {
			return namedRoute{hostRoute(m).key, foreign}
		}},
		"opaque prefix length": {4096, 129, false, [2]recordClass{recordOpaque, recordOpaque}, func(g, m uint32) namedRoute {
			return namedRoute{network(g, int(m)).key, foreign}
		}},
		"VPN identity": {1, every, false, [2]recordClass{recordVPN, recordVPN}, func(_, m uint32) namedRoute {
			named := append(binary.BigEndian.AppendUint32([]byte{0, 0, 0, 1}, m), 10, 0, 1)
			identity := append([]byte{88}, named...)
			return namedRoute{
				compactRouteKey{Fam: vpn, NLRI: unique.Make(string(identity))},
				append([]byte{112, 0, 1, 1}, named...),
			}
		}},
		"opaque identity, key head": {1, every, false, [2]recordClass{recordOpaque, recordOpaque}, func(_, m uint32) namedRoute {
			return native(numbered(m), 0, false)
		}},
		"opaque identity, key tail": {1, every, false, [2]recordClass{recordOpaque, recordOpaque}, func(_, m uint32) namedRoute {
			return native(numbered(m), 0, true)
		}},
		"opaque identity, length": {1, every, false, [2]recordClass{recordOpaque, recordOpaque}, func(_, m uint32) namedRoute {
			return native(strings.Repeat("x", int(m)), 0, false)
		}},
		// A route keyed by no address at all, and one keyed by its identity.
		"unset prefix, identity": {64, 4096, true, [2]recordClass{recordOpaque, recordOpaque}, func(g, m uint32) namedRoute {
			if m == 0 {
				return namedRoute{compactRouteKey{Fam: linkState, PathID: g}, foreign}
			}
			return native(numbered(m), g, false)
		}},
		// A route keyed by an empty identity, and one keyed by its prefix.
		"empty identity, prefix": {64, 4096, true, [2]recordClass{recordOpaque, recordOpaque}, func(g, m uint32) namedRoute {
			if m == 0 {
				return native("", g, false)
			}
			key := hostRoute(m).key
			key.Fam, key.PathID = linkState, g
			return namedRoute{key, foreign}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			pair := row.pair(t)
			require.NotEqual(t, pair[0].key, pair[1].key)
			for order := range pair {
				table := newTestStore(t).open(limitsPeer)
				put := func(i int, messageID uint64) {
					ref, err := table.receive(&receivedUpdate{messageID: messageID})
					require.NoError(t, err)
					require.NoError(t, table.put(pair[i].key, pair[i].nlri, ref, routeVerdict{}))
					table.release(ref)
				}
				held := func(i int, messageID uint64) {
					t.Helper()
					route, stored := table.lookup(pair[i].key)
					require.True(t, stored)
					require.Equal(t, row.classes[i], route.class)
					require.Equal(t, messageID, route.facts().messageID)
					require.Equal(t, pair[i].key, route.key())
					require.Equal(t, pair[i].nlri, route.appendNLRI(nil))
				}
				absent := func(i int) {
					t.Helper()
					_, stored := table.lookup(pair[i].key)
					require.False(t, stored)
					require.False(t, table.remove(pair[i].key))
					moved, err := table.resequence(pair[i].key)
					require.NoError(t, err)
					require.False(t, moved)
				}
				first, second := order, 1-order

				put(first, 1)
				absent(second)
				put(second, 2)
				require.Equal(t, 2, table.length())
				// The pair was chosen for this size, and the second has to sit
				// past the first.
				require.Len(t, table.index.SegmentsForTest(), 1)
				segment := table.index.SegmentsForTest()[0]
				require.Len(t, segment.Refs, attrtable.IndexSlotsMin)
				home := segment.HomeForTest(hashRouteKey(&pair[first].key, identityOf(&pair[first].key)))
				next := (home + 1) % len(segment.Refs)
				require.NotZero(t, segment.Refs[home])
				require.NotZero(t, segment.Refs[next])
				require.Equal(t, segment.Tags[home], segment.Tags[next])
				held(first, 1)
				held(second, 2)

				put(first, 3)
				held(first, 3)
				held(second, 2)
				put(second, 4)
				held(first, 3)
				held(second, 4)
				require.Equal(t, 2, table.length())

				require.True(t, table.remove(pair[second].key))
				absent(second)
				held(first, 3)
				put(second, 5)
				require.True(t, table.remove(pair[first].key))
				absent(first)
				held(second, 5)
			}
		})
	}
}
