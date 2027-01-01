// Design: docs/architecture/mpls/mpls-kernel.md -- AF_MPLS leftover reclaim, sweep, and replay tests
// Related: mplsstale.go -- startupMPLSSweep, sweepStaleMPLSLocked, emitPostSweepLabelReplay
// Related: mplsentry.go -- addMPLSSwapOrPopLocked, delMPLSEntryLocked, delMPLSSourceLocked

package fibkernel

import (
	"context"
	"net/netip"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/report"
)

// TestFIBKernelReclaimsAndSweepsLeftoverLabels proves saved-source reclaim,
// other-source refusal in both arrival orders, post-sweep emitLabelReplayRequest
// outside f.mu, attributed sweep with foreign takeover preservation and failed
// delete reporting, unattributed leftover preservation and reporting, stale
// removal / ActionRemoveLabelSource, and unreadable-bucket handling.
//
// VALIDATES: AC-12, AC-13, AC-14, AC-15, AC-18 -- AF_MPLS restart reclaim,
// sweep, post-sweep replay, unattributed reporting, and open reconcile.
// PREVENTS: EEXIST on restarting fib-kernel's own AF_MPLS entries, another
// source hijacking a leftover label, deadlocking f.mu on post-sweep replay,
// deleting unattributed or foreign-taken-over labels, or leaking unreclaimed
// attributed labels after reconvergence.
func TestFIBKernelReclaimsAndSweepsLeftoverLabels(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	ribevents.ClearSelectionDeferred()
	t.Cleanup(ribevents.ClearSelectionDeferred)

	t.Run("AC-12 AC-13 saved-source reclaim and other-source refusal in both arrival orders", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		backend.listed = []uint32{100, 101}
		store := newFakeLabelOwnerStore()
		store.seedBucket(t, 0, map[uint32]uint16{100: 2, 101: 2})

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		fib.startupSweep()
		require.True(t, fib.hasStaleMPLS())

		// Order A (label 100): other source (1) arrives FIRST -> EEXIST without kernel write;
		// then saved source (2) arrives -> replace=true reclaim succeeds.
		var ackErr error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:    mplsfibevents.ActionAdd,
				Op:        mplsfibevents.OpSwap,
				InLabel:   100,
				OutLabels: []uint32{200},
				NextHop:   netip.MustParseAddr("192.0.2.1"),
				Source:    1,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.ErrorIs(t, ackErr, syscall.EEXIST)
		assert.Empty(t, backend.addCalls, "refused other-source add must not touch kernel")
		assert.True(t, fib.mplsReplayOwed, "refusal over attributed leftover must record replay owed")

		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:    mplsfibevents.ActionAdd,
				Op:        mplsfibevents.OpSwap,
				InLabel:   100,
				OutLabels: []uint32{201},
				NextHop:   netip.MustParseAddr("192.0.2.1"),
				Source:    2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		require.Len(t, backend.addCalls, 1)
		assert.Equal(t, fakeMPLSAddCall{inLabel: 100, replace: true}, backend.addCalls[0])
		assert.Equal(t, uint16(2), fib.mplsSwaps[100].source)
		assert.NotContains(t, fib.staleMPLS, uint32(100))

		// Order B (label 101): saved source (2) arrives FIRST -> replace=true reclaim succeeds;
		// then other source (1) arrives -> EEXIST without kernel write.
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 101,
				Source:  2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		require.Len(t, backend.addCalls, 2)
		assert.Equal(t, fakeMPLSAddCall{inLabel: 101, replace: true}, backend.addCalls[1])

		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 101,
				Source:  1,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.ErrorIs(t, ackErr, syscall.EEXIST)
		assert.Len(t, backend.addCalls, 2, "other source after reclaim must not touch kernel")

		// Sweep leaves both reclaimed labels untouched.
		fib.sweepStale(nil)
		assert.Empty(t, backend.delCalls)
		assert.Equal(t, map[uint32]uint16{100: 2, 101: 2}, store.bucketMap(t, 0))
	})

	t.Run("AC-13 AC-14 post-sweep emitLabelReplayRequest runs once outside f.mu", func(t *testing.T) {
		report.ResetForTest()
		bus := newRFC4724FIBTestBus()
		prevBus := getEventBus()
		setEventBus(bus)
		t.Cleanup(func() {
			if prevBus != nil {
				setEventBus(prevBus)
			}
		})
		answerReplays(t, bus)

		backend := newFakeMPLSListBackend()
		backend.listed = []uint32{102}
		store := newFakeLabelOwnerStore()
		store.seedBucket(t, 0, map[uint32]uint16{102: 2})

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		stale := fib.startupSweep()
		require.Empty(t, stale)
		require.True(t, fib.hasStaleMPLS())

		// Source 1 tries to claim 102 while source 2's leftover is still present -> EEXIST + replay owed.
		var initialAck error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 102,
				Source:  1,
			}},
			Acknowledge: func(err error) { initialAck = err },
		})
		require.ErrorIs(t, initialAck, syscall.EEXIST)

		// Subscriber answers replay synchronously on the emitting goroutine by
		// calling fib.handleMPLSEntry, which acquires f.mu (proving f.mu is NOT
		// held when emitLabelReplayRequest fires).
		var replayCount atomic.Int32
		var replayAck error
		unsub := mplsfibevents.ReplayRequest.Subscribe(bus, func(req *replay.Request) {
			replayCount.Add(1)
			require.NotNil(t, req)
			assert.Equal(t, fib.labelReplayToken, req.ReplayID)
			fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
				ReplayID: req.ReplayID,
				Entries: []mplsfibevents.Entry{{
					Action:  mplsfibevents.ActionAdd,
					Op:      mplsfibevents.OpPop,
					InLabel: 102,
					Source:  1,
				}},
				Acknowledge: func(err error) { replayAck = err },
			})
		})
		defer unsub()

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		sweepReady := make(chan struct{})
		sweepDone := make(chan struct{})
		go func() {
			defer close(sweepDone)
			fib.waitAndSweepStale(ctx, stale, 10*time.Millisecond, sweepReady)
		}()
		<-sweepReady

		select {
		case <-sweepDone:
		case <-time.After(2 * time.Second):
			t.Fatal("waitAndSweepStale deadlocked or did not complete")
		}

		assert.Equal(t, int32(1), replayCount.Load(), "post-sweep label replay must emit exactly once")
		require.NoError(t, replayAck, "source 1's replayed add must succeed after sweep deleted leftover 102")
		assert.Equal(t, []uint32{102}, backend.delCalls)
		assert.Equal(t, uint16(1), fib.mplsSwaps[102].source)
		assert.Equal(t, map[uint32]uint16{102: 1}, store.bucketMap(t, 0))
	})

	t.Run("AC-14 AC-15 attributed sweep foreign takeover failed delete and unattributed leftovers", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		// 200: attributed, swept cleanly
		// 201: attributed, taken over by foreign kernel protocol (delMPLSSwap returns EEXIST)
		// 202: attributed, kernel refuses delete (EPERM)
		// 300: unattributed (not in store)
		backend.listed = []uint32{200, 201, 202, 300}
		store := newFakeLabelOwnerStore()
		store.seedBucket(t, 0, map[uint32]uint16{200: 2, 201: 2, 202: 2})

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		fib.startupSweep()

		// AC-15: unattributed label 300 is reported at open with exact ip -f mpls route del 300 fix.
		var unattrIssue *report.Issue
		for _, issue := range report.Errors(0) {
			if issue.Code == reportCodeFIBSweepIncomplete && issue.Subject == mplsUnattributedSubject(300) {
				cp := issue
				unattrIssue = &cp
				break
			}
		}
		require.NotNil(t, unattrIssue, "unattributed leftover 300 must be reported under doctor-fib-sweep-incomplete at open")
		assert.Equal(t, "ip -f mpls route del 300", unattrIssue.Fix)
		assert.Equal(t, uint32(300), unattrIssue.Detail["in-label"])

		// AC-15: adding unattributed 300 is refused with EEXIST naming doctor-fib-sweep-incomplete, zero kernel writes.
		var ackErr error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 300,
				Source:  2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.ErrorIs(t, ackErr, syscall.EEXIST)
		assert.Contains(t, ackErr.Error(), reportCodeFIBSweepIncomplete)
		assert.Empty(t, backend.addCalls)
		assert.False(t, fib.mplsReplayOwed, "unattributed refusal must not owe a post-sweep replay")

		// Configure del behavior for sweep.
		backend.delErr = func(inLabel uint32) error {
			switch inLabel {
			case 201:
				return syscall.EEXIST
			case 202:
				return syscall.EPERM
			default:
				return nil
			}
		}

		fib.sweepStale(nil)

		// Unattributed 300 was NEVER passed to delMPLSSwap.
		assert.Equal(t, []uint32{200, 201, 202}, backend.delCalls)
		assert.NotContains(t, fib.staleMPLS, uint32(200))
		assert.NotContains(t, fib.staleMPLS, uint32(201))
		assert.Contains(t, fib.staleMPLS, uint32(202), "failed delete must keep label 202 in staleMPLS for stop flush")
		assert.Contains(t, fib.staleMPLS, uint32(300), "unattributed label 300 must stay untouched")
		// Store forgot 200 and 201, kept 202 because its delete failed.
		assert.Equal(t, map[uint32]uint16{202: 2}, store.bucketMap(t, 0))

		// AC-14: failed delete of 202 raises doctor-fib-sweep-incomplete with ip -f mpls route del 202 fix.
		var sweepFailIssue *report.Issue
		for _, issue := range report.Errors(0) {
			if issue.Code == reportCodeFIBSweepIncomplete && issue.Subject == mplsSweepSubject {
				cp := issue
				sweepFailIssue = &cp
				break
			}
		}
		require.NotNil(t, sweepFailIssue, "failed AF_MPLS sweep delete must raise doctor-fib-sweep-incomplete")
		assert.Equal(t, "ip -f mpls route del 202", sweepFailIssue.Fix)
		assert.Equal(t, 1, sweepFailIssue.Detail["failed"])
		assert.Equal(t, uint32(202), sweepFailIssue.Detail["first-failure"])
	})

	t.Run("stale removal and ActionRemoveLabelSource act on saved-source leftovers", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		backend.listed = []uint32{400, 401, 402, 403, 404}
		store := newFakeLabelOwnerStore()
		// 400, 401, 402 saved for source 2; 403 saved for source 1; 404 unattributed.
		store.seedBucket(t, 1, map[uint32]uint16{400: 2, 401: 2, 402: 2, 403: 1})

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		fib.startupSweep()

		// Wrong source (1) cannot remove stale label 401 (owned by 2).
		var ackErr error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionRemove,
				Op:      mplsfibevents.OpPop,
				InLabel: 401,
				Source:  1,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.ErrorIs(t, ackErr, syscall.EEXIST)
		assert.Empty(t, backend.delCalls)

		// Matching saved source (2) removes stale label 400 and forgets it in store.
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionRemove,
				Op:      mplsfibevents.OpPop,
				InLabel: 400,
				Source:  2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		assert.Equal(t, []uint32{400}, backend.delCalls)
		assert.NotContains(t, fib.staleMPLS, uint32(400))
		assert.Equal(t, map[uint32]uint16{401: 2, 402: 2, 403: 1}, store.bucketMap(t, 1))

		// Also install a live label 410 for source 2, then run ActionRemoveLabelSource(2):
		// removes live 410 AND stale 401, 402; leaves source 1's 403 and unattributed 404 untouched.
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 410,
				Source:  2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)

		backend.delCalls = nil
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action: mplsfibevents.ActionRemoveLabelSource,
				Source: 2,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		slices.Sort(backend.delCalls)
		assert.Equal(t, []uint32{401, 402, 410}, backend.delCalls)
		assert.NotContains(t, fib.mplsSwaps, uint32(410))
		assert.NotContains(t, fib.staleMPLS, uint32(401))
		assert.NotContains(t, fib.staleMPLS, uint32(402))
		assert.Contains(t, fib.staleMPLS, uint32(403))
		assert.Contains(t, fib.staleMPLS, uint32(404))
		assert.Equal(t, map[uint32]uint16{403: 1}, store.bucketMap(t, 1))
	})

	t.Run("unreadable store bucket reported under doctor-fib-sweep-incomplete and left intact", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		backend.listed = []uint32{5 * labelOwnerBucketSize}
		store := newFakeLabelOwnerStore()
		store.data[labelOwnerBucketKey(5)] = []byte("{not-json")

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		fib.startupSweep()

		assert.Equal(t, 0, store.writeCalls, "corrupt bucket must not be silently overwritten")
		assert.Equal(t, 0, store.removeCalls, "corrupt bucket must not be silently deleted")
		foundDecodeErr := false
		for _, issue := range report.Errors(0) {
			if issue.Code == reportCodeFIBSweepIncomplete && issue.Detail[keyOperation] == "mpls-decode-store" {
				foundDecodeErr = true
			}
		}
		assert.True(t, foundDecodeErr, "corrupt bucket must be reported under doctor-fib-sweep-incomplete")
		assert.Equal(t, staleMPLSLabel{attributed: false}, fib.staleMPLS[5*labelOwnerBucketSize])
	})
}
