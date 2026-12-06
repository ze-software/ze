// Design: docs/architecture/plugin/rib-storage-design.md -- compact route-server withdrawal store tests
// Related: withdrawal_store.go -- pointer-free CIDR withdrawal inventory

package rs

import (
	"net/netip"
	"reflect"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

func hasPointerField(t reflect.Type) bool {
	// Scalar kinds are pointer-free; every other reflect.Kind may carry GC pointers.
	//exhaustive:ignore
	switch t.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
		return false
	case reflect.Array:
		return hasPointerField(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if hasPointerField(t.Field(i).Type) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// TestWithdrawalStoreCompactLayout verifies the exact byte size and pointer-free
// GC layout of the CIDR map key and value types.
//
// VALIDATES: rsCIDR4Key <= 12 bytes, rsCIDR6Key <= 24 bytes, rsCompactEntry <= 24 bytes,
// and all three types contain zero GC pointers so Go allocates noscan map buckets.
// PREVENTS: accidental addition of string, slice, or netip.Prefix fields back into
// the hot IPv4/IPv6 withdrawal maps that would reintroduce GC pointer scanning or
// inflate per-route live memory.
func TestWithdrawalStoreCompactLayout(t *testing.T) {
	require.LessOrEqual(t, unsafe.Sizeof(rsCIDR4Key{}), uintptr(12))
	require.LessOrEqual(t, unsafe.Sizeof(rsCIDR6Key{}), uintptr(24))
	require.LessOrEqual(t, unsafe.Sizeof(rsCompactEntry{}), uintptr(24))

	require.False(t, hasPointerField(reflect.TypeFor[rsCIDR4Key]()), "rsCIDR4Key must be pointer-free")
	require.False(t, hasPointerField(reflect.TypeFor[rsCIDR6Key]()), "rsCIDR6Key must be pointer-free")
	require.False(t, hasPointerField(reflect.TypeFor[rsCompactEntry]()), "rsCompactEntry must be pointer-free")

	compactIPv4 := unsafe.Sizeof(rsCIDR4Key{}) + unsafe.Sizeof(rsCompactEntry{})
	legacyTotal := unsafe.Sizeof(withdrawalKey{}) + unsafe.Sizeof(withdrawalEntry{})
	require.Less(t, compactIPv4*4, legacyTotal, "compact IPv4 key+value must be >4x smaller than legacy key+entry")
}

// TestWithdrawalStoreRoundTripFidelity verifies lossless storage and retrieval
// across IPv4 CIDR, IPv6 CIDR, ADD-PATH path-zero vs non-ADD-PATH, wire side-table,
// wireForm keys, opaque families, and every entry metadata/flag combination.
//
// VALIDATES: every withdrawalKey and withdrawalEntry field round-trips identically
// through Set, Get, Range, Update, and Delete across all storage partitions.
// PREVENTS: field truncation, ADD-PATH path-zero key collisions, wire side-table
// leaks, or silent mis-classification of wireForm/zoned/opaque keys.
func TestWithdrawalStoreRoundTripFidelity(t *testing.T) {
	var store withdrawalStore
	const (
		peer       = "192.0.2.1"
		testCIDRV4 = "10.0.0.0/24"
	)
	labeledV4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
	labeledV6 := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}
	flowSpec := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	evpn := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	vpnV4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	mup := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMUP}

	zonedAddr := netip.MustParseAddr("fe80::1%eth0")
	zonedPrefix := netip.PrefixFrom(zonedAddr, 64)

	cases := []struct {
		name  string
		key   withdrawalKey
		entry withdrawalEntry
	}{
		{
			name: "ipv4-plain",
			key:  withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix(testCIDRV4)},
			entry: withdrawalEntry{
				msgID: 101, noLLGR: true, retained: false,
				connectionID: 1001, owner: 1, sourceReceipt: 5001,
				generation: 7, sourcePolicyEpoch: 11,
			},
		},
		{
			name: "ipv4-addpath-zero",
			key:  withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix(testCIDRV4), pathID: 0, addPath: true},
			entry: withdrawalEntry{
				msgID: 102, noLLGR: false, retained: true,
				connectionID: 1001, owner: 1, sourceReceipt: 5001,
				addPath: true, generation: 7, sourcePolicyEpoch: 11,
			},
		},
		{
			name: "ipv4-addpath-nonzero",
			key:  withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix(testCIDRV4), pathID: 42, addPath: true},
			entry: withdrawalEntry{
				msgID: 103, noLLGR: true, retained: true,
				connectionID: 1001, owner: 1, sourceReceipt: 5001,
				addPath: true, generation: 8, sourcePolicyEpoch: 12,
			},
		},
		{
			name: "ipv4-unmasked-prefix",
			key:  withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.PrefixFrom(netip.MustParseAddr("10.0.0.1"), 24)},
			entry: withdrawalEntry{
				msgID: 104, connectionID: 1001, owner: 1, sourceReceipt: 5001, sourcePolicyEpoch: 11,
			},
		},
		{
			name: "ipv6-plain",
			key:  withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: netip.MustParsePrefix("2001:db8::/48")},
			entry: withdrawalEntry{
				msgID: 201, noLLGR: true, retained: true,
				connectionID: 1001, owner: 1, sourceReceipt: 5001,
				generation: 7, sourcePolicyEpoch: 11,
			},
		},
		{
			name: "ipv6-addpath-zero",
			key:  withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: netip.MustParsePrefix("2001:db8::/48"), pathID: 0, addPath: true},
			entry: withdrawalEntry{
				msgID: 202, connectionID: 1001, owner: 1, sourceReceipt: 5001, addPath: true,
			},
		},
		{
			name: "ipv6-v4in6",
			key:  withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: netip.MustParsePrefix("::ffff:10.0.0.0/120")},
			entry: withdrawalEntry{
				msgID: 203, connectionID: 1001, owner: 1, sourceReceipt: 5001,
			},
		},
		{
			name: "labeled-v4-wire-sidetable",
			key:  withdrawalKey{owner: 1, fam: labeledV4, prefix: netip.MustParsePrefix("11.0.0.0/8"), pathID: 7, addPath: true},
			entry: withdrawalEntry{
				msgID: 301, connectionID: 1001, owner: 1, sourceReceipt: 5001,
				wire: "00000007200006510b", addPath: true, sourcePolicyEpoch: 11,
			},
		},
		{
			name: "labeled-v6-wire-sidetable",
			key:  withdrawalKey{owner: 1, fam: labeledV6, prefix: netip.MustParsePrefix("2001:db9::/32")},
			entry: withdrawalEntry{
				msgID: 302, connectionID: 1001, owner: 1, sourceReceipt: 5001,
				wire: "3800065120010db9", sourcePolicyEpoch: 11,
			},
		},
		{
			name: "wireform-true-with-prefix",
			key:  withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix(testCIDRV4), wireForm: true},
			entry: withdrawalEntry{
				msgID: 401, connectionID: 1001, owner: 1, sourceReceipt: 5001,
			},
		},
		{
			name: "zoned-ipv6-opaque",
			key:  withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: zonedPrefix},
			entry: withdrawalEntry{
				msgID: 402, connectionID: 1001, owner: 1, sourceReceipt: 5001,
			},
		},
		{
			name: "flowspec-opaque",
			key:  withdrawalKey{owner: 1, fam: flowSpec, nlriStr: "0501180a0000", wireForm: true},
			entry: withdrawalEntry{
				msgID: 501, connectionID: 1001, owner: 1, sourceReceipt: 5001,
			},
		},
		{
			name: "evpn-opaque",
			key:  withdrawalKey{owner: 1, fam: evpn, nlriStr: "0200112233", wireForm: true},
			entry: withdrawalEntry{
				msgID: 502, connectionID: 1001, owner: 1, sourceReceipt: 5001,
			},
		},
		{
			name: "vpn-opaque-with-wire",
			key:  withdrawalKey{owner: 1, fam: vpnV4, nlriStr: "rd1:10.0.0.0/8", pathID: 3, wireForm: true, addPath: true},
			entry: withdrawalEntry{
				msgID: 503, connectionID: 1001, owner: 1, sourceReceipt: 5001,
				wire: "00000003600006410000fde8000000010a", addPath: true,
			},
		},
		{
			name: "mup-opaque",
			key:  withdrawalKey{owner: 1, fam: mup, nlriStr: "0001deadbeef", wireForm: true},
			entry: withdrawalEntry{
				msgID: 504, connectionID: 1001, owner: 1, sourceReceipt: 5001,
			},
		},
	}

	want := make(map[withdrawalKey]withdrawalEntry, len(cases))
	for _, tc := range cases {
		old, existed := store.Set(peer, tc.key, tc.entry)
		require.False(t, existed, tc.name)
		require.Equal(t, withdrawalEntry{}, old, tc.name)
		want[tc.key] = tc.entry
	}

	require.Equal(t, len(cases), store.PeerLen(peer))
	require.Equal(t, len(cases), store.TotalLen())
	require.True(t, store.HasPeer(peer))

	for _, tc := range cases {
		got, ok := store.Get(peer, tc.key)
		require.True(t, ok, tc.name)
		require.Equal(t, tc.entry, got, tc.name)
	}

	require.Equal(t, want, store.Peer(peer).ToMap())

	// Verify wire side-table stays nil on plain unicast family and cleans up when cleared.
	p := store.Peer(peer)
	v4Unicast := p.families[rsOwnerFamily{owner: 1, fam: family.IPv4Unicast}]
	require.NotNil(t, v4Unicast)
	require.Nil(t, v4Unicast.wire4, "standard IPv4 unicast routes must not allocate wire4 side-table")

	v4Labeled := p.families[rsOwnerFamily{owner: 1, fam: labeledV4}]
	require.NotNil(t, v4Labeled)
	require.Len(t, v4Labeled.wire4, 1)

	// Clearing wire on overwrite drops the wire4 side-table completely.
	cleared := cases[7].entry
	cleared.wire = ""
	prev, existed := store.Set(peer, cases[7].key, cleared)
	require.True(t, existed)
	require.Equal(t, cases[7].entry, prev)
	require.Nil(t, v4Labeled.wire4, "clearing the last wire string must nil wire4")
	gotCleared, ok := store.Get(peer, cases[7].key)
	require.True(t, ok)
	require.Equal(t, cleared, gotCleared)

	// Deleting the last labeled IPv6 entry drops its wire6 side-table and family bucket.
	removed, existed := store.Delete(peer, cases[8].key)
	require.True(t, existed)
	require.Equal(t, cases[8].entry, removed)
	require.Nil(t, p.families[rsOwnerFamily{owner: 1, fam: labeledV6}])
}

