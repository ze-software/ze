// Design: docs/architecture/core-design.md -- compact prefix-set storage and bucket reclaim on live mass withdrawal.
// Related: session_prefix.go -- packShortPrefixKey, shortSets, reclaimEmptyPrefixSets, and applyInstalledPrefixSection.
package reactor

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// announceSlash24Range builds an UPDATE body announcing count distinct /24
// prefixes starting at 10.<first>>8>.<first&0xff>.0/24.
func announceSlash24Range(first, count int) []byte {
	body := make([]byte, 4, 4+count*4)
	for i := range count {
		idx := first + i
		body = append(body, 24, 10, byte(idx>>8), byte(idx))
	}
	return body
}

// withdrawSlash24Range builds an UPDATE body withdrawing count distinct /24
// prefixes starting at 10.<first>>8>.<first&0xff>.0/24.
func withdrawSlash24Range(first, count int) []byte {
	wdLen := count * 4
	body := make([]byte, 2, 4+wdLen)
	body[0] = byte(wdLen >> 8)
	body[1] = byte(wdLen)
	for i := range count {
		idx := first + i
		body = append(body, 24, 10, byte(idx>>8), byte(idx))
	}
	return append(body, 0, 0)
}

// ipv6Slash64NLRI builds count distinct IPv6 /64 wire NLRIs (9 octets each).
func ipv6Slash64NLRI(first, count int) []byte {
	nlri := make([]byte, 0, count*9)
	for i := range count {
		idx := first + i
		nlri = append(nlri, 64, 0x20, 0x01, 0x0d, 0xb8, 0, 0, byte(idx>>8), byte(idx))
	}
	return nlri
}

// ipv6Slash32NLRI builds one IPv6 /32 wire NLRI (5 octets, <= maxShortPrefixKeyLen).
func ipv6Slash32NLRI(idx int) []byte {
	return []byte{32, 0x20, 0x01, byte(idx >> 8), byte(idx)}
}

// mpReachIPv6Body builds an UPDATE body carrying an MP_REACH_NLRI attribute for
// ipv6/unicast with extended length framing.
func mpReachIPv6Body(nlri []byte) []byte {
	mpLen := 21 + len(nlri)
	attrLen := 4 + mpLen
	body := make([]byte, 0, 4+attrLen)
	body = append(body, 0, 0)
	body = append(body, byte(attrLen>>8), byte(attrLen))
	body = append(body, 0x90, 14, byte(mpLen>>8), byte(mpLen))
	body = append(body, 0x00, 0x02, 0x01, 16)
	body = append(body, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0)
	return append(body, nlri...)
}

// mpUnreachIPv6Body builds an UPDATE body carrying an MP_UNREACH_NLRI attribute
// for ipv6/unicast with extended length framing.
func mpUnreachIPv6Body(nlri []byte) []byte {
	mpLen := 3 + len(nlri)
	attrLen := 4 + mpLen
	body := make([]byte, 0, 4+attrLen)
	body = append(body, 0, 0)
	body = append(body, byte(attrLen>>8), byte(attrLen))
	body = append(body, 0x90, 15, byte(mpLen>>8), byte(mpLen))
	body = append(body, 0x00, 0x02, 0x01)
	return append(body, nlri...)
}

// mpMixedIPv6Body builds an UPDATE body carrying both MP_UNREACH_NLRI and
// MP_REACH_NLRI attributes for ipv6/unicast.
func mpMixedIPv6Body(announced, withdrawn []byte) []byte {
	unreachLen := 3 + len(withdrawn)
	reachLen := 21 + len(announced)
	attrLen := (4 + unreachLen) + (4 + reachLen)
	body := make([]byte, 0, 4+attrLen)
	body = append(body, 0, 0)
	body = append(body, byte(attrLen>>8), byte(attrLen))
	body = append(body, 0x90, 15, byte(unreachLen>>8), byte(unreachLen), 0x00, 0x02, 0x01)
	body = append(body, withdrawn...)
	body = append(body, 0x90, 14, byte(reachLen>>8), byte(reachLen), 0x00, 0x02, 0x01, 16)
	body = append(body, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0)
	return append(body, announced...)
}

