// Design: docs/architecture/core-design.md -- prefix-set bucket reclaim on live mass withdrawal.
// Related: session_prefix.go -- reclaimEmptyPrefixSets and applyInstalledPrefixSection.
package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// TestPrefixSetReclaimedOnMassWithdrawal verifies that an installed prefix set
// that grew to prefixSetReclaimMinPeak is deleted once all prefixes are withdrawn,
// and lazily recreated on the next announcement.
//
// VALIDATES: checkPrefixLimits deletes pc.sets[fk] and pc.peakSet[fk] when a
// family set drains to 0 after reaching prefixSetReclaimMinPeak, clears
// prefixSetWalk.set, ignores unmatched withdrawals without reallocating the set,
// and resumes accurate counting on subsequent announcements.
// PREVENTS: Multi-megabyte Go map buckets staying allocated in prefixCounts.sets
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
	require.Equal(t, prefixSetReclaimMinPeak, len(s.prefixCounts.sets[ipv4UKey]))
	require.Equal(t, prefixSetReclaimMinPeak, s.prefixCounts.peakSet[ipv4UKey])
	assert.Nil(t, s.prefixSetWalk.set, "prefixSetWalk.set must not linger after checkPrefixLimits")

	for base := 0; base < prefixSetReclaimMinPeak; base += batch {
		n := min(batch, prefixSetReclaimMinPeak-base)
		notif, drop := s.checkPrefixLimits(testWireUpdate(withdrawSlash24Range(base, n)))
		require.Nil(t, notif)
		require.False(t, drop)
	}

	assert.Equal(t, int64(0), s.prefixCounts.counts[ipv4UKey])
	_, setExists := s.prefixCounts.sets[ipv4UKey]
	assert.False(t, setExists, "emptied prefix set above peak threshold must be deleted")
	_, peakExists := s.prefixCounts.peakSet[ipv4UKey]
	assert.False(t, peakExists, "peak watermark must be cleared alongside the deleted set")
	assert.Nil(t, s.prefixSetWalk.set, "prefixSetWalk.set must not pin the deleted map")

	// Unmatched withdrawal after reclaim must not recreate the map.
	notif, drop := s.checkPrefixLimits(testWireUpdate(withdrawSlash24Range(0, 4)))
	require.Nil(t, notif)
	require.False(t, drop)
	_, setExists = s.prefixCounts.sets[ipv4UKey]
	assert.False(t, setExists, "unmatched withdrawal must not allocate an empty set")

	// Next announcement lazily recreates the set and counts accurately.
	notif, drop = s.checkPrefixLimits(testWireUpdate(announceSlash24Range(0, 3)))
	require.Nil(t, notif)
	require.False(t, drop)
	assert.Equal(t, int64(3), s.prefixCounts.counts[ipv4UKey])
	assert.Len(t, s.prefixCounts.sets[ipv4UKey], 3)
	assert.Equal(t, 3, s.prefixCounts.peakSet[ipv4UKey])
	assert.Nil(t, s.prefixSetWalk.set)
}

// TestPrefixSetNotReclaimedBelowPeakThreshold verifies small prefix sets keep
// their map allocated across empty transitions to avoid churn.
//
// VALIDATES: Sets whose peak stays below prefixSetReclaimMinPeak remain present
// in pc.sets when drained to 0, while prefixSetWalk.set is still cleared.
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
	set, setExists := s.prefixCounts.sets[ipv4UKey]
	assert.True(t, setExists, "small set below threshold should be retained for reuse")
	assert.Empty(t, set)
	assert.Nil(t, s.prefixSetWalk.set)
}
