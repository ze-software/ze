// Design: docs/architecture/meta/role.md -- the one-hour window of dropped routes.
// Related: metrics.go -- recordDropEvent, insertDropWindow, roleDropWindow.

package role

import (
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dropWindowStart is on a minute boundary.
var dropWindowStart = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func startDropWindowTest(t *testing.T) {
	t.Helper()
	resetDropWarnedForTest()
	t.Cleanup(resetDropWarnedForTest)
}

// dropTestPeer returns a distinct IPv4 address for each n below 65536.
func dropTestPeer(n int) netip.Addr {
	return netip.AddrFrom4([4]byte{10, 0, byte(n >> 8), byte(n)})
}

func fillDropTable(now time.Time) {
	for n := range maxDropTrackerKeys {
		testRun.recordDropEvent(dropTestPeer(n), dropLeak, now)
	}
}

// requireReturns fails t when fn does not return while the caller holds the
// table lock.
func requireReturns(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}

// TestRoleDropWindowTakesNoLockInTheSteadyState holds the lock that replaces the
// table while a known pair drops and the doctor check reads.
//
// VALIDATES: AC-58: a drop of a pair already in the table takes no shared lock
// and allocates nothing, and the check reads without a lock.
// PREVENTS: every forward worker serialized on one lock during a route leak, or
// stopped while an operator runs `ze show doctor`.
func TestRoleDropWindowTakesNoLockInTheSteadyState(t *testing.T) {
	startDropWindowTest(t)
	peer := dropTestPeer(1)
	testRun.recordDropEvent(peer, dropLeak, dropWindowStart)

	func() {
		testRun.dropTrackerMu.Lock()
		defer testRun.dropTrackerMu.Unlock()
		requireReturns(t, "a drop of a known pair waited for the table lock", func() {
			testRun.recordDropEvent(peer, dropLeak, dropWindowStart)
		})
		requireReturns(t, "the doctor check waited for the table lock", func() {
			recentDropsSnapshot(dropWindowStart)
		})
	}()

	samples := recentDropsSnapshot(dropWindowStart)
	require.Len(t, samples, 1)
	assert.Equal(t, uint64(2), samples[0].count)

	assert.Zero(t, testing.AllocsPerRun(200, func() {
		testRun.recordDropEvent(peer, dropLeak, dropWindowStart)
	}), "a drop of a known pair must not allocate")
}

// TestRoleDropWindowKeepsAWholeHour drops at 12:00:50 and at 13:00:10, which are
// 60 minutes apart by the clock face and 59 minutes 20 seconds apart in time.
//
// VALIDATES: AC-58: every drop less than an hour old is counted.
// PREVENTS: the current minute overwriting the oldest minute of the window
// while its drops are still less than an hour old.
func TestRoleDropWindowKeepsAWholeHour(t *testing.T) {
	startDropWindowTest(t)
	peer := dropTestPeer(1)
	testRun.recordDropEvent(peer, dropLeak, dropWindowStart.Add(50*time.Second))
	testRun.recordDropEvent(peer, dropLeak, dropWindowStart.Add(time.Hour+10*time.Second))

	samples := recentDropsSnapshot(dropWindowStart.Add(time.Hour + 20*time.Second))
	require.Len(t, samples, 1)
	assert.Equal(t, uint64(2), samples[0].count, "the drop at 12:00:50 is less than an hour old")

	samples = recentDropsSnapshot(dropWindowStart.Add(time.Hour + 50*time.Second))
	require.Len(t, samples, 1)
	assert.Equal(t, uint64(1), samples[0].count, "the drop at 12:00:50 is an hour old")
}

// TestRoleDropWindowCountsEveryWorker races workers on new and known pairs
// across a minute that replaces an expired one.
//
// VALIDATES: AC-58: the one-hour count is exact when forward workers race.
// PREVENTS: two workers resetting the same expired minute and losing a count,
// or two workers inserting the same pair and keeping one of the two windows.
func TestRoleDropWindowCountsEveryWorker(t *testing.T) {
	startDropWindowTest(t)
	const workers, drops = 8, 500
	peers := []netip.Addr{dropTestPeer(1), dropTestPeer(2), dropTestPeer(3)}
	testRun.recordDropEvent(peers[0], dropLeak, dropWindowStart)
	now := dropWindowStart.Add(dropBucketCount * time.Minute)

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range drops {
				for _, peer := range peers {
					testRun.recordDropEvent(peer, dropLeak, now)
				}
			}
		})
	}
	wg.Wait()

	samples := recentDropsSnapshot(now)
	require.Len(t, samples, len(peers))
	for _, sample := range samples {
		assert.Equal(t, uint64(workers*drops), sample.count, sample.peer)
	}
}

// TestRoleDropWindowSealLosesNoDrop races a drop with the eviction of its
// window.
//
// VALIDATES: AC-58: an evicted window refuses the drop, so the worker records it
// in the table, and a window that took a drop is not evicted.
// PREVENTS: a drop counted in a window that no longer belongs to the table.
func TestRoleDropWindowSealLosesNoDrop(t *testing.T) {
	const workers = 4
	expired := dropWindowStart.Unix()
	now := dropWindowStart.Add(2 * time.Hour).Unix()
	cutoff := now - int64(dropWindow/time.Second)
	for range 500 {
		win := &roleDropWindow{}
		require.True(t, win.add(expired))
		var counted atomic.Uint64
		var sealed bool
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				if win.add(now) {
					counted.Add(1)
				}
			})
		}
		wg.Go(func() { sealed = win.seal(cutoff) })
		wg.Wait()
		if sealed {
			require.Zero(t, counted.Load(), "an evicted window counted a drop")
		}
		require.Equal(t, counted.Load(), win.countInWindow(cutoff))
	}
}

// TestRoleDropWindowFullTable fills the table, offers new pairs, and lets the
// table expire.
//
// VALIDATES: the table holds maxDropTrackerKeys pairs, a new pair of a full
// table does not take the lock again within the minute, and expired pairs make
// room for a new one.
// PREVENTS: memory growing with the pairs seen, each drop of a flood scanning
// the whole table, and a table that stays full after its pairs expired.
func TestRoleDropWindowFullTable(t *testing.T) {
	startDropWindowTest(t)
	fillDropTable(dropWindowStart)
	require.Len(t, loadDropTable(), maxDropTrackerKeys)

	extra := dropTestPeer(maxDropTrackerKeys)
	testRun.recordDropEvent(extra, dropLeak, dropWindowStart)
	require.Len(t, loadDropTable(), maxDropTrackerKeys, "a full table takes no new pair")

	func() {
		testRun.dropTrackerMu.Lock()
		defer testRun.dropTrackerMu.Unlock()
		requireReturns(t, "a new pair scanned the full table twice in one minute", func() {
			testRun.recordDropEvent(extra, dropLeak, dropWindowStart)
		})
	}()

	// A pair in the table is still counted while the table is full.
	testRun.recordDropEvent(dropTestPeer(0), dropLeak, dropWindowStart)
	assert.Equal(t, uint64(2),
		loadDropTable()[dropKey{peer: dropTestPeer(0), reason: dropLeak}].countInWindow(dropWindowStart.Unix()-1))

	later := dropWindowStart.Add(dropWindow + time.Minute)
	testRun.recordDropEvent(extra, dropLeak, later)
	samples := recentDropsSnapshot(later)
	require.Len(t, samples, 1)
	assert.Equal(t, extra.String(), samples[0].peer)
	assert.Len(t, loadDropTable(), 1, "expired pairs leave the table")
}