// addPathIPv4Slash32Body builds an IPv4 unicast ADD-PATH UPDATE announcing or
// withdrawing 198.51.100.<octet>/32 with the given 4-octet Path ID (9-byte key).
func addPathIPv4Slash32Body(announce bool, pathID uint32, octet byte) []byte {
	var nlri [9]byte
	binary.BigEndian.PutUint32(nlri[:4], pathID)
	nlri[4] = 32
	nlri[5] = 198
	nlri[6] = 51
	nlri[7] = 100
	nlri[8] = octet
	if announce {
		body := make([]byte, 4, 13)
		return append(body, nlri[:]...)
	}
	body := make([]byte, 2, 13)
	body[1] = byte(len(nlri))
	body = append(body, nlri[:]...)
	return append(body, 0, 0)
}

// TestPackShortPrefixKeyBijective verifies that packShortPrefixKey is bijective
// across all key lengths 0..7 and distinct wire prefixes.
//
// VALIDATES: packShortPrefixKey encodes the length in bits 56..63 and each key
// octet in its own 8-bit lane, producing unique uint64 values with no collisions.
// PREVENTS: Different wire prefix keys (such as 0.0.0.0/0 vs 0.0.0.0/8 or
// distinct zero-padded lengths) aliasing in prefixCounts.shortSets.
func TestPackShortPrefixKeyBijective(t *testing.T) {
	keys := [][]byte{
		{},
		{0},                                // 0.0.0.0/0
		{0, 0},                             // 2-byte zero
		{0, 0, 0},                          // 3-byte zero
		{0, 0, 0, 0},                       // 4-byte zero
		{0, 0, 0, 0, 0},                    // 5-byte zero
		{0, 0, 0, 0, 0, 0},                 // 6-byte zero
		{0, 0, 0, 0, 0, 0, 0},              // 7-byte zero
		{8, 0},                             // 0.0.0.0/8
		{8, 10},                            // 10.0.0.0/8
		{16, 10, 0},                        // 10.0.0.0/16
		{24, 10, 0, 0},                     // 10.0.0.0/24
		{24, 10, 0, 1},                     // 10.0.1.0/24
		{32, 10, 0, 0, 0},                  // 10.0.0.0/32
		{32, 10, 0, 0, 1},                  // 10.0.0.1/32
		{32, 255, 255, 255, 255},           // 255.255.255.255/32
		{48, 0x20, 0x01, 0x0d, 0xb8, 0, 1}, // 2001:db8:1::/48 (7 octets)
		{48, 0x20, 0x01, 0x0d, 0xb8, 0, 2}, // 2001:db8:2::/48 (7 octets)
		{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	}

	seen := make(map[uint64][]byte, len(keys))
	for _, k := range keys {
		packed := packShortPrefixKey(k)
		assert.Equal(t, uint64(len(k)), packed>>56, "top byte must carry key length for %x", k)
		assert.Equal(t, packed, packShortPrefixKey(k), "packing must be deterministic for %x", k)
		prev, dup := seen[packed]
		assert.False(t, dup, "collision between %x and %x -> %#x", prev, k, packed)
		seen[packed] = k
	}
}

// TestShortPrefixSetIPv4ZeroAllocAndSemantics verifies that non-ADD-PATH IPv4
// prefixes live exclusively in prefixCounts.shortSets with zero allocations on
// steady-state announce+withdraw churn and rollback, while sets remains nil.
//
// VALIDATES: IPv4 announce, duplicate re-announce, unmatched withdrawal, real
// withdrawal, max-prefix drop and rollback all operate on shortSets with zero
// string-map allocation and 0 allocs/run on steady-state churn and rollback.
// PREVENTS: Regression to per-prefix string(key) heap allocations on IPv4 peers.
func TestShortPrefixSetIPv4ZeroAllocAndSemantics(t *testing.T) {
	ps := newTestPeerSettingsWithPrefix(2, 0)
	ps.PrefixTeardown = map[string]bool{"ipv4/unicast": false}
	ps.PrefixCount = map[string]PrefixCountMode{"ipv4/unicast": PrefixCountInstalled}
	s := NewSession(ps)

	// Announce two prefixes -> stored in shortSets, sets remains nil.
	checkOK(t, s, announceSlash24Range(0, 2))
	assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])
	assert.Equal(t, 2, s.prefixCounts.setLen(ipv4UKey))
	assert.Len(t, s.prefixCounts.shortSets[ipv4UKey], 2)
	assert.Nil(t, s.prefixCounts.sets, "IPv4-only session must never allocate string sets")
	assert.True(t, s.prefixCounts.hasKey(ipv4UKey, []byte{24, 10, 0, 0}))
	assert.True(t, s.prefixCounts.hasKey(ipv4UKey, []byte{24, 10, 0, 1}))

	// Duplicate re-announce does not change cardinality.
	checkOK(t, s, announceSlash24Range(0, 2))
	assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])
	assert.Len(t, s.prefixCounts.shortSets[ipv4UKey], 2)

	// Unmatched withdrawal does not free a slot.
	checkOK(t, s, withdrawSlash24Range(99, 1))
	assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])
	assert.Len(t, s.prefixCounts.shortSets[ipv4UKey], 2)

	// Over-limit UPDATE carrying withdraw of held key + re-announce of same key +
	// new key must be dropped and rolled back cleanly.
	mixedOverflow := []byte{
		0, 8, 24, 10, 0, 0, 24, 10, 0, 99,
		0, 0,
		24, 10, 0, 0,
		24, 10, 0, 1,
		24, 10, 0, 5,
	}
	notif, drop := s.checkPrefixLimits(testWireUpdate(mixedOverflow))
	assert.Nil(t, notif)
	assert.True(t, drop)
	assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])
	assert.Len(t, s.prefixCounts.shortSets[ipv4UKey], 2)
	assert.True(t, s.prefixCounts.hasKey(ipv4UKey, []byte{24, 10, 0, 0}))
	assert.True(t, s.prefixCounts.hasKey(ipv4UKey, []byte{24, 10, 0, 1}))
	assert.False(t, s.prefixCounts.hasKey(ipv4UKey, []byte{24, 10, 0, 5}))
	assert.Nil(t, s.prefixCounts.sets)

	// Zero-alloc rollback proof (measuring section apply + rollback directly,
	// excluding operator log/report emission in reportPrefixExceeded).
	var secBuf [maxPrefixSections]prefixSection
	wuOverflow := testWireUpdate(mixedOverflow)
	nSec := s.collectPrefixSections(wuOverflow, &secBuf)
	require.Equal(t, 2, nSec)
	// Warm journal capacity once before measuring.
	s.applyInstalledPrefixSection(secBuf[0], true)
	s.applyInstalledPrefixSection(secBuf[1], true)
	s.rollbackPrefixSets()
	clear(s.prefixSetJournal)
	s.prefixSetJournal = s.prefixSetJournal[:0]

	rollbackAllocs := testing.AllocsPerRun(100, func() {
		s.applyInstalledPrefixSection(secBuf[0], true)
		_, over, _ := s.applyInstalledPrefixSection(secBuf[1], true)
		if !over {
			t.Fatal("expected overflow")
		}
		s.rollbackPrefixSets()
		clear(s.prefixSetJournal)
		s.prefixSetJournal = s.prefixSetJournal[:0]
	})
	assert.Equal(t, float64(0), rollbackAllocs, "IPv4 shortSet rollback must allocate 0 times")
	assert.Len(t, s.prefixCounts.shortSets[ipv4UKey], 2)

	// Steady-state announce + withdraw churn must allocate 0 times.
	churnSettings := newTestPeerSettingsWithPrefix(1000, 0)
	churnSettings.PrefixCount = map[string]PrefixCountMode{"ipv4/unicast": PrefixCountInstalled}
	cs := NewSession(churnSettings)
	wuAnn := testWireUpdate(announceSlash24Range(0, 4))
	wuWd := testWireUpdate(withdrawSlash24Range(0, 4))
	// Warm map buckets and journal slice once.
	notif, drop = cs.checkPrefixLimits(wuAnn)
	require.Nil(t, notif)
	require.False(t, drop)
	notif, drop = cs.checkPrefixLimits(wuWd)
	require.Nil(t, notif)
	require.False(t, drop)

	churnAllocs := testing.AllocsPerRun(100, func() {
		n, d := cs.checkPrefixLimits(wuAnn)
		if n != nil {
			t.Fatal("unexpected teardown on announce")
		}
		if d {
			t.Fatal("unexpected drop on announce")
		}
		n, d = cs.checkPrefixLimits(wuWd)
		if n != nil {
			t.Fatal("unexpected teardown on withdraw")
		}
		if d {
			t.Fatal("unexpected drop on withdraw")
		}
	})
	assert.Equal(t, float64(0), churnAllocs, "IPv4 steady-state announce+withdraw must allocate 0 times")
	assert.Nil(t, cs.prefixCounts.sets, "IPv4 churn must never allocate string sets")
	assert.Equal(t, int64(0), cs.prefixCounts.counts[ipv4UKey])
}