// TestWithdrawalStoreMetaRecyclingAndStampGeneration verifies metadata slot
// refcount recycling on overwrite/delete and O(1) generation stamping across
// single-meta, multi-meta, colliding, and zero-meta states.
//
// VALIDATES: overwriting or deleting routes recycles freed metadata slots without
// unbounded slice growth, and stampGeneration updates every entry accurately.
// PREVENTS: metadata table memory leaks under session flaps or missed generation
// updates on detached departures.
func TestWithdrawalStoreMetaRecyclingAndStampGeneration(t *testing.T) {
	var store withdrawalStore
	const peer = "192.0.2.2"
	var cache rsMetaCache

	metaA := withdrawalEntry{owner: 1, connectionID: 101, sourceReceipt: 301, sourcePolicyEpoch: 1}
	metaB := withdrawalEntry{owner: 1, connectionID: 101, sourceReceipt: 301, sourcePolicyEpoch: 2}
	metaC := withdrawalEntry{owner: 1, connectionID: 101, sourceReceipt: 301, sourcePolicyEpoch: 3}

	keys := make([]withdrawalKey, 32)
	for i := range keys {
		keys[i] = withdrawalKey{
			owner:  1,
			fam:    family.IPv4Unicast,
			prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 1, byte(i), 0}), 24),
		}
		metaA.msgID = uint64(i + 1)
		store.SetCached(peer, keys[i], metaA, &cache)
	}
	p := store.Peer(peer)
	require.Len(t, p.metas, 1)
	require.Equal(t, uint32(32), p.metas[0].refs)

	// Overwrite every route from metaA -> metaB; slot 1 becomes free.
	for i, k := range keys {
		metaB.msgID = uint64(100 + i)
		store.SetCached(peer, k, metaB, &cache)
	}
	require.Len(t, p.metaIndex, 1)
	require.Len(t, p.freeMetas, 1)
	peakSlots := len(p.metas)

	// Insert routes with metaC; must reuse the recycled slot without growing p.metas.
	extraKey := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.2.0.0/24")}
	store.SetCached(peer, extraKey, metaC, &cache)
	require.Len(t, p.metas, peakSlots, "freed metadata slot must be recycled")
	require.Empty(t, p.freeMetas)

	// DetachPeer removes the peer in O(1) and preserves pointer identity.
	detached := store.DetachPeer(peer)
	require.Same(t, p, detached)
	require.False(t, store.HasPeer(peer))
	require.Equal(t, 0, store.PeerCount())

	// Stamp generation across multi-meta bucket (metaB + metaC -> non-colliding fast path).
	detached.stampGeneration(42)
	detached.Range(func(_ withdrawalKey, e withdrawalEntry) bool {
		require.Equal(t, uint64(42), e.generation)
		return true
	})

	// Test colliding metas + zero-meta fallback path.
	mixed := &peerWithdrawals{}
	k0 := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.9.0.0/24")}
	k1 := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.9.1.0/24")}
	k2 := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.9.2.0/24")}
	kOp := withdrawalKey{owner: 1, fam: family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}, nlriStr: "deadbeef", wireForm: true}
	mixed.Set(k0, withdrawalEntry{msgID: 1}) // zero meta
	mixed.Set(k1, withdrawalEntry{owner: 1, generation: 1, msgID: 2})
	mixed.Set(k2, withdrawalEntry{owner: 1, generation: 2, msgID: 3})
	mixed.Set(kOp, withdrawalEntry{owner: 1, generation: 1, msgID: 4})
	mixed.stampGeneration(99)
	for _, k := range []withdrawalKey{k0, k1, k2, kOp} {
		e, ok := mixed.Get(k)
		require.True(t, ok)
		require.Equal(t, uint64(99), e.generation)
	}
}

