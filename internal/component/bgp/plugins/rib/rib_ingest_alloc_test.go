// Design: docs/architecture/route-selection.md -- zero-allocation rejection on unresolved BGP ingestion
// Related: rib_commands.go, rib_next_hop_doctor.go, bestchange_alloc_test.go
package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestUnresolvedTrackerOverflowZeroAlloc verifies that once
// unresolvedNextHopTracker reaches maxTrackedUnresolvedNextHops, reconciling
// overflowed routes allocates zero times while still recording overflow
// accurately, and re-announcing a tracked route also allocates zero times.
//
// VALIDATES: reconcilePrefixRoute performs 0 allocations per op past the 4096
// tracker cap and on tracked updates, lazily formats displayPrefix for newly
// tracked CIDR entries, and accurately counts overflow without inflating on
// repeats.
// PREVENTS: unconditional make([]unresolvedEntryKey, 0, len(excluded)) and
// eager pfx.String() allocations on every unresolved route after the tracker
// cap is reached.
func TestUnresolvedTrackerOverflowZeroAlloc(t *testing.T) {
	var tracker unresolvedNextHopTracker
	const peerAddr = "192.0.2.50"
	nextHop := netip.MustParseAddr("198.51.100.50")
	excluded := []unresolvedCandidate{{
		owner:    50,
		peerAddr: peerAddr,
		nextHop:  nextHop,
	}}

	// Fill the tracker to its exact cap using empty displayPrefix so
	// reconcileRoute exercises lazy CIDR formatting.
	for i := range maxTrackedUnresolvedNextHops {
		pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i & 0xff), 0}), 24)
		tracker.reconcilePrefixRoute(family.IPv4Unicast, pfx, excluded)
	}
	require.Equal(t, int64(maxTrackedUnresolvedNextHops), tracker.total.Load())
	require.Zero(t, tracker.overflow.Load())

	// Verify lazy displayPrefix populated the tracked entries.
	samples, overflow := tracker.snapshot()
	require.Len(t, samples, maxTrackedUnresolvedNextHops)
	require.Zero(t, overflow)
	foundFirst := false
	for _, s := range samples {
		if s.displayPrefix == "10.0.0.0/24" {
			foundFirst = true
			break
		}
	}
	require.True(t, foundFirst, "tracked CIDR entry must lazily format displayPrefix")

	// Warm the single overflowByPeer map entry for this peer.
	warmPfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 199, 0, 0}), 24)
	tracker.reconcilePrefixRoute(family.IPv4Unicast, warmPfx, excluded)
	require.Equal(t, int64(1), tracker.overflow.Load())

	// Distinct overflowed routes past the cap must allocate 0 times and still
	// increment overflow counts.
	overflowPrefixes := make([]netip.Prefix, 128)
	for i := range overflowPrefixes {
		overflowPrefixes[i] = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 200, byte(i), 0}), 24)
	}
	beforeOverflow := tracker.overflow.Load()
	idx := 0
	overflowAllocs := testing.AllocsPerRun(len(overflowPrefixes), func() {
		pfx := overflowPrefixes[idx%len(overflowPrefixes)]
		idx++
		tracker.reconcilePrefixRoute(family.IPv4Unicast, pfx, excluded)
	})
	require.Zero(t, overflowAllocs, "reconcilePrefixRoute past tracker cap must perform 0 allocations")
	afterOverflow := tracker.overflow.Load()
	require.Greater(t, afterOverflow, beforeOverflow+100, "distinct overflowed routes must still be counted")

	// Re-reconciling the exact same overflowed routes must stay 0 allocs and
	// must not inflate the deduplicated overflow count.
	idx = 0
	repeatOverflowAllocs := testing.AllocsPerRun(len(overflowPrefixes), func() {
		pfx := overflowPrefixes[idx%len(overflowPrefixes)]
		idx++
		tracker.reconcilePrefixRoute(family.IPv4Unicast, pfx, excluded)
	})
	require.Zero(t, repeatOverflowAllocs, "repeated overflow reconcilePrefixRoute must perform 0 allocations")
	require.Equal(t, afterOverflow, tracker.overflow.Load(), "repeated overflow routes must not inflate overflow count")

	// Re-announcing an already-tracked route must reuse its byRoute slice and
	// existing displayPrefix with 0 allocations.
	trackedPfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, 0, 0}), 24)
	trackedAllocs := testing.AllocsPerRun(100, func() {
		tracker.reconcilePrefixRoute(family.IPv4Unicast, trackedPfx, excluded)
	})
	require.Zero(t, trackedAllocs, "updating an already-tracked route must perform 0 allocations")
	require.Equal(t, afterOverflow, tracker.overflow.Load())
}