// TestLongPrefixSetIPv6AndAddPathIPv4 verifies that wire prefix identities
// longer than maxShortPrefixKeyLen (IPv6 /64, IPv4 ADD-PATH /32) use sets
// cleanly, combine accurately with shortSets in mixed families, roll back
// completely, and reclaim above prefixSetReclaimMinPeak.
//
// VALIDATES: Long-key storage in prefixCounts.sets, mixed short+long cardinality
// and rollback in a single family, ADD-PATH Path ID isolation, and mass-withdraw
// bucket reclaim for sets[fk].
// PREVENTS: Dropping or miscounting long keys (> 7 octets) or leaking string
// map buckets after mass withdrawal.
func TestLongPrefixSetIPv6AndAddPathIPv4(t *testing.T) {
	t.Run("ipv6-slash64-long-set", func(t *testing.T) {
		ps := NewPeerSettings(mustParseAddr("2001:db8::1"), 65000, 65001, 0)
		ps.PrefixMaximum = map[string]uint32{"ipv6/unicast": 2}
		ps.PrefixTeardown = map[string]bool{"ipv6/unicast": false}
		ps.PrefixCount = map[string]PrefixCountMode{"ipv6/unicast": PrefixCountInstalled}
		s := NewSession(ps)

		checkOK(t, s, mpReachIPv6Body(ipv6Slash64NLRI(0, 2)))
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv6UKey])
		assert.Len(t, s.prefixCounts.sets[ipv6UKey], 2)
		assert.Nil(t, s.prefixCounts.shortSets, "IPv6 /64-only session must not allocate shortSets")

		// Duplicate re-announce leaves cardinality unchanged.
		checkOK(t, s, mpReachIPv6Body(ipv6Slash64NLRI(0, 1)))
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv6UKey])

		// Over-limit third /64 is dropped and rolled back.
		notif, drop := s.checkPrefixLimits(testWireUpdate(mpReachIPv6Body(ipv6Slash64NLRI(2, 1))))
		assert.Nil(t, notif)
		assert.True(t, drop)
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv6UKey])
		assert.Len(t, s.prefixCounts.sets[ipv6UKey], 2)
		assert.False(t, s.prefixCounts.hasKey(ipv6UKey, ipv6Slash64NLRI(2, 1)))

		// Withdraw both /64s.
		checkOK(t, s, mpUnreachIPv6Body(ipv6Slash64NLRI(0, 2)))
		assert.Equal(t, int64(0), s.prefixCounts.counts[ipv6UKey])
		assert.Equal(t, 0, s.prefixCounts.setLen(ipv6UKey))
	})

	t.Run("ipv6-mixed-short-and-long", func(t *testing.T) {
		ps := NewPeerSettings(mustParseAddr("2001:db8::1"), 65000, 65001, 0)
		ps.PrefixMaximum = map[string]uint32{"ipv6/unicast": 2}
		ps.PrefixTeardown = map[string]bool{"ipv6/unicast": false}
		ps.PrefixCount = map[string]PrefixCountMode{"ipv6/unicast": PrefixCountInstalled}
		s := NewSession(ps)

		v6Short0 := ipv6Slash32NLRI(0)
		v6Short1 := ipv6Slash32NLRI(1)
		v6Long0 := ipv6Slash64NLRI(0, 1)
		v6Long1 := ipv6Slash64NLRI(1, 1)

		// Announce one /32 (5 bytes -> shortSets) and one /64 (9 bytes -> sets).
		checkOK(t, s, mpReachIPv6Body(append(append([]byte(nil), v6Short0...), v6Long0...)))
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv6UKey])
		assert.Equal(t, 2, s.prefixCounts.setLen(ipv6UKey))
		assert.Len(t, s.prefixCounts.shortSets[ipv6UKey], 1)
		assert.Len(t, s.prefixCounts.sets[ipv6UKey], 1)

		// Mixed overflow: withdraw held /32, then announce two new prefixes
		// (one /32 + one /64) -> would reach 3 > max 2 -> dropped and rolled back.
		overflowReach := append(append([]byte(nil), v6Short1...), v6Long1...)
		notif, drop := s.checkPrefixLimits(testWireUpdate(mpMixedIPv6Body(overflowReach, v6Short0)))
		assert.Nil(t, notif)
		assert.True(t, drop)
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv6UKey])
		assert.True(t, s.prefixCounts.hasKey(ipv6UKey, v6Short0), "withdrawn /32 must be restored")
		assert.True(t, s.prefixCounts.hasKey(ipv6UKey, v6Long0), "held /64 must remain")
		assert.False(t, s.prefixCounts.hasKey(ipv6UKey, v6Short1), "refused /32 must not remain")
		assert.False(t, s.prefixCounts.hasKey(ipv6UKey, v6Long1), "refused /64 must not remain")
		assert.Len(t, s.prefixCounts.shortSets[ipv6UKey], 1)
		assert.Len(t, s.prefixCounts.sets[ipv6UKey], 1)
	})

	t.Run("ipv4-addpath-long-set", func(t *testing.T) {
		ps := newTestPeerSettingsWithPrefix(2, 0)
		ps.PrefixTeardown = map[string]bool{"ipv4/unicast": false}
		ps.PrefixCount = map[string]PrefixCountMode{"ipv4/unicast": PrefixCountInstalled}
		s := NewSession(ps)
		caps := []capability.Capability{
			&capability.ASN4{ASN: ps.LocalAS},
			&capability.AddPath{Families: []capability.AddPathFamily{
				{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast, Mode: capability.AddPathBoth},
			}},
		}
		s.negotiated = capability.Negotiate(caps, caps,
			capability.PeerIdentity{LocalASN: ps.LocalAS, PeerASN: ps.PeerAS})

		// Two Path IDs for the same /32 prefix (9-byte keys -> sets).
		checkOK(t, s, addPathIPv4Slash32Body(true, 1, 10))
		checkOK(t, s, addPathIPv4Slash32Body(true, 2, 10))
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])
		assert.Len(t, s.prefixCounts.sets[ipv4UKey], 2)
		assert.Nil(t, s.prefixCounts.shortSets, "9-byte ADD-PATH /32 keys must use sets, not shortSets")

		// Duplicate re-announce of Path ID 1 is a no-op.
		checkOK(t, s, addPathIPv4Slash32Body(true, 1, 10))
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])

		// Third Path ID overflows maximum=2 and rolls back cleanly.
		notif, drop := s.checkPrefixLimits(testWireUpdate(addPathIPv4Slash32Body(true, 3, 10)))
		assert.Nil(t, notif)
		assert.True(t, drop)
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])
		assert.Len(t, s.prefixCounts.sets[ipv4UKey], 2)

		// Withdraw Path ID 1 frees exactly one slot.
		checkOK(t, s, addPathIPv4Slash32Body(false, 1, 10))
		assert.Equal(t, int64(1), s.prefixCounts.counts[ipv4UKey])
		assert.Len(t, s.prefixCounts.sets[ipv4UKey], 1)

		// Path ID 3 now fits.
		checkOK(t, s, addPathIPv4Slash32Body(true, 3, 10))
		assert.Equal(t, int64(2), s.prefixCounts.counts[ipv4UKey])
		assert.Len(t, s.prefixCounts.sets[ipv4UKey], 2)
	})

	t.Run("ipv6-slash64-reclaim-on-mass-withdrawal", func(t *testing.T) {
		ps := NewPeerSettings(mustParseAddr("2001:db8::1"), 65000, 65001, 0)
		ps.PrefixMaximum = map[string]uint32{"ipv6/unicast": uint32(prefixSetReclaimMinPeak + 1000)}
		ps.PrefixCount = map[string]PrefixCountMode{"ipv6/unicast": PrefixCountInstalled}
		s := NewSession(ps)

		const batch = 256
		for base := 0; base < prefixSetReclaimMinPeak; base += batch {
			n := min(batch, prefixSetReclaimMinPeak-base)
			checkOK(t, s, mpReachIPv6Body(ipv6Slash64NLRI(base, n)))
		}
		require.Equal(t, int64(prefixSetReclaimMinPeak), s.prefixCounts.counts[ipv6UKey])
		require.Len(t, s.prefixCounts.sets[ipv6UKey], prefixSetReclaimMinPeak)
		require.Equal(t, prefixSetReclaimMinPeak, s.prefixCounts.peakSet[ipv6UKey])

		for base := 0; base < prefixSetReclaimMinPeak; base += batch {
			n := min(batch, prefixSetReclaimMinPeak-base)
			checkOK(t, s, mpUnreachIPv6Body(ipv6Slash64NLRI(base, n)))
		}
		assert.Equal(t, int64(0), s.prefixCounts.counts[ipv6UKey])
		_, setExists := s.prefixCounts.sets[ipv6UKey]
		assert.False(t, setExists, "emptied long prefix set above peak threshold must be deleted")
		_, peakExists := s.prefixCounts.peakSet[ipv6UKey]
		assert.False(t, peakExists, "peak watermark must be cleared alongside the deleted long set")
		assert.Nil(t, s.prefixSetWalk.set)
	})
}