// TestWithdrawalStoreEmptyMapReclaim verifies that draining a large CIDR or
// opaque map past the peak threshold nil-reclaims its backing hash table and
// prunes empty family and peer containers.
//
// VALIDATES: maps reaching >= rsWithdrawalReclaimPeakThreshold are nilled when
// emptied, and empty family/peer buckets are deleted from their parent maps.
// PREVENTS: retained SwissTable backing arrays pinning megabytes after a peer
// withdraws a full table without disconnecting.
func TestWithdrawalStoreEmptyMapReclaim(t *testing.T) {
	var store withdrawalStore
	const peer = "192.0.2.3"
	var cache rsMetaCache

	// Add one opaque sibling in the same (owner, fam) so the family stays alive
	// when v4 drains, allowing direct inspection of f.v4 == nil.
	sibling := withdrawalKey{owner: 1, fam: family.IPv4Unicast, nlriStr: "keep-alive", wireForm: true}
	store.Set(peer, sibling, withdrawalEntry{owner: 1, connectionID: 101})

	n := rsWithdrawalReclaimPeakThreshold + 16
	for i := range n {
		k := withdrawalKey{
			owner:  1,
			fam:    family.IPv4Unicast,
			prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24),
		}
		store.SetCached(peer, k, withdrawalEntry{owner: 1, connectionID: 101, msgID: uint64(i + 1)}, &cache)
	}

	p := store.Peer(peer)
	f := p.families[rsOwnerFamily{owner: 1, fam: family.IPv4Unicast}]
	require.GreaterOrEqual(t, f.peakV4, rsWithdrawalReclaimPeakThreshold)

	for i := range n {
		k := withdrawalKey{
			owner:  1,
			fam:    family.IPv4Unicast,
			prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24),
		}
		_, existed := store.Delete(peer, k)
		require.True(t, existed)
	}

	require.Nil(t, f.v4, "emptied large v4 map must be nil-reclaimed")
	require.Equal(t, 0, f.peakV4)
	require.Equal(t, 1, store.PeerLen(peer))

	// Removing the final sibling prunes both the family and the peer container.
	_, existed := store.Delete(peer, sibling)
	require.True(t, existed)
	require.False(t, store.HasPeer(peer))
	require.Equal(t, 0, store.PeerCount())
}