// TestRejectedUnresolvedCandidateZeroAlloc verifies that candidates rejected by
// candidateNextHopResolved during gatherPrefixCandidatesForLocked do not
// heap-allocate Candidate structs, and that RFC 4271 Section 9.1.2.1 admission
// and best-path selection behavior remain identical.
//
// VALIDATES: extractCandidateInto populates a stack Candidate before
// candidateNextHopResolved so rejected unresolved candidates perform 0
// allocations under both inspect and capped forwarding admission, while
// reachable candidates are still selected with full extracted attributes.
// PREVENTS: heap allocation of &Candidate on every unresolved route rejected by
// next-hop eligibility.
func TestRejectedUnresolvedCandidateZeroAlloc(t *testing.T) {
	t.Run("inspect_admission_rejected_candidate_zero_alloc", func(t *testing.T) {
		r, _ := nextHopReachabilityRIB(t)
		pfx := netip.MustParsePrefix("10.80.0.0/24")
		wire := ipv4Prefix(24, 10, 80, 0)
		nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("198.51.100.129"), 100, wire)

		r.peerMu.RLock()
		defer r.peerMu.RUnlock()

		allocs := testing.AllocsPerRun(200, func() {
			candidates := r.gatherPrefixCandidatesForLocked(family.IPv4Unicast, pfx, candidateAdmissionInspect)
			if len(candidates) != 0 {
				t.Fatalf("expected 0 candidates for unresolvable next hop, got %d", len(candidates))
			}
		})
		require.Zero(t, allocs, "rejected unresolved candidate must not heap-allocate Candidate")
	})

	t.Run("forwarding_admission_overflow_zero_alloc", func(t *testing.T) {
		r, _ := nextHopReachabilityRIB(t)
		peerAddr := netip.MustParseAddr("192.0.2.2")
		nextHop := netip.MustParseAddr("198.51.100.130")
		attrs := aigpSelectionAttrs(nextHop.As4(), nil, 100, 1)
		firstWire := ipv4Prefix(24, 10, 96, 0)
		routes := nextHopReachabilityPath(t, r, 2, peerAddr, nextHop, 100, firstWire)
		r.checkBestPathChange(family.IPv4Unicast, firstWire, false, nil)

		// Fill the tracker to cap plus one overflow route to warm overflowByPeer.
		for i := 1; i <= maxTrackedUnresolvedNextHops; i++ {
			wire := ipv4Prefix(24, 10, 96+byte(i>>8), byte(i&0xff))
			routes.Insert(family.IPv4Unicast, attrs, wire)
			r.checkBestPathChange(family.IPv4Unicast, wire, false, nil)
		}
		require.Equal(t, int64(1), r.unresolvedNextHops.overflow.Load())

		// Pre-insert an overflow route to measure steady-state gather and
		// checkBestPathChange allocations past the tracker cap.
		testPfx := netip.MustParsePrefix("10.120.0.0/24")
		testWire := ipv4Prefix(24, 10, 120, 0)
		routes.Insert(family.IPv4Unicast, attrs, testWire)

		r.peerMu.RLock()
		gatherAllocs := testing.AllocsPerRun(200, func() {
			candidates := r.gatherPrefixCandidatesForLocked(family.IPv4Unicast, testPfx, candidateAdmissionForwarding)
			if len(candidates) != 0 {
				t.Fatalf("expected 0 candidates for unresolvable next hop, got %d", len(candidates))
			}
		})
		r.peerMu.RUnlock()
		require.Zero(t, gatherAllocs, "forwarding gather for rejected overflow route must perform 0 allocations")

		bestChangeAllocs := testing.AllocsPerRun(200, func() {
			if _, changed := r.checkBestPathChange(family.IPv4Unicast, testWire, false, nil); changed {
				t.Fatal("unresolvable route must not produce a best-path change")
			}
		})
		require.Zero(t, bestChangeAllocs, "checkBestPathChange for rejected overflow route must perform 0 allocations")
		require.Equal(t, int64(2), r.unresolvedNextHops.overflow.Load(), "overflow route must be recorded")

		findings, err := r.doctorCheck(unresolvedNextHopDoctorName)
		require.NoError(t, err)
		require.Len(t, findings, 1)
		require.Contains(t, findings[0].Message, "10.100.0.0/24", "tracked sample must preserve formatted prefix")
		require.Contains(t, findings[0].Message, "4098", "summary must include tracked entries plus overflow")
	})

	t.Run("accepted_candidate_preserves_selection_and_attributes", func(t *testing.T) {
		r, loc := nextHopReachabilityRIB(t)
		pfx := netip.MustParsePrefix("10.81.0.0/24")
		wire := ipv4Prefix(24, 10, 81, 0)
		reachableNH := netip.MustParseAddr("198.51.100.1")
		unreachableNH := netip.MustParseAddr("198.51.100.129")
		loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/25"), igpRoute(42))

		nextHopReachabilityPath(t, r, 10, netip.MustParseAddr("192.0.2.10"), unreachableNH, 250, wire)
		nextHopReachabilityPath(t, r, 11, netip.MustParseAddr("192.0.2.11"), reachableNH, 150, wire)

		r.peerMu.RLock()
		candidates := r.gatherPrefixCandidatesForLocked(family.IPv4Unicast, pfx, candidateAdmissionForwarding)
		r.peerMu.RUnlock()
		defer releaseCandidates(candidates)

		require.Len(t, candidates, 1, "only the resolvable candidate must be admitted")
		best := SelectBest(candidates)
		require.NotNil(t, best)
		require.Equal(t, "192.0.2.11", best.PeerAddr)
		require.Equal(t, netip.MustParseAddr("192.0.2.11"), best.PeerIP)
		require.Equal(t, uint32(150), best.LocalPref)
		require.Equal(t, uint64(42), best.IGPCost)
		require.Equal(t, uint32(65001), best.PeerASN)
		require.Equal(t, uint32(65001), best.LocalASN)
		require.Equal(t, int64(1), r.unresolvedNextHops.total.Load())

		findings, err := r.doctorCheck(unresolvedNextHopDoctorName)
		require.NoError(t, err)
		require.Len(t, findings, 1)
		require.Contains(t, findings[0].Message, "10.81.0.0/24")
		require.Contains(t, findings[0].Message, "198.51.100.129")
	})
}