// TestPrefixSetReclaimedOnMassWithdrawal verifies that an installed IPv4 prefix
// set in shortSets that grew to prefixSetReclaimMinPeak is deleted once all
// prefixes are withdrawn, and lazily recreated on the next announcement.
//
// VALIDATES: checkPrefixLimits deletes pc.shortSets[fk] and pc.peakSet[fk] when
// a family set drains to 0 after reaching prefixSetReclaimMinPeak, keeps
// pc.sets nil for IPv4, clears prefixSetWalk.shortSet/set, ignores unmatched
// withdrawals without reallocating the set, and resumes accurate counting on
// subsequent announcements.
// PREVENTS: Multi-megabyte Go map buckets staying allocated in prefixCounts
// on a live session after mass route withdrawal.
func TestPrefixSetReclaimedOnMassWithdrawal(t *testing.T) {
	ps := newTestPeerSettingsWithPrefix(uint32(prefixSetReclaimMinPeak+1000), 0)
	ps.PrefixCount = map[string]PrefixCountMode{"ipv4/unicast": PrefixCountInstalled}
	s := NewSession(ps)

	const batch = 256
	for base := 0; base < prefixSetReclaimMinPeak; base += batch {
		n := min(batch, prefixSetReclaimMinPeak-base)
		notif, drop := s.checkPrefixLimits(testWireUpdate(announceSlash24Range(base, n)))
		require.Nil(t, notif)
		require.False(t, drop)
	}
	require.Equal(t, int64(prefixSetReclaimMinPeak), s.prefixCounts.counts[ipv4UKey])
	require.Equal(t, prefixSetReclaimMinPeak, len(s.prefixCounts.shortSets[ipv4UKey]))
	require.Nil(t, s.prefixCounts.sets, "IPv4 prefixes must not allocate string sets")
	require.Equal(t, prefixSetReclaimMinPeak, s.prefixCounts.peakSet[ipv4UKey])
	assert.Nil(t, s.prefixSetWalk.shortSet, "prefixSetWalk.shortSet must not linger after checkPrefixLimits")
	assert.Nil(t, s.prefixSetWalk.set, "prefixSetWalk.set must not linger after checkPrefixLimits")

	for base := 0; base < prefixSetReclaimMinPeak; base += batch {
		n := min(batch, prefixSetReclaimMinPeak-base)
		notif, drop := s.checkPrefixLimits(testWireUpdate(withdrawSlash24Range(base, n)))
		require.Nil(t, notif)
		require.False(t, drop)
	}

	assert.Equal(t, int64(0), s.prefixCounts.counts[ipv4UKey])
	_, shortExists := s.prefixCounts.shortSets[ipv4UKey]
	assert.False(t, shortExists, "emptied short prefix set above peak threshold must be deleted")
	_, peakExists := s.prefixCounts.peakSet[ipv4UKey]
	assert.False(t, peakExists, "peak watermark must be cleared alongside the deleted set")
	assert.Nil(t, s.prefixSetWalk.shortSet, "prefixSetWalk.shortSet must not pin the deleted map")
	assert.Nil(t, s.prefixSetWalk.set, "prefixSetWalk.set must not pin a deleted map")

	// Unmatched withdrawal after reclaim must not recreate the map.
	notif, drop := s.checkPrefixLimits(testWireUpdate(withdrawSlash24Range(0, 4)))
	require.Nil(t, notif)
	require.False(t, drop)
	_, shortExists = s.prefixCounts.shortSets[ipv4UKey]
	assert.False(t, shortExists, "unmatched withdrawal must not allocate an empty short set")
	assert.Nil(t, s.prefixCounts.sets, "unmatched withdrawal must not allocate string sets")

	// Next announcement lazily recreates the short set and counts accurately.
	notif, drop = s.checkPrefixLimits(testWireUpdate(announceSlash24Range(0, 3)))
	require.Nil(t, notif)
	require.False(t, drop)
	assert.Equal(t, int64(3), s.prefixCounts.counts[ipv4UKey])
	assert.Len(t, s.prefixCounts.shortSets[ipv4UKey], 3)
	assert.Nil(t, s.prefixCounts.sets)
	assert.Equal(t, 3, s.prefixCounts.peakSet[ipv4UKey])
	assert.Nil(t, s.prefixSetWalk.shortSet)
	assert.Nil(t, s.prefixSetWalk.set)
}