// TestBuildDepartureCommandsFromPeerMatchesMap verifies that formatting
// departure commands directly from a compact peerWithdrawals bucket produces
// byte-for-byte identical commands to buildDepartureCommands over a map.
//
// VALIDATES: buildDepartureCommandsFromPeer matches buildDepartureCommands across
// multi-batch IPv4 unicast, IPv6 unicast, ADD-PATH unicast, labeled wire routes,
// and opaque BGP-LS routes.
// PREVENTS: wire or text withdrawal format regressions when tearing down a peer
// directly from compact storage.
func TestBuildDepartureCommandsFromPeerMatchesMap(t *testing.T) {
	linkState := family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}
	labeledV4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
	entries := make(map[withdrawalKey]withdrawalEntry, withdrawalBatchSize+10)

	for i := range withdrawalBatchSize + 3 {
		p := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		entries[withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: p}] = withdrawalEntry{owner: 1, connectionID: 101, generation: 7}
	}
	entries[withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: netip.MustParsePrefix("2001:db8:2::/48")}] = withdrawalEntry{owner: 1, connectionID: 101, generation: 7}
	entries[withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: netip.MustParsePrefix("2001:db8:1::/48")}] = withdrawalEntry{owner: 1, connectionID: 101, generation: 7}
	entries[withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/8"), pathID: 2, addPath: true}] = withdrawalEntry{owner: 1, connectionID: 101, generation: 7}
	entries[withdrawalKey{owner: 1, fam: labeledV4, prefix: netip.MustParsePrefix("11.0.0.0/8")}] = withdrawalEntry{owner: 1, connectionID: 101, generation: 7, wire: "200006510b"}
	entries[withdrawalKey{owner: 1, fam: linkState, nlriStr: bgplsNLRIUnknown, wireForm: true}] = withdrawalEntry{owner: 1, connectionID: 101, generation: 7}

	compact := peerWithdrawalsFromMap(entries)
	want := buildDepartureCommands(entries)
	got := buildDepartureCommandsFromPeer(compact)
	require.Equal(t, want, got)
}