// TestPrefixSetNotReclaimedBelowPeakThreshold verifies small prefix sets keep
// their map allocated across empty transitions to avoid churn.
//
// VALIDATES: Sets whose peak stays below prefixSetReclaimMinPeak remain present
// in pc.shortSets when drained to 0, while prefixSetWalk.shortSet/set are cleared.
// PREVENTS: Repeated map reallocations for small peer tables.
func TestPrefixSetNotReclaimedBelowPeakThreshold(t *testing.T) {
	ps := newTestPeerSettingsWithPrefix(1000, 0)
	ps.PrefixCount = map[string]PrefixCountMode{"ipv4/unicast": PrefixCountInstalled}
	s := NewSession(ps)

	notif, drop := s.checkPrefixLimits(testWireUpdate(announceSlash24Range(0, 32)))
	require.Nil(t, notif)
	require.False(t, drop)
	require.Equal(t, int64(32), s.prefixCounts.counts[ipv4UKey])

	notif, drop = s.checkPrefixLimits(testWireUpdate(withdrawSlash24Range(0, 32)))
	require.Nil(t, notif)
	require.False(t, drop)

	assert.Equal(t, int64(0), s.prefixCounts.counts[ipv4UKey])
	set, setExists := s.prefixCounts.shortSets[ipv4UKey]
	assert.True(t, setExists, "small short set below threshold should be retained for reuse")
	assert.Empty(t, set)
	assert.Nil(t, s.prefixCounts.sets)
	assert.Nil(t, s.prefixSetWalk.shortSet)
	assert.Nil(t, s.prefixSetWalk.set)
}