// TestWithdrawalStoreWarmCIDR4SetZeroAllocs verifies that updating IPv4 CIDR
// entries on a warm withdrawalStore allocates zero heap objects.
//
// VALIDATES: warm IPv4 CIDR Set and SetCached perform 0 heap allocations per call.
// PREVENTS: hidden boxing, string conversion, or metadata table allocations on
// the route-server withdrawal-tracking hot path.
func TestWithdrawalStoreWarmCIDR4SetZeroAllocs(t *testing.T) {
	var store withdrawalStore
	const peer = "192.0.2.4"
	const count = 128

	keys := make([]withdrawalKey, count)
	for i := range count {
		keys[i] = withdrawalKey{
			owner:  1,
			fam:    family.IPv4Unicast,
			prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 50, byte(i), 0}), 24),
		}
		store.Set(peer, keys[i], withdrawalEntry{
			msgID:             uint64(i + 1),
			owner:             1,
			connectionID:      101,
			sourceReceipt:     301,
			sourcePolicyEpoch: 5,
		})
	}

	var cache rsMetaCache
	entry := withdrawalEntry{
		msgID:             999,
		noLLGR:            true,
		owner:             1,
		connectionID:      101,
		sourceReceipt:     301,
		sourcePolicyEpoch: 5,
	}

	allocs := testing.AllocsPerRun(100, func() {
		for i := range count {
			entry.msgID = uint64(1000 + i)
			store.SetCached(peer, keys[i], entry, &cache)
		}
	})
	require.Equal(t, float64(0), allocs, "warm IPv4 CIDR SetCached must allocate 0 objects")

	allocsUncached := testing.AllocsPerRun(100, func() {
		for i := range count {
			entry.msgID = uint64(2000 + i)
			store.Set(peer, keys[i], entry)
		}
	})
	require.Equal(t, float64(0), allocsUncached, "warm IPv4 CIDR Set must allocate 0 objects")
}
